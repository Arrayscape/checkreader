// Package micr finds the E-13B magnetic ink line on a check.
package micr

import (
	"context"
	"image"
	"math"
	"slices"

	"github.com/Arrayscape/checkreader"
	"github.com/Arrayscape/checkreader/imgproc"
	"github.com/Arrayscape/checkreader/micr/e13b"
)

// Config holds the detector's tunable constants.
type Config struct {
	Thresholds     []imgproc.Threshold // all are tried and the best line wins
	Fallback       []imgproc.Threshold // tried only when those find nothing
	MinHeight      int                 // of a digit, in pixels
	MaxHeight      int
	MaxSkewDegrees float64
	SeedScore      float64 // template score for a component to start a line
	MinSeeds       int
	MaxLines       int     // candidate lines examined per threshold
	CharScore      float64 // template score for a character on a known line
	EndScore       float64 // minimum score for a digit at either end of a line
	CrossedScore   float64 // for a symbol at the end of a line, crossed by a pen
	SymbolCover    float64 // share of that symbol's ink that must be present
	SymbolScore    float64 // for a symbol to count as clear
	MinSymbols     int     // clear symbols a line must have
	MinChars       int
	MinConfidence  float64
	ClearScore     float64 // how well a character must fit the gray pixels to be read
	ClearDigit     float64 // how clearly a digit must not be any other character, from 0 to 1
	ClearCrossed   float64 // the same for a digit that passes the test for being under a pen stroke
	ClearSymbol    float64 // the same for a symbol
	ClearDash      float64 // the same for a dash, which a digit that is crossed out resembles
	GapInk         int     // samples with ink, above which a gap may hide a character
	GapCover       float64 // share of a digit's ink that a pen stroke in a gap must have to hide it
	MaxLack        float64 // share of a digit\'s ink that may be missing when read under a pen stroke
	MaxLackSeen    float64 // the same if the digit also looks right
	LackMargin     float64 // how much more ink every other character must lack
	PitchSlack     float64 // how far from one pitch apart characters may be, in pitches
}

// DefaultConfig returns the standard settings.
func DefaultConfig() Config {
	return Config{
		Thresholds:     []imgproc.Threshold{{Window: 31, K: .2}, {Window: 91, K: .2}},
		Fallback:       []imgproc.Threshold{{Window: 31, K: .08}, {Window: 91, K: .08}},
		MinHeight:      10,
		MaxHeight:      120,
		MaxSkewDegrees: 8,
		SeedScore:      .65,
		MinSeeds:       4,
		MaxLines:       5,
		CharScore:      .55,
		EndScore:       .65,
		CrossedScore:   .42,
		SymbolCover:    .75,
		SymbolScore:    .67,
		MinSymbols:     2,
		MinChars:       8,
		MinConfidence:  .5,
		ClearScore:     .7,
		ClearDigit:     .5,
		ClearCrossed:   .25,
		ClearSymbol:    .2,
		ClearDash:      .55,
		GapInk:         30,
		GapCover:       .5,
		MaxLack:        .2,
		MaxLackSeen:    .3,
		LackMargin:     .15,
		PitchSlack:     .25,
	}
}

// Char is one character position on the line.
type Char struct {
	// Match is the closest template: a digit, or A (transit), B (amount),
	// C (on-us) or D (dash). It may be wrong: use Detail.Read for the content.
	Match rune
	Score float64
	Box   image.Rectangle // its ink, in original coordinates
}

// Detail describes a line, in Block.Detail.
type Detail struct {
	Chars      []Char
	CharHeight float64 // pixels
	Pitch      float64 // pixels, averaged over adjacent characters
	PitchError float64 // RMS deviation from Pitch, as a share of it
	MeanScore  float64
	Symbols    int  // symbols that match clearly
	Routing    bool // two transit symbols with nine characters between them
	Threshold  imgproc.Threshold
	geometry   checkreader.Geometry
	marks      []mark        // for Read
	look       func() []mark // finds them
}

// Geometry implements checkreader.GeometrySource.
func (d *Detail) Geometry() checkreader.Geometry { return d.geometry }

// Reasons for finding no line.
const (
	ReasonNoDigits      = "no_digits"      // nothing looked like E-13B digits
	ReasonNoLine        = "no_line"        // digits, but not in a line
	ReasonTooFew        = "too_few_chars"  // a line, but too short
	ReasonNoSymbol      = "no_symbol"      // digits without enough clear MICR symbols
	ReasonNoRouting     = "no_routing"     // symbols, but no routing number field
	ReasonLowConfidence = "low_confidence" // a line, but not convincing
)

// Detector implements checkreader.Detector.
type Detector struct{ cfg Config }

// New returns a detector.
func New(cfg Config) *Detector { return &Detector{cfg} }

func (*Detector) Kind() checkreader.Kind       { return checkreader.KindMICR }
func (*Detector) Requires() []checkreader.Kind { return nil }

// Detect returns the MICR line, or nothing if there is not a convincing one.
func (d *Detector) Detect(ctx context.Context, p *checkreader.Page, _ checkreader.Results) ([]checkreader.Block, error) {
	b, reason, err := d.Search(ctx, p)
	if err != nil || reason != "" {
		return nil, err
	}
	return []checkreader.Block{*b}, nil
}

// Search is Detect with an explanation. When reason is not empty the line was
// rejected, and the block, if any, is the best candidate.
func (d *Detector) Search(ctx context.Context, p *checkreader.Page) (best *checkreader.Block, reason string, err error) {
	reason = ReasonNoDigits
	rank := map[string]int{ReasonNoDigits: 0, ReasonNoLine: 1, ReasonTooFew: 2, ReasonNoSymbol: 3, ReasonNoRouting: 4, ReasonLowConfidence: 5, "": 6}
	for _, set := range [][]imgproc.Threshold{d.cfg.Thresholds, d.cfg.Fallback} {
		for _, flip := range []bool{false, true} {
			for _, t := range set {
				if err := ctx.Err(); err != nil {
					return nil, "", err
				}
				b, r := d.search(p, t, flip)
				if rank[r] > rank[reason] || rank[r] == rank[reason] && b != nil && (best == nil || b.Confidence > best.Confidence) {
					best, reason = b, r
				}
				if p.Bitonal() {
					break // other thresholds would change nothing
				}
			}
			if reason == "" {
				line := best.Detail.(*Detail)
				line.marks, line.look = line.look(), nil // slow, so only for the best
				return best, reason, nil
			}
		}
		if p.Bitonal() {
			break
		}
	}
	return best, reason, nil
}

// search looks for a line with one threshold. With flip it looks for one that
// is upside down. Thresholding gives the same ink either way up, so only the
// mask has to be turned.
func (d *Detector) search(p *checkreader.Page, t imgproc.Threshold, flip bool) (best *checkreader.Block, reason string) {
	c := &d.cfg
	l := p.Layer(t)
	ink, parts := l.Ink, l.Components
	if flip {
		ink, parts = ink.Rotate180(), imgproc.RotateComponents180(parts, ink.W, ink.H)
	}
	seeds := c.seeds(parts, ink)
	if len(seeds) < c.MinSeeds {
		return nil, ReasonNoDigits
	}
	reason = ReasonNoLine
	for _, g := range c.groups(seeds) {
		hits := c.trace(ink, g)
		if len(hits) < 3 {
			continue
		}
		b := c.block(p, ink, hits, flip)
		b.Detail.(*Detail).Threshold = t
		r := c.judge(b)
		if r == "" {
			b.Detail.(*Detail).look = func() []mark {
				m := c.marks(ink, p.Gray(), flip, hits)
				for i := range m {
					if !m[i].box.Empty() {
						m[i].box = original(p, ink, m[i].box, flip)
					}
				}
				return m
			}
		}
		// An accepted line beats a rejected one, then confidence decides.
		if best == nil || r == "" && reason != "" || (r == "") == (reason == "") && b.Confidence > best.Confidence {
			best, reason = b, r
		}
	}
	return best, reason
}

// trace follows the line through a group of seeds and returns its characters.
func (c *Config) trace(b *imgproc.Bitmap, g []seed) []hit {
	pts := make([]point, len(g))
	units := make([]float64, len(g))
	votes := [len(growths)]float64{}
	for i, s := range g {
		pts[i], units[i] = point{s.x, s.y}, s.unit
		votes[s.growth] += s.score
	}
	unit, growth := median(units), 0
	for i := range votes {
		if votes[i] > votes[growth] {
			growth = i
		}
	}
	v := fit(pts, false, 1.5*unit)
	hits := c.assemble(c.scan(b, v, unit, growth))
	for range 2 { // refine with every character found
		if len(hits) < 4 {
			break
		}
		pts = pts[:0]
		for _, h := range hits {
			pts = append(pts, point{h.x, h.y})
		}
		again := c.assemble(c.scan(b, fit(pts, true, 1.2*unit), unit, growth))
		if len(again) < len(hits) || len(again) == len(hits) && mean(again) <= mean(hits) {
			break
		}
		hits = again
	}
	return c.tidy(b, hits, growth)
}

// original converts r from the ink mask b to the coordinates of the image.
func original(p *checkreader.Page, b *imgproc.Bitmap, r image.Rectangle, flip bool) image.Rectangle {
	if flip {
		r = imgproc.Rotate180(r, b.W, b.H)
	}
	return r.Add(p.Origin())
}

// block measures a line. All output is in original image coordinates, even if
// flip says that b and hits are upside down.
func (c *Config) block(p *checkreader.Page, b *imgproc.Bitmap, hits []hit, flip bool) *checkreader.Block {
	origin := p.Origin()
	originalPoint := func(x, y float64) checkreader.Point {
		if flip {
			x, y = float64(b.W)-x, float64(b.H)-y
		}
		return checkreader.Point{X: x + float64(origin.X), Y: y + float64(origin.Y)}
	}
	originalRect := func(r image.Rectangle) image.Rectangle { return original(p, b, r, flip) }
	d := &Detail{MeanScore: mean(hits), CharHeight: hits[0].unit * e13b.Height}
	pts := make([]point, len(hits))
	for i, h := range hits {
		pts[i] = point{h.x, h.y}
	}
	v := fit(pts, false, 1.5*hits[0].unit)
	_, slope := v.at(v.x0)
	n := math.Hypot(1, slope)
	cos, sin := 1/n, slope/n

	var bounds image.Rectangle
	u0, u1, v0, v1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, h := range hits {
		box := h.ink(b, func(x, y int) {
			for _, q := range [...]point{{float64(x), float64(y)}, {float64(x + 1), float64(y)}, {float64(x), float64(y + 1)}, {float64(x + 1), float64(y + 1)}} {
				u, w := q.x*cos+q.y*sin, -q.x*sin+q.y*cos
				u0, u1, v0, v1 = min(u0, u), max(u1, u), min(v0, w), max(v1, w)
			}
		})
		bounds = bounds.Union(box)
		d.Chars = append(d.Chars, Char{Match: h.glyph.Char, Score: h.score, Box: originalRect(box)})
		if h.glyph.Symbol() && h.score >= c.SymbolScore {
			d.Symbols++
		}
	}
	back := func(u, w float64) checkreader.Point {
		return originalPoint(u*cos-w*sin, u*sin+w*cos)
	}

	var steps []float64
	for i := 1; i < len(hits); i++ {
		if g := gap(hits[i-1], hits[i]); math.Abs(g-e13b.Pitch) < 1.4 {
			steps = append(steps, g*hits[i].unit)
		}
	}
	for _, s := range steps {
		d.Pitch += s / float64(len(steps))
	}
	for _, s := range steps {
		d.PitchError += (s - d.Pitch) * (s - d.Pitch) / float64(len(steps))
	}
	if d.Pitch > 0 {
		d.PitchError = math.Sqrt(d.PitchError) / d.Pitch
	}
	d.Routing = hasRouting(hits)

	pitch := d.Pitch
	if pitch == 0 {
		pitch = hits[0].unit * e13b.Pitch
	}
	half := hits[0].unit * e13b.Height / 2
	end := func(h hit) checkreader.Point {
		y, _ := v.at(h.x)
		return originalPoint(h.x, y+half)
	}
	d.geometry = checkreader.Geometry{
		PixelsPerInch: pitch / .125,
		UpsideDown:    flip,
		SkewDegrees:   math.Atan(slope) * 180 / math.Pi,
		Baseline:      [2]checkreader.Point{end(hits[0]), end(hits[len(hits)-1])},
	}
	return &checkreader.Block{
		Kind:       checkreader.KindMICR,
		Bounds:     originalRect(bounds),
		Quad:       checkreader.Quad{back(u0, v0), back(u1, v0), back(u1, v1), back(u0, v1)},
		Confidence: d.confidence(),
		Detail:     d,
	}
}

// ink calls f for each ink pixel of the character and returns their bounds.
// It looks only slightly beyond the template, so touching pen strokes and
// neighbors add almost nothing.
func (h hit) ink(b *imgproc.Bitmap, f func(x, y int)) image.Rectangle {
	const slack = .8
	x0, x1, y0, y1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, g := range [...]point{{h.glyph.Left - slack, -slack}, {e13b.Width + slack, -slack}, {h.glyph.Left - slack, e13b.Height + slack}, {e13b.Width + slack, e13b.Height + slack}} {
		x, y := h.at(g.x, g.y)
		x0, x1, y0, y1 = min(x0, x), max(x1, x), min(y0, y), max(y1, y)
	}
	var box image.Rectangle
	for y := int(math.Floor(y0)); y <= int(math.Ceil(y1)); y++ {
		for x := int(math.Floor(x0)); x <= int(math.Ceil(x1)); x++ {
			if !b.At(x, y) {
				continue
			}
			dx, dy := float64(x)+.5-h.x, float64(y)+.5-h.y
			gx := (dx*h.cos+dy*h.sin)/h.unit + e13b.Width
			gy := (-dx*h.sin+dy*h.cos)/h.unit + e13b.Height/2
			if gx < h.glyph.Left-slack || gx > e13b.Width+slack || gy < -slack || gy > e13b.Height+slack {
				continue
			}
			box = box.Union(image.Rect(x, y, x+1, y+1))
			f(x, y)
		}
	}
	return box
}

// hasRouting reports whether two transit symbols enclose nine characters, as on
// every US and Canadian check. Other print, and MICR lines read upside down,
// can match single characters well but do not have this layout. One character
// may be unreadable if the symbols are the right distance apart.
func hasRouting(hits []hit) bool {
	const apart = 10 // pitches between the two symbols
	for i, a := range hits {
		if a.glyph.Char != e13b.Transit {
			continue
		}
		for n := apart - 1; n <= apart && i+n < len(hits); n++ {
			b := hits[i+n]
			if b.glyph.Char != e13b.Transit || slices.ContainsFunc(hits[i+1:i+n], func(h hit) bool {
				return h.glyph.Symbol() && h.glyph.Char != e13b.Dash
			}) {
				continue
			}
			if n == apart || math.Abs(gap(a, b)/e13b.Pitch-apart) < .6 {
				return true
			}
		}
	}
	return false
}

func clamp(v float64) float64 { return min(max(v, 0), 1) }

func (d *Detail) confidence() float64 {
	c := clamp((d.MeanScore-.5)/.25) * clamp(float64(len(d.Chars))/12) * clamp(1.5-10*d.PitchError)
	if d.Routing {
		c += (1 - c) * .4
	}
	return c
}

func (c *Config) judge(b *checkreader.Block) string {
	d := b.Detail.(*Detail)
	switch {
	case len(d.Chars) < c.MinChars:
		return ReasonTooFew
	case d.Symbols < c.MinSymbols:
		return ReasonNoSymbol
	case !d.Routing:
		return ReasonNoRouting
	case b.Confidence < c.MinConfidence:
		return ReasonLowConfidence
	}
	return ""
}
