
Calls
=====

A call is `name(argument, argument)` — the name, then arguments in parentheses, and nothing after
the closing one. Names are case-sensitive, spelled as below. Any argument can be an
[AI slot](#Syntax:AI_slot) instead of a value, or hold one inside it.

A value is one of three things.

**Numbers** are written plainly — `398`, `-615`, `0.5`.

**Strings** are written in double quotes, and a backslash escapes the character after it, which is
how a quote gets inside one: `typeText("say \"hi\"")`. A quoted string is one whole argument, commas
and all, so `typeText("a, b")` types `a, b` rather than passing two arguments.

A string nobody closed runs to the closing parenthesis: `typeText("hello)` types `hello`, the same
as `typeText("hello")`. That is what the quote is written back as too — in the log, in the slot
record, and in the line the replay goes on with — so a statement always reads as the one that ran.
This matters where a slot sits inside a string, since psl answers in the shape of the line it was
given: a macro written `typeText("::what to say::)` comes back closed.

**Times** are written as a number with its unit on the end — `250ms`, `3s`, `10m`, `5h` — with no
quotes around them and no space in the middle. The units are `ms`, `s`, `m` and `h`, and writing
them one after another adds them up: `10h5m` is ten hours and five minutes. The number in front of a
unit may be fractional, so `0.5s` and `500ms` are the same time said two ways.

The unit is what makes a time a time, and it is never left off: `sleep(500)` is a number where a
time goes, and the check says so rather than guessing which unit was meant. Nor does a time go in
quotes — `sleep("10m")` is a string, and a string is not a time however much it looks like one.
Both are refused before the run, and both are refused again if a slot fills to one. `sleep` is the
only call that takes a time.

Whitespace around a statement and between arguments is ignored, which is what lets an `if` body be
indented.

Every call has a page of its own under **Functions**, named as it is written — [move()](#Functions:move()),
[click()](#Functions:click()) — and each name in the tables below opens its page.

A call does one of five things, and the tables below are that split: it acts on the machine through
the window, it arranges the window in the first place, it hands a command line to the machine's own
shell, it sends a notification, or it says something about the run itself. All of them are what Pob describes to psl on every
fill — a model asked for part of a statement is told what the statement is a call to.


The machine
-----------

These are also the tools the AI calls and the actions the [MCP](/pob/docs#Pob:MCP) server exposes:
one vocabulary, whoever is driving.

Perception:

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| [`takeScreenshot(x?, y?, w?, h?)`](#Functions:takeScreenshot()) | numbers, all four or none | Capture a screenshot into the session's `screenshots/`. With all four, crop to that region. It is also the picture a `diff()` under it compares the screen with |
| [`diff()`](#Functions:diff()) | — | How much of the screen differs from the last `takeScreenshot()`, as a percentage of its pixels |
| [`diff(one, other)`](#Functions:diff()) | two strings | How much two texts differ, as a percentage of the longer one's characters |

`diff` is the one call with an answer. Written in a condition it is held against a number —
`if (diff() > 5) {` — and on a line of its own it writes what it measured to the log. It has a page
of its own — [diff()](#Functions:diff()) — and is a macro statement only, not an MCP tool.

Pointer:

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| [`resetCursor()`](#Functions:resetCursor()) | — | Send the cursor back to the origin it starts at. By default it's (20, 20). |
| [`move(dx, dy)`](#Functions:move()) | numbers | Nudge the cursor by a relative pixel offset. Positive `dx` right, positive `dy` down |
| [`moveTo(x, y)`](#Functions:moveTo()) | numbers | Put the cursor at an absolute position, measured from the top-left of the screenshot |
| [`click(x?, y?)`](#Functions:click()) | numbers, both or none | Left-click at the cursor. With `(x, y)`, go to that absolute position and click there |
| [`rightClick(x?, y?)`](#Functions:rightClick()) | numbers, both or none | Right-click, the same two ways |
| [`doubleClick(x?, y?)`](#Functions:doubleClick()) | numbers, both or none | Double-click, the same two ways |
| [`drag(dx, dy, hold?, stay?)`](#Functions:drag()) | numbers, then up to two times | Drag from the cursor by `(dx, dy)`. The cursor ends at the new position. See [drag()](#Functions:drag()) for `hold` and `stay` |
| [`dragTo(x, y, hold?, stay?)`](#Functions:dragTo()) | numbers, then up to two times | Drag from the cursor to an absolute position. The cursor ends there |
| [`scroll(dx, dy)`](#Functions:scroll()) | numbers | Scroll at the cursor. `dy > 0` down, `dy < 0` up, `dx > 0` right |

Keyboard and timing:

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| [`typeText(text)`](#Functions:typeText()) | one string | Type text at the current keyboard focus |
| [`keyPress(key)`](#Functions:keyPress()) | one string | Press a key, with `+`-joined modifiers in front of it — `return`, `cmd+v`, `ctrl+shift+t`. A single character presses the key that produces it here, shift and all: `"*"`, `"="`, `"+"`. See [Key names](/pob/docs#Pob:Keys) |
| [`sleep(time)`](#Functions:sleep()) | one time | Pause — `sleep(250ms)`, `sleep(3s)`, `sleep(10m)`, `sleep(10h5m)` |


Relative and absolute
---------------------

The pointer calls come in pairs, and the name says which kind of coordinate each one takes. `move`
and `drag` are measured from wherever the cursor is now; `moveTo` and `dragTo` are measured from the
top-left corner of the screenshot, and take no notice of where the cursor was. A click is both in
one call: written bare it clicks where the cursor already is, and written with a target it goes
there and clicks, which is a `moveTo` and a `click` said as one statement.

```
moveTo(398, 915)
click()

click(398, 915)     // the same two things, one statement
```

Both are screenshot pixels either way, and the cursor is left where it ended up, so the two kinds
mix freely — `click(398, 915)` followed by `move(0, -40)` moves forty pixels up from the click.

[Recording](#Syntax:src) writes the relative pair — that is what the shells watch happen, and
what an MCP tool's absolute `(x, y)` is written down as. The absolute calls are the ones to reach
for when writing or editing a macro by hand, and when an [AI slot](#Syntax:AI_slot) is what fills in
the numbers: a model looking at a screenshot can read a position off it directly, while an offset is
that position minus wherever the cursor got to.


The window
----------

One statement, and it is the only one that puts something *in* the frame rather than acting on what
is already there. Every position above is measured inside the content area, and every one of them
was written down while some window sat in a particular place under it; this is how a macro puts that
window there itself instead of finding it put there. It has a page of its own —
[launch()](#Functions:launch()).

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| [`launch(application)`](#Functions:launch()) | one string | Open an application on this machine and fit its window to the content area, waiting for the window |

```
launch("Firefox")
```

What names an application is what this desktop calls one: a name, a bundle id or a path to a `.app`
on macOS, an executable on Windows, the command that starts it on Linux. One already running is
brought forward rather than opened twice. A margin is left around the window —
[`launch_gap`](/pob/docs#Pob:Settings) — so its edges do not sit on Pob's own and get caught by the
desktop's window snapping.


The shell
---------

One statement, and it is the machine under the window rather than the window: a sound played, a file
moved, a script the macro has no other way of asking for. What is written inside the quotes is a
command line, so the shell's own quoting, pipes and `&` are all there and mean what they always did.
It has a page of its own — [run()](#Functions:run()).

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| [`run(command)`](#Functions:run()) | one string | Hand one command line to this machine's shell and wait for it |

```
run("afplay /System/Library/Sounds/Morse.aiff")
```


The network
-----------

One statement, for telling somebody who is not at the machine. The first string names a server in
[`settings.json`](/pob/docs#Pob:Settings)'s `notify`, and the second is what to tell it. It has a page
of its own — [notify()](#Functions:notify()).

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| [`notify(target, message)`](#Functions:notify()) | two strings | Send a notification to a gift server named in the settings |

```
notify("gift", "the upload finished")
```


The run
-------

These two never reach the machine. They are what a macro says about its own replay — where it ends,
and which file it goes on with — and each has a page of its own: [stop()](#Functions:stop()) and
[call()](#Functions:call()).

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| [`stop()`](#Functions:stop()) | — | End the run here. Nothing under it runs, in this file or in the one that called it |
| [`call(path)`](#Functions:call()) | one string | Replay another PSL file here, then carry on below it |


See also
--------

- [Key names](/pob/docs#Pob:Keys) — what `keyPress` accepts
- [AI slot](#Syntax:AI_slot) — writing a prompt where an argument goes
- [MCP Server](/pob/docs#Pob:MCP) — the same actions as MCP tools
- [diff()](#Functions:diff()) — measuring a difference, and the condition it is written in
- [notify()](#Functions:notify()) — the servers, and what a message is sent as
- [run()](#Functions:run()) — the command line, the directory it runs from, and the minute it has to finish in
- [launch()](#Functions:launch()) — what names an application on each desktop, and how long the window has to appear
- [When something is wrong](#Syntax:When_something_is_wrong) — a call the check refuses
