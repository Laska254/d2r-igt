package capture

import (
	"image"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// x11Window is a Game Window read through X11. Under Wayland this reaches
// games running on Xwayland, which is how Wine and Proton run D2R.
type x11Window struct{}

// open connects to the X server named by $DISPLAY and finds the window.
func open(title string) (Window, error) {
	return nil, nil
}

// foundWindow is what the walk read about the window it found.
type foundWindow struct{}

// find walks the window tree below root for a viewable window whose
// _NET_WM_NAME or WM_NAME is title, keeping what the walk read about it. It
// returns ErrNotFound when there is none, and another error when the X server
// can't be asked.
func find(conn *xgb.Conn, root xproto.Window, title string) (foundWindow, error) {
	return foundWindow{}, nil
}

// pixelFormat says where the red channel lives in a window's pixels.
type pixelFormat struct{}

// formatOf finds the pixel format of the given visual: its red mask, and the
// byte order and pixel size of its depth. Only 32-bit pixels with a red mask
// are supported.
func formatOf(setup *xproto.SetupInfo, screen *xproto.ScreenInfo, visual xproto.Visualid) (pixelFormat, error) {
	return pixelFormat{}, nil
}

// red returns the red value of each pixel of a ZPixmap image.
func (format pixelFormat) red(data []byte) []uint8 {
	return nil
}

// Size returns the window's size as of the last Refresh.
func (window *x11Window) Size() (width, height int) {
	return 0, 0
}

// Rects sends every GetImage request before reading any reply, so a batch
// costs one round trip to the X server. It reads every reply, even after an
// error, so the connection stays usable.
func (window *x11Window) Rects(rects []image.Rectangle) ([][]uint8, error) {
	return nil, nil
}

// Refresh re-reads the window's size.
func (window *x11Window) Refresh() error {
	return nil
}

// Close ends the connection to the X server.
func (window *x11Window) Close() error {
	return nil
}
