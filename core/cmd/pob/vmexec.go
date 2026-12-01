// `pob vm exec "<command>"`: run a shell command inside one of the running
// microVMs, picked from the list (or named with --vm), with this terminal's
// input and output attached and the command's exit status passed back.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

type vmExecOptions struct {
	vm      string
	command string
}

func parseVMExecArgs(args []string) vmExecOptions {
	opts := vmExecOptions{}
	var words []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			// Everything after -- is the command, dashes and all.
			words = append(words, args[i+1:]...)
			i = len(args)
		case arg == "--vm" || arg == "-vm":
			if i+1 >= len(args) {
				fail("--vm names the VM to run in — `pob vm exec --vm msb-4f2a \"ls /\"`")
			}
			opts.vm = args[i+1]
			i++
		case strings.HasPrefix(arg, "--vm="):
			opts.vm = strings.TrimPrefix(arg, "--vm=")
		case len(words) == 0 && strings.HasPrefix(arg, "-"):
			fail("unknown vm exec option %q — put the command in quotes, or after --", arg)
		default:
			words = append(words, arg)
		}
	}
	// One quoted argument is the usual shape; several unquoted words are taken
	// as one command line, the way `ssh host ls -la` takes them.
	opts.command = strings.TrimSpace(strings.Join(words, " "))
	if opts.command == "" {
		fail("vm exec runs a command — `pob vm exec \"uname -a\"`")
	}
	return opts
}

// cmdVMExec runs the command in the VM named, or the running one picked from
// the list. Its exit status is pob's.
func cmdVMExec(root string, opts vmExecOptions) {
	vms := vmsOrExplain(root)
	if len(vms) == 0 {
		os.Exit(1)
	}

	var target msbVM
	if opts.vm != "" {
		vm, ok := findVM(vms, opts.vm)
		if !ok {
			fail("no VM called %q — `pob vm list` shows them", opts.vm)
		}
		target = vm
	} else {
		var running []msbVM
		for _, vm := range vms {
			if vm.Running {
				running = append(running, vm)
			}
		}
		if len(running) == 0 {
			fail("no VM is running, so there is nowhere to run it — `pob vm start` or `pob vm launch` brings one up")
		}
		target = pickExecVM(running, opts.command)
	}
	if !target.Running {
		fail("%s is stopped — `pob vm start %s` brings it back", target.Name, target.Name)
	}

	// A terminal on both ends gets a pseudo-terminal in the guest, so colours,
	// line editing and full-screen programs work; anything piped stays plain
	// bytes.
	args := []string{"exec"}
	if isTerminal(os.Stdin) && isTerminal(os.Stdout) {
		args = append(args, "-t")
	} else {
		args = append(args, "--no-tty")
	}
	args = append(args, target.Name, "--", "bash", "-lc", opts.command)

	if isTerminal(os.Stderr) {
		fmt.Fprintf(os.Stderr, "🐚 %s: %s\n", target.Name, opts.command)
	}
	cmd := exec.Command("msb", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.ExitCode())
		}
		fail("could not run msb exec on %s: %v", target.Name, err)
	}
}

// pickExecVM asks which running VM to run the command in. The list is shown
// even with one VM in it — a command is about to run somewhere, and enter says
// where. With nobody to ask, a lone running VM is the answer; more than one is
// a question that needs --vm.
func pickExecVM(running []msbVM, command string) msbVM {
	if !isTerminal(os.Stdin) {
		if len(running) == 1 {
			return running[0]
		}
		names := make([]string, len(running))
		for i, vm := range running {
			names[i] = vm.Name
		}
		fail("%d VMs are running and there is nobody to ask which — name one with --vm (%s)",
			len(running), strings.Join(names, ", "))
	}
	rows := vmRows(running)
	title := fmt.Sprintf("Which VM to run `%s` in? (↑/↓ to move, enter to run, q to cancel)", command)
	choice, handled := chooseRows(title, rows, 0, false)
	if !handled {
		fmt.Println("Running VMs:")
		for i, row := range rows {
			fmt.Printf("  %2d) %s\n", i+1, row)
		}
		// No default: an enter is not an answer to where a command runs.
		answer := strings.TrimSpace(prompt("Which VM? (enter to cancel): "))
		if answer == "" || answer == "q" {
			fmt.Println("Cancelled.")
			os.Exit(0)
		}
		i, ok := vmAnswerToIndex(running, answer)
		if !ok {
			fail("%q is not one of the VMs listed", answer)
		}
		return running[i]
	}
	if choice == nil {
		fmt.Println("Cancelled.")
		os.Exit(0)
	}
	return running[choice[0]]
}
