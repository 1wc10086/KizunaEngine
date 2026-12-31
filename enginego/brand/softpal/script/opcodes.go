package script

// PrimaryOpcode is one entry of the audited primary opcode table.
type PrimaryOpcode struct {
	Opcode uint16
	Name   string
	// Argc counts the 32-bit words that follow the opcode word.
	Argc uint8
}

// ExtKey identifies one extcall coordinate.
type ExtKey struct {
	Category uint16
	Index    uint16
}

// ExtOpcode is the metadata of one extcall coordinate.
type ExtOpcode struct {
	Key  ExtKey
	Name string
}

// PrimaryOpcodeMeta looks up a primary opcode.
func PrimaryOpcodeMeta(opcode uint16) (PrimaryOpcode, bool) {
	meta, ok := primaryMeta[opcode]
	return meta, ok
}

// ExtOpcodeMeta looks up extcall metadata.
func ExtOpcodeMeta(category, index uint16) (ExtOpcode, bool) {
	name, ok := extNames[ExtKey{Category: category, Index: index}]
	if !ok {
		return ExtOpcode{}, false
	}
	return ExtOpcode{Key: ExtKey{Category: category, Index: index}, Name: name}, true
}

// ExtName returns the reference name of an extcall, or "" when unnamed.
func ExtName(category, index uint16) string {
	return extNames[ExtKey{Category: category, Index: index}]
}

// ExtPopCount returns the audited number of VM stack values an extcall
// consumes, and whether a signature exists for it.
func ExtPopCount(category, index uint16) (uint8, bool) {
	pop, ok := sigPopCount[ExtKey{Category: category, Index: index}]
	return pop, ok
}

// SharedExtension marks reviewed wrappers also present in older-dispatch
// Sv20 builds. Detecting one of these instructions does not select the newer
// table for other coordinates, which can have different stack layouts.
func SharedExtension(category, index uint16) bool {
	switch category {
	case 2:
		return index == 47
	case 14:
		return index == 21 || index == 24
	case 18:
		return index == 54 || index == 89 || index == 91
	default:
		return false
	}
}
