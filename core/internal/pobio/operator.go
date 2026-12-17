package pobio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

// The output half: the client side of the Operation API in server/command.go,
// which is the grammar the Pob server and the pico-hid board both take as
// text/plain POSTs. One client drives either; the one difference is that a Pob
// takes MOVE_TO, while a board is a USB mouse and only ever moves by so much.

// operator sends the commands and keeps the virtual cursor, which in a remote
// mode lives here rather than in the shell — the frame it is drawn into is made
// here too.
type operator struct {
	url      string
	absolute bool // MOVE_TO works: the target is a Pob
	cmdKey   string
	scale    float64
	client   *http.Client

	mu      sync.Mutex
	x, y    float64 // the virtual cursor, in frame pixels
	w, h    int     // the frame's size, the box the cursor is held in
	lastErr error
	// What scrolls have asked for and no notch has carried yet, in pixels.
	scrollX, scrollY float64
}

// newOperator takes the full address commands are POSTed to, or "" for none.
func newOperator(url string, absolute bool, cmdKey string, scale float64) *operator {
	if scale <= 0 {
		scale = 1
	}
	if cmdKey == "" {
		cmdKey = "gui"
	}
	return &operator{
		url:      url,
		absolute: absolute,
		cmdKey:   cmdKey,
		scale:    scale,
		client:   &http.Client{Timeout: 10 * time.Second},
		x:        homeX,
		y:        homeY,
	}
}

// Where a reset parks the cursor — the shells' home corner.
const (
	homeX = 20
	homeY = 20
	// maxStep is the furthest one relative move is sent as: a USB mouse report
	// carries a signed byte per axis, and a board that is handed more may clip
	// it. A long move is several commands.
	maxStep = 120
)

// post sends one command body and waits for the answer, which is what paces the
// next one — the same ordering rule the web pages follow.
func (o *operator) post(body string) error {
	if o.url == "" {
		return errors.New("no output address is set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.url, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/plain")
	resp, err := o.client.Do(req)
	if err != nil {
		o.setErr(err)
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		err := fmt.Errorf("%s answered %s", o.url, resp.Status)
		o.setErr(err)
		return err
	}
	o.setErr(nil)
	return nil
}

func (o *operator) setErr(err error) {
	o.mu.Lock()
	o.lastErr = err
	o.mu.Unlock()
}

// setBounds is told the frame's size, so the cursor stays inside it.
func (o *operator) setBounds(w, h int) {
	o.mu.Lock()
	o.w, o.h = w, h
	o.x, o.y = o.clampLocked(o.x, o.y)
	o.mu.Unlock()
}

func (o *operator) clampLocked(x, y float64) (float64, float64) {
	if o.w > 0 && o.h > 0 {
		x = math.Min(math.Max(x, 0), float64(o.w-1))
		y = math.Min(math.Max(y, 0), float64(o.h-1))
	}
	return x, y
}

func (o *operator) position() (int, int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return int(math.Round(o.x)), int(math.Round(o.y))
}

// moveTo puts the cursor at (x, y) in frame pixels and the target's pointer
// with it: one MOVE_TO for a Pob, a run of relative moves for a board.
func (o *operator) moveTo(x, y float64) error {
	o.mu.Lock()
	x, y = o.clampLocked(x, y)
	dx, dy := x-o.x, y-o.y
	o.x, o.y = x, y
	o.mu.Unlock()
	if o.absolute {
		return o.post(fmt.Sprintf("mouse=MOVE_TO(%d,%d)", int(math.Round(x)), int(math.Round(y))))
	}
	return o.moveBy(dx, dy)
}

func (o *operator) moveRelative(dx, dy float64) error {
	o.mu.Lock()
	x, y := o.clampLocked(o.x+dx, o.y+dy)
	dx, dy = x-o.x, y-o.y
	o.x, o.y = x, y
	o.mu.Unlock()
	if o.absolute {
		return o.post(fmt.Sprintf("mouse=MOVE_TO(%d,%d)", int(math.Round(x)), int(math.Round(y))))
	}
	return o.moveBy(dx, dy)
}

// moveBy sends a relative move in steps a board can take, scaled.
func (o *operator) moveBy(dx, dy float64) error {
	rx := int(math.Round(dx * o.scale))
	ry := int(math.Round(dy * o.scale))
	for rx != 0 || ry != 0 {
		sx := clampStep(rx)
		sy := clampStep(ry)
		if err := o.post(fmt.Sprintf("mouse=MOVE(%d,%d)", sx, sy)); err != nil {
			return err
		}
		rx -= sx
		ry -= sy
	}
	return nil
}

func clampStep(v int) int {
	if v > maxStep {
		return maxStep
	}
	if v < -maxStep {
		return -maxStep
	}
	return v
}

// reset sends the cursor home. A board has no idea where its pointer is, so it
// is driven into the top-left corner first — further than any screen is wide —
// and the home position measured from there.
func (o *operator) reset() error {
	if !o.absolute {
		o.mu.Lock()
		w, h := o.w, o.h
		o.mu.Unlock()
		span := math.Max(float64(w), float64(h))
		if span < 2000 {
			span = 2000
		}
		steps := int(math.Ceil(span*o.scale/maxStep)) + 2
		for i := 0; i < steps; i++ {
			if err := o.post(fmt.Sprintf("mouse=MOVE(%d,%d)", -maxStep, -maxStep)); err != nil {
				return err
			}
		}
		o.mu.Lock()
		o.x, o.y = 0, 0
		o.mu.Unlock()
	}
	return o.moveTo(homeX, homeY)
}

func (o *operator) click() error       { return o.post("mouse=CLICK(0,0)") }
func (o *operator) rightClick() error  { return o.post("mouse=RIGHT_CLICK(0,0)") }
func (o *operator) doubleClick() error { return o.post("mouse=DOUBLE_CLICK(0,0)") }

// drag presses where the cursor is, moves, and lets go — which both targets
// play out as one drag.
func (o *operator) drag(dx, dy float64) error {
	if err := o.post("mouse=PRESS(0,0)"); err != nil {
		return err
	}
	if err := o.moveRelative(dx, dy); err != nil {
		return err
	}
	return o.post("mouse=RELEASE(0,0)")
}

// dragPath replays a recorded drag — "x,y,t;x,y,t;…", absolute frame pixels
// and milliseconds since the press. A Pob takes the path as it is, in one
// command, and plays it out with its own timing; a board is walked along it:
// pressed at the first point, moved to each later one at its own time, let go
// at the last.
func (o *operator) dragPath(path string) error {
	points, err := parseDragPath(path)
	if err != nil {
		return err
	}
	if o.absolute {
		last := points[len(points)-1]
		o.mu.Lock()
		o.x, o.y = o.clampLocked(last.x, last.y)
		o.mu.Unlock()
		return o.post("drag=" + path)
	}
	if err := o.moveTo(points[0].x, points[0].y); err != nil {
		return err
	}
	if err := o.post("mouse=PRESS(0,0)"); err != nil {
		return err
	}
	started := time.Now()
	for _, p := range points[1:] {
		if wait := time.Duration(p.ms)*time.Millisecond - time.Since(started); wait > 0 {
			time.Sleep(wait)
		}
		if err := o.moveTo(p.x, p.y); err != nil {
			_ = o.post("mouse=RELEASE(0,0)")
			return err
		}
	}
	return o.post("mouse=RELEASE(0,0)")
}

type dragPoint struct {
	x, y float64
	ms   int
}

// maxDragMillis bounds a point's time the way the Pob server bounds its own,
// so a path with a nonsense timestamp cannot hold the board for an hour.
const maxDragMillis = 60000

func parseDragPath(path string) ([]dragPoint, error) {
	var points []dragPoint
	for _, part := range strings.Split(strings.TrimSpace(path), ";") {
		if part == "" {
			continue
		}
		var p dragPoint
		if _, err := fmt.Sscanf(part, "%f,%f,%d", &p.x, &p.y, &p.ms); err != nil {
			return nil, fmt.Errorf("bad drag path point %q", part)
		}
		if p.ms < 0 {
			p.ms = 0
		}
		if p.ms > maxDragMillis {
			p.ms = maxDragMillis
		}
		points = append(points, p)
	}
	if len(points) == 0 {
		return nil, errors.New("empty drag path")
	}
	return points, nil
}

// scrollPixelsPerNotch is the Pob server's own number, so a pixel scroll here is
// the notch count there and comes back out as the same pixels.
const scrollPixelsPerNotch = 40

func (o *operator) scroll(dx, dy int) error {
	// The API counts whole notches; a trackpad's scroll arrives as many small
	// pixel amounts, most of them under a notch. What does not make a notch is
	// kept for the next call rather than dropped, or a slow scroll would go
	// nowhere and a fast one would stop short.
	//
	// Only whole notches go out, never the nearest one: rounding up sends
	// distance nobody scrolled yet, and the few pixels a finger slips back as
	// it lifts would then take a whole notch off again — every scroll ending
	// with a step backwards.
	o.mu.Lock()
	o.scrollX = carryScroll(o.scrollX, dx)
	o.scrollY = carryScroll(o.scrollY, dy)
	nx := int(o.scrollX / scrollPixelsPerNotch)
	ny := int(o.scrollY / scrollPixelsPerNotch)
	o.scrollX -= float64(nx * scrollPixelsPerNotch)
	o.scrollY -= float64(ny * scrollPixelsPerNotch)
	o.mu.Unlock()
	if nx == 0 && ny == 0 {
		return nil
	}
	// Positive scrolls up there; Pob counts pixels downwards.
	return o.post(fmt.Sprintf("mouse=SCROLL(%d,%d)", nx, -ny))
}

// carryScroll adds a scroll to what is still owed on its axis. Turning round
// starts from nothing: what was owed the other way was never seen, and making
// the new direction pay it back first would be a dead stretch at every turn.
func carryScroll(owed float64, d int) float64 {
	if (owed > 0 && d < 0) || (owed < 0 && d > 0) {
		owed = 0
	}
	return owed + float64(d)
}

// typeText sends text as typing, with each newline as the ENTER key — a form or
// a shell waiting for the keypress sees nothing in a newline typed as text.
func (o *operator) typeText(text string) error {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			if err := o.post("keycode=ENTER"); err != nil {
				return err
			}
		}
		if line == "" {
			continue
		}
		if err := o.post("typing=" + line); err != nil {
			return err
		}
	}
	return nil
}

func (o *operator) keyPress(key string) error {
	chord, ok := apiKey(key, o.cmdKey)
	if !ok {
		return fmt.Errorf("Unknown key: %s", key)
	}
	return o.post("keycode=" + chord)
}

// --- key names -----------------------------------------------------------------

// Pob's keyPress vocabulary to the API's (the HID usage names the board and the
// Pob server take — the reverse of server/keys.go).
var apiKeyNames = map[string]string{
	"return": "ENTER", "enter": "ENTER",
	"tab": "TAB", "space": "SPACE",
	"backspace": "BACKSPACE", "delete": "BACKSPACE",
	"forwarddelete": "DELETE",
	"escape":        "ESCAPE", "esc": "ESCAPE",
	"insert": "INSERT", "home": "HOME", "end": "END",
	"pageup": "PAGE_UP", "pagedown": "PAGE_DOWN",
	"capslock": "CAPS_LOCK", "printscreen": "PRINT_SCREEN",
	"scrolllock": "SCROLL_LOCK", "pause": "PAUSE", "menu": "APPLICATION",
	"up": "UP", "down": "DOWN", "left": "LEFT", "right": "RIGHT",
	"minus": "MINUS", "equals": "EQUALS",
	"leftbracket": "LEFT_BRACKET", "rightbracket": "RIGHT_BRACKET",
	"backslash": "BACKSLASH", "semicolon": "SEMICOLON", "quote": "QUOTE",
	"grave": "GRAVE_ACCENT", "comma": "COMMA", "period": "PERIOD", "slash": "FORWARD_SLASH",
}

var apiModifiers = map[string]string{
	"ctrl": "CTRL", "control": "CTRL",
	"alt": "ALT", "option": "ALT", "opt": "ALT",
	"shift": "SHIFT",
	"gui":   "GUI", "win": "GUI", "super": "GUI", "meta": "GUI",
}

// apiKey turns "cmd+shift+t" into "GUI+SHIFT+t" (or "CTRL+SHIFT+t", as cmdKey
// says). A single character goes through as written: both targets read one.
func apiKey(key, cmdKey string) (string, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", false
	}
	var name string
	var mods []string
	if strings.HasSuffix(key, "+") {
		name = "+"
		mods = strings.Split(strings.TrimSuffix(key, "+"), "+")
	} else {
		parts := strings.Split(key, "+")
		name = parts[len(parts)-1]
		mods = parts[:len(parts)-1]
	}
	var out []string
	for _, m := range mods {
		m = strings.ToLower(strings.TrimSpace(m))
		if m == "" {
			continue
		}
		if m == "cmd" || m == "command" {
			out = append(out, strings.ToUpper(cmdKey))
			continue
		}
		api, ok := apiModifiers[m]
		if !ok {
			return "", false
		}
		out = append(out, api)
	}
	lower := strings.ToLower(name)
	switch {
	case len([]rune(name)) == 1:
		// A letter is sent lower-case: an upper-case one would be read as the
		// shifted key, which is not what keyPress("A") means in Pob.
		if name >= "A" && name <= "Z" {
			name = lower
		}
	case apiKeyNames[lower] != "":
		name = apiKeyNames[lower]
	case len(lower) >= 2 && lower[0] == 'f' && isDigits(lower[1:]):
		name = strings.ToUpper(lower)
	default:
		return "", false
	}
	return strings.Join(append(out, name), "+"), true
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
