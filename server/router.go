package server

import (
	"io"
	"net/http"
	"strconv"
	"strings"
)

// One instance runs behind one port, so the port is the machine and nothing in
// the path has to say which one:
//
//	http://192.168.1.40:8033
//
// What a person opens sits at the top, and what a program calls sits under
// /api — two things that are told apart by looking at the address:
//
//	GET  /                    the index: what is running here, and where to go
//	GET  /control             drive it: text field, keyboard mirror, trackpad
//	GET  /view                watch it, and click straight on it
//	GET  /menu                the toolbar, as a page
//	GET  /live.ts             the live video, while the stream is on
//
//	GET  /api/screen          what the machine looks like right now, as a PNG
//	POST /api/control         one command: typing, keycode, mouse
//	GET  /api/status          the instance's state, as JSON
//	POST /api/menu/<action>   press a toolbar button
//	GET  /api/files           what is in one of the instance's folders
//	GET  /api/file            one of its files; PUT replaces it
//
// The picture is under /api and never at a page's address: the shortest thing
// to type on the network answers with the index, not with someone's screen.

const apiPrefix = "/api/"

func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, apiPrefix) {
		s.routeAPI(w, r, strings.TrimPrefix(path, apiPrefix))
		return
	}
	// A page is the same page with a slash after it.
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	switch path {
	case "/":
		serveAsset(w, r, "text/html; charset=utf-8", indexPage)
	case "/control":
		serveAsset(w, r, "text/html; charset=utf-8", controlPage)
	case "/view":
		serveAsset(w, r, "text/html; charset=utf-8", viewPage)
	case "/menu":
		serveAsset(w, r, "text/html; charset=utf-8", menuPage)
	case "/pob.js":
		serveAsset(w, r, "text/javascript; charset=utf-8", script)
	case "/" + streamPath:
		// The live video, for VLC and the like — see stream.go.
		s.serveStream(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) routeAPI(w http.ResponseWriter, r *http.Request, name string) {
	name = strings.TrimSuffix(name, "/")
	switch {
	case name == "screen":
		s.serveFrame(w, r)
	case name == "control":
		s.serveCommand(w, r)
	case name == "status":
		s.serveStatus(w, r)
	case strings.HasPrefix(name, "menu/"):
		s.serveMenu(w, r, strings.TrimPrefix(name, "menu/"))
	case name == "files":
		s.serveFiles(w, r)
	case name == "file":
		s.serveFile(w, r)
	default:
		http.NotFound(w, r)
	}
}

// isRead reports whether the request only wants to look. HEAD is the same
// answer without the body, which net/http drops on the way out.
func isRead(r *http.Request) bool {
	return r.Method == http.MethodGet || r.Method == http.MethodHead
}

func serveAsset(w http.ResponseWriter, r *http.Request, contentType string, body []byte) {
	if !isRead(r) {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", contentType)
	// The pages are built into this binary, so a cached copy from an older
	// version would be a page talking to a server that has moved on. They are
	// a few kilobytes over a LAN; re-fetching them costs nothing.
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

// Frames are answered to order, through the query string:
//
//	?format=jpeg&w=1280&q=70
//
// with no parameters meaning what it has always meant — a full-size PNG. That
// default is the documented API and the agent's own capture, and it stays
// exactly as it was; the parameters are for the view page, which wants
// something else entirely. It is watching, not reading: a picture no bigger
// than the box it is drawn in, encoded as cheaply as still looks like the
// screen, as often as the machine can manage. Same address, same frame, told
// what it is for.
const (
	defaultQuality = 70   // JPEG; past ~80 the bytes climb faster than the picture improves
	maxFrameWidth  = 4096 // a shrink is the point; asking to grow one is not
)

// serveFrame answers with what the machine looks like right now.
func (s *Server) serveFrame(w http.ResponseWriter, r *http.Request) {
	if !isRead(r) {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	query := r.URL.Query()

	format := "png"
	contentType := "image/png"
	switch strings.ToLower(query.Get("format")) {
	case "", "png":
	case "jpeg", "jpg":
		format = "jpeg"
		contentType = "image/jpeg"
	default:
		http.Error(w, "unknown format: png or jpeg", http.StatusBadRequest)
		return
	}

	width := clampParam(query.Get("w"), 1, maxFrameWidth)
	quality := clampParam(query.Get("q"), 1, 100)
	if format == "jpeg" && quality == 0 {
		quality = defaultQuality
	}

	// A frame asked for by another instance's IO, which is reading this
	// machine as its own: fine, unless this machine's own frame is in turn
	// read from a remote, in which case the two are looking at each other —
	// a Pob pointed at a Pob pointed back — and the second hop is where to
	// say so rather than fetch in a circle.
	if r.Header.Get("X-Pob-IO") != "" && s.frameIsRemote() {
		http.Error(w, "this instance's frame is itself a remote one — two Pobs pointed at each other", http.StatusLoopDetected)
		return
	}
	// No touch() here on purpose: watching is not driving. Counting it would
	// keep the virtual cursor pinned on screen for as long as a tab is left
	// open — and at a watchable frame rate, permanently.
	shot, sourceW, sourceH, err := s.target.CaptureView(format, width, quality)
	if err != nil {
		s.logf("Server: cannot capture the view: %v", err)
		http.Error(w, "cannot capture the view", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", contentType)
	// Every frame is a moment that has passed; a cached one is the whole point
	// of asking missed.
	w.Header().Set("Cache-Control", "no-store")
	// How big the frame would have been unshrunk, which is the only way a
	// client can turn a click on it back into a position on the machine. Sent
	// on every frame rather than looked up once: the window is resizable, so
	// the answer changes underneath a page that is already open.
	if sourceW > 0 && sourceH > 0 {
		w.Header().Set("X-Pob-Source-Width", strconv.Itoa(sourceW))
		w.Header().Set("X-Pob-Source-Height", strconv.Itoa(sourceH))
	}
	_, _ = w.Write(shot)
}

// clampParam reads a whole-number query parameter, answering 0 — "not asked
// for" — for anything missing or unreadable. A number out of range is pulled
// into it rather than refused: these are hints about what to send back, and
// failing a whole frame over one would be a strange way to treat them.
func clampParam(raw string, low, high int) int {
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0
	}
	if n < low {
		return low
	}
	if n > high {
		return high
	}
	return n
}

func (s *Server) serveCommand(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed — POST a command", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		http.Error(w, "cannot read command", http.StatusBadRequest)
		return
	}
	s.touch()
	// Run before answering: the reply is what tells the client the command
	// landed, and it is what paces the next one — which is how the commands
	// stay in the order they were made.
	s.ctl.run(strings.TrimRight(string(body), "\r\n"))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "OK")
}
