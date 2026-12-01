package detect

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// redFrame is a screenshot reduced to its red channel: Pix holds
// Width*Height values, row by row, so the pixel at (column, row) is
// Pix[row*Width+column].
type redFrame struct {
	Width, Height int
	Pix           []uint8
}

// At returns the red value of the pixel at (column, row).
func (frame redFrame) At(column, row int) uint8 { return frame.Pix[row*frame.Width+column] }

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
	bounds := img.Bounds()
	frame := redFrame{Width: bounds.Dx(), Height: bounds.Dy(), Pix: make([]uint8, bounds.Dx()*bounds.Dy())}
	switch decoded := img.(type) {
	case *image.NRGBA:
		copyRed(frame, decoded.Pix, decoded.Stride, decoded.PixOffset(bounds.Min.X, bounds.Min.Y))
	case *image.RGBA:
		// Premultiplied; equal to the straight values while alpha is 255,
		// which holds for every test screenshot.
		copyRed(frame, decoded.Pix, decoded.Stride, decoded.PixOffset(bounds.Min.X, bounds.Min.Y))
	default:
		for row := 0; row < frame.Height; row++ {
			for column := 0; column < frame.Width; column++ {
				red, _, _, _ := img.At(bounds.Min.X+column, bounds.Min.Y+row).RGBA()
				frame.Pix[row*frame.Width+column] = uint8(red >> 8)
			}
		}
	}
	return frame
}

// copyRed copies the red byte of each 4-byte pixel, row by row.
func copyRed(frame redFrame, pix []uint8, stride, offset int) {
	for row := 0; row < frame.Height; row++ {
		line := pix[offset+row*stride:]
		for column := 0; column < frame.Width; column++ {
			frame.Pix[row*frame.Width+column] = line[column*4]
		}
	}
}

// The expected values were read independently of loadRed (Python Pillow).
func TestLoadRedReadsEveryScreenshot(t *testing.T) {
	tests := []struct {
		file          string
		width, height int
		column, row   int
		red           uint8
	}{
		{"1280x720-door.png", 1280, 720, 640, 360, 250},
		{"1280x720-logo.png", 1280, 720, 1238, 614, 255},
		{"1280x720-legacy.png", 1280, 720, 640, 360, 254},
		{"1280x720-dark.png", 1280, 720, 640, 360, 43},
		{"2560x1440-4-tick-screen-space-door.png", 2560, 1440, 1280, 720, 251},
		{"2560x1440-4-tick-screen-space-black-logo.png", 2560, 1440, 2488, 1256, 255},
		{"2560x1440-4-tick-screen-space-dark-area.png", 2560, 1440, 1280, 720, 255},
		{"2560x1440-door.png", 2560, 1440, 1280, 720, 248},
		{"2560x1440-logo.png", 2560, 1440, 2377, 1186, 217},
		{"3840x2160-door.png", 3840, 2160, 1920, 1080, 250},
		{"3840x2160-door-closed.png", 3840, 2160, 1920, 1080, 3},
		{"3840x2160-legacy.png", 3840, 2160, 1920, 1080, 255},
		{"3840x2160-logo.png", 3840, 2160, 3565, 1780, 203},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			frame := loadRed(t, tc.file)
			if frame.Width != tc.width || frame.Height != tc.height {
				t.Fatalf("size = %dx%d, want %dx%d", frame.Width, frame.Height, tc.width, tc.height)
			}
			if len(frame.Pix) != tc.width*tc.height {
				t.Fatalf("len(Pix) = %d, want %d", len(frame.Pix), tc.width*tc.height)
			}
			if got := frame.At(tc.column, tc.row); got != tc.red {
				t.Errorf("red at (%d,%d) = %d, want %d", tc.column, tc.row, got, tc.red)
			}
		})
	}
}
