
resetCursor()
=============

`resetCursor()` sends the cursor back to the origin it starts at. By default that is (20, 20).

```
resetCursor()
move(398, 915)
click()
```

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| `resetCursor()` | — | Send the cursor back to the origin |

A replay resets the cursor there before its first statement, and every [`move()`](#Functions:move())
and [`drag()`](#Functions:drag()) is relative to where the cursor already is. That is why a
`resetCursor()` is recorded when something sent the cursor home mid-sequence: skip the jump back and
every move after it starts from the wrong place.


See also
--------

- [How it runs](#Syntax:How_it_runs) — the origin, the edges of the window, and the delay between statements
- [src/](#Syntax:src) — the `resetCursor()` a recording writes between old statements and new
- [move()](#Functions:move()) — the relative move it is the starting point of
- [Calls](#Syntax:Calls) — how a call and its values are written, and every other function
