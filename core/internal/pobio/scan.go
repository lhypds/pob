package pobio

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Finding the pico-hid boards on the local network, for the dialog's Scan
// button. A board takes its address from the router, so it is the one thing on
// the form nobody knows by heart. Every address beside this machine's own is
// asked for /api/status on port 80, where a board says what it is.

// Board is one pico-hid board that answered a scan.
type Board struct {
	// URL is what goes in HardwareOutput.URL to use it.
	URL string `json:"url"`
	// ID is the board's own name, "ph-3f9a"; empty from firmware older than
	// /api/status, which does not say.
	ID string `json:"id"`
}

const (
	// A board on the LAN answers in milliseconds, but one whose WiFi dropped
	// the first SYN is only heard from on the second, a second later.
	scanDialTimeout = 1500 * time.Millisecond
	// The board serves one connection at a time and may be holding a key.
	scanAskTimeout = 4 * time.Second
	scanTimeout    = 25 * time.Second
	// How many addresses are tried at once: under the file limit a process is
	// given, and a /24 still done in a few seconds.
	scanWorkers = 100
)

// ScanBoards looks for boards on the networks this machine is on.
func ScanBoards() ([]Board, error) {
	hosts, err := lanHosts()
	if err != nil {
		return nil, err
	}
	if len(hosts) == 0 {
		return nil, errors.New("this machine is not on a local network")
	}
	ctx, cancel := context.WithTimeout(context.Background(), scanTimeout)
	defer cancel()
	return scanHosts(ctx, hosts), nil
}

// lanHosts is every address worth asking: the /24 around each private address
// this machine has. A wider network is not walked to its end — 65,000 addresses
// is not a button press — and a tunnel has no neighbours to ask.
func lanHosts() ([]string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var addrs []*net.IPNet
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		list, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range list {
			if n, ok := a.(*net.IPNet); ok {
				addrs = append(addrs, n)
			}
		}
	}
	return neighbours(addrs), nil
}

// neighbours lists the other addresses on each of these networks, no more than
// a /24 of each, and each once.
func neighbours(addrs []*net.IPNet) []string {
	own := map[string]bool{}
	for _, n := range addrs {
		own[n.IP.String()] = true
	}
	seen := map[string]bool{}
	var hosts []string
	for _, n := range addrs {
		ip := n.IP.To4()
		if ip == nil || !ip.IsPrivate() {
			continue
		}
		for last := 1; last < 255; last++ {
			host := net.IPv4(ip[0], ip[1], ip[2], byte(last))
			s := host.String()
			if !n.Contains(host) || own[s] || seen[s] {
				continue
			}
			seen[s] = true
			hosts = append(hosts, s)
		}
	}
	return hosts
}

// scanHosts asks every host — an address, with a port when it is not 80 — and
// answers with the boards among them, in order of their addresses as given.
func scanHosts(ctx context.Context, hosts []string) []Board {
	client := &http.Client{
		Timeout: scanAskTimeout,
		Transport: &http.Transport{
			// No proxy: these are this network's own addresses.
			DialContext:       (&net.Dialer{Timeout: scanDialTimeout}).DialContext,
			DisableKeepAlives: true,
		},
		// Something that sends us elsewhere — a router's login — is not a board.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	type hit struct {
		at    int
		board Board
	}
	var (
		mu   sync.Mutex
		hits []hit
		wg   sync.WaitGroup
	)
	next := make(chan int)
	for i := 0; i < min(scanWorkers, len(hosts)); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for at := range next {
				if board, ok := askBoard(ctx, client, "http://"+hosts[at]); ok {
					mu.Lock()
					hits = append(hits, hit{at, board})
					mu.Unlock()
				}
			}
		}()
	}
	for at := range hosts {
		next <- at
	}
	close(next)
	wg.Wait()
	sort.Slice(hits, func(i, j int) bool { return hits[i].at < hits[j].at })
	boards := make([]Board, 0, len(hits))
	for _, h := range hits {
		boards = append(boards, h.board)
	}
	return boards
}

// askBoard reports whether a board answers at base, and which.
func askBoard(ctx context.Context, client *http.Client, base string) (Board, bool) {
	code, body, err := scanGet(ctx, client, base+"/api/status")
	if err != nil {
		return Board{}, false
	}
	if code == http.StatusOK {
		var status struct {
			Device string `json:"device"`
			ID     string `json:"id"`
		}
		if json.Unmarshal(body, &status) != nil || status.Device != "pico-hid" {
			return Board{}, false
		}
		return Board{URL: base, ID: status.ID}, true
	}
	if code != http.StatusNotFound {
		return Board{}, false
	}
	// Firmware from before /api/status has only its page to know it by. It
	// takes a command POSTed to any path, /api/control included, so it works
	// as an output all the same.
	code, body, err = scanGet(ctx, client, base+"/")
	if err != nil || code != http.StatusOK || !strings.Contains(string(body), "<title>pico-hid</title>") {
		return Board{}, false
	}
	return Board{URL: base}, true
}

func scanGet(ctx context.Context, client *http.Client, url string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	// The board's whole page is well under this, and it is read to the end: a
	// board hung up on mid-page logs it as an error.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, body, err
}
