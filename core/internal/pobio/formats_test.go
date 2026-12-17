package pobio

import (
	"reflect"
	"testing"
)

func TestParseFormats(t *testing.T) {
	avf := `[in#0 @ 0x1] Selected video size (1x1) is not supported by the device.
[in#0 @ 0x1] Supported modes:
[in#0 @ 0x1]   640x480@[60.000240 60.000240]fps
[in#0 @ 0x1]   640x480@[30.000030 30.000030]fps
[in#0 @ 0x1]   1920x1080@[29.970000 29.970000]fps
[in#0 @ 0x1]   1920x1080@[60.000240 60.000240]fps
[in#0 @ 0x1]   1280x720@[10.000000 30.000000]fps`
	want := []Format{{"1920x1080", []int{60, 30}}, {"1280x720", []int{30, 10}}, {"640x480", []int{60, 30}}}
	if got := parseAVFFormats(avf); !reflect.DeepEqual(got, want) {
		t.Errorf("avfoundation: %v, want %v", got, want)
	}

	dshow := `[dshow @ 0x1] DirectShow video device options (from video devices)
[dshow @ 0x1]  Pin "Capture" (alternative pin name "0")
[dshow @ 0x1]   vcodec=mjpeg  min s=1920x1080 fps=5 max s=1920x1080 fps=30
[dshow @ 0x1]   pixel_format=yuyv422  min s=640x480 fps=30 max s=640x480 fps=30`
	want = []Format{{"1920x1080", []int{30, 25, 20, 15, 10, 5}}, {"640x480", []int{30}}}
	if got := parseDshowFormats(dshow); !reflect.DeepEqual(got, want) {
		t.Errorf("dshow: %v, want %v", got, want)
	}

	v4l2 := `[video4linux2,v4l2 @ 0x1] Raw       :     yuyv422 :           YUYV 4:2:2 : 640x480 1280x720
[video4linux2,v4l2 @ 0x1] Compressed:       mjpeg :          Motion-JPEG : 1920x1080 1280x720
/dev/video0: Immediate exit requested`
	want = []Format{{"1920x1080", []int{}}, {"1280x720", []int{}}, {"640x480", []int{}}}
	if got := parseV4L2Formats(v4l2); !reflect.DeepEqual(got, want) {
		t.Errorf("v4l2: %v, want %v", got, want)
	}
}
