// Deleting an instance (`pob del`). The one command here that destroys
// something: an instance directory is its macros and every session ever
// recorded against it, and there is no copy of that anywhere else — ~/.pob is
// the copy. So this asks first, takes down whatever is running it, and says
// what is about to go rather than only that something is.
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"pob/core/internal/storage"
)

// delOptions is what `pob del` was told: which instances, and whether the
// question has already been answered.
type delOptions struct {
	names []string
	yes   bool
	// word is del or delete, whichever was typed. What this command answers
	// with is a line to type next, and it should be the word already in use
	// rather than the other name for it.
	word string
}

// cmdDel deletes instances: each directory, its src/ macros and its whole
// logs/ tree. The instances are the ones named — "Work laptop" may arrive as
// two words — or, with none named, the ones ticked in a list of them all.
//
// The order is the point of it. What the names mean is settled first, then
// whether anything is running them — an instance deleted from under a running
// Pob leaves an app writing into a directory that is not there — and only then
// is the question asked. --yes answers it in advance, for the script that
// meant it.
func cmdDel(root string, opts delOptions) {
	instances := storage.ListInstances(root)
	vms := msbVMs(root)

	var targets []storage.InstanceInfo
	if len(opts.names) > 0 {
		joined := strings.Join(opts.names, " ")
		if _, ok := findInstance(instances, joined); !ok {
			// A sandbox name reaching here is worth answering as itself: it is
			// a name off the same listing, and what it names is not an instance
			// — the machine holds its own copy of one.
			for _, name := range opts.names {
				if _, ok := findInstance(instances, name); ok {
					continue
				}
				for _, vm := range vms {
					if vm.Name == name {
						fail("%s is a VM, not an instance — `pob vm delete %s` removes it", vm.Name, vm.Name)
					}
				}
			}
		}
		targets = namedInstances(instances, opts.names)
	} else {
		if len(instances) == 0 {
			fmt.Println("No instances to delete.")
			return
		}
		if !isTerminal(os.Stdin) {
			fail("%s asks which instances, and there is nobody to ask — `pob %s <instance…>`, from the list a bare `pob` prints",
				opts.word, opts.word)
		}
		running := map[string]bool{}
		for _, info := range instances {
			if inst := loadInstance(root, info.ID); inst != nil && inst.Running {
				running[info.ID] = true
			}
		}
		targets = pickInstances("Which instances to delete?", "delete", instances, running, vms, 0)
		if len(targets) == 0 {
			fmt.Println("Nothing deleted.")
			return
		}
	}

	// What else goes with them: every VM made on one of them, running or not —
	// a VM is a copy of its instance and has nothing left to come back to once
	// the instance is gone — and a Pob running one on this desktop, which would
	// go on writing into a directory that is not there. Both are listed in the
	// question and taken down before the directories go.
	ids := map[string]bool{}
	for _, info := range targets {
		ids[info.ID] = true
	}
	var withVMs []msbVM
	for _, vm := range vms {
		if ids[vm.Instance] {
			withVMs = append(withVMs, vm)
		}
	}
	var runningHere []*Instance
	for _, info := range targets {
		if inst := loadInstance(root, info.ID); inst != nil && inst.Running {
			runningHere = append(runningHere, inst)
		}
	}

	if !opts.yes && !confirmDelete(root, targets, withVMs, runningHere, opts.word) {
		fmt.Println("Nothing deleted.")
		return
	}

	failed := 0
	skip := map[string]bool{}
	for _, vm := range withVMs {
		fmt.Printf("Removing the VM %s (instance %s)…\n", vm.Name, vm.Instance)
		if err := msbRemove(vm.Name); err != nil {
			fmt.Fprintf(os.Stderr, "pob: could not remove %s: %v — %s is kept\n", vm.Name, err, vm.Instance)
			skip[vm.Instance] = true
			failed++
			continue
		}
		forgetVM(root, vm.Name)
	}
	for _, inst := range runningHere {
		fmt.Printf("Stopping instance %s…\n", inst.ID)
		if err := stopRunning(root, inst); err != nil {
			fmt.Fprintf(os.Stderr, "pob: %v — %s is kept\n", err, inst.ID)
			skip[inst.ID] = true
			failed++
		}
	}

	current := storage.ResolveInstanceID(root)
	deletedCurrent := false
	for _, info := range targets {
		if skip[info.ID] {
			continue
		}
		if err := storage.DeleteInstance(root, info.ID); err != nil {
			fmt.Fprintf(os.Stderr, "pob: could not delete %s: %v\n", info.ID, err)
			failed++
			continue
		}
		fmt.Printf("Deleted instance %s.\n", info.ID)
		forgetAutostart(root, info.ID)
		if info.ID == current {
			deletedCurrent = true
		}
	}

	// The pointer, if it was pointing at one of them. Left as it was, INSTANCE
	// would name a directory that is not there — which is not an error
	// anywhere, just every later command quietly working on nothing.
	if deletedCurrent {
		repointInstance(root)
	}
	if failed > 0 {
		os.Exit(1)
	}
}

// repointInstance moves INSTANCE to the most recently run instance left, or
// clears it when there is none: ListInstances is newest first, and the
// instance someone was last working in is the one they meant next.
func repointInstance(root string) {
	remaining := storage.ListInstances(root)
	if len(remaining) == 0 {
		if err := storage.ClearInstanceID(root); err != nil {
			fail("could not clear INSTANCE: %v", err)
		}
		fmt.Println("That was the last instance — `pob launch` starts a fresh one.")
		return
	}
	next := remaining[0]
	if err := storage.SetInstanceID(root, next.ID); err != nil {
		fail("could not point INSTANCE at %s: %v", next.ID, err)
	}
	fmt.Printf("%s is now the current instance.\n", next.Label())
}

// confirmDelete shows what is about to go and waits for a yes. No on anything
// else, including nothing at all: a piped or scripted `pob del` reads as no
// answer, and no answer is not consent to delete a week of logs.
func confirmDelete(root string, targets []storage.InstanceInfo, vms []msbVM, running []*Instance, word string) bool {
	if !isTerminal(os.Stdin) {
		ids := make([]string, len(targets))
		for i, info := range targets {
			ids[i] = info.ID
		}
		fail("%s asks before deleting, and there is nobody to ask — `pob %s %s --yes` says it outright",
			word, word, strings.Join(ids, " "))
	}

	for _, info := range targets {
		name := ""
		if info.Name != "" {
			name = " (" + info.Name + ")"
		}
		dir := filepath.Join(root, info.ID)
		fmt.Printf("Instance %s%s\n", info.ID, name)
		sessions := listSessions(filepath.Join(dir, "logs"))
		fmt.Printf("  %s, %s in %s\n", countOf(len(sessions), "session"), dirSize(dir), dir)
	}
	for _, inst := range running {
		fmt.Printf("  %s is running here — it is stopped first.\n", inst.ID)
	}
	if len(vms) > 0 {
		fmt.Println("VMs on them, removed with their disks:")
		for _, vm := range vms {
			fmt.Printf("  %-14s %-10s %s\n", vm.Name, vm.InstanceLabel(), vmState(vm))
		}
	}
	if len(targets) == 1 {
		fmt.Println("  Its macros and every session in it go with it, and there is no undoing it.")
		return yesish(prompt("Delete it? [y/N]: "))
	}
	fmt.Println("Their macros and every session in them go with them, and there is no undoing it.")
	return yesish(prompt(fmt.Sprintf("Delete %s? [y/N]: ", countOf(len(targets), "instance"))))
}

func yesish(answer string) bool {
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true
	}
	return false
}

func countOf(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", n, thing)
}

// dirSize is what the directory comes to, for the line before the question. A
// tree it cannot walk is reported as what was reached rather than as an error:
// this is a number to inform a yes or no, not one anything depends on.
func dirSize(dir string) string {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		if info, err := entry.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	switch {
	case total >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(total)/(1<<30))
	case total >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(total)/(1<<20))
	case total >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(total)/(1<<10))
	default:
		return fmt.Sprintf("%d bytes", total)
	}
}
