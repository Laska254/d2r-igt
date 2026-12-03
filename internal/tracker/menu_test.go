package tracker

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// A Menu pauses Game Time as a Loading Screen does, and play resumes it.
func TestObservePausesInAMenuAndResumesOnPlay(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.Observe(start, Playing)
	sink.expect(t, "playing at start")
	tracker.Observe(start.Add(time.Second), Menu)
	sink.expect(t, "Menu appears", "pause")
	tracker.Observe(start.Add(2*time.Second), Menu)
	sink.expect(t, "Menu still shown")
	tracker.Observe(start.Add(3*time.Second), Playing)
	sink.expect(t, "Menu ends", "resume")
}

// D2R starts in a Menu: the first Check may already see one.
func TestObservePausesWhenTheFirstCheckSeesAMenu(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.Observe(start, Menu)
	sink.expect(t, "Menu on the first Check", "pause")
}

// Save & exit, character select, rejoin: Game Time stays paused from the exit
// to the end of the Loading Screen after it, with one pause and one resume.
func TestObserveKeepsGameTimePausedFromAMenuThroughALoadingScreen(t *testing.T) {
	tests := []struct {
		name   string
		screen []Screen
	}{
		{"Menu, Loading Screen, play", []Screen{Playing, Menu, Menu, LoadingScreen, LoadingScreen, Playing}},
		{"Loading Screen, Menu, Loading Screen, play", []Screen{Playing, LoadingScreen, Menu, LoadingScreen, Playing}},
		{"Loading Screen, Menu, play", []Screen{Playing, LoadingScreen, Menu, Menu, Playing}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sink := &fakeSink{}
			tracker := New(quietLog(), true, sink)
			for index, screen := range test.screen {
				tracker.Observe(start.Add(time.Duration(index)*time.Second), screen)
			}
			sink.expect(t, "whole sequence", "pause", "resume")
		})
	}
}

// Real Time mode ignores Menus, as it ignores Loading Screens.
func TestObserveIgnoresMenusInRealTimeMode(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), false, sink)

	tracker.Observe(start, Menu)
	tracker.Observe(start.Add(time.Second), LoadingScreen)
	tracker.Observe(start.Add(2*time.Second), Playing)
	sink.expect(t, "Real Time mode")
}

// Auto Start is unchanged: a Run starts paused, Checks are ignored during the
// hold, and Game Time starts when the Loading Screen after creation ends. A
// Menu seen after the hold (the creation screen still up) keeps it paused.
func TestAutoStartIsUnchangedByMenus(t *testing.T) {
	sink := &fakeSink{}
	tracker := New(quietLog(), true, sink)

	tracker.StartRun(start, "Hero")
	sink.expect(t, "Run starts", "start paused")
	tracker.Observe(start.Add(StartHold/2), Playing)
	sink.expect(t, "Check during the hold")
	tracker.Observe(start.Add(StartHold), Menu)
	sink.expect(t, "Menu after the hold: already paused")
	tracker.Observe(start.Add(StartHold+time.Second), LoadingScreen)
	sink.expect(t, "Loading Screen after creation")
	tracker.Observe(start.Add(StartHold+2*time.Second), Playing)
	sink.expect(t, "Loading Screen ends", "resume")
}

// The log names the reason, one line per change: a Menu to a Loading Screen
// is no change of Game Time, so it logs no pause and no resume.
func TestObserveLogsTheReasonForEachChange(t *testing.T) {
	tests := []struct {
		name   string
		screen []Screen
		want   []string
	}{
		{"Menu then play", []Screen{Menu, Menu, Playing, Playing},
			[]string{"Menu: Game Time paused", "Menu ended: Game Time resumed"}},
		{"Menu, Loading Screen, play", []Screen{Menu, LoadingScreen, LoadingScreen, Playing},
			[]string{"Menu: Game Time paused", "Loading Screen ended: Game Time resumed"}},
		{"Loading Screen, Menu, play", []Screen{LoadingScreen, Menu, Playing},
			[]string{"Loading Screen: Game Time paused", "Menu ended: Game Time resumed"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var logged bytes.Buffer
			tracker := New(slog.New(slog.NewTextHandler(&logged, nil)), true, &fakeSink{})
			for index, screen := range test.screen {
				tracker.Observe(start.Add(time.Duration(index)*time.Second), screen)
			}
			lines := strings.Split(strings.TrimSpace(logged.String()), "\n")
			if len(lines) != len(test.want) {
				t.Fatalf("log has %d lines, want %d:\n%s", len(lines), len(test.want), logged.String())
			}
			for index, want := range test.want {
				if !strings.Contains(lines[index], want) {
					t.Errorf("line %d = %q, want it to contain %q", index+1, lines[index], want)
				}
			}
		})
	}
}
