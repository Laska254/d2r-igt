package detect

import "testing"

// A frame one pixel wide whose middle row is light has no dark pixel to end
// a border at, so nothing is skipped and Loading answers without panicking.
func TestLoadingTakesNoBorderFromAnAllLightMiddleRow(t *testing.T) {
	frame := newPixelFrame(t, 1, 90)
	frame.fill(0, 30, 1, 60, edgeLight)
	area, ok := findGameArea(frame, 1, 90, 0, 45)
	if !ok {
		t.Fatal("findGameArea found no game area under a dark top")
	}
	if area.left != 0 || area.right != 0 {
		t.Errorf("left, right = %d, %d, want 0, 0", area.left, area.right)
	}
	if isLoading(frame) {
		t.Error("Loading = true on a 1x90 frame, want false")
	}
}

// The border limit is 2% of the side, rounded up.
func TestBorderLimitIs2PercentRoundedUp(t *testing.T) {
	tests := []struct{ light, side, want int }{
		{4, 160, 4}, {5, 160, 0}, {2, 90, 2}, {3, 90, 0}, {1, 1, 1}, {2, 1, 0}, {0, 160, 0},
	}
	for _, tc := range tests {
		if got := border(tc.light, tc.side); got != tc.want {
			t.Errorf("border(%d, %d) = %d, want %d", tc.light, tc.side, got, tc.want)
		}
	}
}

// lightFromEnd counts the light values at a line's end: all of them when
// none is dark.
func TestLightFromEnd(t *testing.T) {
	tests := []struct {
		line []uint8
		want int
	}{
		{[]uint8{0, 0, 0}, 0},
		{[]uint8{0, 200, 255}, 2},
		{[]uint8{200, 255}, 2},
		{nil, 0},
	}
	for _, tc := range tests {
		if got := lightFromEnd(tc.line); got != tc.want {
			t.Errorf("lightFromEnd(%v) = %d, want %d", tc.line, got, tc.want)
		}
	}
}
