package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"pob/core/internal/bridge"
)

// A condition is a slot, one of the two words, or a diff held against a number.
func TestParseComparison(t *testing.T) {
	tests := []struct {
		expr  string
		ok    bool
		nargs int
		op    string
		value float64
	}{
		{"diff() > 5", true, 0, ">", 5},
		{"diff()>=0.5%", true, 0, ">=", 0.5},
		{`diff("a, b", "c)d") == 0`, true, 2, "==", 0},
		{`diff("a", "b") != 10 %`, true, 2, "!=", 10},
		{"diff() < 1", true, 0, "<", 1},
		{"diff()", false, 0, "", 0},
		{"diff() > many", false, 0, "", 0},
		{`diff("a") > 1`, false, 0, "", 0},
		{"differ() > 1", false, 0, "", 0},
		{"true", false, 0, "", 0},
	}
	for _, tt := range tests {
		cmp, ok := parseComparison(tt.expr)
		if ok != tt.ok {
			t.Errorf("parseComparison(%q) read = %v, want %v", tt.expr, ok, tt.ok)
			continue
		}
		if ok && (len(cmp.args) != tt.nargs || cmp.op != tt.op || cmp.value != tt.value) {
			t.Errorf("parseComparison(%q) = %+v", tt.expr, cmp)
		}
	}
}

func TestComparisonHeadersParse(t *testing.T) {
	checkParse(t, `if (diff() > 5) {
    click()
} else if (diff("a", "b") == 0) {
    click()
}
loop (diff("a, b", "c") < 50, 3) {
    click()
}
`, []string{
		"if (diff() > 5)",
		"  click()",
		`else if (diff("a", "b") == 0)`,
		"  click()",
		`loop (diff("a, b", "c") < 50, 3)`,
		"  click()",
	})
	wantProblems(t, "takeScreenshot()\nonce (diff() > 1) {\n    notify(\"gift\", \"it, changed\")\n}\n")
	wantProblems(t, "if (diff() > lots) {\n    click()\n}\n", "if wants a condition")
	wantProblems(t, `notify("gift")`, "notify takes")
	wantProblems(t, `diff("a")`, "diff takes")
}

func TestTextDiffPercent(t *testing.T) {
	tests := []struct {
		a, b string
		want float64
	}{
		{"", "", 0},
		{"same", "same", 0},
		{"abcd", "abcx", 25},
		{"abcd", "", 100},
		{"日本語", "日本人", 100.0 / 3},
	}
	for _, tt := range tests {
		if got := textDiffPercent(tt.a, tt.b); math.Abs(got-tt.want) > 1e-9 {
			t.Errorf("textDiffPercent(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

// Several arguments with strings among them are split on the statement's own
// commas, and a single string is read the way it always was.
func TestParseMacroLineSeveralStrings(t *testing.T) {
	_, args, _, ok := parseMacroLine(`notify("gift", "done, \"really\"")`)
	if !ok || len(args) != 2 || args[0] != "gift" || args[1] != `done, "really"` {
		t.Errorf("args = %q", args)
	}
	_, args, _, _ = parseMacroLine(`typeText("a, b")`)
	if len(args) != 1 || args[0] != "a, b" {
		t.Errorf("a single string was split: %q", args)
	}
}

func solidPNG(t *testing.T, w, h, changed int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		c := color.NRGBA{A: 255}
		if i < changed {
			c = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
		}
		img.SetNRGBA(i%w, i/w, c)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImageDiffPercent(t *testing.T) {
	base := solidPNG(t, 10, 10, 0)
	if got, _ := imageDiffPercent(base, solidPNG(t, 10, 10, 7)); got != 7 {
		t.Errorf("7 pixels of 100 changed, got %v%%", got)
	}
	if got, _ := imageDiffPercent(base, base); got != 0 {
		t.Errorf("the same picture differs by %v%%", got)
	}
	if got, _ := imageDiffPercent(base, solidPNG(t, 5, 10, 0)); got != 100 {
		t.Errorf("a picture of another size differs by %v%%, want 100", got)
	}
}

// The screen is held against the picture the last takeScreenshot() took, and
// the text form asks nothing of the screen at all.
func TestDiffConditionsPickTheirBlock(t *testing.T) {
	shellTest(t)
	m := newMacroTest(t)
	m.runner.shoot = func(bool, *bridge.CropRect) ([]byte, error) { return solidPNG(t, 10, 10, 7), nil }
	source := `if (diff() > 5) {
    run("echo big > big.txt")
}
if (diff() > 7) {
    run("echo bigger > bigger.txt")
} else {
    run("echo else > else.txt")
}
if (diff("abcd", "abcx") == 25) {
    run("echo text > text.txt")
}
diff()
`
	nodes := parseMacro(source)
	run := newMacroRun("test", filepath.Join(m.dir, "macro.psl"), source, "")
	run.reference = solidPNG(t, 10, 10, 0)
	run.spendUncovered(nodes)
	m.runner.runMacroNodes(context.Background(), run, nodes)

	for name, want := range map[string]bool{"big.txt": true, "bigger.txt": false, "else.txt": true, "text.txt": true} {
		_, err := os.Stat(filepath.Join(m.dir, name))
		if (err == nil) != want {
			t.Errorf("%s written = %v, want %v", name, err == nil, want)
		}
	}
	if !m.logged(t, "pixels different from the last takeScreenshot(): 7%") {
		t.Error("the measurement is not in the log")
	}
}

// With no picture to hold the screen against there is no verdict, and neither
// block runs.
func TestDiffWithoutAScreenshotIsNoVerdict(t *testing.T) {
	shellTest(t)
	m := newMacroTest(t)
	m.replay(t, `if (diff() > 5) {
    run("echo a > a.txt")
} else {
    run("echo b > b.txt")
}
`)
	for _, name := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(m.dir, name)); err == nil {
			t.Errorf("%s was written on a diff that could not be measured", name)
		}
	}
	if !m.logged(t, "there is no takeScreenshot() above it") {
		t.Error("the log does not say why")
	}
}

func TestNotifyPostsToTheNamedServer(t *testing.T) {
	var got map[string]string
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		path = req.URL.Path
		data, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(data, &got)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	m := newMacroTest(t)
	settings, _ := json.Marshal(map[string]any{"macro_default_delay": 0, "notify": map[string]string{"gift": srv.URL}})
	if err := os.WriteFile(filepath.Join(m.root, "settings.json"), settings, 0o600); err != nil {
		t.Fatal(err)
	}
	m.replay(t, "notify(\"gift\", \"upload, finished\")\nnotify(\"nobody\", \"hello\")")

	if path != "/notify" {
		t.Errorf("posted to %q, want /notify", path)
	}
	if got["title"] != "upload, finished" || got["app"] != "pob" || got["message"] != "" {
		t.Errorf("body = %v", got)
	}
	if !m.logged(t, `statement="notify(\"gift\", \"upload, finished\")" status="completed"`) {
		t.Error("the notify was not logged as completed")
	}
	if !m.logged(t, `no server called "nobody" (it has gift)`) {
		t.Error("an unknown server was not named in the log")
	}
}

func TestNotifyEndpoint(t *testing.T) {
	for in, want := range map[string]string{
		"gcc3.com:3999":               "http://gcc3.com:3999/notify",
		"https://gift.example.com/":   "https://gift.example.com/notify",
		"http://10.0.0.2:3999/notify": "http://10.0.0.2:3999/notify",
		"http://10.0.0.2:3999/x/y":    "http://10.0.0.2:3999/x/y",
	} {
		if got, err := notifyEndpoint(in); err != nil || got != want {
			t.Errorf("notifyEndpoint(%q) = %q, %v — want %q", in, got, err, want)
		}
	}
	if _, err := notifyEndpoint("ftp://x"); err == nil {
		t.Error("ftp was taken as a URL to post to")
	}
}
