package pobio

import (
	"math"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// Format is one size a camera captures at, and the rates it takes at that
// size, fastest first. Rates are whole frames a second — what the config
// keeps — and may be empty where the platform does not say.
type Format struct {
	Size string `json:"size"`
	FPS  []int  `json:"fps"`
}

var (
	// AVFoundation's refusal: "1920x1080@[60.000240 60.000240]fps".
	avfFormat = regexp.MustCompile(`(\d+)x(\d+)@\[([\d.]+) ([\d.]+)\]fps`)
	// DirectShow's -list_options: "min s=1920x1080 fps=5 max s=1920x1080 fps=30".
	dshowFormat = regexp.MustCompile(`min s=(\d+)x(\d+) fps=([\d.]+) max s=(\d+)x(\d+) fps=([\d.]+)`)
	// v4l2's -list_formats: "… : 640x480 1280x720 1920x1080"; no rates.
	v4l2Size = regexp.MustCompile(`\b(\d{2,5})x(\d{2,5})\b`)
)

// commonRates are what a range — DirectShow's min to max — is offered as.
var commonRates = []int{60, 50, 30, 25, 20, 15, 10, 5}

// listFormats asks ffmpeg what the camera captures at. Each platform has its
// own way: AVFoundation lists the modes only when refusing one, so it is asked
// for a size no camera has; DirectShow and v4l2 have a listing option.
func listFormats(ffmpeg string, in HardwareInput) []Format {
	switch runtime.GOOS {
	case "darwin":
		device := in.Device
		if device == "" {
			device = "0"
		}
		return parseAVFFormats(ffmpegListing(ffmpeg, "-f", "avfoundation", "-framerate", "30",
			"-video_size", "1x1", "-i", device+":none", "-frames:v", "1", "-f", "null", "-"))
	case "windows":
		device := in.Device
		if device == "" {
			if list, err := listDevices(ffmpeg); err == nil && len(list) > 0 {
				device = list[0].ID
			}
		}
		return parseDshowFormats(ffmpegListing(ffmpeg, "-list_options", "true", "-f", "dshow", "-i", "video="+device))
	default:
		device := in.Device
		if device == "" {
			device = "/dev/video0"
		}
		return parseV4L2Formats(ffmpegListing(ffmpeg, "-f", "v4l2", "-list_formats", "all", "-i", device))
	}
}

// formatSet gathers sizes and their rates, then lists them largest first.
type formatSet map[[2]int]map[int]bool

func (s formatSet) add(w, h int, rates ...int) {
	if w <= 0 || h <= 0 {
		return
	}
	key := [2]int{w, h}
	if s[key] == nil {
		s[key] = map[int]bool{}
	}
	for _, r := range rates {
		if r > 0 {
			s[key][r] = true
		}
	}
}

func (s formatSet) list() []Format {
	keys := make([][2]int, 0, len(s))
	for k := range s {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][0]*keys[i][1] != keys[j][0]*keys[j][1] {
			return keys[i][0]*keys[i][1] > keys[j][0]*keys[j][1]
		}
		return keys[i][0] > keys[j][0]
	})
	out := make([]Format, 0, len(keys))
	for _, k := range keys {
		rates := []int{}
		for r := range s[k] {
			rates = append(rates, r)
		}
		sort.Sort(sort.Reverse(sort.IntSlice(rates)))
		out = append(out, Format{Size: strconv.Itoa(k[0]) + "x" + strconv.Itoa(k[1]), FPS: rates})
	}
	return out
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func rate(s string) int {
	f, _ := strconv.ParseFloat(s, 64)
	return int(math.Round(f))
}

func parseAVFFormats(text string) []Format {
	set := formatSet{}
	for _, m := range avfFormat.FindAllStringSubmatch(text, -1) {
		set.add(atoi(m[1]), atoi(m[2]), rate(m[3]), rate(m[4]))
	}
	return set.list()
}

func parseDshowFormats(text string) []Format {
	set := formatSet{}
	for _, m := range dshowFormat.FindAllStringSubmatch(text, -1) {
		lo, hi := rate(m[3]), rate(m[6])
		var rates []int
		for _, r := range commonRates {
			if r >= lo && r <= hi {
				rates = append(rates, r)
			}
		}
		if len(rates) == 0 {
			rates = []int{hi}
		}
		set.add(atoi(m[1]), atoi(m[2]), rates...)
		set.add(atoi(m[4]), atoi(m[5]), rates...)
	}
	return set.list()
}

func parseV4L2Formats(text string) []Format {
	set := formatSet{}
	for _, line := range strings.Split(text, "\n") {
		// Only the format lines: "[video4linux2,v4l2 @ …] Raw : yuyv422 : … : 640x480 …".
		if !strings.Contains(line, "Raw") && !strings.Contains(line, "Compressed") {
			continue
		}
		i := strings.LastIndex(line, ":")
		if i < 0 {
			continue
		}
		for _, m := range v4l2Size.FindAllStringSubmatch(line[i:], -1) {
			set.add(atoi(m[1]), atoi(m[2]))
		}
	}
	return set.list()
}
