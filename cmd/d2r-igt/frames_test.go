package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/detect"
)

// dumpFixture is a frame dump of real logical frames, made from the reference
// screenshots at -step 2 (see testdata/README.md).
const dumpFixture = "testdata/dump"

// fixtureCheck is one line of the fixture dump and what it shows.
type fixtureCheck struct {
	check         int
	at            string
	width, height int
	screen        detect.Screen
}

// fixtureChecks are the lines of testdata/dump/checks.csv; Check 4 failed, so
// it has no line.
var fixtureChecks = []fixtureCheck{
	{1, "2026-12-04T10:00:00+01:00", 160, 90, detect.Playing},
	{2, "2026-12-04T10:00:00.05+01:00", 160, 90, detect.LoadingScreen},
	{3, "2026-12-04T10:00:00.1+01:00", 160, 90, detect.LoadingScreen},
	{5, "2026-12-04T10:00:00.2+01:00", 160, 90, detect.Playing},
	{6, "2026-12-04T10:00:00.25+01:00", 160, 90, detect.Menu},
	{7, "2026-12-04T10:00:00.3+01:00", 160, 90, detect.Playing},
	{8, "2026-12-04T10:00:00.35+01:00", 160, 94, detect.Playing},
	{9, "2026-12-04T10:00:00.4+01:00", 160, 94, detect.Menu},
	{10, "2026-12-04T10:00:00.45+01:00", 160, 90, detect.LoadingScreen},
}

// fixtureReplay is what -replay-frames prints for the fixture dump: the
// first Check and every change, Check 8 (play, Windowed) being no change.
const fixtureReplay = `Check 1 at 2026-12-04T10:00:00+01:00: playing
Check 2 at 2026-12-04T10:00:00.05+01:00: Loading Screen
Check 5 at 2026-12-04T10:00:00.2+01:00: playing
Check 6 at 2026-12-04T10:00:00.25+01:00: Menu
Check 7 at 2026-12-04T10:00:00.3+01:00: playing
Check 9 at 2026-12-04T10:00:00.4+01:00: Menu
Check 10 at 2026-12-04T10:00:00.45+01:00: Loading Screen
`

// countingSource is a detect.Source over one picture that records every
// Rects call: how many rectangles and pixels it was asked for.
type countingSource struct {
	shot   screenshot
	err    error
	short  bool
	calls  int
	pixels int
}

func (source *countingSource) Size() (int, int) { return source.shot.width, source.shot.height }

func (source *countingSource) Rects(rects []image.Rectangle) ([][]uint8, error) {
	source.calls++
	if source.err != nil {
		return nil, source.err
	}
	lines := make([][]uint8, len(rects))
	for index, rect := range rects {
		line := make([]uint8, 0, rect.Dx()*rect.Dy())
		for row := rect.Min.Y; row < rect.Max.Y; row++ {
			line = append(line, source.shot.red[row*source.shot.width+rect.Min.X:row*source.shot.width+rect.Max.X]...)
		}
		lines[index] = line
		source.pixels += len(line)
	}
	if source.short {
		return lines[:len(lines)-1], nil
	}
	return lines, nil
}

// decodeShot reads a PNG as a test screenshot reads it: its red channel.
func decodeShot(t testing.TB, path string) screenshot {
	t.Helper()
	shot, err := readShot(path)
	if err != nil {
		t.Fatal(err)
	}
	return shot
}

// readShot is decodeShot returning its error.
func readShot(path string) (screenshot, error) {
	input, err := os.Open(path)
	if err != nil {
		return screenshot{}, err
	}
	defer input.Close()
	img, err := png.Decode(input)
	if err != nil {
		return screenshot{}, fmt.Errorf("decode %s: %w", path, err)
	}
	bounds := img.Bounds()
	shot := screenshot{width: bounds.Dx(), height: bounds.Dy(), red: make([]uint8, bounds.Dx()*bounds.Dy())}
	switch decoded := img.(type) {
	case *image.NRGBA:
		copyRed(shot, decoded.Pix, decoded.Stride, decoded.PixOffset(bounds.Min.X, bounds.Min.Y))
	case *image.RGBA:
		copyRed(shot, decoded.Pix, decoded.Stride, decoded.PixOffset(bounds.Min.X, bounds.Min.Y))
	default:
		for row := range shot.height {
			for column := range shot.width {
				red, _, _, _ := img.At(bounds.Min.X+column, bounds.Min.Y+row).RGBA()
				shot.red[row*shot.width+column] = uint8(red >> 8)
			}
		}
	}
	return shot, nil
}

// referenceCache holds the screenshots of detect's testdata decoded so far:
// decoding the big ones under -race takes seconds.
var referenceCache = struct {
	sync.Mutex
	shots map[string]screenshot
}{shots: map[string]screenshot{}}

// referenceShot returns one screenshot of detect's testdata.
func referenceShot(t testing.TB, file string) screenshot {
	t.Helper()
	referenceCache.Lock()
	defer referenceCache.Unlock()
	if shot, ok := referenceCache.shots[file]; ok {
		return shot
	}
	shot := decodeShot(t, filepath.Join(screenshotDir, file))
	referenceCache.shots[file] = shot
	return shot
}

// wholeFrameShots are reference screenshots of every resolution and look:
// Loading Screens (both looks, door and logo), play, Menus, 16:9 and
// Windowed in a Wine frame.
var wholeFrameShots = []string{
	"1280x720-door.png", "1280x720-logo.png", "1280x720-legacy.png", "1280x720-dark.png",
	"1292x758-windowed-menu.png", "1292x758-windowed-town-1.png", "1612x938-windowed-town-1.png",
	"1920x1080-menu-select.png", "2560x1440-4-tick-screen-space-dark-area.png", "2560x1440-door.png",
	"3840x2160-logo.png",
}

// sampledScreen is what a Check without -save-frames sees in the picture.
func sampledScreen(shot screenshot, step int) detect.Screen {
	return detect.Classify(detect.NewSampledFrame(&countingSource{shot: shot}, step))
}

// copyDump copies the fixture dump into a new folder and returns it.
func copyDump(t testing.TB) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "dump")
	if err := os.CopyFS(dir, os.DirFS(dumpFixture)); err != nil {
		t.Fatal(err)
	}
	return dir
}

// setLine replaces line number (1 is the header) of checks.csv in dir.
func setLine(t testing.TB, dir string, number int, text string) {
	t.Helper()
	path := filepath.Join(dir, checksFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	lines[number-1] = text
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLogicalFrameReadsColumnsAndRows(t *testing.T) {
	frame := &logicalFrame{width: 3, height: 2, red: []uint8{1, 2, 3, 4, 5, 6}}
	if width, height := frame.Size(); width != 3 || height != 2 {
		t.Errorf("Size() = %d, %d, want 3, 2", width, height)
	}
	columns := map[int][]uint8{-1: {0, 0}, 0: {1, 4}, 1: {2, 5}, 2: {3, 6}, 3: {0, 0}}
	for column, want := range columns {
		if got := frame.Column(column); !slices.Equal(got, want) {
			t.Errorf("Column(%d) = %v, want %v", column, got, want)
		}
	}
	rows := map[int][]uint8{-1: {0, 0, 0}, 0: {1, 2, 3}, 1: {4, 5, 6}, 2: {0, 0, 0}}
	for row, want := range rows {
		if got := frame.Row(row); !slices.Equal(got, want) {
			t.Errorf("Row(%d) = %v, want %v", row, got, want)
		}
	}
}

// The replay must see what the Check saw: the whole logical frame equals a
// SampledFrame line for line, out-of-range lines included, at every step,
// on reference screenshots of every resolution and look (16:9, Windowed), and so
// detect gives the same answer on both.
func TestReadWholeFrameEqualsTheSampledFrame(t *testing.T) {
	for _, file := range wholeFrameShots {
		shot := referenceShot(t, file)
		for _, step := range []int{1, 2, 3} {
			t.Run(fmt.Sprintf("%s step %d", file, step), func(t *testing.T) {
				whole, err := readWholeFrame(&countingSource{shot: shot}, step)
				if err != nil {
					t.Fatalf("readWholeFrame error = %v", err)
				}
				if whole == nil {
					t.Fatal("readWholeFrame = nil")
				}
				sampled := detect.NewSampledFrame(&countingSource{shot: shot}, step)
				width, height := sampled.Size()
				if gotWidth, gotHeight := whole.Size(); gotWidth != width || gotHeight != height {
					t.Fatalf("Size() = %dx%d, want %dx%d", gotWidth, gotHeight, width, height)
				}
				all := func(count int) []int {
					lines := make([]int, count)
					for index := range lines {
						lines[index] = index
					}
					return lines
				}
				sampled.Prefetch(all(width), all(height))
				for column := -1; column <= width; column++ {
					if got, want := whole.Column(column), sampled.Column(column); !slices.Equal(got, want) {
						t.Fatalf("Column(%d) = %v, want %v", column, got, want)
					}
				}
				for row := -1; row <= height; row++ {
					if got, want := whole.Row(row), sampled.Row(row); !slices.Equal(got, want) {
						t.Fatalf("Row(%d) = %v, want %v", row, got, want)
					}
				}
				if got, want := detect.Classify(whole), sampledScreen(shot, step); got != want {
					t.Errorf("Classify(whole frame) = %v, want %v as on the SampledFrame", got, want)
				}
			})
		}
	}
}

// The dump reads the whole frame in one batch, every step-th source line:
// one round trip, never more pixels than -step asks for.
func TestReadWholeFrameIsOneRoundTrip(t *testing.T) {
	shot := referenceShot(t, "1280x720-door.png")
	tests := []struct {
		step   int
		pixels int
	}{
		{1, 1280 * 720},
		{2, 1280 * 720 / 2},
		// 8 source lines per logical line, 3 of them read.
		{3, 1280 * 720 * 3 / 8},
	}
	for _, test := range tests {
		source := &countingSource{shot: shot}
		if _, err := readWholeFrame(source, test.step); err != nil {
			t.Fatalf("step %d: readWholeFrame error = %v", test.step, err)
		}
		if source.calls != 1 {
			t.Errorf("step %d: %d Rects calls, want 1", test.step, source.calls)
		}
		if source.pixels != test.pixels {
			t.Errorf("step %d: read %d pixels, want %d", test.step, source.pixels, test.pixels)
		}
	}
}

// A failed read is a failed Check: the error comes back, wrapped.
func TestReadWholeFrameReturnsTheSourceError(t *testing.T) {
	shot := referenceShot(t, "1280x720-door.png")
	source := &countingSource{shot: shot, err: errBadMatch}
	if _, err := readWholeFrame(source, 2); !errors.Is(err, errBadMatch) {
		t.Errorf("readWholeFrame error = %v, want it to wrap %v", err, errBadMatch)
	}
	short := &countingSource{shot: shot, short: true}
	if _, err := readWholeFrame(short, 2); err == nil {
		t.Error("readWholeFrame of an answer one line short: error = nil, want an error")
	}
}

// A Game Window with a side of 0 has an empty logical frame: nothing to read.
func TestReadWholeFrameOfAnEmptyWindowReadsNothing(t *testing.T) {
	for _, size := range [][2]int{{0, 0}, {0, 720}, {1280, 0}} {
		source := &countingSource{shot: screenshot{width: size[0], height: size[1]}}
		frame, err := readWholeFrame(source, 2)
		if err != nil {
			t.Fatalf("%dx%d: readWholeFrame error = %v", size[0], size[1], err)
		}
		if frame == nil {
			t.Fatalf("%dx%d: readWholeFrame = nil", size[0], size[1])
		}
		if width, height := frame.Size(); width != 0 || height != 0 {
			t.Errorf("%dx%d: Size() = %dx%d, want 0x0", size[0], size[1], width, height)
		}
		if source.calls != 0 {
			t.Errorf("%dx%d: %d Rects calls, want 0", size[0], size[1], source.calls)
		}
	}
}

func TestFrameFileNamesTheCheck(t *testing.T) {
	tests := map[int]string{1: "000001.png", 42: "000042.png", 999999: "999999.png", 1234567: "1234567.png"}
	for check, want := range tests {
		if got := frameFile(check); got != want {
			t.Errorf("frameFile(%d) = %q, want %q", check, got, want)
		}
	}
}

func TestScreenNameUsesTheGlossaryWords(t *testing.T) {
	tests := map[detect.Screen]string{detect.Playing: "playing", detect.LoadingScreen: "Loading Screen", detect.Menu: "Menu"}
	for screen, want := range tests {
		if got := screenName(screen); got != want {
			t.Errorf("screenName(%v) = %q, want %q", screen, got, want)
		}
	}
}

// The header is in checks.csv as soon as the dump is open. A dump closed
// without a recorded Check removes its own checks.csv (user decision,
// 2026-12-05), so the same -save-frames folder can be used again; the folder
// it created stays.
func TestNewFrameDumpCreatesTheFolderAndTheHeader(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "runs", "act1")
	dump, err := newFrameDump(dir)
	if err != nil {
		t.Fatalf("newFrameDump error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, checksFile))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), checksHeader+"\n"; got != want {
		t.Errorf("checks.csv = %q, want %q", got, want)
	}
	if err := dump.Close(); err != nil {
		t.Fatalf("Close error = %v", err)
	}
	if got := snapshotDir(t, dir); len(got) != 0 {
		t.Errorf("after closing a dump with no Check the folder holds %q, want it empty", got)
	}
	again, err := newFrameDump(dir)
	if err != nil {
		t.Fatalf("newFrameDump of the same folder again: error = %v, want it taken", err)
	}
	again.Close()
}

// snapshotDir returns every file in dir with its contents.
func snapshotDir(t testing.TB, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = string(data)
	}
	return files
}

// A folder that already holds a dump is refused and left as it was: a new
// recording must never overwrite an earlier one (user decision).
func TestNewFrameDumpRefusesAFolderWithAChecksFile(t *testing.T) {
	dir := copyDump(t)
	before := snapshotDir(t, dir)
	dump, err := newFrameDump(dir)
	if err == nil {
		dump.Close()
		t.Fatal("newFrameDump of a folder with a checks.csv: error = nil, want an error")
	}
	if !strings.Contains(err.Error(), dir) {
		t.Errorf("error = %q, want it to name %s", err, dir)
	}
	if after := snapshotDir(t, dir); !maps.Equal(after, before) {
		t.Error("the refused folder was changed")
	}
}

// A folder that exists without a checks.csv is taken: its other files stay.
func TestNewFrameDumpTakesAFolderWithoutAChecksFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "notes.txt"), "mine")
	dump, err := newFrameDump(dir)
	if err != nil {
		t.Fatalf("newFrameDump error = %v", err)
	}
	want := map[string]string{"notes.txt": "mine", checksFile: checksHeader + "\n"}
	if got := snapshotDir(t, dir); !maps.Equal(got, want) {
		t.Errorf("folder holds %q, want %q", got, want)
	}
	if err := dump.Close(); err != nil {
		t.Fatalf("Close error = %v", err)
	}
	// No Check recorded: only its own checks.csv goes.
	want = map[string]string{"notes.txt": "mine"}
	if got := snapshotDir(t, dir); !maps.Equal(got, want) {
		t.Errorf("after Close the folder holds %q, want %q", got, want)
	}
}

// Close removes checks.csv only when the dump recorded no Check: Checks
// that recorded nothing (an empty frame) or whose frame could not be saved
// do not count, and nothing else in the folder is removed (an earlier frame
// file, a blocking folder, the user's files). A dump with one recorded Check
// is kept whole.
func TestFrameDumpCloseRemovesOnlyItsOwnChecksFileWhenNothingWasRecorded(t *testing.T) {
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.FixedZone("CET", 3600))
	frame := &logicalFrame{width: 1, height: 1, red: []uint8{5}}
	tests := []struct {
		name string
		// record makes the Checks of the dump in dir.
		record func(t *testing.T, dump *frameDump)
		// kept is whether checks.csv stays after Close, and its text then.
		kept string
	}{
		{"no Check", func(*testing.T, *frameDump) {}, ""},
		{"only an empty frame", func(t *testing.T, dump *frameDump) {
			if err := dump.add(1, at, &logicalFrame{}, detect.Playing); err != nil {
				t.Fatal(err)
			}
		}, ""},
		{"only frames that could not be saved", func(t *testing.T, dump *frameDump) {
			for _, check := range []int{1, 2} {
				if err := dump.add(check, at, frame, detect.Playing); err == nil {
					t.Fatalf("add of Check %d over a blocked frame file: error = nil", check)
				}
			}
		}, ""},
		{"one Check recorded", func(t *testing.T, dump *frameDump) {
			if err := dump.add(1, at, frame, detect.Playing); err == nil {
				t.Fatal("add of Check 1 over a blocked frame file: error = nil")
			}
			if err := dump.add(3, at, frame, detect.Menu); err != nil {
				t.Fatal(err)
			}
		}, checksHeader + "\n3,2026-12-04T10:00:00+01:00,1x1,Menu\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "notes.txt"), "mine")
			// An earlier frame file and a folder in the way of Check 2's.
			writeFile(t, filepath.Join(dir, frameFile(1)), "an earlier frame")
			if err := os.Mkdir(filepath.Join(dir, frameFile(2)), 0o755); err != nil {
				t.Fatal(err)
			}
			dump, err := newFrameDump(dir)
			if err != nil {
				t.Fatalf("newFrameDump error = %v", err)
			}
			test.record(t, dump)
			if err := dump.Close(); err != nil {
				t.Fatalf("Close error = %v", err)
			}
			if got, err := os.ReadFile(filepath.Join(dir, "notes.txt")); err != nil || string(got) != "mine" {
				t.Errorf("notes.txt = %q (%v), want it kept", got, err)
			}
			if got, err := os.ReadFile(filepath.Join(dir, frameFile(1))); err != nil || string(got) != "an earlier frame" {
				t.Errorf("the earlier %s = %q (%v), want it kept", frameFile(1), got, err)
			}
			if info, err := os.Stat(filepath.Join(dir, frameFile(2))); err != nil || !info.IsDir() {
				t.Errorf("the folder %s is gone (%v), want it kept", frameFile(2), err)
			}
			data, err := os.ReadFile(filepath.Join(dir, checksFile))
			switch {
			case test.kept == "" && !errors.Is(err, os.ErrNotExist):
				t.Errorf("checks.csv after Close = %q (%v), want it removed", data, err)
			case test.kept != "" && (err != nil || string(data) != test.kept):
				t.Errorf("checks.csv after Close = %q (%v), want %q", data, err, test.kept)
			}
		})
	}
}

func TestNewFrameDumpFailsWhenTheFolderCannotBeCreated(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(blocker, "dump")
	dump, err := newFrameDump(dir)
	if err == nil {
		dump.Close()
		t.Fatal("newFrameDump under a file: error = nil, want an error")
	}
	if !strings.Contains(err.Error(), blocker) {
		t.Errorf("error = %q, want it to name the path", err)
	}
}

// add writes the frame as an 8-bit grey PNG of its red values and the line,
// which is in checks.csv as soon as add returns (a dump cut short by a
// crash keeps every Check it recorded).
func TestFrameDumpAddWritesTheFrameAndTheLine(t *testing.T) {
	dir := t.TempDir()
	dump, err := newFrameDump(dir)
	if err != nil {
		t.Fatalf("newFrameDump error = %v", err)
	}
	defer dump.Close()
	at := time.Date(2026, 12, 4, 10, 0, 0, 120_000_000, time.FixedZone("CET", 3600))
	frame := &logicalFrame{width: 3, height: 2, red: []uint8{10, 20, 30, 40, 50, 250}}
	if err := dump.add(7, at, frame, detect.Menu); err != nil {
		t.Fatalf("add error = %v", err)
	}
	if err := dump.add(9, at.Add(50*time.Millisecond), frame, detect.LoadingScreen); err != nil {
		t.Fatalf("add error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, checksFile))
	if err != nil {
		t.Fatal(err)
	}
	want := checksHeader + "\n" +
		"7,2026-12-04T10:00:00.12+01:00,3x2,Menu\n" +
		"9,2026-12-04T10:00:00.17+01:00,3x2,Loading Screen\n"
	if got := string(data); got != want {
		t.Errorf("checks.csv before Close = %q, want %q", got, want)
	}
	for _, name := range []string{"000007.png", "000009.png"} {
		input, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(input)
		input.Close()
		if err != nil {
			t.Fatalf("decode %s: %v", name, err)
		}
		gray, ok := img.(*image.Gray)
		if !ok {
			t.Fatalf("%s is a %T, want an 8-bit grey *image.Gray", name, img)
		}
		if bounds := gray.Bounds(); bounds.Dx() != 3 || bounds.Dy() != 2 {
			t.Fatalf("%s is %dx%d, want 3x2", name, bounds.Dx(), bounds.Dy())
		}
		var got []uint8
		for row := range 2 {
			for column := range 3 {
				got = append(got, gray.GrayAt(column, row).Y)
			}
		}
		if !slices.Equal(got, frame.red) {
			t.Errorf("%s holds %v, want %v", name, got, frame.red)
		}
	}
}

func TestFrameDumpAddRecordsNothingForAnEmptyFrame(t *testing.T) {
	dir := t.TempDir()
	dump, err := newFrameDump(dir)
	if err != nil {
		t.Fatalf("newFrameDump error = %v", err)
	}
	defer dump.Close()
	if err := dump.add(1, time.Now(), &logicalFrame{}, detect.Playing); err != nil {
		t.Fatalf("add error = %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != checksFile {
		t.Errorf("dump holds %v, want only %s", entries, checksFile)
	}
	data, err := os.ReadFile(filepath.Join(dir, checksFile))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), checksHeader+"\n"; got != want {
		t.Errorf("checks.csv = %q, want %q", got, want)
	}
}

// A frame that cannot be written gives an error and no line, so checks.csv
// never names a frame the dump lacks.
func TestFrameDumpAddWritesNoLineWhenTheFrameFails(t *testing.T) {
	dir := t.TempDir()
	dump, err := newFrameDump(dir)
	if err != nil {
		t.Fatalf("newFrameDump error = %v", err)
	}
	defer dump.Close()
	// A folder where the frame file goes: creating the file fails.
	if err := os.Mkdir(filepath.Join(dir, "000001.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	frame := &logicalFrame{width: 1, height: 1, red: []uint8{5}}
	if err := dump.add(1, time.Now(), frame, detect.Playing); err == nil {
		t.Error("add error = nil, want an error")
	}
	data, err := os.ReadFile(filepath.Join(dir, checksFile))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), checksHeader+"\n"; got != want {
		t.Errorf("checks.csv = %q, want %q", got, want)
	}
}

// A frame file already in the folder, from a recording whose checks.csv was
// moved away, is never overwritten (user decision, review finding 3): add
// fails naming it, the file stays byte for byte and the Check gets no line.
// The next Check is recorded as usual.
func TestFrameDumpAddNeverOverwritesAFrameFile(t *testing.T) {
	dir := t.TempDir()
	earlier := filepath.Join(dir, frameFile(1))
	writeFile(t, earlier, "an earlier frame")
	dump, err := newFrameDump(dir)
	if err != nil {
		t.Fatalf("newFrameDump error = %v", err)
	}
	defer dump.Close()
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.FixedZone("CET", 3600))
	frame := &logicalFrame{width: 2, height: 1, red: []uint8{5, 6}}
	err = dump.add(1, at, frame, detect.Playing)
	if err == nil || !strings.Contains(err.Error(), frameFile(1)) {
		t.Errorf("add over an earlier %s: error = %v, want one naming it", frameFile(1), err)
	}
	if got, err := os.ReadFile(earlier); err != nil || string(got) != "an earlier frame" {
		t.Errorf("the earlier %s holds %q (%v), want it unchanged", frameFile(1), got, err)
	}
	if err := dump.add(2, at, frame, detect.Playing); err != nil {
		t.Fatalf("add of Check 2 error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, checksFile))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), checksHeader+"\n2,2026-12-04T10:00:00+01:00,2x1,playing\n"; got != want {
		t.Errorf("checks.csv = %q, want %q", got, want)
	}
}

// The replay reads the real frames back and finds what the Checks found:
// Loading Screens in both looks, a Menu, play, 16:9 and Windowed sizes.
func TestReplayDumpGivesEachRecordedAnswer(t *testing.T) {
	var got []fixtureCheck
	err := replayDump(dumpFixture, func(dumped dumpedCheck, screen detect.Screen) {
		if dumped.frame == nil {
			t.Fatalf("Check %d has no frame", dumped.check)
		}
		width, height := dumped.frame.Size()
		if dumped.recorded != screen {
			t.Errorf("Check %d: replay sees %v, recorded %v", dumped.check, screen, dumped.recorded)
		}
		got = append(got, fixtureCheck{check: dumped.check, at: dumped.at, width: width, height: height, screen: screen})
	})
	if err != nil {
		t.Fatalf("replayDump error = %v", err)
	}
	if !slices.Equal(got, fixtureChecks) {
		t.Errorf("replayDump gave\n%v\nwant\n%v", got, fixtureChecks)
	}
}

// The frame comes back exactly as written.
func TestReplayDumpReadsTheFrameBack(t *testing.T) {
	want := decodeShot(t, filepath.Join(dumpFixture, "000006.png"))
	found := false
	err := replayDump(dumpFixture, func(dumped dumpedCheck, _ detect.Screen) {
		if dumped.check != 6 {
			return
		}
		found = true
		if !slices.Equal(dumped.frame.red, want.red) {
			t.Error("Check 6's frame differs from 000006.png")
		}
	})
	if err != nil {
		t.Fatalf("replayDump error = %v", err)
	}
	if !found {
		t.Error("Check 6 was not replayed")
	}
}

// A frame saved in colour (edited by hand, say) is read by its red channel,
// as the test screenshots are.
func TestReplayDumpReadsTheRedOfAColourFrame(t *testing.T) {
	dir := copyDump(t)
	gray := decodeShot(t, filepath.Join(dir, "000002.png"))
	colour := image.NewNRGBA(image.Rect(0, 0, gray.width, gray.height))
	for row := range gray.height {
		for column := range gray.width {
			red := gray.red[row*gray.width+column]
			colour.SetNRGBA(column, row, color.NRGBA{R: red, G: 255 - red, B: 77, A: 255})
		}
	}
	output, err := os.Create(filepath.Join(dir, "000002.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(output, colour); err != nil {
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	var screens []detect.Screen
	err = replayDump(dir, func(dumped dumpedCheck, screen detect.Screen) {
		if dumped.check == 2 && !slices.Equal(dumped.frame.red, gray.red) {
			t.Error("Check 2's frame is not the red channel of the colour PNG")
		}
		screens = append(screens, screen)
	})
	if err != nil {
		t.Fatalf("replayDump error = %v", err)
	}
	if len(screens) < 2 || screens[1] != detect.LoadingScreen {
		t.Errorf("replay saw %v, want a Loading Screen at Check 2", screens)
	}
}

func TestReplayFramesPrintsEachChange(t *testing.T) {
	var stdout bytes.Buffer
	if err := replayFrames(dumpFixture, &stdout); err != nil {
		t.Fatalf("replayFrames error = %v", err)
	}
	if got := stdout.String(); got != fixtureReplay {
		t.Errorf("replayFrames printed\n%s\nwant\n%s", got, fixtureReplay)
	}
}

// A dump of no Check (d2r-igt stopped before the first one) is no error.
func TestReplayFramesOfAnEmptyDumpPrintsNothing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, checksFile), []byte(checksHeader+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	if err := replayFrames(dir, &stdout); err != nil {
		t.Fatalf("replayFrames error = %v", err)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
}

// malformedDumps are broken dumps, each made from the fixture: the error
// names what is wrong (checks.csv and its line, or the frame file), and the
// Checks before the bad one are replayed first.
var malformedDumps = []struct {
	name   string
	breaks func(t *testing.T, dir string) string
	want   []string
	before int
}{
	{
		name: "no folder",
		breaks: func(t *testing.T, dir string) string {
			missing := filepath.Join(filepath.Dir(dir), "missing")
			return missing
		},
		want: []string{"missing"},
	},
	{
		name: "no checks.csv",
		breaks: func(t *testing.T, dir string) string {
			removeFile(t, filepath.Join(dir, checksFile))
			return dir
		},
		want: []string{checksFile},
	},
	{
		name: "empty checks.csv",
		breaks: func(t *testing.T, dir string) string {
			writeFile(t, filepath.Join(dir, checksFile), "")
			return dir
		},
		want: []string{checksFile},
	},
	{name: "wrong header", breaks: lineSetTo(1, "check,time,size"), want: []string{checksFile, "line 1"}},
	{name: "other header", breaks: lineSetTo(1, "number,time,size,screen"), want: []string{checksFile, "line 1"}},
	{name: "too few fields", breaks: lineSetTo(2, "1,2026-12-04T10:00:00+01:00,160x90"), want: []string{checksFile, "line 2"}},
	{name: "too many fields", breaks: lineSetTo(2, "1,2026-12-04T10:00:00+01:00,160x90,playing,x"), want: []string{checksFile, "line 2"}},
	{name: "Check not a number", breaks: lineSetTo(2, "one,2026-12-04T10:00:00+01:00,160x90,playing"), want: []string{checksFile, "line 2"}},
	{name: "Check 0", breaks: lineSetTo(2, "0,2026-12-04T10:00:00+01:00,160x90,playing"), want: []string{checksFile, "line 2"}},
	{name: "Check negative", breaks: lineSetTo(2, "-1,2026-12-04T10:00:00+01:00,160x90,playing"), want: []string{checksFile, "line 2"}},
	{name: "Check repeated", breaks: lineSetTo(4, "2,2026-12-04T10:00:00.1+01:00,160x90,Loading Screen"), want: []string{checksFile, "line 4"}, before: 2},
	{name: "Check going back", breaks: lineSetTo(4, "1,2026-12-04T10:00:00.1+01:00,160x90,Loading Screen"), want: []string{checksFile, "line 4"}, before: 2},
	{name: "bad time", breaks: lineSetTo(2, "1,yesterday,160x90,playing"), want: []string{checksFile, "line 2"}},
	{name: "time without zone", breaks: lineSetTo(2, "1,2026-12-04T10:00:00,160x90,playing"), want: []string{checksFile, "line 2"}},
	{name: "bad size", breaks: lineSetTo(2, "1,2026-12-04T10:00:00+01:00,160by90,playing"), want: []string{checksFile, "line 2"}},
	{name: "size not numbers", breaks: lineSetTo(2, "1,2026-12-04T10:00:00+01:00,AxB,playing"), want: []string{checksFile, "line 2"}},
	{name: "zero width", breaks: lineSetTo(2, "1,2026-12-04T10:00:00+01:00,0x90,playing"), want: []string{checksFile, "line 2"}},
	{name: "zero height", breaks: lineSetTo(2, "1,2026-12-04T10:00:00+01:00,160x0,playing"), want: []string{checksFile, "line 2"}},
	{name: "negative height", breaks: lineSetTo(2, "1,2026-12-04T10:00:00+01:00,160x-90,playing"), want: []string{checksFile, "line 2"}},
	{name: "wider than a logical frame", breaks: lineSetTo(2, "1,2026-12-04T10:00:00+01:00,161x90,playing"), want: []string{checksFile, "line 2"}},
	{name: "taller than a logical frame", breaks: lineSetTo(2, "1,2026-12-04T10:00:00+01:00,90x161,playing"), want: []string{checksFile, "line 2"}},
	{name: "unknown screen", breaks: lineSetTo(2, "1,2026-12-04T10:00:00+01:00,160x90,loading"), want: []string{checksFile, "line 2"}},
	{name: "empty screen", breaks: lineSetTo(2, "1,2026-12-04T10:00:00+01:00,160x90,"), want: []string{checksFile, "line 2"}},
	{
		name: "frame missing",
		breaks: func(t *testing.T, dir string) string {
			removeFile(t, filepath.Join(dir, "000003.png"))
			return dir
		},
		want:   []string{"000003.png"},
		before: 2,
	},
	{
		name: "frame not a PNG",
		breaks: func(t *testing.T, dir string) string {
			writeFile(t, filepath.Join(dir, "000003.png"), "not a png")
			return dir
		},
		want:   []string{"000003.png"},
		before: 2,
	},
	{
		name: "frame cut short",
		breaks: func(t *testing.T, dir string) string {
			path := filepath.Join(dir, "000003.png")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, path, string(data[:len(data)/2]))
			return dir
		},
		want:   []string{"000003.png"},
		before: 2,
	},
	{
		name: "frame of another size",
		breaks: func(t *testing.T, dir string) string {
			data, err := os.ReadFile(filepath.Join(dir, "000008.png"))
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dir, "000003.png"), string(data))
			return dir
		},
		want:   []string{"000003.png"},
		before: 2,
	},
}

func lineSetTo(number int, text string) func(t *testing.T, dir string) string {
	return func(t *testing.T, dir string) string {
		setLine(t, dir, number, text)
		return dir
	}
}

func removeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReplayDumpRejectsAMalformedDump(t *testing.T) {
	for _, test := range malformedDumps {
		t.Run(test.name, func(t *testing.T) {
			dir := test.breaks(t, copyDump(t))
			replayed := 0
			err := replayDump(dir, func(dumpedCheck, detect.Screen) { replayed++ })
			if err == nil {
				t.Fatal("replayDump error = nil, want an error")
			}
			for _, want := range test.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to name %q", err, want)
				}
			}
			if replayed != test.before {
				t.Errorf("%d Checks replayed before the error, want %d", replayed, test.before)
			}
		})
	}
}

// A frame file whose header claims a size other than its line's is refused
// before its pixels are decoded: a hand-made or broken PNG claiming a huge
// size must not make the replay allocate it.
func TestReplayDumpRejectsAnOversizedFrameBeforeDecodingIt(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, checksFile), checksHeader+"\n1,2026-12-04T10:00:00+01:00,160x90,playing\n")
	const side = 4000
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewGray(image.Rect(0, 0, side, side))); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "000001.png"), encoded.String())

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	err := replayDump(dir, func(dumpedCheck, detect.Screen) {})
	runtime.ReadMemStats(&after)
	if err == nil || !strings.Contains(err.Error(), "000001.png") {
		t.Errorf("replayDump error = %v, want one naming 000001.png", err)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > side*side/4 {
		t.Errorf("replayDump allocated %d bytes for a %dx%d frame it refuses, want under %d", allocated, side, side, side*side/4)
	}
}

// Recording and replaying round-trip: the dump of a Check replays to the
// answer a Check without -save-frames gives on the same picture.
func TestFrameDumpReplaysToTheAnswerOfTheCheck(t *testing.T) {
	files := []string{
		"1280x720-door.png", "1280x720-logo.png", "1280x720-legacy.png", "1280x720-dark.png",
		"1920x1080-menu-select.png", "1292x758-windowed-menu.png", "1292x758-windowed-town-1.png",
		"1612x938-windowed-town-1.png", "2560x1440-4-tick-screen-space-dark-area.png",
	}
	dir := t.TempDir()
	dump, err := newFrameDump(dir)
	if err != nil {
		t.Fatalf("newFrameDump error = %v", err)
	}
	var want []detect.Screen
	start := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	for index, file := range files {
		shot := referenceShot(t, file)
		frame, err := readWholeFrame(&countingSource{shot: shot}, 2)
		if err != nil {
			t.Fatalf("%s: readWholeFrame error = %v", file, err)
		}
		screen := sampledScreen(shot, 2)
		want = append(want, screen)
		if err := dump.add(index+1, start.Add(time.Duration(index)*50*time.Millisecond), frame, screen); err != nil {
			t.Fatalf("%s: add error = %v", file, err)
		}
	}
	if err := dump.Close(); err != nil {
		t.Fatalf("Close error = %v", err)
	}
	var got []detect.Screen
	var checks []int
	err = replayDump(dir, func(dumped dumpedCheck, screen detect.Screen) {
		if screen != dumped.recorded {
			t.Errorf("Check %d: replay sees %v, recorded %v", dumped.check, screen, dumped.recorded)
		}
		got = append(got, screen)
		checks = append(checks, dumped.check)
	})
	if err != nil {
		t.Fatalf("replayDump error = %v", err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("replay saw %v, the Checks saw %v", got, want)
	}
	if want := []int{1, 2, 3, 4, 5, 6, 7, 8, 9}; !slices.Equal(checks, want) {
		t.Errorf("replayed Checks %v, want %v", checks, want)
	}
}

// A dump is outside input: whatever checks.csv and a frame file hold, the
// replay returns an answer or an error, never panics, and only passes on
// frames of a logical size.
func FuzzReplayDump(f *testing.F) {
	fixtureCSV, err := os.ReadFile(filepath.Join(dumpFixture, checksFile))
	if err != nil {
		f.Fatal(err)
	}
	firstLines := strings.Join(strings.SplitN(string(fixtureCSV), "\n", 3)[:2], "\n") + "\n"
	for _, name := range []string{"000001.png", "000002.png", "000008.png"} {
		frame, err := os.ReadFile(filepath.Join(dumpFixture, name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add([]byte(firstLines), frame)
	}
	f.Add([]byte(checksHeader+"\n"), []byte{})
	f.Add([]byte(""), []byte("not a png"))
	f.Add([]byte(checksHeader+"\n1,2026-12-04T10:00:00+01:00,1x1,playing\n"), []byte("\x89PNG\r\n\x1a\n"))
	f.Add([]byte(checksHeader+"\n1,2026-12-04T10:00:00+01:00,160x90,Menu\n1,2026-12-04T10:00:00+01:00,160x90,Menu\n"), []byte{})
	f.Add([]byte("check,time,size,screen\n\"1,x\",a,b,c\n"), []byte{})
	f.Fuzz(func(t *testing.T, checks, frame []byte) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, checksFile), checks, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "000001.png"), frame, 0o644); err != nil {
			t.Fatal(err)
		}
		_ = replayDump(dir, func(dumped dumpedCheck, _ detect.Screen) {
			width, height := dumped.frame.Size()
			if width < 1 || height < 1 || width > detect.MaxLogicalSize || height > detect.MaxLogicalSize {
				t.Errorf("Check %d passed with a %dx%d frame", dumped.check, width, height)
			}
			if len(dumped.frame.red) != width*height {
				t.Errorf("Check %d: %d red values for %dx%d", dumped.check, len(dumped.frame.red), width, height)
			}
		})
	})
}
