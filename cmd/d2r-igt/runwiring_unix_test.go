//go:build unix

package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/capture"
	"github.com/Laska254/d2r-igt/internal/tracker"
	"github.com/coder/websocket"
)

// runWith wires Auto Start to the Timers: a new Offline Character in the Save
// Folder resets and starts LiveSplit One with Game Time paused.
func TestRunWithAutoStartsARunInLiveSplitOne(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := probe.Addr().String()
	probe.Close()
	saves := t.TempDir()
	touchSave(t, saves, "Old.d2s")

	// The test catches SIGTERM too, so a run that does not cannot kill it.
	caught := make(chan os.Signal, 1)
	signal.Notify(caught, syscall.SIGTERM)
	defer signal.Stop(caught)

	open := func(string) (capture.Window, error) { return nil, capture.ErrNotFound }
	stderr := &syncBuffer{}
	code := make(chan int, 1)
	go func() {
		code <- runWith([]string{"-saves", saves, "-lso", addr, "-livesplit", ""}, &syncBuffer{}, stderr, open)
	}()
	stderr.waitFor(t, "watching the Save Folder")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws://"+addr, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.CloseNow()
	msgs := make(chan string, 100)
	go func() {
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			msgs <- string(data)
		}
	}()
	read := func() string {
		select {
		case m := <-msgs:
			return m
		case <-ctx.Done():
			t.Fatalf("no message arrived; stderr:\n%s", stderr.String())
			return ""
		}
	}
	if got := read(); !strings.Contains(got, "resumeGameTime") {
		t.Fatalf("first message = %s, want resumeGameTime", got)
	}
	// Create characters until the Watcher, which lists the folder some time
	// after "watching the Save Folder", reports one: a reset is its first message.
	var first string
	for i := 0; first == ""; i++ {
		if i > 50 {
			t.Fatal("the Watcher did not report a new character")
		}
		touchSave(t, saves, "Hero"+strconv.Itoa(i)+".d2s")
		select {
		case first = <-msgs:
		case <-time.After(100 * time.Millisecond):
		}
	}
	if !strings.Contains(first, `"reset"`) {
		t.Fatalf("message = %s, want \"reset\"", first)
	}
	for _, want := range []string{`"start"`, "initializeGameTime", "pauseGameTime"} {
		if got := read(); !strings.Contains(got, want) {
			t.Fatalf("message = %s, want %s", got, want)
		}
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
		t.Fatalf("runWith did not return; stderr:\n%s", stderr.String())
	}
}

// The function startAutoStart returns waits for every Watcher to return once
// ctx is done.
func TestStartAutoStartWaitReturnsOnceTheWatchersStop(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithCancel(context.Background())
	wait := startAutoStart(ctx, log, autoConfig(t.TempDir(), t.TempDir()), t.TempDir(), tracker.New(log, true))
	cancel()
	done := make(chan struct{})
	go func() { wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(waitTimeout):
		t.Fatal("wait did not return after ctx was done")
	}
}
