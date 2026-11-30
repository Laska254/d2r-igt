package detect

import "image"

// Source gives the red values of rectangles of the Game Window at its full
// resolution. Capture code implements it; a SampledFrame reads through it.
type Source interface {
	// Size returns the width and height of the Game Window in pixels.
	Size() (width, height int)
	// Rects returns the red values of each rectangle, row by row, in the
	// order asked. All rectangles are fetched in one batch: one round trip
	// to the display server.
	Rects(rects []image.Rectangle) ([][]uint8, error)
}

// SampledFrame is a Frame backed by a Source. Each logical pixel is the
// average of the Game Window pixels behind it, but only every step-th source
// line of each logical column and row is read: step 1 is a full area-average
// downscale, steps 2 and 3 give the same answers on the reference
// screenshots at a fraction of the cost (ADR-0001).
//
// Lines are fetched on demand and kept; Prefetch fetches many in one batch.
// A SampledFrame is meant for one Check and is not safe for concurrent use.
type SampledFrame struct{}

// NewSampledFrame reads the source's size once and returns a frame with no
// lines fetched yet. A step below 1 counts as 1.
func NewSampledFrame(source Source, step int) *SampledFrame {
	return &SampledFrame{}
}

// Size returns the size of the logical frame: LogicalSize of the source's
// size when the frame was made.
func (frame *SampledFrame) Size() (width, height int) {
	return 0, 0
}

// Column returns the red values of one logical column, top to bottom,
// fetching it first if needed. A column outside the frame, or one the
// source failed to give, reads as black.
func (frame *SampledFrame) Column(column int) []uint8 {
	return nil
}

// Row returns the red values of one logical row, left to right, fetching it
// first if needed. A row outside the frame, or one the source failed to
// give, reads as black.
func (frame *SampledFrame) Row(row int) []uint8 {
	return nil
}

// Prefetch fetches the given logical columns and rows that are not fetched
// yet, all in one batch. Lines outside the frame are ignored; with nothing
// new to fetch, the source is not asked.
func (frame *SampledFrame) Prefetch(columns, rows []int) {}

// Err returns the first error the source gave, or nil. Lines that failed to
// load read as black, so a Loading answer is only trusted while Err is nil.
func (frame *SampledFrame) Err() error {
	return nil
}
