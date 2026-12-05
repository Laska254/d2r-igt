package detect

import (
	"fmt"
	"slices"
	"testing"
)

// The character screen holds a list of characters on its right
// panel. Its first entries sit above the rows a Check reads, so the
// captures in testdata, with one or two characters, never show an entry on
// those rows; a list of five or more covers them. Such a screen must still be
// a Menu, or Game Time is not resumed and an armed Run not started after a
// crash rejoin.
//
// No capture of a long list is committed: the Online character screen shows
// the user's Character names (user decision 2026-12-04). The long lists below
// are drawn on the existing captures by copying an entry of their own list
// down the list, one pitch apart, as the game draws them.

// characterList says where a character screen of testdata shows its list and
// its panels, in the screenshot's own pixels.
type characterList struct {
	file string
	// left and right bound the columns of the list's entries; the scroll bar
	// right of them is left alone.
	left, right int
	// top is the first entry's first row, bottom the row below the list;
	// pitch is the rows from one entry to the next.
	top, bottom, pitch int
	// shown is how many entries the screenshot already shows.
	shown int
	// sceneLeft and sceneRight bound the scene between the two panels: the
	// left panel ends just before sceneLeft, the right one starts at
	// sceneRight.
	sceneLeft, sceneRight int
	// gameLeft, gameTop, gameRight and gameBottom bound the game inside any
	// Wine frame.
	gameLeft, gameTop, gameRight, gameBottom int
}

// windowed1280 is the geometry of every 1292x758 Windowed character screen:
// a 1280x720 game inside Wine's frame, two characters listed.
func windowed1280(file string) characterList {
	return characterList{
		file: file, left: 1044, right: 1249, top: 82, bottom: 628, pitch: 61, shown: 2,
		sceneLeft: 274, sceneRight: 1019, gameLeft: 6, gameTop: 32, gameRight: 1286, gameBottom: 752,
	}
}

// fullscreenList is the 1920x1080 character screen with one character
// selected, the one a Run sees after save & exit.
var fullscreenList = characterList{
	file: "1920x1080-menu-select.png", left: 1557, right: 1866, top: 74, bottom: 894, pitch: 92, shown: 1,
	sceneLeft: 402, sceneRight: 1520, gameLeft: 0, gameTop: 0, gameRight: 1920, gameBottom: 1080,
}

// windowedLists are the Windowed character screens: 1280x720 (still and six
// moments of its animation) and 1600x900, each inside Wine's frame.
func windowedLists() []characterList {
	lists := []characterList{windowed1280("1292x758-windowed-menu.png")}
	for index := 1; index <= 6; index++ {
		lists = append(lists, windowed1280(fmt.Sprintf("1292x758-windowed-menu-anim-%d.png", index)))
	}
	return append(lists, windowed1600)
}

// windowed1600 is the 1612x938 Windowed character screen: a 1600x900 game
// inside Wine's frame, two characters listed.
var windowed1600 = characterList{
	file: "1612x938-windowed-menu.png", left: 1303, right: 1560, top: 93, bottom: 777, pitch: 77, shown: 2,
	sceneLeft: 341, sceneRight: 1272, gameLeft: 6, gameTop: 32, gameRight: 1606, gameBottom: 932,
}

// oneOfEachSize is the character screen at each size captured: Fullscreen
// 1920x1080 and Windowed 1280x720 and 1600x900.
func oneOfEachSize() []characterList {
	return []characterList{fullscreenList, windowed1280("1292x758-windowed-menu.png"), windowed1600}
}

// full is how many entries the list shows when it is full, the last one cut
// off by the list's bottom edge.
func (list characterList) full() int {
	return (list.bottom - list.top + list.pitch - 1) / list.pitch
}

// copied returns a copy of shot, so that drawing on it leaves shot as loaded.
func copied(shot redFrame) redFrame {
	return redFrame{Width: shot.Width, Height: shot.Height, Pix: slices.Clone(shot.Pix)}
}

// drawEntries returns shot with copies of its entry number source (0 is the
// first) drawn count times down the list, the first at row first and each
// next one a pitch lower. Rows outside the list are not drawn.
func (list characterList) drawEntries(shot redFrame, source, first, count int) redFrame {
	out := copied(shot)
	from := list.top + source*list.pitch
	for entry := range count {
		for line := range list.pitch {
			row := first + entry*list.pitch + line
			if row < list.top || row >= list.bottom {
				continue
			}
			copy(out.Pix[row*out.Width+list.left:row*out.Width+list.right],
				shot.Pix[(from+line)*shot.Width+list.left:(from+line)*shot.Width+list.right])
		}
	}
	return out
}

// withCharacters returns shot, the list's screenshot, with count characters
// listed from the top: count copies of its first entry.
func (list characterList) withCharacters(shot redFrame, count int) redFrame {
	return list.drawEntries(shot, 0, list.top, count)
}

// scrolled returns shot, the list's screenshot, with a full list scrolled by
// offset rows: copies of entry source fill the list, the first cut off by its
// top edge unless offset is 0.
func (list characterList) scrolled(shot redFrame, source, offset int) redFrame {
	first := list.top + offset
	if offset > 0 {
		first -= list.pitch
	}
	return list.drawEntries(shot, source, first, list.full()+1)
}

// painted returns shot with every pixel of columns [left, right) on the
// list's rows set by paint, from its position.
func (list characterList) painted(shot redFrame, left, right int, paint func(column, row int) uint8) redFrame {
	out := copied(shot)
	for row := list.top; row < list.bottom; row++ {
		for column := left; column < right; column++ {
			out.Pix[row*out.Width+column] = paint(column, row)
		}
	}
	return out
}

// fullscreenVariants are the ways the 1920x1080 character screen is shown:
// at its size, downscaled to 1280x720, and inside a Wine frame at 1920x1080,
// 1280x720 and 1600x900, as in TestClassifyFindsTheCharacterScreenAsAMenu.
var fullscreenVariants = []struct {
	name string
	show func(redFrame) redFrame
}{
	{"native", func(shot redFrame) redFrame { return shot }},
	{"1280x720", func(shot redFrame) redFrame { return resized(shot, 1280, 720) }},
	{"wine frame", wineFramed},
	{"1280x720 wine frame", func(shot redFrame) redFrame { return wineFramed(resized(shot, 1280, 720)) }},
	{"1600x900 wine frame", func(shot redFrame) redFrame { return wineFramed(resized(shot, 1600, 900)) }},
}

// classifyCheaply checks a window's answer as classifyWindow does (area
// average and steps 1 to 3, each Check in at most two batches and a sixth of
// the window), and that at the area average the Check read no more lines than
// the Loading Screen check's budget (TestLoadingReadsOnlyAFewLines): 12
// columns and 12 rows.
func classifyCheaply(t *testing.T, window redFrame, want Screen) {
	t.Helper()
	const maxColumns, maxRows = 12, 12
	frame := downscale(t, window)
	if got := Classify(frame); got != want {
		t.Errorf("Classify at the area average = %v, want %v", got, want)
	}
	for _, step := range []int{1, 2, 3} {
		source := &fakeSource{t: t, width: window.Width, height: window.Height, red: window.At}
		if got := Classify(NewSampledFrame(source, step)); got != want {
			t.Errorf("Classify at step %d = %v, want %v", step, got, want)
		}
		checkCheckBatches(t, source)
	}
	if len(frame.columns) > maxColumns {
		t.Errorf("Classify read %d columns, want at most %d", len(frame.columns), maxColumns)
	}
	if len(frame.rows) > maxRows {
		t.Errorf("Classify read %d rows, want at most %d", len(frame.rows), maxRows)
	}
}

// rowMean returns the mean red value of row over the list's entry columns.
func (list characterList) rowMean(shot redFrame, row int) int {
	sum := 0
	for column := list.left; column < list.right; column++ {
		sum += int(shot.At(column, row))
	}
	return sum / (list.right - list.left)
}

// entryDifference returns the mean absolute difference, over the list's entry
// columns, between the pitch rows from top and the pitch rows lag lower.
func (list characterList) entryDifference(shot redFrame, lag int) float64 {
	sum := 0
	for row := list.top; row < list.top+list.pitch; row++ {
		for column := list.left; column < list.right; column++ {
			difference := int(shot.At(column, row)) - int(shot.At(column, row+lag))
			sum += max(difference, -difference)
		}
	}
	return float64(sum) / float64(list.pitch*(list.right-list.left))
}

// The geometry above is the screenshots' own:
//   - the first entry starts at top, within a row (the dark row between the
//     light edge and the entry's face is rounded to one side or the other at
//     each size): two rows above top lies the light edge over the list (row
//     mean 173 or more on the captures), and the rows after top are the
//     entry's even face (85 to 87);
//   - below the entries the screenshot shows, the list is empty (row mean
//     about 40) for at least half a pitch: the entries end within their pitch;
//   - where two entries are shown, the second is a copy of the first exactly
//     a pitch lower: a pitch lower the rows differ from the first entry by
//     under 10 levels on average (7 to 9 on the captures), at 1 to 4 rows
//     more or less by at least half as much again (15 or more);
//   - the pitch is the same share of the game's height at every size (61 rows
//     at 720), so the Fullscreen capture, which shows one entry, has the
//     pitch the Windowed ones show;
//   - so the fifth entry, the first one a short list does not have, reaches
//     the rows a Check reads, as on the user's long list.
func TestCharacterListGeometryMatchesTheScreenshots(t *testing.T) {
	for _, list := range append([]characterList{fullscreenList}, windowedLists()...) {
		t.Run(list.file, func(t *testing.T) {
			shot := loadRed(t, list.file)
			if list.full() != 9 {
				t.Errorf("a full list holds %d entries, want 9", list.full())
			}
			if got := list.rowMean(shot, list.top-2); got < 150 {
				t.Errorf("row %d, two above the first entry, has mean %d, want the light edge (150 or more)", list.top-2, got)
			}
			for row := list.top + 1; row <= list.top+12; row++ {
				if got := list.rowMean(shot, row); got < 80 || got > 95 {
					t.Errorf("row %d of the first entry has mean %d, want its face (80 to 95)", row, got)
				}
			}
			listEnd := list.top + list.shown*list.pitch
			for row := listEnd; row < listEnd+list.pitch/2; row++ {
				if got := list.rowMean(shot, row); got < 35 || got > 45 {
					t.Errorf("row %d, below the %d entries shown, has mean %d, want the empty list (35 to 45)", row, list.shown, got)
				}
			}
			if list.shown == 2 {
				atPitch := list.entryDifference(shot, list.pitch)
				if atPitch >= 10 {
					t.Errorf("a pitch lower the rows differ from the first entry by %.1f, want under 10", atPitch)
				}
				for lag := list.pitch - 4; lag <= list.pitch+4; lag++ {
					if got := list.entryDifference(shot, lag); lag != list.pitch && got < 1.5*atPitch {
						t.Errorf("%d rows lower the rows differ by %.1f, want at least 1.5 times the %.1f a pitch lower", lag, got, atPitch)
					}
				}
			}
			gameHeight := list.gameBottom - list.gameTop
			if at720 := float64(list.pitch) * 720 / float64(gameHeight); at720 < 60 || at720 > 62 {
				t.Errorf("pitch %d is %.1f rows at a game height of 720, want 61 within a row", list.pitch, at720)
			}
			// The rows a Check reads lie between the first and the last centre
			// probe of the game's height; the fifth entry reaches into them.
			firstRead := list.gameTop + gameHeight*centreProbes[0]/1000
			lastRead := list.gameTop + gameHeight*centreProbes[len(centreProbes)-1]/1000
			if start, end := list.top+4*list.pitch, list.top+5*list.pitch; end <= firstRead || start >= lastRead {
				t.Errorf("the fifth entry spans rows %d to %d, outside the rows read (%d to %d)", start, end, firstRead, lastRead)
			}
			// Every column drawn lies inside the game, right of the scene.
			if list.left <= list.sceneRight || list.right > list.gameRight || list.bottom > list.gameBottom {
				t.Errorf("list %d..%d x %d..%d is not inside the right panel", list.left, list.right, list.top, list.bottom)
			}
		})
	}
}

// A character screen is a Menu however many characters its list holds, from
// the ones the capture shows to a full list, Fullscreen, resized and inside a
// Wine frame, at the area average and at steps 1 to 3 (five or more entries
// cover the rows the Check reads).
func TestClassifyFindsTheCharacterScreenAsAMenuWithAnyNumberOfCharacters(t *testing.T) {
	list := fullscreenList
	captured := loadRed(t, list.file)
	for count := list.shown; count <= list.full(); count++ {
		shot := list.withCharacters(captured, count)
		for _, variant := range fullscreenVariants {
			t.Run(fmt.Sprintf("%s/%d characters/%s", list.file, count, variant.name), func(t *testing.T) {
				classifyCheaply(t, variant.show(shot), Menu)
			})
		}
	}
}

// The same on the Windowed character screens, the 1280x720 one at every
// moment of its animation.
func TestClassifyFindsTheWindowedCharacterScreenAsAMenuWithAnyNumberOfCharacters(t *testing.T) {
	for _, list := range windowedLists() {
		captured := loadRed(t, list.file)
		for count := list.shown; count <= list.full(); count++ {
			t.Run(fmt.Sprintf("%s/%d characters", list.file, count), func(t *testing.T) {
				classifyCheaply(t, list.withCharacters(captured, count), Menu)
			})
		}
	}
}

// A full list scrolled to any position, its entries cut off at the top and
// the bottom, the selected entry or another one on the rows read, is a Menu.
func TestClassifyFindsAScrolledCharacterListAsAMenu(t *testing.T) {
	for _, list := range oneOfEachSize() {
		captured := loadRed(t, list.file)
		for source := range list.shown {
			for _, quarter := range []int{0, 1, 2, 3} {
				offset := quarter * list.pitch / 4
				shot := list.scrolled(captured, source, offset)
				name := fmt.Sprintf("%s/entry %d/scrolled %d rows", list.file, source+1, offset)
				t.Run(name, func(t *testing.T) { classifyCheaply(t, shot, Menu) })
				if list.gameTop == 0 {
					t.Run(name+"/1280x720 wine frame", func(t *testing.T) {
						classifyCheaply(t, wineFramed(resized(shot, 1280, 720)), Menu)
					})
				}
			}
		}
	}
}

// listFills are contents the list's area may hold, from what the game draws
// to anything at all: the Menu does not depend on the list.
var listFills = []struct {
	name  string
	paint func(column, row int) uint8
}{
	{"black", func(_, _ int) uint8 { return 0 }},
	{"grey", func(_, _ int) uint8 { return 128 }},
	{"white", func(_, _ int) uint8 { return 255 }},
	{"vertical stripes", func(column, _ int) uint8 { return uint8(20 + 200*(column/6%2)) }},
	{"horizontal stripes", func(_, row int) uint8 { return uint8(20 + 200*(row/6%2)) }},
	{"checks", func(column, row int) uint8 { return uint8(20 + 200*((column/9+row/9)%2)) }},
}

// Whatever the list's area shows, the screen is a Menu: the Check reads
// nothing of the list's entries (the scroll bar and the panel around them
// stay as captured).
func TestClassifyIgnoresWhatTheCharacterListShows(t *testing.T) {
	captured := map[string]redFrame{}
	for _, list := range oneOfEachSize() {
		captured[list.file] = loadRed(t, list.file)
	}
	for _, fill := range listFills {
		shot := fullscreenList.painted(captured[fullscreenList.file], fullscreenList.left, fullscreenList.right, fill.paint)
		for _, variant := range fullscreenVariants {
			t.Run(fmt.Sprintf("%s/%s/%s", fullscreenList.file, fill.name, variant.name), func(t *testing.T) {
				classifyCheaply(t, variant.show(shot), Menu)
			})
		}
		for _, list := range oneOfEachSize()[1:] {
			t.Run(fmt.Sprintf("%s/%s", list.file, fill.name), func(t *testing.T) {
				classifyCheaply(t, list.painted(captured[list.file], list.left, list.right, fill.paint), Menu)
			})
		}
	}
}

// besideThePanels returns shot with a band of the scene along each panel,
// a ninth of the scene's width, set to the given values (left band, right
// band) on the list's rows: a scene lit or dark next to the panels, as the
// backgrounds of the five acts and the animation show it.
func (list characterList) besideThePanels(shot redFrame, left, right uint8) redFrame {
	band := (list.sceneRight - list.sceneLeft) / 9
	out := list.painted(shot, list.sceneLeft, list.sceneLeft+band, func(_, _ int) uint8 { return left })
	return list.painted(out, list.sceneRight-band, list.sceneRight, func(_, _ int) uint8 { return right })
}

// The scene next to either panel does not decide a Menu: dark, lit or
// bright beside the panels, with the captured list and with a full one, the
// screen is a Menu. (The rims are read, not the scene beside them.)
func TestClassifyIgnoresTheSceneBesideThePanels(t *testing.T) {
	shades := []struct {
		name        string
		left, right uint8
	}{
		{"dark", 10, 10},
		{"lit", 70, 70},
		{"bright", 140, 140},
		{"lit left, dark right", 70, 10},
		{"dark left, lit right", 10, 70},
	}
	for _, list := range oneOfEachSize() {
		captured := loadRed(t, list.file)
		for _, count := range []int{list.shown, list.full()} {
			for _, shade := range shades {
				shot := list.besideThePanels(list.withCharacters(captured, count), shade.left, shade.right)
				name := fmt.Sprintf("%s/%d characters/%s", list.file, count, shade.name)
				t.Run(name, func(t *testing.T) { classifyCheaply(t, shot, Menu) })
				if list.gameTop == 0 {
					t.Run(name+"/1280x720 wine frame", func(t *testing.T) {
						classifyCheaply(t, wineFramed(resized(shot, 1280, 720)), Menu)
					})
				}
			}
		}
	}
}

// withoutPanel returns shot with one panel replaced by the scene next to it,
// on every row of the game: the scene shifted over the panel, as if the
// game were drawn without it.
func (list characterList) withoutPanel(shot redFrame, right bool) redFrame {
	out := copied(shot)
	for row := list.gameTop; row < list.gameBottom; row++ {
		line := out.Pix[row*out.Width : (row+1)*out.Width]
		if right {
			width := list.gameRight - list.sceneRight
			copy(line[list.sceneRight:list.gameRight], shot.Pix[row*shot.Width+list.sceneRight-width:row*shot.Width+list.sceneRight])
		} else {
			width := list.sceneLeft - list.gameLeft
			copy(line[list.gameLeft:list.sceneLeft], shot.Pix[row*shot.Width+list.sceneLeft:row*shot.Width+list.sceneLeft+width])
		}
	}
	return out
}

// With a full list the screen is a Menu, and both panels are still needed:
// the same screen with either panel replaced by the scene is play. A fix
// that reads the left panel only, or reads nothing of the right panel, fails.
func TestClassifyNeedsBothPanelsBesideAFullCharacterList(t *testing.T) {
	for _, list := range oneOfEachSize() {
		shot := list.withCharacters(loadRed(t, list.file), list.full())
		t.Run(list.file+"/full list", func(t *testing.T) { classifyCheaply(t, shot, Menu) })
		t.Run(list.file+"/full list/no right panel", func(t *testing.T) {
			classifyCheaply(t, list.withoutPanel(shot, true), Playing)
		})
		t.Run(list.file+"/full list/no left panel", func(t *testing.T) {
			classifyCheaply(t, list.withoutPanel(shot, false), Playing)
		})
		if list.gameTop == 0 {
			t.Run(list.file+"/full list/1280x720 wine frame", func(t *testing.T) {
				classifyCheaply(t, wineFramed(resized(shot, 1280, 720)), Menu)
			})
			t.Run(list.file+"/full list/1280x720 wine frame/no right panel", func(t *testing.T) {
				classifyCheaply(t, wineFramed(resized(list.withoutPanel(shot, true), 1280, 720)), Playing)
			})
			t.Run(list.file+"/full list/1280x720 wine frame/no left panel", func(t *testing.T) {
				classifyCheaply(t, wineFramed(resized(list.withoutPanel(shot, false), 1280, 720)), Playing)
			})
		}
	}
}

// FuzzClassify runs a Check on frames of any size and content (F10): it
// never panics and never reads a line outside the frame (pixelFrame reports
// that as an error). Seeds: the empty frame, one pixel, odd sizes, and a
// character screen's logical frame with a full list.
func FuzzClassify(f *testing.F) {
	f.Add(0, 0, []byte{})
	f.Add(1, 1, []byte{255})
	f.Add(3, 1, []byte{10, 200, 10})
	f.Add(1, 7, []byte{0, 50, 100, 150, 200, 250, 0})
	f.Add(17, 9, slices.Repeat([]byte{40, 230, 10}, 51))
	full := downscale(f, fullscreenList.drawEntries(loadRed(f, fullscreenList.file), 0, fullscreenList.top, fullscreenList.full()))
	f.Add(full.Width, full.Height, full.Pix)
	f.Fuzz(func(t *testing.T, width, height int, pix []byte) {
		if width < 0 || height < 0 || width > 200 || height > 200 {
			t.Skip("frames are at most LogicalSize's 160 on a side")
		}
		frame := newPixelFrame(t, width, height)
		for index := range frame.Pix {
			if len(pix) > 0 {
				frame.Pix[index] = pix[index%len(pix)]
			}
		}
		switch got := Classify(frame); got {
		case Playing, LoadingScreen, Menu:
		default:
			t.Errorf("Classify = %v, want one of the three Screens", got)
		}
	})
}
