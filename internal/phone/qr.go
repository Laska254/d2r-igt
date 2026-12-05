package phone

import "io"

// qrModules returns the QR code of link as rsc.io/qr encodes it: one row per
// module row, true for a dark module, without the quiet zone. It is the part
// a drawing other than the terminal's reuses.
func qrModules(link string) ([][]bool, error) {
	return nil, nil
}

// WriteQR draws the QR code of link on out, a terminal: only the code with
// its quiet zone, in explicit dark and light colours so a phone reads it on a
// dark and a light terminal theme alike.
func WriteQR(out io.Writer, link string) error {
	return nil
}
