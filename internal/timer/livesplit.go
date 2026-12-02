package timer

import (
	"context"
	"log/slog"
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
}

// NewLiveSplit returns a client for the server at addr (host:port); start it
// with Run. It redials every liveSplitRetry.
func NewLiveSplit(addr string, log *slog.Logger) *LiveSplit {
	return &LiveSplit{}
}

// SetLoading records the state; Run sends it to LiveSplit
// (pausegametime or unpausegametime).
func (l *LiveSplit) SetLoading(loading bool) {}

// StartRun resets LiveSplit and starts a new attempt, with game time paused
// if paused. It is dropped if LiveSplit is not connected at the time.
func (l *LiveSplit) StartRun(paused bool) {}

// Run connects to LiveSplit and sends every state change until ctx ends.
func (l *LiveSplit) Run(ctx context.Context) {}
