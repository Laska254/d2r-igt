package main

import (
	"context"
	"io"
	"log/slog"
	"time"
)

// parentPollEvery is how often d2r-igt launch looks whether the program that
// started it (OBS) is still there.
const parentPollEvery = time.Second

// defaultLogPath is $XDG_RUNTIME_DIR/d2r-igt/d2r-igt.log (the temporary
// directory when XDG_RUNTIME_DIR is unset): the log of d2r-igt launch, whose
// standard error nobody sees.
func defaultLogPath() string { return "" }

// runCommand is runWith with two more seams: ppid returns the process ID of
// the program that started d2r-igt (os.Getppid), polled every pollEvery by
// the launch form. runWith calls it with os.Getppid and parentPollEvery.
//
// With "launch" as the first argument it takes the flags, then the game
// command (see parseLaunchFlags); it replaces a running d2r-igt (Takeover on
// the pid file next to the state file, released on return), starts the game
// command with startGame, and stops, with exit code 0, once ppid changes.
func runCommand(args []string, stdout, stderr io.Writer, open opener, ppid func() int, pollEvery time.Duration) int {
	return -1
}

// parseLaunchFlags is parseFlags for the launch form: the flags, then every
// remaining argument is the game command (empty is allowed). Flags after the
// first non-flag argument belong to the game command; "--" ends the flags.
// -log defaults to defaultLogPath() (an explicit empty -log means standard
// error). Values are checked as in parseFlags.
func parseLaunchFlags(args []string, stderr io.Writer) (cfg config, game []string, err error) {
	return config{}, nil, nil
}

// startGame runs command, detached (see detach) with its standard output and
// error going to logOut, unless the Game Window titled title can be opened
// with open: then the game is running, the window is closed again and
// nothing starts. It reports whether it started the command, and logs why not
// when it did not (a command that cannot start is an error line naming it).
func startGame(log *slog.Logger, logOut io.Writer, title string, open opener, command []string) bool {
	return false
}

// exitWithParent calls cancel, and returns, once ppid returns another value
// than its first one, which it reads at once and then every every. It also
// returns when ctx is done.
func exitWithParent(ctx context.Context, cancel context.CancelFunc, log *slog.Logger, ppid func() int, every time.Duration) {
}
