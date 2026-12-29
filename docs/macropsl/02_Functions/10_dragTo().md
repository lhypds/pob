
dragTo()
========

`dragTo(x, y)` drags from the cursor to an absolute position, measured from the top-left corner of
the screenshot. The cursor ends there.

```
dragTo(640, 400)
dragTo(640, 400, 500ms)      // held half a second, let go on arrival
dragTo(640, 400, 0ms, 1s)    // straight off, and a second over the drop
```

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| `dragTo(x, y, hold?, stay?)` | numbers, then up to two times | Drag from the cursor to `(x, y)` |

It is the absolute one of a pair: [`drag()`](#Functions:drag()) drags by an offset from the cursor
instead. `hold` and `stay` are the same two times for both, and
[drag()](#Functions:drag()) is where they are described.


See also
--------

- [drag()](#Functions:drag()) — the relative drag, and what `hold` and `stay` are for
- [Calls](#Syntax:Calls) — how a time is written, and relative and absolute positions
- [MCP Server](/pob/docs#Pob:MCP) — the same action as an MCP tool
