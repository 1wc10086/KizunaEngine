package format

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
)

// G00 图形容器（crates/siglus_assets/src/g00.rs 的 Go 版）。
//
// G00 是 Siglus 的主图像格式，按 type 字段分四种布局：
//
//	Type0  单切块，整块 LZSS32 压缩的 32bpp 像素
//	Type1  单切块，LZSS 压缩的调色板 + 索引
//	Type2  多切块（立绘分层），头部带 cut 表，剩余部分 LZSS 解压后按表切片
//	Type3  单切块，XOR 混淆后的 JPEG
//
// 四种最终都归约成"若干 chip + 一个 cut 的几何信息"。原引擎的立绘由多个
// chip 按 (x, y) 拼回整张图，所以 Go 侧的结构必须保留 chip 而不是提前合成：
// center/disp 这些几何量在渲染阶段决定立绘锚点和命中框。
//
// 图像解码（JPEG 部分）交给 image/jpeg；PNG/BMP/DDS 由上层按扩展名走
// golang.org/x/image，不在这个文件里。

type G00Type uint8

const (
	G00Type0 G00Type = 0
	G00Type1 G00Type = 1
	G00Type2 G00Type = 2
	G00Type3 G00Type = 3
)

var (
	ErrG00Short     = errors.New("g00: unexpected EOF")
	ErrG00Unknown   = errors.New("g00: unknown type")
	ErrG00NoCuts    = errors.New("g00: type2 has no cuts")
	ErrG00BadSize   = errors.New("g00: invalid cut size")
	ErrG00Palette   = errors.New("g00: type1 palette out of range")
	ErrG00SizeMatch = errors.New("g00: size mismatch")
	ErrG00NotJpeg   = errors.New("g00: type3 XOR decode did not produce JPEG SOI")
)

// G00Cut 是一个切块的几何描述。
//
// DispH 系列的字段直接照抄原结构：disp_left/top/right/bottom 是"显示矩形"，
// 而 center_x/center_y 是旋转/缩放中心（立绘的脚底锚点）。两者都在
// 屏幕坐标系里，不能互相推导。
type G00Cut struct {
	Width      uint32
	Height     uint32
	CenterX    int32
	CenterY    int32
	DispLeft   int32
	DispTop    int32
	DispRight  int32
	DispBottom int32
	Chips      []G00Chip
}

// G00Chip 是一个分层图像块。Sprite=true 对应原结构的 type==1：这种 chip
// 参与立绘合成（多数是"表情差分"），false 的 chip 是底图。
type G00Chip struct {
	X, Y          uint32
	Width, Height uint32
	Sprite        bool
	// raw 是尚未解码的压缩数据；解码推迟到真正需要像素时（见 DecodeBGRA）。
	// 这是懒解码的关键：一个立绘的多个 chip 里，通常只有底图和当前表情
	// 会被绘制，其余差分解析时完全不必解压。
	codec G00ChipCodec
	data  []byte
}

type G00ChipCodec uint8

const (
	G00CodecLZSS32      G00ChipCodec = iota // type0
	G00CodecLZSSIndexed                     // type1
	G00CodecRawBGRA                         // type2 表里的原始 32bpp
	G00CodecJPEGXOR                         // type3
)

// G00 是解析后的容器。
type G00 struct {
	Type         G00Type
	Cuts         []G00Cut
	storageBytes int
}

// G00MaxChipPixels 限制单个 chip 的像素数：发行版里损坏的 G00 会把 width/
// height 写成巨大值，不设上限会在解码时分配几 GB。16384×16384 已经超过
// VisualArt's 任何全屏 CG。
const G00MaxChipPixels = 16384 * 16384

// g00Cursor 是带边界检查的顺序读取器。所有 take/skip 都必须先过 ensure：
// 输入来自不可信文件，越界读取必须变成 error 而不是 panic（panic 穿过
// cgo 边界会直接终止宿主进程）。
type g00Cursor struct {
	buf []byte
	pos int
}

func (c *g00Cursor) remaining() int { return len(c.buf) - c.pos }

func (c *g00Cursor) ensure(n int) error {
	if n < 0 || c.pos+n > len(c.buf) {
		return ErrG00Short
	}
	return nil
}

func (c *g00Cursor) take(n int) ([]byte, error) {
	if err := c.ensure(n); err != nil {
		return nil, err
	}
	out := c.buf[c.pos : c.pos+n]
	c.pos += n
	return out, nil
}

func (c *g00Cursor) skip(n int) error {
	if err := c.ensure(n); err != nil {
		return err
	}
	c.pos += n
	return nil
}

func (c *g00Cursor) u8() (uint8, error) {
	b, err := c.take(1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

func (c *g00Cursor) u16() (uint16, error) {
	b, err := c.take(2)
	if err != nil {
		return 0, err
	}
	return uint16(b[0]) | uint16(b[1])<<8, nil
}

func (c *g00Cursor) u32() (uint32, error) {
	b, err := c.take(4)
	if err != nil {
		return 0, err
	}
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24, nil
}

func (c *g00Cursor) i32() (int32, error) {
	v, err := c.u32()
	return int32(v), err
}

// G00Parse 解析一份完整的 .g00 文件。
func G00Parse(bytes []byte) (*G00, error) {
	cur := &g00Cursor{buf: bytes}
	t, err := cur.u8()
	if err != nil {
		return nil, err
	}
	if t > 3 {
		return nil, ErrG00Unknown
	}
	ty := G00Type(t)
	switch ty {
	case G00Type0, G00Type1, G00Type3:
		return parseG00Single(cur, ty)
	case G00Type2:
		return parseG00Type2(cur)
	default:
		return nil, ErrG00Unknown
	}
}

// parseG00Single 处理 type0/1/3：头部 5 字节 + 单块数据。
//
// 布局：[u8 type][u16 w][u16 h][payload]。payload 的编码由 type 决定。
func parseG00Single(cur *g00Cursor, ty G00Type) (*G00, error) {
	w16, err := cur.u16()
	if err != nil {
		return nil, err
	}
	h16, err := cur.u16()
	if err != nil {
		return nil, err
	}
	rest, err := cur.take(cur.remaining())
	if err != nil {
		return nil, err
	}
	codec := G00CodecLZSS32
	switch ty {
	case G00Type1:
		codec = G00CodecLZSSIndexed
	case G00Type3:
		codec = G00CodecJPEGXOR
	}
	w, h := uint32(w16), uint32(h16)
	if w == 0 || h == 0 || uint64(w)*uint64(h) > G00MaxChipPixels {
		return nil, ErrG00BadSize
	}
	chip := G00Chip{X: 0, Y: 0, Width: w, Height: h, Sprite: false, codec: codec, data: rest}
	return &G00{Type: ty, storageBytes: len(rest), Cuts: []G00Cut{{
		Width: w, Height: h,
		CenterX: 0, CenterY: 0,
		DispLeft: 0, DispTop: 0,
		DispRight: int32(w), DispBottom: int32(h),
		Chips: []G00Chip{chip},
	}}}, nil
}

// Type 2 stores PATNO slots in the outer table. The inner table may omit
// slots or use a negative length for a linked cut; a link retains its index.
func parseG00Type2(cur *g00Cursor) (*G00, error) {
	if err := cur.skip(4); err != nil {
		return nil, err
	}
	cutCnt, err := cur.i32()
	if err != nil {
		return nil, err
	}
	if cutCnt == 0 {
		return nil, ErrG00NoCuts
	}
	if cutCnt < 0 || int64(cutCnt)*24 > int64(cur.remaining()) {
		return nil, ErrG00BadSize
	}
	if err := cur.skip(int(cutCnt) * 24); err != nil {
		return nil, err
	}
	compressed, err := cur.take(cur.remaining())
	if err != nil {
		return nil, err
	}
	size, err := g00DecodedSize(compressed, g00AlbumByteLimit, 17)
	if err != nil {
		return nil, err
	}
	var dec Decoder
	plain, err := dec.unpackBytes(compressed, size, false)
	if err != nil {
		return nil, fmt.Errorf("g00: type2 lzss: %w", err)
	}
	dcur := &g00Cursor{buf: plain}
	tableCnt, err := dcur.u32()
	if err != nil {
		return nil, err
	}
	if uint64(tableCnt)*8 > uint64(dcur.remaining()) {
		return nil, ErrG00BadSize
	}
	cuts := make([]G00Cut, cutCnt)
	linked := make(map[uint32]int)
	for i := 0; i < min(int(tableCnt), len(cuts)); i++ {
		offset, _ := dcur.u32()
		length, _ := dcur.i32()
		if offset == 0 || length == 0 || uint64(offset) >= uint64(len(plain)) {
			continue
		}
		if prev, ok := linked[offset]; ok {
			cuts[i] = cuts[prev]
			continue
		}
		// In C_g00_cut::set_data, size marks whether a cut exists; the cut
		// and chip headers delimit the data even when the table length is
		// stale. The cursor still bounds every read by the decoded album.
		cut, err := parseG00Type2Cut(plain[offset:])
		if err != nil {
			return nil, fmt.Errorf("g00: cut %d: %w", i, err)
		}
		linked[offset] = i
		cuts[i] = cut
	}
	return &G00{Type: G00Type2, Cuts: cuts, storageBytes: len(plain)}, nil
}

// Both G00 LZSS variants stop when the declared output is filled. Bound
// allocation by the format limit and the largest possible token expansion.
const g00AlbumByteLimit = 128 << 20

func g00DecodedSize(src []byte, limit, expansion int) (int, error) {
	size, err := LZSSDecompressedSize(src)
	if err != nil {
		return 0, err
	}
	if size <= 0 || size > limit || int64(size) > int64(len(src)-8)*int64(expansion) {
		return 0, ErrG00BadSize
	}
	return size, nil
}

// parseG00Type2Cut 解析单个切块。
//
// 结构（MSVC 默认 32 位对齐，共 116 字节头）：
//
//	u8  type
//	u8  pad
//	u16 chip_cnt
//	i32 x, y, disp_xl, disp_yl, xc, yc, cut_xl, cut_yl
//	i32 keep[20]
//
// 随后是 chip_cnt 个 chip，每个 92 字节头 + 原始 BGRA 像素：
//
//	u16 x, u16 y, u8 type, u8 pad, u16 xl, u16 yl, u16 pad2, i32 keep[20]
func parseG00Type2Cut(data []byte) (G00Cut, error) {
	var cut G00Cut
	cur := &g00Cursor{buf: data}
	if _, err := cur.u8(); err != nil {
		return cut, err
	}
	if err := cur.skip(1); err != nil {
		return cut, err
	}
	chipCnt, err := cur.u16()
	if err != nil {
		return cut, err
	}
	x, err := cur.i32()
	if err != nil {
		return cut, err
	}
	y, err := cur.i32()
	if err != nil {
		return cut, err
	}
	dispXl, err := cur.i32()
	if err != nil {
		return cut, err
	}
	dispYl, err := cur.i32()
	if err != nil {
		return cut, err
	}
	xc, err := cur.i32()
	if err != nil {
		return cut, err
	}
	yc, err := cur.i32()
	if err != nil {
		return cut, err
	}
	cutXl, err := cur.i32()
	if err != nil {
		return cut, err
	}
	cutYl, err := cur.i32()
	if err != nil {
		return cut, err
	}
	if err := cur.skip(20 * 4); err != nil {
		return cut, err
	}
	if cutXl <= 0 || cutYl <= 0 || dispXl <= 0 || dispYl <= 0 ||
		int64(x)+int64(dispXl) > 1<<31-1 || int64(y)+int64(dispYl) > 1<<31-1 {
		return cut, ErrG00BadSize
	}
	if uint64(cutXl)*uint64(cutYl) > G00MaxChipPixels {
		return cut, ErrG00BadSize
	}
	cut = G00Cut{
		Width: uint32(cutXl), Height: uint32(cutYl),
		CenterX: xc, CenterY: yc,
		DispLeft: x, DispTop: y,
		DispRight:  x + dispXl,
		DispBottom: y + dispYl,
	}
	if int(chipCnt) > len(data)/92 {
		return cut, ErrG00BadSize
	}
	cut.Chips = make([]G00Chip, 0, chipCnt)
	for i := 0; i < int(chipCnt); i++ {
		cx, err := cur.u16()
		if err != nil {
			return cut, err
		}
		cy, err := cur.u16()
		if err != nil {
			return cut, err
		}
		ctype, err := cur.u8()
		if err != nil {
			return cut, err
		}
		if err := cur.skip(1); err != nil {
			return cut, err
		}
		w, err := cur.u16()
		if err != nil {
			return cut, err
		}
		h, err := cur.u16()
		if err != nil {
			return cut, err
		}
		if err := cur.skip(2); err != nil {
			return cut, err
		}
		if err := cur.skip(20 * 4); err != nil {
			return cut, err
		}
		pxLen := int64(w) * int64(h) * 4
		if w == 0 || h == 0 || pxLen > int64(len(data)) {
			// 像素长度超过整个切块数据本身时一定是损坏头：直接拒绝，
			// 让调用方走"缺图"路径而不是分配一块永远填不满的缓冲。
			return cut, ErrG00BadSize
		}
		px, err := cur.take(int(pxLen))
		if err != nil {
			return cut, err
		}
		cut.Chips = append(cut.Chips, G00Chip{
			X: uint32(cx), Y: uint32(cy),
			Width: uint32(w), Height: uint32(h),
			Sprite: ctype == 1,
			codec:  G00CodecRawBGRA,
			data:   px,
		})
	}
	return cut, nil
}

// DecodeBGRA 把一个 chip 解码成 BGRA 字节序的像素。
//
// 返回的切片可能是 chip 内部数据的引用（type2 的原始像素），也可能是新分配
// 的缓冲（压缩格式）。调用方不应修改返回内容；需要变换时自己拷贝。
func (c *G00Chip) DecodeBGRA(dec *Decoder) ([]byte, error) {
	expected := int(c.Width) * int(c.Height) * 4
	switch c.codec {
	case G00CodecLZSS32:
		size, err := g00DecodedSize(c.data, min(g00AlbumByteLimit, expected), 64)
		if err != nil {
			return nil, err
		}
		if size != expected {
			return nil, ErrG00SizeMatch
		}
		return dec.unpackPixels(c.data, size)
	case G00CodecLZSSIndexed:
		size, err := g00DecodedSize(c.data, g00AlbumByteLimit, 17)
		if err != nil {
			return nil, err
		}
		plain, err := dec.unpackBytes(c.data, size, false)
		if err != nil {
			return nil, err
		}
		cur := &g00Cursor{buf: plain}
		planCnt, err := cur.u16()
		if err != nil {
			return nil, err
		}
		if planCnt == 0 {
			return nil, ErrG00Palette
		}
		palRaw, err := cur.take(int(planCnt) * 4)
		if err != nil {
			return nil, err
		}
		indexes, err := cur.take(int(c.Width) * int(c.Height))
		if err != nil {
			return nil, err
		}
		// 调色板条目是 u32，小端下就是 BGRA 四元组；直接按索引拼 dword。
		// 预先分配精确大小并用 append 的底层扩展，避免每个像素一次 append 时
		// 反复检查容量（Go 的 append 在容量足够时只有一次边界检查）。
		out := make([]byte, 0, expected)
		for _, ix := range indexes {
			if int(ix) >= int(planCnt) {
				return nil, ErrG00Palette
			}
			base := int(ix) * 4
			out = append(out, palRaw[base:base+4]...)
		}
		return out, nil
	case G00CodecRawBGRA:
		if len(c.data) != expected {
			return nil, ErrG00SizeMatch
		}
		return c.data, nil
	case G00CodecJPEGXOR:
		jpegData := make([]byte, len(c.data))
		for i, b := range c.data {
			jpegData[i] = b ^ G00Type3Code[i&0xFF]
		}
		if len(jpegData) < 2 || jpegData[0] != 0xFF || jpegData[1] != 0xD8 {
			return nil, ErrG00NotJpeg
		}
		img, err := jpeg.Decode(bytes.NewReader(jpegData))
		if err != nil {
			return nil, fmt.Errorf("g00: jpeg: %w", err)
		}
		b := img.Bounds()
		if b.Dx() != int(c.Width) || b.Dy() != int(c.Height) {
			return nil, ErrG00SizeMatch
		}
		// JPEG 解出来的无论什么颜色模型，At().RGBA() 都返回 16 位分量；
		// 对灰度和 CMYK 也正确。直接写 BGRA，省掉一次中间 RGBA 拷贝。
		out := make([]byte, expected)
		at := 0
		if ycc, ok := img.(*image.YCbCr); ok {
			// YCbCr 是最常见的 JPEG 输出，单独快路径可以省掉每个像素的接口派发。
			// color.YCbCrToRGB 是包级函数（color.YCbCr 没有 RGB 方法），
			// 它不经过 RGBA() 的 16 位中间量，比逐像素类型断言快一档。
			for y := b.Min.Y; y < b.Max.Y; y++ {
				for x := b.Min.X; x < b.Max.X; x++ {
					px := ycc.YCbCrAt(x, y)
					r, g, bl := color.YCbCrToRGB(px.Y, px.Cb, px.Cr)
					out[at], out[at+1], out[at+2], out[at+3] = bl, g, r, 0xFF
					at += 4
				}
			}
			return out, nil
		}
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl, a := img.At(x, y).RGBA()
				out[at], out[at+1], out[at+2], out[at+3] = byte(bl>>8), byte(g>>8), byte(r>>8), byte(a>>8)
				at += 4
			}
		}
		return out, nil
	}
	return nil, ErrG00Unknown
}
