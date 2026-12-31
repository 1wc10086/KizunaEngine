package runtime

import "kizuna/enginego/brand/systemnnn/script"

// Chart progress storage limits and layouts.
const (
	// MaxProgressSlots is the verified chart slot capacity.
	MaxProgressSlots = 256 * 1024
	// MaxSelectionWords is SelectionWords(MaxProgressSlots).
	MaxSelectionWords = (MaxProgressSlots/32 + 3) &^ 3

	// LegacyChart storage is the original fixed-size plot layout.
	LegacySlotCapacity   = 10000
	LegacySelectionWords = 320
	LegacySeenBytes      = 10004
)

// ChartStorageLayout selects standard or legacy chart storage.
type ChartStorageLayout int

const (
	ChartStorageStandard ChartStorageLayout = iota
	ChartStorageLegacy
)

// MoveRoadBytes is the aligned one-byte-per-slot road table size.
func MoveRoadBytes(slots int) int { return (slots + 15) &^ 15 }

// SelectionWords is the four-word-aligned bit table size for slots bits.
func SelectionWords(slots int) int { return ((slots+31)/32 + 3) &^ 3 }

// ValidProgressExtent checks a seen/traversed byte table against a layout.
func ValidProgressExtent(slots, seen int, layout ChartStorageLayout) bool {
	if layout == ChartStorageLegacy {
		return slots == LegacySlotCapacity && seen == LegacySeenBytes
	}
	return slots >= 0 && slots <= MaxProgressSlots && seen == (slots+3)&^3
}

// ValidSelectionExtent checks a selection word table against a layout.
func ValidSelectionExtent(slots, words int, layout ChartStorageLayout) bool {
	if layout == ChartStorageLegacy {
		return slots == LegacySlotCapacity && words == LegacySelectionWords
	}
	return slots > 0 && slots <= MaxProgressSlots && words == SelectionWords(slots)
}

// ChartProgress is one byte per source node in each of the original
// mita/tsuka tables: seen route flags and traversed edge flags.
type ChartProgress struct {
	Seen      []byte
	Traversed []byte
}

// ChartSelectionSeed is the persistent can-select bit table.
type ChartSelectionSeed struct {
	Slots   int
	Enabled []script.Word
}
