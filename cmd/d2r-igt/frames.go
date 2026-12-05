package main

import (
	"io"
	"time"

	"github.com/Laska254/d2r-igt/internal/detect"
)

// checksFile is the file in a frame dump that lists its Checks, one line
// each after the header checksHeader.
const checksFile = "checks.csv"

// checksHeader is the first line of checksFile: the Check number, when the
// Check started (time.RFC3339Nano), the size of its logical frame
// (WIDTHxHEIGHT) and what it saw (screenName).
const checksHeader = "check,time,size,screen"

// logicalFrame is a whole logical frame in memory, as a frame dump holds it:
// red holds width*height red values, row by row. It is a detect.Frame; a
// column or row outside it reads as black, as on a detect.SampledFrame.
type logicalFrame struct {
	width, height int
	red           []uint8
}

// Size returns the width and height of the logical frame.
func (frame *logicalFrame) Size() (width, height int) {
	return 0, 0
}

// Column returns the red values of one column, top to bottom; a column
// outside the frame reads as black (height zeros).
func (frame *logicalFrame) Column(column int) []uint8 {
	return nil
}

// Row returns the red values of one row, left to right; a row outside the
// frame reads as black (width zeros).
func (frame *logicalFrame) Row(row int) []uint8 {
	return nil
}

// readWholeFrame reads the whole logical frame of source, sampled every
// step-th line as a detect.SampledFrame does, in one batch: one round trip.
// Its values equal those of detect.NewSampledFrame(source, step) on every
// column and row. It returns the source's error, and no Rects call at all for
// a source with a side of 0.
func readWholeFrame(source detect.Source, step int) (*logicalFrame, error) {
	return nil, nil
}

// frameFile returns the name of the frame file of Check number check in a
// frame dump: the number with six digits at least, then ".png".
func frameFile(check int) string {
	return ""
}

// screenName is the word a frame dump and the replay use for what a Check
// saw: "Loading Screen", "Menu" or "playing".
func screenName(screen detect.Screen) string {
	return ""
}

// frameDump records Checks into a folder for -save-frames: one frame file
// per Check (frameFile, an 8-bit grey PNG of the logical frame's red values)
// and one line per Check in checksFile.
type frameDump struct{}

// newFrameDump creates dir when missing and starts a new checksFile in it
// holding only the header, replacing any earlier one.
func newFrameDump(dir string) (*frameDump, error) {
	return nil, nil
}

// add records one Check: number check, started at at, its logical frame and
// what it saw. Its line is in checksFile when add returns. An empty frame
// (a side of 0) records nothing.
func (dump *frameDump) add(check int, at time.Time, frame *logicalFrame, screen detect.Screen) error {
	return nil
}

// Close closes checksFile.
func (dump *frameDump) Close() error {
	return nil
}

// dumpedCheck is one Check read back from a frame dump.
type dumpedCheck struct {
	// check is the Check number and at the time as written in checksFile.
	check int
	at    string
	// frame is the logical frame and recorded what the Check saw then.
	frame    *logicalFrame
	recorded detect.Screen
}

// replayDump reads the frame dump in dir, Check by Check in file order,
// calling each with every Check and what detect.Classify sees in its frame
// now. It returns an error, naming the file and line, for a missing or
// malformed dump; the Checks before the bad line have been passed to each.
func replayDump(dir string, each func(dumped dumpedCheck, screen detect.Screen)) error {
	return nil
}

// replayFrames is -replay-frames: it replays the frame dump in dir and
// writes to stdout the first Check and each Check whose answer differs from
// the one before, as "Check N at TIME: SCREEN".
func replayFrames(dir string, stdout io.Writer) error {
	return nil
}
