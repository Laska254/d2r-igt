package timer

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"sync"
)

// LiveSplitOne is a WebSocket server that LiveSplit One connects to through
// "Connect to Server". It speaks livesplit-core's JSON server protocol. It
// implements tracker.Sink.
type LiveSplitOne struct {
	log *slog.Logger

	mu      sync.Mutex
	loading bool
	clients map[*lsoClient]struct{}
}

// lsoClient is one connected LiveSplit One; send is its outgoing queue.
type lsoClient struct {
	send chan string
}

// NewLiveSplitOne returns a server with no clients; serve it with Handler or
// Serve.
func NewLiveSplitOne(log *slog.Logger) *LiveSplitOne {
	return &LiveSplitOne{log: log}
}

// SetLoading pauses (true) or resumes (false) Game Time in every connected
// LiveSplit One.
func (s *LiveSplitOne) SetLoading(loading bool) {}

// StartRun resets every connected LiveSplit One and starts a new attempt,
// with Game Time paused if paused.
func (s *LiveSplitOne) StartRun(paused bool) {}

// Handler accepts LiveSplit One WebSocket connections on any path, from any
// origin.
func (s *LiveSplitOne) Handler() http.Handler { return http.NotFoundHandler() }

// Serve serves LiveSplit One connections on ln until ctx is done, then closes
// the listener and every connection. It returns nil after a shutdown caused by
// ctx and the error otherwise.
func (s *LiveSplitOne) Serve(ctx context.Context, ln net.Listener) error { return nil }
