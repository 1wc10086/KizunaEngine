package config

import (
	"bytes"
	"encoding/binary"
	"path/filepath"

	"kizuna/enginego/brand/softpal/format"
)

// palDllCandidates lists the path spellings seen across installations. The
// filesystem may or may not be case-sensitive, so every known case is tried.
var palDllCandidates = []string{
	"dll/Pal.dll",
	"dll/PAL.dll",
	"dll/pal.dll",
	"DLL/PAL.DLL",
	"Pal.dll",
	"PAL.dll",
}

// HasRegisteredDispatchExports reports whether a PAL.dll under root exports
// both functions of the registered-dispatch profile. Only the PE export name
// table is trusted: a matching filename or a plain string in the file could be
// a stale import or dead code, not a registered export.
func HasRegisteredDispatchExports(root string) bool {
	for _, name := range palDllCandidates {
		data, err := format.ReadAll(filepath.Join(root, name))
		if err != nil {
			continue
		}
		if hasExport(data, []byte("PalSystemPathInit")) &&
			hasExport(data, []byte("PalGetChangeWindowModeTime")) {
			return true
		}
	}
	return false
}

// hasExport collapses exportMatch's Option-like result: a malformed or
// truncated PE simply does not have the export.
func hasExport(data []byte, requested []byte) bool {
	matched, _ := exportMatch(data, requested)
	return matched
}

// exportMatch scans the PE32 export name table for requested. The second
// result is false when the structure could not be read (the Rust None);
// the first is false either for a readable non-match or an unreadable file.
func exportMatch(data []byte, requested []byte) (bool, bool) {
	if len(data) < 2 {
		return false, false
	}
	if data[0] != 'M' || data[1] != 'Z' {
		return false, true
	}
	pe32, ok := peDword(data, 0x3c)
	if !ok {
		return false, false
	}
	pe := int(pe32)
	signature, ok := readBytes(data, pe, 4)
	if !ok {
		return false, false
	}
	if !bytes.Equal(signature, []byte("PE\x00\x00")) {
		return false, true
	}
	optional := pe + 24
	magic, ok := peWord(data, optional)
	if !ok {
		return false, false
	}
	// 0x10b is PE32; PE32+ (0x20b) has a different directory layout.
	if magic != 0x10b {
		return false, true
	}
	sectionCount16, ok := peWord(data, pe+6)
	if !ok {
		return false, false
	}
	sectionCount := int(sectionCount16)
	optionalSize16, ok := peWord(data, pe+20)
	if !ok {
		return false, false
	}
	sectionStart := optional + int(optionalSize16)
	// A real PE has at most a handful of sections; the cap keeps a corrupt
	// header from making the loop below read arbitrary garbage.
	if sectionCount > 96 {
		return false, true
	}

	// toFile maps an RVA to a file offset through the section table.
	toFile := func(rva uint32) (int, bool) {
		for index := 0; index < sectionCount; index++ {
			section := sectionStart + index*40
			start, ok := peDword(data, section+12)
			if !ok {
				return 0, false
			}
			rawSize, ok := peDword(data, section+16)
			if !ok {
				return 0, false
			}
			if rva < start {
				continue
			}
			delta := rva - start
			if delta >= rawSize {
				continue
			}
			raw, ok := peDword(data, section+20)
			if !ok {
				return 0, false
			}
			sum := raw + delta
			if sum < raw {
				return 0, false
			}
			return int(sum), true
		}
		return 0, false
	}

	exportRVA, ok := peDword(data, optional+96)
	if !ok {
		return false, false
	}
	directory, ok := toFile(exportRVA)
	if !ok {
		return false, false
	}
	count32, ok := peDword(data, directory+24)
	if !ok {
		return false, false
	}
	count := int(count32)
	// NumberOfNames is bounded by what a sane linker emits.
	if count > 65536 {
		return false, true
	}
	namesRVA, ok := peDword(data, directory+32)
	if !ok {
		return false, false
	}
	names, ok := toFile(namesRVA)
	if !ok {
		return false, false
	}
	for index := 0; index < count; index++ {
		nameRVA, ok := peDword(data, names+index*4)
		if !ok {
			return false, false
		}
		offset, ok := toFile(nameRVA)
		if !ok {
			return false, false
		}
		name, ok := readBytes(data, offset, len(requested))
		if !ok || !bytes.Equal(name, requested) {
			continue
		}
		// Require the NUL terminator so "PalSystemPath" cannot match
		// "PalSystemPathInit".
		terminator, ok := readBytes(data, offset+len(requested), 1)
		if ok && terminator[0] == 0 {
			return true, true
		}
	}
	return false, true
}

// readBytes is a checked slice: every offset in a PE header is attacker- or
// corruption-controlled, so overflow and bounds are checked before slicing.
func readBytes(data []byte, offset, length int) ([]byte, bool) {
	if offset < 0 || length < 0 {
		return nil, false
	}
	end := offset + length
	if end < offset || end > len(data) {
		return nil, false
	}
	return data[offset:end], true
}

func peWord(data []byte, offset int) (uint16, bool) {
	raw, ok := readBytes(data, offset, 2)
	if !ok {
		return 0, false
	}
	return binary.LittleEndian.Uint16(raw), true
}

func peDword(data []byte, offset int) (uint32, bool) {
	raw, ok := readBytes(data, offset, 4)
	if !ok {
		return 0, false
	}
	return binary.LittleEndian.Uint32(raw), true
}
