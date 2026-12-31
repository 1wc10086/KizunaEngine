// Package format holds the SiglusEngine on-disk formats: LZSS streams, G00
// graphics, Gameexe.dat, Scene.pck/SCN chunks and the audio/video containers.
//
// This file ports the LZSS codec used by SiglusEngine (crates/siglus_assets/
// src/lzss.rs). Format: [u32 arc_size][u32 org_size][payload...] where
// arc_size includes the 8-byte header.
//
// 为什么单独做零分配的 Decoder：G00 解码、Gameexe.dat、Scene.pck 都在打开
// 阶段连续解压几十个大块，每块都用 `make` 新建输出缓冲会让打开瞬间产生上百
// MB 的短命分配，正好卡在 Android 上最敏感的启动阶段。Decoder 复用同一块
// 输出缓冲（按需增长，峰值即最大单块），把分配次数压到"游戏里最大的那个
// 资源"级别。
package format

import "errors"

var (
	ErrLZSSShort        = errors.New("lzss: input too short")
	ErrLZSSZeroSize     = errors.New("lzss: org_size=0")
	ErrLZSSArcBounds    = errors.New("lzss: arc_size out of bounds")
	ErrLZSSBadBackref   = errors.New("lzss: invalid backref offset=0")
	ErrLZSSBackrefOOR   = errors.New("lzss: backref offset out of range")
	ErrLZSSSizeMismatch = errors.New("lzss: size mismatch")
	ErrLZSS32NotDword   = errors.New("lzss32: org_size not multiple of 4")
	ErrLZSSTruncated    = errors.New("lzss: truncated token")
)

// lzssHeader 读出头部两个长度。
//
// 头部来自不可信输入：两个 u32 都可能在损坏文件里任意取值，调用方在用它
// 们切片/分配之前必须做边界检查（见下面各 Unpack 的注释）。
func lzssHeader(src []byte) (arcSize, orgSize int, err error) {
	if len(src) < 8 {
		return 0, 0, ErrLZSSShort
	}
	// arc_size 含 8 字节头；超过输入长度的部分在 lenient 模式下会被截断到
	// 输入末尾（发行版里被工具追加过尾部字节的文件就是这么解出来的）。
	arcSize = int(uint32(src[0]) | uint32(src[1])<<8 | uint32(src[2])<<16 | uint32(src[3])<<24)
	orgSize = int(uint32(src[4]) | uint32(src[5])<<8 | uint32(src[6])<<16 | uint32(src[7])<<24)
	return arcSize, orgSize, nil
}

// LZSSDecompressedSize 返回解压后大小（Gameexe.dat 等上层格式在挑选候选时
// 用它做健全性检查，不需要真的解压）。
func LZSSDecompressedSize(src []byte) (int, error) {
	_, orgSize, err := lzssHeader(src)
	if err != nil {
		return 0, err
	}
	return orgSize, nil
}

// Decoder 复用输出缓冲的 LZSS 解码器。
//
// 不并发安全：缓存目录的每个 Session 自己持有一个；跨 goroutine 共享会在
// 输出缓冲上互相覆盖。
type Decoder struct {
	// out 是复用的工作缓冲；返回的切片与它共享底层数组，调用方需要长期保存
	// 时必须自己拷贝（通常上层会立刻把像素搬进图片缓存）。
	out []byte
}

// orgSizeBoundOK 拒绝明显不可能的 org_size：合法流的膨胀比有理论上限
// （普通 token 组 17B→136B=8×；32bpp 变体 17B→512B≈30×），再留小额余量。
// 头部来自不可信文件，声明 4GB 时必须在分配前拒绝而不是真分配。
func orgSizeBoundOK(orgSize, payloadLen, ratio int) bool {
	return int64(orgSize) <= int64(payloadLen)*int64(ratio)+1<<16
}

// reset 把输出缓冲调到正好 orgSize，并返回长度为 0、容量为 orgSize 的工作区。
//
// 调用方已在解压前用 orgSizeBoundOK 按载荷长度封顶，合法流最终写到
// orgSize，直接按它分配一次；不做 Rust 版的保守预估（那是给 Vec 增长路径的）。
func (d *Decoder) reset(orgSize int) []byte {
	if cap(d.out) < orgSize {
		d.out = make([]byte, orgSize)
	} else {
		d.out = d.out[:orgSize]
	}
	return d.out[:0]
}

// Unpack 解压一个严格 LZSS 流。
func (d *Decoder) Unpack(src []byte) ([]byte, error) { return d.unpack(src, false) }

// UnpackLenient 允许 arc_size 越过输入末尾（截断到输入长度）。
func (d *Decoder) UnpackLenient(src []byte) ([]byte, error) { return d.unpack(src, true) }

func (d *Decoder) unpack(src []byte, lenient bool) ([]byte, error) {
	arcSize, orgSize, err := lzssHeader(src)
	if err != nil {
		return nil, err
	}
	if orgSize <= 0 {
		return nil, ErrLZSSZeroSize
	}
	payloadEnd := arcSize
	if lenient {
		payloadEnd = min(arcSize, len(src))
	}
	if payloadEnd < 8 || payloadEnd > len(src) {
		return nil, ErrLZSSArcBounds
	}
	if !orgSizeBoundOK(orgSize, payloadEnd, 9) {
		return nil, ErrLZSSSizeMismatch
	}
	return d.unpackBytes(src[:payloadEnd], orgSize, lenient)
}

func (d *Decoder) unpackBytes(src []byte, orgSize int, lenient bool) ([]byte, error) {
	payloadEnd := len(src)
	out := d.reset(orgSize)
	n := 0
	pos := 8
	for n < orgSize {
		if pos >= payloadEnd {
			break
		}
		flags := src[pos]
		pos++
		for bit := 0; bit < 8; bit++ {
			if n >= orgSize || pos >= payloadEnd {
				break
			}
			if flags&1 != 0 {
				// 字面量：直接搬字节。
				out = append(out, src[pos])
				n++
				pos++
			} else {
				if pos+2 > payloadEnd {
					if lenient {
						break
					}
					return nil, ErrLZSSTruncated
				}
				token := uint16(src[pos]) | uint16(src[pos+1])<<8
				pos += 2
				offset := int(token >> 4)
				length := int(token&0x0F) + 2 // LZSS_BREAK_EVEN = 1
				if offset == 0 || offset > n {
					if lenient {
						// 损坏的回指在宽松模式下当作流结束，不再往下猜。
						break
					}
					if offset == 0 {
						return nil, ErrLZSSBadBackref
					}
					return nil, ErrLZSSBackrefOOR
				}
				// 允许自重叠（memmove 语义）：srcIdx 会随着写入前进追上 n，
				// 这正是 LZSS 用短距离回指复制重复图案的工作方式。
				srcIdx := n - offset
				for k := 0; k < length && n < orgSize; k++ {
					out = append(out, out[srcIdx])
					srcIdx++
					n++
				}
			}
			flags >>= 1
		}
	}
	if n != orgSize {
		return nil, ErrLZSSSizeMismatch
	}
	return out, nil
}

// Unpack32 解压 32bpp 变体（G00 type0）：字面量是 3 字节 BGR + 隐式 alpha
// 255，回指按 dword 计长（token 高 12 位=偏移 dword 数，低 4 位=长度-1 dword）。
//
// 输出始终是 BGRA 小端字节序，与引擎其它图像缓冲一致，不需要再换位。
func (d *Decoder) Unpack32(src []byte) ([]byte, error) {
	arcSize, orgSize, err := lzssHeader(src)
	if err != nil {
		return nil, err
	}
	if orgSize <= 0 {
		return nil, ErrLZSSZeroSize
	}
	if orgSize%4 != 0 {
		return nil, ErrLZSS32NotDword
	}
	if arcSize < 8 || arcSize > len(src) {
		return nil, ErrLZSSArcBounds
	}
	if !orgSizeBoundOK(orgSize, arcSize, 34) {
		return nil, ErrLZSSSizeMismatch
	}
	return d.unpackPixels(src[:arcSize], orgSize)
}

func (d *Decoder) unpackPixels(src []byte, orgSize int) ([]byte, error) {
	payloadEnd := len(src)
	out := d.reset(orgSize)
	n := 0
	pos := 8
	for n < orgSize {
		if pos >= payloadEnd {
			break
		}
		flags := src[pos]
		pos++
		for bit := 0; bit < 8; bit++ {
			if n >= orgSize {
				break
			}
			if flags&1 != 0 {
				if pos+3 > payloadEnd {
					return nil, ErrLZSSTruncated
				}
				out = append(out, src[pos], src[pos+1], src[pos+2], 255)
				n += 4
				pos += 3
			} else {
				if pos+2 > payloadEnd {
					return nil, ErrLZSSTruncated
				}
				token := uint16(src[pos]) | uint16(src[pos+1])<<8
				pos += 2
				offsetBytes := int(token>>4) * 4
				lengthDwords := int(token&0x0F) + 1
				if offsetBytes == 0 {
					return nil, ErrLZSSBadBackref
				}
				if offsetBytes > n {
					return nil, ErrLZSSBackrefOOR
				}
				srcIdx := n - offsetBytes
				for k := 0; k < lengthDwords; k++ {
					if n+4 > orgSize {
						break
					}
					out = append(out, out[srcIdx], out[srcIdx+1], out[srcIdx+2], out[srcIdx+3])
					srcIdx += 4
					n += 4
				}
			}
			flags >>= 1
		}
	}
	if n != orgSize {
		return nil, ErrLZSSSizeMismatch
	}
	return out, nil
}

// 包级便捷入口（一次性使用，不复用缓冲）。热路径请用 Decoder。
func LZSSUnpack(src []byte) ([]byte, error) {
	var d Decoder
	return d.Unpack(src)
}

func LZSSUnpackLenient(src []byte) ([]byte, error) {
	var d Decoder
	return d.UnpackLenient(src)
}

func LZSSUnpack32(src []byte) ([]byte, error) {
	var d Decoder
	return d.Unpack32(src)
}

// LZSSPack 压缩成 Unpack 可读的流（siglus_compiler_common 的 lzss_pack 同格式：
// 8 字节头 + flag 组，字面量 bit=1，回引 token=(dist<<4)|(len-2))。
//
// 搜索用二字节哈希链（最近候选优先，链长封顶），4096 字节窗口内找最长匹配
// （2..17 字节）；不逐字节复刻 Rust 的后缀树选择，但输出对本包 Unpack 与原版
// 解码器都合法。空输入只输出 8 字节头（org_size=0，与 Rust 一致；注意本包
// Unpack 按既有行为拒绝 org_size=0）。
func LZSSPack(src []byte) []byte {
	out := make([]byte, 8)
	if len(src) == 0 {
		// arc_size=8, org_size=0
		out[0] = 8
		return out
	}
	// 每种二字节序在已编码前缀中的出现位置（递增）。候选按最近优先扫，链长
	// 封顶避免重复数据（如全零）时退化成 O(n·window)。
	var chains [65536][]int32
	indexed := 0 // 已入链的位置数：[0,indexed) 都已入链
	indexUpTo := func(upto int) {
		for indexed < upto {
			if indexed+1 < len(src) {
				key := uint16(src[indexed]) | uint16(src[indexed+1])<<8
				chains[key] = append(chains[key], int32(indexed))
			}
			indexed++
		}
	}
	i := 0
	for i < len(src) {
		flagPos := len(out)
		out = append(out, 0)
		var flags byte
		for bit := 0; bit < 8 && i < len(src); bit++ {
			bestLen, bestDist := 0, 0
			if i+1 < len(src) && i > 0 {
				indexUpTo(i)
				key := uint16(src[i]) | uint16(src[i+1])<<8
				cands := chains[key]
				maxLen := len(src) - i
				if maxLen > 17 {
					maxLen = 17
				}
				tried := 0
				for c := len(cands) - 1; c >= 0 && tried < 64; c-- {
					dist := i - int(cands[c])
					if dist > 4095 {
						break // 候选递增序：再往前只会更远
					}
					tried++
					p := int(cands[c])
					l := 0
					for l < maxLen && src[i+l] == src[p+l] {
						l++
					}
					if l > bestLen {
						bestLen, bestDist = l, dist
						if l == maxLen {
							break
						}
					}
				}
			}
			if bestLen >= 2 {
				token := uint16(bestDist)<<4 | uint16(bestLen-2)
				out = append(out, byte(token), byte(token>>8))
				i += bestLen
			} else {
				flags |= 1 << bit
				out = append(out, src[i])
				i++
			}
		}
		out[flagPos] = flags
	}
	arc := uint32(len(out))
	org := uint32(len(src))
	out[0], out[1], out[2], out[3] = byte(arc), byte(arc>>8), byte(arc>>16), byte(arc>>24)
	out[4], out[5], out[6], out[7] = byte(org), byte(org>>8), byte(org>>16), byte(org>>24)
	return out
}
