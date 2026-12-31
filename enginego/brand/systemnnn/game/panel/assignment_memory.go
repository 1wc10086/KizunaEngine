package panel

// The six PC EXT payloads are plain value data with no native pointers.
// Zero-initialization is the verified PE zero-filled data tail before any map
// has run; Enter subsequently captures the original variable baselines.
type AssignmentMemory struct {
	PreviousCharacterState [29]int32 // Game EXT block 1, 116 bytes
	PreviousAreaState      [9]int32  // Game EXT block 2, 36 bytes
	AreaTarget             [9]int32  // Game EXT block 3, 36 bytes
	Origin                 [4]int32  // Game EXT block 4, 16 bytes
	Destination            [4]int32  // Game EXT block 5, 16 bytes
	Choosing               bool      // Game EXT block 6, 1 byte
	Resume                 bool      // Derived from block 6 on PC load; not another PC block.
	SuppressEntrance       bool      // Menu return only; PC load explicitly clears it.
}

// AssignmentBlocks is the raw PC EXT payload split into the six blocks.
type AssignmentBlocks [6][]byte

// AssignmentBlockSizes is the exact PC EXT layout, in block order.
var AssignmentBlockSizes = [6]int{116, 36, 36, 16, 16, 1}

// ExportAssignment serializes memory into the six PC EXT blocks. The integer
// blocks are little-endian int32 words; the boolean block is one byte.
func ExportAssignment(memory AssignmentMemory) AssignmentBlocks {
	return AssignmentBlocks{
		encodeInt32s(memory.PreviousCharacterState[:]),
		encodeInt32s(memory.PreviousAreaState[:]),
		encodeInt32s(memory.AreaTarget[:]),
		encodeInt32s(memory.Origin[:]),
		encodeInt32s(memory.Destination[:]),
		{boolByte(memory.Choosing)},
	}
}

// ImportAssignment validates and decodes the six PC EXT blocks. It returns
// false as a whole if any block has the wrong size, the choosing byte is not a
// PC boolean, or a destination/origin slot is out of range. The source blocks
// are never modified.
func ImportAssignment(blocks AssignmentBlocks) (AssignmentMemory, bool) {
	for i := range blocks {
		if len(blocks[i]) != AssignmentBlockSizes[i] {
			return AssignmentMemory{}, false
		}
	}
	if blocks[5][0] > 1 {
		return AssignmentMemory{}, false
	}
	var candidate AssignmentMemory
	decodeInt32s(blocks[0], candidate.PreviousCharacterState[:])
	decodeInt32s(blocks[1], candidate.PreviousAreaState[:])
	decodeInt32s(blocks[2], candidate.AreaTarget[:])
	decodeInt32s(blocks[3], candidate.Origin[:])
	decodeInt32s(blocks[4], candidate.Destination[:])
	candidate.Choosing = blocks[5][0] != 0
	// PC load derives resume from the saved choosing flag. SuppressEntrance is
	// deliberately not persisted: it exists only for a return from the system
	// menu and is cleared by a real PC load.
	candidate.Resume = candidate.Choosing
	if !validMemory(candidate) {
		return AssignmentMemory{}, false
	}
	return candidate, true
}

// validMemory checks the slots the PC later indexes as map destinations.
// Slot 2 is retained verbatim and never indexed, matching the original.
func validMemory(memory AssignmentMemory) bool {
	for _, i := range [3]int{0, 1, 3} {
		if memory.Origin[i] < 0 || memory.Origin[i] > 9 ||
			memory.Destination[i] < 0 || memory.Destination[i] > 9 {
			return false
		}
	}
	return true
}

func boolByte(value bool) byte {
	if value {
		return 1
	}
	return 0
}

// encodeInt32s writes little-endian words without unsafe.
func encodeInt32s(data []int32) []byte {
	bytes := make([]byte, len(data)*4)
	for i, value := range data {
		word := uint32(value)
		bytes[i*4] = byte(word)
		bytes[i*4+1] = byte(word >> 8)
		bytes[i*4+2] = byte(word >> 16)
		bytes[i*4+3] = byte(word >> 24)
	}
	return bytes
}

// decodeInt32s reads little-endian words. The guard is defensive: callers
// validate the block size first, so it never fires in normal use.
func decodeInt32s(bytes []byte, data []int32) {
	if len(bytes) != len(data)*4 {
		return
	}
	for i := range data {
		word := uint32(bytes[i*4]) | uint32(bytes[i*4+1])<<8 |
			uint32(bytes[i*4+2])<<16 | uint32(bytes[i*4+3])<<24
		data[i] = int32(word)
	}
}
