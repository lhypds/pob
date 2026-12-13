// Package ctlserver exposes a small localhost HTTP control API so the `pob`
// CLI can drive a running instance. Unlike the MCP and Pob servers, which sit
// on a port that is written down and typed again, this one takes an ephemeral
// 127.0.0.1 port and advertises itself by writing its pid and port into
// <instance>/instance.json, which the CLI reads to discover live instances.
// Endpoints:
//
//	GET  /status           — instance id, executing/recording state, MCP and Pob server state
//	GET  /mcp              — MCP server info (running, port, url, tools)
//	GET  /server           — Pob server info (running, port, url)
//	POST /mcp/start        — start the MCP server; optional body {"port": 8032}
//	                         moves a running one to that port
//	POST /mcp/stop         — stop the MCP server
//	POST /run/macro        — run src/main.macro.psl; optional body
//	                         {"file": "/abs/path.macro.psl"} runs that file instead
//	POST /run/stop         — stop the running session
//	POST /screenshot       — capture and save a screenshot, returns its path
//	POST /cursor/reset     — send the virtual cursor back to its home corner
//	POST /window/lock      — {"locked": true|false}: hold the window's size, or let go
//	POST /window/clickthrough — {"enabled": true|false}: pass clicks through, or don't
//	POST /record           — {"recording": true|false}: record the user's actions into
//	                         the macro, or stop recording
//	POST /tool             — {"name": "click", "arguments": {"x": 640, "y": 400}}: run one
//	                         of the MCP server's tools — look, point, type — and answer
//	                         with its text and, for a screenshot, the picture
package ctlserver

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pob/core/internal/agent"
	"pob/core/internal/applog"
	"pob/core/internal/bridge"
	"pob/core/internal/config"
	"pob/core/internal/mcpserver"
	"pob/core/internal/pobio"
	"pob/core/internal/psl"
	"pob/core/internal/storage"
	"pob/server"
)

type Server struct {
	cfg    *config.Config
	store  *storage.Storage
	runner *agent.Runner
	mcp    *mcpserver.Server
	pob    *server.Server
	br     *bridge.Bridge
	psl    psl.Compiler
	io     *pobio.Manager

	server *http.Server
	port   int

	// Whether the CLI is driving the machine, and the timer that decides it has
	// stopped — see touch.
	driveMu sync.Mutex
	driving bool
	idle    *time.Timer
}

// idleAfter is how long the tools must go uncalled before the virtual cursor is
// let go again. The Pob server waits as long, for the same reason: the gaps
// between an agent's actions are as long as it takes to read a screenshot.
const idleAfter = 90 * time.Second

func New(cfg *config.Config, store *storage.Storage, runner *agent.Runner, mcp *mcpserver.Server, pob *server.Server, br *bridge.Bridge, compiler psl.Compiler) *Server {
	return &Server{cfg: cfg, store: store, runner: runner, mcp: mcp, pob: pob, br: br, psl: compiler}
}

// Start binds an ephemeral localhost port, advertises it in instance.json and
// serves in a background goroutine.
func (s *Server) Start() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/status", s.handleStatus)
	mux.HandleFunc("/mcp", s.handleMCPInfo)
	mux.HandleFunc("/mcp/start", s.handleMCPStart)
	mux.HandleFunc("/mcp/stop", s.handleMCPStop)
	mux.HandleFunc("/server", s.handleServerInfo)
	mux.HandleFunc("/run/macro", s.handleRunMacro)
	mux.HandleFunc("/run/stop", s.handleRunStop)
	mux.HandleFunc("/screenshot", s.handleScreenshot)
	mux.HandleFunc("/cursor/reset", s.handleCursorReset)
	mux.HandleFunc("/window/lock", s.handleWindowLock)
	mux.HandleFunc("/window/clickthrough", s.handleClickThrough)
	mux.HandleFunc("/record", s.handleRecord)
	mux.HandleFunc("/stream", s.handleStream)
	mux.HandleFunc("/tool", s.handleTool)
	mux.HandleFunc("/io", s.handleIO)
	mux.HandleFunc("/io/open", s.handleIOOpen)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		applog.Errorf("CtlServer: listen failed: %v", err)
		return err
	}
	s.port = listener.Addr().(*net.TCPAddr).Port

	s.store.WriteControl(os.Getpid(), s.port)

	s.server = &http.Server{Handler: mux}
	go func() {
		applog.Logf("CtlServer: listening on port %d", s.port)
		if err := s.server.Serve(listener); err != nil && err != http.ErrServerClosed {
			applog.Errorf("CtlServer: listener failed: %v", err)
		}
	}()
	return nil
}

// Stop closes the listener and clears the advertised port so the instance
// stops advertising itself.
func (s *Server) Stop() {
	s.store.ClearControl()
	if s.server != nil {
		_ = s.server.Close()
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": message})
}

func requirePost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return false
	}
	return true
}

// requireBool reads the one boolean a state endpoint takes out of the body,
// and answers the caller itself when it is not there.
//
// Required rather than defaulted to false: every one of these switches
// something off when it is false, so a body that says nothing — a field
// misspelled, a caller that sent none — would unlock the window or stop a
// recording in answer to a request that asked for neither.
func requireBool(w http.ResponseWriter, r *http.Request, field string) (bool, bool) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("expected a JSON body carrying %q: %v", field, err))
		return false, false
	}
	value, ok := body[field].(bool)
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("%q is required, and is true or false", field))
		return false, false
	}
	return value, true
}

// mcpInfo describes the MCP server. A stopped one — "mcp": false, or a port
// that would not bind — still reports the address it would take, which is the
// one in settings.json and the one a client's config already names.
//
// "urls" is every address it answers on and "host" the interface it is bound
// to, since a client on another machine connects or does not entirely on that:
// a loopback bind is not a server it can reach, and nothing else about the
// server says so.
func (s *Server) mcpInfo() map[string]any {
	port := s.mcp.Port()
	if port == 0 {
		port = s.cfg.MCPPort()
	}
	host := s.mcp.Host()
	if host == "" {
		host = s.cfg.MCPHost()
	}
	urls := mcpserver.URLsFor(host, port)
	return map[string]any{
		"running": s.mcp.Running(),
		"host":    host,
		"port":    port,
		// The first one is loopback whenever loopback works, and it is what the
		// agent CLIs on this machine are registered with: an address that keeps
		// working when the machine changes network.
		"url":   urls[0],
		"urls":  urls,
		"tools": mcpserver.ToolNames(),
	}
}

// pobServerInfo describes the Pob server — the API and the web UI it hosts. A
// stopped server still reports the port it would take, which is the one in
// settings.json. "urls" is one address per network the machine is on, since
// which of them is reachable depends on where the phone is.
func (s *Server) pobServerInfo() map[string]any {
	port := s.pob.Port()
	if port == 0 {
		port = s.cfg.ServerPort()
	}
	return map[string]any{
		"running": s.pob.Running(),
		"port":    port,
		"url":     s.pob.URL(),
		"urls":    s.pob.URLs(),
	}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	status := map[string]any{
		"instance":  s.store.InstanceID(),
		"pid":       os.Getpid(),
		"root":      s.cfg.Root,
		"executing": s.runner.Running(),
		"session":   s.runner.CurrentSession(),
		"recording": s.runner.Recording(),
		"psl":       s.psl.Describe(),
		"mcp":       s.mcpInfo(),
		"server":    s.pobServerInfo(),
		"stream":    s.streamInfo(),
	}
	if s.io != nil {
		status["io"] = s.io.State()
	}
	writeJSON(w, http.StatusOK, status)
}

// SetIO hands the control server the instance's IO, for `pob io`.
func (s *Server) SetIO(io *pobio.Manager) { s.io = io }

// handleIO is `pob io`: GET says where the frame comes from and the clicks go,
// POST sets it — the whole config as JSON, the way the IO page sends it, or
// the short forms the CLI types: {"mode": "local"}, or {"mode": "pob", "pob":
// {"url": …}}. The answer is the state afterwards.
func (s *Server) handleIO(w http.ResponseWriter, r *http.Request) {
	if s.io == nil {
		writeError(w, http.StatusServiceUnavailable, "this instance has no IO")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]any{"config": s.io.Config(), "state": s.io.State()})
		return
	}
	if !requirePost(w, r) {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		writeError(w, http.StatusBadRequest, "cannot read the body")
		return
	}
	if err := s.io.SetJSON(body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	applog.Logf("CtlServer: IO set to %s", s.io.State().Mode)
	writeJSON(w, http.StatusOK, map[string]any{"config": s.io.Config(), "state": s.io.State()})
}

// handleIOOpen is the toolbar's IO button for the CLI: it puts up the IO dialog
// in the instance's window, which is where a camera is calibrated.
func (s *Server) handleIOOpen(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	if err := s.br.OpenUI("io"); err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

// streamInfo is the live video stream: whether it is up, and the addresses a
// player opens while it is.
func (s *Server) streamInfo() map[string]any {
	return map[string]any{
		"streaming": s.pob.Streaming(),
		"url":       s.pob.StreamURL(),
		"urls":      s.pob.StreamURLs(),
	}
}

// handleStream is the toolbar's Stream button for the CLI: GET says how the
// stream stands, POST {"streaming": true|false} starts or stops it. Unlike the
// button, a stream that cannot start is answered here, with why, rather than
// put up on the screen as an alert for nobody.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, s.streamInfo())
		return
	}
	if !requirePost(w, r) {
		return
	}
	streaming, ok := requireBool(w, r, "streaming")
	if !ok {
		return
	}
	if !streaming {
		s.pob.StopStream()
		applog.Logf("CtlServer: stream stopped")
		writeJSON(w, http.StatusOK, s.streamInfo())
		return
	}
	if _, err := s.pob.StartStream(s.cfg.StreamConfig()); err != nil {
		writeError(w, http.StatusInternalServerError, "stream could not start: "+err.Error())
		return
	}
	applog.Logf("CtlServer: stream started")
	writeJSON(w, http.StatusOK, s.streamInfo())
}

func (s *Server) handleServerInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.pobServerInfo())
}

func (s *Server) handleMCPInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.mcpInfo())
}

func (s *Server) handleMCPStart(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	var body struct {
		Port int `json:"port"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	// No port asked for means the settings one — the port the server is
	// already on, so `pob mcp start` on a running instance registers the
	// address with the agent CLIs and leaves the server where it is.
	port := body.Port
	if port <= 0 {
		port = s.cfg.MCPPort()
	}
	if err := s.mcp.Start(s.cfg.MCPHost(), port); err != nil {
		writeError(w, http.StatusConflict, fmt.Sprintf("MCP server failed to start: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, s.mcpInfo())
}

func (s *Server) handleMCPStop(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	s.mcp.Stop()
	writeJSON(w, http.StatusOK, s.mcpInfo())
}

// handleRunMacro replays the instance's own src/main.macro.psl, or the file the
// body names — what `pob start --macropsl` sends.
//
// Both things wrong with that path are answered here rather than left to the
// run. The caller is still on the terminal at this point and a mistyped path is
// its own to fix; found at the replay instead, the answer would be a dialog on
// whichever screen the app is on, and a 200 already printed saying the session
// started.
func (s *Server) handleRunMacro(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	var body struct {
		File string `json:"file"`
	}
	// An empty body is the whole of the old request and still means the
	// instance's own macro, so a decode that finds nothing is not an error.
	_ = json.NewDecoder(r.Body).Decode(&body)
	file := strings.TrimSpace(body.File)

	if file != "" {
		// Absolute, because the caller and the core are two processes in two
		// working directories: the core is started by the app and runs wherever
		// the app was started from, so a relative path resolved here would name a
		// file relative to somewhere nobody typed it. The CLI resolves it against
		// the directory it was typed in, which is the one that was meant.
		if !filepath.IsAbs(file) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf(
				"%s is not an absolute path — the caller resolves the macro file, since the core runs in a different directory", file))
			return
		}
		info, err := os.Stat(file)
		if err != nil {
			writeError(w, http.StatusNotFound, fmt.Sprintf("cannot read %s: %v", file, err))
			return
		}
		if info.IsDir() {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("%s is a directory, not a PSL file", file))
			return
		}
	}

	if !s.runner.RunMacroFile(file) {
		writeError(w, http.StatusConflict, "a session is already running")
		return
	}
	started := config.MainMacroName
	if file != "" {
		started = file
	}
	applog.Logf("CtlServer: macro session started (%s)", started)
	writeJSON(w, http.StatusOK, map[string]any{"started": true})
}

func (s *Server) handleRunStop(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	s.runner.Stop()
	writeJSON(w, http.StatusOK, map[string]any{"stopped": true})
}

func (s *Server) handleScreenshot(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	if s.runner.Running() {
		writeError(w, http.StatusConflict, "a session is running — it owns the capture pipeline")
		return
	}
	s.br.FlashScreenshot()
	png, err := s.br.CaptureScreenshot(true, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "screenshot capture failed: "+err.Error())
		return
	}
	path := s.store.SaveUserScreenshot(png)
	writeJSON(w, http.StatusOK, map[string]any{"path": path})
}

// handleCursorReset sends the virtual cursor back to the corner every replay
// starts from — the toolbar's reset button.
//
// Refused while a session runs, like the screenshot above and for the same
// reason: the run is driving the cursor, and moving it from underneath aims
// the next click at whatever happens to be there. `pob reset` stops the run
// first, which is what makes the pair a single command worth having.
func (s *Server) handleCursorReset(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	if s.runner.Running() {
		writeError(w, http.StatusConflict, "a session is running — it is driving the cursor")
		return
	}
	pos, err := s.br.ResetCursor()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the cursor could not be reset: "+err.Error())
		return
	}
	applog.Logf("CtlServer: cursor reset to %d, %d", pos.X, pos.Y)
	writeJSON(w, http.StatusOK, map[string]any{"x": pos.X, "y": pos.Y})
}

func (s *Server) handleWindowLock(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	locked, ok := requireBool(w, r, "locked")
	if !ok {
		return
	}
	if err := s.br.SetWindowLock(locked); err != nil {
		writeError(w, http.StatusInternalServerError, "the window lock could not be set: "+err.Error())
		return
	}
	applog.Logf("CtlServer: window %s", pick(locked, "locked", "unlocked"))
	writeJSON(w, http.StatusOK, map[string]any{"locked": locked})
}

func (s *Server) handleClickThrough(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	enabled, ok := requireBool(w, r, "enabled")
	if !ok {
		return
	}
	if err := s.br.SetClickThrough(enabled); err != nil {
		writeError(w, http.StatusInternalServerError, "click-through could not be set: "+err.Error())
		return
	}
	applog.Logf("CtlServer: click-through %s", pick(enabled, "on", "off"))
	writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled})
}

// handleRecord starts or stops the recording of the user's own actions into
// the instance's macro.
//
// What comes back is what was asked for rather than what the runner now says:
// it is the shell that records, and it is the shell that will tell the core it
// has started, on the recording.changed line — a notification that is on its
// way here while this response is being written. /status is where the answer
// after the fact is read.
func (s *Server) handleRecord(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	recording, ok := requireBool(w, r, "recording")
	if !ok {
		return
	}
	if err := s.br.SetRecording(recording); err != nil {
		writeError(w, http.StatusInternalServerError, "recording could not be set: "+err.Error())
		return
	}
	applog.Logf("CtlServer: recording %s", pick(recording, "started", "stopped"))
	writeJSON(w, http.StatusOK, map[string]any{"recording": recording})
}

// handleTool runs one of the MCP server's tools for the CLI: `pob view`,
// `pob click`, `pob type` and the rest.
//
// The tools are called where they already live rather than written again here,
// so the terminal and an MCP client share one grid — the pixels of the last
// screenshot — and one account of what a click or a key is. Refused while a
// session runs, like the screenshot and the reset above: the run is driving the
// cursor, and a click from the side lands wherever the run had got to.
func (s *Server) handleTool(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	var body struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
		writeError(w, http.StatusBadRequest, `expected a JSON body naming the tool: {"name": "click", "arguments": {…}}`)
		return
	}
	if s.runner.Running() {
		writeError(w, http.StatusConflict, "a session is running — it is driving the cursor")
		return
	}
	s.touch()
	text, image, err := s.mcp.Call(body.Name, body.Arguments)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	result := map[string]any{"text": text}
	if image != nil {
		result["image"] = base64.StdEncoding.EncodeToString(image)
	}
	writeJSON(w, http.StatusOK, result)
}

// touch keeps the virtual cursor on screen while the CLI is driving, and lets
// it go once the commands stop — a move nobody can see looks like nothing
// happened. A command is a process that has exited by the time the next one is
// typed, so there is no connection to watch the way there is for an MCP client;
// quiet is the only sign that whoever it was has finished.
func (s *Server) touch() {
	s.driveMu.Lock()
	defer s.driveMu.Unlock()
	if !s.driving {
		s.driving = true
		s.br.NotifyRemoteControl("cli", true)
	}
	if s.idle == nil {
		s.idle = time.AfterFunc(idleAfter, func() {
			s.driveMu.Lock()
			s.driving = false
			s.driveMu.Unlock()
			s.br.NotifyRemoteControl("cli", false)
		})
		return
	}
	s.idle.Reset(idleAfter)
}

// pick is the two-word ternary the log lines above want.
func pick(cond bool, yes, no string) string {
	if cond {
		return yes
	}
	return no
}
