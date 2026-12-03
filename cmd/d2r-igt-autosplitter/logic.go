package main

import "time"

// TimerState mirrors the runtime's Timer states.
type TimerState uint32

// The Timer states of the auto-splitting runtime.
const (
	NotRunning TimerState = 0
	Running    TimerState = 1
	Paused     TimerState = 2
	Ended      TimerState = 3
)

// Timer is the part of the runtime's Timer API the Splitter uses.
type Timer interface {
	State() TimerState
	Start()
	Reset()
	PauseGameTime()
	ResumeGameTime()
	Log(msg string)
}

// State is what d2r-igt reports through its state file.
type State struct {
	Live    bool  // a running d2r-igt was found
	Loading bool  // a Loading Screen is showing
	Run     int64 // ID of the latest Run d2r-igt started; 0 = none
}

// Splitter keeps the Timer's Game Time paused exactly while loading and
// starts a Run for a new Run ID.
type Splitter struct{}

// Update applies d2r-igt's state to the Timer. A new non-zero Run ID after
// the first read resets, starts, pauses and (unless loading) resumes Game
// Time; a Run started by hand gets Game Time initialized by pause+resume.
func (s *Splitter) Update(t Timer, st State) {}

const (
	// staleAfter: a state file not rewritten for this long is stale (stale = playing).
	staleAfter = 5 * time.Second
	// rescanEvery limits how often the filesystem is searched for the file.
	rescanEvery = 2 * time.Second
)

// StateReader finds and reads d2r-igt's state file below root.
type StateReader struct {
	root string
	path string
}

// NewStateReader returns a reader that searches below root (/mnt in the runtime).
func NewStateReader(root string) *StateReader { return &StateReader{} }

// Read returns the current state; without a fresh state file it returns State{}.
// It logs each change of status once.
func (r *StateReader) Read(now time.Time, log func(string)) State { return State{} }

func parseState(data string) State { return State{} }
