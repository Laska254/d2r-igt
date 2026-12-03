package detect

import (
	"fmt"
	"go/parser"
	"go/token"
	"image"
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
			if got := isLoading(frame); got != screenshot.loading {
				t.Errorf("Loading = %v, want %v", got, screenshot.loading)
			}
		})
	}
}

// A Check stays cheap (ADR-0001): Loading reads a handful of lines, never
// the whole frame, and nothing outside it: the middle column and row, the
// five centre probes' lines and the two logo probes' lines (8 columns and 8
// rows at most), and since #36 the dark lines outside the centre box: at most
// 4 more columns and 4 more rows, 12 and 12 in all. The sixth-of-the-window
// pixel budget of checkCheckBatches is unchanged.
func TestLoadingReadsOnlyAFewLines(t *testing.T) {
	const maxColumns, maxRows = 12, 12
	for _, screenshot := range screenshots {
		t.Run(screenshot.file, func(t *testing.T) {
			frame := logicalFrame(t, screenshot.file)
			if got := isLoading(frame); got != screenshot.loading {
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
			if !isLoading(frame) {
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
			if got := isLoading(frame); got != tc.loading {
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
			if got := isLoading(frame); got != tc.loading {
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
			if isLoading(frame) {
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
		isLoading(frame)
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
	if !isLoading(frame) {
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
			if got := isLoading(frame); got != tc.loading {
				t.Errorf("Loading = %v, want %v", got, tc.loading)
			}
		})
	}
}

// probeColumns and probeRows are the frame columns and rows of the centre
// probes in a 160x90 frame without a border or title bar.
func probeColumns() (lines [5]int) {
	area := gameArea{width: 160, height: 90}
	for index, thousandths := range centreProbes {
		lines[index] = area.column(thousandths)
	}
	return lines
}

func probeRows() (lines [5]int) {
	area := gameArea{width: 160, height: 90}
	for index, thousandths := range centreProbes {
		lines[index] = area.row(thousandths)
	}
	return lines
}

// A centre box needs at least 3 of the 5 columns and 3 of the 5 rows to find
// it. A lit pixel near the top of a probe column (or the left of a probe row)
// makes that line find no box. Knocking out the first or the last n lines
// leaves 5-n: 3 are enough, 2 are not.
func TestLoadingNeedsAtLeastThreeCentreColumnsAndRows(t *testing.T) {
	tests := []struct {
		name         string
		columns      bool // knock out columns, else rows
		count        int
		fromTheStart bool
		loading      bool
	}{
		{"no line knocked out", true, 0, true, true},
		{"2 columns knocked out from the start", true, 2, true, true},
		{"2 columns knocked out from the end", true, 2, false, true},
		{"3 columns knocked out from the start", true, 3, true, false},
		{"3 columns knocked out from the end", true, 3, false, false},
		{"2 rows knocked out from the start", false, 2, true, true},
		{"2 rows knocked out from the end", false, 2, false, true},
		{"3 rows knocked out from the start", false, 3, true, false},
		{"3 rows knocked out from the end", false, 3, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			frame := newPixelFrame(t, 160, 90)
			frame.fill(47, 27, 114, 63, 255)
			lines := probeRows()
			if tc.columns {
				lines = probeColumns()
			}
			chosen := lines[:tc.count]
			if !tc.fromTheStart {
				chosen = lines[len(lines)-tc.count:]
			}
			for _, line := range chosen {
				if tc.columns {
					frame.fill(line, 5, line+1, 6, 255)
				} else {
					frame.fill(5, line, 6, line+1, 255)
				}
			}
			if got := isLoading(frame); got != tc.loading {
				t.Errorf("Loading = %v, want %v", got, tc.loading)
			}
		})
	}
}

// A thin cross of lit lines through the middle fits the box on one column and
// one row only: a gold frame around a dark interior centred on black is not a
// Loading Screen. Painted as a real box it is one.
func TestLoadingIsFalseWhenOnlyOneColumnAndOneRowFitTheBox(t *testing.T) {
	frame := newPixelFrame(t, 160, 90)
	frame.fill(80, 27, 81, 63, 255)  // one column, the box's height
	frame.fill(47, 45, 114, 46, 255) // one row, the box's width
	if isLoading(frame) {
		t.Error("Loading = true for one fitting column and one fitting row, want false")
	}
}

// The margins the five columns find must agree with each other, and those the
// five rows find too: each frame's probes all find a box of their own, within
// the Diablo.run margins, but their top, bottom, left or right margins differ
// by a tenth of the height or more. With no spread the same frame is a
// Loading Screen.
func TestLoadingNeedsTheCentreBoxMarginsToAgree(t *testing.T) {
	columns, rows := probeColumns(), probeRows()
	// base box, then one-pixel-wide steps that grow it on one side, probe by
	// probe: step(i) pixels beyond the base on the probe line i.
	type build func(frame *pixelFrame, spread int)
	tests := []struct {
		name  string
		build build
	}{
		{"top margins", func(frame *pixelFrame, spread int) {
			frame.fill(47, 33, 114, 63, 255)
			for index, column := range columns {
				frame.fill(column, 33-spread*index/4, column+1, 33, 255)
			}
		}},
		{"bottom margins", func(frame *pixelFrame, spread int) {
			frame.fill(47, 27, 114, 58, 255)
			for index, column := range columns {
				frame.fill(column, 58, column+1, 58+spread*index/4, 255)
			}
		}},
		{"left margins", func(frame *pixelFrame, spread int) {
			frame.fill(55, 27, 114, 63, 255)
			for index, row := range rows {
				frame.fill(55-spread*index/4, row, 55, row+1, 255)
			}
		}},
		{"right margins", func(frame *pixelFrame, spread int) {
			frame.fill(47, 27, 106, 63, 255)
			for index, row := range rows {
				frame.fill(106, row, 106+spread*index/4, row+1, 255)
			}
		}},
	}
	for _, tc := range tests {
		for _, spread := range []struct {
			pixels  int
			loading bool
		}{{0, true}, {2, true}, {4, false}, {8, false}, {12, false}} {
			t.Run(fmt.Sprintf("%s spread %d", tc.name, spread.pixels), func(t *testing.T) {
				frame := newPixelFrame(t, 160, 90)
				tc.build(frame, spread.pixels)
				if got := isLoading(frame); got != spread.loading {
					t.Errorf("Loading = %v, want %v", got, spread.loading)
				}
			})
		}
	}
}

// All the lines of a Check but the middle column and row come in one batch
// (ADR-0001): a Check on a Game Window of 1280x720 makes two round trips, and
// the five centre columns and rows are all fetched.
func TestSampledCheckFetchesTheFiveCentreColumnsAndRowsInTwoBatches(t *testing.T) {
	// The 160x90 box 47..114 x 27..63 at 8 source pixels per logical pixel.
	box := image.Rect(47*8, 27*8, 114*8, 63*8)
	for _, step := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("step %d", step), func(t *testing.T) {
			source := &fakeSource{t: t, width: 1280, height: 720, red: func(column, row int) uint8 {
				if image.Pt(column, row).In(box) {
					return 255
				}
				return 0
			}}
			if !isLoading(NewSampledFrame(source, step)) {
				t.Error("Loading = false, want true")
			}
			checkCheckBatches(t, source)
			asked := func(wantColumn bool, logical int) bool {
				for _, batch := range source.batches {
					for _, rect := range batch {
						if wantColumn && rect.Dy() == 720 && rect.Min.X/8 == logical {
							return true
						}
						if !wantColumn && rect.Dx() == 1280 && rect.Min.Y/8 == logical {
							return true
						}
					}
				}
				return false
			}
			for _, column := range probeColumns() {
				if !asked(true, column) {
					t.Errorf("column %d was not fetched", column)
				}
			}
			for _, row := range probeRows() {
				if !asked(false, row) {
					t.Errorf("row %d was not fetched", row)
				}
			}
		})
	}
}
