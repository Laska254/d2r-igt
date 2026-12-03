package timer

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// startState runs a StateFile on path with a short heartbeat and returns a
// stop function that ends Run and returns its result.
func startState(t *testing.T, f *StateFile) (stop func() error) {
	t.Helper()
	f.heartbeat = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.Run(ctx) }()
	var once sync.Once
	var err error
	stop = func() error {
		once.Do(func() {
			cancel()
			select {
			case err = <-done:
			case <-time.After(5 * time.Second):
				t.Error("Run did not return after its context ended")
			}
		})
		return err
	}
	t.Cleanup(func() { _ = stop() })
	return stop
}

// waitContent waits until the file holds want.
func waitContent(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	got := ""
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(path); err == nil {
			got = string(data)
			if got == want {
				return
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("state file = %q, want %q", got, want)
}

func waitGone(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("%s still exists", path)
}

func TestDefaultStatePathUsesTheRuntimeDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	if got, want := DefaultStatePath(), filepath.Join(dir, "d2r-igt", "state"); got != want {
		t.Errorf("DefaultStatePath() = %q, want %q", got, want)
	}
}

func TestDefaultStatePathFallsBackToTheTempDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("TMPDIR", dir)
	if got, want := DefaultStatePath(), filepath.Join(dir, "d2r-igt", "state"); got != want {
		t.Errorf("DefaultStatePath() = %q, want %q", got, want)
	}
}

// Before anything is set, the file says playing with no Run.
func TestStateFileStartsAsPlayingWithoutARun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	startState(t, NewStateFile(path, quietLog()))
	waitContent(t, path, "playing\nrun=0\n")
}

// Run creates the missing folders of the path.
func TestStateFileCreatesItsFolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "b", "state")
	startState(t, NewStateFile(path, quietLog()))
	waitContent(t, path, "playing\nrun=0\n")
}

func TestStateFileFollowsSetLoading(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	f := NewStateFile(path, quietLog())
	startState(t, f)
	waitContent(t, path, "playing\nrun=0\n")
	f.SetLoading(true)
	waitContent(t, path, "loading\nrun=0\n")
	f.SetLoading(false)
	waitContent(t, path, "playing\nrun=0\n")
}

// StartRun sets the state from paused and publishes the Run ID, which is the
// current time in milliseconds.
func TestStateFileStartRunPublishesTheRunID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	f := NewStateFile(path, quietLog())
	f.now = func() time.Time { return time.UnixMilli(1764490000123) }
	startState(t, f)
	f.StartRun(true)
	waitContent(t, path, "loading\nrun=1764490000123\n")
	f.StartRun(false)
	waitContent(t, path, "playing\nrun=1764490000124\n")
}

// A clock that stands still or goes back never repeats or lowers a Run ID.
func TestStartRunIDsIncreaseWhenTheClockDoesNot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	f := NewStateFile(path, quietLog())
	times := []int64{5000, 5000, 4000, 9000}
	i := 0
	f.now = func() time.Time { t := times[i]; i++; return time.UnixMilli(t) }
	startState(t, f)
	for _, want := range []int64{5000, 5001, 5002, 9000} {
		f.StartRun(false)
		waitContent(t, path, fmt.Sprintf("playing\nrun=%d\n", want))
	}
}

// With the real clock the IDs are close to now and strictly increasing.
func TestStartRunIDsIncreaseWithTheRealClock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	f := NewStateFile(path, quietLog())
	startState(t, f)
	waitContent(t, path, "playing\nrun=0\n")
	before := time.Now().UnixMilli()
	last := int64(0)
	for range 20 {
		f.StartRun(false)
		var id int64
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) && id <= last {
			data, _ := os.ReadFile(path)
			if _, rest, ok := strings.Cut(string(data), "run="); ok {
				id, _ = strconv.ParseInt(strings.TrimSpace(rest), 10, 64)
			}
			time.Sleep(time.Millisecond)
		}
		if id <= last {
			t.Fatalf("run ID = %d after %d, want it to increase", id, last)
		}
		if last == 0 && id < before {
			t.Fatalf("first run ID = %d, want at least the time before it, %d", id, before)
		}
		last = id
	}
}

// The file is rewritten every heartbeat, so a vanished file comes back.
func TestStateFileIsRewrittenEveryHeartbeat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	startState(t, NewStateFile(path, quietLog()))
	waitContent(t, path, "playing\nrun=0\n")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	waitContent(t, path, "playing\nrun=0\n")
}

// The file is removed when Run returns, and no temporary file stays behind.
func TestStateFileIsRemovedOnExit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state")
	f := NewStateFile(path, quietLog())
	stop := startState(t, f)
	f.SetLoading(true)
	waitContent(t, path, "loading\nrun=0\n")
	if err := stop(); err != nil {
		t.Errorf("Run error = %v, want nil", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("folder holds %d entries after Run returned, want none", len(entries))
	}
}

// A reader never sees partial content, however fast the state changes.
func TestStateFileIsReplacedAtomically(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	f := NewStateFile(path, quietLog())
	startState(t, f)
	waitContent(t, path, "playing\nrun=0\n")
	valid := regexp.MustCompile(`^(loading|playing)\nrun=\d+\n$`)
	stopWriting := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stopWriting:
				return
			default:
			}
			f.StartRun(i%2 == 0)
			f.SetLoading(i%3 == 0)
		}
	}()
	reads := 0
	for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); {
		data, err := os.ReadFile(path)
		if err != nil {
			continue // between the rename and nothing: not partial content
		}
		reads++
		if !valid.Match(data) {
			t.Fatalf("read partial state %q", data)
		}
	}
	close(stopWriting)
	wg.Wait()
	if reads == 0 {
		t.Fatal("the file was never readable")
	}
}

// SetLoading and StartRun never block while Run is not reading, and the
// latest state wins once it is.
func TestStateChangesWithoutRunNeverBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	f := NewStateFile(path, quietLog())
	f.now = func() time.Time { return time.UnixMilli(7000) }
	done := make(chan struct{})
	go func() {
		for range 100 {
			f.SetLoading(true)
			f.SetLoading(false)
		}
		f.StartRun(true)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("SetLoading or StartRun blocked without Run")
	}
	startState(t, f)
	waitContent(t, path, "loading\nrun=7000\n")
}

// When the folder cannot be created Run returns the error at once and writes
// nothing.
func TestStateFileRunFailsWhenTheFolderCannotBeCreated(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f := NewStateFile(filepath.Join(blocker, "d2r-igt", "state"), quietLog())
	done := make(chan error, 1)
	go func() { done <- f.Run(context.Background()) }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("Run error = nil, want the folder error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return when the folder cannot be created")
	}
}

// A write that fails is logged once per streak, not on every heartbeat, and
// the file appears once writing works again.
func TestStateFileLogsAFailingWriteOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	// A non-empty folder at the path makes the rename fail.
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	logs := &lockedBuffer{}
	f := NewStateFile(path, slog.New(slog.NewTextHandler(logs, nil)))
	startState(t, f)
	time.Sleep(200 * time.Millisecond) // about ten heartbeats
	if n := strings.Count(logs.String(), "cannot write state file"); n != 1 {
		t.Fatalf("failing write logged %d times, want once; log: %s", n, logs.String())
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	waitContent(t, path, "playing\nrun=0\n")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if n := strings.Count(logs.String(), "cannot write state file"); n != 2 {
		t.Fatalf("second failing streak: logged %d times in total, want 2", n)
	}
}
