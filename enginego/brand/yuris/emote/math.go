// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import "math"

type psbObject = map[string]any

func object(v any) psbObject {
	x, _ := v.(map[string]any)
	return x
}

func values(v any) []any {
	x, _ := v.([]any)
	return x
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

func number(v any, fallback float64) float64 {
	switch n := v.(type) {
	case int64:
		return float64(n)
	case float64:
		if !math.IsNaN(n) && !math.IsInf(n, 0) {
			return n
		}
	case bool:
		if n {
			return 1
		}
		return 0
	}
	return fallback
}

func tag(v any, fallback int) int {
	n := number(v, float64(fallback))
	if n >= -1<<31 && n <= 1<<31-1 {
		return int(n)
	}
	return fallback
}

func bounded(v, lo, hi float64) float64 { return max(lo, min(hi, v)) }
func lerp(a, b, t float64) float64      { return a + (b-a)*t }
func lerpAngle(a, b, t float64) float64 {
	return a + (math.Remainder(b-a, 360))*t
}

type affine struct {
	a, b, c, d, x, y float64
}

var identity = affine{a: 1, d: 1}

func (a affine) then(b affine) affine {
	return affine{
		a.a*b.a + a.c*b.b, a.b*b.a + a.d*b.b,
		a.a*b.c + a.c*b.d, a.b*b.c + a.d*b.d,
		a.a*b.x + a.c*b.y + a.x, a.b*b.x + a.d*b.y + a.y,
	}
}

func (a affine) point(x, y float64) (float64, float64) {
	return a.a*x + a.c*y + a.x, a.b*x + a.d*y + a.y
}

func (a affine) inverse() (affine, bool) {
	det := a.a*a.d - a.b*a.c
	if math.Abs(det) < 1e-8 || math.IsNaN(det) || math.IsInf(det, 0) {
		return affine{}, false
	}
	return affine{a.d / det, -a.b / det, -a.c / det, a.a / det,
		(a.c*a.y - a.d*a.x) / det, (a.b*a.x - a.a*a.y) / det}, true
}

func rotate(degrees float64) affine {
	s, c := math.Sincos(degrees * math.Pi / 180)
	return affine{a: c, b: s, c: -s, d: c}
}
