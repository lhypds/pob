Lock
====

Several instances can run on one machine — `pob new`, then launch both — and
each has its own window, its own virtual cursor and its own ports. What they do
not each have is a pointer: a click is posted through the machine's one real
pointer, and a keystroke goes to whatever has the machine's one keyboard focus.
Two instances operating at once would click into each other's drags and type
into each other's windows.

So one operates at a time, and the rest wait their turn. What decides whose turn
it is is a lock file:

```
~/.pob/lock
```

It is the machine's, so it sits in `~/.pob` whatever root an instance was
started with. It exists for as long as the lock is held, and says who holds it:

```
{"instance":"pb-1a2b","pid":4242,"kind":"macro","since":1798323808}
```

An instance that wants the lock and finds it taken looks again a second later,
and goes on looking until it is free. A lock whose holder is no longer running
— killed, crashed — is taken over rather than waited on.

`pob status` says where an instance stands: `Lock: free`, `held by this
instance`, or who has it. `/api/status` carries the same as `lock`.


A macro
-------

A macro takes the lock before its first statement and keeps it to its last.
Start a second instance's macro while the first is running and it waits — the
window shows it as running, which leaves Stop there to call the wait off — and
runs when the first has finished. `instance.log` records the wait as
`MACRO WAITING` and `MACRO WAIT END`.


MCP, the CLI and the Pob server
-------------------------------

Anything else that operates the machine takes the lock as a lease: taken before
an operation, renewed by each one after it, and given up once nothing has asked
for `operation_lease` seconds (10 by default — see [Settings](06_Settings.md)).
That is what keeps a client's click and the typing that follows it together
without the client having to say where its work begins and ends. Looking renews
a lease too: a screenshot between two clicks is the middle of something.

- An [MCP](08_MCP.md) tool that acts, and the `pob` command that is the same
  tool (`pob click`, `pob type`, …), waits up to 30 seconds for a lock that is
  taken, then answers with an error naming whoever has it.
- A command to the [Pob server](09_Server.md) — a phone, Pob Keyboard — does
  not wait: it is dropped, and the instance's log says why.

Looking is never locked. `take_screenshot`, `pob view` and the view pages work
whoever is operating.

An instance whose [IO](18_IO.md) points at another machine is not operating this
one, and neither takes this machine's lock nor waits for it.


The person at the machine
-------------------------

They come before every instance. Each shell watches for input Pob did not post
— a mouse button, a key, a turn of the wheel; moving the pointer alone does not
count — and on it:

- a macro that is operating the machine is **stopped**, the same as pressing
  Stop;
- a lease that was out is dropped;
- nothing takes the lock until the mouse and keyboard have been left alone for
  `user_idle` seconds (3 by default). The moment is written to
  `~/.pob/lock.user`, so every instance on the machine honours it, whichever
  one saw it.

A macro that was waiting its turn goes on waiting, and starts once the machine
has been left alone.

What Pob itself posts is told apart from a person's hand by where it came from:
on macOS a posted event names the process that posted it, on Linux it arrives
from the X server's XTEST devices, on Windows it is marked as injected. That
covers every instance on the machine, not only the one looking.

On macOS, pressing Pob's own toolbar is not seen as input — the Play button
starts a macro at once. On Linux and Windows it is, so a macro started from the
toolbar waits out `user_idle` first; the press that starts a macro never stops
that macro.


See also
--------

- [Settings](06_Settings.md) — `user_idle` and `operation_lease`
- [MCP Server](08_MCP.md) — the tools that take the lock
- [Logs](05_Logs.md) — `instance.log`, where a wait is recorded
- [Pob Server](09_Server.md) — every instance's own ports
