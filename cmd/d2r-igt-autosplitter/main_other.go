//go:build !wasip1

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "d2r-igt-autosplitter is a WebAssembly Auto Splitter; build it with: make autosplitter")
	os.Exit(1)
}
