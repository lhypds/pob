// Commands that open something for a person to look at: `pob config` (the
// machine's settings.json in vim), `pob log` (app.log, followed as it grows),
// `pob instance list`, and `pob viewer` (an instance's /view page, picked from
// the running ones).
package main

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"pob/core/internal/storage"
)

// cmdConfig opens ~/.pob/settings.json in vim, with this terminal attached.
// The editor's exit status is pob's.
func cmdConfig(root string, args []string) {
	if len(args) > 0 {
		fail("config takes no arguments — `pob config` opens %s", filepath.Join(root, "settings.json"))
	}
	path := filepath.Join(root, "settings.json")
	editor := findEditor()
	if editor == "" {
		fail("no vim to open %s with — install vim, or edit the file directly", path)
	}
	runAttached(editor, path)
}

// findEditor is vim, or vi where only that is installed. On Windows, where
// neither usually is, Notepad stands in.
func findEditor() string {
	for _, name := range []string{"vim", "vi"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	if runtime.GOOS == "windows" {
		if p, err := exec.LookPath("notepad"); err == nil {
			return p
		}
	}
	return ""
}

// cmdLog follows ~/.pob/app.log — tail -f, or its PowerShell equivalent on
// Windows — until Ctrl-C.
func cmdLog(root string, args []string) {
	if len(args) > 0 {
		fail("log takes no arguments — `pob log` follows %s", filepath.Join(root, "app.log"))
	}
	path := filepath.Join(root, "app.log")
	if _, err := os.Stat(path); err != nil {
		fail("there is no %s yet — it is written once Pob has been launched", path)
	}
	if runtime.GOOS == "windows" {
		runAttached("powershell", "-NoProfile", "-Command",
			"Get-Content -LiteralPath '"+strings.ReplaceAll(path, "'", "''")+"' -Tail 10 -Wait")
		return
	}
	runAttached("tail", "-f", path)
}

// runAttached runs a program with this terminal as its own and exits with its
// status.
func runAttached(name string, args ...string) {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.ExitCode())
		}
		fail("could not run %s: %v", name, err)
	}
}

// cmdInstance is `pob instance <sub>`. list is the only one so far, and a bare
// `pob instance` is that.
func cmdInstance(root string, args []string) {
	sub := "list"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "list", "ls":
		cmdInstanceList(root, args[min(1, len(args)):])
	default:
		// `pob inst pb-a703` — a name in place of list is that instance.
		if _, ok := findInstance(storage.ListInstances(root), strings.Join(args, " ")); ok {
			cmdInstanceList(root, args)
			return
		}
		fail("unknown instance command %q — `pob inst` lists them, `pob inst <instance>` shows one", sub)
	}
}

// cmdInstanceList lists every instance and asks which one to show, then shows
// that one's details. A name shows that instance without the list. With nobody
// at the keyboard it is the table alone — there is no one to pick a row.
func cmdInstanceList(root string, names []string) {
	instances := storage.ListInstances(root)
	if len(instances) == 0 {
		fmt.Println("No instances — `pob new` makes one.")
		return
	}
	if len(names) > 0 {
		for _, info := range namedInstances(instances, names) {
			showInstanceInfo(root, info)
		}
		return
	}
	if !isTerminal(os.Stdin) {
		printInstanceTable(root, theInstance(root))
		return
	}

	running := map[string]bool{}
	for _, info := range instances {
		if inst := loadInstance(root, info.ID); inst != nil && inst.Running {
			running[info.ID] = true
		}
	}
	vms := msbVMs(root)
	selected := indexOfInstance(instances, storage.ResolveInstanceID(root))
	picked := pickInstances("Which instances?", "pick", instances, running, vms, selected)
	if len(picked) == 0 {
		fmt.Println("Cancelled.")
		return
	}
	fmt.Println()
	instanceAction(root, picked, running)
}

// instanceAction asks what to do with the instances just picked and does it to
// each in turn. The actions offered follow their state: Start when any of them
// is stopped, Restart and Kill when any is running; Show info and Delete
// always. Each action passes over an instance it has nothing to do to.
func instanceAction(root string, picked []storage.InstanceInfo, running map[string]bool) {
	type action struct {
		label string
		do    func()
	}
	each := func(f func(storage.InstanceInfo)) func() {
		return func() {
			for i, info := range picked {
				if i > 0 {
					fmt.Println()
				}
				f(info)
			}
		}
	}
	anyRunning, anyStopped := false, false
	var ids, labels []string
	for _, info := range picked {
		if running[info.ID] {
			anyRunning = true
		} else {
			anyStopped = true
		}
		ids = append(ids, info.ID)
		labels = append(labels, info.Label())
	}

	actions := []action{{"Show info", each(func(info storage.InstanceInfo) { showInstanceInfo(root, info) })}}
	if anyStopped {
		actions = append(actions, action{"Start     launch the app", each(func(info storage.InstanceInfo) {
			startInstance(root, info)
		})})
	}
	if anyRunning {
		actions = append(actions,
			action{"Restart   quit the app and launch it again", each(func(info storage.InstanceInfo) {
				if running[info.ID] {
					restartInstance(root, info)
				}
			})},
			action{"Kill      quit the app, wherever it is running", each(func(info storage.InstanceInfo) {
				killNamed(root, info.ID)
			})})
	}
	actions = append(actions, action{"Delete    macros and sessions (asks first)", func() {
		cmdDel(root, delOptions{word: "del", names: ids})
	}})

	what := strings.Join(labels, ", ")
	if len(picked) > 3 {
		what = fmt.Sprintf("%d instances", len(picked))
	}
	rows := make([]string, len(actions))
	for i, a := range actions {
		rows[i] = a.label
	}
	question := fmt.Sprintf("What to do with %s? (↑/↓ to move, enter to pick, q to cancel)", what)
	choice, handled := chooseRows(question, rows, 0, false)
	if !handled {
		fmt.Printf("What to do with %s?\n", what)
		for i, row := range rows {
			fmt.Printf("  %d) %s\n", i+1, row)
		}
		answer := strings.TrimSpace(prompt("Pick one (enter for 1): "))
		n := 1
		if answer != "" {
			if _, err := fmt.Sscan(answer, &n); err != nil || n < 1 || n > len(actions) {
				fail("%q is not one of the actions listed", answer)
			}
		}
		choice = []int{n - 1}
	}
	if len(choice) == 0 {
		fmt.Println("Cancelled.")
		return
	}
	fmt.Println()
	actions[choice[0]].do()
}

// startInstance launches one instance on this desktop, unless it is up already.
func startInstance(root string, info storage.InstanceInfo) {
	if inst := loadInstance(root, info.ID); inst != nil && inst.Running {
		fmt.Printf("%s is already running — skipped.\n", info.ID)
		return
	}
	setInstance(root, info)
	launchOne(root, launchOptions{})
}

// restartInstance quits one instance, if it is up, and launches it again — a
// relaunch of that instance rather than of the current one.
func restartInstance(root string, info storage.InstanceInfo) {
	if inst := loadInstance(root, info.ID); inst != nil && inst.Running {
		stopInstance(root, inst)
	} else {
		fmt.Printf("%s was not running.\n", info.ID)
	}
	setInstance(root, info)
	launchOne(root, launchOptions{})
}

// showInstanceInfo prints one instance: what is on disk — its directory, its
// last run, its sessions, the VMs made on it — and, when it is running, its
// live status as `pob status` gives it.
func showInstanceInfo(root string, info storage.InstanceInfo) {
	inst := loadInstance(root, info.ID)
	if inst == nil {
		inst = newInstance(root, info.ID)
	}
	name := info.Name
	if name == "" {
		name = "—"
	}
	state := "stopped"
	if inst.Running {
		state = "running"
	}
	current := ""
	if info.ID == storage.ResolveInstanceID(root) {
		current = " (current — a bare `pob launch` starts it)"
	}
	sessions := listSessions(inst.LogsDir)

	fmt.Printf("Instance:   %s%s\n", info.ID, current)
	fmt.Printf("Name:       %s\n", name)
	fmt.Printf("State:      %s\n", state)
	fmt.Printf("Dir:        %s\n", inst.Dir)
	fmt.Printf("Macro:      %s\n", filepath.Join(inst.Dir, "src", "main.macro.psl"))
	fmt.Printf("Last run:   %s", formatTime(info.StartTime))
	if info.StartTime > 0 && info.EndTime >= info.StartTime {
		fmt.Printf(" (%s)", formatDuration(info.StartTime, info.EndTime))
	}
	fmt.Println()
	fmt.Printf("Sessions:   %d\n", len(sessions))
	for _, vm := range msbVMs(root) {
		if vm.Instance != info.ID {
			continue
		}
		vmState := "stopped"
		if vm.Running {
			vmState = "running " + vm.Screen()
		}
		fmt.Printf("VM:         %s %s\n", vm.Name, vmState)
	}

	if inst.Running {
		fmt.Println()
		showStatus(inst)
	}
	if len(sessions) > 0 {
		fmt.Println()
		if len(sessions) > 5 {
			sessions = sessions[:5]
			fmt.Println("Latest sessions (`pob sessions` lists them all):")
		}
		printSessionTable(sessions, "  ")
	}
}

type viewerOptions struct {
	names  []string
	noOpen bool
}

func parseViewerArgs(args []string) viewerOptions {
	opts := viewerOptions{}
	for _, arg := range args {
		switch {
		case arg == "--no-open" || arg == "-no-open":
			opts.noOpen = true
		case strings.HasPrefix(arg, "-"):
			fail("unknown viewer option %q — run `pob help`", arg)
		default:
			opts.names = append(opts.names, arg)
		}
	}
	return opts
}

// cmdViewer opens the /view page of a running instance in the browser: the
// one named, or the one picked from the list of running instances. The list
// is shown even with one row in it — it says which instance is about to be
// opened. With nobody to ask, a lone running instance is the answer.
func cmdViewer(root string, opts viewerOptions) {
	instances := storage.ListInstances(root)
	var inst *Instance

	if len(opts.names) > 0 {
		info := namedInstances(instances, opts.names)
		if len(info) > 1 {
			fail("viewer opens one instance — name one")
		}
		inst = loadInstance(root, info[0].ID)
		if inst == nil || !inst.Running {
			fail("%s is not running — `pob launch %s` starts it", info[0].ID, info[0].ID)
		}
	} else {
		var running []*Instance
		var runningInfos []storage.InstanceInfo
		state := map[string]bool{}
		for _, info := range instances {
			if in := loadInstance(root, info.ID); in != nil && in.Running {
				running = append(running, in)
				runningInfos = append(runningInfos, info)
				state[info.ID] = true
			}
		}
		if len(running) == 0 {
			fail("Pob is not running — start it with `pob launch`")
		}
		if !isTerminal(os.Stdin) {
			if len(running) > 1 {
				var ids []string
				for _, in := range running {
					ids = append(ids, in.ID)
				}
				fail("viewer asks which instance, and there is nobody to ask — name one (%s)", strings.Join(ids, ", "))
			}
			inst = running[0]
		} else {
			selected := indexOfInstance(runningInfos, storage.ResolveInstanceID(root))
			rows := instanceRows(runningInfos, state, nil)
			choice, handled := chooseRows("Which instance to view? (↑/↓ to move, enter to open, q to cancel)", rows, selected, false)
			if !handled {
				fmt.Println("Instances:")
				for i, row := range rows {
					fmt.Printf("  %2d) %s\n", i+1, row)
				}
				i, ok := answerToIndex(runningInfos, prompt(fmt.Sprintf("Which instance to view? (enter for %d): ", selected+1)), selected)
				if !ok {
					fail("that is not one of the instances listed")
				}
				choice = []int{i}
			}
			if len(choice) == 0 {
				fmt.Println("Cancelled.")
				return
			}
			inst = running[choice[0]]
		}
	}

	pageURL, err := viewURL(inst)
	if err != nil {
		fail("%v", err)
	}
	fmt.Printf("🌐 %s: %s\n", inst.ID, pageURL)
	if !opts.noOpen {
		if err := openInBrowser(pageURL); err != nil {
			fmt.Fprintf(os.Stderr, "⚠️  Could not open a browser (%v) — open the address above.\n", err)
		}
	}
}

// viewURL is the instance's /view page, at the address its server reports.
func viewURL(inst *Instance) (string, error) {
	status, err := inst.get("/status", 3*time.Second)
	if err != nil {
		return "", fmt.Errorf("cannot reach instance %s: %v", inst.ID, err)
	}
	srv, _ := status["server"].(map[string]any)
	if running, _ := srv["running"].(bool); !running {
		return "", fmt.Errorf("%s has its web server off, so there is no view page to open", inst.ID)
	}
	addr, _ := srv["url"].(string)
	if addr == "" {
		if urls, _ := srv["urls"].([]any); len(urls) > 0 {
			addr, _ = urls[0].(string)
		}
	}
	if addr == "" {
		return "", fmt.Errorf("%s did not say where its web server is", inst.ID)
	}
	// The server reports the machine's network addresses; the browser is on
	// this machine, so localhost is the one that always answers.
	if u, err := url.Parse(addr); err == nil && u.Port() != "" {
		u.Host = net.JoinHostPort("127.0.0.1", u.Port())
		addr = u.String()
	}
	return strings.TrimSuffix(addr, "/") + "/view", nil
}
