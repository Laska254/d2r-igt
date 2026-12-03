package capture

import (
	"errors"

	"github.com/Laska254/d2r-igt/internal/detect"
)

// ErrNotFound means no viewable Game Window with the title exists right now.
var ErrNotFound = errors.New("game window not found")

// ErrUnsupported means Game Window capture is not implemented on this OS (it exists on Linux and Windows), so
// retrying Open can never succeed.
var ErrUnsupported = errors.New("game window capture is not supported on this OS")

// Window is an open Game Window. Size and Rects read it at its full
// resolution; Rects fetches every rectangle of a batch together (one round trip
// to the X server on Linux).
type Window interface {
	detect.Source
	// Refresh re-reads the window's size; it fails once the window is gone.
	Refresh() error
	// Close releases what Open acquired.
	Close() error
}

// Open finds the viewable window titled title and opens it. It returns
// ErrNotFound when there is none, and an error wrapping ErrUnsupported on an OS
// it cannot capture on; hidden windows with the same title are
// skipped.
func Open(title string) (Window, error) {
	return open(title)
}
