// `pob autostart`: which instances come up on their own when the user logs in.
//
// The ids are kept in ~/.pob/autostart, one to a line. The system is given a
// single entry of its own — a LaunchAgent on macOS, an XDG autostart .desktop
// on Linux, a Run value in the registry on Windows — and that entry runs
// `pob autostart --boot`, which reads the file and launches what it lists.
// One entry rather than one per instance, because instances have to come up
// one after the other: each reads INSTANCE to know which it is and picks its
// ports by trying them, so several logins items racing each other could pick
// the same ones (see cmdLaunch). The entry is there while the file lists
// anything and gone when it lists nothing.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pob/core/internal/storage"
)

// autostartBootFlag is what the system's entry runs pob with. Not in the help:
// it is the entry's to say, not a person's.
const autostartBootFlag = "--boot"

func autostartFile(root string) string { return filepath.Join(root, "autostart") }

// readAutostart is the ids the file lists, in its order, without blanks or
// repeats. A missing file is an empty list.
func readAutostart(root string) []string {
	data, err := os.ReadFile(autostartFile(root))
	if err != nil {
		return nil
	}
	var ids []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		id := strings.TrimSpace(line)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

// writeAutostart saves the list and puts the system's entry in step with it:
// installed (and pointed at this pob) while there is anything to start,
// removed when there is not.
func writeAutostart(root string, ids []string) error {
	path := autostartFile(root)
	if len(ids) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return removeAutostartEntry()
	}
	if err := os.WriteFile(path, []byte(strings.Join(ids, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	exe, err := autostartExecutable()
	if err != nil {
		return err
	}
	return installAutostartEntry(exe, root)
}

// autostartExecutable is the pob the entry runs: this one, symlinks resolved,
// so the entry names the binary in the install rather than a link to it
// somewhere on PATH that the login session may not have.
func autostartExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

// forgetAutostart drops deleted instances from the list, so `pob del` does not
// leave the system starting something that is not there.
func forgetAutostart(root string, ids ...string) {
	gone := map[string]bool{}
	for _, id := range ids {
		gone[id] = true
	}
	current := readAutostart(root)
	var kept []string
	for _, id := range current {
		if !gone[id] {
			kept = append(kept, id)
		}
	}
	if len(kept) == len(current) {
		return
	}
	if err := writeAutostart(root, kept); err != nil {
		fmt.Fprintf(os.Stderr, "pob: could not update autostart: %v\n", err)
	}
}

// cmdAutostart is `pob autostart [instance] [on|off]`.
//
//	pob autostart               tick the instances to start with the system
//	pob autostart pb-a703       say whether that one does
//	pob autostart pb-a703 on    make it start with the system
//	pob autostart pb-a703 off   stop it doing so
func cmdAutostart(root string, args []string) {
	if len(args) == 1 && args[0] == autostartBootFlag {
		autostartBoot(root)
		return
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			fail("unknown autostart option %q — run `pob help`", arg)
		}
	}

	instances := storage.ListInstances(root)
	if len(args) == 0 {
		autostartPick(root, instances)
		return
	}

	// The last word is the switch when it is one; everything before it is the
	// instance, joined back up, since "Work laptop" arrives as two words.
	state := ""
	if last := strings.ToLower(args[len(args)-1]); last == "on" || last == "off" {
		state = last
		args = args[:len(args)-1]
	}
	if len(args) == 0 {
		fail("autostart %s needs the instance — `pob autostart <instance> %s`, or `pob autostart` to pick from the list", state, state)
	}
	name := strings.TrimSpace(strings.Join(args, " "))
	info, ok := findInstance(instances, name)
	if !ok {
		fail("no instance called %q — run `pob autostart` to pick from the list", name)
	}

	ids := readAutostart(root)
	enabled := false
	for _, id := range ids {
		enabled = enabled || id == info.ID
	}

	switch state {
	case "":
		word := "does not start"
		if enabled {
			word = "starts"
		}
		fmt.Printf("%s %s with the system.\n", info.Label(), word)
		return
	case "on":
		if !enabled {
			ids = append(ids, info.ID)
		}
	case "off":
		var kept []string
		for _, id := range ids {
			if id != info.ID {
				kept = append(kept, id)
			}
		}
		ids = kept
	}
	// Written even when nothing changed, so `on` also repairs an entry that
	// was removed by hand or points at a pob that has since moved.
	if err := writeAutostart(root, ids); err != nil {
		fail("could not update autostart: %v", err)
	}
	if state == "on" {
		fmt.Printf("%s will start with the system.\n", info.Label())
	} else {
		fmt.Printf("%s will no longer start with the system.\n", info.Label())
	}
}

// autostartPick lists every instance with the ones already starting with the
// system ticked; space ticks and unticks, enter saves the ticks as they stand.
func autostartPick(root string, instances []storage.InstanceInfo) {
	if len(instances) == 0 {
		fmt.Println("No instances yet — make one with `pob new`.")
		return
	}
	enabled := map[string]bool{}
	for _, id := range readAutostart(root) {
		enabled[id] = true
	}
	ticked := make([]bool, len(instances))
	rows := make([]string, len(instances))
	for i, info := range instances {
		ticked[i] = enabled[info.ID]
		rows[i] = fmt.Sprintf("%-24s %-9s", info.Label(), info.ID)
	}

	if !isTerminal(os.Stdin) {
		autostartPrint(instances, ticked)
		fmt.Println("Change one with `pob autostart <instance> on|off`.")
		return
	}

	var chosen []int
	question := "Which instances start with the system? (↑/↓ to move, space to tick, enter to save, q to cancel)"
	picked, handled := chooseTicks(question, rows, 0, ticked, false)
	if handled {
		// nil is q; an empty pick is enter with nothing ticked, which is
		// "none of them".
		if picked == nil {
			fmt.Println("Cancelled.")
			return
		}
		chosen = picked
	} else {
		// The numbered prompt, for terminals the chooser cannot drive.
		autostartPrint(instances, ticked)
		answer := prompt("Numbers to start with the system, e.g. 1,3 (- for none, blank to keep): ")
		if answer == "" {
			fmt.Println("Unchanged.")
			return
		}
		if answer != "-" {
			for _, field := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
				i, ok := answerToIndex(instances, field, -1)
				if !ok || i < 0 {
					fail("%q is not one of the instances listed", field)
				}
				chosen = append(chosen, i)
			}
		}
	}

	var ids []string
	for _, i := range chosen {
		ids = append(ids, instances[i].ID)
	}
	if err := writeAutostart(root, ids); err != nil {
		fail("could not update autostart: %v", err)
	}
	if len(ids) == 0 {
		fmt.Println("No instance starts with the system.")
		return
	}
	fmt.Printf("Starting with the system: %s\n", strings.Join(ids, ", "))
}

func autostartPrint(instances []storage.InstanceInfo, ticked []bool) {
	fmt.Println("Instances (x starts with the system):")
	for i, info := range instances {
		box := "[ ]"
		if ticked[i] {
			box = "[x]"
		}
		fmt.Printf("  %d) %s %-24s %s\n", i+1, box, info.Label(), info.ID)
	}
}

// autostartBoot is what the system's entry runs at login: launch, one after
// the other, every listed instance that still exists. Ones deleted behind the
// list's back are dropped from it on the way.
func autostartBoot(root string) {
	instances := storage.ListInstances(root)
	listed := readAutostart(root)
	var names []string
	for _, id := range listed {
		if _, ok := findInstance(instances, id); ok {
			names = append(names, id)
		}
	}
	if len(names) != len(listed) {
		if err := writeAutostart(root, names); err != nil {
			fmt.Fprintf(os.Stderr, "pob: could not update autostart: %v\n", err)
		}
	}
	if len(names) == 0 {
		fmt.Println("Nothing to start.")
		return
	}
	opts := launchOptions{names: names}
	if len(names) == 1 {
		opts.instance = names[0]
	} else {
		// launchTargets tries the joined string as one name first; ids are
		// never that, so it falls through to one instance per id.
		opts.instance = strings.Join(names, " ")
	}
	cmdLaunch(root, opts)
}
