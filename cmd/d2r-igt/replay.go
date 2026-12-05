package main

import (
	"bufio"
	"bytes"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Laska254/d2r-igt/internal/detect"
)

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
	path := filepath.Join(dir, checksFile)
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open the recording: %w", err)
	}
	// Only read from: closing cannot lose anything.
	defer file.Close()
	lines := bufio.NewScanner(file)
	number, previous := 0, 0
	for lines.Scan() {
		number++
		if number == 1 {
			if lines.Text() != checksHeader {
				return fmt.Errorf("%s line 1: want the header %q", path, checksHeader)
			}
			continue
		}
		dumped, err := readDumpedCheck(dir, lines.Text(), previous)
		if err != nil {
			return fmt.Errorf("%s line %d: %w", path, number, err)
		}
		previous = dumped.check
		each(dumped, detect.Classify(dumped.frame))
	}
	if err := lines.Err(); err != nil {
		return fmt.Errorf("%s line %d: %w", path, number+1, err)
	}
	if number == 0 {
		return fmt.Errorf("%s line 1: want the header %q, the file is empty", path, checksHeader)
	}
	return nil
}

// readDumpedCheck reads the Check that line of checksFile in dir lists, with
// its frame. Its number must be above previous.
func readDumpedCheck(dir, line string, previous int) (dumpedCheck, error) {
	fields := strings.Split(line, ",")
	if len(fields) != 4 {
		return dumpedCheck{}, fmt.Errorf("want 4 fields, got %d", len(fields))
	}
	check, err := strconv.Atoi(fields[0])
	if err != nil || check <= previous {
		return dumpedCheck{}, fmt.Errorf("want a Check number above %d, got %q", previous, fields[0])
	}
	if _, err := time.Parse(time.RFC3339Nano, fields[1]); err != nil {
		return dumpedCheck{}, fmt.Errorf("time: %w", err)
	}
	width, height, err := parseFrameSize(fields[2])
	if err != nil {
		return dumpedCheck{}, err
	}
	recorded, err := parseScreenName(fields[3])
	if err != nil {
		return dumpedCheck{}, err
	}
	frame, err := readFrame(filepath.Join(dir, frameFile(check)), width, height)
	if err != nil {
		return dumpedCheck{}, err
	}
	return dumpedCheck{check: check, at: fields[1], frame: frame, recorded: recorded}, nil
}

// parseFrameSize reads WIDTHxHEIGHT, each side from 1 to
// detect.MaxLogicalSize.
func parseFrameSize(text string) (width, height int, err error) {
	// A missing "x" leaves the height empty, which is no number.
	left, right, _ := strings.Cut(text, "x")
	width, widthErr := strconv.Atoi(left)
	height, heightErr := strconv.Atoi(right)
	if widthErr != nil || heightErr != nil ||
		min(width, height) < 1 || max(width, height) > detect.MaxLogicalSize {
		return 0, 0, fmt.Errorf("want a size WIDTHxHEIGHT with sides from 1 to %d, got %q", detect.MaxLogicalSize, text)
	}
	return width, height, nil
}

// parseScreenName is the reverse of screenName.
func parseScreenName(word string) (detect.Screen, error) {
	for _, screen := range []detect.Screen{detect.Playing, detect.LoadingScreen, detect.Menu} {
		if screenName(screen) == word {
			return screen, nil
		}
	}
	return detect.Playing, fmt.Errorf("unknown screen %q", word)
}

// readFrame reads the red values of the width x height PNG at path. A PNG of
// another size is refused before its pixels are decoded, so a broken file
// cannot make the replay allocate a huge picture.
func readFrame(path string, width, height int) (*logicalFrame, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open the frame: %w", err)
	}
	// Only read from: closing cannot lose anything.
	defer file.Close()
	var header bytes.Buffer
	size, err := png.DecodeConfig(io.TeeReader(file, &header))
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	if size.Width != width || size.Height != height {
		return nil, fmt.Errorf("%s is %dx%d, its line says %dx%d", path, size.Width, size.Height, width, height)
	}
	picture, err := png.Decode(io.MultiReader(&header, file))
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	frame := &logicalFrame{width: width, height: height, red: make([]uint8, width*height)}
	corner := picture.Bounds().Min
	for row := range height {
		for column := range width {
			pixel := picture.At(corner.X+column, corner.Y+row)
			frame.red[row*width+column] = color.NRGBAModel.Convert(pixel).(color.NRGBA).R
		}
	}
	return frame, nil
}

// replayFrames is -replay-frames: it replays the frame dump in dir and
// writes to stdout the first Check and each Check whose answer differs from
// the one before, as "Check N at TIME: SCREEN".
func replayFrames(dir string, stdout io.Writer) error {
	first, last := true, detect.Playing
	return replayDump(dir, func(dumped dumpedCheck, screen detect.Screen) {
		if first || screen != last {
			fmt.Fprintf(stdout, "Check %d at %s: %s\n", dumped.check, dumped.at, screenName(screen))
		}
		first, last = false, screen
	})
}
