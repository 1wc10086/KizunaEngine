package format

import (
	"bytes"
	"fmt"
)

// 本文件对应 Rust cmvs-core 的 format/pb_write.rs：PB2/PB3 写方向共用的
// 分流压缩、颜色平面与 tile patch。
//
// 另附 lzss.rs 的编码器（Dictionary/tokens/encode_tree/encode_split/encode）：
// 本包的 lzss.go 只交付了解码，而 pb2/pb3/ps3 的写路径需要 encode_split 与
// encode；按原实现移植到此处，不修改 lzss.go。纯 Go，无 SIMD 分支。

// PBCompression 对应 pb_write.rs Compression。
type PBCompression int

const (
	// PBCompressionLZSS 走 2048 环、34 字节前瞻、最短匹配 3 的 split 流。
	PBCompressionLZSS PBCompression = iota
	// PBCompressionLiterals 只写全 0 标志平面和原文。
	PBCompressionLiterals
)

// split 对应 Compression::split：返回 (flags, data)。
func (c PBCompression) split(input []byte) (flags, data []byte) {
	if c == PBCompressionLiterals {
		flags = make([]byte, cmvsCeilDiv(len(input), 8))
		data = append([]byte(nil), input...)
		return flags, data
	}
	return pbLZSSEncodeSplit(input)
}

// pbPut 对应 pb_write.rs put：按小端写 4 字节，value 截断到 u32
// （Rust `value as u32`；Go 侧用移位取低 32 位，保持同样语义）。
func pbPut(buf []byte, at int, value int) {
	buf[at] = byte(value)
	buf[at+1] = byte(value >> 8)
	buf[at+2] = byte(value >> 16)
	buf[at+3] = byte(value >> 24)
}

// pbU32LE 返回 value 的 4 字节小端表示。
func pbU32LE(value uint32) []byte {
	return []byte{byte(value), byte(value >> 8), byte(value >> 16), byte(value >> 24)}
}

// pbOpaque 判断 RGBA 像素是否全部 alpha==255（对应 Rust 的 skip(3).step_by(4)）。
func pbOpaque(rgba []byte) bool {
	for i := 3; i < len(rgba); i += 4 {
		if rgba[i] != 255 {
			return false
		}
	}
	return true
}

// pbTiles 对应 pb_write.rs tiles：按 8x8（或 16x16）tile 序访问某一颜色通道，
// 两边都裁剪到图像内。blockSize 只用 8/16，因此固定 256 字节缓冲足够。
func pbTiles(img *Image, lane, blockSize int, write func([]byte)) {
	w, h := img.W, img.H
	var block [256]byte
	for y := 0; y < h; y += blockSize {
		rowEnd := y + blockSize
		if rowEnd > h {
			rowEnd = h
		}
		for x := 0; x < w; x += blockSize {
			colEnd := x + blockSize
			if colEnd > w {
				colEnd = w
			}
			n := 0
			for row := y; row < rowEnd; row++ {
				for col := x; col < colEnd; col++ {
					block[n] = img.RGBA[(row*w+col)*4+lane]
					n++
				}
			}
			write(block[:n])
		}
	}
}

// pbBlockedPlane 对应 pb_write.rs blocked_plane：每 tile 一个 solid 位，
// solid tile 只存一个常量字节，其余 tile 的字面量交给 mode 分流压缩。
func pbBlockedPlane(img *Image, lane, block int, mode PBCompression) (flags, data []byte) {
	var mask, solid, literals []byte
	bit := 0
	pbTiles(img, lane, block, func(tile []byte) {
		if bit == 0 {
			mask = append(mask, 0)
		}
		same := true
		for _, v := range tile {
			if v != tile[0] {
				same = false
				break
			}
		}
		if mode == PBCompressionLZSS && same {
			mask[len(mask)-1] |= 128 >> uint(bit)
			solid = append(solid, tile[0])
		} else {
			literals = append(literals, tile...)
		}
		bit = (bit + 1) % 8
	})
	flags, data = mode.split(literals)
	metadata := make([]byte, 0, 12+len(mask)+len(solid)+len(flags))
	for _, size := range [3]int{len(mask), len(solid), len(literals)} {
		metadata = append(metadata, pbU32LE(uint32(size))...)
	}
	metadata = append(metadata, mask...)
	metadata = append(metadata, solid...)
	metadata = append(metadata, flags...)
	return metadata, data
}

// pbChunks 对应 pb_write.rs chunks：先是每通道长度表，再是通道数据。
func pbChunks(planes [][]byte) []byte {
	out := make([]byte, 0, len(planes)*4)
	for _, plane := range planes {
		out = append(out, pbU32LE(uint32(len(plane)))...)
	}
	for _, plane := range planes {
		out = append(out, plane...)
	}
	return out
}

// pbPlanes 对应 pb_write.rs planes：四个独立压缩的平面（lane 取值序 B,G,R,A
// 即 2,1,0,3），偏移相对 32 字节表末尾。
//
// xor=true 时是按 B,G,R,A 平面序的异或链编码：plane0 = B^G, plane1 = G^R,
// plane2 = R^A, plane3 = A；解码侧对应 a=P3, r=P2^a, g=P1^r, b=P0^g。
// xor=false 时每平面存相邻像素的差值（wrapping），解码侧做前缀和。
func pbPlanes(img *Image, xor bool, mode PBCompression) []byte {
	out := make([]byte, 32)
	count := len(img.RGBA) / 4
	values := make([]byte, 0, count)
	for i, lane := range [4]int{2, 1, 0, 3} {
		values = values[:0]
		var last byte
		for p := 0; p < count; p++ {
			px := img.RGBA[p*4 : p*4+4]
			v := px[lane]
			if xor {
				switch i {
				case 0:
					v ^= px[1]
				case 1:
					v ^= px[0]
				case 2:
					v ^= px[3]
				}
			} else {
				v -= last
			}
			values = append(values, v)
			last = px[lane]
		}
		flags, data := mode.split(values)
		offset := len(out) - 32
		pbPut(out, 8*i, offset)
		pbPut(out, 8*i+4, offset+len(flags))
		out = append(out, flags...)
		out = append(out, data...)
	}
	return out
}

// pbPatch 对应 pb_write.rs patch：未置位的掩码位表示整 tile 被替换。
// 动画补丁只存不透明 BGR 且只能寻址完整 tile；命名部件/PB3 覆盖层存裁剪后的 BGRA。
func pbPatch(base, img *Image, animation bool) ([]byte, error) {
	w, h := img.W, img.H
	if base == nil || base.W != w || base.H != h {
		return nil, fmt.Errorf("overlay dimensions differ from base")
	}
	var nx, ny int
	if animation {
		nx, ny = w/8, h/8
	} else {
		nx, ny = cmvsCeilDiv(w, 8), cmvsCeilDiv(h, 8)
	}
	mask := cmvsCeilDiv(nx*ny, 8)
	out := make([]byte, 8+mask)
	pbPut(out, 0, mask)
	for y := 0; y < h; y += 8 {
		rowEnd := y + 8
		if rowEnd > h {
			rowEnd = h
		}
		for x := 0; x < w; x += 8 {
			colEnd := x + 8
			if colEnd > w {
				colEnd = w
			}
			cols := colEnd - x
			changed := false
			for yy := y; yy < rowEnd; yy++ {
				row := (yy*w + x) * 4
				if !bytes.Equal(img.RGBA[row:row+cols*4], base.RGBA[row:row+cols*4]) {
					changed = true
					break
				}
			}
			if x/8 >= nx || y/8 >= ny {
				if changed {
					return nil, fmt.Errorf("PB2 animation cannot change partial edge tiles")
				}
				continue
			}
			bit := y/8*nx + x/8
			if !changed {
				out[8+bit/8] |= 128 >> uint(bit%8)
				continue
			}
			for yy := y; yy < rowEnd; yy++ {
				row := (yy*w + x) * 4
				for k := 0; k < cols; k++ {
					r := img.RGBA[row+k*4]
					g := img.RGBA[row+k*4+1]
					b := img.RGBA[row+k*4+2]
					a := img.RGBA[row+k*4+3]
					if animation && a != 255 {
						return nil, fmt.Errorf("changed PB2 animation tile must be opaque")
					}
					out = append(out, b, g, r)
					if !animation {
						out = append(out, a)
					}
				}
			}
		}
	}
	payloadLen := len(out) - 8 - mask
	pbPut(out, 4, payloadLen)
	if len(out) > cmvsMaxPayload {
		return nil, fmt.Errorf("PB patch exceeds allocation limit")
	}
	return out, nil
}

// pbLookupKey 对应 cpz6::lookup_key：拒绝内嵌 NUL 与 >=64 字节的名字，
// 返回 SJIS 感知的 ASCII 小写折叠结果。折叠本身复用 cpz.go 的 foldSJISName。
func pbLookupKey(name []byte) ([]byte, error) {
	if len(name) >= 64 || bytes.IndexByte(name, 0) >= 0 {
		return nil, fmt.Errorf("CPZ6 lookup name exceeds the original 64-byte buffer")
	}
	return foldSJISName(name), nil
}

// --- lzss.rs 编码器（Dictionary / tokens / encode_tree / encode_split / encode） ---

// pbLZSSDictionary 对应 lzss.rs Dictionary：2048 字节环窗口上的二叉查找树。
// window 同时是空链接哨兵；right[window+1+b] 是字节 b 的树根。
type pbLZSSDictionary struct {
	window, lookahead   int
	bytes               []byte
	left, right, parent []int
	matched, position   int
}

func pbNewLZSSDictionary(window, lookahead int) *pbLZSSDictionary {
	d := &pbLZSSDictionary{
		window:    window,
		lookahead: lookahead,
		bytes:     make([]byte, window+lookahead-1),
		left:      make([]int, window+1),
		right:     make([]int, window+257),
		parent:    make([]int, window+1),
	}
	for i := range d.left {
		d.left[i] = window
	}
	for i := range d.right {
		d.right[i] = window
	}
	for i := range d.parent {
		d.parent[i] = window
	}
	return d
}

// insert 对应 Dictionary::insert：沿树下降，记录严格更长的匹配。
func (d *pbLZSSDictionary) insert(node int) {
	nilLink := d.window
	d.left[node] = nilLink
	d.right[node] = nilLink
	d.matched = 0
	at := nilLink + 1 + int(d.bytes[node])
	order := int32(1)
	for {
		var child *int
		if order >= 0 {
			child = &d.right[at]
		} else {
			child = &d.left[at]
		}
		if *child == nilLink {
			*child = node
			d.parent[node] = at
			return
		}
		at = *child
		length := 1
		for length < d.lookahead {
			order = int32(d.bytes[node+length]) - int32(d.bytes[at+length])
			if order != 0 {
				break
			}
			length++
		}
		// 只有严格更长的匹配才替换结果；完全匹配则替换该节点。
		if length > d.matched {
			d.matched = length
			d.position = at
			if length == d.lookahead {
				break
			}
		}
	}
	d.parent[node] = d.parent[at]
	d.left[node] = d.left[at]
	d.right[node] = d.right[at]
	d.parent[d.left[at]] = node
	d.parent[d.right[at]] = node
	parent := d.parent[at]
	if d.right[parent] == at {
		d.right[parent] = node
	} else {
		d.left[parent] = node
	}
	d.parent[at] = nilLink
}

// remove 对应 Dictionary::remove。
func (d *pbLZSSDictionary) remove(node int) {
	nilLink := d.window
	if d.parent[node] == nilLink {
		return
	}
	var replacement int
	if d.right[node] == nilLink {
		replacement = d.left[node]
	} else if d.left[node] == nilLink {
		replacement = d.right[node]
	} else {
		replacement = d.left[node]
		if d.right[replacement] != nilLink {
			for d.right[replacement] != nilLink {
				replacement = d.right[replacement]
			}
			d.right[d.parent[replacement]] = d.left[replacement]
			d.parent[d.left[replacement]] = d.parent[replacement]
			d.left[replacement] = d.left[node]
			d.parent[d.left[node]] = replacement
		}
		d.right[replacement] = d.right[node]
		d.parent[d.right[node]] = replacement
	}
	d.parent[replacement] = d.parent[node]
	parent := d.parent[node]
	if d.right[parent] == node {
		d.right[parent] = replacement
	} else {
		d.left[parent] = replacement
	}
	d.parent[node] = nilLink
}

// pbLZSSTokens 对应 lzss.rs tokens：遍历共享环字典并 emit(count, position, literal)。
// 短于最短匹配的引用按单字面量输出，保证解码端前进相同距离。
func pbLZSSTokens(input []byte, window, lookahead, minMatch int, emit func(count, position int, literal byte)) {
	tree := pbNewLZSSDictionary(window, lookahead)
	start, read := 0, window-lookahead
	remaining := len(input)
	if remaining > lookahead {
		remaining = lookahead
	}
	copy(tree.bytes[read:read+remaining], input[:remaining])
	if remaining == 0 {
		return
	}
	cursor := remaining
	for i := 1; i <= lookahead; i++ {
		tree.insert(read - i)
	}
	tree.insert(read)
	for remaining > 0 {
		matched := tree.matched
		if matched > remaining {
			matched = remaining
		}
		count := 1
		if matched >= minMatch {
			count = matched
		}
		emit(count, tree.position, tree.bytes[read])
		for k := 0; k < count; k++ {
			tree.remove(start)
			if cursor < len(input) {
				b := input[cursor]
				cursor++
				tree.bytes[start] = b
				if start < lookahead-1 {
					tree.bytes[start+window] = b
				}
			} else {
				remaining--
			}
			start = (start + 1) & (window - 1)
			read = (read + 1) & (window - 1)
			if remaining > 0 {
				tree.insert(read)
			}
		}
	}
}

// pbLZSSEncodeTree 对应 lzss.rs encode_tree：脚本/存档流，低位优先的字面量标志字节。
func pbLZSSEncodeTree(input []byte, window, lookahead int, high func(int) byte) []byte {
	output := make([]byte, 0, len(input)+len(input)/8+2)
	group := []byte{0}
	var mask byte = 1
	pbLZSSTokens(input, window, lookahead, 2, func(count, position int, literal byte) {
		if count == 1 {
			group[0] |= mask
			group = append(group, literal)
		} else {
			group = append(group, byte(position))
			group = append(group, high(position)|byte(count-2))
		}
		mask *= 2 // u8 回绕，与 Rust wrapping_mul 一致
		if mask == 0 {
			output = append(output, group...)
			group = group[:0]
			group = append(group, 0)
			mask = 1
		}
	})
	if len(group) > 1 {
		output = append(output, group...)
	}
	return output
}

// pbLZSSEncodeSplit 对应 lzss.rs encode_split：PB2/PB3 分流流，
// 高位优先的引用标志 + 11:5 小端引用对。
func pbLZSSEncodeSplit(input []byte) (flags, data []byte) {
	bit := 0
	pbLZSSTokens(input, 2048, 34, 3, func(count, position int, literal byte) {
		if bit == 0 {
			flags = append(flags, 0)
		}
		if count == 1 {
			data = append(data, literal)
		} else {
			flags[len(flags)-1] |= 0x80 >> uint(bit)
			pair := uint16((position << 5) | (count - 3))
			data = append(data, byte(pair), byte(pair>>8))
		}
		bit = (bit + 1) % 8
	})
	return flags, data
}

// pbLZSSEncode 对应 lzss.rs encode（脚本/存档容器用，2048 窗、33 前瞻）。
func pbLZSSEncode(input []byte) []byte {
	return pbLZSSEncodeTree(input, 2048, 33, func(position int) byte {
		return byte((position >> 3) & 0xe0)
	})
}
