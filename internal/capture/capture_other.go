//go:build !linux

package capture

import (
	"fmt"
	"runtime"
)

// open is not implemented outside Linux yet: it returns an error saying
// window capture is not implemented on this OS.
func open(string) (Window, error) {
	return nil, fmt.Errorf("game window capture is not implemented on %s yet", runtime.GOOS)
}
