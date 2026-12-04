//go:build unix

package instance

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
)

// isD2RIGT reports whether pid is a running process whose name
// (/proc/<pid>/comm) starts with d2r-igt, so a stale record never makes us
// signal a process that reused the pid. A prefix, because release assets and
// renamed builds (d2r-igt-linux-amd64, d2r-igt-15) show up in comm truncated
// to 15 characters or with a suffix.
func isD2RIGT(pid int) bool {
	comm, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	return err == nil && strings.HasPrefix(strings.TrimSpace(string(comm)), "d2r-igt")
}

// stop sends pid SIGTERM, waits up to timeout for it to be gone, then sends
// SIGKILL. It returns an error when pid is still there after the SIGKILL.
func stop(pid int, timeout time.Duration) error {
	if err := sendSignal(pid, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return nil // already gone
		}
		return errStillRunning // e.g. EPERM: it is there and we cannot stop it
	}
	if waitGone(pid, timeout) {
		return nil
	}
	_ = sendSignal(pid, syscall.SIGKILL)
	if waitGone(pid, 500*time.Millisecond) {
		return nil
	}
	return errStillRunning
}

// sendSignal is syscall.Kill, replaceable in tests.
var sendSignal = func(pid int, sig syscall.Signal) error { return syscall.Kill(pid, sig) }

// exited reports whether pid no longer runs. ESRCH means it is gone; EPERM
// means it is there but belongs to someone else. A process that has exited but
// whose parent has not reaped it yet (a zombie) still answers signal 0, so it
// counts as gone too: nothing is left to stop.
func exited(pid int) bool {
	if errors.Is(sendSignal(pid, 0), syscall.ESRCH) {
		return true
	}
	return isZombie(pid)
}

// isZombie reports whether /proc/<pid>/stat says pid has exited (state Z) or
// is dead (X). An unreadable or garbled stat counts as not a zombie.
func isZombie(pid int) bool {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return err == nil && zombieState(string(stat))
}

// zombieState parses a /proc/<pid>/stat line: "pid (comm) S ...". The comm may
// contain spaces and parentheses, so the state is the field after the last ')'.
func zombieState(stat string) bool {
	i := strings.LastIndexByte(stat, ')')
	if i < 0 {
		return false
	}
	fields := strings.Fields(stat[i+1:])
	return len(fields) > 0 && (fields[0] == "Z" || fields[0] == "X")
}

// waitGone polls until pid no longer exists or timeout passes.
func waitGone(pid int, timeout time.Duration) bool {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if exited(pid) {
			return true
		}
		select {
		case <-deadline.C:
			return exited(pid)
		case <-tick.C:
		}
	}
}
