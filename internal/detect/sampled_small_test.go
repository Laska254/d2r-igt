package detect

import (
	"slices"
	"testing"
)

// A Game Window smaller than the logical frame leaves some logical lines
// with no source line behind them: they read as black without asking the
// source, and the others still read their one source line.
func TestSampledFrameReadsLinesWithNoSourceLinesAsBlack(t *testing.T) {
	source := &fakeSource{t: t, width: 100, height: 50, red: func(int, int) uint8 { return 200 }}
	frame := NewSampledFrame(source, 2)
	if width, height := frame.Size(); width != 160 || height != 80 {
		t.Fatalf("Size = %d, %d, want 160, 80", width, height)
	}

	// Column 0 covers source columns [0, 0): nothing to read.
	if got := frame.Column(0); len(got) != 80 || slices.ContainsFunc(got, func(red uint8) bool { return red != 0 }) {
		t.Errorf("Column(0) = %v, want 80 black values", got)
	}
	if len(source.batches) != 0 {
		t.Errorf("a column with no source lines made %d batches, want 0", len(source.batches))
	}

	// Column 1 covers source column 0; its rows with an empty block stay black.
	got := frame.Column(1)
	if len(source.batches) != 1 || len(source.batches[0]) != 1 {
		t.Fatalf("Column(1) asked for %v, want one source column", source.batches)
	}
	if len(got) != 80 || got[0] != 0 || got[1] != 200 {
		t.Errorf("Column(1) = %v, want 80 values starting 0, 200", got)
	}
	if err := frame.Err(); err != nil {
		t.Errorf("Err = %v, want nil", err)
	}
}
