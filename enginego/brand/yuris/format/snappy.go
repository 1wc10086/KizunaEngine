package format

import (
	"errors"
	"fmt"
)

// Google Snappy 原始块编解码（存档块压缩层）。
//
// 证据：商业包（引擎 0.481）的 save/*.sd 块载荷不是 zlib，而 YSSnp.dll 导出
// YSSnp_Compress/Uncompress 等并内嵌 snappy::ByteArraySource 符号 ⇒ 压缩层
// = Google Snappy。块首 = varint32 未压长。0.495 SDK 语料仍是 zlib level 1，
// 两代并存，由 decompressPayload 按实际流分流。
//
// 格式（公开规格，无外部依赖）：
//
//	varint32 未压长
//	标签流，每个标签低 2 位 = 类型:
//	  0 字面量: len = (tag>>2)+1；若 tag>>2 >= 60，随后 (tag>>2)-59 字节
//	            小端给出 len-1
//	  1 复制:   len = ((tag>>2)&7)+4; offset = ((tag>>5)<<8) | next_u8
//	  2 复制:   len = (tag>>2)+1;     offset = u16 LE
//	  3 复制:   len = (tag>>2)+1;     offset = u32 LE

// SnappyDecompress 解一个 Snappy 原始块。expectedLen = 块头 ulen。
func SnappyDecompress(src []byte, expectedLen uint32) ([]byte, error) {
	at := 0
	declared, err := readVarint(src, &at)
	if err != nil {
		return nil, err
	}
	if declared != expectedLen {
		// 报两个值：varint 与块头 ulen 不一致说明"载荷与块头不属于同一块"
		// （拼接错误/压缩层选错），只报"不符"运维无从判断该信哪一个。
		return nil, fmt.Errorf("Snappy 未压长不符:varint 称 %d,块头 ulen = %d", declared, expectedLen)
	}
	out := make([]byte, 0, declared)
	for at < len(src) {
		tag := src[at]
		at++
		switch tag & 0x03 {
		case 0:
			field := int(tag >> 2)
			length := field + 1
			if field >= 60 {
				extra := field - 59
				if at+extra > len(src) {
					return nil, errors.New("Snappy 字面量长度字段截断")
				}
				v := 0
				for i := 0; i < extra; i++ {
					v |= int(src[at+i]) << (8 * i)
				}
				at += extra
				length = v + 1
			}
			if at+length > len(src) {
				return nil, errors.New("Snappy 字面量截断")
			}
			out = append(out, src[at:at+length]...)
			at += length
		default:
			var length, offset int
			switch tag & 0x03 {
			case 1:
				if at >= len(src) {
					return nil, errors.New("Snappy 1 字节复制偏移截断")
				}
				length = int((tag>>2)&0x07) + 4
				offset = int(tag>>5)<<8 | int(src[at])
				at++
			case 2:
				if at+2 > len(src) {
					return nil, errors.New("Snappy 2 字节复制偏移截断")
				}
				length = int(tag>>2) + 1
				offset = int(src[at]) | int(src[at+1])<<8
				at += 2
			case 3:
				if at+4 > len(src) {
					return nil, errors.New("Snappy 4 字节复制偏移截断")
				}
				length = int(tag>>2) + 1
				offset = int(src[at]) | int(src[at+1])<<8 | int(src[at+2])<<16 | int(src[at+3])<<24
				at += 4
			}
			if offset == 0 || offset > len(out) {
				// 偏移越过已产出区是结构损坏（不是"数据不够"）：给出实际
				// 已产出长度，便于判断是偏移字段写坏还是块被截断。
				return nil, fmt.Errorf("Snappy 复制偏移越界:offset=%d,已产出 %d 字节", offset, len(out))
			}
			start := len(out) - offset
			remaining := length
			for remaining > 0 {
				chunk := remaining
				if chunk > len(out)-start {
					chunk = len(out) - start
				}
				out = append(out, out[start:start+chunk]...)
				remaining -= chunk
			}
		}
	}
	if uint32(len(out)) != declared {
		return nil, fmt.Errorf("Snappy 产出长度不符:声明 %d,实际 %d", declared, len(out))
	}
	return out, nil
}

func readVarint(src []byte, at *int) (uint32, error) {
	var value uint32
	for shift := 0; shift < 5; shift++ {
		if *at >= len(src) {
			return 0, errors.New("Snappy varint 截断")
		}
		b := src[*at]
		*at++
		if shift == 4 && b > 0x0F {
			return 0, errors.New("Snappy varint 超出 32 位")
		}
		value |= uint32(b&0x7F) << (7 * shift)
		if b&0x80 == 0 {
			return value, nil
		}
	}
	return 0, errors.New("Snappy varint 超过 5 字节")
}

// SnappyCompress 压一个 Snappy 原始块（YSSnp_Compress 的等价形态）。
//
// 只保证**格式合法且可被任何 Snappy 解码器接受**（含官方 YSSnp_Uncompress）：
// 不做 Google 实现那种逐字节复刻的启发式（哈希表规模与跳步策略只影响压缩率）。
func SnappyCompress(src []byte) []byte {
	out := make([]byte, 0, len(src)/2+32)
	writeVarint(&out, uint32(len(src)))
	if len(src) == 0 {
		return out
	}
	const bits = 14
	const maxCopy = 64
	table := make([]uint32, 1<<bits)
	lit := 0
	ip := 0
	for ip+4 <= len(src) {
		h := hash4(src[ip:ip+4], bits)
		cand := table[h]
		table[h] = uint32(ip + 1)
		matched := cand != 0 && func() bool {
			c := int(cand) - 1
			return c < ip && bytesEqual(src[c:c+4], src[ip:ip+4])
		}()
		if !matched {
			ip++
			continue
		}
		c := int(cand) - 1
		length := 4
		for length < maxCopy && ip+length < len(src) && src[c+length] == src[ip+length] {
			length++
		}
		emitLiteral(&out, src[lit:ip])
		emitCopy(&out, ip-c, length)
		ip += length
		lit = ip
	}
	emitLiteral(&out, src[lit:])
	return out
}

func writeVarint(out *[]byte, v uint32) {
	for v >= 0x80 {
		*out = append(*out, byte(v)|0x80)
		v >>= 7
	}
	*out = append(*out, byte(v))
}

func hash4(seq []byte, bits uint32) uint32 {
	v := uint32(seq[0]) | uint32(seq[1])<<8 | uint32(seq[2])<<16 | uint32(seq[3])<<24
	return (v * 0x1e35a7bd) >> (32 - bits)
}

// emitLiteral 写字面量:长度 >60 时按 60 字节切块(合法且无需扩展长度字段)。
//
// 为什么按 60 切块而不用扩展长度字段:两种都合法,但切块写法更稳 ——
// 扩展字段的 extra 字节数由长度决定,写错一位就整块无法解码;切块只有一个
// 固定形式的标签,解码侧不会分叉。
func emitLiteral(out *[]byte, lit []byte) {
	for len(lit) > 0 {
		take := len(lit)
		if take > 60 {
			take = 60
		}
		*out = append(*out, byte(take-1)<<2)
		*out = append(*out, lit[:take]...)
		lit = lit[take:]
	}
}

// emitCopy 写复制:长度 4..=64 一次输出;offset 按大小选 1/2/4 字节形态。
//
// 三个形态的选择不是优化而是**正确性**:类型 2 只带 16 位 offset,超过 65535
// 的偏移必须走类型 3,否则会被截断成错误的偏移量,解出垃圾数据。
func emitCopy(out *[]byte, offset, length int) {
	if length < 4 || length > 64 || offset < 1 {
		return
	}
	l := byte(length - 1)
	switch {
	case offset < 2048 && length <= 11:
		// 类型 1:11 位 offset + 3 位 (len-4)
		*out = append(*out, byte(offset>>8)<<5|byte(length-4)<<2|0x01)
		*out = append(*out, byte(offset))
	case offset <= 0xFFFF:
		// 类型 2:16 位 offset
		*out = append(*out, l<<2|0x02)
		*out = append(*out, byte(offset), byte(offset>>8))
	default:
		// 类型 3:32 位 offset
		*out = append(*out, l<<2|0x03)
		*out = append(*out, byte(offset), byte(offset>>8), byte(offset>>16), byte(offset>>24))
	}
}
