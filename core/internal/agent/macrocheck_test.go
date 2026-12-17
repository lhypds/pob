package agent

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// checkLines is what the check says about a macro, one problem per line, so a
// test can state which lines it expects to be told about and what about them.
func checkLines(t *testing.T, macro string) []string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "macro.psl")
	if err := os.WriteFile(path, []byte(macro), 0o644); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range checkMacroSource(macro, path) {
		out = append(out, p.String())
	}
	return out
}

// wantProblems states the lines a macro is wrong on and a fragment of what the
// check says about each, in the order they are written.
func wantProblems(t *testing.T, macro string, want ...string) {
	t.Helper()
	got := checkLines(t, macro)
	if len(got) != len(want) {
		t.Fatalf("found %d problems, want %d:\ngot  %q\nwant %q", len(got), len(want), got, want)
	}
	for i := range want {
		if !strings.Contains(got[i], want[i]) {
			t.Errorf("problem %d = %q, want it to mention %q", i, got[i], want[i])
		}
	}
}

// A macro that says what it means is one the check has nothing to say about,
// slots and all — the check is about the file and never about what psl will
// answer.
func TestCheckPassesAGoodMacro(t *testing.T) {
	wantProblems(t, `// Reply to whatever is waiting in the chat window.
move(398, 915)   // the message box
click()
drag(-775, -615)
if (:: the window focus on a wechat user ::) {
    move(:: the x offset to the message box ::, 738)
    click()
    typeText(:: a short reply ::)
}
loop (:: another unread message ::, 10) {
    keyPress("return")
    sleep(500ms)
    sleep(3s)
    sleep(10h5m)
}
loop (false, 3) {
    stop()
}
if (:: a save dialog is on screen ::) {
    keyPress("return")
} else if (:: an error dialog is on screen ::) {
    keyPress("escape")
}
else {
    click()
}
takeScreenshot()
takeScreenshot(0, 0, 100, 100)
typeText("say \"hi\"")
typeText("a, b")
resetCursor()
stop()
`)
}

// A slot written where the whole argument list goes is answered with the whole
// list, so one of them stands for as many arguments as the call takes. The check
// has nothing to say about it: `-120, 40` leaves a statement that reads as PSL,
// and rescaleFilled grows both halves of it.
func TestCheckAllowsASlotForAWholeArgumentList(t *testing.T) {
	wantProblems(t, `if (::zed is running::) {
    move(::the profile icon::)
    click()
}
takeScreenshot(:: the region the dialog is in ::)
`)
}

// What a fill cannot do is take arguments away, so a statement already written
// with more than the call can hold is wrong however its slots are answered.
func TestCheckCatchesTooManyArgumentsAroundASlot(t *testing.T) {
	wantProblems(t, `move(:: the x offset ::, 40, 60)
resetCursor(:: where ::)
`,
		"move takes 2 arguments, and 3 were written already",
		"resetCursor takes no arguments, and 1 was written already",
	)
}

// Too few is still too few when nothing in the statement could grow. Markers
// touching a digit are not a slot — psl's own rule — so the second line here is
// a call with one argument that is not a number, and neither half of that is
// waiting on an answer.
func TestCheckCatchesTooFewArguments(t *testing.T) {
	wantProblems(t, `move(915)
move(1::how much further::)
drag(-775)
`,
		"line 1: move takes 2 arguments, and 1 was written",
		"line 2: move takes 2 arguments, and 1 was written",
		"line 3: drag takes 2 to 4 arguments, and 1 was written",
	)
}

func TestCheckCatchesArgumentCounts(t *testing.T) {
	wantProblems(t, `resetCursor(1, 2)
typeText("a", "b")
call()
takeScreenshot(1, 2)
sleep()
click(398)
moveTo(398)
run()
launch()
`,
		"resetCursor takes no arguments, and 2 were written",
		"typeText takes 1 argument, and 2 were written",
		"call takes 1 argument, and none was written",
		"takeScreenshot takes all 4 arguments or none at all, and 2 were written",
		"sleep takes 1 argument, and none was written",
		"click takes both arguments or none at all, and 1 was written",
		"moveTo takes 2 arguments, and 1 was written",
		"run takes 1 argument, and none was written",
		"launch takes 1 argument, and none was written",
	)
}

// run is a whole command line, so the check has nothing to say about what is
// written inside the quotes: the shell's own pipes, redirections and `&` are the
// command, not the statement. What it does say is the same thing it says about
// every other call — the name, and how many arguments it was written with.
func TestCheckReadsRunAsOneCommandLine(t *testing.T) {
	wantProblems(t, `run("afplay /System/Library/Sounds/Morse.aiff")
run("say hello && echo done > log.txt")
run(:: the command that plays the sound ::)
run("afplay :: the sound file to play ::")
`)

	wantProblems(t, `run("echo a", "echo b")
Run("afplay /tmp/a.wav")
`,
		"run takes 1 argument, and 2 were written",
		`there is no statement called "Run"`,
	)
}

// launch is one application, and which applications this machine has is not a
// question about the file: a macro written on one desktop and checked on
// another would otherwise be refused for naming something the machine it is
// meant for does have. What the check says is the name and the argument count,
// the same as for every other call.
func TestCheckReadsLaunchAsOneApplication(t *testing.T) {
	wantProblems(t, `launch("Firefox")
launch("/Applications/Firefox.app")
launch("nothing-is-installed-under-this-name")
launch(:: the browser to open ::)
`)

	wantProblems(t, `launch("Firefox", "Safari")
Launch("Firefox")
`,
		"launch takes 1 argument, and 2 were written",
		`there is no statement called "Launch"`,
	)
}

// A click is written with a target or with none, and both are the same call:
// one aims at a position in the screenshot, the other goes where the cursor
// already is. Half a target is neither, and is the one the check catches — see
// TestCheckCatchesArgumentCounts.
func TestCheckPassesTheAbsoluteMouseCalls(t *testing.T) {
	wantProblems(t, `moveTo(398, 915)
click(398, 915)
rightClick(398, 915)
doubleClick(398, 915)
dragTo(-775, -615)
click()
rightClick()
doubleClick()
click(:: the Save button ::)
doubleClick(:: the file in the list ::)
moveTo(:: the message box ::)
dragTo(:: the folder to drop it in ::)
click(398, :: the y of the Save button ::)
`)
}

// sleep is the one call that takes a time, and a time is a number with its unit
// on the end. The bare number is the one worth catching: `sleep(500)` is what a
// macro written before times existed says, and it means half a second — which is
// not what a number of anything would wait here.
func TestCheckCatchesASleepThatIsNotATime(t *testing.T) {
	wantProblems(t, `sleep(3s)
sleep(250ms)
sleep(10h5m)
sleep(500)
sleep(soon)
sleep(10 m)
sleep(-3s)
sleep(:: how long the upload takes ::)
`,
		`line 4: sleep was written with "500", which is not a time`,
		`line 5: sleep was written with "soon", which is not a time`,
		`line 6: sleep was written with "10 m", which is not a time`,
		`line 7: sleep was written with "-3s", which is not a time`,
	)
}

// A time in quotes is a string, and a string is not a time. It reads as one to
// anybody looking at it, which is the reason to refuse it here rather than
// quietly wait ten minutes on a statement whose author wrote a string.
func TestCheckCatchesAQuotedTime(t *testing.T) {
	wantProblems(t, `sleep("10m")
sleep(10m)
typeText("10m")
`,
		`line 1: sleep was written with "10m" — a time is not a string, so it goes in without the quotes: 10m`,
	)
}

func TestCheckCatchesArgumentsThatAreNotNumbers(t *testing.T) {
	wantProblems(t, `scroll(a, b)
move(1, "2")
sleep(0.5s)
drag(:: how far left ::, -10)
`,
		`scroll wants numbers, and its first argument is "a"`,
		`move wants numbers, and its second argument is "\"2\""`,
	)
}

// A slot is a value that is not there yet, so what is checked around one is
// everything the fill cannot change: which call it is, and how many arguments it
// was written with. The commas inside an instruction are the instruction's.
func TestCheckReadsSlotsAsOneArgument(t *testing.T) {
	wantProblems(t, `move(:: left, or right, or neither ::, 0)
loop (:: still loading, not empty ::, 4) {
    sleep(100ms)
}
typeText("Hi :: the name at the top ::, thanks!")
`)
}

// A slot on a line of its own is a statement the check knows nothing about
// until psl has answered — what comes back is a piece of PSL and is read when it
// arrives. So it goes past, the way a call whose name is a slot does.
func TestCheckLeavesAStatementSlotToTheReplay(t *testing.T) {
	wantProblems(t, `click()
:: click my mom and type a message, do not send it ::
	:: scroll to the bottom of the list ::  // whatever that takes
sleep(1s)
`)
}

// A slot beside something that is neither a statement nor part of one is
// neither kind of slot, and is told which two things it could have been rather
// than pointed at parentheses the line was never going to have.
//
// Two slots on one line is the one worth naming: a statement slot already fills
// to as many statements as the instruction asks for, so the second one is a line
// written twice rather than a line asking twice.
func TestCheckCatchesASlotThatIsNeitherKind(t *testing.T) {
	wantProblems(t, `:: click Save :: :: then type the message ::
:: click Save :: and then some
`,
		`is not a statement — a slot stands for statements when it is the whole line and for a value when it is written inside one, and this is neither`,
		`is not a statement — a slot stands for statements when it is the whole line and for a value when it is written inside one, and this is neither`,
	)
}

func TestCheckCatchesUnknownStatements(t *testing.T) {
	wantProblems(t, `clik()
Move(1, 2)
STOP
halt
`,
		`there is no statement called "clik"`,
		`there is no statement called "Move" — see the Calls page in docs/Macro PSL/06_Calls.md. Did you mean move? Names are camelCase and case-sensitive`,
		`"STOP" is not a statement — stop is written stop(), lowercase and with parentheses`,
		`"halt" is not a statement — a call is name(argument, argument)`,
	)
}

// stop is written stop(). The bare word ran once, so it is worth its own line:
// a macro from then is a file of statements that still say what they meant, and
// what it needs is the parentheses rather than a rewrite.
func TestCheckCatchesStopWithoutParentheses(t *testing.T) {
	wantProblems(t, `click()
stop
`,
		"line 2: stop is written stop(), with the parentheses every other statement has",
	)
}

// A name separated with underscores is the camelCase one written the other way,
// and is pointed at it rather than called unheard-of. take_screenshot is the one
// this happens to: it is what the statement was called before the rename, so a
// macro recorded then is read here and says what to fix.
func TestCheckPointsSnakeCaseAtTheCamelCaseName(t *testing.T) {
	wantProblems(t, `take_screenshot()
reset_cursor()
`,
		`there is no statement called "take_screenshot" — see the Calls page in docs/Macro PSL/06_Calls.md. Did you mean takeScreenshot? Names are camelCase and case-sensitive`,
		`there is no statement called "reset_cursor" — see the Calls page in docs/Macro PSL/06_Calls.md. Did you mean resetCursor? Names are camelCase and case-sensitive`,
	)
}

func TestCheckCatchesBrokenBlocks(t *testing.T) {
	wantProblems(t, `if (something) {
    click()
}
loop (2.5) {
    click()
}
loop (:: how many ::) {
    click()
}
}
if (:: a dialog is up ::) {
    click()
`,
		"line 1: if wants a condition in parentheses",
		"line 4: loop wants a whole count",
		"line 7: loop wants a whole count",
		"line 10: } closes a block that was never opened",
		"line 11: the block opened here is never closed",
	)
}

// An else is checked as what it is: the other half of the if above it. What the
// check has to say is where one has been written that belongs to no if, or to
// one that has an else already.
func TestCheckCatchesAMisplacedElse(t *testing.T) {
	wantProblems(t, `click()
} else {
    click()
}
loop (2) {
    click()
} else {
    click()
}
if (true) {
    click()
} else {
    click()
} else {
    click()
}
`,
		"line 2: else belongs to the if whose block the } above it closes",
		"line 7: else belongs to an if, and the block this one closes is a loop",
		"line 14: the if above this one already has an else",
	)
}

// An else asks nothing — the condition it runs on is the one written above it —
// so a line with anything between the keyword and the `{` is one Pob has no
// reading for, and an `else if` is read as the if it is.
func TestCheckCatchesABrokenElseHeader(t *testing.T) {
	wantProblems(t, `if (true) {
    click()
} else (:: is it? ::) {
    click()
}
if (true) {
    click()
} else if (nonsense) {
    click()
}
`,
		"line 3: else takes no condition of its own",
		"line 8: else if wants a condition in parentheses",
	)
}

// The statements under an else are statements, and are read against the
// vocabulary the same as the ones above it — at any depth of a chain, and
// dropped block or not.
func TestCheckReadsInsideAnElseBlock(t *testing.T) {
	wantProblems(t, `if (true) {
    click()
} else if (true) {
    clik()
} else {
    move(1)
}
if (nonsense) {
    click()
} else {
    sleep(500)
}
`,
		`line 4: there is no statement called "clik"`,
		"line 6: move takes 2 arguments, and 1 was written",
		"line 8: if wants a condition in parentheses",
		`line 11: sleep was written with "500"`,
	)
}

// A `/*` with no `*/` under it takes every statement below it, so the macro
// still parses and there is almost nothing left of it. Worth its own line for
// how much of a file it costs.
func TestCheckCatchesUnclosedBlockComment(t *testing.T) {
	wantProblems(t, `click()
/* left out until the dialog settles down:
   typeText("Hi")
click()
`, "line 2: /* is never closed by a */")
}

// A comment that closes mid-line leaves two statements on one, which is one
// line and not one statement. It reads as a call with arguments nobody wrote.
func TestCheckCatchesTwoStatementsOnALine(t *testing.T) {
	wantProblems(t, `click() /* why */ move(1, 2)
`, `line 1: click wants numbers, and its first argument is ")  move(1"`)
}

// A marker that is part of what is being typed is not a slot, and the statement
// around it is the ordinary one it looks like.
func TestCheckLeavesTouchingMarkersAlone(t *testing.T) {
	wantProblems(t, `typeText("std::cout")
typeText("a::b::c")
`)
}

// Nothing in a comment is a statement, so nothing in one is checked — including
// the statement someone commented out rather than deleted.
func TestCheckIgnoresCommentedOutStatements(t *testing.T) {
	wantProblems(t, `click()
// move(1)
/* clik()
   typeText("a", "b") */
drag(1, 2)   // and a note about scroll(a, b)
`)
}

func TestCheckFollowsCalledFiles(t *testing.T) {
	dir := t.TempDir()
	called := filepath.Join(dir, "sign-in.psl")
	if err := os.WriteFile(called, []byte("click()\nmove(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "macro.psl")
	got := checkMacroSource("call(\"sign-in.psl\")\ncall(\"missing.psl\")\n", path)

	if len(got) != 2 {
		t.Fatalf("found %d problems, want 2: %v", len(got), got)
	}
	if got[0].File != "sign-in.psl" || got[0].Line != 2 {
		t.Errorf("first problem = %q, want it against sign-in.psl line 2", got[0])
	}
	if !strings.Contains(got[0].String(), "move takes 2 arguments") {
		t.Errorf("first problem = %q, want the called file's bad move", got[0])
	}
	if !strings.Contains(got[1].String(), "there is no such file") {
		t.Errorf("second problem = %q, want the missing file", got[1])
	}
}

// A file that reaches itself is a replay with no end in it. The check says so
// rather than following it round.
func TestCheckCatchesACallThatComesBackRound(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "macro.psl")
	other := filepath.Join(dir, "other.psl")
	if err := os.WriteFile(other, []byte(`call("macro.psl")`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := checkMacroSource(`call("other.psl")`, path)
	if len(got) != 1 || !strings.Contains(got[0].String(), "already running above it") {
		t.Fatalf("got %v, want the ring reported once", got)
	}
}

// A call whose path is a slot cannot be followed and does not need to be: what
// it names is not known until the replay reaches it.
func TestCheckLeavesASlotPathAlone(t *testing.T) {
	wantProblems(t, `call(:: which file to run ::)`)
}

// A macro is read against the file it is about, so its problems come back in
// the order its lines are written — whichever of the passes found them.
func TestCheckReportsInLineOrder(t *testing.T) {
	got := checkLines(t, `clik()
if (nonsense) {
    move(1)
}
}
`)
	want := []int{1, 2, 3, 5}
	if len(got) != len(want) {
		t.Fatalf("found %d problems, want %d: %v", len(got), len(want), got)
	}
	for i, line := range want {
		if !strings.HasPrefix(got[i], "line "+strconv.Itoa(line)+":") {
			t.Errorf("problem %d = %q, want it against line %d", i, got[i], line)
		}
	}
}

// A drag's hold and stay come after its coordinates, and are times: the
// press held before setting off and the rest over the drop. Either may be left
// off, and a number where a time goes is caught, since 200 could as well be
// seconds as milliseconds.
func TestCheckReadsADragsHoldAndStay(t *testing.T) {
	wantProblems(t, `drag(-775, -615, 300ms)
dragTo(640, 400, 0.5s, 200ms)
drag(10, 10, 200, 150)
dragTo(1, 2, 3ms, 4ms, 5ms)
`,
		`line 3: drag was written with "200", which is not `+macroTimeWants,
		"line 4: dragTo takes 2 to 4 arguments, and 5 were written",
	)
}
