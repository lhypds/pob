package pobio

import (
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// The IO dialog's preview: the camera picked in the form, shown before Apply
// so the one to apply can be told from the others and aimed. It is a camera of
// its own, opened for the dialog and closed when the dialog stops asking —
// unless the picked camera is the one already running, in which case the
// running source's picture is the preview: most cameras open once.

// Camera is a camera as the dialog has it picked.
type Camera struct {
	Device string `json:"device"`
	Size   string `json:"size"`
	FPS    int    `json:"fps"`
}

// previewIdle is how long a preview camera outlives the last ask for its
// picture. The dialog asks twice a second, so this is the dialog closing, or
// moving to another mode.
const previewIdle = 4 * time.Second

var cameraSize = regexp.MustCompile(`^\d+x\d+$`)

// deviceID is a device as ffmpeg will be given it, so "the first camera" and
// that camera by name are seen to be one.
func deviceID(device string) string {
	if device != "" {
		return device
	}
	switch runtime.GOOS {
	case "darwin":
		return "0"
	case "linux":
		return "/dev/video0"
	}
	return ""
}

// rawSource is where a raw picture comes from: the running source when there
// is no pick or the pick is the camera already running, a preview camera
// otherwise. running says which, and release is to be called when the picture
// has been taken.
func (m *Manager) rawSource(pick *Camera) (src Source, running bool, release func(), err error) {
	release = func() {}
	if pick == nil {
		src, _ = m.current()
		if src == nil {
			return nil, false, release, errors.New("IO is local — pick a mode first")
		}
		return src, true, release, nil
	}
	want := *pick
	want.Size = strings.TrimSpace(want.Size)
	if want.Size != "" && !cameraSize.MatchString(want.Size) {
		// Half-typed: not worth waking the camera for.
		return nil, false, release, errors.New("the size is WIDTHxHEIGHT, as in 1280x720")
	}

	// The whole decision under pvMu: apply() closes the preview under it
	// after setting the config, so a preview is never opened on a camera
	// that an apply is about to take.
	m.pvMu.Lock()
	defer m.pvMu.Unlock()
	m.mu.Lock()
	cur, cfg, lastErr := m.src, m.cfg, m.err
	cam := m.pv
	m.mu.Unlock()

	in := cfg.Hardware.Input
	if cfg.Mode == ModeHardware && in.Kind == InputWebcam && deviceID(in.Device) == deviceID(want.Device) {
		m.dropPreviewLocked()
		if cur == nil {
			if lastErr != "" {
				return nil, false, release, errors.New(lastErr)
			}
			return nil, false, release, errors.New("the camera is starting")
		}
		return cur, true, release, nil
	}

	key := fmt.Sprintf("%s\x00%s\x00%d", deviceID(want.Device), want.Size, want.FPS)
	m.mu.Lock()
	// A camera that failed is tried again after a moment: it may have been
	// plugged in, or let go by whatever held it.
	stale := cam != nil && (m.pvKey != key || (cam.failed() && time.Since(m.pvOpened) > 2*time.Second))
	m.mu.Unlock()
	if stale {
		m.dropPreviewLocked()
		cam = nil
	}
	if cam == nil {
		ffmpeg := ""
		if m.FFmpeg != nil {
			p, err := m.FFmpeg()
			if err != nil {
				return nil, false, release, err
			}
			ffmpeg = p
		}
		opened, err := openWebcam(HardwareInput{
			Kind: InputWebcam, Device: want.Device, Size: want.Size, FPS: want.FPS,
		}, ffmpeg, m.HideConsole)
		if err != nil {
			return nil, false, release, err
		}
		cam = opened
		m.mu.Lock()
		m.pv, m.pvKey, m.pvOpened, m.pvUsed = cam, key, time.Now(), time.Now()
		m.mu.Unlock()
		name := want.Device
		if name == "" {
			name = "default"
		}
		m.logf("IO: previewing camera %s", name)
		go m.reapPreview(cam)
	}
	m.mu.Lock()
	m.pvBusy++
	m.pvUsed = time.Now()
	m.mu.Unlock()
	release = func() {
		m.mu.Lock()
		m.pvBusy--
		m.pvUsed = time.Now()
		m.mu.Unlock()
	}
	return cam, false, release, nil
}

// reapPreview closes a preview camera nobody has asked about for a while.
func (m *Manager) reapPreview(cam *webcam) {
	for {
		time.Sleep(time.Second)
		m.pvMu.Lock()
		m.mu.Lock()
		mine := m.pv == cam
		idle := mine && m.pvBusy == 0 && time.Since(m.pvUsed) > previewIdle
		m.mu.Unlock()
		if idle {
			m.dropPreviewLocked()
			m.logf("IO: preview closed")
		}
		m.pvMu.Unlock()
		if !mine || idle {
			return
		}
	}
}

// closePreview stops the preview camera, if there is one.
func (m *Manager) closePreview() {
	m.pvMu.Lock()
	defer m.pvMu.Unlock()
	m.dropPreviewLocked()
}

// dropPreviewLocked is closePreview for a caller that holds pvMu.
func (m *Manager) dropPreviewLocked() {
	m.mu.Lock()
	cam := m.pv
	m.pv, m.pvKey = nil, ""
	m.mu.Unlock()
	if cam != nil {
		cam.Close()
	}
}
