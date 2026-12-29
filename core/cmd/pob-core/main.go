// pob-core is the platform-independent brain of Pob. It is spawned by the
// native shell (macos/) as a child process and speaks line-delimited JSON-RPC
// over stdin/stdout. It owns the session logs, Prompt Script Language parsing
// and replay, and the MCP server; all screen perception and operation is
// delegated back to the shell, and every AI slot is filled by running the psl
// compiler.
//
// Usage: pob-core --root <project-root>
package main

import (
	"flag"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"pob/core/internal/agent"
	"pob/core/internal/applog"
	"pob/core/internal/bridge"
	"pob/core/internal/config"
	"pob/core/internal/ctlserver"
	"pob/core/internal/ipc"
	"pob/core/internal/mcpserver"
	"pob/core/internal/oplock"
	"pob/core/internal/pobio"
	"pob/core/internal/psl"
	"pob/core/internal/storage"
	"pob/server"
)

// macroRecorder lets the MCP server write to the main macro under the one toggle
// everything else obeys — the shell's record button, which flips
// runner.SetRecording. An MCP client drives the same machine a replay does, so
// what it did belongs in the same recording.
type macroRecorder struct {
	runner *agent.Runner
	cfg    *config.Config
}

func (m macroRecorder) Recording() bool           { return m.runner.Recording() }
func (m macroRecorder) AppendToMacro(line string) { m.cfg.AppendToMacro(line) }

func main() {
	root := flag.String("root", "", "project root holding INSTANCE and the <instance>/ directories")
	instance := flag.String("instance", "", "<instance> directory resolved by the shell; holds this instance's src/ macros and logs/")
	flag.Parse()
	if *root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			os.Exit(1)
		}
		*root = filepath.Join(home, ".pob")
	}

	// A machine has one instance and it keeps its id for good. The shell
	// resolves it before spawning us, because it needs it for the toolbar;
	// without one — running headless, or from the CLI — it is worked out here
	// the same way, and both arrive at the same answer.
	instanceID := *instance
	if instanceID == "" {
		instanceID = storage.ResolveInstanceID(*root)
	}

	applog.Init(*root)
	cfg := config.New(*root, instanceID)
	store := storage.New(*root, instanceID, cfg.SettingsDict)
	applog.SetInstanceSink(func(level, message string) {
		store.LogInstance(level, message)
	})
	store.WriteInstanceStart()
	store.LogInstancef("INSTANCE START", "id=%s pid=%d", store.InstanceID(), os.Getpid())

	client := ipc.NewStdio()
	// Frames go down their own connection rather than sharing the JSON-RPC
	// line with every mouse move — opened here, before anything can ask for
	// one. A shell that does not take up the offer keeps answering the old
	// way, so this failing is not worth refusing to start over.
	if err := client.ServeFrames(); err != nil {
		applog.Errorf("IPC: no frame channel (%v); frames will come down the JSON-RPC line", err)
	}
	br := bridge.New(client)
	// The psl compiler is what fills the :: … :: slots in a macro. It runs in
	// <root>, so the .pslrc naming the models and keys sits beside the rest of
	// what Pob works with — psl falls back to the home directory itself.
	compiler := psl.Compiler{Binary: cfg.PSLBinary(), Dir: *root}
	runner := agent.NewRunner(cfg, store, compiler, br)

	// Every instance on this machine clicks with its one pointer and types
	// into its one focus, so one operates at a time (internal/oplock). The
	// lock is the machine's and not a root's: it sits in ~/.pob whatever
	// --root says, or two instances started with different roots would each
	// believe they had the machine to themselves.
	lockDir, err := oplock.DefaultDir()
	if err != nil {
		lockDir = *root
	}
	lock := oplock.New(lockDir, instanceID)
	lock.UserIdle = time.Duration(cfg.UserIdle() * float64(time.Second))
	lock.Lease = time.Duration(cfg.OperationLease() * float64(time.Second))
	runner.SetLock(lock)
	br.SetGate(lock)
	// The shell saw input Pob did not post: the person at the machine is using
	// it. Written down for every instance to see, and the end of a macro of
	// this one's that was operating it.
	client.Handle("user.input", func(params map[string]any) {
		lock.UserInput()
		runner.UserInput()
	})

	client.Handle("run.macro", func(params map[string]any) {
		runner.RunMacro()
	})
	client.Handle("run.stop", func(params map[string]any) {
		runner.Stop()
	})
	client.Handle("recording.changed", func(params map[string]any) {
		recording, _ := params["recording"].(bool)
		runner.SetRecording(recording)
	})
	client.Handle("screenshot.take", func(params map[string]any) {
		runner.TakeScreenshot()
	})

	// The toolbar's state, as the shell reports it whenever a button changes:
	// what /status shows as "ui" and what the menu page's toggles flip from.
	ui := &uiState{state: map[string]any{}}
	client.Handle("ui.state", func(params map[string]any) {
		ui.set(params)
	})

	// Where the frame comes from and the clicks go (internal/pobio): the
	// window by default, another Pob or a camera and a board when io.json says
	// so. Installed on the bridge before anything captures or clicks, so the
	// first frame already comes from the right place.
	io := pobio.New(cfg.InstanceDir(), applog.Logf)
	io.FFmpeg = func() (string, error) { return server.FindFFmpeg(cfg.StreamConfig().FFmpeg) }
	io.HideConsole = server.HideConsole
	io.OnState = func(st pobio.State) { br.NotifyIOState(stateMap(st)) }
	br.SetIO(io)
	shellIO := &ioShell{br: br, cfg: cfg, io: io, rec: macroRecorder{runner: runner, cfg: cfg}, maxWidth: 1600, quality: 70}
	client.Handle("io.watch", shellIO.watch)
	client.Handle("io.input", shellIO.input)
	client.Handle("io.request", shellIO.request)
	// Asked for again by a shell that has just come up, since the first
	// io.state can go out before it is listening.
	client.Handle("io.query", func(map[string]any) { br.NotifyIOState(stateMap(io.State())) })

	// Several instances can run on one machine, and each needs ports of its
	// own: the first takes mcp_port and server_port (8032 and 8033), the second
	// the pair two above (8034 and 8035), and so on. The slot is picked once,
	// here, as the lowest one whose ports are both free, so an instance's MCP
	// and Pob server always sit side by side.
	cfg.PortSlot = pickPortSlot(cfg)
	if cfg.PortSlot > 0 {
		applog.Logf("Ports: slot %d (MCP %d, server %d)", cfg.PortSlot, cfg.MCPPort(), cfg.ServerPort())
	}

	// The MCP server starts with the instance, on the port a client's config
	// names: registering it is a thing done once, and a client that then finds
	// nothing listening reports a broken server rather than a stopped one. So
	// it is up whenever the app is, and "mcp": false in settings.json is what
	// keeps the port closed. `pob mcp start` still moves it to another port.
	mcp := mcpserver.New(br)
	mcp.SetRecorder(macroRecorder{runner: runner, cfg: cfg})
	if cfg.MCPEnabled() {
		if err := mcp.Start(cfg.MCPHost(), cfg.MCPPort()); err != nil {
			applog.Errorf("MCPServer: not started: %v", err)
		}
	}

	// The Pob server does start with the instance, so that reaching for a
	// phone is all it takes: it serves the API and the web UI at
	// http://<machine>:<port> for anyone on the same network, which is why
	// "server": false in settings.json turns it off.
	srv := server.New(store.InstanceID(), br.Remote(), applog.Logf)
	// What the index page reports. The server knows its own address and
	// nothing else about the instance running behind it, so the rest is read
	// here, where it is known — and read on each request, since the whole
	// point of the page is what is true now.
	srv.SetStatus(func() server.Status {
		return server.Status{
			Root:      cfg.Root,
			PSL:       compiler.Describe(),
			Executing: runner.Running(),
			Lock:      lockStatus(lock),
			Session:   runner.CurrentSession(),
			Recording: runner.Recording(),
			ViewFPS:   cfg.ViewFPS(),
			// Every address it answers on, not a fixed loopback one: this page
			// is read from another machine as often as from this one, and the
			// address that machine needs is the address it has to be told.
			MCP: mcp.URLs(),
			UI:  ui.get(),
			IO:  stateMap(io.State()),
		}
	})
	// The server asks the IO only whose frame it is serving, and the menu page
	// presses the toolbar through it — see server/io.go and server/menu.go.
	srv.SetIO(ioControl{m: io})
	// Its own addresses, so a source pointed back at this instance is refused
	// rather than becoming a frame of a frame.
	io.SelfURLs = srv.URLs
	if cfg.ServerEnabled() {
		if err := srv.Start(cfg.ServerPort()); err != nil {
			applog.Errorf("Server: not started: %v", err)
		}
	}
	// Told once, here: the server is started with the instance and runs for as
	// long as it does, so this address is the address until the app is quit.
	br.NotifyServerState(srv.Running(), srv.URL())
	// After the server, so a saved io.json pointing at this server's own
	// address is refused the way a new one would be.
	if saved := io.Config(); saved.Mode != pobio.ModeLocal {
		if err := io.Set(saved); err != nil {
			applog.Errorf("IO: %s not started: %v", saved.Mode, err)
		}
	} else {
		io.Start()
	}

	// The live video stream (server/stream.go): off until the toolbar's Stream
	// button — or `pob stream start` — turns it on. The shell's button follows
	// what it is told here rather than what it last asked for, so a stream
	// started from the terminal, or one whose encoder died, shows as it is.
	srv.SetStreamListener(func(streaming bool, url string, err error) {
		br.NotifyStreamState(streaming, url)
		if err != nil {
			applog.Errorf("Stream: %v", err)
			br.ShowAlert("Stream stopped", err.Error())
		}
	})
	toggleStream := func(on bool) {
		if !on {
			srv.StopStream()
			return
		}
		url, err := srv.StartStream(cfg.StreamConfig())
		if err != nil {
			applog.Errorf("Stream: not started: %v", err)
			br.NotifyStreamState(false, "")
			br.ShowAlert("Cannot stream", err.Error())
			return
		}
		applog.Logf("Stream: open %s in VLC (Media ▸ Open Network Stream)", url)
	}
	client.Handle("stream.toggle", func(params map[string]any) {
		toggleStream(!srv.Streaming())
	})
	// The menu page's file buttons read and write the instance's files through
	// the server rather than opening them on this machine — see server/files.go.
	srv.SetFiles(cfg.Root, store.InstanceDir())
	srv.SetMenu(&menu{ui: ui, br: br, runner: runner, srv: srv, io: io, stream: toggleStream})

	// The control server lets the `pob` CLI drive this instance; it always
	// runs, on an ephemeral port advertised in <instance>/instance.json.
	ctl := ctlserver.New(cfg, store, runner, mcp, srv, br, compiler)
	ctl.SetIO(io)
	ctl.SetLock(func() string { return lockStatus(lock) })
	_ = ctl.Start()

	applog.Eventf("pob-core started (instance %s)", store.InstanceID())

	// Both ways out use the same once-only shutdown record: the shell closing
	// stdin, or a direct signal from stop.sh / the operating system.
	var shutdown sync.Once
	stopInstance := func(reason string) {
		shutdown.Do(func() {
			sessionID := runner.CurrentSession()
			if sessionID == "" {
				sessionID = "pending"
			}
			if !runner.StopAndWait(5 * time.Second) {
				store.LogInstancef("MACRO STOP", "session=%s status=%q", sessionID, "forced by instance shutdown timeout")
			}
			applog.Eventf("pob-core stopping (instance %s, %s)", store.InstanceID(), reason)
			ctl.Stop()
			srv.Stop()
			lock.Close()
			io.Close()
			store.WriteInstanceEnd()
			store.LogInstancef("INSTANCE STOP", "id=%s pid=%d reason=%q", store.InstanceID(), os.Getpid(), reason)
		})
	}

	// Record the end time when killed directly (e.g. stop.sh straggler cleanup).
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		s := <-sig
		stopInstance("signal " + s.String())
		os.Exit(0)
	}()

	// Blocks until stdin closes — i.e. the shell exits — then we exit too.
	client.Run()
	stopInstance("shell disconnected")
}

// lockStatus is the machine's lock as this instance sees it, for the status
// page: "held" when it is this instance's, who has it when it is not, and ""
// when it is free.
func lockStatus(lock *oplock.Lock) string {
	if lock.Held() {
		return "held"
	}
	if holder, ok := lock.Holder(); ok {
		return holder.String()
	}
	return ""
}

// maxPortSlots is how many slots pickPortSlot tries — far more instances than
// one machine runs.
const maxPortSlots = 50

// pickPortSlot finds the lowest slot whose ports — those of the servers that
// are turned on — can all be bound, testing each the way its server binds it.
// The ports are released again straight away; the servers take them a moment
// later. With nothing free it falls back to slot 0, where the servers report
// the port as taken.
func pickPortSlot(cfg *config.Config) int {
	mcpOn, srvOn := cfg.MCPEnabled(), cfg.ServerEnabled()
	for slot := 0; slot < maxPortSlots; slot++ {
		step := config.PortStep * slot
		var held []net.Listener
		free := true
		try := func(addr string) {
			if !free {
				return
			}
			l, err := net.Listen("tcp", addr)
			if err != nil {
				free = false
				return
			}
			held = append(held, l)
		}
		if mcpOn {
			try(net.JoinHostPort(cfg.MCPHost(), strconv.Itoa(cfg.BaseMCPPort()+step)))
		}
		if srvOn {
			try(":" + strconv.Itoa(cfg.BaseServerPort()+step))
		}
		for _, l := range held {
			_ = l.Close()
		}
		if free {
			return slot
		}
	}
	return 0
}
