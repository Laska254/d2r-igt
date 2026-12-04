package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseFlagsDefaults(t *testing.T) {
	runtimeDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	var stderr bytes.Buffer
	cfg, err := parseFlags(nil, &stderr)
	if err != nil {
		t.Fatalf("parseFlags(nil) error = %v; stderr: %s", err, stderr.String())
	}
	want := config{
		interval:     50 * time.Millisecond,
		step:         2,
		title:        "Diablo II: Resurrected",
		lso:          "127.0.0.1:16840",
		livesplit:    "localhost:16834",
		autostart:    true,
		saveEvery:    time.Second,
		state:        filepath.Join(runtimeDir, "d2r-igt", "state"),
		openRetry:    3 * time.Second,
		refreshEvery: time.Second,
	}
	if cfg != want {
		t.Errorf("parseFlags(nil) = %+v, want %+v", cfg, want)
	}
}

func TestParseFlagsReadsEveryFlag(t *testing.T) {
	args := []string{
		"-interval", "100ms", "-step", "3", "-title", "D2R", "-log", "/tmp/d2r-igt.log",
		"-stats", "10s", "-lso", "0.0.0.0:1234", "-livesplit", "192.168.0.5:16834", "-state", "/tmp/d2r-state", "-v", "-version",
		"-stats", "10s", "-lso", "0.0.0.0:1234", "-livesplit", "192.168.0.5:16834", "-autostart=false", "-menu-pause", "-v", "-version",
	}
	cfg, err := parseFlags(args, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("parseFlags error = %v", err)
	}
	want := config{
		version:      true,
		interval:     100 * time.Millisecond,
		step:         3,
		title:        "D2R",
		logPath:      "/tmp/d2r-igt.log",
		stats:        10 * time.Second,
		lso:          "0.0.0.0:1234",
		livesplit:    "192.168.0.5:16834",
		state:        "/tmp/d2r-state",
		verbose:      true,
		menuPause:    true,
		saveEvery:    time.Second,
		openRetry:    3 * time.Second,
		refreshEvery: time.Second,
	}
	if cfg != want {
		t.Errorf("parseFlags = %+v, want %+v", cfg, want)
	}
}

// The Menu pause is opt-in: off by default, on with -menu-pause, and
// -menu-pause=false turns it off again.
func TestParseFlagsMenuPauseIsOptIn(t *testing.T) {
	tests := []struct {
		args []string
		want bool
	}{
		{nil, false},
		{[]string{"-menu-pause"}, true},
		{[]string{"-menu-pause=false"}, false},
	}
	for _, test := range tests {
		cfg, err := parseFlags(test.args, &bytes.Buffer{})
		if err != nil {
			t.Fatalf("parseFlags(%v) error = %v", test.args, err)
		}
		if cfg.menuPause != test.want {
			t.Errorf("parseFlags(%v) menuPause = %v, want %v", test.args, cfg.menuPause, test.want)
		}
	}
}

// An empty -lso turns the LiveSplit One server off.
func TestParseFlagsLsoEmptyDisables(t *testing.T) {
	cfg, err := parseFlags([]string{"-lso", ""}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("parseFlags error = %v", err)
	}
	if cfg.lso != "" {
		t.Errorf("lso = %q, want empty", cfg.lso)
	}
}

// An empty -livesplit turns the LiveSplit client off.
func TestParseFlagsLivesplitEmptyDisables(t *testing.T) {
	cfg, err := parseFlags([]string{"-livesplit", ""}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("parseFlags error = %v", err)
	}
	if cfg.livesplit != "" {
		t.Errorf("livesplit = %q, want empty", cfg.livesplit)
	}
}

func TestParseFlagsHelpListsEveryFlag(t *testing.T) {
	var stderr bytes.Buffer
	if _, err := parseFlags([]string{"-h"}, &stderr); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("parseFlags(-h) error = %v, want flag.ErrHelp", err)
	}
	for _, name := range []string{"-interval", "-step", "-title", "-log", "-stats", "-lso", "-livesplit", "-autostart", "-menu-pause", "-v", "-version"} {
		if !strings.Contains(stderr.String(), name) {
			t.Errorf("usage does not list %s:\n%s", name, stderr.String())
		}
	}
}

// A zero -interval would panic the Check ticker; values out of range are
// refused before anything starts.
func TestParseFlagsRejectsBadValues(t *testing.T) {
	tests := [][]string{
		{"-interval", "0"},
		{"-interval", "-50ms"},
		{"-step", "0"},
		{"-step", "-1"},
		{"-stats", "-1s"},
		{"-nope"},
		{"launch"},
	}
	for _, args := range tests {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var stderr bytes.Buffer
			if _, err := parseFlags(args, &stderr); err == nil {
				t.Errorf("parseFlags(%q) error = nil, want an error", args)
			}
		})
	}
}

func TestNewLoggerWritesToStderrByDefault(t *testing.T) {
	var stderr bytes.Buffer
	log, _, closeLog, err := newLogger("", false, &stderr)
	if err != nil || log == nil || closeLog == nil {
		t.Fatalf("newLogger = %v, %v, %v; want a logger, a close func and no error", log, closeLog != nil, err)
	}
	log.Info("Loading Screen: Game Time paused")
	if err := closeLog(); err != nil {
		t.Errorf("closeLog() = %v", err)
	}
	if !strings.Contains(stderr.String(), "Loading Screen: Game Time paused") {
		t.Errorf("stderr = %q, want the log line", stderr.String())
	}
	if log.Enabled(context.Background(), slog.LevelDebug) {
		t.Error("debug lines are logged without -v")
	}
}

func TestNewLoggerVerboseLogsDebug(t *testing.T) {
	log, _, closeLog, err := newLogger("", true, &bytes.Buffer{})
	if err != nil || log == nil || closeLog == nil {
		t.Fatalf("newLogger = %v, %v, %v; want a logger, a close func and no error", log, closeLog != nil, err)
	}
	defer closeLog()
	if !log.Enabled(context.Background(), slog.LevelDebug) {
		t.Error("debug lines are not logged with -v")
	}
}

// -log writes to the file, making its folder when missing, and nothing to
// standard error.
func TestNewLoggerWritesToTheLogFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "d2r-igt.log")
	var stderr bytes.Buffer
	log, _, closeLog, err := newLogger(path, false, &stderr)
	if err != nil || log == nil || closeLog == nil {
		t.Fatalf("newLogger = %v, %v, %v; want a logger, a close func and no error", log, closeLog != nil, err)
	}
	log.Info("Loading Screen ended: Game Time resumed")
	if err := closeLog(); err != nil {
		t.Errorf("closeLog() = %v", err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), "Loading Screen ended: Game Time resumed") {
		t.Errorf("log file = %q, want the log line", written)
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}

func TestNewLoggerFailsWhenTheLogCannotBeCreated(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tests := map[string]string{
		"folder is a file": filepath.Join(blocker, "logs", "d2r-igt.log"),
		"path is a folder": t.TempDir(),
	}
	for name, path := range tests {
		t.Run(name, func(t *testing.T) {
			if _, _, _, err := newLogger(path, false, &bytes.Buffer{}); err == nil {
				t.Errorf("newLogger(%q) error = nil, want an error", path)
			}
		})
	}
}

// An empty -state turns the state file off.
func TestParseFlagsEmptyStateDisablesTheStateFile(t *testing.T) {
	cfg, err := parseFlags([]string{"-state", ""}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("parseFlags error = %v", err)
	}
	if cfg.state != "" {
		t.Errorf("state = %q, want empty", cfg.state)
	}
}

func TestParseFlagsHelpDescribesState(t *testing.T) {
	var stderr bytes.Buffer
	if _, err := parseFlags([]string{"-h"}, &stderr); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("error = %v, want flag.ErrHelp", err)
	}
	if !strings.Contains(stderr.String(), "-state") {
		t.Errorf("usage = %q, want it to list -state", stderr.String())
	}
}
