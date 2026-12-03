package saves

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	pollEvery = 5 * time.Millisecond
	// settle is long enough for the Watcher to list the folder several times.
	settle  = 100 * time.Millisecond
	timeout = 5 * time.Second
)

type names struct {
	mu     sync.Mutex
	got    []string
	probes map[int]bool // sequence numbers of the probe characters reported
	next   int          // sequence number of the next probe to create
}

// probePrefix names the characters sync creates; add keeps them out of got.
const probePrefix = "probe-"

func (n *names) add(name string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if seq, ok := strings.CutPrefix(name, probePrefix); ok {
		i, err := strconv.Atoi(seq)
		if err == nil {
			if n.probes == nil {
				n.probes = map[int]bool{}
			}
			n.probes[i] = true
			return
		}
	}
	n.got = append(n.got, name)
}

// reportedSince says whether a probe with sequence number from or later was reported.
func (n *names) reportedSince(from int) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for i := range n.probes {
		if i >= from {
			return true
		}
	}
	return false
}

// sync returns once the Watcher has listed dir after the call began, with no
// sleeping: it creates probe characters in dir until one is reported, and a
// probe is reported only by a listing that happened after its creation.
// Names created before sync and files removed before it are therefore known
// to the Watcher on return.
func (n *names) sync(t *testing.T, dir string) {
	t.Helper()
	n.mu.Lock()
	from := n.next
	n.mu.Unlock()
	deadline := time.Now().Add(timeout)
	for !n.reportedSince(from) {
		if time.Now().After(deadline) {
			t.Fatal("the Watcher did not list the folder")
		}
		n.mu.Lock()
		i := n.next
		n.next++
		n.mu.Unlock()
		touch(t, dir, probePrefix+strconv.Itoa(i)+".d2s")
		time.Sleep(time.Millisecond)
	}
}

func (n *names) list() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.got)
}

// waitFor fails unless got becomes want within timeout.
func (n *names) waitFor(t *testing.T, want ...string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !slices.Equal(n.list(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("reported %q, want %q", n.list(), want)
		}
		time.Sleep(time.Millisecond)
	}
}

// expect fails unless exactly want has been reported once settle has passed.
func (n *names) expect(t *testing.T, want ...string) {
	t.Helper()
	time.Sleep(settle)
	if got := n.list(); !slices.Equal(got, want) {
		t.Fatalf("reported %q, want %q", got, want)
	}
}

type syncBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// startWatcher runs a Watcher on dir until the test ends.
func startWatcher(t *testing.T, dir string, log *slog.Logger) *names {
	t.Helper()
	got := &names{}
	ctx, cancel := context.WithCancel(context.Background())
	w := &Watcher{Dir: dir, Interval: pollEvery, Log: log}
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Run(ctx, got.add)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(timeout):
			t.Error("Run did not return after its context ended")
		}
	})
	return got
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)) }

func touch(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWatcherReportsANewCharacterOnce(t *testing.T) {
	dir := t.TempDir()
	got := startWatcher(t, dir, quiet())
	got.sync(t, dir)
	touch(t, dir, "Hero.d2s")
	got.waitFor(t, "Hero")
	got.expect(t, "Hero")
	// D2R updates the file in place: that is not a new character.
	if err := os.WriteFile(filepath.Join(dir, "Hero.d2s"), []byte("more"), 0o644); err != nil {
		t.Fatal(err)
	}
	got.expect(t, "Hero")
}

func TestWatcherIgnoresCharactersPresentAtTheFirstRead(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "Old.d2s")
	touch(t, dir, "Older.d2s")
	got := startWatcher(t, dir, quiet())
	got.expect(t)
	touch(t, dir, "New.d2s")
	got.waitFor(t, "New")
}

func TestWatcherReportsARecreatedNameAgain(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "Hero.d2s")
	got := startWatcher(t, dir, quiet())
	got.sync(t, dir)
	if err := os.Remove(filepath.Join(dir, "Hero.d2s")); err != nil {
		t.Fatal(err)
	}
	got.sync(t, dir)
	touch(t, dir, "Hero.d2s")
	got.waitFor(t, "Hero")
	got.expect(t, "Hero")
}

func TestWatcherReportsEachOfSeveralNewCharacters(t *testing.T) {
	dir := t.TempDir()
	got := startWatcher(t, dir, quiet())
	got.sync(t, dir)
	touch(t, dir, "A.d2s")
	got.waitFor(t, "A")
	touch(t, dir, "B.d2s")
	got.waitFor(t, "A", "B")
}

// Online Characters have only 0-byte .ctlo files; they never start a Run.
func TestWatcherIgnoresOnlineCharactersAndOtherFiles(t *testing.T) {
	dir := t.TempDir()
	got := startWatcher(t, dir, quiet())
	got.sync(t, dir)
	touch(t, dir, "Online.ctlo")
	touch(t, dir, "Hero.key")
	touch(t, dir, "Hero.d2s.bak")
	touch(t, dir, "d2s")
	if err := os.Mkdir(filepath.Join(dir, "Folder.d2s"), 0o755); err != nil {
		t.Fatal(err)
	}
	got.expect(t)
	touch(t, dir, "Real.d2s")
	got.waitFor(t, "Real")
}

// waitWarnings fails unless the log holds want warnings within timeout.
func waitWarnings(t *testing.T, buf *syncBuf, want int) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for strings.Count(buf.String(), warning) != want {
		if time.Now().After(deadline) {
			t.Fatalf("warned %d times, want %d; log:\n%s", strings.Count(buf.String(), warning), want, buf.String())
		}
		time.Sleep(time.Millisecond)
	}
}

// mkdirWith puts dir in place already holding the named characters, in one
// step, so the Watcher never lists it half filled.
func mkdirWith(t *testing.T, dir string, files ...string) {
	t.Helper()
	tmp := t.TempDir()
	for _, f := range files {
		touch(t, tmp, f)
	}
	if err := os.Rename(tmp, dir); err != nil {
		t.Fatal(err)
	}
}

const warning = "cannot read the Save Folder"

func TestWatcherWaitsForAMissingFolderAndWarnsOncePerStreak(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "Saves")
	buf := &syncBuf{}
	got := startWatcher(t, dir, slog.New(slog.NewTextHandler(buf, nil)))
	waitWarnings(t, buf, 1)
	// Several more listings of the missing folder add no warning.
	time.Sleep(settle)
	waitWarnings(t, buf, 1)
	mkdirWith(t, dir, "Old.d2s")
	// Old was there at the first successful read: not reported.
	got.sync(t, dir)
	touch(t, dir, "New.d2s")
	got.waitFor(t, "New")

	// A folder that vanishes and returns starts a new streak, and what was
	// known before is still known.
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	waitWarnings(t, buf, 2)
	mkdirWith(t, dir, "Old.d2s")
	got.sync(t, dir)
	got.expect(t, "New")
}

func TestWatcherRunReturnsWhenTheContextIsAlreadyDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := &Watcher{Dir: t.TempDir(), Interval: time.Hour, Log: quiet()}
	done := make(chan struct{})
	go func() { w.Run(ctx, func(string) {}); close(done) }()
	select {
	case <-done:
	case <-time.After(timeout):
		t.Fatal("Run did not return")
	}
}
