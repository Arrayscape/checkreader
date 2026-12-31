package micr

import (
	"cmp"
	"image"
	"math"
	"slices"

	"github.com/Arrayscape/checkreader/imgproc"
	"github.com/Arrayscape/checkreader/micr/e13b"
)

// A pen can add ink to a character but not remove any. So the digit under a
// pen stroke is the one whose ink is all there, if every other character needs
// ink that is not.

// under returns the digit in cell k that is crossed by other ink, and its box
// in b. It returns false if that is not certain. Hit i is beside k and shows
// what ink and paper look like. No more than maxLack of the digit may be missing.
func (c *Config) under(b *imgproc.Bitmap, f *fitter, i int, k cell, maxLack float64) (rune, image.Rectangle, bool) {
	p := k.patch(f.gray, f.flip)
	paper, ink := f.patches[i].tone(f.own[i])
	type lack struct {
		glyph int
		share float64
	}
	var l []lack
	for g := range e13b.Glyphs {
		o := fitted{glyph: g, look: f.own[i].look, pose: pose{style: f.styleAt(i)}}
		l = append(l, lack{g, p.lacks(o, paper, ink)})
	}
	slices.SortFunc(l, func(a, b lack) int { return cmp.Compare(a.share, b.share) })
	g := &e13b.Glyphs[l[0].glyph]
	if g.Symbol() || l[0].share > maxLack || l[1].share-l[0].share < c.LackMargin {
		return 0, image.Rectangle{}, false
	}
	return g.Char, hit{cell: k, glyph: g}.ink(b, func(int, int) {}), true
}

// each calls do with the darkness of each pixel and that of a shape laid over
// it, from 0 to 1.
func (p *patch) each(f fitted, do func(dark, want float64)) {
	s := &shapes()[f.glyph][f.look]
	for i, d := range p.dark {
		x := int(((float64(p.x[i])+f.lean*float64(p.y[i])-f.x)/f.w + e13b.Width/2 + shapePad) * shapeRes)
		y := int(((float64(p.y[i])-f.y)/f.h + e13b.Height/2 + shapePad) * shapeRes)
		if x >= 0 && y >= 0 && x < shapeW && y < shapeH {
			do(float64(d), float64(s[y*shapeW+x]))
		}
	}
}

// tone returns how dark the paper and the ink are, from a fitted character.
func (p *patch) tone(f fitted) (paper, ink float64) {
	var n, a, aa, ab, b float64
	p.each(f, func(dark, want float64) {
		n, a, aa, ab, b = n+1, a+want, aa+want*want, ab+want*dark, b+dark
	})
	if n*aa <= a*a {
		return 0, 1
	}
	slope := (n*ab - a*b) / (n*aa - a*a)
	paper = (b - slope*a) / n
	return paper, paper + slope
}

// lacks returns the share of the character's ink that is not in the image, in
// the place near f where that is least.
func (p *patch) lacks(f fitted, paper, ink float64) float64 {
	if ink <= paper {
		return 1
	}
	share := func(f fitted) float64 {
		var need, lack float64
		p.each(f, func(dark, want float64) {
			need += want
			lack += max(want-(dark-paper)/(ink-paper), 0)
		})
		if need == 0 {
			return 1
		}
		return lack / need
	}
	best := share(f)
	for step := .4; step >= .1; step /= 2 {
		for moved := true; moved; {
			moved = false
			for _, d := range [...]pose{{x: step}, {x: -step}, {y: step}, {y: -step}} {
				o := f
				o.x, o.y = f.x+d.x, f.y+d.y
				if max(math.Abs(o.x), math.Abs(o.y)) > maxShift {
					continue
				}
				if s := share(o); s < best-1e-4 {
					best, f, moved = s, o, true
				}
			}
		}
	}
	return best
}
