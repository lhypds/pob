// Starting, stopping and restarting the macro run on instances (`pob start`,
// `pob stop`, `pob restart`), one or several at a time — the way `pob vm
// start|stop|restart` takes VMs: named on the command line, every one with
// --all, or ticked in a list. Only an instance running on this desktop has a
// run to start or stop here; a VM's is `pob vm …`.
package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"pob/core/internal/storage"
)

// runOptions is what `pob start|stop|restart` was told.
type runOptions struct {
	names    []string
	all      bool
	macroPSL string
}

// parseRunArgs reads what follows start, stop or restart: instance names (an id
// or a name; "Work laptop" may arrive as two words), --all, and — not on stop,
// which runs nothing — --macropsl.
func parseRunArgs(command string, args []string) runOptions {
	opts := runOptions{}
	if command != "stop" {
		args, opts.macroPSL = takeMacroPSL(args)
	}
	for _, arg := range args {
		switch {
		case arg == "--all" || arg == "-all" || arg == "-a":
			opts.all = true
		case strings.HasPrefix(arg, "-"):
			fail("unknown %s option %q — run `pob help`", command, arg)
		default:
			opts.names = append(opts.names, arg)
		}
	}
	if opts.all && len(opts.names) > 0 {
		fail("--all is every running instance, so it goes without names — `pob %s --all`, or `pob %s %s`",
			command, command, strings.Join(opts.names, " "))
	}
	return opts
}

// namedInstances resolves the names typed after a command: joined first, so an
// instance called "Work laptop" still arrives from two arguments, and only when
// that is not an instance each argument as an instance of its own.
func namedInstances(instances []storage.InstanceInfo, names []string) []storage.InstanceInfo {
	joined := strings.TrimSpace(strings.Join(names, " "))
	if info, ok := findInstance(instances, joined); ok {
		return []storage.InstanceInfo{info}
	}
	var picked []storage.InstanceInfo
	seen := map[string]bool{}
	for _, name := range names {
		info, ok := findInstance(instances, name)
		if !ok {
			failNoSuchInstance(name, instances)
		}
		if !seen[info.ID] {
			seen[info.ID] = true
			picked = append(picked, info)
		}
	}
	return picked
}

func failNoSuchInstance(name string, instances []storage.InstanceInfo) {
	var known []string
	for _, info := range instances {
		known = append(known, info.ID)
	}
	if len(known) == 0 {
		fail("no instance called %q, and there are none — `pob new` makes one", name)
	}
	fail("no instance called %q. There is: %s", name, strings.Join(known, ", "))
}

// instanceRows formats instances for the chooser, with whether each is running.
// An instance with VMs made on it has them noted after its label —
// "pb-d693 (vm: msb-f3e7)" — and the label column widens to fit the longest.
func instanceRows(instances []storage.InstanceInfo, running map[string]bool, vms []msbVM) []string {
	labels := make([]string, len(instances))
	width := 24
	for i, info := range instances {
		var names []string
		for _, vm := range vms {
			if vm.Instance == info.ID {
				names = append(names, vm.Name)
			}
		}
		labels[i] = info.Label()
		if len(names) > 0 {
			labels[i] += " (vm: " + strings.Join(names, ", ") + ")"
		}
		if n := len([]rune(labels[i])); n > width {
			width = n
		}
	}
	rows := make([]string, len(instances))
	for i, info := range instances {
		state := "stopped"
		if running[info.ID] {
			state = "running"
		}
		rows[i] = fmt.Sprintf("%-*s %-9s %-8s %s", width, labels[i], info.ID, state, lastRun(info))
	}
	return rows
}

// pickInstances is the multi-select over instances: space ticks, a ticks every
// one, enter takes the ticked rows (or the one under the cursor). The list is
// shown even with one row in it — it says which instance is about to be acted
// on. nil when cancelled or nothing was picked.
func pickInstances(question, verb string, instances []storage.InstanceInfo, running map[string]bool, vms []msbVM, selected int) []storage.InstanceInfo {
	rows := instanceRows(instances, running, vms)
	choice, handled := chooseRows(
		fmt.Sprintf("%s (↑/↓ to move, space to select, a for all, enter to %s, q to cancel)", question, verb),
		rows, selected, true)
	if !handled {
		fmt.Println("Instances:")
		for i, row := range rows {
			fmt.Printf("  %2d) %s\n", i+1, row)
		}
		answer := prompt(fmt.Sprintf("%s (e.g. 1,3; enter for %d): ", question, selected+1))
		fields := strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' })
		if len(fields) == 0 {
			choice = []int{selected}
		}
		for _, field := range fields {
			i, ok := answerToIndex(instances, field, selected)
			if !ok {
				fail("%q is not one of the instances listed", field)
			}
			choice = append(choice, i)
		}
	}
	var picked []storage.InstanceInfo
	seen := map[int]bool{}
	for _, i := range choice {
		if !seen[i] {
			seen[i] = true
			picked = append(picked, instances[i])
		}
	}
	return picked
}

// runTargets is the running instances a start, stop or restart acts on: the
// ones named, every running one with --all, or the ones ticked in a list of the
// running ones. With nobody to ask, it is the current instance — what these
// commands always meant in a script.
func runTargets(root, command string, opts runOptions) []*Instance {
	instances := storage.ListInstances(root)

	if len(opts.names) > 0 {
		var targets []*Instance
		for _, info := range namedInstances(instances, opts.names) {
			inst := loadInstance(root, info.ID)
			if inst == nil {
				inst = newInstance(root, info.ID)
			}
			targets = append(targets, inst)
		}
		return targets
	}

	var running []*Instance
	var runningInfos []storage.InstanceInfo
	state := map[string]bool{}
	for _, info := range instances {
		if inst := loadInstance(root, info.ID); inst != nil && inst.Running {
			running = append(running, inst)
			runningInfos = append(runningInfos, info)
			state[info.ID] = true
		}
	}
	if len(running) == 0 {
		switch command {
		case "stop":
			fail("Pob is not running — there is no run to stop")
		default:
			fail("Pob is not running — `pob launch` starts the app, `pob launch --start` starts it and runs the macro")
		}
	}
	if opts.all {
		return running
	}

	current := storage.ResolveInstanceID(root)
	if !isTerminal(os.Stdin) {
		for _, inst := range running {
			if inst.ID == current {
				return []*Instance{inst}
			}
		}
		if len(running) == 1 {
			return running
		}
		var ids []string
		for _, inst := range running {
			ids = append(ids, inst.ID)
		}
		fail("%s asks which instance, and there is nobody to ask — name one (%s), or `pob %s --all`",
			command, strings.Join(ids, ", "), command)
	}

	picked := pickInstances(fmt.Sprintf("Which instances to %s?", command), command,
		runningInfos, state, nil, indexOfInstance(runningInfos, current))
	if len(picked) == 0 {
		fmt.Println("Cancelled.")
		os.Exit(0)
	}
	var targets []*Instance
	for _, info := range picked {
		for _, inst := range running {
			if inst.ID == info.ID {
				targets = append(targets, inst)
			}
		}
	}
	return targets
}

// cmdStart is `pob start`: the run `pob stop` stops, and what the toolbar's
// Execute button starts, on each instance picked. What it says with nothing
// running is launch's line, since "start" is also the word for starting the
// app — and `pob launch --start` is that.
func cmdStart(root string, opts runOptions) {
	forEachRunning(root, "start", opts, func(inst *Instance) error {
		return runMacro(inst, macroFor(inst, opts.macroPSL))
	})
}

func cmdStop(root string, opts runOptions) {
	forEachRunning(root, "stop", opts, func(inst *Instance) error {
		if _, err := inst.post("/run/stop", nil, 5*time.Second); err != nil {
			return fmt.Errorf("stop failed on %s: %v", inst.ID, err)
		}
		fmt.Printf("Stop signal sent to instance %s.\n", inst.ID)
		return nil
	})
}

// cmdRestart is `pob restart`: the run stopped and started again, with the
// wait in the middle — `pob stop` returns as soon as the cancel is sent, and a
// `pob start` typed straight after it is refused by the session that has not
// finished going. The file the stopped run was of is not remembered, so this
// starts the run `pob start` would.
func cmdRestart(root string, opts runOptions) {
	forEachRunning(root, "restart", opts, func(inst *Instance) error {
		macro := macroFor(inst, opts.macroPSL)
		if err := settle(inst); err != nil {
			return err
		}
		return runMacro(inst, macro)
	})
}

// macroFor resolves --macropsl against one instance: a bare name is looked for
// in that instance's src/.
func macroFor(inst *Instance, file string) string {
	if file == "" {
		return ""
	}
	return resolveMacroPSL(inst, file)
}

// forEachRunning does one thing to each target in turn. A named instance that
// is not running is said and skipped; one that fails is said and the rest still
// go, and the exit status is 1 when any of them did not.
func forEachRunning(root, command string, opts runOptions, do func(*Instance) error) {
	targets := runTargets(root, command, opts)
	failed := 0
	for i, inst := range targets {
		if len(targets) > 1 {
			if i > 0 {
				fmt.Println()
			}
			fmt.Printf("── %s ──\n", instanceLabel(inst))
		}
		if !inst.Running {
			if command == "stop" {
				fmt.Printf("%s is not running — there is no run to stop.\n", inst.ID)
				continue
			}
			fmt.Fprintf(os.Stderr, "pob: %s is not running — `pob launch --start %s` starts it and runs the macro\n", inst.ID, inst.ID)
			failed++
			continue
		}
		if err := do(inst); err != nil {
			fmt.Fprintf(os.Stderr, "pob: %v\n", err)
			failed++
		}
	}
	if failed > 0 {
		if len(targets) > 1 {
			fmt.Fprintf(os.Stderr, "pob: %s of %d did not %s — see above.\n", countOf(failed, "instance"), len(targets), command)
		}
		os.Exit(1)
	}
}

func instanceLabel(inst *Instance) string {
	if inst.Name != "" {
		return fmt.Sprintf("%s (%s)", inst.Name, inst.ID)
	}
	return inst.ID
}
