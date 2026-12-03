package capture

import (
	"errors"
	"fmt"
	"image"
	"math/bits"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// titleLength is how much of a title property is read, in 4-byte units:
// enough for the Game Window's title and anything that only starts like it.
const titleLength = 64

// x11Window is a Game Window read through X11. Under Wayland this reaches
// games running on Xwayland, which is how Wine and Proton run D2R.
type x11Window struct {
	conn          *xgb.Conn
	window        xproto.Window
	format        pixelFormat
	width, height int
}

// open connects to the X server named by $DISPLAY and finds the window.
func open(title string) (Window, error) {
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, fmt.Errorf("connect to the X server: %w", err)
	}
	window, err := openOn(conn, title)
	if err != nil {
		conn.Close()
		return nil, err
	}
	return window, nil
}

// openOn finds the window on an open connection and reads its pixel format.
func openOn(conn *xgb.Conn, title string) (*x11Window, error) {
	setup := xproto.Setup(conn)
	screen := setup.DefaultScreen(conn)
	found, err := find(conn, screen.Root, title)
	if err != nil {
		return nil, err
	}
	format, err := formatOf(setup, screen, found.visual)
	if err != nil {
		return nil, err
	}
	return &x11Window{
		conn:   conn,
		window: found.window,
		format: format,
		width:  found.width,
		height: found.height,
	}, nil
}

// foundWindow is a window the tree walk matched, with the visual and size
// it read on the way, so opening it needs no more requests that could fail.
type foundWindow struct {
	window        xproto.Window
	visual        xproto.Visualid
	width, height int
}

// find walks the window tree below root for a viewable window whose
// _NET_WM_NAME or WM_NAME is title, keeping what the walk read about it.
// It returns ErrNotFound when there is none, and another error when the
// X server can't be asked.
func find(conn *xgb.Conn, root xproto.Window, title string) (foundWindow, error) {
	netWMName, err := xproto.InternAtom(conn, true, uint16(len("_NET_WM_NAME")), "_NET_WM_NAME").Reply()
	if err != nil {
		return foundWindow{}, fmt.Errorf("ask the X server for _NET_WM_NAME: %w", err)
	}
	names := []xproto.Atom{xproto.AtomWmName}
	if netWMName.Atom != xproto.AtomNone {
		names = append(names, netWMName.Atom)
	}
	finder := titleFinder{conn: conn, names: names, title: title}
	if found, ok := finder.walk(root); ok {
		return found, nil
	}
	return foundWindow{}, ErrNotFound
}

// titleFinder walks a window tree looking for a title.
type titleFinder struct {
	conn  *xgb.Conn
	names []xproto.Atom // the properties that may hold the title
	title string
}

// walk looks at window, then below it. Only viewable windows count, and only
// below viewable windows are there any: a hidden window with the same title,
// such as Battle.net's, can't be read. A window that vanishes or can't be
// asked about is skipped. Every request about window is sent before any
// reply is read.
func (finder titleFinder) walk(window xproto.Window) (foundWindow, bool) {
	attributesCookie := xproto.GetWindowAttributes(finder.conn, window)
	geometryCookie := xproto.GetGeometry(finder.conn, xproto.Drawable(window))
	titleCookies := make([]xproto.GetPropertyCookie, len(finder.names))
	for index, name := range finder.names {
		titleCookies[index] = xproto.GetProperty(finder.conn, false, window, name,
			xproto.GetPropertyTypeAny, 0, titleLength)
	}
	treeCookie := xproto.QueryTree(finder.conn, window)

	attributes, attributesErr := attributesCookie.Reply()
	geometry, geometryErr := geometryCookie.Reply()
	titled := false
	for _, cookie := range titleCookies {
		property, err := cookie.Reply()
		titled = titled || err == nil && string(property.Value) == finder.title
	}
	tree, treeErr := treeCookie.Reply()
	if err := errors.Join(attributesErr, geometryErr, treeErr); err != nil ||
		attributes.MapState != xproto.MapStateViewable {
		return foundWindow{}, false
	}
	if titled {
		return foundWindow{
			window: window,
			visual: attributes.Visual,
			width:  int(geometry.Width),
			height: int(geometry.Height),
		}, true
	}
	for _, child := range tree.Children {
		if found, ok := finder.walk(child); ok {
			return found, true
		}
	}
	return foundWindow{}, false
}

// pixelFormat says where the red channel lives in a window's pixels.
type pixelFormat struct {
	redShift     uint // bit offset of the red channel's top 8 bits within a 32-bit pixel
	littleEndian bool // the X server's image byte order
}

// bytesPerPixel is the only pixel size supported.
const bytesPerPixel = 4

// formatOf finds the pixel format of the given visual: its red mask, and the
// byte order and pixel size of its depth. Only 32-bit pixels with a red
// channel of at least 8 bits are supported; a wider channel (as on a depth-30
// visual) is read by its top 8 bits.
func formatOf(setup *xproto.SetupInfo, screen *xproto.ScreenInfo, visual xproto.Visualid) (pixelFormat, error) {
	var depth byte
	var redMask uint32
	found := false
	for _, depthInfo := range screen.AllowedDepths {
		for _, visualInfo := range depthInfo.Visuals {
			if visualInfo.VisualId == visual {
				depth, redMask, found = depthInfo.Depth, visualInfo.RedMask, true
			}
		}
	}
	if !found {
		return pixelFormat{}, fmt.Errorf("unsupported window visual 0x%x: not on the default screen", visual)
	}
	if redMask == 0 {
		return pixelFormat{}, fmt.Errorf("unsupported window visual 0x%x: no red channel", visual)
	}
	bitsPerPixel := 0
	for _, format := range setup.PixmapFormats {
		if format.Depth == depth {
			bitsPerPixel = int(format.BitsPerPixel)
		}
	}
	if bitsPerPixel != bytesPerPixel*8 {
		return pixelFormat{}, fmt.Errorf("unsupported pixel format: depth %d has %d bits per pixel, want 32",
			depth, bitsPerPixel)
	}
	if redBits := bits.OnesCount32(redMask); redBits < 8 {
		return pixelFormat{}, fmt.Errorf("unsupported pixel format: visual 0x%x has %d red bits, want at least 8",
			visual, redBits)
	}
	return pixelFormat{
		redShift:     uint(bits.Len32(redMask) - 8),
		littleEndian: setup.ImageByteOrder == xproto.ImageOrderLSBFirst,
	}, nil
}

// red returns the red value of each pixel of a ZPixmap image.
func (format pixelFormat) red(data []byte) []uint8 {
	out := make([]uint8, len(data)/bytesPerPixel)
	for index := range out {
		pixel := data[index*bytesPerPixel : (index+1)*bytesPerPixel]
		value := uint32(pixel[3]) | uint32(pixel[2])<<8 | uint32(pixel[1])<<16 | uint32(pixel[0])<<24
		if format.littleEndian {
			value = uint32(pixel[0]) | uint32(pixel[1])<<8 | uint32(pixel[2])<<16 | uint32(pixel[3])<<24
		}
		out[index] = uint8(value >> format.redShift)
	}
	return out
}

// Size returns the window's size as of the last Refresh.
func (window *x11Window) Size() (width, height int) {
	return window.width, window.height
}

// Rects sends every GetImage request before reading any reply, so a batch
// costs one round trip to the X server. It reads every reply, even after an
// error, so the connection stays usable. On failure it returns one error
// naming how many reads failed and the first failed rectangle, wrapping that
// read's error.
func (window *x11Window) Rects(rects []image.Rectangle) ([][]uint8, error) {
	cookies := make([]xproto.GetImageCookie, len(rects))
	for index, rect := range rects {
		cookies[index] = xproto.GetImage(window.conn, xproto.ImageFormatZPixmap, xproto.Drawable(window.window),
			int16(rect.Min.X), int16(rect.Min.Y), uint16(rect.Dx()), uint16(rect.Dy()), ^uint32(0))
	}
	lines := make([][]uint8, len(rects))
	failed, first, firstRect := 0, error(nil), image.Rectangle{}
	for index, cookie := range cookies {
		reply, err := cookie.Reply()
		if err != nil {
			if failed == 0 {
				first, firstRect = err, rects[index]
			}
			failed++
			continue
		}
		lines[index] = window.format.red(reply.Data)
	}
	if failed > 0 {
		return nil, fmt.Errorf("read %d of %d lines of the game window, first %v: %w", failed, len(rects), firstRect, first)
	}
	return lines, nil
}

// Refresh re-reads the window's size.
func (window *x11Window) Refresh() error {
	geometry, err := xproto.GetGeometry(window.conn, xproto.Drawable(window.window)).Reply()
	if err != nil {
		return fmt.Errorf("read the game window's size: %w", err)
	}
	window.width, window.height = int(geometry.Width), int(geometry.Height)
	return nil
}

// Close ends the connection to the X server.
func (window *x11Window) Close() error {
	window.conn.Close()
	return nil
}
