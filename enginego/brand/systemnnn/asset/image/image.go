// Package image decodes SystemNNN DWQ image members: the PACKTYPE=0 BMP
// profile (with strict or advisory embedded bitmap sizes) and JPEG payloads.
//
// All multi-byte fields are read explicitly little-endian. Inputs are bounded
// before allocation, and every failure returns a zero Image with no partial
// pixels.
package image

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"syscall"
)

// NoByte marks a Status without a meaningful byte offset.
const NoByte = ^uint64(0)

// Limits shared with the reference implementation.
const (
	MaxInputBytes = 64 * 1024 * 1024
	MaxPixels     = 16 * 1024 * 1024
	MaxDimension  = 8192
)

// ErrorCode enumerates image failures.
type ErrorCode int

const (
	Ok ErrorCode = iota
	NotFound
	ReadFailed
	UnsupportedFormat
	InvalidFormat
	LimitExceeded
)

// String returns the stable reference name of the code.
func (c ErrorCode) String() string {
	switch c {
	case Ok:
		return "Ok"
	case NotFound:
		return "NotFound"
	case ReadFailed:
		return "ReadFailed"
	case UnsupportedFormat:
		return "UnsupportedFormat"
	case InvalidFormat:
		return "InvalidFormat"
	case LimitExceeded:
		return "LimitExceeded"
	}
	return "Unknown"
}

// Status is a typed result code with an optional byte position and detail.
type Status struct {
	Code       ErrorCode
	ByteOffset uint64
	Detail     string
}

// OK reports whether the operation succeeded.
func (s Status) OK() bool { return s.Code == Ok }

func okStatus() Status { return Status{Code: Ok, ByteOffset: NoByte} }

func failure(code ErrorCode, offset uint64, detail string) Status {
	return Status{Code: code, ByteOffset: offset, Detail: detail}
}

// Image is a decoded RGB8 canvas with a top-left origin and no row padding.
// A successful decode has exactly Width*Height*3 bytes; no alpha is inferred.
type Image struct {
	Width          uint32
	Height         uint32
	SourceBitDepth uint16
	RGB            []byte
}

// ImageResult is either a decoded Image or a failure with a zero Image.
type ImageResult struct {
	Status Status
	Image  Image
}

// BitmapSizeFields selects how the embedded BMP's redundant size fields are
// treated. Exact (the type-0 file profile) requires them to match the computed
// layout. Advisory (the runtime DWQ loader) consumes only the padded rows and
// ignores unused trailing bytes.
type BitmapSizeFields int

const (
	Exact BitmapSizeFields = iota
	Advisory
)

func imageFailure(code ErrorCode, offset uint64, detail string) ImageResult {
	return ImageResult{Status: failure(code, offset, detail)}
}

const (
	dwqHeaderBytes        = 64
	bitmapFileHeaderBytes = 14
	bitmapInfoHeaderBytes = 40
	paletteOffset         = dwqHeaderBytes + bitmapFileHeaderBytes + bitmapInfoHeaderBytes
)

// legacyDWQHeader is the original text-only prefix; its dimensions come from
// the embedded DIB instead of DWQ fields 36/40.
const legacyDWQHeader = "IF PACKTYPE==0  CUT THIS 64 BYTETHEN REMAKE BMP PACKTYPE=0      "

func u16(data []byte, at uint64) uint16 {
	return binary.LittleEndian.Uint16(data[at : at+2])
}

func u32(data []byte, at uint64) uint32 {
	return binary.LittleEndian.Uint32(data[at : at+4])
}

func signed32(value uint32) int64 {
	// Direct uint32 -> int32 conversion of out-of-range values is
	// implementation-defined in C++; the reference subtracts 2^32.
	if value <= 0x7fffffff {
		return int64(value)
	}
	return int64(value) - 0x100000000
}

func matches(data []byte, at uint64, text string) bool {
	for i := 0; i < len(text); i++ {
		if data[at+uint64(i)] != text[i] {
			return false
		}
	}
	return true
}

func spaces(data []byte, begin, end uint64) bool {
	for at := begin; at < end; at++ {
		if data[at] != ' ' {
			return false
		}
	}
	return true
}

// DecodeDWQ decodes the restricted uncompressed, unmasked PACKTYPE=0 profile.
// The canonical "BMP" prefix supplies canvas dimensions in DWQ fields 36/40;
// the legacy text prefix derives them from the embedded DIB.
func DecodeDWQ(data []byte, sizes BitmapSizeFields) ImageResult {
	size := uint64(len(data))
	if size > MaxInputBytes {
		return imageFailure(LimitExceeded, NoByte, "DWQ input exceeds byte limit")
	}
	if size < dwqHeaderBytes {
		return imageFailure(InvalidFormat, size, "Truncated 64-byte DWQ header")
	}
	canonical := matches(data, 0, "BMP             ")
	if !canonical && !matches(data, 0, legacyDWQHeader) {
		return imageFailure(UnsupportedFormat, 0, "Unrecognized BMP DWQ prefix")
	}
	if canonical && (!spaces(data, 16, 32) || !spaces(data, 44, 48)) {
		return imageFailure(UnsupportedFormat, 16, "Noncanonical DWQ reserved fields are unsupported")
	}
	if !matches(data, 48, "PACKTYPE=0      ") {
		return imageFailure(UnsupportedFormat, 48, "Only unmasked PACKTYPE=0 is supported")
	}
	// DWQ bytes 32..35 are opaque. The type-0 writer does not store a size there.
	if size < paletteOffset {
		return imageFailure(InvalidFormat, size, "Truncated bitmap headers")
	}
	if !matches(data, 64, "BM") {
		return imageFailure(UnsupportedFormat, 64, "Embedded bitmap signature is unsupported")
	}
	if u16(data, 70) != 0 || u16(data, 72) != 0 {
		return imageFailure(InvalidFormat, 70, "Bitmap reserved words must be zero")
	}
	if u32(data, 78) != bitmapInfoHeaderBytes {
		return imageFailure(UnsupportedFormat, 78, "Only a 40-byte bitmap info header is supported")
	}
	if u16(data, 90) != 1 {
		return imageFailure(InvalidFormat, 90, "Bitmap planes must equal one")
	}
	bitDepth := u16(data, 92)
	if bitDepth != 8 && bitDepth != 24 {
		return imageFailure(UnsupportedFormat, 92, "Only 8-bit and 24-bit DWQ data is supported")
	}
	if u32(data, 94) != 0 {
		return imageFailure(UnsupportedFormat, 94, "Compressed bitmap data is unsupported")
	}

	bitmapWidth := signed32(u32(data, 82))
	bitmapHeight := signed32(u32(data, 86))
	heightMagnitude := bitmapHeight
	if heightMagnitude < 0 {
		heightMagnitude = -heightMagnitude
	}
	dwqWidth := bitmapWidth
	dwqHeight := heightMagnitude
	if canonical {
		dwqWidth = signed32(u32(data, 36))
		dwqHeight = signed32(u32(data, 40))
	}
	if bitmapWidth <= 0 || bitmapHeight == 0 || dwqWidth <= 0 || dwqHeight <= 0 {
		offset := uint64(82)
		if canonical {
			offset = 36
		}
		return imageFailure(InvalidFormat, offset,
			"Widths and DWQ height must be positive; bitmap height must be nonzero")
	}
	if bitmapWidth > MaxDimension || heightMagnitude > MaxDimension ||
		dwqWidth > MaxDimension || dwqHeight > MaxDimension {
		return imageFailure(LimitExceeded, 82, "Image dimension exceeds limit")
	}
	if dwqWidth != bitmapWidth || dwqHeight != heightMagnitude {
		return imageFailure(InvalidFormat, 36, "DWQ and bitmap dimensions disagree")
	}
	width := uint64(bitmapWidth)
	height := uint64(heightMagnitude)
	pixels := width * height
	if pixels > MaxPixels {
		return imageFailure(LimitExceeded, 82, "Image pixel count exceeds limit")
	}

	colorsUsed := u32(data, 110)
	colorsImportant := u32(data, 114)
	var paletteCount uint64
	if bitDepth == 8 {
		if colorsUsed > 256 {
			return imageFailure(InvalidFormat, 110, "Palette count exceeds 256 entries")
		}
		paletteCount = uint64(colorsUsed)
		if colorsUsed == 0 {
			paletteCount = 256
		}
		if uint64(colorsImportant) > paletteCount {
			return imageFailure(InvalidFormat, 114, "Important colors exceed palette count")
		}
	} else if colorsUsed != 0 || colorsImportant != 0 {
		return imageFailure(UnsupportedFormat, 110, "Truecolor palette tables are unsupported")
	}

	paletteBytes := paletteCount * 4
	rowBytes := width * (uint64(bitDepth) / 8)
	rowStride := (rowBytes + 3) &^ 3
	rowPayload := rowStride * height
	rgbBytes := pixels * 3
	bitmapPixelOffset := bitmapFileHeaderBytes + bitmapInfoHeaderBytes + paletteBytes
	bitmapBytes := bitmapPixelOffset + rowPayload
	totalBytes := dwqHeaderBytes + bitmapBytes
	// After the dimension checks every product is far below 2^64, so the
	// reference's checked arithmetic can only fail on this resource limit.
	if totalBytes > MaxInputBytes {
		return imageFailure(LimitExceeded, 82, "Image size arithmetic exceeds resource limit")
	}
	if uint64(u32(data, 74)) != bitmapPixelOffset {
		return imageFailure(InvalidFormat, 74, "Bitmap pixel offset must follow the contiguous palette")
	}
	if sizes == Exact {
		if uint64(u32(data, 66)) != bitmapBytes {
			return imageFailure(InvalidFormat, 66, "Bitmap file size disagrees with computed layout")
		}
		declaredRowPayload := uint64(u32(data, 98))
		if declaredRowPayload != 0 && declaredRowPayload != rowPayload {
			return imageFailure(InvalidFormat, 98, "Bitmap image size disagrees with padded rows")
		}
	}
	if size < totalBytes {
		return imageFailure(InvalidFormat, size, "Truncated palette or pixel rows")
	}
	// PC LoadDWQData consumes the padded rows, then closes an unmasked type-0
	// member. Remaining bytes are unused, not an implicit alpha mask.
	if sizes == Exact && size != totalBytes {
		return imageFailure(InvalidFormat, totalBytes, "Trailing DWQ payload is unsupported by this profile")
	}

	out := Image{
		Width:          uint32(width),
		Height:         uint32(height),
		SourceBitDepth: bitDepth,
		RGB:            make([]byte, rgbBytes),
	}
	dataOffset := dwqHeaderBytes + bitmapPixelOffset
	for y := uint64(0); y < height; y++ {
		sourceRow := dataOffset + y*rowStride
		outputRow := y * width * 3
		if bitDepth == 24 {
			// The type-0 writer already swapped BMP BGR to RGB and normalized
			// row order, so rows are copied verbatim.
			copy(out.RGB[outputRow:outputRow+rowBytes], data[sourceRow:sourceRow+rowBytes])
			continue
		}
		for x := uint64(0); x < width; x++ {
			paletteIndex := uint64(data[sourceRow+x])
			if paletteIndex >= paletteCount {
				return imageFailure(InvalidFormat, sourceRow+x, "Pixel index exceeds declared palette")
			}
			color := paletteOffset + paletteIndex*4
			output := outputRow + x*3
			out.RGB[output] = data[color+2]
			out.RGB[output+1] = data[color+1]
			out.RGB[output+2] = data[color]
		}
	}
	return ImageResult{Status: okStatus(), Image: out}
}

// LoadDWQ reads an ordinary DWQ file after checking its size, then decodes it
// in Exact mode. A missing path is NotFound and a non-regular file is
// ReadFailed.
func LoadDWQ(filename string) ImageResult {
	info, err := os.Stat(filename)
	if err != nil {
		if os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
			return imageFailure(NotFound, NoByte, "DWQ file was not found")
		}
		return imageFailure(ReadFailed, NoByte, "Cannot inspect DWQ file")
	}
	if !info.Mode().IsRegular() {
		return imageFailure(ReadFailed, NoByte, "DWQ input must be an ordinary file")
	}
	file, err := os.Open(filename)
	if err != nil {
		return imageFailure(ReadFailed, NoByte, "Cannot open DWQ file")
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || stat.Size() < 0 {
		return imageFailure(ReadFailed, NoByte, "Cannot determine DWQ file length")
	}
	length := uint64(stat.Size())
	if length > MaxInputBytes {
		return imageFailure(LimitExceeded, NoByte, "DWQ input exceeds byte limit")
	}
	data := make([]byte, int(length))
	if _, err := io.ReadFull(file, data); err != nil {
		return imageFailure(ReadFailed, NoByte, "DWQ file read was incomplete")
	}
	var probe [1]byte
	if n, _ := file.Read(probe[:]); n != 0 {
		return imageFailure(ReadFailed, NoByte, "DWQ file length changed or final read failed")
	}
	return DecodeDWQ(data, Exact)
}
