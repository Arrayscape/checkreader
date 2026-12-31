package checkreader

import (
	"context"
	"errors"
	"image"
	"slices"
	"sync"
	"testing"

	"github.com/Arrayscape/checkreader/imgproc"
)

type fake struct {
	kind Kind
	reqs []Kind
	log  *[]Kind
	out  []Block
}

func (f fake) Kind() Kind       { return f.kind }
func (f fake) Requires() []Kind { return f.reqs }
func (f fake) Detect(_ context.Context, _ *Page, _ Results) ([]Block, error) {
	*f.log = append(*f.log, f.kind)
	return f.out, nil
}

type geo struct{}

func (geo) Geometry() Geometry { return Geometry{PixelsPerInch: 200} }

func TestAnalyzerOrderAndGeometry(t *testing.T) {
	var log []Kind
	var a Analyzer
	for _, d := range []Detector{
		fake{kind: "date", reqs: []Kind{"micr", "missing"}, log: &log},
		fake{kind: "micr", log: &log, out: []Block{{Kind: "micr", Detail: geo{}}}},
		fake{kind: "payee", reqs: []Kind{"date"}, log: &log},
	} {
		if err := a.Register(d); err != nil {
			t.Fatal(err)
		}
	}
	if a.Register(fake{kind: "date", log: &log}) == nil {
		t.Error("duplicate kind accepted")
	}
	res, err := a.Analyze(context.Background(), image.NewGray(image.Rect(0, 0, 4, 4)))
	if err != nil {
		t.Fatal(err)
	}
	if want := []Kind{"micr", "date", "payee"}; !slices.Equal(log, want) {
		t.Errorf("ran %v, want %v", log, want)
	}
	if g, ok := res.Geometry(); !ok || g.PixelsPerInch != 200 {
		t.Errorf("geometry is %v, %v", g, ok)
	}
	if len(res.Blocks("micr")) != 1 || res.Blocks("date") != nil {
		t.Error("wrong blocks")
	}
}

func TestAnalyzerErrors(t *testing.T) {
	var log []Kind
	var a Analyzer
	a.Register(fake{kind: "a", reqs: []Kind{"b"}, log: &log})
	a.Register(fake{kind: "b", reqs: []Kind{"a"}, log: &log})
	if _, err := a.Analyze(context.Background(), image.NewGray(image.Rect(0, 0, 1, 1))); err == nil {
		t.Error("cycle accepted")
	}
	var b Analyzer
	b.Register(fake{kind: "a", log: &log})
	if _, err := b.Analyze(context.Background(), image.NewGray(image.Rectangle{})); !errors.Is(err, ErrEmptyImage) {
		t.Errorf("empty image gave %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := b.Analyze(ctx, image.NewGray(image.Rect(0, 0, 1, 1))); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled context gave %v", err)
	}
}

func TestPageLayerIsShared(t *testing.T) {
	img := image.NewGray(image.Rect(10, 20, 60, 50))
	for i := range img.Pix {
		img.Pix[i] = uint8(150 + i%7)
	}
	p, err := NewPage(img)
	if err != nil {
		t.Fatal(err)
	}
	if p.Origin() != (image.Point{X: 10, Y: 20}) || p.Bitonal() {
		t.Errorf("origin %v, bitonal %v", p.Origin(), p.Bitonal())
	}
	th := imgproc.Threshold{Window: 9, K: .1}
	got := make([]*Layer, 8)
	var wg sync.WaitGroup
	for i := range got {
		wg.Go(func() { got[i] = p.Layer(th) })
	}
	wg.Wait()
	for _, l := range got {
		if l != got[0] || l.Ink == nil {
			t.Fatal("layer computed more than once or not at all")
		}
	}
}
