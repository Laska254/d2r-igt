package detect

import (
	"fmt"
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

// The character screen is animated (fire, fog, the idle character), so a Menu
// is called on every frame of it, not on some. Each capture is a different
// moment of the idle animation, Windowed 1280x720 inside Wine's frame, taken
// untouched (Offline list, character standing); the current Classify missed
// each of them at one or more steps.
func TestClassifyFindsEveryFrameOfTheAnimatedCharacterScreenAsAMenu(t *testing.T) {
	for index := 1; index <= 6; index++ {
		file := fmt.Sprintf("1292x758-windowed-menu-anim-%d.png", index)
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

// Synthetic frames for the one-sided and HUD rules. The frame is 1600x900
// with no dark pixel in its middle row and column, so the whole frame is the
// game area. A lit side is a light column on a row at 350 thousandths of the
// height from the left edge (left) or the right edge (right) on a darker scene.
const (
	synthWidth, synthHeight = 1600, 900
	synthRimOffset          = 315 // 350 thousandths of 900
	synthScene, synthRim    = 60, 120
)

// synthRows returns the centre rows (what the Loading Screen reads for its
// centre box) and the two logo rows, which lie on the HUD in play.
func synthRows() (centre []int, hud []int) {
	area := gameArea{width: synthWidth, height: synthHeight}
	for _, thousandths := range centreProbes {
		centre = append(centre, area.row(thousandths))
	}
	return centre, []int{area.row(logoNearRow), area.row(logoFarRow)}
}

// litRows returns the set of rows a side is lit on.
func litRows(rows ...[]int) map[int]bool {
	lit := map[int]bool{}
	for _, group := range rows {
		for _, row := range group {
			lit[row] = true
		}
	}
	return lit
}

// synthMenu draws a frame with a light column on the left and right side on
// the given rows.
func synthMenu(t *testing.T, left, right map[int]bool) *pixelFrame {
	t.Helper()
	frame := newPixelFrame(t, synthWidth, synthHeight)
	frame.fill(0, 0, synthWidth, synthHeight, synthScene)
	centre, hud := synthRows()
	for _, row := range append(centre, hud...) {
		if left[row] {
			frame.fill(synthRimOffset, row, synthRimOffset+1, row+1, synthRim)
		}
		if right[row] {
			column := synthWidth - 1 - synthRimOffset
			frame.fill(column, row, column+1, row+1, synthRim)
		}
	}
	return frame
}

// One lit side alone is play, whatever the Menu cue is: the left shows on
// every row and the right nowhere, and the other way round.
func TestClassifyTakesOneLitPanelAloneForPlay(t *testing.T) {
	centre, hud := synthRows()
	all := litRows(centre, hud)
	none := litRows()
	for name, frame := range map[string]*pixelFrame{
		"left only":  synthMenu(t, all, none),
		"right only": synthMenu(t, none, all),
	} {
		if got := Classify(frame); got != Playing {
			t.Errorf("%s: Classify = %v, want Playing", name, got)
		}
	}
}

// The HUD lights both sides in play: light on the two logo rows, alone or
// with part of the centre rows, is no Menu.
func TestClassifyTakesLitHudRowsForPlay(t *testing.T) {
	centre, hud := synthRows()
	four := litRows(centre[:4], hud)
	tests := []struct {
		name        string
		left, right map[int]bool
	}{
		{"HUD rows only", litRows(hud), litRows(hud)},
		{"4 of 5 centre rows each side, HUD lit", four, four},
		{"4 of 5 on the left only, HUD lit", four, litRows(centre, hud)},
		{"4 of 5 on the right only, HUD lit", litRows(centre, hud), four},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := Classify(synthMenu(t, test.left, test.right)); got != Playing {
				t.Errorf("Classify = %v, want Playing", got)
			}
		})
	}
}
