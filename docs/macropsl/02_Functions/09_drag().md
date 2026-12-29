
drag()
======

`drag(dx, dy)` drags from the cursor by a relative offset. The cursor ends at the new position.

```
drag(-775, -615)
```

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| `drag(dx, dy, hold?, stay?)` | numbers, then up to two times | Drag from the cursor by `(dx, dy)` |

It is the relative one of a pair: [`dragTo()`](#Functions:dragTo()) drags to an absolute position
instead, and takes the same two times.


Hold and stay
-------------

A drag is pressed where the cursor is, held there for `hold`, moved across to where it ends in a
third of a second, rested there for `stay`, and let go. Both are times, and both may be left off:
`hold` is `200ms` and `stay` is none unless the statement says otherwise, and `stay` may be left
off on its own.

```
drag(400, 0)                 // held 200ms, let go on arrival
dragTo(640, 400, 500ms)      // held half a second, let go on arrival
dragTo(640, 400, 0ms, 1s)    // straight off, and a second over the drop
```

The hold is what an app tells a drag from a click by. Most windows' titlebars are moved by the
system itself and would take a drag without one, but an app that draws its own — Chrome's tab strip
is its titlebar — and every drag-and-drop in a web page have to hear about the press and decide it
is a drag before the system's drag starts. One that has moved off before they have decided is no
drag at all. Lengthen `hold` for those; give a `stay` to a drop target that opens or highlights only
once something has been held over it.

A recorded drag keeps the person's waits: how long the button was held before the pointer moved
off, and how long it rested before it was let go, to the nearest 10ms — `drag(300, 0, 450ms,
120ms)`. The hold is never written shorter than `200ms`, which a quick grab would only make less
likely to land on replay, and a drag that comes to `200ms` and none is written bare. Through a
pico-hid board the board itself times both waits, so the network between cannot shorten them.


See also
--------

- [dragTo()](#Functions:dragTo()) — the same drag to an absolute position
- [Calls](#Syntax:Calls) — how a time is written, and relative and absolute positions
- [How it runs](#Syntax:How_it_runs) — the origin, the edges of the window, and the delay between statements
- [MCP Server](/pob/docs#Pob:MCP) — the same action as an MCP tool
