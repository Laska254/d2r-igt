package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/capture"
	"github.com/Laska254/d2r-igt/internal/tracker"
)

const (
	paused  = "Loading Screen: Game Time paused"
	resumed = "Loading Screen ended: Game Time resumed"
)

// Waypoints and save & exit: each Loading Screen pauses Game Time once and
// resumes it once, however many Checks see it.
func TestWatchFeedsEveryCheckToTheTracker(t *testing.T) {
	shots := loadFrames(t)
	playing, loading := step{shot: shots.playing}, step{shot: shots.loading}
	window := newFakeWindow(playing, loading, loading, loading, playing, playing, loading, playing)
	run := startWatch(t, testConfig(), &fakeOpener{results: []openResult{{window: window}}})

	run.waitDone(window)
	run.stop()

	if got, want := run.sink.calls(), []bool{true, false, true, false}; !slices.Equal(got, want) {
		t.Errorf("Sink told %v, want %v", got, want)
	}
	if got := run.log.count(paused); got != 2 {
		t.Errorf("%d lines %q, want 2; log:\n%s", got, paused, run.log.String())
	}
	if got := run.log.count(resumed); got != 2 {
		t.Errorf("%d lines %q, want 2; log:\n%s", got, resumed, run.log.String())
	}
}

// A failed Check reads as black, which is no Loading Screen: fed to the
// Tracker it would resume Game Time in the middle of a Loading Screen. It is
// not fed, so Game Time stays paused until a successful Check finds no
// Loading Screen.
func TestWatchFailedCheckKeepsTheTrackerState(t *testing.T) {
	shots := loadFrames(t)
	playing, loading := step{shot: shots.playing}, step{shot: shots.loading}
	failed := step{shot: shots.loading, fail: true}
	tests := []struct {
		name   string
		script []step
		want   []bool
	}{
		{
			name:   "fails mid Loading Screen, then the Loading Screen ends",
			script: []step{playing, loading, failed, failed, failed, playing},
			want:   []bool{true, false},
		},
		{
			name:   "fails mid Loading Screen, which is still shown after",
			script: []step{playing, loading, failed, failed, loading, loading},
			want:   []bool{true},
		},
		{
			name:   "fails while playing",
			script: []step{playing, failed, failed, playing},
			want:   nil,
		},
		{
			name:   "fails on the first Check",
			script: []step{failed, failed, loading, playing},
			want:   []bool{true, false},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			window := newFakeWindow(tc.script...)
			run := startWatch(t, testConfig(), &fakeOpener{results: []openResult{{window: window}}})

			run.waitDone(window)
			run.stop()

			if got := run.sink.calls(); !slices.Equal(got, tc.want) {
				t.Errorf("Sink told %v, want %v; log:\n%s", got, tc.want, run.log.String())
			}
		})
	}
}

// A failed Check is logged once per streak, not every interval, and the
// streak's end is logged too.
func TestWatchLogsFailedChecksOncePerStreak(t *testing.T) {
	shots := loadFrames(t)
	playing := step{shot: shots.playing}
	failed := step{shot: shots.playing, fail: true}
	window := newFakeWindow(playing, failed, failed, failed, failed, playing, playing, failed, failed, playing)
	run := startWatch(t, testConfig(), &fakeOpener{results: []openResult{{window: window}}})

	run.waitDone(window)
	run.stop()

	if got := run.log.count("Check failed"); got != 2 {
		t.Errorf("%d lines %q, want 2 (one per streak); log:\n%s", got, "Check failed", run.log.String())
	}
	if got := run.log.count(errBadMatch.Error()); got != 2 {
		t.Errorf("%d lines name the error %q, want 2; log:\n%s", got, errBadMatch, run.log.String())
	}
	if got := run.log.count("Checks work again"); got != 2 {
		t.Errorf("%d lines %q, want 2 (one per streak's end); log:\n%s", got, "Checks work again", run.log.String())
	}
}

// Checks that succeed log nothing of their own: a line every 50 ms would
// bury the Loading Screens.
func TestWatchLogsNothingPerCheck(t *testing.T) {
	shots := loadFrames(t)
	playing := step{shot: shots.playing}
	window := newFakeWindow(playing, playing, playing, playing, playing, playing, playing, playing, playing, playing)
	run := startWatch(t, testConfig(), &fakeOpener{results: []openResult{{window: window}}})

	run.waitDone(window)
	run.stop()

	if got := run.log.count("Check"); got != 0 {
		t.Errorf("%d lines mention a Check, want 0; log:\n%s", got, run.log.String())
	}
	if got := run.log.count("Loading Screen"); got != 0 {
		t.Errorf("%d lines mention a Loading Screen, want 0; log:\n%s", got, run.log.String())
	}
}

// Until the Game Window exists the loop retries opening it every openRetry,
// with the -title it was given, and says once that it is waiting.
func TestWatchRetriesOpeningTheGameWindow(t *testing.T) {
	shots := loadFrames(t)
	window := newFakeWindow(step{shot: shots.playing})
	opener := &fakeOpener{results: []openResult{
		{err: capture.ErrNotFound}, {err: capture.ErrNotFound}, {err: capture.ErrNotFound}, {window: window},
	}}
	cfg := testConfig()
	cfg.openRetry = 30 * time.Millisecond
	cfg.title = "D2R test title"
	run := startWatch(t, cfg, opener)

	run.waitDone(window)
	run.stop()

	opener.mu.Lock()
	calls := slices.Clone(opener.calls)
	opener.mu.Unlock()
	if len(calls) != 4 {
		t.Fatalf("Open called %d times, want 4 (three misses, then the Game Window)", len(calls))
	}
	const tolerance = 5 * time.Millisecond
	for index, call := range calls {
		if call.title != cfg.title {
			t.Errorf("Open call %d asked for %q, want %q", index+1, call.title, cfg.title)
		}
		if index == 0 {
			continue
		}
		if gap := call.at.Sub(calls[index-1].at); gap < cfg.openRetry-tolerance {
			t.Errorf("Open call %d came %v after the one before, want at least %v", index+1, gap, cfg.openRetry)
		}
	}
	if got := run.log.count("waiting for the Game Window"); got != 1 {
		t.Errorf("%d lines %q, want 1; log:\n%s", got, "waiting for the Game Window", run.log.String())
	}
	if got := run.log.count("found the Game Window"); got != 1 {
		t.Errorf("%d lines %q, want 1; log:\n%s", got, "found the Game Window", run.log.String())
	}
}

// An Open error other than ErrNotFound (no X server yet, say) does not stop
// d2r-igt: it is logged once and Open is retried.
func TestWatchRetriesAfterAnOpenError(t *testing.T) {
	shots := loadFrames(t)
	window := newFakeWindow(step{shot: shots.playing})
	failure := errors.New("connect to the X server: no display")
	opener := &fakeOpener{results: []openResult{{err: failure}, {err: failure}, {err: failure}, {window: window}}}
	run := startWatch(t, testConfig(), opener)

	run.waitDone(window)
	run.stop()

	if got := run.log.count(failure.Error()); got != 1 {
		t.Errorf("%d lines name %q, want 1 (once per streak); log:\n%s", got, failure, run.log.String())
	}
}

// Closing and reopening the game needs no restart. A Game Window that is
// gone first shows up as a failed Check; the Refresh on the next Check fails
// too, so the window is closed and the loop opens the new one. A Loading
// Screen that the lost window showed stays through the restart's Loading
// Screens until play after the Loading Screen that follows the character
// screen ends it.
func TestWatchReopensALostGameWindow(t *testing.T) {
	shots := loadFrames(t)
	picture, err := loadScreenshot(menuShot, false)
	if err != nil {
		t.Fatal(err)
	}
	playing, loading, menu := step{shot: shots.playing}, step{shot: shots.loading}, step{shot: picture}
	first := newFakeWindow(playing, loading, step{shot: shots.loading, lost: true})
	second := newFakeWindow(loading, playing, loading, menu, loading, playing)
	opener := &fakeOpener{results: []openResult{{window: first}, {err: capture.ErrNotFound}, {window: second}}}
	run := startWatch(t, testConfig(), opener)

	run.waitDone(second)
	run.stop()

	if got := first.closes(); got != 1 {
		t.Errorf("the lost Game Window was closed %d times, want 1", got)
	}
	checks, refreshes := first.times()
	if len(checks) != 3 {
		t.Errorf("%d Checks on the lost Game Window, want 3 (playing, loading, then the failed one)", len(checks))
	}
	if len(refreshes) != 2 {
		t.Errorf("%d Refreshes on the lost Game Window, want 2 (on the first Check, then the one that finds it gone after the failed Check)", len(refreshes))
	}
	if got, want := run.sink.calls(), []bool{true, false}; !slices.Equal(got, want) {
		t.Errorf("Sink told %v, want %v; log:\n%s", got, want, run.log.String())
	}
	if got := run.log.count("lost the Game Window"); got != 1 {
		t.Errorf("%d lines %q, want 1; log:\n%s", got, "lost the Game Window", run.log.String())
	}
	if got := run.log.count("found the Game Window"); got != 2 {
		t.Errorf("%d lines %q, want 2; log:\n%s", got, "found the Game Window", run.log.String())
	}
}

// A Game Window lost while playing pauses Game Time at once, before the loop
// goes back to opening it, and stays paused through the restart's Loading
// Screens until a Check finds one after the character screen, which the loop
// passes on though -menu-pause is off; play alone does not resume it.
func TestWatchLostWhilePlayingPausesUntilALoadingScreen(t *testing.T) {
	shots := loadFrames(t)
	picture, err := loadScreenshot(menuShot, false)
	if err != nil {
		t.Fatal(err)
	}
	playing, loading, menu := step{shot: shots.playing}, step{shot: shots.loading}, step{shot: picture}
	gone := step{shot: shots.playing, lost: true}
	tests := []struct {
		name   string
		second []step
		want   []bool
	}{
		{"reopens playing", []step{playing, playing, playing}, []bool{true}},
		{"reopens playing, then the start-up Loading Screen and play", []step{playing, loading, playing}, []bool{true}},
		{"start-up, title, a key press's Loading Screen, play", []step{loading, playing, loading, playing}, []bool{true}},
		{"restart, the character screen, the rejoin's, play", []step{loading, playing, loading, menu, menu, loading, playing}, []bool{true, false}},
		{"reopens on the character screen, then the rejoin's", []step{menu, loading, playing}, []bool{true, false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			first := newFakeWindow(playing, playing, gone)
			second := newFakeWindow(tc.second...)
			// The Game Window stays missing for a few retries, so the pause
			// is seen before the reopen.
			opener := &fakeOpener{results: []openResult{
				{window: first}, {err: capture.ErrNotFound}, {err: capture.ErrNotFound}, {window: second},
			}}
			run := startWatch(t, testConfig(), opener)

			run.waitDone(second)
			run.stop()

			if got := run.sink.calls(); !slices.Equal(got, tc.want) {
				t.Errorf("Sink told %v, want %v; log:\n%s", got, tc.want, run.log.String())
			}
			if got := run.log.count("Game Window lost: Game Time paused"); got != 1 {
				t.Errorf("%d lines %q, want 1; log:\n%s", got, "Game Window lost: Game Time paused", run.log.String())
			}
			if got, want := run.log.count("character screen seen"), len(tc.want)-1; got != want {
				t.Errorf("%d lines %q, want %d; log:\n%s", got, "character screen seen", want, run.log.String())
			}
		})
	}
}

// The pause is sent when the loss is noticed, not when the window reopens:
// the Game Window never comes back here.
func TestWatchPausesAtTheLossNotAtTheReopen(t *testing.T) {
	shots := loadFrames(t)
	playing := step{shot: shots.playing}
	first := newFakeWindow(playing, step{shot: shots.playing, lost: true})
	run := startWatch(t, testConfig(), &fakeOpener{results: []openResult{{window: first}}})

	run.waitDone(first)
	run.log.waitFor(t, "waiting for the Game Window")
	run.stop()

	if got, want := run.sink.calls(), []bool{true}; !slices.Equal(got, want) {
		t.Errorf("Sink told %v, want %v; log:\n%s", got, want, run.log.String())
	}
}

// Lost on a Loading Screen: Game Time is already paused, so the loss sends
// nothing more, and only play after the Loading Screen that follows the
// character screen resumes it.
func TestWatchLostOnALoadingScreenSendsNoSecondPause(t *testing.T) {
	shots := loadFrames(t)
	picture, err := loadScreenshot(menuShot, false)
	if err != nil {
		t.Fatal(err)
	}
	playing, loading, menu := step{shot: shots.playing}, step{shot: shots.loading}, step{shot: picture}
	tests := []struct {
		name   string
		second []step
		want   []bool
	}{
		{"play alone", []step{playing, playing, playing}, []bool{true}},
		{"the restart's Loading Screens then play", []step{loading, playing, loading, playing}, []bool{true}},
		{"restart, the character screen, a Loading Screen then play", []step{loading, playing, loading, menu, loading, playing}, []bool{true, false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			first := newFakeWindow(playing, loading, step{shot: shots.loading, lost: true})
			second := newFakeWindow(tc.second...)
			opener := &fakeOpener{results: []openResult{{window: first}, {err: capture.ErrNotFound}, {window: second}}}
			run := startWatch(t, testConfig(), opener)

			run.waitDone(second)
			run.stop()

			if got := run.sink.calls(); !slices.Equal(got, tc.want) {
				t.Errorf("Sink told %v, want %v; log:\n%s", got, tc.want, run.log.String())
			}
		})
	}
}

// Failed Checks that end without a loss (a minimised window, a Display Mode
// switch) are no loss: nothing is sent.
func TestWatchFailedChecksWithoutALossSendNothing(t *testing.T) {
	shots := loadFrames(t)
	playing := step{shot: shots.playing}
	failed := step{shot: shots.playing, fail: true}
	window := newFakeWindow(playing, failed, failed, failed, failed, playing, playing)
	run := startWatch(t, testConfig(), &fakeOpener{results: []openResult{{window: window}}})

	run.waitDone(window)
	run.stop()

	if got := run.sink.calls(); len(got) != 0 {
		t.Errorf("Sink told %v, want nothing; log:\n%s", got, run.log.String())
	}
	if got := run.log.count("Game Window lost"); got != 0 {
		t.Errorf("%d lines %q, want 0; log:\n%s", got, "Game Window lost", run.log.String())
	}
}

// Lost while playing, the reopened window shows a Menu: play after it does
// not resume Game Time, the restart's Loading Screen, a Menu, a Loading
// Screen then play does. One pause at the loss.
func TestWatchLostWhilePlayingStaysPausedThroughAMenu(t *testing.T) {
	shots := loadFrames(t)
	picture, err := loadScreenshot(menuShot, false)
	if err != nil {
		t.Fatal(err)
	}
	playing, loading, menu := step{shot: shots.playing}, step{shot: shots.loading}, step{shot: picture}
	tests := []struct {
		name   string
		second []step
		want   []bool
	}{
		{"a Menu then play", []step{menu, menu, playing, playing}, []bool{true}},
		{"start-up, a Menu, a Loading Screen, play", []step{loading, playing, menu, menu, loading, playing}, []bool{true, false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			first := newFakeWindow(playing, playing, step{shot: shots.playing, lost: true})
			second := newFakeWindow(tc.second...)
			opener := &fakeOpener{results: []openResult{{window: first}, {err: capture.ErrNotFound}, {window: second}}}
			cfg := testConfig()
			cfg.menuPause = true
			run := startWatch(t, cfg, opener)

			run.waitDone(second)
			run.stop()

			if got := run.sink.calls(); !slices.Equal(got, tc.want) {
				t.Errorf("Sink told %v, want %v; log:\n%s", got, tc.want, run.log.String())
			}
			if got := run.log.count("Game Window lost: Game Time paused"); got != 1 {
				t.Errorf("%d lines %q, want 1; log:\n%s", got, "Game Window lost: Game Time paused", run.log.String())
			}
		})
	}
}

// Lost while a Menu already paused Game Time: no second pause, and play alone
// after the reopen does not resume it; play after the Loading Screen that
// follows the character screen does.
func TestWatchLostInAMenuSendsNoSecondPause(t *testing.T) {
	shots := loadFrames(t)
	picture, err := loadScreenshot(menuShot, false)
	if err != nil {
		t.Fatal(err)
	}
	playing, loading, menu := step{shot: shots.playing}, step{shot: shots.loading}, step{shot: picture}
	tests := []struct {
		name   string
		second []step
		want   []bool
	}{
		{"play alone", []step{menu, playing, playing}, []bool{true}},
		{"start-up, a Menu, a Loading Screen then play", []step{loading, playing, menu, loading, playing}, []bool{true, false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			first := newFakeWindow(playing, menu, step{shot: picture, lost: true})
			second := newFakeWindow(tc.second...)
			opener := &fakeOpener{results: []openResult{{window: first}, {err: capture.ErrNotFound}, {window: second}}}
			cfg := testConfig()
			cfg.menuPause = true
			run := startWatch(t, cfg, opener)

			run.waitDone(second)
			run.stop()

			if got := run.sink.calls(); !slices.Equal(got, tc.want) {
				t.Errorf("Sink told %v, want %v; log:\n%s", got, tc.want, run.log.String())
			}
		})
	}
}

// The open Game Window is closed when the loop stops.
func TestWatchClosesTheGameWindowWhenItStops(t *testing.T) {
	shots := loadFrames(t)
	window := newFakeWindow(step{shot: shots.playing})
	run := startWatch(t, testConfig(), &fakeOpener{results: []openResult{{window: window}}})

	run.waitDone(window)
	run.stop()

	if got := window.closes(); got != 1 {
		t.Errorf("Game Window closed %d times, want 1", got)
	}
}

// A Check comes every -interval, not faster.
func TestWatchChecksEveryInterval(t *testing.T) {
	shots := loadFrames(t)
	playing := step{shot: shots.playing}
	window := newFakeWindow(playing, playing, playing, playing)
	cfg := testConfig()
	cfg.interval = 20 * time.Millisecond
	run := startWatch(t, cfg, &fakeOpener{results: []openResult{{window: window}}})

	run.waitDone(window)
	run.stop()

	times, _ := window.times()
	const tolerance = 5 * time.Millisecond
	for index := 1; index < len(times); index++ {
		if gap := times[index].Sub(times[index-1]); gap < cfg.interval-tolerance {
			t.Errorf("Check %d came %v after the one before, want at least %v", index+1, gap, cfg.interval)
		}
	}
}

// -step sets how many pixel lines a Check reads: step 2 reads half the
// lines of step 1 on a 1280x720 Game Window (8 source lines per logical
// line).
func TestWatchReadsEveryStepthLine(t *testing.T) {
	shots := loadFrames(t)
	pixels := map[int]int{}
	for _, stepSize := range []int{1, 2} {
		window := newFakeWindow(step{shot: shots.loading})
		cfg := testConfig()
		cfg.step = stepSize
		run := startWatch(t, cfg, &fakeOpener{results: []openResult{{window: window}}})
		run.waitDone(window)
		run.stop()
		window.mu.Lock()
		pixels[stepSize] = window.pixels[0]
		window.mu.Unlock()
	}
	if pixels[1] == 0 || pixels[2]*2 != pixels[1] {
		t.Errorf("a Check read %d pixels at -step 1 and %d at -step 2, want twice as many at step 1", pixels[1], pixels[2])
	}
}

// -stats logs the average Check cost at its interval.
func TestWatchLogsCheckCostWithStats(t *testing.T) {
	shots := loadFrames(t)
	window := newFakeWindow(step{shot: shots.playing})
	cfg := testConfig()
	cfg.stats = 5 * time.Millisecond
	run := startWatch(t, cfg, &fakeOpener{results: []openResult{{window: window}}})

	run.waitDone(window)
	run.log.waitFor(t, "Check cost")
	run.stop()

	for _, attribute := range []string{"checks=", "average="} {
		if run.log.count(attribute) == 0 {
			t.Errorf("no %q on the Check cost line; log:\n%s", attribute, run.log.String())
		}
	}
}

// Without -stats nothing about Check cost is logged.
func TestWatchLogsNoCheckCostWithoutStats(t *testing.T) {
	shots := loadFrames(t)
	playing := step{shot: shots.playing}
	window := newFakeWindow(playing, playing, playing, playing, playing, playing, playing, playing)
	run := startWatch(t, testConfig(), &fakeOpener{results: []openResult{{window: window}}})

	run.waitDone(window)
	run.stop()

	if got := run.log.count("Check cost"); got != 0 {
		t.Errorf("%d Check cost lines, want 0; log:\n%s", got, run.log.String())
	}
}

// A Check costs at most two round trips (ADR-0001), and detect.Classify
// spends both, so the size is not read on every Check: only on the first
// Check on a window and then at most once per refreshEvery.
func TestWatchRefreshesTheSizeFarLessOftenThanItChecks(t *testing.T) {
	shots := loadFrames(t)
	script := make([]step, 300)
	for index := range script {
		script[index] = step{shot: shots.playing}
	}
	window := newFakeWindow(script...)
	cfg := testConfig()
	cfg.refreshEvery = 50 * time.Millisecond
	run := startWatch(t, cfg, &fakeOpener{results: []openResult{{window: window}}})

	run.waitDone(window)
	run.stop()

	checks, refreshes := window.times()
	if len(refreshes) == 0 || len(checks) == 0 {
		t.Fatalf("%d Refreshes and %d Checks, want both", len(refreshes), len(checks))
	}
	if refreshes[0].After(checks[0]) {
		t.Errorf("the first Refresh came %v after the first Check, want it before", refreshes[0].Sub(checks[0]))
	}
	if len(refreshes)*4 > len(checks) {
		t.Errorf("%d Refreshes for %d Checks, want at most one per four Checks at -interval %v and a refresh every %v",
			len(refreshes), len(checks), cfg.interval, cfg.refreshEvery)
	}
	const tolerance = 5 * time.Millisecond
	for index := 1; index < len(refreshes); index++ {
		if gap := refreshes[index].Sub(refreshes[index-1]); gap < cfg.refreshEvery-tolerance {
			t.Errorf("Refresh %d came %v after the one before, want at least %v", index+1, gap, cfg.refreshEvery)
			break
		}
	}
	// A window that grows is seen: the size is still read now and then.
	if span := checks[len(checks)-1].Sub(checks[0]); span >= 3*cfg.refreshEvery && len(refreshes) < 2 {
		t.Errorf("%d Refreshes over %v of Checks, want one about every %v", len(refreshes), span, cfg.refreshEvery)
	}
}

// After a failed Check the next Check reads the size first: a gone window
// shows up as a failed Check, and the Refresh tells it apart from a hidden
// one. Checks that succeed in between read no size.
func TestWatchRefreshesTheSizeAfterAFailedCheck(t *testing.T) {
	shots := loadFrames(t)
	playing := step{shot: shots.playing}
	failed := step{shot: shots.playing, fail: true}
	script := []step{playing, playing, failed, failed, playing, playing, playing}
	window := newFakeWindow(script...)
	run := startWatch(t, testConfig(), &fakeOpener{results: []openResult{{window: window}}})

	run.waitDone(window)
	run.stop()

	checks, refreshes := window.times()
	if len(checks) < len(script) {
		t.Fatalf("%d Checks, want at least %d", len(checks), len(script))
	}
	// refreshedBefore[i] is whether a Refresh came between Check i-1 and
	// Check i (before Check 0 for i = 0).
	var refreshedBefore []int
	for index := range script {
		for _, at := range refreshes {
			if !at.After(checks[index]) && (index == 0 || at.After(checks[index-1])) {
				refreshedBefore = append(refreshedBefore, index+1)
				break
			}
		}
	}
	if want := []int{1, 4, 5}; !slices.Equal(refreshedBefore, want) {
		t.Errorf("Refreshes came before Checks %v, want before Checks %v (the first, and each one after a failed Check)", refreshedBefore, want)
	}
	if len(refreshes) != 3 {
		t.Errorf("%d Refreshes, want 3", len(refreshes))
	}
	if got := window.closes(); got != 1 {
		t.Errorf("Game Window closed %d times, want 1 (when the loop stops): a failed Check alone does not lose it", got)
	}
}

// An Open error that wraps capture.ErrUnsupported ends the loop at once:
// watch returns it, opens only once and logs no retry.
func TestWatchStopsOnUnsupportedCapture(t *testing.T) {
	unsupported := fmt.Errorf("%w on plan9", capture.ErrUnsupported)
	opener := &fakeOpener{results: []openResult{{err: unsupported}}}
	cfg := testConfig()
	cfg.openRetry = 10 * time.Millisecond
	logs := &syncBuffer{}
	log := slog.New(slog.NewTextHandler(logs, nil))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- watch(ctx, log, cfg, opener.open, tracker.New(log, true), nil) }()
	var err error
	select {
	case err = <-done:
	case <-time.After(waitTimeout):
		t.Fatal("watch kept retrying after capture.ErrUnsupported")
	}
	if !errors.Is(err, capture.ErrUnsupported) {
		t.Errorf("watch returned %v, want an error wrapping capture.ErrUnsupported", err)
	}
	opener.mu.Lock()
	defer opener.mu.Unlock()
	if len(opener.calls) != 1 {
		t.Errorf("Open called %d times, want 1", len(opener.calls))
	}
	for _, line := range []string{"waiting for the Game Window", "retrying"} {
		if strings.Contains(logs.String(), line) {
			t.Errorf("log has %q, want no retry or wait line:\n%s", line, logs.String())
		}
	}
}

// Misses and other errors before the unsupported one are still retried.
func TestWatchStopsOnUnsupportedAfterRetries(t *testing.T) {
	if capture.ErrUnsupported == nil {
		t.Fatal("capture.ErrUnsupported is not defined")
	}
	opener := &fakeOpener{results: []openResult{
		{err: capture.ErrNotFound}, {err: errors.New("no display")}, {err: capture.ErrUnsupported},
	}}
	log := slog.New(slog.NewTextHandler(&syncBuffer{}, nil))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- watch(ctx, log, testConfig(), opener.open, tracker.New(log, true), nil) }()
	select {
	case err := <-done:
		if !errors.Is(err, capture.ErrUnsupported) {
			t.Errorf("watch returned %v, want capture.ErrUnsupported", err)
		}
	case <-time.After(waitTimeout):
		t.Fatal("watch did not stop on capture.ErrUnsupported")
	}
	if len(opener.calls) != 3 {
		t.Errorf("Open called %d times, want 3", len(opener.calls))
	}
}

// A loop ended by its context returns no error.
func TestWatchReturnsNilWhenItsContextEnds(t *testing.T) {
	opener := &fakeOpener{}
	log := slog.New(slog.NewTextHandler(&syncBuffer{}, nil))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- watch(ctx, log, testConfig(), opener.open, tracker.New(log, true), nil) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("watch returned %v, want nil", err)
		}
	case <-time.After(waitTimeout):
		t.Fatal("watch did not return after its context ended")
	}
}
