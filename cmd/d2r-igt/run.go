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
	"sync"
	"syscall"
	"time"

	"github.com/Laska254/d2r-igt/internal/capture"
	"github.com/Laska254/d2r-igt/internal/saves"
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
	track := tracker.New(log, true, sinks...)
	waitAutoStart := startAutoStart(ctx, log, cfg, homeDir(log), track)
	// Stop the Watchers and wait for them before the log closes.
	defer waitAutoStart()
	defer stop()
	if err := watch(ctx, log, cfg, open, track); err != nil {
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
// it says so in the log. The function it returns waits until every Watcher has
// returned, which they do once ctx is done.
func startAutoStart(ctx context.Context, log *slog.Logger, cfg config, home string, track *tracker.Tracker) (wait func()) {
	var wg sync.WaitGroup
	wait = wg.Wait
	if !cfg.autostart {
		return wait
	}
	dirs := cfg.saveDirs(home)
	if len(dirs) == 0 {
		log.Warn("no Save Folder found: Auto Start is off; set one with -saves")
		return wait
	}
	for _, dir := range dirs {
		w := &saves.Watcher{Dir: dir, Interval: cfg.saveEvery, Log: log}
		log.Info("watching the Save Folder for new Offline Characters", "dir", dir)
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.Run(ctx, func(name string) { track.StartRun(time.Now(), name) })
		}()
	}
	return wait
}

// homeDir returns the user's home folder, or "" (with a warning) when it is
// unknown, so Save Folders are then only found through -saves.
func homeDir(log *slog.Logger) string {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Warn("cannot find the home folder", "err", err)
	}
	return home
}
