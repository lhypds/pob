package server

// The stream: what the Pob window frames, as live H.264 video any number of
// players can open at once —
//
//	http://192.168.1.40:8033/pb-a703/live.ts
//
// pasted into VLC's "Open Network Stream". The /view page is a picture
// refetched a few times a second, which is what a browser can show without
// help; this is the same frame at a real frame rate, for a player that is
// built to keep up with one.
//
// It is made out of what the server already has. The frames are the view's
// own (Target.CaptureView: the content area, the virtual cursor drawn in), so
// it shows exactly what Pob frames — on every shell, with no capture code of
// its own — and ffmpeg turns them into an MPEG-TS stream:
//
//	CaptureView (JPEG) ──▶ ffmpeg stdin ──▶ H.264 / MPEG-TS ──▶ fan-out ──▶ players
//
// The fan-out is the one in the screener script it came from: every player
// starts on a keyframe, with the stream's PAT and PMT in front, and one that
// falls more than maxLag behind skips to the next keyframe rather than
// watching the past at ever-growing latency. Players come and go as they like;
// the encoder runs from the press of the button to the next one.
//
// ffmpeg has to be installed — it is the one thing here Pob does not carry.

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Stream defaults, each overridable from settings.json (see StreamConfig).
const (
	DefaultStreamFPS     = 30
	DefaultStreamWidth   = 1920
	DefaultStreamCRF     = 18
	DefaultStreamBitrate = "20M"
	MinStreamFPS         = 1
	MaxStreamFPS         = 60
)

const (
	tsPacket   = 188
	pmtPID     = 0x1000                 // ffmpeg's mpegts default
	maxLag     = 500 * time.Millisecond // a player this far behind skips to the latest keyframe
	queueBytes = 16 << 20               // a player's backlog before it is cleared outright
	frameJPEGQ = 85                     // the frames handed to ffmpeg; it re-encodes them anyway
	streamPath = "live.ts"
)

// StreamConfig is how the stream is made. Zero values take the defaults.
type StreamConfig struct {
	FPS     int    // frames per second
	Width   int    // widest the picture is sent, in pixels; never upscaled
	CRF     int    // x264 quality: lower is sharper, higher is fewer bytes
	Bitrate string // ceiling, in ffmpeg's notation: "20M", "8M"
	FFmpeg  string // the ffmpeg binary; empty finds it
}

func (c StreamConfig) withDefaults() StreamConfig {
	if c.FPS <= 0 {
		c.FPS = DefaultStreamFPS
	}
	if c.FPS < MinStreamFPS {
		c.FPS = MinStreamFPS
	}
	if c.FPS > MaxStreamFPS {
		c.FPS = MaxStreamFPS
	}
	if c.Width <= 0 {
		c.Width = DefaultStreamWidth
	}
	if c.Width > maxFrameWidth {
		c.Width = maxFrameWidth
	}
	if c.CRF <= 0 {
		c.CRF = DefaultStreamCRF
	}
	if c.Bitrate == "" {
		c.Bitrate = DefaultStreamBitrate
	}
	return c
}

// stream is one run of the encoder, from Start to Stop.
type stream struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	done  chan struct{} // closed once the encoder is gone
	quit  chan struct{} // closed to stop the pump

	mu       sync.Mutex
	players  map[*player]bool
	pat, pmt []byte
	closed   bool
	stderr   bytes.Buffer
}

type tsChunk struct {
	at   time.Time
	data []byte
}

type player struct {
	ch     chan tsChunk
	synced bool // has started on a keyframe
	addr   string
}

// SetStreamListener is told every time the stream starts or stops — with the
// address players open while it runs, and why it stopped if it was not asked
// to. The core passes this on to the shell, whose button follows it.
func (s *Server) SetStreamListener(fn func(streaming bool, url string, err error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onStream = fn
}

// Streaming reports whether the stream is up.
func (s *Server) Streaming() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stream != nil
}

// StreamURL is the address a player opens, or "" while the stream is off.
func (s *Server) StreamURL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stream == nil {
		return ""
	}
	return s.streamURLLocked()
}

// StreamURLs is that address once per network the machine is on.
func (s *Server) StreamURLs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stream == nil {
		return nil
	}
	var urls []string
	for _, u := range s.urlsLocked() {
		urls = append(urls, u+"/"+streamPath)
	}
	return urls
}

func (s *Server) streamURLLocked() string {
	if urls := s.urlsLocked(); len(urls) > 0 {
		return urls[0] + "/" + streamPath
	}
	return ""
}

// StartStream starts the encoder and answers with the address to open.
// Starting a stream that is already up answers with its address and changes
// nothing.
func (s *Server) StartStream(cfg StreamConfig) (string, error) {
	cfg = cfg.withDefaults()

	s.mu.Lock()
	if s.stream != nil {
		url := s.streamURLLocked()
		s.mu.Unlock()
		return url, nil
	}
	if !s.running {
		s.mu.Unlock()
		return "", errors.New(`the stream is served by the Pob server, which is off — set "server": true in settings.json`)
	}
	s.mu.Unlock()

	ffmpeg, err := findFFmpeg(cfg.FFmpeg)
	if err != nil {
		return "", err
	}

	// One frame before anything else: it is what says the capture works, and
	// its size is the size of the video. A player cannot follow a stream whose
	// picture changes size, so a window resized while streaming is scaled into
	// this one rather than changing it.
	first, _, _, err := s.target.CaptureView("jpeg", cfg.Width, frameJPEGQ)
	if err != nil {
		return "", fmt.Errorf("cannot capture a frame: %w", err)
	}
	conf, err := jpeg.DecodeConfig(bytes.NewReader(first))
	if err != nil {
		return "", fmt.Errorf("cannot read the captured frame: %w", err)
	}
	w, h := conf.Width&^1, conf.Height&^1 // 4:2:0 wants even sides
	if w < 2 || h < 2 {
		return "", fmt.Errorf("the frame is too small to stream (%dx%d)", conf.Width, conf.Height)
	}

	fps := strconv.Itoa(cfg.FPS)
	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostats",
		"-f", "image2pipe", "-framerate", fps, "-c:v", "mjpeg", "-i", "pipe:0",
		"-vf", fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease:flags=lanczos,"+
			"pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,format=yuv420p", w, h, w, h),
		"-c:v", "libx264", "-preset", "veryfast", "-tune", "zerolatency",
		"-profile:v", "high", "-pix_fmt", "yuv420p",
		"-crf", strconv.Itoa(cfg.CRF), "-maxrate", cfg.Bitrate, "-bufsize", cfg.Bitrate,
		"-g", fps,
		"-muxdelay", "0", "-muxpreload", "0",
		"-f", "mpegts", "-flush_packets", "1", "pipe:1",
	}
	cmd := exec.Command(ffmpeg, args...)
	hideConsole(cmd)
	st := &stream{
		cmd:     cmd,
		done:    make(chan struct{}),
		quit:    make(chan struct{}),
		players: map[*player]bool{},
	}
	cmd.Stderr = &lockedWriter{mu: &st.mu, w: &st.stderr}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	st.stdin = stdin
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("cannot start ffmpeg: %w", err)
	}

	s.mu.Lock()
	if s.stream != nil || !s.running {
		// Raced with another start, or the server went away meanwhile.
		s.mu.Unlock()
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if s.Streaming() {
			return s.StreamURL(), nil
		}
		return "", errors.New("the Pob server stopped")
	}
	s.stream = st
	url := s.streamURLLocked()
	notify := s.onStream
	s.mu.Unlock()

	go s.pumpFrames(st, cfg, first)
	go s.broadcast(st, stdout)

	s.logf("Stream: %s — %dx%d, %d fps, CRF %d, up to %s (%s)", url, w, h, cfg.FPS, cfg.CRF, cfg.Bitrate, ffmpeg)
	if notify != nil {
		notify(true, url, nil)
	}
	return url, nil
}

// StopStream stops the encoder and lets every player go. Stopping a stream
// that is not running does nothing.
func (s *Server) StopStream() {
	s.endStream(nil, nil)
}

// endStream takes the stream down. only, when set, is the run that asked —
// an encoder that died ends its own run and not a newer one started since.
func (s *Server) endStream(only *stream, cause error) {
	s.mu.Lock()
	st := s.stream
	if st == nil || (only != nil && st != only) {
		s.mu.Unlock()
		return
	}
	s.stream = nil
	notify := s.onStream
	s.mu.Unlock()

	close(st.quit)
	_ = st.stdin.Close()
	select {
	case <-st.done:
	case <-time.After(3 * time.Second):
		_ = st.cmd.Process.Kill()
		<-st.done
	}
	st.closePlayers()

	if cause != nil {
		s.logf("Stream: stopped — %v", cause)
	} else {
		s.logf("Stream: stopped")
	}
	if notify != nil {
		notify(false, "", cause)
	}
}

// pumpFrames hands ffmpeg a frame on every tick. Captures run alongside, as
// fast as the shell answers and no faster than the frame rate; a tick that
// comes before the next capture is ready sends the last one again, which
// keeps the video's clock the wall clock however slow the capture is.
func (s *Server) pumpFrames(st *stream, cfg StreamConfig, first []byte) {
	var (
		mu     sync.Mutex
		latest = first
	)
	interval := time.Second / time.Duration(cfg.FPS)

	go func() {
		failures := 0
		for {
			started := time.Now()
			select {
			case <-st.quit:
				return
			default:
			}
			data, _, _, err := s.target.CaptureView("jpeg", cfg.Width, frameJPEGQ)
			if err != nil {
				failures++
				// A frame now and then can fail — the window mid-resize. A
				// capture that has stopped working altogether is the stream
				// stopping, said once rather than every tick.
				if failures == 1 || failures%100 == 0 {
					s.logf("Stream: capture failed (%d in a row): %v", failures, err)
				}
			} else {
				failures = 0
				mu.Lock()
				latest = data
				mu.Unlock()
			}
			if wait := interval - time.Since(started); wait > 0 {
				select {
				case <-st.quit:
					return
				case <-time.After(wait):
				}
			}
		}
	}()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-st.quit:
			return
		case <-st.done:
			return
		case <-ticker.C:
		}
		mu.Lock()
		frame := latest
		mu.Unlock()
		if _, err := st.stdin.Write(frame); err != nil {
			return // the encoder is gone; broadcast says why
		}
	}
}

// broadcast reads the encoder's output and hands it to every player.
func (s *Server) broadcast(st *stream, stdout io.Reader) {
	reader := bufio.NewReaderSize(stdout, 64*1024)
	buf := make([]byte, 0, 64*1024)
	chunk := make([]byte, tsPacket*64)
	for {
		n, err := reader.Read(chunk)
		if n > 0 {
			buf = append(buf, chunk[:n]...)
			// Only whole packets go out: a player started mid-packet would
			// lose sync and show garbage until the next one.
			whole := len(buf) / tsPacket * tsPacket
			if whole > 0 {
				out := make([]byte, whole)
				copy(out, buf[:whole])
				buf = append(buf[:0], buf[whole:]...)
				st.fanOut(out)
			}
		}
		if err != nil {
			break
		}
	}

	waitErr := st.cmd.Wait()
	close(st.done)

	select {
	case <-st.quit:
		return // asked to stop: endStream is already taking it down
	default:
	}
	st.mu.Lock()
	detail := strings.TrimSpace(st.stderr.String())
	st.mu.Unlock()
	if detail == "" && waitErr != nil {
		detail = waitErr.Error()
	}
	if detail == "" {
		detail = "the encoder exited"
	}
	if len(detail) > 600 {
		detail = "…" + detail[len(detail)-600:]
	}
	s.endStream(st, fmt.Errorf("ffmpeg: %s", detail))
}

func (st *stream) fanOut(data []byte) {
	now := time.Now()
	st.mu.Lock()
	defer st.mu.Unlock()
	for i := 0; i+tsPacket <= len(data); i += tsPacket {
		if data[i] != 0x47 {
			continue
		}
		pid := int(data[i+1]&0x1F)<<8 | int(data[i+2])
		switch pid {
		case 0:
			st.pat = append(st.pat[:0], data[i:i+tsPacket]...)
		case pmtPID:
			st.pmt = append(st.pmt[:0], data[i:i+tsPacket]...)
		}
	}
	kf := -2 // not looked for yet
	for p := range st.players {
		payload := data
		if !p.synced {
			if kf == -2 {
				kf = keyframeOffset(data)
			}
			if kf < 0 {
				continue // no keyframe yet: hold off rather than show a smeared picture
			}
			payload = make([]byte, 0, len(st.pat)+len(st.pmt)+len(data)-kf)
			payload = append(payload, st.pat...)
			payload = append(payload, st.pmt...)
			payload = append(payload, data[kf:]...)
			p.synced = true
		}
		select {
		case p.ch <- tsChunk{at: now, data: payload}:
		default:
			// The safety net: a backlog this deep is a player that has
			// stopped reading. Clear it and start again from a keyframe.
			drain(p.ch)
			p.synced = false
		}
	}
}

// keyframeOffset is where the first packet carrying a random access point
// starts, or -1.
func keyframeOffset(data []byte) int {
	for i := 0; i+tsPacket <= len(data); i += tsPacket {
		p := data[i : i+tsPacket]
		if p[0] != 0x47 {
			continue
		}
		if p[3]&0x20 != 0 && p[4] > 0 && p[5]&0x40 != 0 {
			return i
		}
	}
	return -1
}

func drain(ch chan tsChunk) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

func (st *stream) addPlayer(p *player) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.closed {
		return false
	}
	st.players[p] = true
	return true
}

func (st *stream) removePlayer(p *player) int {
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.players, p)
	return len(st.players)
}

func (st *stream) resync(p *player) {
	st.mu.Lock()
	defer st.mu.Unlock()
	drain(p.ch)
	if st.players[p] {
		p.synced = false
	}
}

func (st *stream) closePlayers() {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.closed = true
	for p := range st.players {
		close(p.ch)
	}
	st.players = map[*player]bool{}
}

// serveStream answers a player at /live.ts.
func (s *Server) serveStream(w http.ResponseWriter, r *http.Request) {
	if !isRead(r) {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	st := s.stream
	s.mu.Unlock()
	if st == nil {
		http.Error(w, "the stream is off — press Stream in the Pob toolbar, or run `pob stream start`", http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "video/mp2t")
		w.WriteHeader(http.StatusOK)
		return
	}

	// The connection is taken over rather than written through net/http: the
	// socket's own send buffer has to be small, so that a slow player's
	// backlog piles up in its queue — where it can be seen and dropped — and
	// not in the kernel, where it can only be waited out.
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "cannot stream on this connection", http.StatusInternalServerError)
		return
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetWriteBuffer(512 * 1024)
		_ = tcp.SetNoDelay(true)
	}
	_, _ = rw.WriteString("HTTP/1.0 200 OK\r\nContent-Type: video/mp2t\r\nCache-Control: no-cache\r\nConnection: close\r\n\r\n")
	if err := rw.Flush(); err != nil {
		return
	}

	p := &player{ch: make(chan tsChunk, queueBytes/(tsPacket*64)), addr: r.RemoteAddr}
	if !st.addPlayer(p) {
		return
	}
	s.logf("Stream: player connected from %s", p.addr)
	defer func() {
		left := st.removePlayer(p)
		s.logf("Stream: player %s left (%d still watching)", p.addr, left)
	}()

	var lastWarn time.Time
	for c := range p.ch {
		if lag := time.Since(c.at); lag > maxLag {
			// Too far behind: drop the backlog and pick up at the next
			// keyframe, so the latency stops growing.
			st.resync(p)
			if time.Since(lastWarn) > 5*time.Second {
				lastWarn = time.Now()
				s.logf("Stream: %s is %.1fs behind, skipped to the latest frame (often means the network cannot keep up; lower stream_bitrate or stream_width)", p.addr, lag.Seconds())
			}
			continue
		}
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := conn.Write(c.data); err != nil {
			return
		}
	}
}

// FindFFmpeg is findFFmpeg for the IO package, which opens a camera with the
// same ffmpeg; HideConsole is the platform's way of keeping it off the desktop.
func FindFFmpeg(configured string) (string, error) { return findFFmpeg(configured) }
func HideConsole(cmd *exec.Cmd)                      { hideConsole(cmd) }

// findFFmpeg is the ffmpeg to run: the one named in settings.json, else the
// one on PATH, else the usual places a package manager puts it — a desktop
// app is often started with a PATH that has none of them.
func findFFmpeg(configured string) (string, error) {
	if configured != "" {
		if p, err := exec.LookPath(configured); err == nil {
			return p, nil
		}
		return "", fmt.Errorf("stream_ffmpeg is %q, and there is no ffmpeg there", configured)
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p, nil
	}
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{"/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg", "/opt/local/bin/ffmpeg"}
	case "windows":
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "Microsoft", "WinGet", "Links", "ffmpeg.exe"))
		}
		if dir := os.Getenv("USERPROFILE"); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "scoop", "shims", "ffmpeg.exe"))
		}
		candidates = append(candidates, `C:\ProgramData\chocolatey\bin\ffmpeg.exe`, `C:\ffmpeg\bin\ffmpeg.exe`)
	default:
		candidates = []string{"/usr/bin/ffmpeg", "/usr/local/bin/ffmpeg", "/snap/bin/ffmpeg"}
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", errors.New("ffmpeg is not installed — " + installHint())
}

func installHint() string {
	switch runtime.GOOS {
	case "darwin":
		return "install it with `brew install ffmpeg`"
	case "windows":
		return "install it with `winget install ffmpeg`, then restart Pob"
	default:
		return "install it with your package manager, e.g. `sudo apt install ffmpeg`"
	}
}

// lockedWriter keeps ffmpeg's error output, the last of it, for the reason a
// stream died.
type lockedWriter struct {
	mu *sync.Mutex
	w  *bytes.Buffer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.w.Write(p)
	if l.w.Len() > 8192 {
		tail := append([]byte(nil), l.w.Bytes()[l.w.Len()-4096:]...)
		l.w.Reset()
		l.w.Write(tail)
	}
	return len(p), nil
}
