package micr

import (
	"image"
	"strings"
	"testing"
)

func TestRead(t *testing.T) {
	const missing, unreadable, checksum, ambiguous = "(missing)", " (unreadable)", " (checksum)", " (ambiguous)"
	for line, want := range map[string][3]string{ // routing, account, check number
		// Business checks.
		"C001234C A021000021A  123456789C":       {"021000021", "123456789", "001234"},
		"C001234C A021000021A C123456789C":       {"021000021", "123456789", "001234"},
		"C001234C A021000021A 1234D5678D9C":      {"021000021", "1234-5678-9", "001234"},
		"C001234C A021000021A 12 3456 789C":      {"021000021", "123456789", "001234"},
		"C001234C A021000021A 123456789C 12":     {"021000021", "123456789", "001234"}, // transaction code
		"C001234C A021000021A 12345C B00000350B": {"021000021", "12345", "001234"},
		// Personal checks.
		"A021000021A 123456789C 1234":  {"021000021", "123456789", "1234"},
		"A021000021A C123456789C 0123": {"021000021", "123456789", "0123"},
		"A021000021A 123456789C":       {"021000021", "123456789", missing},
		// Canadian.
		"C001C A12345D678A 1234D567C": {"12345-678", "1234-567", "001"},

		// One doubtful character spoils only its own field.
		"C00?234C A021000021A 123456789C": {"021000021", "123456789", "00?234" + unreadable},
		"C001234C A0210?0021A 123456789C": {"0210?0021" + unreadable, "123456789", "001234"},
		"C001234C A0210 ?0021A 12345C":    {"0210?0021" + unreadable, "12345", "001234"},
		"C001234C A021000021A 1234?6789C": {"021000021", "1234?6789" + unreadable, "001234"},
		"A021000021A 123456789C 12?4":     {"021000021", "123456789", "12?4" + unreadable},
		"A021000021A 123456789C ?234":     {"021000021", "123456789", "?234" + unreadable},
		"A021000021A 123456789C 123?":     {"021000021", "123456789", "123?" + unreadable},

		// Parts cut off or hidden.
		"234C A021000021A 123456789C":      {"021000021", "123456789", "234" + unreadable},
		"C A021000021A 123456789C":         {"021000021", "123456789", "(unreadable)"},
		"C001234C A021000021A 1234567":     {"021000021", "1234567" + unreadable, "001234"},
		"C001234C A021000021A":             {"021000021", "(unreadable)", "001234"},
		"C001234C A021000021A C":           {"021000021", missing, "001234"},
		"C001234? A021000021A 123456789C":  {"021000021", "123456789", "001234?" + unreadable},
		"C001234C ?021000021A 123456789C":  {"(unreadable)", "(unreadable)", "(unreadable)"},
		"C001234C A02100021A 123456789C":   {"(unreadable)", "(unreadable)", "(unreadable)"},
		"DDC001234C A021000021A 12345678C": {"021000021", "12345678", "--001234" + unreadable},
		"C0012 34C A021000021A 12345678C":  {"021000021", "12345678", "001234" + unreadable},

		// Readable, but not certain what it means.
		"C001234C A021000022A 123456789C": {"021000022" + checksum, "123456789", "001234"},
		"C001234C A000000000A 123456789C": {"000000000" + checksum, "123456789", "001234"},
		"A021000021A 123456789C 12":       {"021000021", "123456789", "12" + ambiguous},
		"A021000021A 1234 123456789C":     {"021000021", "1234123456789" + ambiguous, missing},
		"A021000021A 1234C123456789C":     {"021000021", "1234123456789" + ambiguous, missing},
	} {
		d := new(Detail)
		for i, r := range line {
			m := mark{r: r, char: -1}
			if r != ' ' {
				m.char = len(d.Chars)
				d.Chars = append(d.Chars, Char{Box: image.Rect(10*i, 0, 10*i+8, 9)})
			}
			d.marks = append(d.marks, m)
		}
		r := d.Read()
		if got := [3]string{r.Routing.String(), r.Account.String(), r.CheckNumber.String()}; got != want {
			t.Errorf("%s\n  got  %q\n  want %q", line, got, want)
		}
		if r.Text != line {
			t.Errorf("text %q, want %q", r.Text, line)
		}
	}
}

func TestReadBounds(t *testing.T) {
	d := &Detail{}
	for i, r := range "A021000021A123C1234" {
		d.marks = append(d.marks, mark{r: r, char: i})
		d.Chars = append(d.Chars, Char{Box: image.Rect(10*i, 0, 10*i+8, 9)})
	}
	r := d.Read()
	for name, c := range map[string]struct{ got, want image.Rectangle }{
		"routing": {r.Routing.Bounds, image.Rect(10, 0, 98, 9)},
		"account": {r.Account.Bounds, image.Rect(110, 0, 138, 9)},
		"check":   {r.CheckNumber.Bounds, image.Rect(150, 0, 188, 9)},
	} {
		if c.got != c.want {
			t.Errorf("%s: %v, want %v", name, c.got, c.want)
		}
	}
}

func TestReadNothing(t *testing.T) {
	if r := new(Detail).Read(); r.Routing.OK() || r.Account.OK() || r.CheckNumber.OK() {
		t.Errorf("read %+v from an empty line", r)
	}
}

func TestValidRouting(t *testing.T) {
	for s, want := range map[string]bool{"021000021": true, "021000022": false, "02100002": false, "02100002A": false, "000000000": false, "": false} {
		if ValidRouting(s) != want {
			t.Errorf("%q: want %v", s, want)
		}
	}
	// Any single wrong digit is caught.
	const good = "021000021"
	for i := range good {
		for c := byte('0'); c <= '9'; c++ {
			if s := good[:i] + string(c) + good[i+1:]; ValidRouting(s) != (s == good) {
				t.Errorf("%s passes", s)
			}
		}
	}
}

func FuzzRead(f *testing.F) {
	f.Add("C001234C A021000021A 123456789C")
	f.Add("A021000021A C?C")
	f.Add("A000B0D000A") // a letter in a Canadian routing number
	f.Fuzz(func(t *testing.T, line string) {
		d := new(Detail)
		for _, r := range line {
			if !strings.ContainsRune("0123456789ABCD ?", r) {
				t.Skip()
			}
			d.marks = append(d.marks, mark{r: r, char: -1})
		}
		r := d.Read()
		for _, f := range []Field{r.Routing, r.Account, r.CheckNumber} {
			if f.OK() && (f.Value == "" || strings.Trim(f.Value, "0123456789-") != "") {
				t.Errorf("%q read from %q", f.Value, line)
			}
		}
	})
}
