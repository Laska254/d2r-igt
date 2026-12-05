package capture

import (
	"fmt"
	"image"
)

// gdi is the handful of Win32 calls an open Game Window needs. The Windows
// build implements it with syscalls on the window's client-area device
// context; tests implement it with a fake, so everything above the syscalls
// runs on every OS.
type gdi interface {
	// ClientSize returns the size of the window's client area: the part
	// inside the border and title bar, whatever the Display Mode.
	ClientSize() (width, height int, err error)
	// ReadBGRA copies rect, in client-area coordinates, as top-down rows of
	// 32-bit BGRA pixels: len = 4*rect.Dx()*rect.Dy().
	ReadBGRA(rect image.Rectangle) ([]byte, error)
	// Close releases the device context.
	Close() error
}

// windowInfo is what the window list says about one top-level window.
type windowInfo struct {
	Handle    uintptr
	Title     string
	Visible   bool
	Minimized bool
}

// winSystem is the Win32 calls that find and open a Game Window.
type winSystem interface {
	// Windows lists every top-level window.
	Windows() ([]windowInfo, error)
	// OpenGDI opens the window with the handle for reading.
	OpenGDI(handle uintptr) (gdi, error)
}

// bitmapInfoHeader is the BITMAPINFOHEADER of the DIB a read copies into.
type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32 // negative: rows are top-down
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// newBitmapInfoHeader describes a top-down, uncompressed, 32-bit DIB of the
// given size.
func newBitmapInfoHeader(width, height int) bitmapInfoHeader {
	return bitmapInfoHeader{
		Size:      40,
		Width:     int32(width),
		Height:    -int32(height),
		Planes:    1,
		BitCount:  32,
		SizeImage: uint32(width * height * 4),
	}
}

// redOfBGRA returns the red value of each pixel of 32-bit BGRA data.
func redOfBGRA(data []byte) []uint8 {
	red := make([]uint8, len(data)/4)
	for index := range red {
		red[index] = data[index*4+2]
	}
	return red
}

// findGameWindow returns the first window titled title that is visible and
// not minimized, or ErrNotFound. Titles must match exactly.
func findGameWindow(windows []windowInfo, title string) (windowInfo, error) {
	for _, window := range windows {
		if window.Title == title && window.Visible && !window.Minimized {
			return window, nil
		}
	}
	return windowInfo{}, ErrNotFound
}

// openGDI finds the Game Window through system and opens it. It returns
// ErrNotFound when there is none or its client area is empty.
func openGDI(system winSystem, title string) (Window, error) {
	windows, err := system.Windows()
	if err != nil {
		return nil, fmt.Errorf("list windows: %w", err)
	}
	found, err := findGameWindow(windows, title)
	if err != nil {
		return nil, err
	}
	api, err := system.OpenGDI(found.Handle)
	if err != nil {
		return nil, fmt.Errorf("open game window: %w", err)
	}
	window := &gdiWindow{api: api}
	if err := window.Refresh(); err != nil {
		_ = api.Close()
		return nil, err
	}
	return window, nil
}

// gdiWindow is a Game Window read through a gdi.
type gdiWindow struct {
	api           gdi
	width, height int
}

// Size returns the client area's size as of the last Refresh.
func (window *gdiWindow) Size() (width, height int) {
	return window.width, window.height
}

// Rects reads each rectangle in turn. A rectangle outside the client area
// fails the batch without calling the gdi; a failed or short read fails it
// too, with one error naming how many reads failed and the first failed
// rectangle, wrapping that read's error. Every read is still attempted.
func (window *gdiWindow) Rects(rects []image.Rectangle) ([][]uint8, error) {
	area := image.Rect(0, 0, window.width, window.height)
	for _, rect := range rects {
		if !rect.In(area) {
			return nil, fmt.Errorf("rectangle %v is outside the %dx%d client area", rect, window.width, window.height)
		}
	}
	lines := make([][]uint8, 0, len(rects))
	failed := 0
	var first error
	var firstRect image.Rectangle
	for _, rect := range rects {
		data, err := window.api.ReadBGRA(rect)
		if err == nil && len(data) < 4*rect.Dx()*rect.Dy() {
			err = fmt.Errorf("short read: %d bytes, want %d", len(data), 4*rect.Dx()*rect.Dy())
		}
		if err != nil {
			if failed == 0 {
				first, firstRect = err, rect
			}
			failed++
			continue
		}
		lines = append(lines, redOfBGRA(data))
	}
	if failed > 0 {
		return nil, fmt.Errorf("%d of %d reads failed, first %v: %w", failed, len(rects), firstRect, first)
	}
	return lines, nil
}

// Refresh re-reads the client area's size. An empty client area (a minimized
// window) is an error wrapping ErrNotFound.
func (window *gdiWindow) Refresh() error {
	width, height, err := window.api.ClientSize()
	if err != nil {
		return fmt.Errorf("read client size: %w", err)
	}
	if width <= 0 || height <= 0 {
		return fmt.Errorf("client area is empty: %w", ErrNotFound)
	}
	window.width, window.height = width, height
	return nil
}

// Close releases the window's device context.
func (window *gdiWindow) Close() error {
	return window.api.Close()
}
