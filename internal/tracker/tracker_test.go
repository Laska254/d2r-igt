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

// restart feeds the Checks of a restarted D2R from at on, one second apart,
// up to character select, as Live check #41 recorded them: the start-up
// Loading Screen, the title screen, the Loading Screen after a key press,
// then the character screen, which the loop sends as menu (Menu with
// -menu-pause, IgnoredMenu without).
func restart(tracker *Tracker, at time.Time, menu Screen) {
	tracker.Observe(at, LoadingScreen)
	tracker.Observe(at.Add(time.Second), Playing)
	tracker.Observe(at.Add(2*time.Second), LoadingScreen)
	tracker.Observe(at.Add(3*time.Second), menu)
}

func TestObserveForwardsOnlyChanges(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.Observe(start, Playing)
	sink.expect(t, "playing at start")
	tracker.Observe(start.Add(time.Second), LoadingScreen)
	sink.expect(t, "Loading Screen appears", "pause")
	tracker.Observe(start.Add(2*time.Second), LoadingScreen)
	sink.expect(t, "Loading Screen still shown")
	tracker.Observe(start.Add(3*time.Second), Playing)
	sink.expect(t, "Loading Screen ends", "resume")
	tracker.Observe(start.Add(4*time.Second), Playing)
	sink.expect(t, "still playing")
}

func TestObserveForwardsToEverySink(t *testing.T) {
	first, second := &fakeSink{}, &fakeSink{}
	tracker := New(quietLog(), true, first, second)

	tracker.Observe(start, LoadingScreen)
	tracker.Observe(start.Add(time.Second), Playing)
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
	tracker.Observe(start.Add(StartHold), LoadingScreen)
	sink.expect(t, "creation Loading Screen")
	tracker.Observe(start.Add(2*StartHold), Playing)
	sink.expect(t, "gameplay", "resume")
}

func TestStartRunResumesWithoutLoadingScreen(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.StartRun(start, "Hero")
	sink.expect(t, "new Offline Character", "start paused")
	tracker.Observe(start.Add(StartHold), Playing)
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
			tracker.Observe(start.Add(test.after), Playing)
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
	tracker.Observe(start.Add(StartHold), Playing)
	sink.expect(t, "first Run", "start paused", "resume")

	// A mule created mid-Run ends that Run and starts a new one, paused.
	mule := start.Add(time.Minute)
	tracker.StartRun(mule, "Mule")
	sink.expect(t, "second Offline Character", "start paused")
	tracker.Observe(mule.Add(StartHold/2), Playing)
	sink.expect(t, "Check during the new hold")
	tracker.Observe(mule.Add(StartHold), Playing)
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
	tracker.Observe(start.Add(StartHold), Playing)
	sink.expect(t, "Check inside the second hold")
	tracker.Observe(second.Add(StartHold), Playing)
	sink.expect(t, "Check after the second hold", "resume")
}

func TestStartRunWhileLoadingStaysPaused(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.Observe(start, LoadingScreen)
	sink.expect(t, "Loading Screen", "pause")
	tracker.StartRun(start.Add(time.Second), "Hero")
	sink.expect(t, "new Offline Character", "start paused")
	tracker.Observe(start.Add(time.Second+StartHold), LoadingScreen)
	sink.expect(t, "creation Loading Screen")
	tracker.Observe(start.Add(time.Second+2*StartHold), Playing)
	sink.expect(t, "gameplay", "resume")
}

func TestRealTimeModeNeverPausesGameTime(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), false, sink)

	tracker.Observe(start, LoadingScreen)
	sink.expect(t, "Loading Screen before a Run")
	tracker.StartRun(start.Add(time.Second), "Hero")
	sink.expect(t, "new Offline Character", "start")
	tracker.Observe(start.Add(time.Second+StartHold), LoadingScreen)
	tracker.Observe(start.Add(time.Second+2*StartHold), Playing)
	tracker.Observe(start.Add(time.Second+3*StartHold), LoadingScreen)
	sink.expect(t, "Checks during the Run")
}

func TestRealTimeModeHasNoHold(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), false, sink)

	tracker.StartRun(start, "Hero")
	tracker.StartRun(start.Add(time.Millisecond), "Mule")
	sink.expect(t, "two Offline Characters", "start", "start")
}

// The Game Window being lost means no Checks until it reopens, and Game Time
// is paused from the loss. The same Tracker carries on, and after a loss Game
// Time stays paused, whatever the loss interrupted, until a Check finds a
// Loading Screen after the character screen (the rejoin's): the restarted
// D2R's Loading Screens before it (start-up, after a key press) and play
// send nothing. After the rejoin's Loading Screen the usual rules apply. The prototype once forgot the state and left
// the Timer stuck paused.
func TestStateSurvivesGameWindowReopen(t *testing.T) {
	loadingBefore := func(tracker *Tracker) []string {
		tracker.Observe(start, LoadingScreen)
		return []string{"pause"}
	}
	menuBefore := func(tracker *Tracker) []string {
		tracker.Observe(start, Menu)
		return []string{"pause"}
	}
	playingBefore := func(tracker *Tracker) []string {
		tracker.Observe(start, LoadingScreen)
		tracker.Observe(start.Add(time.Second), Playing)
		return []string{"pause", "resume"}
	}
	noCheckBefore := func(tracker *Tracker) []string { return nil }
	newCharacterBefore := func(tracker *Tracker) []string {
		tracker.StartRun(start, "Hero")
		return []string{"start paused"}
	}
	cases := []struct {
		name string
		// before drives the Tracker until the Game Window is lost, returning
		// the commands it should have sent by then.
		before func(tracker *Tracker) []string
		// atLoss is what WindowLost sends.
		atLoss []string
		// reopened are the Checks after the Game Window reopens, a minute
		// later, one second apart.
		reopened []Screen
		// want is everything sent by those Checks.
		want []string
	}{
		{"lost on a Loading Screen, play alone", loadingBefore, nil, []Screen{Playing, Playing}, nil},
		{"lost on a Loading Screen, a Menu then play", loadingBefore, nil, []Screen{Menu, Playing}, nil},
		{"lost on a Loading Screen, reopens on one", loadingBefore, nil, []Screen{LoadingScreen}, nil},
		{"lost on a Loading Screen, the start-up one then play", loadingBefore, nil, []Screen{LoadingScreen, Playing}, nil},
		{"lost on a Loading Screen, start-up, title, a key press's, play", loadingBefore, nil, []Screen{LoadingScreen, Playing, LoadingScreen, Playing}, nil},
		{"lost on a Loading Screen, restart, character screen, the rejoin's, play", loadingBefore, nil, []Screen{LoadingScreen, Playing, LoadingScreen, IgnoredMenu, LoadingScreen, Playing}, []string{"resume"}},
		{"lost on a Loading Screen, restart, character screen with -menu-pause, the rejoin's, play", loadingBefore, nil, []Screen{LoadingScreen, Playing, LoadingScreen, Menu, LoadingScreen, Playing}, []string{"resume"}},
		{"lost on a Loading Screen, long start-up, flickering character screen, the rejoin's, play", loadingBefore, nil, []Screen{LoadingScreen, LoadingScreen, LoadingScreen, Playing, LoadingScreen, IgnoredMenu, Playing, IgnoredMenu, Playing, LoadingScreen, LoadingScreen, Playing}, []string{"resume"}},
		{"lost on a Loading Screen, character screen, the rejoin's, play", loadingBefore, nil, []Screen{IgnoredMenu, LoadingScreen, Playing}, []string{"resume"}},
		{"lost in a Menu, play alone", menuBefore, nil, []Screen{Playing}, nil},
		{"lost in a Menu, still in it", menuBefore, nil, []Screen{Menu, Menu}, nil},
		{"lost in a Menu, restart without the character screen", menuBefore, nil, []Screen{LoadingScreen, Playing, LoadingScreen, Playing}, nil},
		{"lost in a Menu, back in it, the rejoin's, play", menuBefore, nil, []Screen{Menu, LoadingScreen, Playing}, []string{"resume"}},
		{"lost playing, play alone", playingBefore, []string{"pause"}, []Screen{Playing, Playing}, nil},
		{"lost playing, reopens in a Menu", playingBefore, []string{"pause"}, []Screen{Menu, Playing}, nil},
		{"lost playing, character screen then play", playingBefore, []string{"pause"}, []Screen{IgnoredMenu, Playing}, nil},
		{"lost playing, the start-up Loading Screen then play", playingBefore, []string{"pause"}, []Screen{LoadingScreen, Playing}, nil},
		{"lost playing, start-up, title, a key press's, play", playingBefore, []string{"pause"}, []Screen{LoadingScreen, Playing, LoadingScreen, Playing}, nil},
		{"lost playing, restart, character screen, the rejoin's, play", playingBefore, []string{"pause"}, []Screen{LoadingScreen, Playing, LoadingScreen, IgnoredMenu, LoadingScreen, Playing}, []string{"resume"}},
		{"lost playing, restart, the rejoin's, a Menu", playingBefore, []string{"pause"}, []Screen{LoadingScreen, Playing, LoadingScreen, Menu, LoadingScreen, Menu}, nil},
		{"lost before any Check, play alone", noCheckBefore, []string{"pause"}, []Screen{Playing}, nil},
		{"lost before any Check, restart, character screen, the rejoin's, play", noCheckBefore, []string{"pause"}, []Screen{LoadingScreen, Playing, LoadingScreen, IgnoredMenu, LoadingScreen, Playing}, []string{"resume"}},
		{"lost right after a new Offline Character, play alone", newCharacterBefore, nil, []Screen{Playing}, nil},
		{"lost right after a new Offline Character, restart, character screen, the rejoin's, play", newCharacterBefore, nil, []Screen{LoadingScreen, Playing, LoadingScreen, IgnoredMenu, LoadingScreen, Playing}, []string{"resume"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			sink := &fakeSink{}
			tracker := New(quietLog(), true, sink)

			sink.expect(t, "before the Game Window is lost", test.before(tracker)...)
			tracker.WindowLost(start.Add(30 * time.Second))
			sink.expect(t, "Game Window lost", test.atLoss...)
			// No Checks while the Game Window is gone.
			reopen := start.Add(time.Minute)
			for i, screen := range test.reopened {
				tracker.Observe(reopen.Add(time.Duration(i)*time.Second), screen)
			}
			sink.expect(t, "after the reopen", test.want...)
		})
	}
}

// Lost, reopened in a Menu, then play: one pause at the loss, one resume.
func TestWindowLostThenAMenuThenPlayResumesOnce(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.Observe(start, Playing)
	tracker.WindowLost(start.Add(time.Second))
	sink.expect(t, "loss while playing", "pause")
	restart(tracker, start.Add(time.Minute-10*time.Second), IgnoredMenu)
	tracker.Observe(start.Add(time.Minute), Menu)
	tracker.Observe(start.Add(time.Minute+time.Second), LoadingScreen)
	sink.expect(t, "start-up, Menu and Loading Screen after the reopen")
	tracker.Observe(start.Add(time.Minute+2*time.Second), Playing)
	sink.expect(t, "play", "resume")
}

func TestWindowLostTwiceSendsOnePause(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.Observe(start, Playing)
	tracker.WindowLost(start.Add(time.Second))
	tracker.WindowLost(start.Add(2 * time.Second))
	sink.expect(t, "two losses", "pause")
	restart(tracker, start.Add(time.Minute-10*time.Second), IgnoredMenu)
	tracker.Observe(start.Add(time.Minute), LoadingScreen)
	tracker.Observe(start.Add(time.Minute+time.Second), Playing)
	sink.expect(t, "a Loading Screen then play", "resume")
}

func TestWindowLostLogsThePause(t *testing.T) {
	var logged bytes.Buffer
	tracker := New(slog.New(slog.NewTextHandler(&logged, nil)), true, &fakeSink{})

	tracker.WindowLost(start)
	if want := "Game Window lost: Game Time paused"; !strings.Contains(logged.String(), want) {
		t.Errorf("log = %q, want it to contain %q", logged.String(), want)
	}
}

// The resume after a loss is logged, though the loss itself is no Loading
// Screen or Menu.
func TestWindowLostThenPlayLogsTheResume(t *testing.T) {
	var logged bytes.Buffer
	tracker := New(slog.New(slog.NewTextHandler(&logged, nil)), true, &fakeSink{})

	tracker.Observe(start, Playing)
	tracker.WindowLost(start.Add(time.Second))
	restart(tracker, start.Add(time.Minute-10*time.Second), IgnoredMenu)
	tracker.Observe(start.Add(time.Minute), LoadingScreen)
	tracker.Observe(start.Add(time.Minute+time.Second), Playing)
	if want := "Game Time resumed"; !strings.Contains(logged.String(), want) {
		t.Errorf("log = %q, want it to contain %q", logged.String(), want)
	}
}

// A new Offline Character after a loss ends the wait for a Loading Screen:
// the Run starts paused, and once the hold has passed, play resumes as usual.
func TestStartRunAfterWindowLostEndsTheWait(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.Observe(start, Playing)
	tracker.WindowLost(start.Add(time.Second))
	sink.expect(t, "loss while playing", "pause")
	created := start.Add(time.Minute)
	tracker.StartRun(created, "Hero")
	sink.expect(t, "new Offline Character", "start paused")
	tracker.Observe(created.Add(StartHold), Playing)
	sink.expect(t, "play after the hold", "resume")
}

// A Loading Screen during the hold is ignored, and the wait is already over:
// play after the hold resumes Game Time.
func TestStartRunAfterWindowLostResumesOnPlayAfterTheHold(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.WindowLost(start)
	sink.expect(t, "loss", "pause")
	tracker.StartRun(start.Add(time.Minute), "Hero")
	sink.expect(t, "new Offline Character", "start paused")
	tracker.Observe(start.Add(time.Minute+StartHold/2), LoadingScreen)
	tracker.Observe(start.Add(time.Minute+StartHold), Playing)
	sink.expect(t, "play after the hold", "resume")
}

// Once a Loading Screen has ended the wait, a later loss starts it again.
func TestASecondLossWaitsForALoadingScreenAgain(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.WindowLost(start)
	restart(tracker, start.Add(time.Minute-10*time.Second), IgnoredMenu)
	tracker.Observe(start.Add(time.Minute), LoadingScreen)
	tracker.Observe(start.Add(time.Minute+time.Second), Playing)
	sink.expect(t, "first loss and rejoin", "pause", "resume")
	tracker.WindowLost(start.Add(time.Hour))
	tracker.Observe(start.Add(time.Hour+time.Minute), Playing)
	restart(tracker, start.Add(time.Hour+time.Minute+time.Second), IgnoredMenu)
	sink.expect(t, "second loss, play and start-up", "pause")
	tracker.Observe(start.Add(time.Hour+2*time.Minute), LoadingScreen)
	tracker.Observe(start.Add(time.Hour+2*time.Minute+time.Second), Playing)
	sink.expect(t, "a Loading Screen then play", "resume")
}

func TestWindowLostForwardsToEverySink(t *testing.T) {
	first, second := &fakeSink{}, &fakeSink{}
	tracker := New(quietLog(), true, first, second)

	tracker.WindowLost(start)
	restart(tracker, start.Add(time.Minute-10*time.Second), IgnoredMenu)
	tracker.Observe(start.Add(time.Minute), LoadingScreen)
	tracker.Observe(start.Add(time.Minute+time.Second), Playing)
	for name, sink := range map[string]*fakeSink{"first": first, "second": second} {
		if want := []string{"pause", "resume"}; !reflect.DeepEqual(sink.calls, want) {
			t.Errorf("%s Sink: calls = %q, want %q", name, sink.calls, want)
		}
	}
}

// A loss while already paused sends nothing and logs no pause, whatever
// paused it.
func TestWindowLostWhilePausedSendsAndLogsNothing(t *testing.T) {
	for _, screen := range []Screen{LoadingScreen, Menu} {
		var logged bytes.Buffer
		sink := &fakeSink{}
		tracker := New(slog.New(slog.NewTextHandler(&logged, nil)), true, sink)

		tracker.Observe(start, screen)
		sink.expect(t, "pause", "pause")
		logged.Reset()
		tracker.WindowLost(start.Add(time.Second))
		sink.expect(t, "loss while paused")
		if strings.Contains(logged.String(), "Game Window lost") {
			t.Errorf("screen %v: log = %q, want no line about the loss", screen, logged.String())
		}
	}
}

// Seeing the character screen after a loss is logged once, so a runner sees
// why Game Time stayed paused through the restart's Loading Screens.
func TestWindowLostLogsTheCharacterScreen(t *testing.T) {
	var logged bytes.Buffer
	tracker := New(slog.New(slog.NewTextHandler(&logged, nil)), true, &fakeSink{})

	tracker.WindowLost(start)
	logged.Reset()
	tracker.Observe(start.Add(time.Minute), LoadingScreen)
	tracker.Observe(start.Add(time.Minute+time.Second), Playing)
	tracker.Observe(start.Add(time.Minute+2*time.Second), LoadingScreen)
	tracker.Observe(start.Add(time.Minute+3*time.Second), Playing)
	if logged.Len() != 0 {
		t.Errorf("restart before the character screen: log = %q, want nothing", logged.String())
	}
	tracker.Observe(start.Add(time.Minute+4*time.Second), IgnoredMenu)
	tracker.Observe(start.Add(time.Minute+5*time.Second), Playing)
	tracker.Observe(start.Add(time.Minute+6*time.Second), IgnoredMenu)
	want := "character screen seen: Game Time stays paused until the next Loading Screen"
	if got := strings.Count(logged.String(), want); got != 1 {
		t.Errorf("log = %q, want %q once, got it %d times", logged.String(), want, got)
	}
	if strings.Contains(logged.String(), "Game Time resumed") {
		t.Errorf("log = %q, want no resume on the character screen", logged.String())
	}
}

// D2R crashing again after its character screen: the restart needs a new
// character screen before a Loading Screen ends the wait.
func TestALossAfterTheCharacterScreenWaitsForItAgain(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.WindowLost(start)
	restart(tracker, start.Add(time.Minute), IgnoredMenu)
	tracker.WindowLost(start.Add(2 * time.Minute))
	tracker.Observe(start.Add(3*time.Minute), LoadingScreen)
	tracker.Observe(start.Add(3*time.Minute+time.Second), Playing)
	sink.expect(t, "two losses, a Loading Screen between", "pause")
	restart(tracker, start.Add(4*time.Minute), IgnoredMenu)
	tracker.Observe(start.Add(5*time.Minute), LoadingScreen)
	tracker.Observe(start.Add(5*time.Minute+time.Second), Playing)
	sink.expect(t, "the rejoin's Loading Screen then play", "resume")
}

// Outside the wait after a loss, an IgnoredMenu is play: it resumes Game
// Time after a Loading Screen and never pauses it.
func TestIgnoredMenuIsPlay(t *testing.T) {
	var logged bytes.Buffer
	sink := &fakeSink{}
	tracker := New(slog.New(slog.NewTextHandler(&logged, nil)), true, sink)

	tracker.Observe(start, IgnoredMenu)
	sink.expect(t, "character screen on the first Check")
	tracker.Observe(start.Add(time.Second), LoadingScreen)
	tracker.Observe(start.Add(2*time.Second), IgnoredMenu)
	sink.expect(t, "a Loading Screen then the character screen", "pause", "resume")
	if want := "Loading Screen ended: Game Time resumed"; !strings.Contains(logged.String(), want) {
		t.Errorf("log = %q, want it to contain %q", logged.String(), want)
	}
}

// A new Offline Character during the restart's Loading Screens ends the wait.
func TestStartRunDuringTheRestartEndsTheWait(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.WindowLost(start)
	tracker.Observe(start.Add(time.Minute), LoadingScreen)
	created := start.Add(2 * time.Minute)
	tracker.StartRun(created, "Hero")
	sink.expect(t, "loss and new Offline Character", "pause", "start paused")
	tracker.Observe(created.Add(StartHold), Playing)
	sink.expect(t, "play after the hold", "resume")
}

func TestRealTimeModeIgnoresWindowLost(t *testing.T) {
	var logged bytes.Buffer
	sink := &fakeSink{}
	tracker := New(slog.New(slog.NewTextHandler(&logged, nil)), false, sink)

	tracker.StartRun(start, "Hero")
	sink.expect(t, "new Offline Character", "start")
	tracker.WindowLost(start.Add(time.Second))
	tracker.Observe(start.Add(time.Minute), Playing)
	sink.expect(t, "loss and reopen")
	if strings.Contains(logged.String(), "Game Window lost") {
		t.Errorf("log = %q, want no line about the loss in Real Time mode", logged.String())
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
