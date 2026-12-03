package detect

import (
	"fmt"
	"slices"
	"testing"
)

// Around the centre box a Loading Screen is black. The tests paint grey
// content next to the box and expect it not to be a Loading Screen.
//
// Geometry. On the 1280x720 door screenshot a logical pixel is 8x8 source
// pixels. The door's centre box lies in the logical columns 46..113 and rows
// 22..67. d2r-lrt-windows' test of the same name paints patches of 5x5
// pixels of the 160x90 frame (40x40 source pixels), one dark pixel away from
// the box: columns 40..44 and 115..119 on rows 42..46, columns 77..81 on rows
// 16..20 and 69..73.

// box is the centre box in logical pixels; right and bottom are the last
// column and row inside it.
type box struct{ left, top, right, bottom int }

var (
	// doorBox is the centre box of 1280x720-door.png.
	doorBox = box{left: 46, top: 22, right: 113, bottom: 67}
	// syntheticBox is the box of the 160x90 frames built with fill: the
	// columns 47..113 and the rows 27..62.
	syntheticBox = box{left: 47, top: 27, right: 113, bottom: 62}
)

// grey is a lit rectangle next to one side of the box: gap dark pixels from
// it, thickness pixels away from the box and in pixels along it, centred on
// the middle of the side, or on the column (above and below) or row (left and
// right) at when that is not 0.
type grey struct {
	side                   string
	gap, at, thickness, in int
}

// rect returns the logical pixels the rectangle covers: columns
// [left, right) and rows [top, bottom).
func (b box) rect(g grey) (left, top, right, bottom int) {
	centreColumn, centreRow := (b.left+b.right)/2, (b.top+b.bottom)/2
	if g.at != 0 && (g.side == "above" || g.side == "below") {
		centreColumn = g.at
	}
	if g.at != 0 && (g.side == "left" || g.side == "right") {
		centreRow = g.at
	}
	switch g.side {
	case "above":
		left, right = centreColumn-g.in/2, centreColumn-g.in/2+g.in
		bottom = b.top - g.gap
		top = bottom - g.thickness
	case "below":
		left, right = centreColumn-g.in/2, centreColumn-g.in/2+g.in
		top = b.bottom + 1 + g.gap
		bottom = top + g.thickness
	case "left":
		top, bottom = centreRow-g.in/2, centreRow-g.in/2+g.in
		right = b.left - g.gap
		left = right - g.thickness
	default:
		top, bottom = centreRow-g.in/2, centreRow-g.in/2+g.in
		left = b.right + 1 + g.gap
		right = left + g.thickness
	}
	return left, top, right, bottom
}

const (
	patchSize  = 5 // d2r-lrt-windows' patches: 5x5 pixels of the 160x90 frame
	patchRed   = 80
	patchScale = 8 // source pixels per logical pixel of the 1280x720 door
	// offCentreRows is how far from the middle of the box a patch at the left
	// or right lies.
	offCentreRows = 8
)

// betweenProbes are the columns of 5-wide patches above or below the box that
// lie between two of the five centre probe columns (67, 73, 80, 86 and 92 of
// 160): no probe column of the centre box crosses them.
var betweenProbes = []int{70, 76, 83, 89}

// patch returns the 5x5 patch of d2r-lrt-windows, one dark pixel from the box.
func patch(side string) grey {
	return grey{side: side, gap: 1, thickness: patchSize, in: patchSize}
}

var sides = []string{"above", "below", "left", "right"}

// offCentre returns the patches off the middle of a side, at the given gap:
// above and below, one in each space between two probe columns; left and
// right, one offCentreRows up and one down from the middle row.
func offCentre(b box, side string, gap int) []grey {
	var patches []grey
	if side == "above" || side == "below" {
		for _, column := range betweenProbes {
			patches = append(patches, grey{side: side, gap: gap, at: column, thickness: patchSize, in: patchSize})
		}
		return patches
	}
	middle := (b.top + b.bottom) / 2
	for _, row := range []int{middle - offCentreRows, middle + offCentreRows} {
		patches = append(patches, grey{side: side, gap: gap, at: row, thickness: patchSize, in: patchSize})
	}
	return patches
}

// bar returns a lit bar next to the box: 4 pixels thick, 41 along the top and
// bottom sides, 25 along the left and right ones.
func bar(side string) grey {
	g := grey{side: side, gap: 1, thickness: 4, in: 41}
	if side == "left" || side == "right" {
		g.in = 25
	}
	return g
}

// withGap returns g with the dark gap changed.
func withGap(g grey, gap int) grey {
	g.gap = gap
	return g
}

// greyCase is a named set of lit rectangles.
type greyCase struct {
	name  string
	greys []grey
}

// doorCases are the patterns painted on the door: every one is not a Loading
// Screen. "no patch" is the control and the only Loading Screen.
func doorCases() []greyCase {
	cases := []greyCase{}
	var all []grey
	for _, side := range sides {
		cases = append(cases, greyCase{side, []grey{patch(side)}})
		all = append(all, patch(side))
	}
	cases = append(cases, greyCase{"all four sides", all})
	for _, side := range sides {
		cases = append(cases,
			greyCase{side + " two pixels further out", []grey{withGap(patch(side), 2)}},
			greyCase{side + " wide bar", []grey{bar(side)}})
		for index, g := range offCentre(doorBox, side, 1) {
			cases = append(cases, greyCase{fmt.Sprintf("%s off centre %d", side, index), []grey{g}})
		}
	}
	return cases
}

// doorWithGrey returns the 1280x720 door screenshot with the grey rectangles
// painted, each logical pixel patchScale source pixels.
func doorWithGrey(t testing.TB, greys []grey) redFrame {
	t.Helper()
	door := loadRed(t, "1280x720-door.png")
	door.Pix = slices.Clone(door.Pix)
	for _, g := range greys {
		left, top, right, bottom := doorBox.rect(g)
		for row := top * patchScale; row < bottom*patchScale; row++ {
			for column := left * patchScale; column < right*patchScale; column++ {
				door.Pix[row*door.Width+column] = patchRed
			}
		}
	}
	return door
}

// checkAtEveryStep checks that Loading answers want for the Game Window at
// the area average and at steps 1 to 3, and that every Check is at most two
// batches and a sixth of the window.
func checkAtEveryStep(t *testing.T, window redFrame, want bool) {
	t.Helper()
	if got := isLoading(downscale(t, window)); got != want {
		t.Errorf("Loading at the area average = %v, want %v", got, want)
	}
	for _, step := range []int{1, 2, 3} {
		source := &fakeSource{t: t, width: window.Width, height: window.Height, red: window.At}
		if got := isLoading(NewSampledFrame(source, step)); got != want {
			t.Errorf("Loading at step %d = %v, want %v", step, got, want)
		}
		checkCheckBatches(t, source)
	}
}

// The test pattern lies where it is meant to: the door's box edges are at
// doorBox, and the pixels the patterns cover are dark without them.
func TestDoorBoxGeometryMatchesTheTestPatterns(t *testing.T) {
	door := downscale(t, loadRed(t, "1280x720-door.png"))
	middleColumn, middleRow := (doorBox.left+doorBox.right)/2, (doorBox.top+doorBox.bottom)/2
	at := func(column, row int) uint8 { return door.Pix[row*door.Width+column] }
	lit := []struct {
		name        string
		column, row int
	}{
		{"first box column", doorBox.left, middleRow},
		{"last box column", doorBox.right, middleRow},
		{"first box row", middleColumn, doorBox.top},
		{"last box row", middleColumn, doorBox.bottom},
	}
	for _, p := range lit {
		if at(p.column, p.row) <= darkThreshold {
			t.Errorf("%s (%d, %d) is dark, want it inside the box", p.name, p.column, p.row)
		}
	}
	dark := []struct {
		name        string
		column, row int
	}{
		{"column before the box", doorBox.left - 1, middleRow},
		{"column after the box", doorBox.right + 1, middleRow},
		{"row above the box", middleColumn, doorBox.top - 1},
		{"row below the box", middleColumn, doorBox.bottom + 1},
	}
	for _, p := range dark {
		if at(p.column, p.row) > darkThreshold {
			t.Errorf("%s (%d, %d) is lit, want it outside the box", p.name, p.column, p.row)
		}
	}
	for _, tc := range doorCases() {
		for _, g := range tc.greys {
			left, top, right, bottom := doorBox.rect(g)
			for row := top; row < bottom; row++ {
				for column := left; column < right; column++ {
					if at(column, row) > darkThreshold {
						t.Errorf("%s: (%d, %d) is lit without the grey, want dark", tc.name, column, row)
					}
				}
			}
		}
	}
}

// Content around the centre box is not a Loading Screen: around it the
// Loading Screen is black. d2r-lrt-windows' grey patches above, below, left
// and right of the door box, alone and all four, at the area average and at
// steps 1 to 3.
func TestLoadingIsFalseWithGreyPatchesOutsideTheDoorBox(t *testing.T) {
	t.Run("no patch", func(t *testing.T) {
		checkAtEveryStep(t, doorWithGrey(t, nil), true)
	})
	for _, tc := range doorCases()[:5] {
		t.Run(tc.name, func(t *testing.T) {
			checkAtEveryStep(t, doorWithGrey(t, tc.greys), false)
		})
	}
}

// A patch off the middle of its side, two pixels further out, or a wide bar
// along the box is lit content around the box all the same.
func TestLoadingIsFalseWithGreyOffCentreOrWideContentOutsideTheDoorBox(t *testing.T) {
	for _, tc := range doorCases()[5:] {
		t.Run(tc.name, func(t *testing.T) {
			checkAtEveryStep(t, doorWithGrey(t, tc.greys), false)
		})
	}
}

// The same patches around the door box in a Windowed Game Window with a
// Wine-drawn border and title bar.
func TestLoadingIsFalseWithGreyPatchesOutsideAWineFramedDoorBox(t *testing.T) {
	t.Run("no patch", func(t *testing.T) {
		checkAtEveryStep(t, wineFramed(doorWithGrey(t, nil)), true)
	})
	for _, tc := range doorCases()[:5] {
		t.Run(tc.name, func(t *testing.T) {
			checkAtEveryStep(t, wineFramed(doorWithGrey(t, tc.greys)), false)
		})
	}
}

// paint lights the grey rectangles of a 160x90 frame.
func paint(frame *pixelFrame, b box, red uint8, greys ...grey) {
	for _, g := range greys {
		left, top, right, bottom := b.rect(g)
		frame.fill(left, top, right, bottom, red)
	}
}

// syntheticFrame returns a 160x90 frame with only the box lit.
func syntheticFrame(t testing.TB) *pixelFrame {
	frame := newPixelFrame(t, 160, 90)
	frame.fill(syntheticBox.left, syntheticBox.top, syntheticBox.right+1, syntheticBox.bottom+1, 255)
	return frame
}

// A patch of 5x5 pixels one dark pixel from the box counts at red 21 and not
// at red 20: the same threshold as everywhere else. Above and below the patch
// lies between two probe columns, which the centre box's own lines cannot see.
func TestLoadingNeedsThePixelsAroundTheCentreBoxDark(t *testing.T) {
	for _, side := range sides {
		g := patch(side)
		if side == "above" || side == "below" {
			g.at = betweenProbes[1]
		}
		for _, red := range []uint8{20, 21, 80, 255} {
			t.Run(fmt.Sprintf("%s red %d", side, red), func(t *testing.T) {
				frame := syntheticFrame(t)
				paint(frame, syntheticBox, red, g)
				want := red <= darkThreshold
				if got := isLoading(frame); got != want {
					t.Errorf("Loading = %v, want %v", got, want)
				}
			})
		}
	}
}

// Where the patch lies next to the box does not matter: on each side, one or
// two dark pixels from the box, in the middle of the side and off it (above
// and below between each two probe columns; left and right 8 rows up and
// down).
func TestLoadingIsFalseWithAGreyPatchAnywhereAlongTheCentreBox(t *testing.T) {
	for _, side := range sides {
		for _, gap := range []int{1, 2} {
			patches := append([]grey{withGap(patch(side), gap)}, offCentre(syntheticBox, side, gap)...)
			for index, g := range patches {
				t.Run(fmt.Sprintf("%s gap %d place %d", side, gap, index), func(t *testing.T) {
					frame := syntheticFrame(t)
					paint(frame, syntheticBox, patchRed, g)
					if isLoading(frame) {
						t.Error("Loading = true, want false")
					}
				})
			}
		}
	}
}

// A lit bar along a side of the box, and lit content on all four sides at
// once, are not a Loading Screen.
func TestLoadingIsFalseWithAGreyBarOrAllFourSidesAroundTheCentreBox(t *testing.T) {
	for _, side := range sides {
		t.Run(side+" bar", func(t *testing.T) {
			frame := syntheticFrame(t)
			paint(frame, syntheticBox, patchRed, bar(side))
			if isLoading(frame) {
				t.Error("Loading = true, want false")
			}
		})
	}
	t.Run("all four patches", func(t *testing.T) {
		frame := syntheticFrame(t)
		for _, side := range sides {
			paint(frame, syntheticBox, patchRed, patch(side))
		}
		if isLoading(frame) {
			t.Error("Loading = true, want false")
		}
	})
}

// Lit content far from the box is not content around it: the title bar is
// skipped as before (TestLoadingSkipsALightTitleBar), and lit corners and the
// logo corner leave the Loading Screen alone. It is not asserted that content
// next to the box is accepted anywhere.
func TestLoadingIgnoresLitContentAwayFromTheCentreBox(t *testing.T) {
	tests := []struct {
		name          string
		left, top     int
		right, bottom int
		loading       bool
	}{
		{"top-left corner", 0, 0, 3, 3, true},
		{"top-right corner", 157, 0, 160, 3, true},
		{"bottom-left corner", 0, 87, 3, 90, true},
		{"logo corner", 142, 78, 158, 84, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			frame := syntheticFrame(t)
			frame.fill(tc.left, tc.top, tc.right, tc.bottom, 255)
			if got := isLoading(frame); got != tc.loading {
				t.Errorf("Loading = %v, want %v", got, tc.loading)
			}
		})
	}
}

// The lines outside the box are placed from the box's edges, so a box whose
// middle column or row does not show them (the door's animated centre leaves
// a dark notch there) is still a Loading Screen when nothing lit lies around
// it, and no line is read outside the frame (pixelFrame reports those).
func TestLoadingFindsABoxWhoseMiddleLinesAreBrokenUp(t *testing.T) {
	tests := []struct {
		name  string
		notch func(frame *pixelFrame)
	}{
		{"middle column notched at the top", func(frame *pixelFrame) { frame.fill(80, 27, 81, 41, 0) }},
		{"middle column notched at the bottom", func(frame *pixelFrame) { frame.fill(80, 50, 81, 63, 0) }},
		{"middle row notched at the left", func(frame *pixelFrame) { frame.fill(47, 45, 61, 46, 0) }},
		{"middle row notched at the right", func(frame *pixelFrame) { frame.fill(100, 45, 114, 46, 0) }},
		{"both notched", func(frame *pixelFrame) {
			frame.fill(80, 27, 81, 41, 0)
			frame.fill(47, 45, 61, 46, 0)
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			frame := newPrefetchFrame(syntheticFrame(t))
			tc.notch(frame.pixelFrame)
			if !isLoading(frame) {
				t.Error("Loading = false, want true")
			}
			if len(frame.unprefetchedAfterward) > 0 {
				t.Errorf("read lines that were not prefetched: %v", frame.unprefetchedAfterward)
			}
		})
	}
}

// The lines outside the box go into the second and last Prefetch, placed from
// the box edges the first batch (the middle column and row) shows: the first
// batch holds only the middle column and row, and the second holds, on each
// side, a line outside the box within 8 pixels of its edge. Both the
// synthetic box and the door's.
func TestLoadingPrefetchesLinesOutsideTheBoxInTheSecondBatch(t *testing.T) {
	tests := []struct {
		name  string
		frame *pixelFrame
		box   box
	}{
		{"synthetic box", syntheticFrame(t), syntheticBox},
		{"door box", downscale(t, loadRed(t, "1280x720-door.png")), doorBox},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			frame := newPrefetchFrame(tc.frame)
			if !isLoading(frame) {
				t.Fatal("Loading = false, want true")
			}
			if len(frame.calls) != 2 {
				t.Fatalf("Prefetch called %d times, want 2", len(frame.calls))
			}
			first, second := frame.calls[0], frame.calls[1]
			if !slices.Equal(first.columns, []int{frame.Width / 2}) || !slices.Equal(first.rows, []int{frame.Height / 2}) {
				t.Errorf("first Prefetch(%v, %v), want only column %d and row %d", first.columns, first.rows, frame.Width/2, frame.Height/2)
			}
			within := func(lines []int, from, to int) bool {
				return slices.ContainsFunc(lines, func(line int) bool { return line >= from && line <= to })
			}
			const reach = 8
			b := tc.box
			if !within(second.rows, b.top-reach, b.top-1) {
				t.Errorf("second Prefetch rows %v: none within %d above the box (row %d)", second.rows, reach, b.top)
			}
			if !within(second.rows, b.bottom+1, b.bottom+reach) {
				t.Errorf("second Prefetch rows %v: none within %d below the box (row %d)", second.rows, reach, b.bottom)
			}
			if !within(second.columns, b.left-reach, b.left-1) {
				t.Errorf("second Prefetch columns %v: none within %d left of the box (column %d)", second.columns, reach, b.left)
			}
			if !within(second.columns, b.right+1, b.right+reach) {
				t.Errorf("second Prefetch columns %v: none within %d right of the box (column %d)", second.columns, reach, b.right)
			}
		})
	}
}
