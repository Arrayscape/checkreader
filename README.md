# checkreader

Finds and reads blocks of content on images of checks, in pure Go with no
dependencies. It currently handles the MICR line, the E-13B characters along the
bottom: the routing, account and check numbers.

    go get github.com/Arrayscape/checkreader

```go
var a checkreader.Analyzer
a.Register(micr.New(micr.DefaultConfig()))
res, err := a.Analyze(ctx, img)
for _, b := range res.Blocks(checkreader.KindMICR) {
	r := b.Detail.(*micr.Detail).Read()
	if r.Routing.OK() && r.Account.OK() {
		fmt.Println(r.Routing.Value, r.Account.Value)
	}
	fmt.Println(r.CheckNumber) // includes the problem, if there is one
	fmt.Println(b.Bounds)      // b.Quad is the tight rotated box
}
```

No line is an empty result, not an error. A check may be upside down, which
`Geometry().UpsideDown` reports, but not sideways. `image/jpeg` ignores EXIF
rotation, so apply it first, as `internal/load` does for the commands.

### Reading

Always check `OK()` before using a field. The reader does not guess: if a
character is unclear, or a gap may hide one, `Value` has a `?` there and
`Problem` says why. A field can be `missing`, `unreadable`, `ambiguous` (it may be
a different field) or, for a routing number, fail its `checksum`.

- Values are as printed, with leading zeros and `-` for a dash.
- To match checks from one account, compare the routing number, and the account
  number without its leading zeros. The same account can be printed both ways.
- Gaps inside an account number are left out of `Value` but kept in `Text`.
- The checksum catches any single wrong digit in a routing number. Account and
  check numbers have no such protection. A thick pen stroke that closes the left
  side of a 3 makes an 8, and glare can wipe a digit out. Either can go unnoticed.
- `Reading.Doubtful()` is true if anything could not be read for certain. A check
  with no check number printed on it is not doubtful, but `CheckNumber` is missing.

## Commands

    go run ./cmd/checkblocks -overlay out.png check.jpg
    go run ./cmd/checkeval -out ~/before.json dir...
    go run ./cmd/checkeval -baseline ~/before.json dir...
    go run ./cmd/checkscore ~/before.json

`checkblocks` prints the blocks on one image as JSON. `checkeval` runs a whole
directory in parallel, lists the lines with a doubtful field, and with `-baseline`
lists what a code change affected. `checkscore` serves a local page for scoring a
report by eye; add `#doubtful` to its address to see only the lines with a doubtful
field. The output of all three contains account numbers, so keep it out of
the repository.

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

## Contributing

See `CONTRIBUTING.md`. Issues are public, so never attach a real check or paste its
numbers.

## License

BSD 2-Clause. See `LICENSE`.
