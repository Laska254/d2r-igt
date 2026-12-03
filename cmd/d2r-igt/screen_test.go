package main

import (
	"slices"
	"testing"

	"github.com/Laska254/d2r-igt/internal/detect"
	"github.com/Laska254/d2r-igt/internal/tracker"
)

// What detect saw is what the Tracker gets.
func TestScreenOfMapsEveryAnswer(t *testing.T) {
	tests := []struct {
		got  detect.Screen
		want tracker.Screen
	}{
		{detect.Playing, tracker.Playing},
		{detect.LoadingScreen, tracker.LoadingScreen},
		{detect.Menu, tracker.Menu},
	}
	for _, test := range tests {
		if got := screenOf(test.got); got != test.want {
			t.Errorf("screenOf(%v) = %v, want %v", test.got, got, test.want)
		}
	}
}

// menuShot is a Menu screenshot the user supplies in detect's testdata (see
// its README).
const menuShot = "1920x1080-menu-select.png"

// Menu, Loading Screen, play: the loop pauses Game Time once and resumes it
// once, with the reason in the log, and a Menu alone pauses and resumes too.
func TestWatchPausesGameTimeInAMenu(t *testing.T) {
	shots := loadFrames(t)
	picture, err := loadScreenshot(menuShot, false)
	if err != nil {
		t.Fatal(err)
	}
	playing, loading, menu := step{shot: shots.playing}, step{shot: shots.loading}, step{shot: picture}
	window := newFakeWindow(playing, menu, menu, loading, loading, playing, menu, playing)
	cfg := testConfig()
	cfg.menuPause = true
	run := startWatch(t, cfg, &fakeOpener{results: []openResult{{window: window}}})

	run.waitDone(window)
	run.stop()

	if got, want := run.sink.calls(), []bool{true, false, true, false}; !slices.Equal(got, want) {
		t.Errorf("Sink told %v, want %v; log:\n%s", got, want, run.log.String())
	}
	for line, want := range map[string]int{
		"Menu: Game Time paused":                  2,
		"Loading Screen ended: Game Time resumed": 1,
		"Menu ended: Game Time resumed":           1,
		"Loading Screen: Game Time paused":        0,
	} {
		if got := run.log.count(line); got != want {
			t.Errorf("%d lines %q, want %d; log:\n%s", got, line, want, run.log.String())
		}
	}
}

// Without -menu-pause a Menu is play, as before the Menu pause existed: Game
// Time is never paused and the log has no Menu line. A Loading Screen still
// pauses.
func TestWatchTreatsAMenuAsPlayWithoutMenuPause(t *testing.T) {
	shots := loadFrames(t)
	picture, err := loadScreenshot(menuShot, false)
	if err != nil {
		t.Fatal(err)
	}
	playing, loading, menu := step{shot: shots.playing}, step{shot: shots.loading}, step{shot: picture}
	window := newFakeWindow(playing, menu, menu, playing)
	cfg := testConfig()
	cfg.menuPause = false
	run := startWatch(t, cfg, &fakeOpener{results: []openResult{{window: window}}})

	run.waitDone(window)
	run.stop()

	if got := run.sink.calls(); len(got) != 0 {
		t.Errorf("Sink told %v, want nothing; log:\n%s", got, run.log.String())
	}
	if got := run.log.count("Menu"); got != 0 {
		t.Errorf("%d log lines with Menu, want 0; log:\n%s", got, run.log.String())
	}

	window = newFakeWindow(menu, loading, loading, menu)
	run = startWatch(t, cfg, &fakeOpener{results: []openResult{{window: window}}})
	run.waitDone(window)
	run.stop()
	if got, want := run.sink.calls(), []bool{true, false}; !slices.Equal(got, want) {
		t.Errorf("Sink told %v around a Loading Screen, want %v; log:\n%s", got, want, run.log.String())
	}
}
