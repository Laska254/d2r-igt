package detect

import "math"

// The character screen, where save & exit leads, is framed by two stone
// panels that never move or animate (the scene between them does: fire, fog,
// the idle character). A Menu is called by comparing three short stretches of
// the centre rows with stored brightness profiles of that still frame:
//
//   - on each panel, its outer frame and the dark band inside it (the first
//     columns from the window edge), and
//   - on the left panel, the light rim that faces the scene, with the dark
//     band before it (the columns around 330 thousandths of the frame's height
//     from the edge).
//
// Nothing between the two is read, and nothing of the left rim's scene side:
// the buttons, the logo, the character list and the scene change from one
// character screen to the next, the stretches read do not. The right panel
// holds the character list, which a long list fills down to the centre rows:
// only the columns outside the list are read there (its rim, between the list
// and the scene, is too narrow to have a shape). The stretches are placed from
// the edges of the frame and scaled to its height; a few columns of slack
// (menuShift) absorb a Wine frame and the rounding of the logical frame. A
// stretch counts when its Pearson correlation with the profile, on every one of
// the rows bar one spoiled row (see below) and at one common shift, is at least
// menuMatch, so a lit column that is not straight, and a pattern that is not
// the panel's, do not. Both panels are needed.
//
// Spoiled row: while the user changes the selected character, the highlight or
// the hover lights one row of a stretch (the dark column of the right stretch
// reads 58 to 93 instead of 49), and the other four rows stay exact. So a
// stretch may leave out its single worst row, at the shift it is read at, when
// both hold:
//
//   - the other four rows agree: in every column of the stretch the lightest
//     and the darkest of their values differ by no more than the stretch's
//     spread (50 on the left outer stretch, 30 on the left rim, 19 on the
//     right), and
//   - the worst row is lit where the profile is darkest: at that column it is
//     at least menuLit lighter than all four other rows.
//
// The panels are the same on every row, play is not, and the moved play of the
// tests that the first condition alone lets through (Wine's border and the
// scene shifted by a few columns) does not light the dark column: its worst row
// is within 1 of the others there. Measured on the tests, each constant alone,
// the others as they are: the spoiled character screens need a spread of at
// least 18 on the left outer stretch, 20 on the left rim and 18 on the right.
// The right spread passes from 18 to 20 and fails at 21; the left outer one
// passes from 18 to 56 and fails from 57 (the moved play at (956,-20) is then
// forgiven); the left rim passes everything up to 99, because menuLit alone
// rejects the moved play there. menuLit of 1 to 4 passes the tests, 0 and 5 do
// not: spoiled screens light the dark column by 4 or more, the moved play by 1
// at most. Only the right spread and menuLit are narrow. The right spread
// alone already forgives the moved play at (868,-80) from 8 on, so menuLit is
// what keeps it Playing. The rule is built for the frames seen live: one centre row with
// the dark column lit while the other four are exact. It does not forgive a
// row that differs in some other way (missing, reversed, moved), a play frame
// whose dark column happens to be lit on one row and flat elsewhere, or two
// spoiled rows on one stretch.
//
// Measured as the worst of the three stretches, area average and steps 1 to 3:
// the character screens the tests build from the captures in testdata
// (Fullscreen, resized and Windowed, with any character list) score 0.51 or
// better. Every play capture scores -1: on at least one stretch every value
// lies outside the line, or the values vary by less than the stretch's
// minRange. In a Wine frame the outer stretches score on plain play too,
// because Wine's light border stands in for the panel's frame (0.52 to 0.57 on
// the left, which matches; 0.18 to 0.31 on the right, 0.31 on a flat scene),
// and the left rim matches a plain dark-to-light edge. menuMatch lies above
// what the right stretch scores on the border alone (0.31) and on the moved
// town play of the tests (up to 0.41), and below the worst character screen of
// the tests. A Loading Screen is answered before this runs.
//
// Known limit: other sizes score lower, and some character screens are missed
// (read as play). Found on resized captures, with long lists drawn as the tests
// draw them:
//
//   - at step 3: 1600x900 Fullscreen with 5 to 9 characters (0.301 on the
//     right), 1664x936 and 1728x972 Fullscreen and a 960x540 Wine frame with
//     the captured short list;
//   - at step 2: 960x540 without a frame with a long list;
//   - at step 4: further sizes, some of them missed on the left stretches.
//
// This is not a full list of sizes. Others pass only narrowly: 0.488 in a
// 3840x2160 Wine frame (steps 0 to 2) and 0.507 in a 1366x768 one (step 3). No
// single menuMatch finds the 1600x900 case and rejects a flat scene in a Wine
// frame (0.308 on the right).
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
// the shape of the profile counts, not its brightness. minRange is the least
// difference between the lightest and the darkest value read: flatter than
// that is noise, not a panel.
type menuStretch struct {
	fromRight bool
	start     int
	profile   []float64
	minRange  float64
	// spread is the most the other rows may differ in one column for the
	// stretch's worst row to be left out.
	spread float64
}

// menuStretches are the stretches read, taken from the character screens in
// testdata (1920x1080, the five centre rows, averaged).
var menuStretches = [3]menuStretch{
	// Left panel: outer frame and the dark band after it; the inner rim.
	{false, 1, []float64{66, 67, 45, 41, 32}, menuRange, 50},
	{false, 27, []float64{19, 23, 58, 44, 78, 80}, menuRange, 30},
	// Right panel: outer frame only. The columns further in belong to the
	// character list.
	{true, 0, []float64{71, 74, 69, 49}, menuNarrowRange, 19},
}

const (
	// menuShift is how many logical columns either side of its place a
	// stretch may sit: a Wine frame moves the panels by about one, the rounding
	// of the places and a title bar counted in the height by about as much
	// again.
	menuShift = 2
	// menuMatch is the lowest correlation with the profile that a stretch
	// has, on every row but a spoiled one (see "Spoiled row" above). It lies between what the right stretch reaches on the
	// tests' play, where Wine's border stands in for the panel's frame (up to
	// 0.41), and what the tests' character screens score at worst (0.51). Some
	// other sizes score below it (see "Known limit" above).
	menuMatch = 0.46
	// menuRange is the minRange of the left panel's stretches.
	menuRange = 20
	// menuNarrowRange is the minRange of the right panel's stretch: its few
	// columns blur to as little as 15 when 1280x720 is sampled at step 3.
	menuNarrowRange = 12
	// menuLit is how much lighter than every other row the spoiled row is at the
	// stretch's darkest profile column.
	menuLit = 3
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
// every centre row, bar one spoiled row per stretch (see "Spoiled row" above).
// A frame with no size is no Menu.
func (area gameArea) menu() bool {
	if area.width <= 0 || area.height <= 0 {
		return false
	}
	return area.menuScore() >= menuMatch
}

// menuScore returns the worst match of the stretches: the correlation
// each has, at its best common shift, with its profile on its worst row, bar
// one spoiled row per stretch.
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

// stretchMatch returns the best, over the shifts, of the stretch's score on
// lines. The shift is the same on every line: the panel's edge is straight.
// At one shift the score is the worst correlation on any line, except that
// the single worst line may be left out when the other lines agree (see
// "Spoiled row" above).
func (area gameArea) stretchMatch(lines [][]uint8, stretch menuStretch) float64 {
	best := -1.0
	for shift := -menuShift; shift <= menuShift; shift++ {
		scores := make([]float64, len(lines))
		reads := make([][]float64, len(lines))
		for index, line := range lines {
			scores[index] = -1
			if values, ok := area.stretchValues(line, stretch, shift); ok {
				reads[index], scores[index] = values, pearson(values, stretch.profile)
			} else {
				reads[index] = values
			}
		}
		best = max(best, spoiledScore(scores, reads, stretch))
	}
	return best
}

// spoiledScore returns the worst of scores, or, when the line that scores
// worst is left out, the values of the others differ by no more than the
// stretch's spread in any column and the worst line is lit at the stretch's
// darkest column, the worst of the others: the stretch is then taken as
// spoiled on one line only.
func spoiledScore(scores []float64, reads [][]float64, stretch menuStretch) float64 {
	worst := 0
	for index, score := range scores {
		if score < scores[worst] {
			worst = index
		}
	}
	rest := 1.0
	for index, score := range scores {
		if index != worst {
			rest = min(rest, score)
		}
	}
	if rest <= scores[worst] {
		return scores[worst]
	}
	dark := 0
	for column, value := range stretch.profile {
		if value < stretch.profile[dark] {
			dark = column
		}
	}
	for column := range reads[worst] {
		low, high := math.MaxFloat64, 0.0
		for index, values := range reads {
			if index != worst {
				low, high = min(low, values[column]), max(high, values[column])
			}
		}
		if high-low > stretch.spread || (column == dark && reads[worst][column] < high+menuLit) {
			return scores[worst]
		}
	}
	return rest
}

// stretchValues returns the values of line at the stretch's place moved by
// shift columns, and false when one lies outside the line or they vary by
// less than the stretch's minRange.
func (area gameArea) stretchValues(line []uint8, stretch menuStretch, shift int) ([]float64, bool) {
	values := make([]float64, len(stretch.profile))
	low, high := math.MaxFloat64, 0.0
	for index := range values {
		column := area.stretchColumn(stretch, index, shift)
		if column < 0 || column >= len(line) {
			return values, false
		}
		values[index] = float64(line[column])
		low, high = min(low, values[index]), max(high, values[index])
	}
	return values, high-low >= stretch.minRange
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
// Neither may be flat: minRange keeps the values read from it, and the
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
