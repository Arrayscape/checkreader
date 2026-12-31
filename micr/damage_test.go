package micr_test

import (
	"image"
	"image/draw"
	"regexp"
	"strings"
	"testing"

	"github.com/Arrayscape/checkreader"
	"github.com/Arrayscape/checkreader/micr"
	"github.com/Arrayscape/checkreader/synth"
)

var layout = regexp.MustCompile(`^(?:C(\d+)C)?A([\dD]{9})AC?([\dD]+)C(\d*)(?:B\d+B)?$`)

// checkReading fails if any field is wrong but not in doubt. With all set,
// every field on the line must have been read too.
func checkReading(t *testing.T, b *checkreader.Block, line string, all bool) {
	t.Helper()
	m := layout.FindStringSubmatch(strings.ReplaceAll(line, " ", ""))
	if m == nil {
		t.Fatalf("unexpected layout %q", line)
	}
	check := m[1]
	if check == "" {
		check = m[4]
	}
	r := b.Detail.(*micr.Detail).Read()
	for i, f := range []micr.Field{r.Routing, r.Account, r.CheckNumber} {
		want := strings.ReplaceAll([]string{m[2], m[3], check}[i], "D", "-")
		name := []string{"routing", "account", "check number"}[i]
		if f.OK() && f.Value != want {
			t.Errorf("wrong %s %v, want %s, in %q", name, f, want, r.Text)
		}
		if all && want != "" && !f.OK() {
			t.Errorf("%s is %v, want %s, in %q", name, f, want, r.Text)
		}
	}
}

// Covering or crossing out any one character must put its field in doubt. An
// upright stroke is not tested, because it can turn a 4 into a 1 or a 3 into an
// 8 that looks genuine.
func TestDamagedCharacter(t *testing.T) {
	for name, spec := range map[string]synth.Spec{
		"business": with(func(s *synth.Spec) { s.Width, s.Height = 1300, 540 }),
		"personal": with(func(s *synth.Spec) {
			s.CheckW, s.CheckH, s.Width, s.Height, s.Line = 6, 2.75, 1000, 460, "A021000021A 123456789C 1234"
		}),
	} {
		img, _ := synth.Draw(spec)
		b, reason := search(t, img)
		if reason != "" {
			t.Fatalf("%s: not found: %s", name, reason)
		}
		checkReading(t, b, spec.Line, true)
		area := b.Bounds.Inset(-60).Intersect(img.Bounds()) // enough, and much faster
		for i, c := range b.Detail.(*micr.Detail).Chars {
			for kind, hide := range map[string]image.Rectangle{
				"blot": c.Box.Inset(-1),
				"bar":  image.Rect(c.Box.Min.X-2, c.Box.Min.Y+c.Box.Dy()/3, c.Box.Max.X+2, c.Box.Min.Y+2*c.Box.Dy()/3),
			} {
				t.Run(name+" "+kind, func(t *testing.T) {
					t.Parallel()
					dst := image.NewGray(area)
					draw.Draw(dst, dst.Rect, img, dst.Rect.Min, draw.Src)
					draw.Draw(dst, hide, image.Black, image.Point{}, draw.Src)
					if b, reason := search(t, dst); reason == "" {
						checkReading(t, b, spec.Line, false)
					} else if t.Failed() {
						t.Log("character", i)
					}
				})
			}
		}
	}
}
