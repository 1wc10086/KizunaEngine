package dwq

// PNG support for DWQ PACKTYPE=8/8A. The reference's png.cpp validates the DWQ
// envelope, every chunk framing/CRC, the IDAT deflate stream and each scanline
// filter before libpng is allowed to decode pixels. This port keeps that
// validation and uses the standard library PNG decoder for the final raster.
// Only the non-strict PACKTYPE=8/8A profile used by the DWQ container is
// implemented; the strict 8A-only file profile has no caller here.

import (
	"bytes"
	"compress/zlib"
	"hash/crc32"
	stdimage "image"
	"image/color"
	"image/png"
	"io"

	assetimage "kizuna/enginego/brand/systemnnn/asset/image"
)

func crc32Checksum(data []byte) uint32 { return crc32.ChecksumIEEE(data) }

const (
	pngMaxChunks             = 65536
	pngMaxAncillaryChunkByte = 4 * 1024 * 1024
	pngMaxAncillaryBytes     = 8 * 1024 * 1024
	pngMaxLegacyTailBytes    = 64 * 1024
)

// payloadTail distinguishes an exact PNG member from the legacy DWQ writer
// that left up to 64 KiB of the previous compressed image after IEND.
type payloadTail int

const (
	payloadExact payloadTail = iota
	payloadLegacyDWQ
)

type pngImage struct {
	width           uint32
	height          uint32
	sourceColorType byte
	hasAlpha        bool
	margins         Margins
	rgba            []byte
}

func hasAt(data []byte, at uint64, text string) bool {
	for i := 0; i < len(text); i++ {
		if data[at+uint64(i)] != text[i] {
			return false
		}
	}
	return true
}

func be32(data []byte, at uint64) uint32 {
	return uint32(data[at])<<24 | uint32(data[at+1])<<16 |
		uint32(data[at+2])<<8 | uint32(data[at+3])
}

func alphabetic(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func typeIs(data []byte, at uint64, name string) bool {
	return data[at] == name[0] && data[at+1] == name[1] && data[at+2] == name[2] && data[at+3] == name[3]
}

func channelsForColor(color byte) uint64 {
	switch color {
	case 0, 3:
		return 1
	case 2:
		return 3
	case 4:
		return 2
	case 6:
		return 4
	}
	return 0
}

func depthSupported(color, depth byte) bool {
	if depth == 8 {
		return true
	}
	if depth == 16 {
		return color != 3
	}
	return (color == 0 || color == 3) && (depth == 1 || depth == 2 || depth == 4)
}

func keywordEnd(data []byte, begin, end uint64) (uint64, bool) {
	terminator := begin
	for terminator < end && data[terminator] != 0 && terminator-begin < 80 {
		terminator++
	}
	return terminator, terminator > begin && terminator < end && data[terminator] == 0 && terminator-begin <= 79
}

func transparencyValid(data []byte, at, length uint64, color, depth byte, paletteSize uint64) bool {
	if color == 3 {
		return length != 0 && length <= paletteSize
	}
	if (color != 0 && color != 2) || length != 2*channelsForColor(color) {
		return false
	}
	limit := uint64(1) << depth
	for pos := at; pos < at+length; pos += 2 {
		sample := uint64(data[pos])<<8 | uint64(data[pos+1])
		if sample >= limit {
			return false
		}
	}
	return true
}

type dataSpan struct {
	offset uint64
	size   uint64
}

type passLayout struct {
	stride uint64
	rows   uint64
}

type scanlinesLayout struct {
	passes [7]passLayout
	count  int
	size   uint64
}

func (s *scanlinesLayout) add(columns, rows, pixelBits uint64) {
	stride := (columns*pixelBits+7)/8 + 1
	s.passes[s.count] = passLayout{stride: stride, rows: rows}
	s.count++
	s.size += stride * rows
}

// scanlines mirrors the reference Adam7 pass table exactly, including the
// filter byte in each pass stride.
func scanlines(width, height, pixelBits uint64, interlaced bool) scanlinesLayout {
	var result scanlinesLayout
	if !interlaced {
		result.add(width, height, pixelBits)
		return result
	}
	grid := [7][4]uint64{
		{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4},
		{0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2},
	}
	for _, p := range grid {
		if width <= p[0] || height <= p[1] {
			continue
		}
		result.add((width-p[0]+p[2]-1)/p[2], (height-p[1]+p[3]-1)/p[3], pixelBits)
	}
	return result
}

// spanReader feeds the concatenated IDAT payloads to zlib and tracks how many
// compressed bytes remain. It implements io.ByteReader so flate never reads
// ahead into a second zlib stream.
type spanReader struct {
	data     []byte
	spans    []dataSpan
	index    int
	position uint64
}

func (r *spanReader) advance() {
	for r.index < len(r.spans) && r.position == r.spans[r.index].size {
		r.index++
		r.position = 0
	}
}

func (r *spanReader) Read(p []byte) (int, error) {
	r.advance()
	if r.index >= len(r.spans) {
		return 0, io.EOF
	}
	span := r.spans[r.index]
	remaining := span.size - r.position
	count := uint64(len(p))
	if count > remaining {
		count = remaining
	}
	copy(p[:int(count)], r.data[span.offset+r.position:span.offset+r.position+count])
	r.position += count
	return int(count), nil
}

func (r *spanReader) ReadByte() (byte, error) {
	r.advance()
	if r.index >= len(r.spans) {
		return 0, io.EOF
	}
	span := r.spans[r.index]
	value := r.data[span.offset+r.position]
	r.position++
	return value, nil
}

func (r *spanReader) remaining() uint64 {
	var total uint64
	for i := r.index; i < len(r.spans); i++ {
		size := r.spans[i].size
		if i == r.index {
			size -= r.position
		}
		total += size
	}
	return total
}

func (r *spanReader) currentOffset() uint64 {
	if r.index < len(r.spans) {
		return r.spans[r.index].offset
	}
	return assetimage.NoByte
}

// validateDeflate inflates the IDAT stream while checking that it produces
// exactly the expected raster size, that every row starts with a legal filter
// byte, and that no compressed bytes follow the single zlib stream.
func validateDeflate(data []byte, spans []dataSpan, layout scanlinesLayout) error {
	reader := &spanReader{data: data, spans: spans}
	inflater, err := zlib.NewReader(reader)
	if err != nil {
		return invalid(reader.currentOffset(), "Invalid or truncated PNG zlib stream")
	}
	defer inflater.Close()
	buffer := make([]byte, 32768)
	producedTotal := uint64(0)
	nextFilter := uint64(0)
	pass := 0
	rows := uint64(0)
	for {
		n, readErr := inflater.Read(buffer)
		produced := uint64(n)
		if producedTotal > layout.size || produced > layout.size-producedTotal {
			return invalid(reader.currentOffset(), "PNG inflate output exceeds the checked canvas")
		}
		after := producedTotal + produced
		for nextFilter < after {
			if buffer[nextFilter-producedTotal] > 4 {
				return invalid(reader.currentOffset(), "PNG row uses an invalid filter byte")
			}
			current := layout.passes[pass]
			nextFilter += current.stride
			rows++
			if rows == current.rows {
				pass++
				rows = 0
			}
		}
		producedTotal = after
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return invalid(reader.currentOffset(), "Invalid or truncated PNG zlib stream")
		}
		if n == 0 {
			return invalid(reader.currentOffset(), "PNG zlib stream made no progress")
		}
	}
	if producedTotal != layout.size {
		return invalid(assetimage.NoByte, "PNG zlib stream has no complete exact-size end")
	}
	if reader.remaining() != 0 {
		return invalid(reader.currentOffset(), "Trailing bytes or a second zlib stream in IDAT")
	}
	return nil
}

func toNRGBA(c color.Color) color.NRGBA {
	return color.NRGBAModel.Convert(c).(color.NRGBA)
}

// decodePNGPixels converts the standard decoder's output to straight RGBA8.
// Go's PNG decoder already applies tRNS, palette, sub-byte gray expansion and
// 16-to-8-bit reduction the same way the reference libpng pipeline does.
func decodePNGPixels(prefix []byte, width, height uint32, paletteSize uint64) ([]byte, error) {
	decoded, err := png.Decode(bytes.NewReader(prefix))
	if err != nil {
		return nil, invalid(assetimage.NoByte, "Bounded PNG decoding or cleanup failed")
	}
	bounds := decoded.Bounds()
	if bounds.Dx() != int(width) || bounds.Dy() != int(height) {
		return nil, invalid(assetimage.NoByte, "PNG decoder disagrees with checked dimensions")
	}
	rgba := make([]byte, uint64(width)*uint64(height)*4)
	at := 0
	switch src := decoded.(type) {
	case *stdimage.NRGBA:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				offset := src.PixOffset(x, y)
				copy(rgba[at:at+4], src.Pix[offset:offset+4])
				at += 4
			}
		}
	case *stdimage.NRGBA64:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				c := src.NRGBA64At(x, y)
				rgba[at] = byte(c.R >> 8)
				rgba[at+1] = byte(c.G >> 8)
				rgba[at+2] = byte(c.B >> 8)
				rgba[at+3] = byte(c.A >> 8)
				at += 4
			}
		}
	case *stdimage.Gray:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				v := src.GrayAt(x, y).Y
				rgba[at], rgba[at+1], rgba[at+2], rgba[at+3] = v, v, v, 255
				at += 4
			}
		}
	case *stdimage.Gray16:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				v := byte(src.Gray16At(x, y).Y >> 8)
				rgba[at], rgba[at+1], rgba[at+2], rgba[at+3] = v, v, v, 255
				at += 4
			}
		}
	case *stdimage.Paletted:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				index := src.ColorIndexAt(x, y)
				// Go's decoder silently extends an implicit palette; the
				// reference libpng rejects indices beyond the declared PLTE.
				if uint64(index) >= paletteSize {
					return nil, invalid(assetimage.NoByte, "PNG index exceeds the palette")
				}
				c := toNRGBA(src.Palette[index])
				rgba[at], rgba[at+1], rgba[at+2], rgba[at+3] = c.R, c.G, c.B, c.A
				at += 4
			}
		}
	default:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				c := toNRGBA(decoded.At(x, y))
				rgba[at], rgba[at+1], rgba[at+2], rgba[at+3] = c.R, c.G, c.B, c.A
				at += 4
			}
		}
	}
	return rgba, nil
}

// decodePNG validates a DWQ PNG envelope and returns its RGBA canvas.
func decodePNG(data []byte, tail payloadTail) (pngImage, error) {
	if uint64(len(data)) > assetimage.MaxInputBytes {
		return pngImage{}, limitExceeded(assetimage.NoByte, "DWQ input exceeds byte limit")
	}
	if len(data) < dwqHeader {
		return pngImage{}, invalid(uint64(len(data)), "Truncated 64-byte DWQ header")
	}
	hasMargins := data[58] == 'A'
	if !hasAt(data, 0, "PNG") || !hasAt(data, 48, "PACKTYPE=8") ||
		(!hasMargins && data[58] != ' ' && data[58] != 0) {
		return pngImage{}, unsupported(0, "Expected PNG PACKTYPE=8 or 8A")
	}
	width := le32(data, 36)
	storedHeight := le32(data, 40)
	height := storedHeight
	if storedHeight&0x80000000 != 0 {
		height = 0 - storedHeight
	}
	if width == 0 || height == 0 || width > 0x7fffffff || height > 0x7fffffff {
		return pngImage{}, invalid(36, "DWQ width and height must be positive signed32 values")
	}
	if width > assetimage.MaxDimension || height > assetimage.MaxDimension {
		return pngImage{}, limitExceeded(36, "Canvas dimension exceeds limit")
	}
	pixels := uint64(width) * uint64(height)
	if pixels > assetimage.MaxPixels {
		return pngImage{}, limitExceeded(36, "Canvas pixel count exceeds limit")
	}
	var margins Margins
	if hasMargins {
		margins = Margins{Top: le32(data, 16), Left: le32(data, 20), Right: le32(data, 24), Bottom: le32(data, 28)}
		if uint64(margins.Left)+uint64(margins.Right) >= uint64(width) ||
			uint64(margins.Top)+uint64(margins.Bottom) >= uint64(height) {
			return pngImage{}, invalid(16, "Cut margins must leave a positive region within the full canvas")
		}
	}
	if uint64(le32(data, 32)) != uint64(len(data))-dwqHeader {
		return pngImage{}, invalid(32, "DWQ PNG size differs from exact payload length")
	}
	signature := [8]byte{137, 80, 78, 71, 13, 10, 26, 10}
	if uint64(len(data))-dwqHeader < uint64(len(signature)) {
		return pngImage{}, invalid(64, "Missing or truncated PNG signature")
	}
	for i := range signature {
		if data[64+i] != signature[i] {
			return pngImage{}, invalid(64, "Missing or truncated PNG signature")
		}
	}

	var compressed []dataSpan
	position := uint64(72)
	chunks := uint64(0)
	ancillaryBytes := uint64(0)
	paletteSize := uint64(0)
	singletonFlags := uint(0)
	seenHeader := false
	seenIDAT := false
	endedIDAT := false
	seenEnd := false
	seenTransparency := false
	var colorType, depth, interlace byte
	pngEnd := uint64(0)

	for position < uint64(len(data)) {
		chunks++
		if chunks > pngMaxChunks {
			return pngImage{}, limitExceeded(position, "PNG chunk count exceeds limit")
		}
		if uint64(len(data))-position < 12 {
			return pngImage{}, invalid(position, "Truncated PNG chunk framing")
		}
		length := uint64(be32(data, position))
		if length > 0x7fffffff || length > uint64(len(data))-position-12 {
			return pngImage{}, invalid(position, "PNG chunk length exceeds its bounded input")
		}
		typeAt := position + 4
		dataAt := position + 8
		next := position + 12 + length
		for i := uint64(0); i < 4; i++ {
			if !alphabetic(data[typeAt+i]) {
				return pngImage{}, invalid(typeAt+i, "PNG chunk type must contain letters only")
			}
		}
		if data[typeAt+2]&0x20 != 0 {
			return pngImage{}, invalid(typeAt+2, "PNG chunk reserved type bit is set")
		}
		actualCRC := crc32Checksum(data[typeAt : dataAt+length])
		if actualCRC != be32(data, dataAt+length) {
			return pngImage{}, invalid(dataAt+length, "PNG chunk CRC mismatch")
		}
		ihdr := typeIs(data, typeAt, "IHDR")
		idat := typeIs(data, typeAt, "IDAT")
		iend := typeIs(data, typeAt, "IEND")
		plte := typeIs(data, typeAt, "PLTE")
		trns := typeIs(data, typeAt, "tRNS")
		if !seenHeader && !ihdr {
			return pngImage{}, invalid(typeAt, "IHDR must be the first PNG chunk")
		}
		if ihdr {
			if seenHeader || chunks != 1 || length != 13 {
				return pngImage{}, invalid(position, "PNG requires exactly one 13-byte first IHDR")
			}
			seenHeader = true
			pngWidth := be32(data, dataAt)
			pngHeight := be32(data, dataAt+4)
			if pngWidth == 0 || pngHeight == 0 {
				return pngImage{}, invalid(dataAt, "PNG canvas must be nonzero")
			}
			if pngWidth > assetimage.MaxDimension || pngHeight > assetimage.MaxDimension ||
				uint64(pngWidth)*uint64(pngHeight) > assetimage.MaxPixels {
				return pngImage{}, limitExceeded(dataAt, "PNG canvas exceeds resource limit")
			}
			if pngWidth != width || pngHeight != height {
				return pngImage{}, invalid(dataAt, "PNG IHDR and DWQ dimensions disagree")
			}
			depth = data[dataAt+8]
			colorType = data[dataAt+9]
			interlace = data[dataAt+12]
			if channelsForColor(colorType) == 0 || !depthSupported(colorType, depth) ||
				data[dataAt+10] != 0 || data[dataAt+11] != 0 || interlace > 1 {
				return pngImage{}, unsupported(dataAt+8, "Unsupported PNG image profile")
			}
		} else if plte {
			entries := length / 3
			if seenIDAT || seenTransparency || paletteSize != 0 || length%3 != 0 ||
				entries == 0 || entries > 256 || colorType == 0 || colorType == 4 ||
				(colorType == 3 && entries > (uint64(1)<<depth)) {
				return pngImage{}, invalid(typeAt, "Invalid, duplicate or out-of-order PNG palette")
			}
			paletteSize = entries
		} else if trns {
			if seenIDAT || seenTransparency ||
				!transparencyValid(data, dataAt, length, colorType, depth, paletteSize) {
				return pngImage{}, invalid(typeAt, "Invalid, duplicate or out-of-order PNG transparency")
			}
			seenTransparency = true
		} else if idat {
			if endedIDAT {
				return pngImage{}, invalid(typeAt, "PNG IDAT chunks must be consecutive")
			}
			if colorType == 3 && paletteSize == 0 {
				return pngImage{}, invalid(typeAt, "Indexed PNG requires a palette before IDAT")
			}
			seenIDAT = true
			compressed = append(compressed, dataSpan{offset: dataAt, size: length})
		} else if iend {
			// Legacy DWQ writers may leave bytes from the prior compressed
			// image in the member; only a bounded tail is accepted.
			trailing := uint64(len(data)) - next
			boundedLegacy := tail == payloadLegacyDWQ && trailing <= pngMaxLegacyTailBytes
			if !seenIDAT || length != 0 || (trailing != 0 && !boundedLegacy) {
				return pngImage{}, invalid(position, "IEND must be empty, follow IDAT and end the PNG stream")
			}
			seenEnd = true
			pngEnd = next
			position = next
			break
		} else {
			if seenIDAT {
				endedIDAT = true
			}
			if data[typeAt]&0x20 == 0 || trns ||
				typeIs(data, typeAt, "acTL") || typeIs(data, typeAt, "fcTL") || typeIs(data, typeAt, "fdAT") {
				return pngImage{}, unsupported(typeAt, "Unsupported critical, transparency or animation chunk")
			}
			if length > pngMaxAncillaryChunkByte || length > pngMaxAncillaryBytes-ancillaryBytes {
				return pngImage{}, limitExceeded(position, "PNG ancillary data exceeds byte limit")
			}
			ancillaryBytes += length
			itxt := typeIs(data, typeAt, "iTXt")
			text := typeIs(data, typeAt, "tEXt")
			phys := typeIs(data, typeAt, "pHYs")
			iccp := typeIs(data, typeAt, "iCCP")
			srgb := typeIs(data, typeAt, "sRGB")
			chrm := typeIs(data, typeAt, "cHRM")
			gama := typeIs(data, typeAt, "gAMA")
			var flag uint
			if gama {
				flag = 1
			}
			if chrm {
				flag = 2
			}
			if phys {
				flag = 4
			}
			if srgb {
				flag = 8
			}
			if iccp {
				flag = 16
			}
			if flag != 0 {
				if seenIDAT || singletonFlags&flag != 0 {
					return pngImage{}, invalid(typeAt, "PNG singleton metadata is duplicated or follows IDAT")
				}
				if (srgb && singletonFlags&16 != 0) || (iccp && singletonFlags&8 != 0) {
					return pngImage{}, invalid(typeAt, "sRGB and iCCP must not coexist")
				}
				singletonFlags |= flag
			}
			if (gama && length != 4) || (chrm && length != 32) ||
				(phys && length != 9) || (srgb && length != 1) {
				return pngImage{}, invalid(position, "PNG fixed-size ancillary chunk has a wrong length")
			}
			if (srgb && data[dataAt] > 3) || (phys && data[dataAt+8] > 1) {
				return pngImage{}, invalid(dataAt, "Invalid PNG metadata enumeration")
			}
			if text || itxt || iccp {
				keyword, ok := keywordEnd(data, dataAt, dataAt+length)
				if !ok {
					return pngImage{}, invalid(dataAt, "PNG text/profile keyword is missing or too long")
				}
				if iccp {
					if dataAt+length-keyword < 3 || data[keyword+1] != 0 {
						return pngImage{}, invalid(keyword, "PNG iCCP framing is invalid")
					}
				} else if itxt {
					if dataAt+length-keyword < 5 || data[keyword+1] > 1 || data[keyword+2] != 0 {
						return pngImage{}, invalid(keyword, "PNG iTXt compression framing is invalid")
					}
					cursor := keyword + 3
					for cursor < dataAt+length && data[cursor] != 0 {
						cursor++
					}
					if cursor == dataAt+length {
						return pngImage{}, invalid(cursor, "PNG iTXt language terminator is missing")
					}
					cursor++
					for cursor < dataAt+length && data[cursor] != 0 {
						cursor++
					}
					if cursor == dataAt+length {
						return pngImage{}, invalid(cursor, "PNG iTXt translated-keyword terminator is missing")
					}
				}
			}
			// Opaque ancillary payloads are never decompressed or interpreted;
			// their CRCs were checked above.
		}
		position = next
	}
	if !seenHeader || !seenIDAT || !seenEnd {
		return pngImage{}, invalid(position, "PNG is missing a complete IHDR/IDAT/IEND sequence")
	}
	layout := scanlines(uint64(width), uint64(height), channelsForColor(colorType)*uint64(depth), interlace != 0)
	if err := validateDeflate(data, compressed, layout); err != nil {
		return pngImage{}, err
	}
	rgba, err := decodePNGPixels(data[dwqHeader:pngEnd], width, height, paletteSize)
	if err != nil {
		return pngImage{}, err
	}
	return pngImage{
		width:           width,
		height:          height,
		sourceColorType: colorType,
		hasAlpha:        colorType == 4 || colorType == 6 || seenTransparency,
		margins:         margins,
		rgba:            rgba,
	}, nil
}
