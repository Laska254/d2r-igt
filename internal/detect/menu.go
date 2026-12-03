package detect

// The character screen, where save & exit leads, is framed by two stone
// panels. On the rows through the middle of the screen, each panel shows a
// light vertical line at the edge that faces the scene: lighter than the
// stone outside it by more than menuContrast and than the scene inside it by
// more than menuSceneContrast. A Menu needs both lines, in one column each,
// on every centre row. Only these inner lines are read; the right panel's
// outer edge is not, since next to a Windowed Game Window's light Wine
// border it looks like a line on every row of plain play.
//
// Measured on the captures in testdata: the character screens show both lines
// on all 5 centre rows (margin: none to spare, every row counts), play shows
// at most 2 of the 5 on one side in the closest capture; a Loading Screen
// shows none. The two HUD/logo rows are not read: the
// HUD is light at these places during all play. The Esc menu and overlays are
// not special-cased, and not tested.
//
// It reads rows the Loading Screen check has read anyway (the centre
// probes'), so it adds no line and no pixel to a Check.

// menuRim are the places of the rims, in thousandths of the game area's
// height, measured from the edge of the game area: left panel's inner rim
// (from the left edge) and right panel's inner rim (from the right edge). The
// panels are drawn at a width tied to the height, so these places do not move
// with the aspect ratio. They were calibrated on 16:9 only; other aspect
// ratios are unchecked.
var menuRim = [2]struct {
	fromRight bool
	place     int
}{
	{false, 350},
	{true, 350},
}

const (
	// menuStone is how far outside a rim the stone is read, and menuScene
	// how far inside it the scene is read, in thousandths of the game
	// area's height. The rim is about 3 columns wide on a 160 column frame.
	menuStone = 55
	menuScene = 40
	// menuSlack is how many columns either side of a place still count: the
	// rims are thinner than a column of a small frame, and a Wine frame
	// shifts them. The rim must be in the same column on every row.
	menuSlack = 1
	// menuContrast is how much brighter, in red, a rim is than the stone
	// outside it; menuSceneContrast how much brighter than the scene inside
	// it (the scene beside a rim is lighter than the stone, so it is less).
	menuContrast      = 15
	menuSceneContrast = 4
)

// menuRows are the rows Menu reads: the ones Loading reads for the centre box.
func (area gameArea) menuRows() []int {
	rows := make([]int, 0, len(centreProbes))
	for _, thousandths := range centreProbes {
		rows = append(rows, area.row(thousandths))
	}
	return rows
}

// menu reports whether both panels show a light vertical line (one column,
// lighter than the stone outside it and the scene inside it) on every centre
// row. A frame with no size is no Menu.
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
	lines := make([][]uint8, len(rows))
	for index, row := range rows {
		lines[index] = area.frame.Row(row)
	}
	for _, rim := range menuRim {
		if !area.hasLine(lines, rim.fromRight, rim.place) {
			return false
		}
	}
	return true
}

// hasLine reports whether one column near the rim's place is lighter than the
// stone outside it and the scene inside it on every one of lines.
func (area gameArea) hasLine(lines [][]uint8, fromRight bool, place int) bool {
	stone := area.innerHeight() * menuStone / probeDenominator
	scene := area.innerHeight() * menuScene / probeDenominator
	centre := area.edgeColumn(fromRight, place)
	inward := 1
	if fromRight {
		inward = -1
	}
	for column := centre - menuSlack; column <= centre+menuSlack; column++ {
		if litOnEveryRow(lines, column, column-inward*stone, column+inward*scene) {
			return true
		}
	}
	return false
}

// litOnEveryRow reports whether column is lighter than stoneAt and sceneAt
// on every line. A column outside the frame is not.
func litOnEveryRow(lines [][]uint8, column, stoneAt, sceneAt int) bool {
	for _, line := range lines {
		if min(column, stoneAt, sceneAt) < 0 || max(column, stoneAt, sceneAt) >= len(line) {
			return false
		}
		rim := int(line[column])
		if rim <= int(line[stoneAt])+menuContrast || rim <= int(line[sceneAt])+menuSceneContrast {
			return false
		}
	}
	return true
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
