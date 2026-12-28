package agent

// diff: the one call that hands a number back, and the comparison that reads it.
//
// Every other condition is a question put to a model. This one is measured:
// how much of the screen is not what the last takeScreenshot() saw, or how much
// of one piece of text is not the other, as a percentage. It costs a screen
// capture or nothing at all, and it is the same answer every time it is asked
// about the same thing — which is what a threshold needs and what a model
// asked "has much changed?" does not give.
//
//	takeScreenshot()
//	…
//	if (diff() > 5) {                                  // the screen, against that picture
//	if (diff("Total: 42", :: the total line ::) > 0) { // two pieces of text
//
// Written on a line of its own it measures and says so in the log, which is how
// a threshold is found before one is written into a condition.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"strconv"
	"strings"

	"pob/core/internal/applog"
	"pob/core/internal/bridge"
)

// macroDiffKeyword measures a difference as a percentage — see the note above.
const macroDiffKeyword = "diff"

// macroComparison is a condition written as a measurement held against a number:
// `diff(…) > 5`. args are the call's arguments as written, quotes still on.
type macroComparison struct {
	args  []string
	op    string
	value float64
}

// comparisonOps are the ways a measurement is held against a number. The
// two-character ones come first so that `>=` is not read as `>` and a stray `=`.
var comparisonOps = []string{">=", "<=", "==", "!=", ">", "<"}

// parseComparison reads `diff(<arguments>) <op> <number>`. The number is a
// percentage and may be written with the sign or without it — `5` and `5%` are
// the same threshold.
//
// It reads a condition whose slots are filled. One that still holds a slot is a
// condition by the rule every other one is — it has something to ask — and is
// read here once psl has answered.
func parseComparison(expr string) (macroComparison, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(expr), macroDiffKeyword)
	if !ok {
		return macroComparison{}, false
	}
	rest = strings.TrimLeft(rest, " \t")
	end := closingParen(rest)
	if end < 0 {
		return macroComparison{}, false
	}
	args := splitMacroArgs(rest[1:end])
	if len(args) != 0 && len(args) != 2 {
		return macroComparison{}, false
	}

	tail := strings.TrimSpace(rest[end+1:])
	for _, op := range comparisonOps {
		number, found := strings.CutPrefix(tail, op)
		if !found {
			continue
		}
		number = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(number), "%"))
		value, err := strconv.ParseFloat(number, 64)
		if err != nil {
			return macroComparison{}, false
		}
		return macroComparison{args: args, op: op, value: value}, true
	}
	return macroComparison{}, false
}

// isComparison reports whether a condition is a measurement held against a
// number, written out in full.
func isComparison(expr string) bool {
	_, ok := parseComparison(expr)
	return ok
}

// closingParen returns the offset of the parenthesis that closes the one s
// opens with, or -1. Strings and slots are stepped over whole, the way they are
// everywhere the language looks for punctuation of its own.
func closingParen(s string) int {
	if !strings.HasPrefix(s, "(") {
		return -1
	}
	slots := slotStarts(s)
	depth := 0
	for i := 0; i < len(s); {
		if end, ok := slots[i]; ok {
			i = end
			continue
		}
		switch s[i] {
		case '"':
			i = endOfString(s, i)
			continue
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
		i++
	}
	return -1
}

// holds is the comparison itself, once the measurement is in.
func (c macroComparison) holds(measured float64) bool {
	switch c.op {
	case ">":
		return measured > c.value
	case ">=":
		return measured >= c.value
	case "<":
		return measured < c.value
	case "<=":
		return measured <= c.value
	case "==":
		return measured == c.value
	case "!=":
		return measured != c.value
	}
	return false
}

// unquoteMacroArg takes the quotes off one argument and resolves its escapes. An
// argument written without quotes is handed back as it is: a model asked for a
// piece of text does not always put it in a string, and what it wrote is still
// the text.
func unquoteMacroArg(arg string) string {
	arg = strings.TrimSpace(arg)
	if !strings.HasPrefix(arg, `"`) {
		return arg
	}
	var out strings.Builder
	runes := []rune(arg)
	for i := 1; i < len(runes); i++ {
		switch runes[i] {
		case '\\':
			if i+1 < len(runes) {
				i++
				out.WriteRune(runes[i])
			}
		case '"':
			return out.String()
		default:
			out.WriteRune(runes[i])
		}
	}
	return out.String()
}

// evalComparison measures and compares. The second return is false when there
// was nothing to measure — no picture to hold the screen against, no screenshot
// — which is no verdict, the way a slot that could not be filled is none.
func (r *Runner) evalComparison(ctx context.Context, run *macroRun, label string, cmp macroComparison) (holds, read bool) {
	args := make([]string, len(cmp.args))
	for i, arg := range cmp.args {
		args[i] = unquoteMacroArg(arg)
	}
	measured, what, err := r.measureDiff(ctx, run, args)
	if err != nil {
		applog.Logf("[%s] Macro %s — diff could not be measured: %v", run.sessionID, label, err)
		return false, false
	}
	applog.Logf("[%s] Macro %s — %s: %s", run.sessionID, label, what, percentage(measured/100))
	return cmp.holds(measured), true
}

// runMacroDiff is diff written as a statement: it measures and logs, and nothing
// else comes of it. It is how the number a condition will be written against is
// found.
func (r *Runner) runMacroDiff(ctx context.Context, run *macroRun, args []string) bool {
	measured, what, err := r.measureDiff(ctx, run, args)
	if err != nil {
		applog.Logf("[%s] Macro diff could not be measured: %v", run.sessionID, err)
		return false
	}
	applog.Logf("[%s] Macro diff — %s: %s", run.sessionID, what, percentage(measured/100))
	return true
}

// measureDiff is the measurement: with no arguments the screen against the last
// takeScreenshot() of this run, and with two the one piece of text against the
// other. What comes back is a percentage, 0 to 100, and what it is a percentage
// of, for the log.
func (r *Runner) measureDiff(ctx context.Context, run *macroRun, args []string) (float64, string, error) {
	switch len(args) {
	case 0:
		root := run.root()
		if len(root.reference) == 0 {
			return 0, "", errors.New("there is no takeScreenshot() above it in this run to hold the screen against")
		}
		if ctx.Err() != nil {
			return 0, "", ctx.Err()
		}
		shot, err := r.capture(false, root.referenceCrop)
		if err != nil {
			return 0, "", fmt.Errorf("no screenshot: %w", err)
		}
		percent, err := imageDiffPercent(root.reference, shot)
		if err != nil {
			return 0, "", err
		}
		return percent, "pixels different from the last takeScreenshot()", nil
	case 2:
		return textDiffPercent(args[0], args[1]), "characters different between the two texts", nil
	}
	return 0, "", fmt.Errorf("diff takes no arguments, or the two texts to compare, and was written with %d", len(args))
}

// capture takes a screenshot through the bridge. shoot stands in for it in a
// test, which has no shell to take one.
func (r *Runner) capture(withCursor bool, crop *bridge.CropRect) ([]byte, error) {
	if r.shoot != nil {
		return r.shoot(withCursor, crop)
	}
	if r.br == nil {
		return nil, errors.New("there is no shell to take one")
	}
	return r.br.CaptureScreenshot(withCursor, crop)
}

// keepReference remembers the screen a takeScreenshot() saw, for a diff() under
// it. The picture kept is taken without the cursor in it: the cursor is the one
// thing on screen a macro is sure to have moved by the time it asks, and a
// difference that is always there is one no threshold of zero could be written
// against. The crop is kept beside it, so a takeScreenshot of a region is
// compared with that region.
func (r *Runner) keepReference(run *macroRun, crop *bridge.CropRect) {
	root := run.root()
	shot, err := r.capture(false, crop)
	if err != nil {
		root.reference, root.referenceCrop = nil, nil
		applog.Logf("[%s] Macro takeScreenshot — the picture a diff() compares with could not be taken: %v", run.sessionID, err)
		return
	}
	root.reference, root.referenceCrop = shot, crop
}

// imageDiffPercent is how much of the second picture differs from the first, as
// a percentage of its pixels. A pixel differs when any channel of it has moved
// by more than onceChannelTolerance — the same rule a once watches the screen
// by, so antialiasing drifting a step either way is not a difference here
// either. Two pictures of different sizes have nothing in common to count, and
// are wholly different.
func imageDiffPercent(before, after []byte) (float64, error) {
	if bytes.Equal(before, after) {
		return 0, nil
	}
	old, err := png.Decode(bytes.NewReader(before))
	if err != nil {
		return 0, fmt.Errorf("the stored picture could not be read: %w", err)
	}
	shot, err := png.Decode(bytes.NewReader(after))
	if err != nil {
		return 0, fmt.Errorf("the screenshot could not be read: %w", err)
	}
	oldBounds, shotBounds := old.Bounds(), shot.Bounds()
	if oldBounds.Dx() != shotBounds.Dx() || oldBounds.Dy() != shotBounds.Dy() {
		return 100, nil
	}
	total := shotBounds.Dx() * shotBounds.Dy()
	if total == 0 {
		return 0, nil
	}
	differing, _ := pixelsDiffering(old, shot, total)
	return float64(differing) * 100 / float64(total), nil
}

// textDiffPercent is how different two pieces of text are: the fewest
// characters that have to be inserted, deleted or replaced to turn one into the
// other, as a percentage of the longer one's length. Identical texts are 0, and
// two with nothing in common are 100.
func textDiffPercent(a, b string) float64 {
	x, y := []rune(a), []rune(b)
	longest := max(len(x), len(y))
	if longest == 0 {
		return 0
	}
	return float64(editDistance(x, y)) * 100 / float64(longest)
}

// editDistance is the Levenshtein distance, kept to two rows.
func editDistance(a, b []rune) int {
	if len(a) < len(b) {
		a, b = b, a
	}
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}
