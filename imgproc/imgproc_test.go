package imgproc

import (
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

type plain struct{ image.Image } // hides the concrete type from ToGray

func TestToGrayFastPaths(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	full := image.Rect(-3, 5, 30, 28)
	sub := image.Rect(1, 8, 22, 25)
	rgba, nrgba := image.NewRGBA(full), image.NewNRGBA(full)
	gray, pal := image.NewGray(full), image.NewPaletted(full, color.Palette{color.White, color.Black, color.NRGBA{200, 10, 10, 128}})
	for y := full.Min.Y; y < full.Max.Y; y++ {
		for x := full.Min.X; x < full.Max.X; x++ {
			c := color.NRGBA{uint8(r.Uint32()), uint8(r.Uint32()), uint8(r.Uint32()), uint8(r.Uint32())}
			rgba.Set(x, y, c)
			nrgba.Set(x, y, c)
			gray.Set(x, y, c)
			pal.SetColorIndex(x, y, uint8(r.IntN(3)))
		}
	}
	for name, m := range map[string]image.Image{
		"rgba": rgba.SubImage(sub), "nrgba": nrgba.SubImage(sub), "gray": gray.SubImage(sub), "paletted": pal.SubImage(sub),
	} {
		got, want := ToGray(m), ToGray(plain{m})
		if got.Rect != image.Rect(0, 0, sub.Dx(), sub.Dy()) {
			t.Fatalf("%s: bounds %v", name, got.Rect)
		}
		for i := range want.Pix {
			if d := int(got.Pix[i]) - int(want.Pix[i]); d < -2 || d > 2 {
				t.Fatalf("%s: pixel %d is %d, want %d", name, i, got.Pix[i], want.Pix[i])
			}
		}
	}
}

func TestThresholdMatchesDirectComputation(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for _, size := range []image.Point{{1, 1}, {1, 9}, {17, 3}, {40, 31}} {
		g := image.NewGray(image.Rectangle{Max: size})
		for i := range g.Pix {
			g.Pix[i] = uint8(r.Uint32())
		}
		th := Threshold{Window: 9, K: .2}
		got := th.Apply(g)
		for y := range size.Y {
			for x := range size.X {
				var s, q, n float64
				for v := max(y-4, 0); v <= min(y+4, size.Y-1); v++ {
					for u := max(x-4, 0); u <= min(x+4, size.X-1); u++ {
						p := float64(g.GrayAt(u, v).Y)
						s, q, n = s+p, q+p*p, n+1
					}
				}
				m := s / n
				sd := math.Sqrt(max(q/n-m*m, 0))
				if want := float64(g.GrayAt(x, y).Y) < m*(1+.2*(sd/128-1)); got.At(x, y) != want {
					t.Fatalf("size %v: ink at (%d,%d) is %v, want %v", size, x, y, got.At(x, y), want)
				}
			}
		}
	}
}

func parse(rows ...string) *Bitmap {
	b := NewBitmap(len(rows[0]), len(rows))
	for y, s := range rows {
		for x, c := range s {
			if c == '#' {
				b.Pix[y*b.W+x] = 1
			}
		}
	}
	return b
}

func TestComponents(t *testing.T) {
	got := Components(parse(
		"#..#...#",
		"#..#..#.",
		"####....",
		".......#",
		".#.#...#",
		"..#.....",
	))
	want := []Component{
		{image.Rect(0, 0, 4, 3), 8},
		{image.Rect(6, 0, 8, 2), 2},
		{image.Rect(7, 3, 8, 5), 2},
		{image.Rect(1, 4, 4, 6), 3},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("component %d is %v, want %v", i, got[i], want[i])
		}
	}
}

// Components must agree with a flood fill on random masks.
func TestComponentsAgainstFloodFill(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for range 200 {
		b := NewBitmap(1+r.IntN(24), 1+r.IntN(24))
		for i := range b.Pix {
			if r.IntN(100) < 45 {
				b.Pix[i] = 1
			}
		}
		seen := make([]bool, len(b.Pix))
		var want []Component
		for i := range b.Pix {
			if b.Pix[i] == 0 || seen[i] {
				continue
			}
			var c Component
			stack := []int{i}
			seen[i] = true
			for len(stack) > 0 {
				j := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				x, y := j%b.W, j/b.W
				c.Area++
				c.Box = c.Box.Union(image.Rect(x, y, x+1, y+1))
				for dy := -1; dy <= 1; dy++ {
					for dx := -1; dx <= 1; dx++ {
						if n := (y+dy)*b.W + x + dx; b.At(x+dx, y+dy) && !seen[n] {
							seen[n] = true
							stack = append(stack, n)
						}
					}
				}
			}
			want = append(want, c)
		}
		got := Components(b)
		if len(got) != len(want) {
			t.Fatalf("got %d components, want %d", len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("component %d is %v, want %v", i, got[i], want[i])
			}
		}
	}
}

func TestRotate180(t *testing.T) {
	b := parse("##...", "....#", ".#..#")
	r := b.Rotate180()
	if want := parse("#..#.", "#....", "...##"); string(r.Pix) != string(want.Pix) {
		t.Errorf("got %v", r.Pix)
	}
	got, want := RotateComponents180(Components(b), b.W, b.H), Components(r)
	for _, k := range want {
		if !slices.Contains(got, k) {
			t.Errorf("%v missing from %v", k, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %d components, want %d", len(got), len(want))
	}
}

func TestTwoLevel(t *testing.T) {
	g := image.NewGray(image.Rect(0, 0, 3, 1))
	copy(g.Pix, []uint8{200, 10, 200})
	if b := TwoLevel(g); b == nil || b.At(0, 0) || !b.At(1, 0) || b.At(2, 0) {
		t.Errorf("two levels gave %v", b)
	}
	copy(g.Pix, []uint8{200, 10, 90})
	if TwoLevel(g) != nil {
		t.Error("three levels treated as two")
	}
	copy(g.Pix, []uint8{7, 7, 7})
	if b := TwoLevel(g); b == nil || b.At(0, 0) {
		t.Error("a flat image must have no ink")
	}
}
