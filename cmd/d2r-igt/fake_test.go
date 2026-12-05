package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/capture"
	"github.com/Laska254/d2r-igt/internal/detect"
	"github.com/Laska254/d2r-igt/internal/tracker"
)

// screenshotDir holds the Diablo.run reference screenshots; detect owns them.
const screenshotDir = "../../internal/detect/testdata"

// waitTimeout bounds every wait for the loop, so a broken loop fails a test
// instead of hanging it.
const waitTimeout = 3 * time.Second

// screenshot is a Game Window picture reduced to its red channel.
type screenshot struct {
	width, height int
	red           []uint8
}

// loadScreenshot reads a reference screenshot and checks that detect gives
// the answer the tests rely on.
func loadScreenshot(file string, loading bool) (screenshot, error) {
	input, err := os.Open(filepath.Join(screenshotDir, file))
	if err != nil {
		return screenshot{}, err
	}
	defer input.Close()
	img, err := png.Decode(input)
	if err != nil {
		return screenshot{}, fmt.Errorf("decode %s: %w", file, err)
	}
	bounds := img.Bounds()
	shot := screenshot{width: bounds.Dx(), height: bounds.Dy(), red: make([]uint8, bounds.Dx()*bounds.Dy())}
	switch decoded := img.(type) {
	case *image.NRGBA:
		copyRed(shot, decoded.Pix, decoded.Stride, decoded.PixOffset(bounds.Min.X, bounds.Min.Y))
	case *image.RGBA:
		// Premultiplied; equal to the straight values while alpha is 255,
		// which holds for the reference screenshots.
		copyRed(shot, decoded.Pix, decoded.Stride, decoded.PixOffset(bounds.Min.X, bounds.Min.Y))
	default:
		for row := range shot.height {
			for column := range shot.width {
				red, _, _, _ := img.At(bounds.Min.X+column, bounds.Min.Y+row).RGBA()
				shot.red[row*shot.width+column] = uint8(red >> 8)
			}
		}
	}
	window := newFakeWindow(step{shot: shot})
	if got := detect.Classify(detect.NewSampledFrame(window, 2)) == detect.LoadingScreen; got != loading {
		return screenshot{}, fmt.Errorf("test data: detect.Classify(%s) == detect.LoadingScreen = %v, want %v", file, got, loading)
	}
	return shot, nil
}

// copyRed copies the red byte of each 4-byte pixel, row by row.
func copyRed(shot screenshot, pix []uint8, stride, offset int) {
	for row := range shot.height {
		line := pix[offset+row*stride:]
		for column := range shot.width {
			shot.red[row*shot.width+column] = line[column*4]
		}
	}
}

// frames are the two pictures a scripted Game Window shows.
type frames struct {
	loading, playing screenshot
}

// screenshots decodes the two pictures once per test binary; tests only
// read them.
var screenshots = sync.OnceValues(func() (frames, error) {
	loading, err := loadScreenshot("1280x720-logo.png", true)
	if err != nil {
		return frames{}, err
	}
	playing, err := loadScreenshot("1280x720-dark.png", false)
	if err != nil {
		return frames{}, err
	}
	return frames{loading: loading, playing: playing}, nil
})

func loadFrames(t testing.TB) frames {
	t.Helper()
	shots, err := screenshots()
	if err != nil {
		t.Fatal(err)
	}
	return shots
}

// step is what one Check sees: a picture, a failed pixel read (as a hidden
// window gives BadMatch), or a window that is gone. A gone window keeps the
// size it had, as a closed X11 window does until its size is read again:
// the Check on it fails, and so does every Refresh from then on.
type step struct {
	shot screenshot
	fail bool
	lost bool
}

var (
	errBadMatch = errors.New("BadMatch")
	errGone     = errors.New("BadDrawable: window is gone")
)

// fakeWindow is a capture.Window that plays a script, one step per Check. A
// Check is a Size (detect.NewSampledFrame reads it once) followed by Rects;
// the first Size after a step has been read moves on to the next step, so a
// Size alone (the size logged when the window is found) or a Refresh never
// moves the script. After the script it repeats the last step. Once the
// last step has been read, the next Size or Refresh closes done, so every
// step has been fully checked once done is closed.
type fakeWindow struct {
	mu     sync.Mutex
	script []step
	index  int
	// read is whether Rects was called on the current step; sized whether a
	// Size came since the last Rects, so the next Rects begins a Check.
	read, sized bool
	current     step
	// checkedAt is when each Check came (its first Rects); pixels is how
	// many pixels Rects was asked for, per Check.
	checkedAt []time.Time
	pixels    []int
	// refreshedAt is when each Refresh came.
	refreshedAt []time.Time
	closed      int
	done        chan struct{}
	finished    bool
}

func newFakeWindow(script ...step) *fakeWindow {
	return &fakeWindow{script: script, current: script[0], done: make(chan struct{})}
}

// finish closes done once the last step has been read and the loop comes
// back; window.mu is held.
func (window *fakeWindow) finish() {
	if window.read && window.index == len(window.script)-1 && !window.finished {
		close(window.done)
		window.finished = true
	}
}

func (window *fakeWindow) Refresh() error {
	window.mu.Lock()
	defer window.mu.Unlock()
	window.refreshedAt = append(window.refreshedAt, time.Now())
	window.finish()
	if window.current.lost {
		return errGone
	}
	return nil
}

func (window *fakeWindow) Size() (int, int) {
	window.mu.Lock()
	defer window.mu.Unlock()
	window.finish()
	if window.read {
		window.index = min(window.index+1, len(window.script)-1)
		window.current = window.script[window.index]
		window.read = false
	}
	window.sized = true
	return window.current.shot.width, window.current.shot.height
}

func (window *fakeWindow) Rects(rects []image.Rectangle) ([][]uint8, error) {
	window.mu.Lock()
	defer window.mu.Unlock()
	if window.sized {
		window.checkedAt = append(window.checkedAt, time.Now())
		window.pixels = append(window.pixels, 0)
		window.sized = false
	}
	window.read = true
	if window.current.fail || window.current.lost {
		return nil, errBadMatch
	}
	shot := window.current.shot
	lines := make([][]uint8, len(rects))
	for index, rect := range rects {
		line := make([]uint8, 0, rect.Dx()*rect.Dy())
		for row := rect.Min.Y; row < rect.Max.Y; row++ {
			line = append(line, shot.red[row*shot.width+rect.Min.X:row*shot.width+rect.Max.X]...)
		}
		lines[index] = line
		if len(window.pixels) > 0 {
			window.pixels[len(window.pixels)-1] += len(line)
		}
	}
	return lines, nil
}

func (window *fakeWindow) Close() error {
	window.mu.Lock()
	defer window.mu.Unlock()
	window.closed++
	return nil
}

// times returns when each Check came and when each Refresh came.
func (window *fakeWindow) times() (checks, refreshes []time.Time) {
	window.mu.Lock()
	defer window.mu.Unlock()
	return slices.Clone(window.checkedAt), slices.Clone(window.refreshedAt)
}

// closes returns how often Close was called.
func (window *fakeWindow) closes() int {
	window.mu.Lock()
	defer window.mu.Unlock()
	return window.closed
}

// fakeOpener hands out scripted results, one per call; after them it finds
// no Game Window.
type fakeOpener struct {
	mu      sync.Mutex
	results []openResult
	calls   []openCall
}

type openResult struct {
	window *fakeWindow
	err    error
}

type openCall struct {
	title string
	at    time.Time
}

func (opener *fakeOpener) open(title string) (capture.Window, error) {
	opener.mu.Lock()
	defer opener.mu.Unlock()
	opener.calls = append(opener.calls, openCall{title: title, at: time.Now()})
	if len(opener.calls) > len(opener.results) {
		return nil, capture.ErrNotFound
	}
	result := opener.results[len(opener.calls)-1]
	if result.err != nil {
		return nil, result.err
	}
	return result.window, nil
}

// fakeSink is a Timer that records what it was told.
type fakeSink struct {
	mu      sync.Mutex
	loading []bool
}

func (sink *fakeSink) SetLoading(loading bool) {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	sink.loading = append(sink.loading, loading)
}

func (sink *fakeSink) StartRun(bool) {}

func (sink *fakeSink) calls() []bool {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	return append([]bool(nil), sink.loading...)
}

// syncBuffer is a log destination the test reads while the loop writes.
type syncBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (buffer *syncBuffer) Write(data []byte) (int, error) {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return buffer.buffer.Write(data)
}

func (buffer *syncBuffer) String() string {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return buffer.buffer.String()
}

// count returns how many log lines contain text.
func (buffer *syncBuffer) count(text string) int {
	total := 0
	for _, line := range strings.Split(buffer.String(), "\n") {
		if strings.Contains(line, text) {
			total++
		}
	}
	return total
}

// waitFor waits until the log has a line containing text.
func (buffer *syncBuffer) waitFor(t *testing.T, text string) {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for buffer.count(text) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("no log line with %q within %v; log:\n%s", text, waitTimeout, buffer.String())
		}
		<-ticker.C
	}
}

// testConfig is a config with short waits, so a test runs in milliseconds.
func testConfig() config {
	return config{
		interval:  time.Millisecond,
		step:      2,
		title:     defaultTitle,
		openRetry: time.Millisecond,
		// Long enough that a test sees only the Refreshes the loop needs:
		// on the first Check and after a failed one.
		refreshEvery: time.Hour,
	}
}

// loopRun is watch running in the background with a Tracker in Game Time
// mode feeding sink.
type loopRun struct {
	t        *testing.T
	log      *syncBuffer
	sink     *fakeSink
	cancel   context.CancelFunc
	returned chan struct{}
}

// startWatch runs watch as runCommand does: with cfg.saveFrames set, the
// test opens the frame dump there first, hands it to watch and closes it
// once watch has returned (the caller owns the dump, see openTestDump).
func startWatch(t *testing.T, cfg config, opener *fakeOpener) *loopRun {
	t.Helper()
	run := &loopRun{t: t, log: &syncBuffer{}, sink: &fakeSink{}, returned: make(chan struct{})}
	log := slog.New(slog.NewTextHandler(run.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	track := tracker.New(log, true, run.sink)
	dump := openTestDump(t, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	run.cancel = cancel
	go func() {
		defer close(run.returned)
		watch(ctx, log, cfg, opener.open, track, dump)
	}()
	t.Cleanup(func() {
		cancel()
		<-run.returned
	})
	return run
}

// waitDone waits until the window has played its whole script, failing if
// watch returns first.
func (run *loopRun) waitDone(window *fakeWindow) {
	run.t.Helper()
	select {
	case <-window.done:
	case <-run.returned:
		run.t.Fatalf("watch returned before its context ended; log:\n%s", run.log.String())
	case <-time.After(waitTimeout):
		run.t.Fatalf("the Game Window's script was not played within %v; log:\n%s", waitTimeout, run.log.String())
	}
}

// stop cancels the context and waits for watch to return.
func (run *loopRun) stop() {
	run.t.Helper()
	run.cancel()
	select {
	case <-run.returned:
	case <-time.After(waitTimeout):
		run.t.Fatalf("watch did not return within %v of its context ending", waitTimeout)
	}
}
