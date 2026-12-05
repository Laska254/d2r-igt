package main

import (
	"os"
	"syscall"
)

// Device major numbers of Linux terminals. A character device alone says
// nothing: /dev/null is one too.
const (
	ttyMajor      = 4   // virtual consoles and serial lines
	consoleMajor  = 5   // /dev/tty, /dev/console, /dev/ptmx
	firstPtyMajor = 136 // pseudo-terminals, as terminal emulators open them
	lastPtyMajor  = 143
)

// isTerminal reports whether file is a terminal.
func isTerminal(file *os.File) bool {
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	status, ok := info.Sys().(*syscall.Stat_t)
	return ok && isTerminalDevice(uint64(status.Rdev))
}

// isTerminalDevice reports whether device is the number of a terminal.
func isTerminalDevice(device uint64) bool {
	major := (device>>8)&0xfff | (device>>32)&^0xfff
	return major == ttyMajor || major == consoleMajor || (major >= firstPtyMajor && major <= lastPtyMajor)
}
