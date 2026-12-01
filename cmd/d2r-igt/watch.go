package main

import (
	"context"
	"log/slog"

	"github.com/Laska254/d2r-igt/internal/capture"
	"github.com/Laska254/d2r-igt/internal/tracker"
)

// opener opens the Game Window with the given title; capture.Open is one.
type opener func(title string) (capture.Window, error)

// watch is the one loop: until ctx ends it opens the Game Window, retrying
// every cfg.openRetry, then makes a Check every cfg.interval and feeds it to
// track.
//
// Each Check refreshes the window's size first; when that fails the Game
// Window is lost: it is closed and the loop goes back to opening it. A Check
// whose frame reports an error is not fed to track, so the Tracker keeps its
// last state; the error is logged once per streak of failed Checks, and the
// end of the streak is logged too. With cfg.stats above 0 the average Check
// cost is logged that often. The open window is closed when watch returns.
func watch(ctx context.Context, log *slog.Logger, cfg config, open opener, track *tracker.Tracker) {
}
