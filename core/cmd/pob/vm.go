// The microVMs on their own (`pob vm …`): list them and open a VNC viewer on
// one, stop, start or restart them (vmpower.go), delete the ones picked, or
// launch another. Every machine here is one
// `pob launch --msb` started — msbvm.go is how they are found, and
// vm/msb/launch.sh is what builds and boots them.
package main

import (
	"crypto/des"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// vmUsage is what a bare `pob vm` (or `pob vm help`) prints: the vm lines of
// `pob help`, without the rest of it.
const vmUsage = `Usage: pob vm <command> [args]

Commands:
  list [name]        List the microVMs and pick one to open a VNC viewer on —
                     arrow keys to move, enter to open. Only a running VM has a
                     screen to open; a name opens that one without asking
  stop [name…]       Stop running VMs — named, picked from the list, or --all.
                     The machine and its disk stay, to be started again
  start [name…]      Bring stopped VMs back under the same name, on the same
                     instance, ports and screen — named, picked, or --all.
                     Takes --start and --vncviewer, as launch does
  restart [name…]    Stop and then start them, the same way
  delete [name…]     Pick VMs from the list to remove, each with its disk —
                     space to tick, a for all, enter to delete. Names delete
                     those; --stopped is every VM that is not running. Asks
                     first, unless --yes
  launch [instance…] Start a microVM, the same as launch --msb: pick the
                     instance from the list, then how many. Takes launch's
                     --start, --macropsl, --count and --vncviewer
  new [name]         Create a new instance inside a new VM: pick the engine
                     (only msb so far, or --engine msb), name the instance as
                     pob new does, and boot it — then a VNC viewer opens on
                     each new VM (--no-vncviewer to skip). Takes vm launch's
                     flags
  viewer [name…]     Open one web page that drives several running VMs at once —
                     tick them in the list (or name them, or --all); the page
                     shows the first one's screen and every click and key goes
                     to all of them. Takes --port and --no-open
  exec "<command>"   Run a shell command inside a running VM picked from the
                     list (--vm <name> to name it), with this terminal attached;
                     the command's exit status is pob's

See docs/Pob/16_Microsandbox.md.
`

// cmdVM dispatches `pob vm <sub>`. A bare `pob vm` is its help: which of the
// subcommands is meant is not something to guess.
func cmdVM(root string, args []string) {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
		args = args[1:]
	}
	switch sub {
	case "", "help", "-h", "-help", "--help":
		fmt.Print(vmUsage)
	case "list", "ls":
		cmdVMList(root, args)
	case "delete", "del", "rm":
		cmdVMDelete(root, parseVMDeleteArgs(args))
	case "start":
		cmdVMStart(root, parseVMPowerArgs(sub, args))
	case "stop":
		cmdVMStop(root, parseVMPowerArgs(sub, args))
	case "restart":
		cmdVMRestart(root, parseVMPowerArgs(sub, args))
	case "launch":
		// `pob launch --msb` with the flag already said, so everything that
		// launch takes — an instance, --start, --count, --vncviewer — is taken
		// here the same way and checked the same way.
		cmdLaunchMSB(root, parseLaunchArgs(append([]string{"--msb"}, args...)))
	case "new":
		cmdVMNew(root, args)
	case "viewer", "view":
		cmdVMViewer(root, parseVMViewerArgs(args))
	case "exec":
		cmdVMExec(root, parseVMExecArgs(args))
	default:
		fail("unknown vm command %q — `pob vm list`, `start`, `stop`, `restart`, `delete`, `launch`, `new`, `viewer` or `exec`", sub)
	}
}

// cmdVMNew is `pob new` followed by `pob vm launch` on what it made: the
// words are the new instance's name, the flags are launch's. The flags are
// checked before anything is created, so a mistyped one leaves no instance
// behind.
func cmdVMNew(root string, args []string) {
	args, engine := takeVMEngine(args)
	// A new VM opens a VNC viewer on its screen once Pob is up — a machine
	// just made is one you want to look at. --no-vncviewer leaves it closed.
	viewer := true
	rest := args[:0:0]
	for _, arg := range args {
		if arg == "--no-vncviewer" || arg == "-no-vncviewer" {
			viewer = false
			continue
		}
		rest = append(rest, arg)
	}
	opts := parseLaunchArgs(append([]string{"--msb"}, rest...))
	opts.viewer = opts.viewer || viewer
	engine = pickVMEngine(engine)
	switch engine {
	case "msb":
	default:
		fail("unknown VM engine %q — the engines are: %s", engine, strings.Join(vmEngines, ", "))
	}
	if runtime.GOOS == "windows" {
		fail("vm new starts a microVM, which needs microsandbox — it runs on macOS and Linux, see docs/Pob/16_Microsandbox.md")
	}
	if _, err := msbScript(); err != nil {
		fail("%v", err)
	}
	info, _ := createInstance(root, opts.instance)
	opts.instance = info.ID
	opts.names = []string{info.ID}
	cmdLaunchMSB(root, opts)
}

// vmEngines are what a new VM can run on, in the order the picker shows them.
// microsandbox is the only one so far.
var vmEngines = []string{"msb"}

var vmEngineLabels = map[string]string{
	"msb": "msb        microsandbox microVM (macOS, Linux)",
}

// takeVMEngine pulls --engine <name> (or --engine=<name>) out of the args.
func takeVMEngine(args []string) ([]string, string) {
	var rest []string
	engine := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--engine" || arg == "-engine":
			if i+1 >= len(args) {
				fail("--engine names the VM engine — `pob vm new --engine msb`")
			}
			engine = args[i+1]
			i++
		case strings.HasPrefix(arg, "--engine="):
			engine = strings.TrimPrefix(arg, "--engine=")
		default:
			rest = append(rest, arg)
		}
	}
	return rest, engine
}

// pickVMEngine settles which engine the VM runs on: the one --engine named,
// the one picked from the list, or — with nobody to ask — the first. The list
// is shown even with a single engine in it: the launch says what it is about
// to run on rather than assuming, and enter takes it.
func pickVMEngine(named string) string {
	if named != "" {
		return named
	}
	if !isTerminal(os.Stdin) {
		return vmEngines[0]
	}
	rows := make([]string, len(vmEngines))
	for i, e := range vmEngines {
		rows[i] = vmEngineLabels[e]
	}
	choice, handled := chooseRows("Which engine to run the VM on? (↑/↓ to move, enter to pick, q to cancel)", rows, 0, false)
	if !handled {
		fmt.Println("Engines:")
		for i, row := range rows {
			fmt.Printf("  %2d) %s\n", i+1, row)
		}
		answer := strings.TrimSpace(prompt("Which engine? (enter for 1): "))
		if answer == "" {
			return vmEngines[0]
		}
		for i, e := range vmEngines {
			if answer == fmt.Sprint(i+1) || answer == e {
				return e
			}
		}
		fail("%q is not one of the engines listed", answer)
	}
	if choice == nil {
		fmt.Println("Cancelled.")
		os.Exit(0)
	}
	return vmEngines[choice[0]]
}

// vmsOrExplain is the VM list, or nil after saying why there is none to show:
// no microsandbox on this machine is a different answer from no machines in it.
func vmsOrExplain(root string) []msbVM {
	if !msbInstalled() {
		if runtime.GOOS == "windows" {
			fmt.Println("No VMs — microsandbox runs on macOS and Linux, not Windows.")
		} else {
			fmt.Println("No VMs — microsandbox (msb) is not installed. See docs/Pob/16_Microsandbox.md.")
		}
		return nil
	}
	vms := msbVMs(root)
	if len(vms) == 0 {
		fmt.Println("No Pob VMs on this machine — `pob vm launch` starts one.")
	}
	return vms
}

// vmRows formats the VMs as the chooser's rows, one column width for all.
func vmRows(vms []msbVM) []string {
	width := 14
	for _, vm := range vms {
		if len(vm.Name) > width {
			width = len(vm.Name)
		}
	}
	rows := make([]string, len(vms))
	for i, vm := range vms {
		rows[i] = fmt.Sprintf("%-*s %-10s %-9s %s", width, vm.Name, vm.InstanceLabel(), vmState(vm), vm.Screen())
	}
	return rows
}

func vmState(vm msbVM) string {
	if vm.Running {
		return "running"
	}
	return "stopped"
}

// findVM is the VM called name, exactly — the names are drawn, so there is no
// near miss worth guessing at.
func findVM(vms []msbVM, name string) (msbVM, bool) {
	for _, vm := range vms {
		if vm.Name == name {
			return vm, true
		}
	}
	return msbVM{}, false
}

// cmdVMList shows every Pob VM and opens a VNC viewer on the one picked. A name
// after `list` opens that one without asking; with nobody at the keyboard it is
// only the listing.
func cmdVMList(root string, args []string) {
	name := ""
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			fail("unknown vm list option %q — run `pob help`", arg)
		}
		name = arg
	}
	vms := vmsOrExplain(root)
	if len(vms) == 0 {
		return
	}

	if name != "" {
		vm, ok := findVM(vms, name)
		if !ok {
			fail("no VM called %q — `pob vm list` shows them", name)
		}
		openVMViewer(root, vm)
		return
	}

	if !isTerminal(os.Stdin) {
		printVMTable(root)
		return
	}

	rows := vmRows(vms)
	choice, handled := chooseRows("Which VM to open? (↑/↓ to move, enter to open a VNC viewer on it, q to cancel)", rows, 0, false)
	if !handled {
		// No raw mode: the numbered list, and a number or a name typed back.
		fmt.Println("VMs:")
		for i, row := range rows {
			fmt.Printf("  %2d) %s\n", i+1, row)
		}
		answer := prompt("Which VM to open? (enter to cancel): ")
		if answer == "" {
			fmt.Println("Cancelled.")
			return
		}
		i, ok := vmAnswerToIndex(vms, answer)
		if !ok {
			fail("%q is not one of the VMs listed", answer)
		}
		choice = []int{i}
	}
	if choice == nil {
		fmt.Println("Cancelled.")
		return
	}
	openVMViewer(root, vms[choice[0]])
}

// vmAnswerToIndex resolves a row number or a name typed at the numbered prompt.
func vmAnswerToIndex(vms []msbVM, answer string) (int, bool) {
	answer = strings.TrimSpace(answer)
	for i, vm := range vms {
		if fmt.Sprint(i+1) == answer || vm.Name == answer {
			return i, true
		}
	}
	return 0, false
}

// openVMViewer opens a VNC viewer on a running VM's screen — the same viewer, the
// same arguments and the same password file `launch --msb --vncviewer` uses, so
// a window opened later is the window the launch would have opened.
func openVMViewer(root string, vm msbVM) {
	if !vm.Running {
		fail("%s is stopped, so there is no screen to open — `pob vm start %s` brings it back,\n"+
			"      `pob vm delete` removes it", vm.Name, vm.Name)
	}
	if vm.VNCPort == 0 {
		fail("%s publishes no VNC port to this machine, so there is no screen to open", vm.Name)
	}
	viewer, err := findVNCViewer(vm.VNCPassword)
	if err != nil {
		fail("%v", err)
	}

	stateDir := filepath.Join(root, "msb")
	_ = os.MkdirAll(stateDir, 0o755)
	host := fmt.Sprintf("127.0.0.1::%d", vm.VNCPort)
	var args []string
	switch base := filepath.Base(viewer); {
	case base == "open":
		// macOS Screen Sharing, which takes the password in the URL.
		if vm.VNCPassword != "" {
			args = []string{fmt.Sprintf("vnc://:%s@127.0.0.1:%d", vm.VNCPassword, vm.VNCPort)}
		} else {
			args = []string{fmt.Sprintf("vnc://127.0.0.1:%d", vm.VNCPort)}
		}
	case strings.HasPrefix(base, "vncviewer"):
		if vm.VNCPassword != "" {
			file := filepath.Join(stateDir, "vnc-passwd-"+vm.Name)
			if err := writeVNCPasswd(file, vm.VNCPassword); err == nil {
				args = append(args, "-passwd", file)
			} else {
				fmt.Printf("⚠️  Could not write a password file for the viewer — it will ask for one (%s).\n", vm.VNCPassword)
			}
		}
		// The guest's screen is the size the macro's coordinates were recorded
		// against; a viewer that resized it would move every one of them.
		args = append(args, "-RemoteResize=0", host)
	default:
		args = []string{host}
	}

	cmd := exec.Command(viewer, args...)
	cmd.SysProcAttr = detachSysProcAttr
	if log, err := os.Create(filepath.Join(stateDir, "viewer.log")); err == nil {
		cmd.Stdout, cmd.Stderr = log, log
		defer log.Close()
	}
	fmt.Printf("🖥  Opening %s on 127.0.0.1:%d (%s)…\n", viewer, vm.VNCPort, vm.Name)
	if err := cmd.Start(); err != nil {
		fail("could not start %s: %v", viewer, err)
	}
	_ = cmd.Process.Release()

	// The ways back in, each one a line to copy: the web UI, this same viewer
	// started by hand, and a shell inside the guest.
	fmt.Println()
	if port := msbWebPort(root, vm.Name); port > 0 {
		fmt.Printf("🌐 Web UI:   http://127.0.0.1:%d/\n", port)
	}
	fmt.Printf("🖥  Viewer:   %s\n", shellCommandLine(append([]string{viewer}, args...)))
	fmt.Printf("🐚 Shell:    msb exec -t %s -- bash\n", vm.Name)
	fmt.Println()
}

// shellCommandLine joins a command and its arguments into one line a shell
// takes back as the same words: anything beyond the plainly safe characters is
// single-quoted, with any quote inside it closed, escaped and reopened.
func shellCommandLine(words []string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		safe := w != ""
		for _, r := range w {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:=@,+%", r)) {
				safe = false
				break
			}
		}
		if safe {
			quoted[i] = w
		} else {
			quoted[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
		}
	}
	return strings.Join(quoted, " ")
}

// findVNCViewer picks the viewer the way vm/msb/launch.sh does: POB_MSB_VIEWER
// when it names a command, TigerVNC on the PATH or inside TigerVNC.app, and on
// macOS the Screen Sharing that `open` starts on a vnc:// URL. Each is started by
// its real path rather than a symlink to it — TigerVNC.app's Info.plist, which
// keeps the window off Retina scaling, is only read when it is.
func findVNCViewer(password string) (string, error) {
	named := os.Getenv("POB_MSB_VIEWER")
	switch strings.ToLower(named) {
	case "", "0", "1", "on", "yes", "true":
	default:
		path, err := exec.LookPath(named)
		if err != nil {
			return "", fmt.Errorf("POB_MSB_VIEWER is %q, and there is no such command here", named)
		}
		return realPath(path), nil
	}

	if path, err := exec.LookPath("vncviewer"); err == nil {
		return realPath(path), nil
	}
	bundles := []string{"/Applications/TigerVNC.app/Contents/MacOS/vncviewer"}
	if home, ok := homeDir(); ok {
		bundles = append(bundles, filepath.Join(home, "Applications/TigerVNC.app/Contents/MacOS/vncviewer"))
	}
	for _, path := range bundles {
		if exists(path) {
			return path, nil
		}
	}
	if runtime.GOOS == "darwin" {
		if password == "" {
			fmt.Fprintln(os.Stderr, "⚠️  No TigerVNC here, so this opens macOS Screen Sharing — and that one will not\n"+
				"   connect to a server with no password. Install a viewer that will:\n"+
				"     brew install --cask tigervnc\n"+
				"   or launch the VM with a password: POB_MSB_VNC_PASSWORD=pob pob vm launch")
		}
		return "open", nil
	}
	return "", fmt.Errorf("no VNC viewer to open — install TigerVNC:\n" +
		"      brew install --cask tigervnc          (macOS)\n" +
		"      apt install tigervnc-viewer           (Debian, Ubuntu)\n" +
		"      Or name the one you have: POB_MSB_VIEWER=<command>")
}

func realPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// writeVNCPasswd writes the file a VNC viewer signs in with: eight bytes of
// password, NUL-padded, DES-encrypted under the fixed key every VNC uses (here
// with each byte's bits already reversed, the order VNC feeds it to DES in).
func writeVNCPasswd(file, password string) error {
	key := []byte{0xE8, 0x4A, 0xD6, 0x60, 0xC4, 0x72, 0x1A, 0xE0}
	block, err := des.NewCipher(key)
	if err != nil {
		return err
	}
	plain := make([]byte, 8)
	copy(plain, password)
	sealed := make([]byte, 8)
	block.Encrypt(sealed, plain)
	return os.WriteFile(file, sealed, 0o600)
}

// vmDeleteOptions is what `pob vm delete` was told: the VMs named, every
// stopped one, and whether the question has been answered in advance.
type vmDeleteOptions struct {
	names   []string
	stopped bool
	yes     bool
}

func parseVMDeleteArgs(args []string) vmDeleteOptions {
	opts := vmDeleteOptions{}
	for _, arg := range args {
		switch arg {
		case "--yes", "-yes", "-y":
			opts.yes = true
		case "--stopped", "-stopped":
			opts.stopped = true
		default:
			if strings.HasPrefix(arg, "-") {
				fail("unknown vm delete option %q — run `pob help`", arg)
			}
			opts.names = append(opts.names, arg)
		}
	}
	if opts.stopped && len(opts.names) > 0 {
		fail("--stopped is every stopped VM, so it goes without names — `pob vm delete --stopped`, or `pob vm delete %s`",
			strings.Join(opts.names, " "))
	}
	return opts
}

// cmdVMDelete removes the VMs named, every stopped one with --stopped, or the
// ones ticked in the list — each with its disk, stopped first when it is up.
// Asks before it does, like `del` and `purge`, unless --yes.
func cmdVMDelete(root string, opts vmDeleteOptions) {
	vms := vmsOrExplain(root)
	if len(vms) == 0 {
		return
	}

	var targets []msbVM
	switch {
	case opts.stopped:
		for _, vm := range vms {
			if !vm.Running {
				targets = append(targets, vm)
			}
		}
		if len(targets) == 0 {
			fmt.Println("No stopped VMs to delete.")
			return
		}
	case len(opts.names) > 0:
		seen := map[string]bool{}
		for _, name := range opts.names {
			vm, ok := findVM(vms, name)
			if !ok {
				fail("no VM called %q — `pob vm list` shows them", name)
			}
			if !seen[name] {
				seen[name] = true
				targets = append(targets, vm)
			}
		}
	default:
		if !isTerminal(os.Stdin) {
			fail("vm delete asks which VMs, and there is nobody to ask — name them, or `pob vm delete --stopped`")
		}
		targets = pickVMs(vms)
		if len(targets) == 0 {
			fmt.Println("Nothing deleted.")
			return
		}
	}

	if !opts.yes && !confirmVMDelete(targets) {
		fmt.Println("Nothing deleted.")
		return
	}

	removed, failed := 0, 0
	for _, vm := range targets {
		fmt.Printf("Removing the VM %s…\n", vm.Name)
		if err := msbRemove(vm.Name); err != nil {
			fmt.Fprintf(os.Stderr, "pob: could not remove %s: %v\n", vm.Name, err)
			failed++
			continue
		}
		forgetVM(root, vm.Name)
		removed++
	}
	fmt.Printf("Deleted %s.\n", countOf(removed, "VM"))
	if failed > 0 {
		fmt.Fprintf(os.Stderr, "pob: %s left behind — see above.\n", countOf(failed, "VM"))
		os.Exit(1)
	}
}

// pickVMs is the multi-select over the VMs: space ticks, a ticks every one,
// enter takes the ticked rows. nil when cancelled.
func pickVMs(vms []msbVM) []msbVM {
	rows := vmRows(vms)
	choice, handled := chooseRows("Which VMs to delete? (↑/↓ to move, space to select, a for all, enter to delete, q to cancel)", rows, 0, true)
	if !handled {
		fmt.Println("VMs:")
		for i, row := range rows {
			fmt.Printf("  %2d) %s\n", i+1, row)
		}
		// No default here: an enter is not an answer to which machines go.
		answer := prompt("Which VMs to delete? (e.g. 1,3; enter to cancel): ")
		for _, field := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
			i, ok := vmAnswerToIndex(vms, field)
			if !ok {
				fail("%q is not one of the VMs listed", field)
			}
			choice = append(choice, i)
		}
	}
	var picked []msbVM
	seen := map[int]bool{}
	for _, i := range choice {
		if !seen[i] {
			seen[i] = true
			picked = append(picked, vms[i])
		}
	}
	return picked
}

// confirmVMDelete lists what is about to go and waits for a yes. Anything else,
// nothing included, is a no.
func confirmVMDelete(targets []msbVM) bool {
	if !isTerminal(os.Stdin) {
		fail("vm delete asks before deleting, and there is nobody to ask — add --yes to say it outright")
	}
	running := 0
	for _, vm := range targets {
		if vm.Running {
			running++
		}
	}
	fmt.Println("About to delete, each with its disk:")
	for _, vm := range targets {
		fmt.Printf("  %-14s %-10s %s\n", vm.Name, vm.InstanceLabel(), vmState(vm))
	}
	question := fmt.Sprintf("Delete %s? [y/N]: ", countOf(len(targets), "VM"))
	if running > 0 {
		question = fmt.Sprintf("Delete %s (%d running, stopped first)? [y/N]: ", countOf(len(targets), "VM"), running)
	}
	return yesish(prompt(question))
}
