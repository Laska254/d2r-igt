package timer

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"
)

const (
	lsInit   = "addloadingtimes 00:00:00\r\n"
	lsPause  = "pausegametime\r\n"
	lsResume = "unpausegametime\r\n"
	lsReset  = "reset\r\n"
	lsStart  = "starttimer\r\n"
)

// fakeLiveSplit is a TCP server standing in for LiveSplit's.
type fakeLiveSplit struct {
	ln    net.Listener
	conns chan net.Conn
}

func listenFake(t *testing.T, addr string) *fakeLiveSplit {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeLiveSplit{ln: ln, conns: make(chan net.Conn, 16)}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			f.conns <- c
		}
	}()
	return f
}

func (f *fakeLiveSplit) addr() string { return f.ln.Addr().String() }

// accept waits for the next client; the connection closes with the test.
func (f *fakeLiveSplit) accept(t *testing.T) *fakeConn {
	t.Helper()
	select {
	case c := <-f.conns:
		t.Cleanup(func() { c.Close() })
		return &fakeConn{Conn: c, r: bufio.NewReader(c)}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the client to connect")
		return nil
	}
}

type fakeConn struct {
	net.Conn
	r *bufio.Reader
}

// expect reads one line per want and compares it, CRLF included.
func (c *fakeConn) expect(t *testing.T, want ...string) {
	t.Helper()
	for _, w := range want {
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		got, err := c.r.ReadString('\n')
		if err != nil {
			t.Fatalf("reading %q: got %q, %v", w, got, err)
		}
		if got != w {
			t.Fatalf("command = %q, want %q", got, w)
		}
	}
}

// startLiveSplit runs a client against addr until the test ends.
func startLiveSplitClient(t *testing.T, addr string) (*LiveSplit, *syncBuffer, context.CancelFunc, <-chan struct{}) {
	t.Helper()
	logs := &syncBuffer{}
	l := NewLiveSplit(addr, slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	l.retry = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return l, logs, cancel, done
}

func TestNewLiveSplitRedialsEveryThreeSeconds(t *testing.T) {
	l := NewLiveSplit("localhost:16834", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if l.retry != 3*time.Second {
		t.Errorf("retry = %v, want 3s", l.retry)
	}
}

func TestConnectSendsTheCurrentState(t *testing.T) {
	for _, tc := range []struct {
		name    string
		loading bool
		want    []string
	}{
		{"not loading", false, []string{lsResume}},
		{"loading", true, []string{lsInit, lsPause}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := listenFake(t, "127.0.0.1:0")
			l := NewLiveSplit(f.addr(), slog.New(slog.NewTextHandler(io.Discard, nil)))
			l.retry = 10 * time.Millisecond
			l.SetLoading(tc.loading)
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { l.Run(ctx); close(done) }()
			defer func() { cancel(); <-done }()
			f.accept(t).expect(t, tc.want...)
		})
	}
}

func TestSetLoadingSendsChangesAndSkipsRepeats(t *testing.T) {
	f := listenFake(t, "127.0.0.1:0")
	l, _, _, _ := startLiveSplitClient(t, f.addr())
	c := f.accept(t)
	c.expect(t, lsResume)
	l.SetLoading(true)
	l.SetLoading(true)
	c.expect(t, lsInit, lsPause)
	l.SetLoading(false)
	l.SetLoading(false)
	// a repeat would show up before this
	c.expect(t, lsResume)
	l.SetLoading(true)
	c.expect(t, lsInit, lsPause)
}

func TestStartRunUnpausedResetsAndStarts(t *testing.T) {
	f := listenFake(t, "127.0.0.1:0")
	l, _, _, _ := startLiveSplitClient(t, f.addr())
	c := f.accept(t)
	c.expect(t, lsResume)
	l.StartRun(false)
	c.expect(t, lsReset, lsStart)
	// nothing else was sent: the next command comes from this change
	l.SetLoading(true)
	c.expect(t, lsInit, lsPause)
}

func TestStartRunPausedResetsStartsAndPauses(t *testing.T) {
	f := listenFake(t, "127.0.0.1:0")
	l, _, _, _ := startLiveSplitClient(t, f.addr())
	c := f.accept(t)
	c.expect(t, lsResume)
	l.StartRun(true)
	c.expect(t, lsReset, lsStart, lsInit, lsPause)
	// the Run began loading, so the loading state is remembered
	l.SetLoading(false)
	c.expect(t, lsResume)
}

func TestStartRunUnpausedAfterLoadingClearsTheState(t *testing.T) {
	f := listenFake(t, "127.0.0.1:0")
	l, _, _, _ := startLiveSplitClient(t, f.addr())
	c := f.accept(t)
	c.expect(t, lsResume)
	l.SetLoading(true)
	c.expect(t, lsInit, lsPause)
	l.StartRun(false)
	c.expect(t, lsReset, lsStart)
	// a new loading is a change from "not loading"
	l.SetLoading(true)
	c.expect(t, lsInit, lsPause)
}

// A Run started while LiveSplit is not connected is not replayed on connect:
// only the current state goes out.
func TestRunStartedWhileDisconnectedIsNotReplayed(t *testing.T) {
	f := listenFake(t, "127.0.0.1:0")
	l := NewLiveSplit(f.addr(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	l.retry = 10 * time.Millisecond
	l.StartRun(true)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	c := f.accept(t)
	c.expect(t, lsInit, lsPause)
	l.SetLoading(false)
	c.expect(t, lsResume)
}

func TestReconnectsAndSendsTheStateAtThatTime(t *testing.T) {
	f := listenFake(t, "127.0.0.1:0")
	l, logs, _, _ := startLiveSplitClient(t, f.addr())
	first := f.accept(t)
	first.expect(t, lsResume)
	first.Close()
	waitFor(t, "the lost connection to be logged", func() bool {
		return strings.Contains(logs.String(), "lost connection to LiveSplit")
	})
	// both happen while no connection is up, or just before the redial
	l.SetLoading(true)
	l.StartRun(false)
	second := f.accept(t)
	second.expect(t, lsResume)
	l.SetLoading(true)
	second.expect(t, lsInit, lsPause)
}

func TestWaitsForTheServerAndConnectsWhenItAppears(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := probe.Addr().String()
	probe.Close()

	_, logs, _, _ := startLiveSplitClient(t, addr)
	waitFor(t, "the waiting message", func() bool {
		return strings.Contains(logs.String(), "waiting for LiveSplit server")
	})
	time.Sleep(60 * time.Millisecond) // several failed dials
	if n := strings.Count(logs.String(), "waiting for LiveSplit server"); n != 1 {
		t.Errorf("waiting message logged %d times, want once", n)
	}
	f := listenFake(t, addr)
	f.accept(t).expect(t, lsResume)
	waitFor(t, "the connected message", func() bool {
		return strings.Contains(logs.String(), "connected to LiveSplit")
	})
}

func TestRunEndsWithTheContextWhileConnected(t *testing.T) {
	f := listenFake(t, "127.0.0.1:0")
	_, _, cancel, done := startLiveSplitClient(t, f.addr())
	c := f.accept(t)
	c.expect(t, lsResume)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after the context ended")
	}
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.r.ReadByte(); err != io.EOF {
		t.Errorf("read after the context ended = %v, want EOF (connection closed)", err)
	}
}

func TestRunEndsWithTheContextWhileWaiting(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := probe.Addr().String()
	probe.Close()
	_, logs, cancel, done := startLiveSplitClient(t, addr)
	waitFor(t, "the waiting message", func() bool {
		return strings.Contains(logs.String(), "waiting for LiveSplit server")
	})
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after the context ended")
	}
	if strings.Contains(logs.String(), "lost connection") {
		t.Errorf("log = %q; ending the context is not a lost connection", logs.String())
	}
}

// Classic LiveSplit shows Real Time while Game Time is not initialized, so
// every pause is preceded by addloadingtimes 00:00:00, never an unpause.
func TestEveryPauseIsPrecededByAddLoadingTimesAndNoUnpauseIs(t *testing.T) {
	f := listenFake(t, "127.0.0.1:0")
	l, _, _, _ := startLiveSplitClient(t, f.addr())
	c := f.accept(t)
	c.expect(t, lsResume)
	l.SetLoading(true)
	c.expect(t, lsInit, lsPause)
	l.SetLoading(false)
	c.expect(t, lsResume)
	l.StartRun(true)
	c.expect(t, lsReset, lsStart, lsInit, lsPause)
	l.SetLoading(false)
	c.expect(t, lsResume)
	l.SetLoading(true)
	c.expect(t, lsInit, lsPause)
}
