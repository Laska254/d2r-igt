package timer

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestServeDisconnectsClientsBeforeReturning(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := NewLiveSplitOne(slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, ln) }()

	dctx, dcancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer dcancel()
	c, _, err := websocket.Dial(dctx, "ws://"+ln.Addr().String(), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.CloseNow()
	expect(t, c, resume)

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Serve = %v, want nil", err)
	}
	if _, _, err := c.Read(dctx); err == nil {
		t.Error("client still connected after Serve returned")
	}
	s.mu.Lock()
	n := len(s.clients)
	s.mu.Unlock()
	if n != 0 {
		t.Errorf("%d clients left after Serve returned", n)
	}
}

func TestHandlerRefusesConnectionsWhileStopping(t *testing.T) {
	s := NewLiveSplitOne(slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.stopping = true
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
}

func TestSlowClientConnectionIsCancelled(t *testing.T) {
	s := NewLiveSplitOne(slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	slow := &lsoClient{send: make(chan string, 1), cancel: cancel}
	s.clients[slow] = struct{}{}

	s.SetLoading(true)  // fills the queue
	s.SetLoading(false) // overflows: dropped and its connection cancelled
	if ctx.Err() == nil {
		t.Error("slow client's connection context not cancelled")
	}
}
