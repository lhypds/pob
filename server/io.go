package server

import (
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// The IO page: where this instance's frame comes from and where its clicks go —
//
//	http://192.168.1.40:8033/pb-a703/io
//
// local (the window), another Pob, or a camera and a pico-hid board. It is a
// web page rather than a dialog in each shell because the camera half needs a
// picture with corners to drag on it, and that is one page on three platforms
// rather than three dialogs. The toolbar's IO button opens it.
//
//	GET  /pb-a703/io                 the page
//	GET  /pb-a703/io/config          {"config": …, "state": …}
//	POST /pb-a703/io/config          the config, as JSON; answers like the GET
//	GET  /pb-a703/io/raw?w=640       the camera picture before straightening, JPEG
//	GET  /pb-a703/io/devices         the cameras this machine has
//	POST /pb-a703/io/detect          a guess at the screen's corners in the raw picture
//	POST /pb-a703/io/probe           {"url": …}: does a Pob answer there, and which

//go:embed public/io.html
var ioPage []byte

// IOControl is the instance's IO, as the page edits it. Config and State are
// whatever JSON the instance keeps; the server passes them through.
type IOControl interface {
	ConfigJSON() any
	StateJSON() any
	SetConfigJSON(data []byte) error
	RawFrame(maxWidth, quality int) (jpeg []byte, sourceWidth, sourceHeight int, err error)
	Devices() (any, error)
	Detect() (any, error)
	Probe(url string) (any, error)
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

func (s *Server) serveIO(w http.ResponseWriter, r *http.Request, rest string) {
	what := strings.Trim(rest, "/")
	if what == "" {
		serveAsset(w, r, "text/html; charset=utf-8", ioPage)
		return
	}
	ctl := s.currentIO()
	if ctl == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "this server has no IO to set")
		return
	}
	answer := func() {
		writeJSON(w, http.StatusOK, map[string]any{"config": ctl.ConfigJSON(), "state": ctl.StateJSON()})
	}
	switch what {
	case "config":
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			answer()
		case http.MethodPost, http.MethodPut:
			body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, "cannot read the body")
				return
			}
			if err := ctl.SetConfigJSON(body); err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
			answer()
		default:
			w.Header().Set("Allow", "GET, POST")
			writeJSONError(w, http.StatusMethodNotAllowed, "GET or POST")
		}
	case "raw":
		if !isRead(r) {
			w.Header().Set("Allow", "GET")
			writeJSONError(w, http.StatusMethodNotAllowed, "GET")
			return
		}
		query := r.URL.Query()
		width := clampParam(query.Get("w"), 1, maxFrameWidth)
		quality := clampParam(query.Get("q"), 1, 100)
		if quality == 0 {
			quality = defaultQuality
		}
		data, sw, sh, err := ctl.RawFrame(width, quality)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		if sw > 0 && sh > 0 {
			w.Header().Set("X-Pob-Source-Width", strconv.Itoa(sw))
			w.Header().Set("X-Pob-Source-Height", strconv.Itoa(sh))
		}
		_, _ = w.Write(data)
	case "devices":
		list, err := ctl.Devices()
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		if list == nil {
			list = []any{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"devices": list})
	case "detect":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeJSONError(w, http.StatusMethodNotAllowed, "POST")
			return
		}
		corners, err := ctl.Detect()
		if err != nil {
			writeJSONError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"corners": corners})
	case "probe":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeJSONError(w, http.StatusMethodNotAllowed, "POST")
			return
		}
		var req struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil || req.URL == "" {
			writeJSONError(w, http.StatusBadRequest, `the body is {"url": "http://<machine>:8033/pb-xxxx"}`)
			return
		}
		found, err := ctl.Probe(req.URL)
		if err != nil {
			writeJSONError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, found)
	default:
		http.NotFound(w, r)
	}
}
