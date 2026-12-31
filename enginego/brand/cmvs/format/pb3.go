package format

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// 本文件对应 Rust cmvs-core 的 format/pb3.rs（PB3B 解码与 type-1 确定性编码）、
// format/pb3/write.rs（自包含图与命名覆盖层编码）。
//
// 解码：type 1/2/3/5/7 自包含；type 6/8 需参考图，走 DecodePB3WithBase。
// 编码：EncodeDepth + EncodePB3/EncodePB3RGBA（type-1 字面量），以及
// PB3ImageType + EncodePB3Image（write.rs 的 blocked/delta/interleaved/overlay）。
// 共用写辅助在 pb_write.go。

// pb3NameKey 对应 pb3.rs:16-18 的 NAME_KEY（type 6/8 参考名逐字节异或）。
var pb3NameKey = [16]byte{0xa6, 0x75, 0xf3, 0x9c, 0xc5, 0x69, 0x78, 0xa3, 0x3e, 0xa5, 0x4f, 0x79, 0x59, 0xfe, 0x3a, 0xc7}

type pb3Header struct {
	kind, width, height, bpp int
	block                    uint32
	flagsOffset, dataOffset  uint32
	field08                  uint32
}

// plain_header：解密 8..52 字节，key 取自文件尾部（与 Rust 同：异或 len-3 处字节再减 len-47 起字节）。
func pb3PlainHeader(raw []byte) ([]byte, error) {
	if len(raw) < 99 || len(raw) > cmvsMaxPayload || string(raw[:4]) != "PB3B" {
		return nil, fmt.Errorf("expected bounded PB3B header and key data")
	}
	header := make([]byte, 52)
	copy(header, raw[:52])
	for i := 0; i < 44; i++ {
		header[8+i] = (header[8+i] ^ raw[len(raw)-3+i%2]) - raw[len(raw)-47+i]
	}
	return header, nil
}

func pb3ParseHeader(raw []byte) (*pb3Header, error) {
	header, err := pb3PlainHeader(raw)
	if err != nil {
		return nil, err
	}
	mk := func(at int) (int, error) {
		v, e := cmvsU16At(header, at)
		return int(v), e
	}
	h := &pb3Header{}
	if h.kind, err = mk(28); err != nil {
		return nil, err
	}
	if h.width, err = mk(30); err != nil {
		return nil, err
	}
	if h.height, err = mk(32); err != nil {
		return nil, err
	}
	if h.bpp, err = mk(34); err != nil {
		return nil, err
	}
	if h.block, err = cmvsU32At(header, 24); err != nil {
		return nil, err
	}
	if h.flagsOffset, err = cmvsU32At(header, 44); err != nil {
		return nil, err
	}
	if h.dataOffset, err = cmvsU32At(header, 48); err != nil {
		return nil, err
	}
	if h.field08, err = cmvsU32At(header, 8); err != nil {
		return nil, err
	}
	// 与 Rust Header::parse 一致：只查宽高非零与 4 字节/像素的总量上限
	// （不套用其它解码器的 cmvsMaxDim 单边限制）。
	size := uint64(h.width) * uint64(h.height) * 4
	if h.width == 0 || h.height == 0 || size > uint64(cmvsMaxPayload) {
		return nil, fmt.Errorf("PB3 dimensions exceed research bounds")
	}
	return h, nil
}

func pb3Chunks(raw []byte, base uint32, count int) ([]cmvsRange, error) {
	b := int(base)
	if b < 52 || b > len(raw) || count*4 > len(raw)-b {
		return nil, fmt.Errorf("PB3 channel table outside file")
	}
	at := b + count*4
	ranges := make([]cmvsRange, 0, count)
	for i := 0; i < count; i++ {
		nv, err := cmvsU32At(raw, b+i*4)
		if err != nil {
			return nil, err
		}
		n := int(nv)
		end := at + n
		if end < at || end > len(raw) {
			return nil, fmt.Errorf("PB3 channel data outside file")
		}
		ranges = append(ranges, cmvsRange{at, end})
		at = end
	}
	return ranges, nil
}

func pb3Offset(base int, rel uint32) (int, error) {
	v := base + int(rel)
	if v < base {
		return 0, fmt.Errorf("PB3 offset overflow")
	}
	return v, nil
}

// cmvsLZSSPrefix 照抄 Rust 标量路径：2048 环、写入起点 2014，offset 为环槽位，
// distance=0 槽位表示回溯 2048；未写入环字节为 0。返回输出、token 数、已消费输入字节。
func cmvsLZSSPrefix(flags, data []byte, expected int) ([]byte, int, int, error) {
	if expected < 0 || expected > cmvsMaxPayload {
		return nil, 0, 0, fmt.Errorf("PB3 LZSS output exceeds research bounds")
	}
	out := make([]byte, expected)
	pos, at, flagIdx, token := 0, 0, 0, 0
	for pos < expected {
		if flagIdx >= len(flags) {
			return nil, 0, 0, fmt.Errorf("truncated PB3 LZSS flag plane")
		}
		flag := flags[flagIdx]
		flagIdx++
		if flag == 0 && expected-pos >= 8 && at+8 <= len(data) {
			copy(out[pos:pos+8], data[at:at+8])
			token += 8
			pos += 8
			at += 8
			continue
		}
		for bit := 0; bit < 8; bit++ {
			if pos == expected {
				break
			}
			token++
			if flag&(128>>uint(bit)) == 0 {
				if at >= len(data) {
					return nil, 0, 0, fmt.Errorf("truncated PB3 LZSS literal")
				}
				out[pos] = data[at]
				pos++
				at++
			} else {
				pair, err := cmvsU16At(data, at)
				if err != nil {
					return nil, 0, 0, err
				}
				at += 2
				offset := int(pair >> 5)
				n := int(pair&31) + 3
				if n > expected-pos {
					return nil, 0, 0, fmt.Errorf("PB3 LZSS reference exceeds output")
				}
				distance := (2014 + pos - offset) & 2047
				if distance == 0 {
					distance = 2048
				}
				if pos >= distance {
					start := pos - distance
					if distance == 1 {
						for k := 0; k < n; k++ {
							out[pos+k] = out[start]
						}
					} else {
						for k := 0; k < n; k++ {
							out[pos+k] = out[start+k]
						}
					}
					pos += n
				} else {
					// 未写入的环字节为 0；out 在快路径之前已全 0。
					zeros := distance - pos
					if zeros > n {
						zeros = n
					}
					pos += zeros
					rem := n - zeros
					if rem > 0 {
						start := pos - distance
						for k := 0; k < rem; k++ {
							out[pos+k] = out[start+k]
						}
						pos += rem
					}
				}
			}
		}
	}
	return out, token, at, nil
}

func cmvsSplitLZSS(flags, data []byte, expected int) ([]byte, error) {
	out, tokens, nbytes, err := cmvsLZSSPrefix(flags, data, expected)
	if err != nil {
		return nil, err
	}
	if nbytes != len(data) || cmvsCeilDiv(tokens, 8) != len(flags) {
		return nil, fmt.Errorf("unused PB3 LZSS stream bytes")
	}
	return out, nil
}

// prefix_sum 为 wrapping 前缀和（delta 平面还原，逐字节模 256 累加）。
func pb3PrefixSum(values []byte) {
	var carry byte
	for i, v := range values {
		carry += v
		values[i] = carry
	}
}

// cmvsInterleavePlanes 平面文件序 B,G,R[,A] -> RGBA；缺 alpha 平面填 255。
func cmvsInterleavePlanes(planes [][]byte, count int) []byte {
	pixels := make([]byte, 0, count*4)
	blue, green, red := planes[0][:count], planes[1][:count], planes[2][:count]
	var alpha []byte
	if len(planes) > 3 {
		alpha = planes[3][:count]
	}
	for i := 0; i < count; i++ {
		a := byte(255)
		if alpha != nil {
			a = alpha[i]
		}
		pixels = append(pixels, red[i], green[i], blue[i], a)
	}
	return pixels
}

// type5：四平面独立 LZSS + 逐平面前缀和，平面序 B,G,R,A。
func pb3DecodeDelta(raw []byte, h *pb3Header) (*Image, error) {
	if h.bpp != 32 {
		return nil, fmt.Errorf("PB3 type 5 requires 32 bits per pixel")
	}
	count := h.width * h.height
	planes := make([][]byte, 4)
	for plane := 0; plane < 4; plane++ {
		fv, err := cmvsU32At(raw, 52+plane*8)
		if err != nil {
			return nil, err
		}
		dv, err := cmvsU32At(raw, 56+plane*8)
		if err != nil {
			return nil, err
		}
		flagAt, err := pb3Offset(84, fv)
		if err != nil {
			return nil, err
		}
		dataAt, err := pb3Offset(84, dv)
		if err != nil {
			return nil, err
		}
		if flagAt > len(raw) || dataAt > len(raw) || flagAt > dataAt {
			return nil, fmt.Errorf("invalid PB3 type-5 flag offsets")
		}
		values, _, _, err := cmvsLZSSPrefix(raw[flagAt:dataAt], raw[dataAt:], count)
		if err != nil {
			return nil, err
		}
		pb3PrefixSum(values)
		planes[plane] = values
	}
	return &Image{W: h.width, H: h.height, RGBA: cmvsInterleavePlanes(planes, count)}, nil
}

// type7：单 LZSS 流交织 BGRA，逐像素交换 0/2 转 RGBA。
func pb3DecodeInterleaved(raw []byte, h *pb3Header) (*Image, error) {
	if h.bpp != 32 {
		return nil, fmt.Errorf("PB3 type 7 requires 32 bits per pixel")
	}
	fv, err := cmvsU32At(raw, 52)
	if err != nil {
		return nil, err
	}
	dv, err := cmvsU32At(raw, 56)
	if err != nil {
		return nil, err
	}
	flagAt, err := pb3Offset(60, fv)
	if err != nil {
		return nil, err
	}
	dataAt, err := pb3Offset(60, dv)
	if err != nil {
		return nil, err
	}
	if flagAt > len(raw) || dataAt > len(raw) || flagAt > dataAt {
		return nil, fmt.Errorf("invalid PB3 type-7 flag offsets")
	}
	pixels, _, _, err := cmvsLZSSPrefix(raw[flagAt:dataAt], raw[dataAt:], h.width*h.height*4)
	if err != nil {
		return nil, err
	}
	for i := 0; i+3 < len(pixels); i += 4 {
		pixels[i], pixels[i+2] = pixels[i+2], pixels[i]
	}
	return &Image{W: h.width, H: h.height, RGBA: pixels}, nil
}

// cmvsApplyJBP1Alpha：0x00/0xff 后跟重复计数，其余字节单独占 1 像素；拒绝越过末像素的 run。
func cmvsApplyJBP1Alpha(stream, pixels []byte, width, height int) error {
	at, pixel := 0, 0
	total := width * height
	for pixel < total {
		if at >= len(stream) {
			return fmt.Errorf("truncated PB3 JBP1 alpha runs")
		}
		value := stream[at]
		count := 1
		if value == 0 || value == 255 {
			if at+1 >= len(stream) {
				return fmt.Errorf("truncated PB3 JBP1 alpha runs")
			}
			count = int(stream[at+1])
			at += 2
		} else {
			at++
		}
		if count > total-pixel {
			return fmt.Errorf("PB3 JBP1 alpha run passes the last pixel")
		}
		for i := pixel; i < pixel+count; i++ {
			pixels[i*4+3] = value
		}
		pixel += count
	}
	return nil
}

// type2/3：偏移 52 起 JBP1；32bpp 时 flags_offset 处为 RLE alpha。
func pb3DecodeJBP1(raw []byte, h *pb3Header) (*Image, error) {
	if h.bpp != 24 && h.bpp != 32 {
		return nil, fmt.Errorf("invalid PB3 JBP1 bit depth")
	}
	img, err := decodeJBP1Internal(raw[52:])
	if err != nil {
		return nil, err
	}
	if img.W != h.width || img.H != h.height {
		return nil, fmt.Errorf("JBP1 size differs from the PB3 header")
	}
	if h.bpp == 32 {
		if uint64(h.flagsOffset) > uint64(len(raw)) {
			return nil, fmt.Errorf("truncated PB3 JBP1 alpha runs")
		}
		if err := cmvsApplyJBP1Alpha(raw[h.flagsOffset:], img.RGBA, h.width, h.height); err != nil {
			return nil, err
		}
	}
	return img, nil
}

// PB3ReferenceName 对应 Rust reference_name：type 6/8 返回解密后的 ".pb3"
// 参考名（第二返回值为 true），其它类型返回 (nil,false,nil)。
func PB3ReferenceName(raw []byte) ([]byte, bool, error) {
	h, err := pb3ParseHeader(raw)
	if err != nil {
		return nil, false, err
	}
	if h.kind != 6 && h.kind != 8 {
		return nil, false, nil
	}
	if h.bpp != 32 {
		return nil, false, fmt.Errorf("PB3 types 6/8 require 32 bits per pixel")
	}
	stem := make([]byte, 32)
	for i, b := range raw[52:84] {
		stem[i] = b ^ pb3NameKey[i%16]
	}
	end := bytes.IndexByte(stem, 0)
	if end < 0 {
		return nil, false, fmt.Errorf("unterminated PB3 reference name")
	}
	if end == 0 {
		return nil, false, fmt.Errorf("empty PB3 reference name")
	}
	name := append(append([]byte(nil), stem[:end]...), '.', 'p', 'b', '3')
	if _, err := pbLookupKey(name); err != nil {
		return nil, false, err
	}
	return name, true, nil
}

// DecodePB3WithBase 对应 Rust decode_with_base：在 base 上解 type-6/8 32bpp 差分。
// 掩码位 0 的 8x8 tile 用解出的 BGRA 像素替换，掩码位 1 原样保留 base（含 alpha，
// 不做 alpha 混合）。
func DecodePB3WithBase(raw []byte, base *Image) (*Image, error) {
	h, err := pb3ParseHeader(raw)
	if err != nil {
		return nil, err
	}
	if (h.kind != 6 && h.kind != 8) || h.bpp != 32 {
		return nil, fmt.Errorf("expected a 32-bit PB3 type-6/8 image")
	}
	if base == nil || base.W != h.width || base.H != h.height {
		return nil, fmt.Errorf("PB3 reference dimensions differ from the overlay")
	}
	header, err := pb3PlainHeader(raw)
	if err != nil {
		return nil, err
	}
	rel, err := cmvsU32At(header, 12)
	if err != nil {
		return nil, err
	}
	flagAt, err := pb3Offset(32, rel)
	if err != nil {
		return nil, err
	}
	if flagAt < 84 {
		return nil, fmt.Errorf("PB3 type-6 flags overlap the reference name")
	}
	dataAt, err := pb3Offset(flagAt, h.flagsOffset)
	if err != nil {
		return nil, err
	}
	if flagAt > len(raw) || dataAt > len(raw) || flagAt > dataAt {
		return nil, fmt.Errorf("invalid PB3 type-6 flag offsets")
	}
	width, height := h.width, h.height
	tiles := cmvsCeilDiv(width, 8) * cmvsCeilDiv(height, 8)
	if uint64(h.block) > uint64(8+cmvsCeilDiv(tiles, 8)+width*height*4) {
		return nil, fmt.Errorf("PB3 type-6 patch exceeds the image byte bound")
	}
	patch, _, _, err := cmvsLZSSPrefix(raw[flagAt:dataAt], raw[dataAt:], int(h.block))
	if err != nil {
		return nil, err
	}
	masksV, err := cmvsU32At(patch, 0)
	if err != nil {
		return nil, err
	}
	masks := int(masksV)
	if masks != cmvsCeilDiv(tiles, 8) || masks > len(patch)-minInt(len(patch), 8) {
		return nil, fmt.Errorf("invalid PB3 type-6 tile mask length")
	}
	at := 8 + masks
	pixels := append([]byte(nil), base.RGBA...)
	tile := 0
	for y := 0; y < height; y += 8 {
		for x := 0; x < width; x += 8 {
			if patch[8+tile/8]&(128>>uint(tile%8)) == 0 {
				columns := width - x
				if columns > 8 {
					columns = 8
				}
				rows := y + 8
				if rows > height {
					rows = height
				}
				for yy := y; yy < rows; yy++ {
					if at+columns*4 > len(patch) {
						return nil, fmt.Errorf("truncated PB3 type-6 replacement pixels")
					}
					bgra := patch[at : at+columns*4]
					to := (yy*width + x) * 4
					for k := 0; k < columns; k++ {
						pixels[to+k*4] = bgra[k*4+2]
						pixels[to+k*4+1] = bgra[k*4+1]
						pixels[to+k*4+2] = bgra[k*4]
						pixels[to+k*4+3] = bgra[k*4+3]
					}
					at += columns * 4
				}
			}
			tile++
		}
	}
	if at != len(patch) {
		return nil, fmt.Errorf("unused PB3 type-6 replacement pixels")
	}
	return &Image{W: width, H: height, RGBA: pixels}, nil
}

// DecodePB3 解自包含 PB3B（type 1/2/3/5/7）；type 6/8 需参考图，返回错误。
func DecodePB3(data []byte) (*Image, error) {
	h, err := pb3ParseHeader(data)
	if err != nil {
		return nil, err
	}
	switch h.kind {
	case 2, 3:
		return pb3DecodeJBP1(data, h)
	case 7:
		return pb3DecodeInterleaved(data, h)
	case 5:
		return pb3DecodeDelta(data, h)
	case 6, 8:
		return nil, fmt.Errorf("PB3 types 6/8 require a reference image source")
	}
	if h.kind != 1 {
		return nil, fmt.Errorf("PB3 codec not implemented; standalone types 1, 2, 3, 5 and 7 are supported")
	}
	if (h.bpp != 24 && h.bpp != 32) || h.block == 0 {
		return nil, fmt.Errorf("invalid PB3 type-1 bit depth or block size")
	}
	channels := h.bpp / 8
	width, height := h.width, h.height
	count := width * height
	flags, err := pb3Chunks(data, h.flagsOffset, channels)
	if err != nil {
		return nil, err
	}
	datas, err := pb3Chunks(data, h.dataOffset, channels)
	if err != nil {
		return nil, err
	}
	if flags[channels-1].end > int(h.dataOffset) {
		return nil, fmt.Errorf("overlapping PB3 channel regions")
	}
	block := int(h.block)
	tiles := cmvsCeilDiv(width, block) * cmvsCeilDiv(height, block)
	planes := make([][]byte, channels)
	for ch := 0; ch < channels; ch++ {
		f := data[flags[ch].start:flags[ch].end]
		c := data[datas[ch].start:datas[ch].end]
		flagBytesV, err := cmvsU32At(f, 0)
		if err != nil {
			return nil, err
		}
		solidBytesV, err := cmvsU32At(f, 4)
		if err != nil {
			return nil, err
		}
		literalCountV, err := cmvsU32At(f, 8)
		if err != nil {
			return nil, err
		}
		flagBytes, solidBytes, literalCount := int(flagBytesV), int(solidBytesV), int(literalCountV)
		solidAt := 12 + flagBytes
		lzssAt := solidAt + solidBytes
		if flagBytes != cmvsCeilDiv(tiles, 8) || lzssAt > len(f) || literalCount > count {
			return nil, fmt.Errorf("PB3 block metadata exceeds bounds")
		}
		literals, err := cmvsSplitLZSS(f[lzssAt:], c, literalCount)
		if err != nil {
			return nil, err
		}
		plane := make([]byte, count)
		literal, solid, tile := 0, 0, 0
		for y := 0; y < height; y += block {
			for x := 0; x < width; x += block {
				isSolid := f[12+tile/8]&(128>>uint(tile%8)) != 0
				tile++
				var constant byte
				if isSolid {
					if solid >= solidBytes {
						return nil, fmt.Errorf("PB3 solid block values exhausted")
					}
					constant = f[solidAt+solid]
					solid++
				}
				cols := width - x
				if cols > block {
					cols = block
				}
				yEnd := y + block
				if yEnd > height {
					yEnd = height
				}
				for yy := y; yy < yEnd; yy++ {
					row := plane[yy*width+x : yy*width+x+cols]
					if isSolid {
						for i := range row {
							row[i] = constant
						}
					} else {
						if literal+cols > len(literals) {
							return nil, fmt.Errorf("PB3 literal pixels exhausted")
						}
						copy(row, literals[literal:literal+cols])
						literal += cols
					}
				}
			}
		}
		if solid != solidBytes || literal != literalCount {
			return nil, fmt.Errorf("unused PB3 block values")
		}
		planes[ch] = plane
	}
	return &Image{W: width, H: height, RGBA: cmvsInterleavePlanes(planes, count)}, nil
}

// --- pb3.rs 编码方向 ---

// EncodeDepth 对应 pb3.rs EncodeDepth：type-1 确定性编码的通道深度。
type EncodeDepth int

const (
	// EncodeDepthRgb24 只写 B,G,R 三平面（bpp=24），要求全不透明。
	EncodeDepthRgb24 EncodeDepth = iota
	// EncodeDepthRgba32 写 B,G,R,A 四平面（bpp=32）。
	EncodeDepthRgba32
)

// EncodeDepthFromBPP 对应 EncodeDepth::from_bpp。
func EncodeDepthFromBPP(bpp uint16) (EncodeDepth, error) {
	switch bpp {
	case 24:
		return EncodeDepthRgb24, nil
	case 32:
		return EncodeDepthRgba32, nil
	}
	return 0, fmt.Errorf("unsupported PB3 encode bit depth")
}

// BPP 对应 EncodeDepth::bpp。
func (d EncodeDepth) BPP() uint16 {
	if d == EncodeDepthRgb24 {
		return 24
	}
	return 32
}

// EncodePB3 对应 pb3.rs encode：把 Image 写成 type-1 字面量图。
func EncodePB3(img *Image, depth EncodeDepth) ([]byte, error) {
	if img == nil {
		return nil, fmt.Errorf("invalid or oversized PB3 RGBA buffer")
	}
	return EncodePB3RGBA(img.RGBA, uint32(img.W), uint32(img.H), depth)
}

// EncodePB3RGBA 对应 pb3.rs encode_rgba：单 literal tile + 全 0 标志平面，
// 尾部 47 字节 0（头部 key 变换的恒等尾部）。
func EncodePB3RGBA(rgba []byte, width, height uint32, depth EncodeDepth) ([]byte, error) {
	if width == 0 || height == 0 || width > 0xffff || height > 0xffff {
		return nil, fmt.Errorf("PB3 dimensions exceed format bounds")
	}
	count64 := uint64(width) * uint64(height)
	if count64*4 > uint64(cmvsMaxPayload) || count64*4 != uint64(len(rgba)) {
		return nil, fmt.Errorf("invalid or oversized PB3 RGBA buffer")
	}
	if depth == EncodeDepthRgb24 && !pbOpaque(rgba) {
		return nil, fmt.Errorf("24-bit PB3 encoding requires opaque RGBA")
	}
	count := int(count64)
	bpp := depth.BPP()
	channels := int(bpp / 8)
	flagsLen := 13 + cmvsCeilDiv(count, 8)
	dataAt := 52 + channels*4 + flagsLen*channels
	totalSize := dataAt + channels*4 + count*channels + 47
	if totalSize > cmvsMaxPayload {
		return nil, fmt.Errorf("PB3 encoded image exceeds research bounds")
	}
	flags := make([]byte, 0, flagsLen)
	for _, value := range [3]uint32{1, 0, uint32(count)} {
		flags = append(flags, pbU32LE(value)...)
	}
	flags = append(flags, make([]byte, flagsLen-len(flags))...)
	out := make([]byte, 52, totalSize)
	copy(out[:4], "PB3B")
	pbPut(out, 4, totalSize)
	pbPut(out, 8, 1)
	block := width
	if height > block {
		block = height
	}
	pbPut(out, 24, int(block))
	for i, value := range [4]uint16{1, uint16(width), uint16(height), bpp} {
		binary.LittleEndian.PutUint16(out[28+i*2:], value)
	}
	pbPut(out, 44, 52)
	pbPut(out, 48, dataAt)
	for i := 0; i < channels; i++ {
		out = append(out, pbU32LE(uint32(len(flags)))...)
	}
	for i := 0; i < channels; i++ {
		out = append(out, flags...)
	}
	for i := 0; i < channels; i++ {
		out = append(out, pbU32LE(uint32(count))...)
	}
	allChannels := [4]int{2, 1, 0, 3}
	for _, channel := range allChannels[:channels] {
		for i := channel; i < len(rgba); i += 4 {
			out = append(out, rgba[i])
		}
	}
	out = append(out, make([]byte, 47)...)
	return out, nil
}

// --- pb3/write.rs：自包含图与命名覆盖层 ---

// PB3ImageVariant 对应 pb3/write.rs ImageType 的四个分支。
type PB3ImageVariant int

const (
	PB3ImageBlocked PB3ImageVariant = iota
	PB3ImageDelta
	PB3ImageInterleaved
	PB3ImageOverlay
)

// PB3ImageType 对应 Rust enum ImageType：Blocked 用 Depth；Overlay 用 Kind/Stem/Base。
type PB3ImageType struct {
	Variant PB3ImageVariant
	Depth   EncodeDepth
	Kind    uint16
	Stem    []byte
	Base    *Image
}

// PB3BlockedImage 对应 ImageType::Blocked(depth)。
func PB3BlockedImage(depth EncodeDepth) PB3ImageType {
	return PB3ImageType{Variant: PB3ImageBlocked, Depth: depth}
}

// PB3DeltaImage 对应 ImageType::Delta。
func PB3DeltaImage() PB3ImageType { return PB3ImageType{Variant: PB3ImageDelta} }

// PB3InterleavedImage 对应 ImageType::Interleaved。
func PB3InterleavedImage() PB3ImageType { return PB3ImageType{Variant: PB3ImageInterleaved} }

// PB3OverlayImage 对应 ImageType::Overlay：kind 必须是 6/8，stem 是 1..31 字节
// 且不含 NUL、不以 ".pb3" 结尾的参考名主干。
func PB3OverlayImage(kind uint16, stem []byte, base *Image) PB3ImageType {
	return PB3ImageType{Variant: PB3ImageOverlay, Kind: kind, Stem: stem, Base: base}
}

// EncodePB3Image 对应 pb3/write.rs encode_image。
func EncodePB3Image(img *Image, imageType PB3ImageType, mode PBCompression) ([]byte, error) {
	if imageType.Variant == PB3ImageBlocked && mode == PBCompressionLiterals {
		return EncodePB3(img, imageType.Depth)
	}
	if img == nil || img.W <= 0 || img.W > 0xffff {
		return nil, fmt.Errorf("PB3 width exceeds 16 bits")
	}
	if img.H <= 0 || img.H > 0xffff {
		return nil, fmt.Errorf("PB3 height exceeds 16 bits")
	}
	raw := make([]byte, 52)
	copy(raw[:4], "PB3B")
	var kind, bpp uint16
	switch imageType.Variant {
	case PB3ImageBlocked:
		depth := imageType.Depth
		if depth == EncodeDepthRgb24 && !pbOpaque(img.RGBA) {
			return nil, fmt.Errorf("24-bit PB3 requires opaque pixels")
		}
		allLanes := [4]int{2, 1, 0, 3}
		lanes := allLanes[:int(depth.BPP()/8)]
		flagPlanes := make([][]byte, 0, len(lanes))
		dataPlanes := make([][]byte, 0, len(lanes))
		for _, lane := range lanes {
			f, d := pbBlockedPlane(img, lane, 16, mode)
			flagPlanes = append(flagPlanes, f)
			dataPlanes = append(dataPlanes, d)
		}
		pbPut(raw, 8, 1)
		pbPut(raw, 24, 16)
		pbPut(raw, 44, 52)
		raw = append(raw, pbChunks(flagPlanes)...)
		at := len(raw)
		pbPut(raw, 48, at)
		raw = append(raw, pbChunks(dataPlanes)...)
		kind, bpp = 1, depth.BPP()
	case PB3ImageDelta:
		pbPut(raw, 12, 52)
		raw = append(raw, pbPlanes(img, false, mode)...)
		kind, bpp = 5, 32
	case PB3ImageInterleaved:
		pbPut(raw, 12, 52)
		bgra := append([]byte(nil), img.RGBA...)
		for i := 0; i+3 < len(bgra); i += 4 {
			bgra[i], bgra[i+2] = bgra[i+2], bgra[i]
		}
		flags, data := mode.split(bgra)
		raw = append(raw, pbU32LE(0)...)
		raw = append(raw, pbU32LE(uint32(len(flags)))...)
		raw = append(raw, flags...)
		raw = append(raw, data...)
		kind, bpp = 7, 32
	case PB3ImageOverlay:
		kind = imageType.Kind
		stem := imageType.Stem
		lower := make([]byte, len(stem))
		for i, b := range stem {
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			lower[i] = b
		}
		if (kind != 6 && kind != 8) || len(stem) == 0 || len(stem) > 31 ||
			bytes.IndexByte(stem, 0) >= 0 || bytes.HasSuffix(lower, []byte(".pb3")) {
			return nil, fmt.Errorf("expected type 6/8 and a 1..31-byte PB3 reference stem")
		}
		name := append(append([]byte(nil), stem...), '.', 'p', 'b', '3')
		if _, err := pbLookupKey(name); err != nil {
			return nil, err
		}
		patch, err := pbPatch(imageType.Base, img, false)
		if err != nil {
			return nil, err
		}
		flags, data := mode.split(patch)
		pbPut(raw, 12, 52)
		pbPut(raw, 24, len(patch))
		pbPut(raw, 44, len(flags))
		pbPut(raw, 48, len(data))
		for i := 0; i < 32; i++ {
			var b byte
			if i < len(stem) {
				b = stem[i]
			}
			raw = append(raw, b^pb3NameKey[i%16])
		}
		raw = append(raw, flags...)
		raw = append(raw, data...)
		bpp = 32
	default:
		return nil, fmt.Errorf("unsupported PB3 image type")
	}
	for i, v := range [4]uint16{kind, uint16(img.W), uint16(img.H), bpp} {
		binary.LittleEndian.PutUint16(raw[28+2*i:], v)
	}
	size := len(raw) + 47
	if size > cmvsMaxPayload {
		return nil, fmt.Errorf("encoded PB3 exceeds allocation limit")
	}
	pbPut(raw, 4, size)
	raw = append(raw, make([]byte, size-len(raw))...)
	return raw, nil
}
