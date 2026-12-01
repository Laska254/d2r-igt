package tracker

import (
	"log/slog"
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

// Tracker turns Checks and new Offline Characters into commands for its
// Sinks. It is meant to live as long as d2r-igt runs, so its state survives
// the Game Window closing and reopening.
type Tracker struct{}

// New returns a Tracker whose Game Time is running. With gameTimeMode false
// (Real Time mode), Checks are ignored and Game Time is never paused.
func New(log *slog.Logger, gameTimeMode bool, sinks ...Sink) *Tracker {
	return &Tracker{}
}

// Observe records a Check made at now and tells the Sinks when it changes
// whether a Loading Screen is shown.
func (tracker *Tracker) Observe(now time.Time, loading bool) {}

// StartRun starts a new Run on every Sink for an Offline Character created
// at now. In Game Time mode Game Time starts paused, and Checks are ignored
// until StartHold has passed.
func (tracker *Tracker) StartRun(now time.Time, character string) {}
