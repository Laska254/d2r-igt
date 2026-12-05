package tracker

import (
	"testing"
	"time"
)

// A crash does not drop an armed Run, and the restarted D2R's Loading Screens
// before the character screen do not start it.
func TestArmedRunSurvivesALossOfTheGameWindow(t *testing.T) {
	for name, menu := range map[string]Screen{"menu pause": Menu, "no menu pause": IgnoredMenu} {
		t.Run(name, func(t *testing.T) {
			sink := &fakeSink{}
			tr := New(quietLog(), true, sink)
			tr.Arm(start, "Hero")
			tr.WindowLost(start.Add(time.Second))
			sink.expect(t, "lost", "pause")
			restart(tr, start.Add(time.Minute), menu)
			sink.expect(t, "restart")
			tr.Observe(start.Add(2*time.Minute), LoadingScreen)
			tr.Observe(start.Add(3*time.Minute), Playing)
			sink.expect(t, "play click", "start paused", "resume")
		})
	}
}

// A character is created from the character screen, so a creation after a loss
// counts as having reached it, even when no Check found it.
func TestArmAfterALossStartsTheRunWithoutACharacterScreenCheck(t *testing.T) {
	sink := &fakeSink{}
	tr := New(quietLog(), true, sink)
	tr.WindowLost(start)
	sink.expect(t, "lost", "pause")
	tr.Arm(start.Add(time.Minute), "Hero")
	tr.Observe(start.Add(2*time.Minute), Playing)
	sink.expect(t, "lobby")
	tr.Observe(start.Add(3*time.Minute), LoadingScreen)
	tr.Observe(start.Add(4*time.Minute), Playing)
	sink.expect(t, "play click", "start paused", "resume")
}

// From a Menu pause the armed Run still starts, though Game Time is paused.
func TestArmedRunStartsFromAMenuPause(t *testing.T) {
	sink := &fakeSink{}
	tr := New(quietLog(), true, sink)
	tr.Observe(start, Menu)
	sink.expect(t, "menu", "pause")
	tr.Arm(start.Add(time.Second), "Hero")
	tr.Observe(start.Add(2*time.Second), LoadingScreen)
	sink.expect(t, "play click", "start paused")
}

// The hold after an Offline Run keeps early Checks from resuming Game Time. It
// does not swallow the Loading Screen of a Run armed since then.
func TestArmedRunStartsAtALoadingScreenDuringTheHold(t *testing.T) {
	sink := &fakeSink{}
	tr := New(quietLog(), true, sink)
	tr.StartRun(start, "Offline")
	sink.expect(t, "offline", "start paused")
	tr.Arm(start.Add(StartHold/5), "Online")
	tr.Observe(start.Add(2*StartHold/5), Playing)
	sink.expect(t, "early check")
	tr.Observe(start.Add(3*StartHold/5), LoadingScreen)
	sink.expect(t, "loading", "start paused")
}

// Arm in normal play sets no wait for a rejoin: Load Removal goes on as before.
func TestArmInNormalPlayLeavesLoadRemovalAlone(t *testing.T) {
	sink := &fakeSink{}
	tr := New(quietLog(), true, sink)
	tr.Observe(start, LoadingScreen)
	sink.expect(t, "loading", "pause")
	tr.Arm(start.Add(time.Second), "Hero")
	tr.Observe(start.Add(2*time.Second), Playing)
	sink.expect(t, "loading ends", "resume")
}

// Only a Loading Screen starts an armed Run: the character screen, which the
// runner may go back to before the Play click, does not.
func TestArmedRunDoesNotStartOnTheCharacterScreen(t *testing.T) {
	for name, tc := range map[string]struct {
		screen Screen
		want   []string
	}{
		"menu pause":    {screen: Menu, want: []string{"pause"}},
		"no menu pause": {screen: IgnoredMenu},
	} {
		t.Run(name, func(t *testing.T) {
			sink := &fakeSink{}
			tr := New(quietLog(), true, sink)
			tr.Arm(start, "Hero")
			tr.Observe(start.Add(time.Second), tc.screen)
			sink.expect(t, "character screen", tc.want...)
			tr.Observe(start.Add(2*time.Second), LoadingScreen)
			sink.expect(t, "play click", "start paused")
		})
	}
}
