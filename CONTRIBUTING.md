# Contributing

Bug reports, fixes and new detectors are welcome.

## Never post a real check

Everything here is public, and the numbers along the bottom of a check are enough to
take money from the account. Do not put any of these in an issue, a pull request or a
commit, even for an old check or a closed account:

- an image of a real check, or of its whole MICR line, even with the name covered
- a real account number
- output from `checkblocks`, `checkeval` or `checkscore` on real checks

If you post one by mistake, say so there and we will delete it. Editing is not enough,
because GitHub keeps the earlier text and the uploaded image.

## Reporting a misread check

Show the problem without showing the check. Either:

- draw a check that fails the same way with the `synth` package, which can add blur,
  noise, tilt, shadows, folds and pen strokes, or
- attach a screenshot of only the one or two characters that were misread, at full size.

Then say what they are and what they were read as, for example "the third digit of the
account number is a 6, but was read as an 8".

This is a complete example to start from. Change `Spec` until it fails:

```go
package main

import (
	"context"
	"fmt"

	"github.com/Arrayscape/checkreader"
	"github.com/Arrayscape/checkreader/micr"
	"github.com/Arrayscape/checkreader/synth"
)

func main() {
	spec := synth.Default()
	spec.Line = "C001234C A021000021A 123456789C" // A is transit, C is on-us
	spec.Angle = 3
	spec.Blur = 1.5
	img, _ := synth.Draw(spec)

	var a checkreader.Analyzer
	a.Register(micr.New(micr.DefaultConfig()))
	res, err := a.Analyze(context.Background(), img)
	if err != nil {
		panic(err)
	}
	for _, b := range res.Blocks(checkreader.KindMICR) {
		r := b.Detail.(*micr.Detail).Read()
		fmt.Println(r.Text, r.Routing, r.Account, r.CheckNumber)
	}
}
```

## Changing the code

    gofmt -l .
    go vet ./...
    go test ./...
    go test -race ./...

Every pull request runs these. Some things to know first:

- Use only the standard library, and no cgo.
- Add a test that fails without your change. Use `synth` and made-up numbers.
  `021000021` is a published routing number, and is fine to use.
- Never guess. A wrong number is worse than one marked as unclear. But a digit that a
  person can plainly read should be read, so fix the cause of a doubt and not its cutoff.
- Read images at full resolution. Do not resize or normalize them.
- Synthetic checks are cleaner than real ones. A change to `micr` is also tried on a
  private set of real checks before it is merged.

For a new detector, see "Adding a detector" in the README. For a large change, open an
issue first. The design is in `specs/MICR_DETECTOR_SPEC.md`.

Contributions are under the same BSD 2-Clause license as the project.
