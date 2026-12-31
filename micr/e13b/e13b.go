// Package e13b describes the shapes of the 14 E-13B characters.
//
// Dimensions come from Table 1 and the appendices of the AusPayNet MICR
// Technical Specifications, version 3.3.2. Shapes are given on the standard's
// design grid, whose unit is 0.013 inch. Small corner radii are left out.
package e13b

// Dimensions of the font, in grid units unless named otherwise.
const (
	UnitInches = 0.013
	Height     = 9.0
	Width      = 7.0 // of the widest characters
	Pitch      = 0.125 / UnitInches
)

// Symbols use the letters commonly assigned to them.
const (
	Transit = 'A'
	Amount  = 'B'
	OnUs    = 'C'
	Dash    = 'D'
)

type rect struct{ x0, y0, x1, y1 float64 }

// Glyph is one character in a cell 7 units wide and 9 tall, with y pointing
// down. Characters touch the right side of the cell, because the standard
// spaces them by their right edges.
type Glyph struct {
	Char  rune
	Left  float64 // x of the leftmost ink
	rects []rect
	holes []rect
}

// Symbol reports whether g is one of the four symbols.
func (g *Glyph) Symbol() bool { return g.Char >= 'A' }

// Ink reports whether the point (x, y) of the cell is inked.
func (g *Glyph) Ink(x, y float64) bool {
	in := func(rs []rect) bool {
		for _, r := range rs {
			if x >= r.x0 && x < r.x1 && y >= r.y0 && y < r.y1 {
				return true
			}
		}
		return false
	}
	if g.Char == '0' {
		// Zero is the only character with large corner radii.
		return rounded(x, y, rect{0, 0, 7, 9}, 2) && !rounded(x, y, rect{1, 1, 6, 8}, 1)
	}
	if g.Char == '7' && y >= 4 && y < 5 {
		// The stem steps left along a diagonal.
		shift := 2 * (y - 4)
		return x >= 6-shift && x < 7-shift || x >= 4 && x < 5 && y >= 4.5
	}
	return in(g.rects) && !in(g.holes)
}

func rounded(x, y float64, r rect, rad float64) bool {
	if x < r.x0 || x >= r.x1 || y < r.y0 || y >= r.y1 {
		return false
	}
	dx := max(r.x0+rad-x, x-(r.x1-rad), 0)
	dy := max(r.y0+rad-y, y-(r.y1-rad), 0)
	return dx*dx+dy*dy <= rad*rad
}

// Glyphs lists the digits in order, then the symbols.
var Glyphs = []Glyph{
	{Char: '0', Left: 0},
	{Char: '1', Left: 3, rects: []rect{{3, 0, 5, 1.5}, {4, 0, 5, 5}, {3, 5, 7, 9}}},
	{Char: '2', Left: 3, rects: []rect{{3, 0, 7, 1}, {6, 0, 7, 5}, {3, 4, 7, 5}, {3, 4, 4, 9}, {3, 8, 7, 9}}},
	{Char: '3', Left: 2, rects: []rect{{2, 0, 6, 1}, {5, 0, 6, 5}, {2, 4, 6, 5}, {5, 4.5, 7, 9}, {2, 8, 7, 9}}},
	{Char: '4', Left: 1, rects: []rect{{1, 0, 3, 7}, {1, 6, 7, 7}, {5, 5, 7, 9}}},
	{Char: '5', Left: 2, rects: []rect{{2, 0, 7, 1}, {2, 0, 3, 5}, {2, 4, 7, 5}, {6, 4, 7, 9}, {2, 8, 7, 9}}},
	{Char: '6', Left: 1, rects: []rect{{1, 0, 2, 9}, {1, 0, 5, 1}, {4, 0, 5, 2.5}, {1, 5, 7, 6}, {6, 5, 7, 9}, {1, 8, 7, 9}}},
	{Char: '7', Left: 2, rects: []rect{{2, 0, 7, 1}, {2, 0, 3, 3}, {6, 0, 7, 4}, {4, 5, 5, 9}}},
	{Char: '8', Left: 0, rects: []rect{{1, 0, 6, 5}, {0, 4.5, 7, 9}}, holes: []rect{{2, 1, 5, 4}, {2, 5, 5, 8}}},
	{Char: '9', Left: 1, rects: []rect{{1, 0, 7, 5}, {5, 4, 7, 9}}, holes: []rect{{2, 1, 6, 4}}},
	{Char: Transit, Left: 0, rects: []rect{{0, 1.5, 2, 7.5}, {4, 0, 7, 3}, {4, 6, 7, 9}}},
	{Char: Amount, Left: 0, rects: []rect{{0, 5, 2, 9}, {3, 2.25, 4, 6.75}, {5, 0, 7, 4}}},
	{Char: OnUs, Left: 0, rects: []rect{{0, 1.5, 1, 7.5}, {2, 1.5, 3, 7.5}, {4, 0.5, 7, 4.5}}},
	{Char: Dash, Left: 0, rects: []rect{{0, 2.5, 2, 6.5}, {3, 2.5, 5, 6.5}, {6, 2.5, 7, 6.5}}},
}

// ByChar returns the glyph for c, or nil.
func ByChar(c rune) *Glyph {
	for i := range Glyphs {
		if Glyphs[i].Char == c {
			return &Glyphs[i]
		}
	}
	return nil
}
