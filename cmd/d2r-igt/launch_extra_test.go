//go:build unix

package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/capture"
)

// closeFailWindow is a Game Window whose Close fails.
type closeFailWindow struct{ stubWindow }

func (*closeFailWindow) Close() error { return errors.New("boom") }

func TestStartGameLogsAWindowThatDoesNotClose(t *testing.T) {
	var logged syncBuffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	open := func(string) (capture.Window, error) { return &closeFailWindow{}, nil }
	if startGame(log, io.Discard, defaultTitle, open, []string{"true"}) {
		t.Error("startGame = true, want false")
	}
	if !strings.Contains(logged.String(), "boom") {
		t.Errorf("log = %q, want the close error", logged.String())
	}
}

func TestLaunchFailsWhenTheRuntimeFolderCannotBeMade(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", file)
	logFile := filepath.Join(t.TempDir(), "log")
	var stderr syncBuffer
	code := runCommand([]string{"launch", "-log", logFile, "-lso", "", "-livesplit", "", "-state", ""}, io.Discard, &stderr, noWindow, newParent(1000).get, time.Millisecond)
	if code != 1 {
		t.Errorf("exit code = %d, want 1; stderr:\n%s", code, stderr.String())
	}
	data, _ := os.ReadFile(logFile)
	if !strings.Contains(string(data), "d2r-igt cannot start") {
		t.Errorf("log = %q, want the reason a launch cannot start", data)
	}
	if stderr.String() != "" {
		t.Errorf("stderr = %q, want the reason in the log only", stderr.String())
	}
}

func TestStartGameDoesNotStartTheCommandWhenLookingForTheWindowFails(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	var logged syncBuffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	open := func(string) (capture.Window, error) { return nil, errors.New("no display") }
	if startGame(log, io.Discard, defaultTitle, open, markerCommand(marker)) {
		t.Error("startGame = true, want false")
	}
	if !strings.Contains(logged.String(), "no display") {
		t.Errorf("log = %q, want the open error", logged.String())
	}
	second := filepath.Join(t.TempDir(), "second")
	startGame(discard(), io.Discard, defaultTitle, noWindow, markerCommand(second))
	waitContent(t, second, nonEmpty)
	if _, err := os.Stat(marker); err == nil {
		t.Error("the command ran although the window could not be looked for")
	}
}

// A writer that is no file gets no output and does not hold startGame up,
// although the game keeps running.
func TestStartGameSendsOutputNowhereWhenTheLogIsNoFile(t *testing.T) {
	var out syncBuffer
	pidFile := filepath.Join(t.TempDir(), "pid")
	command := []string{"sh", "-c", `echo $$ > "$1"; echo hello; exec sleep 30`, "sh", pidFile}
	returnsWithin(t, "startGame", func() {
		if !startGame(discard(), &out, defaultTitle, noWindow, command) {
			t.Error("startGame = false, want true")
		}
	})
	pid, err := strconv.Atoi(strings.TrimSpace(waitContent(t, pidFile, func(s string) bool { return strings.HasSuffix(s, "\n") })))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	time.Sleep(50 * time.Millisecond)
	if out.String() != "" {
		t.Errorf("output = %q, want none", out.String())
	}
}

// The game is not our child (nothing of ours has to reap it) and no child of
// ours is left as a zombie.
func TestStartGameLeavesNoChildOfOursBehind(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	command := []string{"sh", "-c", `echo $$ > "$1"; exec sleep 30`, "sh", pidFile}
	if !startGame(discard(), io.Discard, defaultTitle, noWindow, command) {
		t.Fatal("startGame = false, want true")
	}
	pid := waitContent(t, pidFile, func(s string) bool { return strings.HasSuffix(s, "\n") })
	pid = strings.TrimSpace(pid)
	n, _ := strconv.Atoi(pid)
	t.Cleanup(func() { syscall.Kill(n, syscall.SIGKILL) })
	if parent := parentOf(t, pid); parent == os.Getpid() {
		t.Errorf("the game is our child (parent %d)", parent)
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Skip(err)
	}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}
		rest := strings.Fields(string(data[strings.LastIndexByte(string(data), ')')+1:]))
		if len(rest) > 1 && rest[0] == "Z" && rest[1] == strconv.Itoa(os.Getpid()) {
			t.Errorf("process %s is a zombie child of ours", e.Name())
		}
	}
}

// parentOf returns the parent process ID of the process from /proc.
func parentOf(t *testing.T, process string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("/proc", process, "stat"))
	if err != nil {
		t.Skipf("no /proc: %v", err)
	}
	rest := strings.Fields(string(data[strings.LastIndexByte(string(data), ')')+1:]))
	ppid, err := strconv.Atoi(rest[1])
	if err != nil {
		t.Fatal(err)
	}
	return ppid
}

func TestPlainRunTakesOverThePidFileToo(t *testing.T) {
	dir := runtimeDir(t)
	pidFile := filepath.Join(dir, "d2r-igt", "pid")
	var during string
	open := func(string) (capture.Window, error) {
		data, _ := os.ReadFile(pidFile)
		during = string(data)
		return nil, capture.ErrUnsupported
	}
	var stderr syncBuffer
	returnsWithin(t, "runWith", func() {
		runWith([]string{"-log", "", "-lso", "", "-livesplit", "", "-state", ""}, io.Discard, &stderr, open)
	})
	if want := strconv.Itoa(os.Getpid()) + "\n"; during != want {
		t.Errorf("pid file during the run = %q, want %q", during, want)
	}
	if _, err := os.Stat(pidFile); err == nil {
		t.Error("the pid file is still there after the run")
	}
}

// The parent read before Takeover is the one that counts: when it is gone by
// the first look inside the watcher, the launch ends.
func TestBeginLaunchComparesWithTheParentReadBeforeTakeover(t *testing.T) {
	ctx, end := beginLaunch(context.Background(), discard(), nil, defaultTitle, nil, noWindow, 500, newParent(1).get, time.Millisecond)
	defer end()
	select {
	case <-ctx.Done():
	case <-time.After(waitTimeout):
		t.Fatal("launch kept running although the parent changed since it was read")
	}
}

// A shell that fails (here one that is /bin/false) is reported, and the game
// is not said to have started.
func TestStartGameReportsAShellThatFails(t *testing.T) {
	bin := t.TempDir()
	for _, name := range []string{"sh", "setsid", "game"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/false\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	var logged syncBuffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	if startGame(log, io.Discard, defaultTitle, noWindow, []string{"game"}) {
		t.Error("startGame = true, want false")
	}
	if !strings.Contains(logged.String(), "level=ERROR") || !strings.Contains(logged.String(), "game") {
		t.Errorf("log = %q, want an error line naming the command", logged.String())
	}
}
