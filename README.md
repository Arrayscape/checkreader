# checkreader

Finds blocks of content on images of checks, in pure Go with no dependencies. It
currently finds the MICR line, the E-13B characters along the bottom.

    go get github.com/Arrayscape/checkreader

```go
var a checkreader.Analyzer
a.Register(micr.New(micr.DefaultConfig()))
res, err := a.Analyze(ctx, img)
for _, b := range res.Blocks(checkreader.KindMICR) {
	fmt.Println(b.Bounds, b.Confidence) // b.Quad is the tight rotated box
}
```

No line is an empty result, not an error. A check may be upside down, which
`Geometry().UpsideDown` reports, but not sideways. `image/jpeg` ignores EXIF
rotation, so apply it first, as `internal/load` does for the commands.

`Detail.Chars` holds the closest template for each character. It is evidence that
the line is real, not a checked reading of the account number.

## Commands

    go run ./cmd/checkblocks -overlay out.png check.jpg
    go run ./cmd/checkeval -out ~/before.json dir...
    go run ./cmd/checkeval -baseline ~/before.json dir...
    go run ./cmd/checkscore ~/before.json

`checkblocks` prints the blocks on one image as JSON. `checkeval` runs a whole
directory in parallel, and with `-baseline` lists what a code change affected.
`checkscore`
serves a local page for scoring a report by eye. Reports contain account numbers, so keep them out of the repository.

## Adding a detector

Implement `checkreader.Detector` and register it. Nothing in the core changes.

```go
type Date struct{}

func (Date) Kind() checkreader.Kind       { return "date" }
func (Date) Requires() []checkreader.Kind { return []checkreader.Kind{checkreader.KindMICR} }

func (Date) Detect(ctx context.Context, p *checkreader.Page, found checkreader.Results) ([]checkreader.Block, error) {
	g, ok := found.Geometry() // scale, skew and baseline from the MICR line
	if !ok {
		return nil, nil
	}
	_ = g.PixelsPerInch
	return nil, nil // p.Gray() and p.Layer() are shared between detectors
}
```

## Tests

    go test -race ./...
    go test ./micr -run '^$' -bench .

The design, and what is known about the font, is in `specs/MICR_DETECTOR_SPEC.md`.
