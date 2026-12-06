package tracker

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// An Online Character's creation only arms the Run: the lobby comes first and
// the runner clicks Play whenever ready. The Run starts at the Loading Screen
// after the click, and Game Time runs when that Loading Screen ends.
func TestArmStartsTheRunAtTheNextLoadingScreen(t *testing.T) {
	sink := &fakeSink{}
	tr := New(quietLog(), true, sink)
	tr.Arm(start, "Hero")
	sink.expect(t, "arm")
	// The lobby and a long wait: Playing Checks start nothing.
	tr.Observe(start.Add(time.Minute), Playing)
	sink.expect(t, "lobby")
	tr.Observe(start.Add(10*time.Minute), LoadingScreen)
	sink.expect(t, "play click", "start paused")
	tr.Observe(start.Add(10*time.Minute+5*time.Second), Playing)
	sink.expect(t, "loading ends", "resume")
	// One arm, one Run: the next Loading Screen only pauses.
	tr.Observe(start.Add(20*time.Minute), LoadingScreen)
	tr.Observe(start.Add(20*time.Minute+5*time.Second), Playing)
	sink.expect(t, "later loading", "pause", "resume")
}

func TestArmedRunStaysPausedAcrossTheWholeLoadingScreen(t *testing.T) {
	sink := &fakeSink{}
	tr := New(quietLog(), true, sink)
	tr.Arm(start, "Hero")
	tr.Observe(start.Add(time.Second), LoadingScreen)
	tr.Observe(start.Add(2*time.Second), LoadingScreen)
	tr.Observe(start.Add(3*time.Second), LoadingScreen)
	sink.expect(t, "loading", "start paused")
	tr.Observe(start.Add(4*time.Second), Playing)
	sink.expect(t, "ended", "resume")
}

func TestArmTwiceStartsOneRun(t *testing.T) {
	sink := &fakeSink{}
	tr := New(quietLog(), true, sink)
	tr.Arm(start, "A")
	tr.Arm(start.Add(time.Minute), "B")
	tr.Observe(start.Add(2*time.Minute), LoadingScreen)
	tr.Observe(start.Add(3*time.Minute), Playing)
	sink.expect(t, "two arms", "start paused", "resume")
}

// An Offline Character created after the arm starts its own Run at once and
// the arm is gone: the next Loading Screen only pauses. The first half proves
// the arm works at all, so the cancel is not tested against a no-op.
func TestStartRunCancelsAnArmedRun(t *testing.T) {
	sink := &fakeSink{}
	tr := New(quietLog(), true, sink)
	tr.Arm(start, "Online")
	tr.Observe(start.Add(time.Second), LoadingScreen)
	sink.expect(t, "arm works", "start paused")

	tr = New(quietLog(), true, sink)
	tr.Arm(start, "Online")
	tr.StartRun(start.Add(time.Second), "Offline")
	sink.expect(t, "offline", "start paused")
	tr.Observe(start.Add(time.Minute), Playing)
	tr.Observe(start.Add(2*time.Minute), LoadingScreen)
	tr.Observe(start.Add(2*time.Minute+time.Second), Playing)
	sink.expect(t, "loading", "resume", "pause", "resume")
}

// Checks are ignored in Real Time mode, so there is no Loading Screen to wait for.
func TestArmStartsAtOnceInRealTimeMode(t *testing.T) {
	sink := &fakeSink{}
	tr := New(quietLog(), false, sink)
	tr.Arm(start, "Hero")
	sink.expect(t, "arm", "start")
	tr.Observe(start.Add(time.Minute), LoadingScreen)
	sink.expect(t, "loading")
}

func TestArmLogsTheCharacterWhenArmedAndWhenTheRunStarts(t *testing.T) {
	var logged bytes.Buffer
	tr := New(slog.New(slog.NewTextHandler(&logged, nil)), true, &fakeSink{})
	tr.Arm(start, "Hero")
	armed := logged.String()
	if !strings.Contains(armed, "Hero") || !strings.Contains(armed, "Online Character") {
		t.Errorf("log after Arm = %q, want it to name the Online Character and %q", armed, "Hero")
	}
	tr.Observe(start.Add(time.Second), LoadingScreen)
	if !strings.Contains(strings.TrimPrefix(logged.String(), armed), "new Run") {
		t.Errorf("log after the Loading Screen = %q, want a line saying a new Run starts", logged.String())
	}
}
