package timer

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"sync"

	"github.com/coder/websocket"
)

// LiveSplitOne is a WebSocket server that LiveSplit One connects to through
// "Connect to Server". It speaks livesplit-core's JSON server protocol:
// https://github.com/LiveSplit/livesplit-core/blob/master/src/networking/server_protocol.rs
type LiveSplitOne struct {
	log *slog.Logger

	mu      sync.Mutex
	loading bool
	clients map[*lsoClient]struct{}

	// handlers counts running connection handlers; stopping, guarded by mu,
	// refuses new ones once Serve is waiting for them.
	handlers sync.WaitGroup
	stopping bool
}

type lsoClient struct {
	send chan string
	// cancel ends the connection's context, which closes the connection.
	cancel context.CancelFunc
}

// stop ends the connection's context; a client with no connection has none.
func (c *lsoClient) stop() {
	if c.cancel != nil {
		c.cancel()
	}
}

// NewLiveSplitOne returns a server with no clients; serve it with Handler or
// Serve.
func NewLiveSplitOne(log *slog.Logger) *LiveSplitOne {
	return &LiveSplitOne{log: log, clients: make(map[*lsoClient]struct{})}
}

const (
	lsoPause    = `{"command":"pauseGameTime"}`
	lsoResume   = `{"command":"resumeGameTime"}`
	lsoInitTime = `{"command":"initializeGameTime"}`
	// saveAttempt keeps the reset attempt in the history without asking, as
	// LiveSplit's auto splitters do.
	lsoReset = `{"command":"reset","saveAttempt":true}`
	lsoStart = `{"command":"start"}`
)

// SetLoading pauses or resumes game time in every connected LiveSplit One.
func (s *LiveSplitOne) SetLoading(loading bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if loading == s.loading {
		return
	}
	s.loading = loading
	for c := range s.clients {
		s.enqueue(c, stateCommand(loading))
	}
}

// StartRun resets every connected LiveSplit One and starts a new attempt,
// with game time paused if paused.
func (s *LiveSplitOne) StartRun(paused bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loading = paused
	msgs := []string{lsoReset, lsoStart, lsoInitTime}
	if paused {
		msgs = append(msgs, lsoPause)
	}
	for c := range s.clients {
		for _, msg := range msgs {
			s.enqueue(c, msg)
		}
	}
}

func stateCommand(loading bool) string {
	if loading {
		return lsoPause
	}
	return lsoResume
}

// enqueue must be called with s.mu held and a c that is in s.clients, so its
// queue is open. A client too slow to take commands is dropped rather than let
// it block detection; it leaves s.clients, so nothing is sent to it again.
func (s *LiveSplitOne) enqueue(c *lsoClient, msg string) {
	select {
	case c.send <- msg:
	default:
		s.log.Warn("LiveSplit One is not keeping up; dropping connection")
		delete(s.clients, c)
		close(c.send)
		c.stop()
	}
}

// Serve serves LiveSplit One connections on ln until ctx is done, then closes
// the listener and every connection, and waits for their handlers to end. It
// returns nil after a shutdown caused by
// ctx and the error otherwise.
func (s *LiveSplitOne) Serve(ctx context.Context, ln net.Listener) error {
	srv := &http.Server{
		Handler: s.Handler(),
		// Hijacked connections are not closed by the server; their handlers
		// end when the request context, derived from ctx, is done.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		srv.Close()
		<-done
		s.mu.Lock()
		s.stopping = true
		s.mu.Unlock()
		s.handlers.Wait()
		return nil
	}
}

// Handler accepts LiveSplit One connections on any path, from any origin.
func (s *LiveSplitOne) Handler() http.Handler {
	return http.HandlerFunc(s.serve)
}

func (s *LiveSplitOne) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.stopping {
		s.mu.Unlock()
		http.Error(w, "shutting down", http.StatusServiceUnavailable)
		return
	}
	s.handlers.Add(1)
	s.mu.Unlock()
	defer s.handlers.Done()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// LiveSplit One runs on https://one.livesplit.org or in its desktop
		// app, so the origin never matches this host. The server only sends
		// pause/resume commands and accepts nothing but timer events, so any
		// origin may connect.
		InsecureSkipVerify: true,
	})
	if err != nil {
		s.log.Warn("LiveSplit One handshake failed", "err", err)
		return
	}
	defer conn.CloseNow()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	c := &lsoClient{send: make(chan string, lsoQueueSize), cancel: cancel}
	s.mu.Lock()
	s.clients[c] = struct{}{}
	// Bring a reconnecting timer up to date.
	s.enqueue(c, stateCommand(s.loading))
	s.mu.Unlock()
	s.log.Info("LiveSplit One connected", "remote", r.RemoteAddr)

	go s.readEvents(ctx, cancel, conn, c)

	// Whatever ends the connection (the browser leaving, a failed read, the
	// server stopping) ends ctx and so the loop below. The client is removed
	// before the handler returns, so Serve's wait covers it. A client dropped
	// for being slow is already removed and its queue closed.
	defer s.drop(c)
	for {
		select {
		case <-ctx.Done():
		case msg, ok := <-c.send:
			if ok {
				// A failed write has closed the connection, which ends
				// readEvents and with it ctx, so the error needs no handling.
				_ = conn.Write(ctx, websocket.MessageText, []byte(msg))
				continue
			}
		}
		break
	}
	s.log.Info("LiveSplit One disconnected", "remote", r.RemoteAddr)
}

func (s *LiveSplitOne) drop(c *lsoClient) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.clients[c]; ok {
		delete(s.clients, c)
		close(c.send)
	}
}

// lsoMessage is anything LiveSplit One sends: a command response or an event.
type lsoMessage struct {
	Event string `json:"event"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (s *LiveSplitOne) readEvents(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, c *lsoClient) {
	defer cancel()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var m lsoMessage
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch {
		case m.Event == "Started":
			// Game time is reset for every attempt: turn it on and apply the
			// current state, in case the run starts on a loading screen.
			s.mu.Lock()
			if _, ok := s.clients[c]; ok {
				s.enqueue(c, lsoInitTime)
				if s.loading {
					s.enqueue(c, lsoPause)
				}
			}
			s.mu.Unlock()
		case m.Error != nil:
			// Expected when no run is in progress or the state already matches.
			s.log.Debug("LiveSplit One rejected command", "code", m.Error.Code, "message", m.Error.Message)
		}
	}
}

// lsoQueueSize is how many commands may wait for one client. Commands are rare
// (a few per Loading Screen), so only a stalled connection ever fills it.
const lsoQueueSize = 1024
