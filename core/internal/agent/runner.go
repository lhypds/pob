// Package agent runs an instance's main macro — the Prompt Script Language
// program the Play button, `pob start` and the control API all replay. All
// screen perception and operation goes through the bridge to the native shell,
// and the :: … :: slots in the program are filled by running the psl compiler.
package agent

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pob/core/internal/applog"
	"pob/core/internal/bridge"
	"pob/core/internal/config"
	"pob/core/internal/oplock"
	"pob/core/internal/psl"
	"pob/core/internal/storage"
)

type Runner struct {
	cfg   *config.Config
	store *storage.Storage
	psl   psl.Compiler
	br    *bridge.Bridge

	mu             sync.Mutex
	cancel         context.CancelFunc
	done           chan struct{}
	running        bool
	currentSession string
	// lock is the machine's lock (internal/oplock), nil in a test. holding is
	// whether the macro running now has it: one waiting its turn does not yet,
	// and one replayed on another machine through IO never asks.
	lock    *oplock.Lock
	holding bool
	// heldSince is when the turn was taken; see startGesture.
	heldSince time.Time

	recording atomic.Bool

	// shoot stands in for the bridge's screenshot in a test — see capture.
	shoot func(withCursor bool, crop *bridge.CropRect) ([]byte, error)
}

func NewRunner(cfg *config.Config, store *storage.Storage, compiler psl.Compiler, br *bridge.Bridge) *Runner {
	return &Runner{cfg: cfg, store: store, psl: compiler, br: br}
}

// SetLock gives the runner the lock every instance on this machine shares. A
// macro takes it before its first statement and keeps it to its last, so two
// instances told to run at once run one after the other.
func (r *Runner) SetLock(lock *oplock.Lock) { r.lock = lock }

// UserInput is the shell saying the person at the machine has just used it —
// a click, a key, a turn of the wheel that Pob did not post. A macro that is
// operating this machine stops: the pointer it clicks with and the focus it
// types into are the ones the person has just taken back, and neither can be
// shared. One still waiting its turn goes on waiting, and one replayed on
// another machine through IO is no concern of this one's user.
func (r *Runner) UserInput() {
	r.mu.Lock()
	holding := r.running && r.holding && time.Since(r.heldSince) >= startGesture
	r.mu.Unlock()
	if !holding {
		return
	}
	if _, stopped := r.requestStop("user input"); stopped {
		applog.Log("Macro stopped: the user is operating the machine")
	}
}

// startGesture is how long after a macro's turn begins real input is taken for
// the press that started it rather than for the user taking the machine back.
// The shell reports a press and the request to run arrives by different
// routes — a key that starts a macro can be heard of after the macro it
// started — and a macro stopped by its own Play button never runs at all.
const startGesture = time.Second

// takeTurn waits for the machine's lock before a macro's first statement, and
// answers false when the macro was stopped before its turn came.
func (r *Runner) takeTurn(ctx context.Context) bool {
	if r.lock == nil || !r.br.Local() {
		return true
	}
	waited := false
	err := r.lock.Acquire(ctx, "macro", func(holder oplock.Info) {
		waited = true
		r.store.LogInstancef("MACRO WAITING", "for=%q lock=%q", holder.String(), r.lock.Path())
		applog.Logf("Macro waiting: %s is operating this machine", holder)
	})
	if err != nil {
		r.store.LogInstancef("MACRO NOT STARTED", "reason=%q", "stopped while waiting for the machine's lock")
		return false
	}
	if waited {
		r.store.LogInstance("MACRO WAIT END", "the machine's lock is free")
	}
	r.mu.Lock()
	r.holding = true
	r.heldSince = time.Now()
	r.mu.Unlock()
	return true
}

// endTurn gives the lock back, if this macro had it.
func (r *Runner) endTurn() {
	r.mu.Lock()
	holding := r.holding
	r.holding = false
	r.mu.Unlock()
	if holding {
		r.lock.Release()
	}
}

func (r *Runner) SetRecording(recording bool) {
	previous := r.recording.Swap(recording)
	if previous == recording {
		return
	}
	if recording {
		r.store.LogInstance("RECORDING START", "macro recording enabled")
	} else {
		r.store.LogInstance("RECORDING STOP", "macro recording disabled")
	}
}

// Recording reports whether macro recording is on.
func (r *Runner) Recording() bool { return r.recording.Load() }

// Running reports whether a session is executing.
func (r *Runner) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

// CurrentSession returns the executing session's ID, or "" when idle.
func (r *Runner) CurrentSession() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.running {
		return ""
	}
	return r.currentSession
}

func (r *Runner) setCurrentSession(id string) {
	r.mu.Lock()
	r.currentSession = id
	r.mu.Unlock()
}

// TakeScreenshot handles the toolbar screenshot button: flash, capture, save
// under <instance>/screenshots/ and copy the picture to the clipboard. While
// recording it also appends takeScreenshot() to the macro so replay repeats
// the capture — a replayed takeScreenshot() saves, but leaves the clipboard
// alone. Ignored during a session — the session owns the capture pipeline then.
func (r *Runner) TakeScreenshot() {
	r.mu.Lock()
	busy := r.running
	r.mu.Unlock()
	if busy {
		return
	}
	r.recordMacro("takeScreenshot()")
	r.br.FlashScreenshot()
	shot, err := r.br.CaptureScreenshot(true, nil)
	if err != nil {
		applog.Error("Screenshot button: capture failed")
		return
	}
	path := r.store.SaveUserScreenshot(shot)
	r.br.CopyImageToClipboard(path)
	applog.Log("Screenshot saved and copied")
}

// Stop cancels the running session, if any.
func (r *Runner) Stop() {
	_, stopped := r.requestStop("user request")
	if !stopped {
		r.store.LogInstance("MACRO STOP REQUEST", "ignored: no macro is running")
	}
	applog.Log("Stopped")
}

// StopAndWait cancels a macro during instance shutdown and gives it time to
// save its session times and MACRO STOP event before the core process exits. It
// returns false only when the timeout expires.
func (r *Runner) StopAndWait(timeout time.Duration) bool {
	done, stopped := r.requestStop("instance shutdown")
	if !stopped || done == nil {
		return true
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}

func (r *Runner) requestStop(reason string) (<-chan struct{}, bool) {
	r.mu.Lock()
	cancel := r.cancel
	sessionID := r.currentSession
	done := r.done
	r.mu.Unlock()
	if cancel == nil {
		return done, false
	}
	if sessionID == "" {
		sessionID = "pending"
	}
	r.store.LogInstancef("MACRO STOP REQUEST", "session=%s reason=%q", sessionID, reason)
	cancel()
	return done, true
}

// start reserves the runner and returns a fresh session context, or nil if a
// session is already running.
func (r *Runner) start() context.Context {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.running = true
	r.cancel = cancel
	r.done = make(chan struct{})
	r.currentSession = ""
	return ctx
}

func (r *Runner) finish() {
	r.mu.Lock()
	done := r.done
	r.running = false
	r.cancel = nil
	r.done = nil
	r.currentSession = ""
	r.mu.Unlock()
	if done != nil {
		close(done)
	}
}

// RunMacro starts a session over the instance's own macro —
// src/main.macro.psl, what the Execute button and a bare `pob start` replay. It
// returns false when a session is already running.
func (r *Runner) RunMacro() bool { return r.RunMacroFile("") }

// RunMacroFile starts a session over the PSL file at path, or over the
// instance's own macro when path is empty — what `pob start --macropsl` asks
// for, and a run of a file that is not the instance's entry point.
//
// The file is replayed where it sits rather than copied anywhere: a call()
// inside it names its neighbours (see resolveCallPath), and its own name is what
// says whether psl is started for it at all (see psl.Deterministic). So a macro
// kept beside the thing it automates runs from there, and the instance's src/ is
// not the only place a macro can live.
func (r *Runner) RunMacroFile(path string) bool {
	ctx := r.start()
	if ctx == nil {
		r.store.LogInstance("MACRO START REJECTED", "another macro is already running")
		return false
	}
	r.store.LogInstance(">>> MACRO START REQUEST", "accepted")
	go func() {
		defer r.finish()
		r.br.NotifyExecutionState(true)
		defer r.br.NotifyExecutionState(false)
		// One instance operates the machine at a time. The window already shows
		// the macro as running while it waits, which is what leaves the Stop
		// button there to call the wait off with.
		if !r.takeTurn(ctx) {
			return
		}
		defer r.endTurn()
		r.runMacro(ctx, path)
	}()
	return true
}

func (r *Runner) recordMacro(line string) {
	if r.recording.Load() {
		r.cfg.AppendToMacro(line)
	}
}

func truncate(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n])
}

// oneLine folds a value onto the single line a log entry is. The log stamps the
// time on the front of a message and the newline on the end of it, so a message
// carrying newlines of its own is several entries with one timestamp between
// them — and what a statement slot fills to is a block of statements.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func sleepCtx(ctx context.Context, d time.Duration) {
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}
