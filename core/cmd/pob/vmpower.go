// Turning the microVMs off and on again (`pob vm start|stop|restart`).
//
// A stop is microsandbox's own: `msb stop` brings the guest down and leaves the
// machine — its name, its disk, its port mappings — there to come back to.
//
// A start is not `msb start`. That boots the VM but does not run its workload
// again, so the guest would come up with no screen and no Pob on it. A start is
// the launcher run again under the machine's own name instead: launch.sh with
// POB_MSB_NAME set replaces the sandbox under that name, and everything the
// machine was started with the first time — its instance, its ports, its
// screen, its memory and disk — is read back from microsandbox and from the
// record the launch left, and handed to it again. To whoever was watching it,
// the machine is the same one: same name, same addresses.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// vmPowerOptions is what `pob vm start|stop|restart` was told.
type vmPowerOptions struct {
	names []string
	all   bool
	// What a start does once Pob is up — the same as `vm launch` takes.
	start  bool
	viewer bool
}

func parseVMPowerArgs(sub string, args []string) vmPowerOptions {
	opts := vmPowerOptions{}
	for _, arg := range args {
		switch {
		case arg == "--all" || arg == "-all" || arg == "-a":
			opts.all = true
		case (arg == "--start" || arg == "-start") && sub != "stop":
			opts.start = true
		case (arg == "--vncviewer" || arg == "-vncviewer") && sub != "stop":
			opts.viewer = true
		case strings.HasPrefix(arg, "-"):
			fail("unknown vm %s option %q — run `pob help`", sub, arg)
		default:
			opts.names = append(opts.names, arg)
		}
	}
	if opts.all && len(opts.names) > 0 {
		fail("--all is every VM, so it goes without names — `pob vm %s --all`, or `pob vm %s %s`",
			sub, sub, strings.Join(opts.names, " "))
	}
	return opts
}

// vmPowerTargets is the VMs a start, stop or restart is about: the ones named,
// every one that fits with --all, or the ones ticked in a list of those that fit.
// fits is what the command can act on — a stop the running ones, a start the
// stopped ones, a restart any.
func vmPowerTargets(vms []msbVM, sub string, opts vmPowerOptions, fits func(msbVM) bool, none string) []msbVM {
	var candidates []msbVM
	for _, vm := range vms {
		if fits(vm) {
			candidates = append(candidates, vm)
		}
	}

	if len(opts.names) > 0 {
		var targets []msbVM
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
		return targets
	}

	if len(candidates) == 0 {
		fmt.Println(none)
		return nil
	}
	if opts.all {
		return candidates
	}
	if !isTerminal(os.Stdin) {
		fail("vm %s asks which VMs, and there is nobody to ask — name them, or `pob vm %s --all`", sub, sub)
	}

	rows := vmRows(candidates)
	question := fmt.Sprintf("Which VMs to %s? (↑/↓ to move, space to select, a for all, enter to %s, q to cancel)", sub, sub)
	choice, handled := chooseRows(question, rows, 0, true)
	if !handled {
		fmt.Println("VMs:")
		for i, row := range rows {
			fmt.Printf("  %2d) %s\n", i+1, row)
		}
		answer := prompt(fmt.Sprintf("Which VMs to %s? (e.g. 1,3; enter to cancel): ", sub))
		for _, field := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
			i, ok := vmAnswerToIndex(candidates, field)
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
			picked = append(picked, candidates[i])
		}
	}
	if len(picked) == 0 {
		fmt.Println("Cancelled.")
	}
	return picked
}

// cmdVMStop stops the VMs named, every running one with --all, or the ones
// picked. A VM that is already stopped is said and skipped, not an error: the
// state asked for is the state it is in.
func cmdVMStop(root string, opts vmPowerOptions) {
	vms := vmsOrExplain(root)
	if len(vms) == 0 {
		return
	}
	targets := vmPowerTargets(vms, "stop", opts, func(vm msbVM) bool { return vm.Running }, "No running VMs to stop.")
	failed := 0
	for _, vm := range targets {
		if !vm.Running {
			fmt.Printf("%s is already stopped.\n", vm.Name)
			continue
		}
		if err := powerOffVM(vm); err != nil {
			fmt.Fprintf(os.Stderr, "pob: could not stop %s: %v\n", vm.Name, err)
			failed++
		}
	}
	if failed > 0 {
		os.Exit(1)
	}
}

// cmdVMStart brings stopped VMs back. A running one is left alone and pointed
// at restart — starting it again would be a restart nobody asked for by name.
func cmdVMStart(root string, opts vmPowerOptions) {
	vms := vmsOrExplain(root)
	if len(vms) == 0 {
		return
	}
	targets := vmPowerTargets(vms, "start", opts, func(vm msbVM) bool { return !vm.Running }, "No stopped VMs to start.")
	if len(targets) == 0 {
		return
	}
	script := vmScriptOrFail()
	var todo []msbVM
	for _, vm := range targets {
		if vm.Running {
			fmt.Printf("%s is already running — `pob vm restart %s` to start it again.\n", vm.Name, vm.Name)
			continue
		}
		todo = append(todo, vm)
	}
	startVMs(root, script, todo, opts)
}

// cmdVMRestart is a stop and then a start, for each VM in turn: the stop if it
// is up, and the start whatever it was.
func cmdVMRestart(root string, opts vmPowerOptions) {
	vms := vmsOrExplain(root)
	if len(vms) == 0 {
		return
	}
	targets := vmPowerTargets(vms, "restart", opts, func(msbVM) bool { return true }, "No VMs to restart.")
	if len(targets) == 0 {
		return
	}
	startVMs(root, vmScriptOrFail(), targets, opts)
}

func vmScriptOrFail() string {
	script, err := msbScript()
	if err != nil {
		fail("%v", err)
	}
	return script
}

// startVMs starts each VM in turn — never in parallel, for the same reason a
// launch of several is not: the launcher looks for free ports, and a second
// start has to see the first one's before it picks its own. One that fails is
// said and the rest still go.
func startVMs(root, script string, vms []msbVM, opts vmPowerOptions) {
	failed := 0
	for i, vm := range vms {
		if len(vms) > 1 {
			fmt.Printf("\n── %s (%d of %d) ──\n", vm.Name, i+1, len(vms))
		}
		if err := startVM(root, script, vm, opts); err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				fmt.Fprintf(os.Stderr, "pob: could not start %s: %v\n", vm.Name, err)
			}
			failed++
		}
	}
	if failed > 0 {
		if len(vms) > 1 {
			fmt.Fprintf(os.Stderr, "pob: %s did not start — see above.\n", countOf(failed, "VM"))
		}
		os.Exit(1)
	}
}

// powerOffVM stops one VM and waits for the host ports it published to be let go
// of, so a start right after it gets the same ones back rather than the next
// free ones along.
func powerOffVM(vm msbVM) error {
	fmt.Printf("⏹  Stopping %s…\n", vm.Name)
	cfg := readVMConfig(vm.Name)
	if err := msbStop(vm.Name); err != nil {
		return err
	}
	waitPortsFree(cfg.hostPorts, 10*time.Second)
	fmt.Printf("✅ %s stopped.\n", vm.Name)
	return nil
}

// startVM is the launcher run again for one machine: under its name, on its
// instance, with the ports, screen and resources it had. A running VM is
// stopped first, which is what makes this a restart.
func startVM(root, script string, vm msbVM, opts vmPowerOptions) error {
	cfg := readVMConfig(vm.Name)
	if vm.Running {
		if err := powerOffVM(vm); err != nil {
			return fmt.Errorf("could not stop it first: %w", err)
		}
	}

	instance := vm.Instance
	if instance == "" {
		fmt.Printf("ℹ️  Nothing recorded which instance %s was on — it comes up on the one INSTANCE names now.\n", vm.Name)
	}
	records := msbRecordPorts(root, vm.Name)

	// What the machine had, unless this command's own environment says
	// otherwise — a POB_MSB_MEMORY typed in front of `pob vm start` is a start
	// that was asked to be different.
	env := map[string]string{
		"POB_MSB_NAME":     vm.Name,
		"POB_MSB_INSTANCE": instance,
		"POB_MSB_GEOMETRY": cfg.env["POB_MSB_GEOMETRY"],
		"POB_MSB_FULLSCREEN": func() string {
			if v := cfg.env["POB_MSB_FULLSCREEN"]; v != "" {
				return v
			}
			return msbFullscreenEnv()
		}(),
		"POB_MSB_VNC_PASSWORD": cfg.env["POB_MSB_VNC_PASSWORD"],
		"POB_MSB_VNC_PORT":     portEnv(vm.VNCPort),
		"POB_MSB_WEB_PORT":     portEnv(records.web),
		"POB_MSB_MCP_PORT":     portEnv(records.mcp),
		"POB_MSB_CPUS":         portEnv(cfg.cpus),
		"POB_MSB_MEMORY":       sizeEnv(cfg.memoryMiB),
		"POB_MSB_DISK":         sizeEnv(cfg.diskMiB),
	}
	cmd := exec.Command("bash", script)
	cmd.Env = os.Environ()
	for key, value := range env {
		if value == "" {
			continue
		}
		if _, set := os.LookupEnv(key); set && key != "POB_MSB_NAME" && key != "POB_MSB_INSTANCE" {
			continue
		}
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	cmd.Env = append(cmd.Env,
		"POB_MSB_START="+boolEnv(opts.start),
		"POB_MSB_MACROPSL=",
		"POB_MSB_VIEWER="+viewerEnv(opts.viewer),
		"POB_MSB_VERSION="+version,
	)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// vmConfig is what microsandbox says a machine was started with.
type vmConfig struct {
	env       map[string]string
	hostPorts []int
	cpus      int
	memoryMiB int
	diskMiB   int
}

// readVMConfig reads it from `msb inspect`, best-effort like the rest: what is
// not there is a zero, and a zero is the launcher's own default.
func readVMConfig(name string) vmConfig {
	cfg := vmConfig{env: map[string]string{}}
	out, err := msbJSON("inspect", name, "--format", "json")
	if err != nil {
		return cfg
	}
	var detail struct {
		ActiveConfig struct {
			Env []struct {
				Key   string `json:"key"`
				Value string `json:"value"`
			} `json:"env"`
			Image struct {
				Oci struct {
					RootDisk struct {
						SizeMiB int `json:"size_mib"`
					} `json:"root_disk"`
				} `json:"Oci"`
			} `json:"image"`
			Network struct {
				Ports []struct {
					HostPort int `json:"host_port"`
				} `json:"ports"`
			} `json:"network"`
			Resources struct {
				CPUs      int `json:"cpus"`
				MemoryMiB int `json:"memory_mib"`
			} `json:"resources"`
		} `json:"active_config"`
	}
	if json.Unmarshal(out, &detail) != nil {
		return cfg
	}
	for _, e := range detail.ActiveConfig.Env {
		cfg.env[e.Key] = e.Value
	}
	for _, p := range detail.ActiveConfig.Network.Ports {
		if p.HostPort > 0 {
			cfg.hostPorts = append(cfg.hostPorts, p.HostPort)
		}
	}
	cfg.cpus = detail.ActiveConfig.Resources.CPUs
	cfg.memoryMiB = detail.ActiveConfig.Resources.MemoryMiB
	cfg.diskMiB = detail.ActiveConfig.Image.Oci.RootDisk.SizeMiB
	return cfg
}

// recordPorts is the web and MCP host ports the launch wrote down. Read from the
// record rather than from microsandbox because which guest port is the web UI's
// is the guest's settings.json, and the record already says which was which.
type recordPorts struct{ web, mcp int }

func msbRecordPorts(root, name string) recordPorts {
	record := readJSONFile(filepath.Join(root, "msb", "vms", name+".json"))
	if record == nil {
		return recordPorts{}
	}
	num := func(key string) int {
		if f, ok := record[key].(float64); ok {
			return int(f)
		}
		return 0
	}
	return recordPorts{web: num("web_port"), mcp: num("mcp_port")}
}

// waitPortsFree waits, up to timeout, for nothing to answer on any of ports.
func waitPortsFree(ports []int, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		busy := false
		for _, port := range ports {
			conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond)
			if err == nil {
				conn.Close()
				busy = true
				break
			}
		}
		if !busy {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func portEnv(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// sizeEnv writes MiB back the way the launcher is given sizes: 4096 as 4G.
func sizeEnv(mib int) string {
	switch {
	case mib <= 0:
		return ""
	case mib%1024 == 0:
		return fmt.Sprintf("%dG", mib/1024)
	default:
		return fmt.Sprintf("%dM", mib)
	}
}
