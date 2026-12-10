package main

import (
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
