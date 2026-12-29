
Operation API
=============

The API that *operates* the machine — pointer, keys, text. The [Pob
server](#Pob:Server) takes its commands as `text/plain` POSTs, which is what the
[Web UI](#Pob:Web_UI) sends and what makes the same thing scriptable — anything
that can send an HTTP request can move the pointer and type on the machine.

(The other one is the [Control API](#Pob:Control_API), which drives the *app* —
replay a macro, stop a session — and is the `pob` CLI's private channel.)

```
curl -X POST --data 'typing=hello'          http://192.168.1.40:8033/api/control
curl -X POST --data 'keycode=CTRL+c,CTRL+v' http://192.168.1.40:8033/api/control
curl -X POST --data 'mouse=MOVE(40,10)'     http://192.168.1.40:8033/api/control
curl -X POST --data 'mouse=CLICK(0,0)'      http://192.168.1.40:8033/api/control
```


Endpoints
---------

```
http://<host>:<server_port>/api/…
```

`pob status` prints the machine's address — one line per network it is on.
One instance answers on a port, so the address carries no instance ID.

| Method | Path | What it answers |
|--------|------|-----------------|
| `POST` | `/api/control` | Runs a command — the rest of this page |
| `GET` | `/api/screen` | A PNG of what the machine looks like right now, virtual cursor included — or something cheaper, on request |
| `GET` | `/api/status` | What is running here, as JSON — the same facts `pob status` prints |
| `POST` | `/api/menu/<action>` | Presses a toolbar button — `lock`, `record`, `execute`, `screenshot`, … — flipping a toggle, or setting it with a body of `{"on": true}`. Answers with the toolbar's state |
| `GET` | `/api/files?path=…` | Lists one of the instance's folders, for the menu page's file buttons |
| `GET`, `PUT` | `/api/file?path=…` | Reads `settings.json`, `app.log` or a file under the instance, or replaces it — see [Web UI](#Pob:Web_UI) |

The pages a person opens are beside it, outside `/api` — `/` (the index),
`/control`, `/view` and `/menu`; see [Web UI](#Pob:Web_UI). Anything else
is a 404, and the wrong method on an address is a 405: a command sent
anywhere but `/api/control` does nothing.

The frame is a plain image, so watching the machine needs no more than an
`<img>` — or a shell:

```
curl -o now.png http://192.168.1.40:8033/api/screen
```


Asking for a cheaper frame
--------------------------

A plain `GET /api/screen` is a full-size PNG, which is the right frame to read: it is
what the agent works from, and lossless is the only honest way to hand
something the text on a screen. It is also the most expensive frame the
machine can make — the slowest to encode by an order of magnitude, and the
biggest to send.

Watching wants the opposite trade, and three query parameters make it:

| Parameter | Means | Default |
|-----------|-------|---------|
| `format` | `png` or `jpeg` | `png` |
| `w` | Shrink to at most this many pixels across, keeping its shape. Only ever shrinks | full size |
| `q` | JPEG quality, 1–100 | `70` |

```
curl -o now.jpg 'http://192.168.1.40:8033/api/screen?format=jpeg&w=1280&q=70'
```

On a 2430×1584 window that is 58 KB against 329 KB, and about 50 ms against
440 — which is the difference between two frames a second and twenty. The
[view page](#Pob:Web_UI) asks for exactly this, sized to the box it is
about to draw the frame in.

A shrunk frame is no longer in screenshot pixels, so it cannot be clicked on
as it stands. Every frame carries the size it would have been:

```
X-Pob-Source-Width: 2430
X-Pob-Source-Height: 1584
```

Scale a point on the picture by `source ÷ picture` and it is back in the space
`MOVE_TO` takes. Without that step every click lands short by exactly however
much the frame was shrunk.

It is sent `Cache-Control: no-store`: a cached frame is a moment that has
already passed.

The port is yours to set: `server_port` in `settings.json`, or `POB_SERVER_PORT`
in the environment. It is the same on every machine unless someone changes it,
so the address can be typed from memory.


Commands
--------

The commands are the pico-hid board's, body for body and at the same path — a
client of the board needs only its address changed. One command per request body:

| Command | Form | Description |
|---------|------|-------------|
| `typing` | `typing=<text>` | Type `<text>` at the current keyboard focus |
| `keycode` | `keycode=<chord>` | Press keys. `,` separates keys pressed in turn, `+` joins keys held together — `CTRL+c,CTRL+v`. Uses the HID names in [Key names](#Pob:Keys) |
| `mouse` | `mouse=ACTION(x,y)` | Pointer action: `MOVE`, `MOVE_TO`, `CLICK`, `RIGHT_CLICK`, `DOUBLE_CLICK`, `PRESS`, `RELEASE`, `SCROLL`; and `DRAG(dx,dy,hold?,stay?)`, `DRAG_TO(x,y,hold?,stay?)` |
| `drag` | `drag=x,y,t;x,y,t;…` | A whole drag, replayed as it was made. Each point is absolute, in screenshot pixels, with the milliseconds since the press |
| `consumer` | `consumer=<usage>` | Media and brightness keys. Accepted and ignored — the shells post plain key events and have nowhere to put a consumer-control usage |

`MOVE` is a delta, the way a mouse sends one. **`MOVE_TO` is absolute**, in
screenshot pixels — the same coordinates the [MCP tools](#Pob:MCP) use, and
the ones a click on the [view page](#Pob:Web_UI) reads straight off the
picture. A pico-hid board takes it too, in its screen's pixels, once it is set
up for it (`MOUSE_ABSOLUTE=1` and the screen size); see [IO](#Pob:IO).

Everything else acts wherever the cursor already is, so a click somewhere
specific is two commands:

```
curl -X POST --data 'mouse=MOVE_TO(640,400)' http://192.168.1.40:8033/api/control
curl -X POST --data 'mouse=CLICK(0,0)'       http://192.168.1.40:8033/api/control
```

A drag is the same idea with `PRESS` and `RELEASE` around it: press where it
starts, move to where it ends, release. Nothing is pressed until the release
arrives; Pob then replays the whole of it — every position the cursor was moved
to in between, each at the time its command arrived, so the replay takes as
long as the drag did and rests wherever it rested. A press released where it
went down is a click, unless it was held 300 ms or more: then it is a press
held that long.

**`DRAG` and `DRAG_TO` send a drag in one command**, with how long to wait at
each end rather than every point of the way:

```
curl -X POST --data 'mouse=DRAG_TO(640,400,500,0)' http://192.168.1.40:8033/api/control
curl -X POST --data 'mouse=DRAG(200,0)'            http://192.168.1.40:8033/api/control
```

The button goes down where the cursor is and is held for `hold` milliseconds,
the cursor goes by `(dx,dy)` — or to `(x,y)` — in a third of a second, rests
there for `stay` milliseconds, and the button comes up. `hold` and `stay` may be
left off, 200 and 0, and `stay` on its own. A pico-hid board takes the same two
and times them on the board — firmware that does says `"drag": true` in its
`/api/status`. The hold is what an app that takes a drag over itself — Chrome's
tab strip, a web page's drag-and-drop — tells a drag from a click by; see
[Hold and stay](/pob/macropsl/docs#Functions:drag()).

**`drag` sends one whole**, path and timing together:

```
curl -X POST --data 'drag=200,300,0;200,300,400;420,310,900;640,400,1300;640,400,1800' \
     http://192.168.1.40:8033/api/control
```

The button goes down at the first point and comes up at the last, and every
point in between is reached at its own time — here a 400 ms hold before
setting off and half a second over the drop target before letting go. Nothing
happens on the machine until the command arrives, and the reply comes once the
drag has been played out. It is what the [view page](#Pob:Web_UI) sends:
over a slow link a drag fed through a move at a time stutters, and the things
that only answer to a held or an unhurried drag — a file, a tab, a drop zone
on a web page — never see one in a fixed-length swipe. At least two points, at
most a minute.

An optional `seq=<token>&` prefix makes a retry safe to send twice:

```
curl -X POST --data 'seq=42&typing=hello' http://192.168.1.40:8033/api/control
```


Reach
-----

**The server listens on every network interface**, so anyone on the same
network who knows the address can move this machine's pointer and type on it.
That is the point of it — but it is also why `"server": false` in
`settings.json` turns it off.


See also
--------

- [Pob Server](#Pob:Server) — what serves these commands
- [Web UI](#Pob:Web_UI) — the page that sends them
- [Pob Keyboard](#Pob:Keyboard) — a desktop client for this API
- [Key names](#Pob:Keys) — what `keycode` accepts
- [MCP Server](#Pob:MCP) — the same actions as MCP tools
- [Control API](#Pob:Control_API) — the other API: driving the app itself
