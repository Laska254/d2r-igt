//go:build !linux && !windows

package capture

import (
	"fmt"
	"runtime"
)

// open is not implemented outside Linux and Windows: it returns an error wrapping
// ErrUnsupported.
func open(string) (Window, error) {
	return nil, fmt.Errorf("%w (%s)", ErrUnsupported, runtime.GOOS)
}
