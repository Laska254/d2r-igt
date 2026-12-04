package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Laska254/d2r-igt/internal/capture"
	"github.com/Laska254/d2r-igt/internal/instance"
	"github.com/Laska254/d2r-igt/internal/timer"
)

// parentPollEvery is how often d2r-igt launch looks whether the program that
// started it (OBS) is still there.
const parentPollEvery = time.Second

// defaultLogPath is $XDG_RUNTIME_DIR/d2r-igt/d2r-igt.log (the temporary
// directory when XDG_RUNTIME_DIR is unset): the log of d2r-igt launch, whose
// standard error nobody sees.
func defaultLogPath() string {
	return filepath.Join(filepath.Dir(timer.DefaultStatePath()), "d2r-igt.log")
}

// takeOver replaces a running d2r-igt (Takeover on the pid file next to the
// state file) and records this one. release removes the record; call it when
// the run is over. Every run does this, so Start Game always replaces the
// d2r-igt before it, whoever started that.
func takeOver(log *slog.Logger) (release func(), err error) {
	dir := filepath.Dir(timer.DefaultStatePath())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return instance.Takeover(filepath.Join(dir, "pid"), log)
}

// beginLaunch is what the launch form adds to a run: it starts the game
// command with startGame and watches the parent, whose process ID parent is
// the one read before takeOver (which can take seconds, long enough for the
// parent to exit). The returned context is cancelled once the parent
// changes. end waits for the parent watcher; call it when the run is over.
func beginLaunch(ctx context.Context, log *slog.Logger, logOut io.Writer, title string, game []string, open opener, parent int, ppid func() int, every time.Duration) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	first := true
	// The watcher takes its first value as the parent: that is parent.
	fromParent := func() int {
		if first {
			first = false
			return parent
		}
		return ppid()
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		exitWithParent(ctx, cancel, log, fromParent, every)
	}()
	if len(game) > 0 {
		startGame(log, logOut, title, open, game)
	}
	return ctx, func() {
		cancel()
		wg.Wait()
	}
}

// parseLaunchFlags is parseFlags for the launch form: the flags, then every
// remaining argument is the game command (empty is allowed). Flags after the
// first non-flag argument belong to the game command; "--" ends the flags.
// -log defaults to defaultLogPath() (an explicit empty -log means standard
// error). Values are checked as in parseFlags.
func parseLaunchFlags(args []string, stderr io.Writer) (cfg config, game []string, err error) {
	path := defaultLogPath()
	c, fs := newFlagSet(stderr, path, "log file (an empty value means standard error)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: d2r-igt launch [flags] <game command...>")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return config{}, nil, err
	}
	if err := c.validate(); err != nil {
		return config{}, nil, reject(fs, stderr, err)
	}
	return *c, fs.Args(), nil
}

// startGame runs command, detached (see detach) with its standard output and
// error going to logOut when that is a file (anything else: nowhere), unless
// the Game Window titled title can be opened with open: then the game is
// running, the window is closed again and nothing starts. It starts the
// command only when open says the Game Window is not there (capture.ErrNotFound);
// any other error is logged and nothing starts. It reports whether it started
// the command, and logs why not when it did not.
//
// The game outlives d2r-igt, so nothing may wait for it, and an unreaped
// child would stay a zombie as long as d2r-igt lives. So the command runs
// through a short-lived shell: the shell starts it in the background in its
// own session (setsid) and exits at once, which d2r-igt waits for here; the
// game is then a child of init (or of the user's subreaper), which reaps it.
func startGame(log *slog.Logger, logOut io.Writer, title string, open opener, command []string) bool {
	win, err := open(title)
	switch {
	case err == nil:
		if err := win.Close(); err != nil {
			log.Warn("closing the Game Window", "err", err)
		}
		log.Info("the game is already running; not starting it again")
		return false
	case !errors.Is(err, capture.ErrNotFound):
		log.Error("cannot look for the Game Window; not starting the game", "err", err)
		return false
	}
	name := strings.Join(command, " ")
	for _, program := range []string{"sh", "setsid", command[0]} {
		if _, err := exec.LookPath(program); err != nil {
			log.Error("cannot start the game", "command", name, "err", err)
			return false
		}
	}
	cmd := exec.Command("sh", append([]string{"-c", `setsid "$@" &`, "sh"}, command...)...)
	if f, ok := logOut.(*os.File); ok {
		cmd.Stdout, cmd.Stderr = f, f
	}
	detach(cmd)
	// Run, not Start: the shell is gone at once, and waiting for it is what
	// reaps it.
	if err := cmd.Run(); err != nil {
		log.Error("cannot start the game", "command", name, "err", err)
		return false
	}
	log.Info("started the game", "command", name)
	return true
}

// exitWithParent calls cancel, and returns, once ppid returns another value
// than its first one, which it reads at once and then every every. It also
// returns when ctx is done.
func exitWithParent(ctx context.Context, cancel context.CancelFunc, log *slog.Logger, ppid func() int, every time.Duration) {
	parent := ppid()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if ppid() != parent {
				log.Info("the program that started d2r-igt exited; stopping")
				cancel()
				return
			}
		}
	}
}

// fail reports err and returns exit code 1. A launch has no one reading
// standard error (OBS holds it), so it goes to the log file; any other run
// prints it.
func fail(log *slog.Logger, stderr io.Writer, launch bool, err error) int {
	if launch {
		log.Error("d2r-igt cannot start", "err", err)
	} else {
		fmt.Fprintln(stderr, "d2r-igt:", err)
	}
	return 1
}
