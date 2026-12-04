//go:build unix

package main

import (
	"bytes"
	"context"
	"image"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/capture"
)

// runtimeDir points XDG_RUNTIME_DIR at a new folder and returns it.
func runtimeDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	return dir
}

// stubWindow is a Game Window whose every Check fails: enough for the loop to
// run on, and for a test to see it opened and closed.
type stubWindow struct {
	mu     sync.Mutex
	closed int
}

func (w *stubWindow) Refresh() error   { return nil }
func (w *stubWindow) Size() (int, int) { return 1920, 1080 }
func (w *stubWindow) Rects([]image.Rectangle) ([][]uint8, error) {
	return nil, errBadMatch
}
func (w *stubWindow) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed++
	return nil
}
func (w *stubWindow) closes() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

// existingWindow is an opener that finds the Game Window every time.
func existingWindow(w *stubWindow) (opener, *atomic.Int32) {
	var calls atomic.Int32
	return func(string) (capture.Window, error) {
		calls.Add(1)
		return w, nil
	}, &calls
}

// noWindow is an opener that never finds the Game Window.
func noWindow(string) (capture.Window, error) { return nil, capture.ErrNotFound }

// waitContent waits until the file at path exists and has content satisfying ok,
// and returns the content.
func waitContent(t *testing.T, path string, ok func(string) bool) string {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		data, err := os.ReadFile(path)
		if err == nil && ok(string(data)) {
			return string(data)
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s did not get the expected content within %v; has %q (%v)", path, waitTimeout, data, err)
		}
		<-ticker.C
	}
}

func nonEmpty(s string) bool { return s != "" }

// markerCommand is a game command that appends a line to marker.
func markerCommand(marker string) []string {
	return []string{"sh", "-c", `echo started >> "$1"`, "sh", marker}
}

func lines(s string) int { return strings.Count(s, "\n") }

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestDefaultLogPathIsInTheRuntimeFolder(t *testing.T) {
	dir := runtimeDir(t)
	if got, want := defaultLogPath(), filepath.Join(dir, "d2r-igt", "d2r-igt.log"); got != want {
		t.Errorf("defaultLogPath() = %q, want %q", got, want)
	}
}

func TestParseLaunchFlagsTakesFlagsThenTheGameCommand(t *testing.T) {
	runtimeDir(t)
	tests := []struct {
		name     string
		args     []string
		wantGame []string
	}{
		{"flags then command", []string{"-v", "-title", "Mine", "faugus-run", "-p", "D2R", "-v"}, []string{"faugus-run", "-p", "D2R", "-v"}},
		{"command only", []string{"game", "arg"}, []string{"game", "arg"}},
		{"double dash ends the flags", []string{"-v", "--", "-odd"}, []string{"-odd"}},
		{"no game command", []string{"-v"}, nil},
		{"nothing at all", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, game, err := parseLaunchFlags(tt.args, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(game, tt.wantGame) {
				t.Errorf("game command = %q, want %q", game, tt.wantGame)
			}
		})
	}
}

func TestParseLaunchFlagsReadsTheFlagsAndKeepsTheDefaults(t *testing.T) {
	runtimeDir(t)
	cfg, _, err := parseLaunchFlags([]string{"-v", "-title", "Mine", "-lso", "", "game"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.verbose || cfg.title != "Mine" || cfg.lso != "" {
		t.Errorf("cfg = %+v, want -v, title Mine, lso empty", cfg)
	}
	if cfg.interval != 50*time.Millisecond || cfg.step != 2 || !cfg.autostart ||
		cfg.openRetry != defaultOpenRetry || cfg.refreshEvery != defaultRefreshEvery || cfg.saveEvery != defaultSaveEvery {
		t.Errorf("cfg = %+v, want the defaults of parseFlags", cfg)
	}
}

func TestParseLaunchFlagsLogFile(t *testing.T) {
	dir := runtimeDir(t)
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"default", []string{"game"}, filepath.Join(dir, "d2r-igt", "d2r-igt.log")},
		{"explicit", []string{"-log", "/x/my.log", "game"}, "/x/my.log"},
		{"explicit empty means standard error", []string{"-log", "", "game"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, _, err := parseLaunchFlags(tt.args, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.logPath != tt.want {
				t.Errorf("logPath = %q, want %q", cfg.logPath, tt.want)
			}
		})
	}
}

func TestParseLaunchFlagsRejectsWhatParseFlagsRejects(t *testing.T) {
	runtimeDir(t)
	for _, args := range [][]string{{"-nope", "game"}, {"-interval", "0", "game"}, {"-step", "0"}, {"-stats", "-1s"}} {
		var stderr bytes.Buffer
		if _, _, err := parseLaunchFlags(args, &stderr); err == nil {
			t.Errorf("parseLaunchFlags(%q) succeeded, want an error", args)
		}
	}
}

func TestParseLaunchFlagsHelp(t *testing.T) {
	runtimeDir(t)
	var stderr bytes.Buffer
	if _, _, err := parseLaunchFlags([]string{"-h"}, &stderr); err == nil {
		t.Error("-h returned no error, want flag.ErrHelp")
	}
	if !strings.Contains(stderr.String(), "-version") {
		t.Errorf("usage = %q, want it to list the flags", stderr.String())
	}
}

func TestStartGameStartsTheCommandOnce(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	var title string
	open := func(got string) (capture.Window, error) { title = got; return nil, capture.ErrNotFound }
	if !startGame(discard(), io.Discard, "My Title", open, markerCommand(marker)) {
		t.Error("startGame = false, want true")
	}
	waitContent(t, marker, nonEmpty)
	if title != "My Title" {
		t.Errorf("opened a window titled %q, want %q", title, "My Title")
	}
	if got := lines(waitContent(t, marker, nonEmpty)); got != 1 {
		t.Errorf("the command ran %d times, want 1", got)
	}
}

func TestStartGameDoesNotStartTheCommandWhenTheGameWindowExists(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	window := &stubWindow{}
	open, calls := existingWindow(window)
	var logged syncBuffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	if startGame(log, io.Discard, defaultTitle, open, markerCommand(marker)) {
		t.Error("startGame = true, want false: the game is running")
	}
	if calls.Load() != 1 || window.closes() != 1 {
		t.Errorf("opened %d times, closed %d times, want once each", calls.Load(), window.closes())
	}
	// A started command would have written by now: run a second one to the
	// same place, after it, and see only its line.
	second := filepath.Join(t.TempDir(), "second")
	startGame(discard(), io.Discard, defaultTitle, noWindow, markerCommand(second))
	waitContent(t, second, nonEmpty)
	if _, err := os.Stat(marker); err == nil {
		t.Error("the command ran although the Game Window exists")
	}
	if logged.String() == "" {
		t.Error("nothing logged: the log should say the game is already running")
	}
}

func TestStartGameStartsTheCommandInANewSession(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	command := []string{"sh", "-c", `echo $$ > "$1"; exec sleep 30`, "sh", pidFile}
	if !startGame(discard(), io.Discard, defaultTitle, noWindow, command) {
		t.Fatal("startGame = false, want true")
	}
	pid, err := strconv.Atoi(strings.TrimSpace(waitContent(t, pidFile, func(s string) bool { return strings.HasSuffix(s, "\n") })))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	sid, ours := sessionOf(t, strconv.Itoa(pid)), sessionOf(t, "self")
	if sid == ours {
		t.Errorf("the game is in our session %d, want its own", sid)
	}
	if sid != pid {
		t.Errorf("session = %d, want the game's own pid %d (Setsid)", sid, pid)
	}
}

// sessionOf returns the session ID of the process (a pid or "self") from
// /proc, which is Linux only.
func sessionOf(t *testing.T, process string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("/proc", process, "stat"))
	if err != nil {
		t.Skipf("no /proc: %v", err)
	}
	// pid (comm) state ppid pgrp session ...: comm may hold spaces.
	rest := strings.Fields(string(data[bytes.LastIndexByte(data, ')')+1:]))
	sid, err := strconv.Atoi(rest[3])
	if err != nil {
		t.Fatal(err)
	}
	return sid
}

func TestStartGameSendsTheCommandsOutputToTheLog(t *testing.T) {
	logFile := filepath.Join(t.TempDir(), "log")
	out, err := os.Create(logFile)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	command := []string{"sh", "-c", "echo to-stdout; echo to-stderr >&2"}
	if !startGame(discard(), out, defaultTitle, noWindow, command) {
		t.Fatal("startGame = false, want true")
	}
	got := waitContent(t, logFile, func(s string) bool { return strings.Contains(s, "to-stdout") && strings.Contains(s, "to-stderr") })
	if !strings.Contains(got, "to-stdout") {
		t.Errorf("log = %q", got)
	}
}

func TestStartGameReportsACommandThatCannotStart(t *testing.T) {
	var logged syncBuffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	if startGame(log, io.Discard, defaultTitle, noWindow, []string{"/nonexistent/d2r-igt-game"}) {
		t.Error("startGame = true, want false")
	}
	if !strings.Contains(logged.String(), "level=ERROR") || !strings.Contains(logged.String(), "/nonexistent/d2r-igt-game") {
		t.Errorf("log = %q, want an error line naming the command", logged.String())
	}
}

func TestDetachGivesTheCommandItsOwnSession(t *testing.T) {
	cmd := exec.Command("true")
	detach(cmd)
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setsid {
		t.Errorf("SysProcAttr = %+v, want Setsid", cmd.SysProcAttr)
	}
}

// parentFake is a parent process ID the test changes.
type parentFake struct {
	pid   atomic.Int64
	calls atomic.Int64
}

func newParent(pid int) *parentFake {
	p := &parentFake{}
	p.pid.Store(int64(pid))
	return p
}

func (p *parentFake) get() int { p.calls.Add(1); return int(p.pid.Load()) }

func (p *parentFake) waitCalls(t *testing.T, n int64) {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for p.calls.Load() < n {
		if time.Now().After(deadline) {
			t.Fatalf("the parent was looked at %d times within %v, want %d", p.calls.Load(), waitTimeout, n)
		}
		<-ticker.C
	}
}

func TestExitWithParentCancelsWhenTheParentChanges(t *testing.T) {
	parent := newParent(1000)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var logged syncBuffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		exitWithParent(ctx, cancel, log, parent.get, time.Millisecond)
	}()
	parent.waitCalls(t, 5)
	if ctx.Err() != nil {
		t.Fatal("cancelled while the parent was the same")
	}
	parent.pid.Store(1) // reparented: OBS is gone
	select {
	case <-ctx.Done():
	case <-time.After(waitTimeout):
		t.Fatal("not cancelled after the parent changed")
	}
	<-returned
	if logged.String() == "" {
		t.Error("nothing logged when stopping with the parent")
	}
}

func TestExitWithParentReturnsWhenContextEnds(t *testing.T) {
	parent := newParent(1000)
	ctx, cancel := context.WithCancel(context.Background())
	var cancelled atomic.Bool
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		exitWithParent(ctx, func() { cancelled.Store(true) }, discard(), parent.get, time.Millisecond)
	}()
	parent.waitCalls(t, 3)
	cancel()
	select {
	case <-returned:
	case <-time.After(waitTimeout):
		t.Fatal("exitWithParent did not return after ctx was done")
	}
	if cancelled.Load() {
		t.Error("cancel was called although the parent never changed")
	}
}

// launchRun is runCommand running a launch in the background.
type launchRun struct {
	stderr *syncBuffer
	parent *parentFake
	code   chan int
}

// startLaunch runs "launch" with flags that keep the servers and Save Folders
// out, plus extra flags and the game command.
func startLaunch(t *testing.T, open opener, extra ...string) *launchRun {
	t.Helper()
	run := &launchRun{stderr: &syncBuffer{}, parent: newParent(1000), code: make(chan int, 1)}
	args := append([]string{"launch", "-lso", "", "-livesplit", "", "-state", "", "-autostart=false"}, extra...)
	go func() {
		run.code <- runCommand(args, io.Discard, run.stderr, open, run.parent.get, time.Millisecond)
	}()
	return run
}

// exitWithParent makes the parent change and returns the exit code.
func (run *launchRun) exitWithParent(t *testing.T) int {
	t.Helper()
	run.parent.waitCalls(t, 3)
	run.parent.pid.Store(1)
	select {
	case code := <-run.code:
		return code
	case <-time.After(waitTimeout):
		t.Fatalf("launch kept running after its parent exited; stderr:\n%s", run.stderr.String())
		return 0
	}
}

func TestLaunchStartsTheGameOnceAndStopsWithItsParent(t *testing.T) {
	runtimeDir(t)
	marker := filepath.Join(t.TempDir(), "marker")
	run := startLaunch(t, noWindow, append([]string{"-log", ""}, markerCommand(marker)...)...)
	waitContent(t, marker, nonEmpty)
	run.stderr.waitFor(t, "waiting for the Game Window")
	if code := run.exitWithParent(t); code != 0 {
		t.Errorf("exit code = %d, want 0; stderr:\n%s", code, run.stderr.String())
	}
	if got := lines(waitContent(t, marker, nonEmpty)); got != 1 {
		t.Errorf("the game started %d times, want once", got)
	}
}

func TestLaunchDoesNotStartTheGameWhenItsWindowExists(t *testing.T) {
	runtimeDir(t)
	marker := filepath.Join(t.TempDir(), "marker")
	open, _ := existingWindow(&stubWindow{})
	run := startLaunch(t, open, append([]string{"-log", ""}, markerCommand(marker)...)...)
	run.stderr.waitFor(t, "found the Game Window")
	if code := run.exitWithParent(t); code != 0 {
		t.Errorf("exit code = %d, want 0; stderr:\n%s", code, run.stderr.String())
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the game was started although its window exists")
	}
}

func TestLaunchWithoutAGameCommandStillStopsWithItsParent(t *testing.T) {
	runtimeDir(t)
	run := startLaunch(t, noWindow, "-log", "")
	run.stderr.waitFor(t, "waiting for the Game Window")
	if code := run.exitWithParent(t); code != 0 {
		t.Errorf("exit code = %d, want 0; stderr:\n%s", code, run.stderr.String())
	}
}

func TestLaunchLogsToTheRuntimeFolderByDefault(t *testing.T) {
	dir := runtimeDir(t)
	run := startLaunch(t, noWindow)
	logFile := filepath.Join(dir, "d2r-igt", "d2r-igt.log")
	waitContent(t, logFile, func(s string) bool { return strings.Contains(s, "d2r-igt started") })
	if code := run.exitWithParent(t); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if strings.Contains(run.stderr.String(), "d2r-igt started") {
		t.Errorf("stderr = %q, want the log in the file only", run.stderr.String())
	}
}

func TestLaunchTakesOverThePidFileAndReleasesIt(t *testing.T) {
	dir := runtimeDir(t)
	pidFile := filepath.Join(dir, "d2r-igt", "pid")
	run := startLaunch(t, noWindow, "-log", "")
	got := waitContent(t, pidFile, nonEmpty)
	if want := strconv.Itoa(os.Getpid()) + "\n"; got != want {
		t.Errorf("pid file = %q, want %q", got, want)
	}
	if code := run.exitWithParent(t); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if _, err := os.Stat(pidFile); err == nil {
		t.Error("the pid file is still there after launch returned")
	}
}

func TestLaunchFailsWithoutStartingTheGameWhenItCannotTakeOver(t *testing.T) {
	dir := runtimeDir(t)
	// A folder where the pid file belongs: it cannot be written.
	if err := os.MkdirAll(filepath.Join(dir, "d2r-igt", "pid"), 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "marker")
	args := append([]string{"launch", "-lso", "", "-livesplit", "", "-state", "", "-log", ""}, markerCommand(marker)...)
	var stderr syncBuffer
	done := make(chan int, 1)
	go func() { done <- runCommand(args, io.Discard, &stderr, noWindow, newParent(1000).get, time.Millisecond) }()
	select {
	case code := <-done:
		if code != 1 {
			t.Errorf("exit code = %d, want 1; stderr:\n%s", code, stderr.String())
		}
	case <-time.After(waitTimeout):
		t.Fatal("launch kept running although it could not take over")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the game was started although the takeover failed")
	}
	if !strings.Contains(stderr.String(), "pid") {
		t.Errorf("stderr = %q, want the error naming the pid file", stderr.String())
	}
}

func TestLaunchRejectsABadFlag(t *testing.T) {
	runtimeDir(t)
	var stderr syncBuffer
	if code := runCommand([]string{"launch", "-nope", "game"}, io.Discard, &stderr, noWindow, newParent(1000).get, time.Millisecond); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
}

// Without launch a game command is still an error, as before.
func TestRunCommandWithoutLaunchRejectsAGameCommand(t *testing.T) {
	runtimeDir(t)
	var stderr syncBuffer
	if code := runCommand([]string{"game"}, io.Discard, &stderr, noWindow, newParent(1000).get, time.Millisecond); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
}
