package pobio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"

	"pob/core/internal/bridge"
)

// Manager is the instance's IO: the config in io.json, and the source and
// operator running for it. It is the bridge's IO (bridge.SetIO), so the agent,
// the MCP tools and the Pob server all reach the remote through the calls they
// already make — and the shell's IO dialog edits the config through it.
type Manager struct {
	dir  string
	logf func(string, ...any)
	// FFmpeg finds the ffmpeg to open a camera with, read when one is opened so
	// a settings.json edit takes effect without a restart. HideConsole is the
	// platform's way of keeping it off the desktop (Windows).
	FFmpeg      func() (string, error)
	HideConsole func(*exec.Cmd)
	// OnState is told whenever the mode changes or a source reports its size
	// — what the shell draws and the status page shows.
	OnState func(State)
	// SelfURLs is every address this instance's own Pob server answers on. A
	// source pointed at one of them would be this instance watching itself —
	// a frame of a frame of a frame — and is refused.
	SelfURLs func() []string

	mu     sync.Mutex
	cfg    Config
	src    Source
	op     *operator
	err    string // why the current mode is not working, if it is not
	w, h   int    // the frame's size, once a frame has been seen
	client *http.Client

	// The camera the IO dialog is looking at without having applied it — see
	// preview.go. pvMu serialises opening and closing one; the fields are
	// under mu. Taken in that order, never the other.
	pvMu     sync.Mutex
	pv       *webcam
	pvKey    string
	pvOpened time.Time
	pvUsed   time.Time
	pvBusy   int
}

// State is what the instance's IO is doing, for the shell, the status page and
// `pob io`.
type State struct {
	Mode   string `json:"mode"`
	Active bool   `json:"active"` // a remote mode, with a source running
	Label  string `json:"label"`  // what it is connected to, in a few words
	Detail string `json:"detail"` // the source's own account of itself
	Error  string `json:"error,omitempty"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Cursor [2]int `json:"cursor"`
	// Mouse is how the target's pointer is moved: MouseRelative makes the
	// window a touchpad for it, rather than a picture to click on.
	Mouse string `json:"mouse"`
}

// New loads <dir>/io.json and starts whatever it names.
func New(dir string, logf func(string, ...any)) *Manager {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	m := &Manager{dir: dir, logf: logf, client: &http.Client{Timeout: 5 * time.Second}}
	cfg, err := Load(dir)
	if err != nil {
		logf("IO: %v — using the defaults", err)
	}
	m.cfg = cfg
	return m
}

// Start brings up the configured mode. Separate from New so the callbacks can
// be set first.
func (m *Manager) Start() {
	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()
	if cfg.Mode != ModeLocal {
		if err := m.apply(cfg, false); err != nil {
			m.logf("IO: %v", err)
		}
	}
	m.notify()
}

// Config is the config as it stands.
func (m *Manager) Config() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// State is what the IO is doing right now.
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stateLocked()
}

func (m *Manager) stateLocked() State {
	st := State{Mode: m.cfg.Mode, Width: m.w, Height: m.h, Error: m.err, Mouse: MouseAbsolute}
	if m.cfg.Mode == ModeHardware {
		st.Mouse = m.cfg.Hardware.Output.Mouse
	}
	if st.Error == "" && m.op != nil {
		// A board that refuses to be positioned is the mode's trouble too, and
		// a working frame does not clear it.
		if err := m.op.boardError(); err != nil {
			st.Error = err.Error()
		}
	}
	switch m.cfg.Mode {
	case ModePob:
		st.Label = m.cfg.Pob.URL
	case ModeHardware:
		in := m.cfg.Hardware.Input
		if in.Kind == InputURL {
			st.Label = in.URL
		} else if in.Device != "" {
			st.Label = "camera " + in.Device
		} else {
			st.Label = "camera"
		}
		if out := m.cfg.Hardware.Output.URL; out != "" {
			st.Label += " → " + out
		}
	}
	if m.src != nil {
		st.Active = true
		st.Detail = m.src.Describe()
	}
	if m.op != nil {
		x, y := m.op.position()
		st.Cursor = [2]int{x, y}
	}
	return st
}

func (m *Manager) notify() {
	if m.OnState == nil {
		return
	}
	m.OnState(m.State())
}

// Set replaces the config, restarts the source for it and writes it to
// io.json. A config that does not validate changes nothing.
func (m *Manager) Set(cfg Config) error {
	cfg.normalize()
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := m.notSelf(cfg); err != nil {
		return err
	}
	return m.apply(cfg, true)
}

// notSelf refuses a config whose frame would come from this very instance.
// Loopback and this machine's own addresses on the Pob server's port are all
// the same server.
func (m *Manager) notSelf(cfg Config) error {
	var sources []string
	switch cfg.Mode {
	case ModePob:
		sources = append(sources, cfg.Pob.URL)
	case ModeHardware:
		if cfg.Hardware.Input.Kind == InputURL {
			sources = append(sources, cfg.Hardware.Input.URL)
		}
	}
	if m.SelfURLs == nil {
		return nil
	}
	self := m.SelfURLs()
	for _, raw := range sources {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		for _, own := range self {
			o, err := url.Parse(own)
			if err != nil {
				continue
			}
			samePort := u.Port() == o.Port()
			host := strings.ToLower(u.Hostname())
			local := host == "localhost" || host == "127.0.0.1" || host == "::1"
			if samePort && (host == strings.ToLower(o.Hostname()) || local) {
				return fmt.Errorf("%s is this instance's own server — a frame of its own frame; point it at another machine", raw)
			}
		}
	}
	return nil
}

// SetJSON is Set for a config that arrives as JSON — from the dialog, or the CLI.
func (m *Manager) SetJSON(data []byte) error {
	cfg := m.Config()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("cannot read the config: %w", err)
	}
	return m.Set(cfg)
}

func (m *Manager) apply(cfg Config, save bool) error {
	m.mu.Lock()
	old := m.src
	m.src, m.op = nil, nil
	m.err = ""
	m.w, m.h = 0, 0
	m.cfg = cfg
	m.mu.Unlock()
	if old != nil {
		old.Close()
	}
	// The dialog's preview may be holding the very camera this is about to
	// open, and most cameras open once.
	m.closePreview()
	if save {
		if err := Save(m.dir, cfg); err != nil {
			m.logf("IO: cannot write %s: %v", FileName, err)
		}
	}
	defer m.notify()

	var src Source
	var op *operator
	switch cfg.Mode {
	case ModeLocal:
		m.logf("IO: local")
		return nil
	case ModePob:
		src = openPob(cfg.Pob.URL)
		op = newOperator(serverBase(cfg.Pob.URL), true, cfg.Hardware.Output.CmdKey, false)
		m.logf("IO: pob %s", cfg.Pob.URL)
	case ModeHardware:
		in := cfg.Hardware.Input
		switch in.Kind {
		case InputWebcam:
			ffmpeg := ""
			if m.FFmpeg != nil {
				p, err := m.FFmpeg()
				if err != nil {
					m.setErr(err)
					return err
				}
				ffmpeg = p
			}
			cam, err := openWebcam(in, ffmpeg, m.HideConsole)
			if err != nil {
				m.setErr(err)
				return err
			}
			src = cam
		case InputURL:
			src = openURL(in)
		}
		out := cfg.Hardware.Output
		base := "" // no board: the frame is watched and nothing is sent
		if out.URL != "" {
			base = serverBase(out.URL)
		}
		op = newOperator(base, false, out.CmdKey, out.Mouse == MouseRelative)
		m.logf("IO: hardware %s → %s", src.Describe(), out.URL)
	}
	op.setBounds(cfg.Hardware.Input.Screen[0], cfg.Hardware.Input.Screen[1])
	m.mu.Lock()
	m.src, m.op = src, op
	m.mu.Unlock()
	// Learn the frame's size now rather than at the first click, so the
	// cursor's box and the status page are right from the start — in the
	// background, since a camera takes a moment.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if _, err := m.frame(ctx); err != nil {
			m.logf("IO: %v", err)
		}
		// Ask the board now too, so a board that cannot be positioned on this
		// screen is said at once rather than at the first click.
		if err := op.checkBoard(); err != nil {
			m.logf("IO: %v", err)
		}
		m.notify()
	}()
	return nil
}

func (m *Manager) setErr(err error) {
	m.mu.Lock()
	m.err = err.Error()
	m.mu.Unlock()
}

// current is the source and operator in use, or nil in local mode.
func (m *Manager) current() (Source, *operator) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.src, m.op
}

// Active reports whether a remote is in place — what the bridge asks before
// every call.
func (m *Manager) Active() bool {
	src, _ := m.current()
	return src != nil
}

// frame is the latest straightened picture, and notes its size.
func (m *Manager) frame(ctx context.Context) (*image.RGBA, error) {
	src, op := m.current()
	if src == nil {
		return nil, errors.New("IO is local")
	}
	img, err := src.Frame(ctx)
	if err != nil {
		m.setErr(err)
		return nil, err
	}
	b := img.Bounds()
	m.mu.Lock()
	changed := m.w != b.Dx() || m.h != b.Dy() || m.err != ""
	m.w, m.h = b.Dx(), b.Dy()
	m.err = ""
	m.mu.Unlock()
	if op != nil {
		op.setBounds(b.Dx(), b.Dy())
	}
	if changed {
		m.notify()
	}
	return img, nil
}

// --- bridge.IO ----------------------------------------------------------------

// CaptureShot is the remote frame to order: cropped, shrunk and encoded, the
// way the shell does it for the window's own capture. No cursor is drawn in:
// another Pob draws its own into its frame, and a camera sees the real one on
// the screen it is pointed at.
func (m *Manager) CaptureShot(opts bridge.ShotOptions) (bridge.Shot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	img, err := m.frame(ctx)
	if err != nil {
		return bridge.Shot{}, err
	}
	return Encode(img, opts, nil)
}

// Press and Release hold the button down and let it go where the pointer is —
// the window's touchpad, dragging. Not on the bridge: nothing else drags in
// halves.
func (m *Manager) Press() error {
	op, err := m.needOp()
	if err != nil {
		return err
	}
	return op.press()
}

func (m *Manager) Release() error {
	op, err := m.needOp()
	if err != nil {
		return err
	}
	return op.release()
}

// Encode is the picture as it goes on the wire, and the sizes a client needs
// to make sense of it.
func Encode(img *image.RGBA, opts bridge.ShotOptions, cursor *Point) (bridge.Shot, error) {
	source := img
	var origin Point
	if c := opts.Crop; c != nil {
		rect := image.Rect(int(math.Round(c.X)), int(math.Round(c.Y)),
			int(math.Round(c.X+c.W)), int(math.Round(c.Y+c.H)))
		rect = rect.Intersect(img.Bounds())
		source = Crop(img, rect)
		origin = Point{float64(rect.Min.X), float64(rect.Min.Y)}
	}
	sb := source.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	outW, outH := sw, sh
	if opts.MaxWidth > 0 && opts.MaxWidth < sw {
		outW = opts.MaxWidth
		outH = int(math.Max(1, math.Round(float64(sh)*float64(opts.MaxWidth)/float64(sw))))
	}
	factor := float64(outW) / float64(sw)
	out := source
	if outW != sw || cursor != nil {
		out = Resize(source, outW, outH)
		if out == source {
			// Resize hands back the same picture when nothing changed; the
			// cursor must not be drawn into the source's cache.
			out = Crop(source, source.Bounds())
		}
		if cursor != nil {
			DrawCursor(out, (cursor.X-origin.X)*factor, (cursor.Y-origin.Y)*factor, factor)
		}
	}
	format := opts.Format
	if format == "" {
		format = "png"
	}
	var buf bytes.Buffer
	switch format {
	case "jpeg", "jpg":
		format = "jpeg"
		q := opts.Quality
		if q <= 0 {
			q = 70
		}
		if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: q}); err != nil {
			return bridge.Shot{}, err
		}
	default:
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := enc.Encode(&buf, out); err != nil {
			return bridge.Shot{}, err
		}
	}
	return bridge.Shot{
		Bytes: buf.Bytes(), Format: format,
		Width: outW, Height: outH,
		SourceWidth: sw, SourceHeight: sh,
	}, nil
}

// RawFrame is the camera picture before straightening, as a JPEG no wider than
// maxWidth — what the IO dialog lays its corners over. With a pick it is that
// camera's picture, applied or not; without one, the running source's.
func (m *Manager) RawFrame(maxWidth, quality int, pick *Camera) ([]byte, int, int, error) {
	img, err := m.raw(pick)
	if err != nil {
		return nil, 0, 0, err
	}
	shot, err := Encode(img, bridge.ShotOptions{Format: "jpeg", MaxWidth: maxWidth, Quality: quality}, nil)
	if err != nil {
		return nil, 0, 0, err
	}
	return shot.Bytes, shot.SourceWidth, shot.SourceHeight, nil
}

// Detect guesses the screen's corners in the raw picture RawFrame would give.
func (m *Manager) Detect(pick *Camera) ([4]Point, error) {
	img, err := m.raw(pick)
	if err != nil {
		return [4]Point{}, err
	}
	return DetectScreen(img)
}

// raw is the newest raw picture of the picked camera, or of the running
// source when none is picked.
func (m *Manager) raw(pick *Camera) (*image.RGBA, error) {
	src, running, release, err := m.rawSource(pick)
	if err != nil {
		return nil, err
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	img, err := src.Raw(ctx)
	if err != nil && running {
		// Only the running source's trouble is the mode's trouble.
		m.setErr(err)
	}
	return img, err
}

// Devices lists this machine's cameras.
func (m *Manager) Devices() ([]Device, error) {
	ffmpeg := ""
	if m.FFmpeg != nil {
		p, err := m.FFmpeg()
		if err != nil {
			return nil, err
		}
		ffmpeg = p
	}
	return listDevices(ffmpeg)
}

// Formats lists what the camera captures at — its sizes, and the rates at
// each — for the dialog to offer. An empty Device is the first camera.
func (m *Manager) Formats(device string) ([]Format, error) {
	ffmpeg := ""
	if m.FFmpeg != nil {
		p, err := m.FFmpeg()
		if err != nil {
			return nil, err
		}
		ffmpeg = p
	}
	return listFormats(ffmpeg, HardwareInput{Device: device}), nil
}

// Probe asks an address whether a Pob answers there, and with which instance.
func (m *Manager) Probe(target string) (map[string]any, error) {
	target = strings.TrimSpace(target)
	if err := checkURL(target); err != nil {
		return nil, err
	}
	target = serverBase(target)
	resp, err := m.client.Get(target + "/api/status")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s/api/status answered %s", target, resp.Status)
	}
	var status map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		return nil, fmt.Errorf("%s is not a Pob: %v", target, err)
	}
	instance, _ := status["instance"].(string)
	if instance == "" {
		return nil, fmt.Errorf("%s is not a Pob's address", target)
	}
	return map[string]any{"instance": instance, "url": target}, nil
}

func (m *Manager) needOp() (*operator, error) {
	_, op := m.current()
	if op == nil {
		return nil, errors.New("IO is local")
	}
	return op, nil
}

func (m *Manager) pos(op *operator, err error) (bridge.Point, error) {
	x, y := op.position()
	return bridge.Point{X: x, Y: y}, err
}

func (m *Manager) CursorPosition() (bridge.Point, error) {
	op, err := m.needOp()
	if err != nil {
		return bridge.Point{}, err
	}
	return m.pos(op, nil)
}

func (m *Manager) ResetCursor() (bridge.Point, error) {
	op, err := m.needOp()
	if err != nil {
		return bridge.Point{}, err
	}
	return m.pos(op, op.reset())
}

func (m *Manager) MoveCursor(dx, dy float64) (bridge.Point, error) {
	op, err := m.needOp()
	if err != nil {
		return bridge.Point{}, err
	}
	return m.pos(op, op.moveRelative(dx, dy))
}

func (m *Manager) MoveCursorTo(x, y float64) (bridge.Point, error) {
	op, err := m.needOp()
	if err != nil {
		return bridge.Point{}, err
	}
	return m.pos(op, op.moveTo(x, y))
}

func (m *Manager) Click() (bridge.Point, error) {
	op, err := m.needOp()
	if err != nil {
		return bridge.Point{}, err
	}
	return m.pos(op, op.click())
}

func (m *Manager) RightClick() (bridge.Point, error) {
	op, err := m.needOp()
	if err != nil {
		return bridge.Point{}, err
	}
	return m.pos(op, op.rightClick())
}

func (m *Manager) DoubleClick() (bridge.Point, error) {
	op, err := m.needOp()
	if err != nil {
		return bridge.Point{}, err
	}
	return m.pos(op, op.doubleClick())
}

func (m *Manager) Drag(dx, dy float64, timing bridge.DragTiming) (bridge.Point, error) {
	op, err := m.needOp()
	if err != nil {
		return bridge.Point{}, err
	}
	return m.pos(op, op.drag(dx, dy, timing))
}

func (m *Manager) DragPath(path string) (bridge.Point, error) {
	op, err := m.needOp()
	if err != nil {
		return bridge.Point{}, err
	}
	return m.pos(op, op.dragPath(path))
}

func (m *Manager) Scroll(dx, dy int) (bridge.Point, error) {
	op, err := m.needOp()
	if err != nil {
		return bridge.Point{}, err
	}
	return m.pos(op, op.scroll(dx, dy))
}

func (m *Manager) TypeText(text string) error {
	op, err := m.needOp()
	if err != nil {
		return err
	}
	return op.typeText(text)
}

func (m *Manager) KeyPress(key string) error {
	op, err := m.needOp()
	if err != nil {
		return err
	}
	return op.keyPress(key)
}

// Close stops whatever is running.
func (m *Manager) Close() {
	m.mu.Lock()
	src := m.src
	m.src, m.op = nil, nil
	m.mu.Unlock()
	if src != nil {
		src.Close()
	}
	m.closePreview()
}
