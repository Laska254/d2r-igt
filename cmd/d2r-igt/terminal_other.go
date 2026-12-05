//go:build !linux

package main

import "os"

// isTerminal reports false: terminals are only recognised on Linux, so no QR
// code is drawn elsewhere.
func isTerminal(*os.File) bool { return false }
