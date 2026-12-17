package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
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

// input carries out one action the user took on the picture in the window.
func (s *ioShell) input(params map[string]any) {
	action, _ := params["action"].(string)
	num := func(key string) float64 { v, _ := params[key].(float64); return v }
	record := func(format string, args ...any) {
		if s.rec.Recording() {
			s.rec.AppendToMacro(fmt.Sprintf(format, args...))
		}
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
		end, derr := s.br.DragTo(num("x"), num("y"))
		err = derr
		if err == nil {
			record("drag(%d, %d)", end.X-start.X, end.Y-start.Y)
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
