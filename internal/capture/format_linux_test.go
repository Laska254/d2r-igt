package capture

import (
	"slices"
	"testing"

	"github.com/jezek/xgb/xproto"
)

// Visual ids of the fake screen below.
const (
	visualRGB      xproto.Visualid = 0x21 // depth 24, red in bits 16-23
	visualBGR      xproto.Visualid = 0x22 // depth 24, red in bits 0-7
	visualARGB     xproto.Visualid = 0x23 // depth 32, red in bits 16-23
	visualPalette  xproto.Visualid = 0x24 // depth 8, no red mask
	visual16       xproto.Visualid = 0x25 // depth 16, 16-bit pixels
	visualNoFormat xproto.Visualid = 0x26 // depth 30, no pixmap format
	visualUnknown  xproto.Visualid = 0x99 // on no depth of the screen
)

// fakeScreen returns a setup and screen with the visuals above, for an X
// server with the given image byte order. No server is needed.
func fakeScreen(byteOrder byte) (*xproto.SetupInfo, *xproto.ScreenInfo) {
	setup := &xproto.SetupInfo{
		ImageByteOrder: byteOrder,
		PixmapFormats: []xproto.Format{
			{Depth: 8, BitsPerPixel: 8, ScanlinePad: 32},
			{Depth: 16, BitsPerPixel: 16, ScanlinePad: 32},
			{Depth: 24, BitsPerPixel: 32, ScanlinePad: 32},
			{Depth: 32, BitsPerPixel: 32, ScanlinePad: 32},
		},
	}
	visual := func(id xproto.Visualid, class byte, red, green, blue uint32) xproto.VisualInfo {
		return xproto.VisualInfo{VisualId: id, Class: class, BitsPerRgbValue: 8, RedMask: red, GreenMask: green, BlueMask: blue}
	}
	screen := &xproto.ScreenInfo{
		AllowedDepths: []xproto.DepthInfo{
			{Depth: 8, Visuals: []xproto.VisualInfo{visual(visualPalette, xproto.VisualClassPseudoColor, 0, 0, 0)}},
			{Depth: 16, Visuals: []xproto.VisualInfo{visual(visual16, xproto.VisualClassTrueColor, 0xf800, 0x07e0, 0x001f)}},
			{Depth: 24, Visuals: []xproto.VisualInfo{
				visual(visualRGB, xproto.VisualClassTrueColor, 0xff0000, 0x00ff00, 0x0000ff),
				visual(visualBGR, xproto.VisualClassTrueColor, 0x0000ff, 0x00ff00, 0xff0000),
			}},
			{Depth: 30, Visuals: []xproto.VisualInfo{visual(visualNoFormat, xproto.VisualClassTrueColor, 0x3ff00000, 0x000ffc00, 0x000003ff)}},
			{Depth: 32, Visuals: []xproto.VisualInfo{visual(visualARGB, xproto.VisualClassTrueColor, 0xff0000, 0x00ff00, 0x0000ff)}},
		},
	}
	return setup, screen
}

func TestFormatOfReadsRedByMaskAndByteOrder(t *testing.T) {
	// Two pixels each. Red is 0x11 and 0x81; the other bytes never equal it.
	tests := []struct {
		name      string
		byteOrder byte
		visual    xproto.Visualid
		data      []byte
	}{
		{name: "RGB little-endian", byteOrder: xproto.ImageOrderLSBFirst, visual: visualRGB,
			data: []byte{0xb0, 0x90, 0x11, 0x00, 0x7f, 0x01, 0x81, 0xff}},
		{name: "RGB big-endian", byteOrder: xproto.ImageOrderMSBFirst, visual: visualRGB,
			data: []byte{0x00, 0x11, 0x90, 0xb0, 0xff, 0x81, 0x01, 0x7f}},
		{name: "BGR little-endian", byteOrder: xproto.ImageOrderLSBFirst, visual: visualBGR,
			data: []byte{0x11, 0x90, 0xb0, 0x00, 0x81, 0x01, 0x7f, 0xff}},
		{name: "BGR big-endian", byteOrder: xproto.ImageOrderMSBFirst, visual: visualBGR,
			data: []byte{0x00, 0xb0, 0x90, 0x11, 0xff, 0x7f, 0x01, 0x81}},
		{name: "ARGB depth 32", byteOrder: xproto.ImageOrderLSBFirst, visual: visualARGB,
			data: []byte{0xb0, 0x90, 0x11, 0xff, 0x7f, 0x01, 0x81, 0xfe}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setup, screen := fakeScreen(test.byteOrder)
			format, err := formatOf(setup, screen, test.visual)
			if err != nil {
				t.Fatalf("formatOf: %v", err)
			}
			if got, want := format.red(test.data), []uint8{0x11, 0x81}; !slices.Equal(got, want) {
				t.Errorf("red(% x) = % x, want % x", test.data, got, want)
			}
		})
	}
}

func TestFormatOfRejectsUnsupportedVisuals(t *testing.T) {
	tests := []struct {
		name   string
		visual xproto.Visualid
	}{
		{name: "visual on no depth", visual: visualUnknown},
		{name: "palette visual without a red mask", visual: visualPalette},
		{name: "16-bit pixels", visual: visual16},
		{name: "depth without a pixmap format", visual: visualNoFormat},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setup, screen := fakeScreen(xproto.ImageOrderLSBFirst)
			if _, err := formatOf(setup, screen, test.visual); err == nil {
				t.Errorf("formatOf(visual 0x%x) error = nil, want an unsupported format error", test.visual)
			}
		})
	}
}
