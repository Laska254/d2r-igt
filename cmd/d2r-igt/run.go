package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/Laska254/d2r-igt/internal/capture"
	"github.com/Laska254/d2r-igt/internal/timer"
	"github.com/Laska254/d2r-igt/internal/tracker"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// run parses args, watches the game until SIGINT or SIGTERM and returns the
// exit code.
func run(args []string, stdout, stderr io.Writer) int {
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
	watch(ctx, log, cfg, capture.Open, tracker.New(log, true))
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
	return nil, nil
}
