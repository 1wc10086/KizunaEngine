package text

import (
	"errors"
	"fmt"
	"strings"

	"kizuna/enginego/core/textcodec"
)

// Limits copied from the Android reference (SjisTunnelDecoder.java). They are
// byte counts of the raw sjis_ext.bin mapping, not counts of usable pairs.
const (
	// MaxMappings is the largest canonical mapping: 0x3b rows of the 58
	// trail bytes left after reserving five separators.
	MaxMappings = 0x3b * 0x3a
	// MaxLegacyConfigurationMappings is the largest legacy 59-line
	// configuration mapping: 0x3b rows of 59 trail bytes.
	MaxLegacyConfigurationMappings = 0x3b * 0x3b
	// MaxInputBytes is the fixed 4 MiB text limit of the reference.
	MaxInputBytes = 4 * 1024 * 1024
)

// avoid lists trail bytes reserved by the canonical tunnel profile. They are
// excluded because the tunnel reuses CP932 lead bytes whose 0x00-0x3f range
// would otherwise collide with separators the game needs in strings.
var avoid = []byte{9, 10, 13, 32, 44}

// legacyConfigurationAvoid is the older profile: comma is a legal trail byte
// because legacy configuration lines are 59 columns wide.
var legacyConfigurationAvoid = []byte{9, 10, 13, 32}

var (
	errMappingLength  = errors.New("Invalid sjis_ext.bin byte length")
	errMappingValue   = errors.New("NUL/surrogate mapping is unsupported")
	errInputLimit     = errors.New("Text input exceeds limit or is missing")
	errTruncatedCP932 = errors.New("Truncated CP932 character")
	errNULTunnel      = errors.New("NUL inside tunnel pair")
	errReservedTrail  = errors.New("Reserved low byte in tunnel pair")
	errNoMapping      = errors.New("Tunnel pair has no mapping entry")
)

// tunnel is one SjisTunnelDecoder profile: a UTF-16LE mapping table plus the
// trail-byte reservation set that fixes its row width. Tunnel numbering comes
// from arcusmaximus/VNTranslationTools (MIT): a pair (lead, low<0x40) selects
// row = lead-0x81 (0x81..0x9f) or 31+lead-0xe0 (0xe0..0xfc) and column =
// low with the reserved bytes removed.
type tunnel struct {
	mapping  []rune
	avoid    []byte
	rowWidth int
}

// newTunnel validates one sjis_ext mapping table. maximum is the profile's
// entry cap; the byte length must be even and at most maximum*2.
func newTunnel(utf16leMapping []byte, avoid []byte, maximum int) (*tunnel, error) {
	t := &tunnel{avoid: avoid, rowWidth: 0x3f - len(avoid)}
	if len(utf16leMapping)%2 != 0 || len(utf16leMapping) > maximum*2 {
		return nil, errMappingLength
	}
	t.mapping = make([]rune, len(utf16leMapping)/2)
	for index := range t.mapping {
		value := rune(utf16leMapping[index*2]) | rune(utf16leMapping[index*2+1])<<8
		// The reference stores UTF-16 code units; NUL and lone surrogates
		// cannot be represented safely in the output string.
		if value == 0 || (value >= 0xd800 && value <= 0xdfff) {
			return nil, errMappingValue
		}
		t.mapping[index] = value
	}
	return t, nil
}

// decode converts CP932 text, replacing tunnel pairs with their mapping entry.
// Malformed CP932 and unmapped tunnel pairs are errors, never U+FFFD.
func (t *tunnel) decode(input []byte) (string, error) {
	if len(input) > MaxInputBytes {
		return "", errInputLimit
	}
	var output strings.Builder
	output.Grow(len(input))
	index := 0
	ordinaryStart := 0
	for index < len(input) {
		high := input[index]
		// CP932 ASCII and half-width katakana are handled explicitly:
		// ICU's windows-31j provider swaps some IBM control codes (0x1a ->
		// U+001C), but Windows CP932 is byte-for-code-point here.
		if high < 0x80 || (high >= 0xa1 && high <= 0xdf) {
			if err := appendOrdinary(&output, input[ordinaryStart:index]); err != nil {
				return "", err
			}
			if high < 0x80 {
				output.WriteByte(high)
			} else {
				output.WriteRune(0xff61 + rune(high-0xa1))
			}
			index++
			ordinaryStart = index
			continue
		}
		// Windows MultiByteToWideChar(932) and Python CP932 keep these
		// single bytes; the JDK windows-31j codec rejects them. Map them
		// explicitly so every host agrees with the Windows reference.
		if high == 0x80 || high == 0xa0 || high >= 0xfd {
			if err := appendOrdinary(&output, input[ordinaryStart:index]); err != nil {
				return "", err
			}
			switch {
			case high == 0x80:
				output.WriteRune(0x80)
			case high == 0xa0:
				output.WriteRune(0xf8f0)
			default:
				output.WriteRune(0xf8f1 + rune(high-0xfd))
			}
			index++
			ordinaryStart = index
			continue
		}
		lead := (high >= 0x81 && high < 0xa0) || (high >= 0xe0 && high < 0xfd)
		if !lead {
			index++
			continue
		}
		if index+1 >= len(input) {
			return "", errTruncatedCP932
		}
		low := input[index+1]
		if low < 0x40 {
			if low == 0 {
				return "", errNULTunnel
			}
			for _, excluded := range t.avoid {
				if low == excluded {
					return "", errReservedTrail
				}
			}
			if err := appendOrdinary(&output, input[ordinaryStart:index]); err != nil {
				return "", err
			}
			highIndex := int(high - 0x81)
			if high >= 0xa0 {
				highIndex = 0x1f + int(high-0xe0)
			}
			lowIndex := int(low)
			for at := len(t.avoid) - 1; at >= 0; at-- {
				if lowIndex > int(t.avoid[at]) {
					lowIndex--
				}
			}
			mappingIndex := highIndex*t.rowWidth + lowIndex - 1
			if mappingIndex < 0 || mappingIndex >= len(t.mapping) {
				return "", errNoMapping
			}
			output.WriteRune(t.mapping[mappingIndex])
			index += 2
			ordinaryStart = index
			continue
		}
		// Trail >= 0x40 is an ordinary CP932 pair; validation happens when
		// the surrounding ordinary run is flushed.
		index += 2
	}
	if err := appendOrdinary(&output, input[ordinaryStart:]); err != nil {
		return "", err
	}
	return output.String(), nil
}

// appendOrdinary strictly decodes a run of ordinary CP932 bytes. The run can
// only contain complete lead/trail pairs by construction, but single bytes are
// handled too so the helper mirrors a reporting CharsetDecoder.
func appendOrdinary(output *strings.Builder, segment []byte) error {
	table := textcodec.WinTableFor(textcodec.Cp932)
	for index := 0; index < len(segment); {
		value := segment[index]
		switch {
		case value < 0x80:
			output.WriteByte(value)
			index++
		case value >= 0xa1 && value <= 0xdf:
			output.WriteRune(0xff61 + rune(value-0xa1))
			index++
		case textcodec.IsCP932Lead(value):
			if index+1 >= len(segment) {
				return errTruncatedCP932
			}
			decoded, ok := table.RuneAt(value, segment[index+1])
			if !ok {
				return fmt.Errorf("Invalid CP932 sequence at byte %d", index)
			}
			output.WriteRune(decoded)
			index += 2
		default:
			// 0x80, 0xa0 and 0xfd..0xff never reach an ordinary run; the
			// JDK windows-31j decoder rejects them, so report rather than map.
			return fmt.Errorf("Invalid CP932 sequence at byte %d", index)
		}
	}
	return nil
}

// encodeCharacter returns one exact CP932 or tunnel representation of point,
// or nil when no reversible representation exists. This is the Java
// SjisTunnelDecoder.encodeCharacter: prefer the code page's own encoding, but
// only when it decodes back to the same code point (Windows-31J encoders accept
// aliases such as U+00A5 for ASCII backslash), then fall back to the tunnel.
func (t *tunnel) encodeCharacter(point rune) []byte {
	if point <= 0 || point > 0x10ffff || (point >= 0xd800 && point <= 0xdfff) {
		return nil
	}
	if point <= 0x80 {
		return []byte{byte(point)}
	}
	if point >= 0xff61 && point <= 0xff9f {
		return []byte{byte(0xa1 + point - 0xff61)}
	}
	if point == 0xf8f0 {
		return []byte{0xa0}
	}
	if point >= 0xf8f1 && point <= 0xf8f3 {
		return []byte{byte(0xfd + point - 0xf8f1)}
	}
	character := string(point)
	if encoded, err := textcodec.EncodeCP932(character); err == nil {
		if decoded, err := t.decode(encoded); err == nil && decoded == character {
			return encoded
		}
	}
	for index, value := range t.mapping {
		if value != point {
			continue
		}
		row := index / t.rowWidth
		low := index%t.rowWidth + 1
		for _, excluded := range t.avoid {
			if low >= int(excluded) {
				low++
			}
		}
		lead := byte(0x81 + row)
		if row >= 0x1f {
			lead = byte(0xe0 + row - 0x1f)
		}
		return []byte{lead, byte(low)}
	}
	return nil
}
