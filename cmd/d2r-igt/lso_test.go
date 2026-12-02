package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestStartLiveSplitOneEmptyAddressIsOff(t *testing.T) {
	lso, err := startLiveSplitOne(context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil)), "")
	if err != nil || lso != nil {
		t.Errorf("startLiveSplitOne(\"\") = %v, %v; want nil, nil", lso, err)
	}
}

func TestStartLiveSplitOneServesUntilTheContextEnds(t *testing.T) {
	// find a free port, then hand it over
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := probe.Addr().String()
	probe.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lso, err := startLiveSplitOne(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), addr)
	if err != nil || lso == nil {
		t.Fatalf("startLiveSplitOne = %v, %v; want a server", lso, err)
	}
	dctx, dcancel := context.WithTimeout(ctx, 5*time.Second)
	defer dcancel()
	c, _, err := websocket.Dial(dctx, "ws://"+addr, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.CloseNow()
	if _, data, err := c.Read(dctx); err != nil || !strings.Contains(string(data), "resumeGameTime") {
		t.Errorf("first message = %q, %v; want resumeGameTime", data, err)
	}

	cancel()
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err != nil {
			break
		}
		conn.Close()
		if time.Now().After(deadline) {
			t.Fatal("address still accepts connections after the context ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStartLiveSplitOneFailsWhenTheAddressIsTaken(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	lso, err := startLiveSplitOne(context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil)), taken.Addr().String())
	if err == nil || lso != nil {
		t.Errorf("startLiveSplitOne(taken) = %v, %v; want nil and an error", lso, err)
	}
}

// d2r-igt stops before watching the game when -lso cannot be listened on,
// saying why on standard error.
func TestRunFailsWhenLiveSplitOneCannotListen(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-lso", taken.Addr().String()}, &stdout, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), taken.Addr().String()) {
		t.Errorf("stderr = %q, want it to name the address", stderr.String())
	}
}
