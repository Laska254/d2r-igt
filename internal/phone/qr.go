package phone

import (
	"fmt"
	"io"
	"strings"

	"rsc.io/qr"
)

const (
	// quietModules is the light border, in modules, a scanner needs around a code.
	quietModules = 4
	// Fixed colours of the 256-colour palette, which terminal themes leave
	// alone: a scanner needs dark on light.
	darkOnLight = "\x1b[38;5;16;48;5;231m"
	resetColour = "\x1b[0m"
)

// qrModules returns the QR code of link as rsc.io/qr encodes it: one row per
// module row, true for a dark module, without the quiet zone. It is the part
// a drawing other than the terminal's reuses.
func qrModules(link string) ([][]bool, error) {
	code, err := qr.Encode(link, qr.M)
	if err != nil {
		return nil, fmt.Errorf("QR code: %w", err)
	}
	modules := make([][]bool, code.Size)
	for row := range modules {
		modules[row] = make([]bool, code.Size)
		for column := range modules[row] {
			modules[row][column] = code.Black(column, row)
		}
	}
	return modules, nil
}

// WriteQR draws the QR code of link on out, a terminal: only the code with
// its quiet zone, in explicit dark and light colours so a phone reads it on a
// dark and a light terminal theme alike.
func WriteQR(out io.Writer, link string) error {
	modules, err := qrModules(link)
	if err != nil {
		return err
	}
	// One write, so no log line lands inside the code.
	if _, err := io.WriteString(out, drawHalfBlocks(modules)); err != nil {
		return fmt.Errorf("draw QR code: %w", err)
	}
	return nil
}

// drawHalfBlocks draws modules and their quiet zone with two module rows to a
// line of text, which keeps a module about square in a terminal.
func drawHalfBlocks(modules [][]bool) string {
	size := len(modules)
	isDark := func(row, column int) bool {
		return row >= 0 && row < size && column >= 0 && column < size && modules[row][column]
	}
	var drawing strings.Builder
	for row := -quietModules; row < size+quietModules; row += 2 {
		drawing.WriteString(darkOnLight)
		for column := -quietModules; column < size+quietModules; column++ {
			drawing.WriteRune(halfBlock(isDark(row, column), isDark(row+1, column)))
		}
		drawing.WriteString(resetColour + "\n")
	}
	return drawing.String()
}

// halfBlock is the character whose upper and lower half are dark as asked.
func halfBlock(upperDark, lowerDark bool) rune {
	switch {
	case upperDark && lowerDark:
		return '█'
	case upperDark:
		return '▀'
	case lowerDark:
		return '▄'
	}
	return ' '
}
