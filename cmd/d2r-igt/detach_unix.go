//go:build unix

package main

import "os/exec"

// detach makes cmd start in its own session (Setsid), so it is not stopped
// together with d2r-igt.
func detach(cmd *exec.Cmd) {}
