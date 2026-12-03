package detect

import "testing"

// A rim, stone or scene column outside the frame is no line.
func TestLitOnEveryRowRefusesColumnsOutsideTheFrame(t *testing.T) {
	line := []uint8{0, 100, 0, 0}
	for name, columns := range map[string][3]int{
		"rim before": {-1, 0, 2}, "stone after": {1, 4, 2}, "scene before": {1, 0, -1},
	} {
		if litOnEveryRow([][]uint8{line}, columns[0], columns[1], columns[2]) {
			t.Errorf("%s: litOnEveryRow = true, want false", name)
		}
	}
	if !litOnEveryRow([][]uint8{line}, 1, 0, 2) {
		t.Error("a lit column inside the frame: litOnEveryRow = false, want true")
	}
}
