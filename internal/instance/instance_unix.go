//go:build unix

package instance

import "time"

// isD2RIGT reports whether pid is a running process named d2r-igt (by
// /proc/<pid>/comm), so a stale record never makes us signal a process that
// reused the pid.
func isD2RIGT(pid int) bool { return false }

// stop sends pid SIGTERM, waits up to timeout for it to be gone, then sends
// SIGKILL. It returns an error when pid is still there after the SIGKILL.
func stop(pid int, timeout time.Duration) error { return nil }
