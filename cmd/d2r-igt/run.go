package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/Laska254/d2r-igt/internal/capture"
	"github.com/Laska254/d2r-igt/internal/timer"
	"github.com/Laska254/d2r-igt/internal/tracker"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// run parses args, watches the game until SIGINT or SIGTERM, or until it finds
// Game Window capture unsupported on this OS, and returns the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	return runWith(args, stdout, stderr, capture.Open)
}

// runWith is run with the opener of the Game Window given: it stops with exit
// code 1 as soon as open reports capture.ErrUnsupported.
func runWith(args []string, stdout, stderr io.Writer, open opener) int {
	cfg, err := parseFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if cfg.version {
		fmt.Fprintln(stdout, "d2r-igt", version)
		return 0
	}
	log, closeLog, err := newLogger(cfg.logPath, cfg.verbose, stderr)
	if err != nil {
		fmt.Fprintln(stderr, "d2r-igt:", err)
		return 1
	}
	defer reportClose(closeLog, stderr)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("d2r-igt started", "version", version)
	var sinks []tracker.Sink
	sf, waitState := startStateFile(ctx, log, cfg.state)
	// Cancelling first lets the state file writer finish and remove the file,
	// on every return below.
	defer func() {
		stop()
		waitState()
	}()
	if sf != nil {
		sinks = append(sinks, sf)
	}
	lso, err := startLiveSplitOne(ctx, log, cfg.lso)
	if err != nil {
		fmt.Fprintln(stderr, "d2r-igt:", err)
		return 1
	}
	if lso != nil {
		sinks = append(sinks, lso)
	}
	if ls := startLiveSplit(ctx, log, cfg.livesplit); ls != nil {
		sinks = append(sinks, ls)
	}
	if err := watch(ctx, log, cfg, open, tracker.New(log, true, sinks...)); err != nil {
		log.Error("cannot watch the Game Window", "err", err)
		return 1
	}
	log.Info("d2r-igt stopped")
	return 0
}

// reportClose closes the log and says on stderr when that fails, since the
// last log lines may then be lost.
func reportClose(closeLog func() error, stderr io.Writer) {
	if err := closeLog(); err != nil {
		fmt.Fprintln(stderr, "d2r-igt: closing the log:", err)
	}
}

// startLiveSplitOne listens on addr and serves LiveSplit One there until ctx
// is done. It returns nil, nil when addr is empty (the server is off) and an
// error when addr cannot be listened on. The listener is open when it
// returns.
func startLiveSplitOne(ctx context.Context, log *slog.Logger, addr string) (*timer.LiveSplitOne, error) {
	if addr == "" {
		return nil, nil
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("LiveSplit One server: %w", err)
	}
	lso := timer.NewLiveSplitOne(log)
	go serveLiveSplitOne(ctx, log, lso, ln)
	log.Info("LiveSplit One server listening", "addr", ln.Addr().String())
	return lso, nil
}

// serveLiveSplitOne serves lso on ln until ctx is done and logs why it
// stopped when that was not ctx.
func serveLiveSplitOne(ctx context.Context, log *slog.Logger, lso *timer.LiveSplitOne, ln net.Listener) {
	if err := lso.Serve(ctx, ln); err != nil {
		log.Error("LiveSplit One server stopped", "err", err)
	}
}

// startLiveSplit starts a client for LiveSplit's TCP server at addr, running
// until ctx is done. It returns nil when addr is empty (the client is off).
func startLiveSplit(ctx context.Context, log *slog.Logger, addr string) *timer.LiveSplit {
	if addr == "" {
		return nil
	}
	ls := timer.NewLiveSplit(addr, log)
	go ls.Run(ctx)
	return ls
}

// startStateFile starts writing the state file at path, running until ctx is
// done. It returns nil and a no-op wait when path is empty (the file is off).
// wait blocks until the file is removed, so callers cancel ctx first; it
// returns even when the writer failed to start, which is logged.
func startStateFile(ctx context.Context, log *slog.Logger, path string) (sf *timer.StateFile, wait func()) {
	if path == "" {
		return nil, func() {}
	}
	sf = timer.NewStateFile(path, log)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := sf.Run(ctx); err != nil {
			log.Error("cannot start the state file", "path", path, "err", err)
		}
	}()
	return sf, func() { <-done }
}
