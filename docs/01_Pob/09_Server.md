
Pob Server
==========

Every instance runs a server, started with it — and since a machine runs one
instance, a machine has one address:

```
http://192.168.1.40:8033
```

That is the whole of it: one instance answers on a port, so nothing in the
path has to say which. Opening it gives the index: what is running here, and
where to go on. It is what `pob status` prints — one line per network the
machine is on — and what clicking the instance badge in the toolbar copies. It
is the one to hand to a phone, since everything else is a click away from it.

The port is yours to set: `server_port` in `settings.json`, or
`POB_SERVER_PORT` in the environment. It is the same on every machine unless
someone changes it, so the address can be typed from memory.

**Every instance gets its own ports.** Each instance takes a pair — its
[MCP server](#Pob:MCP) and this server — and the next instance on the machine
takes the pair two above:

| Instance | MCP    | Pob server |
|----------|--------|------------|
| 1st      | `8032` | `8033`     |
| 2nd      | `8034` | `8035`     |
| 3rd      | `8036` | `8037`     |

An instance takes the lowest pair whose ports are both free, so a pair freed by
a closed instance goes to the next one to start. `pob status` and the instance
badge always give the ports that instance actually got.

**The server listens on every network interface**, so anyone on the same
network who knows the address can move this machine's pointer and type on it.
That is the point of it — but it is also why `"server": false` in
`settings.json` turns it off.


What it serves
--------------

Two kinds of thing, told apart by the address: what a program calls is under
`/api`, and what a person opens is at the top.

| Method | Path | What it is |
|--------|------|------------|
| `GET` | `/api/screen` | A PNG of what the machine looks like right now, cursor included |
| `POST` | `/api/control` | One command, as `text/plain` — typing, keycode, mouse |
| `GET` | `/api/status` | The instance's state, as JSON |
| `POST` | `/api/menu/<action>` | Presses a toolbar button |
| `GET` | `/api/files?path=…` | Lists one of the instance's folders |
| `GET`, `PUT` | `/api/file?path=…` | Reads one of its files, or replaces it — see [Web UI](#Pob:Web_UI) |

```
curl -o now.png                         http://192.168.1.40:8033/api/screen
curl -X POST --data 'typing=hello'      http://192.168.1.40:8033/api/control
curl -X POST --data 'mouse=CLICK(0,0)'  http://192.168.1.40:8033/api/control
curl                                    http://192.168.1.40:8033/api/status
```

A full-size PNG is the frame to *read* and the most expensive one to make. For
watching, `/api/screen?format=jpeg&w=1280&q=70` asks for a JPEG no wider than
1280 px — around a fifth of the bytes and an eighth of the time, which is what
makes a watchable frame rate possible. See
[Operation API](#Pob:Operation_API).

`/api/status` carries the index page's own facts — instance, root, psl,
session, MCP, server — with the toolbar's state as `ui` and the IO's as `io`.

Four pages sit beside it, all part of the [Web UI](#Pob:Web_UI):

- **`/`** — the index. What is running here, and links to the rest. The root is
  deliberately a page and not the picture: the shortest address on the network
  should not answer with someone's screen.
- **`/control`** — the remote control page for a phone or any other browser on
  the network: text field, keyboard mirror, trackpad.
- **`/view`** — the screen, refetched at a set rate, with a text field under
  it. Clicking on the picture clicks on the machine.
- **`/menu`** — the toolbar, every button of it, as a page. Each button is a
  `POST` to `/api/menu/<action>` — `lock`, `record`, `execute`, `screenshot`,
  `fullscreen`, … — which answers with the toolbar's state.

`/live.ts` is the live video stream — MPEG-TS for VLC and other players —
while the toolbar's [Stream](#Pob:Stream) button has it on, and a 503 while
it is off.

Anything else is a 404, and so is a method an address does not take: a command
is only ever a `POST` to `/api/control`.

The address is also what another Pob is pointed at to drive this machine as
its own — the Pob mode of [IO](#Pob:IO), which reads the frame from
`/api/screen` and sends every click to `/api/control`.

The commands are the pico-hid board's, body for body. The full grammar is in
**[Operation API](#Pob:Operation_API)**.


See also
--------

- [Operation API](#Pob:Operation_API) — the command grammar
- [Web UI](#Pob:Web_UI) — the pages this server hosts
- [Pob Keyboard](#Pob:Keyboard) — a desktop client for the same API
- [Settings](#Pob:Settings) — `server` and `server_port`
