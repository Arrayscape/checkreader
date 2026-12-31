package micr

import (
	"image"
	"slices"
	"strings"

	"github.com/Arrayscape/checkreader/micr/e13b"
)

// Reading is what a MICR line says.
type Reading struct {
	// Text is the whole line: digits, A (transit), B (amount), C (on-us),
	// D (dash), a space for each gap and ? where something cannot be read.
	Text        string `json:"text"`
	Routing     Field  `json:"routing"`
	Account     Field  `json:"account"`
	CheckNumber Field  `json:"check_number"`
}

// Doubtful reports whether anything on the line could not be read for certain.
// A check with no check number printed on it is not doubtful.
func (r Reading) Doubtful() bool {
	return !r.Routing.OK() || !r.Account.OK() || !r.CheckNumber.OK() && r.CheckNumber.Problem != Missing
}

// Field is one number on the line.
type Field struct {
	// Value has the digits as printed, with leading zeros, - for a dash and ?
	// for anything unreadable. Gaps are left out.
	Value   string          `json:"value"`
	Problem Problem         `json:"problem,omitempty"` // empty if Value can be trusted
	Bounds  image.Rectangle `json:"bounds"`            // in original coordinates
}

// String returns the value, with the problem if there is one.
func (f Field) String() string {
	switch {
	case f.OK():
		return f.Value
	case f.Value == "":
		return "(" + string(f.Problem) + ")"
	}
	return f.Value + " (" + string(f.Problem) + ")"
}

// OK reports whether the field was read without any doubt.
func (f Field) OK() bool { return f.Problem == "" }

// Problem says why a field cannot be trusted.
type Problem string

const (
	Missing    Problem = "missing"    // not on the line
	Unreadable Problem = "unreadable" // a character is unclear or missing
	Checksum   Problem = "checksum"   // a routing number that cannot be right
	Ambiguous  Problem = "ambiguous"  // readable, but may be a different field
)

// Read splits the line into its fields. It never guesses: a field with any
// doubtful character has a Problem.
func (d *Detail) Read() Reading {
	var r Reading
	for _, m := range d.marks {
		r.Text += string(m.r)
	}
	a, z := transits(d.marks)
	if z == 0 {
		// A transit symbol is unclear, so the fields cannot be told apart.
		r.Routing.Problem, r.Account.Problem, r.CheckNumber.Problem = Unreadable, Unreadable, Unreadable
		return r
	}
	r.Routing = d.routing(d.marks[a+1 : z])
	onUs := d.marks[z+1:]
	if i := index(onUs, e13b.Amount); i >= 0 {
		onUs = onUs[:i]
	}
	var tail []mark
	r.Account, tail = d.account(onUs)

	// Business checks have the check number before the routing number.
	// Personal checks have it after the account number.
	aux := trim(d.marks[:a])
	switch {
	case len(aux) > 0:
		r.CheckNumber = d.field(aux)
		if len(aux) < 3 || aux[0].r != e13b.OnUs || aux[len(aux)-1].r != e13b.OnUs || !digits(aux[1:len(aux)-1]) {
			r.CheckNumber.Problem = Unreadable
		}
	case len(tail) > 0:
		r.CheckNumber = d.field(tail)
		if !digits(tail) {
			r.CheckNumber.Problem = Unreadable
		} else if len(tail) < 3 {
			r.CheckNumber.Problem = Ambiguous // more likely a transaction code
		}
	default:
		r.CheckNumber.Problem = Missing
		if r.Account.OK() && index(trim(onUs), ' ') >= 0 {
			r.Account.Problem = Ambiguous // it may contain the check number
		}
	}
	return r
}

// transits returns the indexes of the symbols around the routing number, or
// zeros.
func transits(m []mark) (a, z int) {
	for a := range m {
		if m[a].r != e13b.Transit {
			continue
		}
		if n := index(m[a+1:], e13b.Transit); n >= 0 {
			// Something unclear may stand for one missing character.
			if k := len(solid(m[a+1 : a+1+n])); k == 9 {
				return a, a + 1 + n
			}
		}
	}
	return 0, 0
}

func (d *Detail) routing(m []mark) Field {
	f := d.field(m)
	switch v := f.Value; {
	case strings.Trim(v, "0123456789-") != "":
		f.Problem = Unreadable
	case len(v) == 9 && v[5] == '-' && strings.Count(v, "-") == 1:
		// Canadian: transit and institution numbers, with no check digit.
	case strings.Contains(v, "-") || !ValidRouting(v):
		f.Problem = Checksum
	}
	return f
}

// account reads the on-us field, which holds the account number and sometimes,
// after the last on-us symbol, the check number.
func (d *Detail) account(m []mark) (f Field, tail []mark) {
	m = trim(m)
	last := -1
	for i := range m {
		if m[i].r == e13b.OnUs {
			last = i
		}
	}
	if last < 0 {
		// The symbol that ends the number is gone, so digits may be too.
		f = d.field(m)
		f.Problem = Unreadable
		return f, nil
	}
	body := trim(m[:last])
	if len(body) > 0 && body[0].r == e13b.OnUs {
		body = trim(body[1:])
	}
	f = d.field(body)
	switch {
	case strings.Trim(f.Value, "0123456789-") != "":
		f.Problem = Unreadable
	case index(body, e13b.OnUs) >= 0:
		f.Problem = Ambiguous
	case f.Value == "":
		f.Problem = Missing
	}
	return f, trim(m[last+1:])
}

// field collects the characters of m, leaving out gaps and on-us symbols.
func (d *Detail) field(m []mark) (f Field) {
	for _, k := range m {
		switch k.r {
		case ' ', e13b.OnUs:
			continue
		case e13b.Dash:
			f.Value += "-"
		default:
			f.Value += string(k.r)
		}
		if k.char >= 0 {
			k.box = d.Chars[k.char].Box
		}
		f.Bounds = f.Bounds.Union(k.box)
	}
	return f
}

// ValidRouting reports whether s is nine digits that pass the ABA checksum,
// which catches any single wrong digit.
func ValidRouting(s string) bool {
	if len(s) != 9 {
		return false
	}
	sum := 0
	for i, w := range [...]int{3, 7, 1, 3, 7, 1, 3, 7, 1} {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		sum += w * int(s[i]-'0')
	}
	return sum%10 == 0 && s != "000000000"
}

func index(m []mark, r rune) int {
	return slices.IndexFunc(m, func(k mark) bool { return k.r == r })
}

// digits reports whether m is only digits, with no gaps.
func digits(m []mark) bool {
	return !slices.ContainsFunc(m, func(k mark) bool { return k.r < '0' || k.r > '9' })
}

func solid(m []mark) []mark {
	return slices.DeleteFunc(slices.Clone(m), func(k mark) bool { return k.r == ' ' })
}

// trim removes gaps from the ends.
func trim(m []mark) []mark {
	for len(m) > 0 && m[0].r == ' ' {
		m = m[1:]
	}
	for len(m) > 0 && m[len(m)-1].r == ' ' {
		m = m[:len(m)-1]
	}
	return m
}
