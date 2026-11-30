// The Loading Screen check is a port of loading-detection.ts from
// diablorun-d2r-client (https://github.com/DiabloRun/diablorun-d2r-client),
// MIT License, Copyright (c) Leede OÜ.
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS
// IN THE SOFTWARE.

package detect

// darkThreshold is the highest red value that still counts as dark
// (Diablo.run: red > 20 is bright).
const darkThreshold = 20

// leftMarginStart is the index the left margin is measured from: Diablo.run's
// getImageDataStartMargin default offset, so the row's first pixel is never
// counted.
const leftMarginStart = 1

// Probe points, in thousandths of the frame (Diablo.run). The centre box is
// probed at two points on the diagonal, the logo at two points in the
// bottom-right corner; the logo's rows are measured below the title bar.
const (
	centreNear       = 375 // first centre probe, x and y
	centreFar        = 625 // second centre probe, x and y
	logoNearColumn   = 910
	logoNearRow      = 850
	logoFarColumn    = 950
	logoFarRow       = 880
	probeDenominator = 1000
)

// Centre box margins, as shares of the height below the title bar
// (Diablo.run): 0.3 dark above and below, and a box as wide as 0.7375 of the
// height (current graphics) or 0.425 (legacy graphics).
const (
	centreMargin          = 0.3
	centreMarginTolerance = 0.075
	currentBoxRatio       = 0.7375
	legacyBoxRatio        = 0.425
	boxRatioTolerance     = 0.1
)

// Logo margins (Diablo.run): dark 0.82 of the height above it and 0.1 below,
// 0.9 of the width left of it and 0.045 right.
const (
	logoTopMargin    = 0.82
	logoBottomMargin = 0.1
	logoLeftMargin   = 0.9
	logoRightMargin  = 0.045
	logoTolerance    = 0.03
)

// Loading reports whether the frame shows a Loading Screen: the dark box in
// the centre, in the current or the legacy-graphics look, or the logo in the
// bottom-right corner.
func Loading(frame Frame) bool {
	width, height := frame.Size()
	if width <= 0 || height <= 0 {
		return false
	}
	// A window capture may include a light title bar: skip it.
	titleBar := firstDark(frame.Column(width / 2))
	if titleBar >= height {
		return false
	}
	area := gameArea{frame: frame, width: width, height: height, titleBar: titleBar}
	innerHeight := height - titleBar

	nearColumn, nearRow := width*centreNear/probeDenominator, height*centreNear/probeDenominator
	farColumn, farRow := width*centreFar/probeDenominator, height*centreFar/probeDenominator
	nearLogoColumn, nearLogoRow := width*logoNearColumn/probeDenominator, titleBar+innerHeight*logoNearRow/probeDenominator
	farLogoColumn, farLogoRow := width*logoFarColumn/probeDenominator, titleBar+innerHeight*logoFarRow/probeDenominator
	if batch, ok := frame.(prefetcher); ok {
		batch.Prefetch(
			[]int{nearColumn, farColumn, nearLogoColumn, farLogoColumn},
			[]int{nearRow, farRow, nearLogoRow, farLogoRow},
		)
	}

	return area.centreBox(nearColumn, nearRow) ||
		area.centreBox(farColumn, farRow) ||
		area.logo(nearLogoColumn, nearLogoRow) ||
		area.logo(farLogoColumn, farLogoRow)
}

// prefetcher is a Frame that can fetch many lines in one batch, such as a
// SampledFrame: Loading asks for every line it may read at once, so a Check
// is at most two round trips (ADR-0001).
type prefetcher interface {
	Prefetch(columns, rows []int)
}

// gameArea is a frame with the height of its title bar, if any.
type gameArea struct {
	frame         Frame
	width, height int
	titleBar      int
}

// margins are the dark lengths, in pixels, from each edge of a probe's column
// and row to the nearest bright pixel on that line; the top is measured below
// the title bar.
type margins struct {
	top, bottom, left, right int
}

// measure returns the dark lengths from each edge of the column and row
// through (column, row) to the nearest bright pixel; the top is measured
// below the title bar.
func (area gameArea) measure(column, row int) margins {
	columnLine, rowLine := area.frame.Column(column), area.frame.Row(row)
	return margins{
		top:    firstBright(columnLine, area.titleBar) - area.titleBar,
		bottom: lastBrightFromEnd(columnLine),
		left:   firstBright(rowLine, leftMarginStart),
		right:  lastBrightFromEnd(rowLine),
	}
}

// centreBox reports whether a probe at (column, row) finds the Loading
// Screen's centre box.
func (area gameArea) centreBox(column, row int) bool {
	found := area.measure(column, row)
	innerHeight := float64(area.height - area.titleBar)
	boxRatio := float64(area.width-found.left-found.right) / innerHeight
	return near(float64(found.top)/innerHeight, centreMargin, centreMarginTolerance) &&
		near(float64(found.bottom)/innerHeight, centreMargin, centreMarginTolerance) &&
		(near(boxRatio, currentBoxRatio, boxRatioTolerance) ||
			near(boxRatio, legacyBoxRatio, boxRatioTolerance))
}

// logo reports whether a probe at (column, row) finds the Loading Screen's
// logo in the bottom-right corner.
func (area gameArea) logo(column, row int) bool {
	found := area.measure(column, row)
	innerHeight := float64(area.height - area.titleBar)
	width := float64(area.width)
	return near(float64(found.top)/innerHeight, logoTopMargin, logoTolerance) &&
		near(float64(found.bottom)/innerHeight, logoBottomMargin, logoTolerance) &&
		near(float64(found.left)/width, logoLeftMargin, logoTolerance) &&
		near(float64(found.right)/width, logoRightMargin, logoTolerance)
}

// near reports whether value is within tolerance of want, exclusive.
func near(value, want, tolerance float64) bool {
	difference := value - want
	return difference < tolerance && -difference < tolerance
}

// firstDark returns the index of the first dark value, or len(line).
func firstDark(line []uint8) int {
	for index, red := range line {
		if red <= darkThreshold {
			return index
		}
	}
	return len(line)
}

// firstBright returns the index of the first bright value at or after start,
// or len(line).
func firstBright(line []uint8, start int) int {
	for index := start; index < len(line); index++ {
		if line[index] > darkThreshold {
			return index
		}
	}
	return len(line)
}

// lastBrightFromEnd returns how far from the end the last bright value is
// (1 for the last value), or len(line) when no value is bright.
func lastBrightFromEnd(line []uint8) int {
	for distance := 1; distance <= len(line); distance++ {
		if line[len(line)-distance] > darkThreshold {
			return distance
		}
	}
	return len(line)
}
