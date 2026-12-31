package micr

import (
	"math"
	"testing"
)

// Skipping cells with little ink must not lose characters. The best score such
// a cell could have is when all of its ink lies on the template.
func TestBlankCellsCannotMatch(t *testing.T) {
	const n, a = cols * rows, blankSamples
	for _, set := range templates {
		for _, k := range set {
			b := float64(k.count)
			if s := math.Sqrt(a * (n - b) / (b * (n - a))); s >= DefaultConfig().CharScore {
				t.Errorf("a nearly blank cell could score %.2f as %c", s, k.glyph.Char)
			}
		}
	}
}
