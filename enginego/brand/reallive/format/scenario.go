package format

import "fmt"

// One compiled scenario (SEENnnnn.TXT): header and decoded code.
//
// Header layout (all fields little-endian int32):
//
//	0x00 header size, always 0x1d0
//	0x04 compiler version: 10002, or 110002/1110002 with second-level XOR
//	0x08/0x0c kidoku table offset / count
//	0x14/0x18 dramatis personae offset / count
//	0x1c dramatis personae byte length
//	0x20 compressed code offset
//	0x24 decompressed code length
//	0x28 compressed code length
//	0x2c/0x30 debug entrypoints Z-1, Z-2
//	0x1c4/0x1c8/0x1cc savepoint attributes: message, selcom, seentop (0 default, 1 on, 2 off)
//
// Between the dramatis personae and the code, RLdev stores a metadata block
// whose byte at id_len + 16 names the text encoding.

// HeaderSize is the fixed size of a scenario header.
const HeaderSize = 0x1d0

// Header is the parsed scenario header.
type Header struct {
	CompilerVersion  int32
	UsesXor2         bool
	KidokuTable      []int32
	DramatisPersonae [][]byte
	ZMinusOne        int32
	ZMinusTwo        int32
	SavepointMessage int32
	SavepointSelcom  int32
	SavepointSeentop int32
	// RldevEncoding is the encoding named by RLdev metadata, if present.
	RldevEncoding *Nls

	codeOffset int
	codePacked int
	codeLen    int
}

func i32At(data []byte, offset int) (int32, error) {
	if offset < 0 || offset+4 > len(data) {
		return 0, fmt.Errorf("format: scenario header is truncated at 0x%x", offset)
	}
	return int32(uint32(data[offset]) | uint32(data[offset+1])<<8 | uint32(data[offset+2])<<16 | uint32(data[offset+3])<<24), nil
}

// ParseHeader reads a scenario header.
func ParseHeader(data []byte) (Header, error) {
	var header Header
	if len(data) < HeaderSize {
		return header, fmt.Errorf("format: not a RealLive scenario (%d bytes)", len(data))
	}
	size, err := i32At(data, 0)
	if err != nil {
		return header, err
	}
	if size != HeaderSize {
		return header, fmt.Errorf("format: unsupported scenario header size %d", size)
	}
	if header.CompilerVersion, err = i32At(data, 4); err != nil {
		return header, err
	}
	switch header.CompilerVersion {
	case 10002:
		header.UsesXor2 = false
	case 110002, 1110002:
		header.UsesXor2 = true
	default:
		return header, fmt.Errorf("format: unsupported compiler version %d", header.CompilerVersion)
	}
	kidokuOffset, err := i32At(data, 0x08)
	if err != nil {
		return header, err
	}
	kidokuCount, err := i32At(data, 0x0c)
	if err != nil {
		return header, err
	}
	for i := int32(0); i < kidokuCount; i++ {
		value, err := i32At(data, int(kidokuOffset)+int(i)*4)
		if err != nil {
			return header, err
		}
		header.KidokuTable = append(header.KidokuTable, value)
	}
	dramatisOffset, err := i32At(data, 0x14)
	if err != nil {
		return header, err
	}
	dramatisCount, err := i32At(data, 0x18)
	if err != nil {
		return header, err
	}
	offset := int(dramatisOffset)
	for i := int32(0); i < dramatisCount; i++ {
		length, err := i32At(data, offset)
		if err != nil {
			return header, err
		}
		if length < 0 {
			length = 0
		}
		var name []byte
		if offset+4 < len(data) {
			end := offset + 4 + int(length) - 1
			if end > len(data) {
				end = len(data)
			}
			if end > offset+4 {
				name = append([]byte(nil), data[offset+4:end]...)
			}
		}
		header.DramatisPersonae = append(header.DramatisPersonae, name)
		offset += int(length) + 4
	}
	codeOffset, err := i32At(data, 0x20)
	if err != nil {
		return header, err
	}
	dramatisLen, err := i32At(data, 0x1c)
	if err != nil {
		return header, err
	}
	metadataOffset := int(dramatisOffset) + int(dramatisLen)
	if metadataOffset != int(codeOffset) {
		metaLen, errMeta := i32At(data, metadataOffset)
		idLen, errID := i32At(data, metadataOffset+4)
		if errMeta == nil && errID == nil {
			idLen++
			if metaLen >= idLen+17 && int(idLen) >= 0 {
				at := metadataOffset + int(idLen) + 16
				if at < len(data) {
					if nls, ok := FromRldev(data[at]); ok {
						header.RldevEncoding = &nls
					}
				}
			}
		}
	}
	if header.ZMinusOne, err = i32At(data, 0x2c); err != nil {
		return header, err
	}
	if header.ZMinusTwo, err = i32At(data, 0x30); err != nil {
		return header, err
	}
	if header.SavepointMessage, err = i32At(data, 0x1c4); err != nil {
		return header, err
	}
	if header.SavepointSelcom, err = i32At(data, 0x1c8); err != nil {
		return header, err
	}
	if header.SavepointSeentop, err = i32At(data, 0x1cc); err != nil {
		return header, err
	}
	header.codeOffset = int(codeOffset)
	packed, err := i32At(data, 0x28)
	if err != nil {
		return header, err
	}
	codeLen, err := i32At(data, 0x24)
	if err != nil {
		return header, err
	}
	header.codePacked = max(0, int(packed))
	header.codeLen = max(0, int(codeLen))
	return header, nil
}

// DecompressCode expands the first-level code (second-level XOR not
// applied).
func (h *Header) DecompressCode(data []byte) ([]byte, error) {
	end := h.codeOffset + h.codePacked
	if end > len(data) {
		end = len(data)
	}
	if h.codeOffset < 0 || h.codeOffset > len(data) {
		return nil, fmt.Errorf("format: scenario code lies outside the file")
	}
	return Decompress(data[h.codeOffset:end], h.codeLen)
}

// Scenario is one parsed SEENnnnn.TXT.
type Scenario struct {
	Number int32
	Header Header
	Script *Script
	// Nls is the encoding of this scenario's text.
	Nls Nls
}

// ParseScenario decodes a scenario file.
func ParseScenario(number int32, data []byte, xor2 *Xor2Key, nls Nls) (*Scenario, error) {
	header, err := ParseHeader(data)
	if err != nil {
		return nil, err
	}
	code, err := header.DecompressCode(data)
	if err != nil {
		return nil, err
	}
	if header.UsesXor2 {
		if xor2 == nil {
			return nil, fmt.Errorf("format: SEEN%04d needs a second-level key that is not known for this title", number)
		}
		xor2.Apply(code)
	}
	if header.RldevEncoding != nil {
		nls = *header.RldevEncoding
	}
	script, err := ParseScript(code, header.KidokuTable, nls)
	if err != nil {
		return nil, fmt.Errorf("in SEEN%04d: %w", number, err)
	}
	return &Scenario{Number: number, Header: header, Script: script, Nls: nls}, nil
}

// Entrypoint returns the element index of an entrypoint.
func (s *Scenario) Entrypoint(number int32) (int, bool) {
	return s.Script.Entrypoint(number)
}

// BuildScenario assembles a scenario file around code (tests and tools).
func BuildScenario(code []byte, kidokuTable []int32, dramatisPersonae [][]byte) []byte {
	out := make([]byte, HeaderSize)
	put := func(offset int, value int32) {
		out[offset] = byte(value)
		out[offset+1] = byte(value >> 8)
		out[offset+2] = byte(value >> 16)
		out[offset+3] = byte(value >> 24)
	}
	put(0, HeaderSize)
	put(4, 10002)
	kidokuOffset := len(out)
	put(0x08, int32(kidokuOffset))
	put(0x0c, int32(len(kidokuTable)))
	for _, value := range kidokuTable {
		out = append(out, byte(value), byte(value>>8), byte(value>>16), byte(value>>24))
	}
	dramatisOffset := len(out)
	put(0x14, int32(dramatisOffset))
	put(0x18, int32(len(dramatisPersonae)))
	for _, name := range dramatisPersonae {
		length := int32(len(name) + 1)
		out = append(out, byte(length), byte(length>>8), byte(length>>16), byte(length>>24))
		out = append(out, name...)
		out = append(out, 0)
	}
	put(0x1c, int32(len(out)-dramatisOffset))
	packed := CompressLiteral(code)
	put(0x20, int32(len(out)))
	put(0x24, int32(len(code)))
	put(0x28, int32(len(packed)))
	return append(out, packed...)
}
