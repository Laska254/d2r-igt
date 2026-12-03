package detect

import (
	"testing"
)

// The Menu screenshots are the user's own captures (issue #40), current
// graphics: the character screen the save & exit trick lands on.
var menuShots = []string{"1920x1080-menu-empty.png", "1920x1080-menu-select.png"}

// resized returns the screenshot scaled to the given size, each pixel the
// average of the screenshot pixels behind it.
func resized(shot redFrame, width, height int) redFrame {
	out := redFrame{Width: width, Height: height, Pix: make([]uint8, width*height)}
	for row := range height {
		top, bottom := row*shot.Height/height, max((row+1)*shot.Height/height, row*shot.Height/height+1)
		for column := range width {
			left, right := column*shot.Width/width, max((column+1)*shot.Width/width, column*shot.Width/width+1)
			var sum, count int
			for r := top; r < bottom; r++ {
				for c := left; c < right; c++ {
					sum += int(shot.At(c, r))
					count++
				}
			}
			out.Pix[row*width+column] = uint8(sum / count)
		}
	}
	return out
}

// classifyWindow checks a window's answer at the area average and at steps
// 1 to 3, each Check in at most two batches.
func classifyWindow(t *testing.T, window redFrame, want Screen) {
	t.Helper()
	if got := Classify(downscale(t, window)); got != want {
		t.Errorf("Classify at the area average = %v, want %v", got, want)
	}
	for _, step := range []int{1, 2, 3} {
		source := &fakeSource{t: t, width: window.Width, height: window.Height, red: window.At}
		if got := Classify(NewSampledFrame(source, step)); got != want {
			t.Errorf("Classify at step %d = %v, want %v", step, got, want)
		}
		checkCheckBatches(t, source)
	}
}

// classifyShot checks a screenshot of testdata/.
func classifyShot(t *testing.T, file string, want Screen) {
	t.Helper()
	classifyWindow(t, loadRed(t, file), want)
}

// Both character screens are a Menu at their size, downscaled to 1280x720
// and inside a Wine frame.
func TestClassifyFindsTheCharacterScreenAsAMenu(t *testing.T) {
	for _, file := range menuShots {
		t.Run(file+"/native", func(t *testing.T) { classifyShot(t, file, Menu) })
		t.Run(file+"/1280x720", func(t *testing.T) {
			classifyWindow(t, resized(loadRed(t, file), 1280, 720), Menu)
		})
		t.Run(file+"/wine frame", func(t *testing.T) {
			classifyWindow(t, wineFramed(loadRed(t, file)), Menu)
		})
		t.Run(file+"/1280x720 wine frame", func(t *testing.T) {
			classifyWindow(t, wineFramed(resized(loadRed(t, file), 1280, 720)), Menu)
		})
		t.Run(file+"/1600x900 wine frame", func(t *testing.T) {
			classifyWindow(t, wineFramed(resized(loadRed(t, file), 1600, 900)), Menu)
		})
	}
}

// A Loading Screen is still a Loading Screen and a playing screenshot is
// Playing: neither is a Menu, at the area average and at steps 1 to 3.
func TestClassifyKeepsTheLoadingScreenAndPlayingAnswers(t *testing.T) {
	for _, shot := range screenshots {
		want := Playing
		if shot.loading {
			want = LoadingScreen
		}
		t.Run(shot.file, func(t *testing.T) { classifyShot(t, shot.file, want) })
	}
}

// A frame with no size shows nothing: play.
func TestClassifyOfAnEmptyFrameIsPlaying(t *testing.T) {
	if got := Classify(newPixelFrame(t, 0, 0)); got != Playing {
		t.Errorf("Classify(empty) = %v, want Playing", got)
	}
}
