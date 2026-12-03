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
	// Menu pauses Game Time: a start-up screen, the main menu, character
	// select or creation, the lobby, the save & exit screen.
	Menu
)

// Tracker turns Checks and new Offline Characters into commands for its
// Sinks. It is meant to live as long as d2r-igt runs, so its state survives
// the Game Window closing and reopening. A Tracker is safe for
// concurrent use: Observe is called by the loop that owns the Checks while
// StartRun is called by the Save Folder watchers.
type Tracker struct {
	mu           sync.Mutex
	log          *slog.Logger
	gameTimeMode bool
	sinks        []Sink
	// loading is what the Sinks were last told: whether Game Time is paused.
	loading bool
	// holdUntil is when Checks count again after a Run starts.
	holdUntil time.Time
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
	loading := screen == LoadingScreen
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	if !tracker.gameTimeMode || now.Before(tracker.holdUntil) || loading == tracker.loading {
		return
	}
	tracker.loading = loading
	if loading {
		tracker.log.Info("Loading Screen: Game Time paused")
	} else {
		tracker.log.Info("Loading Screen ended: Game Time resumed")
	}
	for _, sink := range tracker.sinks {
		sink.SetLoading(loading)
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
		tracker.loading = true
		tracker.holdUntil = now.Add(StartHold)
	}
}
