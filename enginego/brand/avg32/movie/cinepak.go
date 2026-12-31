package movie

import (
	"encoding/binary"
	"errors"
	"fmt"

	"kizuna/enginego/brand/avg32/buffer"
)

// CinepakDecoder 保留前一帧和两张码表。跳过的宏块沿用前一帧，
// 未更新的码表项也可能被后续条带或帧继续引用。
type CinepakDecoder struct {
	v1, v4   [256][4][3]byte
	previous *buffer.PdtBuffer
}

var errCinepakTruncated = errors.New("avg32: truncated Cinepak data")

func (d *CinepakDecoder) Decode(data []byte) (*buffer.PdtBuffer, error) {
	if len(data) == 0 && d.previous != nil {
		// AVI 可以用空帧重复上一帧。
		return d.previous, nil
	}
	if len(data) < 10 {
		return nil, errCinepakTruncated
	}
	size := int(data[1])<<16 | int(data[2])<<8 | int(data[3])
	width, height := cinepakWord(data[4:]), cinepakWord(data[6:])
	strips := cinepakWord(data[8:])
	if size < 10 || size > len(data) || strips == 0 {
		return nil, errors.New("avg32: invalid Cinepak frame header")
	}
	if width == 0 || height == 0 || width%4 != 0 || height%4 != 0 || width > 2048 || height > 2048 {
		return nil, fmt.Errorf("avg32: unsupported Cinepak dimensions %dx%d", width, height)
	}
	frame := &buffer.PdtBuffer{Width: width, Height: height, RGB: make([]byte, width*height*3)}
	previous := d.previous
	if previous != nil && (previous.Width != width || previous.Height != height) {
		previous = nil
	}
	// 只有整帧成功后才提交码表，解码失败时保留前一帧的状态。
	v1, v4 := d.v1, d.v4
	payload := data[10:size]
	lastBottom := 0
	for strip := 0; strip < strips; strip++ {
		if len(payload) < 12 {
			return nil, errCinepakTruncated
		}
		kind, length := cinepakWord(payload), cinepakWord(payload[2:])
		if (kind != 0x1000 && kind != 0x1100) || length < 12 || length > len(payload) {
			return nil, errors.New("avg32: invalid Cinepak strip header")
		}
		top, left := cinepakWord(payload[4:]), cinepakWord(payload[6:])
		bottom, right := cinepakWord(payload[8:]), cinepakWord(payload[10:])
		// 在第二条及后续条带里，零顶边表示接在上条带后，底边字段为高度。
		if strip > 0 && top == 0 {
			top = lastBottom
			bottom += lastBottom
		}
		if left > right || right > width || top > bottom || bottom > height ||
			(right-left)%4 != 0 || (bottom-top)%4 != 0 {
			return nil, errors.New("avg32: invalid Cinepak strip bounds")
		}
		if err := decodeCinepakStrip(payload[12:length], &v1, &v4, frame, previous, left, top, right, bottom); err != nil {
			return nil, fmt.Errorf("avg32: Cinepak strip %d: %w", strip, err)
		}
		lastBottom = bottom
		payload = payload[length:]
	}
	d.v1, d.v4, d.previous = v1, v4, frame
	return frame, nil
}

func cinepakWord(data []byte) int { return int(binary.BigEndian.Uint16(data)) }

func decodeCinepakStrip(data []byte, v1, v4 *[256][4][3]byte, frame, previous *buffer.PdtBuffer, left, top, right, bottom int) error {
	var vectors []byte
	vectorKind := 0
	for len(data) > 0 {
		if len(data) < 4 {
			return errCinepakTruncated
		}
		kind, size := cinepakWord(data), cinepakWord(data[2:])
		if size < 4 || size > len(data) {
			return errCinepakTruncated
		}
		payload := data[4:size]
		switch {
		case kind >= 0x2000 && kind <= 0x2700 && kind&0xff == 0:
			mode := (kind >> 8) & 7
			book := v4
			if mode&2 != 0 {
				book = v1
			}
			if err := updateCinepakBook(book, payload, mode); err != nil {
				return err
			}
		case kind == 0x3000 || kind == 0x3100 || kind == 0x3200:
			if vectorKind != 0 {
				return errors.New("multiple vector chunks")
			}
			vectorKind, vectors = kind, payload
		default:
			return fmt.Errorf("unknown chunk type %#04x", kind)
		}
		data = data[size:]
	}
	if vectorKind == 0 {
		return errors.New("missing vector chunk")
	}

	bits := cinepakBits{data: vectors}
	for y := top; y < bottom; y += 4 {
		for x := left; x < right; x += 4 {
			if err := decodeCinepakBlock(&bits, vectorKind, v1, v4, frame, previous, x, y); err != nil {
				return err
			}
		}
	}
	return nil
}

func updateCinepakBook(book *[256][4][3]byte, data []byte, mode int) error {
	stride := 6
	if mode&4 != 0 {
		stride = 4
	}
	if mode&1 == 0 {
		if len(data)%stride != 0 || len(data)/stride > len(book) {
			return errors.New("invalid Cinepak codebook size")
		}
		for slot := 0; len(data) != 0; slot++ {
			book[slot] = cinepakEntry(data[:stride])
			data = data[stride:]
		}
		return nil
	}

	bits := cinepakBits{data: data}
	for slot := 0; slot < len(book) && (bits.left != 0 || len(bits.data) != 0); slot++ {
		if !bits.next() {
			continue
		}
		entry := bits.take(stride)
		if entry == nil {
			return errCinepakTruncated
		}
		book[slot] = cinepakEntry(entry)
	}
	if bits.failed || len(bits.data) != 0 {
		return errCinepakTruncated
	}
	return nil
}

func cinepakEntry(data []byte) [4][3]byte {
	u, v := 0, 0
	if len(data) == 6 {
		u, v = int(int8(data[4])), int(int8(data[5]))
	}
	var corners [4][3]byte
	for i := range corners {
		y := int(data[i])
		corners[i] = [3]byte{
			byte(min(max(y+2*v, 0), 255)),
			byte(min(max(y-u/2-v, 0), 255)),
			byte(min(max(y+2*u, 0), 255)),
		}
	}
	return corners
}

// 标志字与索引字节交织。块类型跨越标志字边缘时，先读下一个标志字取得
// 最后一位，再从紧随其后的索引区消费该块的索引。
type cinepakBits struct {
	data   []byte
	flags  uint32
	left   int
	failed bool
}

func (r *cinepakBits) take(n int) []byte {
	if n > len(r.data) || r.failed {
		r.failed = true
		return nil
	}
	chunk := r.data[:n]
	r.data = r.data[n:]
	return chunk
}

func (r *cinepakBits) next() bool {
	if r.left == 0 {
		word := r.take(4)
		if word == nil {
			return false
		}
		r.left = 32
		r.flags = binary.BigEndian.Uint32(word)
	}
	set := r.flags&0x80000000 != 0
	r.flags <<= 1
	r.left--
	return set
}

func decodeCinepakBlock(bits *cinepakBits, kind int, v1, v4 *[256][4][3]byte, frame, previous *buffer.PdtBuffer, x, y int) error {
	if kind == 0x3100 && !bits.next() {
		if bits.failed {
			return errCinepakTruncated
		}
		if previous == nil {
			return errors.New("Cinepak skip block has no previous frame")
		}
		for row := y; row < y+4; row++ {
			offset := (row*frame.Width + x) * 3
			copy(frame.RGB[offset:offset+12], previous.RGB[offset:offset+12])
		}
		return nil
	}
	// V1 的四个颜色各铺满一个 2×2 象限；V4 每个象限有独立码表项。
	isV4 := kind != 0x3200 && bits.next()
	count := 1
	if isV4 {
		count = 4
	}
	index := bits.take(count)
	if index == nil {
		return errCinepakTruncated
	}
	for row := 0; row < 4; row++ {
		offset := ((y+row)*frame.Width + x) * 3
		for col := 0; col < 4; col++ {
			quadrant := (row/2)*2 + col/2
			pixel := v1[index[0]][quadrant]
			if isV4 {
				pixel = v4[index[quadrant]][(row%2)*2+col%2]
			}
			copy(frame.RGB[offset+col*3:], pixel[:])
		}
	}
	return nil
}
