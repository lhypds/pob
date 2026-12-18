package pobio

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"pob/core/internal/bridge"
)

// A homography fitted to four points takes those points exactly where they
// were asked to go.
func TestHomographyHitsItsCorners(t *testing.T) {
	src := [4]Point{{0, 0}, {100, 0}, {100, 50}, {0, 50}}
	dst := [4]Point{{12, 7}, {90, 3}, {95, 60}, {8, 55}}
	h, err := SolveHomography(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	for i := range src {
		x, y := h.Apply(src[i].X, src[i].Y)
		if math.Abs(x-dst[i].X) > 1e-6 || math.Abs(y-dst[i].Y) > 1e-6 {
			t.Errorf("corner %d: (%v, %v) -> (%v, %v), want (%v, %v)", i, src[i].X, src[i].Y, x, y, dst[i].X, dst[i].Y)
		}
	}
	if _, err := SolveHomography(src, [4]Point{{0, 0}, {1, 0}, {2, 0}, {3, 0}}); err == nil {
		t.Error("four points on a line solved as a quadrilateral")
	}
}

// The lens goes back the way it came.
func TestLensRoundTrip(t *testing.T) {
	lens := Lens{K1: -0.12, K2: 0.03, W: 1280, H: 720}
	for _, p := range [][2]float64{{0, 0}, {100, 650}, {640, 360}, {1200, 50}} {
		dx, dy := lens.Distort(p[0], p[1])
		ux, uy := lens.Undistort(dx, dy)
		if math.Abs(ux-p[0]) > 1e-4 || math.Abs(uy-p[1]) > 1e-4 {
			t.Errorf("(%v, %v) distorted to (%v, %v) and back to (%v, %v)", p[0], p[1], dx, dy, ux, uy)
		}
	}
}

// A picture of a tilted screen comes out as the screen: a camera frame with a
// coloured quadrilateral in it, warped by its corners, is that colour all over
// — including at its own corners, which is where a mapping one pixel off shows.
func TestWarpStraightensAQuad(t *testing.T) {
	cam := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 400; x++ {
			cam.SetRGBA(x, y, color.RGBA{20, 20, 20, 255})
		}
	}
	// The screen: a trapezoid, wider at the bottom, filled by scanline.
	corners := [4]Point{{120, 60}, {280, 70}, {330, 250}, {70, 240}}
	fill(cam, corners, color.RGBA{200, 40, 40, 255})

	out, err := Warp(cam, corners, Lens{W: 400, H: 300}, 160, 90)
	if err != nil {
		t.Fatal(err)
	}
	// Sampled well inside the edges — the bilinear filter blends the last
	// half-pixel with the background, as it should.
	for _, p := range [][2]int{{3, 3}, {156, 3}, {156, 86}, {3, 86}, {80, 45}} {
		c := out.RGBAAt(p[0], p[1])
		if c.R < 180 || c.G > 60 {
			t.Errorf("output (%d, %d) = %v, want the screen's red", p[0], p[1], c)
		}
	}
}

// fill paints a convex quadrilateral by scanlines.
func fill(img *image.RGBA, q [4]Point, c color.RGBA) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		fy := float64(y) + 0.5
		var xs []float64
		for i := 0; i < 4; i++ {
			a, bb := q[i], q[(i+1)%4]
			if (a.Y <= fy && bb.Y > fy) || (bb.Y <= fy && a.Y > fy) {
				xs = append(xs, a.X+(fy-a.Y)*(bb.X-a.X)/(bb.Y-a.Y))
			}
		}
		if len(xs) < 2 {
			continue
		}
		lo, hi := math.Min(xs[0], xs[1]), math.Max(xs[0], xs[1])
		for x := int(math.Ceil(lo - 0.5)); float64(x)+0.5 < hi; x++ {
			if x >= b.Min.X && x < b.Max.X {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

// The brightest big thing in the picture is the screen, and its corners are
// where the quad's are.
func TestDetectScreenFindsTheBrightQuad(t *testing.T) {
	cam := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			cam.SetRGBA(x, y, color.RGBA{30, 30, 35, 255})
		}
	}
	corners := [4]Point{{100, 80}, {520, 100}, {540, 400}, {80, 380}}
	fill(cam, corners, color.RGBA{230, 230, 240, 255})
	got, err := DetectScreen(cam)
	if err != nil {
		t.Fatal(err)
	}
	for i := range corners {
		wantX, wantY := corners[i].X/640, corners[i].Y/480
		if math.Abs(got[i].X-wantX) > 0.02 || math.Abs(got[i].Y-wantY) > 0.02 {
			t.Errorf("corner %d = (%.3f, %.3f), want (%.3f, %.3f)", i, got[i].X, got[i].Y, wantX, wantY)
		}
	}
}

// Encode is the shell's capture pipeline in Go: the shrink keeps the shape,
// the source size is the picture's own, and a crop is cut before anything.
func TestEncodeSizes(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1600, 900))
	shot, err := Encode(img, bridge.ShotOptions{Format: "jpeg", MaxWidth: 800}, &Point{10, 10})
	if err != nil {
		t.Fatal(err)
	}
	if shot.Width != 800 || shot.Height != 450 || shot.SourceWidth != 1600 || shot.SourceHeight != 900 {
		t.Errorf("shot = %dx%d of %dx%d", shot.Width, shot.Height, shot.SourceWidth, shot.SourceHeight)
	}
	if conf, err := jpeg.DecodeConfig(bytes.NewReader(shot.Bytes)); err != nil || conf.Width != 800 {
		t.Errorf("bytes are not an 800-wide JPEG: %v", err)
	}
	cropped, err := Encode(img, bridge.ShotOptions{Crop: &bridge.CropRect{X: 100, Y: 100, W: 200, H: 50}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cropped.Width != 200 || cropped.Height != 50 || cropped.SourceWidth != 200 || !bytes.HasPrefix(cropped.Bytes, []byte("\x89PNG")) {
		t.Errorf("crop = %dx%d of %dx%d, %q", cropped.Width, cropped.Height, cropped.SourceWidth, cropped.SourceHeight, cropped.Bytes[:4])
	}
	// A picture handed back unshrunk, with a cursor on it, is a copy: the
	// source must not have been drawn on.
	Encode(img, bridge.ShotOptions{}, &Point{5, 5})
	if img.RGBAAt(6, 6) != (color.RGBA{}) {
		t.Error("the cursor was drawn into the source picture")
	}
}

// Pob's key names go out as the API's — the reverse of server/keys.go.
func TestAPIKey(t *testing.T) {
	cases := []struct {
		key, cmdKey, want string
		ok                bool
	}{
		{"return", "gui", "ENTER", true},
		{"cmd+v", "gui", "GUI+v", true},
		{"cmd+v", "ctrl", "CTRL+v", true},
		{"ctrl+shift+t", "gui", "CTRL+SHIFT+t", true},
		{"forwarddelete", "gui", "DELETE", true},
		{"backspace", "gui", "BACKSPACE", true},
		{"f12", "gui", "F12", true},
		{"slash", "gui", "FORWARD_SLASH", true},
		{"*", "gui", "*", true},
		{"cmd++", "gui", "GUI++", true},
		{"A", "gui", "a", true},
		{"wat", "gui", "", false},
		{"hyper+a", "gui", "", false},
		{"", "gui", "", false},
	}
	for _, c := range cases {
		got, ok := apiKey(c.key, c.cmdKey)
		if ok != c.ok || got != c.want {
			t.Errorf("apiKey(%q, %q) = %q, %v; want %q, %v", c.key, c.cmdKey, got, ok, c.want, c.ok)
		}
	}
}

// received is what a fake board or Pob saw arrive. A GET is its /api/status,
// answered with status; a board's says it positions absolutely on 1920x1080
// unless a test says otherwise.
type received struct {
	mu       sync.Mutex
	bodies   []string
	status   string
	statuses int
}

const boardStatus = `{"device": "pico-hid", "mouse_absolute": true, "screen": [1920, 1080]}`

func (r *received) handler(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if req.Method == http.MethodGet {
		r.statuses++
		if req.URL.Path != "/api/status" || r.status == "-" {
			http.NotFound(w, req)
			return
		}
		status := r.status
		if status == "" {
			status = boardStatus
		}
		_, _ = io.WriteString(w, status)
		return
	}
	if req.URL.Path != "/api/control" {
		http.NotFound(w, req)
		return
	}
	body, _ := io.ReadAll(req.Body)
	r.bodies = append(r.bodies, string(body))
	_, _ = io.WriteString(w, "OK")
}

func (r *received) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.bodies...)
}

// A board is told the point, the same as a Pob, once it has said it positions
// absolutely on this screen — which it is asked only once.
func TestOperatorAgainstABoard(t *testing.T) {
	var got received
	srv := httptest.NewServer(http.HandlerFunc(got.handler))
	defer srv.Close()

	op := newOperator(srv.URL, false, "ctrl", false)
	op.setBounds(1920, 1080)
	if err := op.moveTo(300, 20); err != nil {
		t.Fatal(err)
	}
	if err := op.click(); err != nil {
		t.Fatal(err)
	}
	if err := op.keyPress("cmd+c"); err != nil {
		t.Fatal(err)
	}
	if err := op.typeText("hi\nthere"); err != nil {
		t.Fatal(err)
	}
	if err := op.scroll(0, 80); err != nil {
		t.Fatal(err)
	}
	if err := op.drag(10, 5, bridge.DragTiming{}); err != nil {
		t.Fatal(err)
	}
	if err := op.reset(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"mouse=MOVE_TO(300,20)",
		"mouse=CLICK(0,0)",
		"keycode=CTRL+c",
		"typing=hi", "keycode=ENTER", "typing=there",
		"mouse=SCROLL(0,-2)",
		"mouse=PRESS(0,0)", "mouse=MOVE_TO(310,25)", "mouse=RELEASE(0,0)",
		"mouse=MOVE_TO(20,20)",
	}
	if !reflect.DeepEqual(got.all(), want) {
		t.Errorf("board saw %q, want %q", got.all(), want)
	}
	if got.statuses != 1 {
		t.Errorf("the board was asked for its status %d times, want once", got.statuses)
	}
	// Off the frame is held to it.
	_ = op.moveRelative(5000, 5000)
	if x, y := op.position(); x != 1919 || y != 1079 {
		t.Errorf("cursor at (%d, %d), want the far corner", x, y)
	}
	if err := op.keyPress("nosuchkey"); err == nil {
		t.Error("an unknown key was sent anyway")
	}
}

// A board whose firmware takes a whole drag is sent one, with the hold and the
// stay in it, and the drag is waited out before the next command; asked once.
func TestOperatorSendsABoardTheWholeDrag(t *testing.T) {
	cases := []struct {
		name     string
		relative bool
		want     []string
	}{
		{"absolute", false, []string{"mouse=MOVE_TO(300,20)", "mouse=DRAG_TO(310,25,30,0)", "mouse=DRAG_TO(290,25,200,40)"}},
		{"relative", true, []string{"mouse=MOVE(-100,-100)", "mouse=DRAG(10,5,30,0)", "mouse=DRAG(-20,0,200,40)"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := received{status: `{"device": "pico-hid", "mouse_absolute": true, "screen": [1920, 1080], "drag": true}`}
			srv := httptest.NewServer(http.HandlerFunc(got.handler))
			defer srv.Close()
			op := newOperator(srv.URL, false, "gui", c.relative)
			op.setBounds(1920, 1080)
			if c.relative {
				_ = op.moveBy(-100, -100)
			} else {
				_ = op.moveTo(300, 20)
			}
			start := time.Now()
			if err := op.drag(10, 5, bridge.DragTiming{Hold: 30}); err != nil {
				t.Fatal(err)
			}
			if waited := time.Since(start); waited < 30*time.Millisecond+boardDragGlide {
				t.Errorf("the drag returned after %v, before the board could have played it", waited)
			}
			if err := op.drag(-20, 0, bridge.DragTiming{Hold: 200, Stay: 40}); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.all(), c.want) {
				t.Errorf("board saw %q, want %q", got.all(), c.want)
			}
			if got.statuses != 1 {
				t.Errorf("the board was asked for its status %d times, want once", got.statuses)
			}
		})
	}
}

// Firmware older than DRAG answers its status without "drag" — or, relatively,
// not at all — and is dragged a command at a time, asked only once.
func TestOperatorDragsOldFirmwareStepwise(t *testing.T) {
	got := received{status: "-"}
	srv := httptest.NewServer(http.HandlerFunc(got.handler))
	defer srv.Close()
	op := newOperator(srv.URL, false, "gui", true)
	op.setBounds(1920, 1080)
	for range 2 {
		if err := op.drag(10, 5, bridge.DragTiming{}); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		"mouse=PRESS(0,0)", "mouse=MOVE(10,5)", "mouse=RELEASE(0,0)",
		"mouse=PRESS(0,0)", "mouse=MOVE(10,5)", "mouse=RELEASE(0,0)",
	}
	if !reflect.DeepEqual(got.all(), want) {
		t.Errorf("board saw %q, want %q", got.all(), want)
	}
	if got.statuses != 1 {
		t.Errorf("the board was asked for its status %d times, want once", got.statuses)
	}
}

// A board whose firmware takes a whole path is sent the drag in one request,
// in whole pixels with times from the first point, and it is waited out.
func TestOperatorSendsABoardTheWholePath(t *testing.T) {
	got := received{status: `{"device": "pico-hid", "mouse_absolute": true, "screen": [1920, 1080], "drag": true, "drag_path": true}`}
	srv := httptest.NewServer(http.HandlerFunc(got.handler))
	defer srv.Close()
	op := newOperator(srv.URL, false, "gui", false)
	op.setBounds(1920, 1080)
	start := time.Now()
	if err := op.dragPath("100.4,100,500;130,110,540;5000,120,580"); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(start); waited < 80*time.Millisecond {
		t.Errorf("the drag returned after %v, before the board could have played it", waited)
	}
	want := []string{"drag=100,100,0;130,110,40;1919,120,80"}
	if !reflect.DeepEqual(got.all(), want) {
		t.Errorf("board saw %q, want %q", got.all(), want)
	}
	if x, y := op.position(); x != 1919 || y != 120 {
		t.Errorf("cursor at (%d, %d), want where the drag ended", x, y)
	}
}

// A path longer than a board reads is thinned until it fits, keeping where it
// was picked up and where it was dropped.
func TestBoardDragPathFits(t *testing.T) {
	var points []dragPoint
	for i := range 3000 {
		points = append(points, dragPoint{float64(1000 + i%900), float64(1000 + i%700), i * 8})
	}
	path := boardDragPath(points)
	if len(path) > boardPathBytes {
		t.Fatalf("path is %d bytes", len(path))
	}
	parts := strings.Split(path, ";")
	if parts[0] != "1000,1000,0" || parts[len(parts)-1] != "1299,1199,23992" {
		t.Errorf("path runs %s … %s", parts[0], parts[len(parts)-1])
	}
	if len(parts) < 100 {
		t.Errorf("thinned to %d points, more than it needed", len(parts))
	}
}

// Walked a point at a time, a board is sent the latest point due rather than
// every one behind it, and a move that fails is tried again rather than the
// drag let go where it got to.
func TestOperatorDragPathKeepsUpAndRetries(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	failures := 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, boardStatus)
			return
		}
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if string(body) == "mouse=MOVE_TO(300,100)" && failures > 0 {
			failures--
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		// Slow, as a board is: 40ms a request.
		time.Sleep(40 * time.Millisecond)
		bodies = append(bodies, string(body))
	}))
	defer srv.Close()
	op := newOperator(srv.URL, false, "gui", false)
	op.setBounds(1920, 1080)
	var path []string
	for i := range 21 {
		path = append(path, fmt.Sprintf("%d,100,%d", 100+i*10, i*8))
	}
	if err := op.dragPath(strings.Join(path, ";")); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) > 12 {
		t.Errorf("board was sent %d requests for a 160ms drag: %q", len(bodies), bodies)
	}
	if n := len(bodies); n < 2 || bodies[n-2] != "mouse=MOVE_TO(300,100)" || bodies[n-1] != "mouse=RELEASE(0,0)" {
		t.Errorf("the drag did not end at its last point and let go: %q", bodies)
	}
}

// A board that cannot put a MOVE_TO where it is meant to go is not moved at
// all — not off by a scale, not with a button left held — and says why.
func TestOperatorRefusesABoardThatCannotPosition(t *testing.T) {
	cases := []struct{ name, status, want string }{
		{"relative only", `{"device": "pico-hid", "mouse_absolute": false, "screen": null}`, "MOUSE_ABSOLUTE=1"},
		{"another screen", `{"device": "pico-hid", "mouse_absolute": true, "screen": [2560, 1440]}`, "2560x1440"},
		{"old firmware", "-", "update its firmware"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := received{status: c.status}
			srv := httptest.NewServer(http.HandlerFunc(got.handler))
			defer srv.Close()
			op := newOperator(srv.URL, false, "gui", false)
			op.setBounds(1920, 1080)
			err := op.moveTo(300, 20)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("moveTo said %v, want it to mention %q", err, c.want)
			}
			if op.drag(10, 5, bridge.DragTiming{}) == nil || op.dragPath("1,1,0;5,5,10") == nil {
				t.Error("a drag went ahead")
			}
			if len(got.all()) != 0 {
				t.Errorf("board saw %q, want nothing", got.all())
			}
			if x, y := op.position(); x != homeX || y != homeY {
				t.Errorf("cursor moved to (%d, %d)", x, y)
			}
			if op.boardError() == nil {
				t.Error("no board error to show")
			}

			// Set up meanwhile, it is taken at the next move.
			got.mu.Lock()
			got.status = ""
			got.mu.Unlock()
			if err := op.moveTo(300, 20); err != nil || op.boardError() != nil {
				t.Errorf("a board set up since was still refused: %v", err)
			}
		})
	}
}

// Another Pob takes the point itself, and is not asked anything first.
func TestOperatorAgainstAPob(t *testing.T) {
	var got received
	srv := httptest.NewServer(http.HandlerFunc(got.handler))
	defer srv.Close()
	op := newOperator(srv.URL, true, "gui", false)
	op.setBounds(3000, 2000)
	_ = op.moveTo(640, 400)
	_ = op.drag(10, 5, bridge.DragTiming{})
	_ = op.reset()
	// A recorded drag goes through whole; the cursor ends where it ends.
	if err := op.dragPath("100,100,0;130,110,20;160,120,40"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"mouse=MOVE_TO(640,400)",
		"mouse=PRESS(0,0)", "mouse=MOVE_TO(650,405)", "mouse=RELEASE(0,0)",
		"mouse=MOVE_TO(20,20)",
		"drag=100,100,0;130,110,20;160,120,40",
	}
	if !reflect.DeepEqual(got.all(), want) {
		t.Errorf("pob saw %q, want %q", got.all(), want)
	}
	if got.statuses != 0 {
		t.Error("a Pob was asked for its status")
	}
	if x, y := op.position(); x != 160 || y != 120 {
		t.Errorf("cursor at (%d, %d) after the path, want (160, 120)", x, y)
	}
}

// A board is walked along a recorded drag: to the first point, press, each
// later point in turn, let go.
func TestOperatorDragPathOnABoard(t *testing.T) {
	var got received
	srv := httptest.NewServer(http.HandlerFunc(got.handler))
	defer srv.Close()
	op := newOperator(srv.URL, false, "gui", false)
	op.setBounds(1920, 1080)
	if err := op.dragPath("100,100,0;130,110,60;160,120,120"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"mouse=MOVE_TO(100,100)", "mouse=PRESS(0,0)",
		"mouse=MOVE_TO(130,110)", "mouse=MOVE_TO(160,120)", "mouse=RELEASE(0,0)",
	}
	if !reflect.DeepEqual(got.all(), want) {
		t.Errorf("board saw %q, want %q", got.all(), want)
	}
	if _, err := parseDragPath("nonsense"); err == nil {
		t.Error("a bad path parsed")
	}
}

// io.json comes back as it went, and a missing one is the defaults.
func TestConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(dir)
	if err != nil || cfg.Mode != ModeLocal || cfg.Hardware.Input.Screen != [2]int{} {
		t.Fatalf("defaults = %+v, %v", cfg, err)
	}
	cfg.Mode = ModePob
	cfg.Pob.URL = "http://10.0.0.2:8033"
	cfg.Hardware.Input.Corners[2] = Point{0.95, 0.9}
	if err := Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	back, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, cfg) {
		t.Errorf("loaded %+v, saved %+v", back, cfg)
	}
	if filepath.Base(filepath.Join(dir, FileName)) != "io.json" {
		t.Error("the file is not io.json")
	}
}

func TestValidate(t *testing.T) {
	cfg := Defaults()
	if err := cfg.Validate(); err != nil {
		t.Errorf("defaults do not validate: %v", err)
	}
	cfg.Mode = ModePob
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("pob with no address validated: %v", err)
	}
	cfg.Pob.URL = "ftp://x"
	if err := cfg.Validate(); err == nil {
		t.Error("a non-http address validated")
	}
	cfg = Defaults()
	cfg.Mode = ModeHardware
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "screen size is empty") {
		t.Errorf("hardware with no screen size validated: %v", err)
	}
	cfg.Hardware.Input.Screen = [2]int{1920, 1080}
	if err := cfg.Validate(); err != nil {
		t.Errorf("hardware with a screen size did not validate: %v", err)
	}
	cfg.Hardware.Input.Screen = [2]int{1, 1}
	if err := cfg.Validate(); err == nil {
		t.Error("a 1x1 screen validated")
	}
	cfg = Defaults()
	cfg.Mode = "sideways"
	if err := cfg.Validate(); err == nil {
		t.Error("an unknown mode validated")
	}
}

// Whatever address of a Pob was pasted — a page's, an API path, or the
// /pb-xxxx an older one ended in — comes down to the server's root.
func TestServerBase(t *testing.T) {
	for raw, want := range map[string]string{
		"http://10.0.0.2:8033":            "http://10.0.0.2:8033",
		"http://10.0.0.2:8033/":           "http://10.0.0.2:8033",
		"http://10.0.0.2:8033/pb-a703":    "http://10.0.0.2:8033",
		"http://10.0.0.2:8033/view":       "http://10.0.0.2:8033",
		"http://10.0.0.2:8033/api/screen": "http://10.0.0.2:8033",
		" https://desk.local/pb-a703/ ":   "https://desk.local",
	} {
		if got := serverBase(raw); got != want {
			t.Errorf("serverBase(%q) = %q, want %q", raw, got, want)
		}
	}
}

// fakeFFmpeg is a stand-in for ffmpeg that sends one JPEG over and over, the
// way a camera does, and notes each camera it was asked to open.
func fakeFFmpeg(t *testing.T) (path, opened string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script for ffmpeg")
	}
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 64, 48)), nil); err != nil {
		t.Fatal(err)
	}
	frame := filepath.Join(dir, "frame.jpg")
	if err := os.WriteFile(frame, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	opened = filepath.Join(dir, "opened")
	path = filepath.Join(dir, "ffmpeg")
	script := "#!/bin/sh\necho \"$*\" >> '" + opened + "'\nwhile cat '" + frame + "'; do sleep 0.05; done\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, opened
}

func TestPreviewOpensThePickedCamera(t *testing.T) {
	ffmpeg, opened := fakeFFmpeg(t)
	m := New(t.TempDir(), nil)
	m.FFmpeg = func() (string, error) { return ffmpeg, nil }
	defer m.Close()
	opens := func() int {
		data, _ := os.ReadFile(opened)
		return strings.Count(string(data), "\n")
	}

	// Nothing applied, and nothing picked: there is no camera to show.
	if _, _, _, err := m.RawFrame(320, 70, nil); err == nil {
		t.Fatal("a raw frame in local mode with no camera picked")
	}
	// A camera picked is shown without being applied.
	jpg, w, h, err := m.RawFrame(320, 70, &Camera{Device: "7"})
	if err != nil {
		t.Fatal(err)
	}
	if len(jpg) == 0 || w != 64 || h != 48 {
		t.Fatalf("preview is %d bytes, %dx%d", len(jpg), w, h)
	}
	if m.State().Mode != ModeLocal || m.Active() {
		t.Fatal("a preview changed the mode")
	}
	// The same pick again is the same camera, not another one.
	if _, _, _, err := m.RawFrame(320, 70, &Camera{Device: "7"}); err != nil {
		t.Fatal(err)
	}
	if n := opens(); n != 1 {
		t.Fatalf("the camera was opened %d times for one pick", n)
	}
	// Another pick is another camera, and the first is let go.
	first := m.pv
	if _, _, _, err := m.RawFrame(320, 70, &Camera{Device: "8"}); err != nil {
		t.Fatal(err)
	}
	if n := opens(); n != 2 {
		t.Fatalf("%d opens after a second pick", n)
	}
	if !first.failed() {
		t.Fatal("the first preview is still running")
	}
	// A half-typed size does not wake the camera.
	if _, _, _, err := m.RawFrame(320, 70, &Camera{Device: "8", Size: "128"}); err == nil {
		t.Fatal("a size that is not one was taken")
	}
	if n := opens(); n != 2 {
		t.Fatalf("%d opens after a bad size", n)
	}

	// Applied, the picked camera is the running one: its picture is the
	// preview, and no second camera is opened on it.
	cfg := Defaults()
	cfg.Mode = ModeHardware
	cfg.Hardware.Input.Device = "8"
	cfg.Hardware.Output.URL = "http://192.0.2.1/"
	cfg.Hardware.Input.Screen = [2]int{1920, 1080}
	if err := m.Set(cfg); err != nil {
		t.Fatal(err)
	}
	if m.pv != nil {
		t.Fatal("the preview outlived the apply")
	}
	if _, _, _, err := m.RawFrame(320, 70, &Camera{Device: "8"}); err != nil {
		t.Fatal(err)
	}
	if m.pv != nil {
		t.Fatal("a preview was opened on the running camera")
	}
	if n := opens(); n != 3 {
		t.Fatalf("%d opens after applying", n)
	}
	// And a different one beside it is a preview again.
	if _, _, _, err := m.RawFrame(320, 70, &Camera{Device: "9"}); err != nil {
		t.Fatal(err)
	}
	if m.pv == nil || !m.Active() {
		t.Fatal("no preview beside the running camera")
	}
}

// A trackpad scrolls in many small pixel amounts, most under a notch. None of
// them is lost: they add up to the notches the same distance in one go makes.
func TestOperatorScrollKeepsWhatIsUnderANotch(t *testing.T) {
	var got received
	srv := httptest.NewServer(http.HandlerFunc(got.handler))
	defer srv.Close()

	op := newOperator(srv.URL, true, "gui", false)
	for i := 0; i < 20; i++ { // 20 × 12 px = 240 px = 6 notches
		if err := op.scroll(0, 12); err != nil {
			t.Fatal(err)
		}
	}
	notches := 0
	for _, body := range got.all() {
		var x, n int
		if _, err := fmt.Sscanf(body, "mouse=SCROLL(%d,%d)", &x, &n); err != nil {
			t.Fatalf("unexpected command %q", body)
		}
		notches += n
	}
	if notches != -6 {
		t.Errorf("240 px in small steps scrolled %d notches, want -6", notches)
	}

	// Most of a notch, then the few pixels back of a finger lifting: nothing
	// has gone out for the first, so nothing comes back for the second.
	sent := len(got.all())
	for _, dy := range []int{30, -8, -8} {
		if err := op.scroll(0, dy); err != nil {
			t.Fatal(err)
		}
	}
	if extra := got.all()[sent:]; len(extra) != 0 {
		t.Errorf("a scroll under a notch and its slip back sent %q, want nothing", extra)
	}
}

// A relative board is a USB mouse: moved by so much, in steps, and never asked
// whether it positions absolutely; a reset drives it into the corner first.
func TestOperatorRelative(t *testing.T) {
	var got received
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("asked %s %s", r.Method, r.URL.Path)
		}
		got.handler(w, r)
	}))
	defer srv.Close()
	op := newOperator(srv.URL, false, "gui", true)
	op.setBounds(800, 450)
	if err := op.moveTo(320, 20); err != nil { // from home, (20, 20)
		t.Fatal(err)
	}
	_ = op.moveRelative(-5, 7)
	_ = op.press()
	_ = op.release()
	want := []string{"mouse=MOVE(120,0)", "mouse=MOVE(120,0)", "mouse=MOVE(60,0)", "mouse=MOVE(-5,7)", "mouse=PRESS(0,0)", "mouse=RELEASE(0,0)"}
	if all := got.all(); strings.Join(all, " ") != strings.Join(want, " ") {
		t.Errorf("sent %v, want %v", all, want)
	}
	if x, y := op.position(); x != 315 || y != 27 {
		t.Errorf("cursor at (%d, %d), want (315, 27)", x, y)
	}
	got = received{}
	_ = op.reset()
	all := got.all()
	if len(all) < 17 || all[0] != "mouse=MOVE(-120,-120)" || all[len(all)-1] != "mouse=MOVE(20,20)" {
		t.Errorf("reset sent %v", all)
	}
}

// A board whose firmware takes /api/screen is told Pob's screen size when its
// own differs — or is missing — and is then moved as usual. One that refuses
// says why, and is not moved.
func TestOperatorSetsTheBoardsScreen(t *testing.T) {
	cases := []struct {
		name, status string
		refuse       bool
	}{
		{"another screen", `{"device": "pico-hid", "mouse_absolute": true, "screen": [2560, 1440], "screen_set": true}`, false},
		{"no screen yet", `{"device": "pico-hid", "mouse_absolute": false, "screen": null, "screen_set": true}`, false},
		{"refused", `{"device": "pico-hid", "mouse_absolute": true, "screen": [2560, 1440], "screen_set": true}`, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var mu sync.Mutex
			var screens, moves []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				body, _ := io.ReadAll(req.Body)
				switch req.URL.Path {
				case "/api/status":
					_, _ = io.WriteString(w, c.status)
				case "/api/screen":
					screens = append(screens, string(body))
					if c.refuse {
						http.Error(w, "Absolute positioning is off", http.StatusConflict)
					}
				case "/api/control":
					moves = append(moves, string(body))
				}
			}))
			defer srv.Close()
			op := newOperator(srv.URL, false, "gui", false)
			op.setBounds(1920, 1080)
			err := op.moveTo(300, 20)
			mu.Lock()
			defer mu.Unlock()
			if len(screens) != 1 || screens[0] != "1920x1080" {
				t.Errorf("board was told the screen %q, want once 1920x1080", screens)
			}
			if c.refuse {
				if err == nil || !strings.Contains(err.Error(), "Absolute positioning is off") || len(moves) != 0 {
					t.Errorf("a refused screen: moveTo said %v, board saw %q", err, moves)
				}
				return
			}
			if err != nil || len(moves) != 1 || moves[0] != "mouse=MOVE_TO(300,20)" {
				t.Errorf("moveTo said %v, board saw %q", err, moves)
			}
		})
	}
}
