# Check block detection in pure Go: implementation spec

Goal: given a check image, return the bounding box of the MICR E-13B line. Build it so that detectors for other blocks (date, payee, amounts, signature and so on), and readers for their contents, can be added without reworking the core.

Status, 2026-12-30: the MICR detector, synthetic tests, `checkblocks`, `checkeval` and `checkscore` are built. `checkscore`, a page for scoring results by eye, replaces the `checklabel` page described in section 8.

Result: the user scored all 1,594 local images by eye and marked every one correct: 871 lines found and 723 images with no line. Box edges were judged by eye, not measured. About 70% of these images were used for tuning. On the other 457, before upside-down support was added, the detector found 259 of 260 lines with no wrong boxes, and the one miss was an upside-down check. All of the images have now been viewed, so a future accuracy test needs new ones.

Current constants are in `micr.DefaultConfig`. Numbers marked *(start)* below are the original guesses.

## 1. Data rule: the agent may view the check images

The user has approved bringing real check images, crops, overlays and recognized text into Claude Code sessions, knowing that this sends them to the model API. The checks have already been deposited. The agent should run the tools on real images and look at the results itself, not work from metrics alone.

Limits that still apply:

- Do not commit real images, crops, overlays or evaluation output, or copy them into the repo. Keep them in a directory outside it.
- Do not send them to any other service, or include them in published pages, issues or pull requests.
- Committed tests and documentation use synthetic checks only.

## 2. Inputs and assumptions

What the local images look like, from viewing 76 of them:

- **Mercury:** 718 pairs of JPEGs, apparently the front and back of one check. Color phone photos and clean scans. Digits are mostly 18 to 20 px tall, about 46 px in close-ups. Many photos show a lot of desk around the check. The folder also holds PDFs (ignored) and a few receipts.
- **Chase:** 150 two-color paletted PNGs, about 2,580 px wide, digits about 36 px tall, with ragged and smeared characters.

| Question | Working answer |
|---|---|
| Dependencies | Standard library only. There are no TIFF or HEIC files |
| Do ground-truth MICR boxes exist? | No. Build the labeling step in section 8 |
| Which countries? | US in every image viewed. A routing number field between two transit symbols is required, which Canadian checks also have |
| How many MICR lines per image? | At most one. Backs, receipts and other documents have none |
| E-13B digits without MICR symbols, as printed on the back of some checks | Not a MICR line. Return "not found" |
| What must the box include? | All ink from the first to the last MICR character, including symbols, with no padding |
| Which is worse: a miss or a wrong box? | A wrong box. Return "not found" rather than guess |

## 3. What makes E-13B detectable

Dimensions are checked against the free AusPayNet *MICR Technical Specifications* v3.3.2 (https://www.auspaynet.com.au/sites/default/files/2017-10/MICR%20Technical%20Specifications.pdf). Its Table 1 and Appendix 1 give dimensioned drawings of all 14 characters.

- Character height is 0.117 in. Character pitch is 0.125 in, measured **right edge to right edge**, with a tolerance of 0.010 in. Pitch / height is therefore about **1.07** at any resolution. This is the strongest single cue.
- Digit widths vary (roughly 0.45 to 0.8 of the height), so left edges and centers are *not* evenly spaced. Use right edges.
- Shapes sit on a grid of 0.013 in units: 9 units tall, up to 7 wide.
- There are 14 characters: ten digits and four symbols (transit, amount, on-us, dash). **Each symbol is three separate pieces of ink**, each shorter than a digit. A simple height filter drops them, and they are the first or last character of nearly every line. On poor bitonal images the pieces also fuse together, so do not count on finding three.
- The bottoms of the characters are ideally 0.24 in above the check's bottom edge. The 1/4 in print band starts at 3/16 in, inside a 5/8 in band that should have no other magnetic print. Signatures and background art still intrude.
- The bottoms of adjacent characters may differ by up to 0.030 in, about 26% of the character height. The dash and on-us symbols are shorter and are centered vertically.
- Character size as a share of the image says little, because the amount of background varies so much.
- In US and Canadian formats, there are nine character positions between the two transit symbols.
- Fields may be separated by long gaps, and may be printed in different passes. **Do not assume one pitch grid holds across the whole line.** Measure pitch within a run of characters.

## 4. Layout

```
go.mod
block.go         Kind, Block, Quad, Results
detector.go      Detector interface
analyzer.go      registration, dependency order, running
page.go          Page: source image and lazily cached derived images
imgproc/         gray, resize, integral image, threshold, components
micr/            E-13B detector: candidates, lines, grow, score, templates
synth/           synthetic check generator
cmd/checkblocks  one image in, JSON (and optional overlay) out
cmd/checkeval    batch evaluation, writes report.json
cmd/checkscore   local page for scoring results by eye
```

Import direction: `micr` imports the root package, never the reverse.

```go
type Kind string

const KindMICR Kind = "micr_e13b"

type Block struct {
    Kind       Kind
    Bounds     image.Rectangle // original image coordinates, half-open
    Quad       [4]Point        // tight rotated box, clockwise from top left
    Confidence float64         // 0..1
    Detail     any             // detector-specific, e.g. *micr.Detail
}

type Detector interface {
    Kind() Kind
    Requires() []Kind // blocks this detector wants found first
    Detect(ctx context.Context, p *Page, found Results) ([]Block, error)
}

// There is no Reader interface. A detector puts what a reader needs in Detail,
// and Detail has a Read method, as in micr.Detail.Read.
```

- "Not found" is an empty result, not an error. An error means the input was unusable.
- A missing prerequisite is not fatal. The dependent detector runs and sees that it is absent.
- `Page` caches derived images behind `sync.Once`, so later detectors reuse them. It must be safe for concurrent use.
- `micr.Detail` holds per-character boxes, character height, pitch, skew angle and a rejection/score breakdown.

**Why MICR comes first:** its character height gives the physical scale (`pixels per inch = height / 0.117`), and its baseline gives the skew and bottom of the check. Later detectors can use both to predict where the other blocks should be. Put them in a small `Geometry` type in the root package (pixels per inch, skew, baseline), so other detectors do not have to import `micr`. Averaging the pitch over a long run gives a better scale than character height does.

## 5. Detection pipeline

**5.1 Load.** Convert to 8-bit gray at the full resolution provided. **Do not resize.** Image size says nothing about character size, and many characters are already small, with strokes only about 2 px wide.

**5.2 Threshold.** Use a local adaptive threshold (Sauvola, or local mean minus a constant) on integral images. Character height is unknown at this point, so run a small set of window sizes, for example 31 and 91 px *(start)*, and let the later stages pick the best line. A global threshold will fail on shadows, colored backgrounds and dark surfaces. Skip this step for bitonal input. If no line is found, retry with a more sensitive setting before giving up.

**5.3 Components.** Run-based union-find, 8-connected. Record box, area and fill ratio. Keep the small ones; symbols need them.

**5.4 Digit candidates.** Keep components with:
- height 10 to 120 px *(start)*, never relative to the image size
- width / height 0.3 to 1.0 *(start)*
- a fill ratio that rules out solid blocks and hairlines

**5.5 Line hypotheses.** This is the core step.
1. Pair neighboring candidates with heights within 15% *(start)*, bottoms within 30% of the height *(start)*, and a right-edge distance near `k x 1.07 x height` for small whole `k`.
2. From each good pair or triple, fit top and bottom lines allowing slight skew (up to about 8 degrees, *start*). Collect the candidates that agree.
3. Refit robustly and drop outliers. Remove duplicate hypotheses.
4. Require at least 6 full-height characters *(start)*.

**5.6 Grow to the full line.** Within the band set by the fitted top and bottom lines:
1. Walk outward one character cell at a time, using the known height and pitch. Match each cell's ink against the templates directly. Do not depend on how many components it splits into, because symbol pieces can fuse and digits can break.
2. Recover digits that were faint, broken or touched by a pen stroke in the same way. Use only ink inside the line's band.
3. Across a gap, or past ink that fits no cell, continue only if a run beyond it independently matches the height, baseline and pitch.
4. Otherwise stop. This keeps check edges, signatures and surface texture out of the box.

**5.7 Verify the font.** Sample each character cell on the 0.013 in design grid, scaled by the fitted line height and anchored on the right edge, then correlate it with 14 templates. Do not stretch each character to a fixed size, because its width is a useful cue. The mean best-match score separates E-13B from other evenly spaced print. Draw the templates from the AusPayNet drawings (section 3) and compare them with real MICR lines. Do not extract them from a third-party font or dataset without checking its license.

**5.8 Score.** Combine, with weights kept in one config struct:

| Feature | Role |
|---|---|
| Template match | strong |
| Pitch regularity within runs, using right edges | strong |
| Pitch / height near 1.07 | strong |
| Number of characters | medium |
| Height and baseline consistency | medium |
| At least two MICR symbols matched clearly | **required** |
| Two transit symbols with nine positions between them (ten pitches apart). Without this, lines read upside down and print on speckled surfaces were accepted | **required** |
| Clear space above and below | weak |
| Vertical position | weak: prefer lower, using a soft curve |

Return the best line above the confidence threshold, otherwise nothing. **Do not pick "the lowest text-like line"**, because there may be surface, edges or other print below the check. Do not hard-crop to the bottom of the image either; use position as a preference only.

**5.9 Output.** Take the union of character ink, clipped to each character's cell so that a touching signature cannot stretch the box, then clamp to the image. Callers add their own padding.

No training is needed for this version. Tuning means fitting the constants and weights above. If template matching becomes the limiting factor, the next step is a small character classifier trained locally, with weights embedded and inference written in Go.

## 6. Go pitfalls

- `image/jpeg` ignores EXIF orientation, so phone photos may load sideways. Browsers do apply it, so labels and detections could disagree. Use one shared loader for all three commands, and state in the docs that the library does not handle sideways images.
- `img.Bounds().Min` is not always (0,0), for example after `SubImage`. Test this.
- Use `uint64` for squared integral images. At full resolution these are large (about 100 MB for 12 MP), so prefer rolling column sums.
- Add fast paths for `*image.YCbCr`, `*image.Gray`, `*image.RGBA`, `*image.NRGBA` and `*image.Paletted` (the Chase images). Calling `At()` per pixel is slow on phone photos.
- Composite transparent PNGs onto white.
- Check `ctx` between stages. Make output deterministic by never depending on map order.

## 7. Synthetic tests (committed)

Generate checks in Go with known boxes, using the templates from 5.7. Fix the random seeds. Cover:

- personal and business sizes, filling 30% to 100% of the frame
- rotation within +/-5 degrees, mild perspective, slight paper curl
- blur, noise, JPEG artifacts, shadow gradients, low contrast, bitonal
- wood grain, speckled stone and dark surfaces below the check
- a dark check edge, and a solid colored band directly under the line
- a signature crossing the line, and a fold through it
- long gaps between fields, and lines that do and do not start or end with a symbol
- symbols with fused pieces, and ragged bitonal characters
- **negatives:** no MICR line, or evenly spaced print in another font near the bottom, or E-13B digits with no symbols. These must return "not found"

Synthetic checks share the detector's own templates, so passing them proves the logic works. It does not predict accuracy on real checks.

Also add unit tests for `imgproc`, a fuzz test for tiny and odd-sized images (no panics), and a benchmark at 12 MP.

## 8. Evaluation on real images

The agent runs `checkeval`, then views overlays of the failures and a sample of the passes. Overlays and `report.json` are written outside the repo.

**Labels.** `checklabel` serves a page on `127.0.0.1` only. It shows each image with the proposed box, and the user accepts, corrects, or marks "no MICR line". Labels are saved outside the repo. Label the held-back images without showing a proposal, since accepting proposals biases labels toward the detector.

**Split.** Tune on about 70% and hold back 30%. Split by payer, keep each front with its back, and put the 76 images already viewed in the tuning set. Look at held-back images and results only at milestones, so that tuning does not fit them.

**Metrics in `report.json`:**

- **Coverage:** share of the true line's length inside the detected box, measured along the line. This matters most, because a clipped character is lost to a later reader. Do not measure it by area: one clipped pixel row on a 20 px line is already 5%.
- **Edge error:** distance for each of the four sides, in units of character height.
- **Wrong box** and **missed** counts, reported separately. A box is wrong if the image has no MICR line, or if it covers less than half of the true line's length.
- All of these use `Quad`, so that tilted lines are measured fairly.
- IoU, as a secondary figure only. On a box this thin, an error of a few pixels moves it a lot.
- Reason code for each failure (`no_candidates`, `no_line`, `low_template_score`, `clipped_left` and so on), plus the score breakdown. Use these to group failures and choose which overlays to view.
- Median and 95th percentile time.

Proposed targets, to agree with the user: at least 98% of fronts with coverage of 0.98 or more and every edge within half a character height; wrong boxes under 1% across fronts and backs. The held-back set is about 260 fronts and 215 backs, which is too few to show a much lower rate.

## 8a. Reading the line

`micr.Detail.Read` splits the line into routing, account and check numbers. A wrong value is worse than none, so anything doubtful is marked rather than guessed.

- **Gray pixels, not ink:** characters are read from the gray pixels at full resolution. The ink mask is for finding the line, since it loses the edges of strokes.
- **Style:** a character may be narrow (a check photographed at an angle) or lean (paper that skewed in a scanner), so the template stretches and leans, never the image. Each character gets its own style, but within a small reach of its neighbors' median. One style for the whole line is too stiff, because the lean changes along it. No limit is too loose, because an 8 can then lean until it passes for a 6.
- **Clear character:** it must fit well (`ClearScore`) and be clearly nothing else (`ClearDigit`). That is measured as a share of the difference a perfect image would show, since some characters are much more alike than others: a 1 and a 3 differ little, a 0 and a 3 a lot. A dash needs more (`ClearDash`), because a digit with a line through it resembles one.
- **Crossed by a pen:** a pen adds ink but removes none. A digit that is less clear, or that was not recognized at all, is still read if its own ink is all there (`MaxLack`) while every other character needs ink that is missing (`LackMargin`).
- **Ragged 8:** only an 8 encloses paper in two places. A less clear 8 is accepted if it does, or if it would but for a narrow break in the middle bar.
- **Missing character:** ink in a gap, or just past a digit at either end of the line, may be a character that was passed over. A pen stroke that comes from above or below the line does not count, unless it has at least half of the ink of some digit (`GapCover`). Loose ink inside the line does, since it may be what is left of a digit.
- **Missing symbol:** a field without its closing symbol may be cut short.
- **Check number:** taken from before the routing number (business checks), otherwise from after the last on-us symbol (personal checks). A trailing number of one or two digits is ambiguous, as it is more likely a transaction code.
- A pen stroke that crosses a character can still turn it into another one that looks genuine.

Results on the local images, 2026-12-31:

| Check | Result |
|---|---|
| Lines with every field read | 871 of 871. One of them has no check number printed, which is reported as missing but is not doubtful |
| Check numbers against Mercury's own records | 719 exact, 0 in doubt, 0 wrong, 2 with nothing recorded |
| Check numbers against Chase file names | 148 match, 0 in doubt, 2 mistyped file names |
| Routing number checksums | 871 valid |
| Account numbers | No records to compare with. 165 of 348 printed account numbers appear on more than one check. No two at the same bank differ by a single digit, except by a leading zero. Three accounts are printed both with and without leading zeros (one, two or four of them), so the user decided that matching ignores leading zeros |

These cutoffs were chosen with the same images, so new checks will sometimes be in doubt.

The real lines were also damaged on purpose. Pen strokes, thick pen strokes, glare, missing flakes of ink and strong vertical blur, on every line, gave 6 wrong values that were not marked as doubtful in about 4,200 damaged lines. Shrinking, noise, fading, blur, heavy JPEG compression and cut-off edges, on every second line, gave none.

## 9. Build order

1. Types, `Page`, `imgproc`, with unit tests.
2. Templates and a basic synthetic generator. Compare the templates with real MICR lines.
3. `checklabel`, so the user can start labeling before the detector exists.
4. Pipeline 5.1 to 5.6. Run it on tuning images and view overlays from the start.
5. `checkeval`, template check, scoring and negatives, including check backs.
6. Tune from `report.json` and from overlays of the tuning images.
7. Hard synthetic cases, benchmark, `checkblocks` CLI.
8. Held-back evaluation.
9. README with usage and an example of adding a second detector.

Done means: `go vet` and `go test -race ./...` pass, the build works with `CGO_ENABLED=0`, a dummy second detector registers without core changes, and the agreed targets are met on the held-back set.

## 10. Out of scope for now

Other blocks, CMC-7, sideways checks, and full perspective correction.
