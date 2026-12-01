//go:build !linux

package capture

// open is not implemented outside Linux yet: it returns an error saying
// window capture is not implemented on this OS.
func open(title string) (Window, error) {
	return nil, nil
}
