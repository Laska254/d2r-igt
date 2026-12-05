package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Laska254/d2r-igt/internal/capture"
	"github.com/Laska254/d2r-igt/internal/detect"
	"github.com/Laska254/d2r-igt/internal/tracker"
)

// opener opens the Game Window with the given title; capture.Open is one.
type opener func(title string) (capture.Window, error)

// watch is the one loop: until ctx ends it opens the Game Window, retrying
// every cfg.openRetry, then makes a Check every cfg.interval and feeds it to
// track.
//
// A Check costs at most two round trips (ADR-0001), so the window's size is
// refreshed only before the first Check on a window, before each Check that
// follows a failed one, and otherwise once cfg.refreshEvery has passed since
// the last refresh. When a refresh fails the Game Window is lost: it is
// closed, track is told (WindowLost) and the loop goes back to opening it. A
// gone window thus first shows up as a failed Check. A Check whose frame
// reports an error is not fed to track and is no loss, so the Tracker keeps
// its last state; the error is logged once per streak of failed Checks, and
// the end of the streak is logged too. With cfg.stats above 0 the average
// Check cost is logged that often. The open window is closed when watch
// returns.
//
// With a dump, each Check reads the whole frame instead and is recorded in it
// (see checkLoop.look); closing the dump is left to the caller.
//
// watch returns nil when ctx ends, and the error wrapping
// capture.ErrUnsupported when open reports it (no retry can help then).
func watch(ctx context.Context, log *slog.Logger, cfg config, open opener, track *tracker.Tracker, dump *frameDump) error {
	loop := &checkLoop{log: log, cfg: cfg, track: track, dump: dump, stats: checkStats{every: cfg.stats, from: time.Now()}}
	for {
		window, err := openWindow(ctx, log, cfg, open)
		if err != nil || window == nil {
			return err
		}
		lost := loop.checkUntilLost(ctx, window)
		// The connection is dropped either way, and there is nothing to do
		// about a failed close; the X11 Close always returns nil.
		_ = window.Close()
		if !lost {
			return nil
		}
	}
}

// openWindow tries to open the Game Window every cfg.openRetry until it
// succeeds, and returns nil once ctx ends. It returns the error at once when
// it wraps capture.ErrUnsupported. Each wait starts when the last
// attempt has returned, so a slow Open is never followed at once by the next.
// It says once that it is waiting, and logs an error other than
// capture.ErrNotFound once per streak: a miss ends the streak, and an error
// whose text differs from the last one logged starts a new one. With -v each
// miss and each repeat of the same error is logged too.
func openWindow(ctx context.Context, log *slog.Logger, cfg config, open opener) (capture.Window, error) {
	waiting := false
	// failure is the text of the error that started the current streak, or
	// empty outside one.
	failure := ""
	for next := time.Now(); ; next = time.Now().Add(cfg.openRetry) {
		if !sleepUntil(ctx, next) {
			return nil, nil
		}
		window, err := open(cfg.title)
		if err == nil {
			width, height := window.Size()
			log.Info("found the Game Window", "size", fmt.Sprintf("%dx%d", width, height))
			return window, nil
		}
		if errors.Is(err, capture.ErrUnsupported) {
			return nil, err
		}
		if !waiting {
			log.Info("waiting for the Game Window", "title", cfg.title)
			waiting = true
		}
		switch {
		case errors.Is(err, capture.ErrNotFound):
			log.Debug("no Game Window yet", "title", cfg.title)
			failure = ""
		case err.Error() != failure:
			log.Warn("cannot open the Game Window; retrying", "err", err)
			failure = err.Error()
		default:
			log.Debug("still cannot open the Game Window")
		}
	}
}

// checkLoop holds what outlives one Game Window (how many Checks in a row
// have failed, the Check cost and the frame dump) and when the open window's
// size needs a refresh.
type checkLoop struct {
	log    *slog.Logger
	cfg    config
	track  *tracker.Tracker
	failed int
	stats  checkStats
	// dump records every Check for -save-frames; nil without it.
	dump *frameDump
	// checks counts the Checks made, and unsaved those in a row that dump
	// could not record.
	checks, unsaved int
	// stale is whether the next Check refreshes the size whatever the time:
	// on the first Check on a window and after a failed Check.
	stale bool
	// refreshed is when the size was last refreshed.
	refreshed time.Time
}

// checkUntilLost makes a Check every cfg.interval on window, each one
// cfg.interval after the last one started. It returns true when the Game
// Window is lost, and false when ctx ends.
func (loop *checkLoop) checkUntilLost(ctx context.Context, window capture.Window) bool {
	next := time.Now()
	loop.stale = true
	for {
		if !sleepUntil(ctx, next) {
			return false
		}
		next = time.Now().Add(loop.cfg.interval)
		if !loop.check(window) {
			return true
		}
	}
}

// check makes one Check, refreshing the size first when it is due, and feeds
// it to the Tracker unless it failed. It returns false when the Game Window
// is lost.
func (loop *checkLoop) check(window capture.Window) bool {
	start := time.Now()
	if loop.stale || start.Sub(loop.refreshed) >= loop.cfg.refreshEvery {
		if err := window.Refresh(); err != nil {
			loop.log.Info("lost the Game Window", "err", err)
			loop.track.WindowLost(time.Now())
			return false
		}
		loop.stale, loop.refreshed = false, start
	}
	loop.checks++
	frame, seen, err := loop.look(window)
	screen := screenOf(seen)
	if screen == tracker.Menu && !loop.cfg.menuPause {
		// The Menu pause is opt-in: off, the character screen is play, but
		// the Tracker still learns it was seen (the rejoin after a loss).
		screen = tracker.IgnoredMenu
	}
	if err != nil {
		loop.stale = true
		loop.failed++
		if loop.failed == 1 {
			loop.log.Warn("Check failed; Game Time keeps its state", "err", err)
		} else {
			loop.log.Debug("Checks still failing", "failed", loop.failed)
		}
	} else {
		if loop.failed > 0 {
			loop.log.Info("Checks work again", "failed", loop.failed)
			loop.failed = 0
		}
		loop.track.Observe(start, screen)
		if loop.dump != nil {
			loop.record(start, frame, seen)
		}
	}
	loop.stats.add(loop.log, start)
	return true
}

// look reads window and classifies what it shows. With a frame dump it reads
// the whole frame in one batch and returns it, so the frame recorded is the
// frame judged; without one it reads only the lines detect asks for and
// returns no frame.
func (loop *checkLoop) look(window capture.Window) (*logicalFrame, detect.Screen, error) {
	if loop.dump == nil {
		sampled := detect.NewSampledFrame(window, loop.cfg.step)
		screen := detect.Classify(sampled)
		return nil, screen, sampled.Err()
	}
	frame, err := readWholeFrame(window, loop.cfg.step)
	if err != nil {
		return nil, detect.Playing, err
	}
	return frame, detect.Classify(frame), nil
}

// record adds the Check that started at start to the frame dump. A failure
// does not stop Load Removal; it is logged once per streak, and so is the end
// of the streak.
func (loop *checkLoop) record(start time.Time, frame *logicalFrame, screen detect.Screen) {
	if err := loop.dump.add(loop.checks, start, frame, screen); err != nil {
		loop.unsaved++
		if loop.unsaved == 1 {
			loop.log.Warn("cannot save the frame; Load Removal goes on", "err", err)
		} else {
			loop.log.Debug("frames still not saved", "unsaved", loop.unsaved)
		}
		return
	}
	if loop.unsaved > 0 {
		loop.log.Info("frames are saved again", "unsaved", loop.unsaved)
		loop.unsaved = 0
	}
}

// checkStats logs the average Check cost once per every; an every of 0
// turns it off.
type checkStats struct {
	every  time.Duration
	from   time.Time
	checks int
	spent  time.Duration
}

// add records a Check that started at start and ends now.
func (stats *checkStats) add(log *slog.Logger, start time.Time) {
	if stats.every <= 0 {
		return
	}
	now := time.Now()
	stats.checks++
	stats.spent += now.Sub(start)
	if now.Sub(stats.from) < stats.every {
		return
	}
	log.Info("Check cost", "checks", stats.checks, "average", stats.spent/time.Duration(stats.checks))
	stats.checks, stats.spent, stats.from = 0, 0, now
}

// sleepUntil waits until deadline and reports whether ctx is still live.
func sleepUntil(ctx context.Context, deadline time.Time) bool {
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

// screenOf maps what detect saw to what the Tracker takes.
func screenOf(screen detect.Screen) tracker.Screen {
	switch screen {
	case detect.LoadingScreen:
		return tracker.LoadingScreen
	case detect.Menu:
		return tracker.Menu
	}
	return tracker.Playing
}
