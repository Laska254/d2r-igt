package timer

import (
	"io"
	"log/slog"
	"testing"
	"time"
)

// A wake-up that changes nothing sends nothing and keeps the connection usable.
func TestWakeWithoutChangeSendsNothing(t *testing.T) {
	f := listenFake(t, "127.0.0.1:0")
	l, _, _, _ := startLiveSplitClient(t, f.addr())
	c := f.accept(t)
	c.expect(t, lsResume)
	l.changed <- struct{}{}
	for len(l.changed) > 0 {
		time.Sleep(time.Millisecond)
	}
	l.SetLoading(true)
	c.expect(t, lsInit, lsPause)
}

// Changes made while Run is not reading coalesce into one pending wake-up,
// so SetLoading and StartRun never block, and the latest state is kept.
func TestChangesWhileNotReadingNeverBlock(t *testing.T) {
	l := NewLiveSplit("127.0.0.1:0", slog.New(slog.NewTextHandler(io.Discard, nil)))
	l.SetLoading(true)
	l.SetLoading(false)
	l.StartRun(true)
	if n := len(l.changed); n != 1 {
		t.Fatalf("pending wake-ups = %d, want 1", n)
	}
	if loading, runs, paused := l.state(); loading != true || runs != 1 || paused != true {
		t.Fatalf("state = (%v, %d, %v), want (true, 1, true)", loading, runs, paused)
	}
}
