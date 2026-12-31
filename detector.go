package checkreader

import "context"

// Detector finds blocks of one kind.
type Detector interface {
	Kind() Kind
	// Requires lists the kinds this detector wants found first. A required
	// kind may still be absent from found.
	Requires() []Kind
	// Detect returns the blocks it finds, in original image coordinates.
	// Finding nothing is an empty result, not an error.
	Detect(ctx context.Context, p *Page, found Results) ([]Block, error)
}
