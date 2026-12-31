// Package text decodes SystemNNN's game text: CP932 with the optional
// sjis_ext.bin tunnel mapping, followed by the optional UIF Unicode
// substitution table. It also encodes player input back to game bytes.
//
// The reference is the Android host implementation (SjisTunnelDecoder.java and
// GameTextDecoder.java). Behaviour is kept deliberately strict: malformed
// CP932, unmapped tunnel pairs and ambiguous UIF inverses return errors instead
// of silently substituting U+FFFD, because the caller must not write corrupted
// bytes back into script data.
package text

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/systemnnn/asset/resource"
)

// Decoder holds both tunnel profiles plus the UIF substitution tables. It is
// read-only after Load and safe for concurrent use.
type Decoder struct {
	sjis                 *tunnel
	configuration        *tunnel
	substitutions        map[rune]rune
	inverseSubstitutions map[rune]int32
}

// Load resolves the optional sjis_ext.bin and uif_config.json below root.
// Missing files preserve the CP932-only fallback; the tunnel mapping is only
// enabled when sjis_ext.bin is actually present, never by content guessing.
func Load(root string) (*Decoder, error) {
	tunnelBytes := []byte{}
	if path := resource.FindFile(root, "sjis_ext.bin", nil); path != "" {
		data, err := readBounded(path, 2*MaxMappings)
		if err != nil {
			return nil, err
		}
		tunnelBytes = data
	}
	var uif []byte
	if path := resource.FindFile(root, "uif_config.json", nil); path != "" {
		data, err := readBounded(path, maxUIFBytes)
		if err != nil {
			return nil, err
		}
		uif = data
	}
	return newDecoder(tunnelBytes, uif)
}

// newDecoder builds a Decoder from raw file contents. tunnelBytes may be empty
// and uif may be nil. The canonical profile is validated first, exactly like
// the Java constructor, so an oversized mapping reports the canonical limit.
func newDecoder(tunnelBytes, uif []byte) (*Decoder, error) {
	sjis, err := newTunnel(tunnelBytes, avoid, MaxMappings)
	if err != nil {
		return nil, err
	}
	configuration, err := newTunnel(tunnelBytes, legacyConfigurationAvoid, MaxLegacyConfigurationMappings)
	if err != nil {
		return nil, err
	}
	table, err := parseSubstitutions(uif)
	if err != nil {
		return nil, err
	}
	inverse := make(map[rune]int32, len(table))
	for source, target := range table {
		// -1 marks a target reachable from several sources: encoding it
		// would be a guess, so EncodeInput refuses it (Java merge -> -1).
		if _, exists := inverse[target]; exists {
			inverse[target] = -1
		} else {
			inverse[target] = int32(source)
		}
	}
	return &Decoder{
		sjis:                 sjis,
		configuration:        configuration,
		substitutions:        table,
		inverseSubstitutions: inverse,
	}, nil
}

// Decode decodes script text with the canonical 58-column tunnel profile and
// applies the UIF substitution table once (no recursive substitution).
func (d *Decoder) Decode(input []byte) (string, error) {
	decoded, err := d.sjis.decode(input)
	if err != nil {
		return "", err
	}
	return d.substitute(decoded), nil
}

// DecodeConfiguration decodes legacy 59-line configuration text. Some accepted
// local translations mix unmarked legacy59 configuration strings into SPT
// scripts; the caller decides which profile a byte range belongs to. There is
// no content or language heuristic here.
func (d *Decoder) DecodeConfiguration(input []byte) (string, error) {
	decoded, err := d.configuration.decode(input)
	if err != nil {
		return "", err
	}
	return d.substitute(decoded), nil
}

// EncodeInput converts UTF-8 player input back to game bytes, capped at
// maxBytes. UIF targets are encoded through their original source character;
// a target produced by several sources is rejected as ambiguous.
func (d *Decoder) EncodeInput(input string, maxBytes int) ([]byte, error) {
	if maxBytes < 0 || maxBytes > MaxInputBytes {
		return nil, errors.New("无效的输入长度限制")
	}
	result := make([]byte, 0, min(len(input), maxBytes))
	for _, point := range input {
		if isISOControl(point) || (point >= 0xd800 && point <= 0xdfff) {
			return nil, errors.New("输入中含有不可用字符")
		}
		source, hasSource := d.inverseSubstitutions[point]
		if hasSource && source < 0 {
			return nil, errors.New("这个字对应多个原版字符，无法确定游戏所需的编码")
		}
		var encoded []byte
		if hasSource && !isISOControl(rune(source)) {
			encoded = d.sjis.encodeCharacter(rune(source))
		}
		// Fall back to the glyph itself only when the UIF table leaves it
		// unchanged; a substituted glyph must not be written as its display
		// form when the game encodes the source instead.
		if encoded == nil {
			if replacement, ok := d.substitutions[point]; !ok || replacement == point {
				encoded = d.sjis.encodeCharacter(point)
			}
		}
		if encoded == nil {
			return nil, fmt.Errorf("游戏编码无法表示「%s」", string(point))
		}
		if len(encoded) > maxBytes-len(result) {
			return nil, fmt.Errorf("输入超过 %d 字节", maxBytes)
		}
		result = append(result, encoded...)
	}
	return result, nil
}

// substitute applies the UIF table in one pass over code points.
func (d *Decoder) substitute(text string) string {
	if len(d.substitutions) == 0 {
		return text
	}
	var result strings.Builder
	result.Grow(len(text))
	for _, point := range text {
		if replacement, ok := d.substitutions[point]; ok {
			result.WriteRune(replacement)
		} else {
			result.WriteRune(point)
		}
	}
	return result.String()
}

// isISOControl matches Character.isISOControl: C0, DEL and C1 controls.
func isISOControl(point rune) bool {
	return point <= 0x1f || (point >= 0x7f && point <= 0x9f)
}

// readBounded reads a whole resource, rejecting anything above limit. The
// reference checks the file length first and then every block, so a growing
// file cannot exceed the limit either.
func readBounded(path string, limit int) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	name := filepath.Base(path)
	tooLarge := func() error {
		return fmt.Errorf("Text configuration exceeds limit: %s", name)
	}
	if info.Size() > int64(limit) {
		return nil, tooLarge()
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, tooLarge()
	}
	return data, nil
}
