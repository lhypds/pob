package oplock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Two instances are two processes, and what tells them apart is the process
// id in the file. Here they are two Locks on one directory with ids made up
// for them, and a table of which of those ids are still running.
type machine struct {
	dir   string
	alive map[int]bool
}

func newMachine(t *testing.T) *machine {
	return &machine{dir: t.TempDir(), alive: map[int]bool{}}
}

func (m *machine) instance(name string, pid int) *Lock {
	l := New(m.dir, name)
	l.pid = pid
	l.alive = func(pid int) bool { return m.alive[pid] }
	l.Poll = 5 * time.Millisecond
	l.Lease = 40 * time.Millisecond
	l.UserIdle = 60 * time.Millisecond
	m.alive[pid] = true
	return l
}

func TestOneInstanceHoldsTheLockAtATime(t *testing.T) {
	m := newMachine(t)
	a, b := m.instance("pb-a", 1), m.instance("pb-b", 2)

	if err := a.Acquire(context.Background(), "macro", nil); err != nil {
		t.Fatal(err)
	}
	err := b.Reserve("mcp", 0)
	var busy *BusyError
	if !errors.As(err, &busy) {
		t.Fatalf("the second instance got %v, want a BusyError", err)
	}
	if busy.Holder.Instance != "pb-a" || busy.Holder.Kind != "macro" {
		t.Errorf("the holder is reported as %+v, want pb-a running a macro", busy.Holder)
	}
	if holder, ok := b.Holder(); !ok || holder.Instance != "pb-a" {
		t.Errorf("Holder says %+v, %v", holder, ok)
	}

	a.Release()
	if _, err := os.Stat(a.Path()); !os.IsNotExist(err) {
		t.Errorf("the lock file is still there after the release: %v", err)
	}
	if err := b.Reserve("mcp", 0); err != nil {
		t.Errorf("the lock was free and the second instance got %v", err)
	}
}

// The waiting is the point: a second macro started while one is running runs
// when the first has finished, without anyone starting it again.
func TestAcquireWaitsForTheHolderToFinish(t *testing.T) {
	m := newMachine(t)
	a, b := m.instance("pb-a", 1), m.instance("pb-b", 2)
	if err := a.Acquire(context.Background(), "macro", nil); err != nil {
		t.Fatal(err)
	}

	told := make(chan Info, 4)
	got := make(chan error, 1)
	go func() {
		got <- b.Acquire(context.Background(), "macro", func(holder Info) { told <- holder })
	}()

	select {
	case holder := <-told:
		if holder.Instance != "pb-a" {
			t.Errorf("told it is waiting for %+v", holder)
		}
	case <-time.After(time.Second):
		t.Fatal("never said what it was waiting for")
	}
	select {
	case err := <-got:
		t.Fatalf("took a lock that was held: %v", err)
	case <-time.After(30 * time.Millisecond):
	}

	a.Release()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("did not take the lock once it was free")
	}
	if !b.Held() {
		t.Error("says it does not hold the lock it just took")
	}
}

// Stop has to work on a macro that has not started yet.
func TestAcquireGivesUpWhenCancelled(t *testing.T) {
	m := newMachine(t)
	a, b := m.instance("pb-a", 1), m.instance("pb-b", 2)
	_ = a.Acquire(context.Background(), "macro", nil)

	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan error, 1)
	go func() { got <- b.Acquire(ctx, "macro", nil) }()
	cancel()
	select {
	case err := <-got:
		if err == nil {
			t.Error("a cancelled wait came back holding the lock")
		}
	case <-time.After(time.Second):
		t.Fatal("a cancelled wait went on waiting")
	}
	if b.Held() {
		t.Error("holds the lock after giving up on it")
	}
}

// An instance that was killed never released anything, and the ones waiting on
// it would wait for ever.
func TestALockWhoseHolderDiedIsTakenOver(t *testing.T) {
	m := newMachine(t)
	a, b := m.instance("pb-a", 1), m.instance("pb-b", 2)
	_ = a.Acquire(context.Background(), "macro", nil)

	if err := b.Reserve("mcp", 0); err == nil {
		t.Fatal("took the lock from an instance that is running")
	}
	m.alive[1] = false
	if err := b.Reserve("mcp", 0); err != nil {
		t.Fatalf("did not take over a dead instance's lock: %v", err)
	}
	if info, err := b.read(); err != nil || info.Instance != "pb-b" {
		t.Errorf("the file names %+v (%v), want pb-b", info, err)
	}
	// The dead one's Release, were it somehow to run, must not take the new
	// holder's lock away.
	a.Release()
	if _, err := os.Stat(b.Path()); err != nil {
		t.Errorf("the new holder's lock was removed by the old one: %v", err)
	}
}

func TestALeaseOutlivesItsOperationAndThenLapses(t *testing.T) {
	m := newMachine(t)
	a, b := m.instance("pb-a", 1), m.instance("pb-b", 2)

	if err := a.Reserve("mcp", 0); err != nil {
		t.Fatal(err)
	}
	// Between a client's click and the typing that follows it.
	if err := b.Reserve("mcp", 0); err == nil {
		t.Fatal("another instance operated inside the lease")
	}
	// Renewed by each operation, and by looking.
	for i := 0; i < 4; i++ {
		time.Sleep(20 * time.Millisecond)
		if i%2 == 0 {
			a.Touch()
		} else if err := a.Reserve("mcp", 0); err != nil {
			t.Fatal(err)
		}
	}
	if !a.Held() {
		t.Fatal("a lease that was being renewed lapsed")
	}
	if err := b.Reserve("mcp", time.Second); err != nil {
		t.Fatalf("the lease never lapsed: %v", err)
	}
}

// A macro's hold is not a lease, and the lease a tool call made during it must
// neither end the hold early nor keep the lock after it.
func TestAHoldIsNotShortenedOrOutlivedByALease(t *testing.T) {
	m := newMachine(t)
	a, b := m.instance("pb-a", 1), m.instance("pb-b", 2)
	_ = a.Acquire(context.Background(), "macro", nil)
	if err := a.Reserve("operation", 0); err != nil {
		t.Fatalf("the holder's own operation was refused: %v", err)
	}
	time.Sleep(3 * a.Lease)
	if !a.Held() {
		t.Fatal("the hold lapsed like a lease")
	}
	a.Release()
	if err := b.Reserve("mcp", 0); err != nil {
		t.Errorf("the lock was kept after the macro ended: %v", err)
	}
}

func TestNothingTakesTheLockWhileTheUserIsAtTheMachine(t *testing.T) {
	m := newMachine(t)
	a, b := m.instance("pb-a", 1), m.instance("pb-b", 2)

	// Seen by one instance, honoured by all of them: it is written down.
	a.UserInput()
	err := b.Reserve("mcp", 0)
	var busy *BusyError
	if !errors.As(err, &busy) || busy.Holder.Kind != KindUser {
		t.Fatalf("got %v, want to be told the user is at the machine", err)
	}
	if holder, ok := b.Holder(); !ok || holder.Kind != KindUser {
		t.Errorf("Holder says %+v, %v", holder, ok)
	}
	if err := b.Reserve("mcp", time.Second); err != nil {
		t.Fatalf("the lock was not to be had once the user had gone idle: %v", err)
	}
}

func TestUserInputDropsALeaseButNotAHold(t *testing.T) {
	m := newMachine(t)
	a := m.instance("pb-a", 1)

	_ = a.Reserve("mcp", 0)
	a.UserInput()
	if a.Held() {
		t.Error("the lease was kept while the user took the machine")
	}

	time.Sleep(2 * a.UserIdle)
	_ = a.Acquire(context.Background(), "macro", nil)
	a.UserInput()
	if !a.Held() {
		t.Error("the hold was dropped; stopping the macro is the runner's to do")
	}
	a.Release()
}

func TestANilLockHoldsNothingAndRefusesNothing(t *testing.T) {
	var l *Lock
	if err := l.Acquire(context.Background(), "macro", nil); err != nil {
		t.Error(err)
	}
	if err := l.Reserve("mcp", 0); err != nil {
		t.Error(err)
	}
	l.Touch()
	l.UserInput()
	l.Release()
	l.Close()
	if l.Held() {
		t.Error("a nil lock says it is held")
	}
}

func TestAHalfWrittenLockIsLeftAloneAtFirstAndClearedLater(t *testing.T) {
	m := newMachine(t)
	a := m.instance("pb-a", 1)
	path := filepath.Join(m.dir, lockName)
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.Reserve("mcp", 0); err == nil {
		t.Fatal("took a lock someone was in the middle of writing")
	}
	old := time.Now().Add(-2 * unreadableGrace)
	_ = os.Chtimes(path, old, old)
	if err := a.Reserve("mcp", 0); err != nil {
		t.Fatalf("an abandoned empty lock was waited on: %v", err)
	}
}
