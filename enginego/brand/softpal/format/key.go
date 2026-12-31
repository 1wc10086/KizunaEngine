package format

import (
	"bytes"
	"fmt"
	"strings"
)

// PacKey is the fixed 32-byte lookup key of a PAC record. Unused trailing
// bytes are zero.
type PacKey [PacKeySize]byte

// NormalizePalNameBytes canonicalizes a name in place the same way the native
// engine does: path separators become backslashes and ASCII letters become
// uppercase.
//
// Multi-byte characters are left untouched: when the high bit of a byte is
// set, the next byte is skipped as its trail byte. This is why the loop is
// byte-oriented instead of a simple ASCII upper-casing of the whole buffer -
// uppercasing a Shift-JIS/GBK trail byte would corrupt the character.
func NormalizePalNameBytes(b []byte) {
	for i := range b {
		if b[i] == '/' {
			b[i] = '\\'
		}
	}

	for i := 0; i < len(b); {
		c := b[i]
		if c&0x80 != 0 {
			i += 2
			continue
		}
		if c >= 'a' && c <= 'z' {
			b[i] = c - ('a' - 'A')
		}
		i++
	}
}

// MakePacKey encodes a UTF-8 asset name through nls, normalizes it, and pads
// it to 32 bytes. The name must fit the fixed key width: PAL has no
// long-filename indirection for PAC lookups.
func MakePacKey(name string, nls Nls) (PacKey, error) {
	var key PacKey
	if name == "" {
		return key, &AssetError{Kind: AssetErrEmptyAssetName}
	}

	encoded, err := nls.Encode(name)
	if err != nil {
		return key, err
	}
	NormalizePalNameBytes(encoded)

	if len(encoded) == 0 {
		return key, &AssetError{Kind: AssetErrEmptyAssetName}
	}
	if len(encoded) > PacKeySize {
		return key, &AssetError{
			Kind:       AssetErrNameTooLong,
			EncodedLen: len(encoded),
			MaxLen:     PacKeySize,
			Name:       name,
		}
	}

	copy(key[:], encoded)
	return key, nil
}

// firstBucketByte returns the bucket index for a key. The bucket table has
// 255 entries, so 0xFF (255) cannot be represented.
func firstBucketByte(key PacKey) (byte, error) {
	first := key[0]
	if first == 0xFF {
		return 0, &AssetError{Kind: AssetErrPacUnsupportedBucket, FirstByte: first}
	}
	return first, nil
}

// KeyDisplayLossy renders a key for logs: decode through nls when possible,
// otherwise fall back to space-separated uppercase hex.
func KeyDisplayLossy(key PacKey, nls Nls) string {
	end := bytes.IndexByte(key[:], 0)
	if end < 0 {
		end = len(key)
	}
	if s, err := nls.Decode(key[:end]); err == nil {
		return s
	}
	parts := make([]string, end)
	for i, b := range key[:end] {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, " ")
}
