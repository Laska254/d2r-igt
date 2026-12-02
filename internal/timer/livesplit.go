package timer

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"sync"
	"time"
)

// liveSplitRetry is how long Run waits before dialing LiveSplit again.
const liveSplitRetry = 3 * time.Second

// LiveSplit is a client of LiveSplit's built-in TCP server (Control > Start
// TCP Server). Run keeps reconnecting until its context ends.
type LiveSplit struct {
	addr  string
	log   *slog.Logger
	retry time.Duration

	mu      sync.Mutex
	loading bool
	runs    int  // StartRun calls so far
	paused  bool // whether the latest Run started with Game Time paused
	changed chan struct{}
}

// NewLiveSplit returns a client for the server at addr (host:port); start it
// with Run.
func NewLiveSplit(addr string, log *slog.Logger) *LiveSplit {
	return &LiveSplit{addr: addr, log: log, retry: liveSplitRetry, changed: make(chan struct{}, 1)}
}

// SetLoading records the state; Run sends it to LiveSplit.
func (l *LiveSplit) SetLoading(loading bool) {
	l.mu.Lock()
	l.loading = loading
	l.mu.Unlock()
	select {
	case l.changed <- struct{}{}:
	default:
	}
}

// StartRun resets LiveSplit and starts a new Run, with Game Time paused
// if paused. It is dropped if LiveSplit is not connected at the time.
func (l *LiveSplit) StartRun(paused bool) {
	l.mu.Lock()
	l.loading = paused
	l.paused = paused
	l.runs++
	l.mu.Unlock()
	select {
	case l.changed <- struct{}{}:
	default:
	}
}

func (l *LiveSplit) state() (loading bool, runs int, paused bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.loading, l.runs, l.paused
}

// Run connects to LiveSplit and sends every state change until ctx ends.
func (l *LiveSplit) Run(ctx context.Context) {
	var d net.Dialer
	warned := false
	for {
		conn, err := d.DialContext(ctx, "tcp", l.addr)
		if err == nil {
			l.log.Info("connected to LiveSplit", "addr", l.addr)
			warned = false
			l.serve(ctx, conn)
			if ctx.Err() == nil {
				l.log.Info("lost connection to LiveSplit", "addr", l.addr)
			}
		} else if !warned && ctx.Err() == nil {
			l.log.Info("waiting for LiveSplit server (in LiveSplit: Control > Start TCP Server)", "addr", l.addr)
			warned = true
		}
		t := time.NewTimer(l.retry)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

func (l *LiveSplit) serve(ctx context.Context, conn net.Conn) {
	closed := make(chan struct{})
	// Closing the conn ends the reader; wait for it so none outlives serve.
	defer func() {
		conn.Close()
		<-closed
	}()
	go func() {
		// The server only answers queries we never send; reading tells us when
		// it goes away.
		io.Copy(io.Discard, bufio.NewReader(conn))
		close(closed)
	}()

	// Runs started before this connection are not replayed.
	_, sentRuns, _ := l.state()
	sent, first := false, true
	for {
		loading, runs, paused := l.state()
		var cmds string
		if runs != sentRuns {
			cmds = "reset\r\nstarttimer\r\n"
			if paused {
				cmds += pauseGameTime
			}
			sentRuns, sent, first = runs, paused, false
		}
		if first || loading != sent {
			cmds += liveSplitCommand(loading)
			sent, first = loading, false
		}
		// A failed write needs no handling: it means the connection is gone,
		// which the reader above reports through closed.
		if cmds != "" {
			_, _ = io.WriteString(conn, cmds)
		}
		select {
		case <-ctx.Done():
			return
		case <-closed:
			return
		case <-l.changed:
		}
	}
}

// pauseGameTime pauses Game Time. LiveSplit leaves Game Time not initialized
// after a start and shows Real Time until it is, so a zero loading time is
// added in the same write, before every pause.
const pauseGameTime = "addloadingtimes 00:00:00\r\npausegametime\r\n"

func liveSplitCommand(loading bool) string {
	if loading {
		return pauseGameTime
	}
	return "unpausegametime\r\n"
}
