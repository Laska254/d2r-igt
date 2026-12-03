package detect

import (
	"fmt"
	"slices"
	"testing"
)

// The frame Wine draws inside a Windowed Game Window, measured on a
// 1920x1048 capture under GNOME, Xwayland and Proton (#38): red values from
// the outside in. On top, 4 light rows, a blue title bar and 3 shaded rows,
// so the middle column's first dark pixel is at row 32; on the left, right
// and bottom a 6 px light border. The game area inside is 1908x1010.
var (
	wineTopLight      = []uint8{227, 255, 255, 255}
	wineTopShade      = []uint8{245, 166, 106}
	wineBorder        = []uint8{227, 255, 255, 245, 166, 106}
	wineTitleBarRed   = uint8(50)
	wineTitleBarRows  = 25
	wineTopRows       = len(wineTopLight) + wineTitleBarRows + len(wineTopShade)
	wineBorderColumns = len(wineBorder)
)

// wineFramed returns a Windowed Game Window whose game area is the
// screenshot, at the screenshot's size: Wine's frame is drawn around it at
// the size measured, so the window is 12 px wider and 38 px higher.
func wineFramed(game redFrame) redFrame {
	side := wineBorderColumns
	width, height := game.Width+2*side, game.Height+wineTopRows+side
	framed := redFrame{Width: width, Height: height, Pix: make([]uint8, width*height)}
	fillRow := func(row, left, right int, red uint8) {
		for column := left; column < right; column++ {
			framed.Pix[row*width+column] = red
		}
	}
	for row := range height {
		for depth, red := range wineBorder {
			framed.Pix[row*width+depth] = red
			framed.Pix[row*width+width-1-depth] = red
		}
	}
	for depth, red := range wineBorder {
		fillRow(height-1-depth, 0, width, red)
	}
	for row, red := range wineTopLight {
		fillRow(row, 0, width, red)
	}
	for row := range wineTitleBarRows {
		fillRow(len(wineTopLight)+row, side, width-side, wineTitleBarRed)
	}
	for depth, red := range wineTopShade {
		fillRow(len(wineTopLight)+wineTitleBarRows+depth, side, width-side, red)
	}
	for row := range game.Height {
		copy(framed.Pix[(wineTopRows+row)*width+side:], game.Pix[row*game.Width:(row+1)*game.Width])
	}
	return framed
}

// The helper draws the frame measured on the real capture: a 1908x1010 game
// area gives a 1920x1048 window whose middle column turns dark at row 32.
func TestWineFramedDrawsTheMeasuredFrame(t *testing.T) {
	game := redFrame{Width: 1908, Height: 1010, Pix: make([]uint8, 1908*1010)}
	framed := wineFramed(game)
	if framed.Width != 1920 || framed.Height != 1048 || len(framed.Pix) != 1920*1048 {
		t.Fatalf("size = %dx%d (%d values), want 1920x1048", framed.Width, framed.Height, len(framed.Pix))
	}
	middleColumn := make([]uint8, framed.Height)
	for row := range middleColumn {
		middleColumn[row] = framed.At(framed.Width/2, row)
	}
	if got := firstDark(middleColumn); got != 32 {
		t.Errorf("middle column's first dark pixel at row %d, want 32", got)
	}
	wantTop := slices.Concat(wineTopLight, slices.Repeat([]uint8{wineTitleBarRed}, wineTitleBarRows), wineTopShade)
	if got := middleColumn[:32]; !slices.Equal(got, wantTop) {
		t.Errorf("middle column's top = %v, want %v", got, wantTop)
	}
	middleRow := framed.Pix[framed.Height/2*framed.Width : (framed.Height/2+1)*framed.Width]
	for depth, red := range wineBorder {
		if got := middleRow[depth]; got != red {
			t.Errorf("left border at depth %d = %d, want %d", depth, got, red)
		}
		if got := middleRow[framed.Width-1-depth]; got != red {
			t.Errorf("right border at depth %d = %d, want %d", depth, got, red)
		}
		if got := middleColumn[framed.Height-1-depth]; got != red {
			t.Errorf("bottom border at depth %d = %d, want %d", depth, got, red)
		}
	}
	if middleRow[6] != 0 || middleRow[framed.Width-7] != 0 || middleColumn[32] != 0 || middleColumn[framed.Height-7] != 0 {
		t.Error("the game area's edge pixels are not the game's")
	}

	small := redFrame{Width: 5, Height: 3, Pix: make([]uint8, 15)}
	for index := range small.Pix {
		small.Pix[index] = uint8(index + 1)
	}
	framed = wineFramed(small)
	if framed.Width != 17 || framed.Height != 41 {
		t.Fatalf("5x3 game framed to %dx%d, want 17x41", framed.Width, framed.Height)
	}
	for row := range small.Height {
		for column := range small.Width {
			if got, want := framed.At(6+column, 32+row), small.At(column, row); got != want {
				t.Errorf("game pixel (%d,%d) framed = %d, want %d", column, row, got, want)
			}
		}
	}
}

// Every test screenshot, as the game area of a Windowed Game Window, gives
// the same answer as without Wine's frame.
func TestLoadingFindsTheGameAreaInsideAWineFrame(t *testing.T) {
	for _, screenshot := range screenshots {
		t.Run(screenshot.file, func(t *testing.T) {
			frame := downscale(t, wineFramed(loadRed(t, screenshot.file)))
			if got := isLoading(frame); got != screenshot.loading {
				t.Errorf("Loading = %v, want %v", got, screenshot.loading)
			}
		})
	}
}

// The same through a SampledFrame at every step in use, with no error.
func TestSampledFrameInAWineFrameMatchesDiabloRunAtSteps1To3(t *testing.T) {
	for _, screenshot := range screenshots {
		pixels := wineFramed(loadRed(t, screenshot.file))
		for _, step := range []int{1, 2, 3} {
			t.Run(fmt.Sprintf("%s/step %d", screenshot.file, step), func(t *testing.T) {
				source := &fakeSource{t: t, width: pixels.Width, height: pixels.Height, red: pixels.At}
				frame := NewSampledFrame(source, step)
				if got := isLoading(frame); got != screenshot.loading {
					t.Errorf("Loading = %v, want %v", got, screenshot.loading)
				}
				if err := frame.Err(); err != nil {
					t.Errorf("Err = %v, want nil", err)
				}
			})
		}
	}
}

// Finding the border costs no round trip (ADR-0001): a Check in a Wine
// frame is still at most two batches, the first holding the middle row.
func TestSampledCheckInAWineFrameMakesAtMostTwoBatches(t *testing.T) {
	for _, screenshot := range screenshots {
		pixels := wineFramed(loadRed(t, screenshot.file))
		for _, step := range []int{1, 2, 3} {
			t.Run(fmt.Sprintf("%s/step %d", screenshot.file, step), func(t *testing.T) {
				source := &fakeSource{t: t, width: pixels.Width, height: pixels.Height, red: pixels.At}
				if got := isLoading(NewSampledFrame(source, step)); got != screenshot.loading {
					t.Errorf("Loading = %v, want %v", got, screenshot.loading)
				}
				checkCheckBatches(t, source)
			})
		}
	}
}

// edgeLight is the red value of the light bands borderedBox draws.
const edgeLight = 230

// borderedBox returns a 160x90 frame with light bands of the given widths
// across the top (a title bar) and down the left, right and bottom edges,
// and a Loading Screen's current-look centre box in the dark game area
// they leave, sized and placed from the game area's size. Were every band
// taken for a border, each frame would be a Loading Screen.
func borderedBox(t testing.TB, top, left, right, bottom int) *pixelFrame {
	t.Helper()
	const width, height = 160, 90
	frame := newPixelFrame(t, width, height)
	frame.fill(0, 0, width, top, edgeLight)
	frame.fill(0, 0, left, height, edgeLight)
	frame.fill(width-right, 0, width, height, edgeLight)
	frame.fill(0, height-bottom, width, height, edgeLight)
	gameWidth, gameHeight := width-left-right, height-top-bottom
	margin := int(centreMargin*float64(gameHeight) + 0.5)
	boxWidth := int(currentBoxRatio*float64(gameHeight) + 0.5)
	boxLeft := left + (gameWidth-boxWidth)/2
	frame.fill(boxLeft, top+margin, boxLeft+boxWidth, top+gameHeight-margin, 255)
	return frame
}

// A light border on the left, right and bottom is skipped like the title
// bar when it is at most 2% of the logical frame's width (left, right) or
// height (bottom), rounded up: 4 columns and 2 rows of a 160x90 frame. One
// more and it is lit scenery, so the margins are measured from the frame's
// edge and the box is not found.
func TestLoadingSkipsALightBorderOfAtMost2Percent(t *testing.T) {
	tests := []struct {
		name                     string
		top, left, right, bottom int
		loading                  bool
	}{
		{"no border", 0, 0, 0, 0, true},
		{"1 px left, right and bottom", 0, 1, 1, 1, true},
		{"4 px left and right, 2 px bottom", 0, 4, 4, 2, true},
		{"4 px left only", 0, 4, 0, 0, true},
		{"2 px bottom only", 0, 0, 0, 2, true},
		{"under a title bar", 6, 4, 4, 2, true},
		{"5 px left", 0, 5, 4, 2, false},
		{"5 px right", 0, 4, 5, 2, false},
		{"3 px bottom", 0, 4, 4, 3, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			frame := borderedBox(t, tc.top, tc.left, tc.right, tc.bottom)
			if got := isLoading(frame); got != tc.loading {
				t.Errorf("Loading = %v, want %v", got, tc.loading)
			}
		})
	}
}

// Lit scenery touching an edge is never taken for a border: each frame
// below would be a Loading Screen if its wide band were skipped, so the
// answer differs with and without the limit. The 4 px band is a border.
func TestLoadingTakesNoBorderFromLitSceneryAtAnEdge(t *testing.T) {
	tests := []struct {
		name                string
		left, right, bottom int
		loading             bool
	}{
		{"a light border 4 px wide on the left", 4, 0, 0, true},
		{"lit scenery 40 px wide on the left", 40, 0, 0, false},
		{"lit scenery 40 px wide on the right", 0, 40, 0, false},
		{"lit scenery 20 px high at the bottom", 0, 0, 20, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			frame := borderedBox(t, 0, tc.left, tc.right, tc.bottom)
			if got := isLoading(frame); got != tc.loading {
				t.Errorf("Loading = %v, want %v", got, tc.loading)
			}
		})
	}
}

// BenchmarkSampledCheckInAWineFrame is one Check at step 2 on a framed
// 2560x1440 Loading Screen (F7).
func BenchmarkSampledCheckInAWineFrame(b *testing.B) {
	pixels := wineFramed(loadRed(b, "2560x1440-4-tick-screen-space-door.png"))
	source := &fakeSource{t: b, width: pixels.Width, height: pixels.Height, red: pixels.At}
	b.ResetTimer()
	for range b.N {
		source.batches = source.batches[:0]
		isLoading(NewSampledFrame(source, 2))
	}
}
