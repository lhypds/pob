
keyPress()
==========

`keyPress(key)` presses a key, with `+`-joined modifiers in front of it.

```
keyPress("return")
keyPress("cmd+v")
keyPress("ctrl+shift+t")
```

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| `keyPress(key)` | one string | Press a key, with its modifiers |

A single character presses the key that produces it on this machine, shift and all: `"*"`, `"="`,
`"+"`. The names a key goes by are listed in [Key names](/pob/docs#Pob:Keys).


See also
--------

- [Key names](/pob/docs#Pob:Keys) — what `keyPress` accepts
- [typeText()](#Functions:typeText()) — typing text rather than pressing a key
- [MCP Server](/pob/docs#Pob:MCP) — the same action as an MCP tool
- [Calls](#Syntax:Calls) — how a call and its values are written, and every other function
