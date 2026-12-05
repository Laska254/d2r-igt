package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"image"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/capture"
	"github.com/Laska254/d2r-igt/internal/detect"
	"github.com/Laska254/d2r-igt/internal/tracker"
)

// dumpLine is one line of a recorded checks.csv.
type dumpLine struct {
	check  int
	at     time.Time
	size   string
	screen string
}

// readDumpLines reads checks.csv in dir, checking its header.
func readDumpLines(t *testing.T, dir string) []dumpLine {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, checksFile))
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil {
		t.Fatalf("checks.csv: %v\n%s", err, data)
	}
	if len(records) == 0 || strings.Join(records[0], ",") != checksHeader {
		t.Fatalf("checks.csv has no header %q:\n%s", checksHeader, data)
	}
	var lines []dumpLine
	for _, record := range records[1:] {
		check, err := strconv.Atoi(record[0])
		if err != nil {
			t.Fatalf("checks.csv: Check %q: %v", record[0], err)
		}
		at, err := time.Parse(time.RFC3339Nano, record[1])
		if err != nil {
			t.Fatalf("checks.csv: time %q: %v", record[1], err)
		}
		lines = append(lines, dumpLine{check: check, at: at, size: record[2], screen: record[3]})
	}
	return lines
}

// logicalOf returns the logical frame a Check at step sees in the picture,
// row by row, as a SampledFrame gives it.
func logicalOf(shot screenshot, step int) (width, height int, red []uint8) {
	frame := detect.NewSampledFrame(&countingSource{shot: shot}, step)
	width, height = frame.Size()
	red = make([]uint8, width*height)
	for column := range width {
		for row, value := range frame.Column(column) {
			red[row*width+column] = value
		}
	}
	return width, height, red
}

// shotStep loads a reference screenshot as a step of a fakeWindow script.
func shotStep(t *testing.T, file string, want detect.Screen) step {
	t.Helper()
	shot, err := loadScreenshot(file, want == detect.LoadingScreen)
	if err != nil {
		t.Fatal(err)
	}
	if got := sampledScreen(shot, 2); got != want {
		t.Fatalf("test data: %s is %v, want %v", file, got, want)
	}
	return step{shot: shot}
}

func TestParseFlagsSaveAndReplayFramesAreOffByDefault(t *testing.T) {
	cfg, err := parseFlags(nil, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags(nil) error = %v", err)
	}
	if cfg.saveFrames != "" || cfg.replayFrames != "" {
		t.Errorf("saveFrames = %q, replayFrames = %q, want both empty", cfg.saveFrames, cfg.replayFrames)
	}
}

func TestParseFlagsReadsSaveAndReplayFrames(t *testing.T) {
	cfg, err := parseFlags([]string{"-save-frames", "/tmp/dump"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags(-save-frames) error = %v", err)
	}
	if cfg.saveFrames != "/tmp/dump" {
		t.Errorf("saveFrames = %q, want /tmp/dump", cfg.saveFrames)
	}
	cfg, err = parseFlags([]string{"-replay-frames", "/tmp/dump"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags(-replay-frames) error = %v", err)
	}
	if cfg.replayFrames != "/tmp/dump" {
		t.Errorf("replayFrames = %q, want /tmp/dump", cfg.replayFrames)
	}
}

// Recording and replaying at once makes no sense: refused before anything
// starts.
func TestParseFlagsRejectsSaveAndReplayFramesTogether(t *testing.T) {
	var stderr bytes.Buffer
	_, err := parseFlags([]string{"-save-frames", "/tmp/a", "-replay-frames", "/tmp/b"}, &stderr)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		t.Fatalf("parseFlags error = %v, want an error", err)
	}
	for _, name := range []string{"-save-frames", "-replay-frames"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error = %q, want it to name %s", err, name)
		}
	}
}

// The help lists both flags and warns that -save-frames makes every Check
// costly.
func TestParseFlagsHelpSaysSaveFramesMakesChecksCostly(t *testing.T) {
	var stderr bytes.Buffer
	if _, err := parseFlags([]string{"-h"}, &stderr); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("parseFlags(-h) error = %v, want flag.ErrHelp", err)
	}
	usage := stderr.String()
	if !strings.Contains(usage, "-replay-frames") {
		t.Errorf("usage does not list -replay-frames:\n%s", usage)
	}
	_, after, found := strings.Cut(usage, "-save-frames")
	if !found {
		t.Fatalf("usage does not list -save-frames:\n%s", usage)
	}
	help, _, _ := strings.Cut(after, "\n  -")
	if !strings.Contains(help, "costly") {
		t.Errorf("-save-frames help = %q, want it to say it makes Checks costly", help)
	}
}

// The launch form records like a plain run, but has nothing to replay: it
// starts the game.
func TestParseLaunchFlagsTakesSaveFramesButNotReplayFrames(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	cfg, game, err := parseLaunchFlags([]string{"-save-frames", "/tmp/dump", "game"}, io.Discard)
	if err != nil {
		t.Fatalf("parseLaunchFlags(-save-frames) error = %v", err)
	}
	if cfg.saveFrames != "/tmp/dump" || !slices.Equal(game, []string{"game"}) {
		t.Errorf("saveFrames = %q, game = %v, want /tmp/dump and [game]", cfg.saveFrames, game)
	}
	if _, _, err := parseLaunchFlags([]string{"-replay-frames", "/tmp/dump", "game"}, io.Discard); err == nil {
		t.Error("parseLaunchFlags(-replay-frames) error = nil, want an error")
	}
}

// With -save-frames every successful Check is in the dump, numbered among
// all Checks (the failed Check 5 has no line and no frame), with its time,
// logical size and what detect saw (a Menu stays a Menu with -menu-pause
// off), and its frame is the logical frame the Check saw. Its frame, used
// as a test screenshot, gives detect the recorded answer at any -step.
func TestWatchSavesEveryCheckWithSaveFrames(t *testing.T) {
	dark := shotStep(t, "1280x720-dark.png", detect.Playing)
	logo := shotStep(t, "1280x720-logo.png", detect.LoadingScreen)
	menu := shotStep(t, menuShot, detect.Menu)
	town := shotStep(t, "1292x758-windowed-town-1.png", detect.Playing)
	legacy := shotStep(t, "1280x720-legacy.png", detect.LoadingScreen)
	failed := step{shot: logo.shot, fail: true}
	// The script ends on a failed step: fakeWindow repeats its last step
	// for the Check in flight when done closes, and a failed Check records
	// nothing, so the dump holds exactly the scripted Checks.
	script := []step{dark, logo, menu, town, failed, legacy, failed}

	dir := filepath.Join(t.TempDir(), "dump")
	cfg := testConfig()
	cfg.saveFrames = dir
	before := time.Now()
	window := newFakeWindow(script...)
	run := startWatch(t, cfg, &fakeOpener{results: []openResult{{window: window}}})
	run.waitDone(window)

	// Each line is in checks.csv as soon as its Check is over.
	lines := readDumpLines(t, dir)
	run.stop()
	after := time.Now()

	want := []struct {
		check  int
		shot   screenshot
		size   string
		screen string
	}{
		{1, dark.shot, "160x90", "playing"},
		{2, logo.shot, "160x90", "Loading Screen"},
		{3, menu.shot, "160x90", "Menu"},
		{4, town.shot, "160x94", "playing"},
		{6, legacy.shot, "160x90", "Loading Screen"},
	}
	if len(lines) != len(want) {
		t.Fatalf("checks.csv has %d lines, want %d: %+v", len(lines), len(want), lines)
	}
	for index, line := range lines {
		wanted := want[index]
		if line.check != wanted.check || line.size != wanted.size || line.screen != wanted.screen {
			t.Errorf("line %d = %d,%s,%s, want %d,%s,%s", index+2, line.check, line.size, line.screen, wanted.check, wanted.size, wanted.screen)
		}
		if line.at.Before(before.Truncate(time.Second)) || line.at.After(after) {
			t.Errorf("Check %d at %v, want between %v and %v", line.check, line.at, before, after)
		}
		if index > 0 && line.at.Before(lines[index-1].at) {
			t.Errorf("Check %d at %v is before Check %d at %v", line.check, line.at, lines[index-1].check, lines[index-1].at)
		}
		saved := decodeShot(t, filepath.Join(dir, frameFile(line.check)))
		width, height, red := logicalOf(wanted.shot, cfg.step)
		if saved.width != width || saved.height != height || !slices.Equal(saved.red, red) {
			t.Errorf("%s is not the logical frame of Check %d", frameFile(line.check), line.check)
		}
		for _, stepSize := range []int{1, 2, 3} {
			if got := screenName(sampledScreen(saved, stepSize)); got != wanted.screen {
				t.Errorf("%s as a test screenshot at step %d is %q, want %q", frameFile(line.check), stepSize, got, wanted.screen)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "000005.png")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the failed Check 5 has a frame file (stat error %v), want none", err)
	}

	// The replay agrees with the recording, Check by Check.
	var replayed []int
	err := replayDump(dir, func(dumped dumpedCheck, screen detect.Screen) {
		replayed = append(replayed, dumped.check)
		if screen != dumped.recorded {
			t.Errorf("Check %d: replay sees %v, recorded %v", dumped.check, screen, dumped.recorded)
		}
	})
	if err != nil {
		t.Fatalf("replayDump error = %v", err)
	}
	if want := []int{1, 2, 3, 4, 6}; !slices.Equal(replayed, want) {
		t.Errorf("replayed Checks %v, want %v", replayed, want)
	}
}

// The dump changes nothing the Timer sees: the same script tells the Sink
// the same with and without -save-frames.
func TestWatchSaveFramesFeedsTheTrackerAsWithout(t *testing.T) {
	dark := shotStep(t, "1280x720-dark.png", detect.Playing)
	logo := shotStep(t, "1280x720-logo.png", detect.LoadingScreen)
	failed := step{shot: dark.shot, fail: true}
	// Ends on a failed step, so the repeated last step records nothing.
	script := []step{dark, logo, logo, failed, logo, dark, logo, dark, failed}
	calls := map[bool][]bool{}
	dir := t.TempDir()
	for _, saving := range []bool{false, true} {
		cfg := testConfig()
		if saving {
			cfg.saveFrames = dir
		}
		window := newFakeWindow(script...)
		run := startWatch(t, cfg, &fakeOpener{results: []openResult{{window: window}}})
		run.waitDone(window)
		run.stop()
		calls[saving] = run.sink.calls()
	}
	if want := []bool{true, false, true, false}; !slices.Equal(calls[false], want) {
		t.Fatalf("without -save-frames the Sink was told %v, want %v", calls[false], want)
	}
	if !slices.Equal(calls[true], calls[false]) {
		t.Errorf("with -save-frames the Sink was told %v, without %v", calls[true], calls[false])
	}
	if got := len(readDumpLines(t, dir)); got != len(script)-2 {
		t.Errorf("checks.csv has %d lines, want %d (every Check but the two failed ones)", got, len(script)-2)
	}
}

// animatedWindow is a Game Window whose picture changes on every Rects call,
// as a Loading Screen's animation does between two round trips. It closes
// done after the given number of calls.
type animatedWindow struct {
	mu       sync.Mutex
	pictures []screenshot
	calls    int
	// served is the index of the picture each call got.
	served []int
	stopAt int
	done   chan struct{}
}

func (window *animatedWindow) Size() (int, int) {
	return window.pictures[0].width, window.pictures[0].height
}

func (window *animatedWindow) Rects(rects []image.Rectangle) ([][]uint8, error) {
	window.mu.Lock()
	defer window.mu.Unlock()
	index := window.calls % len(window.pictures)
	window.served = append(window.served, index)
	window.calls++
	if window.calls == window.stopAt {
		close(window.done)
	}
	return (&countingSource{shot: window.pictures[index]}).Rects(rects)
}

func (window *animatedWindow) Refresh() error { return nil }
func (window *animatedWindow) Close() error   { return nil }

// The frame a dumped Check saves is the frame it judged: one batch per Check,
// so even a picture that changes between two round trips replays to the
// recorded answer. A Check that judged lines of one moment and saved another
// would not.
func TestWatchSaveFramesSavesTheFrameItJudged(t *testing.T) {
	var pictures []screenshot
	var screens []string
	for _, file := range []string{"1280x720-logo.png", "1280x720-dark.png", "1280x720-door.png", "1280x720-legacy.png", "1280x720-dark.png"} {
		shot := referenceShot(t, file)
		pictures = append(pictures, shot)
		screens = append(screens, screenName(sampledScreen(shot, 2)))
	}
	window := &animatedWindow{pictures: pictures, stopAt: 12, done: make(chan struct{})}
	dir := t.TempDir()
	cfg := testConfig()
	cfg.saveFrames = dir
	run := startWatchOpen(t, cfg, func(string) (capture.Window, error) { return window, nil })
	select {
	case <-window.done:
	case <-time.After(waitTimeout):
		window.mu.Lock()
		calls := window.calls
		window.mu.Unlock()
		t.Fatalf("%d Rects calls within %v, want %d; log:\n%s", calls, waitTimeout, window.stopAt, run.log.String())
	}
	run.stop()

	lines := readDumpLines(t, dir)
	window.mu.Lock()
	served := slices.Clone(window.served)
	window.mu.Unlock()
	if len(lines) != len(served) {
		t.Fatalf("%d Checks in checks.csv for %d round trips, want one round trip per Check", len(lines), len(served))
	}
	for index, line := range lines {
		picture := served[index]
		if line.check != index+1 {
			t.Errorf("line %d is Check %d, want %d", index+2, line.check, index+1)
		}
		if line.screen != screens[picture] {
			t.Errorf("Check %d recorded %q, the picture it read shows %q", line.check, line.screen, screens[picture])
		}
		saved := decodeShot(t, filepath.Join(dir, frameFile(line.check)))
		_, _, red := logicalOf(pictures[picture], cfg.step)
		if !slices.Equal(saved.red, red) {
			t.Errorf("%s is not the picture Check %d read", frameFile(line.check), line.check)
		}
	}
	err := replayDump(dir, func(dumped dumpedCheck, screen detect.Screen) {
		if screen != dumped.recorded {
			t.Errorf("Check %d: replay sees %v, recorded %v", dumped.check, screen, dumped.recorded)
		}
	})
	if err != nil {
		t.Fatalf("replayDump error = %v", err)
	}
}

// openedRun is a loopRun started with any opener, keeping what watch
// returned.
type openedRun struct {
	*loopRun
	mu     sync.Mutex
	result error
}

// startWatchOpen is startWatch with any opener.
func startWatchOpen(t *testing.T, cfg config, open opener) *openedRun {
	t.Helper()
	run := &openedRun{loopRun: &loopRun{t: t, log: &syncBuffer{}, sink: &fakeSink{}, returned: make(chan struct{})}}
	log := slog.New(slog.NewTextHandler(run.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	track := tracker.New(log, true, run.sink)
	dump := openTestDump(t, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	run.cancel = cancel
	go func() {
		defer close(run.returned)
		err := watch(ctx, log, cfg, open, track, dump)
		run.mu.Lock()
		run.result = err
		run.mu.Unlock()
	}()
	t.Cleanup(func() {
		cancel()
		<-run.returned
	})
	return run
}

// err returns what watch returned, once it has.
func (run *openedRun) err() error {
	run.mu.Lock()
	defer run.mu.Unlock()
	return run.result
}

// Check numbers count every Check that reads the Game Window since d2r-igt
// started, across Game Windows: a failed Check takes a number, the Refresh
// that finds the window gone does not.
func TestWatchSaveFramesNumbersChecksAcrossGameWindows(t *testing.T) {
	dark := shotStep(t, "1280x720-dark.png", detect.Playing)
	logo := shotStep(t, "1280x720-logo.png", detect.LoadingScreen)
	first := newFakeWindow(dark, step{shot: dark.shot, lost: true})
	// Ends on a failed step, so the repeated last step records nothing.
	second := newFakeWindow(logo, step{shot: logo.shot, fail: true})
	dir := t.TempDir()
	cfg := testConfig()
	cfg.saveFrames = dir
	run := startWatch(t, cfg, &fakeOpener{results: []openResult{{window: first}, {window: second}}})
	run.waitDone(second)
	run.stop()

	var got []int
	for _, line := range readDumpLines(t, dir) {
		got = append(got, line.check)
	}
	if want := []int{1, 3}; !slices.Equal(got, want) {
		t.Errorf("checks.csv numbers %v, want %v (Check 2 failed on the lost Game Window)", got, want)
	}
}

// A frame that cannot be saved does not stop Load Removal: the Check still
// counts, the failure is logged once per streak, and later Checks are saved
// again.
func TestWatchSaveFramesKeepsCheckingWhenAFrameCannotBeSaved(t *testing.T) {
	dark := shotStep(t, "1280x720-dark.png", detect.Playing)
	logo := shotStep(t, "1280x720-logo.png", detect.LoadingScreen)
	dir := t.TempDir()
	// Folders where the frame files of Checks 1 to 3 go: they cannot be
	// created.
	for check := 1; check <= 3; check++ {
		if err := os.Mkdir(filepath.Join(dir, fmt.Sprintf("%06d.png", check)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := testConfig()
	cfg.saveFrames = dir
	// Ends on a failed step, so the repeated last step records nothing.
	window := newFakeWindow(dark, logo, logo, dark, step{shot: dark.shot, fail: true})
	run := startWatch(t, cfg, &fakeOpener{results: []openResult{{window: window}}})
	run.waitDone(window)
	run.stop()

	if got, want := run.sink.calls(), []bool{true, false}; !slices.Equal(got, want) {
		t.Errorf("Sink told %v, want %v", got, want)
	}
	warnings := 0
	for _, line := range strings.Split(run.log.String(), "\n") {
		if strings.Contains(line, "level=WARN") && strings.Contains(line, "cannot save the frame") {
			warnings++
		}
	}
	if warnings != 1 {
		t.Errorf("%d warnings %q, want 1; log:\n%s", warnings, "cannot save the frame", run.log.String())
	}
	var got []int
	for _, line := range readDumpLines(t, dir) {
		got = append(got, line.check)
	}
	if want := []int{4}; !slices.Equal(got, want) {
		t.Errorf("checks.csv numbers %v, want %v", got, want)
	}
}

// openTestDump opens the frame dump in cfg.saveFrames, as runCommand does
// before watch starts, and closes it once the test's watch has returned (the
// cleanup runs after the one that stops watch). The owner's Close must
// succeed: watch never closes a dump it was given. Without cfg.saveFrames it
// returns nil.
func openTestDump(t *testing.T, cfg config) *frameDump {
	t.Helper()
	if cfg.saveFrames == "" {
		return nil
	}
	dump, err := newFrameDump(cfg.saveFrames)
	if err != nil {
		t.Fatalf("newFrameDump(%s) error = %v", cfg.saveFrames, err)
	}
	t.Cleanup(func() {
		if err := dump.Close(); err != nil {
			t.Errorf("closing the frame dump after watch returned: %v; watch must leave it to its owner", err)
		}
	})
	return dump
}

// watch records into the dump it is handed, whatever cfg.saveFrames says
// (runCommand has read that already), never opens a dump of its own, and
// leaves the dump open when it returns: its owner, runCommand, closes it.
func TestWatchRecordsIntoTheDumpItIsGivenAndLeavesItOpen(t *testing.T) {
	dark := shotStep(t, "1280x720-dark.png", detect.Playing)
	dir := t.TempDir()
	dump, err := newFrameDump(dir)
	if err != nil {
		t.Fatalf("newFrameDump error = %v", err)
	}
	cfg := testConfig()
	// A folder watch must not touch: the dump it records into is the one
	// it is given.
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	cfg.saveFrames = elsewhere
	// Ends on a failed step, so the repeated last step records nothing.
	window := newFakeWindow(dark, step{shot: dark.shot, fail: true})
	opener := &fakeOpener{results: []openResult{{window: window}}}
	buffer := &syncBuffer{}
	log := slog.New(slog.NewTextHandler(buffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	returned := make(chan error, 1)
	go func() { returned <- watch(ctx, log, cfg, opener.open, tracker.New(log, true), dump) }()
	select {
	case <-window.done:
	case err := <-returned:
		t.Fatalf("watch returned %v before its context ended; log:\n%s", err, buffer.String())
	case <-time.After(waitTimeout):
		t.Fatalf("the Game Window's script was not played within %v; log:\n%s", waitTimeout, buffer.String())
	}
	cancel()
	select {
	case err := <-returned:
		if err != nil {
			t.Errorf("watch error = %v, want nil once its context ends", err)
		}
	case <-time.After(waitTimeout):
		t.Fatalf("watch did not return within %v of its context ending", waitTimeout)
	}

	var got []int
	for _, line := range readDumpLines(t, dir) {
		got = append(got, line.check)
	}
	if want := []int{1}; !slices.Equal(got, want) {
		t.Errorf("the given dump holds Checks %v, want %v", got, want)
	}
	if _, err := os.Stat(elsewhere); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s exists (stat error %v): watch opened a dump of its own", elsewhere, err)
	}
	// Still open: its owner can go on writing and close it.
	frame := &logicalFrame{width: 1, height: 1, red: []uint8{9}}
	if err := dump.add(5, time.Now(), frame, detect.Playing); err != nil {
		t.Errorf("add after watch returned: %v, want the dump still open", err)
	}
	if err := dump.Close(); err != nil {
		t.Errorf("Close after watch returned: %v, want the dump left to its owner", err)
	}
	got = got[:0]
	for _, line := range readDumpLines(t, dir) {
		got = append(got, line.check)
	}
	if want := []int{1, 5}; !slices.Equal(got, want) {
		t.Errorf("the dump holds Checks %v after its owner wrote Check 5, want %v", got, want)
	}
}

// A streak of frames that cannot be saved is warned about once; while it
// lasts each further one is a debug line; its end is an info line with how
// many were not saved, and a later streak is warned about again.
func TestWatchSaveFramesWarnsOncePerStreakOfUnsavedFrames(t *testing.T) {
	dark := shotStep(t, "1280x720-dark.png", detect.Playing)
	logo := shotStep(t, "1280x720-logo.png", detect.LoadingScreen)
	dir := t.TempDir()
	// Folders where the frame files of Checks 1 to 3 and 5 to 6 go: they
	// cannot be created.
	for _, check := range []int{1, 2, 3, 5, 6} {
		if err := os.Mkdir(filepath.Join(dir, frameFile(check)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := testConfig()
	cfg.saveFrames = dir
	// Ends on a failed step, so the repeated last step records nothing.
	window := newFakeWindow(dark, logo, logo, dark, logo, dark, dark, step{shot: dark.shot, fail: true})
	run := startWatch(t, cfg, &fakeOpener{results: []openResult{{window: window}}})
	run.waitDone(window)
	run.stop()

	if got, want := run.sink.calls(), []bool{true, false, true, false}; !slices.Equal(got, want) {
		t.Errorf("Sink told %v, want %v", got, want)
	}
	type logged struct{ level, unsaved string }
	var warned, still, again []logged
	for _, line := range strings.Split(run.log.String(), "\n") {
		level := ""
		if _, after, found := strings.Cut(line, "level="); found {
			value, _, _ := strings.Cut(after, " ")
			level = "level=" + value
		}
		unsaved := ""
		if _, after, found := strings.Cut(line, "unsaved="); found {
			unsaved, _, _ = strings.Cut(after, " ")
		}
		switch {
		case strings.Contains(line, "cannot save the frame"):
			warned = append(warned, logged{level, unsaved})
		case strings.Contains(line, "frames still not saved"):
			still = append(still, logged{level, unsaved})
		case strings.Contains(line, "frames are saved again"):
			again = append(again, logged{level, unsaved})
		}
	}
	if want := []logged{{"level=WARN", ""}, {"level=WARN", ""}}; !slices.Equal(warned, want) {
		t.Errorf("%q lines %v, want one warning per streak %v; log:\n%s", "cannot save the frame", warned, want, run.log.String())
	}
	if want := []logged{{"level=DEBUG", "2"}, {"level=DEBUG", "3"}, {"level=DEBUG", "2"}}; !slices.Equal(still, want) {
		t.Errorf("%q lines %v, want %v; log:\n%s", "frames still not saved", still, want, run.log.String())
	}
	if want := []logged{{"level=INFO", "3"}, {"level=INFO", "2"}}; !slices.Equal(again, want) {
		t.Errorf("%q lines %v, want %v (the end of each streak, with its length); log:\n%s", "frames are saved again", again, want, run.log.String())
	}
	var got []int
	for _, line := range readDumpLines(t, dir) {
		got = append(got, line.check)
	}
	if want := []int{4, 7}; !slices.Equal(got, want) {
		t.Errorf("checks.csv numbers %v, want %v", got, want)
	}
}

// A frame file already in the folder (from a recording whose checks.csv was
// moved away) is never overwritten: it stays byte for byte, that Check gets
// no line, the usual warning says the frame cannot be saved, and Load Removal
// goes on (user decision, review finding 3).
func TestWatchSaveFramesNeverOverwritesAnEarlierFrame(t *testing.T) {
	dark := shotStep(t, "1280x720-dark.png", detect.Playing)
	logo := shotStep(t, "1280x720-logo.png", detect.LoadingScreen)
	dir := copyDump(t)
	removeFile(t, filepath.Join(dir, checksFile))
	before := snapshotDir(t, dir)
	cfg := testConfig()
	cfg.saveFrames = dir
	// Checks 1 to 3 meet the earlier 000001.png to 000003.png; Check 4 has
	// no earlier frame (the fixture lacks 000004.png); Check 5 meets
	// 000005.png. Ends on a failed step, so the repeated last step records
	// nothing.
	window := newFakeWindow(dark, logo, logo, dark, logo, step{shot: dark.shot, fail: true})
	run := startWatch(t, cfg, &fakeOpener{results: []openResult{{window: window}}})
	run.waitDone(window)
	run.stop()

	if got, want := run.sink.calls(), []bool{true, false, true}; !slices.Equal(got, want) {
		t.Errorf("Sink told %v, want %v", got, want)
	}
	after := snapshotDir(t, dir)
	for name, data := range before {
		if after[name] != data {
			t.Errorf("the earlier %s was overwritten", name)
		}
	}
	var got []int
	for _, line := range readDumpLines(t, dir) {
		got = append(got, line.check)
	}
	if want := []int{4}; !slices.Equal(got, want) {
		t.Errorf("checks.csv numbers %v, want %v (only the Check with no earlier frame)", got, want)
	}
	// One warning per streak, each naming the frame file that starts it.
	var named []string
	for _, line := range strings.Split(run.log.String(), "\n") {
		if !strings.Contains(line, "cannot save the frame") {
			continue
		}
		file := "?"
		for _, name := range []string{"000001.png", "000005.png"} {
			if strings.Contains(line, name) {
				file = name
			}
		}
		if !strings.Contains(line, "level=WARN") {
			file = "not a warning: " + file
		}
		named = append(named, file)
	}
	if want := []string{"000001.png", "000005.png"}; !slices.Equal(named, want) {
		t.Errorf("%q lines name %v, want one warning per streak naming %v; log:\n%s", "cannot save the frame", named, want, run.log.String())
	}
}

// Without -save-frames a Check writes no file and reads exactly the lines
// detect asks for: the same pixels as detect.Classify on a SampledFrame, in
// at most two round trips.
func TestWatchWithoutSaveFramesWritesNothingAndReadsOnlyTheLinesItNeeds(t *testing.T) {
	logo := shotStep(t, "1280x720-logo.png", detect.LoadingScreen)
	t.Chdir(t.TempDir())
	window := newFakeWindow(logo)
	run := startWatch(t, testConfig(), &fakeOpener{results: []openResult{{window: window}}})
	run.waitDone(window)
	run.stop()

	source := &countingSource{shot: logo.shot}
	detect.Classify(detect.NewSampledFrame(source, 2))
	window.mu.Lock()
	pixels := window.pixels[0]
	window.mu.Unlock()
	if pixels != source.pixels {
		t.Errorf("a Check read %d pixels, detect needs %d", pixels, source.pixels)
	}
	if source.calls > 2 {
		t.Errorf("detect made %d round trips, want at most 2", source.calls)
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("the working folder holds %v, want nothing", entries)
	}
}

// -replay-frames prints the changes and exits 0 without the game: it never
// looks for the Game Window, never serves a Timer, never takes over a
// running d2r-igt nor writes its state file, and logs nothing.
func TestRunReplayFramesPrintsTheChangesWithoutTheGame(t *testing.T) {
	runtimeDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	t.Setenv("HOME", t.TempDir())
	// A port taken already: serving LiveSplit One there would fail the run.
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	looked := 0
	open := func(string) (capture.Window, error) {
		looked++
		return nil, capture.ErrNotFound
	}

	var stdout, stderr bytes.Buffer
	code := runWith([]string{"-replay-frames", dumpFixture, "-lso", taken.Addr().String()}, &stdout, &stderr, open)
	if code != 0 {
		t.Errorf("exit code = %d, want 0; stderr: %s", code, stderr.String())
	}
	if got := stdout.String(); got != fixtureReplay {
		t.Errorf("stdout =\n%s\nwant\n%s", got, fixtureReplay)
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
	if looked != 0 {
		t.Errorf("the Game Window was looked for %d times, want 0", looked)
	}
	if _, err := os.Stat(filepath.Join(runtimeDir, "d2r-igt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s exists (stat error %v): the replay took over or wrote the state file", filepath.Join(runtimeDir, "d2r-igt"), err)
	}
}

// A missing or malformed dump: exit code 1, the reason on standard error.
func TestRunReplayFramesFailsOnAMissingOrMalformedDump(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	for _, test := range malformedDumps {
		t.Run(test.name, func(t *testing.T) {
			dir := test.breaks(t, copyDump(t))
			var stdout, stderr bytes.Buffer
			code := runWith([]string{"-replay-frames", dir}, &stdout, &stderr, func(string) (capture.Window, error) {
				t.Error("the Game Window was looked for")
				return nil, capture.ErrNotFound
			})
			if code != 1 {
				t.Errorf("exit code = %d, want 1", code)
			}
			if !strings.HasPrefix(stderr.String(), "d2r-igt: ") {
				t.Errorf("stderr = %q, want it to start with %q", stderr.String(), "d2r-igt: ")
			}
			for _, want := range test.want {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr = %q, want it to name %q", stderr.String(), want)
				}
			}
		})
	}
}

func TestRunSaveAndReplayFramesTogetherIsAUsageError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-save-frames", t.TempDir(), "-replay-frames", dumpFixture}, &stdout, &stderr); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
	reason, _, _ := strings.Cut(stderr.String(), "\n")
	for _, name := range []string{"-save-frames", "-replay-frames"} {
		if !strings.Contains(reason, name) {
			t.Errorf("first line of stderr = %q, want the error to name %s", reason, name)
		}
	}
	if !strings.Contains(stderr.String(), "Usage") {
		t.Errorf("stderr = %q, want the usage", stderr.String())
	}
}
