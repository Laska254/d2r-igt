package tracker

import (
	"bytes"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fakeSink records the commands it gets, in order.
type fakeSink struct {
	calls []string
}

func (sink *fakeSink) SetLoading(loading bool) {
	if loading {
		sink.calls = append(sink.calls, "pause")
		return
	}
	sink.calls = append(sink.calls, "resume")
}

func (sink *fakeSink) StartRun(paused bool) {
	if paused {
		sink.calls = append(sink.calls, "start paused")
		return
	}
	sink.calls = append(sink.calls, "start")
}

// expect fails unless the Sink got exactly want since the last expect, then
// forgets the calls.
func (sink *fakeSink) expect(t *testing.T, step string, want ...string) {
	t.Helper()
	if len(sink.calls) != 0 || len(want) != 0 {
		if !reflect.DeepEqual(sink.calls, want) {
			t.Errorf("%s: calls = %q, want %q", step, sink.calls, want)
		}
	}
	sink.calls = nil
}

func quietLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// start is an arbitrary fixed moment; tests never read the clock.
var start = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func TestObserveForwardsOnlyChanges(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.Observe(start, false)
	sink.expect(t, "playing at start")
	tracker.Observe(start.Add(time.Second), true)
	sink.expect(t, "Loading Screen appears", "pause")
	tracker.Observe(start.Add(2*time.Second), true)
	sink.expect(t, "Loading Screen still shown")
	tracker.Observe(start.Add(3*time.Second), false)
	sink.expect(t, "Loading Screen ends", "resume")
	tracker.Observe(start.Add(4*time.Second), false)
	sink.expect(t, "still playing")
}

func TestObserveForwardsToEverySink(t *testing.T) {
	first, second := &fakeSink{}, &fakeSink{}
	tracker := New(quietLog(), true, first, second)

	tracker.Observe(start, true)
	tracker.Observe(start.Add(time.Second), false)
	tracker.StartRun(start.Add(2*time.Second), "Hero")

	want := []string{"pause", "resume", "start paused"}
	for name, sink := range map[string]*fakeSink{"first": first, "second": second} {
		if !reflect.DeepEqual(sink.calls, want) {
			t.Errorf("%s Sink: calls = %q, want %q", name, sink.calls, want)
		}
	}
}

func TestStartRunStartsPausedInGameTimeMode(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.StartRun(start, "Hero")
	sink.expect(t, "new Offline Character", "start paused")

	// Game Time is already paused: the creation Loading Screen sends nothing,
	// the gameplay after it resumes Game Time.
	tracker.Observe(start.Add(StartHold), true)
	sink.expect(t, "creation Loading Screen")
	tracker.Observe(start.Add(2*StartHold), false)
	sink.expect(t, "gameplay", "resume")
}

func TestStartRunResumesWithoutLoadingScreen(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.StartRun(start, "Hero")
	sink.expect(t, "new Offline Character", "start paused")
	tracker.Observe(start.Add(StartHold), false)
	sink.expect(t, "first Check after the hold", "resume")
}

func TestStartRunHoldsChecksFor500Milliseconds(t *testing.T) {
	cases := []struct {
		name    string
		after   time.Duration
		resumed bool
	}{
		{"right away", 0, false},
		{"halfway", 250 * time.Millisecond, false},
		{"just before the end", 500*time.Millisecond - time.Nanosecond, false},
		{"at the end", 500 * time.Millisecond, true},
		{"after the end", 750 * time.Millisecond, true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			sink := &fakeSink{}
			tracker := New(quietLog(), true, sink)

			tracker.StartRun(start, "Hero")
			sink.expect(t, "new Offline Character", "start paused")
			tracker.Observe(start.Add(test.after), false)
			if test.resumed {
				sink.expect(t, "playing Check", "resume")
			} else {
				sink.expect(t, "playing Check")
			}
		})
	}
}

func TestStartRunDuringRunEndsItAndHoldsAgain(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.StartRun(start, "Hero")
	tracker.Observe(start.Add(StartHold), false)
	sink.expect(t, "first Run", "start paused", "resume")

	// A mule created mid-Run ends that Run and starts a new one, paused.
	mule := start.Add(time.Minute)
	tracker.StartRun(mule, "Mule")
	sink.expect(t, "second Offline Character", "start paused")
	tracker.Observe(mule.Add(StartHold/2), false)
	sink.expect(t, "Check during the new hold")
	tracker.Observe(mule.Add(StartHold), false)
	sink.expect(t, "Check after the new hold", "resume")
}

func TestStartRunRestartsTheHold(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.StartRun(start, "Hero")
	second := start.Add(StartHold / 2)
	tracker.StartRun(second, "Mule")
	sink.expect(t, "two Offline Characters", "start paused", "start paused")

	// The first hold is over, the second is not.
	tracker.Observe(start.Add(StartHold), false)
	sink.expect(t, "Check inside the second hold")
	tracker.Observe(second.Add(StartHold), false)
	sink.expect(t, "Check after the second hold", "resume")
}

func TestStartRunWhileLoadingStaysPaused(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.Observe(start, true)
	sink.expect(t, "Loading Screen", "pause")
	tracker.StartRun(start.Add(time.Second), "Hero")
	sink.expect(t, "new Offline Character", "start paused")
	tracker.Observe(start.Add(time.Second+StartHold), true)
	sink.expect(t, "creation Loading Screen")
	tracker.Observe(start.Add(time.Second+2*StartHold), false)
	sink.expect(t, "gameplay", "resume")
}

func TestRealTimeModeNeverPausesGameTime(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), false, sink)

	tracker.Observe(start, true)
	sink.expect(t, "Loading Screen before a Run")
	tracker.StartRun(start.Add(time.Second), "Hero")
	sink.expect(t, "new Offline Character", "start")
	tracker.Observe(start.Add(time.Second+StartHold), true)
	tracker.Observe(start.Add(time.Second+2*StartHold), false)
	tracker.Observe(start.Add(time.Second+3*StartHold), true)
	sink.expect(t, "Checks during the Run")
}

func TestRealTimeModeHasNoHold(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), false, sink)

	tracker.StartRun(start, "Hero")
	tracker.StartRun(start.Add(time.Millisecond), "Mule")
	sink.expect(t, "two Offline Characters", "start", "start")
}

// The Game Window closing means no Checks until it reopens. The same Tracker
// carries on: what it last told the Sinks still holds, so the first Check
// after the reopen is compared with that, not with a fresh "playing" state.
// The prototype once forgot it and left the Timer stuck paused.
func TestStateSurvivesGameWindowReopen(t *testing.T) {
	cases := []struct {
		name string
		// before drives the Tracker until the Game Window closes, returning
		// the commands it should have sent by then.
		before func(tracker *Tracker) []string
		// reopened is the first Check after the Game Window reopens, a
		// minute later.
		reopened bool
		want     []string
	}{
		{
			name: "closed on a Loading Screen, reopens playing",
			before: func(tracker *Tracker) []string {
				tracker.Observe(start, true)
				return []string{"pause"}
			},
			reopened: false,
			want:     []string{"resume"},
		},
		{
			name: "closed on a Loading Screen, reopens on one",
			before: func(tracker *Tracker) []string {
				tracker.Observe(start, true)
				return []string{"pause"}
			},
			reopened: true,
			want:     nil,
		},
		{
			name: "closed playing, reopens on a Loading Screen",
			before: func(tracker *Tracker) []string {
				tracker.Observe(start, true)
				tracker.Observe(start.Add(time.Second), false)
				return []string{"pause", "resume"}
			},
			reopened: true,
			want:     []string{"pause"},
		},
		{
			name: "closed playing, reopens playing",
			before: func(tracker *Tracker) []string {
				tracker.Observe(start, true)
				tracker.Observe(start.Add(time.Second), false)
				return []string{"pause", "resume"}
			},
			reopened: false,
			want:     nil,
		},
		{
			name: "closed right after a new Offline Character, reopens playing",
			before: func(tracker *Tracker) []string {
				tracker.StartRun(start, "Hero")
				return []string{"start paused"}
			},
			reopened: false,
			want:     []string{"resume"},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			sink := &fakeSink{}
			tracker := New(quietLog(), true, sink)

			sink.expect(t, "before the Game Window closes", test.before(tracker)...)
			// No Checks while the Game Window is gone.
			reopen := start.Add(time.Minute)
			tracker.Observe(reopen, test.reopened)
			sink.expect(t, "first Check after the reopen", test.want...)
			tracker.Observe(reopen.Add(time.Second), test.reopened)
			sink.expect(t, "second Check after the reopen")
		})
	}
}

func TestStartRunLogsTheCharacter(t *testing.T) {
	var logged bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	tracker := New(log, true, &fakeSink{})

	tracker.StartRun(start, "Hero")
	if !strings.Contains(logged.String(), "Hero") {
		t.Errorf("log = %q, want it to name the character %q", logged.String(), "Hero")
	}
}
