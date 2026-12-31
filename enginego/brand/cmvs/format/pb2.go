package format

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// 本文件对应 Rust cmvs-core 的 format/pb2.rs（PB2A 解码）与 format/pb2/write.rs
// （PB2A 静态图与 type-5/6 集合编码）。
//
// 解码入口保留 DecodePB2；另补 DecodePB2Frame / DecodePB2Part / PB2PartNames /
// DecodePB2PartIndex（Rust decode_frame / decode_part_with / part_names /
// decode_part_index）。写方向依赖 pb_write.go 的 pbTiles / pbBlockedPlane /
// pbChunks / pbPlanes / pbPatch / pbPut。

const pb2HeaderSize = 32    // pb2.rs:23 HEADER_SIZE
const pb2KeyTailOffset = 31 // pb2.rs:24 KEY_TAIL_OFFSET

type pb2Header struct {
	payloadSize              uint32
	count                    uint32
	diffOffset               uint32
	kind, width, height, bpp int
	flagsOffset, dataOffset  uint32
}

// plain_header：key 为尾部 u16，8..32 先与 key 异或（u16 小端）再逐字节减 tail[4+i]（与 Rust/build 一致）。
func pb2PlainHeader(raw []byte) ([32]byte, error) {
	var header [32]byte
	if len(raw) < 64 || len(raw) > cmvsMaxPayload || string(raw[:4]) != "PB2A" {
		return header, fmt.Errorf("expected bounded PB2A header and key data")
	}
	key, err := cmvsU16At(raw, len(raw)-3)
	if err != nil {
		return header, err
	}
	tail := raw[len(raw)-pb2KeyTailOffset:]
	copy(header[:], raw[:32])
	for i := 8; i+1 < 32; i += 2 {
		v := binary.LittleEndian.Uint16(header[i:]) ^ key
		binary.LittleEndian.PutUint16(header[i:], v)
	}
	for i := 8; i < 32; i++ {
		header[i] -= tail[4+(i-8)]
	}
	return header, nil
}

func pb2ParseHeader(raw []byte) (*pb2Header, error) {
	header, err := pb2PlainHeader(raw)
	if err != nil {
		return nil, err
	}
	h := &pb2Header{}
	if h.payloadSize, err = cmvsU32At(header[:], 4); err != nil {
		return nil, err
	}
	if h.count, err = cmvsU32At(header[:], 8); err != nil {
		return nil, err
	}
	if h.diffOffset, err = cmvsU32At(header[:], 12); err != nil {
		return nil, err
	}
	mk := func(at int) (int, error) { v, e := cmvsU16At(header[:], at); return int(v), e }
	if h.kind, err = mk(16); err != nil {
		return nil, err
	}
	if h.width, err = mk(18); err != nil {
		return nil, err
	}
	if h.height, err = mk(20); err != nil {
		return nil, err
	}
	if h.bpp, err = mk(22); err != nil {
		return nil, err
	}
	if h.flagsOffset, err = cmvsU32At(header[:], 24); err != nil {
		return nil, err
	}
	if h.dataOffset, err = cmvsU32At(header[:], 28); err != nil {
		return nil, err
	}
	// 与 Rust Header::parse 一致：只查宽高非零与 4 字节/像素的总量上限
	// （不套用其它解码器的 cmvsMaxDim 单边限制）。
	size := uint64(h.width) * uint64(h.height) * 4
	if h.width == 0 || h.height == 0 || size > uint64(cmvsMaxPayload) {
		return nil, fmt.Errorf("PB2 dimensions exceed research bounds")
	}
	return h, nil
}

func pb2Chunks(raw []byte, base uint32, count int) ([]cmvsRange, error) {
	b := int(base)
	if b < pb2HeaderSize || b > len(raw) || count*4 > len(raw)-b {
		return nil, fmt.Errorf("PB2 channel table outside file")
	}
	at := b + count*4
	ranges := make([]cmvsRange, 0, count)
	for i := 0; i < count; i++ {
		nv, err := cmvsU32At(raw, b+i*4)
		if err != nil {
			return nil, err
		}
		end := at + int(nv)
		if end < at || end > len(raw) {
			return nil, fmt.Errorf("PB2 channel data outside file")
		}
		ranges = append(ranges, cmvsRange{at, end})
		at = end
	}
	return ranges, nil
}

func pb2SliceFrom(raw []byte, off uint32) ([]byte, error) {
	if uint64(off) > uint64(len(raw)) {
		return nil, fmt.Errorf("PB2 offset out of bounds")
	}
	return raw[int(off):], nil
}

// type1：单 LZSS 流顺序填 8x8 tile 平面，通道序 B,G,R[,A] -> lane 2,1,0,3；alpha 预填 255。
func pb2DecodeSwizzled(raw []byte, h *pb2Header) (*Image, error) {
	if h.bpp != 24 && h.bpp != 32 {
		return nil, fmt.Errorf("invalid PB2 type-1 bit depth")
	}
	channels := h.bpp / 8
	width, height := h.width, h.height
	expected := width * height * channels
	flags, err := pb2SliceFrom(raw, h.flagsOffset)
	if err != nil {
		return nil, fmt.Errorf("invalid PB2 type-1 flag offset")
	}
	data, err := pb2SliceFrom(raw, h.dataOffset)
	if err != nil {
		return nil, fmt.Errorf("invalid PB2 type-1 data offset")
	}
	unpacked, _, _, err := cmvsLZSSPrefix(flags, data, expected)
	if err != nil {
		return nil, err
	}
	pixels := make([]byte, width*height*4)
	for i := range pixels {
		pixels[i] = 255
	}
	at := 0
	for channel := 0; channel < channels; channel++ {
		lane := []int{2, 1, 0, 3}[channel]
		for y := 0; y < height; y += 8 {
			th := height - y
			if th > 8 {
				th = 8
			}
			for x := 0; x < width; x += 8 {
				tw := width - x
				if tw > 8 {
					tw = 8
				}
				for dy := 0; dy < th; dy++ {
					row := (y+dy)*width + x
					for dx := 0; dx < tw; dx++ {
						pixels[(row+dx)*4+lane] = unpacked[at]
						at++
					}
				}
			}
		}
	}
	return &Image{W: width, H: height, RGBA: pixels}, nil
}

// type2：每通道 8x8 solid 掩码 + LZSS 字面量残差（block 固定 8，与 PB3 type1 的 block 字段不同）。
func pb2DecodeBlocked(raw []byte, h *pb2Header) (*Image, error) {
	if h.bpp != 24 && h.bpp != 32 {
		return nil, fmt.Errorf("invalid PB2 type-2 bit depth")
	}
	channels := h.bpp / 8
	width, height := h.width, h.height
	count := width * height
	flags, err := pb2Chunks(raw, h.flagsOffset, channels)
	if err != nil {
		return nil, err
	}
	datas, err := pb2Chunks(raw, h.dataOffset, channels)
	if err != nil {
		return nil, err
	}
	tiles := cmvsCeilDiv(width, 8) * cmvsCeilDiv(height, 8)
	planes := make([][]byte, channels)
	for ch := 0; ch < channels; ch++ {
		f := raw[flags[ch].start:flags[ch].end]
		d := raw[datas[ch].start:datas[ch].end]
		maskBytesV, err := cmvsU32At(f, 0)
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
		maskBytes, solidBytes, literalCount := int(maskBytesV), int(solidBytesV), int(literalCountV)
		solidAt := 12 + maskBytes
		lzssAt := solidAt + solidBytes
		if maskBytes != cmvsCeilDiv(tiles, 8) || lzssAt > len(f) || literalCount > count {
			return nil, fmt.Errorf("PB2 block metadata exceeds bounds")
		}
		literals, _, _, err := cmvsLZSSPrefix(f[lzssAt:], d, literalCount)
		if err != nil {
			return nil, err
		}
		plane := make([]byte, count)
		literal, solid, tile := 0, 0, 0
		for y := 0; y < height; y += 8 {
			rows := y + 8
			if rows > height {
				rows = height
			}
			for x := 0; x < width; x += 8 {
				isSolid := f[12+tile/8]&(128>>uint(tile%8)) != 0
				tile++
				var constant byte
				if isSolid {
					if solid >= solidBytes {
						return nil, fmt.Errorf("PB2 solid block values exhausted")
					}
					constant = f[solidAt+solid]
					solid++
				}
				cols := width - x
				if cols > 8 {
					cols = 8
				}
				for yy := y; yy < rows; yy++ {
					row := plane[yy*width+x : yy*width+x+cols]
					if isSolid {
						for i := range row {
							row[i] = constant
						}
					} else {
						if literal+cols > len(literals) {
							return nil, fmt.Errorf("PB2 literal pixels exhausted")
						}
						copy(row, literals[literal:literal+cols])
						literal += cols
					}
				}
			}
		}
		if solid != solidBytes || literal != literalCount {
			return nil, fmt.Errorf("unused PB2 block values")
		}
		planes[ch] = plane
	}
	return &Image{W: width, H: height, RGBA: cmvsInterleavePlanes(planes, count)}, nil
}

// type3/4：偏移 32 起的 JBP1 主体；32bpp 时 flags_offset 处是 RLE alpha 流。
func pb2DecodeJBP1(raw []byte, h *pb2Header) (*Image, error) {
	if h.bpp != 24 && h.bpp != 32 {
		return nil, fmt.Errorf("invalid PB2 JBP1 bit depth")
	}
	img, err := decodeJBP1Internal(raw[pb2HeaderSize:])
	if err != nil {
		return nil, err
	}
	if img.W != h.width || img.H != h.height {
		return nil, fmt.Errorf("JBP1 size differs from PB2 header")
	}
	if h.bpp == 32 {
		stream, err := pb2SliceFrom(raw, h.flagsOffset)
		if err != nil {
			return nil, fmt.Errorf("truncated PB2 JBP1 alpha runs")
		}
		if err := cmvsApplyJBP1Alpha(stream, img.RGBA, h.width, h.height); err != nil {
			return nil, err
		}
	}
	return img, nil
}

// decodeXORBase：4 平面 LZSS 后逐像素 XOR 链 a=P3, r=P2^a, g=P1^r, b=P0^g（平面序 B,G,R,A 的异或编码）。
func pb2DecodeXORBase(raw []byte, tableAt, streamBase, width, height int) ([]byte, error) {
	count := width * height
	if tableAt < 0 || tableAt+32 > len(raw) {
		return nil, fmt.Errorf("truncated PB2 XOR plane table")
	}
	table := raw[tableAt : tableAt+32]
	planes := make([][]byte, 4)
	for plane := 0; plane < 4; plane++ {
		fOffV, err := cmvsU32At(table, plane*8)
		if err != nil {
			return nil, err
		}
		dOffV, err := cmvsU32At(table, plane*8+4)
		if err != nil {
			return nil, err
		}
		fAt := streamBase + int(fOffV)
		dAt := streamBase + int(dOffV)
		if fAt < streamBase || dAt < streamBase || fAt > len(raw) || dAt > len(raw) {
			return nil, fmt.Errorf("invalid PB2 plane offset")
		}
		values, _, _, err := cmvsLZSSPrefix(raw[fAt:], raw[dAt:], count)
		if err != nil {
			return nil, err
		}
		planes[plane] = values
	}
	rgba := make([]byte, count*4)
	for i := 0; i < count; i++ {
		a := planes[3][i]
		r := planes[2][i] ^ a
		g := planes[1][i] ^ r
		b := planes[0][i] ^ g
		rgba[i*4], rgba[i*4+1], rgba[i*4+2], rgba[i*4+3] = r, g, b, a
	}
	return rgba, nil
}

// decodeFrame：type5 基帧 + 可选 8x8 BGR 差分补丁；frame 必须在 0..count-1。
func pb2DecodeFrame(raw []byte, h *pb2Header, frame int) (*Image, error) {
	if frame < 0 || frame >= int(h.count) {
		return nil, fmt.Errorf("PB2 type-5 frame index out of range")
	}
	width, height := h.width, h.height
	rgba, err := pb2DecodeXORBase(raw, pb2HeaderSize, 64, width, height)
	if err != nil {
		return nil, err
	}
	if frame > 0 {
		pos := int(h.diffOffset)
		if pos < 64 || pos >= len(raw) {
			return nil, fmt.Errorf("PB2 type-5 diff offset out of bounds")
		}
		for f := 1; f < frame; f++ {
			chunkSizeV, err := cmvsU32At(raw, pos)
			if err != nil {
				return nil, err
			}
			if chunkSizeV < 16 {
				return nil, fmt.Errorf("invalid PB2 type-5 chunk size")
			}
			pos += int(chunkSizeV)
			if pos < 0 {
				return nil, fmt.Errorf("PB2 type-5 chunk offset overflow")
			}
			if pos >= len(raw) {
				return nil, fmt.Errorf("PB2 type-5 chunk out of bounds")
			}
		}
		chunk := raw[pos:]
		flagsLenV, err := cmvsU32At(chunk, 4)
		if err != nil {
			return nil, err
		}
		unpackedLenV, err := cmvsU32At(chunk, 12)
		if err != nil {
			return nil, err
		}
		flagsLen, unpackedLen := int(flagsLenV), int(unpackedLenV)
		bw, bh := width/8, height/8
		maxPatch := 8 + cmvsCeilDiv(bw*bh, 8) + bw*bh*64*3
		if unpackedLen > maxPatch || unpackedLen > cmvsMaxPayload {
			return nil, fmt.Errorf("PB2 type-5 diff exceeds bounds")
		}
		if len(chunk) < 16 || 16+flagsLen > len(chunk) {
			return nil, fmt.Errorf("truncated PB2 type-5 diff header")
		}
		patch, _, _, err := cmvsLZSSPrefix(chunk[16:], chunk[16+flagsLen:], unpackedLen)
		if err != nil {
			return nil, err
		}
		maskBytesV, err := cmvsU32At(patch, 0)
		if err != nil {
			return nil, err
		}
		maskBytes := int(maskBytesV)
		if maskBytes > len(patch)-minInt(len(patch), 8) {
			return nil, fmt.Errorf("invalid PB2 type-5 tile mask length")
		}
		at := 8 + maskBytes
		tile := 0
		for by := 0; by < bh; by++ {
			for bx := 0; bx < bw; bx++ {
				if 8+tile/8 >= len(patch) {
					return nil, fmt.Errorf("truncated PB2 type-5 tile mask")
				}
				if patch[8+tile/8]&(128>>uint(tile%8)) == 0 {
					for dy := 0; dy < 8; dy++ {
						if at+24 > len(patch) {
							return nil, fmt.Errorf("truncated PB2 type-5 pixels")
						}
						bgr := patch[at : at+24]
						to := ((by*8+dy)*width + bx*8) * 4
						for k := 0; k < 8; k++ {
							rgba[to+k*4], rgba[to+k*4+1], rgba[to+k*4+2], rgba[to+k*4+3] = bgr[k*3+2], bgr[k*3+1], bgr[k*3], 255
						}
						at += 24
					}
				}
				tile++
			}
		}
	}
	return &Image{W: width, H: height, RGBA: rgba}, nil
}

// readPartChunk：chunk=u32 长度 + NUL 结尾名（<128）+ 4 对齐填充，随后 16 字节载荷头。
// 返回 chunk 长度、名字（指向 raw）与载荷起点。
func pb2ReadPartChunk(raw []byte, pos int) (chunkSize int, name []byte, payloadAt int, err error) {
	chunkSizeV, err := cmvsU32At(raw, pos)
	if err != nil {
		return 0, nil, 0, err
	}
	chunkSize = int(chunkSizeV)
	end := pos + chunkSize
	if end < pos || end > len(raw) {
		return 0, nil, 0, fmt.Errorf("PB2 type-6 chunk exceeds file")
	}
	if pos+4 > end {
		return 0, nil, 0, fmt.Errorf("truncated PB2 type-6 chunk name")
	}
	region := raw[pos+4 : end]
	nul := bytes.IndexByte(region, 0)
	if nul < 0 || nul >= 128 {
		return 0, nil, 0, fmt.Errorf("unterminated PB2 type-6 chunk name")
	}
	aligned := (nul + 4) &^ 3
	payloadAt = pos + 4 + aligned
	if payloadAt+16 > end {
		return 0, nil, 0, fmt.Errorf("truncated PB2 type-6 chunk payload header")
	}
	return chunkSize, region[:nul], payloadAt, nil
}

// pb2EqualIgnoringASCIICase 对应 Rust vm::text::equal_ignoring_ascii_case 的
// Shift-JIS 路径：首串遇 SJIS 首字节（0x81..0x9f / 0xe0..0xfc）时整对逐字节精确
// 比较，其它字节按 ASCII 大小写不敏感；第二串必须在同样位置以 NUL 结束。
// 尾部孤立首字节会越过首串终止符，原实现不建模这种情况，Rust 选择报错，这里一致。
func pb2EqualIgnoringASCIICase(first, second []byte) (bool, error) {
	at := func(text []byte, i int) byte {
		if i < len(text) {
			return text[i]
		}
		return 0
	}
	i := 0
	for at(first, i) != 0 {
		b := at(first, i)
		if (b >= 0x81 && b <= 0x9f) || (b >= 0xe0 && b <= 0xfc) {
			for j := i; j < i+2; j++ {
				if at(first, j) != at(second, j) {
					return false, nil
				}
				if j > i && at(first, j) == 0 {
					return false, fmt.Errorf("string comparison steps past a trailing lead byte")
				}
			}
			i += 2
		} else {
			if !asciiEqualFold(b, at(second, i)) {
				return false, nil
			}
			i++
		}
	}
	return at(second, i) == 0, nil
}

// asciiEqualFold 等同 Rust u8::eq_ignore_ascii_case：只折叠 ASCII 字母。
func asciiEqualFold(a, b byte) bool {
	if a >= 'a' && a <= 'z' {
		a -= 'a' - 'A'
	}
	if b >= 'a' && b <= 'z' {
		b -= 'a' - 'A'
	}
	return a == b
}

// pb2DecodeMultipart 对应 Rust decode_multipart：chunk0 是 XOR 基图，
// 后续 chunk 在基图上做 8x8 BGRA tile 替换。part 为 nil 表示不按名查找；
// hasIndex 时按 chunk 序号查找（part 被忽略）。
func pb2DecodeMultipart(raw []byte, h *pb2Header, part []byte, index int, hasIndex bool) (*Image, error) {
	if h.count == 0 {
		return nil, fmt.Errorf("PB2 type-6 archive has zero chunks")
	}
	width, height := h.width, h.height
	chunk0Size, baseName, payloadAt, err := pb2ReadPartChunk(raw, pb2HeaderSize)
	if err != nil {
		return nil, err
	}
	rgba, err := pb2DecodeXORBase(raw, payloadAt, payloadAt+32, width, height)
	if err != nil {
		return nil, err
	}
	matches := func(i int, name []byte) (bool, error) {
		if hasIndex {
			return i == index, nil
		}
		if part == nil {
			return i == 0, nil
		}
		if len(part) == 0 {
			return false, fmt.Errorf("PB2 type-6 part name is empty")
		}
		equal, err := pb2EqualIgnoringASCIICase(name, part)
		if err != nil {
			return false, fmt.Errorf("invalid Shift-JIS sequence in PB2 part name")
		}
		return equal, nil
	}
	if ok, err := matches(0, baseName); err != nil {
		return nil, err
	} else if ok {
		return &Image{W: width, H: height, RGBA: rgba}, nil
	}

	pos := pb2HeaderSize + chunk0Size
	if pos < pb2HeaderSize {
		return nil, fmt.Errorf("PB2 type-6 chunk offset overflow")
	}
	for i := 1; i < int(h.count); i++ {
		chunkSize, name, subAt, err := pb2ReadPartChunk(raw, pos)
		if err != nil {
			return nil, err
		}
		ok, err := matches(i, name)
		if err != nil {
			return nil, err
		}
		if ok {
			flagsOffV, err := cmvsU32At(raw, subAt)
			if err != nil {
				return nil, err
			}
			unpackedLenV, err := cmvsU32At(raw, subAt+8)
			if err != nil {
				return nil, err
			}
			tiles := cmvsCeilDiv(width, 8) * cmvsCeilDiv(height, 8)
			maxPatch := 8 + cmvsCeilDiv(tiles, 8) + width*height*4
			if int(unpackedLenV) > maxPatch || unpackedLenV > uint32(cmvsMaxPayload) {
				return nil, fmt.Errorf("PB2 type-6 patch exceeds image byte bound")
			}
			flagsAt := subAt + 16
			dataAt := flagsAt + int(flagsOffV)
			if flagsAt < subAt || dataAt < flagsAt {
				return nil, fmt.Errorf("PB2 type-6 sub-header overflow")
			}
			if flagsAt > len(raw) {
				return nil, fmt.Errorf("truncated PB2 type-6 patch flags")
			}
			if dataAt > len(raw) {
				return nil, fmt.Errorf("truncated PB2 type-6 patch data")
			}
			patch, _, _, err := cmvsLZSSPrefix(raw[flagsAt:], raw[dataAt:], int(unpackedLenV))
			if err != nil {
				return nil, err
			}
			maskBytesV, err := cmvsU32At(patch, 0)
			if err != nil {
				return nil, err
			}
			maskBytes := int(maskBytesV)
			if maskBytes != cmvsCeilDiv(tiles, 8) || maskBytes > len(patch)-minInt(len(patch), 8) {
				return nil, fmt.Errorf("invalid PB2 type-6 tile mask length")
			}
			at := 8 + maskBytes
			tile := 0
			for y := 0; y < height; y += 8 {
				rows := y + 8
				if rows > height {
					rows = height
				}
				for x := 0; x < width; x += 8 {
					if patch[8+tile/8]&(128>>uint(tile%8)) == 0 {
						cols := width - x
						if cols > 8 {
							cols = 8
						}
						for yy := y; yy < rows; yy++ {
							if at+cols*4 > len(patch) {
								return nil, fmt.Errorf("truncated PB2 type-6 replacement pixels")
							}
							bgra := patch[at : at+cols*4]
							to := (yy*width + x) * 4
							for k := 0; k < cols; k++ {
								rgba[to+k*4] = bgra[k*4+2]
								rgba[to+k*4+1] = bgra[k*4+1]
								rgba[to+k*4+2] = bgra[k*4]
								rgba[to+k*4+3] = bgra[k*4+3]
							}
							at += cols * 4
						}
					}
					tile++
				}
			}
			if at != len(patch) {
				return nil, fmt.Errorf("unused PB2 type-6 replacement pixels")
			}
			return &Image{W: width, H: height, RGBA: rgba}, nil
		}
		pos += chunkSize
		if pos < pb2HeaderSize {
			return nil, fmt.Errorf("PB2 type-6 chunk offset overflow")
		}
	}
	return nil, fmt.Errorf("PB2 type-6 part name not found")
}

// DecodePB2 解 PB2A：type1 抖动平面/type2 块/type3-4 JBP1/type5 取帧0/type6 取 chunk0 基图。
func DecodePB2(data []byte) (*Image, error) {
	return pb2DecodePart(data, nil)
}

// DecodePB2Part 对应 Rust decode_part_with：part 为 nil 时取 type-6 的 chunk 0，
// 非 nil（含空切片）时按 Shift-JIS 感知的 ASCII 大小写折叠查找命名子图。
// 注意 Go nil 与空切片语义不同，调用方需保留这一区别。
func DecodePB2Part(data, part []byte) (*Image, error) {
	return pb2DecodePart(data, part)
}

func pb2DecodePart(raw, part []byte) (*Image, error) {
	h, err := pb2ParseHeader(raw)
	if err != nil {
		return nil, err
	}
	switch h.kind {
	case 1:
		return pb2DecodeSwizzled(raw, h)
	case 2:
		return pb2DecodeBlocked(raw, h)
	case 3, 4:
		return pb2DecodeJBP1(raw, h)
	case 5:
		return pb2DecodeFrame(raw, h, 0)
	case 6:
		return pb2DecodeMultipart(raw, h, part, 0, false)
	}
	return nil, fmt.Errorf("unsupported PB2 image codec")
}

// DecodePB2Frame 解 type-5 动画的指定帧（0 = 基帧，1..count-1 = 差分帧）。
func DecodePB2Frame(raw []byte, frame int) (*Image, error) {
	h, err := pb2ParseHeader(raw)
	if err != nil {
		return nil, err
	}
	if h.kind != 5 {
		return nil, fmt.Errorf("expected PB2 type-5 animation")
	}
	return pb2DecodeFrame(raw, h, frame)
}

// PB2PartNames 列出 type-6 归档中的全部 chunk 名（含被遮蔽/空名），文件序。
func PB2PartNames(raw []byte) ([][]byte, error) {
	h, err := pb2ParseHeader(raw)
	if err != nil {
		return nil, err
	}
	if h.kind != 6 {
		return [][]byte{}, nil
	}
	// 每个 part 至少需要长度字 + 对齐名 + 16 字节载荷头。
	const minChunkSize = 4 + 4 + 16
	if uint64(h.count) > uint64((len(raw)-pb2HeaderSize)/minChunkSize) {
		return nil, fmt.Errorf("PB2 type-6 chunk count exceeds file size")
	}
	names := make([][]byte, 0, h.count)
	pos := pb2HeaderSize
	for i := 0; i < int(h.count); i++ {
		chunkSize, name, _, err := pb2ReadPartChunk(raw, pos)
		if err != nil {
			return nil, err
		}
		names = append(names, append([]byte(nil), name...))
		pos += chunkSize
		if pos < pb2HeaderSize {
			return nil, fmt.Errorf("PB2 type-6 chunk offset overflow")
		}
	}
	return names, nil
}

// DecodePB2PartIndex 按 chunk 序号解码 type-6 子图（0 = 基图）。
func DecodePB2PartIndex(raw []byte, index int) (*Image, error) {
	h, err := pb2ParseHeader(raw)
	if err != nil {
		return nil, err
	}
	if h.kind != 6 || index < 0 || index >= int(h.count) {
		return nil, fmt.Errorf("invalid PB2 part index")
	}
	return pb2DecodeMultipart(raw, h, nil, index, true)
}

// --- pb2/write.rs：静态 PB2A 与 type-5/6 集合 ---

// PB2StaticType 对应 pb2/write.rs StaticType。
type PB2StaticType int

const (
	PB2Swizzled PB2StaticType = 1
	PB2Blocked  PB2StaticType = 2
)

// EncodePB2 对应 pb2/write.rs encode：静态图，LZSS 分流。
func EncodePB2(img *Image, kind PB2StaticType, depth EncodeDepth) ([]byte, error) {
	return EncodePB2Static(img, kind, depth, PBCompressionLZSS)
}

// EncodePB2Static 对应 pb2/write.rs encode_static。
func EncodePB2Static(img *Image, kind PB2StaticType, depth EncodeDepth, mode PBCompression) ([]byte, error) {
	if img == nil || img.W <= 0 || img.W > 0xffff {
		return nil, fmt.Errorf("PB2 width exceeds 16 bits")
	}
	if img.H <= 0 || img.H > 0xffff {
		return nil, fmt.Errorf("PB2 height exceeds 16 bits")
	}
	if depth == EncodeDepthRgb24 && !pbOpaque(img.RGBA) {
		return nil, fmt.Errorf("24-bit PB2 requires opaque pixels")
	}
	allLanes := [4]int{2, 1, 0, 3}
	lanes := allLanes[:int(depth.BPP()/8)]
	var flags, data []byte
	switch kind {
	case PB2Swizzled:
		unpacked := make([]byte, 0, img.W*img.H*len(lanes))
		for _, lane := range lanes {
			pbTiles(img, lane, 8, func(tile []byte) {
				unpacked = append(unpacked, tile...)
			})
		}
		flags, data = mode.split(unpacked)
	case PB2Blocked:
		flagPlanes := make([][]byte, 0, len(lanes))
		dataPlanes := make([][]byte, 0, len(lanes))
		for _, lane := range lanes {
			f, d := pbBlockedPlane(img, lane, 8, mode)
			flagPlanes = append(flagPlanes, f)
			dataPlanes = append(dataPlanes, d)
		}
		flags = pbChunks(flagPlanes)
		data = pbChunks(dataPlanes)
	default:
		return nil, fmt.Errorf("unsupported PB2 static type")
	}
	dataStart := pb2HeaderSize + len(flags)
	// 尾部 31 字节全 0，使头部变换成为恒等。
	size := dataStart + len(data) + pb2KeyTailOffset
	if size > cmvsMaxPayload {
		return nil, fmt.Errorf("encoded PB2 exceeds allocation limit")
	}
	raw := make([]byte, 0, size)
	raw = append(raw, 'P', 'B', '2', 'A')
	raw = append(raw, pbU32LE(uint32(size))...)
	raw = append(raw, pbU32LE(1)...)
	raw = append(raw, pbU32LE(0)...)
	for _, field := range [4]uint16{uint16(kind), uint16(img.W), uint16(img.H), depth.BPP()} {
		raw = append(raw, byte(field), byte(field>>8))
	}
	raw = append(raw, pbU32LE(pb2HeaderSize)...)
	raw = append(raw, pbU32LE(uint32(dataStart))...)
	raw = append(raw, flags...)
	raw = append(raw, data...)
	raw = append(raw, make([]byte, size-len(raw))...)
	return raw, nil
}

// PB2CollectionWriter 对应 pb2/write.rs CollectionWriter：逐帧/逐部件构建
// type-5 动画或 type-6 部件集合。
type PB2CollectionWriter struct {
	base  *Image
	bytes []byte
	named bool
	mode  PBCompression
	count uint32
}

// pb2PartChunk 对应 pb2/write.rs part_chunk：u32 总长 + NUL 结尾名 + 4 对齐填充 + 载荷。
func pb2PartChunk(name, payload []byte) ([]byte, error) {
	if len(name) >= 128 || bytes.IndexByte(name, 0) >= 0 {
		return nil, fmt.Errorf("invalid PB2 part name")
	}
	start := 4 + (len(name)+4)/4*4
	out := make([]byte, start, start+len(payload))
	pbPut(out, 0, start+len(payload))
	copy(out[4:], name)
	out = append(out, payload...)
	return out, nil
}

// NewPB2CollectionWriter 对应 CollectionWriter::new。name 为 nil 时是 type-5
// 动画；非 nil（含空名）时是 type-6 命名部件集合。bpp 写入头部 22 偏移。
func NewPB2CollectionWriter(base *Image, name []byte, bpp uint16, mode PBCompression) (*PB2CollectionWriter, error) {
	if base == nil || base.W <= 0 || base.W > 0xffff {
		return nil, fmt.Errorf("PB2 width exceeds 16 bits")
	}
	if base.H <= 0 || base.H > 0xffff {
		return nil, fmt.Errorf("PB2 height exceeds 16 bits")
	}
	bytesOut := make([]byte, 32)
	copy(bytesOut[:4], "PB2A")
	xor := pbPlanes(base, true, mode)
	if name != nil {
		chunk, err := pb2PartChunk(name, xor)
		if err != nil {
			return nil, err
		}
		bytesOut = append(bytesOut, chunk...)
		pbPut(bytesOut, 12, 32)
	} else {
		bytesOut = append(bytesOut, xor...)
		pbPut(bytesOut, 12, len(bytesOut))
	}
	if len(bytesOut)+pb2KeyTailOffset > cmvsMaxPayload {
		return nil, fmt.Errorf("PB2 collection exceeds allocation limit")
	}
	kind := uint16(5)
	if name != nil {
		kind = 6
	}
	for i, v := range [4]uint16{kind, uint16(base.W), uint16(base.H), bpp} {
		binary.LittleEndian.PutUint16(bytesOut[16+2*i:], v)
	}
	return &PB2CollectionWriter{base: base, bytes: bytesOut, named: name != nil, mode: mode, count: 1}, nil
}

// Push 追加一帧（type-5）或一个命名部件（type-6）；name 的 nil 语义与构造器一致。
func (c *PB2CollectionWriter) Push(img *Image, name []byte) error {
	if c.named != (name != nil) {
		return fmt.Errorf("PB2 frame/part type mismatch")
	}
	patch, err := pbPatch(c.base, img, !c.named)
	if err != nil {
		return err
	}
	flags, data := c.mode.split(patch)
	size := 16 + len(flags) + len(data)
	var words [4]int
	if c.named {
		words = [4]int{len(flags), len(data), len(patch), 0}
	} else {
		words = [4]int{size, len(flags), len(data), len(patch)}
	}
	payload := make([]byte, 0, size+16)
	for _, v := range words {
		payload = append(payload, pbU32LE(uint32(v))...)
	}
	payload = append(payload, flags...)
	payload = append(payload, data...)
	if name != nil {
		payload, err = pb2PartChunk(name, payload)
		if err != nil {
			return err
		}
	}
	if len(c.bytes)+len(payload)+pb2KeyTailOffset > cmvsMaxPayload {
		return fmt.Errorf("PB2 collection exceeds allocation limit")
	}
	c.bytes = append(c.bytes, payload...)
	c.count++
	return nil
}

// Finish 回填总长/chunk 数并补齐尾部 31 字节。
func (c *PB2CollectionWriter) Finish() []byte {
	size := len(c.bytes) + pb2KeyTailOffset
	pbPut(c.bytes, 4, size)
	pbPut(c.bytes, 8, int(c.count))
	c.bytes = append(c.bytes, make([]byte, size-len(c.bytes))...)
	return c.bytes
}
