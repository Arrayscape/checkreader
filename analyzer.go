package checkreader

import (
	"context"
	"fmt"
	"image"
)

// Analyzer runs a set of detectors over an image.
type Analyzer struct {
	detectors []Detector
	byKind    map[Kind]Detector
}

// Register adds a detector. Only one detector per kind is allowed.
func (a *Analyzer) Register(d Detector) error {
	if _, dup := a.byKind[d.Kind()]; dup {
		return fmt.Errorf("checkreader: detector for %q already registered", d.Kind())
	}
	if a.byKind == nil {
		a.byKind = make(map[Kind]Detector)
	}
	a.byKind[d.Kind()] = d
	a.detectors = append(a.detectors, d)
	return nil
}

// Analyze runs every detector, each after the ones it requires.
func (a *Analyzer) Analyze(ctx context.Context, img image.Image) (Results, error) {
	var found Results
	order, err := a.order()
	if err != nil {
		return found, err
	}
	p, err := NewPage(img)
	if err != nil {
		return found, err
	}
	for _, d := range order {
		if err := ctx.Err(); err != nil {
			return found, err
		}
		blocks, err := d.Detect(ctx, p, found)
		if err != nil {
			return found, fmt.Errorf("checkreader: detect %q: %w", d.Kind(), err)
		}
		found.add(d.Kind(), blocks)
	}
	return found, nil
}

// order sorts detectors so that requirements come first, otherwise keeping
// registration order. Requirements with no registered detector are ignored.
func (a *Analyzer) order() ([]Detector, error) {
	const (
		visiting = 1
		done     = 2
	)
	state := make(map[Kind]int)
	order := make([]Detector, 0, len(a.detectors))
	var visit func(d Detector) error
	visit = func(d Detector) error {
		switch state[d.Kind()] {
		case done:
			return nil
		case visiting:
			return fmt.Errorf("checkreader: detector %q requires itself through a cycle", d.Kind())
		}
		state[d.Kind()] = visiting
		for _, k := range d.Requires() {
			if dep, ok := a.byKind[k]; ok {
				if err := visit(dep); err != nil {
					return err
				}
			}
		}
		state[d.Kind()] = done
		order = append(order, d)
		return nil
	}
	for _, d := range a.detectors {
		if err := visit(d); err != nil {
			return nil, err
		}
	}
	return order, nil
}
