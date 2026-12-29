
Pob on a Raspberry Pi
=====================

Pob runs on Raspberry Pi OS as the Linux shell does anywhere, from the arm64
zip or from the source tree (see [Development](#Pob:Development)). What is
particular to a Pi is the desktop it boots into: out of the box that desktop is
one Pob cannot drive, and the one it can drive starts without the piece that
makes the window transparent. Both are settings, and both are changed once.

Worked through on a Pi 5 running Raspberry Pi OS with labwc.


The desktop has to be X11
-------------------------

Raspberry Pi OS starts a Wayland desktop (labwc). Pob is an X11 application:
under Wayland it runs through XWayland, an X server that holds only the X11
applications and none of the screen. What that looks like:

- The virtual cursor moves, and clicks do nothing. A click Pob synthesises
  reaches X11 windows only, and the desktop's own windows are not X11.
- A screenshot fails. The [Web UI](#Pob:Web_UI)'s view page asks for one as
  soon as it opens, so that page shows nothing.

Pob says so at launch — a dialog titled "Pob cannot control this desktop" —
and `~/.pob/app.log` has the same line. Running Pob as root changes none of it.

Switch the desktop to X11:

```
sudo raspi-config
```

Advanced Options → Wayland → X11, then reboot. The session that comes up is
Xorg with openbox, and Pob clicks and captures in it as it does on any X11
desktop.


The compositor
--------------

In the X11 session the window comes up black, with a line across it:

```
No compositor — transparency unavailable (run: xcompmgr, or: picom --backend xrender -b)
```

The overlay is a transparent window, and on X11 transparency is the work of a
compositor. Raspberry Pi OS does start one — `/etc/xdg/autostart/xcompmgr.desktop`
runs `xcompmgr -aR` — but `-a` is xcompmgr's automatic mode, which draws every
window opaque and does not announce itself as a compositor, so a transparent
window has nothing to be transparent through.

Run it without `-a` instead:

```
pkill xcompmgr; xcompmgr &
```

Pob watches for a compositor arriving, so a window that is already open turns
transparent where it stands; if one does not, start Pob again.

To have it that way at every login, put a copy of the autostart entry in your
own configuration, where it takes the place of the system's:

```
mkdir -p ~/.config/autostart
sed 's/^Exec=.*/Exec=xcompmgr/' /etc/xdg/autostart/xcompmgr.desktop > ~/.config/autostart/xcompmgr.desktop
```

xcompmgr composites in software. Should dragging windows smear or lag, picom is
the alternative — `sudo apt install picom`, and `Exec=picom --backend xrender -b`
in the file above. It has not been tried on the Pi this page was written on.


Seeing the Pi's screen from somewhere else
------------------------------------------

Raspberry Pi Connect shares the screen of a Wayland desktop only. Once the Pi
is on X11 its remote shell still works and its screen sharing does not;
`rpi-connect doctor` reports it as

```
✗ Wayland compositor available - Screen sharing is unavailable unless an
  active, supported Wayland desktop session is found for your user
```

So on one Pi it is Pob or Connect's screen sharing, not both. On X11 there are
two other ways to the screen:

- Pob's own pages. Every instance runs the [Pob server](#Pob:Server), and its
  [Web UI](#Pob:Web_UI) shows what the window frames and takes clicks and keys
  for it — from another machine on the same network.

- VNC, for the whole desktop. RealVNC Server is installed with Raspberry Pi OS
  and is off until asked for:

  ```
  sudo raspi-config
  ```

  Interface Options → VNC. It listens on port 5900. Connect with RealVNC Viewer
  to `<hostname>.local` or the Pi's address, and sign in with the Pi's own user
  name and password. The Screen Sharing built into macOS cannot connect as the
  server is set up by default: RealVNC uses its own encryption and the system's
  accounts, and Apple's client speaks neither — unless the server's
  authentication is changed to "VNC password" in its options.

Either way this is the local network. From outside it takes RealVNC's cloud
connection, signed in to on the server, or a tunnel of your own.
