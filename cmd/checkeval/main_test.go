package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/Arrayscape/checkreader/synth"
)

func TestRoutingOK(t *testing.T) {
	for s, want := range map[string]bool{
		"C001234CA021000021A123C": true,
		"A021000021A123C1234":     true,
		"C001234CA021000022A123C": false,
		"C001234CA02100002A123C":  false,
		"C001234C":                false,
		"":                        false,
	} {
		if got := routingOK(s); got != want {
			t.Errorf("%q: %v, want %v", s, got, want)
		}
	}
}

func TestRunAndBaseline(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, s synth.Spec) {
		img, _ := synth.Draw(s)
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}
	write("a.png", synth.Default())
	os.WriteFile(filepath.Join(dir, "broken.png"), []byte("x"), 0o600)
	report := filepath.Join(dir, "report.json")
	if n, err := run([]string{dir}, report, ""); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := run([]string{dir}, "", report); n != 0 || err != nil {
		t.Fatalf("unchanged images: %d changed, %v", n, err)
	}
	s := synth.Default()
	s.Line = ""
	write("a.png", s)
	if n, err := run([]string{dir}, "", report); n != 1 || err != nil {
		t.Fatalf("one changed image: %d changed, %v", n, err)
	}
	t.Chdir(dir)
	if n, err := run([]string{"."}, "", report); n != 1 || err != nil {
		t.Fatalf("one changed image, relative path: %d changed, %v", n, err)
	}
}
