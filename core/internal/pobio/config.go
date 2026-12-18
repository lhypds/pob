// Package pobio is where Pob's perception and operation go when they do not go
// to the window: another Pob's view and control, or a webcam pointed at a screen
// and a pico-hid board plugged into the machine it shows.
//
// Everything above the bridge — a macro replay, the MCP tools, the Pob server,
// the `pob` CLI — keeps calling the bridge exactly as it did; the bridge asks
// here first, and with a remote in place the frame comes from the remote and
// the clicks go to it. The window shows the frame it is working from instead of
// the desktop behind it, so what is on screen is still what the agent sees.
package pobio

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// The three places a frame can come from and a click can go to.
const (
	ModeLocal    = "local"    // the window: the desktop behind it, the shell's own mouse and keyboard
	ModePob      = "pob"      // another Pob instance, view and control together, by its address
	ModeHardware = "hardware" // a webcam or an image source, and a pico-hid board's API
)

// Input kinds for ModeHardware.
const (
	InputWebcam = "webcam" // a camera on this machine, read through ffmpeg
	InputURL    = "url"    // a picture on the network: a snapshot URL refetched, or an MJPEG stream
)

// How the board moves the pointer, for ModeHardware.
const (
	// MouseAbsolute puts the pointer at a position with MOVE_TO: a click on the
	// picture lands where it was made. The board needs MOUSE_ABSOLUTE on, for
	// the same screen size as the frame.
	MouseAbsolute = "absolute"
	// MouseRelative moves it by so much, the way any USB mouse does, and the
	// window is a touchpad for it: no setting on the board, but where the
	// pointer is is only known from the picture.
	MouseRelative = "relative"
	// MouseFollow positions absolutely, as MouseAbsolute does, but the
	// pointer follows the operator's own: wherever the mouse is over the
	// picture the target's pointer is put, the operator's is hidden there, and
	// a button pressed or let go is pressed or let go on the target.
	MouseFollow = "follow"
)

// Point is a position in some picture's pixels, or normalised to 0–1 of it
// when it is one of a Config's corners.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Config is <instance>/io.json: which of the three the instance is set to, and
// what each needs. All three blocks are kept however the mode is set, so
// switching back and forth does not mean typing the addresses again.
type Config struct {
	Mode     string    `json:"mode"`
	Pob      PobTarget `json:"pob"`
	Hardware Hardware  `json:"hardware"`
}

// PobTarget is another Pob: its Operation API address, which is both where its
// frame is read from (GET) and where commands are sent (POST). One address, since
// the two are one machine — see docs/Pob/10_Operation API.md.
type PobTarget struct {
	URL string `json:"url"`
}

// Hardware is a screen looked at through a camera and driven through a board.
type Hardware struct {
	Input  HardwareInput  `json:"input"`
	Output HardwareOutput `json:"output"`
}

// HardwareInput is where the picture comes from and how it is straightened.
type HardwareInput struct {
	Kind string `json:"kind"`
	// Device names the camera for ffmpeg: an index or a name on macOS, a
	// /dev/video path on Linux, a DirectShow name on Windows. Empty is the
	// first one.
	Device string `json:"device"`
	// Size and FPS are passed to the camera when set ("1280x720", 30); a camera
	// that refuses a rate it does not have is told so by ffmpeg, which is why
	// they are not guessed.
	Size string `json:"size"`
	FPS  int    `json:"fps"`
	// URL is the picture when Kind is InputURL.
	URL string `json:"url"`
	// Corners are where the screen's four corners sit in the camera's picture —
	// top-left, top-right, bottom-right, bottom-left — as fractions of its
	// width and height, so a camera that changes resolution keeps them.
	Corners [4]Point `json:"corners"`
	// K1 and K2 are the lens's radial distortion, the coefficients of the usual
	// r² and r⁴ model: a wide-angle webcam bows the screen's edges outward, and a
	// small negative K1 bows them back.
	K1 float64 `json:"k1"`
	K2 float64 `json:"k2"`
	// Screen is the resolution the straightened picture is rendered at — the
	// target machine's own, so a pixel in the frame is a pixel on its screen and
	// a MOVE_TO is in its pixels. It has to be given: there is no guessing it,
	// and the board must be set to the same size.
	Screen [2]int `json:"screen"`
}

// HardwareOutput is the board: pico-hid's HTTP API, which the Pob server speaks
// too, so the same address can also be another Pob.
type HardwareOutput struct {
	// URL is the board's address; commands go to /api/control under it.
	URL string `json:"url"`
	// CmdKey is what Pob's "cmd" modifier is sent as — "gui" for a Mac behind
	// the board (the key beside the space bar), "ctrl" for Windows or Linux.
	// The board does not know what it is plugged into, and neither does Pob.
	// Set in io.json only: the dialog does not show it.
	CmdKey string `json:"cmd_key"`
	// Mouse is MouseAbsolute, MouseRelative or MouseFollow.
	Mouse string `json:"mouse"`
}

// Defaults is what an instance has before anything is set: local, with the
// usual guesses filled into the other two blocks so the dialog has something
// to show.
func Defaults() Config {
	return Config{
		Mode: ModeLocal,
		Hardware: Hardware{
			Input: HardwareInput{
				Kind:    InputWebcam,
				Corners: [4]Point{{0.1, 0.1}, {0.9, 0.1}, {0.9, 0.9}, {0.1, 0.9}},
			},
			Output: HardwareOutput{CmdKey: "gui", Mouse: MouseAbsolute},
		},
	}
}

// FileName is the file the config is kept in, inside the instance directory.
const FileName = "io.json"

// Load reads <dir>/io.json, or the defaults when there is none. A file that
// cannot be read is the defaults too, said in the error so it can be logged.
func Load(dir string) (Config, error) {
	cfg := Defaults()
	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Defaults(), fmt.Errorf("%s: %w", FileName, err)
	}
	cfg.normalize()
	return cfg, nil
}

// Save writes the config to <dir>/io.json.
func Save(dir string, cfg Config) error {
	cfg.normalize()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, FileName), append(data, '\n'), 0o644)
}

// normalize fills what a hand-edited or partial file leaves out, so the rest of
// the package can read the struct without checking every field.
func (c *Config) normalize() {
	def := Defaults()
	c.Mode = strings.ToLower(strings.TrimSpace(c.Mode))
	if c.Mode == "" {
		c.Mode = ModeLocal
	}
	c.Pob.URL = strings.TrimSpace(c.Pob.URL)
	in := &c.Hardware.Input
	in.Kind = strings.ToLower(strings.TrimSpace(in.Kind))
	if in.Kind == "" {
		in.Kind = InputWebcam
	}
	in.Device = strings.TrimSpace(in.Device)
	in.Size = strings.TrimSpace(in.Size)
	in.URL = strings.TrimSpace(in.URL)
	if in.Screen[0] < 0 || in.Screen[1] < 0 {
		in.Screen = [2]int{}
	}
	// Corners all at zero is a file that never had them; the default frame is a
	// better start than a quad with no area.
	var zero [4]Point
	if in.Corners == zero {
		in.Corners = def.Hardware.Input.Corners
	}
	out := &c.Hardware.Output
	out.URL = strings.TrimSpace(out.URL)
	out.CmdKey = strings.ToLower(strings.TrimSpace(out.CmdKey))
	if out.CmdKey == "" {
		out.CmdKey = "gui"
	}
	out.Mouse = strings.ToLower(strings.TrimSpace(out.Mouse))
	if out.Mouse == "" {
		out.Mouse = MouseAbsolute
	}
}

// Validate says what is wrong with a config before anything is started from
// it, so the dialog can show the reason rather than a source that quietly does
// not come up.
func (c Config) Validate() error {
	switch c.Mode {
	case ModeLocal:
		return nil
	case ModePob:
		if c.Pob.URL == "" {
			return errors.New("the Pob address is empty — http://<machine>:8033")
		}
		return checkURL(c.Pob.URL)
	case ModeHardware:
		in := c.Hardware.Input
		switch in.Kind {
		case InputWebcam:
		case InputURL:
			if in.URL == "" {
				return errors.New("the image source address is empty")
			}
			if err := checkURL(in.URL); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unknown input kind %q: webcam or url", in.Kind)
		}
		if in.Screen[0] == 0 || in.Screen[1] == 0 {
			return errors.New("the screen size is empty — the resolution of the machine being driven, 1920 × 1080 say, which the board's SCREEN_WIDTH and SCREEN_HEIGHT must match")
		}
		if in.Screen[0] < 16 || in.Screen[1] < 16 || in.Screen[0] > 8192 || in.Screen[1] > 8192 {
			return fmt.Errorf("the screen size %dx%d is not one a screen has", in.Screen[0], in.Screen[1])
		}
		for i, p := range in.Corners {
			if p.X < -0.5 || p.X > 1.5 || p.Y < -0.5 || p.Y > 1.5 {
				return fmt.Errorf("corner %d is off the picture", i+1)
			}
		}
		if c.Hardware.Output.URL != "" {
			if err := checkURL(c.Hardware.Output.URL); err != nil {
				return err
			}
		}
		if ck := c.Hardware.Output.CmdKey; ck != "gui" && ck != "ctrl" {
			return fmt.Errorf("cmd_key is %q: gui or ctrl", ck)
		}
		if m := c.Hardware.Output.Mouse; m != MouseAbsolute && m != MouseRelative && m != MouseFollow {
			return fmt.Errorf("mouse is %q: absolute, relative or follow", m)
		}
		return nil
	default:
		return fmt.Errorf("unknown mode %q: local, pob or hardware", c.Mode)
	}
}

// controlPath is where a Pob and a board both take commands, and statusPath
// where they say what they are.
const (
	controlPath = "/api/control"
	statusPath  = "/api/status"
	// screenPath is where a board is told the screen size it positions for.
	screenPath = "/api/screen"
)

// serverBase reduces whatever address of a Pob or a board was typed or pasted
// to the server's root — "http://192.168.1.41:8033" — which is what its API paths are
// appended to. Anything after the port is dropped: a page's address copied out
// of a browser (/view, /control), an API path, or the /pb-xxxx an older Pob's address
// ended in, which a saved io.json may still carry.
func serverBase(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return strings.TrimRight(raw, "/")
	}
	return u.Scheme + "://" + u.Host
}

func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%q is not an http address", raw)
	}
	return nil
}
