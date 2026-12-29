
Web UI
======

Four pages, served from the machine's own address, so a phone on the same
network can drive it and a spare screen can watch it with nothing installed on
either.

```
http://192.168.1.40:8033            what is running here
http://192.168.1.40:8033/control    drive the machine
http://192.168.1.40:8033/view       watch it
http://192.168.1.40:8033/menu       press the toolbar
```

The pages are for people; what they call is the API under `/api` (see
[Pob Server](#Pob:Server)).


Index
-----

The page for when all you remember is the machine. Three boxes:

- **Instance** — what `pob status` prints: the instance ID, root, psl,
  whether a session is executing, whether recording is on, the MCP server, and
  the port this one is on.
- **Pages** — the control, view and menu pages, as links to follow.
- **Endpoints** — what to call rather than visit: `GET /api/screen` for a
  picture of the machine, `POST /api/control` for a command to it,
  `GET /api/status`, `POST /api/menu/<action>` for a toolbar button, and
  `/api/files` and `/api/file` for the instance's files. One click selects a
  whole address to copy.

It rereads the status every few seconds, so it can be left open on a spare
screen as a summary of the instance.


Control
-------

The API's own client. Three controls:

- a **text field** — type a line, press ↵, and it is typed on the machine
- a **keyboard mirror** button — while it is on, keys pressed here go straight
  through, shortcuts included. Two caveats, and the page cannot warn you of
  either as it happens, so they are here instead. A handful the browser acts on
  as well as the machine, whatever the page says — ⌘W, ⌘R, ⌘T, ⌘N, ⌘L and ⌘Q,
  or Ctrl+W, Ctrl+R, Ctrl+T, Ctrl+N, Ctrl+L, F5 and F11 away from a Mac: the
  chord arrives, and the browser closes the tab or reloads it in the same
  breath. And ⌘Tab and Alt+Tab belong to the window manager, which takes them
  before the page is told anything: those are the ones that really don't carry.
  On a phone the soft keyboard is mirrored instead, so autocorrect and swipe
  typing still work.
- a **trackpad** — drag to move the pointer, tap to click, two-finger tap to
  right-click, two fingers to scroll, double-tap-and-hold to drag


View
----

The machine in a picture you can work in. The frame comes from the instance
root — the `GET` of the [Operation API](#Pob:Operation_API) — so it shows
the machine as the agent, the trackpad, or a person at the keyboard leaves it,
virtual cursor included. The border sits on the picture's own edge, so what
you see is exactly what is there.

It is watching the machine rather than reading it, so it does not ask for the
full-size PNG the agent works from. It asks for a JPEG no wider than the box
it is about to draw the frame in — on a typical window, a fifth of the bytes
and an eighth of the time, which is what a watchable frame rate is made of.

Watching also leaves the window where it is. The agent's screenshot must not
show Pob's own toolbar — it would read it as part of the screen — and on macOS
it captures below the window, on Windows the window is marked out of every
capture; either way the window stays on the desktop and out of the picture.
X11 can do neither: the only way to keep a window out of a root grab is for it
not to be there, so the agent's captures take it off the screen for the length
of the grab. A stream of them would hold it off for as long as the page stayed
open, so the view page's frames don't ask for that — on Linux the picture is
the screen with Pob still in it.

**Click straight on it.** Where you click is where it lands: the point is read
off the picture, scaled back up by however much the frame was shrunk on the
way over, and sent as `MOVE_TO`. Click, double-click, right-click, drag and
scroll all work, the same gestures as the trackpad — minus the guessing, since
here you can see what you are pointing at.

A drag is recorded and sent whole. While the button is down nothing goes to
the machine and its pointer stays where it was; on release the path goes over
as one [`drag`](#Pob:Operation_API) command, with the time each point was
reached, and Pob plays it back at the speed it was made — the pause before
setting off and the wait over the drop target included. So a drag shows up on
the picture after you let go, not while you are making it, and takes as long
to play as it took to make. Holding the button down without moving is the same
thing with nowhere to go: a long-press, held on the machine for as long as it
was held here.

**Or push the pointer instead.** The pair of buttons at the far left of the
bottom row turns the picture into a trackpad: the same gesture code the
control page runs, so a touch no longer says where to go, it says how far to
move from wherever the pointer already is, and a tap clicks where the pointer
is rather than where the finger came down. Both ways stay on show and the one
that is on is filled in black. The icons are the same arrow — on its own for
pointing straight at the picture, inside a pad for pushing it.

Pointing straight at it is the reason to show a picture at all, so that is the
default. On a phone the default is the trackpad: a whole screen scaled onto a
handset leaves targets a couple of pixels wide under a fingertip that covers
forty of them, and a pad has no such problem.

The rest of the bottom row is the same text field, send button and keyboard
mirror as the control page. With the machine in front of you, being able to
type at it is the other half of the same thing.

How often the picture refreshes is not on the page. It is `webui_view_fps` in
[settings.json](#Pob:Settings) — 5 a second by default, 0.1 to 30 — read off
`/api/status` when the page loads. Every frame is a screen capture on the machine
being watched, so the rate belongs to that machine rather than to whoever last
opened the page on a phone.

The clock starts when a frame *lands* rather than when it was asked for, so a
slow capture never queues up requests, and a backgrounded tab stops asking
altogether — every frame costs the machine a screen capture.

Frames arrive without a blink, which took some doing — and in the end took
giving up on images altogether. The frame is a canvas, drawn over and over.

Swapping `<img>` elements blinks, twice over. Two of them — load into the
hidden one, reveal it — blinks with an *older* picture: writing a new `src`
into an element does not replace what it is presenting, and the element goes
on showing what it had until the new picture is not merely decoded but
composited, which is some time after `decode()` reports it ready. Reveal it in
between and the frame from two ticks ago comes back for one paint. Reused
elements have a past.

A fresh element per frame has no past, and the opposite problem: a white
flash. It has to be put in and the old one taken out, and
`requestAnimationFrame` — the obvious place to take the old one out — runs
*before* the paint rather than after. So the paint that first shows the new
element is the same paint that loses the old one, and if the new one is not
composited yet, what is in the box for that frame is the page's own
background. Once a second that is a blip; twenty times a second it is a
strobe.

A canvas has no such moment. It presents whatever was last drawn into it and
goes on presenting exactly that until something else is drawn — there is no
swap to be caught halfway through, no element entering the page with nothing
to show, and nothing to take out afterwards.

Watching does not count as driving: a view left open all afternoon will not
keep the virtual cursor pinned on screen the way the trackpad does while it is
in use. Clicking on it does, of course.


Menu
----

The toolbar as a page: every button on the Pob window, in the same order, each
one a row — icon, name, what it does, and for the toggles the state they are
in, filled in when on. Pressing one is a `POST` to `/api/menu/<action>`:

```
curl -X POST http://192.168.1.40:8033/api/menu/lock
curl -X POST --data '{"on": false}' http://192.168.1.40:8033/api/menu/clickthrough
```

With no body a toggle flips; `{"on": true}` or `{"on": false}` says which way,
for a client that would rather say than flip. The answer is the toolbar's
state as JSON, which `/api/status` carries too as `ui`. The actions are the
buttons' names: `settings`, `instance`, `logs`, `log`, `applog`, `macro`,
`record`, `execute` (stop, when it is running), `target`, `crop`,
`screenshot`, `stream`, `clickthrough`, `lock`, `reset`, `fullscreen` and
`menu` (hide or show it), and `io`, which puts up the [IO](#Pob:IO) dialog in
the window on the machine — IO is set there, not from a page.

The six buttons that open something — Settings, Instance, Logs, .log, app.log
and Macro PSL — open it in the page, not on the machine: whoever pressed one is
holding a phone or sitting at another desk, and an editor coming up on the
machine's own screen is an editor nobody is looking at. A sheet comes up over
the page instead:

- **Settings** and **Macro PSL** are one file each, `settings.json` and
  `src/main.macro.psl`, to read and edit. A macro that has never been recorded
  opens empty, and the first save creates it.
- **.log** and **app.log** are the two logs, read-only and opened at their last
  line. A log past two megabytes comes as its end.
- **Logs** lists the sessions, newest first; pick one, then a file in it, to
  read it. Read-only, pictures included.
- **Instance** is the instance's whole directory to browse, and a file picked
  in it can be edited — the macros under `src/`, `io.json`, `instance.json`.
  The logs, the lock file and the pictures stay read-only wherever they are
  reached from.

Save is ⌘S or Ctrl-S as well as the button. A `.json` file that does not parse
is not saved, since a `settings.json` Pob cannot read is a Pob on its defaults.
A file that changed on the machine after it was opened — a recording appended
to the macro, the shell rewrote `instance.json` — is not overwritten either:
the page says so, and takes Reload to see it or a second Save to overwrite it.
Closing with edits unsaved takes a second press too.

Underneath are three addresses, which a script can use as well as the page:

```
curl "http://192.168.1.40:8033/api/files?path=instance/logs"
curl "http://192.168.1.40:8033/api/file?path=instance/instance.log"
curl -X PUT --data-binary @main.macro.psl "http://192.168.1.40:8033/api/file?path=instance/src/main.macro.psl"
```

A path is `settings.json`, `app.log`, or `instance` and anything below it —
this instance's directory, without its id — and nothing else can be named: not
another instance, not anything above `~/.pob`, not through a link that leads
out. A read answers with `X-Pob-Modified`, `X-Pob-Writable` and
`X-Pob-Truncated`; a `PUT` that sends `X-Pob-Modified` back is refused with
`409` when the file has changed since, and one without it overwrites. A write
takes a megabyte at most.

The macro is a program — it can `run` a shell line — so writing it and pressing
Execute is running a command on the machine. That is no more than this port
already gives, since `/api/control` is the machine's keyboard and mouse, and it
is the same answer: `"server": false`, on a network that is not yours.

The `POST /api/menu/settings` and the other five still do what they did, and
open the file on the machine; the page no longer calls them. Target and Crop
turn their modes on over the window, for the pointer at the machine, and on the
view page (`/view`) for whoever is looking at it from somewhere else: while one
of them is on, the picture there is read instead of pressed. Moving over it
shows the position in the frame's own pixels; in Target a press copies `x, y`,
in Crop a drag copies `x, y, width, height`. The copy lands on the clipboard of
the browser holding the page, not the machine's, the line at the top of the
picture says what was copied, and the mode turns itself off — nothing is sent
to the machine as a click meanwhile. The view page asks `/api/status` every
second and a half, so it takes about that long to notice the mode.

It is the page for a Pob that is [fullscreen](#Pob:UI) — nothing
on its screen is Pob's to press — and for one across the room. It can start a
macro replay, which is more than the trackpad can do, and it goes out on the
same open port as everything else here: `"server": false` takes it down with
the rest.

The toggles are drawn from what the shell reports, so a window locked by hand
reads as locked here, and a press from here flips from where the window really
is. The state is reread every couple of seconds.


Where they come from
--------------------

All four are served by the [Pob Server](#Pob:Server), so `"server": false`
takes them down with the rest of it. They live in `server/public/` —
`index.html`, `control.html`, `view.html`, `menu.html` — compiled
into `pob-core`.

The control and view pages share `pob.js`: the send queue, the text field, the
keyboard mirror and the trackpad. Both drive the machine the same way, and
being the same code is the only thing that keeps it that way — a trackpad that
behaved differently depending on which page it was on would be two trackpads.
What is left in each page is its own: fitting the pad around the soft keyboard
in one, the frame and the pointing straight at it in the other.

Neither page is rendered by the server; both read from it. `GET /api/status` for
the facts, `GET /api/screen` for the frame — plain enough to build another
client on.


See also
--------

- [Pob Server](#Pob:Server) — the address to open, and how to turn it off
- [Operation API](#Pob:Operation_API) — what the pages send and fetch
- [Pob Keyboard](#Pob:Keyboard) — the same thing as a desktop app
- [UI](#Pob:UI) — the toolbar the menu page is a copy of
- [IO](#Pob:IO) — what the menu page's IO button opens on the machine
