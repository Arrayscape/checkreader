package micr_test

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/Arrayscape/checkreader/imgproc"
	"github.com/Arrayscape/checkreader/micr"
	"github.com/Arrayscape/checkreader/synth"
)

// narrowed squeezes img sideways, the way a camera held at an angle does.
func narrowed(img image.Image, by float64) *image.Gray {
	g := imgproc.ToGray(img)
	w, h := g.Rect.Dx(), g.Rect.Dy()
	out := image.NewGray(image.Rect(0, 0, int(float64(w)*by), h))
	for y := range h {
		for x := range out.Rect.Dx() {
			u := (float64(x)+.5)/by - .5
			i := min(max(int(u), 0), w-2)
			f := u - float64(i)
			a, b := float64(g.Pix[y*g.Stride+i]), float64(g.Pix[y*g.Stride+i+1])
			out.Pix[y*out.Stride+x] = uint8(min(max(a+f*(b-a)+.5, 0), 255))
		}
	}
	return out
}

func TestReadsNarrowCharacters(t *testing.T) {
	for _, by := range []float64{.9, .95, 1.08} {
		spec := with(func(s *synth.Spec) { s.Width, s.Height, s.Line = 1300, 540, "C0000001234C A021000021A 9080706050C" })
		img, _ := synth.Draw(spec)
		b, reason := search(t, narrowed(img, by))
		if reason != "" {
			t.Errorf("%v: not found: %s", by, reason)
			continue
		}
		checkReading(t, b, spec.Line, true)
	}
}

// A signature that dips into a gap is not a character. Loose ink there may be.
func TestInkInGap(t *testing.T) {
	spec := with(func(s *synth.Spec) {
		s.CheckW, s.CheckH, s.Width, s.Height, s.Line = 6, 2.75, 1000, 460, "A021000021A 123456789C 1234"
	})
	img, _ := synth.Draw(spec)
	b, reason := search(t, img)
	if reason != "" {
		t.Fatal(reason)
	}
	d := b.Detail.(*micr.Detail)
	c := d.Chars[len(d.Chars)-5].Box // the symbol before the gap
	unit := d.CharHeight / 9
	at := func(x0, y0, x1, y1 float64) image.Rectangle { // in the empty cell
		x, y := float64(c.Max.X)+d.Pitch-7*unit, float64(d.Chars[len(d.Chars)-1].Box.Min.Y)
		return image.Rect(int(x+x0*unit), int(y+y0*unit), int(x+x1*unit), int(y+y1*unit))
	}
	for name, test := range map[string]struct {
		ink  image.Rectangle
		read bool
	}{
		"nothing":           {image.Rectangle{}, true},
		"stroke from above": {at(2, -8, 4, 3), true},
		"stroke from below": {at(3, 6, 5, 16), true},
		"stroke across":     {at(2, -8, 3.5, 16), true},
		"scrap":             {at(2, 3, 5, 6), false},
		"blot":              {at(-1, -8, 8, 16), false},
	} {
		dst := image.NewGray(img.Bounds())
		draw.Draw(dst, dst.Rect, img, dst.Rect.Min, draw.Src)
		draw.Draw(dst, test.ink, image.NewUniform(color.Gray{Y: 20}), image.Point{}, draw.Src)
		b, reason := search(t, dst)
		if reason != "" {
			t.Errorf("%s: not found: %s", name, reason)
			continue
		}
		checkReading(t, b, spec.Line, test.read)
		if r := b.Detail.(*micr.Detail).Read(); r.CheckNumber.OK() != test.read {
			t.Errorf("%s: check number %v", name, r.CheckNumber)
		}
	}
}
