package server

import "encoding/json"

// The instance's IO as the server sees it: only what its state is.
//
// Where the frame comes from and the clicks go is set on the machine itself —
// the toolbar's IO button opens a dialog in the window — and from a terminal
// with `pob io`. The server serves no page for it and takes no setting of it;
// what it needs to know is whether the frame it is handing out is somebody
// else's, so a Pob pointed at a Pob pointed back is refused rather than served
// as a frame of a frame (see serveFrame).
type IOControl interface {
	StateJSON() any
}

// SetIO hands the server the instance's IO.
func (s *Server) SetIO(io IOControl) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.io = io
}

func (s *Server) currentIO() IOControl {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.io
}

// frameIsRemote reports whether this instance's own frame comes from a remote
// — read off the IO's state, which carries "active" for exactly that.
func (s *Server) frameIsRemote() bool {
	ctl := s.currentIO()
	if ctl == nil {
		return false
	}
	data, err := json.Marshal(ctl.StateJSON())
	if err != nil {
		return false
	}
	var state struct {
		Active bool `json:"active"`
	}
	_ = json.Unmarshal(data, &state)
	return state.Active
}
