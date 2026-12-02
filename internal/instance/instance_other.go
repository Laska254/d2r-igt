//go:build !unix

package instance

import "time"

// A second d2r-igt is not replaced on this OS; it fails on the busy LiveSplit
// One port instead.
func isD2RIGT(int) bool { return false }

func stop(int, time.Duration) error { return nil }
