
Operation API
=============

The API that *operates* the machine — pointer, keys, text. The [Pob
server](09_Server.md) takes its commands as `text/plain` POSTs, which is what the
[Web UI](12_Web%20UI.md) sends and what makes the same thing scriptable — anything
that can send an HTTP request can move the pointer and type on the machine.

(The other one is the [Control API](11_Control%20API.md), which drives the *app* —
replay a macro, stop a session — and is the `pob` CLI's private channel.)

```
curl -X POST --data 'typing=hello'          http://192.168.1.40:8033/pb-a703/
curl -X POST --data 'keycode=CTRL+c,CTRL+v' http://192.168.1.40:8033/pb-a703/
curl -X POST --data 'mouse=MOVE(40,10)'     http://192.168.1.40:8033/pb-a703/
curl -X POST --data 'mouse=CLICK(0,0)'      http://192.168.1.40:8033/pb-a703/
```


Endpoint
--------

```
http://<host>:<server_port>/<instance-id>/
```

`pob status` prints the machine's bare address — one line per network it is on
— and its instance ID on the line above. The ID is the one in the toolbar, and
since a machine keeps it for good the address is worth writing down.

The bare root works for commands too — there is one instance to reach, so a
POST to `http://192.168.1.40:8033/` lands the same way. It is served where it
lands, never redirected, since most HTTP clients would turn a redirected POST
into a GET and lose the keystroke.

That address is the machine itself, so the method says what you want of it:

| Method | Path | What it answers |
|--------|------|-----------------|
| `POST` | `/<instance-id>/` | Runs a command — the rest of this page |
| `GET` | `/<instance-id>/` | A PNG of what the machine looks like right now, virtual cursor included — or something cheaper, on request |
| `GET` | `/<instance-id>/control` | The [Web UI](12_Web%20UI.md) control page — text field, keyboard mirror, trackpad |
| `GET` | `/<instance-id>/view` | The [Web UI](12_Web%20UI.md) view page, which refetches that frame on a clock you can set |
| `GET` | `/<instance-id>/menu` | The [Web UI](12_Web%20UI.md#menu) menu page: the toolbar, every button of it |
| `POST` | `/<instance-id>/menu/<action>` | Presses a toolbar button — `lock`, `record`, `execute`, `screenshot`, … — flipping a toggle, or setting it with a body of `{"on": true}`. Answers with the toolbar's state |
| `GET` | `/<instance-id>/io` | The [IO](18_IO.md) page: where the frame comes from and the clicks go |
| `GET`, `POST` | `/<instance-id>/io/config` | That setting as JSON — read, and written. `io/raw`, `io/devices`, `io/detect` and `io/probe` are the page's own helpers, listed in [IO](18_IO.md) |
| `GET` | `/<instance-id>/status` | What is running here, as JSON — the same facts `pob status` prints |
| `GET` | `/<instance-id>/pob.js` | The script both pages drive the machine with |
| `GET` | `/` | The [Web UI](12_Web%20UI.md) index page: those facts, and the address above to go on with |

The pages answer without the instance in the path as well —
`http://192.168.1.40:8033/control` is the same page. A **GET** on the bare root
is the one exception: it is the index, not the machine, so the shortest address
on the network does not answer with a picture of someone's screen. Anything
else under the address is a 404; nothing else is there.

The frame is a plain image, so watching the machine needs no more than an
`<img>` — or a shell:

```
curl -o now.png http://192.168.1.40:8033/pb-a703/
```


Asking for a cheaper frame
--------------------------

That plain `GET` is a full-size PNG, which is the right frame to read: it is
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
curl -o now.jpg 'http://192.168.1.40:8033/pb-a703/?format=jpeg&w=1280&q=70'
```

On a 2430×1584 window that is 58 KB against 329 KB, and about 50 ms against
440 — which is the difference between two frames a second and twenty. The
[view page](12_Web%20UI.md) asks for exactly this, sized to the box it is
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

The protocol is the pico-hid board's, so its clients work against Pob
unchanged. One command per request body:

| Command | Form | Description |
|---------|------|-------------|
| `typing` | `typing=<text>` | Type `<text>` at the current keyboard focus |
| `keycode` | `keycode=<chord>` | Press keys. `,` separates keys pressed in turn, `+` joins keys held together — `CTRL+c,CTRL+v`. Uses the HID names in [Key names](04_Keys.md) |
| `mouse` | `mouse=ACTION(x,y)` | Pointer action: `MOVE`, `MOVE_TO`, `CLICK`, `RIGHT_CLICK`, `DOUBLE_CLICK`, `PRESS`, `RELEASE`, `SCROLL` |
| `drag` | `drag=x,y,t;x,y,t;…` | A whole drag, replayed as it was made. Each point is absolute, in screenshot pixels, with the milliseconds since the press |
| `consumer` | `consumer=<usage>` | Media and brightness keys. Accepted and ignored — the shells post plain key events and have nowhere to put a consumer-control usage |

`MOVE` is a delta, the way the board sends one. **`MOVE_TO` is absolute**, in
screenshot pixels — the same coordinates the [MCP tools](08_MCP.md) use, and
the ones a click on the [view page](12_Web%20UI.md) reads straight off the
picture. It is the one action the board does not have, so nothing that speaks
its protocol will ever send it.

Everything else acts wherever the cursor already is, so a click somewhere
specific is two commands:

```
curl -X POST --data 'mouse=MOVE_TO(640,400)' http://192.168.1.40:8033/pb-a703/
curl -X POST --data 'mouse=CLICK(0,0)'       http://192.168.1.40:8033/pb-a703/
```

A drag is the same idea with `PRESS` and `RELEASE` around it: press where it
starts, move to where it ends, release. Nothing is pressed until the release
arrives; Pob then replays the whole of it — every position the cursor was moved
to in between, each at the time its command arrived, so the replay takes as
long as the drag did and rests wherever it rested. A press released where it
went down is a click, unless it was held 300 ms or more: then it is a press
held that long.

**`drag` sends one whole**, path and timing together:

```
curl -X POST --data 'drag=200,300,0;200,300,400;420,310,900;640,400,1300;640,400,1800' \
     http://192.168.1.40:8033/pb-a703/
```

The button goes down at the first point and comes up at the last, and every
point in between is reached at its own time — here a 400 ms hold before
setting off and half a second over the drop target before letting go. Nothing
happens on the machine until the command arrives, and the reply comes once the
drag has been played out. It is what the [view page](12_Web%20UI.md) sends:
over a slow link a drag fed through a move at a time stutters, and the things
that only answer to a held or an unhurried drag — a file, a tab, a drop zone
on a web page — never see one in a fixed-length swipe. At least two points, at
most a minute.

An optional `seq=<token>&` prefix makes a retry safe to send twice:

```
curl -X POST --data 'seq=42&typing=hello' http://192.168.1.40:8033/pb-a703/
```


Reach
-----

**The server listens on every network interface**, so anyone on the same
network who knows the address can move this machine's pointer and type on it.
That is the point of it — but it is also why `"server": false` in
`settings.json` turns it off.


See also
--------

- [Pob Server](09_Server.md) — what serves these commands
- [Web UI](12_Web%20UI.md) — the page that sends them
- [Pob Keyboard](13_Keyboard.md) — a desktop client for this API
- [Key names](04_Keys.md) — what `keycode` accepts
- [MCP Server](08_MCP.md) — the same actions as MCP tools
- [Control API](11_Control%20API.md) — the other API: driving the app itself
