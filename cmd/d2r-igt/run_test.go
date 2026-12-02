package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/capture"
)

func TestRunVersion(t *testing.T) {
	old := version
	version = "v1.2.3"
	t.Cleanup(func() { version = old })

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-version"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr: %s", code, stderr.String())
	}
	if got, want := stdout.String(), "d2r-igt v1.2.3\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestRunUnknownFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-nope"}, &stdout, &stderr); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
}

func TestRunHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-h"}, &stdout, &stderr); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
	if !strings.Contains(stderr.String(), "-version") {
		t.Errorf("stderr = %q, want usage listing -version", stderr.String())
	}
}

// A log file that cannot be created stops d2r-igt before it watches the
// game, saying why on standard error.
func TestRunFailsWhenTheLogCannotBeCreated(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-log", filepath.Join(blocker, "d2r-igt.log")}, &stdout, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), blocker) {
		t.Errorf("stderr = %q, want it to name the log path", stderr.String())
	}
}

// Where Game Window capture is unsupported, run logs the error on standard
// error and exits with code 1 at once instead of waiting for a window.
func TestRunExitsWhenCaptureIsUnsupported(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	open := func(string) (capture.Window, error) {
		return nil, fmt.Errorf("%w on plan9", capture.ErrUnsupported)
	}

	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- runWith([]string{"-lso", ""}, &stdout, &stderr, open) }()
	select {
	case code := <-done:
		if code != 1 {
			t.Errorf("exit code = %d, want 1; stderr: %s", code, stderr.String())
		}
	case <-time.After(waitTimeout):
		t.Fatal("run kept waiting for the Game Window")
	}
	if !strings.Contains(stderr.String(), "not supported") || !strings.Contains(stderr.String(), "plan9") {
		t.Errorf("stderr = %q, want the unsupported error", stderr.String())
	}
}
