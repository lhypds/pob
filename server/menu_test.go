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

// fakeIO is an instance's IO in whatever mode it is handed.
type fakeIO struct {
	config map[string]any
}

func (f *fakeIO) StateJSON() any { return map[string]any{"mode": f.config["mode"]} }

func TestNoIORoutes(t *testing.T) {
	port := freePort(t)
	server := New("pb-aaaa", &fakeTarget{}, nil)
	io := &fakeIO{config: map[string]any{"mode": "local"}}
	server.SetIO(io)
	if err := server.Start(port); err != nil {
		t.Fatal(err)
	}
	defer server.Stop()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	// IO is set on the machine, not here: the server has no page for it and
	// no route that reads or writes it.
	for _, path := range []string{"/io", "/pb-aaaa/io", "/io/config", "/pb-aaaa/io/config", "/io/raw"} {
		resp, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, resp.StatusCode)
		}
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
