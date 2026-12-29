
moveTo()
========

`moveTo(x, y)` puts the cursor at an absolute position, measured from the top-left corner of the
screenshot. It takes no notice of where the cursor was.

```
moveTo(398, 915)
click()
```

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| `moveTo(x, y)` | numbers | Put the cursor at `(x, y)` in screenshot pixels |

It is the absolute one of a pair: [`move()`](#Functions:move()) takes an offset from the cursor
instead. `moveTo` is the one to reach for when writing a macro by hand, and when an
[AI slot](#Syntax:AI_slot) fills in the numbers: a model looking at a screenshot can read a position
off it directly. A position past an edge of the Pob window stops at the edge, and the log says where
the cursor actually ended up.


See also
--------

- [move()](#Functions:move()) — the same move by a relative offset
- [click()](#Functions:click()) — `click(x, y)` is a `moveTo` and a `click` in one statement
- [Calls](#Syntax:Calls) — relative and absolute, and which to reach for
- [How it runs](#Syntax:How_it_runs) — the origin, the edges of the window, and the delay between statements
