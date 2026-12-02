package main

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"strings"
	"testing"

	"github.com/Laska254/d2r-igt/internal/timer"
)

func TestServeLiveSplitOneLogsAListenerFailure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))
	serveLiveSplitOne(context.Background(), log, timer.NewLiveSplitOne(log), ln)
	if !strings.Contains(out.String(), "LiveSplit One server stopped") {
		t.Errorf("log = %q, want the failure", out.String())
	}
}
