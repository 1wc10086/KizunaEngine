package format

import "errors"

// 注：本文件只移植 Rust lzss::decode（2048 字节环形窗、低位优先的标志字节）。
// Rust 的 encode_tree/encode_split/encode 不在本次交付内（格式层只读）。
const maxPayload = 512 * 1024 * 1024

// LZSSDecode 解压 CMVS 的 2048 字节环形窗 LZSS 流，decodedSize 必须与头声明一致。
func LZSSDecode(src []byte, decodedSize int) ([]byte, error) {
	if decodedSize < 0 {
		return nil, errors.New("LZSS decoded size is negative")
	}
	if decodedSize > maxPayload {
		return nil, errors.New("decoded size exceeds allocation limit")
	}
	dst := make([]byte, decodedSize)
	if err := lzssDecodeInto(dst, src); err != nil {
		return nil, err
	}
	return dst, nil
}

// LZSSDecodeInto 把 src 解压到 dst：dst 长度必须恰好等于声明的解压后尺寸（预分配 make([]byte, size)）。
func LZSSDecodeInto(dst, src []byte) ([]byte, error) {
	if len(dst) > maxPayload {
		return nil, errors.New("decoded size exceeds allocation limit")
	}
	if err := lzssDecodeInto(dst, src); err != nil {
		return nil, err
	}
	return dst, nil
}

func lzssDecodeInto(dst, src []byte) error {
	expected := len(dst)
	var ring [2048]byte
	write := 0x7df // 初始写位置 2015，Rust 原实现如此
	cursor := 0
	var flags uint16
	outLen := 0
	for cursor < len(src) {
		flags >>= 1
		if flags&0x100 == 0 {
			flags = uint16(src[cursor]) | 0xff00
			cursor++
		}
		if flags&1 != 0 {
			if cursor >= len(src) {
				return errors.New("truncated LZSS literal")
			}
			value := src[cursor]
			cursor++
			if outLen == expected {
				return errors.New("LZSS output exceeds declared size")
			}
			dst[outLen] = value
			outLen++
			ring[write] = value
			write = (write + 1) & 0x7ff
		} else {
			if cursor+2 > len(src) {
				return errors.New("truncated LZSS reference")
			}
			pair0 := src[cursor]
			pair1 := src[cursor+1]
			cursor += 2
			offset := int(pair0) | (int(pair1&0xe0) << 3)
			length := int(pair1&31) + 2
			if length > expected-outLen {
				return errors.New("LZSS reference exceeds declared size")
			}
			// 必须逐字节从正在更新的环里拷，重叠引用靠边拷边写自洽。
			for i := 0; i < length; i++ {
				value := ring[(offset+i)&0x7ff]
				dst[outLen] = value
				outLen++
				ring[write] = value
				write = (write + 1) & 0x7ff
			}
		}
	}
	if outLen != expected {
		return errors.New("LZSS decoded length differs from header")
	}
	return nil
}

// LZSSEncode 使用与存档容器相同的 2048 字节环形字典。
func LZSSEncode(data []byte) []byte { return pbLZSSEncode(data) }
