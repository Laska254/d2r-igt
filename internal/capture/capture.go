package capture

import (
	"errors"

	"github.com/Laska254/d2r-igt/internal/detect"
)

// ErrNotFound means no viewable Game Window with the title exists right now.
var ErrNotFound = errors.New("game window not found")

// Window is an open Game Window. Size and Rects read it at its full
// resolution; Rects fetches every rectangle of a batch in one round trip to
// the display server.
type Window interface {
	detect.Source
	// Refresh re-reads the window's size; it fails once the window is gone.
	Refresh() error
	// Close ends the connection to the display server.
	Close() error
}

// Open finds the viewable window titled title and opens it. It returns
// ErrNotFound when there is none; hidden windows with the same title are
// skipped.
func Open(title string) (Window, error) {
	return open(title)
}
