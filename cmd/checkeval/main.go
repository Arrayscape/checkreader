// Command checkeval runs the MICR detector over many images in parallel and
// writes a JSON report.
//
//	checkeval [-out report.json] [-baseline old.json] path...
//
// Each path is a JPEG or PNG file, or a directory of them. With -baseline it
// lists the images whose result changed, and exits with status 3 if any did.
// Reports contain account numbers, so keep them out of the repository.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Arrayscape/checkreader"
	"github.com/Arrayscape/checkreader/internal/load"
	"github.com/Arrayscape/checkreader/internal/report"
	"github.com/Arrayscape/checkreader/micr"
)

func main() {
	out := flag.String("out", "", "write the report to this `file`")
	baseline := flag.String("baseline", "", "compare with an earlier report `file`")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: checkeval [-out report.json] [-baseline old.json] path...")
		os.Exit(2)
	}
	changed, err := run(flag.Args(), *out, *baseline)
	if err != nil {
		fmt.Fprintln(os.Stderr, "checkeval:", err)
		os.Exit(1)
	}
	if changed > 0 {
		os.Exit(3)
	}
}

func run(args []string, out, baseline string) (changed int, err error) {
	var old []report.Result
	if baseline != "" { // read first, in case out is the same file
		if old, err = report.Read(baseline); err != nil {
			return 0, err
		}
	}
	files, err := list(args)
	if err != nil {
		return 0, err
	}
	res := evaluate(files)
	summarize(res)
	if out != "" {
		if err := report.Write(out, res); err != nil {
			return 0, err
		}
	}
	if baseline != "" {
		changed = compare(old, res)
	}
	return changed, nil
}

func list(args []string) ([]string, error) {
	var files []string
	for _, a := range args {
		// Reports are compared by path, so it must not depend on where the
		// command was run.
		a, err := filepath.Abs(a)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(a)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			files = append(files, a)
			continue
		}
		entries, err := os.ReadDir(a)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			switch strings.ToLower(filepath.Ext(e.Name())) {
			case ".jpg", ".jpeg", ".png":
				files = append(files, filepath.Join(a, e.Name()))
			}
		}
	}
	return files, nil
}

func evaluate(files []string) []report.Result {
	res := make([]report.Result, len(files))
	next := make(chan int)
	d := micr.New(micr.DefaultConfig())
	var wg sync.WaitGroup
	for range max(1, runtime.NumCPU()-2) {
		wg.Go(func() {
			for i := range next {
				res[i] = one(d, files[i])
			}
		})
	}
	for i := range files {
		next <- i
	}
	close(next)
	wg.Wait()
	return res
}

func one(d *micr.Detector, file string) report.Result {
	r := report.Result{File: file}
	img, err := load.File(file)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	start := time.Now()
	p, err := checkreader.NewPage(img)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	b, reason, err := d.Search(context.Background(), p)
	r.Millis = time.Since(start).Milliseconds()
	if err != nil {
		r.Error = err.Error()
		return r
	}
	if r.Reason = reason; reason != "" {
		return r
	}
	r.Bounds, r.Quad, r.Confidence = b.Bounds, b.Quad, b.Confidence
	detail := b.Detail.(*micr.Detail)
	r.UpsideDown = detail.Geometry().UpsideDown
	for _, c := range detail.Chars {
		r.Characters += string(c.Match)
	}
	r.RoutingOK = routingOK(r.Characters)
	return r
}

// routingOK reports whether nine digits between two transit symbols pass the
// ABA checksum. The detector does not use it, so it is independent evidence.
func routingOK(s string) bool {
	parts := strings.Split(s, "A")
	for i := 1; i < len(parts)-1; i++ {
		if d := parts[i]; len(d) == 9 && strings.Trim(d, "0123456789") == "" {
			sum := 0
			for j, w := range [...]int{3, 7, 1, 3, 7, 1, 3, 7, 1} {
				sum += w * int(d[j]-'0')
			}
			return sum%10 == 0
		}
	}
	return false
}

func summarize(res []report.Result) {
	counts := map[string]int{}
	var ms []int64
	for _, r := range res {
		switch {
		case r.Error != "":
			counts["error"]++
			fmt.Println("error:", r.File+":", r.Error)
			continue
		case r.Reason != "":
			counts["none: "+r.Reason]++
		default:
			counts["line found"]++
			if r.UpsideDown {
				counts["line found, upside down"]++
				fmt.Println("upside down:", r.File)
			}
			if !r.RoutingOK {
				counts["line found, bad routing checksum"]++
				fmt.Println("bad routing checksum:", r.File, r.Characters)
			}
		}
		ms = append(ms, r.Millis)
	}
	fmt.Println(len(res), "images")
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		fmt.Printf("%6d %s\n", counts[k], k)
	}
	if len(ms) > 0 {
		slices.Sort(ms)
		fmt.Printf("time per image: median %d ms, 95th percentile %d ms\n", ms[len(ms)/2], ms[len(ms)*95/100])
	}
}

func compare(old, res []report.Result) (changed int) {
	before := make(map[string]report.Result, len(old))
	for _, r := range old {
		before[r.File] = r
	}
	missing := 0
	for _, r := range res {
		o, ok := before[r.File]
		if !ok {
			missing++
			continue
		}
		if o.Bounds == r.Bounds && o.Characters == r.Characters && (o.Error == "") == (r.Error == "") {
			continue
		}
		changed++
		fmt.Printf("changed: %s\n  was %v %s%s\n  now %v %s%s\n", r.File, o.Bounds, o.Characters, o.Reason, r.Bounds, r.Characters, r.Reason)
	}
	fmt.Printf("%d of %d changed from baseline\n", changed, len(res)-missing)
	if missing > 0 {
		fmt.Println(missing, "images are not in the baseline and were not compared")
	}
	return changed
}
