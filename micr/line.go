package micr

import (
	"cmp"
	"math"
	"slices"

	"github.com/Arrayscape/checkreader/imgproc"
	"github.com/Arrayscape/checkreader/micr/e13b"
)

// seed is an isolated component that looks like an E-13B digit.
type seed struct {
	x, y   float64 // middle of the right edge
	unit   float64
	growth int
	score  float64
}

func (c *Config) seeds(l []imgproc.Component, b *imgproc.Bitmap) []seed {
	var out []seed
	for _, k := range l {
		h, w := k.Box.Dy(), k.Box.Dx()
		if h < c.MinHeight || h > c.MaxHeight || float64(w) < .3*float64(h) || float64(w) > 1.05*float64(h) {
			continue
		}
		if f := k.Fill(); f < .15 || f > .9 {
			continue
		}
		var best seed
		for gi, g := range growths {
			unit := float64(h) / (e13b.Height + 2*g)
			s := seed{x: float64(k.Box.Max.X) - g*unit, y: float64(k.Box.Min.Y+k.Box.Max.Y) / 2, unit: unit, growth: gi}
			m, n := cell{x: s.x, y: s.y, cos: 1, unit: unit}.sample(b)
			if _, s.score = match(&m, n, gi, false); s.score > best.score {
				best = s
			}
		}
		if best.score >= c.SeedScore {
			out = append(out, best)
		}
	}
	slices.SortFunc(out, func(a, b seed) int { return cmp.Or(cmp.Compare(a.x, b.x), cmp.Compare(a.y, b.y)) })
	return out
}

// groups links seeds that are a whole number of pitches apart along a line,
// and returns the groups from strongest to weakest. Seeds are sorted by x.
func (c *Config) groups(s []seed) [][]seed {
	parent := make([]int, len(s))
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	slope := math.Tan(c.MaxSkewDegrees * math.Pi / 180)
	const maxPitches = 4
	for i := range s {
		reach := (maxPitches + .5) * e13b.Pitch * s[i].unit * 1.2
		for j := i + 1; j < len(s) && s[j].x-s[i].x <= reach; j++ {
			unit := (s[i].unit + s[j].unit) / 2
			if math.Abs(s[i].unit-s[j].unit) > .15*unit {
				continue
			}
			dx := (s[j].x - s[i].x) / unit
			k := math.Round(dx / e13b.Pitch)
			if k < 1 || k > maxPitches || math.Abs(dx-k*e13b.Pitch) > .8+.5*k {
				continue
			}
			if math.Abs(s[j].y-s[i].y)/unit > slope*dx+1 {
				continue
			}
			parent[find(j)] = find(i)
		}
	}
	index := make(map[int]int)
	var out [][]seed
	for i := range s {
		r := find(i)
		n, ok := index[r]
		if !ok {
			n = len(out)
			index[r] = n
			out = append(out, nil)
		}
		out[n] = append(out[n], s[i])
	}
	out = slices.DeleteFunc(out, func(g []seed) bool { return len(g) < c.MinSeeds })
	weight := func(g []seed) (w float64) {
		for _, s := range g {
			w += s.score - .5
		}
		return w
	}
	slices.SortStableFunc(out, func(a, b []seed) int { return cmp.Compare(weight(b), weight(a)) })
	return out[:min(len(out), c.MaxLines)]
}

// curve is the center of the line, y = a + b*t + c*t*t with t = (x-x0)/scale.
// The quadratic term follows curled paper.
type curve struct{ x0, scale, a, b, c float64 }

func (v curve) at(x float64) (y, slope float64) {
	t := (x - v.x0) / v.scale
	return v.a + v.b*t + v.c*t*t, (v.b + 2*v.c*t) / v.scale
}

type point struct{ x, y float64 }

// fit finds the least-squares curve through pts, dropping points further than
// tol from it.
func fit(pts []point, quadratic bool, tol float64) curve {
	pts = slices.Clone(pts)
	for {
		v := leastSquares(pts, quadratic && len(pts) >= 8)
		worst, at := tol, -1
		for i, p := range pts {
			y, _ := v.at(p.x)
			if d := math.Abs(p.y - y); d > worst {
				worst, at = d, i
			}
		}
		if at < 0 || len(pts) <= 3 {
			return v
		}
		pts = slices.Delete(pts, at, at+1)
	}
}

func leastSquares(pts []point, quadratic bool) curve {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, p := range pts {
		lo, hi = min(lo, p.x), max(hi, p.x)
	}
	v := curve{x0: (lo + hi) / 2, scale: max((hi-lo)/2, 1)}
	n := 2
	if quadratic {
		n = 3
	}
	var m [3][4]float64
	for _, p := range pts {
		t := (p.x - v.x0) / v.scale
		pow := [3]float64{1, t, t * t}
		for i := range n {
			for j := range n {
				m[i][j] += pow[i] * pow[j]
			}
			m[i][3] += pow[i] * p.y
		}
	}
	var sol [3]float64
	for i := range n {
		p := i
		for r := i + 1; r < n; r++ {
			if math.Abs(m[r][i]) > math.Abs(m[p][i]) {
				p = r
			}
		}
		m[i], m[p] = m[p], m[i]
		if math.Abs(m[i][i]) < 1e-9 {
			continue
		}
		for r := range n {
			if r != i {
				f := m[r][i] / m[i][i]
				for k := i; k < 4; k++ {
					m[r][k] -= f * m[i][k]
				}
			}
		}
	}
	for i := range n {
		if math.Abs(m[i][i]) >= 1e-9 {
			sol[i] = m[i][3] / m[i][i]
		}
	}
	v.a, v.b, v.c = sol[0], sol[1], sol[2]
	return v
}

func median(v []float64) float64 {
	v = slices.Sorted(slices.Values(v))
	return v[len(v)/2]
}
