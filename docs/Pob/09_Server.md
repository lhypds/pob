
Pob Server
==========

Every instance runs a server, started with it — and since a machine runs one
instance, a machine has one address:

```
http://192.168.1.40:8033/pb-a703
```

The instance ID is the one in the toolbar, and since a machine keeps it for
good the address is worth writing down.

`http://192.168.1.40:8033/`, the same address without the instance, opens the
index: what is running here, and this address to go on with. That is what `pob
status` prints — one line per network the machine is on — and what clicking the
instance badge in the toolbar copies. It is the one to hand to a phone, since
everything else is a click away from it.

The port is yours to set: `server_port` in `settings.json`, or
`POB_SERVER_PORT` in the environment. It is the same on every machine unless
someone changes it, so the address can be typed from memory.

**Every instance gets its own ports.** Each instance takes a pair — its
[MCP server](08_MCP.md) and this server — and the next instance on the machine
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

The address that names the instance **is** the machine, and the method says
what you want of it:

- **POST** — a command, as `text/plain`, which makes driving the machine
  scriptable:

```
curl -X POST --data 'typing=hello'      http://192.168.1.40:8033/pb-a703/
curl -X POST --data 'mouse=CLICK(0,0)'  http://192.168.1.40:8033/pb-a703/
```

- **GET** — a PNG of what the machine looks like right now, cursor included:

```
curl -o now.png                         http://192.168.1.40:8033/pb-a703/
```

  A full-size PNG is the frame to *read* and the most expensive one to make.
  For watching, `?format=jpeg&w=1280&q=70` asks for a JPEG no wider than
  1280 px — around a fifth of the bytes and an eighth of the time, which is
  what makes a watchable frame rate possible. See
  [Operation API](10_Operation%20API.md#asking-for-a-cheaper-frame).

Five pages sit around it, all part of the [Web UI](12_Web%20UI.md):

- **`/`** — the index. What is running here — instance, root, psl, session,
  MCP, server — and the machine's own address to go on with. The bare root is
  deliberately *not* the machine: the shortest address on the network should
  not answer with a picture of someone's screen.
- **`/pb-a703/control`** — the remote control page for a phone or any other
  browser on the network: text field, keyboard mirror, trackpad.
- **`/pb-a703/view`** — the frame above, refetched at a rate you can set, with
  a text field under it. Clicking on the picture clicks on the machine.
- **`/pb-a703/menu`** — the toolbar, every button of it, as a page. A `POST`
  to `/pb-a703/menu/<action>` presses one — `lock`, `record`, `execute`,
  `screenshot`, `fullscreen`, … — and answers with the toolbar's state.
- **`/pb-a703/io`** — where the frame comes from and the clicks go: this
  window, another Pob, or a camera and a pico-hid board, with the camera's
  calibration — see [IO](18_IO.md). `/pb-a703/io/config` is the setting as
  JSON, read with a `GET` and written with a `POST`.

`/pb-a703/live.ts` is the live video stream — MPEG-TS for VLC and other
players — while the toolbar's [Stream](17_Stream.md) button has it on, and a
503 while it is off.

`/status` answers with the index page's own facts as JSON, for anything that
would rather read them than look at them — with the toolbar's state as `ui`
and the IO's as `io`.

Since each server fronts one instance, the pages answer without the instance in the path
as well: `http://192.168.1.40:8033/control` reaches the same page. So does a
command POSTed to the bare root — that is a client that already has the
address, and it has always worked.

The address is also what another Pob is pointed at to drive this machine as
its own — the Pob mode of [IO](18_IO.md), which reads the frame with the `GET`
and sends every click with the `POST`.

The protocol is the pico-hid board's, so its clients work against Pob
unchanged. The full command grammar is in
**[Operation API](10_Operation%20API.md)**.


See also
--------

- [Operation API](10_Operation%20API.md) — the command grammar
- [Web UI](12_Web%20UI.md) — the pages this server hosts
- [Pob Keyboard](13_Keyboard.md) — a desktop client for the same API
- [Settings](06_Settings.md) — `server` and `server_port`
