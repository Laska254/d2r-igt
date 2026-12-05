package phone

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
	"testing"

	"rsc.io/qr"
)

// qrLinks are links the Phone View logs: every shape of host and port.
var qrLinks = []string{
	"http://192.168.1.5:16841/",
	"http://10.0.0.2:9/",
	"http://172.31.255.254:65535/",
	"http://127.0.0.1:16841/",
	"http://[fd00::5]:16841/",
}

// tooLongLink holds more bytes than the largest QR code (version 40, level
// L: 2953 bytes) can.
var tooLongLink = "http://192.168.1.5:16841/" + strings.Repeat("a", 4000)

// quietZone is the light border a QR code needs around it, in modules.
const quietZone = 4

// rscCodes returns rsc.io/qr's code of link at every error correction level:
// the drawing must be exactly one of them.
func rscCodes(t *testing.T, link string) []*qr.Code {
	t.Helper()
	var codes []*qr.Code
	for _, level := range []qr.Level{qr.L, qr.M, qr.Q, qr.H} {
		code, err := qr.Encode(link, level)
		if err != nil {
			t.Fatalf("rsc.io/qr cannot encode %q: %v", link, err)
		}
		codes = append(codes, code)
	}
	return codes
}

// sameModules reports whether modules is exactly code.
func sameModules(modules [][]bool, code *qr.Code) bool {
	if len(modules) != code.Size {
		return false
	}
	for row, line := range modules {
		if len(line) != code.Size {
			return false
		}
		for column, isDark := range line {
			if isDark != code.Black(column, row) {
				return false
			}
		}
	}
	return true
}

func TestQRModulesAreTheCodeOfTheLink(t *testing.T) {
	for _, link := range qrLinks {
		t.Run(link, func(t *testing.T) {
			modules, err := qrModules(link)
			if err != nil {
				t.Fatalf("qrModules: %v", err)
			}
			for _, code := range rscCodes(t, link) {
				if sameModules(modules, code) {
					return
				}
			}
			t.Errorf("qrModules(%q) is %d rows, not rsc.io/qr's code of the link at any level", link, len(modules))
		})
	}
}

func TestQRModulesOfATooLongLinkIsAnError(t *testing.T) {
	modules, err := qrModules(tooLongLink)
	if err == nil || modules != nil {
		t.Errorf("qrModules(too long) = %d rows, %v, want no modules and an error", len(modules), err)
	}
}

// --- a terminal, as a phone camera sees it ---

// shade is what a terminal colour looks like on any theme.
type shade int

const (
	themed shade = iota // the terminal's own colour: unknown
	dark
	light
	mid // neither: a scanner cannot tell it
)

// paletteShade is the shade of a 256-colour index.
func paletteShade(index int) shade {
	switch {
	case index == 0 || index == 16 || (index >= 232 && index <= 237):
		return dark
	case index == 7 || index == 15 || index == 231 || (index >= 250 && index <= 255):
		return light
	}
	return mid
}

// rgbShade is the shade of a 24-bit colour.
func rgbShade(red, green, blue int) shade {
	switch average := (red + green + blue) / 3; {
	case average <= 64:
		return dark
	case average >= 192:
		return light
	}
	return mid
}

// pen is a terminal's current foreground and background.
type pen struct{ foreground, background shade }

// applySGR applies the parameters of one ESC [ ... m sequence.
func applySGR(t *testing.T, state *pen, parameters string) {
	t.Helper()
	var numbers []int
	for _, field := range strings.Split(parameters, ";") {
		if field == "" {
			numbers = append(numbers, 0)
			continue
		}
		number, err := strconv.Atoi(field)
		if err != nil {
			t.Fatalf("bad SGR parameter %q in ESC[%sm", field, parameters)
		}
		numbers = append(numbers, number)
	}
	for index := 0; index < len(numbers); index++ {
		number := numbers[index]
		switch {
		case number == 0:
			*state = pen{}
		case number == 39:
			state.foreground = themed
		case number == 49:
			state.background = themed
		case number == 30:
			state.foreground = dark
		case number == 37 || number == 97:
			state.foreground = light
		case number == 40:
			state.background = dark
		case number == 47 || number == 107:
			state.background = light
		case (number >= 31 && number <= 36) || (number >= 90 && number <= 96):
			state.foreground = mid
		case (number >= 41 && number <= 46) || (number >= 100 && number <= 106):
			state.background = mid
		case number == 38 || number == 48:
			target := &state.foreground
			if number == 48 {
				target = &state.background
			}
			switch {
			case index+2 < len(numbers) && numbers[index+1] == 5:
				*target = paletteShade(numbers[index+2])
				index += 2
			case index+4 < len(numbers) && numbers[index+1] == 2:
				*target = rgbShade(numbers[index+2], numbers[index+3], numbers[index+4])
				index += 4
			default:
				t.Fatalf("incomplete colour in ESC[%sm", parameters)
			}
		default:
			// Bold, dim, reverse video and the like change the colours by
			// the terminal's own rules.
			t.Fatalf("SGR %d in ESC[%sm: only colours and reset are drawn predictably", number, parameters)
		}
	}
}

// drawn returns what a terminal shows for output, as pixels (true = dark):
// each character cell is one pixel wide and two tall, its upper and lower
// half. It fails when a pixel would depend on the terminal's theme, when
// output holds anything but colours, ' ', '█', '▀', '▄' and newlines, or
// when a line ends with colours still set.
func drawn(t *testing.T, output string) [][]bool {
	t.Helper()
	if !strings.HasSuffix(output, "\n") {
		t.Fatalf("output does not end with a newline: %q", output)
	}
	var pixels [][]bool
	for number, line := range strings.Split(strings.TrimSuffix(output, "\n"), "\n") {
		var state pen
		var upper, lower []bool
		runes := []rune(line)
		for index := 0; index < len(runes); index++ {
			character := runes[index]
			if character == '\x1b' {
				end := index + 2
				for end < len(runes) && strings.ContainsRune("0123456789;", runes[end]) {
					end++
				}
				if index+1 >= len(runes) || runes[index+1] != '[' || end >= len(runes) || runes[end] != 'm' {
					t.Fatalf("line %d: an escape that is not a colour: %q", number, line)
				}
				applySGR(t, &state, string(runes[index+2:end]))
				index = end
				continue
			}
			var top, bottom shade
			switch character {
			case ' ':
				top, bottom = state.background, state.background
			case '█':
				top, bottom = state.foreground, state.foreground
			case '▀':
				top, bottom = state.foreground, state.background
			case '▄':
				top, bottom = state.background, state.foreground
			default:
				t.Fatalf("line %d: %q is not part of a QR code drawing: %q", number, character, line)
			}
			for _, half := range []shade{top, bottom} {
				if half != dark && half != light {
					t.Fatalf("line %d, cell %d: drawn in a colour that is not clearly dark or light on every theme (the terminal's own colours flip with a dark or light theme): %q", number, len(upper), line)
				}
			}
			upper = append(upper, top == dark)
			lower = append(lower, bottom == dark)
		}
		if state != (pen{}) {
			t.Fatalf("line %d ends with colours set: reset them before the newline, or the colour runs into the next line: %q", number, line)
		}
		if len(pixels) > 0 && len(upper) != len(pixels[0]) {
			t.Fatalf("line %d is %d cells wide, line 0 %d", number, len(upper), len(pixels[0]))
		}
		pixels = append(pixels, upper, lower)
	}
	return pixels
}

// showsCode reports why pixels are not code with a quiet zone of at least
// quietZone modules, each module a square of pixels; "" when they are.
func showsCode(pixels [][]bool, code *qr.Code) string {
	top, bottom, left, right := len(pixels), -1, len(pixels[0]), -1
	for row, line := range pixels {
		for column, isDark := range line {
			if isDark {
				top, bottom = min(top, row), max(bottom, row)
				left, right = min(left, column), max(right, column)
			}
		}
	}
	if bottom < 0 {
		return "no dark pixel"
	}
	width, height := right-left+1, bottom-top+1
	if width%code.Size != 0 || height != width {
		return "the dark area is " + strconv.Itoa(width) + "x" + strconv.Itoa(height) + " pixels, not a square of " + strconv.Itoa(code.Size) + " modules"
	}
	scale := width / code.Size
	margins := map[string]int{"top": top, "left": left, "bottom": len(pixels) - 1 - bottom, "right": len(pixels[0]) - 1 - right}
	for side, margin := range margins {
		if margin < quietZone*scale {
			return "the quiet zone at the " + side + " is " + strconv.Itoa(margin) + " pixels, want at least " + strconv.Itoa(quietZone) + " modules of " + strconv.Itoa(scale)
		}
	}
	for row := range height {
		for column := range width {
			if pixels[top+row][left+column] != code.Black(column/scale, row/scale) {
				return "module (" + strconv.Itoa(column/scale) + ", " + strconv.Itoa(row/scale) + ") differs"
			}
		}
	}
	return ""
}

// expectQR fails unless output draws the QR code of link.
func expectQR(t *testing.T, output, link string) {
	t.Helper()
	pixels := drawn(t, output)
	var reasons []string
	for _, code := range rscCodes(t, link) {
		reason := showsCode(pixels, code)
		if reason == "" {
			return
		}
		reasons = append(reasons, reason)
	}
	t.Errorf("output does not draw rsc.io/qr's code of %q at any level: %q", link, reasons)
}

func TestWriteQRDrawsTheCodeOfTheLinkForAnyTerminalTheme(t *testing.T) {
	for _, link := range qrLinks {
		t.Run(link, func(t *testing.T) {
			var out bytes.Buffer
			if err := WriteQR(&out, link); err != nil {
				t.Fatalf("WriteQR: %v", err)
			}
			if out.Len() == 0 {
				t.Fatal("WriteQR wrote nothing")
			}
			expectQR(t, out.String(), link)
		})
	}
}

// The drawing on the terminal and the module matrix are one code, so a later
// drawing of qrModules shows what the terminal shows.
func TestWriteQRDrawsTheModulesOfQRModules(t *testing.T) {
	link := qrLinks[0]
	modules, err := qrModules(link)
	if err != nil || modules == nil {
		t.Fatalf("qrModules = %d rows, %v", len(modules), err)
	}
	var out bytes.Buffer
	if err := WriteQR(&out, link); err != nil {
		t.Fatalf("WriteQR: %v", err)
	}
	pixels := drawn(t, out.String())
	for _, code := range rscCodes(t, link) {
		if sameModules(modules, code) {
			if reason := showsCode(pixels, code); reason != "" {
				t.Errorf("WriteQR does not draw qrModules' code: %s", reason)
			}
			return
		}
	}
	t.Error("qrModules is not rsc.io/qr's code of the link")
}

func TestWriteQRDrawsNothingForATooLongLink(t *testing.T) {
	var out bytes.Buffer
	if err := WriteQR(&out, tooLongLink); err == nil {
		t.Error("WriteQR(too long) = nil, want an error")
	}
	if out.Len() != 0 {
		t.Errorf("WriteQR(too long) wrote %d bytes, want nothing", out.Len())
	}
}

// brokenWriter fails every write.
type brokenWriter struct{}

var errBroken = errors.New("broken terminal")

func (brokenWriter) Write([]byte) (int, error) { return 0, errBroken }

func TestWriteQRReportsAFailedWrite(t *testing.T) {
	if err := WriteQR(brokenWriter{}, qrLinks[0]); !errors.Is(err, errBroken) {
		t.Errorf("WriteQR on a broken writer = %v, want it to wrap %v", err, errBroken)
	}
}

// The test's terminal model itself reads each glyph's halves in the colours
// set for them.
func TestDrawnReadsExplicitColours(t *testing.T) {
	output := "\x1b[38;5;16;48;5;231m█▀▄ \x1b[0m\n" +
		"\x1b[30;47m ▀\x1b[38;2;255;255;255;48;2;0;0;0m█ \x1b[39;49m\n"
	want := [][]bool{
		{true, true, false, false},
		{true, false, true, false},
		{false, true, false, true},
		{false, false, false, true},
	}
	pixels := drawn(t, output)
	if len(pixels) != len(want) {
		t.Fatalf("drawn = %v, want %v", pixels, want)
	}
	for row := range want {
		for column := range want[row] {
			if pixels[row][column] != want[row][column] {
				t.Fatalf("drawn = %v, want %v", pixels, want)
			}
		}
	}
}
