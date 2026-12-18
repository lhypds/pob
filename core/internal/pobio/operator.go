package pobio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"pob/core/internal/bridge"
)

// The output half: the client side of the Operation API in server/command.go,
// which is the grammar the Pob server and the pico-hid board both take as
// text/plain POSTs. One client drives either. Absolutely, both are told where
// the cursor goes with MOVE_TO, in frame pixels — which a board can only take
// when it has absolute positioning on for the same screen size the frame is
// rendered at, so it is asked first (checkBoard). Relatively, a board is a USB
// mouse and is only ever told to move by so much.

// operator sends the commands and keeps the virtual cursor, which in a remote
// mode lives here rather than in the shell — the frame it is drawn into is made
// here too.
type operator struct {
	url    string // where commands are POSTed; "" for none
	status string // a board's /api/status, asked before it is moved; "" for a Pob
	screen string // a board's /api/screen, where it is told the screen size
	pob    bool   // the target is another Pob: it draws its own cursor and takes drag= whole
	// relative: the board is moved by MOVE(dx,dy) rather than MOVE_TO. The
	// cursor kept here is then a guess — the target's acceleration, and its
	// edges, are its own — and is kept only to turn an agent's "go there" into
	// a "go so far".
	relative bool
	cmdKey   string
	client   *http.Client

	mu      sync.Mutex
	x, y    float64 // the virtual cursor, in frame pixels
	w, h    int     // the frame's size, the box the cursor is held in
	lastErr error
	// The screen size the board last agreed to position for, and why it did
	// not when it was last asked.
	checkedW, checkedH int
	boardErr           error
	// Whether the board plays a drag out itself (dragKnown once it has said):
	// firmware with "drag": true in its status takes DRAG and DRAG_TO whole.
	dragKnown, dragTakes bool
	// And whether it takes a recorded drag whole, as drag=x,y,t;….
	dragPathTakes bool
	// What scrolls have asked for and no notch has carried yet, in pixels.
	scrollX, scrollY float64
}

// newOperator takes the server's root — "http://192.168.1.50" — or "" for no
// output, whether it is another Pob rather than a board, and whether a board is
// moved relatively.
func newOperator(base string, pob bool, cmdKey string, relative bool) *operator {
	if cmdKey == "" {
		cmdKey = "gui"
	}
	o := &operator{
		pob:      pob,
		relative: relative && !pob,
		cmdKey:   cmdKey,
		client:   &http.Client{Timeout: 10 * time.Second},
		x:        homeX,
		y:        homeY,
	}
	if base != "" {
		o.url = base + controlPath
		if !pob {
			o.status = base + statusPath
			o.screen = base + screenPath
		}
	}
	return o
}

// Where a reset parks the cursor — the shells' home corner.
const (
	homeX = 20
	homeY = 20
	// maxStep is the furthest one relative move is sent as: past a USB report's
	// signed byte the board splits it anyway, and a long move in one command
	// holds the board for the whole of it.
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
// with it: one MOVE_TO, or relatively the difference from where it was.
func (o *operator) moveTo(x, y float64) error {
	if o.relative {
		o.mu.Lock()
		x, y = o.clampLocked(x, y)
		dx, dy := x-o.x, y-o.y
		o.x, o.y = x, y
		o.mu.Unlock()
		return o.moveBy(dx, dy)
	}
	if err := o.checkBoard(); err != nil {
		return err
	}
	o.mu.Lock()
	x, y = o.clampLocked(x, y)
	o.x, o.y = x, y
	o.mu.Unlock()
	return o.post(fmt.Sprintf("mouse=MOVE_TO(%d,%d)", int(math.Round(x)), int(math.Round(y))))
}

func (o *operator) moveRelative(dx, dy float64) error {
	if o.relative {
		// Sent as asked, not as the guessed cursor's box would cut it: the
		// box is only a guess, and the target's own edge stops the pointer.
		o.mu.Lock()
		o.x, o.y = o.clampLocked(o.x+dx, o.y+dy)
		o.mu.Unlock()
		return o.moveBy(dx, dy)
	}
	o.mu.Lock()
	x, y := o.x+dx, o.y+dy
	o.mu.Unlock()
	return o.moveTo(x, y)
}

// moveBy sends a relative move, in steps a board takes at once.
func (o *operator) moveBy(dx, dy float64) error {
	rx, ry := int(math.Round(dx)), int(math.Round(dy))
	for rx != 0 || ry != 0 {
		sx, sy := clampStep(rx), clampStep(ry)
		if err := o.post(fmt.Sprintf("mouse=MOVE(%d,%d)", sx, sy)); err != nil {
			return err
		}
		rx -= sx
		ry -= sy
	}
	return nil
}

func clampStep(v int) int {
	return max(-maxStep, min(maxStep, v))
}

// reset sends the cursor home. Relatively, the board has no idea where its
// pointer is, so it is driven into the top-left corner first — further than any
// screen is wide — and home is measured from there.
func (o *operator) reset() error {
	if o.relative {
		o.mu.Lock()
		span := math.Max(2000, math.Max(float64(o.w), float64(o.h)))
		o.mu.Unlock()
		for i := 0; i < int(math.Ceil(span/maxStep))+2; i++ {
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

// checkBoard makes sure a board puts a MOVE_TO where it is meant to go: it
// must have absolute positioning on, for the same screen size this side
// renders its frame at. A size it agreed to is not asked about again; a
// refusal is, at the next move, so a board set up meanwhile is taken without
// applying the IO settings again. A Pob needs no asking.
func (o *operator) checkBoard() error {
	if o.status == "" || o.relative {
		return nil
	}
	o.mu.Lock()
	w, h := o.w, o.h
	agreed := w > 0 && w == o.checkedW && h == o.checkedH
	o.mu.Unlock()
	if agreed {
		return nil
	}
	err := o.askBoard(w, h)
	o.mu.Lock()
	if err == nil {
		o.checkedW, o.checkedH = w, h
	}
	o.boardErr = err
	o.mu.Unlock()
	if err != nil {
		o.setErr(err)
	}
	return err
}

func (o *operator) askBoard(w, h int) error {
	if w <= 0 || h <= 0 {
		return errors.New("the screen size is not set")
	}
	st, err := o.boardStatus()
	if err != nil {
		return err
	}
	// Firmware that takes /api/screen is told the size rather than asked to
	// have it edited in: Screen here is the one that counts.
	if st.ScreenSet && (!st.MouseAbsolute || len(st.Screen) != 2 || st.Screen[0] != w || st.Screen[1] != h) {
		return o.setBoardScreen(w, h)
	}
	if !st.MouseAbsolute {
		return fmt.Errorf("the board does not position absolutely: put MOUSE_ABSOLUTE=1, SCREEN_WIDTH=%d and SCREEN_HEIGHT=%d in its settings.toml, update its boot.py and code.py, then unplug and replug it", w, h)
	}
	if len(st.Screen) != 2 || st.Screen[0] != w || st.Screen[1] != h {
		return fmt.Errorf("the board's screen is %s but the Screen set here is %dx%d: they must be the same — update the board's firmware so Pob sets it, change SCREEN_WIDTH and SCREEN_HEIGHT on the board, or change Screen here", screenText(st.Screen), w, h)
	}
	return nil
}

// setBoardScreen tells the board the screen size MOVE_TO's points are pixels
// of. It takes it at once, and keeps it in its settings.toml.
func (o *operator) setBoardScreen(w, h int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.screen, strings.NewReader(fmt.Sprintf("%dx%d", w, h)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/plain")
	resp, err := o.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(body))
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("the board did not take the screen size %dx%d: %s", w, h, msg)
	}
	return nil
}

// boardState is what a board's /api/status says, as far as moving it goes.
type boardState struct {
	MouseAbsolute bool  `json:"mouse_absolute"`
	Screen        []int `json:"screen"`
	Drag          bool  `json:"drag"`
	DragPath      bool  `json:"drag_path"`
	// ScreenSet: it takes POST /api/screen.
	ScreenSet bool `json:"screen_set"`
}

// boardStatus asks the board for its status. Whatever it answers settles
// whether it takes a whole drag, so the next drag need not ask again; only one
// it never answered is asked again.
func (o *operator) boardStatus() (boardState, error) {
	var st boardState
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.status, nil)
	if err != nil {
		return st, err
	}
	resp, err := o.client.Do(req)
	if err != nil {
		return st, err
	}
	defer resp.Body.Close()
	ok := resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&st) == nil
	o.mu.Lock()
	o.dragKnown, o.dragTakes, o.dragPathTakes = true, ok && st.Drag, ok && st.DragPath
	o.mu.Unlock()
	if !ok {
		return boardState{}, fmt.Errorf("%s did not say whether the board positions absolutely — update its firmware", o.status)
	}
	return st, nil
}

// takesDrag says whether the target is a board that plays a drag out itself.
// A Pob is not asked: it times a PRESS, MOVE_TO, RELEASE itself and replays it
// as it came, with the waits between them.
func (o *operator) takesDrag() bool {
	if o.status == "" {
		return false
	}
	o.mu.Lock()
	known, takes := o.dragKnown, o.dragTakes
	o.mu.Unlock()
	if known {
		return takes
	}
	st, err := o.boardStatus()
	return err == nil && st.Drag
}

// takesDragPath says whether the target is a board that plays a recorded drag
// out itself, from one drag=. Only absolutely: the path is points on the
// screen.
func (o *operator) takesDragPath() bool {
	if o.status == "" || o.relative || !o.takesDrag() {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.dragPathTakes
}

func screenText(s []int) string {
	if len(s) != 2 {
		return "not set"
	}
	return fmt.Sprintf("%dx%d", s[0], s[1])
}

// boardError is why the board last refused to be moved, or nil.
func (o *operator) boardError() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.boardErr
}

func (o *operator) click() error       { return o.post("mouse=CLICK(0,0)") }
func (o *operator) press() error       { return o.post("mouse=PRESS(0,0)") }
func (o *operator) release() error     { return o.post("mouse=RELEASE(0,0)") }
func (o *operator) rightClick() error  { return o.post("mouse=RIGHT_CLICK(0,0)") }
func (o *operator) doubleClick() error { return o.post("mouse=DOUBLE_CLICK(0,0)") }

// boardDragGlide is how long a board's DRAG takes to get from one end to the
// other: its 20 steps, 16ms apart.
const boardDragGlide = 20 * 16 * time.Millisecond

// drag presses where the cursor is, holds, moves, rests, and lets go — which
// both targets play out as one drag. The board is asked first, so a refusal
// cannot leave the button held.
//
// A board whose firmware takes it is sent the drag whole, as DRAG_TO or
// relatively DRAG, and times the hold and the stay itself: sent a command at a
// time, the hold is the PC's sleep plus whatever the network adds or takes
// away, and an app that tells a drag by the hold — Chrome's tab strip — can
// miss it. The board answers before it plays the drag, so it is waited out
// here: whatever comes next, a screenshot above all, comes after the drop.
func (o *operator) drag(dx, dy float64, timing bridge.DragTiming) error {
	if err := o.checkBoard(); err != nil {
		return err
	}
	timing = timing.Clamped()
	if o.takesDrag() {
		o.mu.Lock()
		x, y := o.clampLocked(o.x+dx, o.y+dy)
		o.x, o.y = x, y
		o.mu.Unlock()
		var cmd string
		if o.relative {
			// As asked, not as the guessed cursor's box would cut it — the
			// same as a relative move.
			cmd = fmt.Sprintf("mouse=DRAG(%d,%d,%d,%d)", int(math.Round(dx)), int(math.Round(dy)), timing.Hold, timing.Stay)
		} else {
			cmd = fmt.Sprintf("mouse=DRAG_TO(%d,%d,%d,%d)", int(math.Round(x)), int(math.Round(y)), timing.Hold, timing.Stay)
		}
		if err := o.post(cmd); err != nil {
			return err
		}
		time.Sleep(time.Duration(timing.Hold+timing.Stay)*time.Millisecond + boardDragGlide)
		return nil
	}
	if err := o.post("mouse=PRESS(0,0)"); err != nil {
		return err
	}
	time.Sleep(time.Duration(timing.Hold) * time.Millisecond)
	if err := o.moveRelative(dx, dy); err != nil {
		_ = o.post("mouse=RELEASE(0,0)")
		return err
	}
	time.Sleep(time.Duration(timing.Stay) * time.Millisecond)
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
	if o.pob {
		last := points[len(points)-1]
		o.mu.Lock()
		o.x, o.y = o.clampLocked(last.x, last.y)
		o.mu.Unlock()
		return o.post("drag=" + path)
	}
	if err := o.checkBoard(); err != nil {
		return err
	}
	if o.takesDragPath() {
		// The board plays it, in its own time, from one request — and
		// answers before it does, so it is waited out here.
		o.mu.Lock()
		for i := range points {
			points[i].x, points[i].y = o.clampLocked(points[i].x, points[i].y)
		}
		last := points[len(points)-1]
		o.x, o.y = last.x, last.y
		o.mu.Unlock()
		if err := o.post("drag=" + boardDragPath(points)); err != nil {
			return err
		}
		time.Sleep(time.Duration(last.ms-points[0].ms) * time.Millisecond)
		return nil
	}
	if err := o.moveTo(points[0].x, points[0].y); err != nil {
		return err
	}
	if err := o.post("mouse=PRESS(0,0)"); err != nil {
		return err
	}
	// Walked a point at a time, one request each. A page records a point
	// every few milliseconds, far more often than a board answers, so a point
	// whose time has come while an earlier one was being sent is passed over
	// for the latest one due: the drag keeps to the time it was made in rather
	// than falling ever further behind, and the board is asked only as often
	// as it answers. The last point is always sent. A move that does not go
	// through is tried again before the drag is given up — let go where it
	// got to, the drop would land halfway.
	started := time.Now()
	for i := 1; i < len(points); i++ {
		p := points[i]
		if wait := time.Duration(p.ms)*time.Millisecond - time.Since(started); wait > 0 {
			time.Sleep(wait)
		}
		for i+1 < len(points) && time.Duration(points[i+1].ms)*time.Millisecond <= time.Since(started) {
			i++
			p = points[i]
		}
		if err := o.retryMove(p.x, p.y); err != nil {
			_ = o.post("mouse=RELEASE(0,0)")
			return err
		}
	}
	return o.post("mouse=RELEASE(0,0)")
}

// dragMoveTries is how many times a move in the middle of a drag is sent
// before the drag is given up.
const dragMoveTries = 3

func (o *operator) retryMove(x, y float64) error {
	var err error
	for try := 0; try < dragMoveTries; try++ {
		if err = o.moveTo(x, y); err == nil {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return err
}

// boardPathBytes is the most of a drag= a board is sent: it reads a request
// of at most 8KB, headers and all.
const boardPathBytes = 7000

// boardDragPath writes a drag for a board: whole pixels, times from the first
// point, and thinned out — fewer points, each further apart in time — until it
// fits what the board reads. The first and the last point always stay, so the
// drag is picked up and dropped where it was.
func boardDragPath(points []dragPoint) string {
	write := func(gap int) string {
		var out strings.Builder
		base, lastKept := points[0].ms, -1<<31
		for i, p := range points {
			if i != 0 && i != len(points)-1 && p.ms-lastKept < gap {
				continue
			}
			lastKept = p.ms
			if out.Len() > 0 {
				out.WriteByte(';')
			}
			fmt.Fprintf(&out, "%d,%d,%d", int(math.Round(p.x)), int(math.Round(p.y)), p.ms-base)
		}
		return out.String()
	}
	gap := 0
	for {
		path := write(gap)
		if len(path) <= boardPathBytes {
			return path
		}
		gap = max(16, gap*2)
	}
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
