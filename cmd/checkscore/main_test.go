package main

import (
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Arrayscape/checkreader/internal/report"
	"github.com/Arrayscape/checkreader/micr"
)

func setup(t *testing.T) (rep, scores string) {
	dir := t.TempDir()
	pic := filepath.Join(dir, "a.png")
	f, err := os.Create(pic)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, image.NewGray(image.Rect(0, 0, 900, 300))); err != nil {
		t.Fatal(err)
	}
	rep = filepath.Join(dir, "report.json")
	if err := report.Write(rep, []report.Result{
		{File: pic, Bounds: image.Rect(100, 250, 800, 270), Characters: "A021000021A"},
		{File: filepath.Join(dir, "b.png"), Reason: "no_digits"},
	}); err != nil {
		t.Fatal(err)
	}
	return rep, filepath.Join(dir, "scores.json")
}

func do(t *testing.T, s *server, method, url, body string, edit func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "http://127.0.0.1:8377"+url, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if edit != nil {
		edit(r)
	}
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	return w
}

func verdictsOf(t *testing.T, s *server) (out []string) {
	t.Helper()
	var d struct{ Items []item }
	if err := json.Unmarshal(do(t, s, "GET", "/items", "", nil).Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	for _, i := range d.Items {
		out = append(out, i.Verdict)
	}
	return out
}

func TestScoresAreSavedAndReloaded(t *testing.T) {
	rep, path := setup(t)
	s, err := newServer(rep, path)
	if err != nil {
		t.Fatal(err)
	}
	if w := do(t, s, "POST", "/score", `{"0":"clipped","1":"missed"}`, nil); w.Code != http.StatusNoContent {
		t.Fatal(w.Code, w.Body)
	}
	if s, err = newServer(rep, path); err != nil {
		t.Fatal(err)
	}
	if v := verdictsOf(t, s); v[0] != "clipped" || v[1] != "missed" {
		t.Errorf("after restart: %q", v)
	}
	do(t, s, "POST", "/score", `{"1":""}`, nil)
	if v := verdictsOf(t, s); v[0] != "clipped" || v[1] != "" {
		t.Errorf("after removing one: %q", v)
	}

	// A score stops applying once the detector gives a different box.
	res, _ := report.Read(rep)
	res[0].Bounds.Max.X++
	report.Write(rep, res)
	if s, err = newServer(rep, path); err != nil {
		t.Fatal(err)
	}
	if v := verdictsOf(t, s); v[0] != "" {
		t.Errorf("score kept for a changed box: %q", v)
	}
}

func TestDoubtful(t *testing.T) {
	rep, path := setup(t)
	good := micr.Field{Value: "123"}
	for _, c := range []struct {
		reading *micr.Reading
		want    bool
	}{
		{nil, false}, // from an older report
		{&micr.Reading{Routing: good, Account: good, CheckNumber: good}, false},
		{&micr.Reading{Routing: good, Account: micr.Field{Value: "1?3", Problem: micr.Unreadable}, CheckNumber: good}, true},
		{&micr.Reading{Routing: good, Account: good, CheckNumber: micr.Field{Problem: micr.Missing}}, false},
	} {
		res, _ := report.Read(rep)
		res[0].Reading = c.reading
		report.Write(rep, res)
		s, err := newServer(rep, path)
		if err != nil {
			t.Fatal(err)
		}
		var d struct{ Items []item }
		if err := json.Unmarshal(do(t, s, "GET", "/items", "", nil).Body.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		if d.Items[0].Doubtful != c.want || d.Items[1].Doubtful {
			t.Errorf("%v: doubtful %v, %v", c.reading, d.Items[0].Doubtful, d.Items[1].Doubtful)
		}
	}
}

func TestRejectsBadRequests(t *testing.T) {
	rep, path := setup(t)
	s, err := newServer(rep, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"0":"missed"}`, `{"1":"clipped"}`, `{"7":"correct"}`, `{"0":"correct","1":"x"}`, `[`} {
		if w := do(t, s, "POST", "/score", body, nil); w.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", body, w.Code)
		}
	}
	if w := do(t, s, "POST", "/score", `{"0":"correct"}`, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("plain text: status %d", w.Code)
	}
	if w := do(t, s, "GET", "/image/0", "", func(r *http.Request) { r.Host = "example.com:8377" }); w.Code != http.StatusForbidden {
		t.Errorf("other host: status %d", w.Code)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("a rejected request wrote scores")
	}
	os.WriteFile(path, []byte("not json"), 0o600)
	if _, err := newServer(rep, path); err == nil {
		t.Error("an unreadable scores file was accepted")
	}
}

func TestPictures(t *testing.T) {
	rep, path := setup(t)
	s, err := newServer(rep, path)
	if err != nil {
		t.Fatal(err)
	}
	for url, want := range map[string]image.Point{"/crop/0": {X: 860, Y: 60}, "/thumb/0": {X: 450, Y: 150}, "/image/0": {X: 900, Y: 300}} {
		w := do(t, s, "GET", url, "", nil)
		img, _, err := image.Decode(w.Body)
		if err != nil || img.Bounds().Size() != want {
			t.Errorf("%s: %v, want size %v", url, err, want)
		}
	}
	for _, url := range []string{"/crop/2", "/crop/-1", "/crop/x", "/thumb/1"} {
		if w := do(t, s, "GET", url, "", nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", url, w.Code)
		}
	}
}
