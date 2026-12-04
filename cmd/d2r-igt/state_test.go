package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/capture"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func waitFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("%s was not written", path)
}

func returnsWithin(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { fn(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not return", what)
	}
}

func TestStartStateFileEmptyPathIsOff(t *testing.T) {
	sf, wait := startStateFile(context.Background(), quiet(), "")
	if sf != nil {
		t.Errorf("state file = %v, want nil", sf)
	}
	if wait == nil {
		t.Fatal("wait = nil, want a no-op function")
	}
	returnsWithin(t, "wait", wait)
}

// The file is written while ctx runs; wait returns once ctx ended and the
// file is removed.
func TestStartStateFileWritesUntilTheContextEnds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d2r-igt", "state")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sf, wait := startStateFile(ctx, quiet(), path)
	if sf == nil {
		t.Fatal("state file = nil, want a sink")
	}
	sf.SetLoading(true)
	waitFile(t, path)
	cancel()
	returnsWithin(t, "wait", wait)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("state file after wait: err = %v, want it removed", err)
	}
}

// When the writer cannot start, wait must not hang on a Run that already
// returned, and the failure is logged.
func TestStartStateFileWaitReturnsWhenTheWriterFailed(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	logs := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sf, wait := startStateFile(ctx, slog.New(slog.NewTextHandler(logs, nil)), filepath.Join(blocker, "state"))
	if sf == nil {
		t.Error("state file = nil, want a sink that drops its changes")
	}
	returnsWithin(t, "wait without cancelling", wait)
	if logs.String() == "" {
		t.Error("nothing logged for a state file that cannot be written")
	}
}

// d2r-igt writes the state file while it runs and removes it when it stops.
func TestRunWritesAndRemovesTheStateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	open := func(string) (capture.Window, error) {
		waitFile(t, path)
		return nil, fmt.Errorf("%w on plan9", capture.ErrUnsupported)
	}
	var stdout, stderr syncBuffer
	returnsWithin(t, "runWith", func() {
		if code := runWith([]string{"-lso", "", "-livesplit", "", "-state", path}, &stdout, &stderr, open); code != 1 {
			t.Errorf("exit code = %d, want 1", code)
		}
	})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("state file after exit: err = %v, want it removed", err)
	}
}

// An early return, here a taken LiveSplit One address, neither hangs nor
// leaves the state file behind.
func TestRunEarlyReturnRemovesTheStateFile(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	path := filepath.Join(t.TempDir(), "state")
	var stdout, stderr syncBuffer
	returnsWithin(t, "runWith", func() {
		args := []string{"-lso", ln.Addr().String(), "-livesplit", "", "-state", path}
		if code := runWith(args, &stdout, &stderr, nil); code != 1 {
			t.Errorf("exit code = %d, want 1; stderr: %s", code, stderr.String())
		}
	})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("state file after exit: err = %v, want it removed", err)
	}
}

// With -state empty no file is written.
func TestRunWithoutStateWritesNoFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	open := func(string) (capture.Window, error) {
		return nil, fmt.Errorf("%w on plan9", capture.ErrUnsupported)
	}
	var stdout, stderr syncBuffer
	returnsWithin(t, "runWith", func() {
		runWith([]string{"-lso", "", "-livesplit", "", "-state", ""}, &stdout, &stderr, open)
	})
	// The run's folder stays (the pid file lived in it); no file is left.
	var files []string
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if len(files) != 0 {
		t.Errorf("runtime dir holds %s, want no file", strings.Join(files, ", "))
	}
}
