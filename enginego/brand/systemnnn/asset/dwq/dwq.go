// Package dwq decodes SystemNNN DWQ containers: uncompressed BMP (types 0/2),
// packed indexed BMP (type 3), JPEG (types 5/7) and PNG (type 8/8A).
//
// Every variant returns a full top-down RGBA8 canvas with straight alpha.
// Margins are metadata; pixels are never cropped. All failures return an empty
// zero Image.
package dwq

import (
	"encoding/binary"

	"kizuna/enginego/brand/systemnnn/asset/image"
)

const (
	dwqHeader = 64
	bmpHeader = 54
)

// Margins is the stored cut rectangle around a DWQ canvas.
type Margins struct {
	Top    uint32
	Left   uint32
	Right  uint32
	Bottom uint32
}

// Image is a full RGBA8 canvas. HasMask reports whether an alpha mask was
// applied. Margins are metadata, not an applied crop.
type Image struct {
	Width   uint32
	Height  uint32
	HasMask bool
	Margins Margins
	RGBA    []byte
}

// ImageResult is either a decoded Image or a failure with a zero Image.
type ImageResult struct {
	Status image.Status
	Image  Image
}

// dwqError mirrors the reference's thrown Failure, caught once in Decode.
type dwqError struct {
	code   image.ErrorCode
	offset uint64
	detail string
}

func (e *dwqError) Error() string { return e.detail }

func invalid(offset uint64, detail string) error {
	return &dwqError{code: image.InvalidFormat, offset: offset, detail: detail}
}

func limitExceeded(offset uint64, detail string) error {
	return &dwqError{code: image.LimitExceeded, offset: offset, detail: detail}
}

func unsupported(offset uint64, detail string) error {
	return &dwqError{code: image.UnsupportedFormat, offset: offset, detail: detail}
}

func fromStatus(status image.Status) error {
	return &dwqError{code: status.Code, offset: status.ByteOffset, detail: status.Detail}
}

func le16(data []byte, at uint64) uint16 {
	return binary.LittleEndian.Uint16(data[at : at+2])
}

func le32(data []byte, at uint64) uint32 {
	return binary.LittleEndian.Uint32(data[at : at+4])
}

func magnitude(n uint32) uint32 {
	if n&0x80000000 != 0 {
		return 0 - n
	}
	return n
}

type extent struct {
	width  uint32
	height uint32
}

func dimensions(data []byte) (extent, error) {
	width := le32(data, 36)
	height := magnitude(le32(data, 40))
	if width == 0 || width > 0x7fffffff || height == 0 {
		return extent{}, invalid(36, "Invalid DWQ dimensions")
	}
	if width > image.MaxDimension || height > image.MaxDimension ||
		uint64(width)*uint64(height) > image.MaxPixels {
		return extent{}, limitExceeded(36, "DWQ dimensions exceed resource limits")
	}
	return extent{width: width, height: height}, nil
}

func storedMargins(data []byte, size extent) (Margins, error) {
	cut := Margins{Top: le32(data, 16), Left: le32(data, 20), Right: le32(data, 24), Bottom: le32(data, 28)}
	if uint64(cut.Left)+uint64(cut.Right) >= uint64(size.width) ||
		uint64(cut.Top)+uint64(cut.Bottom) >= uint64(size.height) {
		return Margins{}, invalid(16, "DWQ margins leave no visible canvas")
	}
	return cut, nil
}

// maskMargins reproduces CutDataByMask: it keeps a transparent guard on the
// top and sides but leaves the bottom at the full bitmap height.
func maskMargins(img *Image) Margins {
	firstX, firstY := img.Width, img.Height
	lastX := uint32(0)
	for y := uint32(0); y < img.Height; y++ {
		row := uint64(y) * uint64(img.Width) * 4
		for x := uint32(0); x < img.Width; x++ {
			if img.RGBA[row+uint64(x)*4+3] == 0 {
				continue
			}
			if x < firstX {
				firstX = x
			}
			if x > lastX {
				lastX = x
			}
			if y < firstY {
				firstY = y
			}
		}
	}
	if firstX == img.Width {
		return Margins{}
	}
	end := img.Width
	if lastX+2 < end {
		end = lastX + 2
	}
	if end < img.Width-1 {
		end++
	}
	top, left := uint32(0), uint32(0)
	if firstY > 0 {
		top = firstY - 1
	}
	if firstX > 0 {
		left = firstX - 1
	}
	return Margins{Top: top, Left: left, Right: img.Width - end, Bottom: 0}
}

type bitmap struct {
	palette   uint64
	pixels    uint64
	colors    uint64
	rowStride uint64
	depth     uint16
}

// bitmap validates one embedded BMP segment. Packed segments (masks and type
// 3 color) are bounded by their DWQ segment and row records; uncompressed
// segments must contain their complete padded rows.
func parseBitmap(data []byte, start, end uint64, size extent, packed bool) (bitmap, error) {
	if end < start || end-start < bmpHeader {
		return bitmap{}, invalid(end, "Truncated embedded DWQ bitmap header")
	}
	if data[start] != 'B' || data[start+1] != 'M' {
		return bitmap{}, invalid(start, "Invalid embedded DWQ bitmap signature")
	}
	if le32(data, start+14) != 40 || le16(data, start+26) != 1 {
		return bitmap{}, invalid(start+14, "Unsupported embedded DWQ bitmap header")
	}
	if le32(data, start+18) != size.width || magnitude(le32(data, start+22)) != size.height {
		return bitmap{}, invalid(start+18, "Embedded bitmap dimensions disagree with the DWQ canvas")
	}
	depth := le16(data, start+28)
	if depth != 8 && (packed || depth != 24) {
		return bitmap{}, invalid(start+28, "Invalid embedded DWQ bitmap bit depth")
	}
	compression := le32(data, start+30)
	if compression != 0 && (!packed || compression != 1) {
		return bitmap{}, invalid(start+30, "Unsupported compression in embedded DWQ bitmap")
	}
	used := le32(data, start+46)
	important := le32(data, start+50)
	var colors uint64
	if depth == 8 {
		if used > 256 {
			return bitmap{}, invalid(start+46, "Embedded DWQ palette exceeds 256 entries")
		}
		colors = uint64(used)
		if used == 0 {
			colors = 256
		}
		if uint64(important) > colors {
			return bitmap{}, invalid(start+50, "Important colors exceed the DWQ palette")
		}
	} else if used != 0 || important != 0 {
		return bitmap{}, invalid(start+46, "Truecolor DWQ bitmap declares a palette")
	}
	offset := uint64(bmpHeader) + 4*colors
	declaredOffset := uint64(le32(data, start+10))
	if declaredOffset != offset && (!packed || declaredOffset != 0) {
		return bitmap{}, invalid(start+10, "Embedded DWQ pixels do not follow the contiguous palette")
	}
	if offset > end-start {
		return bitmap{}, invalid(end, "Truncated embedded DWQ palette")
	}
	stride := (uint64(size.width)*(uint64(depth)/8) + 3) &^ 3
	// The original reader derives uncompressed lengths from the padded rows.
	if !packed {
		payload := stride * uint64(size.height)
		if payload > end-start-offset {
			return bitmap{}, invalid(end, "Truncated uncompressed DWQ color rows")
		}
	}
	return bitmap{
		palette:   start + bmpHeader,
		pixels:    start + offset,
		colors:    colors,
		rowStride: stride,
		depth:     depth,
	}, nil
}

func putRGB(dest, rgb []byte) {
	dest[0], dest[1], dest[2] = rgb[0], rgb[1], rgb[2]
}

// putPalette expands one BMP BGRA quad. A mask uses only the red byte as
// alpha; color output swaps BGR to RGB.
func putPalette(dest, color []byte, mask bool) {
	if mask {
		dest[3] = color[2]
	} else {
		dest[0], dest[1], dest[2] = color[2], color[1], color[0]
	}
}

func uncompressedColor(data []byte, layout bitmap, out *Image) error {
	for y := uint64(0); y < uint64(out.Height); y++ {
		start := layout.pixels + y*layout.rowStride
		dest := y * uint64(out.Width) * 4
		if layout.depth == 24 {
			// DWQ has already reordered BMP data into physical RGB/top-down rows.
			for x := uint64(0); x < uint64(out.Width); x++ {
				putRGB(out.RGBA[dest+x*4:], data[start+x*3:])
			}
		} else {
			for x := uint64(0); x < uint64(out.Width); x++ {
				index := uint64(data[start+x])
				if index >= layout.colors {
					return invalid(start+x, "DWQ color index exceeds its palette")
				}
				putPalette(out.RGBA[dest+x*4:], data[layout.palette+index*4:], false)
			}
		}
	}
	return nil
}

// packedBitmap expands RLE XOR deltas. A zero token is a run that keeps the
// previous row's indices; a nonzero token XORs into the current column.
func packedBitmap(data []byte, layout bitmap, end uint64, out *Image, mask bool) error {
	cursor := layout.pixels
	previous := make([]byte, out.Width)
	for y := uint64(0); y < uint64(out.Height); y++ {
		for x := uint64(0); x < uint64(out.Width); {
			if cursor == end {
				return invalid(cursor, "Truncated packed DWQ row")
			}
			token := data[cursor]
			cursor++
			if token == 0 {
				if cursor == end {
					return invalid(cursor, "Truncated packed DWQ zero run")
				}
				count := uint64(data[cursor])
				cursor++
				if count == 0 || count > uint64(out.Width)-x {
					return invalid(cursor-1, "Packed DWQ zero run exceeds its row")
				}
				x += count
			} else {
				previous[x] ^= token
				if uint64(previous[x]) >= layout.colors {
					return invalid(cursor-1, "Packed DWQ index exceeds its palette")
				}
				x++
			}
		}
		dest := y * uint64(out.Width) * 4
		for x := uint64(0); x < uint64(out.Width); x++ {
			putPalette(out.RGBA[dest+x*4:], data[layout.palette+uint64(previous[x])*4:], mask)
		}
	}
	if cursor != end {
		return invalid(cursor, "Extra bytes after the packed DWQ bitmap")
	}
	return nil
}

func rgbCanvas(rgb image.Image) (Image, error) {
	pixels := uint64(rgb.Width) * uint64(rgb.Height)
	if uint64(len(rgb.RGB)) != pixels*3 {
		return Image{}, invalid(image.NoByte, "Incomplete decoded DWQ color pixels")
	}
	out := Image{Width: rgb.Width, Height: rgb.Height, RGBA: make([]byte, pixels*4)}
	for i := range out.RGBA {
		out.RGBA[i] = 255
	}
	for src, dst := 0, 0; src < len(rgb.RGB); src, dst = src+3, dst+4 {
		putRGB(out.RGBA[dst:], rgb.RGB[src:])
	}
	return out, nil
}

func pngCanvas(data []byte, cut bool) (Image, error) {
	decoded, err := decodePNG(data, payloadLegacyDWQ)
	if err != nil {
		return Image{}, err
	}
	out := Image{
		Width:   decoded.width,
		Height:  decoded.height,
		HasMask: decoded.hasAlpha,
		Margins: decoded.margins,
		RGBA:    decoded.rgba,
	}
	if !cut && out.HasMask {
		out.Margins = maskMargins(&out)
	}
	return out, nil
}

func declaredEnd(data []byte) (uint64, error) {
	length := uint64(le32(data, 32))
	if length == 0 || length > uint64(len(data))-dwqHeader {
		return 0, invalid(32, "Invalid DWQ color payload length")
	}
	return dwqHeader + length, nil
}

func decodeContainer(data []byte) (Image, error) {
	if uint64(len(data)) > image.MaxInputBytes {
		return Image{}, limitExceeded(image.NoByte, "DWQ input exceeds byte limit")
	}
	if len(data) < dwqHeader {
		return Image{}, invalid(uint64(len(data)), "Truncated 64-byte DWQ header")
	}
	for i := 0; i < len("PACKTYPE="); i++ {
		if data[48+i] != "PACKTYPE="[i] {
			return Image{}, unsupported(48, "Invalid DWQ format tag")
		}
	}
	kind := data[57]
	if kind == '0' {
		rgb := image.DecodeDWQ(data, image.Advisory)
		if rgb.Status.Code != image.Ok {
			return Image{}, fromStatus(rgb.Status)
		}
		return rgbCanvas(rgb.Image)
	}
	cut := data[58] == 'A'
	if data[58] != ' ' && data[58] != 0 && !cut {
		return Image{}, unsupported(58, "Unsupported DWQ format suffix")
	}
	if kind == '8' {
		return pngCanvas(data, cut)
	}
	if kind != '2' && kind != '3' && kind != '5' && kind != '7' {
		return Image{}, unsupported(57, "Unsupported DWQ PACKTYPE")
	}
	if kind == '5' && cut {
		return Image{}, unsupported(58, "Unmasked DWQ JPEG has no cut suffix")
	}

	size, err := dimensions(data)
	if err != nil {
		return Image{}, err
	}
	var margins Margins
	if cut {
		margins, err = storedMargins(data, size)
		if err != nil {
			return Image{}, err
		}
	}
	jpeg := kind == '5' || kind == '7'
	packed := kind == '3'
	var colorEnd uint64
	if jpeg || packed {
		colorEnd, err = declaredEnd(data)
		if err != nil {
			return Image{}, err
		}
	} else {
		colorEnd = uint64(len(data))
	}
	var colorLayout bitmap
	if !jpeg {
		colorLayout, err = parseBitmap(data, dwqHeader, colorEnd, size, packed)
		if err != nil {
			return Image{}, err
		}
		if !packed {
			colorEnd = colorLayout.pixels + colorLayout.rowStride*uint64(size.height)
		}
	}
	var maskLayout bitmap
	hasMask := false
	if kind != '5' {
		maskLayout, err = parseBitmap(data, colorEnd, uint64(len(data)), size, true)
		if err != nil {
			return Image{}, err
		}
		hasMask = true
	} else if colorEnd != uint64(len(data)) {
		return Image{}, invalid(colorEnd, "Extra bytes after unmasked DWQ JPEG")
	}

	var out Image
	if jpeg {
		color := image.DecodeJPEG(data[dwqHeader:colorEnd])
		if color.Status.Code != image.Ok {
			status := color.Status
			if status.ByteOffset != image.NoByte {
				status.ByteOffset += dwqHeader
			}
			return Image{}, fromStatus(status)
		}
		if color.Image.Width != size.width || color.Image.Height != size.height {
			return Image{}, invalid(36, "JPEG dimensions disagree with the DWQ canvas")
		}
		out, err = rgbCanvas(color.Image)
		if err != nil {
			return Image{}, err
		}
	} else {
		out = Image{
			Width:  size.width,
			Height: size.height,
			RGBA:   make([]byte, uint64(size.width)*uint64(size.height)*4),
		}
		for i := range out.RGBA {
			out.RGBA[i] = 255
		}
		if packed {
			err = packedBitmap(data, colorLayout, colorEnd, &out, false)
		} else {
			err = uncompressedColor(data, colorLayout, &out)
		}
		if err != nil {
			return Image{}, err
		}
	}
	if hasMask {
		if err := packedBitmap(data, maskLayout, uint64(len(data)), &out, true); err != nil {
			return Image{}, err
		}
		out.HasMask = true
		if cut {
			out.Margins = margins
		} else {
			out.Margins = maskMargins(&out)
		}
	}
	return out, nil
}

// Decode validates and decodes one DWQ container. The returned Status uses the
// image package's code set so callers can share error handling with the
// lower-level decoders.
func Decode(data []byte) ImageResult {
	decoded, err := decodeContainer(data)
	if err != nil {
		if failure, ok := err.(*dwqError); ok {
			return ImageResult{Status: image.Status{Code: failure.code, ByteOffset: failure.offset, Detail: failure.detail}}
		}
		return ImageResult{Status: image.Status{Code: image.InvalidFormat, ByteOffset: image.NoByte, Detail: err.Error()}}
	}
	return ImageResult{Status: image.Status{Code: image.Ok, ByteOffset: image.NoByte}, Image: decoded}
}
