// Package server is the Pob server: the HTTP surface a machine running Pob
// answers on, reachable at
//
//	http://192.168.1.40:8033/pb-a703
//
// The API is the pico-hid board's, so its clients work against Pob unchanged:
// the commands POSTed here are translated in command.go into the same cursor
// and keyboard calls the MCP server makes. A GET at the same address answers
// with what the machine looks like right now, as a PNG.
//
// Three pages in public/ ride along, served from the same address so a phone on
// the network needs nothing installed: control.html at /control — a text
// field, a keyboard-mirror button and a trackpad, the API's own client —
// view.html at /view, which shows that PNG and turns a click on it back into
// a command, and index.html at the bare root, which says what is running here
// and where to find it (see router.go).
//
// The server starts with the instance, on the port in settings.json — the same
// on every machine unless someone changes it, so the address can be typed from
// memory. The instance id is kept in the path so an address that names it
// stays valid, but the bare root is the same server: there is one instance to
// reach (see router.go).
package server

import (
	_ "embed"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultPort is where Pob is reached. Port 80 would let the address be typed
// without one, but binding it needs root on macOS and Linux, which a desktop
// app has no business asking for.
const DefaultPort = 8033

// How often the /view page refetches the picture, in frames per second, and
// the range a setting is allowed to name. The page reads the number off
// /status rather than offering a control for it — see Config.ViewFPS. The
// ceiling is where a screen capture stops keeping up on any machine worth
// pointing this at; the floor is a frame every ten seconds, which is still a
// live picture and not a stopped one.
const (
	DefaultViewFPS = 5.0
	MinViewFPS     = 0.1
	MaxViewFPS     = 30.0
)

// idleAfter is how long the API must be quiet before the virtual cursor is
// allowed to go back into hiding. Long enough that putting the phone down
// mid-task doesn't lose sight of the cursor, short enough that a forgotten
// open tab doesn't pin it on screen for the rest of the session.
const idleAfter = 90 * time.Second

// maxBody caps a command body. The longest legitimate one is a paste into the
// text field; a megabyte of it is already far past what anyone types.
const maxBody = 1 << 20

// The pages are the server's own clients, kept in their own directory because
// they are the one part of this package that isn't Go — and built into the
// binary, so serving them needs nothing on disk.
//
//go:embed public/index.html
var indexPage []byte

//go:embed public/control.html
var controlPage []byte

//go:embed public/view.html
var viewPage []byte

// The one thing the pages share: the send queue, the text field and the
// keyboard mirror. Both pages drive the machine the same way, and being the
// same code is the only thing that keeps it that way.
//
//go:embed public/pob.js
var script []byte

// ViewPage and Script hand the view page and its script to `pob vm viewer`,
// which serves them from a proxy of its own in front of several machines at
// once — the same page, so driving many looks and works like driving one.
func ViewPage() []byte { return viewPage }
func Script() []byte   { return script }

type Server struct {
	instance string
	ctl      *controller
	target   Target
	logf     func(string, ...any)

	mu      sync.Mutex
	running bool
	port    int
	server  *http.Server
	active  bool
	idle    *time.Timer
	status  func() Status

	// The live video stream, nil while it is off — see stream.go.
	stream   *stream
	onStream func(streaming bool, url string, err error)

	// The toolbar, for the menu page (menu.go), and the instance's IO, for
	// knowing whose frame this is (io.go). Nil until the instance hands them
	// in; a test server has neither.
	menu Menu
	io   IOControl
}

// New prepares the server. instance is the instance id, which is also a path
// it answers on: "pb-a703" serves at "/pb-a703" as well as at "/". Nothing is
// bound until Start.
func New(instance string, target Target, logf func(string, ...any)) *Server {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &Server{
		instance: instance,
		ctl:      newController(target, logf),
		target:   target,
		logf:     logf,
	}
}

// Start binds the port and serves. Starting an already-running server is a
// no-op. A port already in use is returned as an error rather than worked
// around: only one instance runs, so something else has it, and quietly
// serving nowhere would be worse than saying so.
//
// The listener is on every interface on purpose — a remote control only
// reachable from the machine it drives would have no point — so anyone on the
// same network who knows the address can move this machine's pointer and type
// on it. That is the same bargain the pico-hid board makes, and the reason
// "server" is a setting that can be turned off.
func (s *Server) Start(port int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil
	}
	if port <= 0 {
		port = DefaultPort
	}

	listener, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return err
	}
	s.port = port
	s.running = true
	s.server = &http.Server{Handler: http.HandlerFunc(s.route)}
	go func(server *http.Server) {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			s.logf("Server: listener failed: %v", err)
		}
	}(s.server)

	// Log the bare server root, which is the index a person opens. The
	// instance-qualified operation routes remain available and URLs() keeps
	// advertising them to API clients.
	s.logf("Server: serving at %s", strings.Join(s.rootURLsLocked(), " "))
	return nil
}

// Stop closes the listener and frees the port, and takes the stream down with
// it, since that is where its players were reaching it.
func (s *Server) Stop() {
	s.StopStream()
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	server, idle := s.server, s.idle
	s.server, s.idle = nil, nil
	wasActive := s.active
	s.active = false
	s.mu.Unlock()

	if idle != nil {
		idle.Stop()
	}
	if wasActive {
		s.target.SetRemoteActive(false)
	}
	if server != nil {
		_ = server.Close()
	}
}

// Running reports whether the server is serving.
func (s *Server) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Port is the port Pob is reached through.
func (s *Server) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

// URL is the address to open, or "" when the server isn't running. Where the
// machine has more than one address, this is the first of them — see URLs.
func (s *Server) URL() string {
	if urls := s.URLs(); len(urls) > 0 {
		return urls[0]
	}
	return ""
}

// URLs is every address the server can be reached at: one per network the
// machine is on. Each names the instance in the path — the bare root is the
// same server, but an address that says which machine it drives is the one
// worth writing down, and it is what Pob Keyboard is given.
func (s *Server) URLs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.urlsLocked()
}

func (s *Server) urlsLocked() []string {
	if !s.running {
		return nil
	}
	var urls []string
	for _, ip := range Addresses() {
		urls = append(urls, fmt.Sprintf("http://%s/%s",
			net.JoinHostPort(ip.String(), strconv.Itoa(s.port)), s.instance))
	}
	return urls
}

func (s *Server) rootURLsLocked() []string {
	if !s.running {
		return nil
	}
	var urls []string
	for _, ip := range Addresses() {
		urls = append(urls, fmt.Sprintf("http://%s/",
			net.JoinHostPort(ip.String(), strconv.Itoa(s.port))))
	}
	return urls
}

// touch marks the server as being driven, which keeps the virtual cursor
// visible while it is and lets it fade back out once the commands stop.
func (s *Server) touch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return
	}
	if !s.active {
		s.active = true
		s.target.SetRemoteActive(true)
	}
	if s.idle == nil {
		s.idle = time.AfterFunc(idleAfter, s.goIdle)
		return
	}
	s.idle.Reset(idleAfter)
}

func (s *Server) goIdle() {
	s.mu.Lock()
	if !s.active {
		s.mu.Unlock()
		return
	}
	s.active = false
	s.mu.Unlock()
	s.target.SetRemoteActive(false)
}
