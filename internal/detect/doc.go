// Package detect decides from the pixels of the Game Window whether a
// Loading Screen is shown, in both the current and the legacy-graphics look,
// or a Menu (the character screen, where save & exit leads). The Menu check
// was calibrated on 16:9 only; other aspect ratios are unchecked.
//
// It is pure: it never does I/O and is tested on screenshots only. It can
// work on every n-th pixel line of a frame, so a Check stays cheap.
package detect
