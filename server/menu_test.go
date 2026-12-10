package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// fakeMenu is a toolbar that remembers what was pressed.
type fakeMenu struct {
	pressed []string
	state   map[string]any
}

func (m *fakeMenu) Act(action string, on *bool) (map[string]any, error) {
	if action == "wat" {
		return nil, fmt.Errorf("no such button: %s", action)
	}
	how := "flip"
	if on != nil {
		how = fmt.Sprint(*on)
	}
	m.pressed = append(m.pressed, action+" "+how)
	return map[string]any{"locked": true}, nil
}

func (m *fakeMenu) UIState() map[string]any { return m.state }

// The menu page is served under both spellings, and a button is one POST —
// with a body to say which way, or without one to flip.
func TestMenuPageAndButtons(t *testing.T) {
	port := freePort(t)
	server := New("pb-aaaa", &fakeTarget{}, nil)
	menu := &fakeMenu{}
	server.SetMenu(menu)
	if err := server.Start(port); err != nil {
		t.Fatal(err)
	}
	defer server.Stop()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	for _, path := range []string{"/menu", "/pb-aaaa/menu", "/pb-aaaa/menu/"} {
		if body := get(t, base+path); !bytes.Contains(body, []byte(`id="buttons"`)) {
			t.Errorf("GET %s did not serve the menu page: %.80s", path, body)
		}
	}

	resp, err := http.Post(base+"/pb-aaaa/menu/lock", "application/json", strings.NewReader(`{"on": true}`))
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&state)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || state["locked"] != true {
		t.Errorf("POST menu/lock = %d %v", resp.StatusCode, state)
	}
	resp, err = http.Post(base+"/menu/record", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if want := []string{"lock true", "record flip"}; fmt.Sprint(menu.pressed) != fmt.Sprint(want) {
		t.Errorf("pressed %q, want %q", menu.pressed, want)
	}

	// A button that is not there, and a GET where a press was meant.
	resp, _ = http.Post(base+"/menu/wat", "text/plain", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("POST menu/wat = %d, want 404", resp.StatusCode)
	}
	resp, _ = http.Get(base + "/menu/lock")
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET menu/lock = %d, want 405", resp.StatusCode)
	}
}

// Without a toolbar attached — a test server, a headless core — a press is
// answered as such rather than as a page.
func TestMenuWithoutAToolbar(t *testing.T) {
	base := serve(t, &fakeTarget{})
	resp, err := http.Post(base+"/menu/lock", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("POST menu/lock with no toolbar = %d, want 503", resp.StatusCode)
	}
}

// fakeIO is an instance's IO that keeps whatever config it is handed.
type fakeIO struct {
	config map[string]any
}

func (f *fakeIO) ConfigJSON() any { return f.config }
func (f *fakeIO) StateJSON() any  { return map[string]any{"mode": f.config["mode"]} }
func (f *fakeIO) SetConfigJSON(data []byte) error {
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	if cfg["mode"] == "sideways" {
		return fmt.Errorf("unknown mode")
	}
	f.config = cfg
	return nil
}
func (f *fakeIO) RawFrame(maxWidth, quality int) ([]byte, int, int, error) {
	return []byte("\xff\xd8\xff"), 1280, 720, nil
}
func (f *fakeIO) Devices() (any, error)     { return []map[string]string{{"id": "0", "name": "cam"}}, nil }
func (f *fakeIO) Detect() (any, error)      { return [][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}}, nil }
func (f *fakeIO) Probe(url string) (any, error) {
	return map[string]any{"instance": "pb-bbbb", "url": url}, nil
}

func TestIOPageAndAPI(t *testing.T) {
	port := freePort(t)
	server := New("pb-aaaa", &fakeTarget{}, nil)
	io := &fakeIO{config: map[string]any{"mode": "local"}}
	server.SetIO(io)
	if err := server.Start(port); err != nil {
		t.Fatal(err)
	}
	defer server.Stop()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	for _, path := range []string{"/io", "/pb-aaaa/io"} {
		if body := get(t, base+path); !bytes.Contains(body, []byte(`id="modes"`)) {
			t.Errorf("GET %s did not serve the IO page: %.80s", path, body)
		}
	}
	if body := get(t, base+"/io/config"); !bytes.Contains(body, []byte(`"mode":"local"`)) {
		t.Errorf("GET io/config = %s", body)
	}
	resp, err := http.Post(base+"/pb-aaaa/io/config", "application/json", strings.NewReader(`{"mode":"pob"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || io.config["mode"] != "pob" {
		t.Errorf("POST io/config = %d, mode now %v", resp.StatusCode, io.config["mode"])
	}
	resp, _ = http.Post(base+"/io/config", "application/json", strings.NewReader(`{"mode":"sideways"}`))
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("POST a bad config = %d, want 400", resp.StatusCode)
	}

	resp, _ = http.Get(base + "/io/raw?w=640")
	resp.Body.Close()
	if resp.Header.Get("Content-Type") != "image/jpeg" || resp.Header.Get("X-Pob-Source-Width") != "1280" {
		t.Errorf("GET io/raw: %q %q", resp.Header.Get("Content-Type"), resp.Header.Get("X-Pob-Source-Width"))
	}
	if body := get(t, base+"/io/devices"); !bytes.Contains(body, []byte(`"name":"cam"`)) {
		t.Errorf("GET io/devices = %s", body)
	}
	resp, _ = http.Post(base+"/io/detect", "text/plain", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("POST io/detect = %d", resp.StatusCode)
	}
	resp, _ = http.Post(base+"/io/probe", "application/json", strings.NewReader(`{"url":"http://x:8033/pb-bbbb"}`))
	var found map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&found)
	resp.Body.Close()
	if found["instance"] != "pb-bbbb" {
		t.Errorf("POST io/probe = %v", found)
	}
	resp, _ = http.Get(base + "/io/nope")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET io/nope = %d, want 404", resp.StatusCode)
	}
}

// The status carries the toolbar's and the IO's state when the instance has
// them to report.
func TestStatusCarriesUIAndIO(t *testing.T) {
	port := freePort(t)
	server := New("pb-aaaa", &fakeTarget{}, nil)
	server.SetStatus(func() Status {
		return Status{UI: map[string]any{"locked": true}, IO: map[string]any{"mode": "pob"}}
	})
	if err := server.Start(port); err != nil {
		t.Fatal(err)
	}
	defer server.Stop()
	body := get(t, fmt.Sprintf("http://127.0.0.1:%d/status", port))
	if !bytes.Contains(body, []byte(`"ui":{"locked":true}`)) || !bytes.Contains(body, []byte(`"io":{"mode":"pob"}`)) {
		t.Errorf("status = %s", body)
	}
}
