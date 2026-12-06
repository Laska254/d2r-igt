package detect

import (
	"fmt"
	"testing"
)

// In a Windowed Game Window, Wine's light border
// sits where the panels' outer frames are read, and on the right it alone
// looks enough like the panel's outer frame. Play must then not be called a
// Menu because the scene has one vertical edge where the left panel's rim is
// read, or Game Time pauses during play with -menu-pause on.

// flatWindowedScene returns a Windowed Game Window, Wine's frame around a
// width x height game, showing a flat scene of red value base whose centre
// rows (35% to 65% of the game's height) are 30 levels lighter from logical
// column start of the window on: for blockWidth logical columns, or to the
// game's right edge (a step) when blockWidth is 0.
func flatWindowedScene(width, height int, base uint8, start, blockWidth int) redFrame {
	game := redFrame{Width: width, Height: height, Pix: make([]uint8, width*height)}
	for index := range game.Pix {
		game.Pix[index] = base
	}
	windowWidth := width + 2*wineBorderColumns
	logicalWidth, _ := LogicalSize(windowWidth, height+wineTopRows+wineBorderColumns)
	left, right := start*windowWidth/logicalWidth-wineBorderColumns, width
	if blockWidth > 0 {
		right = (start+blockWidth)*windowWidth/logicalWidth - wineBorderColumns
	}
	for row := height * 35 / 100; row < height*65/100; row++ {
		for column := max(0, left); column < min(width, right); column++ {
			game.Pix[row*width+column] = base + 30
		}
	}
	return wineFramed(game)
}

// The helper lights the columns of the logical column asked for and right of
// it, on the centre rows only, inside the Wine frame.
func TestFlatWindowedSceneLightsTheColumnsAsked(t *testing.T) {
	window := flatWindowedScene(1280, 720, 40, 30, 6)
	if window.Width != 1292 || window.Height != 758 {
		t.Fatalf("window is %dx%d, want 1292x758", window.Width, window.Height)
	}
	logical := downscale(t, window)
	middle := logical.Height / 2
	for column, want := range map[int]uint8{29: 40, 30: 70, 35: 70, 36: 40, 80: 40} {
		if got := logical.Pix[middle*logical.Width+column]; got != want {
			t.Errorf("logical column %d of the middle row = %d, want %d", column, got, want)
		}
	}
	if got := window.At(400, wineTopRows+10); got != 40 {
		t.Errorf("a row above the centre rows = %d, want the flat 40", got)
	}
	step := flatWindowedScene(1600, 900, 5, 27, 0)
	if got := step.At(step.Width-wineBorderColumns-1, wineTopRows+450); got != 35 {
		t.Errorf("a step's last game column = %d, want 35", got)
	}
}

// A flat scene, dark or lit, with a lighter block or a lighter step starting
// at any logical column from 27 to 35 (the left rim's place, the slack of a
// Wine frame and the rounding of the places included), across the centre
// rows, is Playing in a 1280x720 and a 1600x900 Windowed Game Window, at the
// area average and at steps 1 to 3. On main every one of them is Playing;
// with an earlier change for long character lists every one was a Menu.
func TestClassifyKeepsAWindowedFlatSceneWithAnEdgeAtTheLeftRimAsPlaying(t *testing.T) {
	for _, size := range [][2]int{{1280, 720}, {1600, 900}} {
		for _, base := range []uint8{5, 60, 110} {
			for _, shape := range []struct {
				name  string
				width int
			}{{"block", 6}, {"step", 0}} {
				for start := 27; start <= 35; start++ {
					name := fmt.Sprintf("%dx%d/flat %d/%s from logical column %d", size[0], size[1], base, shape.name, start)
					t.Run(name, func(t *testing.T) {
						classifyCheaply(t, flatWindowedScene(size[0], size[1], base, start, shape.width), Playing)
					})
				}
			}
		}
	}
}

// gameOf returns the game inside a Windowed capture of testdata: the
// 1280x720 or 1600x900 game below Wine's title bar and inside its border.
func gameOf(window redFrame) redFrame {
	width, height := window.Width-2*wineBorderColumns, window.Height-wineTopRows-wineBorderColumns
	game := redFrame{Width: width, Height: height, Pix: make([]uint8, width*height)}
	for row := range height {
		start := (wineTopRows+row)*window.Width + wineBorderColumns
		copy(game.Pix[row*width:(row+1)*width], window.Pix[start:start+width])
	}
	return game
}

// moved returns the game with its picture moved left by columns and up by
// rows, wrapped around at the edges: play with the town's pixels in other
// places.
func moved(game redFrame, columns, rows int) redFrame {
	out := redFrame{Width: game.Width, Height: game.Height, Pix: make([]uint8, len(game.Pix))}
	for row := range game.Height {
		from := ((row+rows)%game.Height + game.Height) % game.Height
		for column := range game.Width {
			out.Pix[row*game.Width+column] = game.Pix[from*game.Width+(column+columns)%game.Width]
		}
	}
	return out
}

// The helper takes the game from inside Wine's frame and moves it, wrapping.
func TestGameOfAndMovedKeepThePixels(t *testing.T) {
	window := wineFramed(redFrame{Width: 3, Height: 2, Pix: []uint8{1, 2, 3, 4, 5, 6}})
	game := gameOf(window)
	if game.Width != 3 || game.Height != 2 || fmt.Sprint(game.Pix) != "[1 2 3 4 5 6]" {
		t.Fatalf("gameOf = %dx%d %v, want 3x2 [1 2 3 4 5 6]", game.Width, game.Height, game.Pix)
	}
	if got := moved(game, 1, -1).Pix; fmt.Sprint(got) != "[5 6 4 2 3 1]" {
		t.Errorf("moved(1, -1) = %v, want [5 6 4 2 3 1]", got)
	}
}

// Windowed town play moved within the game is Playing, in Wine's frame, at
// the area average and at steps 1 to 3. These moves of the second 1280x720
// town capture are Playing on main and were a Menu at one step or more with
// an earlier change for long character lists (the left rim and Wine's
// border matched, the right outer stretch scored 0.31 to 0.41).
func TestClassifyKeepsMovedWindowedTownPlayAsPlaying(t *testing.T) {
	game := gameOf(loadRed(t, "1292x758-windowed-town-2.png"))
	for _, columns := range []int{944, 952, 960} {
		t.Run(fmt.Sprintf("moved %d columns left, 40 rows down", columns), func(t *testing.T) {
			classifyCheaply(t, wineFramed(moved(game, columns, -40)), Playing)
		})
	}
}

// More moves of Windowed town play, each Playing when every row must match,
// that a Menu letting one of the five centre rows miss can read as a Menu.
// Leaving out a stretch's worst row whenever the other four agree is not
// enough to tell them from a spoiled character screen: at moved(868, -80),
// step 3, the right stretch's five rows differ by at most 8 in any column
// and the worst one scores just under menuMatch, though its dark column is
// not lit; at moved(956, -20), step 3, the worst row differs from the other
// four in most of its columns, not in the dark column only. One spoiled row
// must not open the door to play.
func TestClassifyKeepsWindowedTownPlayMovedAnywhereAsPlaying(t *testing.T) {
	moves := []struct {
		file          string
		columns, rows int
	}{
		{"1292x758-windowed-town-2.png", 8, 60},
		{"1292x758-windowed-town-2.png", 16, 60},
		{"1292x758-windowed-town-2.png", 868, -80},
		{"1292x758-windowed-town-2.png", 872, -80},
		{"1292x758-windowed-town-2.png", 880, -80},
		{"1292x758-windowed-town-2.png", 952, -20},
		{"1292x758-windowed-town-2.png", 956, -20},
		{"1292x758-windowed-town-2.png", 960, -20},
		{"1292x758-windowed-town-2.png", 968, 20},
		{"1612x938-windowed-town-1.png", 480, -80},
		{"1612x938-windowed-town-1.png", 480, -60},
		{"1612x938-windowed-town-1.png", 488, -60},
	}
	games := map[string]redFrame{}
	for _, move := range moves {
		game, loaded := games[move.file]
		if !loaded {
			game = gameOf(loadRed(t, move.file))
			games[move.file] = game
		}
		t.Run(fmt.Sprintf("%s/moved(%d, %d)", move.file, move.columns, move.rows), func(t *testing.T) {
			classifyCheaply(t, wineFramed(moved(game, move.columns, move.rows)), Playing)
		})
	}
}
