package checkreader

import (
	"errors"
	"image"
	"sync"

	"github.com/Arrayscape/checkreader/imgproc"
)

// ErrEmptyImage is returned for an image with no pixels.
var ErrEmptyImage = errors.New("checkreader: empty image")

// Page is a source image with derived images that are computed once and shared
// between detectors. Derived images start at (0, 0); add Origin to convert
// their coordinates to original ones. A Page is safe for concurrent use, and
// callers must not modify what it returns.
type Page struct {
	src    image.Image
	gray   func() *image.Gray
	two    func() *imgproc.Bitmap
	mu     sync.Mutex
	layers map[imgproc.Threshold]*Layer
}

// Layer is an ink mask and its connected components.
type Layer struct {
	Ink        *imgproc.Bitmap
	Components []imgproc.Component
	once       sync.Once
}

// NewPage wraps img, which must not change afterwards.
func NewPage(img image.Image) (*Page, error) {
	if img == nil || img.Bounds().Empty() {
		return nil, ErrEmptyImage
	}
	p := &Page{src: img, layers: make(map[imgproc.Threshold]*Layer)}
	p.gray = sync.OnceValue(func() *image.Gray { return imgproc.ToGray(img) })
	p.two = sync.OnceValue(func() *imgproc.Bitmap { return imgproc.TwoLevel(p.gray()) })
	return p, nil
}

// Source returns the original image.
func (p *Page) Source() image.Image { return p.src }

// Origin is the original coordinate of the derived images' (0, 0).
func (p *Page) Origin() image.Point { return p.src.Bounds().Min }

// Gray returns the page as 8-bit gray at full resolution.
func (p *Page) Gray() *image.Gray { return p.gray() }

// Bitonal reports whether the page has at most two gray levels. Every
// threshold then gives the same Layer.
func (p *Page) Bitonal() bool { return p.two() != nil }

// Layer returns the ink found with threshold t.
func (p *Page) Layer(t imgproc.Threshold) *Layer {
	if p.Bitonal() {
		t = imgproc.Threshold{}
	}
	p.mu.Lock()
	l := p.layers[t]
	if l == nil {
		l = new(Layer)
		p.layers[t] = l
	}
	p.mu.Unlock()
	l.once.Do(func() {
		if l.Ink = p.two(); l.Ink == nil {
			l.Ink = t.Apply(p.gray())
		}
		l.Components = imgproc.Components(l.Ink)
	})
	return l
}
