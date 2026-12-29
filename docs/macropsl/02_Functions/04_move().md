
move()
======

`move(dx, dy)` nudges the cursor by a relative pixel offset, measured from wherever the cursor is
now. Positive `dx` is right, positive `dy` is down.

```
move(398, 915)
click()
move(0, -40)        // forty pixels up from there
```

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| `move(dx, dy)` | numbers | Move the cursor by `(dx, dy)` screenshot pixels |

It is the relative one of a pair: [`moveTo()`](#Functions:moveTo()) takes an absolute position
instead. Recording writes `move`, since an offset is what the shells watch happen. The cursor is held
inside the Pob window, so a move that would take it past an edge stops at the edge.


See also
--------

- [moveTo()](#Functions:moveTo()) — the same move to an absolute position
- [Calls](#Syntax:Calls) — relative and absolute, and which to reach for
- [How it runs](#Syntax:How_it_runs) — the origin, the edges of the window, and the delay between statements
- [AI slot](#Syntax:AI_slot) — writing a prompt where an argument goes
