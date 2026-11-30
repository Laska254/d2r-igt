package detect

// MaxLogicalSize is the longest side, in pixels, of the logical frame that
// Loading works on: the Game Window is scaled to fit inside
// MaxLogicalSize x MaxLogicalSize.
const MaxLogicalSize = 160

// Frame gives the red values of a logical frame: the Game Window scaled to
// LogicalSize. Loading reads only a few whole columns and rows of it, so a
// Frame can fetch just the pixels behind those lines.
type Frame interface {
	// Size returns the width and height of the logical frame.
	Size() (width, height int)
	// Column returns the red values of one column, top to bottom; its
	// length is the frame's height.
	Column(column int) []uint8
	// Row returns the red values of one row, left to right; its length is
	// the frame's width.
	Row(row int) []uint8
}

// LogicalSize returns the size of the logical frame for a Game Window of
// the given size: the window scaled, keeping its aspect ratio, so its longer
// side is MaxLogicalSize. The shorter side is rounded to the nearest pixel
// and is at least 1. A window with a side of 0 or less gives 0, 0.
func LogicalSize(windowWidth, windowHeight int) (width, height int) {
	if windowWidth <= 0 || windowHeight <= 0 {
		return 0, 0
	}
	if windowWidth >= windowHeight {
		return MaxLogicalSize, max(1, scaleRounded(windowHeight, windowWidth))
	}
	return max(1, scaleRounded(windowWidth, windowHeight)), MaxLogicalSize
}

// scaleRounded returns side*MaxLogicalSize/longest, rounded to the nearest
// whole pixel.
func scaleRounded(side, longest int) int {
	return (side*MaxLogicalSize + longest/2) / longest
}
