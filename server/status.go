package server

import (
	"encoding/json"
	"net/http"
)

// Status is what the index page shows — the same facts `pob status` prints.
// The server knows its own address and nothing else about the instance behind
// it, so the rest is handed in from where it is known (see SetStatus).
//
// It goes out on the open port along with everything else here, which is worth
// knowing before adding to it: whoever can read this can already type on the
// machine, but that is a reason to keep the list to what is useful, not a
// reason to stop caring.
type Status struct {
	Instance string `json:"instance"`
	Root     string `json:"root"`
	// PSL is where the psl compiler was found, or that it was not. It is the
	// one thing an instance needs set up that nothing else on this page would
	// show, and a macro with an AI slot in it will not run without it.
	PSL       string `json:"psl"`
	Executing bool   `json:"executing"`
	Session   string `json:"session"`
	Recording bool   `json:"recording"`
	// Lock is the lock every Pob instance on the machine shares, since they
	// share its pointer and keyboard: "held" when this instance has it, who
	// does when another has — or "the user", while the person at the machine
	// is using it — and empty when it is free.
	Lock string `json:"lock,omitempty"`
	// MCP is every address the MCP server answers on while it runs, empty when
	// it is stopped. More than one when it is bound to every interface, which
	// is also the case where this page is the thing that says so.
	MCP []string `json:"mcp"`

	// ViewFPS is the rate the /view page runs at, from settings.json. The page
	// has no control for it, so this is the only place it is told.
	ViewFPS float64 `json:"view_fps"`

	// UI is the toolbar's state as the shell last reported it — locked,
	// click-through, fullscreen, menu hidden, targeting, cropping — which the
	// menu page draws its buttons from. Nil from an instance with no shell.
	UI map[string]any `json:"ui,omitempty"`
	// IO is where the frame comes from and the clicks go: the mode, what it is
	// connected to, the frame's size. See the IO page.
	IO any `json:"io,omitempty"`

	// Filled in by the server itself, whatever the instance reports.
	Port int      `json:"port"`
	URLs []string `json:"urls"`
	// Stream is every address the live video answers on while it runs,
	// empty while it is off.
	Stream []string `json:"stream"`
}

// SetStatus hands the server a way to ask what the instance is doing. Until it
// is called the index page shows only what the server knows about itself,
// which is what a test — an instance with nothing behind it — gets.
func (s *Server) SetStatus(status func() Status) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

func (s *Server) serveStatus(w http.ResponseWriter, r *http.Request) {
	if !isRead(r) {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	s.mu.Lock()
	ask := s.status
	s.mu.Unlock()

	var status Status
	if ask != nil {
		status = ask()
	}
	// The server's own facts are the server's to report — and the instance id
	// is one of them, since the server was told it at birth.
	status.Instance = s.instance
	status.Port = s.Port()
	status.URLs = s.URLs()
	status.Stream = s.StreamURLs()
	// An instance that reports no rate — a test, or an older shell — still has
	// to leave the page with a number it can run at.
	if status.ViewFPS <= 0 {
		status.ViewFPS = DefaultViewFPS
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(status)
}
