
typeText()
==========

`typeText(text)` types text at the current keyboard focus.

```
typeText("Hello")
typeText("say \"hi\"")
typeText(:: a short reply to the message on screen ::)
```

| Statement | Arguments | What it does |
|-----------|-----------|--------------|
| `typeText(text)` | one string | Type the text where the keyboard focus is |

The string is one whole argument, commas and all: `typeText("a, b")` types `a, b`. A backslash
escapes the character after it, which is how a quote gets inside one. See
[Calls](#Syntax:Calls) for how strings are written.


See also
--------

- [keyPress()](#Functions:keyPress()) — pressing a key rather than typing text
- [AI slot](#Syntax:AI_slot) — writing a prompt where an argument goes
- [MCP Server](/pob/docs#Pob:MCP) — the same action as an MCP tool
- [Calls](#Syntax:Calls) — how a call and its values are written, and every other function
