
Macro PSL
=========

A macro is a sequence of actions Pob plays back — recorded from what you do, or written by hand.
Pob keeps them per instance, in that instance's `src/` folder, and **Prompt Script Language** — PSL —
is what those files are written in. The entry point is `main.macro.psl`. These pages are both: the macro, and the language it is a macro in.

PSL is not Pob's own. It is a language with a compiler of its own — [psl](https://github.com/lhypds/psl)
— and Pob is one program that happens to write in it. The `:: … ::` slots below are filled by running
that compiler, which is where the models and the API keys live. Pob holds none of its own.

The language is small enough that a recording is readable, and readable enough that the recording is
worth editing afterwards. That is the whole point of the pair — you record a macro by doing the
thing once, and what you get back is a program you can open.

The name is what sets PSL apart from a scripting language that only ever does what it is told.
Anywhere a value would go, a statement can hold a prompt instead — `:: … ::`, an AI slot — and what
the AI answers is what that part of the line then says. Written on a line of its own, where a whole
statement would go, what the AI answers is the statements. A macro written in PSL is part instruction
and part question: it repeats what it was given, and asks about what it could not be.

```
move(398, 915)
click()
drag(-775, -615)
if (:: the window focus on a wechat user ::) {
    move(:: the x offset to the message box ::, 738)
    click()
    typeText(:: a short reply to the message on screen ::)
}
keyPress("return")
```

Three things write a macro and one thing runs it. Recording writes it from what you, the AI and the
[MCP](../Pob/08_MCP.md) clients do; you write it by hand in an editor; the AI writes it as it works.
Execute, `pob start` and the [Control API](../Pob/11_Control%20API.md) all run it the same way.


The pages
---------

| Page | What's in it |
|------|--------------|
| [src/](02_src.md) | Where the files live, the `.macro` / `.macro.psl` extensions, and how recording writes them |
| [Structure](03_Structure.md) | One statement per line, and the three kinds of statement |
| [Comments](04_Comments.md) | `//` and `/* … */`, and why the text stays in the file |
| [AI slot](05_AI%20slot.md) | `:: … ::` — what it is filled from, and what it has to come back as |
| [Calls](06_Calls.md) | Every statement, its arguments and what it does |
| [if blocks](07_if%20blocks.md) | Guarding a block with a condition, and the `else` that runs when it does not hold |
| [loop blocks](08_loop%20blocks.md) | Running a block again and again, with a count and a condition |
| [once blocks](09_once%20blocks.md) | Watching the screen, and running a block each time it changes into something the condition holds of |
| [stop](10_stop.md) | Ending the run from inside the macro |
| [call](11_call.md) | Replaying another PSL file where the statement stands |
| [run](14_run.md) | Handing a command line to this machine's shell — a sound played, a file moved |
| [launch](15_launch.md) | Opening an application, and putting its window in the frame the macro was written against |
| [diff](16_diff.md) | Measuring how much the screen or a text changed, and the condition that reads the number |
| [notify](17_notify.md) | Sending a notification to a gift server named in the settings |
| [When something is wrong](12_When%20something%20is%20wrong.md) | The check before the run, the replay's own forgiveness, and `pob check` |
| [How it runs](13_How%20it%20runs.md) | The origin, the delay between statements, and what Stop does |


See also
--------

- [UI](../Pob/02_UI.md) — the Macro PSL, record and Execute buttons
- [Key names](../Pob/04_Keys.md) — what `keyPress` accepts
- [Settings](../Pob/06_Settings.md) — `macro_default_delay`, `image_scale`, and where the `psl` executable is
- [psl](https://github.com/pob/psl) — the compiler, its `.pslrc`, and the models it is pointed at
- [Logs](../Pob/05_Logs.md) — the session a run writes, and where each slot the AI filled is kept
- [CLI](../Pob/07_CLI.md) — `pob start` runs `src/main.macro.psl` from the terminal, and `pob check` reads it without running it
- [MCP Server](../Pob/08_MCP.md) — the same actions as MCP tools, recorded into the same file
