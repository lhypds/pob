package pobio

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png" // the snapshot URL may answer with one
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Source is where frames come from in a remote mode. Frame answers with the
// latest picture — decoded, and for a camera already straightened — and the
// size that picture is in. Raw is the picture before straightening, for the
// IO dialog; for a source with nothing to straighten it is the frame.
type Source interface {
	Frame(ctx context.Context) (*image.RGBA, error)
	Raw(ctx context.Context) (*image.RGBA, error)
	// Describe is one line about the source for the status page: what it is
	// reading from, and what is wrong if it is not.
	Describe() string
	Close()
}

// errNoFrame is a source that has not produced a picture yet.
var errNoFrame = errors.New("no frame yet")

// fetchSlots bounds how many frame fetches are in flight at once, across every
// source. The window, the agent and a browser on the view page can all ask in
// the same instant and that is three; what this is really for is a loop — a
// source pointed, through however many machines, back at this instance's own
// frame — where every fetch would start another and the chain would run until
// the sockets ran out. Past the bound a fetch fails at once and the chain
// unwinds, with the error saying what it found.
var fetchSlots = make(chan struct{}, 4)

var errBusy = errors.New("too many frame fetches at once — is the source pointed back at this instance?")

func takeSlot() (func(), error) {
	select {
	case fetchSlots <- struct{}{}:
		return func() { <-fetchSlots }, nil
	default:
		return nil, errBusy
	}
}

// viaHeader marks a frame request as one of this package's, so a Pob that
// receives it can see a loop coming.
const viaHeader = "X-Pob-IO"

// latest is a frame slot shared between a producer loop and whoever asks for a
// picture: raw bytes in, decoded picture out, decoded at most once.
type latest struct {
	mu      sync.Mutex
	data    []byte
	seq     uint64
	decoded *image.RGBA
	decSeq  uint64
	err     error
	at      time.Time
}

func (l *latest) set(data []byte) {
	l.mu.Lock()
	l.data = data
	l.seq++
	l.err = nil
	l.at = time.Now()
	l.mu.Unlock()
}

func (l *latest) fail(err error) {
	l.mu.Lock()
	l.err = err
	l.mu.Unlock()
}

// image decodes the newest bytes, or hands back the decode already done for
// them: two callers a frame apart — the window and the agent — share one.
func (l *latest) image() (*image.RGBA, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.data == nil {
		if l.err != nil {
			return nil, l.err
		}
		return nil, errNoFrame
	}
	if l.decoded != nil && l.decSeq == l.seq {
		return l.decoded, nil
	}
	img, _, err := image.Decode(bytes.NewReader(l.data))
	if err != nil {
		return nil, fmt.Errorf("cannot decode the frame: %w", err)
	}
	l.decoded = ToRGBA(img)
	l.decSeq = l.seq
	return l.decoded, nil
}

func (l *latest) age() (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.data == nil {
		return 0, false
	}
	return time.Since(l.at), true
}

// --- straightening, shared by the camera and the URL source -----------------

// straightener turns a raw camera picture into the screen it shows, caching the
// result for the raw frame it was made from.
type straightener struct {
	corners [4]Point // fractions of the raw picture
	k1, k2  float64
	w, h    int

	mu   sync.Mutex
	from *image.RGBA // the raw picture the cached output was made from
	out  *image.RGBA
}

func (s *straightener) apply(raw *image.RGBA) (*image.RGBA, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.from == raw && s.out != nil {
		return s.out, nil
	}
	b := raw.Bounds()
	fw, fh := float64(b.Dx()), float64(b.Dy())
	var px [4]Point
	for i, c := range s.corners {
		px[i] = Point{c.X * fw, c.Y * fh}
	}
	out, err := Warp(raw, px, Lens{K1: s.k1, K2: s.k2, W: fw, H: fh}, s.w, s.h)
	if err != nil {
		return nil, err
	}
	s.from, s.out = raw, out
	return out, nil
}

// --- webcam, through ffmpeg -------------------------------------------------

// webcam reads a camera as a stream of JPEG frames out of ffmpeg, which is the
// one program on every platform that can open one: AVFoundation on macOS,
// Video4Linux on Linux, DirectShow on Windows. It runs for as long as the
// source does, and the newest frame is the picture.
type webcam struct {
	in     HardwareInput
	ffmpeg string
	cmd    *exec.Cmd
	frames latest
	fix    *straightener
	done   chan struct{}
	stderr lockedBuffer
	mu     sync.Mutex
	exited error
}

func openWebcam(in HardwareInput, ffmpeg string, hide func(*exec.Cmd)) (*webcam, error) {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostats"}
	args = append(args, cameraInputArgs(in)...)
	args = append(args, "-an")
	args = append(args, cameraOutputRate(in)...)
	args = append(args, "-f", "image2pipe", "-c:v", "mjpeg", "-q:v", "4", "pipe:1")
	cmd := exec.Command(ffmpeg, args...)
	if hide != nil {
		hide(cmd)
	}
	w := &webcam{in: in, ffmpeg: ffmpeg, cmd: cmd, done: make(chan struct{})}
	w.fix = &straightener{corners: in.Corners, k1: in.K1, k2: in.K2, w: in.Screen[0], h: in.Screen[1]}
	cmd.Stderr = &w.stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("cannot start ffmpeg: %w", err)
	}
	go w.read(stdout)
	return w, nil
}

// read splits the MJPEG stream into frames on the JPEG start and end markers.
// Inside a JPEG's entropy-coded data an 0xFF is always followed by 0x00 or a
// restart marker, so FFD8 and FFD9 only ever mean what they say.
func (w *webcam) read(stdout io.Reader) {
	defer func() {
		waitErr := w.cmd.Wait()
		detail := cameraError(w.stderr.String())
		if detail == "" && waitErr != nil {
			detail = waitErr.Error()
		}
		if detail == "" {
			detail = "ffmpeg exited"
		}
		err := fmt.Errorf("camera: %s", detail)
		w.mu.Lock()
		w.exited = err
		w.mu.Unlock()
		w.frames.fail(err)
		close(w.done)
	}()
	reader := bufio.NewReaderSize(stdout, 256*1024)
	var buf []byte
	chunk := make([]byte, 64*1024)
	for {
		n, err := reader.Read(chunk)
		if n > 0 {
			buf = append(buf, chunk[:n]...)
			for {
				start := bytes.Index(buf, []byte{0xFF, 0xD8, 0xFF})
				if start < 0 {
					// Nothing that starts a frame: keep only the tail, in case
					// a marker is split across reads.
					if len(buf) > 2 {
						buf = buf[len(buf)-2:]
					}
					break
				}
				end := bytes.Index(buf[start+3:], []byte{0xFF, 0xD9})
				if end < 0 {
					buf = buf[start:]
					break
				}
				end += start + 3 + 2
				frame := make([]byte, end-start)
				copy(frame, buf[start:end])
				w.frames.set(frame)
				buf = buf[end:]
			}
			// A camera that never produces a frame boundary would grow this
			// without end; nothing a camera sends is this big.
			if len(buf) > 32<<20 {
				buf = buf[:0]
			}
		}
		if err != nil {
			return
		}
	}
}

func (w *webcam) Raw(ctx context.Context) (*image.RGBA, error) {
	// The first frame can take a second or two to arrive while the camera
	// warms up; wait for it rather than answer "no frame" to the first ask.
	deadline := time.Now().Add(4 * time.Second)
	for {
		img, err := w.frames.image()
		if err == nil {
			return img, nil
		}
		if !errors.Is(err, errNoFrame) || time.Now().After(deadline) {
			if errors.Is(err, errNoFrame) {
				w.mu.Lock()
				exited := w.exited
				w.mu.Unlock()
				if exited != nil {
					return nil, exited
				}
				return nil, errors.New("the camera has not sent a frame yet")
			}
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (w *webcam) Frame(ctx context.Context) (*image.RGBA, error) {
	raw, err := w.Raw(ctx)
	if err != nil {
		return nil, err
	}
	return w.fix.apply(raw)
}

func (w *webcam) Describe() string {
	w.mu.Lock()
	exited := w.exited
	w.mu.Unlock()
	if exited != nil {
		return exited.Error()
	}
	name := w.in.Device
	if name == "" {
		name = "default"
	}
	if age, ok := w.frames.age(); ok {
		return fmt.Sprintf("camera %s — last frame %s ago", name, age.Round(10*time.Millisecond))
	}
	return fmt.Sprintf("camera %s — waiting for the first frame", name)
}

// failed reports whether ffmpeg has gone, and with it the camera.
func (w *webcam) failed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.exited != nil
}

func (w *webcam) Close() {
	if w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
	}
	select {
	case <-w.done:
	case <-time.After(2 * time.Second):
	}
}

// lockedBuffer keeps the last of what ffmpeg says on stderr.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.b.Write(p)
	if l.b.Len() > 8192 {
		tail := append([]byte(nil), l.b.Bytes()[l.b.Len()-4096:]...)
		l.b.Reset()
		l.b.Write(tail)
	}
	return len(p), nil
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// --- a picture on the network -----------------------------------------------

// urlSource reads frames from an HTTP address: an MJPEG stream (the
// multipart/x-mixed-replace an IP camera serves) is followed for as long as the
// source lives, and anything else — a snapshot URL — is fetched again for every
// frame asked for.
type urlSource struct {
	in     HardwareInput
	client *http.Client
	frames latest
	fix    *straightener
	quit   chan struct{}
	once   sync.Once

	mu        sync.Mutex
	streaming bool
	lastErr   error
}

func openURL(in HardwareInput) *urlSource {
	u := &urlSource{
		in:     in,
		client: &http.Client{Timeout: 0},
		quit:   make(chan struct{}),
	}
	u.fix = &straightener{corners: in.Corners, k1: in.K1, k2: in.K2, w: in.Screen[0], h: in.Screen[1]}
	go u.run()
	return u
}

// run opens the address once to find out what it is. A stream is read here
// until Close; a snapshot ends the loop, and Raw fetches one per frame.
func (u *urlSource) run() {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-u.quit
		cancel()
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.in.URL, nil)
	if err != nil {
		u.setErr(err)
		return
	}
	resp, err := u.client.Do(req)
	if err != nil {
		u.setErr(err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		u.setErr(fmt.Errorf("%s answered %s", u.in.URL, resp.Status))
		return
	}
	mediaType, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if !strings.HasPrefix(mediaType, "multipart/") {
		// A still picture: take this one, and fetch again on demand.
		data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		if err != nil {
			u.setErr(err)
			return
		}
		u.frames.set(data)
		return
	}
	u.mu.Lock()
	u.streaming = true
	u.mu.Unlock()
	reader := multipart.NewReader(resp.Body, params["boundary"])
	for {
		part, err := reader.NextPart()
		if err != nil {
			if ctx.Err() == nil {
				u.setErr(fmt.Errorf("the stream ended: %v", err))
			}
			return
		}
		data, err := io.ReadAll(io.LimitReader(part, 32<<20))
		if err != nil {
			u.setErr(err)
			return
		}
		if len(data) > 0 {
			u.frames.set(data)
		}
	}
}

func (u *urlSource) setErr(err error) {
	u.mu.Lock()
	u.lastErr = err
	u.mu.Unlock()
	u.frames.fail(err)
}

// snapshot fetches the picture once more, for a source that is not a stream.
// Frames less than a tenth of a second old are reused, so the window and the
// agent asking in the same instant cost the source one request.
func (u *urlSource) snapshot(ctx context.Context) error {
	if age, ok := u.frames.age(); ok && age < 100*time.Millisecond {
		return nil
	}
	release, err := takeSlot()
	if err != nil {
		return err
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.in.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set(viaHeader, "frame")
	resp, err := u.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", u.in.URL, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	u.frames.set(data)
	return nil
}

func (u *urlSource) Raw(ctx context.Context) (*image.RGBA, error) {
	u.mu.Lock()
	streaming := u.streaming
	lastErr := u.lastErr
	u.mu.Unlock()
	if !streaming {
		// Until the first open has decided what the address is, there may be
		// nothing to refetch yet; a failed open is retried by the refetch, so a
		// source that was down when Pob started comes back on its own.
		if err := u.snapshot(ctx); err != nil {
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, err
		}
	}
	img, err := u.frames.image()
	if errors.Is(err, errNoFrame) && lastErr != nil {
		return nil, lastErr
	}
	return img, err
}

func (u *urlSource) Frame(ctx context.Context) (*image.RGBA, error) {
	raw, err := u.Raw(ctx)
	if err != nil {
		return nil, err
	}
	return u.fix.apply(raw)
}

func (u *urlSource) Describe() string {
	u.mu.Lock()
	streaming, lastErr := u.streaming, u.lastErr
	u.mu.Unlock()
	if lastErr != nil {
		return lastErr.Error()
	}
	kind := "snapshot"
	if streaming {
		kind = "stream"
	}
	if age, ok := u.frames.age(); ok {
		return fmt.Sprintf("%s %s — last frame %s ago", kind, u.in.URL, age.Round(10*time.Millisecond))
	}
	return fmt.Sprintf("%s %s — waiting for the first frame", kind, u.in.URL)
}

func (u *urlSource) Close() {
	u.once.Do(func() { close(u.quit) })
}

// --- another Pob -------------------------------------------------------------

// pobSource reads another Pob's frame: a GET on its /api/screen, as a
// full-size JPEG, which is the picture in that machine's own screenshot pixels
// — the space its MOVE_TO takes, so what is read off this frame is sent back as
// it is. Fetched on demand, since every frame costs that machine a capture.
type pobSource struct {
	url     string
	client  *http.Client
	frames  latest
	mu      sync.Mutex
	lastErr error
	w, h    int
}

func openPob(target string) *pobSource {
	return &pobSource{url: serverBase(target), client: &http.Client{Timeout: 10 * time.Second}}
}

func (p *pobSource) fetch(ctx context.Context) error {
	if age, ok := p.frames.age(); ok && age < 60*time.Millisecond {
		return nil
	}
	release, err := takeSlot()
	if err != nil {
		return err
	}
	defer release()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.url+"/api/screen?format=jpeg&q=85", nil)
	if err != nil {
		return err
	}
	req.Header.Set(viaHeader, "frame")
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s/api/screen answered %s — is it a Pob's address, http://<machine>:8033?", p.url, resp.Status)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/") {
		return fmt.Errorf("%s/api/screen did not answer with a picture (%s) — the address should be a Pob's, http://<machine>:8033", p.url, ct)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	if conf, err := jpeg.DecodeConfig(bytes.NewReader(data)); err == nil {
		p.mu.Lock()
		p.w, p.h = conf.Width, conf.Height
		p.mu.Unlock()
	}
	p.frames.set(data)
	return nil
}

func (p *pobSource) Frame(ctx context.Context) (*image.RGBA, error) {
	if err := p.fetch(ctx); err != nil {
		p.mu.Lock()
		p.lastErr = err
		p.mu.Unlock()
		return nil, err
	}
	p.mu.Lock()
	p.lastErr = nil
	p.mu.Unlock()
	return p.frames.image()
}

func (p *pobSource) Raw(ctx context.Context) (*image.RGBA, error) { return p.Frame(ctx) }

func (p *pobSource) Describe() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lastErr != nil {
		return p.lastErr.Error()
	}
	if p.w > 0 {
		return fmt.Sprintf("%s — %dx%d", p.url, p.w, p.h)
	}
	return p.url
}

func (p *pobSource) Close() {}
