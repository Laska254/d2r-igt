package tracker

import (
	"log/slog"
	"sync"
	"time"
)

// Sink is a Timer that d2r-igt controls.
type Sink interface {
	// SetLoading pauses (true) or resumes (false) Game Time.
	SetLoading(loading bool)
	// StartRun resets the Timer and starts a new Run. With paused, Game Time
	// starts paused, as if a Loading Screen were shown.
	StartRun(paused bool)
}

// StartHold is how long Checks are ignored after a Run starts. D2R shows a
// Loading Screen right after an Offline Character is created; without the
// hold, a Check made before it appears would resume Game Time too early.
const StartHold = 500 * time.Millisecond

// Screen is what a Check saw in the Game Window.
type Screen int

const (
	// Playing is neither a Loading Screen nor a Menu: Game Time runs.
	Playing Screen = iota
	// LoadingScreen pauses Game Time.
	LoadingScreen
	// Menu pauses Game Time: the character screen, where save & exit leads.
	Menu
)

// wait is how far a Tracker is in waiting for the restarted game after the
// Game Window was lost.
type wait int

const (
	// notWaiting: Checks count as usual.
	notWaiting wait = iota
	// beforeStartUp: no Loading Screen seen since the loss yet. The first one
	// is D2R's start-up Loading Screen, shown before the title screen.
	beforeStartUp
	// duringStartUp: the start-up Loading Screen is shown.
	duringStartUp
	// afterStartUp: the start-up Loading Screen ended; the next Loading
	// Screen (the rejoin's) ends the wait.
	afterStartUp
)

// Tracker turns Checks and new Offline Characters into commands for its
// Sinks. It is meant to live as long as d2r-igt runs, so it outlives the
// Game Window closing and reopening: after a loss Game Time stays paused
// through D2R's start-up Loading Screen until a Check finds the next one. A
// Tracker is safe for concurrent use:
// Observe is called by the loop that owns the Checks while StartRun is called
// by the Save Folder watchers.
type Tracker struct {
	mu           sync.Mutex
	log          *slog.Logger
	gameTimeMode bool
	sinks        []Sink
	// paused is what the Sinks were last told: whether Game Time is paused.
	paused bool
	// last is the screen of the last counted Check, to name the end of a pause.
	last Screen
	// holdUntil is when Checks count again after a Run starts.
	holdUntil time.Time
	// wait is set by a loss of the Game Window: Game Time stays paused
	// through the start-up Loading Screen until a Check finds the next one.
	wait wait
}

// New returns a Tracker that has seen no Loading Screen yet. With
// gameTimeMode false (Real Time mode), Checks are ignored and Game Time is
// never paused.
func New(log *slog.Logger, gameTimeMode bool, sinks ...Sink) *Tracker {
	return &Tracker{log: log, gameTimeMode: gameTimeMode, sinks: sinks}
}

// Observe records a Check made at now that saw screen and tells the Sinks
// when it changes whether Game Time is paused: it is on a Loading Screen or
// a Menu, and resumes on play. Going from a Menu to a Loading Screen sends
// nothing.
func (tracker *Tracker) Observe(now time.Time, screen Screen) {
	paused := screen != Playing
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	if !tracker.gameTimeMode || now.Before(tracker.holdUntil) {
		return
	}
	if tracker.wait != notWaiting && !tracker.waitEnds(screen) {
		return
	}
	before := tracker.last
	tracker.last = screen
	if paused == tracker.paused {
		return
	}
	tracker.paused = paused
	if paused {
		tracker.log.Info(screenName(screen) + ": Game Time paused")
	} else {
		tracker.log.Info(screenName(before) + " ended: Game Time resumed")
	}
	for _, sink := range tracker.sinks {
		sink.SetLoading(paused)
	}
}

// waitEnds moves the wait for the restarted game on by a Check that saw
// screen and reports whether that Check ends it. D2R's start-up Loading
// Screen is skipped: it is shown before the title screen, so ending the wait
// there would count the title screen and the menus.
func (tracker *Tracker) waitEnds(screen Screen) bool {
	loading := screen == LoadingScreen
	switch {
	case tracker.wait == beforeStartUp && loading:
		tracker.wait = duringStartUp
	case tracker.wait == duringStartUp && !loading:
		tracker.wait = afterStartUp
		tracker.log.Info("start-up Loading Screen ended: Game Time stays paused until the next Loading Screen")
	case tracker.wait == afterStartUp && loading:
		tracker.wait = notWaiting
		return true
	}
	return false
}

// screenName is how the log calls the screen that paused or ended a pause.
func screenName(screen Screen) string {
	if screen == Menu {
		return "Menu"
	}
	return "Loading Screen"
}

// WindowLost tells the Tracker that the Game Window was lost (D2R crashed or
// was closed); now is when the loss was noticed. In Game Time mode it pauses
// Game Time unless it is already paused (a Loading Screen, a Menu or a new
// Run) and logs "Game Window lost: Game Time paused". From then on Game Time
// stays paused, whatever the Checks see, through the first Loading Screen
// (D2R's start-up one) until a Check finds the next one (the rejoin's);
// after that the usual rules apply (play resumes it, a Menu keeps it
// paused). A new Run (StartRun) ends the wait. In Real Time mode it does
// nothing.
func (tracker *Tracker) WindowLost(now time.Time) {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	if !tracker.gameTimeMode {
		return
	}
	tracker.wait = beforeStartUp
	if tracker.paused {
		return
	}
	tracker.paused = true
	tracker.log.Info("Game Window lost: Game Time paused")
	for _, sink := range tracker.sinks {
		sink.SetLoading(true)
	}
}

// StartRun starts a new Run on every Sink for an Offline Character created
// at now. In Game Time mode Game Time starts paused, and Checks are ignored
// until StartHold has passed.
func (tracker *Tracker) StartRun(now time.Time, character string) {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	tracker.log.Info("new Offline Character: starting a new Run", "character", character)
	for _, sink := range tracker.sinks {
		sink.StartRun(tracker.gameTimeMode)
	}
	if tracker.gameTimeMode {
		tracker.paused = true
		tracker.wait = notWaiting
		tracker.holdUntil = now.Add(StartHold)
	}
}
