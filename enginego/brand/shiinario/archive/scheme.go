package archive

import "fmt"

// ImageArray is OpenShiina's ShiinaImage: the first CommonLength bytes of a
// shared array (the engine's built-in JPEG) followed by a per-game tail.
//
// The scheme database stores one large common part and only the tail per game;
// the decryptor indexes this concatenated view at a position chosen by the
// archive's PRNG. The slices are owned by the FormatManager and must not be
// modified after construction.
type ImageArray struct {
	common       []byte
	commonLength int
	tail         []byte
}

// NewImageArray joins common[:commonLength] with tail. commonLength may be less
// than len(common) but never more; a longer length would make At read outside
// the shared part and is rejected.
func NewImageArray(common []byte, commonLength int, tail []byte) (*ImageArray, error) {
	if commonLength < 0 || commonLength > len(common) {
		return nil, ErrCorrupt
	}
	return &ImageArray{common: common, commonLength: commonLength, tail: tail}, nil
}

// Len is the concatenated length (CommonLength + len(tail)).
func (im *ImageArray) Len() int {
	if im == nil {
		return 0
	}
	return im.commonLength + len(im.tail)
}

// At returns byte i of the concatenated image. i is always in [0, Len()).
func (im *ImageArray) At(i int) byte {
	if i < im.commonLength {
		return im.common[i]
	}
	return im.tail[i-im.commonLength]
}

// DecryptExtra is the optional pre/post step of a game's entries. It is run as
// flags 0x202 before unpacking and 0x204 after unpacking. data is modified in
// place; index and length identify the region first decrypted by Decoder.
//
// Implementations return ErrCorrupt rather than panicking when the region is
// shorter than the algorithm's fixed offsets require.
type DecryptExtra interface {
	Decrypt(data []byte, index int, length uint32, flags uint32) error
}

// EncryptionScheme is one game/engine key set from Formats.Json.
//
// Nil-ness is significant: CryptKey == nil means the scheme has no content key
// (WARC 1.0/1.1, or a game whose entries are not encrypted), while an empty
// non-nil slice is a malformed scheme that must not be used. The same applies
// to Region and DecodeBin.
type EncryptionScheme struct {
	Name          string
	OriginalTitle string
	Version       int
	EntryNameSize int
	// CryptKey is the per-game byte key indexed by the decoder's running state.
	CryptKey []byte
	// HelperKey is the five dword key source for versions >= 2.35.
	HelperKey []uint32
	// Region is the 48x48 BGRA sample used by the Region CRC key step.
	Region []byte
	// DecodeBin is the 8 KiB substitution table for Decrypt2.
	DecodeBin []byte
	// ShiinaImage is the engine JPEG prefix plus the game tail.
	ShiinaImage *ImageArray
	// ExtraCrypt is nil when the game needs no pre/post transform.
	ExtraCrypt DecryptExtra
	// LargeAddressAware is consumed by the SCN VM (script heap), not by archives.
	LargeAddressAware bool
}

// NewWarc110 returns the keyless scheme used by WARC 1.0 and 1.1: 16-byte
// names, no CryptKey, no ShiinaImage. name is the game folder (or a selected
// scheme's name); it is only used for diagnostics and archive naming.
func NewWarc110(name string) *EncryptionScheme {
	return &EncryptionScheme{
		Name:          name,
		EntryNameSize: 0x10,
	}
}

// HasCryptKey reports whether content decryption applies. OpenShiina checks the
// optional value rather than the length, so an empty but present key is an
// error during decryption, not "no key".
func (s *EncryptionScheme) HasCryptKey() bool {
	return s != nil && s.CryptKey != nil
}

// ExtraCryptParameters carries the fields of Formats.Json's "ExtraCrypt" node.
type ExtraCryptParameters struct {
	// Type is the final component of "$type" (for example "YuruPlusCrypt").
	Type  string
	Seed  uint32
	Table []byte
	// KeyBytes is the hexadecimal "Key" string; Key is the numeric variant.
	KeyBytes []byte
	Key      uint32
}

func (p ExtraCryptParameters) table() ([]byte, error) {
	if len(p.Table) == 0 {
		return nil, fmt.Errorf("%w: %s has no DecodeTable", ErrCorrupt, p.Type)
	}
	return p.Table, nil
}

func (p ExtraCryptParameters) keyBytes() ([]byte, error) {
	if len(p.KeyBytes) == 0 {
		return nil, fmt.Errorf("%w: %s has no Key", ErrCorrupt, p.Type)
	}
	return p.KeyBytes, nil
}
