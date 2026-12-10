package server

import (
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// The menu page: every button on the Pob toolbar, on a page a phone can open —
//
//	http://192.168.1.40:8033/pb-a703/menu
//
// so a Pob that is fullscreen, or on a machine across the room, is still driven
// from its toolbar. Each button is one POST:
//
//	POST /pb-a703/menu/<action>            flips a toggle, or does the thing
//	POST /pb-a703/menu/<action>  {"on": true}   sets a toggle, for a client that
//	                                            would rather say than flip
//
// and answers with the toolbar's state as JSON, the same block /status carries
// as "ui". The actions are the buttons' names, in the toolbar's order: settings,
// instance, logs, log, applog, macro, record, execute, target, crop, screenshot,
// stream, clickthrough, lock, reset, fullscreen, menu. The buttons that open a
// file open it on the machine, in its editor, which is what pressing them does.
//
// It goes out on the open port with everything else here, and it can start a
// macro replay — which is more than the trackpad can — so it is worth knowing
// that "server": false takes it down with the rest.

//go:embed public/menu.html
var menuPage []byte

// Menu is the toolbar, pressed from here. Act does what the named button does
// — on says which way for a toggle, nil flips it — and answers with the
// toolbar's state afterwards. An action nobody knows is an error, as is one
// the shell could not carry out.
type Menu interface {
	Act(action string, on *bool) (map[string]any, error)
	// UIState is the toolbar's state as the shell last reported it, for the
	// page to draw its buttons from.
	UIState() map[string]any
}

// SetMenu hands the server the toolbar.
func (s *Server) SetMenu(menu Menu) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.menu = menu
}

func (s *Server) currentMenu() Menu {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.menu
}

// serveMenu answers /menu and /menu/<action>. rest is what followed "menu" in
// the path: "" or "/" for the page, "/<action>" for a button.
func (s *Server) serveMenu(w http.ResponseWriter, r *http.Request, rest string) {
	action := strings.Trim(rest, "/")
	if action == "" {
		serveAsset(w, r, "text/html; charset=utf-8", menuPage)
		return
	}
	menu := s.currentMenu()
	if menu == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "no toolbar is attached to this server")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "POST to press a button")
		return
	}
	// The body is optional: {"on": true} says which way, nothing flips.
	var on *bool
	body, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
	if len(strings.TrimSpace(string(body))) > 0 {
		var req struct {
			On *bool `json:"on"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, `the body, if any, is {"on": true|false}`)
			return
		}
		on = req.On
	}
	if strings.ContainsAny(action, "/.") || len(action) > 32 {
		writeJSONError(w, http.StatusNotFound, "no such button")
		return
	}
	s.touch()
	state, err := menu.Act(strings.ToLower(action), on)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.HasPrefix(err.Error(), "no such button") {
			status = http.StatusNotFound
		}
		writeJSONError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": message})
}
