package image

import (
	"bytes"
	stdimage "image"
	"image/color"
	"image/jpeg"
)

// Marker and scan bounds match the reference JPEG stream checker.
const (
	maxJPEGMarkers = 65536
	maxJPEGScans   = 128
)

type jpegFrame struct {
	width      uint32
	height     uint32
	components byte
	firstScan  uint64
}

func jpegWord(data []byte, at uint64) uint32 {
	return uint32(data[at])<<8 | uint32(data[at+1])
}

// checkStream walks the JPEG marker structure before the real decoder runs.
// It bounds dimensions, scans and markers, and requires EOI to be the final
// byte of the payload. The same checks exist in the reference even when the
// underlying decoder would be more permissive.
func checkStream(data []byte) (jpegFrame, Status) {
	frame := jpegFrame{firstScan: NoByte}
	length := uint64(len(data))
	if length > MaxInputBytes {
		return frame, failure(LimitExceeded, NoByte, "JPEG payload exceeds byte limit")
	}
	if data == nil || length < 2 {
		return frame, failure(InvalidFormat, length, "Truncated JPEG signature")
	}
	if data[0] != 0xff || data[1] != 0xd8 {
		return frame, failure(UnsupportedFormat, 0, "Missing JPEG SOI signature")
	}
	position := uint64(2)
	markers := uint64(0)
	scans := uint64(0)
	scanStart := uint64(0)
	scanning := false
	for position < length {
		if scanning {
			next := bytes.IndexByte(data[position:], 0xff)
			if next < 0 {
				break
			}
			position += uint64(next)
		}
		offset := position
		if data[position] != 0xff {
			return frame, failure(InvalidFormat, offset, "Expected JPEG marker")
		}
		position++
		for position < length && data[position] == 0xff {
			position++
		}
		if position == length {
			break
		}
		marker := data[position]
		position++
		restart := marker >= 0xd0 && marker <= 0xd7
		if scanning && (marker == 0 || restart) {
			continue
		}
		if scanning && offset == scanStart {
			return frame, failure(InvalidFormat, offset, "Empty JPEG scan")
		}
		scanning = false
		markers++
		if markers > maxJPEGMarkers {
			return frame, failure(LimitExceeded, offset, "JPEG marker count exceeds limit")
		}
		if marker == 0xd9 {
			if scans == 0 || position != length {
				return frame, failure(InvalidFormat, offset, "EOI must follow JPEG scans and end the payload")
			}
			return frame, okStatus()
		}
		if marker == 0 || marker == 0x01 || marker == 0xd8 || restart {
			return frame, failure(InvalidFormat, offset, "Unexpected standalone JPEG marker")
		}
		if length-position < 2 {
			return frame, failure(InvalidFormat, position, "Truncated JPEG segment length")
		}
		segment := uint64(jpegWord(data, position))
		if segment < 2 || segment > length-position {
			return frame, failure(InvalidFormat, position, "JPEG segment exceeds its bounded payload")
		}
		segmentData := position + 2
		position += segment
		frameMarker := marker >= 0xc0 && marker <= 0xcf &&
			marker != 0xc4 && marker != 0xc8 && marker != 0xcc
		if frameMarker {
			if marker > 0xc2 {
				return frame, failure(UnsupportedFormat, offset, "Unsupported JPEG coding process")
			}
			if frame.width != 0 || segment < 8 {
				return frame, failure(InvalidFormat, offset, "Invalid or duplicate JPEG frame header")
			}
			if data[segmentData] != 8 {
				return frame, failure(UnsupportedFormat, segmentData, "JPEG sample precision must be eight bits")
			}
			frame.height = jpegWord(data, segmentData+1)
			frame.width = jpegWord(data, segmentData+3)
			frame.components = data[segmentData+5]
			if frame.width == 0 || frame.height == 0 || segment != 8+3*uint64(frame.components) {
				return frame, failure(InvalidFormat, segmentData, "Invalid JPEG frame dimensions or component layout")
			}
			if frame.components != 1 && frame.components != 3 && frame.components != 4 {
				return frame, failure(UnsupportedFormat, segmentData+5, "Unsupported JPEG component count")
			}
			if frame.width > MaxDimension || frame.height > MaxDimension ||
				uint64(frame.width)*uint64(frame.height) > MaxPixels {
				return frame, failure(LimitExceeded, segmentData, "JPEG canvas exceeds resource limit")
			}
		} else if marker == 0xda {
			if frame.width == 0 || segment < 6 || data[segmentData] == 0 ||
				uint64(data[segmentData]) > uint64(frame.components) ||
				segment != 6+2*uint64(data[segmentData]) {
				return frame, failure(InvalidFormat, offset, "Invalid JPEG scan header")
			}
			scans++
			if scans > maxJPEGScans {
				return frame, failure(LimitExceeded, offset, "JPEG scan count exceeds limit")
			}
			if scans == 1 {
				frame.firstScan = position
			}
			scanning = true
			scanStart = position
		}
	}
	return frame, failure(InvalidFormat, length, "JPEG payload has no complete EOI marker")
}

// rgbFromImage converts the standard decoder output to tight RGB8. PNG/JPEG
// decoders from the Go standard library are allowed by the porting contract;
// this helper keeps channel order explicit and avoids intermediate images.
func rgbFromImage(source stdimage.Image) []byte {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	out := make([]byte, width*height*3)
	at := 0
	switch src := source.(type) {
	case *stdimage.YCbCr:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				c := src.YCbCrAt(x, y)
				r, g, b := color.YCbCrToRGB(c.Y, c.Cb, c.Cr)
				out[at], out[at+1], out[at+2] = r, g, b
				at += 3
			}
		}
	case *stdimage.Gray:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				v := src.GrayAt(x, y).Y
				out[at], out[at+1], out[at+2] = v, v, v
				at += 3
			}
		}
	case *stdimage.CMYK:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				c := src.CMYKAt(x, y)
				r, g, b := color.CMYKToRGB(c.C, c.M, c.Y, c.K)
				out[at], out[at+1], out[at+2] = r, g, b
				at += 3
			}
		}
	default:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				c := color.NRGBAModel.Convert(source.At(x, y)).(color.NRGBA)
				out[at], out[at+1], out[at+2] = c.R, c.G, c.B
				at += 3
			}
		}
	}
	return out
}

// DecodeJPEG validates a complete JPEG payload and decodes it to top-left
// RGB8 with the standard library decoder. SourceBitDepth is components*8.
func DecodeJPEG(data []byte) ImageResult {
	frame, status := checkStream(data)
	if !status.OK() {
		return ImageResult{Status: status}
	}
	decoded, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return imageFailure(InvalidFormat, frame.firstScan, err.Error())
	}
	bounds := decoded.Bounds()
	if bounds.Dx() != int(frame.width) || bounds.Dy() != int(frame.height) {
		return imageFailure(InvalidFormat, frame.firstScan,
			"JPEG decoder disagrees with checked frame dimensions")
	}
	return ImageResult{
		Status: okStatus(),
		Image: Image{
			Width:          frame.width,
			Height:         frame.height,
			SourceBitDepth: uint16(frame.components) * 8,
			RGB:            rgbFromImage(decoded),
		},
	}
}
