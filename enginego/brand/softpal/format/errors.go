package format

import (
	"errors"
	"fmt"
)

// AssetErrorKind identifies which AssetError variant was produced, mirroring
// the Rust AssetError enum from pal-asset/src/error.rs.
type AssetErrorKind int

const (
	AssetErrIO AssetErrorKind = iota
	AssetErrEncodingDecode
	AssetErrEncodingEncode
	AssetErrNameTooLong
	AssetErrEmptyAssetName
	AssetErrInvalidArchiveDat
	AssetErrPacTooSmall
	AssetErrPacBucketOutOfRange
	AssetErrPacRecordOutOfRange
	AssetErrPacDataOutOfRange
	AssetErrPacUnsupportedBucket
	AssetErrAssetNotFound
	AssetErrInvalidEncryptedFile
	AssetErrVFS
)

// AssetError is the single error type for the SoftPAL asset layer. It keeps
// the same information the Rust enum carried so callers can branch on Kind
// (notably AssetErrAssetNotFound during ResourceManager bootstrap).
type AssetError struct {
	Kind AssetErrorKind

	Path   string // host path for IO / PAC / VFS errors
	NLS    string // "sjis", "gbk", or "utf-8"
	Text   string // input text for encode errors
	Name   string // asset name
	Reason string // human-readable detail for archive.dat / VFS errors

	Len         int64  // file length (PacTooSmall, InvalidEncryptedFile)
	EncodedLen  int    // NameTooLong
	MaxLen      int    // NameTooLong
	Bucket      int    // PacBucketOutOfRange
	First       uint32 // PacBucketOutOfRange
	Count       uint32 // PacBucketOutOfRange
	Offset      uint32 // PacDataOutOfRange
	Size        uint32 // PacDataOutOfRange
	RecordIndex uint32 // PacRecordOutOfRange
	FirstByte   byte   // PacUnsupportedBucket

	Err error // wrapped OS error for IO
}

func (e *AssetError) Error() string {
	switch e.Kind {
	case AssetErrIO:
		return fmt.Sprintf("I/O error at %s: %v", e.Path, e.Err)
	case AssetErrEncodingDecode:
		return fmt.Sprintf("failed to decode bytes as %s", e.NLS)
	case AssetErrEncodingEncode:
		return fmt.Sprintf("failed to encode %q as %s", e.Text, e.NLS)
	case AssetErrNameTooLong:
		return fmt.Sprintf("asset name %q encodes to %d bytes, but PAL pac keys allow at most %d bytes", e.Name, e.EncodedLen, e.MaxLen)
	case AssetErrEmptyAssetName:
		return "asset name is empty"
	case AssetErrInvalidArchiveDat:
		return fmt.Sprintf("invalid archive.dat: %s", e.Reason)
	case AssetErrPacTooSmall:
		return fmt.Sprintf("pac file %s is too small: %d bytes, expected at least 0x804", e.Path, e.Len)
	case AssetErrPacBucketOutOfRange:
		return fmt.Sprintf("pac file %s has out-of-range bucket %d: first=%d, count=%d", e.Path, e.Bucket, e.First, e.Count)
	case AssetErrPacRecordOutOfRange:
		return fmt.Sprintf("pac file %s has out-of-range record index %d", e.Path, e.RecordIndex)
	case AssetErrPacDataOutOfRange:
		return fmt.Sprintf("pac file %s has out-of-range data region offset=0x%08X, size=0x%08X", e.Path, e.Offset, e.Size)
	case AssetErrPacUnsupportedBucket:
		return fmt.Sprintf("PAL pac bucket table has 255 buckets; first byte 0x%02X cannot be represented", e.FirstByte)
	case AssetErrAssetNotFound:
		return fmt.Sprintf("asset not found: %s", e.Name)
	case AssetErrInvalidEncryptedFile:
		return fmt.Sprintf("encrypted PAL file %s is too short: %d bytes, expected at least 0x10", e.Name, e.Len)
	case AssetErrVFS:
		return fmt.Sprintf("virtual filesystem error at %s: %s", e.Path, e.Reason)
	default:
		return "asset error"
	}
}

// Unwrap exposes the underlying OS error for errors.Is/errors.As.
func (e *AssetError) Unwrap() error { return e.Err }

// IsAssetKind reports whether err is an *AssetError of the given kind.
func IsAssetKind(err error, kind AssetErrorKind) bool {
	var ae *AssetError
	return errors.As(err, &ae) && ae.Kind == kind
}

// IsAssetNotFound reports whether err means "the asset does not exist",
// which ResourceManager treats as a non-fatal search miss in some places.
func IsAssetNotFound(err error) bool { return IsAssetKind(err, AssetErrAssetNotFound) }

// ioError wraps an OS error with the path that produced it.
func ioError(path string, err error) error {
	if err == nil {
		return nil
	}
	return &AssetError{Kind: AssetErrIO, Path: path, Err: err}
}
