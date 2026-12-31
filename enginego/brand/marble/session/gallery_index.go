package session

import (
	"sort"
	"strconv"
	"strings"
)

// Native CG gallery numbering.
//
// The original executable does not key the viewed bitmap by image name or by
// slot; it walks the TYPE:0 VIEW page rows and, for every comma-separated
// token in a numbered row, increments one running counter and tests/sets that
// ordinal in the 512-byte "viewed" bank (save0.dat bytes 128..640).
//
// Evidence (EXECUTIVE pseudo-C from RecStudio):
//   - 4113-4130: the ordinal `_v532` is zeroed per section; a page block may
//     restore it through *5593072 only after parsing, so a fresh CG section
//     begins at zero.
//   - 4262-4276: per row the parser loops over comma tokens, does
//     `_v532 = _v532 + 1`, then `L0043C5F0(engine, _v532)` (bit test). The
//     loop stops at an empty token and the row counter `_v516` is capped at 50.
//   - 4330-4340: the sibling branch sets the same `_v532` bit via
//     `L0043C5AC`, again once per token.
//   - 38324-38375: `L0043C5AC`/`L0043C5F0` write/read `engine + 2398` and
//     reject indexes >= 4000. 2398 = 128 (flags) + 512-byte viewed bank start,
//     i.e. persist.NativeProgress.Viewed[0].
//
// So the native bit is a 1-based running ordinal within one TYPE:0 section,
// counted across page rows in file order, one increment per comma token
// (duplicate names and the leading "#..." composite name each take a slot).
// The shipped titles have exactly one TYPE:0 section, so this equals a global
// ordinal there, but the section scope is what the executable implements.

const (
	// The original caps the viewed bank at 4000 indexes (>= 4000 is never
	// written), so ordinal 3999 is the last valid slot.
	nativeViewedLimit = 4000
	// Per-row token cap in the page parser (`_v516 < 50`).
	nativeRowTokenLimit = 50
)

// galleryViewedEntry is one native viewed slot: the ordinal bit the executable
// uses, plus the section/slot/image it belongs to. Name keeps its original
// spelling (including the leading '#' composite marker) so callers compare
// exactly against globalState.Images, which stores names as written.
type galleryViewedEntry struct {
	Bit   int
	View  string
	Slot  int
	Index int // 1-based token ordinal inside the section
	Name  string
}

// nativeViewedBit maps a 1-based token ordinal to the native viewed bit index.
// valid is false when the ordinal is outside the original's 1..3999 window;
// callers must then skip the image entirely rather than clamp it.
func nativeViewedBit(ordinal int) (bit int, valid bool) {
	if ordinal < 1 || ordinal >= nativeViewedLimit {
		return 0, false
	}
	return ordinal, true
}

// cgTokenNames splits one TYPE:0 item row payload into the tokens the native
// parser consumes. The original reads comma fields until an empty field, so a
// trailing comma terminates the row and later fields are not tokens. Each kept
// token keeps its leading '#'.
func cgTokenNames(payload string) []string {
	parts := strings.Split(payload, ",")
	names := make([]string, 0, len(parts))
	for _, part := range parts {
		name := strings.TrimSpace(part)
		if name == "" {
			break
		}
		names = append(names, name)
		if len(names) >= nativeRowTokenLimit {
			break
		}
	}
	return names
}

// galleryViewedEntries walks every TYPE:0 section and returns the native slot
// order: sections in numeric order (VIEW_1 before VIEW_10, unlike a plain
// lexicographic sort), pages in file order, rows in file order, and tokens left
// to right. Ordinals beyond 3999 are omitted because they never mark a bit.
func galleryViewedEntries(galleries map[string]gallery) []galleryViewedEntry {
	keys := galleryKeyOrder(galleries)
	var out []galleryViewedEntry
	for _, view := range keys {
		g := galleries[view]
		if g.Type != 0 {
			continue
		}
		ordinal := 0
		for _, set := range g.Sets {
			for _, item := range set.Items {
				for _, name := range cgTokenNames(item.Payload) {
					ordinal++
					bit, ok := nativeViewedBit(ordinal)
					if !ok {
						continue
					}
					out = append(out, galleryViewedEntry{
						Bit: bit, View: view, Slot: item.Index, Index: ordinal, Name: name,
					})
				}
			}
		}
	}
	return out
}

// galleryViewedIndex maps an upper-cased image name to the first native bit
// that covers it. TYPE:0 pages can list the same composite name in several
// slots, but the executable marks every occurrence; import needs one
// representative bit per name and the first in file order is canonical.
func galleryViewedIndex(galleries map[string]gallery) map[string]int {
	index := make(map[string]int)
	for _, entry := range galleryViewedEntries(galleries) {
		key := strings.ToUpper(entry.Name)
		if _, seen := index[key]; seen {
			continue
		}
		index[key] = entry.Bit
	}
	return index
}

// galleryKeyOrder returns gallery section keys in original numeric order.
// The view table is written :VIEW_0, :VIEW_1, ... :VIEW_10; sorting those as
// plain strings would place VIEW_10 before VIEW_2 and reorder the viewed bank.
func galleryKeyOrder(galleries map[string]gallery) []string {
	keys := make([]string, 0, len(galleries))
	for key := range galleries {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		ai, aok := viewNumber(keys[i])
		bi, bok := viewNumber(keys[j])
		if aok && bok && ai != bi {
			return ai < bi
		}
		if aok != bok {
			// Numbered VIEW sections precede anything else.
			return aok
		}
		return keys[i] < keys[j]
	})
	return keys
}

// viewNumber extracts the trailing decimal of a "view_N" style key. A key
// without such a suffix has no defined position and falls back to name order.
func viewNumber(key string) (int, bool) {
	at := strings.LastIndexByte(key, '_')
	if at < 0 || at+1 >= len(key) {
		return 0, false
	}
	n, err := strconv.Atoi(key[at+1:])
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}
