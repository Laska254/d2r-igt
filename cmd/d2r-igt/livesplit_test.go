package main

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"
)

func TestStartLiveSplitEmptyAddressIsOff(t *testing.T) {
	if ls := startLiveSplit(context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil)), ""); ls != nil {
		t.Errorf("startLiveSplit(\"\") = %v, want nil", ls)
	}
}

// The client connects to the server at the address, sends the state, and
// stops with the context.
func TestStartLiveSplitConnectsUntilTheContextEnds(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ls := startLiveSplit(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), ln.Addr().String())
	if ls == nil {
		t.Fatal("startLiveSplit returned nil, want a client")
	}
	conn, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(conn)
	if line, err := r.ReadString('\n'); err != nil || line != "unpausegametime\r\n" {
		t.Fatalf("first command = %q, %v; want unpausegametime", line, err)
	}
	ls.SetLoading(true)
	for _, want := range []string{"addloadingtimes 00:00:00\r\n", "pausegametime\r\n"} {
		if line, err := r.ReadString('\n'); err != nil || line != want {
			t.Fatalf("command after SetLoading(true) = %q, %v; want %q", line, err, want)
		}
	}
	cancel()
	if _, err := r.ReadByte(); err != io.EOF {
		t.Errorf("read after the context ended = %v, want EOF", err)
	}
}
