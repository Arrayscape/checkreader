// Command checkblocks prints the blocks found on a check image as JSON.
//
//	checkblocks [-overlay out.png] image
//
// It exits with status 0 whether or not a block is found, and 1 on an error.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"

	"github.com/Arrayscape/checkreader"
	"github.com/Arrayscape/checkreader/internal/load"
	"github.com/Arrayscape/checkreader/micr"
)

type block struct {
	Kind       checkreader.Kind `json:"kind"`
	Bounds     [4]int           `json:"bounds"` // left, top, right, bottom
	Quad       [4][2]float64    `json:"quad"`   // clockwise from the top left
	UpsideDown bool             `json:"upside_down"`
	Confidence float64          `json:"confidence"`
	// Characters are the closest templates, not a checked reading.
	Characters string `json:"characters,omitempty"`
}

type output struct {
	Width  int     `json:"width"`
	Height int     `json:"height"`
	Blocks []block `json:"blocks"`
}

func main() {
	overlay := flag.String("overlay", "", "write the image with its blocks outlined to this PNG `file`")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: checkblocks [-overlay out.png] image")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(flag.Arg(0), *overlay); err != nil {
		fmt.Fprintln(os.Stderr, "checkblocks:", err)
		os.Exit(1)
	}
}

func run(path, overlay string) error {
	img, err := load.File(path)
	if err != nil {
		return err
	}
	var a checkreader.Analyzer
	if err := a.Register(micr.New(micr.DefaultConfig())); err != nil {
		return err
	}
	res, err := a.Analyze(context.Background(), img)
	if err != nil {
		return err
	}
	found := res.Blocks(checkreader.KindMICR)
	out := output{Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), Blocks: []block{}}
	for _, b := range found {
		o := block{Kind: b.Kind, Confidence: b.Confidence,
			Bounds: [4]int{b.Bounds.Min.X, b.Bounds.Min.Y, b.Bounds.Max.X, b.Bounds.Max.Y}}
		for i, p := range b.Quad {
			o.Quad[i] = [2]float64{p.X, p.Y}
		}
		if d, ok := b.Detail.(*micr.Detail); ok {
			o.UpsideDown = d.Geometry().UpsideDown
			for _, c := range d.Chars {
				o.Characters += string(c.Match)
			}
		}
		out.Blocks = append(out.Blocks, o)
	}
	if overlay != "" {
		if err := drawOverlay(overlay, img, found); err != nil {
			return err
		}
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func drawOverlay(path string, img image.Image, blocks []checkreader.Block) error {
	dst := image.NewRGBA(img.Bounds())
	draw.Draw(dst, dst.Rect, img, dst.Rect.Min, draw.Src)
	red := color.RGBA{255, 0, 0, 255}
	for _, b := range blocks {
		for i, p := range b.Quad {
			q := b.Quad[(i+1)%4]
			n := math.Ceil(math.Hypot(q.X-p.X, q.Y-p.Y))
			for k := 0.0; k <= n; k++ {
				dst.SetRGBA(int(math.Floor(p.X+(q.X-p.X)*k/n)), int(math.Floor(p.Y+(q.Y-p.Y)*k/n)), red)
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, dst); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
