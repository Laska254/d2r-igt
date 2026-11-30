package detect

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// redFrame is a screenshot reduced to its red channel: Pix holds W*H values,
// row by row, so the pixel at (x, y) is Pix[y*W+x].
type redFrame struct {
	W, H int
	Pix  []uint8
}

// At returns the red value of the pixel at (x, y).
func (f redFrame) At(x, y int) uint8 { return f.Pix[y*f.W+x] }

// loadRed reads testdata/name and returns its red channel.
func loadRed(t testing.TB, name string) redFrame {
	t.Helper()
	file, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	img, err := png.Decode(file)
	if err != nil {
		t.Fatalf("decode %s: %v", name, err)
	}
	b := img.Bounds()
	f := redFrame{W: b.Dx(), H: b.Dy(), Pix: make([]uint8, b.Dx()*b.Dy())}
	switch im := img.(type) {
	case *image.NRGBA:
		copyRed(f, im.Pix, im.Stride, im.PixOffset(b.Min.X, b.Min.Y))
	case *image.RGBA:
		// Premultiplied; equal to the straight values while alpha is 255,
		// which holds for all seven test screenshots.
		copyRed(f, im.Pix, im.Stride, im.PixOffset(b.Min.X, b.Min.Y))
	default:
		for y := 0; y < f.H; y++ {
			for x := 0; x < f.W; x++ {
				r, _, _, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				f.Pix[y*f.W+x] = uint8(r >> 8)
			}
		}
	}
	return f
}

// copyRed copies the red byte of each 4-byte pixel, row by row.
func copyRed(f redFrame, pix []uint8, stride, offset int) {
	for y := 0; y < f.H; y++ {
		row := pix[offset+y*stride:]
		for x := 0; x < f.W; x++ {
			f.Pix[y*f.W+x] = row[x*4]
		}
	}
}

// The expected values were read independently of loadRed (Python Pillow).
func TestLoadRedReadsEveryScreenshot(t *testing.T) {
	tests := []struct {
		file string
		w, h int
		x, y int
		red  uint8
	}{
		{"1280x720-door.png", 1280, 720, 640, 360, 250},
		{"1280x720-logo.png", 1280, 720, 1238, 614, 255},
		{"1280x720-legacy.png", 1280, 720, 640, 360, 254},
		{"1280x720-dark.png", 1280, 720, 640, 360, 43},
		{"2560x1440-4-tick-screen-space-door.png", 2560, 1440, 1280, 720, 251},
		{"2560x1440-4-tick-screen-space-black-logo.png", 2560, 1440, 2488, 1256, 255},
		{"2560x1440-4-tick-screen-space-dark-area.png", 2560, 1440, 1280, 720, 255},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			f := loadRed(t, tc.file)
			if f.W != tc.w || f.H != tc.h {
				t.Fatalf("size = %dx%d, want %dx%d", f.W, f.H, tc.w, tc.h)
			}
			if len(f.Pix) != tc.w*tc.h {
				t.Fatalf("len(Pix) = %d, want %d", len(f.Pix), tc.w*tc.h)
			}
			if got := f.At(tc.x, tc.y); got != tc.red {
				t.Errorf("red at (%d,%d) = %d, want %d", tc.x, tc.y, got, tc.red)
			}
		})
	}
}
