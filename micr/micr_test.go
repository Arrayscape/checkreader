package micr_test

import (
	"context"
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/Arrayscape/checkreader"
	"github.com/Arrayscape/checkreader/micr"
	"github.com/Arrayscape/checkreader/synth"
)

func search(t testing.TB, img image.Image) (*checkreader.Block, string) {
	t.Helper()
	p, err := checkreader.NewPage(img)
	if err != nil {
		t.Fatal(err)
	}
	b, reason, err := micr.New(micr.DefaultConfig()).Search(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return b, reason
}

func read(b *checkreader.Block) string {
	var s strings.Builder
	for _, c := range b.Detail.(*micr.Detail).Chars {
		s.WriteRune(c.Match)
	}
	return s.String()
}

// edges returns how far each side of got lies outside want, in units of
// want's height: left, top, right, bottom. Negative means clipped.
func edges(got, want checkreader.Quad) [4]float64 {
	a, b, d := want[0], want[1], want[3]
	n := math.Hypot(b.X-a.X, b.Y-a.Y)
	h := math.Hypot(d.X-a.X, d.Y-a.Y)
	cos, sin := (b.X-a.X)/n, (b.Y-a.Y)/n
	u0, u1, v0, v1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, p := range got {
		u, v := (p.X-a.X)*cos+(p.Y-a.Y)*sin, -(p.X-a.X)*sin+(p.Y-a.Y)*cos
		u0, u1, v0, v1 = min(u0, u), max(u1, u), min(v0, v), max(v1, v)
	}
	return [4]float64{-u0 / h, -v0 / h, (u1 - n) / h, (v1 - h) / h}
}

func with(f func(*synth.Spec)) synth.Spec {
	s := synth.Default()
	f(&s)
	return s
}

func TestFindsLine(t *testing.T) {
	personal := func(s *synth.Spec) { s.CheckW, s.CheckH, s.Width, s.Height = 6, 2.75, 1200, 600 }
	desk := func(s *synth.Spec) {
		s.Width, s.Height, s.Fill, s.Surface, s.Blur = 2048, 946, .64, synth.Wood, .6
	}
	cases := map[string]func(*synth.Spec){
		"clean business":       func(s *synth.Spec) {},
		"clean personal":       func(s *synth.Spec) { personal(s); s.Line = "A021000021A 123456789C 1234" },
		"desk photo":           desk,
		"desk, 30% of frame":   func(s *synth.Spec) { desk(s); s.Width, s.Height, s.Fill = 4032, 1800, .3 },
		"tilt +5":              func(s *synth.Spec) { desk(s); s.Angle = 5 },
		"tilt -5":              func(s *synth.Spec) { desk(s); s.Angle = -5 },
		"upside down":          func(s *synth.Spec) { desk(s); s.Angle = 180 },
		"upside down, tilted":  func(s *synth.Spec) { desk(s); s.Angle = 184; s.Shadow = true },
		"upside down, bitonal": func(s *synth.Spec) { s.Width, s.Height = 2580, 1070; s.Bitonal = true; s.Angle = 180 },
		"perspective":          func(s *synth.Spec) { desk(s); s.Perspective = .06; s.Angle = 1 },
		"curl":                 func(s *synth.Spec) { desk(s); s.Curl = .08 },
		"shadow":               func(s *synth.Spec) { desk(s); s.Shadow = true },
		"stone":                func(s *synth.Spec) { desk(s); s.Surface = synth.Stone },
		"dark surface":         func(s *synth.Spec) { desk(s); s.Surface = synth.Dark },
		"faint ink":            func(s *synth.Spec) { s.Ink = .55; s.Noise = .02 },
		"blur":                 func(s *synth.Spec) { s.Blur = 1 },
		"noise":                func(s *synth.Spec) { s.Noise = .06 },
		"jpeg":                 func(s *synth.Spec) { desk(s); s.JPEG = 50 },
		"bitonal":              func(s *synth.Spec) { s.Width, s.Height = 2580, 1070; s.Bitonal = true },
		"bitonal, fused marks": func(s *synth.Spec) { s.Width, s.Height = 2580, 1070; s.Bitonal = true; s.Spread = .55 },
		"border":               func(s *synth.Spec) { personal(s); s.Border = true; s.Line = "A021000021A C123456789C1234" },
		"band under line":      func(s *synth.Spec) { s.Band = true },
		"signature at end":     func(s *synth.Spec) { s.Signature = true },
		"Canadian":             func(s *synth.Spec) { s.Line = "C123C A12345D678A 1234567C" },
		"fold":                 func(s *synth.Spec) { s.Fold = true },
		"long gap":             func(s *synth.Spec) { s.Line = "C001234CA021000021A              123456789C" },
		"dashes and amount":    func(s *synth.Spec) { s.Line = "C001234CA021000021A 1234D5678D9C  B0000035000B" },
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spec := with(f)
			img, want := synth.Draw(spec)
			b, reason := search(t, img)
			if reason != "" {
				t.Fatalf("not found: %s", reason)
			}
			if got, line := read(b), strings.ReplaceAll(spec.Line, " ", ""); got != line {
				t.Errorf("characters %s, want %s", got, line)
			}
			checkReading(t, b, spec.Line, !spec.Fold)
			for i, e := range edges(b.Quad, *want) {
				if e < -.12 || e > .25 {
					t.Errorf("side %d is off by %.2f heights", i, e)
				}
			}
			g := b.Detail.(*micr.Detail).Geometry()
			if g.UpsideDown != (spec.Angle > 90) {
				t.Errorf("upside down is %v", g.UpsideDown)
			}
			if h := want[3].Y - want[0].Y; math.Hypot(b.Quad[0].X-want[0].X, b.Quad[0].Y-want[0].Y) > math.Abs(h) {
				t.Errorf("quad starts at %v, want %v", b.Quad[0], want[0])
			}
			if ppi := spec.Fill * float64(spec.Width) / spec.CheckW; math.Abs(g.PixelsPerInch/ppi-1) > .04 {
				t.Errorf("%.1f pixels per inch, want %.1f", g.PixelsPerInch, ppi)
			}
			if spec.Curl == 0 && spec.Perspective == 0 && math.Abs(g.SkewDegrees-math.Remainder(spec.Angle, 180)) > .3 {
				t.Errorf("skew %.2f, want %.2f", g.SkewDegrees, spec.Angle)
			}
		})
	}
}

func TestRejects(t *testing.T) {
	for name, f := range map[string]func(*synth.Spec){
		"two dashes, no routing": func(s *synth.Spec) { s.Line = "D123456D 1234567890D" },
		"no line":                func(s *synth.Spec) { s.Line = "" },
		"no line, wood":          func(s *synth.Spec) { s.Line = ""; s.Fill = .5; s.Surface = synth.Wood },
		"no line, stone":         func(s *synth.Spec) { s.Line = ""; s.Fill = .5; s.Surface = synth.Stone },
		"no line, stone 2":       func(s *synth.Spec) { s.Line = ""; s.Fill = .5; s.Surface = synth.Stone; s.Width = 2000; s.Seed = 9 },
		"no line, stone 3":       func(s *synth.Spec) { s.Line = ""; s.Fill = .5; s.Surface = synth.Stone; s.Width = 2000; s.Seed = 11 },
		"another font":           func(s *synth.Spec) { s.OtherFont = true; s.Line = "001234  021000021  123456789" },
		"E-13B without symbol":   func(s *synth.Spec) { s.Line = "123456780          1001" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			img, want := synth.Draw(with(f))
			if want != nil {
				t.Fatal("test case has a line")
			}
			if b, reason := search(t, img); reason == "" {
				t.Errorf("found %s at %v", read(b), b.Bounds)
			}
		})
	}
}

type shifted struct {
	image.Image
	by image.Point
}

func (s shifted) Bounds() image.Rectangle { return s.Image.Bounds().Add(s.by) }
func (s shifted) At(x, y int) color.Color {
	return s.Image.At(x-s.by.X, y-s.by.Y)
}

func TestOriginAndDeterminism(t *testing.T) {
	img, _ := synth.Draw(synth.Default())
	a, _ := search(t, img)
	again, _ := search(t, img)
	if !reflect.DeepEqual(a, again) {
		t.Error("two runs differ")
	}
	by := image.Pt(-37, 512)
	b, _ := search(t, shifted{img, by})
	if b == nil || b.Bounds != a.Bounds.Add(by) {
		t.Fatalf("shifted image gave %v, want %v", b, a.Bounds.Add(by))
	}
	if c, d := a.Detail.(*micr.Detail), b.Detail.(*micr.Detail); d.Chars[0].Box != c.Chars[0].Box.Add(by) ||
		math.Abs(d.Geometry().Baseline[0].Y-c.Geometry().Baseline[0].Y-512) > 1e-6 || math.Abs(b.Quad[0].X-a.Quad[0].X+37) > 1e-6 {
		t.Error("detail or quad not in original coordinates")
	}
}

func FuzzDetect(f *testing.F) {
	f.Add(uint64(1), 1, 1, 50)
	f.Add(uint64(2), 300, 14, 30)
	f.Add(uint64(3), 13, 200, 70)
	f.Fuzz(func(t *testing.T, seed uint64, w, h, ink int) {
		if w < 1 || h < 1 || w > 400 || h > 400 {
			t.Skip()
		}
		r := rand.New(rand.NewPCG(seed, 0))
		img := image.NewGray(image.Rect(0, 0, w, h))
		for i := range img.Pix {
			if img.Pix[i] = uint8(180 + r.IntN(60)); r.IntN(100) < ink {
				img.Pix[i] = uint8(r.IntN(120))
			}
		}
		if b, reason := search(t, img); reason == "" && !b.Bounds.In(img.Rect) {
			t.Errorf("box %v outside %v", b.Bounds, img.Rect)
		}
	})
}

func Benchmark12MP(b *testing.B) {
	img, _ := synth.Draw(with(func(s *synth.Spec) { s.Width, s.Height, s.Fill, s.Surface = 4032, 3024, .8, synth.Wood }))
	b.ReportAllocs()
	for b.Loop() {
		if _, reason := search(b, img); reason != "" {
			b.Fatal(reason)
		}
	}
}
