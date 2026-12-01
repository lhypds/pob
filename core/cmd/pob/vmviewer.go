// `pob vm viewer`: one web page that drives several VMs at once. The VMs are
// picked from the list, a small proxy starts on this machine, and the browser
// opens on it. The page is the instance's own /view page with a line on top:
// the picture is one VM's — the first, or whichever name in that line was
// clicked — and every command the page sends — a click, a keystroke, a
// scroll — is forwarded to all of them, so whatever is done on the one on
// screen is done on every one.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"pob/server"
)

type vmViewerOptions struct {
	names  []string
	all    bool
	port   int
	noOpen bool
}

func parseVMViewerArgs(args []string) vmViewerOptions {
	opts := vmViewerOptions{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--all" || arg == "-all" || arg == "-a":
			opts.all = true
		case arg == "--no-open" || arg == "-no-open":
			opts.noOpen = true
		case arg == "--port" || arg == "-port":
			if i+1 >= len(args) {
				fail("--port names the port the page is served on — `pob vm viewer --port 8040`")
			}
			opts.port = parseViewerPort(args[i+1])
			i++
		case strings.HasPrefix(arg, "--port="):
			opts.port = parseViewerPort(strings.TrimPrefix(arg, "--port="))
		case strings.HasPrefix(arg, "-"):
			fail("unknown vm viewer option %q — run `pob help`", arg)
		default:
			opts.names = append(opts.names, arg)
		}
	}
	if opts.all && len(opts.names) > 0 {
		fail("--all is every running VM, so it goes without names — `pob vm viewer --all`, or `pob vm viewer %s`",
			strings.Join(opts.names, " "))
	}
	return opts
}

func parseViewerPort(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 || n > 65535 {
		fail("%q is not a port", raw)
	}
	return n
}

// viewerTarget is one VM the page drives: its name, and where its Pob server
// answers on this machine.
type viewerTarget struct {
	name     string
	instance string
	base     string // http://127.0.0.1:<web port>
}

func cmdVMViewer(root string, opts vmViewerOptions) {
	vms := vmsOrExplain(root)
	if len(vms) == 0 {
		return
	}
	targets := vmViewerTargets(root, vms, opts)
	if len(targets) == 0 {
		return
	}

	addr := fmt.Sprintf("127.0.0.1:%d", opts.port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		fail("cannot serve the viewer on %s: %v", addr, err)
	}
	pageURL := "http://" + listener.Addr().String() + "/"

	proxy := newViewerProxy(targets)
	fmt.Printf("🖥  Showing %s, sending every command to %s:\n", targets[0].name, countOf(len(targets), "VM"))
	for _, t := range targets {
		fmt.Printf("     %-14s %s\n", t.name, t.base)
	}
	fmt.Printf("\n🌐 Viewer:   %s\n", pageURL)
	fmt.Println("   Ctrl-C to stop.")
	if !opts.noOpen {
		if err := openInBrowser(pageURL); err != nil {
			fmt.Fprintf(os.Stderr, "⚠️  Could not open a browser (%v) — open the address above.\n", err)
		}
	}
	srv := &http.Server{Handler: proxy, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.Serve(listener); err != nil && err != http.ErrServerClosed {
		fail("the viewer stopped: %v", err)
	}
}

// vmViewerTargets is the VMs the page drives: the ones named, in the order
// named (the first is the one on screen), every running one with --all, or
// the ones ticked in the list. Only a running VM with a web port can be
// driven, so those are the only ones offered.
func vmViewerTargets(root string, vms []msbVM, opts vmViewerOptions) []viewerTarget {
	toTarget := func(vm msbVM) (viewerTarget, bool) {
		port := msbWebPort(root, vm.Name)
		if !vm.Running || port == 0 {
			return viewerTarget{}, false
		}
		return viewerTarget{name: vm.Name, instance: vm.Instance, base: fmt.Sprintf("http://127.0.0.1:%d", port)}, true
	}

	if len(opts.names) > 0 {
		var targets []viewerTarget
		seen := map[string]bool{}
		for _, name := range opts.names {
			vm, ok := findVM(vms, name)
			if !ok {
				fail("no VM called %q — `pob vm list` shows them", name)
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			t, ok := toTarget(vm)
			if !ok {
				if !vm.Running {
					fail("%s is stopped — `pob vm start %s` brings it back", name, name)
				}
				fail("%s has no web UI port recorded, so there is nothing to drive it through", name)
			}
			targets = append(targets, t)
		}
		return targets
	}

	var candidates []msbVM
	var all []viewerTarget
	for _, vm := range vms {
		if t, ok := toTarget(vm); ok {
			candidates = append(candidates, vm)
			all = append(all, t)
		}
	}
	if len(candidates) == 0 {
		fmt.Println("No running VMs with a web UI to drive — `pob vm start` brings one back.")
		return nil
	}
	if opts.all {
		return all
	}
	if !isTerminal(os.Stdin) {
		fail("vm viewer asks which VMs, and there is nobody to ask — name them, or `pob vm viewer --all`")
	}

	rows := vmRows(candidates)
	question := "Which VMs to drive together? The first ticked is the one on screen. (↑/↓ to move, space to select, a for all, enter to open, q to cancel)"
	choice, handled := chooseRows(question, rows, 0, true)
	if !handled {
		fmt.Println("VMs:")
		for i, row := range rows {
			fmt.Printf("  %2d) %s\n", i+1, row)
		}
		answer := prompt("Which VMs to drive? The first is the one on screen (e.g. 1,3; enter to cancel): ")
		for _, field := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
			i, ok := vmAnswerToIndex(candidates, field)
			if !ok {
				fail("%q is not one of the VMs listed", field)
			}
			choice = append(choice, i)
		}
	}
	var picked []viewerTarget
	seen := map[int]bool{}
	for _, i := range choice {
		if !seen[i] {
			seen[i] = true
			picked = append(picked, all[i])
		}
	}
	if len(picked) == 0 {
		fmt.Println("Cancelled.")
	}
	return picked
}

// viewerProxy serves the view page and stands in for the machine behind it.
// A GET — the frames, /status, the stream — goes to the VM on screen (the
// first, until a name on the page is clicked); a POST is a command, and goes
// to every one.
type viewerProxy struct {
	targets []viewerTarget
	page    []byte
	views   []*httputil.ReverseProxy // one per target, for the GETs
	client  *http.Client

	mu        sync.Mutex
	shown     int             // which target is on screen
	instances []string        // each VM's instance id, asked of it once
	down      map[string]bool // which VMs the last command failed on, to say so once
}

func newViewerProxy(targets []viewerTarget) *viewerProxy {
	p := &viewerProxy{
		targets:   targets,
		page:      viewerPage(targets),
		client:    &http.Client{Timeout: 5 * time.Second},
		instances: make([]string, len(targets)),
		down:      map[string]bool{},
	}
	for i, t := range targets {
		u, _ := url.Parse(t.base)
		view := httputil.NewSingleHostReverseProxy(u)
		// The stream is sent as it is made; buffering it would be no stream.
		view.FlushInterval = -1
		p.views = append(p.views, view)
		p.instances[i] = t.instance
	}
	return p
}

func (p *viewerProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch {
	case r.Method == http.MethodPost:
		p.broadcast(w, r)
	case path == "/pob.js":
		serveViewerAsset(w, "text/javascript; charset=utf-8", server.Script())
	case path == "/view" || (path == "" && r.URL.RawQuery == ""):
		serveViewerAsset(w, "text/html; charset=utf-8", p.page)
	case path == "/show":
		p.show(w, r)
	case path == "":
		// A frame. The instance answers its frames at its own id, and its
		// bare root with the index page, so the id goes into the path.
		i := p.shownIndex()
		if id := p.instanceOf(i); id != "" {
			r.URL.Path = "/" + id
		}
		p.views[i].ServeHTTP(w, r)
	default:
		p.views[p.shownIndex()].ServeHTTP(w, r)
	}
}

func (p *viewerProxy) shownIndex() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.shown
}

// show puts another VM on screen: /show?vm=<index>, sent when a name on the
// page is clicked. Only the picture changes — commands still go to every VM.
// Without vm= it answers which one is on screen, for a page just loaded.
func (p *viewerProxy) show(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("vm")
	if raw == "" {
		serveViewerAsset(w, "text/plain; charset=utf-8", []byte(strconv.Itoa(p.shownIndex())))
		return
	}
	i, err := strconv.Atoi(raw)
	if err != nil || i < 0 || i >= len(p.targets) {
		http.Error(w, "no such VM", http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	changed := p.shown != i
	p.shown = i
	p.mu.Unlock()
	if changed {
		fmt.Printf("🖥  Showing %s.\n", p.targets[i].name)
	}
	w.WriteHeader(http.StatusNoContent)
}

// instanceOf is the id a VM's Pob runs as — what its frames are answered at.
// The record kept at launch usually has it; if not, /status does.
func (p *viewerProxy) instanceOf(i int) string {
	p.mu.Lock()
	id := p.instances[i]
	p.mu.Unlock()
	if id != "" {
		return id
	}
	resp, err := p.client.Get(p.targets[i].base + "/status")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var status struct {
		Instance string `json:"instance"`
	}
	if json.NewDecoder(resp.Body).Decode(&status) == nil && status.Instance != "" {
		p.mu.Lock()
		p.instances[i] = status.Instance
		p.mu.Unlock()
	}
	return status.Instance
}

// broadcast sends one command to every VM at once and answers when all have
// answered: the page sends its next command on this reply, so waiting for the
// slowest is what keeps each VM's commands in the order they were made. The
// seq token in the body goes to each unchanged — each VM skips a retry of a
// command it has already run, on its own.
func (p *viewerProxy) broadcast(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "cannot read command", http.StatusBadRequest)
		return
	}
	var wg sync.WaitGroup
	results := make([]error, len(p.targets))
	for i, t := range p.targets {
		wg.Add(1)
		go func(i int, t viewerTarget) {
			defer wg.Done()
			resp, err := p.client.Post(t.base+"/", "text/plain; charset=utf-8", bytes.NewReader(body))
			if err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode >= 300 {
					err = fmt.Errorf("HTTP %d", resp.StatusCode)
				}
			}
			results[i] = err
		}(i, t)
	}
	wg.Wait()

	landed := 0
	p.mu.Lock()
	for i, t := range p.targets {
		err := results[i]
		switch {
		case err == nil:
			landed++
			if p.down[t.name] {
				fmt.Printf("✅ %s is answering again.\n", t.name)
				delete(p.down, t.name)
			}
		case !p.down[t.name]:
			fmt.Fprintf(os.Stderr, "⚠️  %s did not take a command: %v\n", t.name, err)
			p.down[t.name] = true
		}
	}
	p.mu.Unlock()

	if landed == 0 {
		http.Error(w, "no VM took the command", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "OK")
}

func serveViewerAsset(w http.ResponseWriter, contentType string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

// viewerPage is the instance's view page with a line on top saying which VM is
// on screen and which ones the commands go to — the one thing this page does
// that the instance's own does not, and the thing not to forget while using it.
func viewerPage(targets []viewerTarget) []byte {
	links := make([]string, len(targets))
	for i, t := range targets {
		name := html.EscapeString(t.name)
		links[i] = fmt.Sprintf(`<a href="#" data-vm="%d" title="Show %s">%s</a>`, i, name, name)
	}
	// Each name is a link: clicking one puts that VM on screen (/show), while
	// commands keep going to every VM. The frames are fetched afresh each tick,
	// so the next one is already the new VM's — no reload.
	banner := fmt.Sprintf(`<main class="container">
      <style>
        #vm-banner a { color: var(--dim); text-decoration: underline; text-underline-offset: 2px; cursor: pointer; }
        #vm-banner a:hover { color: var(--ink); }
        #vm-banner a.shown { color: var(--ink); font-weight: 700; text-decoration: none; cursor: default; }
      </style>
      <p id="vm-banner" style="margin:0 0 -4px;font-family:var(--code);font-size:13px;line-height:1.5;color:var(--dim)">`+
		`Showing <b id="vm-shown" style="color:var(--ink)">%s</b> · sending to %d: %s</p>
      <script>
        (function () {
          const banner = document.getElementById("vm-banner");
          const shown = document.getElementById("vm-shown");
          const links = banner.querySelectorAll("a[data-vm]");
          function mark(link) {
            links.forEach((a) => a.classList.toggle("shown", a === link));
            shown.textContent = link.textContent;
          }
          banner.addEventListener("click", (e) => {
            const link = e.target.closest("a[data-vm]");
            if (!link) return;
            e.preventDefault();
            if (link.classList.contains("shown")) return;
            fetch("/show?vm=" + link.dataset.vm, { cache: "no-store" }).then((resp) => {
              if (resp.ok) mark(link);
            });
          });
          // A reload lands on whichever VM the proxy has on screen now.
          fetch("/show", { cache: "no-store" }).then((resp) => resp.ok ? resp.text() : "")
            .then((i) => mark(links[Number(i)] || links[0]), () => mark(links[0]));
        })();
      </script>`,
		html.EscapeString(targets[0].name), len(targets), strings.Join(links, ", "))
	page := strings.Replace(string(server.ViewPage()), `<main class="container">`, banner, 1)
	page = strings.Replace(page, "<title>Pob</title>", "<title>Pob · "+strconv.Itoa(len(targets))+" VMs</title>", 1)
	return []byte(page)
}

// openInBrowser opens a URL in the default browser.
func openInBrowser(u string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	return cmd.Start()
}
