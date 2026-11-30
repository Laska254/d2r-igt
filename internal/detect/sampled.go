package detect

import (
	"fmt"
	"image"
)

// Source gives the red values of rectangles of the Game Window at its full
// resolution. Capture code implements it; a SampledFrame reads through it.
type Source interface {
	// Size returns the width and height of the Game Window in pixels.
	Size() (width, height int)
	// Rects returns the red values of each rectangle, row by row, in the
	// order asked. All rectangles are fetched in one batch: one round trip
	// to the display server.
	Rects(rects []image.Rectangle) ([][]uint8, error)
}

// SampledFrame is a Frame backed by a Source. Each logical pixel is the
// average of the Game Window pixels behind it, but only every step-th source
// line of each logical column and row is read: step 1 is a full area-average
// downscale, steps 2 and 3 give the same answers on the reference
// screenshots at a fraction of the cost (ADR-0001).
//
// Lines are fetched on demand and kept; Prefetch fetches many in one batch.
// A SampledFrame is meant for one Check and is not safe for concurrent use.
type SampledFrame struct {
	source Source
	step   int
	// width and height are the logical size; sourceWidth and sourceHeight
	// the Game Window's size when the frame was made.
	width, height             int
	sourceWidth, sourceHeight int
	// columns and rows hold the fetched lines, nil until fetched.
	columns, rows [][]uint8
	err           error
}

// NewSampledFrame reads the source's size once and returns a frame with no
// lines fetched yet. A step below 1 counts as 1.
func NewSampledFrame(source Source, step int) *SampledFrame {
	sourceWidth, sourceHeight := source.Size()
	width, height := LogicalSize(sourceWidth, sourceHeight)
	return &SampledFrame{
		source:       source,
		step:         max(step, 1),
		width:        width,
		height:       height,
		sourceWidth:  sourceWidth,
		sourceHeight: sourceHeight,
		columns:      make([][]uint8, width),
		rows:         make([][]uint8, height),
	}
}

// Size returns the size of the logical frame: LogicalSize of the source's
// size when the frame was made.
func (frame *SampledFrame) Size() (width, height int) {
	return frame.width, frame.height
}

// Column returns the red values of one logical column, top to bottom,
// fetching it first if needed. A column outside the frame, or one the
// source failed to give, reads as black.
func (frame *SampledFrame) Column(column int) []uint8 {
	if column < 0 || column >= frame.width {
		return make([]uint8, frame.height)
	}
	if line := frame.columns[column]; line != nil {
		return line
	}
	frame.Prefetch([]int{column}, nil)
	return frame.columns[column]
}

// Row returns the red values of one logical row, left to right, fetching it
// first if needed. A row outside the frame, or one the source failed to
// give, reads as black.
func (frame *SampledFrame) Row(row int) []uint8 {
	if row < 0 || row >= frame.height {
		return make([]uint8, frame.width)
	}
	if line := frame.rows[row]; line != nil {
		return line
	}
	frame.Prefetch(nil, []int{row})
	return frame.rows[row]
}

// pendingLine is a logical line in a batch: where its value goes, the source
// lines read for it, and their place in the batch.
type pendingLine struct {
	into      *[]uint8
	samples   int
	logical   int // length of the logical line
	along     int // length of each source line
	firstRect int
}

// axis describes one direction of lines, columns or rows: how many logical
// and source lines it has, and how long each logical and source line is.
type axis struct {
	logicalCount, sourceCount   int
	logicalLength, sourceLength int
}

// Prefetch fetches the given logical columns and rows that are not fetched
// yet, all in one batch. Lines outside the frame are ignored; with nothing
// new to fetch, the source is not asked.
func (frame *SampledFrame) Prefetch(columns, rows []int) {
	var (
		rects   []image.Rectangle
		pending []pendingLine
		asked   = map[*[]uint8]bool{}
	)
	add := func(lines [][]uint8, index int, direction axis, rect func(line int) image.Rectangle) {
		if index < 0 || index >= direction.logicalCount || lines[index] != nil || asked[&lines[index]] {
			return
		}
		asked[&lines[index]] = true
		start, end := block(index, direction.sourceCount, direction.logicalCount)
		line := pendingLine{into: &lines[index], logical: direction.logicalLength, along: direction.sourceLength, firstRect: len(rects)}
		for source := start + offset(end-start, frame.step); source < end; source += frame.step {
			rects = append(rects, rect(source))
			line.samples++
		}
		pending = append(pending, line)
	}
	columnAxis := axis{logicalCount: frame.width, sourceCount: frame.sourceWidth, logicalLength: frame.height, sourceLength: frame.sourceHeight}
	rowAxis := axis{logicalCount: frame.height, sourceCount: frame.sourceHeight, logicalLength: frame.width, sourceLength: frame.sourceWidth}
	for _, column := range columns {
		add(frame.columns, column, columnAxis,
			func(line int) image.Rectangle { return image.Rect(line, 0, line+1, frame.sourceHeight) })
	}
	for _, row := range rows {
		add(frame.rows, row, rowAxis,
			func(line int) image.Rectangle { return image.Rect(0, line, frame.sourceWidth, line+1) })
	}
	if len(pending) == 0 {
		return
	}

	var lines [][]uint8
	if len(rects) > 0 {
		var err error
		lines, err = frame.fetch(rects)
		if err != nil {
			if frame.err == nil {
				frame.err = err
			}
			for _, line := range pending {
				*line.into = make([]uint8, line.logical)
			}
			return
		}
	}
	for _, line := range pending {
		*line.into = frame.average(lines[line.firstRect:line.firstRect+line.samples], line.along, line.logical)
	}
}

// fetch asks the source for the rectangles and checks that its answer has
// the shape asked: one line per rectangle, each with every pixel.
func (frame *SampledFrame) fetch(rects []image.Rectangle) ([][]uint8, error) {
	lines, err := frame.source.Rects(rects)
	if err != nil {
		return nil, fmt.Errorf("read pixel lines: %w", err)
	}
	if len(lines) != len(rects) {
		return nil, fmt.Errorf("read pixel lines: got %d lines, asked for %d", len(lines), len(rects))
	}
	for index, rect := range rects {
		if want := rect.Dx() * rect.Dy(); len(lines[index]) != want {
			return nil, fmt.Errorf("read pixel lines: line %d has %d pixels, want %d", index, len(lines[index]), want)
		}
	}
	return lines, nil
}

// average shrinks parallel source lines, each sourceLength long, to one
// logical line of logicalLength values: each value is the rounded-down
// average of every step-th source pixel of its block on every line.
func (frame *SampledFrame) average(lines [][]uint8, sourceLength, logicalLength int) []uint8 {
	out := make([]uint8, logicalLength)
	for index := range out {
		start, end := block(index, sourceLength, logicalLength)
		sum, count := 0, 0
		for position := start + offset(end-start, frame.step); position < end; position += frame.step {
			for _, line := range lines {
				sum += int(line[position])
				count++
			}
		}
		if count > 0 {
			out[index] = uint8(sum / count)
		}
	}
	return out
}

// block returns the source lines [start, end) behind logical line index,
// when sourceCount source lines make logicalCount logical ones.
func block(index, sourceCount, logicalCount int) (start, end int) {
	return index * sourceCount / logicalCount, (index + 1) * sourceCount / logicalCount
}

// offset returns where in a block of the given size the first of its
// every-step-th lines is, centring them: the lines read are offset,
// offset+step, ... below size, ceil(size/step) of them.
func offset(size, step int) int {
	return max(size-1, 0) % step / 2
}

// Err returns the first error the source gave, or nil. Lines that failed to
// load read as black, so a Loading answer is only trusted while Err is nil.
func (frame *SampledFrame) Err() error {
	return frame.err
}
