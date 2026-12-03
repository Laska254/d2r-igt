package timer

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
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
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "d2r-igt", "state")
}

// NewStateFile returns a writer for path; start it with Run.
func NewStateFile(path string, log *slog.Logger) *StateFile {
	return &StateFile{path: path, log: log, heartbeat: Heartbeat, now: time.Now, changed: make(chan struct{}, 1)}
}

// SetLoading records the state; Run writes it. It never blocks.
func (f *StateFile) SetLoading(loading bool) {
	f.mu.Lock()
	f.loading = loading
	f.mu.Unlock()
	f.notify()
}

// StartRun publishes a new Run ID, the larger of now in milliseconds and the
// last ID plus 1; with paused the state is loading. It never blocks.
func (f *StateFile) StartRun(paused bool) {
	now := f.now().UnixMilli()
	f.mu.Lock()
	f.loading = paused
	f.run = max(now, f.run+1)
	f.mu.Unlock()
	f.notify()
}

func (f *StateFile) notify() {
	select {
	case f.changed <- struct{}{}:
	default:
	}
}

// Run creates the folder of the file, writes the state on every change and
// every heartbeat until ctx ends, then removes the file and returns nil. It
// returns an error, without writing, when the folder cannot be created. A
// failing write is logged once per streak.
func (f *StateFile) Run(ctx context.Context) error {
	if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
		return err
	}
	defer os.Remove(f.path)

	tick := time.NewTicker(f.heartbeat)
	defer tick.Stop()
	failing := false
	for {
		f.mu.Lock()
		loading, run := f.loading, f.run
		f.mu.Unlock()
		if err := f.write(loading, run); err != nil {
			if !failing {
				f.log.Warn("cannot write state file", "path", f.path, "err", err)
			}
			failing = true
		} else {
			failing = false
		}

		select {
		case <-ctx.Done():
			return nil
		case <-f.changed:
		case <-tick.C:
		}
	}
}

// write replaces the file atomically, so readers never see partial content.
func (f *StateFile) write(loading bool, run int64) error {
	state := "playing"
	if loading {
		state = "loading"
	}
	data := fmt.Sprintf("%s\nrun=%d\n", state, run)
	// A random name made with O_EXCL: a planted symlink is never followed,
	// and the rename stays within one folder, so it is atomic.
	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".state-*")
	if err != nil {
		return err
	}
	err = tmp.Chmod(0o644)
	if err == nil {
		_, err = tmp.WriteString(data)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), f.path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
