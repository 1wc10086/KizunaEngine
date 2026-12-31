package format

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// The CG table (`#CGTABLE_FILENAME`, usually MODE.CGM): which images count
// as event CGs and which `intZ` flag records that each was seen.
//
// The container is not a .dbs database: it is the engine's own CGM format
// (crates/siglus_assets/src/cgm.rs), a 16-byte identifier (`CGTABLE` or
// `CGTABLE2`), a count and three reserved words, followed by a 256-byte XOR
// obfuscation and Siglus LZSS. Only what cgtable.rs consumes is ported:
// entries, flag lookup and totals. The name/flag lookup maps and the
// group-tree query accessors of CgTableData are left out; the group numbers
// themselves are still assigned so Entries matches the reference.

// cgCodeMax is the number of code/group slots per entry.
const cgCodeMax = 5

// cgNameLen is the fixed name field size in the expanded table.
const cgNameLen = 32

// CgEntry is one CG of the table.
type CgEntry struct {
	Name string
	Flag int32
	List int32
	Code [cgCodeMax]int32
	// Group is the group-tree index per code level ([-1; 5] before the
	// tree is built, like the reference).
	Group [cgCodeMax]int32
}

// CgTable is a parsed CG table. The zero value is empty: Total reports 0
// and Flag finds nothing.
type CgTable struct {
	entries []CgEntry
}

// Load parses a MODE.CGM file.
func (t *CgTable) Load(data []byte) error {
	entries, err := parseCGM(data)
	if err != nil {
		return err
	}
	t.entries = entries
	t.buildGroups()
	return nil
}

// Total is the number of CG entries.
func (t *CgTable) Total() int32 { return int32(len(t.entries)) }

// Flag returns the flag index of name (case-insensitive, extension
// ignored).
func (t *CgTable) Flag(name string) (int32, bool) {
	wanted := asciiUpper(stripExtension(name))
	for _, entry := range t.entries {
		if asciiUpper(stripExtension(entry.Name)) == wanted {
			return entry.Flag, true
		}
	}
	return 0, false
}

// Entries returns every entry, in list order.
func (t *CgTable) Entries() []CgEntry {
	out := make([]CgEntry, len(t.entries))
	copy(out, t.entries)
	return out
}

// Flags returns the flag number of every entry.
func (t *CgTable) Flags() []int32 {
	out := make([]int32, len(t.entries))
	for i := range t.entries {
		out[i] = t.entries[i].Flag
	}
	return out
}

func stripExtension(name string) string {
	name = strings.TrimSpace(name)
	dot := strings.LastIndexByte(name, '.')
	if dot >= 0 && len(name)-dot <= 4 {
		return name[:dot]
	}
	return name
}

// asciiUpper folds A-Z only: the reference uses to_ascii_uppercase, and
// Unicode folding would alter full-width names.
func asciiUpper(text string) string {
	hasLower := false
	for i := 0; i < len(text); i++ {
		if text[i] >= 'a' && text[i] <= 'z' {
			hasLower = true
			break
		}
	}
	if !hasLower {
		return text
	}
	out := []byte(text)
	for i := range out {
		if out[i] >= 'a' && out[i] <= 'z' {
			out[i] -= 'a' - 'A'
		}
	}
	return string(out)
}

// buildGroups assigns the group number of every entry. The reference keeps
// the tree for gallery queries; here only the side effect on entries is
// needed, so the root is discarded.
func (t *CgTable) buildGroups() {
	if len(t.entries) == 0 {
		return
	}
	sortList := make([]int, len(t.entries))
	for i := range sortList {
		sortList[i] = i
	}
	sort.SliceStable(sortList, func(a, b int) bool {
		lhs := &t.entries[sortList[a]]
		rhs := &t.entries[sortList[b]]
		for i := 0; i < cgCodeMax; i++ {
			if lhs.Code[i] != rhs.Code[i] {
				return lhs.Code[i] < rhs.Code[i]
			}
		}
		return lhs.List < rhs.List
	})
	root := cgGroupTree{subIndex: sortList[0]}
	code := [cgCodeMax]int32{-1, -1, -1, -1, -1}
	buildGroupTree(t.entries, sortList, &root, 0, &code, 0)
}

type cgGroupTree struct {
	subIndex int
	tree     []cgGroupTree
}

// buildGroupTree is the reference's create_group_tree_rec: it walks the
// code-sorted list and numbers each distinct code prefix at every level.
func buildGroupTree(entries []CgEntry, sortList []int, node *cgGroupTree, sortListIndex int, code *[cgCodeMax]int32, codeIndex int) {
	backup := sortListIndex
	end := sortListIndex
	for end < len(sortList) {
		sub := &entries[sortList[end]]
		loopOut := false
		for i := 0; i < codeIndex; i++ {
			if sub.Code[i] != code[i] {
				loopOut = true
				break
			}
		}
		if loopOut {
			break
		}
		end++
	}
	if backup >= end {
		return
	}

	groupCount := 0
	nowCode := int32(-1)
	for idx := backup; idx < end; idx++ {
		sub := &entries[sortList[idx]]
		if sub.Code[codeIndex] != nowCode || codeIndex == cgCodeMax-1 {
			nowCode = sub.Code[codeIndex]
			groupCount++
		}
	}
	if groupCount == 0 {
		return
	}

	node.tree = make([]cgGroupTree, 0, groupCount)
	node.subIndex = sortList[backup]

	nowCode = -1
	groupNo := int32(0)
	treeIndex := 0
	for idx := backup; idx < end; idx++ {
		subIndex := sortList[idx]
		subCode := entries[subIndex].Code[codeIndex]
		if subCode != nowCode || codeIndex == cgCodeMax-1 {
			if nowCode != -1 {
				groupNo++
			}
			nowCode = subCode
			node.tree = append(node.tree, cgGroupTree{subIndex: subIndex})
			if codeIndex+1 < cgCodeMax {
				code[codeIndex] = nowCode
				buildGroupTree(entries, sortList, &node.tree[treeIndex], idx, code, codeIndex+1)
			}
			node.tree[treeIndex].subIndex = subIndex
			treeIndex++
		}
		entries[subIndex].Group[codeIndex] = groupNo
	}
}

// parseCGM expands a CGM container and parses its table.
func parseCGM(data []byte) ([]CgEntry, error) {
	const headerSize = 16 + 4*4
	if len(data) < headerSize {
		return nil, errors.New("cgm: input too short")
	}
	ident := cgString(data[:16])
	count := int32(binary.LittleEndian.Uint32(data[16:20]))
	if count <= 0 {
		return nil, fmt.Errorf("cgm: invalid cnt %d", count)
	}
	work := make([]byte, len(data)-headerSize)
	copy(work, data[headerSize:])
	cgXor(work)
	expanded, err := lzssUnpackLenient(work)
	if err != nil {
		return nil, fmt.Errorf("cgm: %w", err)
	}
	switch ident {
	case "CGTABLE2":
		return parseCgTable2(expanded, int(count))
	case "CGTABLE":
		return parseCgTable1(expanded, int(count))
	default:
		return nil, fmt.Errorf("cgm: unsupported identifier %q", ident)
	}
}

func parseCgTable2(expanded []byte, count int) ([]CgEntry, error) {
	const entrySize = cgNameLen + 4 + cgCodeMax*4 + 4
	if int64(count)*entrySize > int64(len(expanded)) {
		return nil, fmt.Errorf("cgm: expanded data too short (need=%d, got=%d)", int64(count)*entrySize, len(expanded))
	}
	out := make([]CgEntry, 0, count)
	off := 0
	for i := 0; i < count; i++ {
		entry := CgEntry{Group: [cgCodeMax]int32{-1, -1, -1, -1, -1}}
		entry.Name = asciiUpper(cgString(expanded[off : off+cgNameLen]))
		off += cgNameLen
		entry.Flag = int32(binary.LittleEndian.Uint32(expanded[off:]))
		off += 4
		for j := range entry.Code {
			entry.Code[j] = int32(binary.LittleEndian.Uint32(expanded[off:]))
			off += 4
		}
		// code_exist_cnt is parsed by the reference but unused here.
		off += 4
		entry.List = int32(i)
		out = append(out, entry)
	}
	return out, nil
}

func parseCgTable1(expanded []byte, count int) ([]CgEntry, error) {
	const entrySize = cgNameLen + 4
	if int64(count)*entrySize > int64(len(expanded)) {
		return nil, fmt.Errorf("cgm: expanded data too short (need=%d, got=%d)", int64(count)*entrySize, len(expanded))
	}
	out := make([]CgEntry, 0, count)
	off := 0
	for i := 0; i < count; i++ {
		entry := CgEntry{Group: [cgCodeMax]int32{-1, -1, -1, -1, -1}}
		entry.Name = asciiUpper(cgString(expanded[off : off+cgNameLen]))
		off += cgNameLen
		entry.Flag = int32(binary.LittleEndian.Uint32(expanded[off:]))
		off += 4
		entry.List = int32(i)
		out = append(out, entry)
	}
	return out, nil
}

// cgString decodes a NUL-terminated Shift-JIS name field.
func cgString(raw []byte) string {
	if end := bytes.IndexByte(raw, 0); end >= 0 {
		raw = raw[:end]
	}
	return Sjis.Decode(raw)
}

// cgXor is tpc_angou: XOR with the 256-byte repeating table. The table is
// the engine's own x86 code fragment, already present as xorMask.
func cgXor(data []byte) {
	for i := range data {
		data[i] ^= xorMask[i&0xff]
	}
}

// lzssUnpackLenient expands Siglus LZSS (u32 archive size, u32 unpacked
// size, then a flag-byte/backref stream). The archive size may extend past
// the input; broken backrefs end the stream instead of failing, which is
// what the reference's lenient mode does. The final size must still match.
func lzssUnpackLenient(src []byte) ([]byte, error) {
	if len(src) < 8 {
		return nil, errors.New("lzss: input too short")
	}
	arcSize := int(binary.LittleEndian.Uint32(src[0:4]))
	orgSize := int(binary.LittleEndian.Uint32(src[4:8]))
	if orgSize == 0 {
		return nil, errors.New("lzss: org_size=0")
	}
	payloadEnd := arcSize
	if payloadEnd > len(src) {
		payloadEnd = len(src)
	}
	capacity := orgSize
	if limit := int64(len(src)) * 18; int64(capacity) > limit {
		capacity = int(limit)
	}
	out := make([]byte, 0, capacity)
	pos := 8
	for len(out) < orgSize {
		if pos >= payloadEnd {
			break
		}
		flags := src[pos]
		pos++
		for i := 0; i < 8; i++ {
			if len(out) >= orgSize {
				break
			}
			if pos >= payloadEnd {
				break
			}
			if flags&1 != 0 {
				out = append(out, src[pos])
				pos++
			} else {
				if pos+2 > payloadEnd {
					break
				}
				token := binary.LittleEndian.Uint16(src[pos : pos+2])
				pos += 2
				offset := int(token >> 4)
				length := int(token&0x0f) + 2
				if offset == 0 || offset > len(out) {
					break
				}
				srcIndex := len(out) - offset
				for n := 0; n < length; n++ {
					if len(out) >= orgSize {
						break
					}
					out = append(out, out[srcIndex])
					srcIndex++
				}
			}
			flags >>= 1
		}
	}
	if len(out) != orgSize {
		return nil, fmt.Errorf("lzss(lenient): size mismatch (got=%d, expected=%d)", len(out), orgSize)
	}
	return out, nil
}
