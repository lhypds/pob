// Package oplock is the lock on the one thing every Pob instance on a machine
// shares: the real pointer, the keyboard and the focus they act on.
//
// Each instance has a virtual cursor of its own, but a click is posted through
// the machine's single pointer and a keystroke goes to whatever has the focus.
// Two instances operating at once would click into each other's gestures and
// type into each other's windows, so one operates at a time and the rest wait.
//
// The lock is a file, <dir>/lock — ~/.pob/lock, whatever root an instance was
// started with, since the pointer is the machine's and not a root's. It exists
// for as long as it is held and says who holds it:
//
//	{"instance":"pb-1a2b","pid":4242,"kind":"macro","since":1766800000}
//
// An instance that wants it and finds it taken asks again a second later, and
// goes on asking until it is free. A lock whose holder is no longer running is
// taken over rather than waited on for ever.
//
// It is held in two ways. A macro holds it from its first statement to its
// last (Acquire and Release). Everything else — an MCP client, the `pob` CLI,
// a browser on the Pob server — holds a lease: taken before an operation,
// renewed by each one after it, and given up once nothing has asked for a
// while (Reserve). That is what keeps the click and the typing that follows it
// together without the client having to say where its work begins and ends.
//
// The person at the machine comes before all of them. A shell that sees real
// input says so (UserInput), which is written to <dir>/lock.user; while that is
// recent nothing can take the lock, and a lease that was out is dropped. An
// instance running a macro is stopped by its own runner — see agent.Runner.
package oplock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// The file names, under the lock's directory.
const (
	lockName = "lock"
	userName = "lock.user"
)

// PollInterval is how long an instance waits before asking again for a lock
// that was taken.
const PollInterval = time.Second

// DefaultUserIdle is how long the person has to have left the machine alone
// before an instance may operate it.
const DefaultUserIdle = 3 * time.Second

// DefaultLease is how long a lease outlives the last operation made under it:
// the time a client has to make its next move before another instance may make
// one instead.
const DefaultLease = 10 * time.Second

// unreadableGrace is how long a lock file nobody can read is left alone. A
// holder writes the file the moment it creates it, so one caught between the
// two is empty for an instant; one that stays that way was left by something
// that died halfway.
const unreadableGrace = 5 * time.Second

// userWriteEvery bounds how often real input is written down. It arrives as
// fast as someone types, and the file only has to be newer than the idle time.
const userWriteEvery = 500 * time.Millisecond

// KindUser is the Kind an Info carries when what stands in the way is the
// person at the machine rather than another instance.
const KindUser = "user"

// Info says who holds the lock.
type Info struct {
	Instance string `json:"instance"`
	PID      int    `json:"pid"`
	// Kind is what the holder is doing with it: "macro", "mcp", "server", or
	// KindUser when it is the person's own hands.
	Kind  string `json:"kind"`
	Since int64  `json:"since"`
}

// String is the holder as a sentence's subject.
func (i Info) String() string {
	if i.Kind == KindUser {
		return "the user"
	}
	if i.Instance == "" {
		return "another Pob instance"
	}
	if i.Kind == "" {
		return "instance " + i.Instance
	}
	return fmt.Sprintf("instance %s (%s)", i.Instance, i.Kind)
}

// BusyError is what Reserve answers when the lock could not be had in the time
// it was given.
type BusyError struct{ Holder Info }

func (e *BusyError) Error() string {
	if e.Holder.Kind == KindUser {
		return "this machine is in use: the user is operating it, and Pob waits until their mouse and keyboard have been idle. Try again shortly."
	}
	return fmt.Sprintf("this machine is in use: %s is operating it, and only one Pob instance operates at a time. Try again when it has finished.", e.Holder)
}

// Lock is one instance's end of the machine-wide lock. Safe for concurrent
// use; a nil *Lock holds nothing and refuses nothing, which is what an
// instance without one — a test — gets.
type Lock struct {
	dir      string
	instance string

	// UserIdle, Lease and Poll may be set before the lock is first used.
	UserIdle time.Duration
	Lease    time.Duration
	Poll     time.Duration

	mu sync.Mutex
	// held is whether the file is this process's.
	held bool
	// holds counts the Acquires not yet Released.
	holds int
	// leaseUntil is when the lease runs out; zero when there is none.
	leaseUntil time.Time
	leaseTimer *time.Timer
	lastUser   time.Time

	now   func() time.Time
	pid   int
	alive func(pid int) bool
}

// DefaultDir is where the lock lives: ~/.pob.
func DefaultDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".pob"), nil
}

// New is the lock in dir, as the instance named.
func New(dir, instance string) *Lock {
	return &Lock{
		dir:      dir,
		instance: instance,
		UserIdle: DefaultUserIdle,
		Lease:    DefaultLease,
		Poll:     PollInterval,
		now:      time.Now,
		pid:      os.Getpid(),
		alive:    processAlive,
	}
}

func (l *Lock) path() string     { return filepath.Join(l.dir, lockName) }
func (l *Lock) userPath() string { return filepath.Join(l.dir, userName) }

// Path is the lock file.
func (l *Lock) Path() string {
	if l == nil {
		return ""
	}
	return l.path()
}

// Acquire takes the lock for as long as it takes to Release it, asking once a
// Poll until it is free or ctx is done. waiting is called — when it is not nil
// — each time whoever stands in the way changes, the first time included.
func (l *Lock) Acquire(ctx context.Context, kind string, waiting func(Info)) error {
	if l == nil {
		return nil
	}
	var last Info
	told := false
	for {
		l.mu.Lock()
		holder, ok := l.tryLocked(kind)
		if ok {
			l.holds++
		}
		l.mu.Unlock()
		if ok {
			return nil
		}
		if waiting != nil && (!told || holder.Instance != last.Instance || holder.Kind != last.Kind) {
			waiting(holder)
			last, told = holder, true
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(l.Poll):
		}
	}
}

// Release gives back what one Acquire took. The file goes once the last hold
// has, unless a lease is still out.
func (l *Lock) Release() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.holds > 0 {
		l.holds--
	}
	l.settleLocked()
}

// Reserve takes or renews the lease an operation is made under, waiting up to
// wait for a lock that is taken — a wait of zero asks once. It answers a
// *BusyError naming the holder when the lock could not be had.
func (l *Lock) Reserve(kind string, wait time.Duration) error {
	if l == nil {
		return nil
	}
	deadline := l.now().Add(wait)
	for {
		l.mu.Lock()
		holder, ok := l.tryLocked(kind)
		if ok {
			l.extendLocked()
		}
		l.mu.Unlock()
		if ok {
			return nil
		}
		remaining := deadline.Sub(l.now())
		if remaining <= 0 {
			return &BusyError{Holder: holder}
		}
		time.Sleep(min(l.Poll, remaining))
	}
}

// Touch renews a lease that is out and takes nothing when there is none: what
// a client does by looking, between two operations.
func (l *Lock) Touch() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held && !l.leaseUntil.IsZero() {
		l.extendLocked()
	}
}

// UserInput records that the person at the machine has just used it. Nothing
// takes the lock until they have been idle for UserIdle, and a lease this
// instance had out is dropped. A macro's hold is not: the runner stops the
// macro, and the hold goes with it.
func (l *Lock) UserInput() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Sub(l.lastUser) >= userWriteEvery {
		l.lastUser = now
		// Written rather than touched: the file may not exist yet, and its
		// modification time is the whole of what it says.
		_ = os.MkdirAll(l.dir, 0o755)
		_ = os.WriteFile(l.userPath(), []byte(fmt.Sprintf("%d\n", now.Unix())), 0o644)
	}
	if !l.leaseUntil.IsZero() {
		l.leaseUntil = time.Time{}
		l.settleLocked()
	}
}

// Holder reports what stands between this instance and the lock right now: the
// user, or another instance. ok is false when nothing does — the lock is free,
// or this instance has it.
func (l *Lock) Holder() (Info, bool) {
	if l == nil {
		return Info{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held {
		return Info{}, false
	}
	if l.userActiveLocked() {
		return Info{Kind: KindUser}, true
	}
	info, err := l.read()
	if err != nil || info.PID == l.pid || !l.alive(info.PID) {
		return Info{}, false
	}
	return info, true
}

// Held reports whether this instance has the lock.
func (l *Lock) Held() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.held
}

// Close gives the lock up whatever is holding it: the instance is going.
func (l *Lock) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.holds = 0
	l.leaseUntil = time.Time{}
	l.settleLocked()
}

// extendLocked pushes the lease out to a full Lease from now. With a macro's
// hold in place there is nothing to lease: the hold already outlasts it.
func (l *Lock) extendLocked() {
	if l.holds > 0 {
		return
	}
	l.leaseUntil = l.now().Add(l.Lease)
	if l.leaseTimer != nil {
		l.leaseTimer.Stop()
	}
	l.leaseTimer = time.AfterFunc(l.Lease, l.expire)
}

// expire is the lease timer going off. A lease renewed since has a later
// timer of its own, so one that fires early does nothing.
func (l *Lock) expire() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.leaseUntil.IsZero() || l.now().Before(l.leaseUntil) {
		return
	}
	l.leaseUntil = time.Time{}
	l.settleLocked()
}

// settleLocked removes the file once neither a hold nor a lease needs it.
func (l *Lock) settleLocked() {
	if !l.held || l.holds > 0 || !l.leaseUntil.IsZero() {
		return
	}
	if l.leaseTimer != nil {
		l.leaseTimer.Stop()
		l.leaseTimer = nil
	}
	// Only a file that is still this process's: one taken over while this
	// process was stopped is somebody else's lock now.
	if info, err := l.read(); err == nil && info.PID == l.pid {
		_ = os.Remove(l.path())
	}
	l.held = false
}

func (l *Lock) userActiveLocked() bool {
	if l.UserIdle <= 0 {
		return false
	}
	stat, err := os.Stat(l.userPath())
	if err != nil {
		return false
	}
	since := l.now().Sub(stat.ModTime())
	// A time in the future is a clock that was set back, not a user.
	return since >= 0 && since < l.UserIdle
}

func (l *Lock) read() (Info, error) {
	data, err := os.ReadFile(l.path())
	if err != nil {
		return Info{}, err
	}
	var info Info
	if err := json.Unmarshal(data, &info); err != nil {
		return Info{}, err
	}
	return info, nil
}

// tryLocked takes the file if it can, with l.mu held. It answers true when
// this process has the lock — already, or as of now — and otherwise who has.
func (l *Lock) tryLocked(kind string) (Info, bool) {
	if l.held {
		return Info{}, true
	}
	if l.userActiveLocked() {
		return Info{Kind: KindUser}, false
	}
	_ = os.MkdirAll(l.dir, 0o755)
	// Twice at most: once as it stands, and once more after clearing away a
	// lock nobody holds.
	for attempt := 0; attempt < 2; attempt++ {
		if l.create(kind) {
			l.held = true
			return Info{}, true
		}
		info, err := l.read()
		switch {
		case errors.Is(err, os.ErrNotExist):
			// Released between the two looks; the next poll takes it.
			return Info{}, false
		case err != nil:
			stat, statErr := os.Stat(l.path())
			if statErr != nil || l.now().Sub(stat.ModTime()) < unreadableGrace {
				return Info{}, false
			}
		case info.PID != l.pid && l.alive(info.PID):
			return info, false
		}
		// Left by a process that is gone — or by an earlier run of this one,
		// whose id the system has handed out again.
		if !l.clearStale(info) {
			return Info{}, false
		}
	}
	return Info{}, false
}

// create writes the lock file if there is none, which is the taking of the
// lock: O_EXCL makes the check and the creation one step, so of two instances
// asking in the same instant exactly one is answered yes.
func (l *Lock) create(kind string) bool {
	file, err := os.OpenFile(l.path(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return false
	}
	data, _ := json.Marshal(Info{Instance: l.instance, PID: l.pid, Kind: kind, Since: l.now().Unix()})
	_, werr := file.Write(append(data, '\n'))
	cerr := file.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(l.path())
		return false
	}
	return true
}

// clearStale takes a dead holder's file out of the way. It is moved aside
// rather than deleted in place, because two waiting instances can both decide
// the same lock is stale: a rename has one winner, where two deletes would
// have the slower one delete the lock the faster one had just taken. What was
// moved is then checked, and put back if it turns out to be a live lock after
// all — taken in the instant between the look and the move.
func (l *Lock) clearStale(seen Info) bool {
	aside := fmt.Sprintf("%s.stale.%d", l.path(), l.pid)
	if err := os.Rename(l.path(), aside); err != nil {
		return false
	}
	data, err := os.ReadFile(aside)
	var moved Info
	if err == nil && json.Unmarshal(data, &moved) == nil && moved != seen &&
		moved.PID != l.pid && l.alive(moved.PID) {
		// Link fails if a lock is there already, so this never overwrites one.
		_ = os.Link(aside, l.path())
		_ = os.Remove(aside)
		return false
	}
	_ = os.Remove(aside)
	return true
}
