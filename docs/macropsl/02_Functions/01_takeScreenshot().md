
takeScreenshot()
================

`takeScreenshot()` captures a screenshot into the session's `screenshots/`:

```
takeScreenshot()                  // the whole content area
takeScreenshot(900, 20, 60, 60)   // or one region of it
```

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| `takeScreenshot(x?, y?, w?, h?)` | numbers, all four or none | Capture a screenshot. With all four, crop to that region |

It is also the picture a [`diff()`](#Functions:diff()) under it compares the screen with. One written
with a region is compared with that region and nothing else, and each `takeScreenshot` replaces the
one before it.


See also
--------

- [diff()](#Functions:diff()) — measuring how much the screen changed since this picture
- [Logs](/pob/docs#Pob:Logs) — the session, and its `screenshots/`
- [MCP Server](/pob/docs#Pob:MCP) — the same action as an MCP tool
- [Calls](#Syntax:Calls) — how a call and its values are written, and every other function
