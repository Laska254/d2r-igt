package instance

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

var errStillRunning = errors.New("still running")

// Takeover stops the d2r-igt recorded in pidPath, if it is still running, and
// records the current process instead. The returned release removes the
// record if it is still ours.
func Takeover(pidPath string, log *slog.Logger) (release func(), err error) {
	if data, err := os.ReadFile(pidPath); err == nil {
		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err == nil && pid > 0 && pid != os.Getpid() && isD2RIGT(pid) {
			log.Info("stopping previous d2r-igt", "pid", pid)
			if err := stop(pid, 5*time.Second); err != nil {
				return nil, fmt.Errorf("stop previous d2r-igt (pid %d): %w", pid, err)
			}
		}
	}

	own := strconv.Itoa(os.Getpid())
	if err := os.WriteFile(pidPath, []byte(own+"\n"), 0o644); err != nil {
		return nil, err
	}
	return func() {
		if data, err := os.ReadFile(pidPath); err == nil && strings.TrimSpace(string(data)) == own {
			_ = os.Remove(pidPath)
		}
	}, nil
}
