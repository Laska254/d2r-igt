package detect

import (
	"testing"
)

// The Menu screenshots are the user's own captures (issue #40), current
// graphics: the character screen the save & exit trick lands on.
var menuShots = []string{"1920x1080-menu-empty.png", "1920x1080-menu-select.png"}

// resized returns the screenshot scaled to the given size, each pixel the
// average of the screenshot pixels behind it.
func resized(shot redFrame, width, height int) redFrame {
	out := redFrame{Width: width, Height: height, Pix: make([]uint8, width*height)}
	for row := range height {
		top, bottom := row*shot.Height/height, max((row+1)*shot.Height/height, row*shot.Height/height+1)
		for column := range width {
			left, right := column*shot.Width/width, max((column+1)*shot.Width/width, column*shot.Width/width+1)
			var sum, count int
			for r := top; r < bottom; r++ {
				for c := left; c < right; c++ {
					sum += int(shot.At(c, r))
					count++
				}
			}
			out.Pix[row*width+column] = uint8(sum / count)
		}
	}
	return out
}

// classifyWindow checks a window's answer at the area average and at steps
// 1 to 3, each Check in at most two batches.
func classifyWindow(t *testing.T, window redFrame, want Screen) {
	t.Helper()
	if got := Classify(downscale(t, window)); got != want {
		t.Errorf("Classify at the area average = %v, want %v", got, want)
	}
	for _, step := range []int{1, 2, 3} {
		source := &fakeSource{t: t, width: window.Width, height: window.Height, red: window.At}
		if got := Classify(NewSampledFrame(source, step)); got != want {
			t.Errorf("Classify at step %d = %v, want %v", step, got, want)
		}
		checkCheckBatches(t, source)
	}
}

// classifyShot checks a screenshot of testdata/.
func classifyShot(t *testing.T, file string, want Screen) {
	t.Helper()
	classifyWindow(t, loadRed(t, file), want)
}

// Both character screens are a Menu at their size, downscaled to 1280x720
// and inside a Wine frame.
func TestClassifyFindsTheCharacterScreenAsAMenu(t *testing.T) {
	for _, file := range menuShots {
		t.Run(file+"/native", func(t *testing.T) { classifyShot(t, file, Menu) })
		t.Run(file+"/1280x720", func(t *testing.T) {
			classifyWindow(t, resized(loadRed(t, file), 1280, 720), Menu)
		})
		t.Run(file+"/wine frame", func(t *testing.T) {
			classifyWindow(t, wineFramed(loadRed(t, file)), Menu)
		})
		t.Run(file+"/1280x720 wine frame", func(t *testing.T) {
			classifyWindow(t, wineFramed(resized(loadRed(t, file), 1280, 720)), Menu)
		})
		t.Run(file+"/1600x900 wine frame", func(t *testing.T) {
			classifyWindow(t, wineFramed(resized(loadRed(t, file), 1600, 900)), Menu)
		})
	}
}

// The Windowed character screens are the user's own captures (menushot, D2R
// 3.4.95032 under Proton-CachyOS): the whole X11 window with a character
// selected, Offline, already inside Wine's border and title bar.
func TestClassifyFindsTheWindowedCharacterScreenAsAMenu(t *testing.T) {
	for _, file := range []string{"1292x758-windowed-menu.png", "1612x938-windowed-menu.png"} {
		t.Run(file, func(t *testing.T) { classifyShot(t, file, Menu) })
	}
}

// A Loading Screen is still a Loading Screen and a playing screenshot is
// Playing: neither is a Menu, at the area average and at steps 1 to 3.
func TestClassifyKeepsTheLoadingScreenAndPlayingAnswers(t *testing.T) {
	for _, shot := range screenshots {
		want := Playing
		if shot.loading {
			want = LoadingScreen
		}
		t.Run(shot.file, func(t *testing.T) { classifyShot(t, shot.file, want) })
	}
}

// The Windowed town captures are the user's own (Live check of issue #40):
// the whole X11 window (1292x758 or 1612x938), the 1280x720 or 1600x900
// game inside Wine's own border and title bar. Plain play there was once
// called a Menu, which paused Game Time during play.
var windowedTownShots = []string{
	"1292x758-windowed-town-1.png",
	"1292x758-windowed-town-2.png",
	"1292x758-windowed-town-3.png",
	"1292x758-windowed-town-4.png",
	// 1600x900 game inside the same kind of frame.
	"1612x938-windowed-town-1.png",
	"1612x938-windowed-town-2.png",
	"1612x938-windowed-town-3.png",
}

// Walking in town in Windowed mode is Playing, never a Menu, at 1280x720
// and at 1600x900.
func TestClassifyKeepsWindowedTownPlayAsPlaying(t *testing.T) {
	for _, file := range windowedTownShots {
		t.Run(file, func(t *testing.T) { classifyShot(t, file, Playing) })
	}
}

// A frame with no size shows nothing: play.
func TestClassifyOfAnEmptyFrameIsPlaying(t *testing.T) {
	if got := Classify(newPixelFrame(t, 0, 0)); got != Playing {
		t.Errorf("Classify(empty) = %v, want Playing", got)
	}
}

// Synthetic frames for the Menu rule. The frame is 1600x900 with no dark
// pixel in its middle row and column, so the whole frame is the game area.
// A rim is one light column on a row at 350 thousandths of the height from
// the left edge (left panel) or the right edge (right panel), with darker
// stone at 295 and a darker scene inside it.
const (
	synthWidth, synthHeight = 1600, 900
	synthRimOffset          = 315 // 350 thousandths of 900
	synthStoneOffset        = 265 // 295 thousandths of 900
	synthScene, synthRim    = 60, 120
)

// synthRows returns the rows the Menu may read: the centre rows (what the
// Loading Screen reads for its centre box) and the two logo rows, which
// lie on the HUD in play.
func synthRows() (centre []int, hud []int) {
	area := gameArea{width: synthWidth, height: synthHeight}
	for _, thousandths := range centreProbes {
		centre = append(centre, area.row(thousandths))
	}
	return centre, []int{area.row(logoNearRow), area.row(logoFarRow)}
}

// synthPanel says on which rows a side is lit and in which column, as an
// offset from its rim place: lit[row] is whether the rim shows on the
// row, shift[row] how many columns it sits off the place.
type synthPanel struct {
	lit   map[int]bool
	shift map[int]int
}

// litRows returns a panel lit on rows, each straight at the rim place.
func litRows(rows ...[]int) synthPanel {
	panel := synthPanel{lit: map[int]bool{}, shift: map[int]int{}}
	for _, group := range rows {
		for _, row := range group {
			panel.lit[row] = true
		}
	}
	return panel
}

// synthMenu draws a frame with the left and right panel's rims. A lit row
// has a single rim column on dark scene; wide, when true, makes the
// scene inside the rim as light as the rim (a lit block, not a line).
func synthMenu(t *testing.T, left, right synthPanel, wide bool) *pixelFrame {
	t.Helper()
	frame := newPixelFrame(t, synthWidth, synthHeight)
	frame.fill(0, 0, synthWidth, synthHeight, synthScene)
	centre, hud := synthRows()
	for _, row := range append(centre, hud...) {
		if left.lit[row] {
			column := synthRimOffset + left.shift[row]
			frame.fill(column, row, column+1, row+1, synthRim)
			if wide {
				frame.fill(column, row, column+40, row+1, synthRim)
			}
		}
		if right.lit[row] {
			column := synthWidth - 1 - synthRimOffset - right.shift[row]
			frame.fill(column, row, column+1, row+1, synthRim)
			if wide {
				frame.fill(column-39, row, column+1, row+1, synthRim)
			}
		}
	}
	return frame
}

// The synthetic frames are only as good as their control: both panels lit
// on the five centre rows, and nothing else, is a Menu.
func TestClassifyFindsSyntheticRimsOnTheCentreRowsAsAMenu(t *testing.T) {
	centre, hud := synthRows()
	both := litRows(centre)
	for name, frame := range map[string]*pixelFrame{
		"centre rows only":           synthMenu(t, both, both, false),
		"centre rows and the HUD":    synthMenu(t, litRows(centre, hud), litRows(centre, hud), false),
		"centre rows, rims off 1 px": synthMenu(t, shifted(centre, 1), shifted(centre, -1), false),
	} {
		if got := Classify(frame); got != Menu {
			t.Errorf("%s: Classify = %v, want Menu", name, got)
		}
	}
}

// shifted returns a panel lit on rows, every rim the same number of
// columns off the place: still one straight column.
func shifted(rows []int, by int) synthPanel {
	panel := litRows(rows)
	for _, row := range rows {
		panel.shift[row] = by
	}
	return panel
}

// One panel alone is no Menu: the left rim shows on every row, the right
// shows nowhere (finding 12), and the other way round.
func TestClassifyTakesOneLitPanelAloneForPlay(t *testing.T) {
	centre, hud := synthRows()
	all := litRows(centre, hud)
	none := litRows()
	for name, frame := range map[string]*pixelFrame{
		"left only":  synthMenu(t, all, none, false),
		"right only": synthMenu(t, none, all, false),
	} {
		if got := Classify(frame); got != Playing {
			t.Errorf("%s: Classify = %v, want Playing", name, got)
		}
	}
}

// A rim is a vertical line: the lit column must be the same on the rows that
// count. Both panels lit on every row, but the column jumps between rows
// (within the slack of one column either side) is scenery, not a Menu. It
// pins that the rows agree on one column, not that the slack is gone.
func TestClassifyNeedsTheRimInOneStraightColumn(t *testing.T) {
	centre, hud := synthRows()
	rows := append(append([]int{}, centre...), hud...)
	alternating, stepped := litRows(rows), litRows(rows)
	for index, row := range rows {
		alternating.shift[row] = index%3 - 1 // -1, 0, 1, -1, 0, 1, -1
		if index < 4 {
			stepped.shift[row] = -1
		} else {
			stepped.shift[row] = 1
		}
	}
	for name, panel := range map[string]synthPanel{"alternating": alternating, "stepped": stepped} {
		if got := Classify(synthMenu(t, panel, panel, false)); got != Playing {
			t.Errorf("%s: Classify = %v, want Playing", name, got)
		}
	}
}

// A rim is also lighter than the scene on its inner side: a block of light
// (as wide as scenery can be) is no thin line. Both panels lit on every
// row, with the scene inside as light as the rim, is Playing.
func TestClassifyNeedsTheRimLighterThanTheSceneBesideIt(t *testing.T) {
	centre, hud := synthRows()
	all := litRows(centre, hud)
	if got := Classify(synthMenu(t, all, all, true)); got != Playing {
		t.Errorf("Classify(lit blocks) = %v, want Playing", got)
	}
}

// The two logo rows lie on the HUD in play, where both sides show light
// like rims. They are not read for the Menu: with them lit on both sides,
// 4 of the 5 centre rows per side are no Menu, and 5 of 5 is one without
// them.
func TestClassifyDoesNotReadTheHudRowsForAMenu(t *testing.T) {
	centre, hud := synthRows()
	four := litRows(centre[:4], hud)
	five := litRows(centre)
	tests := []struct {
		name        string
		left, right synthPanel
		want        Screen
	}{
		{"4 of 5 centre rows each side, HUD lit", four, four, Playing},
		{"4 of 5 on the left only, HUD lit", four, litRows(centre, hud), Playing},
		{"4 of 5 on the right only, HUD lit", litRows(centre, hud), four, Playing},
		{"5 of 5 centre rows, HUD dark", five, five, Menu},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := Classify(synthMenu(t, test.left, test.right, false)); got != test.want {
				t.Errorf("Classify = %v, want %v", got, test.want)
			}
		})
	}
}
