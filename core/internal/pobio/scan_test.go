package pobio

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func fakeHost(t *testing.T, pages map[string]string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

// Only boards come back: not a Pob, which has an /api/status of its own, nor
// whatever else on the network has a web page.
func TestScanFindsTheBoards(t *testing.T) {
	board := fakeHost(t, map[string]string{"/api/status": `{"device": "pico-hid", "id": "ph-3f9a"}`})
	old := fakeHost(t, map[string]string{"/": "<html><title>pico-hid</title></html>"})
	hosts := []string{
		fakeHost(t, map[string]string{"/api/status": `{"instance": "pb-a703"}`}),
		board,
		fakeHost(t, map[string]string{"/": "<title>Router</title>"}),
		"127.0.0.1:1", // nothing there
		old,
	}
	got := scanHosts(context.Background(), hosts)
	want := []Board{{URL: "http://" + board, ID: "ph-3f9a"}, {URL: "http://" + old}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("scan found %v, want %v", got, want)
	}
	if none := scanHosts(context.Background(), hosts[:1]); none == nil || len(none) != 0 {
		t.Errorf("a scan that finds nothing is an empty list, got %#v", none)
	}
}

func TestNeighbours(t *testing.T) {
	network := func(cidr string) *net.IPNet {
		ip, n, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		return &net.IPNet{IP: ip, Mask: n.Mask}
	}
	for _, c := range []struct {
		name  string
		addrs []*net.IPNet
		want  int
	}{
		{"a /24 less this machine", []*net.IPNet{network("192.168.1.40/24")}, 253},
		{"two addresses on one network", []*net.IPNet{network("192.168.1.40/24"), network("192.168.1.41/24")}, 252},
		{"a wide network is cut to a /24", []*net.IPNet{network("10.1.2.3/8")}, 253},
		{"a narrow one is kept", []*net.IPNet{network("192.168.1.5/30")}, 3},
		{"public and IPv6 are left alone", []*net.IPNet{network("8.8.8.8/24"), network("fe80::1/64")}, 0},
	} {
		if got := len(neighbours(c.addrs)); got != c.want {
			t.Errorf("%s: %d hosts, want %d", c.name, got, c.want)
		}
	}
}

// The board's address is saved as it was typed; commands go to /api/control
// under it, whichever of its pages was pasted.
func TestBoardCommandsGoToTheControlPath(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			path = r.URL.Path
		}
	}))
	defer srv.Close()
	for _, typed := range []string{"", "/", "/control", "/api/control"} {
		m := New(t.TempDir(), nil)
		cfg := Defaults()
		cfg.Mode = ModeHardware
		cfg.Hardware.Input.Kind = InputURL
		cfg.Hardware.Input.URL = srv.URL + "/snapshot.jpg"
		cfg.Hardware.Input.Screen = [2]int{1920, 1080}
		cfg.Hardware.Output.URL = srv.URL + typed
		if err := m.Set(cfg); err != nil {
			t.Fatal(err)
		}
		path = ""
		if _, err := m.Click(); err != nil {
			t.Error(err)
		}
		if path != "/api/control" {
			t.Errorf("%q: the click went to %q", typed, path)
		}
		m.Close()
	}
}
