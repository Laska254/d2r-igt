package detect

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"testing"
)

// fakeSource is a Source over a function of the pixel position. It records
// every batch and reports rectangles that are empty or outside the window.
// Batch number failFrom (1-based) and every later batch fail with err; mangle,
// when set, changes a good answer before it is returned.
type fakeSource struct {
	t             testing.TB
	width, height int
	red           func(column, row int) uint8
	batches       [][]image.Rectangle
	sizeCalls     int
	failFrom      int
	err           error
	mangle        func(lines [][]uint8) [][]uint8
}

func (source *fakeSource) Size() (int, int) {
	source.sizeCalls++
	return source.width, source.height
}

func (source *fakeSource) Rects(rects []image.Rectangle) ([][]uint8, error) {
	source.batches = append(source.batches, slices.Clone(rects))
	if source.failFrom > 0 && len(source.batches) >= source.failFrom {
		return nil, source.err
	}
	window := image.Rect(0, 0, source.width, source.height)
	lines := make([][]uint8, len(rects))
	for index, rect := range rects {
		if rect.Empty() || !rect.In(window) {
			source.t.Errorf("Rects asked for %v, outside the %dx%d window or empty", rect, source.width, source.height)
			lines[index] = make([]uint8, max(rect.Dx()*rect.Dy(), 0))
			continue
		}
		line := make([]uint8, 0, rect.Dx()*rect.Dy())
		for row := rect.Min.Y; row < rect.Max.Y; row++ {
			for column := rect.Min.X; column < rect.Max.X; column++ {
				line = append(line, source.red(column, row))
			}
		}
		lines[index] = line
	}
	if source.mangle != nil {
		lines = source.mangle(lines)
	}
	return lines, nil
}

// pixelsAsked returns how many pixels all batches asked for.
func (source *fakeSource) pixelsAsked() int {
	total := 0
	for _, batch := range source.batches {
		for _, rect := range batch {
			total += rect.Dx() * rect.Dy()
		}
	}
	return total
}

// screenshotSource serves a test screenshot as the Game Window.
func screenshotSource(t testing.TB, file string) *fakeSource {
	t.Helper()
	screenshot := loadRed(t, file)
	return &fakeSource{t: t, width: screenshot.Width, height: screenshot.Height, red: screenshot.At}
}

// Steps 1, 2 and 3 give Diablo.run's answer on every screenshot. Step 4 is
// known to fail 1280x720-legacy.png (it answers playing on that Loading
// Screen; steps 5 and 6 pass again), so no step above 3 is tested or used.
func TestSampledFrameMatchesDiabloRunAtSteps1To3(t *testing.T) {
	for _, screenshot := range screenshots {
		pixels := loadRed(t, screenshot.file)
		for _, step := range []int{1, 2, 3} {
			t.Run(fmt.Sprintf("%s/step %d", screenshot.file, step), func(t *testing.T) {
				source := &fakeSource{t: t, width: pixels.Width, height: pixels.Height, red: pixels.At}
				frame := NewSampledFrame(source, step)
				wantWidth, wantHeight := LogicalSize(source.width, source.height)
				if width, height := frame.Size(); width != wantWidth || height != wantHeight {
					t.Errorf("Size = %d, %d, want %d, %d", width, height, wantWidth, wantHeight)
				}
				if got := isLoading(frame); got != screenshot.loading {
					t.Errorf("Loading = %v, want %v", got, screenshot.loading)
				}
				if err := frame.Err(); err != nil {
					t.Errorf("Err = %v, want nil", err)
				}
			})
		}
	}
}

// A Check is at most two round trips (ADR-0001): the middle column and the
// middle row, which find the title bar and any Wine border, then every other
// line in one batch. It never comes near a whole frame.
func TestSampledCheckMakesAtMostTwoBatches(t *testing.T) {
	for _, screenshot := range screenshots {
		pixels := loadRed(t, screenshot.file)
		for _, step := range []int{1, 2, 3} {
			t.Run(fmt.Sprintf("%s/step %d", screenshot.file, step), func(t *testing.T) {
				source := &fakeSource{t: t, width: pixels.Width, height: pixels.Height, red: pixels.At}
				if got := isLoading(NewSampledFrame(source, step)); got != screenshot.loading {
					t.Errorf("Loading = %v, want %v", got, screenshot.loading)
				}
				checkCheckBatches(t, source)
			})
		}
	}
}

// checkCheckBatches checks the batches of one Check: one or two, the first
// holding the middle logical column and the middle logical row, and a sixth
// of the window at most in all.
func checkCheckBatches(t *testing.T, source *fakeSource) {
	t.Helper()
	if batches := len(source.batches); batches < 1 || batches > 2 {
		t.Errorf("Check made %d batches, want 1 or 2", batches)
	}
	if pixels, whole := source.pixelsAsked(), source.width*source.height; pixels > whole/6 {
		t.Errorf("Check asked for %d pixels, want at most a sixth of the %d in the window", pixels, whole)
	}
	if len(source.batches) == 0 {
		return
	}
	width, height := LogicalSize(source.width, source.height)
	columnStart, columnEnd := block(width/2, source.width, width)
	rowStart, rowEnd := block(height/2, source.height, height)
	var middleColumn, middleRow bool
	for _, rect := range source.batches[0] {
		if rect.Dx() == 1 && rect.Dy() == source.height && rect.Min.X >= columnStart && rect.Min.X < columnEnd {
			middleColumn = true
		}
		if rect.Dy() == 1 && rect.Dx() == source.width && rect.Min.Y >= rowStart && rect.Min.Y < rowEnd {
			middleRow = true
		}
	}
	if !middleColumn || !middleRow {
		t.Errorf("first batch %v reads the middle column: %v, the middle row: %v; want both", source.batches[0], middleColumn, middleRow)
	}
}

// At step 1 a SampledFrame is the full area-average downscale: every line
// equals the one logicalFrame computes from the whole screenshot.
func TestSampledFrameAtStep1IsTheAreaAverage(t *testing.T) {
	const file = "1280x720-legacy.png"
	want := logicalFrame(t, file)
	frame := NewSampledFrame(screenshotSource(t, file), 1)
	for column := range want.Width {
		if got := frame.Column(column); !slices.Equal(got, want.Column(column)) {
			t.Fatalf("Column(%d) = %v, want %v", column, got, want.Column(column))
		}
	}
	for row := range want.Height {
		if got := frame.Row(row); !slices.Equal(got, want.Row(row)) {
			t.Fatalf("Row(%d) = %v, want %v", row, got, want.Row(row))
		}
	}
}

// sampleTests are windows whose logical pixels cover blocks of uneven size
// (1000/160 = 6.25 source lines), at steps up to wider than a block.
var sampleTests = []struct {
	width, height, step int
}{
	{1000, 600, 1}, {1000, 600, 2}, {1000, 600, 3}, {1000, 600, 4}, {1000, 600, 8},
	{600, 1000, 2}, // portrait
	{1280, 720, 2},
}

// One logical line reads every step-th source line of its block: whole
// 1-pixel lines, inside the block, step apart, ceil(block/step) of them and
// at least one.
func TestSampledFrameReadsEveryStepthLineOfEachBlock(t *testing.T) {
	for _, tc := range sampleTests {
		t.Run(fmt.Sprintf("%dx%d/step %d", tc.width, tc.height, tc.step), func(t *testing.T) {
			source := &fakeSource{t: t, width: tc.width, height: tc.height, red: func(int, int) uint8 { return 0 }}
			frame := NewSampledFrame(source, tc.step)
			width, height := LogicalSize(tc.width, tc.height)
			for column := range width {
				before := len(source.batches)
				frame.Prefetch([]int{column}, nil)
				if len(source.batches) != before+1 {
					t.Fatalf("Prefetch of column %d made %d batches, want 1", column, len(source.batches)-before)
				}
				var lines []int
				for _, rect := range source.batches[before] {
					if rect.Dx() != 1 || rect.Min.Y != 0 || rect.Max.Y != tc.height {
						t.Fatalf("column %d asked for %v, want a whole source column", column, rect)
					}
					lines = append(lines, rect.Min.X)
				}
				checkSamples(t, "column", column, lines, column*tc.width/width, (column+1)*tc.width/width, tc.step)
			}
			for row := range height {
				before := len(source.batches)
				frame.Prefetch(nil, []int{row})
				if len(source.batches) != before+1 {
					t.Fatalf("Prefetch of row %d made %d batches, want 1", row, len(source.batches)-before)
				}
				var lines []int
				for _, rect := range source.batches[before] {
					if rect.Dy() != 1 || rect.Min.X != 0 || rect.Max.X != tc.width {
						t.Fatalf("row %d asked for %v, want a whole source row", row, rect)
					}
					lines = append(lines, rect.Min.Y)
				}
				checkSamples(t, "row", row, lines, row*tc.height/height, (row+1)*tc.height/height, tc.step)
			}
		})
	}
}

// checkSamples checks the source lines read for one logical line whose
// block is [start, end).
func checkSamples(t *testing.T, kind string, index int, lines []int, start, end, step int) {
	t.Helper()
	block := end - start
	if want := (block + step - 1) / step; len(lines) != want {
		t.Fatalf("%s %d read %d source lines %v of block [%d, %d), want %d", kind, index, len(lines), lines, start, end, want)
	}
	slices.Sort(lines)
	if lines[0] < start || lines[len(lines)-1] >= end {
		t.Fatalf("%s %d read source lines %v, want them inside [%d, %d)", kind, index, lines, start, end)
	}
	for at := 1; at < len(lines); at++ {
		if lines[at]-lines[at-1] != step {
			t.Fatalf("%s %d read source lines %v, want them %d apart", kind, index, lines, step)
		}
	}
}

// Each value of a logical line is the average of the source lines it read,
// rounded down. The source varies only across the line, so which pixels
// along it are read does not change the average.
func TestSampledFrameAveragesTheLinesItReads(t *testing.T) {
	across := func(position int) uint8 { return uint8(position * 37 % 256) }
	for _, tc := range sampleTests {
		t.Run(fmt.Sprintf("%dx%d/step %d", tc.width, tc.height, tc.step), func(t *testing.T) {
			width, height := LogicalSize(tc.width, tc.height)

			columns := &fakeSource{t: t, width: tc.width, height: tc.height,
				red: func(column, _ int) uint8 { return across(column) }}
			frame := NewSampledFrame(columns, tc.step)
			for column := range width {
				got := frame.Column(column)
				if len(columns.batches) == 0 {
					t.Fatalf("Column(%d) asked the source for nothing", column)
				}
				want := averageAcross(columns.batches[len(columns.batches)-1], across, true)
				if len(got) != height {
					t.Fatalf("len(Column(%d)) = %d, want %d", column, len(got), height)
				}
				for row, red := range got {
					if red != want {
						t.Fatalf("Column(%d)[%d] = %d, want %d", column, row, red, want)
					}
				}
			}

			rows := &fakeSource{t: t, width: tc.width, height: tc.height,
				red: func(_, row int) uint8 { return across(row) }}
			frame = NewSampledFrame(rows, tc.step)
			for row := range height {
				got := frame.Row(row)
				if len(rows.batches) == 0 {
					t.Fatalf("Row(%d) asked the source for nothing", row)
				}
				want := averageAcross(rows.batches[len(rows.batches)-1], across, false)
				if len(got) != width {
					t.Fatalf("len(Row(%d)) = %d, want %d", row, len(got), width)
				}
				for column, red := range got {
					if red != want {
						t.Fatalf("Row(%d)[%d] = %d, want %d", row, column, red, want)
					}
				}
			}
		})
	}
}

// averageAcross returns the rounded-down average of red over the source
// lines in batch: their columns when columns is true, else their rows.
func averageAcross(batch []image.Rectangle, red func(int) uint8, columns bool) uint8 {
	if len(batch) == 0 {
		return 0
	}
	sum := 0
	for _, rect := range batch {
		position := rect.Min.Y
		if columns {
			position = rect.Min.X
		}
		sum += int(red(position))
	}
	return uint8(sum / len(batch))
}

// Prefetch asks for every new line in one batch; reading those lines then
// costs nothing, and lines already fetched, repeated or outside the frame
// are not asked for again.
func TestSampledFramePrefetchFetchesInOneBatch(t *testing.T) {
	source := &fakeSource{t: t, width: 1280, height: 720, red: func(column, row int) uint8 { return uint8(column + row) }}
	frame := NewSampledFrame(source, 2)

	frame.Prefetch([]int{3, 50, 159, 50}, []int{0, 45, 89, 45})
	if len(source.batches) != 1 {
		t.Fatalf("Prefetch made %d batches, want 1", len(source.batches))
	}
	// 8 source lines per logical line at 1280x720, every 2nd read: 4 each,
	// for 3 distinct columns and 3 distinct rows.
	if got := len(source.batches[0]); got != 6*4 {
		t.Errorf("Prefetch asked for %d source lines, want %d", got, 6*4)
	}
	for _, column := range []int{3, 50, 159} {
		if got := len(frame.Column(column)); got != 90 {
			t.Errorf("len(Column(%d)) = %d, want 90", column, got)
		}
	}
	for _, row := range []int{0, 45, 89} {
		if got := len(frame.Row(row)); got != 160 {
			t.Errorf("len(Row(%d)) = %d, want 160", row, got)
		}
	}
	frame.Prefetch([]int{3, 159, -1, 160}, []int{89, -1, 90})
	frame.Prefetch(nil, nil)
	if len(source.batches) != 1 {
		t.Errorf("reading and re-prefetching fetched lines made %d batches in all, want 1", len(source.batches))
	}

	frame.Column(7)
	if len(source.batches) != 2 {
		t.Errorf("Column of a new line made %d batches in all, want 2", len(source.batches))
	}
	frame.Row(10)
	if len(source.batches) != 3 {
		t.Errorf("Row of a new line made %d batches in all, want 3", len(source.batches))
	}
	if err := frame.Err(); err != nil {
		t.Errorf("Err = %v, want nil", err)
	}
}

// A line outside the frame reads as black, with the frame's length, and is
// never asked of the source.
func TestSampledFrameReadsLinesOutsideAsBlack(t *testing.T) {
	source := &fakeSource{t: t, width: 1280, height: 720, red: func(int, int) uint8 { return 255 }}
	frame := NewSampledFrame(source, 2)
	for _, column := range []int{-1, 160, 1000} {
		if got := frame.Column(column); len(got) != 90 || slices.ContainsFunc(got, func(red uint8) bool { return red != 0 }) {
			t.Errorf("Column(%d) = %v, want 90 black values", column, got)
		}
	}
	for _, row := range []int{-1, 90, 1000} {
		if got := frame.Row(row); len(got) != 160 || slices.ContainsFunc(got, func(red uint8) bool { return red != 0 }) {
			t.Errorf("Row(%d) = %v, want 160 black values", row, got)
		}
	}
	if len(source.batches) != 0 {
		t.Errorf("lines outside the frame made %d batches, want 0", len(source.batches))
	}
}

// A step below 1 counts as 1: every source line is read.
func TestSampledFrameStepBelowOneCountsAsOne(t *testing.T) {
	red := func(column, row int) uint8 { return uint8(column*7 + row*3) }
	reference := &fakeSource{t: t, width: 1280, height: 720, red: red}
	want := NewSampledFrame(reference, 1)
	for _, step := range []int{0, -3} {
		t.Run(fmt.Sprintf("step %d", step), func(t *testing.T) {
			source := &fakeSource{t: t, width: 1280, height: 720, red: red}
			frame := NewSampledFrame(source, step)
			if got := frame.Column(10); len(got) == 0 || !slices.Equal(got, want.Column(10)) {
				t.Errorf("Column(10) = %v, want %v", got, want.Column(10))
			}
			if got := frame.Row(20); len(got) == 0 || !slices.Equal(got, want.Row(20)) {
				t.Errorf("Row(20) = %v, want %v", got, want.Row(20))
			}
			if len(source.batches) == 0 {
				t.Fatal("Column(10) asked the source for nothing")
			}
			if got, wantLines := len(source.batches[0]), 8; got != wantLines {
				t.Errorf("Column(10) asked for %d source lines, want all %d", got, wantLines)
			}
		})
	}
}

// The frame reads the window's size once, when it is made: one Check sees
// one size even if the Game Window is resized meanwhile. An empty window (a
// minimised or just-closed Game Window) gives an empty frame and a Check that
// asks the source for nothing.
func TestSampledFrameSizeIsTheLogicalSizeOfTheSource(t *testing.T) {
	tests := []struct {
		width, height               int
		logicalWidth, logicalHeight int
	}{
		{1280, 720, 160, 90},
		{2560, 1080, 160, 68},
		{1080, 1920, 90, 160},
		{1000, 1000, 160, 160},
		{0, 0, 0, 0},
		{0, 720, 0, 0},
	}
	for _, tc := range tests {
		t.Run(fmt.Sprintf("%dx%d", tc.width, tc.height), func(t *testing.T) {
			source := &fakeSource{t: t, width: tc.width, height: tc.height, red: func(int, int) uint8 { return 0 }}
			frame := NewSampledFrame(source, 2)
			source.width, source.height = 640, 360
			if width, height := frame.Size(); width != tc.logicalWidth || height != tc.logicalHeight {
				t.Errorf("Size = %d, %d, want %d, %d", width, height, tc.logicalWidth, tc.logicalHeight)
			}
			if source.sizeCalls != 1 {
				t.Errorf("source Size called %d times, want once", source.sizeCalls)
			}
			if tc.logicalWidth == 0 {
				if isLoading(frame) {
					t.Error("Loading = true on an empty window, want false")
				}
				if len(source.batches) != 0 || frame.Err() != nil {
					t.Errorf("empty window: %d batches, Err = %v, want 0 and nil", len(source.batches), frame.Err())
				}
			}
		})
	}
}

var errSourceGone = errors.New("game window gone")

// A source that fails, or answers with the wrong shape, turns into Err(),
// never into a silent "playing": the caller sees the Check failed. The
// failed lines read as black with the frame's length, and nothing panics.
func TestSampledFrameTurnsAFailingSourceIntoErr(t *testing.T) {
	tests := []struct {
		name     string
		failFrom int
		mangle   func(lines [][]uint8) [][]uint8
		wrapped  bool // Err wraps errSourceGone
	}{
		{"first batch fails", 1, nil, true},
		{"second batch fails", 2, nil, true},
		{"fewer lines than asked", 0, func(lines [][]uint8) [][]uint8 { return lines[:len(lines)-1] }, false},
		{"more lines than asked", 0, func(lines [][]uint8) [][]uint8 { return append(lines, []uint8{1}) }, false},
		{"a line too short", 0, func(lines [][]uint8) [][]uint8 { lines[0] = lines[0][:len(lines[0])-1]; return lines }, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			source := screenshotSource(t, "1280x720-door.png")
			source.failFrom, source.err, source.mangle = tc.failFrom, errSourceGone, tc.mangle
			frame := NewSampledFrame(source, 2)
			isLoading(frame)
			err := frame.Err()
			if err == nil {
				t.Fatal("Err = nil after a failing source, want an error")
			}
			if tc.wrapped && !errors.Is(err, errSourceGone) {
				t.Errorf("Err = %v, want it to wrap %v", err, errSourceGone)
			}
			if len(source.batches) == 0 {
				t.Error("the source was never asked")
			}
		})
	}
}

// Lines that failed to load read as black with the frame's length; Err
// keeps the first error even after later batches fail differently or
// succeed.
func TestSampledFrameKeepsTheFirstError(t *testing.T) {
	errLater := errors.New("later error")
	source := &fakeSource{t: t, width: 1280, height: 720, red: func(int, int) uint8 { return 255 },
		failFrom: 1, err: errSourceGone}
	frame := NewSampledFrame(source, 2)

	if got := frame.Column(0); len(got) != 90 || slices.ContainsFunc(got, func(red uint8) bool { return red != 0 }) {
		t.Errorf("Column(0) of a failed batch = %v, want 90 black values", got)
	}
	source.err = errLater
	if got := frame.Row(0); len(got) != 160 || slices.ContainsFunc(got, func(red uint8) bool { return red != 0 }) {
		t.Errorf("Row(0) of a failed batch = %v, want 160 black values", got)
	}
	source.failFrom = 0
	if got := frame.Row(1); len(got) != 160 || got[0] != 255 {
		t.Errorf("Row(1) after the source recovered = %v, want 160 values of 255", got)
	}
	if err := frame.Err(); !errors.Is(err, errSourceGone) {
		t.Errorf("Err = %v, want the first error %v", err, errSourceGone)
	}
}

// prefetchFrame is a pixelFrame that can prefetch. It records the Prefetch
// calls and every line read before and after the first one.
type prefetchFrame struct {
	*pixelFrame
	prefetches                        int
	calls                             []prefetchCall
	prefetchedColumns, prefetchedRows map[int]bool
	readsBeforePrefetch               int
	unprefetchedAfterward             []string
}

// prefetchCall is the lines of one Prefetch call.
type prefetchCall struct {
	columns, rows []int
}

func newPrefetchFrame(frame *pixelFrame) *prefetchFrame {
	return &prefetchFrame{pixelFrame: frame, prefetchedColumns: map[int]bool{}, prefetchedRows: map[int]bool{}}
}

func (frame *prefetchFrame) Prefetch(columns, rows []int) {
	frame.prefetches++
	frame.calls = append(frame.calls, prefetchCall{columns: slices.Clone(columns), rows: slices.Clone(rows)})
	for _, column := range columns {
		if column < 0 || column >= frame.Width {
			frame.t.Errorf("Prefetch of column %d outside a frame %d wide", column, frame.Width)
		}
		frame.prefetchedColumns[column] = true
	}
	for _, row := range rows {
		if row < 0 || row >= frame.Height {
			frame.t.Errorf("Prefetch of row %d outside a frame %d high", row, frame.Height)
		}
		frame.prefetchedRows[row] = true
	}
}

func (frame *prefetchFrame) Column(column int) []uint8 {
	frame.read(fmt.Sprintf("column %d", column), frame.prefetchedColumns[column])
	return frame.pixelFrame.Column(column)
}

func (frame *prefetchFrame) Row(row int) []uint8 {
	frame.read(fmt.Sprintf("row %d", row), frame.prefetchedRows[row])
	return frame.pixelFrame.Row(row)
}

func (frame *prefetchFrame) read(line string, prefetched bool) {
	switch {
	case frame.prefetches == 0:
		frame.readsBeforePrefetch++
	case !prefetched:
		frame.unprefetchedAfterward = append(frame.unprefetchedAfterward, line)
	}
}

// Loading prefetches every line it reads, in at most two calls, so a
// SampledFrame needs at most two batches: the first call holds the middle
// column and the middle row (title bar and Wine border), the second the
// lines through the probes. Plain and Wine-framed screenshots alike.
func TestLoadingPrefetchesTheLinesItReads(t *testing.T) {
	for _, screenshot := range screenshots {
		for _, framed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/framed %v", screenshot.file, framed), func(t *testing.T) {
				pixels := loadRed(t, screenshot.file)
				if framed {
					pixels = wineFramed(pixels)
				}
				frame := newPrefetchFrame(downscale(t, pixels))
				if got := isLoading(frame); got != screenshot.loading {
					t.Errorf("Loading = %v, want %v", got, screenshot.loading)
				}
				if frame.prefetches < 1 || frame.prefetches > 2 {
					t.Errorf("Prefetch called %d times, want once or twice", frame.prefetches)
				}
				if frame.readsBeforePrefetch > 0 {
					t.Errorf("read %d lines before the first Prefetch, want none", frame.readsBeforePrefetch)
				}
				if len(frame.calls) > 0 {
					first := frame.calls[0]
					if !slices.Contains(first.columns, frame.Width/2) || !slices.Contains(first.rows, frame.Height/2) {
						t.Errorf("first Prefetch(%v, %v), want it to hold column %d and row %d",
							first.columns, first.rows, frame.Width/2, frame.Height/2)
					}
				}
				if len(frame.unprefetchedAfterward) > 0 {
					t.Errorf("read lines that were not prefetched: %v", frame.unprefetchedAfterward)
				}
			})
		}
	}
}

// BenchmarkSampledCheck is one Check at each step on a 2560x1440 Loading
// Screen, the source served from memory (F7).
func BenchmarkSampledCheck(b *testing.B) {
	for _, step := range []int{1, 2, 3} {
		b.Run(fmt.Sprintf("step %d", step), func(b *testing.B) {
			source := screenshotSource(b, "2560x1440-4-tick-screen-space-door.png")
			b.ResetTimer()
			for range b.N {
				source.batches = source.batches[:0]
				isLoading(NewSampledFrame(source, step))
			}
		})
	}
}
