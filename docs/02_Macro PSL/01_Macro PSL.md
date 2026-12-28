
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
[MCP](#Pob:MCP) clients do; you write it by hand in an editor; the AI writes it as it works.
Execute, `pob start` and the [Control API](#Pob:Control_API) all run it the same way.


The pages
---------

| Page | What's in it |
|------|--------------|
| [src/](#Macro%20PSL:src) | Where the files live, the `.macro` / `.macro.psl` extensions, and how recording writes them |
| [Structure](#Macro%20PSL:Structure) | One statement per line, and the three kinds of statement |
| [Comments](#Macro%20PSL:Comments) | `//` and `/* … */`, and why the text stays in the file |
| [AI slot](#Macro%20PSL:AI_slot) | `:: … ::` — what it is filled from, and what it has to come back as |
| [Calls](#Macro%20PSL:Calls) | Every statement, its arguments and what it does |
| [if blocks](#Macro%20PSL:if_blocks) | Guarding a block with a condition, and the `else` that runs when it does not hold |
| [loop blocks](#Macro%20PSL:loop_blocks) | Running a block again and again, with a count and a condition |
| [once blocks](#Macro%20PSL:once_blocks) | Watching the screen, and running a block each time it changes into something the condition holds of |
| [stop](#Macro%20PSL:stop) | Ending the run from inside the macro |
| [call](#Macro%20PSL:call) | Replaying another PSL file where the statement stands |
| [run](#Macro%20PSL:run) | Handing a command line to this machine's shell — a sound played, a file moved |
| [launch](#Macro%20PSL:launch) | Opening an application, and putting its window in the frame the macro was written against |
| [diff](#Macro%20PSL:diff) | Measuring how much the screen or a text changed, and the condition that reads the number |
| [notify](#Macro%20PSL:notify) | Sending a notification to a gift server named in the settings |
| [When something is wrong](#Macro%20PSL:When_something_is_wrong) | The check before the run, the replay's own forgiveness, and `pob check` |
| [How it runs](#Macro%20PSL:How_it_runs) | The origin, the delay between statements, and what Stop does |


See also
--------

- [UI](#Pob:UI) — the Macro PSL, record and Execute buttons
- [Key names](#Pob:Keys) — what `keyPress` accepts
- [Settings](#Pob:Settings) — `macro_default_delay`, `image_scale`, and where the `psl` executable is
- [psl](https://github.com/pob/psl) — the compiler, its `.pslrc`, and the models it is pointed at
- [Logs](#Pob:Logs) — the session a run writes, and where each slot the AI filled is kept
- [CLI](#Pob:CLI) — `pob start` runs `src/main.macro.psl` from the terminal, and `pob check` reads it without running it
- [MCP Server](#Pob:MCP) — the same actions as MCP tools, recorded into the same file
