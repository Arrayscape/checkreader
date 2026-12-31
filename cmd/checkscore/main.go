// Command checkscore serves a page for scoring a checkeval report by eye.
//
//	checkscore [-scores scores.json] [-addr 127.0.0.1:8377] report.json
//
// Scores are saved after every change, by default next to the report.
package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/Arrayscape/checkreader"
	"github.com/Arrayscape/checkreader/internal/load"
	"github.com/Arrayscape/checkreader/internal/report"
)

//go:embed page.html
var page []byte

// score is the user's verdict on one result. It keeps the box it was given for,
// so that it stops applying if the detector's answer changes.
type score struct {
	Verdict string          `json:"verdict"`
	Bounds  image.Rectangle `json:"bounds"`
}

var verdicts = map[bool][]string{
	true:  {"correct", "clipped", "too_big", "wrong_place"}, // a line was found
	false: {"correct", "missed"},
}

type server struct {
	results []report.Result
	path    string
	mu      sync.Mutex
	scores  map[string]score // by image path
}

func main() {
	scores := flag.String("scores", "", "save scores to this `file` (default scores.json next to the report)")
	addr := flag.String("addr", "127.0.0.1:8377", "listen on this `address`")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: checkscore [-scores scores.json] [-addr host:port] report.json")
		os.Exit(2)
	}
	if *scores == "" {
		*scores = filepath.Join(filepath.Dir(flag.Arg(0)), "scores.json")
	}
	if err := run(flag.Arg(0), *scores, *addr); err != nil {
		fmt.Fprintln(os.Stderr, "checkscore:", err)
		os.Exit(1)
	}
}

func run(reportPath, scoresPath, addr string) error {
	s, err := newServer(reportPath, scoresPath)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	fmt.Printf("Scoring %d images at http://%s\nScores are saved in %s\n", len(s.results), l.Addr(), scoresPath)
	return http.Serve(l, s.handler())
}

func newServer(reportPath, scoresPath string) (*server, error) {
	res, err := report.Read(reportPath)
	if err != nil {
		return nil, err
	}
	s := &server{results: res, path: scoresPath, scores: map[string]score{}}
	data, err := os.ReadFile(scoresPath)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &s.scores); err != nil {
		return nil, fmt.Errorf("%s: %w", scoresPath, err) // never overwrite a file we cannot read
	}
	return s, nil
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
	})
	mux.HandleFunc("GET /items", s.items)
	mux.HandleFunc("POST /score", s.score)
	mux.HandleFunc("GET /image/{i}", s.withResult(func(w http.ResponseWriter, r *http.Request, res report.Result) {
		http.ServeFile(w, r, res.File)
	}))
	mux.HandleFunc("GET /thumb/{i}", s.withResult(func(w http.ResponseWriter, r *http.Request, res report.Result) {
		s.picture(w, res, image.Rectangle{}, 640)
	}))
	mux.HandleFunc("GET /crop/{i}", s.withResult(func(w http.ResponseWriter, r *http.Request, res report.Result) {
		s.picture(w, res, cropOf(res), 2400)
	}))
	// Only answer requests made to this machine by name, so that another site
	// cannot reach the images by pointing its own domain here.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *server) withResult(f func(http.ResponseWriter, *http.Request, report.Result)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		i, err := strconv.Atoi(r.PathValue("i"))
		if err != nil || i < 0 || i >= len(s.results) {
			http.NotFound(w, r)
			return
		}
		f(w, r, s.results[i])
	}
}

// cropOf is the area shown around a line. It is wide enough that a character
// cut off at either end can be seen.
func cropOf(r report.Result) image.Rectangle {
	h := r.Bounds.Dy()
	return image.Rect(r.Bounds.Min.X-4*h, r.Bounds.Min.Y-h, r.Bounds.Max.X+4*h, r.Bounds.Max.Y+h)
}

type item struct {
	File       string           `json:"file"`
	Found      bool             `json:"found"`
	Note       string           `json:"note"` // what the line says, or why there is none
	Quad       checkreader.Quad `json:"quad"`
	Crop       [4]int           `json:"crop"` // left, top, width, height
	Verdict    string           `json:"verdict"`
	UpsideDown bool             `json:"upside_down"`
	Doubtful   bool             `json:"doubtful"` // a field could not be read for certain
}

func (s *server) items(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]item, len(s.results))
	for i, r := range s.results {
		it := item{File: r.File, Found: r.Found(), Quad: r.Quad, Note: r.Text(), UpsideDown: r.UpsideDown}
		if it.Found {
			c := cropOf(r)
			it.Crop = [4]int{c.Min.X, c.Min.Y, c.Dx(), c.Dy()}
			it.Doubtful = r.Reading != nil && r.Reading.Doubtful()
		}
		if v, ok := s.scores[r.File]; ok && v.Bounds == r.Bounds {
			it.Verdict = v.Verdict
		}
		out[i] = it
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"items": out, "scores_file": s.path})
}

// score saves verdicts by result index. An empty verdict removes a score.
func (s *server) score(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") != "application/json" { // stops cross-site forms
		http.Error(w, "want application/json", http.StatusUnsupportedMediaType)
		return
	}
	var in map[int]string
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.scores)
	for i, v := range in {
		if i < 0 || i >= len(s.results) {
			http.Error(w, "no such image", http.StatusBadRequest)
			return
		}
		res := s.results[i]
		if v == "" {
			delete(next, res.File)
			continue
		}
		ok := false
		for _, k := range verdicts[res.Found()] {
			ok = ok || k == v
		}
		if !ok {
			http.Error(w, "unknown verdict", http.StatusBadRequest)
			return
		}
		next[res.File] = score{v, res.Bounds}
	}
	if err := report.Write(s.path, next); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.scores = next
	w.WriteHeader(http.StatusNoContent)
}

// picture sends part of an image, or all of it for an empty rectangle, reduced
// to at most width pixels across. Area outside the image is gray.
func (s *server) picture(w http.ResponseWriter, res report.Result, part image.Rectangle, width int) {
	img, err := load.File(res.File)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if part.Empty() {
		part = img.Bounds()
	}
	src := image.NewRGBA(image.Rect(0, 0, part.Dx(), part.Dy()))
	draw.Draw(src, src.Rect, image.NewUniform(color.Gray{Y: 128}), image.Point{}, draw.Src)
	draw.Draw(src, img.Bounds().Sub(part.Min), img, img.Bounds().Min, draw.Over)
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	jpeg.Encode(w, reduce(src, (part.Dx()+width-1)/width), &jpeg.Options{Quality: 88})
}

// reduce shrinks src by a whole number, averaging the pixels.
func reduce(src *image.RGBA, by int) *image.RGBA {
	if by <= 1 {
		return src
	}
	w, h := max(src.Rect.Dx()/by, 1), max(src.Rect.Dy()/by, 1)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			var sum [4]int
			n := 0
			for v := y * by; v < min((y+1)*by, src.Rect.Dy()); v++ {
				for u := x * by; u < min((x+1)*by, src.Rect.Dx()); u++ {
					p := src.Pix[v*src.Stride+4*u:]
					for c := range sum {
						sum[c] += int(p[c])
					}
					n++
				}
			}
			for c := range sum {
				dst.Pix[y*dst.Stride+4*x+c] = uint8(sum[c] / n)
			}
		}
	}
	return dst
}
