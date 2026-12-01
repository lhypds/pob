Stream
======

The toolbar's Stream button turns what Pob frames into live video that any
number of players can open at once — VLC on another machine, a TV, a second
screen:

```
http://192.168.1.40:8033/pb-a703/live.ts
```

Pressing it copies that address and turns the button red; in VLC it goes in
**Media ▸ Open Network Stream**. A network caching of 300–500 ms keeps the
picture close to live. Press again to stop.

From a terminal:

```
pob stream start    # start it, and print the address
pob stream          # is it streaming, and where?
pob stream stop     # stop it
```

The [index page](12_Web%20UI.md) shows the address while it runs, and
`/status` lists it as `stream`.


What it shows
-------------

The same frame the [view page](12_Web%20UI.md) shows — the content area, with
the virtual cursor drawn in — at a real frame rate instead of a picture
refetched a few times a second. It is made the same way on every platform:

```
Pob's frame (JPEG) ──▶ ffmpeg ──▶ H.264 / MPEG-TS ──▶ every player
```

Every player starts on a keyframe, so it never opens on a smeared picture, and
players can come and go while it runs. One that falls more than half a second
behind skips to the latest frame rather than watching the past at
ever-growing latency — if that keeps happening, the network cannot keep up:
lower `stream_bitrate` or `stream_width`.

The size is fixed when the stream starts. Resizing the window while streaming
scales the picture into that size rather than changing it, since a player
cannot follow a stream whose picture changes size.


What it needs
-------------

- **ffmpeg**, which Pob does not carry: `brew install ffmpeg`,
  `sudo apt install ffmpeg`, or `winget install ffmpeg` (then restart Pob).
  Pob looks on the PATH and where those package managers put it;
  `stream_ffmpeg` names one anywhere else.
- **The [Pob server](09_Server.md)**, which serves it. With `"server": false`
  there is nothing to stream from. It is open to the network on the server's
  terms: anyone who can reach the address can watch.

If either is missing, or ffmpeg stops partway, Pob says why in an alert and
the button goes back to off.


Settings
--------

In [settings.json](06_Settings.md), read each time the stream starts:

| Key | Default | Description |
|-----|---------|-------------|
| `stream_fps` | `30` | Frames per second (`1`–`60`) |
| `stream_width` | `1920` | Widest the picture is sent, in pixels; a smaller frame is never scaled up |
| `stream_crf` | `18` | x264 quality: lower is sharper, higher is fewer bytes (typically `16`–`28`) |
| `stream_bitrate` | `"20M"` | Bitrate ceiling, in ffmpeg's notation — `"8M"` for slow Wi-Fi |
| `stream_ffmpeg` | — | The ffmpeg to run, when it is not found on its own |


See also
--------

- [UI](02_UI.md) — the toolbar the button is on
- [Pob Server](09_Server.md) — where `/live.ts` is served
- [Web UI](12_Web%20UI.md) — the view page, the same frame in a browser
- [CLI](07_CLI.md) — `pob stream`
