package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestServePhoneViewLogsAListenerFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener.Close()
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))
	servePhoneView(context.Background(), log, &closeRecorder{}, listener)
	if !strings.Contains(out.String(), "Phone View server stopped") {
		t.Errorf("log = %q, want the failure", out.String())
	}
}

// closeRecorder is a phoneHandler that counts how often it was closed.
type closeRecorder struct{ closed int }

func (*closeRecorder) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	http.NotFound(writer, request)
}

func (recorder *closeRecorder) Close() { recorder.closed++ }

func TestServePhoneViewClosesTheViewWhenItStops(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	view := &closeRecorder{}
	servePhoneView(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), view, listener)
	if view.closed != 1 {
		t.Errorf("Close calls = %d, want 1 (the connection to OBS is let go)", view.closed)
	}
}
