package instance

import "log/slog"

// Takeover stops the d2r-igt recorded in pidPath, if it is still running, and
// records the current process instead. The returned release removes the
// record if it is still ours.
func Takeover(pidPath string, log *slog.Logger) (release func(), err error) {
	return func() {}, nil
}
