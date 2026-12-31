package micr

import (
	"image"
	"math"

	"github.com/Arrayscape/checkreader/imgproc"
	"github.com/Arrayscape/checkreader/micr/e13b"
)

// mark is one step along a line as the reader sees it: a character, a blank
// gap, or something that cannot be read.
type mark struct {
	r    rune            // a digit, A to D, space or unclear
	char int             // index in Detail.Chars, or -1
	box  image.Rectangle // if char is -1: in the ink mask, or empty
}

const unclear = '?'

// marks decides which characters are safe to read, and looks for signs of any
// that were passed over. With flip, b and hits are upside down compared with g.
func (c *Config) marks(b *imgproc.Bitmap, g *image.Gray, flip bool, hits []hit) []mark {
	var out []mark
	first, last := hits[0], hits[len(hits)-1]
	f := newFitter(g, flip, hits)
	if !first.glyph.Symbol() && c.hides(b, first, -1) {
		out = append(out, mark{r: unclear, char: -1})
	}
	for i, h := range hits {
		m := mark{r: h.glyph.Char, char: i}
		if !c.clear(b, f, i) {
			m.r = unclear
		}
		if i > 0 {
			d := gap(hits[i-1], h) / e13b.Pitch
			switch {
			case d >= 1.5:
				n := math.Round(d)
				for k := 1.0; k < n; k++ {
					if !c.hides(b, hits[i-1], k*d/n) {
						if out[len(out)-1].r != ' ' {
							out = append(out, mark{r: ' ', char: -1})
						}
					} else if r, box, ok := c.under(b, f, i-1, f.hits[i-1].along(k*d/n), c.MaxLack); ok {
						out = append(out, mark{r, -1, box})
					} else {
						out = append(out, mark{r: unclear, char: -1})
					}
				}
			case math.Abs(d-1) > c.PitchSlack:
				m.r = unclear
			}
		}
		out = append(out, m)
	}
	if !last.glyph.Symbol() && c.hides(b, last, 1) {
		out = append(out, mark{r: unclear, char: -1})
	}
	return out
}

// clear reports whether hit i can only be the character it was taken for.
func (c *Config) clear(b *imgproc.Bitmap, f *fitter, i int) bool {
	score, clear := f.quality(i)
	need := c.ClearDigit
	switch g := f.hits[i].glyph; {
	case g.Char == e13b.Dash:
		need = c.ClearDash
	case g.Symbol():
		need = c.ClearSymbol
	case score >= c.ClearScore && clear >= c.ClearCrossed && clear < need:
		beside := max(i-1, 0)
		if i == 0 {
			beside = 1
		}
		r, _, ok := c.under(b, f, beside, f.hits[i].cell, c.MaxLackSeen)
		return ok && r == g.Char || g.Char == '8' && twoHoles(b, f.hits[i].cell)
	}
	return score >= c.ClearScore && clear >= need
}

// twoHoles reports whether the ink in k encloses paper in two places, one above
// the other. Only an 8 does, however ragged it is. If its middle bar is worn
// away the two are joined by a narrow neck, which thicker ink closes.
func twoHoles(b *imgproc.Bitmap, k cell) bool {
	const pad = 1 // design units around the cell
	cx, cy := k.at(e13b.Width/2, e13b.Height/2)
	r := int(math.Hypot(e13b.Width/2+pad, e13b.Height/2+pad)*k.unit) + 1
	x0, y0, w := int(cx)-r, int(cy)-r, 2*r+1
	local := k
	local.x -= float64(x0)
	local.y -= float64(y0)
	for _, thicker := range [...]float64{0, .35, .65} {
		t := thicker * k.unit
		ink := imgproc.NewBitmap(w, w)
		for i := range ink.Pix {
			x, y := i%w, i/w
			for dy := -int(t); dy <= int(t); dy++ {
				for dx := -int(t); dx <= int(t); dx++ {
					if float64(dx*dx+dy*dy) <= t*t && b.At(x0+x+dx, y0+y+dy) {
						ink.Pix[i] = 1
					}
				}
			}
		}
		if upper, lower := holes(ink, local, pad); upper == 1 && lower == 1 {
			return true
		}
	}
	return false
}

// holes counts the areas of paper in k that ink encloses, by whether they are
// in its upper or lower half. It changes b.
func holes(b *imgproc.Bitmap, k cell, pad float64) (upper, lower int) {
	const least = 1 // square design units
	cx, cy := k.at(e13b.Width/2, e13b.Height/2)
	for start := range b.Pix {
		if b.Pix[start] != 0 {
			continue
		}
		b.Pix[start] = 1
		area, down, open := 0, 0.0, false
		for todo := []int{start}; len(todo) > 0; {
			i := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			x, y := i%b.W, i/b.W
			dx, dy := float64(x)+.5-cx, float64(y)+.5-cy
			u, v := (dx*k.cos+dy*k.sin)/k.unit, (dy*k.cos-dx*k.sin)/k.unit
			open = open || math.Abs(u) > e13b.Width/2+pad || math.Abs(v) > e13b.Height/2+pad
			area++
			down += v
			for _, n := range [...]image.Point{{x - 1, y}, {x + 1, y}, {x, y - 1}, {x, y + 1}} {
				if j := n.Y*b.W + n.X; n.X >= 0 && n.Y >= 0 && n.X < b.W && n.Y < b.H && b.Pix[j] == 0 {
					b.Pix[j] = 1
					todo = append(todo, j)
				}
			}
		}
		switch {
		case open || float64(area) < least*k.unit*k.unit:
		case down < 0:
			upper++
		default:
			lower++
		}
	}
	return upper, lower
}

// along returns the cell a number of pitches further along the line.
func (h hit) along(pitches float64) cell {
	k := h.cell
	k.x, k.y = h.at(e13b.Width+pitches*e13b.Pitch, e13b.Height/2)
	return k
}

// hides reports whether the ink a number of pitches along from h may be, or
// cover, a character. A pen stroke that comes from above or below the line only
// does if it has much of the ink of some digit. Other ink may be what is left
// of a damaged one.
func (c *Config) hides(b *imgproc.Bitmap, h hit, pitches float64) bool {
	k := h.along(pitches)
	if _, n := k.sample(b); n <= c.GapInk {
		return false
	}
	in, inside := k.inside(b)
	if _, n := inside.sample(in); n > c.GapInk {
		return true
	}
	for du := -1.0; du <= 1; du += .5 {
		for dv := -1.0; dv <= 1; dv += .5 {
			q := k
			q.x, q.y = k.at(e13b.Width+du, e13b.Height/2+dv)
			m, count := q.sample(b)
			for i := range templates[0] {
				if t := &templates[0][i]; !t.glyph.Symbol() {
					if _, covered := t.compare(&m, count); covered >= c.GapCover {
						return true
					}
				}
			}
		}
	}
	return false
}

// inside returns the ink around k without any that is connected to ink above
// or below the line, and where k is in it.
func (k cell) inside(b *imgproc.Bitmap) (*imgproc.Bitmap, cell) {
	const beyond = 1.5 // design units from the line that no character reaches
	cx, cy := k.at(e13b.Width/2, e13b.Height/2)
	r := int((e13b.Height/2 + beyond + 1) * k.unit * 1.2)
	x0, y0 := int(cx)-r, int(cy)-r
	out := imgproc.NewBitmap(2*r+1, 2*r+1)
	var todo []int
	for i := range out.Pix {
		x, y := x0+i%out.W, y0+i/out.W
		v := ((float64(y)+.5-cy)*k.cos - (float64(x)+.5-cx)*k.sin) / k.unit
		if !b.At(x, y) || math.Abs(v) > e13b.Height/2+beyond+1 {
			continue
		}
		out.Pix[i] = 1
		if math.Abs(v) > e13b.Height/2+beyond {
			todo = append(todo, i)
		}
	}
	for len(todo) > 0 {
		i := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if out.Pix[i] == 0 {
			continue
		}
		out.Pix[i] = 0
		for y := i/out.W - 1; y <= i/out.W+1; y++ {
			for x := i%out.W - 1; x <= i%out.W+1; x++ {
				if out.At(x, y) {
					todo = append(todo, y*out.W+x)
				}
			}
		}
	}
	k.x -= float64(x0)
	k.y -= float64(y0)
	return out, k
}
