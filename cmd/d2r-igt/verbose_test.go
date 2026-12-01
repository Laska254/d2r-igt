package main

import (
	"errors"
	"testing"

	"github.com/Laska254/d2r-igt/internal/capture"
)

// With -v each Open that finds no Game Window is logged, and so is each
// repeat of an Open error, which is logged in full only once.
func TestWatchLogsEveryMissedOpenAtDebug(t *testing.T) {
	shots := loadFrames(t)
	window := newFakeWindow(step{shot: shots.playing})
	failure := errors.New("connect to the X server: no display")
	opener := &fakeOpener{results: []openResult{
		{err: capture.ErrNotFound}, {err: capture.ErrNotFound},
		{err: failure}, {err: failure}, {err: failure},
		{window: window},
	}}
	run := startWatch(t, testConfig(), opener)

	run.waitDone(window)
	run.stop()

	for text, want := range map[string]int{"no Game Window yet": 2, "still cannot open the Game Window": 2} {
		if got := run.log.count(text); got != want {
			t.Errorf("%d lines %q, want %d; log:\n%s", got, text, want, run.log.String())
		}
	}
	if got := run.log.count("level=DEBUG"); got != 4 {
		t.Errorf("%d debug lines, want 4; log:\n%s", got, run.log.String())
	}
}

// With -v each failed Check after the first of a streak is logged, and the
// streak's end says how many failed.
func TestWatchLogsEveryFailedCheckAtDebug(t *testing.T) {
	shots := loadFrames(t)
	playing := step{shot: shots.playing}
	failed := step{shot: shots.playing, fail: true}
	window := newFakeWindow(playing, failed, failed, failed, playing)
	run := startWatch(t, testConfig(), &fakeOpener{results: []openResult{{window: window}}})

	run.waitDone(window)
	run.stop()

	if got := run.log.count("Checks still failing"); got != 2 {
		t.Errorf("%d lines %q, want 2; log:\n%s", got, "Checks still failing", run.log.String())
	}
	if got := run.log.count("failed=3"); got != 2 {
		t.Errorf("%d lines with failed=3, want 2 (the last debug line and the streak's end); log:\n%s", got, run.log.String())
	}
}

// An Open error is logged again when a miss has ended its streak, and when
// the error changes: error A, a miss, error A again, then error B make three
// Warn lines, one per streak and one for the changed error.
func TestWatchLogsEachOpenErrorStreakAndChange(t *testing.T) {
	shots := loadFrames(t)
	window := newFakeWindow(step{shot: shots.playing})
	first := errors.New("connect to the X server: no display")
	second := errors.New("connect to the X server: authorization required")
	opener := &fakeOpener{results: []openResult{
		{err: first}, {err: capture.ErrNotFound}, {err: first}, {err: second},
		{window: window},
	}}
	run := startWatch(t, testConfig(), opener)

	run.waitDone(window)
	run.stop()

	if got := run.log.count("cannot open the Game Window; retrying"); got != 3 {
		t.Errorf("%d Warn lines for Open errors, want 3; log:\n%s", got, run.log.String())
	}
	for text, want := range map[string]int{first.Error(): 2, second.Error(): 1} {
		if got := run.log.count(text); got != want {
			t.Errorf("%d lines name %q, want %d; log:\n%s", got, text, want, run.log.String())
		}
	}
}
