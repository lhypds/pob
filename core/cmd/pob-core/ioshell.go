package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"pob/core/internal/applog"
	"pob/core/internal/bridge"
	"pob/core/internal/config"
	"pob/core/internal/pobio"
)

// The shell's half of a remote IO. While the mode is not local the window
// shows the remote frame instead of the desktop, so the core sends it frames
// (io.frame) for as long as the shell says it is watching (io.watch), at the
// rate io_fps in settings.json names. A click on that picture comes back as an
// io.input notification and is carried out through the bridge — which is to
// say on the remote — and written into the macro while a recording is on, as
// an MCP client's actions are.

type ioShell struct {
	br  *bridge.Bridge
	cfg *config.Config
	io  *pobio.Manager
	rec macroRecorder

	// What the window asked for and has not been carried out yet, in order.
	// One goroutine works through it: each io.input arrives on its own, and a
	// click must not overtake the move that came before it.
	inMu      sync.Mutex
	inbox     []map[string]any
	inWorking bool
	// While recording, touchpad moves are written as one move() when
	// something else happens rather than one line per event, and a touchpad
	// drag as one drag() when it is let go.
	recMoveX, recMoveY int
	recDragging        bool
	recDragX, recDragY int
	// When the touchpad's button went down, when the drag first moved and
	// when it last did: the hold and the stay written with it.
	recPressAt, recFirstMoveAt, recLastMoveAt time.Time

	mu       sync.Mutex
	watching bool
	maxWidth int
	quality  int
	stop     chan struct{}
}

// stateMap is the IO state as the shell and /status read it.
func stateMap(st pobio.State) map[string]any {
	return map[string]any{
		"mode":   st.Mode,
		"active": st.Active,
		"label":  st.Label,
		"detail": st.Detail,
		"error":  st.Error,
		"width":  st.Width,
		"height": st.Height,
		"cursor": []int{st.Cursor[0], st.Cursor[1]},
		"mouse":  st.Mouse,
	}
}

// watch starts or stops the frame loop at the shell's request.
func (s *ioShell) watch(params map[string]any) {
	on, _ := params["on"].(bool)
	s.mu.Lock()
	defer s.mu.Unlock()
	if w, ok := params["maxWidth"].(float64); ok && w > 0 {
		s.maxWidth = int(w)
	}
	if q, ok := params["quality"].(float64); ok && q > 0 {
		s.quality = int(q)
	}
	if on == s.watching {
		return
	}
	s.watching = on
	if on {
		s.stop = make(chan struct{})
		go s.loop(s.stop)
	} else if s.stop != nil {
		close(s.stop)
		s.stop = nil
	}
}

// loop sends frames until told to stop. The clock starts when a frame has
// gone out rather than when one was asked for, so a slow source never queues
// pictures the shell will not get to draw.
func (s *ioShell) loop(stop chan struct{}) {
	failures := 0
	for {
		started := time.Now()
		select {
		case <-stop:
			return
		default:
		}
		if s.io.Active() {
			s.mu.Lock()
			maxWidth, quality := s.maxWidth, s.quality
			s.mu.Unlock()
			shot, err := s.br.CaptureShot(bridge.ShotOptions{
				WithCursor: true, Format: "jpeg", MaxWidth: maxWidth, Quality: quality,
			})
			if err != nil {
				failures++
				if failures == 1 || failures%50 == 0 {
					applog.Errorf("IO: cannot make a frame for the window (%d in a row): %v", failures, err)
				}
			} else {
				failures = 0
				s.br.NotifyIOFrame(shot.Bytes, shot.Width, shot.Height, shot.SourceWidth, shot.SourceHeight)
			}
		}
		interval := time.Duration(float64(time.Second) / s.cfg.IOFPS())
		if wait := interval - time.Since(started); wait > 0 {
			select {
			case <-stop:
				return
			case <-time.After(wait):
			}
		}
	}
}

// input queues one action the user took in the window, to be carried out in
// the order they were taken. The touchpad sends a move per mouse event, far more
// than a board takes, so moves still waiting are added together.
//
// Each is stamped with when it came, which is when the user did it: it may wait
// here behind a board that is slow to answer, and a recorded drag's hold and
// stay are the person's, not the queue's. Moves added together keep when the
// first came and note when the last did.
func (s *ioShell) input(params map[string]any) {
	now := time.Now()
	s.inMu.Lock()
	defer s.inMu.Unlock()
	if params["action"] == "move_by" && len(s.inbox) > 0 {
		if last := s.inbox[len(s.inbox)-1]; last["action"] == "move_by" {
			for _, k := range []string{"dx", "dy"} {
				a, _ := last[k].(float64)
				b, _ := params[k].(float64)
				last[k] = a + b
			}
			last[lastAtKey] = now
			return
		}
	}
	// The pointer following the mouse wants only where it is now: a follow
	// still waiting is moved on rather than queued behind.
	if params["action"] == "follow" && len(s.inbox) > 0 {
		if last := s.inbox[len(s.inbox)-1]; last["action"] == "follow" {
			last["x"], last["y"] = params["x"], params["y"]
			last[lastAtKey] = now
			return
		}
	}
	params[atKey], params[lastAtKey] = now, now
	s.inbox = append(s.inbox, params)
	if !s.inWorking {
		s.inWorking = true
		go s.work()
	}
}

func (s *ioShell) work() {
	for {
		s.inMu.Lock()
		if len(s.inbox) == 0 {
			s.inWorking = false
			s.inMu.Unlock()
			return
		}
		params := s.inbox[0]
		s.inbox = s.inbox[1:]
		s.inMu.Unlock()
		s.carryOut(params)
	}
}

// Where input puts when an action came, and when the last of the moves added
// into it did.
const (
	atKey     = "_at"
	lastAtKey = "_lastAt"
)

// carryOut does one action the user took in the window: on the picture, or —
// with a relative mouse — on the window as a touchpad, or — with the follow
// mouse — the pointer following the operator's.
func (s *ioShell) carryOut(params map[string]any) {
	action, _ := params["action"].(string)
	num := func(key string) float64 { v, _ := params[key].(float64); return v }
	at, _ := params[atKey].(time.Time)
	lastAt, _ := params[lastAtKey].(time.Time)
	recording := s.rec.Recording()
	write := func(format string, args ...any) {
		if recording {
			s.rec.AppendToMacro(fmt.Sprintf(format, args...))
		}
	}
	// Trackpad moves still owed to the macro go in before anything else does.
	flushMove := func() {
		if s.recMoveX != 0 || s.recMoveY != 0 {
			write("move(%d, %d)", s.recMoveX, s.recMoveY)
		}
		s.recMoveX, s.recMoveY = 0, 0
	}
	record := func(format string, args ...any) {
		flushMove()
		write(format, args...)
	}
	if !recording {
		s.recMoveX, s.recMoveY, s.recDragging = 0, 0, false
	}
	// A move written down is relative, the way replay understands one.
	moveTo := func(x, y float64) error {
		from, err := s.br.CursorPosition()
		if err != nil {
			return err
		}
		to, err := s.br.MoveCursorTo(x, y)
		if err != nil {
			return err
		}
		if dx, dy := to.X-from.X, to.Y-from.Y; dx != 0 || dy != 0 {
			record("move(%d, %d)", dx, dy)
		}
		return nil
	}
	var err error
	switch action {
	case "move_by":
		dx, dy := int(math.Round(num("dx"))), int(math.Round(num("dy")))
		if dx == 0 && dy == 0 {
			return
		}
		if _, err = s.br.MoveCursor(float64(dx), float64(dy)); err == nil {
			if s.recDragging {
				if s.recDragX == 0 && s.recDragY == 0 {
					s.recFirstMoveAt = at
				}
				s.recLastMoveAt = lastAt
				s.recDragX += dx
				s.recDragY += dy
			} else {
				s.recMoveX += dx
				s.recMoveY += dy
			}
		}
	case "follow":
		// The pointer following the operator's mouse: put where it is, and
		// written down — as the touchpad's moves are — as one move() when
		// something else happens, or into the drag while the button is held.
		from, perr := s.br.CursorPosition()
		if perr != nil {
			err = perr
			break
		}
		to, merr := s.br.MoveCursorTo(num("x"), num("y"))
		if merr != nil {
			err = merr
			break
		}
		dx, dy := to.X-from.X, to.Y-from.Y
		if dx == 0 && dy == 0 {
			return
		}
		if s.recDragging {
			if s.recDragX == 0 && s.recDragY == 0 {
				s.recFirstMoveAt = at
			}
			s.recLastMoveAt = lastAt
			s.recDragX += dx
			s.recDragY += dy
		} else {
			s.recMoveX += dx
			s.recMoveY += dy
		}
	case "press":
		flushMove()
		if err = s.io.Press(); err == nil {
			s.recDragging, s.recDragX, s.recDragY = true, 0, 0
			s.recPressAt = at
		}
	case "release":
		err = s.io.Release()
		if s.recDragging {
			s.recDragging = false
			if s.recDragX != 0 || s.recDragY != 0 {
				// The touchpad played the drag as it went, so it is only
				// written down: held from the press to the first move, rested
				// from the last move to the release.
				timing := bridge.RecordedDragTiming(
					int(s.recFirstMoveAt.Sub(s.recPressAt).Milliseconds()),
					int(at.Sub(s.recLastMoveAt).Milliseconds()))
				record("drag(%d, %d%s)", s.recDragX, s.recDragY, timing.MacroArgs())
			} else {
				record("click()")
			}
		}
	case "move_to":
		err = moveTo(num("x"), num("y"))
	case "click", "right_click", "double_click":
		if _, aimed := params["x"]; aimed {
			if err = moveTo(num("x"), num("y")); err != nil {
				break
			}
		}
		switch action {
		case "click":
			_, err = s.br.Click()
			record("click()")
		case "right_click":
			_, err = s.br.RightClick()
			record("rightClick()")
		case "double_click":
			// After a touchpad press it completes a double-tap: the press
			// was half of the double-click, not the start of a drag.
			s.recDragging = false
			_, err = s.br.DoubleClick()
			record("doubleClick()")
		}
	case "drag_to":
		if _, from := params["fromX"]; from {
			if err = moveTo(num("fromX"), num("fromY")); err != nil {
				break
			}
		}
		start, perr := s.br.CursorPosition()
		if perr != nil {
			err = perr
			break
		}
		// A drag on the picture is played once it is let go, with the hold
		// and the stay the person gave it when the shell measured them — a
		// grab held to wake a tab strip is held again — and the default
		// when it did not.
		timing := bridge.DefaultDragTiming()
		if _, timed := params["hold"]; timed {
			timing = bridge.RecordedDragTiming(int(num("hold")), int(num("stay")))
		}
		end, derr := s.br.DragTo(num("x"), num("y"), timing)
		err = derr
		if err == nil {
			record("drag(%d, %d%s)", end.X-start.X, end.Y-start.Y, timing.MacroArgs())
		}
	case "scroll":
		if _, aimed := params["x"]; aimed {
			if err = moveTo(num("x"), num("y")); err != nil {
				break
			}
		}
		dx, dy := int(num("dx")), int(num("dy"))
		_, err = s.br.Scroll(dx, dy)
		record("scroll(%d, %d)", dx, dy)
	case "type":
		text, _ := params["text"].(string)
		if text != "" {
			err = s.br.TypeText(text)
			record("typeText(%q)", text)
		}
	case "key":
		key, _ := params["key"].(string)
		if key != "" {
			err = s.br.KeyPress(key)
			record("keyPress(%q)", key)
		}
	default:
		applog.Errorf("IO: unknown input %q from the shell", action)
		return
	}
	if err != nil {
		applog.Errorf("IO: %s failed: %v", action, err)
	}
}

// request answers the shell's IO dialog: the toolbar's IO button puts up a
// dialog in the window, and everything it shows and sets goes through here.
// The params carry an "id" and an "op"; the answer is an io.reply notification
// with the same id, and either the op's result or an "error".
//
//	config   -> {"config": …, "state": …}
//	set      {"config": …} -> the same, after applying and saving it
//	devices  -> {"devices": [{"id": …, "name": …}]}
//	formats  {"device": …} -> {"formats": [{"size": "1920x1080", "fps": [60, 30, …]}]}, largest first
//	scan     -> {"boards": [{"url": …, "id": …}]}, the pico-hid boards on this network
//	detect   {"camera": …} -> {"corners": [{"x": …, "y": …} × 4]}
//	probe    {"url": …} -> {"instance": …, "url": …}
//	raw      {"maxWidth": …, "quality": …, "camera": …} -> {"image": base64 JPEG, "sourceWidth": …, "sourceHeight": …}
//	frame    the same, of the frame as the agent sees it — straightened — for a
//	         shell whose window does not show the remote frame itself
//
// "camera" is the camera picked in the dialog — {"device": …, "size": …,
// "fps": …} — and makes raw and detect a preview: that camera's picture,
// whether or not it has been applied. Without it they are the running
// source's.
//
// Each runs on its own goroutine: a camera that takes seconds to open, or an
// address that never answers, must not hold up the clicks and frames that
// arrive on the same line.
func (s *ioShell) request(params map[string]any) {
	id := params["id"]
	op, _ := params["op"].(string)
	go func() {
		reply, err := s.answer(op, params)
		if reply == nil {
			reply = map[string]any{}
		}
		reply["id"] = id
		if err != nil {
			reply["error"] = err.Error()
		}
		s.br.NotifyIOReply(reply)
	}()
}

func (s *ioShell) answer(op string, params map[string]any) (map[string]any, error) {
	current := func() map[string]any {
		return map[string]any{"config": s.io.Config(), "state": stateMap(s.io.State())}
	}
	switch op {
	case "config":
		return current(), nil
	case "set":
		data, err := json.Marshal(params["config"])
		if err != nil {
			return nil, err
		}
		if err := s.io.SetJSON(data); err != nil {
			return nil, err
		}
		applog.Logf("IO: set to %s from the dialog", s.io.State().Mode)
		return current(), nil
	case "devices":
		list, err := s.io.Devices()
		if err != nil {
			return nil, err
		}
		if list == nil {
			list = []pobio.Device{}
		}
		return map[string]any{"devices": list}, nil
	case "formats":
		device, _ := params["device"].(string)
		list, err := s.io.Formats(device)
		if err != nil {
			return nil, err
		}
		if list == nil {
			list = []pobio.Format{}
		}
		return map[string]any{"formats": list}, nil
	case "scan":
		boards, err := pobio.ScanBoards()
		if err != nil {
			return nil, err
		}
		applog.Logf("IO: the scan found %d pico-hid board(s)", len(boards))
		return map[string]any{"boards": boards}, nil
	case "detect":
		corners, err := s.io.Detect(pickedCamera(params))
		if err != nil {
			return nil, err
		}
		return map[string]any{"corners": corners}, nil
	case "probe":
		url, _ := params["url"].(string)
		return s.io.Probe(url)
	case "raw", "frame":
		width, quality := 1280, 70
		if w, ok := params["maxWidth"].(float64); ok && w >= 1 {
			width = int(w)
		}
		if q, ok := params["quality"].(float64); ok && q >= 1 && q <= 100 {
			quality = int(q)
		}
		var jpeg []byte
		var sw, sh int
		if op == "raw" {
			var err error
			if jpeg, sw, sh, err = s.io.RawFrame(width, quality, pickedCamera(params)); err != nil {
				return nil, err
			}
		} else {
			if !s.io.Active() {
				return nil, errors.New("IO is local — pick a mode first")
			}
			shot, err := s.io.CaptureShot(bridge.ShotOptions{Format: "jpeg", MaxWidth: width, Quality: quality})
			if err != nil {
				return nil, err
			}
			jpeg, sw, sh = shot.Bytes, shot.SourceWidth, shot.SourceHeight
		}
		return map[string]any{
			"image":        base64.StdEncoding.EncodeToString(jpeg),
			"sourceWidth":  sw,
			"sourceHeight": sh,
		}, nil
	}
	return nil, fmt.Errorf("no such IO request: %q", op)
}

// pickedCamera is the camera a raw or detect request names, or nil when it
// names none and means the running source.
func pickedCamera(params map[string]any) *pobio.Camera {
	c, ok := params["camera"].(map[string]any)
	if !ok {
		return nil
	}
	pick := &pobio.Camera{}
	pick.Device, _ = c["device"].(string)
	pick.Size, _ = c["size"].(string)
	if fps, ok := c["fps"].(float64); ok && fps > 0 {
		pick.FPS = int(fps)
	}
	return pick
}
