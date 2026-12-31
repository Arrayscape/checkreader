package micr

import (
	"cmp"
	"image"
	"math"
	"slices"
	"sync"

	"github.com/Arrayscape/checkreader/micr/e13b"
)

// To read a character it is compared with the gray pixels of the image, not with
// the ink mask that finds the line, because the mask loses the edges of strokes.
// Shapes may stretch and lean: a check photographed at an angle has narrow
// characters, and paper that skews in a scanner has leaning ones.

// A shape is a character drawn in gray, as printing and a camera would leave
// it, at shapeRes samples per design unit with shapePad units around the cell.
const (
	shapeRes = 6
	shapePad = 3
	shapeW   = int(e13b.Width+2*shapePad) * shapeRes
	shapeH   = int(e13b.Height+2*shapePad) * shapeRes
)

type shape [shapeW * shapeH]float32

// shapes has every glyph with each combination of ink spread and blur.
var shapes = sync.OnceValue(func() [][]shape {
	out := make([][]shape, len(e13b.Glyphs))
	for i := range out {
		for _, spread := range []float64{0, .25, .5} {
			var sharp shape
			for y := range shapeH {
				for x := range shapeW {
					if inkNear(&e13b.Glyphs[i], (float64(x)+.5)/shapeRes-shapePad, (float64(y)+.5)/shapeRes-shapePad, spread) {
						sharp[y*shapeW+x] = 1
					}
				}
			}
			for _, blur := range []float64{.2, .5, .85} {
				out[i] = append(out[i], sharp.blurred(blur*shapeRes))
			}
		}
	}
	return out
})

// blurred returns s after a Gaussian blur.
func (s *shape) blurred(sigma float64) shape {
	r := int(3 * sigma)
	k := make([]float32, 2*r+1)
	var sum float32
	for i := range k {
		d := float64(i-r) / sigma
		k[i] = float32(math.Exp(-d * d / 2))
		sum += k[i]
	}
	pass := func(in *shape, dx, dy int) (out shape) {
		for y := range shapeH {
			for x := range shapeW {
				for i, w := range k {
					if u, v := x+(i-r)*dx, y+(i-r)*dy; u >= 0 && v >= 0 && u < shapeW && v < shapeH {
						out[y*shapeW+x] += w / sum * in[v*shapeW+u]
					}
				}
			}
		}
		return out
	}
	across := pass(s, 1, 0)
	return pass(&across, 0, 1)
}

// patch is the pixels around one character, all of them at full resolution.
type patch struct {
	x, y, dark []float32 // position in design units from the middle of the cell
	sum, sq    float64   // of dark and its square
}

// patch collects the pixels in and just around the cell. With flip, the cell
// is on an upside-down copy of g.
func (c cell) patch(g *image.Gray, flip bool) *patch {
	const pad = 1
	p := &patch{}
	w, h := g.Rect.Dx(), g.Rect.Dy()
	cx, cy := c.at(e13b.Width/2, e13b.Height/2)
	r := math.Hypot(e13b.Width/2+pad, e13b.Height/2+pad) * c.unit
	for y := max(int(cy-r), 0); y <= min(int(cy+r), h-1); y++ {
		for x := max(int(cx-r), 0); x <= min(int(cx+r), w-1); x++ {
			dx, dy := float64(x)+.5-cx, float64(y)+.5-cy
			u, v := (dx*c.cos+dy*c.sin)/c.unit, (dy*c.cos-dx*c.sin)/c.unit
			if math.Abs(u) > e13b.Width/2+pad || math.Abs(v) > e13b.Height/2+pad {
				continue
			}
			i := y*g.Stride + x
			if flip {
				i = (h-1-y)*g.Stride + w - 1 - x
			}
			d := 255 - float32(g.Pix[i])
			p.x, p.y, p.dark = append(p.x, float32(u)), append(p.y, float32(v)), append(p.dark, d)
			p.sum += float64(d)
			p.sq += float64(d) * float64(d)
		}
	}
	return p
}

// style is how printing, scanning or the camera changed the shape of a
// character: its width and height, and how far it leans (the shift to the left
// for each unit down). Neighbors have nearly the same style, but it can change
// along the line.
type style struct{ w, h, lean float64 }

var (
	plain = style{1, 1, 0}
	// anyStyle is how far a style may be from plain, and near how far from that
	// of its neighbors. With more freedom an 8 can lean until it passes for a 6.
	anyStyle = style{.12, .12, .3}
	near     = style{.02, .02, .03}
)

// pose is how a shape is laid over a patch.
type pose struct {
	x, y float64
	style
}

// compare returns the correlation of the patch with s: 1 for identical, about
// 0 for unrelated. Overall brightness and contrast make no difference.
func (p *patch) compare(s *shape, q pose) float64 {
	kx, ky := float32(shapeRes/q.w), float32(shapeRes/q.h)
	x0 := float32((e13b.Width/2+shapePad)*shapeRes-.5) - float32(q.x)*kx
	y0 := float32((e13b.Height/2+shapePad)*shapeRes-.5) - float32(q.y)*ky
	var a, aa, ab float64
	kl := float32(q.lean) * kx
	for i, d := range p.dark {
		fx, fy := p.x[i]*kx+p.y[i]*kl+x0, p.y[i]*ky+y0
		x, y := int(fx), int(fy)
		if fx < 0 || fy < 0 || x >= shapeW-1 || y >= shapeH-1 {
			continue
		}
		fx, fy = fx-float32(x), fy-float32(y)
		o := s[y*shapeW+x : y*shapeW+x+shapeW+2]
		v := float64((o[0]*(1-fx)+o[1]*fx)*(1-fy) + (o[shapeW]*(1-fx)+o[shapeW+1]*fx)*fy)
		a += v
		aa += v * v
		ab += v * float64(d)
	}
	n := float64(len(p.dark))
	q2 := (n*aa - a*a) * (n*p.sq - p.sum*p.sum)
	if q2 <= 0 {
		return 0
	}
	return (n*ab - a*p.sum) / math.Sqrt(q2)
}

// fitted is the best way found to lay one glyph over a patch.
type fitted struct {
	glyph int
	look  int // index in shapes
	pose
	score float64
}

// relook tries every ink spread and blur.
func (p *patch) relook(f *fitted) {
	for i := range shapes()[f.glyph] {
		if s := p.compare(&shapes()[f.glyph][i], f.pose); s > f.score {
			f.score, f.look = s, i
		}
	}
}

// refine adjusts the pose until nothing improves the score, keeping the style
// within reach of around.
func (p *patch) refine(f *fitted, around, reach style) {
	for step := .4; step >= .05; step /= 2 {
		for moved := true; moved; {
			moved = false
			for _, d := range [...]pose{
				{x: step}, {x: -step}, {y: step}, {y: -step},
				{style: style{w: step / 6}}, {style: style{w: -step / 6}},
				{style: style{h: step / 6}}, {style: style{h: -step / 6}},
				{style: style{lean: step / 4}}, {style: style{lean: -step / 4}},
			} {
				q := pose{f.x + d.x, f.y + d.y, style{f.w + d.w, f.h + d.h, f.lean + d.lean}}
				if max(math.Abs(q.x), math.Abs(q.y)) > maxShift || math.Abs(q.w-around.w) > reach.w || math.Abs(q.h-around.h) > reach.h || math.Abs(q.lean-around.lean) > reach.lean {
					continue
				}
				if s := p.compare(&shapes()[f.glyph][f.look], q); s > f.score+1e-4 {
					f.score, f.pose, moved = s, q, true
				}
			}
		}
		p.relook(f)
	}
}

// maxShift is how far a character may be from its cell, in design units.
const maxShift = 1.2

// fitter compares the characters of one line with the gray pixels.
type fitter struct {
	gray    *image.Gray
	flip    bool // the hits are upside down compared with gray
	hits    []hit
	patches []*patch
	own     []fitted // how each hit's own glyph fits best
}

func newFitter(g *image.Gray, flip bool, hits []hit) *fitter {
	f := &fitter{gray: g, flip: flip, hits: hits}
	for _, h := range hits {
		p := h.cell.patch(g, flip)
		f.patches = append(f.patches, p)
		f.own = append(f.own, p.place(h.glyph))
	}
	return f
}

// place finds where and in what style g fits best.
func (p *patch) place(g *e13b.Glyph) fitted {
	f := fitted{pose: pose{style: plain}}
	for i := range e13b.Glyphs {
		if &e13b.Glyphs[i] == g {
			f.glyph = i
		}
	}
	p.relook(&f)
	for _, x := range [...]float64{-.7, 0, .7} {
		for _, y := range [...]float64{-.7, 0, .7} {
			q := pose{x, y, plain}
			if s := p.compare(&shapes()[f.glyph][f.look], q); s > f.score {
				f.score, f.pose = s, q
			}
		}
	}
	p.relook(&f)
	p.refine(&f, plain, anyStyle)
	return f
}

// styleAt returns the median style of the characters around hit i.
func (f *fitter) styleAt(i int) style {
	var w, h, lean []float64
	for _, o := range f.own[max(i-3, 0):min(i+4, len(f.own))] {
		w, h, lean = append(w, o.w), append(h, o.h), append(lean, o.lean)
	}
	return style{median(w), median(h), median(lean)}
}

// quality returns how well hit i matches the gray pixels, and how clearly it is
// not any other character in the same style. That is its lead over the other as
// a share of the lead that a perfect image would give, because some characters
// are much more alike than others. It is negative if another fits better.
func (f *fitter) quality(i int) (score, clear float64) {
	const rivals = 4 // only the closest few need care
	p, around, start := f.patches[i], f.styleAt(i), f.own[i].pose
	start.w = min(max(start.w, around.w-near.w), around.w+near.w)
	start.h = min(max(start.h, around.h-near.h), around.h+near.h)
	start.lean = min(max(start.lean, around.lean-near.lean), around.lean+near.lean)
	var own fitted
	var others []fitted
	for g := range e13b.Glyphs {
		o := fitted{glyph: g, look: f.own[i].look, pose: start}
		o.score = p.compare(&shapes()[g][o.look], o.pose)
		// If the hit is wrong its place may be too, so also start in the middle.
		middle := pose{style: start.style}
		if s := p.compare(&shapes()[g][o.look], middle); s > o.score {
			o.score, o.pose = s, middle
		}
		if g == f.own[i].glyph {
			own = o
		} else {
			others = append(others, o)
		}
	}
	p.refine(&own, around, near)
	slices.SortFunc(others, func(a, b fitted) int { return cmp.Compare(b.score, a.score) })
	perfect := p.drawn(own)
	clear = 1
	for _, o := range others[:rivals] {
		p.refine(&o, around, near)
		alike := perfect.compare(&shapes()[o.glyph][o.look], o.pose)
		clear = min(clear, (own.score-o.score)/max(1-alike, .01))
	}
	return own.score, clear
}

// drawn returns the patch as it would be if it held exactly f.
func (p *patch) drawn(f fitted) *patch {
	out := &patch{x: p.x, y: p.y, dark: make([]float32, len(p.dark))}
	s := &shapes()[f.glyph][f.look]
	for i := range p.dark {
		x := int(((float64(p.x[i])+f.lean*float64(p.y[i])-f.x)/f.w + e13b.Width/2 + shapePad) * shapeRes)
		y := int(((float64(p.y[i])-f.y)/f.h + e13b.Height/2 + shapePad) * shapeRes)
		if x >= 0 && y >= 0 && x < shapeW && y < shapeH {
			out.dark[i] = s[y*shapeW+x]
		}
		d := float64(out.dark[i])
		out.sum += d
		out.sq += d * d
	}
	return out
}
