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

// A handler that has returned must have removed its client: Serve waits for
// handlers, so a client still in s.clients after Wait would outlive Serve.
// Holding s.mu keeps any separate drop goroutine from running, which makes the
// ordering deterministic instead of a scheduling accident.
func TestHandlerRemovesItsClientBeforeItEnds(t *testing.T) {
	s := NewLiveSplitOne(slog.New(slog.NewTextHandler(io.Discard, nil)))
	baseCtx, stop := context.WithCancel(context.Background())
	defer stop()
	ts := httptest.NewUnstartedServer(s.Handler())
	ts.Config.BaseContext = func(net.Listener) context.Context { return baseCtx }
	ts.Start()
	defer ts.Close()

	dctx, dcancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer dcancel()
	c, _, err := websocket.Dial(dctx, "ws"+ts.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.CloseNow()
	expect(t, c, resume)

	s.mu.Lock()
	locked := true
	unlock := func() {
		if locked {
			locked = false
			s.mu.Unlock()
		}
	}
	defer unlock()

	stop() // ends the handler's context while nothing can take s.mu
	ended := make(chan struct{})
	go func() { s.handlers.Wait(); close(ended) }()

	select {
	case <-ended:
		// The handler is gone while we still hold s.mu, so it left its client
		// behind for a goroutine that has not run yet.
		if n := len(s.clients); n != 0 {
			t.Errorf("handler ended with %d clients still registered", n)
		}
	case <-time.After(300 * time.Millisecond):
		// The handler is still removing its client, which needs s.mu.
	}
	unlock()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not end after its context was cancelled")
	}
	s.mu.Lock()
	n := len(s.clients)
	s.mu.Unlock()
	if n != 0 {
		t.Errorf("%d clients left after the handler ended", n)
	}
}
