package main

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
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
	return frame.width, frame.height
}

// Column returns the red values of one column, top to bottom; a column
// outside the frame reads as black (height zeros).
func (frame *logicalFrame) Column(column int) []uint8 {
	line := make([]uint8, frame.height)
	if column < 0 || column >= frame.width {
		return line
	}
	for row := range line {
		line[row] = frame.red[row*frame.width+column]
	}
	return line
}

// Row returns the red values of one row, left to right; a row outside the
// frame reads as black (width zeros).
func (frame *logicalFrame) Row(row int) []uint8 {
	line := make([]uint8, frame.width)
	if row >= 0 && row < frame.height {
		copy(line, frame.red[row*frame.width:])
	}
	return line
}

// readWholeFrame reads the whole logical frame of source, sampled every
// step-th line as a detect.SampledFrame does, in one batch: one round trip.
// Its values equal those of detect.NewSampledFrame(source, step) on every
// column and row. It returns the source's error, and no Rects call at all for
// a source with a side of 0.
func readWholeFrame(source detect.Source, step int) (*logicalFrame, error) {
	sampled := detect.NewSampledFrame(source, step)
	width, height := sampled.Size()
	columns := make([]int, width)
	for column := range columns {
		columns[column] = column
	}
	sampled.Prefetch(columns, nil)
	if err := sampled.Err(); err != nil {
		return nil, fmt.Errorf("read the whole frame: %w", err)
	}
	frame := &logicalFrame{width: width, height: height, red: make([]uint8, width*height)}
	for _, column := range columns {
		for row, value := range sampled.Column(column) {
			frame.red[row*width+column] = value
		}
	}
	return frame, nil
}

// frameFile returns the name of the frame file of Check number check in a
// frame dump: the number with six digits at least, then ".png".
func frameFile(check int) string {
	return fmt.Sprintf("%06d.png", check)
}

// screenName is the word a frame dump and the replay use for what a Check
// saw: "Loading Screen", "Menu" or "playing".
func screenName(screen detect.Screen) string {
	switch screen {
	case detect.LoadingScreen:
		return "Loading Screen"
	case detect.Menu:
		return "Menu"
	}
	return "playing"
}

// frameDump records Checks into a folder for -save-frames: one frame file
// per Check (frameFile, an 8-bit grey PNG of the logical frame's red values)
// and one line per Check in checksFile.
type frameDump struct {
	dir    string
	checks io.WriteCloser
	// recorded is whether any Check has its line in checksFile.
	recorded bool
}

// newFrameDump creates dir when missing and starts a checksFile in it holding
// only the header. It refuses a folder that already has one, so an earlier
// recording is never overwritten.
func newFrameDump(dir string) (*frameDump, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("frame folder: %w", err)
	}
	checks, err := os.OpenFile(filepath.Join(dir, checksFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, fmt.Errorf("start a recording: %w", err)
	}
	return startFrameDump(dir, checks)
}

// startFrameDump writes the header to checks, the new checksFile of dir, and
// closes and removes it when that fails.
func startFrameDump(dir string, checks io.WriteCloser) (*frameDump, error) {
	dump := &frameDump{dir: dir, checks: checks}
	if _, err := io.WriteString(checks, checksHeader+"\n"); err != nil {
		return nil, errors.Join(fmt.Errorf("start a recording in %s: %w", dir, err), dump.Close())
	}
	return dump, nil
}

// add records one Check: number check, started at at, its logical frame and
// what it saw. Its line is in checksFile when add returns. An empty frame
// (a side of 0) records nothing.
func (dump *frameDump) add(check int, at time.Time, frame *logicalFrame, screen detect.Screen) error {
	if frame.width == 0 || frame.height == 0 {
		return nil
	}
	// The frame goes first, so every line has its frame.
	if err := writeFrame(filepath.Join(dump.dir, frameFile(check)), frame); err != nil {
		return fmt.Errorf("write the frame of Check %d: %w", check, err)
	}
	_, err := fmt.Fprintf(dump.checks, "%d,%s,%dx%d,%s\n",
		check, at.Format(time.RFC3339Nano), frame.width, frame.height, screenName(screen))
	if err != nil {
		return fmt.Errorf("list Check %d: %w", check, err)
	}
	dump.recorded = true
	return nil
}

// writeFrame writes frame to a new file at path as an 8-bit grey PNG. A file
// already there is an error and stays as it is: it may be of an earlier
// recording.
func writeFrame(path string, frame *logicalFrame) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	return encodeFrame(file, frame)
}

// encodeFrame writes frame to file as an 8-bit grey PNG and closes it.
func encodeFrame(file io.WriteCloser, frame *logicalFrame) error {
	grey := &image.Gray{Pix: frame.red, Stride: frame.width, Rect: image.Rect(0, 0, frame.width, frame.height)}
	return errors.Join(png.Encode(file, grey), file.Close())
}

// Close closes checksFile, and removes it when the dump recorded no Check, so
// the folder can be used again.
func (dump *frameDump) Close() error {
	err := dump.checks.Close()
	if dump.recorded {
		return err
	}
	return errors.Join(err, os.Remove(filepath.Join(dump.dir, checksFile)))
}
