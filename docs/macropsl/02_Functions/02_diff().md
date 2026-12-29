diff()
======

`diff` measures how different two things are and hands back a percentage, `0` to `100`. It is the one
call with an answer, and the answer is read by writing it in a condition against a number:

```
takeScreenshot()
click(398, 915)
sleep(2s)
if (diff() > 5) {
    notify("gift", "the page changed")
}
```

Nothing is asked of a model. The number is worked out on this machine, it is the same number every
time it is asked about the same thing, and it costs a screen capture or nothing at all — which is
what a threshold needs, and what an [AI slot](#Syntax:AI_slot) asked "has much changed?" does not
give. A macro with a `diff` and no slot in it is a [`.macro`](#Syntax:src) that runs without psl.

It compares one of two things, and the arguments say which.


The screen
----------

`diff()` — no arguments — is the screen as it is now against the picture the last
[`takeScreenshot()`](#Functions:takeScreenshot()) of this run took: the pixels that differ, as a percentage of all of
them.

```
takeScreenshot()                  // the whole content area
takeScreenshot(900, 20, 60, 60)   // or one region of it
```

A `takeScreenshot` written with a region is compared with that region and nothing else, so a badge
in a corner is `100` when it changes rather than a fraction of a percent of the screen it sits on.
The picture is the run's, not the file's: one taken in a macro is the one a `diff()` compares with
in a file it [`call`](#Functions:call())s. Each `takeScreenshot` replaces the one before it.

A pixel differs when any of its channels has moved by more than 8 steps in 255 — the rule a
[`once`](#Syntax:once_blocks) watches the screen by — so antialiasing drifting a step either way is
`0`. The cursor is left out of both pictures: it is the one thing on screen a macro is sure to have
moved, and `diff() > 0` would otherwise always hold. A picture of another size — the window was
resized in between — is `100`.

With no `takeScreenshot()` above it there is nothing to hold the screen against. That is not a
`false`: the log says so and the block is skipped — with its `else`, the way a condition that could
not be read always is.


Text
----

`diff("one", "other")` — two strings — is how different the two texts are: the fewest characters
that have to be inserted, deleted or replaced to turn one into the other, as a percentage of the
longer one's length. The same text twice is `0`; `"abcd"` and `"abcx"` are `25`.

Either string can be a slot, which is how text gets read off the screen:

```
if (diff("Total: 42", :: the total line, exactly as shown ::) > 0) {
    notify("gift", "the total changed")
}
```

The slot is an argument here and not the condition, so it is answered with the text and Pob does the
comparing.


The comparison
--------------

`diff(…)`, one of `>` `>=` `<` `<=` `==` `!=`, and a number — written with a `%` or without one, so
`diff() > 5` and `diff() > 5%` are the same condition. It goes wherever a condition goes:

```
if (diff() > 5) {
loop (diff() < 1, 20) {       // while the screen has not moved, at most 20 passes
once (diff() > 30) {          // asked each time the screen changes
```

A threshold is found by measuring first. `diff` written on a line of its own does nothing but say
what it measured, in the log:

```
Macro diff — pixels different from the last takeScreenshot(): 3.2%
```


See also
--------

- [if blocks](#Syntax:if_blocks), [loop blocks](#Syntax:loop_blocks), [once blocks](#Syntax:once_blocks) — where a condition goes
- [takeScreenshot()](#Functions:takeScreenshot()) — the picture a `diff()` compares the screen with
- [Calls](#Syntax:Calls) — every other statement
- [notify()](#Functions:notify()) — what a macro that noticed a difference usually does
