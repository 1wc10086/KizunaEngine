package format

import "fmt"

// msbBits 复刻 GARbro 的 MsbBitStream：位从字节最高位开始消费，跨字节时
// 先取完当前字节剩余的高位再取下一个字节。LINK 的 LZSS 与 BMR 都用这个方向。
type msbBits struct {
	data   []byte
	pos    int
	bits   uint32
	cached int
}

func (r *msbBits) getBits(n int) int {
	for r.cached < n {
		if r.pos >= len(r.data) {
			return -1
		}
		r.bits = r.bits<<8 | uint32(r.data[r.pos])
		r.pos++
		r.cached += 8
	}
	r.cached -= n
	return int(r.bits>>uint(r.cached)) & ((1 << uint(n)) - 1)
}

func (r *msbBits) bit() int { return r.getBits(1) }

// unpackLZSSLink 是 ArcKaguya.cs 里 LzReader 的移植（LINK pack=1）。
//
// 窗口是 4096 字节的环形缓冲，framePos 从 1 开始；匹配对里的 12 位值不是
// 「向后距离」而是窗口内的绝对位置，所以必须保留下标语义，不能改成距离。
func unpackLZSSLink(data []byte, unpackedSize int) ([]byte, error) {
	if unpackedSize < 0 {
		return nil, errLZSSNegativeSize(unpackedSize)
	}
	out := make([]byte, unpackedSize)
	in := &msbBits{data: data}
	var frame [4096]byte
	framePos := 1
	const mask = len(frame) - 1
	for dst := 0; dst < len(out); {
		b := in.bit()
		if b < 0 {
			break
		}
		if b != 0 {
			v := byte(in.getBits(8)) // 与 C# 的 (byte)-1 一致，EOF 时是 0xFF
			out[dst] = v
			dst++
			frame[framePos] = v
			framePos = (framePos + 1) & mask
			continue
		}
		winOffset := in.getBits(12)
		if winOffset < 0 || winOffset == 0 {
			break
		}
		count := in.getBits(4) + 2
		for i := 0; i < count && dst < len(out); i++ {
			v := frame[(winOffset+i)&mask]
			out[dst] = v
			dst++
			frame[framePos] = v
			framePos = (framePos + 1) & mask
		}
	}
	return out, nil
}

// unpackLZSSLin2 是 ArcLIN2.cs 的 UnpackLzss（"BM" 特殊分支）。
//
// 与 LINK 的 LZSS 不同：控制字节按 LSB 消费，窗口只有 256 字节，且匹配长度
// 的两个 nibble 共用 prevCount 字节（先低 4 位，下一次匹配再取高 4 位）。
func unpackLZSSLin2(data []byte, unpackedSize int) []byte {
	if unpackedSize < 0 {
		return nil
	}
	out := make([]byte, unpackedSize)
	var frame [0x100]byte
	src := 0
	framePos := 0xEF
	ctl := 0
	bit := 0
	prevCount := -1
	for dst := 0; dst < len(out); {
		bit >>= 1
		if bit == 0 {
			if src >= len(data) {
				break
			}
			ctl = int(data[src])
			src++
			bit = 0x80
		}
		if ctl&bit != 0 {
			if src >= len(data) {
				break
			}
			v := data[src]
			src++
			frame[framePos&0xFF] = v
			framePos++
			out[dst] = v
			dst++
			continue
		}
		if src >= len(data) {
			break
		}
		offset := int(data[src])
		src++
		var count int
		if prevCount == -1 {
			if src >= len(data) {
				break
			}
			prevCount = int(data[src])
			src++
			count = prevCount & 0xF
		} else {
			count = prevCount >> 4
			prevCount = -1
		}
		count += 2
		for count > 0 && dst < len(out) {
			v := frame[offset&0xFF]
			offset++
			frame[framePos&0xFF] = v
			framePos++
			out[dst] = v
			dst++
			count--
		}
	}
	return out
}

func errLZSSNegativeSize(n int) error {
	return fmt.Errorf("kaguya: lzss: negative size %d", n)
}
