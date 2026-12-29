
sleep()
=======

`sleep(time)` pauses the run.

```
sleep(250ms)
sleep(3s)
sleep(10m)
sleep(10h5m)
```

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| `sleep(time)` | one time | Pause for that long |

It is the only call that takes a time. A time is a number with its unit on the end — `ms`, `s`, `m`
or `h` — with no quotes and no space in the middle, and the unit is never left off: `sleep(500)` and
`sleep("10m")` are both refused before the run. See [Calls](#Syntax:Calls) for how times are
written.

Between one call and the next Pob already waits `macro_default_delay`; a `sleep()` is for a UI that
needs longer. Stop halts the run during a `sleep()` rather than after it.


See also
--------

- [How it runs](#Syntax:How_it_runs) — the origin, the edges of the window, and the delay between statements
- [Settings](/pob/docs#Pob:Settings) — `macro_default_delay`
- [When something is wrong](#Syntax:When_something_is_wrong) — a time the check refuses
- [Calls](#Syntax:Calls) — how a call and its values are written, and every other function
