package script

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// ErrPointTableMisaligned reports a Point.dat whose length is not a multiple of
// four; every entry is a little-endian u32 file offset.
var ErrPointTableMisaligned = errors.New("script: point table length is not a multiple of 4")

// PointIDOutOfRangeError reports a script jump target beyond the table.
type PointIDOutOfRangeError struct {
	PointID uint32
	Entries int
}

func (e *PointIDOutOfRangeError) Error() string {
	return fmt.Sprintf("script: point id %d out of range (%d entries)", e.PointID, e.Entries)
}

// PointTable maps 1-based script point ids to bytecode PCs.
//
// Why the table is indexed backwards: the original engine resolves id N as
// entries[len-N], i.e. point 1 is the LAST u32 in Point.dat. Callers only ever
// see the resolved PC, so the reversal lives here instead of leaking into the
// VM.
type PointTable struct {
	offsets []uint32
}

// ParsePointTable reads a Point.dat body.
func ParsePointTable(bytes []byte) (PointTable, error) {
	if len(bytes)%4 != 0 {
		return PointTable{}, ErrPointTableMisaligned
	}
	offsets := make([]uint32, 0, len(bytes)/4)
	for off := 0; off+4 <= len(bytes); off += 4 {
		offsets = append(offsets, binary.LittleEndian.Uint32(bytes[off:]))
	}
	return PointTable{offsets: offsets}, nil
}

// Len returns the number of points.
func (t PointTable) Len() int { return len(t.offsets) }

// IsEmpty reports whether the table has no entries.
func (t PointTable) IsEmpty() bool { return len(t.offsets) == 0 }

// RawOffsets returns the stored offsets in file order.
func (t PointTable) RawOffsets() []uint32 { return t.offsets }

// ResolveTargetPC maps a 1-based point id to a bytecode PC.
// Point 0 is the engine's "no target" sentinel and resolves to ok=false.
func (t PointTable) ResolveTargetPC(pointID uint32) (pc uint32, ok bool, err error) {
	if pointID == 0 {
		return 0, false, nil
	}
	entries := len(t.offsets)
	if uint64(pointID) > uint64(entries) {
		return 0, false, &PointIDOutOfRangeError{PointID: pointID, Entries: entries}
	}
	relative := t.offsets[entries-int(pointID)]
	if relative > ^uint32(0)-CodeBase {
		return 0, false, fmt.Errorf("script: point %d target 0x%08X overflows the program counter", pointID, relative)
	}
	return CodeBase + relative, true, nil
}
