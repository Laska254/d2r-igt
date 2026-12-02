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

// startAutoStart starts one saves.Watcher per Save Folder (cfg.saveDirs(home)),
// each polling every cfg.saveEvery until ctx is done. Every new Offline
// Character calls track.StartRun with the current time and its name. It does
// nothing when cfg.autostart is false or there is no Save Folder; with none,
// it says so in the log.
func startAutoStart(ctx context.Context, log *slog.Logger, cfg config, home string, track *tracker.Tracker) {
}
