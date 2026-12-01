package capture

import (
	"slices"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
)

// Visual ids of the screen in wideScreen.
const (
	visualDeep30  xproto.Visualid = 0x31 // depth 30, 10-bit red in bits 20-29
	visualNarrow  xproto.Visualid = 0x32 // depth 24 at 32 bits, 5-bit red
	visualMissing xproto.Visualid = 0x3f // on no depth of the screen
)

// wideScreen returns a little-endian setup and screen where depths 24 and 30
// both have 32-bit pixels, as on a real Xorg server with a depth-30 visual.
func wideScreen() (*xproto.SetupInfo, *xproto.ScreenInfo) {
	setup := &xproto.SetupInfo{
		ImageByteOrder: xproto.ImageOrderLSBFirst,
		PixmapFormats: []xproto.Format{
			{Depth: 24, BitsPerPixel: 32, ScanlinePad: 32},
			{Depth: 30, BitsPerPixel: 32, ScanlinePad: 32},
		},
	}
	screen := &xproto.ScreenInfo{
		AllowedDepths: []xproto.DepthInfo{
			{Depth: 24, Visuals: []xproto.VisualInfo{{VisualId: visualNarrow, Class: xproto.VisualClassTrueColor,
				BitsPerRgbValue: 5, RedMask: 0x00f80000, GreenMask: 0x0000fc00, BlueMask: 0x0000001f}}},
			{Depth: 30, Visuals: []xproto.VisualInfo{{VisualId: visualDeep30, Class: xproto.VisualClassTrueColor,
				BitsPerRgbValue: 10, RedMask: 0x3ff00000, GreenMask: 0x000ffc00, BlueMask: 0x000003ff}}},
		},
	}
	return setup, screen
}

func TestFormatOfReadsTopEightBitsOfWideRed(t *testing.T) {
	setup, screen := wideScreen()
	format, err := formatOf(setup, screen, visualDeep30)
	if err != nil {
		t.Fatalf("formatOf: %v", err)
	}
	// 10-bit red 0x3fe (top 8 bits 0xff, low 8 bits 0xfe) and 0x046 (top 8
	// bits 0x11, low 8 bits 0x46); green and blue bits all set.
	pixels := []uint32{0x3fe<<20 | 0xfffff, 0x046<<20 | 0xfffff}
	var data []byte
	for _, pixel := range pixels {
		data = append(data, byte(pixel), byte(pixel>>8), byte(pixel>>16), byte(pixel>>24))
	}
	if got, want := format.red(data), []uint8{0xff, 0x11}; !slices.Equal(got, want) {
		t.Errorf("red(% x) = % x, want % x", data, got, want)
	}
}

func TestFormatOfErrorsSayWhy(t *testing.T) {
	tests := []struct {
		name   string
		visual xproto.Visualid
		want   string
	}{
		{name: "red narrower than 8 bits", visual: visualNarrow, want: "5 red bits"},
		{name: "visual on no depth", visual: visualMissing, want: "not on the default screen"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setup, screen := wideScreen()
			_, err := formatOf(setup, screen, test.visual)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("formatOf(visual 0x%x) error = %v, want one containing %q", test.visual, err, test.want)
			}
		})
	}
}
