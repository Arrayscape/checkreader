// Package checkreader finds blocks of content, such as the MICR line, in images
// of checks. Images may be upside down but not sideways.
package checkreader

import (
	"image"
	"math"
)

// Kind names a type of block.
type Kind string

// KindMICR is the E-13B magnetic ink line along the bottom of a check.
const KindMICR Kind = "micr_e13b"

// Point is a position in original image coordinates. Pixel (x, y) covers the
// area from (x, y) to (x+1, y+1).
type Point struct{ X, Y float64 }

// Quad is a rotated box, clockwise from the top left of its text. On an upside
// down check that corner is at the bottom right of the image.
type Quad [4]Point

// Bounds returns the smallest pixel rectangle that contains q.
func (q Quad) Bounds() image.Rectangle {
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, p := range q {
		minX, maxX = min(minX, p.X), max(maxX, p.X)
		minY, maxY = min(minY, p.Y), max(maxY, p.Y)
	}
	return image.Rect(int(math.Floor(minX)), int(math.Floor(minY)),
		int(math.Ceil(maxX)), int(math.Ceil(maxY)))
}

// Block is one detected region.
type Block struct {
	Kind       Kind
	Bounds     image.Rectangle // original image coordinates, half-open
	Quad       Quad            // tight rotated box
	Confidence float64         // 0..1
	Detail     any             // detector-specific
}

// Geometry is the physical scale and orientation of a check, for detectors
// that predict where other blocks should be.
type Geometry struct {
	PixelsPerInch float64
	UpsideDown    bool     // the check is turned by 180 degrees
	SkewDegrees   float64  // on top of that; positive turns the text clockwise
	Baseline      [2]Point // start and end of the MICR baseline, in reading order
}

// GeometrySource is implemented by a Block's Detail when the block reveals the
// check's geometry.
type GeometrySource interface {
	Geometry() Geometry
}

// Results holds the blocks found so far.
type Results struct {
	blocks   map[Kind][]Block
	geometry *Geometry
}

// Blocks returns the blocks of kind k, or nil if there are none.
func (r Results) Blocks(k Kind) []Block { return r.blocks[k] }

// Geometry returns the check's geometry, if a detector has established it.
func (r Results) Geometry() (Geometry, bool) {
	if r.geometry == nil {
		return Geometry{}, false
	}
	return *r.geometry, true
}

func (r *Results) add(k Kind, blocks []Block) {
	if len(blocks) == 0 {
		return
	}
	if r.blocks == nil {
		r.blocks = make(map[Kind][]Block)
	}
	r.blocks[k] = append(r.blocks[k], blocks...)
	for _, b := range blocks {
		if g, ok := b.Detail.(GeometrySource); ok && r.geometry == nil {
			geo := g.Geometry()
			r.geometry = &geo
		}
	}
}
