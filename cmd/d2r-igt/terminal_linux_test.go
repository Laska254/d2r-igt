package main

import (
	"os"
	"testing"
)

func TestIsTerminalDevice(t *testing.T) {
	device := func(major, minor uint64) uint64 { return major<<8 | minor }
	for name, test := range map[string]struct {
		device uint64
		want   bool
	}{
		"/dev/null":         {device(1, 3), false},
		"virtual console":   {device(4, 1), true},
		"/dev/tty":          {device(5, 0), true},
		"block of printers": {device(6, 0), false},
		"below the ptys":    {device(135, 0), false},
		"first pty":         {device(136, 0), true},
		"last pty":          {device(143, 255), true},
		"above the ptys":    {device(144, 0), false},
		"major above 4095":  {1<<44 | device(4, 0), false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := isTerminalDevice(test.device); got != test.want {
				t.Errorf("isTerminalDevice(%#x) = %v, want %v", test.device, got, test.want)
			}
		})
	}
}

// /dev/ptmx opens a new pseudo-terminal, so the terminal side of qrOut runs in
// this process too.
func TestQROutOfANewPseudoTerminal(t *testing.T) {
	terminal, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	t.Cleanup(func() { _ = terminal.Close() })
	if got := qrOut(terminal); got != terminal {
		t.Errorf("qrOut(pseudo-terminal) = %v, want the terminal", got)
	}
}

func TestQROutIsNilForAClosedFile(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "closed")
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if got := qrOut(file); got != nil {
		t.Errorf("qrOut(closed file) = %v, want nil", got)
	}
}
