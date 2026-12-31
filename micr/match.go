package micr

import (
	"math"
	"math/bits"

	"github.com/Arrayscape/checkreader/imgproc"
	"github.com/Arrayscape/checkreader/micr/e13b"
)

// A cell is sampled on a fixed grid: the 7 x 9 design cell plus a margin, so
// that ink just outside a character counts against a match.
const (
	samples = 3 // per design unit
	margin  = 1 // design units
	cols    = (7 + 2*margin) * samples
	rows    = (9 + 2*margin) * samples
	words   = (cols*rows + 63) / 64
)

type mask [words]uint64

func (m *mask) set(i int) { m[i/64] |= 1 << (i % 64) }

func (m *mask) count() int {
	n := 0
	for _, w := range m {
		n += bits.OnesCount64(w)
	}
	return n
}

// growths are the amounts of ink spread to try, in design units per edge.
// Printing, blur and thresholding all thicken strokes.
var growths = [...]float64{0, 0.3, 0.6}

type template struct {
	glyph *e13b.Glyph
	mask  mask
	count int
}

var templates = func() (out [len(growths)][]template) {
	for gi, grow := range growths {
		for i := range e13b.Glyphs {
			t := template{glyph: &e13b.Glyphs[i]}
			for r := range rows {
				for c := range cols {
					x := (float64(c)+.5)/samples - margin
					y := (float64(r)+.5)/samples - margin
					if inkNear(t.glyph, x, y, grow) {
						t.mask.set(r*cols + c)
					}
				}
			}
			t.count = t.mask.count()
			out[gi] = append(out[gi], t)
		}
	}
	return out
}()

func inkNear(g *e13b.Glyph, x, y, radius float64) bool {
	if g.Ink(x, y) {
		return true
	}
	if radius == 0 {
		return false
	}
	for i := range 16 {
		s, c := math.Sincos(float64(i) * math.Pi / 8)
		if g.Ink(x+radius*c, y+radius*s) || g.Ink(x+radius*c/2, y+radius*s/2) {
			return true
		}
	}
	return false
}

// cell places a character in the image: the middle of its right edge, the
// direction of the line and the size of a design unit in pixels.
type cell struct {
	x, y     float64
	cos, sin float64
	unit     float64
}

// at converts design coordinates to pixels.
func (c cell) at(gx, gy float64) (x, y float64) {
	dx, dy := (gx-e13b.Width)*c.unit, (gy-e13b.Height/2)*c.unit
	return c.x + dx*c.cos - dy*c.sin, c.y + dx*c.sin + dy*c.cos
}

func (c cell) sample(b *imgproc.Bitmap) (m mask, count int) {
	step := c.unit / samples
	dx, dy := step*c.cos, step*c.sin
	pix, w, h := b.Pix, b.W, b.H
	for r := range rows {
		x, y := c.at(.5/samples-margin, (float64(r)+.5)/samples-margin)
		for i := range cols {
			if x >= 0 && y >= 0 {
				if px, py := int(x), int(y); px < w && py < h && pix[py*w+px] != 0 {
					m.set(r*cols + i)
					count++
				}
			}
			x += dx
			y += dy
		}
	}
	return m, count
}

// match returns the best template for the sampled ink. The score is the
// correlation between the two masks: 1 for identical, about 0 for unrelated.
func match(m *mask, count, growth int, symbols bool) (g *e13b.Glyph, score float64) {
	for i := range templates[growth] {
		t := &templates[growth][i]
		if !symbols && t.glyph.Symbol() {
			continue
		}
		s, _ := t.compare(m, count)
		if s > score {
			g, score = t.glyph, s
		}
	}
	return g, score
}

// compare returns the correlation between the sampled ink and the template,
// and the share of the template's ink that is present.
func (t *template) compare(m *mask, count int) (score, covered float64) {
	const n = cols * rows
	if count == 0 || count == n {
		return 0, 0
	}
	both := 0
	for w := range m {
		both += bits.OnesCount64(m[w] & t.mask[w])
	}
	a, b := float64(count), float64(t.count)
	return (n*float64(both) - a*b) / math.Sqrt(a*(n-a)*b*(n-b)), float64(both) / b
}
