package limit

import (
	"math"
	"testing"
)

func TestParseFactor(t *testing.T) {
	for value, want := range map[string]int{"1": 1, "2": 2, "100": 100, "": 0, "0": 0, "-1": 0, "1.5": 0, "101": 0, "x": 0} {
		got, err := parseFactor("f", value)
		if got != want || (err != nil) != (want == 0) {
			t.Errorf("parseFactor(%q) = %d, %v, want %d", value, got, err, want)
		}
	}
}

func TestScale(t *testing.T) {
	if got := scale(30, 1); got != 30 {
		t.Errorf("factor 1 gives %d, want 30", got)
	}
	if got := scale(30, 2); got != 60 {
		t.Errorf("factor 2 gives %d, want 60", got)
	}
	// 6.25 GiB do not fit into the int of a 32-bit build
	if got, want := int64(scale(64<<20, 100)), min(int64(64<<20)*100, math.MaxInt); got != want {
		t.Errorf("a large limit gives %d, want %d", got, want)
	}
}
