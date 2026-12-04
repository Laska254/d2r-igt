//go:build unix

package instance

import (
	"os/exec"
	"testing"
	"time"
)

func TestZombieState(t *testing.T) {
	tests := []struct {
		name string
		stat string
		want bool
	}{
		{"zombie", "12 (d2r-igt) Z 1 2 3", true},
		{"dead", "12 (d2r-igt) X 1 2 3", true},
		{"sleeping", "12 (d2r-igt) S 1 2 3", false},
		{"comm with spaces and parens", "12 (a) Z (b) S 1 2", false},
		{"comm looks like zombie", "12 (x ) Z) R 1", false},
		{"no parenthesis", "garbled", false},
		{"nothing after comm", "12 (d2r-igt)", false},
	}
	for _, tc := range tests {
		if got := zombieState(tc.stat); got != tc.want {
			t.Errorf("%s: zombieState(%q) = %v, want %v", tc.name, tc.stat, got, tc.want)
		}
	}
}

func TestIsZombieFalseWhenStatUnreadable(t *testing.T) {
	if isZombie(1 << 30) {
		t.Fatal("isZombie of a missing pid = true")
	}
}

// startZombie runs a child that exits at once and is not reaped until cleanup.
func startZombie(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Wait() })
	deadline := time.Now().Add(5 * time.Second)
	for !isZombie(cmd.Process.Pid) {
		if time.Now().After(deadline) {
			t.Fatal("child never became a zombie")
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cmd.Process.Pid
}

func TestExitedTreatsZombieAsGone(t *testing.T) {
	if !exited(startZombie(t)) {
		t.Fatal("exited(zombie) = false")
	}
}

func TestWaitGoneAndStopTreatZombieAsGone(t *testing.T) {
	pid := startZombie(t)
	start := time.Now()
	if !waitGone(pid, 5*time.Second) {
		t.Fatal("waitGone(zombie) = false")
	}
	if err := stop(pid, 5*time.Second); err != nil {
		t.Fatalf("stop(zombie) = %v", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("took %v, want quick", d)
	}
}
