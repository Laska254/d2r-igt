package timer

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Heartbeat is how often the state file is rewritten while unchanged.
const Heartbeat = time.Second

// StateFile publishes the loading state as a small file for readers that
// cannot take network connections, such as the Auto Splitter of the OBS
// plugin (ADR-0003). The file holds two lines:
//
//	loading            (or "playing")
//	run=1764490000123  (when the latest Run was started; 0 = none yet)
//
// It is rewritten atomically on every change and every Heartbeat, and removed
// when Run returns.
type StateFile struct {
	path      string
	log       *slog.Logger
	heartbeat time.Duration
	now       func() time.Time

	mu      sync.Mutex
	loading bool
	run     int64
	changed chan struct{}
}

// DefaultStatePath is $XDG_RUNTIME_DIR/d2r-igt/state, or d2r-igt/state in the
// temporary directory when XDG_RUNTIME_DIR is unset.
func DefaultStatePath() string {
	return ""
}

// NewStateFile returns a writer for path; start it with Run.
func NewStateFile(path string, log *slog.Logger) *StateFile {
	return &StateFile{path: path, log: log, heartbeat: Heartbeat, now: time.Now, changed: make(chan struct{}, 1)}
}

// SetLoading records the state; Run writes it. It never blocks.
func (f *StateFile) SetLoading(loading bool) {}

// StartRun publishes a new Run ID, the larger of now in milliseconds and the
// last ID plus 1; with paused the state is loading. It never blocks.
func (f *StateFile) StartRun(paused bool) {}

// Run creates the folder of the file, writes the state on every change and
// every heartbeat until ctx ends, then removes the file and returns nil. It
// returns an error, without writing, when the folder cannot be created. A
// failing write is logged once per streak.
func (f *StateFile) Run(ctx context.Context) error {
	return nil
}
