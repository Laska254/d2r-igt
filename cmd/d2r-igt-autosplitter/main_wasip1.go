//go:build wasip1

package main

// main is never called: the module is built with -buildmode=c-shared, and the
// plugin calls the exported functions instead.
func main() {}

// update is called by the plugin's runtime on every tick. It does nothing yet.
//
//go:wasmexport update
func update() {}
