package session

import (
	"encoding/binary"
	"errors"
	"unsafe"

	runtime "kizuna/enginego/brand/shiinario/runtime"
)

// Compose writes OpenShiina's frame directly into Flutter's retained BGRA
// buffer. BGR24 frames are converted in one pass; no full-frame Go allocation or
// intermediate image is created.
func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return false, err
	}
	frame := s.frame
	if frame.Pixels == nil || frame.Width <= 0 || frame.Height <= 0 {
		return false, nil
	}
	if frame.Width != s.info.Width || frame.Height != s.info.Height {
		return false, errors.New("shiinario: presented frame dimensions changed unexpectedly")
	}
	if dst == nil || frame.Width <= 0 || n/4/frame.Width < frame.Height {
		return false, errors.New("shiinario: host frame buffer is too small")
	}
	address := uintptr(dst)
	if frame.Gen == s.lastComposedGen && address == s.lastComposeAddr && n == s.lastComposeLen {
		return false, nil
	}
	out := unsafe.Slice((*byte)(dst), frame.Width*frame.Height*4)
	if err := copyFrameBGRA(out, frame); err != nil {
		return false, err
	}
	s.lastComposedGen = frame.Gen
	s.lastComposeAddr = address
	s.lastComposeLen = n
	return true, nil
}

// ComposeWritesBGRA tells capi that Compose already supplied Flutter's channel
// order, so the generic bridge must not swap red and blue a second time.
func (s *Session) ComposeWritesBGRA() bool { return true }

func copyFrameBGRA(dst []byte, frame runtime.Frame) error {
	w, h := frame.Width, frame.Height
	if w <= 0 || h <= 0 || len(dst) < w*h*4 || frame.Stride <= 0 {
		return errors.New("shiinario: invalid frame geometry")
	}
	pixels := frame.Pixels
	switch frame.Format {
	case "bgra32":
		rowBytes := w * 4
		if frame.Stride < rowBytes || len(pixels) < frame.Stride*h {
			return errors.New("shiinario: truncated BGRA frame")
		}
		for y := 0; y < h; y++ {
			copy(dst[y*rowBytes:(y+1)*rowBytes], pixels[y*frame.Stride:y*frame.Stride+rowBytes])
		}
	case "bgr24":
		rowBytes := w * 3
		if frame.Stride < rowBytes || len(pixels) < frame.Stride*h {
			return errors.New("shiinario: truncated BGR frame")
		}
		for y := 0; y < h; y++ {
			src := pixels[y*frame.Stride : y*frame.Stride+rowBytes]
			out := dst[y*w*4 : (y+1)*w*4]
			for x := 0; x < w; x++ {
				i, j := x*3, x*4
				out[j] = src[i]
				out[j+1] = src[i+1]
				out[j+2] = src[i+2]
				out[j+3] = 0xFF
			}
		}
	case "rgb16":
		rowBytes := w * 2
		if frame.Stride < rowBytes || len(pixels) < frame.Stride*h {
			return errors.New("shiinario: truncated RGB16 frame")
		}
		for y := 0; y < h; y++ {
			src := pixels[y*frame.Stride : y*frame.Stride+rowBytes]
			out := dst[y*w*4 : (y+1)*w*4]
			for x := 0; x < w; x++ {
				v := binary.LittleEndian.Uint16(src[x*2:])
				out[x*4] = byte(v&0x1F) << 3
				out[x*4+1] = byte((v>>5)&0x3F) << 2
				out[x*4+2] = byte((v>>11)&0x1F) << 3
				out[x*4+3] = 0xFF
			}
		}
	case "gray8":
		if frame.Stride < w || len(pixels) < frame.Stride*h {
			return errors.New("shiinario: truncated grayscale frame")
		}
		for y := 0; y < h; y++ {
			src := pixels[y*frame.Stride : y*frame.Stride+w]
			out := dst[y*w*4 : (y+1)*w*4]
			for x, gray := range src {
				i := x * 4
				out[i], out[i+1], out[i+2], out[i+3] = gray, gray, gray, 0xFF
			}
		}
	default:
		return errors.New("shiinario: unsupported frame format " + frame.Format)
	}
	return nil
}
