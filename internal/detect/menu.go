package detect

import "math"

// The character screen, where save & exit leads, is framed by two stone
// panels that never move or animate (the scene between them does: fire, fog,
// the idle character). A Menu is called by comparing four short stretches of
// the centre rows with stored brightness profiles of that still frame:
//
//   - on each panel, its outer frame and the dark band inside it (the first
//     columns from the window edge), and
//   - on each panel, the light rim that faces the scene, with the dark band
//     before it (the columns around 350 thousandths of the frame's height
//     from the edge).
//
// Nothing between the two rims is read, and nothing of the rims' scene side:
// the buttons, the logo, the character list and the scene change from one
// character screen to the next, the stretches read do not. The stretches are
// placed from the edges of the frame and scaled to its height; a few
// columns of slack (menuShift) absorb a Wine frame and the rounding of the
// logical frame. A stretch counts when its Pearson correlation with the
// profile, on every one of the rows and at one common shift, is at least
// menuMatch, so a lit column that is not straight, and a pattern that is not
// the panel's, do not. Both panels are needed.
//
// Measured on the captures in testdata, as the worst of the four stretches
// (area average and steps 1 to 3 alike): the character screens, Fullscreen,
// resized and Windowed, score 0.52 or better (0.68 or better but for step 3
// in a 1280x720 Wine frame). Every play capture scores -1: on at least one
// stretch every value lies outside the line, or the values vary by less than
// menuRange. In a Wine frame the outer stretches also match plain play (0.52
// to 0.57 on the left, 0.29 to 0.37 on the right, the Wine border), so there
// the inner rims decide. A Loading Screen is answered before this runs.
//
// It reads rows the Loading Screen check has read anyway (the centre
// probes'), so it adds no line and no pixel to a Check, except that, when the
// check found no game area, these five rows are the second batch.

// menuReference is the height, in logical pixels, the profiles were taken at:
// a 16:9 frame is 160x90. A frame of another height scales the places.
const menuReference = 90

// menuStretch is one stretch of a panel: where it starts, in
// menuReference-high logical pixels from the left or the right edge of the
// frame, and the red values it has there (area average, 16:9). Only
// the shape of the profile counts, not its brightness.
type menuStretch struct {
	fromRight bool
	start     int
	profile   []float64
}

// menuStretches are the stretches read, taken from the character screens in
// testdata (1920x1080, the five centre rows, averaged).
var menuStretches = [4]menuStretch{
	// Left panel: outer frame and the dark band after it; the inner rim.
	{false, 1, []float64{66, 67, 45, 41, 32}},
	{false, 27, []float64{19, 23, 58, 44, 78, 80, 45}},
	// Right panel: outer frame and the dark band after it; the inner rim.
	{true, 0, []float64{71, 74, 69, 49, 49, 36}},
	{true, 26, []float64{35, 32, 29, 25, 65, 67, 65, 30}},
}

const (
	// menuShift is how many logical columns either side of its place a
	// stretch may sit: a Wine frame moves the panels by about one, the rounding
	// of the places and a title bar counted in the height by about as much
	// again.
	menuShift = 2
	// menuMatch is the lowest correlation with the profile that a stretch
	// has, on every row.
	menuMatch = 0.3
	// menuRange is the least difference between the lightest and the darkest
	// value of a stretch: flatter than that is noise, not a panel.
	menuRange = 20
)

// menuRows are the rows Menu reads: the ones the Loading Screen check reads
// for the centre box.
func (area gameArea) menuRows() []int {
	rows := make([]int, 0, len(centreProbes))
	for _, thousandths := range centreProbes {
		rows = append(rows, area.row(thousandths))
	}
	return rows
}

// menu reports whether every stretch of both panels matches its profile on
// every centre row. A frame with no size is no Menu.
func (area gameArea) menu() bool {
	if area.width <= 0 || area.height <= 0 {
		return false
	}
	return area.menuScore() >= menuMatch
}

// menuScore returns the worst match of the four stretches: the correlation
// each has, at its best common shift, with its profile on its worst row.
func (area gameArea) menuScore() float64 {
	rows := area.menuRows()
	// Loading has read them unless it found no game area; then they are the
	// second batch.
	if batch, batched := area.frame.(prefetcher); batched {
		batch.Prefetch(nil, rows)
	}
	lines := make([][]uint8, len(rows))
	for index, row := range rows {
		lines[index] = area.frame.Row(row)
	}
	// The places are measured from the whole frame, not from the game area:
	// the area comes from the middle column and row, which cross the animated
	// scene, so a dark pixel there (a fire, a shadow) would move its edges
	// and scale the places. Wine's border and title bar are a column or two
	// of slack (menuShift).
	whole := gameArea{frame: area.frame, width: area.width, height: area.height}
	worst := 1.0
	for _, stretch := range menuStretches {
		worst = min(worst, whole.stretchMatch(lines, stretch))
	}
	return worst
}

// stretchMatch returns the best, over the shifts, of the worst correlation
// of the stretch on any of lines. The shift is the same on every line: the
// panel's edge is straight.
func (area gameArea) stretchMatch(lines [][]uint8, stretch menuStretch) float64 {
	best := -1.0
	for shift := -menuShift; shift <= menuShift; shift++ {
		worst := 1.0
		for _, line := range lines {
			worst = min(worst, area.correlation(line, stretch, shift))
		}
		best = max(best, worst)
	}
	return best
}

// correlation returns the Pearson correlation of the stretch's profile with
// the values of line at the stretch's place moved by shift columns, or -1
// when a value lies outside the line, or the values vary by less than
// menuRange.
func (area gameArea) correlation(line []uint8, stretch menuStretch, shift int) float64 {
	values := make([]float64, len(stretch.profile))
	low, high := math.MaxFloat64, 0.0
	for index := range values {
		column := area.stretchColumn(stretch, index, shift)
		if column < 0 || column >= len(line) {
			return -1
		}
		values[index] = float64(line[column])
		low, high = min(low, values[index]), max(high, values[index])
	}
	if high-low < menuRange {
		return -1
	}
	return pearson(values, stretch.profile)
}

// stretchColumn returns the frame column of the index-th value of the
// stretch: its place scaled to the frame's height, from the left or
// right edge of the frame, moved by shift towards the inside.
func (area gameArea) stretchColumn(stretch menuStretch, index, shift int) int {
	offset := (stretch.start+index)*area.innerHeight()/menuReference + shift
	if stretch.fromRight {
		return area.left + area.innerWidth() - 1 - offset
	}
	return area.left + offset
}

// pearson returns the correlation coefficient of two series of equal length.
// Neither may be flat: menuRange keeps the values read from it, and the
// profiles vary.
func pearson(first, second []float64) float64 {
	count := float64(len(first))
	var firstSum, secondSum float64
	for index := range first {
		firstSum += first[index]
		secondSum += second[index]
	}
	firstMean, secondMean := firstSum/count, secondSum/count
	var covariance, firstVariance, secondVariance float64
	for index := range first {
		firstOff, secondOff := first[index]-firstMean, second[index]-secondMean
		covariance += firstOff * secondOff
		firstVariance += firstOff * firstOff
		secondVariance += secondOff * secondOff
	}
	return covariance / math.Sqrt(firstVariance*secondVariance)
}
