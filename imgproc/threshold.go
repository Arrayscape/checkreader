package imgproc

import (
	"image"
	"math"
)

// Bitmap is an ink mask. A pixel is 1 for ink and 0 for background.
type Bitmap struct {
	W, H int
	Pix  []uint8
}

// NewBitmap returns an empty mask.
func NewBitmap(w, h int) *Bitmap { return &Bitmap{W: w, H: h, Pix: make([]uint8, w*h)} }

// At reports whether (x, y) is ink. Points outside the mask are not.
func (b *Bitmap) At(x, y int) bool {
	return x >= 0 && y >= 0 && x < b.W && y < b.H && b.Pix[y*b.W+x] != 0
}

// TwoLevel returns the darker level of g as ink if g has at most two gray
// levels, otherwise nil.
func TwoLevel(g *image.Gray) *Bitmap {
	w, h := g.Rect.Dx(), g.Rect.Dy()
	lo, hi := g.Pix[0], g.Pix[0]
	for y := range h {
		for _, v := range g.Pix[y*g.Stride : y*g.Stride+w] {
			if v == lo || v == hi {
				continue
			}
			if lo != hi {
				return nil
			}
			lo, hi = min(lo, v), max(hi, v)
		}
	}
	out := NewBitmap(w, h)
	if lo == hi {
		return out
	}
	for y := range h {
		d := out.Pix[y*w : (y+1)*w]
		for x, v := range g.Pix[y*g.Stride : y*g.Stride+w] {
			if v == lo {
				d[x] = 1
			}
		}
	}
	return out
}

// Threshold is a Sauvola local threshold. A pixel is ink when it is darker
// than mean*(1 + K*(stddev/128 - 1)) of the Window-sized square around it.
// Smaller K finds fainter ink and more noise.
type Threshold struct {
	Window int
	K      float64
}

// Apply returns the ink in g. It keeps one row of column sums instead of whole
// integral images, so memory use stays small on large photos.
func (t Threshold) Apply(g *image.Gray) *Bitmap {
	w, h := g.Rect.Dx(), g.Rect.Dy()
	out := NewBitmap(w, h)
	r := max(t.Window/2, 1)
	sum, sq := make([]uint64, w), make([]uint64, w)
	addRow := func(y int) {
		for x, v := range g.Pix[y*g.Stride : y*g.Stride+w] {
			sum[x] += uint64(v)
			sq[x] += uint64(v) * uint64(v)
		}
	}
	subRow := func(y int) {
		for x, v := range g.Pix[y*g.Stride : y*g.Stride+w] {
			sum[x] -= uint64(v)
			sq[x] -= uint64(v) * uint64(v)
		}
	}
	for y := range min(r, h) {
		addRow(y)
	}
	for y := range h {
		if y+r < h {
			addRow(y + r)
		}
		if y-r-1 >= 0 {
			subRow(y - r - 1)
		}
		rows := min(y+r, h-1) - max(y-r, 0) + 1
		var s, q uint64
		for x := range min(r, w) {
			s += sum[x]
			q += sq[x]
		}
		src, dst := g.Pix[y*g.Stride:y*g.Stride+w], out.Pix[y*w:(y+1)*w]
		for x := range w {
			if x+r < w {
				s += sum[x+r]
				q += sq[x+r]
			}
			if x-r-1 >= 0 {
				s -= sum[x-r-1]
				q -= sq[x-r-1]
			}
			n := float64(rows * (min(x+r, w-1) - max(x-r, 0) + 1))
			mean := float64(s) / n
			sd := math.Sqrt(max(float64(q)/n-mean*mean, 0))
			if float64(src[x]) < mean*(1+t.K*(sd/128-1)) {
				dst[x] = 1
			}
		}
	}
	return out
}
