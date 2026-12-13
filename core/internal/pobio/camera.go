package pobio

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// How ffmpeg opens a camera on each platform, and how it lists them. The
// device grammar is each capture library's own, which is why the name a user
// picks in the dialog is handed through unchanged.

// Device is one camera the machine has.
type Device struct {
	// ID is what goes in HardwareInput.Device to pick it.
	ID   string `json:"id"`
	Name string `json:"name"`
}

// cameraInputArgs is the ffmpeg input half for a camera: the capture format,
// the size and rate when they were set, and the device.
func cameraInputArgs(in HardwareInput) []string {
	var args []string
	switch runtime.GOOS {
	case "darwin":
		args = append(args, "-f", "avfoundation")
		// AVFoundation refuses a rate the camera does not list, and ffmpeg's
		// own default is 29.97, which no Mac camera lists: without a rate
		// here every camera fails to open. 30 is the one they all have.
		fps := in.FPS
		if fps <= 0 {
			fps = 30
		}
		args = append(args, "-framerate", strconv.Itoa(fps))
		if in.Size != "" {
			args = append(args, "-video_size", in.Size)
		}
		device := in.Device
		if device == "" {
			device = "0"
		}
		// "<video>:<audio>" — none of the audio.
		args = append(args, "-i", device+":none")
	case "windows":
		args = append(args, "-f", "dshow")
		if in.FPS > 0 {
			args = append(args, "-framerate", strconv.Itoa(in.FPS))
		}
		if in.Size != "" {
			args = append(args, "-video_size", in.Size)
		}
		device := in.Device
		if device == "" {
			if list, err := listDevices(findFFmpegFor(in)); err == nil && len(list) > 0 {
				device = list[0].ID
			}
		}
		args = append(args, "-i", "video="+device)
	default:
		args = append(args, "-f", "v4l2")
		if in.FPS > 0 {
			args = append(args, "-framerate", strconv.Itoa(in.FPS))
		}
		if in.Size != "" {
			args = append(args, "-video_size", in.Size)
		}
		device := in.Device
		if device == "" {
			device = "/dev/video0"
		}
		args = append(args, "-i", device)
	}
	return args
}

// cameraOutputRate is the rate the frames are written at, where it has to be
// said. AVFoundation stamps its frames in microseconds and ffmpeg reads that as
// a camera of a million frames a second: left to itself it fills the gap by
// writing the first frame over and over — gigabytes of it a minute — and never
// gets to the second, and the first frame of a camera that is still waking up
// is black. Naming the rate is what makes it write the frames that arrive.
func cameraOutputRate(in HardwareInput) []string {
	if runtime.GOOS != "darwin" {
		return nil
	}
	fps := in.FPS
	if fps <= 0 {
		fps = 30
	}
	return []string{"-r", strconv.Itoa(fps)}
}

// findFFmpegFor is for the one place above that needs ffmpeg before the caller
// has handed one in. Windows only; PATH is as good a guess as any there.
func findFFmpegFor(HardwareInput) string {
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	return "ffmpeg"
}

var (
	avfMode     = regexp.MustCompile(`(\d+x\d+)@\[([\d.]+) ([\d.]+)\]fps`)
	avfDevice   = regexp.MustCompile(`\[(\d+)\]\s+(.+)$`)
	dshowDevice = regexp.MustCompile(`"([^"]+)"\s*\((video|audio)\)`)
)

// listDevices asks the platform what cameras it has. On Linux the kernel says
// without ffmpeg; elsewhere ffmpeg's device listing, which it prints on stderr
// and exits non-zero from, is parsed.
func listDevices(ffmpeg string) ([]Device, error) {
	switch runtime.GOOS {
	case "linux":
		matches, _ := filepath.Glob("/dev/video*")
		sort.Strings(matches)
		var out []Device
		for _, path := range matches {
			name := path
			base := filepath.Base(path)
			if b, err := os.ReadFile(filepath.Join("/sys/class/video4linux", base, "name")); err == nil {
				name = strings.TrimSpace(string(b)) + " (" + path + ")"
			}
			out = append(out, Device{ID: path, Name: name})
		}
		return out, nil
	case "darwin":
		text := ffmpegListing(ffmpeg, "-f", "avfoundation", "-list_devices", "true", "-i", "")
		var out []Device
		inVideo := false
		for _, line := range strings.Split(text, "\n") {
			switch {
			case strings.Contains(line, "AVFoundation video devices"):
				inVideo = true
				continue
			case strings.Contains(line, "AVFoundation audio devices"):
				inVideo = false
				continue
			}
			if !inVideo {
				continue
			}
			if m := avfDevice.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
				out = append(out, Device{ID: m[1], Name: strings.TrimSpace(m[2])})
			}
		}
		if len(out) == 0 && text != "" && strings.Contains(text, "No such file") {
			return nil, fmt.Errorf("ffmpeg could not list cameras: %s", strings.TrimSpace(text))
		}
		return out, nil
	case "windows":
		text := ffmpegListing(ffmpeg, "-list_devices", "true", "-f", "dshow", "-i", "dummy")
		var out []Device
		for _, m := range dshowDevice.FindAllStringSubmatch(text, -1) {
			if m[2] == "video" {
				out = append(out, Device{ID: m[1], Name: m[1]})
			}
		}
		return out, nil
	}
	return nil, nil
}

// ffmpegListing runs ffmpeg for its device listing and answers with everything
// it printed. The listing goes to stderr and ends in an error exit, both by
// design on ffmpeg's part, so neither is treated as one here.
func ffmpegListing(ffmpeg string, args ...string) string {
	if ffmpeg == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, append([]string{"-hide_banner"}, args...)...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	_ = cmd.Run()
	return out.String()
}

// cameraError turns what ffmpeg said on its way out into something short
// enough to show. AVFoundation's refusal of a size or rate comes with the list
// of what the camera does take, which is the part worth keeping: it is what to
// type into the dialog.
func cameraError(text string) string {
	text = strings.TrimSpace(text)
	if strings.Contains(text, "is not supported by the device") {
		var modes []string
		for _, m := range avfMode.FindAllStringSubmatch(text, -1) {
			lo, _ := strconv.ParseFloat(m[2], 64)
			hi, _ := strconv.ParseFloat(m[3], 64)
			modes = append(modes, fmt.Sprintf("%s at %g–%g fps", m[1], lo, hi))
		}
		if len(modes) > 0 {
			return "the camera does not take that size or rate; it takes " + strings.Join(modes, ", ")
		}
	}
	if len(text) > 500 {
		text = "…" + text[len(text)-500:]
	}
	return text
}
