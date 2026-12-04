package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/tracker"
	"github.com/coder/websocket"
)

func TestParseFlagsAutostartCanBeTurnedOff(t *testing.T) {
	for args, want := range map[string]bool{"-autostart=false": false, "-autostart": true, "": true} {
		var a []string
		if args != "" {
			a = []string{args}
		}
		cfg, err := parseFlags(a, &bytes.Buffer{})
		if err != nil || cfg.autostart != want {
			t.Errorf("parseFlags(%v): autostart = %v, err = %v; want %v", a, cfg.autostart, err, want)
		}
	}
}

// autoSink records what it is told, safe for the watcher goroutine.
type autoSink struct {
	starts chan bool
}

func (s *autoSink) SetLoading(bool) {}
func (s *autoSink) StartRun(p bool) { s.starts <- p }

func autoConfig(dirs ...string) config {
	cfg := testConfig()
	cfg.autostart = true
	cfg.saveEvery = 5 * time.Millisecond
	cfg.saves = strings.Join(dirs, string(os.PathListSeparator))
	return cfg
}

func touchSave(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

// primeSaves returns once the Watcher on each dir has listed it, without
// sleeping: it creates probe characters until the sink reports a Run for one,
// which only a listing after the probe's creation can cause. Runs the probes
// started are drained.
func primeSaves(t *testing.T, sink *autoSink, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		for i := 0; ; i++ {
			if i > 50 {
				t.Fatalf("the Watcher on %s did not list it", dir)
			}
			touchSave(t, dir, "probe-"+strconv.Itoa(i)+".d2s")
			select {
			case <-sink.starts:
			case <-time.After(100 * time.Millisecond):
				continue
			}
			break
		}
	}
}

func TestStartAutoStartStartsARunPausedForEachNewCharacterInEverySaveFolder(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	touchSave(t, a, "Old.d2s")
	sink := &autoSink{starts: make(chan bool, 10)}
	var logs syncBuffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startAutoStart(ctx, log, autoConfig(a, b), t.TempDir(), tracker.New(log, true, sink))
	primeSaves(t, sink, a, b)
	select {
	case <-sink.starts:
		t.Fatal("a character present at the start started a Run")
	default:
	}
	touchSave(t, a, "Hero.d2s")
	touchSave(t, b, "Other.d2s")
	for i := 0; i < 2; i++ {
		select {
		case paused := <-sink.starts:
			if !paused {
				t.Error("Run started with Game Time running, want paused")
			}
		case <-time.After(waitTimeout):
			t.Fatalf("got %d Runs, want 2; log:\n%s", i, logs.String())
		}
	}
}

func TestStartAutoStartOffStartsNothing(t *testing.T) {
	dir := t.TempDir()
	sink := &autoSink{starts: make(chan bool, 10)}
	cfg := autoConfig(dir)
	cfg.autostart = false
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	startAutoStart(ctx, log, cfg, t.TempDir(), tracker.New(log, true, sink))
	time.Sleep(100 * time.Millisecond) // no Watcher runs: nothing to wait for, only to give it the chance
	touchSave(t, dir, "Hero.d2s")
	time.Sleep(200 * time.Millisecond)
	select {
	case <-sink.starts:
		t.Fatal("-autostart=false still started a Run")
	default:
	}
}

// A .ctlo name without digits is not an Online Character's creation, so it
// never starts a Run.
func TestStartAutoStartIgnoresACtloWithoutDigits(t *testing.T) {
	dir := t.TempDir()
	sink := &autoSink{starts: make(chan bool, 10)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	startAutoStart(ctx, log, autoConfig(dir), t.TempDir(), tracker.New(log, true, sink))
	primeSaves(t, sink, dir)
	touchSave(t, dir, "Online.ctlo")
	// A Watcher that wrongly reported it would do so within a few listings.
	time.Sleep(200 * time.Millisecond)
	select {
	case <-sink.starts:
		t.Fatal("a .ctlo without digits started a Run")
	default:
	}
}

func TestStartAutoStartSaysWhenThereIsNoSaveFolder(t *testing.T) {
	var logs syncBuffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	cfg := autoConfig()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startAutoStart(ctx, log, cfg, t.TempDir(), tracker.New(log, true))
	if !strings.Contains(logs.String(), "no Save Folder") {
		t.Errorf("log does not say there is no Save Folder:\n%s", logs.String())
	}
}

// The creation of an Offline Character resets and starts LiveSplit One with
// Game Time paused; Game Time starts when the Loading Screen after creation
// ends.
func TestAutoStartEndToEndWithLiveSplitOne(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := probe.Addr().String()
	probe.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lso, err := startLiveSplitOne(ctx, log, addr)
	if err != nil {
		t.Fatal(err)
	}
	saves := t.TempDir()
	touchSave(t, saves, "Old.d2s")
	track := tracker.New(log, true, lso)
	startAutoStart(ctx, log, autoConfig(saves), t.TempDir(), track)

	dctx, dcancel := context.WithTimeout(ctx, 10*time.Second)
	defer dcancel()
	c, _, err := websocket.Dial(dctx, "ws://"+addr, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.CloseNow()
	msgs := make(chan string, 100)
	go func() {
		for {
			_, data, err := c.Read(dctx)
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
		case <-dctx.Done():
			t.Fatal("no message arrived")
			return ""
		}
	}
	if got := read(); !strings.Contains(got, "resumeGameTime") {
		t.Fatalf("first message = %s, want resumeGameTime", got)
	}
	// Create characters until the Watcher, which lists the folder some time
	// after startAutoStart, reports one: a reset is the first message of it.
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
	// The creation Loading Screen is ignored during the hold; the gameplay
	// after it resumes Game Time.
	time.Sleep(tracker.StartHold)
	track.Observe(time.Now(), tracker.LoadingScreen)
	track.Observe(time.Now(), tracker.Playing)
	if got := read(); !strings.Contains(got, "resumeGameTime") {
		t.Errorf("message = %s, want resumeGameTime", got)
	}
}

// An Online Character's creation leads to the lobby: the Run starts at the
// Loading Screen after the Play click, however long after, and not before.
func TestStartAutoStartOnlineCharacterStartsTheRunAtTheNextLoadingScreen(t *testing.T) {
	dir := t.TempDir()
	sink := &autoSink{starts: make(chan bool, 10)}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	track := tracker.New(log, true, sink)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startAutoStart(ctx, log, autoConfig(dir), t.TempDir(), track)
	primeSaves(t, sink, dir)
	touchSave(t, dir, "test225105533.keyo")
	touchSave(t, dir, "test225105533.ctlo")
	// Time in the lobby: Checks that see no Loading Screen start nothing.
	time.Sleep(200 * time.Millisecond)
	track.Observe(time.Now(), tracker.Playing)
	select {
	case <-sink.starts:
		t.Fatal("the Run started before the Loading Screen after the Play click")
	case <-time.After(100 * time.Millisecond):
	}
	track.Observe(time.Now(), tracker.LoadingScreen)
	select {
	case paused := <-sink.starts:
		if !paused {
			t.Error("Run started with Game Time running, want paused")
		}
	case <-time.After(waitTimeout):
		t.Fatal("no Run started at the Loading Screen")
	}
}
