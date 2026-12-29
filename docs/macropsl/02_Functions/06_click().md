
click()
=======

`click()` left-clicks where the cursor is. Written with a target it goes to that absolute position
and clicks there.

```
moveTo(398, 915)
click()

click(398, 915)     // the same two things, one statement
```

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| `click(x?, y?)` | numbers, both or none | Left-click at the cursor, or at `(x, y)` |

The target is measured from the top-left corner of the screenshot, like
[`moveTo()`](#Functions:moveTo()). The cursor is left where the click was, so
`click(398, 915)` followed by `move(0, -40)` moves forty pixels up from the click.


See also
--------

- [rightClick()](#Functions:rightClick()) and [doubleClick()](#Functions:doubleClick()) — the other two clicks, written the same two ways
- [Calls](#Syntax:Calls) — relative and absolute positions
- [AI slot](#Syntax:AI_slot) — writing a prompt where an argument goes
- [MCP Server](/pob/docs#Pob:MCP) — the same action as an MCP tool
