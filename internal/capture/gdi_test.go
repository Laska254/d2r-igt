package capture

import (
	"errors"
	"image"
	"slices"
	"strings"
	"testing"
)

func TestBitmapInfoHeaderIsTopDown32BitUncompressed(t *testing.T) {
	got := newBitmapInfoHeader(320, 5)
	want := bitmapInfoHeader{
		Size: 40, Width: 320, Height: -5, Planes: 1, BitCount: 32,
		Compression: 0, SizeImage: 320 * 5 * 4,
	}
	if got != want {
		t.Errorf("newBitmapInfoHeader(320, 5) = %+v, want %+v", got, want)
	}
}

func TestRedOfBGRATakesTheThirdByteOfEachPixel(t *testing.T) {
	data := []byte{
		1, 2, 3, 255, // B G R A
		10, 20, 30, 0,
		0, 0, 200, 7,
	}
	if got, want := redOfBGRA(data), []uint8{3, 30, 200}; !slices.Equal(got, want) {
		t.Errorf("redOfBGRA = %v, want %v", got, want)
	}
	if got := redOfBGRA(nil); len(got) != 0 {
		t.Errorf("redOfBGRA(nil) = %v, want empty", got)
	}
}

// The helpers below are not shared with the X11 tests: those only build on
// Linux, and this file builds everywhere.

// gdiRed is the red value of the fake client area at (x, y).
func gdiRed(x, y int) uint8 { return uint8(x*7 + y*13) }

// wantGDIPattern fails the test unless lines are the fake pattern of rects.
func wantGDIPattern(t *testing.T, rects []image.Rectangle, lines [][]uint8) {
	t.Helper()
	if len(lines) != len(rects) {
		t.Fatalf("Rects gave %d lines for %d rectangles", len(lines), len(rects))
	}
	for index, rect := range rects {
		var want []uint8
		for y := rect.Min.Y; y < rect.Max.Y; y++ {
			for x := rect.Min.X; x < rect.Max.X; x++ {
				want = append(want, gdiRed(x, y))
			}
		}
		if !slices.Equal(lines[index], want) {
			t.Errorf("Rects line %d for %v = %v, want %v", index, rect, lines[index], want)
		}
	}
}

const winTitle = "Diablo II: Resurrected"

func TestFindGameWindow(t *testing.T) {
	tests := []struct {
		name    string
		windows []windowInfo
		want    uintptr
		wantErr error
	}{
		{"none", nil, 0, ErrNotFound},
		{"visible match", []windowInfo{{1, "Notepad", true, false}, {2, winTitle, true, false}}, 2, nil},
		{"hidden skipped", []windowInfo{{1, winTitle, false, false}}, 0, ErrNotFound},
		{"minimized skipped", []windowInfo{{1, winTitle, true, true}}, 0, ErrNotFound},
		{"hidden then visible", []windowInfo{{1, winTitle, false, false}, {2, winTitle, true, false}}, 2, nil},
		{"title must match exactly", []windowInfo{{1, winTitle + " - Battle.net", true, false}, {2, "diablo ii: resurrected", true, false}}, 0, ErrNotFound},
		{"first visible wins", []windowInfo{{1, winTitle, true, false}, {2, winTitle, true, false}}, 1, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := findGameWindow(test.windows, winTitle)
			if !errors.Is(err, test.wantErr) || (test.wantErr == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, test.wantErr)
			}
			if got.Handle != test.want {
				t.Errorf("handle = %d, want %d", got.Handle, test.want)
			}
		})
	}
}

// fakeGDI is a client area whose pixel (x, y) has red value gdiRed.
type fakeGDI struct {
	width, height int
	sizeErr       error
	readErr       error // returned for a rectangle starting at failAt
	failAt        image.Point
	short         bool // return one byte too few
	reads         []image.Rectangle
	closed        int
}

func (fake *fakeGDI) ClientSize() (int, int, error) { return fake.width, fake.height, fake.sizeErr }

func (fake *fakeGDI) ReadBGRA(rect image.Rectangle) ([]byte, error) {
	fake.reads = append(fake.reads, rect)
	if fake.readErr != nil && rect.Min == fake.failAt {
		return nil, fake.readErr
	}
	var out []byte
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			out = append(out, 0, 0, gdiRed(x, y), 255)
		}
	}
	if fake.short {
		out = out[:len(out)-1]
	}
	return out, nil
}

func (fake *fakeGDI) Close() error { fake.closed++; return nil }

// fakeSystem lists windows and opens a fakeGDI for the handle.
type fakeSystem struct {
	windows    []windowInfo
	listErr    error
	openErr    error
	api        *fakeGDI
	openedWith uintptr
}

func (system *fakeSystem) Windows() ([]windowInfo, error) { return system.windows, system.listErr }

func (system *fakeSystem) OpenGDI(handle uintptr) (gdi, error) {
	system.openedWith = handle
	if system.openErr != nil {
		return nil, system.openErr
	}
	return system.api, nil
}

func newFakeSystem(width, height int) *fakeSystem {
	return &fakeSystem{
		windows: []windowInfo{{1, "Other", true, false}, {7, winTitle, true, false}},
		api:     &fakeGDI{width: width, height: height},
	}
}

func TestOpenGDIOpensTheGameWindowAndReportsClientSize(t *testing.T) {
	system := newFakeSystem(160, 90)
	window, err := openGDI(system, winTitle)
	if err != nil || window == nil {
		t.Fatalf("openGDI = %v, %v, want a window", window, err)
	}
	if system.openedWith != 7 {
		t.Errorf("opened handle %d, want 7", system.openedWith)
	}
	if width, height := window.Size(); width != 160 || height != 90 {
		t.Errorf("Size() = %d, %d, want 160, 90", width, height)
	}
}

func TestOpenGDIErrors(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name     string
		mutate   func(*fakeSystem)
		wantIs   error
		wantOpen bool // the gdi was opened, so it must be closed again
	}{
		{"no window", func(s *fakeSystem) { s.windows = nil }, ErrNotFound, false},
		{"list fails", func(s *fakeSystem) { s.listErr = boom }, boom, false},
		{"open fails", func(s *fakeSystem) { s.openErr = boom }, boom, false},
		{"size fails", func(s *fakeSystem) { s.api.sizeErr = boom }, boom, true},
		{"empty client area", func(s *fakeSystem) { s.api.width, s.api.height = 0, 0 }, ErrNotFound, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			system := newFakeSystem(160, 90)
			test.mutate(system)
			window, err := openGDI(system, winTitle)
			if err == nil || !errors.Is(err, test.wantIs) {
				t.Fatalf("err = %v, want one wrapping %v", err, test.wantIs)
			}
			if window != nil {
				t.Errorf("window = %v, want nil on error", window)
			}
			if test.wantOpen && system.api.closed != 1 {
				t.Errorf("gdi closed %d times, want 1", system.api.closed)
			}
		})
	}
}

func openFake(t *testing.T, width, height int) (Window, *fakeGDI) {
	t.Helper()
	system := newFakeSystem(width, height)
	window, err := openGDI(system, winTitle)
	if err != nil || window == nil {
		t.Fatalf("openGDI = %v, %v, want a window", window, err)
	}
	return window, system.api
}

func TestRectsReadRedValuesRowByRow(t *testing.T) {
	window, api := openFake(t, 160, 90)
	rects := []image.Rectangle{
		image.Rect(0, 0, 4, 2),
		image.Rect(10, 20, 13, 21),
		image.Rect(156, 88, 160, 90), // touches the bottom-right corner
	}
	lines, err := window.Rects(rects)
	if err != nil {
		t.Fatal(err)
	}
	wantGDIPattern(t, rects, lines)
	if !slices.Equal(api.reads, rects) {
		t.Errorf("reads = %v, want %v in order", api.reads, rects)
	}
}

func TestRectsNothingAsked(t *testing.T) {
	window, _ := openFake(t, 160, 90)
	lines, err := window.Rects(nil)
	if err != nil || len(lines) != 0 {
		t.Errorf("Rects(nil) = %v, %v, want no lines and no error", lines, err)
	}
}

// A rectangle outside the client area (the window shrank since the last
// Refresh) fails the batch without any read past the area.
func TestRectsOutsideClientAreaFailWithoutReading(t *testing.T) {
	for _, rect := range []image.Rectangle{
		image.Rect(0, 0, 161, 1),
		image.Rect(0, 0, 1, 91),
		image.Rect(-1, 0, 1, 1),
		image.Rect(0, -1, 1, 1),
	} {
		window, api := openFake(t, 160, 90)
		if lines, err := window.Rects([]image.Rectangle{rect}); err == nil || lines != nil {
			t.Errorf("Rects(%v) = %v, %v, want nil and an error", rect, lines, err)
		}
		if len(api.reads) != 0 {
			t.Errorf("Rects(%v) read %v, want no read", rect, api.reads)
		}
	}
}

func TestRectsReportFailedReadsAfterTryingAll(t *testing.T) {
	window, api := openFake(t, 160, 90)
	boom := errors.New("BitBlt failed")
	api.readErr, api.failAt = boom, image.Pt(5, 5)
	rects := []image.Rectangle{image.Rect(0, 0, 2, 2), image.Rect(5, 5, 7, 7), image.Rect(9, 9, 11, 11)}
	lines, err := window.Rects(rects)
	if lines != nil || !errors.Is(err, boom) {
		t.Fatalf("Rects = %v, %v, want nil and an error wrapping the read error", lines, err)
	}
	if len(api.reads) != 3 {
		t.Errorf("%d reads, want all 3 attempted", len(api.reads))
	}
	for _, want := range []string{"1 of 3", "(5,5)-(7,7)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestRectsRejectShortRead(t *testing.T) {
	window, api := openFake(t, 160, 90)
	api.short = true
	if lines, err := window.Rects([]image.Rectangle{image.Rect(0, 0, 2, 2)}); err == nil || lines != nil {
		t.Errorf("Rects = %v, %v, want nil and an error for a short read", lines, err)
	}
}

func TestRefreshRereadsClientSize(t *testing.T) {
	window, api := openFake(t, 160, 90)
	api.width, api.height = 320, 180
	if width, height := window.Size(); width != 160 || height != 90 {
		t.Errorf("Size() before Refresh = %d, %d, want 160, 90", width, height)
	}
	if err := window.Refresh(); err != nil {
		t.Fatal(err)
	}
	if width, height := window.Size(); width != 320 || height != 180 {
		t.Errorf("Size() after Refresh = %d, %d, want 320, 180", width, height)
	}
}

func TestRefreshFailsOnceTheWindowIsGone(t *testing.T) {
	window, api := openFake(t, 160, 90)
	boom := errors.New("window gone")
	api.sizeErr = boom
	if err := window.Refresh(); !errors.Is(err, boom) {
		t.Errorf("Refresh = %v, want an error wrapping %v", err, boom)
	}
	api.sizeErr = nil
	api.width, api.height = 0, 0 // minimized: empty client area
	if err := window.Refresh(); err == nil {
		t.Error("Refresh succeeded on an empty client area")
	}
}

func TestCloseReleasesTheDeviceContext(t *testing.T) {
	window, api := openFake(t, 160, 90)
	if err := window.Close(); err != nil {
		t.Fatal(err)
	}
	if api.closed != 1 {
		t.Errorf("gdi closed %d times, want 1", api.closed)
	}
}
