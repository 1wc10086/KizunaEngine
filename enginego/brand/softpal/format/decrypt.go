package format

import (
	"encoding/binary"
	"math/bits"
)

// DecryptDollarPayload reverses the obfuscation used by `$`-prefixed PAL
// payloads, in place.
//
// Per 4-byte little-endian word: the first byte is rotated left by a counter
// that starts at 4 and increments for every word, then the whole word is
// XORed with two constants. Only complete words are processed; a trailing
// remainder of 1-3 bytes is left as-is, exactly like the native code.
func DecryptDollarPayload(data []byte) {
	aligned := len(data) &^ 3
	rotate := uint32(4)

	for off := 0; off < aligned; off += 4 {
		chunk := data[off : off+4]
		chunk[0] = bits.RotateLeft8(chunk[0], int(rotate&7))
		rotate++

		value := binary.LittleEndian.Uint32(chunk)
		value ^= 0x084DF873
		value ^= 0xFF987DEE
		binary.LittleEndian.PutUint32(chunk, value)
	}
}

// DecryptPalDollarFile decrypts data in place when it starts with '$'. The
// first 0x10 bytes are the encryption header and are kept verbatim; the rest
// is the rotated/XORed payload. Returns false (and leaves data untouched) for
// plain files.
func DecryptPalDollarFile(name string, data []byte) (bool, error) {
	if len(data) == 0 || data[0] != '$' {
		return false, nil
	}
	if len(data) < 0x10 {
		return false, &AssetError{Kind: AssetErrInvalidEncryptedFile, Name: name, Len: int64(len(data))}
	}
	DecryptDollarPayload(data[0x10:])
	return true, nil
}
