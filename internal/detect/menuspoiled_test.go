package detect

import (
	"fmt"
	"slices"
	"testing"
)

// While the runner changes the selected Character, the character screen
// lights one of the five centre rows a Check reads for a moment: on a full
// list the right panel's dark column, the fourth from the right edge (49 on
// the other rows), read 58 to 93 on exactly one row, for one Check, and the
// other four rows were exact.
// A Menu that needs every row then reads one Check as play, and -menu-pause
// logs a spurious `Menu ended` and `Menu: Game Time paused` pair. One spoiled
// row must not end the Menu.
//
// No frame of it is committed (it would show the runner's Character names):
// the tests below spoil one row of the captured character screens, in the
// logical pixels a Check reads, at the area average and at steps 1 to 3.

// spoilValues are the values the dark column read on the spoiled row.
var spoilValues = []uint8{58, 66, 76, 93}

// menuReadRows returns the logical rows the Menu check reads on window, and
// checks that the area average and steps 1 to 3 read the same ones, so that
// a row spoiled in the window's pixels is spoiled at every step.
func menuReadRows(t *testing.T, window redFrame) []int {
	t.Helper()
	area, _ := look(downscale(t, window))
	rows := area.menuRows()
	for _, step := range []int{1, 2, 3} {
		source := &fakeSource{t: t, width: window.Width, height: window.Height, red: window.At}
		sampled, _ := look(NewSampledFrame(source, step))
		if got := sampled.menuRows(); !slices.Equal(got, rows) {
			t.Fatalf("step %d reads the Menu rows %v, the area average %v: a spoiled row would not be the same row", step, got, rows)
		}
	}
	return rows
}

// darkestColumn returns the logical column of the stretch's darkest profile
// value on row of the window, at the shift where that row matches the
// profile best: where the panel's dark column (or band) lies.
func darkestColumn(t *testing.T, window redFrame, row int, stretch menuStretch) int {
	t.Helper()
	logical := downscale(t, window)
	whole := gameArea{frame: logical, width: logical.Width, height: logical.Height}
	line := logical.Row(row)
	bestShift, best := 0, -2.0
	for shift := -menuShift; shift <= menuShift; shift++ {
		score := -1.0
		if values, ok := whole.stretchValues(line, stretch, shift); ok {
			score = pearson(values, stretch.profile)
		}
		if score > best {
			bestShift, best = shift, score
		}
	}
	if best < menuMatch {
		t.Fatalf("row %d matches the stretch at best %.2f before it is spoiled, want at least %.2f", row, best, menuMatch)
	}
	return whole.stretchColumn(stretch, slices.Index(stretch.profile, slices.Min(stretch.profile)), bestShift)
}

// spoiled returns window with the logical pixels (column, row) of columns set
// to value: every window pixel behind them, so that the area average and
// every step read value there. It checks that only those logical pixels
// changed.
func spoiled(t *testing.T, window redFrame, row int, columns []int, value uint8) redFrame {
	t.Helper()
	width, height := LogicalSize(window.Width, window.Height)
	out := copied(window)
	top, bottom := block(row, window.Height, height)
	for _, column := range columns {
		left, right := block(column, window.Width, width)
		for y := top; y < bottom; y++ {
			for x := left; x < right; x++ {
				out.Pix[y*out.Width+x] = value
			}
		}
	}
	before, after := downscale(t, window), downscale(t, out)
	for index := range after.Pix {
		column, at := index%width, index/width
		if at == row && slices.Contains(columns, column) {
			if after.Pix[index] != value {
				t.Fatalf("logical pixel (%d, %d) = %d after spoiling, want %d", column, row, after.Pix[index], value)
			}
		} else if after.Pix[index] != before.Pix[index] {
			t.Fatalf("logical pixel (%d, %d) changed from %d to %d, only row %d columns %v may", column, at, before.Pix[index], after.Pix[index], row, columns)
		}
	}
	return out
}

// namedWindow is a Game Window for a test, with the name its subtests show.
type namedWindow struct {
	name   string
	window redFrame
}

// spoiledScreens are the character screens with a full list (as on the
// user's screen): the 1920x1080 one in every Fullscreen variant (native,
// 1280x720, and in a Wine frame at 1920x1080, 1280x720 and 1600x900), and
// the Windowed 1280x720 and 1600x900 ones.
func spoiledScreens(t *testing.T) []namedWindow {
	t.Helper()
	var screens []namedWindow
	full := fullscreenList.withCharacters(loadRed(t, fullscreenList.file), fullscreenList.full())
	for _, variant := range fullscreenVariants {
		screens = append(screens, namedWindow{fullscreenList.file + "/" + variant.name, variant.show(full)})
	}
	for _, list := range oneOfEachSize()[1:] {
		screens = append(screens, namedWindow{list.file, list.withCharacters(loadRed(t, list.file), list.full())})
	}
	return screens
}

// spoilShape is which logical columns of the row are spoiled.
type spoilShape struct {
	name    string
	columns []int
}

// A character screen with one of the five centre rows spoiled is still a
// Menu, whichever row it is: on the right panel, the dark column read 58 to
// 93 instead of 49 (alone, or with the columns beside it), as on the user's
// screen; on either stretch of the left panel, its darkest column (with the
// columns beside it) lit the same way, since the same cause may reach them.
// Fullscreen, resized and Windowed, at the area average and at steps 1 to 3,
// within the Check's budget.
func TestClassifyFindsACharacterScreenWithOneSpoiledRowAsAMenu(t *testing.T) {
	for _, screen := range spoiledScreens(t) {
		rows := menuReadRows(t, screen.window)
		width, _ := LogicalSize(screen.window.Width, screen.window.Height)
		for position, stretch := range menuStretches {
			for rowIndex, row := range rows {
				dark := darkestColumn(t, screen.window, row, stretch)
				shapes := []spoilShape{{"dark column", []int{dark}}}
				var neighbours []int
				for column := dark - 1; column <= dark+1; column++ {
					if column >= 0 && column < width {
						neighbours = append(neighbours, column)
					}
				}
				shapes = append(shapes, spoilShape{"dark column and its neighbours", neighbours})
				values := spoilValues
				if !stretch.fromRight {
					// The left panel is not seen spoiled; the lightest and the
					// darkest value read on the right stand in for any.
					shapes, values = shapes[1:], []uint8{58, 93}
				}
				for _, shape := range shapes {
					for _, value := range values {
						name := fmt.Sprintf("%s/stretch %d/row %d/%s %d", screen.name, position, rowIndex, shape.name, value)
						window := spoiled(t, screen.window, row, shape.columns, value)
						t.Run(name, func(t *testing.T) { classifyCheaply(t, window, Menu) })
					}
				}
			}
		}
	}
}

// menuRowsCopied returns play with the logical rows of rows (all their
// columns) taken from menu, a character screen of the same size: play that
// shows the panels on those rows only.
func menuRowsCopied(t *testing.T, play, menu redFrame, rows []int) redFrame {
	t.Helper()
	if play.Width != menu.Width || play.Height != menu.Height {
		t.Fatalf("play is %dx%d, the character screen %dx%d; want one size", play.Width, play.Height, menu.Width, menu.Height)
	}
	_, height := LogicalSize(play.Width, play.Height)
	out := copied(play)
	for _, row := range rows {
		top, bottom := block(row, play.Height, height)
		copy(out.Pix[top*out.Width:bottom*out.Width], menu.Pix[top*menu.Width:bottom*menu.Width])
	}
	return out
}

// Play that happens to show the panels' profiles on one or two of the five
// centre rows, and only there, stays Playing: the rows are those of a
// character screen of the same size copied in whole (every stretch matches
// on them). Pins that a Menu still needs most of the rows, not the best one.
// Windowed towns at 1280x720 and 1600x900, and the Diablo.run play
// screenshots with the 1920x1080 character screen resized to their size.
func TestClassifyKeepsPlayWithOneOrTwoCharacterScreenRowsAsPlaying(t *testing.T) {
	menus := map[string]redFrame{}
	for _, list := range oneOfEachSize()[1:] {
		shot := list.withCharacters(loadRed(t, list.file), list.full())
		menus[fmt.Sprintf("%dx%d", shot.Width, shot.Height)] = shot
	}
	plays := slices.Clone(windowedTownShots)
	fullscreenMenu := fullscreenList.withCharacters(loadRed(t, fullscreenList.file), fullscreenList.full())
	for _, shot := range screenshots {
		if shot.loading {
			continue
		}
		plays = append(plays, shot.file)
	}
	rowSets := [][]int{{0}, {1}, {2}, {3}, {4}, {0, 1}, {1, 3}, {2, 4}, {0, 4}}
	for _, file := range plays {
		play := loadRed(t, file)
		size := fmt.Sprintf("%dx%d", play.Width, play.Height)
		menu, found := menus[size]
		if !found {
			menu = resized(fullscreenMenu, play.Width, play.Height)
			menus[size] = menu
		}
		rows := menuReadRows(t, play)
		for _, set := range rowSets {
			var picked []int
			for _, index := range set {
				picked = append(picked, rows[index])
			}
			window := menuRowsCopied(t, play, menu, picked)
			t.Run(fmt.Sprintf("%s/character screen on rows %v", file, set), func(t *testing.T) {
				classifyCheaply(t, window, Playing)
			})
		}
	}
}
