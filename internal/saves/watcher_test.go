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

// Only Name.d2s and Name<digits>.ctlo count: a .ctlo without digits, other
// extensions and folders are ignored.
func TestWatcherIgnoresOtherFiles(t *testing.T) {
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

// An Online Character's creation adds Name<digits>.ctlo (0 bytes) and
// Name<digits>.keyo. The reported name is Name: the digits are cut off.
// Rests on the #13 Live check's observation only (test225105533.ctlo).
func TestWatcherReportsANewOnlineCharacterOnce(t *testing.T) {
	dir := t.TempDir()
	got := startWatcher(t, dir, quiet())
	got.sync(t, dir)
	touch(t, dir, "test225105533.keyo")
	touch(t, dir, "test225105533.ctlo")
	got.waitFor(t, "test")
	got.expect(t, "test")
	// D2R touching the file again is not a new character.
	touch(t, dir, "test225105533.ctlo")
	got.expect(t, "test")
}

func TestWatcherIgnoresOnlineCharactersPresentAtTheFirstRead(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "Old111.ctlo")
	touch(t, dir, "Older222.ctlo")
	got := startWatcher(t, dir, quiet())
	got.expect(t)
	touch(t, dir, "New333.ctlo")
	got.waitFor(t, "New")
}

// Shared Stash tabs are not characters; a real one after them still counts.
func TestWatcherIgnoresSharedStashTabs(t *testing.T) {
	dir := t.TempDir()
	got := startWatcher(t, dir, quiet())
	got.sync(t, dir)
	touch(t, dir, "stash225105533.ctlo")
	touch(t, dir, "stash_II225105533.ctlo")
	got.expect(t)
	touch(t, dir, "Hero225105534.ctlo")
	got.waitFor(t, "Hero")
	got.expect(t, "Hero")
}

// swapIn makes link point at a new folder holding files, in one atomic step,
// so the Watcher sees all of them appear in a single listing.
func swapIn(t *testing.T, link string, files ...string) {
	t.Helper()
	target := t.TempDir()
	for _, f := range files {
		touch(t, target, f)
	}
	tmp := link + ".new"
	if err := os.Symlink(target, tmp); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, link); err != nil {
		t.Fatal(err)
	}
}

// A new PC or a wiped cache makes every Online Character's .ctlo appear at
// once: that starts nothing. Rests on the Live check's observation (11 files);
// the threshold of "several" is the tester's reading: three or more.
func TestWatcherIgnoresABatchOfNewOnlineCharacters(t *testing.T) {
	link := filepath.Join(t.TempDir(), "Saves")
	first := t.TempDir()
	if err := os.Symlink(first, link); err != nil {
		t.Fatal(err)
	}
	got := startWatcher(t, link, quiet())
	got.sync(t, link)
	var batch []string
	for i := range 11 {
		batch = append(batch, "Char"+strconv.Itoa(100+i)+".ctlo")
	}
	batch = append(batch, "stash225105533.ctlo", "stash_II225105533.ctlo")
	swapIn(t, link, batch...)
	got.sync(t, link)
	got.expect(t)
	// The batch is known now: one more new character still fires, once.
	touch(t, link, "Fresh999.ctlo")
	got.waitFor(t, "Fresh")
	got.expect(t, "Fresh")
}

// A deleted Online Character, created again, is reported again.
func TestWatcherReportsARecreatedOnlineCharacterAgain(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "Hero123.ctlo")
	got := startWatcher(t, dir, quiet())
	got.sync(t, dir)
	if err := os.Remove(filepath.Join(dir, "Hero123.ctlo")); err != nil {
		t.Fatal(err)
	}
	got.sync(t, dir)
	touch(t, dir, "Hero123.ctlo") // same file name
	got.waitFor(t, "Hero")
	// D2R gives a re-created character new digits.
	touch(t, dir, "Hero456.ctlo")
	got.waitFor(t, "Hero", "Hero")
	got.expect(t, "Hero", "Hero")
}

// Offline and Online Characters share one Watcher and are reported in order.
func TestWatcherReportsOfflineAndOnlineCharacters(t *testing.T) {
	dir := t.TempDir()
	got := startWatcher(t, dir, quiet())
	got.sync(t, dir)
	touch(t, dir, "Off.d2s")
	got.waitFor(t, "Off")
	touch(t, dir, "On123.ctlo")
	got.waitFor(t, "Off", "On")
}

// A .ctlo name without digits is not an Online Character's creation.
func TestWatcherIgnoresACtloNameWithoutDigits(t *testing.T) {
	dir := t.TempDir()
	got := startWatcher(t, dir, quiet())
	got.sync(t, dir)
	touch(t, dir, "Online.ctlo")
	touch(t, dir, "123.ctlo")
	got.expect(t)
	touch(t, dir, "Real1.ctlo")
	got.waitFor(t, "Real")
}

// With OnOnline set, Online Characters go there and onNew gets Offline ones only.
func TestWatcherSendsOnlineCharactersToOnOnline(t *testing.T) {
	dir := t.TempDir()
	offline, online := &names{}, &names{}
	ctx, cancel := context.WithCancel(context.Background())
	w := &Watcher{Dir: dir, Interval: pollEvery, Log: quiet(), OnOnline: online.add}
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx, offline.add) }()
	t.Cleanup(func() { cancel(); <-done })
	offline.sync(t, dir)
	touch(t, dir, "On123.ctlo")
	online.waitFor(t, "On")
	touch(t, dir, "Off.d2s")
	offline.waitFor(t, "Off")
	online.expect(t, "On")
	offline.expect(t, "Off")
}
