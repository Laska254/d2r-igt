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
	// IgnoredMenu is the character screen while -menu-pause is off: it is
	// play, but after a loss of the Game Window it shows that the restarted
	// game reached the character screen.
	IgnoredMenu
)

// wait is how far a Tracker is in waiting for the rejoin after the Game
// Window was lost.
type wait int

const (
	// notWaiting: Checks count as usual.
	notWaiting wait = iota
	// beforeMenu: the restarted D2R has not shown the character screen yet.
	// Its Loading Screens until then (start-up, after a key press on the
	// title screen) do not end the wait.
	beforeMenu
	// afterMenu: the character screen was seen; the next Loading Screen (the
	// rejoin's) ends the wait.
	afterMenu
)

// Tracker turns Checks and new Offline Characters into commands for its
// Sinks. It is meant to live as long as d2r-igt runs, so it outlives the
// Game Window closing and reopening: after a loss Game Time stays paused
// until a Check finds a Loading Screen after the character screen. A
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
	// until a Check finds a Loading Screen after the character screen.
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
	paused := screen == LoadingScreen || screen == Menu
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

// waitEnds moves the wait for the rejoin on by a Check that saw screen and
// reports whether that Check ends it. A restarted D2R shows Loading Screens
// before the character screen (at start-up and after a key press on the title
// screen), so only a Loading Screen after the character screen ends the wait.
func (tracker *Tracker) waitEnds(screen Screen) bool {
	switch {
	case tracker.wait == beforeMenu && (screen == Menu || screen == IgnoredMenu):
		tracker.wait = afterMenu
		tracker.log.Info("character screen seen: Game Time stays paused until the next Loading Screen")
	case tracker.wait == afterMenu && screen == LoadingScreen:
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
// stays paused, whatever the Checks see, until a Check finds a Loading
// Screen after the character screen (the rejoin's): the restarted D2R's
// Loading Screens before it do not count. After that the usual rules apply
// (play resumes it, a Menu keeps it paused). A new Run (StartRun) ends the
// wait. In Real Time mode it does nothing.
func (tracker *Tracker) WindowLost(now time.Time) {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	if !tracker.gameTimeMode {
		return
	}
	tracker.wait = beforeMenu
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

// Arm notes that an Online Character was created at now. Its creation leads
// to the lobby, not into the game: no Run starts yet. The Run starts, with
// Game Time paused, at the first Loading Screen that Observe sees after Arm
// (the one after the Play click), so lobby time never counts. In Real Time
// mode Checks are ignored, so the Run starts at once. Arm again before that
// Loading Screen changes nothing; StartRun cancels it.
func (tracker *Tracker) Arm(now time.Time, character string) {}
