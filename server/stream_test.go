package server

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// frameTarget answers CaptureView with real JPEGs — a moving bar, so the
// encoder has something to encode — and nothing else.
type frameTarget struct {
	fakeTarget
	mu sync.Mutex
	n  int
}

func (f *frameTarget) CaptureView(format string, maxWidth, quality int) ([]byte, int, int, error) {
	f.mu.Lock()
	f.n++
	n := f.n
	f.mu.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, 321, 241)) // odd sides: the stream has to even them
	for y := 0; y < 241; y++ {
		for x := 0; x < 321; x++ {
			c := color.RGBA{30, 30, 30, 255}
			if (x+n*4)%80 < 20 {
				c = color.RGBA{220, 80, 40, 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), 321, 241, nil
}

func TestKeyframeOffset(t *testing.T) {
	pkt := func(rai bool) []byte {
		p := make([]byte, tsPacket)
		p[0] = 0x47
		if rai {
			p[3], p[4], p[5] = 0x30, 7, 0x40
		}
		return p
	}
	data := append(append(pkt(false), pkt(false)...), pkt(true)...)
	if got := keyframeOffset(data); got != 2*tsPacket {
		t.Errorf("keyframeOffset = %d, want %d", got, 2*tsPacket)
	}
	if got := keyframeOffset(pkt(false)); got != -1 {
		t.Errorf("keyframeOffset without one = %d, want -1", got)
	}
}

func TestStreamOffAnswers503(t *testing.T) {
	port := freePort(t)
	s := New("pb-test", &fakeTarget{}, nil)
	if err := s.Start(port); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/pb-test/live.ts", port))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status %d, want 503", resp.StatusCode)
	}
}

func TestStreamNeedsServer(t *testing.T) {
	s := New("pb-test", &frameTarget{}, nil)
	if _, err := s.StartStream(StreamConfig{}); err == nil || !strings.Contains(err.Error(), "server") {
		t.Errorf("StartStream with the server off: %v", err)
	}
}

// TestStreamEndToEnd runs the real thing: frames into ffmpeg, MPEG-TS out to a
// player, which must start on the PAT and decode as H.264.
func TestStreamEndToEnd(t *testing.T) {
	if _, err := findFFmpeg(""); err != nil {
		t.Skip(err)
	}
	port := freePort(t)
	target := &frameTarget{}
	s := New("pb-test", target, nil)
	if err := s.Start(port); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()

	var events []string
	var evMu sync.Mutex
	s.SetStreamListener(func(on bool, url string, err error) {
		evMu.Lock()
		events = append(events, fmt.Sprintf("%v %v", on, err))
		evMu.Unlock()
	})

	url, err := s.StartStream(StreamConfig{FPS: 15})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(url, "/pb-test/live.ts") {
		t.Errorf("url %q", url)
	}
	if again, err := s.StartStream(StreamConfig{}); err != nil || again != url {
		t.Errorf("second start = %q, %v", again, err)
	}

	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/pb-test/live.ts", port))
	if err != nil {
		t.Fatal(err)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "video/mp2t" {
		t.Errorf("content type %q", ct)
	}
	got := make([]byte, tsPacket*400)
	done := make(chan error, 1)
	go func() { _, err := io.ReadFull(resp.Body, got); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("no stream within 20s")
	}
	resp.Body.Close()

	// A player starts on the PAT, then the PMT, on packet boundaries.
	if got[0] != 0x47 || got[tsPacket] != 0x47 {
		t.Fatalf("not TS-aligned: % x", got[:4])
	}
	if pid := int(got[1]&0x1F)<<8 | int(got[2]); pid != 0 {
		t.Errorf("first packet is PID %d, want the PAT", pid)
	}

	// And it is video ffprobe can read.
	if probe, err := exec.LookPath("ffprobe"); err == nil {
		cmd := exec.Command(probe, "-v", "error", "-select_streams", "v:0",
			"-show_entries", "stream=codec_name,width,height", "-of", "csv=p=0", "-i", "pipe:0")
		cmd.Stdin = bytes.NewReader(got)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("ffprobe: %v\n%s", err, out)
		}
		if line := strings.TrimSpace(string(out)); !strings.HasPrefix(line, "h264,320,240") {
			t.Errorf("ffprobe says %q, want h264 at 320x240", line)
		}
	}

	s.StopStream()
	if s.Streaming() || s.StreamURL() != "" {
		t.Error("still streaming after StopStream")
	}
	evMu.Lock()
	defer evMu.Unlock()
	if want := []string{"true <nil>", "false <nil>"}; fmt.Sprint(events) != fmt.Sprint(want) {
		t.Errorf("events %q, want %q", events, want)
	}
}
