package micr

import (
	"image"
	"math"
	"strings"
	"testing"

	"github.com/Arrayscape/checkreader/imgproc"
	"github.com/Arrayscape/checkreader/micr/e13b"
)

// drawn returns a line of characters at 6 pixels per design unit, as gray, as
// ink and as hits. Each character is in its own style.
func drawn(line string, s func(i int) style) (*image.Gray, *imgproc.Bitmap, []hit) {
	const unit, pad = 6, 6
	cellW := e13b.Pitch * unit
	img := image.NewGray(image.Rect(0, 0, int(float64(len(line))*cellW)+2*pad*unit, (e13b.Height+2*pad)*unit))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	var hits []hit
	for i, r := range line {
		h := hit{cell: cell{x: pad*unit + float64(i)*cellW + e13b.Width*unit, y: (pad + e13b.Height/2) * unit, cos: 1, unit: unit}, glyph: e13b.ByChar(r)}
		hits = append(hits, h)
		q := s(i)
		for y := range img.Rect.Dy() {
			for x := range img.Rect.Dx() {
				u := (float64(x)+.5-h.x)/unit + e13b.Width/2
				v := (float64(y) + .5 - h.y) / unit
				if h.glyph.Ink((u+q.lean*v)/q.w+e13b.Width/2, v/q.h+e13b.Height/2) {
					img.Pix[y*img.Stride+x] = 40
				}
			}
		}
	}
	return img, imgproc.TwoLevel(img), hits
}

func TestFitStyles(t *testing.T) {
	const line = "0123456789ABC0123456789D8686" // every glyph, and two that are alike
	c := DefaultConfig()
	for name, s := range map[string]func(i int) style{
		"plain":        func(int) style { return plain },
		"narrow":       func(int) style { return style{.89, 1, 0} },
		"wide":         func(int) style { return style{1.1, 1, 0} },
		"leaning left": func(int) style { return style{1, 1, -.2} },
		"leaning more along the line": func(i int) style {
			return style{1, 1, -.22 * float64(i) / float64(len(line))}
		},
		"uneven": func(i int) style { return style{1, 1, -.12 + .02*float64(i%3)} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g, _, hits := drawn(line, s)
			f := newFitter(g, false, hits)
			for i, h := range hits {
				if score, clear := f.quality(i); score < .93 || clear < 1.5*c.ClearDigit {
					t.Errorf("%s: %c at %d: score %.3f, clear %.3f", name, h.glyph.Char, i, score, clear)
				}
			}
			// A wrong character must not pass, whatever its style.
			for i := range hits {
				wrong := append([]hit{}, hits...)
				wrong[i].glyph = &e13b.Glyphs[(strings.IndexByte("0123456789ABCD", line[i])+2)%10]
				if wrong[i].glyph == hits[i].glyph {
					continue
				}
				if _, clear := newFitter(g, false, wrong[max(i-3, 0):min(i+4, len(hits))]).quality(min(i, 3)); clear > 0 {
					t.Errorf("%s: %c at %d taken for %c, clear %.3f", name, line[i], i, wrong[i].glyph.Char, clear)
				}
			}
		})
	}
}

func TestUnderPenStroke(t *testing.T) {
	c := DefaultConfig()
	for _, test := range []struct {
		name, line, want string
		ink              [][4]float64 // left, top, right, bottom in design units of the fourth cell
	}{
		// The loop closes the top of the 7, so that it looks like a 9.
		{"loop", "2057C", "2057C", [][4]float64{{-2, 2.6, 8, 3.6}, {-2, -5, -1, 3.6}}},
		{"upright", "2052C", "2052C", [][4]float64{{1, -5, 2, 14}}},
		{"blot", "2057C", "205?C", [][4]float64{{-1, -5, 8, 14}}},
		// With its left side closed a 3 has all the ink of an 8.
		{"closed", "2053C", "205?C", [][4]float64{{0, -5, 3, 14}}},
		{"no digit", "205 C", "205 C", [][4]float64{{3, -5, 4, 14}}},
	} {
		g, _, hits := drawn(strings.ReplaceAll(test.line, " ", "1"), func(int) style { return plain })
		h := hits[3]
		for i := range g.Pix {
			x, y := i%g.Stride, i/g.Stride
			u, v := (float64(x)+.5-h.x)/h.unit+e13b.Width, (float64(y)+.5-h.y)/h.unit+e13b.Height/2
			if test.line[3] == ' ' && u > -1 && u < 8 {
				g.Pix[i] = 200
			}
			for _, r := range test.ink {
				if u >= r[0] && u < r[2] && v >= r[1] && v < r[3] {
					g.Pix[i] = 60
				}
			}
			if g.Pix[i] == 60 {
				g.Pix[i] = 40
			}
		}
		b := imgproc.TwoLevel(g)
		got := ""
		for _, m := range c.marks(b, g, false, append(append([]hit{}, hits[:3]...), hits[4])) {
			got += string(m.r)
			if m.char < 0 && m.r >= '0' && m.r <= '9' && !m.box.Overlaps(image.Rect(int(h.x-6*h.unit), int(h.y-h.unit), int(h.x), int(h.y))) {
				t.Errorf("%s: box %v", test.name, m.box)
			}
		}
		if got != test.want {
			t.Errorf("%s: got %q, want %q", test.name, got, test.want)
		}
	}
}

func TestTwoHoles(t *testing.T) {
	for _, st := range []style{plain, {.89, 1, 0}, {1, 1, -.2}} {
		const line = "0123456789ABCD"
		_, b, hits := drawn(line, func(int) style { return st })
		for i, h := range hits {
			if got := twoHoles(b, h.cell); got != (line[i] == '8') {
				t.Errorf("%v: %c: %v", st, line[i], got)
			}
		}
	}
	// An 8 whose middle bar has a gap still counts, but not one whose bar is gone.
	for gap, want := range map[float64]bool{.9: true, 3: false} {
		_, b, hits := drawn("8", func(int) style { return plain })
		h := hits[0]
		for i := range b.Pix {
			u, v := (float64(i%b.W)+.5-h.x)/h.unit+e13b.Width/2, (float64(i/b.W)+.5-h.y)/h.unit
			if math.Abs(u) < gap/2 && math.Abs(v) < 1.5 {
				b.Pix[i] = 0
			}
		}
		if twoHoles(b, h.cell) != want {
			t.Errorf("gap of %v: want %v", gap, want)
		}
	}
}
