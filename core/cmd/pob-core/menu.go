package main

import (
	"fmt"
	"sync"

	"pob/core/internal/agent"
	"pob/core/internal/applog"
	"pob/core/internal/bridge"
	"pob/core/internal/pobio"
	"pob/server"
)

// The toolbar, as the Pob server's menu page presses it (server.Menu).
//
// The buttons that belong to the window — lock, click-through, fullscreen,
// the menu, targeting, cropping — are the shell's, and go to it as ui.*
// requests exactly as the CLI's do; the ones that belong to the core —
// execute, screenshot, stream — are called where they live. What a toggle
// flips from is the shell's own account of itself: it reports its state on a
// ui.state notification whenever a button changes, and that is what /status
// shows and what the menu page draws.

// uiState is the toolbar as the shell last reported it.
type uiState struct {
	mu    sync.Mutex
	state map[string]any
}

func (u *uiState) set(state map[string]any) {
	u.mu.Lock()
	u.state = state
	u.mu.Unlock()
}

func (u *uiState) get() map[string]any {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := make(map[string]any, len(u.state))
	for k, v := range u.state {
		out[k] = v
	}
	return out
}

func (u *uiState) flag(name string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	v, _ := u.state[name].(bool)
	return v
}

type menu struct {
	ui     *uiState
	br     *bridge.Bridge
	runner *agent.Runner
	srv    *server.Server
	io     *pobio.Manager
	stream func(on bool)
}

func (m *menu) UIState() map[string]any { return m.ui.get() }

// Act presses one button. on says which way for a toggle; nil flips it from
// the state the shell last reported.
func (m *menu) Act(action string, on *bool) (map[string]any, error) {
	want := func(current bool) bool {
		if on != nil {
			return *on
		}
		return !current
	}
	var err error
	switch action {
	case "settings", "instance", "logs", "log", "applog", "macro":
		err = m.br.OpenUI(action)
	case "record":
		err = m.br.SetRecording(want(m.runner.Recording()))
	case "execute":
		if want(m.runner.Running()) {
			if !m.runner.RunMacroFile("") {
				err = fmt.Errorf("a session is already running")
			}
		} else {
			m.runner.Stop()
		}
	case "stop":
		m.runner.Stop()
	case "target":
		err = m.br.SetTargeting(want(m.ui.flag("targeting")))
	case "crop":
		err = m.br.SetCropping(want(m.ui.flag("cropping")))
	case "screenshot":
		if m.runner.Running() {
			err = fmt.Errorf("a session is running — it owns the capture pipeline")
		} else {
			m.runner.TakeScreenshot()
		}
	case "stream":
		m.stream(want(m.srv.Streaming()))
	case "clickthrough":
		err = m.br.SetClickThrough(want(m.ui.flag("click_through")))
	case "lock":
		err = m.br.SetWindowLock(want(m.ui.flag("locked")))
	case "reset":
		if m.runner.Running() {
			err = fmt.Errorf("a session is running — it is driving the cursor")
		} else {
			_, err = m.br.ResetCursor()
		}
	case "fullscreen":
		err = m.br.SetFullscreen(want(m.ui.flag("fullscreen")))
	case "menu":
		err = m.br.SetMenuHidden(want(m.ui.flag("menu_hidden")))
	default:
		return nil, fmt.Errorf("no such button: %s", action)
	}
	if err != nil {
		applog.Errorf("Menu: %s failed: %v", action, err)
		return nil, err
	}
	applog.Logf("Menu: %s", action)
	// The state the shell will report is a notification still on its way; what
	// is answered is the toolbar as last heard, with the core's own facts on it.
	state := m.ui.get()
	state["executing"] = m.runner.Running()
	state["recording"] = m.runner.Recording()
	state["streaming"] = m.srv.Streaming()
	return state, nil
}

// ioControl presents the IO manager to the Pob server's IO page
// (server.IOControl): the config and state as JSON, and the calibration helpers.
type ioControl struct{ m *pobio.Manager }

func (c ioControl) ConfigJSON() any                 { return c.m.Config() }
func (c ioControl) StateJSON() any                  { return c.m.State() }
func (c ioControl) SetConfigJSON(data []byte) error { return c.m.SetJSON(data) }
func (c ioControl) RawFrame(maxWidth, quality int) ([]byte, int, int, error) {
	return c.m.RawFrame(maxWidth, quality)
}
func (c ioControl) Devices() (any, error)         { return c.m.Devices() }
func (c ioControl) Detect() (any, error)          { return c.m.Detect() }
func (c ioControl) Probe(url string) (any, error) { return c.m.Probe(url) }
