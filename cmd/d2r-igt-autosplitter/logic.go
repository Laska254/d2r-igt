package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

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
// starts the Timer for each new Run d2r-igt starts.
type Splitter struct {
	inRun   bool
	applied bool  // loading state last applied to the current Run
	run     int64 // latest Run ID seen
	runSeen bool  // run holds a value read from d2r-igt
}

// Update applies d2r-igt's state to the Timer.
func (s *Splitter) Update(timer Timer, state State) {
	if state.Live {
		newRun := s.runSeen && state.Run != 0 && state.Run != s.run
		s.run, s.runSeen = state.Run, true
		if newRun {
			// A new character: replace whatever Run is running. Pausing
			// initialises Game Time; in Real Time mode (not loading) it is
			// resumed at once.
			timer.Reset()
			timer.Start()
			timer.PauseGameTime()
			if !state.Loading {
				timer.ResumeGameTime()
			}
			s.inRun, s.applied = true, state.Loading
			return
		}
	}
	loading := state.Live && state.Loading

	switch timer.State() {
	case Running, Paused:
	default:
		s.inRun = false
		return
	}

	if !s.inRun {
		// New Run: Game Time starts uninitialised. Pausing initialises it;
		// resuming straight away leaves it running from the same time.
		s.inRun = true
		timer.PauseGameTime()
		if !loading {
			timer.ResumeGameTime()
		}
		s.applied = loading
		return
	}

	if loading != s.applied {
		if loading {
			timer.PauseGameTime()
		} else {
			timer.ResumeGameTime()
		}
		s.applied = loading
	}
}

const (
	// staleAfter: a state file not rewritten for this long belongs to a
	// d2r-igt that is no longer running (it rewrites it every second).
	staleAfter = 5 * time.Second
	// rescanEvery limits how often the filesystem is searched for the file.
	rescanEvery = 2 * time.Second
)

// StateReader finds and reads d2r-igt's state file below root, the host
// filesystem as the runtime exposes it (/mnt).
type StateReader struct {
	root     string
	path     string
	nextScan time.Time
	status   string // last reported status, to log only changes
}

// NewStateReader returns a reader that searches below root.
func NewStateReader(root string) *StateReader {
	return &StateReader{root: root}
}

// Read returns d2r-igt's current state. Without a live state file it reports
// State{}, so Game Time runs normally.
func (r *StateReader) Read(now time.Time, log func(string)) State {
	if r.path == "" && !now.Before(r.nextScan) {
		r.path = r.find()
		r.nextScan = now.Add(rescanEvery)
	}

	state, status := r.read(now)
	if status != "ok" {
		r.path = "" // search again; d2r-igt may come back with a new path
	}
	if status != r.status {
		switch status {
		case "ok":
			log("following d2r-igt state at " + r.path)
		case "missing":
			log("waiting for d2r-igt (no state file found)")
		case "stale":
			log("d2r-igt stopped updating its state; Game Time runs normally")
		}
		r.status = status
	}
	return state
}

func (r *StateReader) read(now time.Time) (State, string) {
	if r.path == "" {
		return State{}, "missing"
	}
	info, err := os.Stat(r.path)
	if err != nil {
		return State{}, "missing"
	}
	if now.Sub(info.ModTime()) > staleAfter {
		return State{}, "stale"
	}
	data, err := os.ReadFile(r.path)
	if err != nil {
		return State{}, "missing"
	}
	return parseState(string(data)), "ok"
}

// parseState reads the file format written by d2r-igt's StateFile.
func parseState(data string) State {
	state := State{Live: true}
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "loading":
			state.Loading = true
		case strings.HasPrefix(line, "run="):
			// A malformed id reads as 0: no Run.
			state.Run, _ = strconv.ParseInt(strings.TrimPrefix(line, "run="), 10, 64)
		}
	}
	return state
}

// find returns the most recently written state file, or "".
func (r *StateReader) find() string {
	var candidates []string
	// d2r-igt's default paths: $XDG_RUNTIME_DIR/d2r-igt/state or
	// /tmp/d2r-igt/state.
	for _, pattern := range []string{"run/user/*/d2r-igt/state", "tmp/d2r-igt/state"} {
		// The patterns are constant, so Glob cannot fail.
		matches, _ := filepath.Glob(filepath.Join(r.root, pattern))
		candidates = append(candidates, matches...)
	}
	best, bestTime := "", time.Time{}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.ModTime().After(bestTime) {
			best, bestTime = candidate, info.ModTime()
		}
	}
	return best
}
