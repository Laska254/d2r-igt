package detect

// The character screen, where save & exit leads, is framed by two stone
// panels. Along a row, each panel shows a light rim at the edge that faces the
// scene, with darker stone beside it, and the right panel a second rim at the
// frame's edge. No other screen of the game shows these light vertical rims at
// these places on most rows: a Loading Screen is dark, and play shows scenery
// or panels at other places. Menu looks for exactly that and tests nothing
// else (not the Esc menu, not overlays).
//
// It reads the rows the Loading Screen check has read anyway (the centre
// probes' and the logo probes'), so it adds no line and no pixel to a Check.

// menuPairs are the rim and the darker stone beside it, in thousandths of the
// game area's height, measured from the edge of the game area: left panel's
// inner rim (from the left edge), right panel's inner rim and its outer rim
// (from the right edge). The panels are drawn at a width tied to the height,
// so these places do not move with the aspect ratio. They were calibrated on
// 16:9 only; other aspect ratios are unchecked.
var menuPairs = [3]struct {
	fromRight  bool
	rim, stone int
}{
	{false, 350, 295},
	{true, 350, 295},
	{true, 16, 107},
}

// menuSlack is how many columns either side of a place still count: the rims
// are thinner than a column of a small frame, and a Wine frame shifts them.
const menuSlack = 1

const (
	// menuContrast is how much brighter, in red, a rim is than the stone
	// beside it where it counts.
	menuContrast = 15
	// menuShare is the least share of the places (a rim on a row) that must
	// count, in percent: the character screen shows about 85, play and Loading
	// Screens 15 or less.
	menuShare = 60
)

// menuRows are the rows Menu reads: the ones Loading reads for the centre box
// and the logo.
func (area gameArea) menuRows() []int {
	rows := make([]int, 0, len(centreProbes)+2)
	for _, thousandths := range centreProbes {
		rows = append(rows, area.row(thousandths))
	}
	return append(rows, area.row(logoNearRow), area.row(logoFarRow))
}

// menu reports whether enough rim places of the rows are lighter than the
// stone beside them. A frame with no size is no Menu.
func (area gameArea) menu() bool {
	if area.width <= 0 || area.height <= 0 {
		return false
	}
	rows := area.menuRows()
	// Loading has read them unless it found no game area; then they are the
	// second batch.
	if batch, batched := area.frame.(prefetcher); batched {
		batch.Prefetch(nil, rows)
	}
	counted := 0
	for _, row := range rows {
		line := area.frame.Row(row)
		for _, pair := range menuPairs {
			rim := brightest(line, area.edgeColumn(pair.fromRight, pair.rim))
			stone := int(line[area.edgeColumn(pair.fromRight, pair.stone)])
			if rim > stone+menuContrast {
				counted++
			}
		}
	}
	return counted*100 >= len(rows)*len(menuPairs)*menuShare
}

// edgeColumn returns the frame column at thousandths of the game area's height
// from its left or right edge.
func (area gameArea) edgeColumn(fromRight bool, thousandths int) int {
	offset := area.innerHeight() * thousandths / probeDenominator
	if fromRight {
		return area.left + area.innerWidth() - 1 - offset
	}
	return area.left + offset
}

// brightest returns the largest value within menuSlack of index.
func brightest(line []uint8, index int) int {
	most := 0
	for at := max(index-menuSlack, 0); at <= min(index+menuSlack, len(line)-1); at++ {
		most = max(most, int(line[at]))
	}
	return most
}
