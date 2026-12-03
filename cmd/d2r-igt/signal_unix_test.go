//go:build unix

package main

import (
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

// d2r-igt runs until SIGINT (Ctrl+C) or SIGTERM and then exits cleanly with
// code 0. No X server is reachable in this test, so the loop keeps retrying
// to open the Game Window until the signal comes.
func TestRunExitsCleanlyOnSignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Setenv("DISPLAY", ":65000")
			t.Setenv("HOME", t.TempDir())
			// The test catches the signal too, so a run that does not
			// catch it cannot kill the test binary.
			caught := make(chan os.Signal, 1)
			signal.Notify(caught, sig)
			defer signal.Stop(caught)

			stderr := &syncBuffer{}
			out := &syncBuffer{}
			code := make(chan int, 1)
			go func() { code <- run(nil, out, stderr) }()

			// run logs this only once it is listening for signals.
			stderr.waitFor(t, "waiting for the Game Window")
			if err := syscall.Kill(os.Getpid(), sig); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-code:
				if got != 0 {
					t.Errorf("exit code = %d, want 0; stderr:\n%s", got, stderr.String())
				}
			case <-time.After(waitTimeout):
				t.Fatalf("run did not return within %v of %v; stderr:\n%s", waitTimeout, sig, stderr.String())
			}
			for _, line := range []string{"d2r-igt started", "d2r-igt stopped"} {
				if stderr.count(line) != 1 {
					t.Errorf("%d lines %q on stderr, want 1; stderr:\n%s", stderr.count(line), line, stderr.String())
				}
			}
			if out.String() != "" {
				t.Errorf("stdout = %q, want empty", out.String())
			}
		})
	}
}
