// Choosing and creating instances (`pob launch`, `pob new`). An instance is
// a directory under ~/.pob holding its own src/ macros and logs; ~/.pob/INSTANCE
// names the one in use. These commands are how that pointer is moved without
// editing the file by hand.
package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"pob/core/internal/config"
	"pob/core/internal/storage"
)

// cmdNew creates an instance, names it, and makes it the current one. The
// name is what `pob launch` lists it by; without one on the command line it is
// asked for, and a blank answer is an answer.
//
// An instance with no name is not a half-made one. Every instance has an id
// from the moment it exists, that id is what INSTANCE holds and what the
// directory under ~/.pob is called, and everything that shows a person an
// instance already falls back to it — the listing prints a dash in the name
// column, the picker and the status line go by Label(). What a name buys is
// `pob launch <name>` and nothing else, and somebody making the one instance
// they will ever have on this machine does not need to think of one first.
func cmdNew(root, name string) {
	info, running := createInstance(root, name)
	if running.Running {
		fmt.Printf("%s keeps running — start this one beside it with `pob launch %s`.\n", running.ID, info.ID)
		return
	}
	fmt.Println("It is now the current instance — start it with `pob launch`.")
}

// createInstance is the part of `pob new` that `pob vm new` shares: ask for a
// name when none was given, create the instance, seed its macro and point
// INSTANCE at it. It returns the new instance and whatever was running before.
func createInstance(root, name string) (storage.InstanceInfo, *Instance) {
	if name == "" {
		name = prompt("Name for the new instance (blank for none): ")
	}
	// Names are how instances are told apart on the command line, so two of
	// them answering to the same one would make `pob launch <name>` a guess.
	// Blank is not a name and cannot clash: findInstance never matches one, so
	// an unnamed instance is only ever reachable by the id it is unique by.
	if name != "" {
		if existing, taken := findInstance(storage.ListInstances(root), name); taken {
			fail("%s is already called %q — pick another name", existing.ID, name)
		}
	}

	info, err := storage.CreateInstance(root, name)
	if err != nil {
		fail("could not create the instance: %v", err)
	}
	// Seed its src/main.macro.psl, so the directory is ready to be opened and
	// edited before the app has ever started it. Settings are the machine's and
	// are already there — a new instance starts configured.
	config.New(root, info.ID)

	running := theInstance(root)
	if err := storage.SetInstanceID(root, info.ID); err != nil {
		fail("could not point INSTANCE at %s: %v", info.ID, err)
	}

	if info.Name != "" {
		fmt.Printf("Created instance %s (%s).\n", info.Name, info.ID)
	} else {
		fmt.Printf("Created instance %s.\n", info.ID)
	}
	return info, running
}

// launchOptions is everything a launch was told: which instance, whether the
// macro runs after it, which macro that is, the two modes — the whole screen,
// and a machine of its own — whether to open a window on that machine, and how
// many machines there are to be.
//
// count is 0 for a launch that did not say, which is what makes the question
// worth asking: see msbCount. It is a --msb number and nothing else — this
// desktop runs the one Pob, however many times the flag is typed.
type launchOptions struct {
	instance string
	// names is every non-flag argument as typed; instance is them joined. A
	// launch of several instances is several names, each matched on its own
	// when the joined string is not an instance — see launchTargets.
	names      []string
	start      bool
	macroPSL   string
	fullscreen bool
	msb        bool
	viewer     bool
	count      int
}

// cmdLaunch picks the instance to start and starts it. Other instances may
// already be running; only the chosen one being up refuses the launch.
//
// With start, the macro runs as soon as the app is up — the two commands a
// scheduled or scripted run is otherwise a wait between, since `pob start` on
// its own has nothing to talk to until the launch has finished. macroPSL is
// what --macropsl named, "" for the instance's own macro.
//
// With fullscreen, the app comes up over the whole screen with none of its own
// chrome on it — see startApp, which hands the flag to the app itself.
//
// With msb none of this machine is involved past the instance: the launch is a
// microVM's, and cmdLaunchMSB is where it goes.
func cmdLaunch(root string, opts launchOptions) {
	if opts.msb {
		cmdLaunchMSB(root, opts)
		return
	}
	// Several instances can run side by side, each on its own ports (see
	// config.PortSlot), so what matters is whether the ones picked are
	// already up.
	targets := launchTargets(root, opts)
	if targets == nil {
		// Nothing to choose from, or no one to ask: whatever INSTANCE names,
		// which is how the first instance on a machine is made.
		launchOne(root, opts)
		return
	}
	if len(targets) == 1 {
		setInstance(root, targets[0])
		launchOne(root, opts)
		return
	}

	// One after the other, each waited for: the app reads INSTANCE to know
	// which instance it is, and pob-core picks its ports by trying them, so
	// two coming up at the same moment could both read the same pointer or
	// both pick the same ports. A launch is a couple of seconds, so the wait
	// costs little and keeps every instance on its own.
	var started, skipped []string
	for _, info := range targets {
		setInstance(root, info)
		if inst := theInstance(root); inst.Running {
			fmt.Printf("%s is already running — skipped.\n", inst.ID)
			skipped = append(skipped, inst.ID)
			continue
		}
		launchOne(root, opts)
		started = append(started, info.ID)
	}
	fmt.Printf("Started %d instance(s): %s\n", len(started), strings.Join(started, ", "))
	if len(skipped) > 0 {
		fmt.Printf("Already running: %s\n", strings.Join(skipped, ", "))
	}
}

// launchOne starts the instance INSTANCE now names, and runs its macro after
// when the launch asked for that.
func launchOne(root string, opts launchOptions) {
	// Resolved before the app is started, and against the instance just
	// settled on, since a bare name is looked for in that instance's src/. A
	// path that is not there is then answered on the spot, rather than after a
	// launch that has nothing left to run.
	macro := ""
	if opts.macroPSL != "" {
		macro = resolveMacroPSL(theInstance(root), opts.macroPSL)
	}
	inst := launchInstance(root, opts.fullscreen)
	if opts.start {
		cmdMacro(inst, macro)
	}
}

// launchTargets is the instances a launch starts: those named on the command
// line, those picked from the list, or nil — nothing listed, or no terminal to
// ask on — for whatever INSTANCE already names.
//
// Names are matched joined first, so an instance called "Work laptop" still
// arrives from two arguments; only when that is not an instance is each
// argument taken as an instance of its own: `pob launch pb-f08d pb-5b2c`.
func launchTargets(root string, opts launchOptions) []storage.InstanceInfo {
	instances := storage.ListInstances(root)

	if opts.instance != "" {
		if info, ok := findInstance(instances, opts.instance); ok {
			return []storage.InstanceInfo{info}
		}
		if len(opts.names) == 1 {
			fail("no instance called %q — run `pob launch` to pick from the list", opts.instance)
		}
		var picked []storage.InstanceInfo
		seen := map[string]bool{}
		for _, name := range opts.names {
			info, ok := findInstance(instances, name)
			if !ok {
				fail("no instance called %q — run `pob launch` to pick from the list", name)
			}
			if !seen[info.ID] {
				seen[info.ID] = true
				picked = append(picked, info)
			}
		}
		return picked
	}

	if len(instances) == 0 || !isTerminal(os.Stdin) {
		return nil
	}

	current := indexOfInstance(instances, storage.ResolveInstanceID(root))
	if choice, handled := chooseFromList(instances, current, true); handled {
		if choice == nil {
			fmt.Println("Cancelled.")
			os.Exit(0)
		}
		picked := make([]storage.InstanceInfo, len(choice))
		for i, c := range choice {
			picked[i] = instances[c]
		}
		return picked
	}

	// The numbered prompt takes several answers separated by commas or spaces.
	plainList(instances, instances[current].ID)
	answer := prompt(fmt.Sprintf("Which instances? (e.g. 1,3) [%d]: ", current+1))
	fields := strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' })
	if len(fields) == 0 {
		return []storage.InstanceInfo{instances[current]}
	}
	var picked []storage.InstanceInfo
	for _, field := range fields {
		choice, ok := answerToIndex(instances, field, current)
		if !ok {
			fail("%q is not one of the instances listed", field)
		}
		picked = append(picked, instances[choice])
	}
	return picked
}

// parseLaunchArgs splits what follows `launch` into the instance wanted, the
// flags that came with it, and the file --macropsl named. Everything that is not
// a flag is the name, joined back up: an instance called "Work laptop" arrives
// as two arguments. A mistyped flag is said rather than taken for a name, which
// would otherwise be reported as an instance nobody has.
//
// --macropsl says which macro to run, so on a launch that is not running one it
// is an instruction with nothing to carry it out: said rather than ignored,
// since what was asked for was a run.
func parseLaunchArgs(args []string) launchOptions {
	args, file := takeMacroPSL(args)
	args, count := takeMSBCount(args)
	opts := launchOptions{macroPSL: file, count: count}
	var name []string
	for _, arg := range args {
		switch {
		case arg == "--start":
			opts.start = true
		case arg == "--fullscreen":
			opts.fullscreen = true
		case arg == "--msb":
			opts.msb = true
		case arg == "--vncviewer":
			opts.viewer = true
		case strings.HasPrefix(arg, "-"):
			fail("unknown launch option %q — run `pob help`", arg)
		default:
			name = append(name, arg)
		}
	}
	if opts.macroPSL != "" && !opts.start {
		fail("%s names the macro to run, so it goes with --start — `pob launch --start %s %s`", macroPSLFlag, macroPSLFlag, opts.macroPSL)
	}
	// The screen --vncviewer opens a window on is the microVM's. A launch on this
	// desktop has its window on this screen already, so the flag there is an
	// instruction with nothing to carry it out: said rather than ignored.
	if opts.viewer && !opts.msb {
		fail("--vncviewer opens a window on the microVM's screen, so it goes with --msb — `pob launch --msb --vncviewer`")
	}
	// And the number is a number of microVMs. A launch on this desktop starts
	// the one Pob this machine runs — there is no second screen to put another
	// on — so a count here is an instruction with nothing to carry it out.
	if opts.count > 0 && !opts.msb {
		fail("%s is how many microVMs to start, so it goes with --msb — `pob launch --msb %s %d`.\n"+
			"      On this desktop there is the one Pob, whatever the number says",
			msbCountFlag, msbCountFlag, opts.count)
	}
	opts.names = name
	opts.instance = strings.TrimSpace(strings.Join(name, " "))
	return opts
}

// selectInstance decides which instance `pob launch` should start: the one
// named on the command line, the one picked from the list, or — with nobody at
// the keyboard — whichever INSTANCE already names. The chosen id is written to
// INSTANCE before the app is started, since that is what the app reads to know
// which directory is its own.
//
// The list is shown whenever there is somebody to show it to, one instance or
// twenty. A machine with a single instance is still a machine where which one
// is about to start is worth seeing before it does — the launch says what it is
// doing rather than assuming the only answer was the wanted one — and the row
// under the cursor is already that answer, so a launch that meant it is still
// one keypress. Naming an instance is the way past the list, and no terminal is
// the way past it for a scheduled or scripted run, which has no one to ask.
func selectInstance(root, wanted string) {
	instances := storage.ListInstances(root)

	if wanted != "" {
		info, ok := findInstance(instances, wanted)
		if !ok {
			fail("no instance called %q — run `pob launch` to pick from the list", wanted)
		}
		setInstance(root, info)
		return
	}

	// An empty list is not a prompt with no rows in it: the chooser has nothing
	// to put a cursor on, and there is no id to write. Left to the launch that
	// follows, which makes the first instance the way it always has.
	if len(instances) == 0 || !isTerminal(os.Stdin) {
		return // nothing to choose from, or no one to ask
	}

	current := indexOfInstance(instances, storage.ResolveInstanceID(root))

	// Arrow keys where the terminal can be put into raw mode; a typed number
	// where it cannot.
	if chosen, handled := chooseFromList(instances, current, false); handled {
		if chosen == nil {
			// Backing out of the list is an answer, not a failure: nothing is
			// launched and INSTANCE stays where it was pointing.
			fmt.Println("Cancelled.")
			os.Exit(0)
		}
		setInstance(root, instances[chosen[0]])
		return
	}

	plainList(instances, instances[current].ID)
	answer := prompt(fmt.Sprintf("Which instance? [%d]: ", current+1))
	choice, ok := answerToIndex(instances, answer, current)
	if !ok {
		fail("%q is not one of the instances listed", answer)
	}
	setInstance(root, instances[choice])
}

func setInstance(root string, info storage.InstanceInfo) {
	if err := storage.SetInstanceID(root, info.ID); err != nil {
		fail("could not point INSTANCE at %s: %v", info.ID, err)
	}
	config.New(root, info.ID)
}

// findInstance matches what was typed against the ids first and the names
// after, so an id always means the instance it names.
func findInstance(instances []storage.InstanceInfo, wanted string) (storage.InstanceInfo, bool) {
	for _, info := range instances {
		if info.ID == wanted {
			return info, true
		}
	}
	for _, info := range instances {
		if strings.EqualFold(info.Name, wanted) && info.Name != "" {
			return info, true
		}
	}
	return storage.InstanceInfo{}, false
}

func lastRun(info storage.InstanceInfo) string {
	if info.StartTime == 0 {
		return "never run"
	}
	return "last run " + formatTime(info.StartTime)
}

// prompt asks one question on stdout and reads the answer; "" when there is
// nothing to read (a closed or non-interactive stdin), which every caller
// treats as "no answer given".
func prompt(question string) string {
	fmt.Print(question)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		fmt.Println()
		return ""
	}
	return strings.TrimSpace(line)
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
