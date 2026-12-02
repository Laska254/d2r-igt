package main

import (
	"fmt"
	"os"
	"testing"
)

// TestMain points XDG_RUNTIME_DIR at a temporary folder, so no test that
// leaves -state at its default can touch the real state file the OBS plugin
// reads.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "d2r-igt-runtime-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("XDG_RUNTIME_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
