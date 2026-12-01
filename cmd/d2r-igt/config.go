package main

import (
	"io"
	"log/slog"
	"time"
)

// defaultTitle is the Game Window's title, as D2R sets it: the -title default.
const defaultTitle = "Diablo II: Resurrected"

// defaultOpenRetry is how long the loop waits between attempts to open the
// Game Window.
const defaultOpenRetry = 3 * time.Second

// defaultRefreshEvery is how often, at most, a Check re-reads the Game
// Window's size when nothing went wrong (ADR-0001: a Check stays at two round
// trips, so the size read is not part of every Check).
const defaultRefreshEvery = time.Second

// config is what the flags set.
type config struct {
	// version is -version: print the version and exit.
	version bool
	// interval is -interval: the time between Checks.
	interval time.Duration
	// step is -step: read every step-th pixel line of the Game Window.
	step int
	// title is -title: the Game Window's title.
	title string
	// logPath is -log: the log file; empty logs to standard error.
	logPath string
	// stats is -stats: log the average Check cost this often; 0 is off.
	stats time.Duration
	// verbose is -v: log at debug level.
	verbose bool
	// openRetry is the time between attempts to open the Game Window. It is
	// not a flag: parseFlags sets it to defaultOpenRetry.
	openRetry time.Duration
	// refreshEvery is how often, at most, the loop re-reads the Game
	// Window's size outside the first Check on a window and the Check after
	// a failed one. It is not a flag: parseFlags sets it to
	// defaultRefreshEvery.
	refreshEvery time.Duration
}

// parseFlags reads the flags in args, writing usage and errors to stderr. It
// returns flag.ErrHelp for -h, and an error for an unknown flag, a value out
// of range (-interval or -step below 1, -stats below 0) or any argument that
// is not a flag.
func parseFlags(args []string, stderr io.Writer) (config, error) {
	return config{}, nil
}

// newLogger returns the logger the flags ask for: to the file at path (its
// folder is created when missing), or to stderr when path is empty; at debug
// level when verbose. closeLog closes the file and is never nil.
func newLogger(path string, verbose bool, stderr io.Writer) (log *slog.Logger, closeLog func() error, err error) {
	return nil, nil, nil
}
