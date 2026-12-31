// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"math"
	"sort"
)

type easeCurve []spline

type spline struct{ x, y, p []float64 }

func readEasing(v any) easeCurve {
	pieces := values(v)
	if object(v) != nil {
		pieces = []any{v}
	}
	var out easeCurve
	for _, raw := range pieces[:min(len(pieces), 16)] {
		m := object(raw)
		xs, ys, ps := values(m["x"]), values(m["y"]), values(m["p"])
		if len(xs) < 2 || len(xs) > 128 || len(ys) != len(xs) || len(ps) != len(xs) {
			continue
		}
		s := spline{x: make([]float64, len(xs)), y: make([]float64, len(xs)), p: make([]float64, len(xs))}
		valid := true
		for i := range xs {
			s.x[i], s.y[i], s.p[i] = number(xs[i], math.NaN()), number(ys[i], math.NaN()), number(ps[i], math.NaN())
			if math.IsNaN(s.x[i]+s.y[i]+s.p[i]) || (i > 0 && s.x[i] <= s.x[i-1]) {
				valid = false
				break
			}
		}
		if valid {
			out = append(out, s)
		}
	}
	return out
}

// The PSB stores cubic-spline second derivatives, not Bezier control points.
// ccc/acc/zcc/scc/occ choose these curves independently for a type-3 pose key.
func (c easeCurve) at(t float64) float64 {
	if len(c) == 0 {
		return t
	}
	var chosen *spline
	best := math.Inf(1)
	for i := range c {
		s := &c[i]
		lo, hi := s.x[0], s.x[len(s.x)-1]
		if t >= lo && t <= hi {
			return s.at(t)
		}
		if distance := min(math.Abs(t-lo), math.Abs(t-hi)); distance < best {
			chosen, best = s, distance
		}
	}
	if chosen != nil {
		return chosen.at(t)
	}
	return t
}

func (s *spline) at(t float64) float64 {
	i := max(0, min(len(s.x)-2, sort.SearchFloat64s(s.x, t)-1))
	h := s.x[i+1] - s.x[i]
	u := (t - s.x[i]) / h
	v := 1 - u
	result := v*s.y[i] + u*s.y[i+1] + h*h*((u*u*u-u)*s.p[i+1]+(v*v*v-v)*s.p[i])/6
	if math.IsNaN(result) || math.IsInf(result, 0) {
		return t
	}
	return bounded(result, -4, 4)
}
