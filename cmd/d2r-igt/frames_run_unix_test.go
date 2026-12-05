//go:build unix

package main

import (
	"bytes"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Laska254/d2r-igt/internal/capture"
	"github.com/Laska254/d2r-igt/internal/detect"
)

// runningD2RIGT starts a process named d2r-igt (a copy of sleep), as a
// d2r-igt already running would be, writes its pid to the pid file in the
// runtime folder, and returns the pid. The cleanup kills it.
func runningD2RIGT(t *testing.T, runtime string) int {
	t.Helper()
	path, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep binary to stand in for a running d2r-igt")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "d2r-igt")
	if err := os.WriteFile(binary, data, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	reaped := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(reaped)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-reaped
	})
	if err := os.MkdirAll(filepath.Join(runtime, "d2r-igt"), 0o755); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	writeFile(t, filepath.Join(runtime, "d2r-igt", "pid"), strconv.Itoa(pid)+"\n")
	return pid
}

// stillRuns reports whether pid is a live process (not gone, not a zombie).
func stillRuns(pid int) bool {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	// pid (comm) state ...
	rest := strings.Fields(string(data[bytes.LastIndexByte(data, ')')+1:]))
	return len(rest) > 0 && rest[0] != "Z"
}

// A -save-frames folder that is refused (it holds an earlier dump) or cannot
// be created stops d2r-igt with code 1 before anything starts (user
// decision, review finding 1): a running d2r-igt is left running and keeps
// its pid file, the game is not started and the Game Window not looked for,
// the folder is unchanged, and the error names the folder without blaming
// the Game Window. A plain run prints it on standard error as "d2r-igt: ...",
// like every other start failure.
func TestRunSaveFramesOnABadFolderStartsNothing(t *testing.T) {
	folders := []struct {
		name string
		// folder returns the -save-frames folder and the path the error must
		// name.
		folder func(t *testing.T) (dir, named string)
	}{
		{"holds an earlier dump", func(t *testing.T) (string, string) {
			dir := copyDump(t)
			return dir, dir
		}},
		{"cannot be created", func(t *testing.T) (string, string) {
			blocker := filepath.Join(t.TempDir(), "file")
			writeFile(t, blocker, "")
			return filepath.Join(blocker, "dump"), blocker
		}},
	}
	for _, folder := range folders {
		for _, launch := range []bool{false, true} {
			name := folder.name + "/run"
			if launch {
				name = folder.name + "/launch"
			}
			t.Run(name, func(t *testing.T) {
				runtime := runtimeDir(t)
				t.Setenv("HOME", t.TempDir())
				pid := runningD2RIGT(t, runtime)
				pidFile := filepath.Join(runtime, "d2r-igt", "pid")
				pidBefore, err := os.ReadFile(pidFile)
				if err != nil {
					t.Fatal(err)
				}
				dir, named := folder.folder(t)
				before := snapshotDirIfAny(t, dir)
				marker := filepath.Join(t.TempDir(), "marker")
				args := []string{"-save-frames", dir, "-log", "", "-lso", "", "-livesplit", "", "-state", "", "-autostart=false"}
				if launch {
					args = append(append([]string{"launch"}, args...), markerCommand(marker)...)
				}
				var looked atomic.Int32
				open := func(string) (capture.Window, error) {
					looked.Add(1)
					return nil, capture.ErrNotFound
				}
				stderr := &syncBuffer{}
				done := make(chan int, 1)
				go func() { done <- runCommand(args, io.Discard, stderr, open, newParent(1000).get, time.Millisecond) }()
				select {
				case code := <-done:
					if code != 1 {
						t.Errorf("exit code = %d, want 1; stderr:\n%s", code, stderr.String())
					}
				case <-time.After(waitTimeout):
					t.Fatalf("d2r-igt kept going on a -save-frames folder it cannot use; stderr:\n%s", stderr.String())
				}

				if !stillRuns(pid) {
					t.Error("the running d2r-igt was stopped")
				}
				if got, err := os.ReadFile(pidFile); err != nil || !bytes.Equal(got, pidBefore) {
					t.Errorf("pid file = %q (%v), want %q untouched (no takeover)", got, err, pidBefore)
				}
				if n := looked.Load(); n != 0 {
					t.Errorf("the Game Window was looked for %d times, want 0 (no game started, no watch)", n)
				}
				log := stderr.String()
				if strings.Contains(log, "started the game") {
					t.Errorf("the game was started; stderr:\n%s", log)
				}
				if !strings.Contains(log, named) {
					t.Errorf("stderr = %q, want it to name %s", log, named)
				}
				if strings.Contains(log, "Game Window") {
					t.Errorf("stderr = %q, want the folder error not worded as a Game Window failure", log)
				}
				if !launch && !hasLine(log, "d2r-igt: ", named) {
					t.Errorf("stderr = %q, want a line starting with %q naming %s", log, "d2r-igt: ", named)
				}
				if after := snapshotDirIfAny(t, dir); !maps.Equal(after, before) {
					t.Errorf("the folder changed: %v before, %v after", keys(before), keys(after))
				}
			})
		}
	}
}

// hasLine reports whether text has a line starting with prefix and
// containing want.
func hasLine(text, prefix, want string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, prefix) && strings.Contains(line, want) {
			return true
		}
	}
	return false
}

// snapshotDirIfAny is snapshotDir, or nil when dir cannot be read (it does
// not exist, or a file stands in its path).
func snapshotDirIfAny(t *testing.T, dir string) map[string]string {
	t.Helper()
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil
	}
	return snapshotDir(t, dir)
}

func keys(files map[string]string) []string {
	var names []string
	for name := range files {
		names = append(names, name)
	}
	return names
}

// openFiles returns the paths of every file this process has open.
func openFiles(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skipf("cannot list the open files: %v", err)
	}
	var paths []string
	for _, entry := range entries {
		if path, err := os.Readlink(filepath.Join("/proc/self/fd", entry.Name())); err == nil {
			paths = append(paths, path)
		}
	}
	return paths
}

// runCommand owns the frame dump it opens: on every way out, before watch
// (a start failure after the dump is open) and after it, checks.csv is
// closed when it returns. A dump that recorded no Check takes its checks.csv
// away again (user decision, 2026-12-05), so the very same command can be
// run again; one that recorded a Check is kept.
func TestRunClosesTheFrameDumpOnEveryReturn(t *testing.T) {
	tests := []struct {
		name string
		// extra flags, and the opener.
		extra func(t *testing.T) []string
		open  func(t *testing.T) opener
		// kept is the Checks checks.csv keeps; none: it is removed.
		kept []int
	}{
		{"watch ends", func(*testing.T) []string { return []string{"-lso", ""} },
			func(*testing.T) opener {
				return func(string) (capture.Window, error) { return nil, capture.ErrUnsupported }
			}, nil},
		{"the LiveSplit One server cannot listen", func(t *testing.T) []string {
			taken, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { taken.Close() })
			return []string{"-lso", taken.Addr().String()}
		}, func(*testing.T) opener { return noWindow }, nil},
		{"watch ends after recording a Check", func(*testing.T) []string { return []string{"-lso", ""} },
			func(t *testing.T) opener {
				dark := shotStep(t, "1280x720-dark.png", detect.Playing)
				window := newFakeWindow(dark, step{shot: dark.shot, lost: true})
				return (&fakeOpener{results: []openResult{{window: window}, {err: capture.ErrUnsupported}}}).open
			}, []int{1}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runtimeDir(t)
			t.Setenv("HOME", t.TempDir())
			dir := t.TempDir()
			real, err := filepath.EvalSymlinks(dir)
			if err != nil {
				t.Fatal(err)
			}
			checks := filepath.Join(real, checksFile)
			args := append([]string{"-save-frames", dir, "-log", "", "-livesplit", "", "-state", "", "-autostart=false"}, test.extra(t)...)
			run := func(open opener) string {
				t.Helper()
				stderr := &syncBuffer{}
				done := make(chan int, 1)
				go func() { done <- runCommand(args, io.Discard, stderr, open, newParent(1000).get, time.Millisecond) }()
				select {
				case code := <-done:
					if code != 1 {
						t.Errorf("exit code = %d, want 1; stderr:\n%s", code, stderr.String())
					}
				case <-time.After(waitTimeout):
					t.Fatalf("d2r-igt did not stop; stderr:\n%s", stderr.String())
				}
				for _, path := range openFiles(t) {
					if path == checks {
						t.Errorf("%s is still open after d2r-igt returned", checks)
					}
				}
				return stderr.String()
			}
			run(test.open(t))

			if test.kept != nil {
				var got []int
				for _, line := range readDumpLines(t, dir) {
					got = append(got, line.check)
				}
				if !slices.Equal(got, test.kept) {
					t.Errorf("checks.csv keeps Checks %v, want %v", got, test.kept)
				}
				return
			}
			if got := snapshotDir(t, dir); len(got) != 0 {
				t.Errorf("a dump with no Check left %q in the folder, want nothing", keys(got))
			}
			// The same command again is not refused for the folder.
			if log := run(test.open(t)); strings.Contains(log, checksFile) {
				t.Errorf("the same command again failed on the folder; stderr:\n%s", log)
			}
		})
	}
}
