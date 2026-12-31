package e13b

import (
	"math"
	"testing"
)

// Widths and heights in inches, from Table 1 of the specification.
func TestDimensionsMatchTable1(t *testing.T) {
	want := map[rune][2]float64{
		'0': {.091, .117}, '1': {.052, .117}, '2': {.052, .117}, '3': {.065, .117},
		'4': {.078, .117}, '5': {.065, .117}, '6': {.078, .117}, '7': {.065, .117},
		'8': {.091, .117}, '9': {.078, .117},
		Transit: {.091, .117}, Amount: {.091, .117}, OnUs: {.091, .091}, Dash: {.091, .052},
	}
	if len(Glyphs) != len(want) {
		t.Fatalf("got %d glyphs, want %d", len(Glyphs), len(want))
	}
	const n = 20 // samples per unit
	for i := range Glyphs {
		g := &Glyphs[i]
		x0, x1, y0, y1 := math.Inf(1), 0.0, math.Inf(1), 0.0
		for yi := range 9 * n {
			for xi := range 7 * n {
				x, y := (float64(xi)+.5)/n, (float64(yi)+.5)/n
				if g.Ink(x, y) {
					x0, x1 = min(x0, x-.5/n), max(x1, x+.5/n)
					y0, y1 = min(y0, y-.5/n), max(y1, y+.5/n)
				}
			}
		}
		w, h := (x1-x0)*UnitInches, (y1-y0)*UnitInches
		if math.Abs(w-want[g.Char][0]) > .0005 || math.Abs(h-want[g.Char][1]) > .0005 {
			t.Errorf("%c is %.4f x %.4f in, want %v", g.Char, w, h, want[g.Char])
		}
		if math.Abs(x1-Width) > 1e-9 || math.Abs(x0-g.Left) > 1e-9 {
			t.Errorf("%c spans x %.2f to %.2f, want %.2f to %.2f", g.Char, x0, x1, g.Left, Width)
		}
	}
}
