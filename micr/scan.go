package micr

import (
	"cmp"
	"math"
	"slices"

	"github.com/Arrayscape/checkreader/imgproc"
	"github.com/Arrayscape/checkreader/micr/e13b"
)

// hit is a template match at one place on the line.
type hit struct {
	cell
	glyph *e13b.Glyph
	score float64
}

// blankSamples is the least ink worth matching. A cell with less cannot reach
// the default CharScore against any template.
const blankSamples = 40

// scan slides the templates along v and returns the places where a character
// matches, left to right, without overlaps. Because it looks at ink rather
// than components, fused, broken and touching characters need no special care.
func (c *Config) scan(b *imgproc.Bitmap, v curve, unit float64, growth int) []hit {
	step := max(unit/3, 1)
	var all []hit
	for x := 2 * unit; x <= float64(b.W)+unit; x += step {
		y, slope := v.at(x)
		if y < -5*unit || y > float64(b.H)+5*unit {
			continue
		}
		n := math.Hypot(1, slope)
		best := hit{}
		for _, dv := range [...]float64{0, -.5, .5, -1, 1} {
			k := cell{x: x - dv*unit*slope/n, y: y + dv*unit/n, cos: 1 / n, sin: slope / n, unit: unit}
			m, count := k.sample(b)
			if dv == 0 && count < blankSamples {
				break
			}
			if g, s := match(&m, count, growth, true); g != nil && s > best.score {
				best = hit{k, g, s}
			}
		}
		if best.score >= c.CharScore {
			all = append(all, best)
		}
	}
	// Keep the best of any that overlap.
	slices.SortStableFunc(all, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	var keep []hit
	for _, h := range all {
		if !slices.ContainsFunc(keep, func(k hit) bool { return math.Abs(k.x-h.x) < 7.5*unit }) {
			keep = append(keep, h)
		}
	}
	slices.SortFunc(keep, func(a, b hit) int { return cmp.Compare(a.x, b.x) })
	return keep
}

// gap is the distance between the right edges of a and b in design units.
func gap(a, b hit) float64 { return math.Hypot(b.x-a.x, b.y-a.y) / a.unit }

func onPitch(d float64) bool {
	k := math.Round(d / e13b.Pitch)
	return (k == 1 || k == 2) && math.Abs(d-k*e13b.Pitch) <= 1+.4*k
}

func mean(h []hit) float64 {
	s := 0.0
	for _, k := range h {
		s += k.score
	}
	return s / float64(len(h))
}

// assemble splits hits into runs of evenly spaced characters, then joins to the
// strongest run those neighbors that are convincing enough for their distance.
func (c *Config) assemble(hits []hit) []hit {
	if len(hits) == 0 {
		return nil
	}
	var runs [][]hit
	start := 0
	for i := 1; i <= len(hits); i++ {
		if i == len(hits) || !onPitch(gap(hits[i-1], hits[i])) {
			runs = append(runs, hits[start:i])
			start = i
		}
	}
	core, best := 0, 0.0
	for i, r := range runs {
		if w := float64(len(r)) * (mean(r) - .4); w > best {
			core, best = i, w
		}
	}
	accept := func(r []hit, distance float64) bool {
		m, pitches := mean(r), distance/e13b.Pitch
		switch {
		case len(r) >= 3:
			return m >= c.CharScore+.05
		case len(r) == 2:
			return pitches <= 10 && m >= c.CharScore+.08
		default:
			return pitches <= 4 && m >= c.CharScore+.12
		}
	}
	lo, hi := core, core
	for i := core - 1; i >= 0; i-- {
		if r := runs[i]; accept(r, gap(r[len(r)-1], runs[lo][0])) {
			lo = i
		}
	}
	for i := core + 1; i < len(runs); i++ {
		if r := runs[i]; accept(r, gap(runs[hi][len(runs[hi])-1], r[0])) {
			hi = i
		}
	}
	out := slices.Clone(runs[core])
	for i := core - 1; i >= lo; i-- {
		if r := runs[i]; accept(r, gap(r[len(r)-1], out[0])) {
			out = append(slices.Clone(r), out...)
		}
	}
	for i := core + 1; i <= hi; i++ {
		if r := runs[i]; accept(r, gap(out[len(out)-1], r[0])) {
			out = append(out, r...)
		}
	}
	return out
}

// tidy corrects the ends of a line, where a mistake moves the box. It drops
// weak digits, which are usually a printed border, and then looks one pitch
// further for a symbol that a pen stroke has made hard to match.
func (c *Config) tidy(b *imgproc.Bitmap, hits []hit, growth int) []hit {
	weak := func(h hit) bool { return !h.glyph.Symbol() && h.score < c.EndScore }
	for len(hits) > 0 && weak(hits[0]) {
		hits = hits[1:]
	}
	for len(hits) > 0 && weak(hits[len(hits)-1]) {
		hits = hits[:len(hits)-1]
	}
	if len(hits) == 0 {
		return nil
	}
	// A line opens with a symbol. One or two digits before a transit symbol
	// are something else, such as the edge of the check.
	if i := slices.IndexFunc(hits, func(h hit) bool { return h.glyph.Symbol() }); (i == 1 || i == 2) && hits[i].glyph.Char == e13b.Transit {
		hits = hits[i:]
	}
	if h := hits[0]; !h.glyph.Symbol() {
		if s, ok := c.symbolAt(b, h, -e13b.Pitch, growth); ok {
			hits = append([]hit{s}, hits...)
		}
	}
	if h := hits[len(hits)-1]; !h.glyph.Symbol() {
		if s, ok := c.symbolAt(b, h, e13b.Pitch, growth); ok {
			hits = append(slices.Clone(hits), s)
		}
	}
	return hits
}

// symbolAt looks for a symbol about offset units along the line from h. Extra
// ink is tolerated, but nearly all of the symbol's own ink must be present.
func (c *Config) symbolAt(b *imgproc.Bitmap, h hit, offset float64, growth int) (best hit, ok bool) {
	for du := -1.0; du <= 1; du += .25 {
		for dv := -1.0; dv <= 1; dv += .5 {
			k := h.cell
			k.x, k.y = h.at(e13b.Width+offset+du, e13b.Height/2+dv)
			m, count := k.sample(b)
			for i := range templates[growth] {
				t := &templates[growth][i]
				if !t.glyph.Symbol() {
					continue
				}
				s, covered := t.compare(&m, count)
				if covered >= c.SymbolCover && s >= c.CrossedScore && s > best.score {
					best, ok = hit{k, t.glyph, s}, true
				}
			}
		}
	}
	return best, ok
}
