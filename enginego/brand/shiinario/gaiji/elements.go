package gaiji

import (
	"iter"
	"sort"
)

type breakClass byte

const (
	other breakClass = iota
	cr
	lf
	control
	extend
	zwj
	regional
	hangulL
	hangulV
	hangulT
	hangulLV
	hangulLVT
	pictographic
)

func isIn(r rune, ranges [][2]rune) bool {
	i := sort.Search(len(ranges), func(i int) bool { return ranges[i][1] >= r })
	return i < len(ranges) && ranges[i][0] <= r
}

func classify(r rune) breakClass {
	switch {
	case r == '\r':
		return cr
	case r == '\n':
		return lf
	case r >= 0x20 && r < 0x7F:
		return other
	case r == 0x200D:
		return zwj
	case isIn(r, controlRanges[:]):
		return control
	case isIn(r, extendRanges[:]):
		return extend
	case r >= 0x1F1E6 && r <= 0x1F1FF:
		return regional
	case r >= 0x1100 && r <= 0x115F || r >= 0xA960 && r <= 0xA97C:
		return hangulL
	case r >= 0x1160 && r <= 0x11A7 || r >= 0xD7B0 && r <= 0xD7C6:
		return hangulV
	case r >= 0x11A8 && r <= 0x11FF || r >= 0xD7CB && r <= 0xD7FB:
		return hangulT
	case r >= 0xAC00 && r < 0xD7A4:
		if (r-0xAC00)%28 == 0 {
			return hangulLV
		}
		return hangulLVT
	case r >= 0x1F000 && r <= 0x1FAFF || r >= 0x2600 && r <= 0x27BF ||
		r == 0xA9 || r == 0xAE || r >= 0x2190 && r <= 0x21FF:
		return pictographic
	default:
		return other
	}
}

// elements follows OpenShiina's Unicode text-element boundaries. Marks and
// joined pictographs stay in one gaiji entry with their base characters.
func elements(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		start, regions := 0, 0
		var previous breakClass
		var pictographicRun bool
		for at, r := range text {
			current := classify(r)
			if at != 0 {
				if previous == regional {
					regions++
				} else {
					regions = 0
				}
				if previous == pictographic {
					pictographicRun = true
				} else if previous != extend && previous != zwj {
					pictographicRun = false
				}
				if boundary(previous, current, regions, pictographicRun) {
					if !yield(text[start:at]) {
						return
					}
					start = at
				}
			}
			previous = current
		}
		if start < len(text) {
			yield(text[start:])
		}
	}
}

func boundary(a, b breakClass, regions int, pictographicRun bool) bool {
	switch {
	case a == cr && b == lf:
		return false
	case a == cr || a == lf || a == control || b == cr || b == lf || b == control:
		return true
	case a == hangulL && (b == hangulL || b == hangulV || b == hangulLV || b == hangulLVT):
		return false
	case (a == hangulLV || a == hangulV) && (b == hangulV || b == hangulT):
		return false
	case (a == hangulLVT || a == hangulT) && b == hangulT:
		return false
	case b == extend || b == zwj || a == zwj && b == pictographic && pictographicRun:
		return false
	case a == regional && b == regional:
		return regions%2 == 0
	default:
		return true
	}
}
