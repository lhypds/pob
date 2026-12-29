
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
[MCP](/pob/docs#Pob:MCP) clients do; you write it by hand in an editor; the AI writes it as it works.
Execute, `pob start` and the [Control API](/pob/docs#Pob:Control_API) all run it the same way.


The pages
---------

There are two sets of them. **Syntax** is how a macro is written and how it runs:

| Page | What's in it |
|------|--------------|
| [src/](#Syntax:src) | Where the files live, the `.macro` / `.macro.psl` extensions, and how recording writes them |
| [Structure](#Syntax:Structure) | One statement per line, and the kinds of statement |
| [Comments](#Syntax:Comments) | `//` and `/* … */`, and why the text stays in the file |
| [AI slot](#Syntax:AI_slot) | `:: … ::` — what it is filled from, and what it has to come back as |
| [Calls](#Syntax:Calls) | How a call and its values are written, and every function at a glance |
| [if blocks](#Syntax:if_blocks) | Guarding a block with a condition, and the `else` that runs when it does not hold |
| [loop blocks](#Syntax:loop_blocks) | Running a block again and again, with a count and a condition |
| [once blocks](#Syntax:once_blocks) | Watching the screen, and running a block each time it changes into something the condition holds of |
| [When something is wrong](#Syntax:When_something_is_wrong) | The check before the run, the replay's own forgiveness, and `pob check` |
| [How it runs](#Syntax:How_it_runs) | The origin, the delay between statements, and what Stop does |

**Functions** is what a macro can call, a page each:

| Page | What's in it |
|------|--------------|
| [takeScreenshot()](#Functions:takeScreenshot()) | Capturing the screen, or one region of it |
| [diff()](#Functions:diff()) | Measuring how much the screen or a text changed, and the condition that reads the number |
| [resetCursor()](#Functions:resetCursor()) | Sending the cursor back to the origin |
| [move()](#Functions:move()) | Moving the cursor by a relative offset |
| [moveTo()](#Functions:moveTo()) | Putting the cursor at an absolute position |
| [click()](#Functions:click()) | Left-clicking at the cursor, or at a position |
| [rightClick()](#Functions:rightClick()) | Right-clicking, the same two ways |
| [doubleClick()](#Functions:doubleClick()) | Double-clicking, the same two ways |
| [drag()](#Functions:drag()) | Dragging by a relative offset, and the `hold` and `stay` of a drag |
| [dragTo()](#Functions:dragTo()) | Dragging to an absolute position |
| [scroll()](#Functions:scroll()) | Scrolling at the cursor |
| [typeText()](#Functions:typeText()) | Typing text at the keyboard focus |
| [keyPress()](#Functions:keyPress()) | Pressing a key, with its modifiers |
| [sleep()](#Functions:sleep()) | Pausing the run |
| [launch()](#Functions:launch()) | Opening an application, and putting its window in the frame the macro was written against |
| [run()](#Functions:run()) | Handing a command line to this machine's shell — a sound played, a file moved |
| [notify()](#Functions:notify()) | Sending a notification to a gift server named in the settings |
| [stop()](#Functions:stop()) | Ending the run from inside the macro |
| [call()](#Functions:call()) | Replaying another PSL file where the statement stands |


See also
--------

- [Pob docs](/pob/docs) — the app these macros run in
- [UI](/pob/docs#Pob:UI) — the Macro PSL, record and Execute buttons
- [Key names](/pob/docs#Pob:Keys) — what `keyPress` accepts
- [Settings](/pob/docs#Pob:Settings) — `macro_default_delay`, `image_scale`, and where the `psl` executable is
- [psl](https://github.com/lhypds/psl) — the compiler, its `.pslrc`, and the models it is pointed at
- [Logs](/pob/docs#Pob:Logs) — the session a run writes, and where each slot the AI filled is kept
- [CLI](/pob/docs#Pob:CLI) — `pob start` runs `src/main.macro.psl` from the terminal, and `pob check` reads it without running it
- [MCP Server](/pob/docs#Pob:MCP) — the same actions as MCP tools, recorded into the same file
