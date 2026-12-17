// The arrow-key instance chooser for `pob launch`. It draws the list once and
// redraws it in place as the selection moves, which needs nothing more than a
// terminal in raw mode and two ANSI escapes. Where that is not available the
// caller asks for a number instead — see selectInstance.
package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"pob/core/internal/storage"
)

// Keys the chooser answers to.
const (
	keyUp = iota
	keyDown
	keyEnter
	keyCancel
	keyToggle
	keyAll
	keyOther
)

// chooseFromList shows the instances with one of them selected and moves the
// selection with the arrow keys (or k/j, for the vi-handed). Enter picks the
// one under the cursor; q or Ctrl-C abandons the choice. A digit picks that
// row outright, which is quicker than arrowing to it.
//
// With multi, space ticks and unticks the row under the cursor, a ticks every
// row (or unticks them when all are ticked), and enter
// picks every ticked row — or the row under the cursor when none is ticked, so
// a launch of one instance is still one keypress.
//
// Returns the indexes chosen (nil when cancelled) and whether the terminal
// could be driven this way at all; a false second return means nothing was
// drawn and the caller should fall back to its numbered prompt.
func chooseFromList(instances []storage.InstanceInfo, selected int, multi bool) ([]int, bool) {
	rows := make([]string, len(instances))
	for i, info := range instances {
		rows[i] = fmt.Sprintf("%-24s %-9s %s", info.Label(), info.ID, lastRun(info))
	}
	question := "Which instance? (↑/↓ to move, enter to start, q to cancel)"
	if multi {
		question = "Which instances? (↑/↓ to move, space to select, enter to start, q to cancel)"
	}
	return chooseRows(question, rows, selected, multi)
}

// chooseRows is the chooser itself, over rows already formatted: the instance
// list above and the VM list of `pob vm list` are both this, with their own question
// over them.
func chooseRows(question string, rows []string, selected int, multi bool) ([]int, bool) {
	var ticked []bool
	if multi {
		ticked = make([]bool, len(rows))
	}
	return chooseTicks(question, rows, selected, ticked, true)
}

// chooseTicks is chooseRows with the ticks already set — a nil ticked is the
// single pick. With emptyIsCursor, enter with nothing ticked picks the row
// under the cursor, which is what a launch wants; without it, nothing ticked
// is an answer of its own (`pob autostart`, where it means "none of them"),
// and a digit ticks or unticks its row instead of picking it outright.
func chooseTicks(question string, rows []string, selected int, ticked []bool, emptyIsCursor bool) ([]int, bool) {
	if len(rows) == 0 {
		return nil, true
	}
	multi := ticked != nil
	restore, ok := rawMode(os.Stdin)
	if !ok {
		return nil, false
	}
	// Put the terminal back before anything else can print, whichever way this
	// function is left.
	defer restore()

	out := bufio.NewWriter(os.Stdout)
	in := bufio.NewReader(os.Stdin)

	fmt.Fprintf(out, "%s\r\n", question)
	drawList(out, rows, selected, ticked, false)
	out.Flush()

	// Every draw after the first goes back to the top of the list and over the
	// rows already on screen; drawing without the cursor move would leave a
	// second copy of the list below the first.
	redraw := func(final bool) {
		fmt.Fprintf(out, "\033[%dA", len(rows))
		drawList(out, rows, selected, ticked, final)
		out.Flush()
	}

	for {
		switch key, digit := readKey(in); key {
		case keyUp:
			selected = (selected - 1 + len(rows)) % len(rows)
		case keyDown:
			selected = (selected + 1) % len(rows)
		case keyToggle:
			if !multi {
				continue
			}
			ticked[selected] = !ticked[selected]
		case keyAll:
			if !multi {
				continue
			}
			// Every row ticked, or — when they already are — none.
			all := true
			for _, on := range ticked {
				all = all && on
			}
			for i := range ticked {
				ticked[i] = !all
			}
		case keyEnter:
			// Non-nil even when empty: nil is a cancel, and with
			// emptyIsCursor off an empty pick is an answer.
			chosen := []int{}
			for i, on := range ticked {
				if on {
					chosen = append(chosen, i)
				}
			}
			if len(chosen) == 0 && emptyIsCursor {
				chosen = []int{selected}
				if multi {
					ticked[selected] = true
				}
			}
			redraw(true)
			return chosen, true
		case keyCancel:
			redraw(true)
			return nil, true
		default:
			if digit >= 1 && digit <= len(rows) && multi && !emptyIsCursor {
				selected = digit - 1
				ticked[selected] = !ticked[selected]
				break
			}
			if digit >= 1 && digit <= len(rows) {
				selected = digit - 1
				if multi {
					for i := range ticked {
						ticked[i] = i == selected
					}
				}
				redraw(true)
				return []int{selected}, true
			}
			continue // a key the chooser has no use for; nothing to redraw
		}
		redraw(false)
	}
}

// drawList writes one line per row, the selected one marked and bold, and
// with ticked non-nil a checkbox in front of each. `final` drops the marker
// column's cursor, leaving the list on screen as a record of what was picked.
func drawList(out *bufio.Writer, rows []string, selected int, ticked []bool, final bool) {
	for i, row := range rows {
		marker := "  "
		// The ticks are the record of a multi-select; a single pick keeps
		// its marker on the row chosen.
		if i == selected && (!final || ticked == nil) {
			marker = "❯ "
		}
		box := ""
		if ticked != nil {
			box = "[ ] "
			if ticked[i] {
				box = "[x] "
			}
		}
		line := marker + box + row
		if i == selected && !final {
			line = "\033[1m" + line + "\033[0m"
		}
		// \r to the start and \033[K over whatever the last draw left there.
		fmt.Fprintf(out, "\r\033[K%s\r\n", line)
	}
}

// readKey reads one keypress, resolving the escape sequences the arrow keys
// arrive as. The second return is the digit pressed (0 for anything else), so
// a list can be answered by number without arrowing to the row.
func readKey(in *bufio.Reader) (int, int) {
	b, err := in.ReadByte()
	if err != nil {
		return keyCancel, 0
	}
	switch b {
	case '\r', '\n':
		return keyEnter, 0
	case 'q', 'Q', 3: // 3 is Ctrl-C, which raw mode delivers as a byte
		return keyCancel, 0
	case ' ':
		return keyToggle, 0
	case 'a', 'A':
		return keyAll, 0
	case 'k':
		return keyUp, 0
	case 'j':
		return keyDown, 0
	case 27: // ESC — an arrow key is ESC [ A/B
		if next, err := in.ReadByte(); err != nil || next != '[' {
			return keyCancel, 0
		}
		switch final, err := in.ReadByte(); {
		case err != nil:
			return keyCancel, 0
		case final == 'A':
			return keyUp, 0
		case final == 'B':
			return keyDown, 0
		}
		return keyOther, 0
	}
	if b >= '1' && b <= '9' {
		return keyOther, int(b - '0')
	}
	return keyOther, 0
}

// indexOfInstance is where an id sits in the list, or 0 when it isn't there —
// something has to be under the cursor when the list is first drawn.
func indexOfInstance(instances []storage.InstanceInfo, id string) int {
	for i, info := range instances {
		if info.ID == id {
			return i
		}
	}
	return 0
}

// plainList prints the same list as numbered rows, for the terminals the
// chooser cannot drive.
func plainList(instances []storage.InstanceInfo, current string) {
	fmt.Println("Instances:")
	for i, info := range instances {
		marker := " "
		if info.ID == current {
			marker = "*"
		}
		fmt.Printf("  %s %d) %-24s %-9s %s\n", marker, i+1, info.Label(), info.ID, lastRun(info))
	}
}

// answerToIndex resolves what was typed at the numbered prompt: a row number,
// a name, or an id. ok is false when it matches none of them.
func answerToIndex(instances []storage.InstanceInfo, answer string, def int) (int, bool) {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return def, true
	}
	for i := range instances {
		if fmt.Sprint(i+1) == answer {
			return i, true
		}
	}
	if info, found := findInstance(instances, answer); found {
		return indexOfInstance(instances, info.ID), true
	}
	return 0, false
}
