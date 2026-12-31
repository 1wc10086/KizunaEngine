package format

import "fmt"

// maxRange 是 loader 解码允许的最大输出。
const maxRange = 16 * 1024 * 1024

// cipherBlock 是一个 Molebox 分组长度。
const cipherBlock = 8

// schedule 决定 60 字节轮密钥里每一位来自 16 字节种子的哪个字节。
var schedule = [60]byte{
	11, 12, 13, 14, 8, 9, 10, 4, 5, 6, 7, 1, 2, 3, 12, 13, 14, 0, 9, 10, 11, 5, 6, 7, 8, 2, 3, 4,
	13, 14, 0, 1, 10, 11, 12, 6, 7, 8, 9, 3, 4, 5, 14, 0, 1, 2, 11, 12, 13, 7, 8, 9, 10, 4, 5, 6,
	0, 1, 2, 3,
}

// MoleboxDecode 用种子与替换表解密 bytes，返回新缓冲区。
//
// 只变换 len/8 个完整块，不足一块的尾部逐字节原样保留（原生格式与参考实现
// 都是如此）。cbc 为真时每块再与上一块“输入密文”异或（IV 是 8 个零字节）；
// 为假时各块独立。长度上限由调用方负责，封包层会先限制范围。
func MoleboxDecode(bytes []byte, seed [16]byte, substitution [256]byte, cbc bool) []byte {
	var key [60]byte
	for slot, index := range schedule {
		key[slot] = seed[index]
	}
	result := append([]byte(nil), bytes...)
	var previous [cipherBlock]byte
	blocks := len(bytes) / cipherBlock
	for block := 0; block < blocks; block++ {
		offset := block * cipherBlock
		var p [cipherBlock]byte
		copy(p[:], bytes[offset:offset+cipherBlock])
		ciphertext := p
		for round := 0; round < 8; round++ {
			k := round * 7
			p[4] ^= substitution[p[0]^key[k]]
			p[5] ^= substitution[p[1]^key[k+1]]
			p[6] ^= substitution[p[2]^key[k+2]]
			p[7] ^= substitution[p[3]^key[k+3]]
			p[1] ^= substitution[p[4]^key[k+4]]
			p[2] ^= substitution[p[4]^p[5]]
			p[3] ^= substitution[p[6]^key[k+5]]
			p[0] ^= substitution[p[7]^key[k+6]]
		}
		for i := 0; i < 4; i++ {
			p[i+4] ^= substitution[p[i]^key[56+i]]
		}
		for i := 0; i < cipherBlock; i++ {
			if cbc {
				result[offset+i] = p[i] ^ previous[i]
			} else {
				result[offset+i] = p[i]
			}
			previous[i] = ciphertext[i]
		}
	}
	return result
}

// LoaderLZ 解压 Molebox loader 字节流，要求恰好产出 expected 字节。
//
// 两种操作：0x80 表示下一个字节是字面量；0x00 表示把随后 next+1 字节原样
// 拷贝；其它值是小端字，低 4 位是重复次数，其余位给出来自已写输出的距离
// （15 + word>>4）。零次数会死循环、越界拷贝和长度不符都返回错误。
func LoaderLZ(coded []byte, expected int) ([]byte, error) {
	if expected == 0 || expected > maxRange {
		return nil, fmt.Errorf("Molebox loader declaration %d is outside 1..=%d", expected, maxRange)
	}
	output := make([]byte, expected)
	input := 0
	written := 0
	for written < expected {
		if input+2 > len(coded) {
			return nil, fmt.Errorf("Molebox loader data ends at %d", input)
		}
		tag, next := coded[input], coded[input+1]
		switch tag {
		case 0x80:
			output[written] = next
			written++
			input += 2
		case 0:
			count := int(next) + 1
			if input+2+count > len(coded) {
				return nil, fmt.Errorf("Molebox loader copy runs past its input")
			}
			if written+count > expected {
				return nil, fmt.Errorf("Molebox loader copy runs past its output")
			}
			copy(output[written:written+count], coded[input+2:input+2+count])
			written += count
			input += count + 2
		default:
			word := uint16(tag) | uint16(next)<<8
			count := int(word & 15)
			distance := int(word>>4) + 15
			if count == 0 {
				return nil, fmt.Errorf("Molebox loader back reference has a zero count")
			}
			start := written - distance
			if start < 0 {
				return nil, fmt.Errorf("Molebox loader back reference precedes its output")
			}
			if start+count > written {
				return nil, fmt.Errorf("Molebox loader back reference reads unwritten output")
			}
			if written+count > expected {
				return nil, fmt.Errorf("Molebox loader copy runs past its output")
			}
			// 距离可能小于 count；copy 与 Rust copy_within 一样按 memmove 处理重叠，
			// 不能改成逐字节前向拷贝。
			copy(output[written:written+count], output[start:start+count])
			written += count
			input += 2
		}
	}
	return output, nil
}
