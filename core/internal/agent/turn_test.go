package agent

import (
	"testing"
	"time"

	"pob/core/internal/bridge"
	"pob/core/internal/config"
	"pob/core/internal/oplock"
	"pob/core/internal/psl"
	"pob/core/internal/storage"
)

// Two instances on one machine share its pointer and its focus, so a macro
// waits for the machine's lock before its first statement. Waiting on another
// instance is the lock's own to test (internal/oplock) — it takes two process
// ids, and a test has one; what is the runner's is taking the turn, giving it
// back, and what Stop and the user's own hands do to each.

func newTurnTest(t *testing.T) (*Runner, *oplock.Lock) {
	t.Helper()
	root := t.TempDir()
	cfg := config.New(root, "pb-test")
	store := storage.New(root, "pb-test", cfg.SettingsDict)
	runner := NewRunner(cfg, store, psl.Compiler{}, bridge.New(nil))

	mine := oplock.New(t.TempDir(), "pb-test")
	mine.Poll = 5 * time.Millisecond
	mine.UserIdle = 0
	runner.SetLock(mine)
	return runner, mine
}

func TestAMacroHoldsTheMachineForItsWholeRun(t *testing.T) {
	runner, _ := newTurnTest(t)

	ctx := runner.start()
	if !runner.takeTurn(ctx) {
		t.Fatal("a macro with nothing in its way did not get its turn")
	}
	if !runner.lock.Held() {
		t.Fatal("the macro is running without the lock")
	}
	runner.endTurn()
	runner.finish()
	if runner.lock.Held() {
		t.Error("the lock was kept after the macro ended")
	}
}

func TestStopCallsOffAMacroThatIsWaitingItsTurn(t *testing.T) {
	runner, mine := newTurnTest(t)
	// What stands in the way here is the user, which needs no second process.
	mine.UserIdle = time.Hour
	mine.UserInput()

	ctx := runner.start()
	got := make(chan bool, 1)
	go func() { got <- runner.takeTurn(ctx) }()
	select {
	case <-got:
		t.Fatal("the macro started while the user was at the machine")
	case <-time.After(30 * time.Millisecond):
	}

	// Real input while it waits changes nothing: it is not operating yet.
	runner.UserInput()
	if ctx.Err() != nil {
		t.Fatal("a waiting macro was stopped by the input it was waiting out")
	}

	runner.Stop()
	select {
	case ok := <-got:
		if ok {
			t.Error("a stopped wait came back with the turn")
		}
	case <-time.After(time.Second):
		t.Fatal("Stop did not end the wait")
	}
	runner.finish()
	if mine.Held() {
		t.Error("holds the lock after giving up on it")
	}
}

func TestRealInputStopsAMacroThatIsOperating(t *testing.T) {
	runner, _ := newTurnTest(t)
	ctx := runner.start()
	if !runner.takeTurn(ctx) {
		t.Fatal("no turn")
	}
	// The press that started the macro is not the user getting in its way,
	// however late the shell's word of it arrives.
	runner.UserInput()
	if ctx.Err() != nil {
		t.Fatal("the macro was stopped by the press that started it")
	}
	runner.mu.Lock()
	runner.heldSince = time.Now().Add(-2 * startGesture)
	runner.mu.Unlock()
	runner.UserInput()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("the macro went on while the user took the machine")
	}
	runner.endTurn()
	runner.finish()
}

// Idle, the runner has nothing to stop, and must not mistake the next macro's
// context for one to cancel.
func TestRealInputWithNothingRunningIsNothing(t *testing.T) {
	runner, _ := newTurnTest(t)
	runner.UserInput()
	ctx := runner.start()
	if ctx == nil || ctx.Err() != nil {
		t.Fatal("input from before the macro reached it")
	}
	runner.finish()
}
