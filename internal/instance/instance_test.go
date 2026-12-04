//go:build linux

package instance

import (
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// namedCopy copies the binary found as src to dir/name, so a process started
// from it has /proc/<pid>/comm == name.
func namedCopy(t *testing.T, src, name string) string {
	t.Helper()
	path, err := exec.LookPath(src)
	if err != nil {
		t.Skipf("no %s binary", src)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return dst
}

// start runs cmd and reaps it once it exits; the cleanup kills it and waits for the reaper.
func start(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	reaped := make(chan struct{})
	go func() { _ = cmd.Wait(); close(reaped) }() // exit status is irrelevant: we killed it
	t.Cleanup(func() {
		_ = cmd.Process.Kill() // best-effort: it may be gone already
		<-reaped
	})
}

func writePid(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readPid(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestTakeoverWritesOwnPidAndReleaseRemovesIt(t *testing.T) {
	pidPath := filepath.Join(t.TempDir(), "pid")
	release, err := Takeover(pidPath, quiet)
	if err != nil {
		t.Fatal(err)
	}
	if got := readPid(t, pidPath); got != strconv.Itoa(os.Getpid()) {
		t.Fatalf("pid file = %q, want our pid", got)
	}
	release()
	if _, err := os.Stat(pidPath); !os.IsNotExist(err) {
		t.Errorf("pid file still there after release: %v", err)
	}
}

func TestReleaseKeepsPidFileOfAnotherInstance(t *testing.T) {
	pidPath := filepath.Join(t.TempDir(), "pid")
	release, err := Takeover(pidPath, quiet)
	if err != nil {
		t.Fatal(err)
	}
	writePid(t, pidPath, "1\n") // a newer instance took over
	release()
	if got := readPid(t, pidPath); got != "1" {
		t.Errorf("release touched a pid file that is not ours: %q", got)
	}
}

func TestTakeoverReplacesRunningD2RIGT(t *testing.T) {
	dir := t.TempDir()
	old := exec.Command(namedCopy(t, "sleep", "d2r-igt"), "60")
	start(t, old)
	pidPath := filepath.Join(dir, "pid")
	writePid(t, pidPath, strconv.Itoa(old.Process.Pid)+"\n")

	release, err := Takeover(pidPath, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	if !exited(old.Process.Pid) {
		t.Fatal("Takeover returned while the previous d2r-igt still runs")
	}
	if got := readPid(t, pidPath); got != strconv.Itoa(os.Getpid()) {
		t.Errorf("pid file = %q, want our pid", got)
	}
}

func TestTakeoverIgnoresPidOfAnotherProgram(t *testing.T) {
	other := exec.Command(namedCopy(t, "sleep", "not-d2r-igt"), "60")
	start(t, other)
	pidPath := filepath.Join(t.TempDir(), "pid")
	writePid(t, pidPath, strconv.Itoa(other.Process.Pid))

	release, err := Takeover(pidPath, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if got := readPid(t, pidPath); got != strconv.Itoa(os.Getpid()) {
		t.Errorf("pid file = %q, want our pid", got)
	}
	if !alive(other.Process.Pid) {
		t.Fatal("a process that is not d2r-igt was stopped")
	}
}

func TestTakeoverIgnoresOwnPidInFile(t *testing.T) {
	pidPath := filepath.Join(t.TempDir(), "pid")
	writePid(t, pidPath, strconv.Itoa(os.Getpid()))
	release, err := Takeover(pidPath, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if got := readPid(t, pidPath); got != strconv.Itoa(os.Getpid()) {
		t.Errorf("pid file = %q, want our pid", got)
	}
}

func TestTakeoverIgnoresUnusablePidFiles(t *testing.T) {
	for name, content := range map[string]string{
		"empty":    "",
		"garbage":  "not a pid\n",
		"negative": "-1\n",
		"zero":     "0\n",
		"no such":  "4194305\n",
	} {
		t.Run(name, func(t *testing.T) {
			pidPath := filepath.Join(t.TempDir(), "pid")
			writePid(t, pidPath, content)
			release, err := Takeover(pidPath, quiet)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			if got := readPid(t, pidPath); got != strconv.Itoa(os.Getpid()) {
				t.Errorf("pid file = %q, want our pid", got)
			}
		})
	}
}

func TestTakeoverFailsWhenPidFileCannotBeWritten(t *testing.T) {
	pidPath := filepath.Join(t.TempDir(), "missing", "pid")
	release, err := Takeover(pidPath, quiet)
	if err == nil {
		release()
		t.Fatal("want an error for an unwritable pid file")
	}
}

func TestTakeoverFailsWhenPreviousInstanceCannotBeStopped(t *testing.T) {
	if testing.Short() {
		t.Skip("waits the full 5 s grace period")
	}
	// Signals are swallowed, so the process really keeps running.
	oldSignal := sendSignal
	sendSignal = func(int, syscall.Signal) error { return nil }
	t.Cleanup(func() { sendSignal = oldSignal })
	old := exec.Command(namedCopy(t, "sleep", "d2r-igt"), "60")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = old.Process.Kill(); _ = old.Wait() })
	pidPath := filepath.Join(t.TempDir(), "pid")
	writePid(t, pidPath, strconv.Itoa(old.Process.Pid))

	release, err := Takeover(pidPath, quiet)
	if err == nil {
		release()
		t.Fatal("want an error when the previous instance stays")
	}
	if !strings.Contains(err.Error(), strconv.Itoa(old.Process.Pid)) {
		t.Errorf("error %q does not name the pid", err)
	}
	if got := readPid(t, pidPath); got != strconv.Itoa(old.Process.Pid) {
		t.Errorf("pid file changed to %q although takeover failed", got)
	}
}

func TestIsD2RIGTChecksProcessName(t *testing.T) {
	cases := []struct {
		name string
		comm string
		want bool
	}{
		{"d2r-igt", "d2r-igt", true},
		{"other name", "sleep", false},
		{"release asset, comm truncated to 15 chars", "d2r-igt-linux-a", true},
		{"renamed build", "d2r-igt-15", true},
		{"other name containing it", "my-d2r-igt", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd := exec.Command(namedCopy(t, "sleep", c.comm), "60")
			start(t, cmd)
			if got := isD2RIGT(cmd.Process.Pid); got != c.want {
				t.Errorf("isD2RIGT = %v, want %v", got, c.want)
			}
		})
	}
	if isD2RIGT(os.Getpid()) {
		t.Error("the test binary taken for d2r-igt")
	}
	if isD2RIGT(4194305) {
		t.Error("a pid that does not exist taken for d2r-igt")
	}
}

func TestStopTermsProcessAndWaitsForIt(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	start(t, cmd)
	if err := stop(cmd.Process.Pid, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	// Reaped or zombie: cmd.Wait may not have returned yet.
	if !exited(cmd.Process.Pid) {
		t.Fatal("stop returned before the process was gone")
	}
}

func TestStopKillsProcessThatIgnoresTerm(t *testing.T) {
	sh := namedCopy(t, "sh", "sh")
	cmd := exec.Command(sh, "-c", `trap '' TERM; echo ready; while :; do sleep 1; done`)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	start(t, cmd)
	buf := make([]byte, 6)
	if _, err := io.ReadFull(out, buf); err != nil { // the trap is installed
		t.Fatal(err)
	}
	if err := stop(cmd.Process.Pid, 200*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !exited(cmd.Process.Pid) {
		t.Fatal("process that ignores SIGTERM survived stop")
	}
}

func TestStopOnMissingProcessIsNotAnError(t *testing.T) {
	if err := stop(4194305, time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestStopReportsProcessThatStays(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	// Signals are swallowed, so the process really keeps running.
	oldSignal := sendSignal
	sendSignal = func(int, syscall.Signal) error { return nil }
	t.Cleanup(func() { sendSignal = oldSignal })
	if err := stop(cmd.Process.Pid, 200*time.Millisecond); err == nil {
		t.Fatal("want an error for a process that is still there after SIGKILL")
	}
}
