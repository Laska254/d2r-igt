package capture

import (
	"errors"
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"

	"github.com/Laska254/d2r-igt/internal/detect"
)

// Test window and screen sizes. 160x90 is its own logical size, so a
// SampledFrame at step 1 reads it pixel for pixel.
const (
	screenWidth, screenHeight = 320, 200
	gameWidth, gameHeight     = 160, 90
	screenDepth               = 24
)

// patternOf returns the test pattern's red values inside rect, row by row.
func patternOf(rect image.Rectangle) []uint8 {
	out := make([]uint8, 0, rect.Dx()*rect.Dy())
	for row := rect.Min.Y; row < rect.Max.Y; row++ {
		for column := rect.Min.X; column < rect.Max.X; column++ {
			out = append(out, patternRed(column, row))
		}
	}
	return out
}

// wantPattern fails the test unless lines are the test pattern of rects.
func wantPattern(t *testing.T, rects []image.Rectangle, lines [][]uint8) {
	t.Helper()
	if len(lines) != len(rects) {
		t.Fatalf("Rects gave %d lines for %d rectangles", len(lines), len(rects))
	}
	for index, rect := range rects {
		if want := patternOf(rect); !slices.Equal(lines[index], want) {
			t.Errorf("Rects line %d for %v = %v, want %v", index, rect, lines[index], want)
		}
	}
}

func TestOpenReportsWindowSize(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	server.gameWindow(t, gameWidth, gameHeight)

	window := openGame(t)
	if width, height := window.Size(); width != gameWidth || height != gameHeight {
		t.Errorf("Size() = %d, %d, want %d, %d", width, height, gameWidth, gameHeight)
	}
}

func TestRectsReadRedValuesRowByRowInOneBatch(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	server.gameWindow(t, gameWidth, gameHeight)
	window := openGame(t)

	rects := []image.Rectangle{
		image.Rect(0, 0, 1, gameHeight),                    // first column
		image.Rect(gameWidth-1, 0, gameWidth, gameHeight),  // last column
		image.Rect(0, 0, gameWidth, 1),                     // first row
		image.Rect(0, gameHeight-1, gameWidth, gameHeight), // last row
		image.Rect(37, 11, 40, 13),                         // 3x2 block: row by row
		image.Rect(80, 45, 81, 46),                         // one pixel
		image.Rect(0, 0, 1, gameHeight),                    // the same column again
	}
	lines, err := window.Rects(rects)
	if err != nil {
		t.Fatalf("Rects: %v", err)
	}
	wantPattern(t, rects, lines)
}

func TestRectsWithNoRectanglesReadNothing(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	server.gameWindow(t, gameWidth, gameHeight)
	window := openGame(t)

	lines, err := window.Rects(nil)
	if err != nil {
		t.Fatalf("Rects(nil): %v", err)
	}
	if len(lines) != 0 {
		t.Errorf("Rects(nil) gave %d lines, want 0", len(lines))
	}
}

func TestWindowFeedsSampledFrame(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	server.gameWindow(t, gameWidth, gameHeight)
	window := openGame(t)

	var source detect.Source = window
	frame := detect.NewSampledFrame(source, 1)
	for _, column := range []int{0, 59, gameWidth - 1} {
		if got, want := frame.Column(column), patternOf(image.Rect(column, 0, column+1, gameHeight)); !slices.Equal(got, want) {
			t.Errorf("Column(%d) = %v, want %v", column, got, want)
		}
	}
	for _, row := range []int{0, 44, gameHeight - 1} {
		if got, want := frame.Row(row), patternOf(image.Rect(0, row, gameWidth, row+1)); !slices.Equal(got, want) {
			t.Errorf("Row(%d) = %v, want %v", row, got, want)
		}
	}
	if err := frame.Err(); err != nil {
		t.Errorf("frame.Err() = %v, want nil", err)
	}
}

func TestOpenFindsWindowByTitle(t *testing.T) {
	tests := []struct {
		name       string
		properties []string // properties that carry the title
		nested     bool     // inside a mapped, untitled parent (a window manager's frame)
	}{
		{name: "_NET_WM_NAME only", properties: []string{"_NET_WM_NAME"}},
		{name: "WM_NAME only", properties: []string{"WM_NAME"}},
		{name: "both", properties: []string{"_NET_WM_NAME", "WM_NAME"}},
		{name: "inside a frame", properties: []string{"_NET_WM_NAME", "WM_NAME"}, nested: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := startServer(t, screenWidth, screenHeight, screenDepth)
			parent := server.root()
			if test.nested {
				parent = server.createWindow(t, parent, gameWidth+20, gameHeight+40)
				server.show(t, parent)
			}
			game := server.createWindow(t, parent, gameWidth, gameHeight)
			for _, property := range test.properties {
				server.setTitle(t, game, property, gameTitle)
			}
			server.show(t, game)
			server.fill(t, game, gameWidth, gameHeight)

			window := openGame(t)
			rects := []image.Rectangle{image.Rect(0, 0, gameWidth, 1)}
			lines, err := window.Rects(rects)
			if err != nil {
				t.Fatalf("Rects: %v", err)
			}
			wantPattern(t, rects, lines)
		})
	}
}

// A hidden Battle.net window with the Game Window's title must not be picked:
// reading it fails with BadMatch (a bug in the prototype). The hidden one is
// made first, so a tree walk meets it first.
func TestOpenSkipsHiddenWindowWithSameTitle(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	hidden := server.createWindow(t, server.root(), 40, 30)
	server.setTitle(t, hidden, "_NET_WM_NAME", gameTitle)
	server.setTitle(t, hidden, "WM_NAME", gameTitle)
	server.gameWindow(t, gameWidth, gameHeight)

	window := openGame(t)
	if width, height := window.Size(); width != gameWidth || height != gameHeight {
		t.Errorf("Size() = %d, %d, want the shown window's %d, %d", width, height, gameWidth, gameHeight)
	}
	rects := []image.Rectangle{image.Rect(0, 0, 1, gameHeight), image.Rect(0, 5, gameWidth, 6)}
	lines, err := window.Rects(rects)
	if err != nil {
		t.Fatalf("Rects: %v", err)
	}
	wantPattern(t, rects, lines)
}

func TestOpenReturnsErrNotFound(t *testing.T) {
	tests := []struct {
		name  string
		build func(t *testing.T, server *testServer)
	}{
		{name: "no windows", build: func(*testing.T, *testServer) {}},
		{name: "other title", build: func(t *testing.T, server *testServer) {
			window := server.createWindow(t, server.root(), gameWidth, gameHeight)
			server.setTitle(t, window, "_NET_WM_NAME", "Battle.net")
			server.setTitle(t, window, "WM_NAME", "Battle.net")
			server.show(t, window)
		}},
		{name: "title only starts the same", build: func(t *testing.T, server *testServer) {
			window := server.createWindow(t, server.root(), gameWidth, gameHeight)
			server.setTitle(t, window, "WM_NAME", gameTitle+" Launcher")
			server.show(t, window)
		}},
		{name: "untitled window", build: func(t *testing.T, server *testServer) {
			server.show(t, server.createWindow(t, server.root(), gameWidth, gameHeight))
		}},
		{name: "only a hidden window with the title", build: func(t *testing.T, server *testServer) {
			window := server.createWindow(t, server.root(), gameWidth, gameHeight)
			server.setTitle(t, window, "_NET_WM_NAME", gameTitle)
			server.setTitle(t, window, "WM_NAME", gameTitle)
		}},
		{name: "mapped window inside a hidden parent", build: func(t *testing.T, server *testServer) {
			parent := server.createWindow(t, server.root(), gameWidth, gameHeight)
			window := server.createWindow(t, parent, gameWidth, gameHeight)
			server.setTitle(t, window, "WM_NAME", gameTitle)
			server.show(t, window) // unviewable: its parent is not mapped
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := startServer(t, screenWidth, screenHeight, screenDepth)
			test.build(t, server)

			window, err := Open(gameTitle)
			wantNotFound(t, window, err)
		})
	}
}

func TestOpenFailsWithoutDisplayServer(t *testing.T) {
	t.Setenv("DISPLAY", ":4093") // no server listens there

	window, err := Open(gameTitle)
	if window != nil {
		_ = window.Close() // a window is the failure; closing it is cleanup
		t.Errorf("Open gave a window without a display server")
	}
	if err == nil {
		t.Fatal("Open error = nil, want an error")
	}
	if errors.Is(err, ErrNotFound) {
		t.Errorf("Open error = %v, want a connection error, not ErrNotFound", err)
	}
}

// At depth 16 pixels are 2 bytes; only 32-bit pixels are supported.
func TestOpenRejectsUnsupportedPixelFormat(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, 16)
	window := server.createWindow(t, server.root(), gameWidth, gameHeight)
	server.setTitle(t, window, "WM_NAME", gameTitle)
	server.show(t, window)

	opened, err := Open(gameTitle)
	if opened != nil {
		_ = opened.Close() // a window is the failure; closing it is cleanup
		t.Errorf("Open gave a window with 16-bit pixels")
	}
	if err == nil {
		t.Fatal("Open error = nil, want an unsupported pixel format error")
	}
	if errors.Is(err, ErrNotFound) {
		t.Errorf("Open error = %v, want an unsupported pixel format error, not ErrNotFound", err)
	}
}

func TestRefreshReadsNewSize(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	game := server.gameWindow(t, gameWidth, gameHeight)
	window := openGame(t)

	server.resize(t, game, 200, 150)
	if err := window.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if width, height := window.Size(); width != 200 || height != 150 {
		t.Errorf("Size() after Refresh = %d, %d, want 200, 150", width, height)
	}
}

func TestRefreshFailsOnceWindowIsGone(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	game := server.gameWindow(t, gameWidth, gameHeight)
	window := openGame(t)

	server.destroy(t, game)
	if err := window.Refresh(); err == nil {
		t.Error("Refresh after the window was destroyed = nil, want an error")
	}
}

// A failing rectangle fails the batch, but every reply is still read, so
// the next batch on the same connection works.
func TestRectsFailOutsideWindowAndStayUsable(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	server.gameWindow(t, gameWidth, gameHeight)
	window := openGame(t)

	bad := []image.Rectangle{
		image.Rect(gameWidth-1, 0, gameWidth+1, 1), // one pixel past the right edge
		image.Rect(0, 0, gameWidth, 1),
		image.Rect(0, 0, 1, gameHeight),
	}
	lines, err := window.Rects(bad)
	if err == nil {
		t.Errorf("Rects outside the window = %v, nil; want an error", lines)
	}

	good := []image.Rectangle{image.Rect(0, 1, gameWidth, 2), image.Rect(3, 0, 4, gameHeight)}
	lines, err = window.Rects(good)
	if err != nil {
		t.Fatalf("Rects after a failed batch: %v", err)
	}
	wantPattern(t, good, lines)
}

func TestRectsFailOnceWindowIsHidden(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	game := server.gameWindow(t, gameWidth, gameHeight)
	window := openGame(t)

	server.hide(t, game)
	if lines, err := window.Rects([]image.Rectangle{image.Rect(0, 0, gameWidth, 1)}); err == nil {
		t.Errorf("Rects of a hidden window = %v, nil; want an error", lines)
	}
}

func TestRectsFailOnceWindowIsGone(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	game := server.gameWindow(t, gameWidth, gameHeight)
	window := openGame(t)

	server.destroy(t, game)
	if lines, err := window.Rects([]image.Rectangle{image.Rect(0, 0, gameWidth, 1)}); err == nil {
		t.Errorf("Rects of a destroyed window = %v, nil; want an error", lines)
	}
}

func TestCloseEndsConnection(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	server.gameWindow(t, gameWidth, gameHeight)
	window, err := Open(gameTitle)
	if err != nil || window == nil {
		t.Fatalf("Open(%q) = %v, %v; want a window", gameTitle, window, err)
	}

	if err := window.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if lines, err := window.Rects([]image.Rectangle{image.Rect(0, 0, gameWidth, 1)}); err == nil {
		t.Errorf("Rects after Close = %v, nil; want an error", lines)
	}
}

// find is reached directly for the paths Open can't show: a window
// that vanishes during the walk, and a connection that fails.
func TestFindSkipsMissingWindows(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	missing := xproto.Window(0x1fffff0) // no such window: every request on it fails

	found, err := find(server.conn, missing, gameTitle)
	if found != (foundWindow{}) || !errors.Is(err, ErrNotFound) {
		t.Errorf("find(missing root) = %+v, %v; want zero, ErrNotFound", found, err)
	}
}

func TestFindFailsOnClosedConnection(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	server.gameWindow(t, gameWidth, gameHeight)
	conn, err := xgb.NewConnDisplay(server.display)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	conn.Close()

	found, err := find(conn, server.root(), gameTitle)
	if found != (foundWindow{}) {
		t.Errorf("find on a closed connection = %+v, want zero", found)
	}
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("find on a closed connection error = %v, want a connection error, not ErrNotFound", err)
	}
}

// pastEdge returns a rectangle one pixel wide that sticks out past the
// window's right edge, shifted down by row so every one is distinct.
func pastEdge(row int) image.Rectangle {
	return image.Rect(gameWidth-1, row, gameWidth+1, row+1)
}

func TestRectsSeveralFailedReadsGiveOneErrorNamingCountAndFirstRead(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	server.gameWindow(t, gameWidth, gameHeight)
	window := openGame(t)

	rects := []image.Rectangle{
		image.Rect(0, 0, gameWidth, 1),
		pastEdge(1), // first failed read
		image.Rect(0, 2, gameWidth, 3),
		pastEdge(3),
		pastEdge(4),
		image.Rect(0, 5, gameWidth, 6),
		pastEdge(6),
		image.Rect(0, 7, gameWidth, 8),
	}
	lines, err := window.Rects(rects)
	if err == nil {
		t.Fatalf("Rects = %v, nil; want an error", lines)
	}
	message := err.Error()
	for _, want := range []string{"read 4 of 8 lines of the game window", "first " + pastEdge(1).String()} {
		if !strings.Contains(message, want) {
			t.Errorf("error %q does not contain %q", message, want)
		}
	}
	for _, other := range []image.Rectangle{pastEdge(3), pastEdge(4), pastEdge(6)} {
		if strings.Contains(message, other.String()) {
			t.Errorf("error %q names a later failed read %v", message, other)
		}
	}
	if strings.Count(message, "BadMatch") > 1 || strings.Contains(message, "\n") {
		t.Errorf("error %q is not one short message", message)
	}
	if len(message) > 200 {
		t.Errorf("error is %d characters, want at most 200: %q", len(message), message)
	}
}

func TestRectsFirstFailedReadsErrorStaysReachableWithErrorsAs(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	server.gameWindow(t, gameWidth, gameHeight)
	window := openGame(t)

	_, err := window.Rects([]image.Rectangle{pastEdge(0), pastEdge(1)})
	var matchErr xproto.MatchError
	if !errors.As(err, &matchErr) {
		t.Fatalf("errors.As(%v, xproto.MatchError) = false, want true", err)
	}
}

func TestRectsSingleFailedReadStillNamesItAndCountsOne(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	server.gameWindow(t, gameWidth, gameHeight)
	window := openGame(t)

	_, err := window.Rects([]image.Rectangle{
		image.Rect(0, 0, gameWidth, 1),
		pastEdge(1),
		image.Rect(0, 2, gameWidth, 3),
	})
	if err == nil {
		t.Fatal("Rects = nil error, want one")
	}
	for _, want := range []string{"read 1 of 3 lines of the game window", "first " + pastEdge(1).String()} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

func TestRectsStayUsableAfterSeveralFailedReads(t *testing.T) {
	server := startServer(t, screenWidth, screenHeight, screenDepth)
	server.gameWindow(t, gameWidth, gameHeight)
	window := openGame(t)

	if _, err := window.Rects([]image.Rectangle{pastEdge(0), pastEdge(1), pastEdge(2)}); err == nil {
		t.Fatal("Rects past the edge = nil error, want one")
	}
	good := []image.Rectangle{image.Rect(0, 1, gameWidth, 2)}
	lines, err := window.Rects(good)
	if err != nil {
		t.Fatalf("Rects after failed reads: %v", err)
	}
	wantPattern(t, good, lines)
}
