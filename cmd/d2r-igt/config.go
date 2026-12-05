package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/Laska254/d2r-igt/internal/saves"
	"github.com/Laska254/d2r-igt/internal/timer"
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

// defaultSaveEvery is how often a Save Folder is listed for new characters.
const defaultSaveEvery = time.Second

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
	// lso is -lso: the address LiveSplit One connects to; empty disables it.
	lso string
	// livesplit is -livesplit: the address of LiveSplit's TCP server; empty
	// disables it.
	livesplit string
	// state is -state: the state file for the OBS plugin's Auto Splitter;
	// empty disables it.
	state string
	// verbose is -v: log at debug level.
	verbose bool
	// saves is -saves: Save Folders separated like PATH (":" on Linux); empty
	// means look for them. It stays a string so config remains comparable.
	saves string
	// autostart is -autostart: a new Offline Character starts a Run.
	autostart bool
	// menuPause is -menu-pause: Game Time pauses on the character screen
	// after save & exit. Off, a Menu is treated as play.
	menuPause bool
	// saveFrames is -save-frames: the folder each Check is also recorded
	// into (see frameDump); empty is off.
	saveFrames string
	// replayFrames is -replay-frames: replay the frame dump in this folder
	// and exit instead of watching the game; empty is off.
	replayFrames string
	// saveEvery is the time between two listings of a Save Folder. It is
	// not a flag: parseFlags sets it to defaultSaveEvery.
	saveEvery time.Duration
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
	cfg, fs := newFlagSet(stderr, "", "log file (default: standard error)")
	// Not in newFlagSet: launch starts the game, so it has nothing to replay.
	fs.StringVar(&cfg.replayFrames, "replay-frames", "", "replay the Checks recorded in this folder with this d2r-igt's detection, print each change of answer, then exit (the game is not needed)")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	if fs.NArg() > 0 {
		return config{}, reject(fs, stderr, fmt.Errorf("unexpected argument %q", fs.Arg(0)))
	}
	if err := cfg.validate(); err != nil {
		return config{}, reject(fs, stderr, err)
	}
	return *cfg, nil
}

// newFlagSet returns the defaults and the flag set that fills them, for
// parseFlags and parseLaunchFlags. logPath is the -log default and logUsage
// its help text.
func newFlagSet(stderr io.Writer, logPath, logUsage string) (*config, *flag.FlagSet) {
	cfg := &config{openRetry: defaultOpenRetry, refreshEvery: defaultRefreshEvery, saveEvery: defaultSaveEvery}
	fs := flag.NewFlagSet("d2r-igt", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&cfg.version, "version", false, "print the version and exit")
	fs.DurationVar(&cfg.interval, "interval", 50*time.Millisecond, "time between Checks for a Loading Screen")
	fs.IntVar(&cfg.step, "step", 2, "read every n-th pixel line of the Game Window (1 = all; higher is lighter but less tested)")
	fs.StringVar(&cfg.title, "title", defaultTitle, "title of the Game Window")
	fs.StringVar(&cfg.logPath, "log", logPath, logUsage)
	fs.DurationVar(&cfg.stats, "stats", 0, "log the average Check cost this often (0 = off)")
	fs.StringVar(&cfg.saves, "saves", "", "Save Folders separated like PATH (default: look for them)")
	fs.StringVar(&cfg.lso, "lso", "127.0.0.1:16840", "address LiveSplit One connects to with \"Connect to Server\" (empty = off)")
	fs.StringVar(&cfg.state, "state", timer.DefaultStatePath(), "state file for the Auto Splitter of the OBS plugin (empty = off)")
	fs.StringVar(&cfg.livesplit, "livesplit", "localhost:16834", "address of LiveSplit's TCP server (Control > Start TCP Server; empty = off)")
	fs.BoolVar(&cfg.autostart, "autostart", true, "start a Run when an Offline Character is created")
	fs.BoolVar(&cfg.menuPause, "menu-pause", false, "pause Game Time on the character screen after save & exit")
	fs.BoolVar(&cfg.verbose, "v", false, "log debug lines too")
	fs.StringVar(&cfg.saveFrames, "save-frames", "", "record each Check's frame and answer into this folder (reads whole frames: Checks become costly)")
	return cfg, fs
}

// validate returns an error for a value out of range (-interval or -step
// below 1, -stats below 0) and for -save-frames with -replay-frames.
func (c *config) validate() error {
	switch {
	case c.interval <= 0:
		return fmt.Errorf("-interval must be above 0, got %v", c.interval)
	case c.step < 1:
		return fmt.Errorf("-step must be 1 or more, got %d", c.step)
	case c.stats < 0:
		return fmt.Errorf("-stats must be 0 or more, got %v", c.stats)
	case c.saveFrames != "" && c.replayFrames != "":
		return errors.New("-save-frames and -replay-frames cannot be used together")
	}
	return nil
}

// reject writes err and the usage to stderr and returns err.
func reject(fs *flag.FlagSet, stderr io.Writer, err error) error {
	fmt.Fprintln(stderr, err)
	fs.Usage()
	return err
}

// newLogger returns the logger the flags ask for: to the file at path (its
// folder is created when missing), or to stderr when path is empty; at debug
// level when verbose. file is the log file for a game command's output, nil
// when the log goes to stderr. closeLog closes the file and is never nil.
func newLogger(path string, verbose bool, stderr io.Writer) (log *slog.Logger, file io.Writer, closeLog func() error, err error) {
	level := slog.LevelInfo
	if verbose {
		level = slog.LevelDebug
	}
	var out io.Writer = stderr
	closeLog = func() error { return nil }
	if path != "" {
		f, err := openLogFile(path)
		if err != nil {
			return nil, nil, nil, err
		}
		out, file, closeLog = f, f, f.Close
	}
	return slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: level})), file, closeLog, nil
}

// openLogFile opens the log file at path for appending, creating it and its
// folder when missing.
func openLogFile(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("log file: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("log file: %w", err)
	}
	return file, nil
}

// saveDirs returns the Save Folders to watch: the -saves list, split like PATH
// with empty entries dropped, or, when -saves is not set, saves.FindDirs(home).
func (c config) saveDirs(home string) []string {
	if c.saves == "" {
		return saves.FindDirs(home)
	}
	var dirs []string
	for _, d := range filepath.SplitList(c.saves) {
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	return dirs
}
