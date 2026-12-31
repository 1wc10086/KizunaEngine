// Package resource 是 FVP (rfvp) 资源子系统的纯逻辑层移植：VFS 包、NVSG 纹理、
// Prim 场景图、Graph/Parts/Motion/Text 状态机与小管理器。此包不做最终绘制合成，
// 像素只存直通 (non-premultiplied) RGBA，由 session 负责上屏。
package resource

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"image/color"
	"io"

	stdimage "image"
	"image/gif"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/bmp"
)

// Image 是一张已解码图片，直通 RGBA，非预乘，长度恒为 4*Width*Height。
type Image struct {
	Width, Height int
	RGBA          []byte
}

// At 返回 (x,y) 的 RGBA，越界返回全零。
func (im *Image) At(x, y int) (uint8, uint8, uint8, uint8) {
	if im == nil || x < 0 || y < 0 || x >= im.Width || y >= im.Height {
		return 0, 0, 0, 0
	}
	i := (y*im.Width + x) * 4
	return im.RGBA[i], im.RGBA[i+1], im.RGBA[i+2], im.RGBA[i+3]
}

// Clone 深拷贝像素。
func (im *Image) Clone() *Image {
	if im == nil {
		return nil
	}
	out := &Image{Width: im.Width, Height: im.Height, RGBA: make([]byte, len(im.RGBA))}
	copy(out.RGBA, im.RGBA)
	return out
}

// TextureType 是 NVSG 头中的图类型 (texture.rs TextureType)，数值与 Rust 一一对应。
type TextureType uint16

const (
	TextureSingle24Bit TextureType = 0x00 // Single24Bit=0，背景等，BGR 三字节
	TextureSingle32Bit TextureType = 0x01 // Single32Bit=1，角色等，BGRA 四字节 (源为预乘)
	TextureMulti32Bit  TextureType = 0x02 // Multi32Bit=2，Parts 多帧，BGRA
	TextureSingle8Bit  TextureType = 0x03 // Single8Bit=3，掩码，单字节亮度作 alpha
	TextureSingle1Bit  TextureType = 0x04 // Single1Bit=4，外字字形，单字节 0/1
	TextureClut8       TextureType = 0x10 // Clut8=0x10，仅 Rust psx 特征，本文档解为 RGB555 调色板
	TextureClut4       TextureType = 0x11 // Clut4=0x11，仅 Rust psx 特征
	TextureUnknown     TextureType = 0xFFFF
)

// NvsgTexture 是解析后的 NVSG 容器 (texture.rs NvsgTexture)：头部字段 + 每帧原始切片。
// Slices 是解压后的源字节序 (24 位 BGR / 32 位 BGRA 预乘 / 8 位亮度)，未经通道交换。
type NvsgTexture struct {
	Unknown1    uint16
	Typ         TextureType
	Width       uint16
	Height      uint16
	OffsetX     uint16
	OffsetY     uint16
	U           uint16
	V           uint16
	EntryCount  uint32
	Unknown3    uint32
	Unknown4    uint32
	OriginalLen uint32
	Name        string
	Slices      [][]byte

	clutPalette []uint16
	clutAlpha   []byte
	clutStride  uint16
}

var (
	hzc1Sig = []byte{'h', 'z', 'c', '1'}
	nvsgSig = []byte{'N', 'V', 'S', 'G'}
)

// IsNVSGData 只嗅探 HZC1 包裹头 (texture.rs read_texture 要求文件以 "hzc1" 开头)。
func IsNVSGData(data []byte) bool {
	return len(data) >= 4 && bytes.Equal(data[:4], hzc1Sig)
}

// parseNVSG 解析 HZC1+NVSG+zlib 负载，布局 (相对文件起点，全部小端)：
//
//	[0:4]   "hzc1"；[4:8] u32 original_length (解压后总长)；[8:12] u32 header_length
//	[12:16] "NVSG"；[16:18] u16 unknown1；[18:20] u16 typ；[20:22] u16 width；[22:24] u16 height
//	[24:26] u16 offset_x；[26:28] u16 offset_y；[28:30] u16 u；[30:32] u16 v
//	[32:36] u32 entry_count (0 按 1)；[36:40] u32 unknown3；[40:44] u32 unknown4
//	负载起点 = 12 + header_length (Rust 中 data_buff 已从 12 切起，再跳 header_length)，
//	内容为标准 zlib 流，解压长须等于 original_length。Single1Bit 的字节 1 在 Rust 中改写为 0xFF。
func parseNVSG(name string, data []byte) (*NvsgTexture, error) {
	if len(data) < 12 || !IsNVSGData(data) {
		return nil, fmt.Errorf("resource: %q: invalid HZC1 header", name)
	}
	origLen := binary.LittleEndian.Uint32(data[4:8])
	headerLen := binary.LittleEndian.Uint32(data[8:12])
	// NVSG 头自文件偏移 12 起，至少 32 字节 (texture.rs data_len < 32 报错)。
	if len(data) < 12+32 {
		return nil, fmt.Errorf("resource: %q: buffer too small for NVSG header", name)
	}
	hdr := data[12:]
	if !bytes.Equal(hdr[:4], nvsgSig) {
		return nil, fmt.Errorf("resource: %q: invalid NVSG header %q", name, hdr[:4])
	}
	nt := &NvsgTexture{
		Name:        name,
		Unknown1:    binary.LittleEndian.Uint16(hdr[4:6]),
		Typ:         TextureType(binary.LittleEndian.Uint16(hdr[6:8])),
		Width:       binary.LittleEndian.Uint16(hdr[8:10]),
		Height:      binary.LittleEndian.Uint16(hdr[10:12]),
		OffsetX:     binary.LittleEndian.Uint16(hdr[12:14]),
		OffsetY:     binary.LittleEndian.Uint16(hdr[14:16]),
		U:           binary.LittleEndian.Uint16(hdr[16:18]),
		V:           binary.LittleEndian.Uint16(hdr[18:20]),
		EntryCount:  binary.LittleEndian.Uint32(hdr[20:24]),
		Unknown3:    binary.LittleEndian.Uint32(hdr[24:28]),
		Unknown4:    binary.LittleEndian.Uint32(hdr[28:32]),
		OriginalLen: origLen,
	}
	if nt.EntryCount == 0 {
		nt.EntryCount = 1
	}
	switch nt.Typ {
	case TextureSingle24Bit, TextureSingle32Bit, TextureMulti32Bit, TextureSingle8Bit, TextureSingle1Bit, TextureClut8, TextureClut4:
	default:
		return nil, fmt.Errorf("resource: %q: invalid NVSG texture type %d", name, uint16(nt.Typ))
	}
	// Rust 不检查 header_length 的下限，直接按该偏移切片 (texture.rs:257-258)；
	// 只有偏移越过缓冲区才报错 (vita 版返回 "NVSG header exceeds input"，桌面版会 panic，
	// Go 统一返回错误)。偏移小于 32 时负载包含部分 NVSG 头，交给 zlib 按原语义失败。
	if uint64(headerLen) > uint64(len(data)-12) {
		return nil, fmt.Errorf("resource: %q: NVSG header length %d out of range", name, headerLen)
	}
	payload := data[12+int(headerLen):]

	if nt.Typ == TextureClut8 || nt.Typ == TextureClut4 {
		return nt.parseClut(payload)
	}
	depth := map[TextureType]int{
		TextureSingle24Bit: 3, TextureSingle32Bit: 4, TextureMulti32Bit: 4,
		TextureSingle8Bit: 1, TextureSingle1Bit: 1,
	}[nt.Typ]
	zr, err := zlib.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("resource: %q: zlib: %w", name, err)
	}
	// Rust read_exact 只取 original_length 字节并忽略多余的解压输出 (texture.rs:289-294)；
	// 输出不足时 read_exact 报错，对应 io.ReadFull 的 ErrUnexpectedEOF。
	raw := make([]byte, origLen)
	if _, err := io.ReadFull(zr, raw); err != nil {
		_ = zr.Close()
		return nil, fmt.Errorf("resource: %q: zlib decompress: %w", name, err)
	}
	_ = zr.Close()
	if nt.Typ == TextureSingle1Bit {
		for i, b := range raw {
			if b == 1 {
				raw[i] = 0xFF
			}
		}
	}
	frameLen := int(nt.Width) * int(nt.Height) * depth
	for i := uint32(0); i < nt.EntryCount; i++ {
		start := int(i) * frameLen
		if start+frameLen > len(raw) {
			break // Rust get(..) 为 None 时不推入切片
		}
		frame := make([]byte, frameLen)
		copy(frame, raw[start:start+frameLen])
		nt.Slices = append(nt.Slices, frame)
	}
	// Rust 此处返回 Ok 和空切片，真正的错误留到 get_texture 的索引检查 (texture.rs:344-353,826-834)。
	return nt, nil
}

// parseClut 处理 psx 特征的 CLUT 负载 (texture.rs read_clut)：
// u16 colors, u16 stride, colors×u16 调色板, colors×u8 真实 alpha, 各帧索引行。
func (nt *NvsgTexture) parseClut(payload []byte) (*NvsgTexture, error) {
	if len(payload) < 4 {
		return nil, fmt.Errorf("resource: %q: CLUT payload too small", nt.Name)
	}
	colors := int(binary.LittleEndian.Uint16(payload[0:2]))
	stride := int(binary.LittleEndian.Uint16(payload[2:4]))
	nt.clutStride = uint16(stride)
	palEnd := 4 + colors*2
	alphaEnd := palEnd + colors
	if len(payload) < alphaEnd {
		return nil, fmt.Errorf("resource: %q: CLUT palette/alpha past end", nt.Name)
	}
	nt.clutPalette = make([]uint16, colors)
	for i := 0; i < colors; i++ {
		nt.clutPalette[i] = binary.LittleEndian.Uint16(payload[4+i*2 : 6+i*2])
	}
	nt.clutAlpha = append([]byte(nil), payload[palEnd:alphaEnd]...)
	row := stride
	if nt.Typ == TextureClut4 {
		row = stride / 2
	}
	frameLen := row * int(nt.Height)
	for i := uint32(0); i < nt.EntryCount; i++ {
		start := alphaEnd + int(i)*frameLen
		if start+frameLen > len(payload) {
			break
		}
		frame := make([]byte, frameLen)
		copy(frame, payload[start:start+frameLen])
		nt.Slices = append(nt.Slices, frame)
	}
	if len(nt.Slices) == 0 {
		return nil, fmt.Errorf("resource: %q: CLUT has no complete frame", nt.Name)
	}
	return nt, nil
}

// DecodeNVSG 解析 NVSG 容器并支持按索引取帧 (Parts 多帧用 Multi32Bit)。
func DecodeNVSG(name string, data []byte) (*NvsgTexture, error) {
	return parseNVSG(name, data)
}

// GetTexture 按 texture.rs get_texture 的分支把第 index 帧转成直通 RGBA：
// 24 位 BGR→RGB+A255；32 位 BGRA→RGBA 并由预乘还原为直通 (a=0 清零，a=255 原样)；
// 8/1 位单字节作 alpha、白作 RGB (Rust LumaA [0xFF, alpha])；CLUT8/4 走 RGB555 调色板 (psx 路径近似)。
func (nt *NvsgTexture) GetTexture(index int) (*Image, error) {
	if index < 0 || index >= len(nt.Slices) {
		return nil, fmt.Errorf("resource: %q: invalid NVSG frame index %d", nt.Name, index)
	}
	w, h := int(nt.Width), int(nt.Height)
	src := nt.Slices[index]
	out := &Image{Width: w, Height: h, RGBA: make([]byte, w*h*4)}
	switch nt.Typ {
	case TextureSingle24Bit:
		for i := 0; i < w*h; i++ {
			out.RGBA[i*4+0] = src[i*3+2]
			out.RGBA[i*4+1] = src[i*3+1]
			out.RGBA[i*4+2] = src[i*3+0]
			out.RGBA[i*4+3] = 0xFF
		}
	case TextureSingle32Bit, TextureMulti32Bit:
		for i := 0; i < w*h; i++ {
			b, g, r, a := src[i*4+0], src[i*4+1], src[i*4+2], src[i*4+3]
			if a == 0 {
				continue
			}
			if a != 0xFF {
				r = unpremul(r, a)
				g = unpremul(g, a)
				b = unpremul(b, a)
			}
			out.RGBA[i*4+0], out.RGBA[i*4+1], out.RGBA[i*4+2], out.RGBA[i*4+3] = r, g, b, a
		}
	case TextureSingle8Bit, TextureSingle1Bit:
		for i := 0; i < w*h; i++ {
			out.RGBA[i*4+0], out.RGBA[i*4+1], out.RGBA[i*4+2], out.RGBA[i*4+3] = 0xFF, 0xFF, 0xFF, src[i]
		}
	case TextureClut8:
		for i := 0; i < w*h; i++ {
			idx := int(src[i])
			setClutPixel(out.RGBA[i*4:], nt, idx)
		}
	case TextureClut4:
		for i := 0; i < w*h; i++ {
			byteIdx := i / 2
			idx := int(src[byteIdx] & 0x0F) // 低半字节在先 (PSX 约定，未在 Android 路径验证)
			if i%2 == 1 {
				idx = int(src[byteIdx] >> 4)
			}
			setClutPixel(out.RGBA[i*4:], nt, idx)
		}
	default:
		return nil, fmt.Errorf("resource: %q: invalid NVSG texture type %d", nt.Name, uint16(nt.Typ))
	}
	return out, nil
}

func setClutPixel(dst []byte, nt *NvsgTexture, idx int) {
	if idx < 0 || idx >= len(nt.clutPalette) {
		return
	}
	v := nt.clutPalette[idx]
	dst[0] = uint8((v & 0x1F) * 255 / 31)
	dst[1] = uint8(((v >> 5) & 0x1F) * 255 / 31)
	dst[2] = uint8(((v >> 10) & 0x1F) * 255 / 31)
	if idx < len(nt.clutAlpha) {
		dst[3] = nt.clutAlpha[idx]
	} else {
		dst[3] = 0xFF
	}
}

func unpremul(c, a uint8) uint8 {
	v := int(c) * 255 / int(a)
	if v > 255 {
		v = 255
	}
	return uint8(v)
}

// DecodeImage 先按 HZC1/NVSG 头嗅探，再依次尝试 PNG/JPEG/GIF/BMP/TGA，失败返回带 name 的错误。
func DecodeImage(name string, data []byte) (*Image, error) {
	if IsNVSGData(data) {
		nt, err := parseNVSG(name, data)
		if err != nil {
			return nil, err
		}
		img, err := nt.GetTexture(0)
		if err != nil {
			return nil, fmt.Errorf("resource: %q: %w", name, err)
		}
		return img, nil
	}
	decoders := []struct {
		kind string
		fn   func([]byte) (*Image, error)
	}{
		{"png", func(b []byte) (*Image, error) {
			im, err := png.Decode(bytes.NewReader(b))
			return wrapStdImage(im, err), err
		}},
		{"jpeg", func(b []byte) (*Image, error) {
			im, err := jpeg.Decode(bytes.NewReader(b))
			return wrapStdImage(im, err), err
		}},
		{"gif", func(b []byte) (*Image, error) {
			im, err := gif.Decode(bytes.NewReader(b))
			return wrapStdImage(im, err), err
		}},
		{"bmp", func(b []byte) (*Image, error) {
			im, err := bmp.Decode(bytes.NewReader(b))
			return wrapStdImage(im, err), err
		}},
		{"tga", decodeTGA},
	}
	var lastErr error
	for _, d := range decoders {
		img, err := d.fn(data)
		if err != nil {
			lastErr = err
			continue
		}
		return img, nil
	}
	return nil, fmt.Errorf("resource: decode image %q: %w", name, lastErr)
}

// DecodeImageFrame 解 NVSG 第 index 帧 (单帧类型通常只有 0)。
func DecodeImageFrame(name string, data []byte, index int) (*Image, error) {
	nt, err := parseNVSG(name, data)
	if err != nil {
		return nil, err
	}
	img, err := nt.GetTexture(index)
	if err != nil {
		return nil, fmt.Errorf("resource: %q: %w", name, err)
	}
	return img, nil
}

// wrapStdImage 把标准库图片转直通 RGBA，解码失败 (img 为 nil) 时返回 nil。
func wrapStdImage(img stdimage.Image, err error) *Image {
	if err != nil || img == nil {
		return nil
	}
	return imageToStraightRGBA(img)
}

func imageToStraightRGBA(img stdimage.Image) *Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := &Image{Width: w, Height: h, RGBA: make([]byte, w*h*4)}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			i := (y*w + x) * 4
			out.RGBA[i], out.RGBA[i+1], out.RGBA[i+2], out.RGBA[i+3] = c.R, c.G, c.B, c.A
		}
	}
	return out
}

// decodeTGA 是手写的简易 TGA 解码器 (golang.org/x/image 无 tga 包)：
// 支持未压缩/RLE 真彩 (类型 2/10，24/32/16 位) 与灰度 (类型 3/11，8 位)，无调色板，
// 处理 descriptor 的上下/左右翻转位 (bit5/bit4)。像素为 BGR(A) 序。
func decodeTGA(data []byte) (*Image, error) {
	if len(data) < 18 {
		return nil, fmt.Errorf("tga: too small")
	}
	idLen := int(data[0])
	cmapType := data[1]
	imgType := data[2]
	w := int(binary.LittleEndian.Uint16(data[12:14]))
	h := int(binary.LittleEndian.Uint16(data[14:16]))
	depth := int(data[16])
	descriptor := data[17]
	if cmapType != 0 {
		return nil, fmt.Errorf("tga: colormapped images unsupported")
	}
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("tga: invalid size %dx%d", w, h)
	}
	bytesPerPx := (depth + 7) / 8
	switch imgType {
	case 2, 3, 10, 11:
	default:
		return nil, fmt.Errorf("tga: unsupported image type %d", imgType)
	}
	if imgType == 3 || imgType == 11 {
		if depth != 8 {
			return nil, fmt.Errorf("tga: grayscale depth %d unsupported", depth)
		}
	} else if depth != 24 && depth != 32 && depth != 16 {
		return nil, fmt.Errorf("tga: truecolor depth %d unsupported", depth)
	}
	pos := 18 + idLen
	if pos > len(data) {
		return nil, fmt.Errorf("tga: truncated id field")
	}
	total := w * h
	pixels := make([][4]uint8, total)
	readPx := func(off int) ([4]uint8, int, error) {
		if off+bytesPerPx > len(data) {
			return [4]uint8{}, 0, fmt.Errorf("tga: truncated pixel data")
		}
		var px [4]uint8
		switch depth {
		case 32:
			px = [4]uint8{data[off+2], data[off+1], data[off], data[off+3]}
		case 24:
			px = [4]uint8{data[off+2], data[off+1], data[off], 0xFF}
		case 16:
			v := binary.LittleEndian.Uint16(data[off : off+2])
			px[0] = uint8((v >> 10 & 0x1F) * 255 / 31)
			px[1] = uint8((v >> 5 & 0x1F) * 255 / 31)
			px[2] = uint8((v & 0x1F) * 255 / 31)
			if v&0x8000 != 0 {
				px[3] = 0xFF
			}
		case 8:
			g := data[off]
			px = [4]uint8{g, g, g, 0xFF}
		}
		return px, off + bytesPerPx, nil
	}
	if imgType == 2 || imgType == 3 {
		off := pos
		for i := 0; i < total; i++ {
			px, noff, err := readPx(off)
			if err != nil {
				return nil, err
			}
			pixels[i], off = px, noff
		}
	} else {
		off := pos
		i := 0
		for i < total {
			if off >= len(data) {
				return nil, fmt.Errorf("tga: truncated RLE data")
			}
			hdr := data[off]
			off++
			count := int(hdr&0x7F) + 1
			if hdr&0x80 != 0 {
				px, noff, err := readPx(off)
				if err != nil {
					return nil, err
				}
				off = noff
				for k := 0; k < count && i < total; k++ {
					pixels[i] = px
					i++
				}
			} else {
				for k := 0; k < count && i < total; k++ {
					px, noff, err := readPx(off)
					if err != nil {
						return nil, err
					}
					off = noff
					pixels[i] = px
					i++
				}
			}
		}
	}
	flipY := descriptor&0x20 == 0 // bit5=0 表示自下而上存储
	flipX := descriptor&0x10 != 0
	out := &Image{Width: w, Height: h, RGBA: make([]byte, total*4)}
	for y := 0; y < h; y++ {
		sy := y
		if flipY {
			sy = h - 1 - y
		}
		for x := 0; x < w; x++ {
			sx := x
			if flipX {
				sx = w - 1 - x
			}
			px := pixels[sy*w+sx]
			i := (y*w + x) * 4
			copy(out.RGBA[i:i+4], px[:])
		}
	}
	return out, nil
}
