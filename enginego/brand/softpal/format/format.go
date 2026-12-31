// Package format is the Go port of the SoftPAL asset/archive layer
// (pal-asset from softpal-rs): PAC archives, PAL name keys, NLS name
// encodings, `$` payload decryption, ARCHIVE.DAT path lists, and the
// ResourceManager that ties them together for a game root.
//
// External asset names are UTF-8; the selected Nls converts them to the
// original byte-level PAL lookup keys. PAC files are always accessed through
// os.File + ReadAt, so multi-hundred-megabyte archives are never loaded whole.
package format

// PAC container layout, shared by pac.go and callers that need to reason
// about the on-disk format:
//
//	0x00        header (unused by this layer)
//	0x0C        255 buckets, 8 bytes each: u32 first record index, u32 count
//	0x804       record table, 40 bytes each: 32-byte key, u32 size, u32 offset
//
// Records are grouped by bucket; the bucket index is the first byte of the
// key. Data offsets/sizes are absolute within the PAC file.
const (
	PacKeySize           = 32
	PacBucketTableOffset = 0x0C
	PacBucketCount       = 255
	PacBucketTableSize   = PacBucketCount * 8
	PacRecordBase        = PacBucketTableOffset + PacBucketTableSize // 0x804
	PacRecordSize        = 40
)
