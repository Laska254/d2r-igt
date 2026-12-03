package timer

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const (
	pause  = `{"command":"pauseGameTime"}`
	resume = `{"command":"resumeGameTime"}`
	initGT = `{"command":"initializeGameTime"}`
	reset  = `{"command":"reset","saveAttempt":true}`
	start  = `{"command":"start"}`
)

// syncBuffer is a log sink safe for the server's goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newServer(t *testing.T) (*LiveSplitOne, *httptest.Server, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	s := NewLiveSplitOne(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts, logs
}

func dial(t *testing.T, ts *httptest.Server, opts *websocket.DialOptions) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/any/path", opts)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c
}

func read(t *testing.T, c *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(data)
}

func expect(t *testing.T, c *websocket.Conn, want ...string) {
	t.Helper()
	for _, w := range want {
		if got := read(t, c); got != w {
			t.Fatalf("message = %s, want %s", got, w)
		}
	}
}

func send(t *testing.T, c *websocket.Conn, msg string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// waitFor polls cond for up to 5 seconds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (s *LiveSplitOne) clientCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.clients)
}

func TestNewClientGetsTheCurrentState(t *testing.T) {
	tests := []struct {
		name    string
		loading bool
		want    string
	}{
		{"not loading", false, resume},
		{"loading", true, pause},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, ts, _ := newServer(t)
			s.SetLoading(tt.loading)
			expect(t, dial(t, ts, nil), tt.want)
		})
	}
}

func TestSetLoadingReachesEveryClientAndSkipsRepeats(t *testing.T) {
	s, ts, _ := newServer(t)
	a, b := dial(t, ts, nil), dial(t, ts, nil)
	expect(t, a, resume)
	expect(t, b, resume)
	waitFor(t, "two clients", func() bool { return s.clientCount() == 2 })

	s.SetLoading(true)
	s.SetLoading(true) // no change: nothing is sent
	s.SetLoading(false)
	expect(t, a, pause, resume)
	expect(t, b, pause, resume)
}

func TestStartedEventInitializesGameTime(t *testing.T) {
	tests := []struct {
		name    string
		loading bool
		want    []string
	}{
		{"not loading", false, []string{initGT}},
		{"loading", true, []string{initGT, pause}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, ts, _ := newServer(t)
			s.SetLoading(tt.loading)
			c := dial(t, ts, nil)
			read(t, c) // current state
			send(t, c, `{"event":"Started"}`)
			expect(t, c, tt.want...)
		})
	}
}

func TestOtherEventsAndGarbageAreIgnored(t *testing.T) {
	_, ts, logs := newServer(t)
	c := dial(t, ts, nil)
	read(t, c)
	send(t, c, `not json`)
	send(t, c, `{"event":"Splitted"}`)
	send(t, c, `{"error":{"code":"NotRunning","message":"no run"}}`)
	send(t, c, `{"event":"Started"}`)
	expect(t, c, initGT) // the Started event is the first to be answered
	waitFor(t, "the rejection in the debug log", func() bool {
		return strings.Contains(logs.String(), "NotRunning")
	})
}

func TestStartRunSendsResetStartInitialize(t *testing.T) {
	s, ts, _ := newServer(t)
	c := dial(t, ts, nil)
	expect(t, c, resume)
	waitFor(t, "client", func() bool { return s.clientCount() == 1 })

	s.StartRun(false)
	expect(t, c, reset, start, initGT)
}

func TestStartRunPausedPausesAndRemembersLoading(t *testing.T) {
	s, ts, _ := newServer(t)
	c := dial(t, ts, nil)
	expect(t, c, resume)
	waitFor(t, "client", func() bool { return s.clientCount() == 1 })

	s.StartRun(true)
	expect(t, c, reset, start, initGT, pause)

	// the server now counts as loading: a late client is told so
	expect(t, dial(t, ts, nil), pause)
	// and resuming is not swallowed as "no change"
	s.SetLoading(false)
	expect(t, c, resume)
}

func TestStartRunUnpausedClearsLoading(t *testing.T) {
	s, ts, _ := newServer(t)
	s.SetLoading(true)
	s.StartRun(false)
	expect(t, dial(t, ts, nil), resume)
}

func TestAnyOriginMayConnect(t *testing.T) {
	_, ts, _ := newServer(t)
	c := dial(t, ts, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://one.livesplit.org"}}})
	expect(t, c, resume)
}

func TestPlainHTTPRequestIsRefusedAndLogged(t *testing.T) {
	_, ts, logs := newServer(t)
	resp, err := http.Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode < 400 {
		t.Errorf("status = %d, want an error status", resp.StatusCode)
	}
	if !strings.Contains(logs.String(), "handshake failed") {
		t.Errorf("log lacks the handshake failure:\n%s", logs.String())
	}
}

// The prototype closed a client's channel twice and panicked sending on it.
func TestDroppedClientIsForgottenAndNeverWrittenTo(t *testing.T) {
	s, ts, logs := newServer(t)
	gone, stays := dial(t, ts, nil), dial(t, ts, nil)
	expect(t, gone, resume)
	expect(t, stays, resume)
	waitFor(t, "two clients", func() bool { return s.clientCount() == 2 })

	gone.Close(websocket.StatusNormalClosure, "")
	waitFor(t, "the dropped client to be forgotten", func() bool { return s.clientCount() == 1 })
	waitFor(t, "disconnect log", func() bool { return strings.Contains(logs.String(), "disconnected") })

	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 50 {
				s.SetLoading((i+j)%2 == 0)
				s.StartRun(j%2 == 0)
			}
		}()
	}
	wg.Wait()
	if got := s.clientCount(); got != 1 {
		t.Errorf("clients = %d, want 1", got)
	}
	read(t, stays) // the remaining client still gets commands
}

func TestClientClosingWhileCommandsFlowDoesNotPanic(t *testing.T) {
	s, ts, _ := newServer(t)
	cs := make([]*websocket.Conn, 5)
	for i := range cs {
		cs[i] = dial(t, ts, nil)
	}
	waitFor(t, "clients", func() bool { return s.clientCount() == len(cs) })
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 500 {
			s.SetLoading(i%2 == 0)
		}
	}()
	for _, c := range cs {
		c.CloseNow()
	}
	<-done
	waitFor(t, "all clients forgotten", func() bool { return s.clientCount() == 0 })
	s.SetLoading(true)
	s.StartRun(true)
}

// A client that cannot take commands is dropped instead of blocking
// detection; later sends to it are ignored (no write on the closed queue).
func TestSlowClientIsDroppedAndLaterSendsIgnored(t *testing.T) {
	logs := &syncBuffer{}
	s := NewLiveSplitOne(slog.New(slog.NewTextHandler(logs, nil)))
	slow := &lsoClient{send: make(chan string, 1)}
	s.mu.Lock()
	s.clients = map[*lsoClient]struct{}{slow: {}}
	s.mu.Unlock()

	s.SetLoading(true)  // fills the queue
	s.SetLoading(false) // overflows: dropped
	if got := s.clientCount(); got != 0 {
		t.Fatalf("clients = %d, want the slow client dropped", got)
	}
	if !strings.Contains(logs.String(), "not keeping up") {
		t.Errorf("log lacks the drop warning:\n%s", logs.String())
	}
	if _, ok := <-slow.send; !ok {
		t.Fatal("queue closed before its pending command was read")
	}
	if _, ok := <-slow.send; ok {
		t.Error("queue still open after the drop")
	}
	s.SetLoading(true) // must not panic
	s.StartRun(true)
}

func TestServeAcceptsClientsAndStopsWithTheContext(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := NewLiveSplitOne(slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, ln) }()

	dctx, dcancel := context.WithTimeout(ctx, 5*time.Second)
	defer dcancel()
	c, _, err := websocket.Dial(dctx, "ws://"+ln.Addr().String(), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.CloseNow()
	expect(t, c, resume)

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Serve after cancel = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after the context was cancelled")
	}
	if _, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second); err == nil {
		t.Error("listener still accepts connections after Serve returned")
	}
}

func TestServeReturnsTheListenerError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	s := NewLiveSplitOne(slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.Serve(context.Background(), ln); err == nil {
		t.Error("Serve on a closed listener = nil, want an error")
	}
}

func TestDropAfterSlowDropIsANoOp(t *testing.T) {
	s := NewLiveSplitOne(slog.New(slog.NewTextHandler(io.Discard, nil)))
	slow := &lsoClient{send: make(chan string, 1)}
	s.mu.Lock()
	s.clients = map[*lsoClient]struct{}{slow: {}}
	s.mu.Unlock()

	s.SetLoading(true)
	s.SetLoading(false) // overflows: enqueue drops the client
	s.drop(slow)        // the handler's deferred drop: must not close twice
	if got := s.clientCount(); got != 0 {
		t.Errorf("clients = %d, want 0", got)
	}
}
