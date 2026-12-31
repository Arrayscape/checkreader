package imgproc

import "image"

// Component is an 8-connected region of ink.
type Component struct {
	Box  image.Rectangle
	Area int
}

// Fill is the share of the box that is ink.
func (c Component) Fill() float64 { return float64(c.Area) / float64(c.Box.Dx()*c.Box.Dy()) }

// Rotate180 returns b turned upside down.
func (b *Bitmap) Rotate180() *Bitmap {
	out := NewBitmap(b.W, b.H)
	for i, v := range b.Pix {
		out.Pix[len(out.Pix)-1-i] = v
	}
	return out
}

// RotateComponents180 returns the components of a w by h mask as they would be
// if the mask were upside down.
func RotateComponents180(c []Component, w, h int) []Component {
	out := make([]Component, len(c))
	for i, k := range c {
		out[len(c)-1-i] = Component{Box: Rotate180(k.Box, w, h), Area: k.Area}
	}
	return out
}

// Rotate180 returns where r is after turning a w by h image upside down.
func Rotate180(r image.Rectangle, w, h int) image.Rectangle {
	return image.Rect(w-r.Max.X, h-r.Max.Y, w-r.Min.X, h-r.Min.Y)
}

// Components returns the connected regions of b, ordered by their first pixel
// in reading order.
func Components(b *Bitmap) []Component {
	type run struct{ x0, x1, y int32 } // half-open
	var runs []run
	var parent []int32
	find := func(i int32) int32 {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	prev, prevEnd := 0, 0
	for y := range b.H {
		start := len(runs)
		row := b.Pix[y*b.W : (y+1)*b.W]
		j := prev
		for x := 0; x < b.W; x++ {
			if row[x] == 0 {
				continue
			}
			x0 := x
			for x < b.W && row[x] != 0 {
				x++
			}
			cur := run{int32(x0), int32(x), int32(y)}
			id := int32(len(runs))
			runs = append(runs, cur)
			parent = append(parent, id)
			for j < prevEnd && runs[j].x1 < cur.x0 {
				j++
			}
			for k := j; k < prevEnd && runs[k].x0 <= cur.x1; k++ {
				p, q := find(int32(k)), find(id)
				parent[max(p, q)] = min(p, q)
			}
		}
		prev, prevEnd = start, len(runs)
	}
	index := make(map[int32]int)
	var out []Component
	for i, r := range runs {
		root := find(int32(i))
		box := image.Rect(int(r.x0), int(r.y), int(r.x1), int(r.y)+1)
		n, ok := index[root]
		if !ok {
			n = len(out)
			index[root] = n
			out = append(out, Component{Box: box})
		}
		out[n].Box = out[n].Box.Union(box)
		out[n].Area += int(r.x1 - r.x0)
	}
	return out
}
