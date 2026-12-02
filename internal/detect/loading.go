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

// Probe points, in thousandths of the game area (Diablo.run). The centre box
// is probed on centreProbes, the logo at two points in the
// bottom-right corner.
const (
	logoNearColumn   = 910
	logoNearRow      = 850
	logoFarColumn    = 950
	logoFarRow       = 880
	probeDenominator = 1000
)

// borderPercent is the widest light border Loading skips on the left, right
// and bottom edges, in percent of the frame's width (left, right) or height
// (bottom), rounded up. Wine's Windowed border is at most about 1.2 logical
// pixels at any Windowed resolution D2R offers, so 2% leaves room for rounding
// and averaging. Lit scenery wider than this at an edge is not skipped;
// narrower light at an edge may be skipped, which only moves the probes.
const borderPercent = 2

// Centre box margins, as shares of the game area's height (Diablo.run): 0.3
// dark above and below, and a box as wide as 0.7375 of the height (current
// graphics) or 0.425 (legacy graphics).
const (
	centreMargin          = 0.3
	centreMarginTolerance = 0.075
	currentBoxRatio       = 0.7375
	legacyBoxRatio        = 0.425
	boxRatioTolerance     = 0.1
)

// centreProbes are the positions, in thousandths of the game area's width
// (columns) and height (rows), of the five columns and five rows through the
// centre that probe the centre box. At least centreMinimumLines of each must
// find a box, and the margins they find must agree within centreAgreement, a
// share of the game area's height (d2r-lrt-windows scans 5 and 5 too).
var centreProbes = [5]int{420, 460, 500, 540, 580}

const (
	centreMinimumLines = 3
	centreAgreement    = 0.03
)

// Logo margins (Diablo.run), as shares of the game area: dark 0.82 of the
// height above it and 0.1 below, 0.9 of the width left of it and 0.045
// right.
const (
	logoTopMargin    = 0.82
	logoBottomMargin = 0.1
	logoLeftMargin   = 0.9
	logoRightMargin  = 0.045
	logoTolerance    = 0.03
)

// Loading reports whether the frame shows a Loading Screen: the dark box in
// the centre, in the current or the legacy-graphics look, or the logo in the
// bottom-right corner. It looks inside the game area: the frame without a
// light title bar on top or a light border on the left, right and bottom,
// such as the frame Wine draws around a Windowed Game Window.
func Loading(frame Frame) bool {
	width, height := frame.Size()
	if width <= 0 || height <= 0 {
		return false
	}
	// The middle column and row find the game area; they come in the first
	// batch, the probes' lines in the second (ADR-0001).
	middleColumn, middleRow := width/2, height/2
	batch, batched := frame.(prefetcher)
	if batched {
		batch.Prefetch([]int{middleColumn}, []int{middleRow})
	}
	area, ok := findGameArea(frame, width, height, middleColumn, middleRow)
	if !ok {
		return false
	}

	var columns, rows [len(centreProbes)]int
	for index, thousandths := range centreProbes {
		columns[index], rows[index] = area.column(thousandths), area.row(thousandths)
	}
	nearLogoColumn, nearLogoRow := area.column(logoNearColumn), area.row(logoNearRow)
	farLogoColumn, farLogoRow := area.column(logoFarColumn), area.row(logoFarRow)
	if batched {
		batch.Prefetch(
			append(columns[:], nearLogoColumn, farLogoColumn),
			append(rows[:], nearLogoRow, farLogoRow),
		)
	}

	return area.centreBox(columns[:], rows[:]) ||
		area.logo(nearLogoColumn, nearLogoRow) ||
		area.logo(farLogoColumn, farLogoRow)
}

// prefetcher is a Frame that can fetch many lines in one batch, such as a
// SampledFrame: Loading asks for every line it may read in at most two
// batches, so a Check is at most two round trips (ADR-0001).
type prefetcher interface {
	Prefetch(columns, rows []int)
}

// gameArea is the part of a frame the game draws: the frame without the
// light title bar and border around it, if any. top, left, right and bottom
// are how many lines of the frame each edge skips.
type gameArea struct {
	frame                    Frame
	width, height            int
	top, left, right, bottom int
}

// findGameArea measures the title bar on the middle column and the light
// border on the middle row (left, right) and the middle column (bottom). A
// border wider than borderPercent of the frame is lit scenery, not a border,
// and is not skipped. It reports false when the middle column has no dark
// pixel.
func findGameArea(frame Frame, width, height, middleColumn, middleRow int) (gameArea, bool) {
	column, row := frame.Column(middleColumn), frame.Row(middleRow)
	top := firstDark(column)
	if top >= height {
		return gameArea{}, false
	}
	// A first dark pixel deeper than titleBarPercent is bright scenery, not a
	// title bar.
	if top > height*titleBarPercent/100 {
		top = 0
	}
	area := gameArea{frame: frame, width: width, height: height, top: top}
	// A middle row with no dark pixel has no border to find.
	if light := firstDark(row); light < width {
		area.left = border(light, width)
		area.right = border(lightFromEnd(row), width)
	}
	// The middle column's first dark pixel ends the title bar, so a bottom
	// border always leaves a game area at least one row high.
	area.bottom = border(lightFromEnd(column[top:]), height)
	return area, true
}

// titleBarPercent is the most of the frame height a title bar can take.
const titleBarPercent = 20

// border returns the light lines at an edge as a border to skip, or 0 when
// they are more than borderPercent of side, rounded up.
func border(light, side int) int {
	if light > (side*borderPercent+99)/100 {
		return 0
	}
	return light
}

// lightFromEnd returns how many values at the end of line are light.
func lightFromEnd(line []uint8) int {
	return len(line) - lastDarkFromEnd(line)
}

// lastDarkFromEnd returns the index after the last dark value, or 0.
func lastDarkFromEnd(line []uint8) int {
	for index := len(line) - 1; index >= 0; index-- {
		if line[index] <= darkThreshold {
			return index + 1
		}
	}
	return 0
}

// innerWidth and innerHeight are the game area's size.
func (area gameArea) innerWidth() int  { return area.width - area.left - area.right }
func (area gameArea) innerHeight() int { return area.height - area.top - area.bottom }

// column returns the frame column at thousandths of the game area's width.
func (area gameArea) column(thousandths int) int {
	return area.left + area.innerWidth()*thousandths/probeDenominator
}

// row returns the frame row at thousandths of the game area's height.
func (area gameArea) row(thousandths int) int {
	return area.top + area.innerHeight()*thousandths/probeDenominator
}

// margins are the dark lengths, in pixels, from each edge of the game area,
// along a probe's column and row, to the nearest bright pixel on that line.
type margins struct {
	top, bottom, left, right int
}

// measure returns the dark lengths from each edge of the game area, along
// the column and row through (column, row), to the nearest bright pixel.
func (area gameArea) measure(column, row int) margins {
	columnLine := area.frame.Column(column)[area.top : area.height-area.bottom]
	rowLine := area.frame.Row(row)[area.left : area.width-area.right]
	return margins{
		top:    firstBright(columnLine, 0),
		bottom: lastBrightFromEnd(columnLine),
		left:   firstBright(rowLine, leftMarginStart),
		right:  lastBrightFromEnd(rowLine),
	}
}

// centreBox reports whether the columns and rows through the centre find the
// Loading Screen's centre box: at least centreMinimumLines columns find the
// dark margins above and below it, at least centreMinimumLines rows find the
// box's width, and the margins the lines found agree within centreAgreement.
func (area gameArea) centreBox(columns, rows []int) bool {
	innerHeight := float64(area.innerHeight())
	var tops, bottoms, lefts, rights []float64
	for _, column := range columns {
		found := area.measure(column, rows[0])
		top, bottom := float64(found.top)/innerHeight, float64(found.bottom)/innerHeight
		if near(top, centreMargin, centreMarginTolerance) &&
			near(bottom, centreMargin, centreMarginTolerance) {
			tops, bottoms = append(tops, top), append(bottoms, bottom)
		}
	}
	for _, row := range rows {
		found := area.measure(columns[0], row)
		boxRatio := float64(area.innerWidth()-found.left-found.right) / innerHeight
		if near(boxRatio, currentBoxRatio, boxRatioTolerance) ||
			near(boxRatio, legacyBoxRatio, boxRatioTolerance) {
			lefts = append(lefts, float64(found.left)/innerHeight)
			rights = append(rights, float64(found.right)/innerHeight)
		}
	}
	return len(tops) >= centreMinimumLines && len(lefts) >= centreMinimumLines &&
		agree(tops) && agree(bottoms) && agree(lefts) && agree(rights)
}

// agree reports whether the values lie within centreAgreement of each other.
func agree(values []float64) bool {
	low, high := values[0], values[0]
	for _, value := range values {
		low, high = min(low, value), max(high, value)
	}
	return high-low <= centreAgreement
}

// logo reports whether a probe at (column, row) finds the Loading Screen's
// logo in the bottom-right corner.
func (area gameArea) logo(column, row int) bool {
	found := area.measure(column, row)
	innerHeight, innerWidth := float64(area.innerHeight()), float64(area.innerWidth())
	return near(float64(found.top)/innerHeight, logoTopMargin, logoTolerance) &&
		near(float64(found.bottom)/innerHeight, logoBottomMargin, logoTolerance) &&
		near(float64(found.left)/innerWidth, logoLeftMargin, logoTolerance) &&
		near(float64(found.right)/innerWidth, logoRightMargin, logoTolerance)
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
