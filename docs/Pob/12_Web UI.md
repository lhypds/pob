
Web UI
======

Five pages, served from the machine's own address, so a phone on the same
network can drive it and a spare screen can watch it with nothing installed on
either.

```
http://192.168.1.40:8033                    what is running here
http://192.168.1.40:8033/pb-a703/control    drive the machine
http://192.168.1.40:8033/pb-a703/view       watch it
http://192.168.1.40:8033/pb-a703/menu       press the toolbar
http://192.168.1.40:8033/pb-a703/io         where the frame comes from and the clicks go
```

Since one instance runs, the last four answer without the instance in the path
as well — `http://192.168.1.40:8033/control`.


Index
-----

The page for when all you remember is the machine. Three boxes:

- **Instance** — what `pob status` prints: the instance ID, root, psl,
  whether a session is executing, whether recording is on, the MCP server, and
  the port this one is on.
- **Pages** — the control, view, menu and IO pages, as links to follow.
- **Endpoints** — what to call rather than visit. The machine's address appears
  twice, once per method, since a `GET` there is a picture of it and a `POST`
  is a command to it. One click selects a whole address to copy.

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
root — the `GET` of the [Operation API](10_Operation%20API.md) — so it shows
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
as one [`drag`](10_Operation%20API.md) command, with the time each point was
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
[settings.json](06_Settings.md) — 5 a second by default, 0.1 to 30 — read off
`/status` when the page loads. Every frame is a screen capture on the machine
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
in, filled in when on. Pressing one is a `POST` to `menu/<action>`:

```
curl -X POST http://192.168.1.40:8033/pb-a703/menu/lock
curl -X POST --data '{"on": false}' http://192.168.1.40:8033/pb-a703/menu/clickthrough
```

With no body a toggle flips; `{"on": true}` or `{"on": false}` says which way,
for a client that would rather say than flip. The answer is the toolbar's
state as JSON, which `/status` carries too as `ui`. The actions are the
buttons' names: `settings`, `instance`, `logs`, `log`, `applog`, `macro`,
`record`, `execute` (stop, when it is running), `target`, `crop`,
`screenshot`, `stream`, `clickthrough`, `lock`, `reset`, `fullscreen` and
`menu` (hide or show it). The IO button is a link to the IO page.

The buttons that open a file open it on the machine, in the editor its
`settings.json` names — which is what pressing them does. Target and Crop turn
their modes on over the window, where the pointer still has to do the hovering.

It is the page for a Pob that is [fullscreen](02_UI.md#fullscreen) — nothing
on its screen is Pob's to press — and for one across the room. It can start a
macro replay, which is more than the trackpad can do, and it goes out on the
same open port as everything else here: `"server": false` takes it down with
the rest.

The toggles are drawn from what the shell reports, so a window locked by hand
reads as locked here, and a press from here flips from where the window really
is. The state is reread every couple of seconds.


IO
--

Where this instance's frame comes from and where its clicks go — the window,
another Pob, or a camera and a pico-hid board — and, for the camera, the
calibration that straightens its picture into the screen it is looking at:
four corners to drag over the camera's picture, two lens sliders, and the
result beside them as the agent will see it. What the toolbar's **IO** button
opens. The whole of it is in [IO](18_IO.md).


Where they come from
--------------------

All five are served by the [Pob Server](09_Server.md), so `"server": false`
takes them down with the rest of it. They live in `server/public/` —
`index.html`, `control.html`, `view.html`, `menu.html`, `io.html` — compiled
into `pob-core`.

The control and view pages share `pob.js`: the send queue, the text field, the
keyboard mirror and the trackpad. Both drive the machine the same way, and
being the same code is the only thing that keeps it that way — a trackpad that
behaved differently depending on which page it was on would be two trackpads.
What is left in each page is its own: fitting the pad around the soft keyboard
in one, the frame and the pointing straight at it in the other.

Neither page is rendered by the server; both read from it. `GET /status` for
the facts, `GET /<instance-id>/` for the frame — plain enough to build another
client on.


See also
--------

- [Pob Server](09_Server.md) — the address to open, and how to turn it off
- [Operation API](10_Operation%20API.md) — what the pages send and fetch
- [Pob Keyboard](13_Keyboard.md) — the same thing as a desktop app
- [UI](02_UI.md) — the toolbar the menu page is a copy of
- [IO](18_IO.md) — the IO page in full
