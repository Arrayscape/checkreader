// Package synth draws synthetic checks with a known MICR line, for tests. It
// uses the same character shapes as the detector, so passing on its output
// shows that the logic works, not how accurate it is on real checks.
package synth

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"runtime"
	"sync"

	"github.com/Arrayscape/checkreader"
	"github.com/Arrayscape/checkreader/micr/e13b"
)

// Surface is what lies around the check.
type Surface int

const (
	Plain Surface = iota
	Wood
	Stone
	Dark
)

// Spec describes an image. Lengths on the check are in inches.
type Spec struct {
	Width, Height  int     // image size in pixels
	CheckW, CheckH float64 // check size
	Fill           float64 // share of the image width the check covers
	Angle          float64 // degrees, positive turns the right side down
	Perspective    float64 // relative change of scale across the check
	Curl           float64 // vertical bow of the paper
	Line           string  // digits, A to D for symbols, spaces for gaps
	OtherFont      bool    // draw Line in a font that is not E-13B
	Spread         float64 // ink spread, in design units
	Ink            float64 // ink brightness, 0 (black) to 1
	Surface        Surface
	Border         bool // printed frame around the check
	Band           bool // solid dark band just under the line
	Signature      bool // pen stroke through the last character
	Fold           bool // dark crease across the line
	Shadow         bool
	Blur           float64 // radius in pixels
	Noise          float64 // standard deviation, 0 to 1
	Bitonal        bool
	JPEG           int // quality, or 0 for none
	Seed           uint64
}

// Default is a clean business check that fills most of the frame.
func Default() Spec {
	return Spec{
		Width: 1600, Height: 760, CheckW: 8.5, CheckH: 3.5, Fill: .92,
		Line: "C001234CA021000021A  123456789C", Spread: .25, Ink: .15, Noise: .01, Seed: 1,
	}
}

const (
	bottom = .24 // from the bottom of the characters to the edge of the check
	unit   = e13b.UnitInches
)

type placed struct {
	glyph      *e13b.Glyph
	char       rune
	right, top float64
}

type scene struct {
	Spec
	chars    []placed
	scale    float64 // pixels per inch
	sin, cos float64
}

// toCheck maps image pixels to inches from the center of the check.
func (s *scene) toCheck(px, py float64) (x, y float64) {
	dx, dy := (px-float64(s.Width)/2)/s.scale, (py-float64(s.Height)/2)/s.scale
	x, y = dx*s.cos+dy*s.sin, -dx*s.sin+dy*s.cos
	d := 1 + s.Perspective*x/s.CheckW
	x, y = x/d, y/d
	return x, y + s.Curl*math.Cos(math.Pi*x/s.CheckW)
}

// toImage is the inverse of toCheck.
func (s *scene) toImage(x, y float64) checkreader.Point {
	y -= s.Curl * math.Cos(math.Pi*x/s.CheckW)
	x = x / (1 - s.Perspective*x/s.CheckW)
	y *= 1 + s.Perspective*x/s.CheckW
	return checkreader.Point{
		X: float64(s.Width)/2 + s.scale*(x*s.cos-y*s.sin),
		Y: float64(s.Height)/2 + s.scale*(x*s.sin+y*s.cos),
	}
}

// Draw renders the check. The box is tight around the MICR line's ink, and is
// nil if the image has no line that should be found.
func Draw(spec Spec) (image.Image, *checkreader.Quad) {
	s := &scene{Spec: spec, scale: spec.Fill * float64(spec.Width) / spec.CheckW}
	s.sin, s.cos = math.Sincos(spec.Angle * math.Pi / 180)
	right := -spec.CheckW/2 + .5
	transit := false
	for _, c := range spec.Line {
		right += .125
		if g := e13b.ByChar(c); g != nil {
			s.chars = append(s.chars, placed{g, c, right, spec.CheckH/2 - bottom - .117})
			transit = transit || c == e13b.Transit
		}
	}
	img := s.render()
	if spec.JPEG > 0 {
		var buf bytes.Buffer
		if jpeg.Encode(&buf, img, &jpeg.Options{Quality: spec.JPEG}) == nil {
			if m, err := jpeg.Decode(&buf); err == nil {
				img = m
			}
		}
	}
	if len(s.chars) == 0 || !transit || spec.OtherFont {
		return img, nil
	}
	return img, s.box()
}

func (s *scene) box() *checkreader.Quad {
	u0, u1, v0, v1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	a, z := s.toImage(s.chars[0].right, s.chars[0].top), s.toImage(s.chars[len(s.chars)-1].right, s.chars[0].top)
	n := math.Hypot(z.X-a.X, z.Y-a.Y)
	cos, sin := (z.X-a.X)/n, (z.Y-a.Y)/n
	g := s.Spread
	for _, c := range s.chars {
		for y := -g; y <= 9+g; y += .25 {
			for x := -g; x <= 7+g; x += .25 {
				if !inked(c.glyph, x, y, g) {
					continue
				}
				p := s.toImage(c.right+(x-7)*unit, c.top+y*unit)
				u, v := p.X*cos+p.Y*sin, -p.X*sin+p.Y*cos
				u0, u1, v0, v1 = min(u0, u), max(u1, u), min(v0, v), max(v1, v)
			}
		}
	}
	at := func(u, v float64) checkreader.Point { return checkreader.Point{X: u*cos - v*sin, Y: u*sin + v*cos} }
	return &checkreader.Quad{at(u0, v0), at(u1, v0), at(u1, v1), at(u0, v1)}
}

func inked(g *e13b.Glyph, x, y, spread float64) bool {
	return g.Ink(x, y) || spread > 0 && (g.Ink(x-spread, y) || g.Ink(x+spread, y) || g.Ink(x, y-spread) || g.Ink(x, y+spread))
}

// segmentRects are the strokes a to g of a plain seven-segment font of the same
// size as E-13B.
var segmentRects = [7][4]float64{
	{1, 0, 6, 1}, {5, 0, 6, 4.5}, {5, 4.5, 6, 9}, {1, 8, 6, 9}, {1, 4.5, 2, 9}, {1, 0, 2, 4.5}, {1, 4, 6, 5},
}

// segmentsOn has bit i set if a digit uses stroke i.
var segmentsOn = [10]uint8{0x3f, 0x06, 0x5b, 0x4f, 0x66, 0x6d, 0x7d, 0x07, 0x7f, 0x6f}

func segments(c rune, x, y float64) bool {
	if c < '0' || c > '9' {
		return false
	}
	for i, r := range segmentRects {
		if segmentsOn[c-'0']>>i&1 == 1 && x >= r[0] && x < r[2] && y >= r[1] && y < r[3] {
			return true
		}
	}
	return false
}

func hash(x, y int, seed uint64) float64 {
	h := uint64(uint32(x))*0x9E3779B97F4A7C15 ^ uint64(uint32(y))*0xC2B2AE3D27D4EB4F ^ seed*0x165667B19E3779F9
	h ^= h >> 31
	h *= 0xBF58476D1CE4E5B9
	return float64(h>>40) / (1 << 24)
}

// shade is the brightness at a point of the check or the surface around it.
func (s *scene) shade(x, y float64) float64 {
	hw, hh := s.CheckW/2, s.CheckH/2
	if x < -hw || x > hw || y < -hh || y > hh {
		switch s.Surface {
		case Wood:
			return .4 + .08*math.Sin(9*y+2*math.Sin(x*.8)) + .12*(hash(int(math.Floor(x*2.5)), int(math.Floor(y*45)), s.Seed)-.5)
		case Stone:
			return .55 + .4*(hash(int(math.Floor(x*22)), int(math.Floor(y*22)), s.Seed)-.5)
		case Dark:
			return .1
		}
		return .97
	}
	top := hh - bottom - .117
	if s.Signature {
		c := s.chars[len(s.chars)-1]
		if t := x - (c.right - .05); math.Abs(t) < .5 && math.Abs(y-(top+.05-1.6*t)) < .02 {
			return .2
		}
	}
	if s.Fold && math.Abs(x+.4) < .012 {
		return .5
	}
	if s.Border && (hw-math.Abs(x) < .12 && hw-math.Abs(x) > .06 || hh-math.Abs(y) < .12 && hh-math.Abs(y) > .06) {
		return .3
	}
	if s.Band && y > hh-.17 {
		return .25
	}
	for i := range s.chars {
		c := &s.chars[i]
		if y < c.top-unit || y > c.top+10*unit {
			break // all characters share one baseline
		}
		gx, gy := (x-c.right)/unit+7, (y-c.top)/unit
		if gx < -1 || gx > 8 || gy < -1 || gy > 10 {
			continue
		}
		if s.OtherFont && segments(c.char, gx, gy) || !s.OtherFont && inked(c.glyph, gx, gy, s.Spread) {
			return s.Ink
		}
	}
	// Other print: rows of plain digits, like a payee and an amount.
	for i, ry := range [...]float64{-1.2, -.6, -.1, .3} {
		if gy := (y - ry) / (unit * .9); gy >= 0 && gy < 9 && x > -hw+.6 && x < hw-1 {
			col := math.Floor(x / .1)
			if h := hash(int(col), i, s.Seed); h > .2 && segments(rune('0'+int(h*10)%10), (x-col*.1)/(unit*.9), gy) {
				return .2
			}
		}
	}
	return .88 + .03*math.Sin(14*x+5*math.Sin(6*y))
}

func (s *scene) render() image.Image {
	w, h := s.Width, s.Height
	light := make([]float64, w*h)
	rows(h, func(y int) {
		for x := range w {
			cx, cy := s.toCheck(float64(x)+.5, float64(y)+.5)
			v := s.shade(cx, cy)
			// Only the MICR line needs smooth edges.
			if d := s.CheckH/2 - cy; d > 0 && d < .5 && math.Abs(cx) < s.CheckW/2 {
				v = 0
				for i := range 9 {
					v += s.shade(s.toCheck(float64(x)+(float64(i%3)+.5)/3, float64(y)+(float64(i/3)+.5)/3)) / 9
				}
			}
			if s.Shadow {
				v *= .55 + .45/(1+math.Exp(-12*(float64(x)/float64(w)-.45)))
			}
			light[y*w+x] = v
		}
	})
	light = blur(light, w, h, s.Blur)
	out := image.NewGray(image.Rect(0, 0, w, h))
	rows(h, func(y int) {
		r := rand.New(rand.NewPCG(s.Seed, uint64(y)))
		for x := range w {
			v := light[y*w+x] + s.Noise*r.NormFloat64()
			out.Pix[y*out.Stride+x] = uint8(255*min(max(v, 0), 1) + .5)
		}
	})
	if !s.Bitonal {
		return out
	}
	two := image.NewPaletted(out.Rect, color.Palette{color.White, color.Black})
	for i, v := range out.Pix {
		if v < 140 {
			two.Pix[i] = 1
		}
	}
	return two
}

func rows(h int, f func(y int)) {
	var wg sync.WaitGroup
	n := min(runtime.GOMAXPROCS(0), h)
	for i := range n {
		wg.Go(func() {
			for y := i; y < h; y += n {
				f(y)
			}
		})
	}
	wg.Wait()
}

func blur(in []float64, w, h int, sigma float64) []float64 {
	if sigma <= 0 {
		return in
	}
	r := int(math.Ceil(2.5 * sigma))
	k := make([]float64, 2*r+1)
	sum := 0.0
	for i := range k {
		d := float64(i - r)
		k[i] = math.Exp(-d * d / (2 * sigma * sigma))
		sum += k[i]
	}
	pass := func(src []float64, step func(x, y, d int) int) []float64 {
		dst := make([]float64, len(src))
		rows(h, func(y int) {
			for x := range w {
				v := 0.0
				for i, f := range k {
					v += f * src[step(x, y, i-r)]
				}
				dst[y*w+x] = v / sum
			}
		})
		return dst
	}
	in = pass(in, func(x, y, d int) int { return y*w + min(max(x+d, 0), w-1) })
	return pass(in, func(x, y, d int) int { return min(max(y+d, 0), h-1)*w + x })
}
