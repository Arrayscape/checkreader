package micr

import (
	"testing"

	"github.com/Arrayscape/checkreader/micr/e13b"
)

func TestHasRouting(t *testing.T) {
	line := func(s string) (out []hit) {
		for i, c := range s {
			if c != ' ' {
				out = append(out, hit{cell: cell{x: float64(i) * e13b.Pitch, cos: 1, unit: 1}, glyph: e13b.ByChar(c)})
			}
		}
		return out
	}
	for s, want := range map[string]bool{
		"C001234CA021000021A123C": true,
		"A12345D678A1234567C":     true,  // Canadian
		"A0210 0021A123C":         true,  // one unreadable
		"A02100021A123C":          false, // eight digits, wrong distance
		"000A5  51222A000":        false, // two unreadable
		"A0210C0021A123C":         false,
		"C123456780C1001":         false,
		"A021000021":              false,
	} {
		if got := hasRouting(line(s)); got != want {
			t.Errorf("%q: %v, want %v", s, got, want)
		}
	}
}
