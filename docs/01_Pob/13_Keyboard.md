
Pob Keyboard
============

A desktop client for the same API: a full-size 104-key board and a trackpad in
one window, for driving a machine running Pob from another computer.

```
./keyboard.sh
./keyboard.sh -url http://192.168.1.40:8033
```

With no address it opens Settings… straight away, laid out as the address
itself — machine and port — and remembered between runs. Pasting the address
`pob status` prints into the first field fills both.

Keys pressed on your real keyboard are forwarded too while the window has
focus, and light up the matching keycap. Modifier keys latch — click once for
the next key only, twice to lock — so a shortcut can be built without holding
anything down. The **Target** setting (Windows / macOS) doesn't change what
gets sent, only how the keys either side of the space bar are labelled and
ordered.

It is the pico-hid board's keyboard client pointed at Pob instead: the same
board, the same trackpad, the same commands — sent to Pob's `/api/control`.

Building it needs a C compiler (the UI draws through OpenGL): `xcode-select
--install` on macOS, `sudo apt install gcc libgl1-mesa-dev xorg-dev` on
Debian/Ubuntu. It is its own Go module in `keyboard/`, not built by the root
scripts.


See also
--------

- [Pob Server](#Pob:Server) — what it talks to, and the address to give it
- [Operation API](#Pob:Operation_API) — the protocol it speaks
- [Key names](#Pob:Keys) — what the keys resolve to
- [Web UI](#Pob:Web_UI) — the same thing in a browser
