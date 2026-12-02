//go:build unix

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"os/signal"

	"github.com/Laska254/d2r-igt/internal/capture"
)

// The state file is a Sink of the Tracker: a Loading Screen on the Game
// Window shows up as loading in the file.
func TestRunStateFileFollowsTheLoadingScreen(t *testing.T) {
	shots := loadFrames(t)
	window := newFakeWindow(step{shot: shots.playing}, step{shot: shots.loading})
	open := func(string) (capture.Window, error) { return window, nil }
	path := filepath.Join(t.TempDir(), "state")

	caught := make(chan os.Signal, 1)
	signal.Notify(caught, syscall.SIGTERM)
	defer signal.Stop(caught)

	var stdout, stderr syncBuffer
	code := make(chan int, 1)
	go func() {
		code <- runWith([]string{"-lso", "", "-livesplit", "", "-interval", "5ms", "-state", path}, &stdout, &stderr, open)
	}()

	deadline := time.Now().Add(waitTimeout)
	for {
		data, _ := os.ReadFile(path)
		if strings.HasPrefix(string(data), "loading\n") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("state file never said loading; stderr:\n%s", stderr.String())
		}
		time.Sleep(2 * time.Millisecond)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-code:
		if got != 0 {
			t.Errorf("exit code = %d, want 0; stderr:\n%s", got, stderr.String())
		}
	case <-time.After(waitTimeout):
		t.Fatal("runWith did not return after SIGTERM")
	}
}
