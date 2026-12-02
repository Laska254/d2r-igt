//go:build unix

package instance

import (
	"errors"
	"syscall"
	"testing"
	"time"
)

func TestStopKeepsGoingWhenSignalIsNotPermitted(t *testing.T) {
	old := sendSignal
	defer func() { sendSignal = old }()
	sendSignal = func(int, syscall.Signal) error { return syscall.EPERM }
	if err := stop(1, time.Millisecond); !errors.Is(err, errStillRunning) {
		t.Fatalf("stop = %v, want errStillRunning", err)
	}
}

func TestWaitGoneTreatsEPERMAsStillThere(t *testing.T) {
	old := sendSignal
	defer func() { sendSignal = old }()
	sendSignal = func(int, syscall.Signal) error { return syscall.EPERM }
	if waitGone(1, 30*time.Millisecond) {
		t.Fatal("waitGone = true on EPERM")
	}
}

func TestStopEscalatesWhenProcessStaysAfterTerm(t *testing.T) {
	old := sendSignal
	defer func() { sendSignal = old }()
	sendSignal = func(int, syscall.Signal) error { return nil }
	if err := stop(1, time.Millisecond); !errors.Is(err, errStillRunning) {
		t.Fatalf("stop = %v, want errStillRunning", err)
	}
}
