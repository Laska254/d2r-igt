package detect

import (
	"fmt"
	"slices"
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
// untouched (Offline list, character standing); the rim check of #40 missed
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

// Synthetic character screens draw the stored profiles (menuStretches) on the
// five centre rows of a flat 1600x900 frame: one light-or-dark pixel per
// profile value, where the stretch is read, so a shift of a few columns or a
// wrong shape shows. The frame is 10 logical pixels per reference pixel, so
// the places are exact.
const (
	synthWidth, synthHeight = 1600, 900
	synthScene              = 40
)

// synthDraw says how one stretch is drawn on one centre row: its value at an
// index, and the columns it is moved by.
type synthDraw func(stretch menuStretch, row, index int) (value float64, shift int, drawn bool)

// synthFrame draws every stretch of menuStretches as draw says, on the centre
// rows.
func synthFrame(t *testing.T, draw synthDraw) *pixelFrame {
	t.Helper()
	frame := newPixelFrame(t, synthWidth, synthHeight)
	frame.fill(0, 0, synthWidth, synthHeight, synthScene)
	area := gameArea{width: synthWidth, height: synthHeight}
	for rowIndex, row := range area.menuRows() {
		for _, stretch := range menuStretches {
			for index := range stretch.profile {
				value, shift, drawn := draw(stretch, rowIndex, index)
				if !drawn {
					continue
				}
				column := area.stretchColumn(stretch, index, shift)
				frame.fill(column, row, column+1, row+1, uint8(value))
			}
		}
	}
	return frame
}

// profileOf draws the stretch as stored, unmoved.
func profileOf(stretch menuStretch, _, index int) (float64, int, bool) {
	return stretch.profile[index], 0, true
}

// only draws the stretches keep says yes to, as stored.
func only(keep func(stretch menuStretch, position int) bool) synthDraw {
	return func(stretch menuStretch, row, index int) (float64, int, bool) {
		for position, candidate := range menuStretches {
			if candidate.fromRight == stretch.fromRight && candidate.start == stretch.start {
				return stretch.profile[index], 0, keep(stretch, position)
			}
		}
		return 0, 0, false
	}
}

// With every stretch drawn as stored the frame is a Menu: the other tests
// of this section change one thing from it.
func TestClassifyFindsTheStoredProfilesAsAMenu(t *testing.T) {
	if got := Classify(synthFrame(t, profileOf)); got != Menu {
		t.Errorf("Classify = %v, want Menu", got)
	}
}

// Both panels and every one of their stretches are needed.
func TestClassifyTakesPartOfTheStretchesForPlay(t *testing.T) {
	tests := map[string]func(stretch menuStretch, position int) bool{
		"left panel only":       func(stretch menuStretch, _ int) bool { return !stretch.fromRight },
		"left outer frame only": func(_ menuStretch, position int) bool { return position == 0 },
		"right panel only":      func(stretch menuStretch, _ int) bool { return stretch.fromRight },
		"inner rim only":        func(_ menuStretch, position int) bool { return position == 1 },
		"outer frames only":     func(_ menuStretch, position int) bool { return position == 0 || position == 2 },
		"all but the first one": func(_ menuStretch, position int) bool { return position != 0 },
	}
	for name, keep := range tests {
		t.Run(name, func(t *testing.T) {
			if got := Classify(synthFrame(t, only(keep))); got != Playing {
				t.Errorf("Classify = %v, want Playing", got)
			}
		})
	}
}

// The profiles must show on most of the five rows, at one common shift. (One
// spoiled row is allowed: TestClassifyFindsTheStoredProfilesWithOneSpoiledRowAsAMenu.
// Whether two are is left open; these cases spoil three or more.)
func TestClassifyNeedsMostRowsAtOneShift(t *testing.T) {
	tests := map[string]synthDraw{
		"2 of 5 rows": func(stretch menuStretch, row, index int) (float64, int, bool) {
			return stretch.profile[index], 0, row == 1 || row == 3
		},
		"first row only": func(stretch menuStretch, row, index int) (float64, int, bool) {
			return stretch.profile[index], 0, row == 0
		},
		"three rows moved past menuShift": func(stretch menuStretch, row, index int) (float64, int, bool) {
			if row >= 2 {
				return stretch.profile[index], menuShift + 1, true
			}
			return stretch.profile[index], 0, true
		},
		"rows at two shifts, each within menuShift, one row missing": func(stretch menuStretch, row, index int) (float64, int, bool) {
			switch row {
			case 0, 1:
				return stretch.profile[index], 0, true
			case 2, 3:
				return stretch.profile[index], menuShift, true
			}
			return 0, 0, false
		},
	}
	for name, draw := range tests {
		t.Run(name, func(t *testing.T) {
			if got := Classify(synthFrame(t, draw)); got != Playing {
				t.Errorf("Classify = %v, want Playing", got)
			}
		})
	}
}

// rowSpoils are the ways one row of one stretch is spoiled, as the
// character screen spoils it: the darkest value of the stretch lit (58 to 93,
// as the right panel's dark column reads on the spoiled row), alone or with
// the value beside it, the other values as stored.
var rowSpoils = []struct {
	name string
	draw func(stretch menuStretch, index int) (value float64, shift int, drawn bool)
}{
	{"darkest value lit to 58", litDarkest(58, false)},
	{"darkest value lit to 76", litDarkest(76, false)},
	{"darkest value lit to 93", litDarkest(93, false)},
	{"darkest value and the one beside it lit to 93", litDarkest(93, true)},
}

// litDarkest returns a rowSpoils draw that sets the stretch's darkest value,
// and with beside the value next to it inside the stretch, to value.
func litDarkest(value float64, beside bool) func(menuStretch, int) (float64, int, bool) {
	return func(stretch menuStretch, index int) (float64, int, bool) {
		dark := slices.Index(stretch.profile, slices.Min(stretch.profile))
		next := dark + 1
		if next == len(stretch.profile) {
			next = dark - 1
		}
		if index == dark || (beside && index == next) {
			return value, 0, true
		}
		return stretch.profile[index], 0, true
	}
}

// One row of one stretch spoiled the way the character screen spoils it,
// whichever stretch and row, with everything else as stored, is still a
// Menu: the character screen lights a row for a moment while the runner
// changes the selected Character. A row unlike the others in any other way
// (missing, reversed, moved) is not asked for: moved town play shows such
// rows.
func TestClassifyFindsTheStoredProfilesWithOneSpoiledRowAsAMenu(t *testing.T) {
	for position, spoiledStretch := range menuStretches {
		for spoiledRow := range len(centreProbes) {
			for _, spoil := range rowSpoils {
				draw := func(stretch menuStretch, row, index int) (float64, int, bool) {
					if row == spoiledRow && stretch.fromRight == spoiledStretch.fromRight && stretch.start == spoiledStretch.start {
						return spoil.draw(stretch, index)
					}
					return stretch.profile[index], 0, true
				}
				t.Run(fmt.Sprintf("stretch %d/row %d/%s", position, spoiledRow, spoil.name), func(t *testing.T) {
					if got := Classify(synthFrame(t, draw)); got != Menu {
						t.Errorf("Classify = %v, want Menu", got)
					}
				})
			}
		}
	}
}

// All rows at one shift within menuShift towards the inside are still a Menu:
// the slack is real. (Away from the edge, the right panel's outer frame, which
// starts at the last column, has no room.)
func TestClassifyAllowsOneCommonShiftWithinMenuShift(t *testing.T) {
	for shift := 0; shift <= menuShift; shift++ {
		draw := func(stretch menuStretch, _, index int) (float64, int, bool) {
			return stretch.profile[index], shift, true
		}
		if got := Classify(synthFrame(t, draw)); got != Menu {
			t.Errorf("shift %d: Classify = %v, want Menu", shift, got)
		}
	}
}

// rotated returns the profile with its first values moved to the end: as much
// contrast, another shape. The rotation chosen is the first whose correlation
// with the profile lies between a loose menuMatch (-0.5) and menuMatch, so
// that both a lowered menuMatch and a missing correlation check show.
func rotated(t *testing.T, profile []float64) []float64 {
	t.Helper()
	for by := 1; by < len(profile); by++ {
		other := append(append([]float64{}, profile[by:]...), profile[:by]...)
		if r := pearson(other, profile); r > -0.5 && r < menuMatch {
			return other
		}
	}
	t.Fatalf("no rotation of %v correlates between -0.5 and %.1f", profile, menuMatch)
	return nil
}

// One stretch with contrast but the wrong shape ends the Menu, whichever it is,
// while the others are right.
func TestClassifyTakesAStretchOfTheWrongShapeForPlay(t *testing.T) {
	for wrong, stretch := range menuStretches {
		other := rotated(t, stretch.profile)
		draw := func(candidate menuStretch, _, index int) (float64, int, bool) {
			if candidate.fromRight == stretch.fromRight && candidate.start == stretch.start {
				return other[index], 0, true
			}
			return candidate.profile[index], 0, true
		}
		t.Run(fmt.Sprint("stretch ", wrong), func(t *testing.T) {
			if got := Classify(synthFrame(t, draw)); got != Playing {
				t.Errorf("Classify = %v, want Playing", got)
			}
		})
	}
}

// One stretch of the right shape but flatter than its minRange ends the Menu: it
// is noise, not a panel.
func TestClassifyTakesAFlatStretchOfTheRightShapeForPlay(t *testing.T) {
	for flat, stretch := range menuStretches {
		draw := func(candidate menuStretch, _, index int) (float64, int, bool) {
			value := candidate.profile[index]
			if candidate.fromRight == stretch.fromRight && candidate.start == stretch.start {
				// A quarter of the contrast, drawn around 50: a range of about 9
				// and 15 on the left (under 20), 6 on the right (under 12).
				value = 50 + (value-50)/4
			}
			return value, 0, true
		}
		t.Run(fmt.Sprint("stretch ", flat), func(t *testing.T) {
			if got := Classify(synthFrame(t, draw)); got != Playing {
				t.Errorf("Classify = %v, want Playing", got)
			}
		})
	}
}
