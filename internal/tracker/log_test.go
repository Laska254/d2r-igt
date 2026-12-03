package tracker

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// The runner reads these lines to see Load Removal at work: one per change,
// in glossary words, never one per Check.
func TestObserveLogsEachChangeOnce(t *testing.T) {
	var logged bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	tracker := New(log, true, &fakeSink{})

	tracker.Observe(start, LoadingScreen)
	tracker.Observe(start.Add(time.Second), LoadingScreen)
	tracker.Observe(start.Add(2*time.Second), Playing)
	tracker.Observe(start.Add(3*time.Second), Playing)

	lines := strings.Split(strings.TrimSpace(logged.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("log has %d lines, want 2 (one pause, one resume):\n%s", len(lines), logged.String())
	}
	for i, want := range []string{"Loading Screen: Game Time paused", "Loading Screen ended: Game Time resumed"} {
		if !strings.Contains(lines[i], want) {
			t.Errorf("line %d = %q, want it to contain %q", i+1, lines[i], want)
		}
	}
}
