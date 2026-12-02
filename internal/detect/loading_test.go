package detect

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// screenshots are Diablo.run's reference screenshots with Diablo.run's
// answers, then six d2r-lrt-windows captures at 2560x1440 and 3840x2160
// (see testdata/README.md). 3840x2160-door-closed.png is the first door
// frame of a Loading Screen, the doorway still dark.
var screenshots = []struct {
	file    string
	loading bool
}{
	{"1280x720-door.png", true},
	{"1280x720-logo.png", true},
	{"1280x720-legacy.png", true},
	{"1280x720-dark.png", false},
	{"2560x1440-4-tick-screen-space-door.png", true},
	{"2560x1440-4-tick-screen-space-black-logo.png", true},
	{"2560x1440-4-tick-screen-space-dark-area.png", false},
	{"2560x1440-door.png", true},
	{"2560x1440-logo.png", true},
	{"3840x2160-door.png", true},
	{"3840x2160-door-closed.png", true},
	{"3840x2160-legacy.png", true},
	{"3840x2160-logo.png", true},
}

// pixelFrame is a Frame held in memory: Pix holds Width*Height red values,
// row by row. It records which lines Loading reads and reports reads
// outside the frame.
type pixelFrame struct {
	t             testing.TB
	Width, Height int
	Pix           []uint8
	columns, rows map[int]bool
}

func newPixelFrame(t testing.TB, width, height int) *pixelFrame {
	return &pixelFrame{
		t: t, Width: width, Height: height, Pix: make([]uint8, width*height),
		columns: map[int]bool{}, rows: map[int]bool{},
	}
}

func (frame *pixelFrame) Size() (int, int) { return frame.Width, frame.Height }

func (frame *pixelFrame) Column(column int) []uint8 {
	frame.columns[column] = true
	if column < 0 || column >= frame.Width {
		frame.t.Errorf("Column(%d) outside a frame %d wide", column, frame.Width)
		return make([]uint8, frame.Height)
	}
	line := make([]uint8, frame.Height)
	for row := range line {
		line[row] = frame.Pix[row*frame.Width+column]
	}
	return line
}

func (frame *pixelFrame) Row(row int) []uint8 {
	frame.rows[row] = true
	if row < 0 || row >= frame.Height {
		frame.t.Errorf("Row(%d) outside a frame %d high", row, frame.Height)
		return make([]uint8, frame.Width)
	}
	line := make([]uint8, frame.Width)
	copy(line, frame.Pix[row*frame.Width:(row+1)*frame.Width])
	return line
}

// fill sets the red value of every pixel in the rectangle of columns
// [left, right) and rows [top, bottom).
func (frame *pixelFrame) fill(left, top, right, bottom int, red uint8) {
	for row := top; row < bottom; row++ {
		for column := left; column < right; column++ {
			frame.Pix[row*frame.Width+column] = red
		}
	}
}

// logicalFrame loads a screenshot and scales it to LogicalSize, each logical
// pixel the average of the screenshot pixels behind it.
func logicalFrame(t testing.TB, file string) *pixelFrame {
	t.Helper()
	return downscale(t, loadRed(t, file))
}

// downscale scales a screenshot to LogicalSize, each logical pixel the
// average of the screenshot pixels behind it.
func downscale(t testing.TB, screenshot redFrame) *pixelFrame {
	t.Helper()
	width, height := LogicalSize(screenshot.Width, screenshot.Height)
	frame := newPixelFrame(t, width, height)
	for row := 0; row < height; row++ {
		top, bottom := row*screenshot.Height/height, (row+1)*screenshot.Height/height
		for column := 0; column < width; column++ {
			left, right := column*screenshot.Width/width, (column+1)*screenshot.Width/width
			var sum, count int
			for sourceRow := top; sourceRow < bottom; sourceRow++ {
				for sourceColumn := left; sourceColumn < right; sourceColumn++ {
					sum += int(screenshot.At(sourceColumn, sourceRow))
					count++
				}
			}
			if count > 0 {
				frame.Pix[row*width+column] = uint8(sum / count)
			}
		}
	}
	return frame
}

func TestLoadingMatchesDiabloRunOnEveryScreenshot(t *testing.T) {
	for _, screenshot := range screenshots {
		t.Run(screenshot.file, func(t *testing.T) {
			frame := logicalFrame(t, screenshot.file)
			if got := Loading(frame); got != screenshot.loading {
				t.Errorf("Loading = %v, want %v", got, screenshot.loading)
			}
		})
	}
}

// A Check stays cheap (ADR-0001): Loading reads a handful of lines, never
// the whole frame, and nothing outside it: the middle column and row, and
// the lines through its four probes.
func TestLoadingReadsOnlyAFewLines(t *testing.T) {
	const maxColumns, maxRows = 5, 5
	for _, screenshot := range screenshots {
		t.Run(screenshot.file, func(t *testing.T) {
			frame := logicalFrame(t, screenshot.file)
			if got := Loading(frame); got != screenshot.loading {
				t.Errorf("Loading = %v, want %v", got, screenshot.loading)
			}
			if len(frame.columns) > maxColumns {
				t.Errorf("read %d columns, want at most %d", len(frame.columns), maxColumns)
			}
			if len(frame.rows) > maxRows {
				t.Errorf("read %d rows, want at most %d", len(frame.rows), maxRows)
			}
		})
	}
}

// A window capture can include a light title bar above the game; the
// Loading Screen below it is still found.
func TestLoadingSkipsALightTitleBar(t *testing.T) {
	const titleBar = 6
	for _, file := range []string{"1280x720-door.png", "1280x720-legacy.png", "1280x720-logo.png"} {
		t.Run(file, func(t *testing.T) {
			game := logicalFrame(t, file)
			frame := newPixelFrame(t, game.Width, game.Height+titleBar)
			frame.fill(0, 0, frame.Width, titleBar, 230)
			copy(frame.Pix[titleBar*frame.Width:], game.Pix)
			if !Loading(frame) {
				t.Error("Loading = false under a light title bar, want true")
			}
		})
	}
}

// Synthetic 160x90 frames: a bright box on black, sized by its share of the
// frame's height (centre box) or of its width and height (logo). Each case
// changes one measure of a box that is a Loading Screen.
func TestLoadingMeasuresTheDarkMargins(t *testing.T) {
	const width, height = 160, 90
	tests := []struct {
		name                     string
		left, top, right, bottom int // bright box: columns [left, right), rows [top, bottom)
		loading                  bool
	}{
		// Centre box: top and bottom margins 0.3 of the height.
		{"centre box at the current ratio 0.7375", 47, 27, 114, 63, true},
		{"centre box at the legacy ratio 0.425", 58, 27, 97, 63, true},
		{"centre box between the two ratios", 54, 27, 107, 63, false},
		{"centre box wider than the current ratio", 30, 27, 131, 63, false},
		{"centre box narrower than the legacy ratio", 58, 27, 81, 63, false},
		{"centre box with a thin top margin", 47, 10, 114, 63, false},
		{"centre box with a thin bottom margin", 47, 27, 114, 85, false},
		// Logo: dark margins 0.82 above, 0.1 below, 0.9 left, 0.045 right.
		{"logo in the bottom-right corner", 144, 74, 153, 82, true},
		{"logo too far left", 120, 74, 129, 82, false},
		{"logo too high", 144, 50, 153, 58, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			frame := newPixelFrame(t, width, height)
			frame.fill(tc.left, tc.top, tc.right, tc.bottom, 255)
			if got := Loading(frame); got != tc.loading {
				t.Errorf("Loading = %v, want %v", got, tc.loading)
			}
		})
	}
}

// A pixel counts as dark up to red 20 and as bright above it.
func TestLoadingTreatsRedAbove20AsBright(t *testing.T) {
	tests := []struct {
		name       string
		background uint8
		loading    bool
	}{
		{"background red 20 is dark", 20, true},
		{"background red 21 is bright", 21, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			frame := newPixelFrame(t, 160, 90)
			frame.fill(0, 0, 160, 90, tc.background)
			frame.fill(47, 27, 114, 63, 255)
			if got := Loading(frame); got != tc.loading {
				t.Errorf("Loading = %v, want %v", got, tc.loading)
			}
		})
	}
}

// Frames with no Loading Screen, down to a single pixel, are answered
// without reading outside the frame or panicking. An empty frame (a
// minimised or just-closed Game Window) is answered without reading a line.
func TestLoadingIsFalseWithoutALoadingScreen(t *testing.T) {
	tests := []struct {
		name          string
		width, height int
		red           uint8
		readsNoLine   bool
	}{
		{"black", 160, 90, 0, false},
		{"white", 160, 90, 255, false},
		{"grey", 160, 90, 128, false},
		{"black portrait", 90, 160, 0, false},
		{"one black pixel", 1, 1, 0, false},
		{"one white pixel", 1, 1, 255, false},
		{"black line", 160, 1, 0, false},
		{"white column", 1, 160, 255, false},
		{"empty 0x0", 0, 0, 0, true},
		{"empty 0x90", 0, 90, 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			frame := newPixelFrame(t, tc.width, tc.height)
			frame.fill(0, 0, tc.width, tc.height, tc.red)
			if Loading(frame) {
				t.Error("Loading = true, want false")
			}
			if tc.readsNoLine && (len(frame.columns) > 0 || len(frame.rows) > 0) {
				t.Errorf("read %d columns and %d rows of an empty frame, want none",
					len(frame.columns), len(frame.rows))
			}
		})
	}
}

func TestLogicalSizeFitsTheWindowInto160x160(t *testing.T) {
	tests := []struct {
		windowWidth, windowHeight int
		width, height             int
	}{
		{1280, 720, 160, 90},
		{1920, 1080, 160, 90},
		{2560, 1440, 160, 90},
		{2560, 1080, 160, 68}, // 67.5 rounds up
		{800, 600, 160, 120},
		{1080, 1920, 90, 160},
		{1000, 1000, 160, 160},
		{1001, 1000, 160, 160}, // 159.84 rounds up
		{1000, 1, 160, 1},      // never 0
		{1, 1000, 1, 160},
		{0, 720, 0, 0}, // an empty window gives an empty frame
		{1280, 0, 0, 0},
		{-1, 720, 0, 0},
		{0, 0, 0, 0},
	}
	for _, tc := range tests {
		width, height := LogicalSize(tc.windowWidth, tc.windowHeight)
		if width != tc.width || height != tc.height {
			t.Errorf("LogicalSize(%d, %d) = %d, %d, want %d, %d",
				tc.windowWidth, tc.windowHeight, width, height, tc.width, tc.height)
		}
	}
	if MaxLogicalSize != 160 {
		t.Errorf("MaxLogicalSize = %d, want 160", MaxLogicalSize)
	}
}

// loading.go is a port of Diablo.run's client and keeps its MIT notice.
func TestLoadingKeepsTheDiabloRunNotice(t *testing.T) {
	source, err := os.ReadFile("loading.go")
	if err != nil {
		t.Fatal(err)
	}
	header, _, _ := strings.Cut(string(source), "\npackage detect")
	for _, want := range []string{"github.com/DiabloRun/diablorun-d2r-client", "MIT", "Copyright (c) Leede OÜ"} {
		if !strings.Contains(header, want) {
			t.Errorf("loading.go header lacks %q", want)
		}
	}
}

// detect is pure (go-practices A3): its non-test files import nothing that
// does I/O.
func TestDetectImportsNoIO(t *testing.T) {
	forbidden := []string{"os", "io/fs", "net", "os/exec", "syscall", "time", "log/slog", "image/png", "unsafe", "C"}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range parsed.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			for _, banned := range forbidden {
				if path == banned || strings.HasPrefix(path, banned+"/") {
					t.Errorf("%s imports %q", file, path)
				}
			}
		}
	}
}

func BenchmarkLoading(b *testing.B) {
	frame := logicalFrame(b, "2560x1440-4-tick-screen-space-door.png")
	b.ResetTimer()
	for range b.N {
		Loading(frame)
	}
}

// A title bar is at most titleBarPercent of the height; a bright scene deeper
// than that is scenery and is measured as part of the game area. The frame is
// 160x90 with a logo in the corner and a bright strip down the middle column
// to 40% of the height: with no title bar the logo is found, measured against
// the full height; taking the strip for a title bar would shift every margin.
func TestLoadingTakesABrightMiddleColumnDeeperThan20PercentAsScenery(t *testing.T) {
	const width, height = 160, 90
	frame := newPixelFrame(t, width, height)
	frame.fill(144, 74, 153, 82, 255)
	frame.fill(78, 0, 82, height*40/100, 255)
	if !Loading(frame) {
		t.Error("Loading = false with a bright middle column 40% deep, want true (no title bar)")
	}
}

// A title bar of exactly 20% of the height is still skipped; one row more is
// scenery. The game below is a centre box whose margins only fit the game
// area without the bar.
func TestLoadingSkipsATitleBarUpToTwentyPercent(t *testing.T) {
	const width, height = 160, 90
	tests := []struct {
		name              string
		titleBar          int
		boxTop, boxBottom int // rows of the box inside the game below the bar
		loading           bool
	}{
		{"title bar at 20%", 18, 22, 50, true},
		{"title bar just over 20%", 19, 21, 50, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			frame := newPixelFrame(t, width, height)
			frame.fill(0, 0, width, tc.titleBar, 230)
			frame.fill(53, tc.titleBar+tc.boxTop, 106, tc.titleBar+tc.boxBottom, 255)
			if got := Loading(frame); got != tc.loading {
				t.Errorf("Loading = %v, want %v", got, tc.loading)
			}
		})
	}
}
