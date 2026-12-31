// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"unicode/utf8"
)

// PSB v2-v4 container parsing for the YU-RIS E-mote path.
//
// Layout, wrapper normalization, decryption and the typed value tree are a
// behavioural port of the vendored eluna `src/psb/mod.rs`
// (upstream xmoezzz/eluna commit 9a000293, MPL-2.0; the bare-0x0c empty
// integer-array rule is the local eluna modification documented in
// vendor/eluna/PROVENANCE.md). The E-mote per-game key words are the
// constants used by yu-emote `src/psb.rs`, which is MIT OR Apache-2.0.
//
// Scope is deliberately bounded: the parser accepts PSB versions 2..4 and
// rejects every allocation whose declared size is not provably backed by the
// input, so a damaged model cannot ask for gigabytes before it fails.
//
// The caller must supply the per-game key explicitly (nil is valid for plain
// models). Nothing here guesses, brute-forces or embeds a game key.

const (
	psbSignature    uint32 = 0x0042_5350 // "PSB\0"
	psbLZ4FrameSig  uint32 = 0x184D_2204 // LZ4 frame magic
	psbHeaderV2Size        = 0x28
	psbHeaderV3Size        = 0x2c

	psbTypeNull         byte = 0x01
	psbTypeFalse        byte = 0x02
	psbTypeTrue         byte = 0x03
	psbTypeIntegerBase  byte = 0x04
	psbTypeIntArrayBase byte = 0x0c
	psbTypeStringBase   byte = 0x14
	psbTypeResourceBase byte = 0x18
	psbTypeFloat0       byte = 0x1d
	psbTypeFloat        byte = 0x1e
	psbTypeDouble       byte = 0x1f
	psbTypeList         byte = 0x20
	psbTypeObject       byte = 0x21
	psbTypeExtraResBase byte = 0x21 // +1..+4 => 0x22..0x25

	psbCompilerInteger    byte = 0x80
	psbCompilerString     byte = 0x81
	psbCompilerResource   byte = 0x82
	psbCompilerDecimal    byte = 0x83
	psbCompilerArray      byte = 0x84
	psbCompilerBool       byte = 0x85
	psbCompilerBinaryTree byte = 0x86

	psbFlagHeaderEncrypted uint16 = 0x0001
	psbFlagBodyEncrypted   uint16 = 0x0002

	psbMaxWrapperDepth  = 4
	psbMaxValueDepth    = 512
	psbMaxInputBytes    = 64 << 20 // raw and unwrapped container ceiling
	psbMaxDecodedBytes  = 64 << 20 // cumulative unwrapped output ceiling
	psbMaxArrayItems    = 1 << 21
	psbMaxObjectFields  = 1 << 18
	psbMaxNames         = 1 << 18
	psbMaxStrings       = 1 << 20
	psbMaxNameBytes     = 4096     // per decoded name
	psbMaxNameTotal     = 8 << 20  // cumulative name bytes across the table
	psbMaxStringBytes   = 4096     // per decoded string
	psbMaxStringTotal   = 16 << 20 // cumulative string bytes across the table
	psbMaxResources     = 1 << 16
	psbMaxResourceBytes = 16 << 20
	psbMaxResourceTotal = 64 << 20
	// psbMaxTreeNodes bounds the total number of tree values (containers plus
	// scalars) materialized by one parse. Container-count and depth caps alone
	// do not stop a document whose arrays repeatedly point at the same offset:
	// each visit allocates fresh nodes, so the budget must be cumulative.
	psbMaxTreeNodes    = 1 << 20
	psbHeaderEncryptV2 = 0x20
	psbHeaderEncryptV3 = 0x24
	psbEmoteKeyWord0   = 0x075B_CD15
	psbEmoteKeyWord1   = 0x159A_55E5
	psbEmoteKeyWord2   = 0x1F12_3BB5
)

// ResourceRef references one embedded resource in Document.Resources. It is
// the tree-level representation of an authored `{"resource": N}` value and is
// kept distinct from plain integers so atlas resolution cannot confuse an
// index with geometry.
type ResourceRef uint32

// ExtraResourceRef references the PSB v4 extra-resource table (type tags
// 0x22..0x25 in the reference). It is deliberately a distinct type: the extra
// table has its own storage in the reference and must not be aliased onto a
// normal atlas resource by accident. This port does not decode a verified
// extra table, so atlas resolution rejects an ExtraResourceRef explicitly.
type ExtraResourceRef uint32

// Document is one parsed PSB model.
//
// Root uses the closed tree vocabulary map[string]any, []any, string, int64,
// float64, bool, nil and ResourceRef. Compiler placeholder tags (0x80..0x86)
// carry no payload in the reference and are therefore exposed as nil.
type Document struct {
	Root      map[string]any
	Resources [][]byte
	Version   uint16
	Flags     uint16

	// plain backs Resources so a caller-provided input buffer is never
	// mutated and resource slices stay valid for the Document lifetime.
	plain []byte
}

// Exported sentinel errors. All are wrapped with context via fmt.Errorf, so
// callers should test with errors.Is.
var (
	ErrPSBSignature   = errors.New("emote: not a PSB container")
	ErrPSBVersion     = errors.New("emote: unsupported PSB version")
	ErrPSBEncrypted   = errors.New("emote: encrypted PSB requires an explicit key")
	ErrPSBLZ4         = errors.New("emote: LZ4-frame PSB is unsupported in this build")
	ErrPSBLimit       = errors.New("emote: PSB exceeds parser bounds")
	ErrPSBFormat      = errors.New("emote: malformed PSB")
	ErrPSBRoot        = errors.New("emote: PSB root is not an object")
	ErrUnsupportedTex = errors.New("emote: unsupported texture format")
)

// Parse decodes a PSB/MDF blob into a typed tree and its embedded resources.
//
// key is the per-game E-mote key and must come from the caller (a command
// line flag, configuration or game database); nil is only valid when the
// container is not encrypted. The returned Document owns no reference to the
// input slice.
func Parse(data []byte, key *uint32) (*Document, error) {
	if len(data) > psbMaxInputBytes {
		return nil, fmt.Errorf("%w: input is %d bytes, limit %d", ErrPSBLimit, len(data), psbMaxInputBytes)
	}
	plain, err := normalizePSB(data, key)
	if err != nil {
		return nil, err
	}
	return parsePSBDocument(plain)
}

// ParseSiglusModel takes ownership of a model buffer. Siglus ships larger
// atlases than the YU-RIS facade permits by default, so this entry point
// raises only the raw-input budget and avoids a second full-file copy.
func ParseSiglusModel(data []byte, key *uint32) (*Document, error) {
	const limit = 128 << 20
	if len(data) > limit {
		return nil, ErrPSBLimit
	}
	if isPSB(data) && key == nil {
		key = headerEmoteKey(data)
	}
	plain, err := normalizePSBData(data, key, true)
	if err != nil {
		return nil, err
	}
	return parsePSBDocumentWithBudget(plain, limit)
}

// In header-encrypted PSB the first word is the header size. The first
// keystream word uses key XOR (key >> 19), which is its own inverse. Check
// the decrypted table order before handing the candidate to the full parser.
func headerEmoteKey(data []byte) *uint32 {
	h, err := readPSBHeader(data)
	if err != nil || h.flags&psbFlagHeaderEncrypted == 0 || h.version < 2 || h.version > 4 {
		return nil
	}
	size := uint32(psbHeaderV2Size)
	switch h.version {
	case 3:
		size = psbHeaderV3Size
	case 4:
		size = 56
	}
	if uint64(size) > uint64(len(data)) {
		return nil
	}
	term := uint32(psbEmoteKeyWord0)
	term ^= term << 11
	y := binary.LittleEndian.Uint32(data[8:12]) ^ size ^ term ^ (term >> 8)
	key := y ^ (y >> 19)
	var prefix [44]byte
	end := min(len(data), len(prefix))
	copy(prefix[:], data[:end])
	cipher := newPSBCipher(emoteKeyWords(key))
	cipher.decrypt(prefix[8:end])
	decoded, err := readPSBHeader(prefix[:end])
	if err != nil || validatePSBOffsets(data, decoded) != nil || decoded.nameOffset < size ||
		decoded.rootOffset < decoded.nameOffset || decoded.rootOffset >= decoded.resourceDataOffset ||
		decoded.stringDataOffset < decoded.stringOffset || decoded.resourceOffset < decoded.stringDataOffset ||
		decoded.resourceLengthOffset < decoded.resourceOffset || decoded.resourceDataOffset < decoded.resourceLengthOffset {
		return nil
	}
	return &key
}

// normalizePSB unwraps MDF/LZ4 containers and decrypts the body when needed.
// Input is copied once so decryption never mutates caller memory.
func normalizePSB(data []byte, key *uint32) ([]byte, error) {
	return normalizePSBData(data, key, false)
}

func normalizePSBData(data []byte, key *uint32, owned bool) ([]byte, error) {
	plain := data
	unwrapped := 0
	for depth := 0; depth <= psbMaxWrapperDepth; depth++ {
		switch {
		case isPSB(plain):
			if unwrapped == 0 && !owned {
				plain = bytes.Clone(plain)
			}
			if err := decryptPSB(plain, key); err != nil {
				return nil, err
			}
			return plain, nil
		case isMDF(plain):
			if depth == psbMaxWrapperDepth {
				return nil, fmt.Errorf("%w: wrapper depth %d", ErrPSBLimit, depth+1)
			}
			declared := uint64(binary.LittleEndian.Uint32(plain[4:8]))
			if declared > uint64(psbMaxDecodedBytes-unwrapped) {
				return nil, fmt.Errorf("%w: cumulative MDF output", ErrPSBLimit)
			}
			out, err := decodePSBMDF(plain)
			if err != nil {
				return nil, err
			}
			plain = out
			unwrapped += len(out)
		case isLZ4Frame(plain):
			return nil, fmt.Errorf("%w: no LZ4 decoder is vendored", ErrPSBLZ4)
		default:
			return nil, fmt.Errorf("%w: 0x%08x", ErrPSBSignature, psbLeadingU32(plain))
		}
	}
	return nil, fmt.Errorf("%w: wrapper depth %d", ErrPSBLimit, psbMaxWrapperDepth)
}

func isPSB(data []byte) bool {
	return len(data) >= 4 && binary.LittleEndian.Uint32(data[0:4]) == psbSignature
}

func isMDF(data []byte) bool {
	return len(data) >= 8 && data[0] == 'm' && data[1] == 'd' && data[2] == 'f'
}

func isLZ4Frame(data []byte) bool {
	return len(data) >= 4 && binary.LittleEndian.Uint32(data[0:4]) == psbLZ4FrameSig
}

func psbLeadingU32(data []byte) uint32 {
	if len(data) < 4 {
		return 0
	}
	return binary.LittleEndian.Uint32(data[0:4])
}

// decodePSBMDF inflates `"mdf" + u32 expected size + zlib stream`. The
// declared size is used as a hard output bound (reference `ZlibDecoder` +
// exact-length check), never as a pre-allocation promise.
func decodePSBMDF(data []byte) ([]byte, error) {
	if len(data) < 8 {
		return nil, fmt.Errorf("%w: truncated MDF header", ErrPSBFormat)
	}
	expected := binary.LittleEndian.Uint32(data[4:8])
	if uint64(expected) > psbMaxInputBytes {
		return nil, fmt.Errorf("%w: MDF declares %d bytes", ErrPSBLimit, expected)
	}
	zr, err := zlib.NewReader(bytes.NewReader(data[8:]))
	if err != nil {
		return nil, fmt.Errorf("%w: MDF zlib: %v", ErrPSBFormat, err)
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, int64(expected)+1))
	if err != nil {
		return nil, fmt.Errorf("%w: MDF zlib: %v", ErrPSBFormat, err)
	}
	if uint64(len(out)) != uint64(expected) {
		return nil, fmt.Errorf("%w: MDF size %d != declared %d", ErrPSBFormat, len(out), expected)
	}
	return out, nil
}

// psbHeader mirrors the reference `PsbHeader`. Offsets are raw file offsets.
type psbHeader struct {
	version              uint16
	flags                uint16
	nameOffset           uint32
	stringOffset         uint32
	stringDataOffset     uint32
	resourceOffset       uint32
	resourceLengthOffset uint32
	resourceDataOffset   uint32
	rootOffset           uint32
	extra                *uint32
}

func (h psbHeader) encrypted() bool {
	return h.flags&(psbFlagHeaderEncrypted|psbFlagBodyEncrypted) != 0
}

func readPSBHeader(data []byte) (psbHeader, error) {
	var h psbHeader
	if len(data) < psbHeaderV2Size {
		return h, fmt.Errorf("%w: header needs %d bytes, have %d", ErrPSBFormat, psbHeaderV2Size, len(data))
	}
	if sig := binary.LittleEndian.Uint32(data[0:4]); sig != psbSignature {
		return h, fmt.Errorf("%w: 0x%08x", ErrPSBSignature, sig)
	}
	h.version = binary.LittleEndian.Uint16(data[4:6])
	h.flags = binary.LittleEndian.Uint16(data[6:8])
	h.nameOffset = binary.LittleEndian.Uint32(data[12:16])
	h.stringOffset = binary.LittleEndian.Uint32(data[16:20])
	h.stringDataOffset = binary.LittleEndian.Uint32(data[20:24])
	h.resourceOffset = binary.LittleEndian.Uint32(data[24:28])
	h.resourceLengthOffset = binary.LittleEndian.Uint32(data[28:32])
	h.resourceDataOffset = binary.LittleEndian.Uint32(data[32:36])
	h.rootOffset = binary.LittleEndian.Uint32(data[36:40])
	if h.version >= 3 && len(data) >= psbHeaderV3Size {
		extra := binary.LittleEndian.Uint32(data[40:44])
		h.extra = &extra
	}
	return h, nil
}

func validatePSBOffsets(data []byte, h psbHeader) error {
	limit := uint64(len(data))
	for _, field := range []struct {
		name string
		off  uint32
	}{
		{"nameOffset", h.nameOffset},
		{"stringOffset", h.stringOffset},
		{"stringDataOffset", h.stringDataOffset},
		{"resourceOffset", h.resourceOffset},
		{"resourceLengthOffset", h.resourceLengthOffset},
		{"resourceDataOffset", h.resourceDataOffset},
		{"rootOffset", h.rootOffset},
	} {
		if uint64(field.off) > limit {
			return fmt.Errorf("%w: %s=0x%x past end 0x%x", ErrPSBFormat, field.name, field.off, limit)
		}
	}
	return nil
}

// decryptPSB applies the reference E-mote stream cipher in place. Decryption
// is symmetric, so the same routine is used by tests to build fixtures.
func decryptPSB(data []byte, key *uint32) error {
	h, err := readPSBHeader(data)
	if err != nil {
		return err
	}
	if h.version < 2 || h.version > 4 {
		return fmt.Errorf("%w: version %d", ErrPSBVersion, h.version)
	}
	if h.flags&psbFlagHeaderEncrypted == 0 {
		if err := validatePSBOffsets(data, h); err != nil {
			return err
		}
	}
	plainRoot := uint64(h.rootOffset) < uint64(len(data)) && data[h.rootOffset] == psbTypeObject
	if !h.encrypted() && plainRoot {
		return nil
	}
	if key == nil {
		return ErrPSBEncrypted
	}
	cipher := newPSBCipher(emoteKeyWords(*key))

	if h.flags&psbFlagHeaderEncrypted != 0 {
		n := psbHeaderEncryptV2
		if h.version >= 3 {
			n = psbHeaderEncryptV3
		}
		end := 8 + n
		if end > len(data) {
			return fmt.Errorf("%w: encrypted header past end", ErrPSBFormat)
		}
		cipher.decrypt(data[8:end])
		h, err = readPSBHeader(data)
		if err != nil {
			return err
		}
		if err := validatePSBOffsets(data, h); err != nil {
			return err
		}
	}

	body := h.flags&psbFlagBodyEncrypted != 0 || uint64(h.rootOffset) >= uint64(len(data)) || data[h.rootOffset] != psbTypeObject
	if body {
		start, end := int(h.nameOffset), int(h.resourceOffset)
		if start > end || end > len(data) {
			return fmt.Errorf("%w: encrypted body range 0x%x..0x%x", ErrPSBFormat, start, end)
		}
		cipher.decrypt(data[start:end])
	}
	return nil
}

func emoteKeyWords(key uint32) [6]uint32 {
	return [6]uint32{psbEmoteKeyWord0, psbEmoteKeyWord1, psbEmoteKeyWord2, key, 0, 0}
}

// psbCipher is the reference `PsbDecryptor` byte generator.
type psbCipher struct {
	state [6]uint32
}

func newPSBCipher(words [6]uint32) *psbCipher {
	return &psbCipher{state: words}
}

func (c *psbCipher) decrypt(data []byte) {
	for i := range data {
		if c.state[4] == 0 {
			v5 := c.state[3]
			v6 := c.state[0] ^ (c.state[0] << 11)
			c.state[0] = c.state[1]
			c.state[1] = c.state[2]
			eax := v6 ^ v5 ^ ((v6 ^ (v5 >> 11)) >> 8)
			c.state[2] = v5
			c.state[3] = eax
			c.state[4] = eax
		}
		data[i] ^= byte(c.state[4])
		c.state[4] >>= 8
	}
}

func parsePSBDocument(plain []byte) (*Document, error) {
	return parsePSBDocumentWithBudget(plain, psbMaxResourceTotal)
}

func parsePSBDocumentWithBudget(plain []byte, resourceBudget int) (*Document, error) {
	h, err := readPSBHeader(plain)
	if err != nil {
		return nil, err
	}
	if h.version < 2 || h.version > 4 {
		return nil, fmt.Errorf("%w: version %d", ErrPSBVersion, h.version)
	}
	if err := validatePSBOffsets(plain, h); err != nil {
		return nil, err
	}

	names, err := readPSBNames(plain, uint64(h.nameOffset))
	if err != nil {
		return nil, err
	}
	strings, err := readPSBStrings(plain, uint64(h.stringOffset), uint64(h.stringDataOffset))
	if err != nil {
		return nil, err
	}
	ranges, err := readPSBResourceRanges(plain, h, resourceBudget)
	if err != nil {
		return nil, err
	}

	budget := newPSBBudget()
	rootValue, err := readPSBValueAt(plain, names, strings, uint64(h.rootOffset), 0, budget)
	if err != nil {
		return nil, err
	}
	root, ok := rootValue.(map[string]any)
	if !ok {
		return nil, ErrPSBRoot
	}

	resources := make([][]byte, len(ranges))
	for i, r := range ranges {
		resources[i] = plain[r.start:r.end]
	}

	return &Document{
		Root:      root,
		Resources: resources,
		Version:   h.version,
		Flags:     h.flags,
		plain:     plain,
	}, nil
}

type psbRange struct{ start, end int }

func readPSBResourceRanges(data []byte, h psbHeader, limit int) ([]psbRange, error) {
	offReader, err := newPSBReaderAt(data, uint64(h.resourceOffset))
	if err != nil {
		return nil, err
	}
	offsets, err := offReader.readUintArray()
	if err != nil {
		return nil, err
	}
	lenReader, err := newPSBReaderAt(data, uint64(h.resourceLengthOffset))
	if err != nil {
		return nil, err
	}
	lengths, err := lenReader.readUintArray()
	if err != nil {
		return nil, err
	}
	if len(offsets) != len(lengths) {
		return nil, fmt.Errorf("%w: %d resource offsets vs %d lengths", ErrPSBFormat, len(offsets), len(lengths))
	}
	if len(offsets) > psbMaxResources {
		return nil, fmt.Errorf("%w: %d resources", ErrPSBLimit, len(offsets))
	}

	total := uint64(0)
	resourceLimit := uint64(psbMaxResourceBytes)
	if limit > psbMaxResourceTotal {
		// Some Siglus PSB4 files use a single 4096x4096 BGRA page.
		resourceLimit = 64 << 20
	}
	out := make([]psbRange, len(offsets))
	for i := range offsets {
		if lengths[i] > resourceLimit {
			return nil, fmt.Errorf("%w: resource %d declares %d bytes", ErrPSBLimit, i, lengths[i])
		}
		start := uint64(h.resourceDataOffset) + offsets[i]
		end := start + lengths[i]
		if start > end || end > uint64(len(data)) {
			return nil, fmt.Errorf("%w: resource %d range 0x%x..0x%x past end 0x%x", ErrPSBFormat, i, start, end, len(data))
		}
		total += lengths[i]
		if total > uint64(limit) {
			return nil, fmt.Errorf("%w: resources total %d bytes", ErrPSBLimit, total)
		}
		out[i] = psbRange{start: int(start), end: int(end)}
	}
	return out, nil
}

func readPSBNames(data []byte, offset uint64) ([]string, error) {
	r, err := newPSBReaderAt(data, offset)
	if err != nil {
		return nil, err
	}
	offsets, err := r.readUintArray()
	if err != nil {
		return nil, err
	}
	tree, err := r.readUintArray()
	if err != nil {
		return nil, err
	}
	indexes, err := r.readUintArray()
	if err != nil {
		return nil, err
	}
	if len(indexes) > psbMaxNames {
		return nil, fmt.Errorf("%w: %d names", ErrPSBLimit, len(indexes))
	}

	out := make([]string, 0, len(indexes))
	nameBytes := 0
	for _, index := range indexes {
		if index >= uint64(len(tree)) {
			return nil, fmt.Errorf("%w: name root index %d of %d", ErrPSBFormat, index, len(tree))
		}
		id := tree[index]
		name := make([]byte, 0, 16)
		for steps := 0; id != 0; steps++ {
			// A cycle is malformed; bound the walk by the table size.
			if steps > len(tree) || len(name) > psbMaxNameBytes {
				return nil, fmt.Errorf("%w: name too long or btree cycle", ErrPSBLimit)
			}
			if id >= uint64(len(tree)) {
				return nil, fmt.Errorf("%w: name node %d of %d", ErrPSBFormat, id, len(tree))
			}
			next := tree[id]
			if next >= uint64(len(offsets)) {
				return nil, fmt.Errorf("%w: name offset slot %d of %d", ErrPSBFormat, next, len(offsets))
			}
			base := offsets[next]
			if id < base || id-base > 0xff {
				return nil, fmt.Errorf("%w: name byte %d - %d", ErrPSBFormat, id, base)
			}
			name = append(name, byte(id-base))
			id = next
		}
		reverseBytes(name)
		if !utf8.Valid(name) {
			return nil, fmt.Errorf("%w: name is not UTF-8", ErrPSBFormat)
		}
		nameBytes += len(name)
		if nameBytes > psbMaxNameTotal {
			return nil, fmt.Errorf("%w: cumulative name bytes %d", ErrPSBLimit, nameBytes)
		}
		out = append(out, string(name))
	}
	return out, nil
}

func reverseBytes(b []byte) {
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
}

func readPSBStrings(data []byte, offsetsAt, poolAt uint64) ([]string, error) {
	r, err := newPSBReaderAt(data, offsetsAt)
	if err != nil {
		return nil, err
	}
	offsets, err := r.readUintArray()
	if err != nil {
		return nil, err
	}
	if len(offsets) > psbMaxStrings {
		return nil, fmt.Errorf("%w: %d strings", ErrPSBLimit, len(offsets))
	}
	out := make([]string, 0, len(offsets))
	stringBytes := 0
	for _, off := range offsets {
		start := poolAt + off
		if start > uint64(len(data)) {
			return nil, fmt.Errorf("%w: string offset 0x%x past end", ErrPSBFormat, start)
		}
		rest := data[int(start):]
		nul := bytes.IndexByte(rest, 0)
		if nul < 0 {
			return nil, fmt.Errorf("%w: unterminated string at 0x%x", ErrPSBFormat, start)
		}
		if nul > psbMaxStringBytes {
			return nil, fmt.Errorf("%w: string at 0x%x is %d bytes", ErrPSBLimit, start, nul)
		}
		if !utf8.Valid(rest[:nul]) {
			return nil, fmt.Errorf("%w: string at 0x%x is not UTF-8", ErrPSBFormat, start)
		}
		// Repeated offsets re-materialize the same bytes as separate Go
		// strings, so the cap is cumulative, not per entry.
		stringBytes += nul
		if stringBytes > psbMaxStringTotal {
			return nil, fmt.Errorf("%w: cumulative string bytes %d", ErrPSBLimit, stringBytes)
		}
		out = append(out, string(rest[:nul]))
	}
	return out, nil
}

func readPSBValueAt(data []byte, names, strings []string, offset uint64, depth int, budget *psbBudget) (any, error) {
	if depth > psbMaxValueDepth {
		return nil, fmt.Errorf("%w: value depth %d", ErrPSBLimit, depth)
	}
	if err := budget.charge(1); err != nil {
		return nil, err
	}
	r, err := newPSBReaderAt(data, offset)
	if err != nil {
		return nil, err
	}
	return r.readValue(names, strings, depth, budget)
}

// psbBudget is the cumulative materialization budget. Every value or
// container slot produced by the parse consumes from it, so a document that
// repeatedly points arrays at the same offset cannot allocate unbounded fresh
// nodes even though each container is individually small.
type psbBudget struct{ nodes int }

func newPSBBudget() *psbBudget { return &psbBudget{nodes: psbMaxTreeNodes} }

func (b *psbBudget) charge(n int) error {
	if n < 0 || n > b.nodes {
		return fmt.Errorf("%w: tree node budget exhausted at %d", ErrPSBLimit, psbMaxTreeNodes)
	}
	b.nodes -= n
	return nil
}

func (r *psbReader) readValue(names, strings []string, depth int, budget *psbBudget) (any, error) {
	ty, err := r.readByte()
	if err != nil {
		return nil, err
	}
	switch ty {
	case psbTypeNull:
		return nil, nil
	case psbTypeFalse:
		return false, nil
	case psbTypeTrue:
		return true, nil
	case psbTypeFloat0:
		return float64(0), nil
	case psbTypeFloat:
		bits, err := r.readUint(4)
		if err != nil {
			return nil, err
		}
		return float64(math.Float32frombits(uint32(bits))), nil
	case psbTypeDouble:
		bits, err := r.readUint(8)
		if err != nil {
			return nil, err
		}
		return math.Float64frombits(bits), nil
	case psbTypeList:
		return r.readList(names, strings, depth, budget)
	case psbTypeObject:
		return r.readObject(names, strings, depth, budget)
	case psbCompilerInteger, psbCompilerString, psbCompilerResource,
		psbCompilerDecimal, psbCompilerArray, psbCompilerBool,
		psbCompilerBinaryTree:
		// Compiler tags carry no payload in the reference; there is no tree
		// type for "placeholder", so they surface as nil.
		return nil, nil
	}

	switch {
	case ty >= psbTypeIntegerBase && ty <= psbTypeIntArrayBase:
		return r.readInt(int(ty - psbTypeIntegerBase))
	case ty > psbTypeStringBase && ty <= psbTypeStringBase+4:
		index, err := r.readUint(int(ty - psbTypeStringBase))
		if err != nil {
			return nil, err
		}
		if index >= uint64(len(strings)) {
			return nil, fmt.Errorf("%w: string index %d of %d", ErrPSBFormat, index, len(strings))
		}
		return strings[index], nil
	case ty > psbTypeResourceBase && ty <= psbTypeResourceBase+4:
		index, err := r.readUint(int(ty - psbTypeResourceBase))
		if err != nil {
			return nil, err
		}
		if index > math.MaxUint32 {
			return nil, fmt.Errorf("%w: resource index %d", ErrPSBLimit, index)
		}
		return ResourceRef(index), nil
	case ty > psbTypeExtraResBase && ty <= psbTypeExtraResBase+4:
		index, err := r.readUint(int(ty - psbTypeExtraResBase))
		if err != nil {
			return nil, err
		}
		if index > math.MaxUint32 {
			return nil, fmt.Errorf("%w: extra resource index %d", ErrPSBLimit, index)
		}
		return ExtraResourceRef(index), nil
	}
	return nil, fmt.Errorf("%w: value type 0x%02x", ErrPSBFormat, ty)
}

func (r *psbReader) readList(names, strings []string, depth int, budget *psbBudget) (any, error) {
	offsets, err := r.readUintArray()
	if err != nil {
		return nil, err
	}
	if len(offsets) > psbMaxArrayItems {
		return nil, fmt.Errorf("%w: list of %d items", ErrPSBLimit, len(offsets))
	}
	// Reserve slots up front so a list of pointers cannot outgrow the budget
	// before the per-element charges apply.
	if err := budget.charge(len(offsets)); err != nil {
		return nil, err
	}
	dataStart := uint64(r.pos)
	out := make([]any, 0, len(offsets))
	for _, off := range offsets {
		value, err := readPSBValueAt(r.data, names, strings, dataStart+off, depth+1, budget)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, nil
}

func (r *psbReader) readObject(names, strings []string, depth int, budget *psbBudget) (any, error) {
	nameIDs, err := r.readUintArray()
	if err != nil {
		return nil, err
	}
	valueOffsets, err := r.readUintArray()
	if err != nil {
		return nil, err
	}
	if len(nameIDs) != len(valueOffsets) {
		return nil, fmt.Errorf("%w: object has %d names, %d values", ErrPSBFormat, len(nameIDs), len(valueOffsets))
	}
	if len(nameIDs) > psbMaxObjectFields {
		return nil, fmt.Errorf("%w: object of %d fields", ErrPSBLimit, len(nameIDs))
	}
	if err := budget.charge(len(nameIDs)); err != nil {
		return nil, err
	}
	dataStart := uint64(r.pos)
	fields := make(map[string]any, len(nameIDs))
	for i := range nameIDs {
		id := nameIDs[i]
		if id >= uint64(len(names)) {
			return nil, fmt.Errorf("%w: object name index %d of %d", ErrPSBFormat, id, len(names))
		}
		value, err := readPSBValueAt(r.data, names, strings, dataStart+valueOffsets[i], depth+1, budget)
		if err != nil {
			return nil, err
		}
		// Duplicate authored keys collapse, last one wins: the runtime
		// contract is a Go map, the reference keeps a Vec.
		fields[names[id]] = value
	}
	return fields, nil
}

// psbReader is a bounds-checked cursor. Every read validates that the
// requested span is backed by the buffer.
type psbReader struct {
	data []byte
	pos  int
}

func newPSBReaderAt(data []byte, offset uint64) (*psbReader, error) {
	if offset > uint64(len(data)) {
		return nil, fmt.Errorf("%w: reader offset 0x%x past end 0x%x", ErrPSBFormat, offset, len(data))
	}
	return &psbReader{data: data, pos: int(offset)}, nil
}

func (r *psbReader) readByte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, fmt.Errorf("%w: unexpected end at 0x%x", ErrPSBFormat, r.pos)
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

func (r *psbReader) readSlice(n int) ([]byte, error) {
	if n < 0 || n > len(r.data)-r.pos {
		return nil, fmt.Errorf("%w: needs %d bytes at 0x%x, have %d", ErrPSBFormat, n, r.pos, len(r.data)-r.pos)
	}
	s := r.data[r.pos : r.pos+n]
	r.pos += n
	return s, nil
}

func (r *psbReader) readUint(size int) (uint64, error) {
	if size < 0 || size > 8 {
		return 0, fmt.Errorf("%w: unsigned width %d", ErrPSBFormat, size)
	}
	raw, err := r.readSlice(size)
	if err != nil {
		return 0, err
	}
	var buf [8]byte
	copy(buf[:], raw)
	return binary.LittleEndian.Uint64(buf[:]), nil
}

func (r *psbReader) readInt(size int) (int64, error) {
	if size < 0 || size > 8 {
		return 0, fmt.Errorf("%w: integer width %d", ErrPSBFormat, size)
	}
	if size == 0 {
		return 0, nil
	}
	raw, err := r.readSlice(size)
	if err != nil {
		return 0, err
	}
	var buf [8]byte
	copy(buf[:], raw)
	if raw[size-1]&0x80 != 0 {
		for i := size; i < 8; i++ {
			buf[i] = 0xff
		}
	}
	return int64(binary.LittleEndian.Uint64(buf[:])), nil
}

// readUintArray accepts the reference integer-array encoding:
// type(0x0c+w) + length(w) + item type(0x0c+s) + payload. A bare 0x0c is an
// empty array (PSB v4 `ems` local eluna modification); so is a 0x0c item type
// with length zero.
func (r *psbReader) readUintArray() ([]uint64, error) {
	lenTy, err := r.readByte()
	if err != nil {
		return nil, err
	}
	if lenTy == psbTypeIntArrayBase {
		return []uint64{}, nil
	}
	if lenTy < psbTypeIntArrayBase+1 || lenTy > psbTypeIntArrayBase+8 {
		return nil, fmt.Errorf("%w: array length type 0x%02x", ErrPSBFormat, lenTy)
	}
	length, err := r.readUint(int(lenTy - psbTypeIntArrayBase))
	if err != nil {
		return nil, err
	}
	itemTy, err := r.readByte()
	if err != nil {
		return nil, err
	}
	if itemTy == psbTypeIntArrayBase && length == 0 {
		return []uint64{}, nil
	}
	if itemTy < psbTypeIntArrayBase+1 || itemTy > psbTypeIntArrayBase+8 {
		return nil, fmt.Errorf("%w: array item type 0x%02x", ErrPSBFormat, itemTy)
	}
	itemSize := uint64(itemTy - psbTypeIntArrayBase)
	if length > psbMaxArrayItems {
		return nil, fmt.Errorf("%w: array of %d items", ErrPSBLimit, length)
	}
	payload, ok := psbMul(length, itemSize)
	if !ok || payload > uint64(len(r.data)-r.pos) {
		return nil, fmt.Errorf("%w: array payload %d bytes at 0x%x, have %d", ErrPSBFormat, payload, r.pos, len(r.data)-r.pos)
	}
	out := make([]uint64, length)
	for i := uint64(0); i < length; i++ {
		v, err := r.readUint(int(itemSize))
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// psbMul multiplies with overflow detection and a hard cap.
func psbMul(a, b uint64) (uint64, bool) {
	if a > 1<<40 || b > 1<<40 {
		return 0, false
	}
	p := a * b
	if b != 0 && p/b != a {
		return 0, false
	}
	return p, true
}
