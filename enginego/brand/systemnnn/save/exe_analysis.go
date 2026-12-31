package save

// PE32 x86 analysis, ported from platform/scene/src/exe_analysis.cpp.
//
// The scanner never executes the game. It follows the PE headers, then looks
// for SystemNNN's write-header construction patterns in executable sections
// to recover: layer record count, MESSAGE width, GAMESTATUS extent, OKIKAE
// registration, system archive version and EXT block sizes.
//
// Every read is bounded by the section/table extents. Malformed headers make
// the whole image unusable (returning nil), while an unrecognized pattern
// simply leaves the corresponding field unknown.

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"os"
	"path/filepath"
)

const (
	peMaxExecutableBytes = 32 * 1024 * 1024
	peMaxDirectoryBytes  = 64 * 1024 * 1024
)

func peContains(size, offset, length int) bool {
	return offset >= 0 && length >= 0 && offset <= size && length <= size-offset
}

// peWord reads a little-endian word. Callers always bound the offset first;
// an out-of-range read yields zero rather than panicking.
func peWord(data []byte, offset int) uint32 {
	if !peContains(len(data), offset, 4) {
		return 0
	}
	return binary.LittleEndian.Uint32(data[offset:])
}

func peHalf(data []byte, offset int) uint16 {
	if !peContains(len(data), offset, 2) {
		return 0
	}
	return binary.LittleEndian.Uint16(data[offset:])
}

type peSection struct {
	offset, size int
	address      uint32
	executable   bool
}

func (s peSection) includes(at, length int) bool {
	return at >= s.offset && peContains(s.size, at-s.offset, length)
}

// peSections validates the PE32 headers and returns non-empty sections.
// Overlapping file or virtual ranges, 64-bit images and DLLs are rejected.
func peSections(data []byte) []peSection {
	if len(data) < 64 || len(data) > peMaxExecutableBytes || peHalf(data, 0) != 0x5a4d {
		return nil
	}
	pe := int(peWord(data, 60))
	if !peContains(len(data), pe, 24) || peWord(data, pe) != 0x4550 || peHalf(data, pe+4) != 0x14c {
		return nil
	}
	characteristics := peHalf(data, pe+22)
	if characteristics&0x0002 == 0 || characteristics&0x2000 != 0 {
		return nil
	}
	count := int(peHalf(data, pe+6))
	optionalSize := int(peHalf(data, pe+20))
	optional := pe + 24
	if count == 0 || count > 96 || optionalSize < 96 ||
		!peContains(len(data), optional, optionalSize) || peHalf(data, optional) != 0x10b {
		return nil
	}
	table := optional + optionalSize
	if !peContains(len(data), table, count*40) {
		return nil
	}
	base := uint64(peWord(data, optional+28))
	entry := base + uint64(peWord(data, optional+16))
	result := make([]peSection, 0, count)
	executableEntry := false
	for i := 0; i < count; i++ {
		at := table + i*40
		size := int(peWord(data, at+16))
		if size == 0 {
			continue
		}
		offset := int(peWord(data, at+20))
		address := base + uint64(peWord(data, at+12))
		if offset < table+count*40 || !peContains(len(data), offset, size) ||
			address+uint64(size) > uint64(math.MaxUint32)+1 {
			return nil
		}
		for _, previous := range result {
			if offset < previous.offset+previous.size && previous.offset < offset+size {
				return nil
			}
			if address < uint64(previous.address)+uint64(previous.size) &&
				uint64(previous.address) < address+uint64(size) {
				return nil
			}
		}
		executable := peWord(data, at+36)&0x20000000 != 0
		if executable && entry >= address && entry < address+uint64(size) {
			executableEntry = true
		}
		result = append(result, peSection{offset: offset, size: size, address: uint32(address), executable: executable})
	}
	if !executableEntry {
		return nil
	}
	return result
}

func peModrmLength(data []byte, code peSection, at int) int {
	if !code.includes(at, 1) {
		return 0
	}
	modrm := data[at]
	mod, rm := modrm>>6, modrm&7
	if mod == 3 {
		return 1
	}
	sib := 0
	if rm == 4 {
		sib = 1
	}
	if !code.includes(at, 1+sib) {
		return 0
	}
	noBase := mod == 0 && (rm == 5 || (sib != 0 && data[at+1]&7 == 5))
	disp := 0
	if noBase || mod == 2 {
		disp = 4
	} else if mod == 1 {
		disp = 1
	}
	if code.includes(at, 1+sib+disp) {
		return 1 + sib + disp
	}
	return 0
}

// peSizeInstructionLength decodes only the bounded, straight-line subset used
// to follow a stack-local size. Unsupported opcodes return 0 (unknown).
func peSizeInstructionLength(data []byte, code peSection, at int) int {
	if !code.includes(at, 1) {
		return 0
	}
	op := data[at]
	if (op >= 0x40 && op <= 0x5f) || op == 0x90 {
		return 1
	}
	if op == 0x6a {
		if code.includes(at, 2) {
			return 2
		}
		return 0
	}
	if op == 0x68 || op == 0xe8 || (op >= 0xb8 && op <= 0xbf) {
		if code.includes(at, 5) {
			return 5
		}
		return 0
	}
	wide := op == 0x0f
	if wide && (!code.includes(at, 2) ||
		(data[at+1] != 0xb6 && data[at+1] != 0xb7 && data[at+1] != 0xbe && data[at+1] != 0xbf)) {
		return 0
	}
	if !wide && op != 0x8b && op != 0x89 && op != 0x8d && op != 0x31 && op != 0x33 &&
		op != 0x81 && op != 0x83 && op != 0xc7 && op != 0xff {
		return 0
	}
	prefix := 1
	if wide {
		prefix = 2
	}
	modrm := peModrmLength(data, code, at+prefix)
	if modrm == 0 {
		return 0
	}
	if op == 0xff {
		group := (data[at+1] >> 3) & 7
		if group != 2 && group != 6 { // CALL and PUSH only; no JMP.
			return 0
		}
	}
	if op == 0xc7 && data[at+1]&0x38 != 0 {
		return 0
	}
	immediate := 0
	if op == 0x81 || op == 0xc7 {
		immediate = 4
	} else if op == 0x83 {
		immediate = 1
	}
	length := prefix + modrm + immediate
	if code.includes(at, length) {
		return length
	}
	return 0
}

// peStackSizeConstant follows a stack local from the function prologue and
// returns the constant last stored there, or nil when it escapes/changes.
func peStackSizeConstant(data []byte, code peSection, end int, local byte) *uint32 {
	begin := code.offset
	if end-code.offset > 1024 {
		begin = end - 1024
	}
	prologue := -1
	for at := begin; at+3 <= end; at++ {
		if data[at] == 0x55 && data[at+1] == 0x8b && data[at+2] == 0xec {
			prologue = at
		}
	}
	if prologue < 0 {
		return nil
	}
	var value *uint32
	for at := prologue + 3; at < end; {
		length := peSizeInstructionLength(data, code, at)
		if length == 0 || length > end-at {
			return nil
		}
		op := data[at]
		// A changed EBP would make later stack displacements refer elsewhere.
		if op == 0x45 || op == 0x4d || op == 0x5d || op == 0xbd {
			return nil
		}
		mr := byte(0)
		if length > 1 {
			if op == 0x0f {
				mr = data[at+2]
			} else {
				mr = data[at+1]
			}
		}
		if ((op == 0x8b || op == 0x8d || op == 0x33 || op == 0x0f) && (mr>>3)&7 == 5) ||
			((op == 0x89 || op == 0x31 || op == 0x81 || op == 0x83 || op == 0xc7) && mr&0xc7 == 0xc5) {
			return nil
		}
		if length >= 3 && op != 0x0f && (mr&0xc7 == 0x45 || mr&0xc7 == 0x85) {
			var offset int32
			if mr&0xc0 == 0x40 {
				offset = int32(int8(data[at+2]))
			} else {
				offset = int32(peWord(data, at+2))
			}
			target := int32(int8(local))
			if op == 0x8d && offset == target {
				return nil // Address escapes; a call could overwrite the local.
			}
			if int64(offset) < int64(target)+4 && int64(target) < int64(offset)+4 {
				if op == 0xc7 && offset == target {
					v := peWord(data, at+length-4)
					value = &v
				} else if op == 0xc7 || op == 0x89 || op == 0x31 || op == 0x81 || op == 0x83 {
					value = nil
				}
			}
		}
		at += length
	}
	return value
}

// peScheduledHeaderSize handles early MSVC builds that schedule ALU/MOV
// instructions between the four MakeHeader pushes (name,type,size,header) and
// the CALL.
func peScheduledHeaderSize(data []byte, code peSection, reference int, typ uint) *uint32 {
	if reference <= code.offset || !code.includes(reference, 10) || data[reference-1] != 0x68 {
		return nil
	}
	at := reference + 4
	seenType, seenDest := false, false
	var pushedSize *uint32
	for step := 0; step < 32; step++ {
		if !code.includes(at, 1) {
			return nil
		}
		op := data[at]
		if op == 0xe8 {
			if code.includes(at, 5) && seenType && pushedSize != nil && seenDest {
				return pushedSize
			}
			return nil
		}
		if op == 0x6a {
			if !code.includes(at, 2) || seenType || data[at+1] != byte(typ) {
				return nil
			}
			seenType = true
			at += 2
			continue
		}
		if op == 0x68 {
			if !code.includes(at, 5) || !seenType || pushedSize != nil {
				return nil
			}
			v := peWord(data, at+1)
			pushedSize = &v
			at += 5
			continue
		}
		if op >= 0x50 && op <= 0x57 {
			if !seenType || pushedSize == nil || seenDest {
				return nil
			}
			seenDest = true
			at++
			continue
		}
		if op >= 0x40 && op <= 0x4f {
			at++
			continue
		}
		if op == 0x0d || op == 0x25 || op == 0x35 {
			if !code.includes(at, 5) {
				return nil
			}
			at += 5
			continue
		}
		if op == 0x31 || op == 0x33 || op == 0x89 || op == 0x8b || op == 0x8d {
			length := peModrmLength(data, code, at+1)
			if length == 0 {
				return nil
			}
			at += 1 + length
			continue
		}
		if op == 0x81 || op == 0xc7 {
			length := peModrmLength(data, code, at+1)
			if length == 0 || !code.includes(at, 1+length+4) {
				return nil
			}
			at += 1 + length + 4
			continue
		}
		if op == 0x83 {
			length := peModrmLength(data, code, at+1)
			if length == 0 || !code.includes(at, 1+length+1) {
				return nil
			}
			at += 1 + length + 1
			continue
		}
		if op == 0x0f && code.includes(at, 2) &&
			(data[at+1] == 0xb6 || data[at+1] == 0xb7 || data[at+1] == 0xbe || data[at+1] == 0xbf) {
			length := peModrmLength(data, code, at+2)
			if length == 0 {
				return nil
			}
			at += 2 + length
			continue
		}
		if op == 0x66 && code.includes(at, 2) && (data[at+1] == 0x89 || data[at+1] == 0x8b) {
			length := peModrmLength(data, code, at+2)
			if length == 0 {
				return nil
			}
			at += 2 + length
			continue
		}
		return nil
	}
	return nil
}

// peCalledHeaderSize handles "PUSH name; PUSH type; ...; CALL MakeHeader" and
// falls back to the scheduled form for older compilers.
func peCalledHeaderSize(data []byte, image []peSection, code peSection, reference int, typ uint) *uint32 {
	if reference <= code.offset || !code.includes(reference, 10) || data[reference-1] != 0x68 {
		return nil
	}
	if data[reference+4] != 0x6a || data[reference+5] != byte(typ) {
		return peScheduledHeaderSize(data, code, reference, typ)
	}
	argument := reference + 6
	if code.includes(argument, 13) && data[argument] == 0x68 &&
		data[argument+5] >= 0x50 && data[argument+5] <= 0x57 && data[argument+8] == 0xe8 {
		v := peWord(data, argument+1)
		return &v
	}
	if !code.includes(argument, 4) || data[argument] != 0x8b || data[argument+1]&0xc7 != 0x45 ||
		data[argument+3] != 0x50+(data[argument+1]>>3)&7 {
		return peScheduledHeaderSize(data, code, reference, typ)
	}
	local := data[argument+2]
	// The pointer argument can be a member load or an address calculation;
	// do not assume CALL is at one fixed offset after PUSH size.
	destinations := 0
	for at := argument + 4; at-argument < 48; {
		if !code.includes(at, 1) {
			break
		}
		if data[at] == 0xe8 {
			if destinations == 1 && peCallsMakeHeader(data, image, code, at) {
				if size := peStackSizeConstant(data, code, reference-1, local); size != nil {
					return size
				}
			}
			break
		}
		if data[at] >= 0x50 && data[at] <= 0x57 {
			destinations++
		} else if data[at] != 0x8b && data[at] != 0x8d && data[at] != 0x83 {
			break
		}
		length := peSizeInstructionLength(data, code, at)
		if length == 0 || destinations > 1 {
			break
		}
		at += length
	}
	return nil
}

func peStoresName(data []byte, code peSection, reference int, base uint) bool {
	next := reference + 4
	if !code.includes(next, 5) {
		return false
	}
	if reference > code.offset && data[reference-1] == 0xa1 {
		return data[next] == 0x89 && data[next+1] == 0x40+byte(base) && data[next+2] == 16
	}
	// MOVQ xmmN,[name], followed by MOVQ [header+16],xmmN.
	if reference >= code.offset+4 && data[reference-4] == 0xf3 && data[reference-3] == 0x0f &&
		data[reference-2] == 0x7e && data[reference-1]&0xc7 == 5 {
		reg := (data[reference-1] >> 3) & 7
		return data[next] == 0x66 && data[next+1] == 0x0f && data[next+2] == 0xd6 &&
			data[next+3] == 0x40+(reg<<3)+byte(base) && data[next+4] == 16
	}
	return false
}

// peInlineHeaderSize handles optimized builds that inline MakeHeader and
// copy the name into that header.
func peInlineHeaderSize(data []byte, code peSection, reference int, typ uint) *uint32 {
	begin := code.offset
	if reference-code.offset > 64 {
		begin = reference - 64
	}
	for at := begin; at+27 <= reference; at++ {
		if data[at] != 0xc7 || data[at+1] > 7 || data[at+1] == 4 || data[at+1] == 5 {
			continue
		}
		base := data[at+1]
		if data[at+6] != 0xc7 || data[at+7] != 0x40+base || data[at+8] != 4 || peWord(data, at+9) != uint32(typ) ||
			data[at+13] != 0xc7 || data[at+14] != 0x40+base || data[at+15] != 8 || peWord(data, at+16) != 0 ||
			data[at+20] != 0xc7 || data[at+21] != 0x40+base || data[at+22] != 12 || peWord(data, at+23) != 0 ||
			!peStoresName(data, code, reference, uint(base)) {
			continue
		}
		v := peWord(data, at+2)
		return &v
	}
	return nil
}

type peBlockSize struct {
	size      *uint32
	ambiguous bool
}

// peWrittenBlockSize finds MakeHeader calls for one block name and recovers
// the size operand. Multiple disagreeing sizes are ambiguous.
func peWrittenBlockSize(data []byte, image []peSection, name string, typ uint) peBlockSize {
	var result peBlockSize
	names := 0
	needle := []byte(name)
	for _, section := range image {
		body := data[section.offset : section.offset+section.size]
		for search := 0; ; {
			offset := bytes.Index(body[search:], needle)
			if offset < 0 {
				break
			}
			offset += search
			names++
			if names > 32 {
				return peBlockSize{ambiguous: true}
			}
			address := section.address + uint32(offset)
			var pointer [4]byte
			for i := 0; i < 4; i++ {
				pointer[i] = byte(address >> (8 * uint(i)))
			}
			for _, code := range image {
				if !code.executable {
					continue
				}
				codeBody := data[code.offset : code.offset+code.size]
				for refSearch := 0; ; {
					ref := bytes.Index(codeBody[refSearch:], pointer[:])
					if ref < 0 {
						break
					}
					ref += refSearch
					reference := code.offset + ref
					size := peCalledHeaderSize(data, image, code, reference, typ)
					if size == nil {
						size = peInlineHeaderSize(data, code, reference, typ)
					}
					if size != nil {
						if result.size != nil && *result.size != *size {
							return peBlockSize{ambiguous: true}
						}
						result.size = size
					}
					refSearch = ref + 1
				}
			}
			search = offset + 1
		}
	}
	return result
}

type peLayerLayout int

const (
	peLayerUnknown peLayerLayout = iota
	peLayerClassic
	peLayerExpanded
	peLayerConflict
)

func peImageLayerLayout(data []byte, image []peSection) peLayerLayout {
	effects := peWrittenBlockSize(data, image, "EFFECT\x00", 5)
	filenames := peWrittenBlockSize(data, image, "EFFECTFILENAME\x00", 6)
	if effects.ambiguous || filenames.ambiguous {
		return peLayerConflict
	}
	if effects.size != nil && filenames.size != nil &&
		int(*effects.size) == PCHeaderSize+PCClassicLayerCount*PCEffectSize &&
		int(*filenames.size) == PCHeaderSize+PCClassicLayerCount*PCFilenameSize {
		return peLayerClassic
	}
	if effects.size != nil && filenames.size != nil &&
		int(*effects.size) == PCHeaderSize+PCLayerCount*PCEffectSize &&
		int(*filenames.size) == PCHeaderSize+PCLayerCount*PCFilenameSize {
		return peLayerExpanded
	}
	if effects.size != nil || filenames.size != nil {
		return peLayerConflict
	}
	return peLayerUnknown
}

// peImageOkikae recognizes the CAutoSaveDataList name table (fixed 32-byte
// names with a reserved first entry and an empty sentinel). A loose string
// match could hit the unrelated "okikae" configuration key instead.
func peImageOkikae(data []byte, image []peSection) *bool {
	var prefix [64]byte
	copy(prefix[0:], "dummy")
	copy(prefix[32:], "face")
	var okikae [32]byte
	copy(okikae[:], "okikae")
	var empty [32]byte
	firstTwo := prefix[:]
	terminator := empty[:]
	name := okikae[:]
	var found *bool
	for _, section := range image {
		if section.executable {
			continue
		}
		body := data[section.offset : section.offset+section.size]
		for search := 0; ; {
			pos := bytes.Index(body[search:], firstTwo)
			if pos < 0 {
				break
			}
			pos += search
			if found != nil {
				return nil
			}
			third := boundedSubstr(body, pos+len(firstTwo), 32)
			if bytes.Equal(third, terminator) {
				value := false
				found = &value
			} else if bytes.Equal(third, name) && bytes.Equal(boundedSubstr(body, pos+len(firstTwo)+32, 32), terminator) {
				value := true
				found = &value
			} else {
				return nil
			}
			search = pos + 1
		}
	}
	return found
}

// boundedSubstr mirrors std::string_view::substr: positions past the end
// clamp instead of panicking.
func boundedSubstr(data []byte, start, length int) []byte {
	if start < 0 {
		start = 0
	}
	if start > len(data) {
		start = len(data)
	}
	end := start + length
	if end > len(data) {
		end = len(data)
	}
	return data[start:end]
}

func peLoadsSystemStem(data []byte, image []peSection, stem string) bool {
	matches := 0
	needle := []byte(stem)
	for _, section := range image {
		if section.executable {
			continue
		}
		body := data[section.offset : section.offset+section.size]
		for search := 0; ; {
			pos := bytes.Index(body[search:], needle)
			if pos < 0 {
				break
			}
			pos += search
			matches++
			if matches > 32 {
				return false
			}
			search = pos + 1
			if pos != 0 && body[pos-1] != 0 {
				continue
			}
			address := section.address + uint32(pos)
			var pointer [4]byte
			for i := 0; i < 4; i++ {
				pointer[i] = byte(address >> (8 * uint(i)))
			}
			for _, code := range image {
				if !code.executable {
					continue
				}
				codeBody := data[code.offset : code.offset+code.size]
				for refSearch := 0; ; {
					ref := bytes.Index(codeBody[refSearch:], pointer[:])
					if ref < 0 {
						break
					}
					ref += refSearch
					at := code.offset + ref
					if ref != 0 && data[at-1] >= 0xb8 && data[at-1] <= 0xbf {
						return true
					}
					// Older constructors store the address directly in the
					// save-name member: MOV dword ptr [register+disp32],imm32.
					if ref >= 6 && data[at-6] == 0xc7 && data[at-5]&0xf8 == 0x80 && data[at-5]&7 != 4 {
						return true
					}
					refSearch = ref + 1
				}
			}
		}
	}
	return false
}

func peImageSystemSaveVersion(data []byte, image []peSection) *int {
	// The constructor references the normal and trial names of one
	// generation. Other generation names may still be present in data.
	normal := [3]string{"sysfile\x00", "sysfile2\x00", "sysfile3\x00"}
	trial := [3]string{"tsysfile\x00", "tsysfile2\x00", "tsysfile3\x00"}
	var version *int
	for i := 0; i < len(normal); i++ {
		if !peLoadsSystemStem(data, image, normal[i]) || !peLoadsSystemStem(data, image, trial[i]) {
			continue
		}
		if version != nil {
			return nil
		}
		value := i + 1
		version = &value
	}
	return version
}

// peInstructions matches a bounded compiler instruction sequence. A negative
// pattern value is a wildcard (address or displacement operand).
func peInstructions(data []byte, code peSection, at int, pattern []int) bool {
	if !code.includes(at, len(pattern)) {
		return false
	}
	for _, value := range pattern {
		if value >= 0 && int(data[at]) != value {
			return false
		}
		at++
	}
	return true
}

type pePosition struct {
	section peSection
	offset  int
}

func peFindPosition(image []peSection, address uint32, length int, executable *bool) (pePosition, bool) {
	for _, section := range image {
		if executable != nil && section.executable != *executable {
			continue
		}
		if address >= section.address && peContains(section.size, int(address-section.address), length) {
			return pePosition{section: section, offset: section.offset + int(address-section.address)}, true
		}
	}
	return pePosition{}, false
}

func peCallTarget(data []byte, code peSection, call int) (uint32, bool) {
	if !code.includes(call, 5) || data[call] != 0xe8 {
		return 0, false
	}
	target := int64(code.address) + int64(call-code.offset) + 5 + int64(int32(peWord(data, call+1)))
	if target < 0 || target > math.MaxUint32 {
		return 0, false
	}
	return uint32(target), true
}

func peCallsMakeHeader(data []byte, image []peSection, code peSection, call int) bool {
	target, ok := peCallTarget(data, code, call)
	if !ok {
		return false
	}
	executable := true
	callee, ok := peFindPosition(image, target, 1, &executable)
	if !ok {
		return false
	}
	at := callee.offset
	section := callee.section
	// MakeHeader(header, size, type, name): size -> +0, type -> +4.
	return peInstructions(data, section, at, []int{0x8b, 0x44, 0x24, 4, 0x8b, 0x4c, 0x24, 8, 0x8b, 0x54, 0x24, 12, 0x56, 0x89, 8, 0x89, 0x50, 4}) ||
		peInstructions(data, section, at, []int{0x55, 0x8b, 0xec, 0x83, 0xec, 12, 0x89, 0x4d, 0xf4, 0x8b, 0x45, 8,
			0x89, 0x45, 0xf8, 0x8b, 0x4d, 0xf8, 0x8b, 0x55, 12, 0x89, 0x11, 0x8b, 0x45, 0xf8, 0x8b, 0x4d, 16, 0x89, 0x48, 4})
}

func peExtensionWriterBase(data []byte, image []peSection, code peSection, ref int) *uint8 {
	if ref < code.offset+7 {
		return nil
	}
	// Unoptimized MSVC: EXT(index+1), then MakeHeader(...,index+base,...).
	if peInstructions(data, code, ref-7, []int{0x8b, 0x55, 8, 0x83, 0xc2, 1, 0x52}) &&
		peInstructions(data, code, ref+5, []int{0x8d, 0x45, 0xd8, 0x50, 0xff, 0x15, -1, -1, -1, -1, 0x83, 0xc4, 12,
			0x8d, 0x4d, 0xd8, 0x51, 0x8b, 0x55, 8, 0x83, 0xc2, -1, 0x52, 0x8b, 0x45, 0xd4, 0x50,
			0x8b, 0x4d, 0xd0, 0x8b, 0x91, -1, -1, -1, -1, 0x52, 0x8b, 0x4d, 0xd0, 0xe8}) &&
		peCallsMakeHeader(data, image, code, ref+46) {
		v := data[ref+27]
		return &v
	}
	// Older optimized MSVC keeps the zero-based index in EBP.
	if ref >= code.offset+8 &&
		peInstructions(data, code, ref-8, []int{0x8d, 0x45, 1, 0x8d, 0x4c, 0x24, 16, 0x50}) &&
		peInstructions(data, code, ref+5, []int{0x51, 0xff, 0x15, -1, -1, -1, -1, 0x8b, 0x8e, -1, -1, -1, -1,
			0x83, 0xc4, 12, 0x8d, 0x54, 0x24, 16, 0x8d, 0x45, -1, 0x52, 0x50, 0x53, 0x51, 0x8b, 0xce, 0xe8}) &&
		peCallsMakeHeader(data, image, code, ref+34) {
		v := data[ref+27]
		return &v
	}
	// Inlined header: index in EBX, name buffer EBP-36, type stored at +4.
	if peInstructions(data, code, ref-7, []int{0x8d, 0x43, 1, 0x50, 0x8d, 0x45, 0xdc}) &&
		peInstructions(data, code, ref+5, []int{0x50, 0xff, 0x15, -1, -1, -1, -1, 0x8b, 0x8e, -1, -1, -1, -1,
			0x8d, 0x43, -1, 0x89, 0x41, 4, 0x8d, 0x51, 16, 0x89, 0x39,
			0xc7, 0x41, 8, 0, 0, 0, 0, 0xc7, 0x41, 12, 0, 0, 0, 0, 0x8d, 0x45, 0xdc}) {
		v := data[ref+20]
		return &v
	}
	// Newer optimized MSVC computes type first: ESI=index+base; wsprintf gets
	// ESI+(1-base). Verify both arithmetic operands agree.
	if ref >= code.offset+10 &&
		peInstructions(data, code, ref-10, []int{0x8d, 0x73, -1, 0x8d, 0x46, -1, 0x50, 0x8d, 0x45, 0xdc}) &&
		peInstructions(data, code, ref+5, []int{0x50, 0xff, 0x15, -1, -1, -1, -1, 0x8b, 0x87, -1, -1, -1, -1, 0x0f, 0x57, 0xc0,
			0x8b, 0x8d, -1, -1, -1, -1, 0x83, 0xc4, 24, 0x89, 0x70, 4, 0x8d, 0x50, 16, 0x89, 8,
			0xc7, 0x40, 8, 0, 0, 0, 0, 0xc7, 0x40, 12, 0, 0, 0, 0, 0x8d, 0x45, 0xdc, 0x0f, 0x11, 2}) &&
		int(data[ref-8])+int(int8(data[ref-5])) == 1 {
		v := data[ref-8]
		return &v
	}
	return nil
}

func peExtensionSaveSlot(data []byte, code peSection, ref int) *uint32 {
	at := ref + 51
	// The unoptimized writer passes the payload pointer and index to
	// GetExtDataForSaveGeneral.
	if !peInstructions(data, code, at, []int{0x8b, 0x45, 0xd0, 0x8b, 0x88, -1, -1, -1, -1, 0x89, 0x4d, 0xfc,
		0x8b, 0x55, 0xfc, 0x83, 0xc2, 32, 0x89, 0x55, 0xfc, 0x8b, 0x45, 8, 0x50, 0x8b, 0x4d, 0xfc, 0x51,
		0x8b, 0x55, 0xd0, 0x8b, 0x42, 4, 0x8b, 0x4d, 0xd0, 0x8b, 0x49, 4, 0x8b, 0x10, 0x8b, 0x82, -1, -1, -1, -1, 0xff, 0xd0}) {
		return nil
	}
	slot := peWord(data, at+45)
	if peWord(data, at+5) != peWord(data, ref+38) || slot < 4 || slot > 4096 || slot%4 != 0 {
		return nil
	}
	return &slot
}

func peExtensionSaveDispatch(data []byte, dispatch pePosition, privateSlot uint32) bool {
	code := dispatch.section
	start := dispatch.offset
	if !peInstructions(data, code, start, []int{0x55, 0x8b, 0xec, 0x83, 0xec, 16, 0x89, 0x4d, 0xf0}) {
		return false
	}
	end := code.offset + code.size
	if start+256 < end {
		end = start + 256
	}
	for at := start + 9; at < end; at++ {
		if peInstructions(data, code, at, []int{0x8b, 0x4d, 12, 0x51, 0x8b, 0x55, 8, 0x52, 0x8b, 0x45, 0xf0, 0x8b, 0x10,
			0x8b, 0x4d, 0xf0, 0x8b, 0x82, -1, -1, -1, -1, 0xff, 0xd0, 0x8b, 0xe5, 0x5d, 0xc2, 8, 0}) &&
			peWord(data, at+18) == privateSlot {
			return true
		}
	}
	return false
}

func peExtensionSizeSwitch(data []byte, image []peSection, getter pePosition) ([]int, bool) {
	code := getter.section
	at := getter.offset
	// MSVC uses an unsigned bounds check, a jump table, and one shared return.
	if !peInstructions(data, code, at, []int{0x55, 0x8b, 0xec, 0x83, 0xec, 12, 0x89, 0x4d, 0xf8, 0xc7, 0x45, 0xfc, 0, 0, 0, 0,
		0x8b, 0x45, 8, 0x89, 0x45, 0xf4, 0x83, 0x7d, 0xf4, -1, 0x77, -1, 0x8b, 0x4d, 0xf4, 0xff, 0x24, 0x8d, -1, -1, -1, -1}) {
		return nil, false
	}
	count := uint(data[at+25]) + 1
	jump := data[at+27]
	if count > 128 || jump < 10 || jump > 127 {
		return nil, false
	}
	exit := at + 28 + int(jump)
	if !peInstructions(data, code, exit, []int{0x8b, 0x45, 0xfc, 0x8b, 0xe5, 0x5d, 0xc2, 4, 0}) {
		return nil, false
	}
	table, ok := peFindPosition(image, peWord(data, at+34), int(count)*4, nil)
	if !ok || (table.section == code && table.offset < exit+9) {
		return nil, false
	}
	result := make([]int, 0, count)
	executable := true
	for i := uint(0); i < count; i++ {
		entry, ok := peFindPosition(image, peWord(data, table.offset+int(i)*4), 7, &executable)
		if !ok || entry.section != code || entry.offset < at+38 || entry.offset+7 > exit ||
			!peInstructions(data, code, entry.offset, []int{0xc7, 0x45, 0xfc, -1, -1, -1, -1}) {
			return nil, false
		}
		branch := entry.offset + 7
		if branch != exit && (!peInstructions(data, code, branch, []int{0xeb, -1}) ||
			int64(branch+2)+int64(int8(data[branch+1])) != int64(exit)) {
			return nil, false
		}
		size := peWord(data, entry.offset+3)
		if uint64(size) > uint64(PCMaxExtensionPayload) {
			return nil, false
		}
		result = append(result, int(size))
	}
	return result, true
}

func peExtensionSizesFromTable(data []byte, image []peSection, table pePosition, slot uint) ([]int, bool) {
	executable := true
	dispatch, ok := peFindPosition(image, peWord(data, table.offset+int(slot)), 1, &executable)
	if !ok {
		return nil, false
	}
	getter, ok := peFindPosition(image, peWord(data, table.offset+int(slot)-4), 1, &executable)
	if !ok {
		return nil, false
	}
	writer, ok := peFindPosition(image, peWord(data, table.offset+int(slot)+8), 1, &executable)
	if !ok {
		return nil, false
	}
	get, save := getter.offset, writer.offset
	wrapper := func(function pePosition) bool {
		return peInstructions(data, function.section, function.offset, []int{0x55, 0x8b, 0xec, 0x83, 0xec, 8, 0x89, 0x4d, 0xf8,
			0x8b, 0x45, 0xf8, 0x8b, 0x88, -1, -1, -1, -1, 0x89, 0x4d, 0xfc})
	}
	if !wrapper(getter) || !wrapper(writer) || peWord(data, get+14) != peWord(data, save+14) ||
		!peInstructions(data, getter.section, get+21, []int{0x8b, 0x55, 8, 0x52, 0x8b, 0x4d, 0xfc, 0xe8, -1, -1, -1, -1, 0x8b, 0xe5, 0x5d, 0xc2, 4, 0}) ||
		!peInstructions(data, writer.section, save+21, []int{0x8b, 0x55, 12, 0x52, 0x8b, 0x45, 8, 0x50, 0x8b, 0x4d, 0xfc, 0xe8, -1, -1, -1, -1,
			0x8b, 0xe5, 0x5d, 0xc2, 8, 0}) || !peExtensionSaveDispatch(data, dispatch, uint32(slot)+8) {
		return nil, false
	}
	getterTarget, ok := peCallTarget(data, getter.section, get+28)
	if !ok {
		return nil, false
	}
	writerTarget, ok := peCallTarget(data, writer.section, save+32)
	if !ok {
		return nil, false
	}
	sizeFn, ok := peFindPosition(image, getterTarget, 1, &executable)
	if !ok {
		return nil, false
	}
	saveFn, ok := peFindPosition(image, writerTarget, 1, &executable)
	if !ok {
		return nil, false
	}
	code := saveFn.section
	start := saveFn.offset
	if !peInstructions(data, code, start, []int{0x55, 0x8b, 0xec, 0x83, 0xec, 12, 0x89, 0x4d, 0xf8}) {
		return nil, false
	}
	end := code.offset + code.size
	if start+256 < end {
		end = start + 256
	}
	// Verify the save handler calls this same getter with the original index
	// and passes the result to the payload copy.
	for at := start + 9; at < end; at++ {
		if peInstructions(data, code, at, []int{0x8b, 0x55, 12, 0x52, 0x8b, 0x4d, 0xf8, 0xe8, -1, -1, -1, -1, 0x50, 0x8b, 0x45, 0xfc, 0x50,
			0x8b, 0x4d, 8, 0x51, 0xe8, -1, -1, -1, -1, 0x83, 0xc4, 12, 0x8b, 0xe5, 0x5d, 0xc2, 8, 0}) {
			if target, ok := peCallTarget(data, code, at+7); ok && target == getterTarget {
				return peExtensionSizeSwitch(data, image, sizeFn)
			}
		}
	}
	return nil, false
}

func peImageExtensionSizes(data []byte, image []peSection, slot uint) []int {
	var result []int
	var examined []uint32
	for _, code := range image {
		if !code.executable {
			continue
		}
		for search := 0; ; {
			pos := bytes.IndexByte(data[code.offset+search:code.offset+code.size], 0xc7)
			if pos < 0 {
				break
			}
			pos += search
			at := code.offset + pos
			search = pos + 1
			// A constructor writes the vtable address through an object pointer.
			if !code.includes(at, 6) || data[at+1] > 7 || data[at+1] == 4 || data[at+1] == 5 {
				continue
			}
			address := peWord(data, at+2)
			if address%4 != 0 {
				continue
			}
			table, ok := peFindPosition(image, address, int(slot)+12, boolPtr(false))
			if !ok {
				continue
			}
			duplicate := false
			for _, seen := range examined {
				if seen == address {
					duplicate = true
					break
				}
			}
			if duplicate {
				continue
			}
			if len(examined) == 1024 {
				return nil
			}
			examined = append(examined, address)
			sizes, ok := peExtensionSizesFromTable(data, image, table, slot)
			if !ok {
				continue
			}
			if result != nil && !equalIntSlices(result, sizes) {
				return nil
			}
			result = sizes
		}
	}
	return result
}

func boolPtr(value bool) *bool { return &value }

type peExtensions struct {
	base  *uint32
	sizes []int
}

func peImageExtensions(data []byte, image []peSection) peExtensions {
	var result peExtensions
	var saveSlot *uint32
	conflictingSlots := false
	names, references := 0, 0
	format := []byte("EXT%d\x00")
	for _, section := range image {
		if section.executable {
			continue
		}
		body := data[section.offset : section.offset+section.size]
		for search := 0; ; {
			pos := bytes.Index(body[search:], format)
			if pos < 0 {
				break
			}
			pos += search
			search = pos + 1
			names++
			if names > 32 {
				return peExtensions{}
			}
			address := section.address + uint32(pos)
			push := [5]byte{0x68}
			for i := 0; i < 4; i++ {
				push[i+1] = byte(address >> (8 * uint(i)))
			}
			for _, code := range image {
				if !code.executable {
					continue
				}
				codeBody := data[code.offset : code.offset+code.size]
				for refSearch := 0; ; {
					ref := bytes.Index(codeBody[refSearch:], push[:])
					if ref < 0 {
						break
					}
					ref += refSearch
					refSearch = ref + 1
					references++
					if references > 128 {
						return peExtensions{}
					}
					base := peExtensionWriterBase(data, image, code, code.offset+ref)
					if base == nil {
						continue
					}
					if *base < PCMinLegacyExtensionCode || *base > 127 ||
						(result.base != nil && *result.base != uint32(*base)) {
						return peExtensions{}
					}
					value := uint32(*base)
					result.base = &value
					if slot := peExtensionSaveSlot(data, code, code.offset+ref); slot != nil {
						if saveSlot != nil && *saveSlot != *slot {
							conflictingSlots = true
						}
						saveSlot = slot
					}
				}
			}
		}
	}
	if saveSlot != nil && !conflictingSlots {
		result.sizes = peImageExtensionSizes(data, image, uint(*saveSlot))
	}
	return result
}

func equalIntPtr(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func equalUint32Ptr(a, b *uint32) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func equalBoolPtr(a, b *bool) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func equalIntSlices(a, b []int) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// readBoundedFile reads exactly size bytes and rejects a file that grew or
// shrank after the stat, so no unbounded read ever happens.
func readBoundedFile(path string, size int64, limit int64) ([]byte, error) {
	if size < 0 || size > limit {
		return nil, io.ErrUnexpectedEOF
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data := make([]byte, int(size))
	if size != 0 {
		if _, err := io.ReadFull(file, data); err != nil {
			return nil, err
		}
	}
	var extra [1]byte
	if n, err := file.Read(extra[:]); n != 0 || (err != nil && err != io.EOF) {
		return nil, io.ErrUnexpectedEOF
	}
	return data, nil
}

// AnalyzeExecutableSaveLayout scans the .exe files directly under root (up to
// 32 candidates, 32 MiB each, 64 MiB total). It returns an empty layout when
// nothing usable is found; a malformed PE image is skipped like the reference.
func AnalyzeExecutableSaveLayout(root string) ExecutableSaveLayout {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ExecutableSaveLayout{}
	}
	var result ExecutableSaveLayout
	candidates, totalBytes := 0, 0
	for _, entry := range entries {
		if asciiLower(filepath.Ext(entry.Name())) != ".exe" {
			continue
		}
		path := filepath.Join(root, entry.Name())
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		candidates++
		if candidates > 32 {
			return ExecutableSaveLayout{}
		}
		size := info.Size()
		if size < 64 || size > peMaxExecutableBytes {
			continue
		}
		if size > int64(peMaxDirectoryBytes-totalBytes) {
			return ExecutableSaveLayout{}
		}
		totalBytes += int(size)
		data, err := readBoundedFile(path, size, peMaxExecutableBytes)
		if err != nil {
			continue
		}
		image := peSections(data)
		layout := peImageLayerLayout(data, image)
		if layout == peLayerUnknown {
			continue
		}
		if layout == peLayerConflict {
			return ExecutableSaveLayout{}
		}
		count := uint(PCClassicLayerCount)
		if layout == peLayerExpanded {
			count = PCLayerCount
		}
		if result.LayerRecords != nil && *result.LayerRecords != count {
			return ExecutableSaveLayout{}
		}
		message := peWrittenBlockSize(data, image, "MESSAGE\x00", 7)
		var width *int
		if !message.ambiguous && message.size != nil {
			if value, ok := MessageWidthFromBlockSize(int(*message.size)); ok {
				width = &value
			}
		}
		status := peWrittenBlockSize(data, image, "GAMESTATUS\x00", 2)
		var statusBytes *int
		if !status.ambiguous && status.size != nil && SupportedPCStatusSize(int(*status.size)) {
			value := int(*status.size)
			statusBytes = &value
		}
		okikae := peImageOkikae(data, image)
		systemVersion := peImageSystemSaveVersion(data, image)
		extensions := peImageExtensions(data, image)
		if result.LayerRecords == nil {
			result.MessageWidth = width
			result.StatusBytes = statusBytes
			result.RegistersOkikae = okikae
			result.SystemSaveVersion = systemVersion
			result.ExtensionCodeBase = extensions.base
			result.ExtensionSizes = extensions.sizes
		} else {
			if !equalIntPtr(result.MessageWidth, width) {
				result.MessageWidth = nil
			}
			if !equalIntPtr(result.StatusBytes, statusBytes) {
				result.StatusBytes = nil
			}
			if !equalBoolPtr(result.RegistersOkikae, okikae) {
				result.RegistersOkikae = nil
			}
			if !equalIntPtr(result.SystemSaveVersion, systemVersion) {
				result.SystemSaveVersion = nil
			}
			if !equalUint32Ptr(result.ExtensionCodeBase, extensions.base) {
				result.ExtensionCodeBase = nil
			}
			if !equalIntSlices(result.ExtensionSizes, extensions.sizes) {
				result.ExtensionSizes = nil
			}
		}
		result.LayerRecords = &count
	}
	return result
}
