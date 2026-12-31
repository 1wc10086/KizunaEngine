package format

import (
	"encoding/binary"
	"errors"
)

// Kaguya 的图片格式没有统一 magic：AP 系列靠 "AP" 前缀，AO/BMP 各有签名，
// APS 连签名都没有（只能靠结构自检）。所以 DecodeImage 是嗅探式分发。
//
// 参考实现是 GARbro 的 ArcFormats/Kaguya/ImageAP.cs、ImageAPS.cs、ImageAO.cs，
// 以及 Start.exe 的 sub_471fb0（0x5041 / 0x4d42 分支）。原版把 AP 的
// 24/32bpp 都按每行 width*4 字节读，只有 AP-3 才按 bpp/8 计算行宽。

var (
	imgErrShort   = errors.New("kaguya/format: 图片数据不完整")
	imgErrHeader  = errors.New("kaguya/format: 图片头非法")
	imgErrUnknown = errors.New("kaguya/format: 未知图片格式")
)

const (
	// 与 GARbro 的元数据校验一致：超过 0x8000 的边长一律视为坏头，
	// 防止畸形输入让后面 w*h*4 的分配直接吃掉内存。
	imgMaxDim = 0x8000
	// APS 头里带解压后大小，必须自己设上限；LZ 最大膨胀约 17/9 倍，
	// 512MB 足够容纳真实素材，又能挡住伪造的 4GB。
	imgMaxUnpacked = 512 << 20
)

// DecodeImage 把 Kaguya 的各种图片容器解成 BGRA8888、原点左上的 Image。
func DecodeImage(data []byte) (*Image, error) {
	if len(data) < 4 {
		return nil, imgErrShort
	}
	if data[0] == 'A' && data[1] == 'P' {
		if data[2] == '-' {
			switch data[3] {
			case '0':
				return decodeAP0(data)
			case '2':
				return decodeAP2(data)
			case '3':
				return decodeAP3(data)
			}
		}
		return decodeAP(data, false)
	}
	if data[0] == 'A' && data[1] == 'O' {
		return decodeAO(data, false)
	}
	if data[0] == 'B' && data[1] == 'M' {
		return decodeBMP(data)
	}
	// APS3 的签名是 0x04 'A' 'P' 'S'，第 5 字节才是 '3'。
	if data[0] == 0x04 && data[1] == 'A' && data[2] == 'P' && data[3] == 'S' {
		return decodeAPS3(data, false)
	}
	// APS 无签名，首字段是名字数量。先做范围自检，避免把随机数据当 APS。
	if n := int(int16(binary.LittleEndian.Uint16(data))); n > 0 && n <= 1000 {
		if img, err := decodeAPS(data); err == nil {
			return img, nil
		}
	}
	return nil, imgErrUnknown
}

// DecodeVRMImage preserves straight alpha for the unanchored AP plates
// in vrm.arc. Their nominal depth is 24, but the fourth byte is a mask.
func DecodeVRMImage(data []byte) (*Image, error) {
	if len(data) >= 4 && data[0] == 'A' && data[1] == 'P' && data[2] != '-' {
		return decodeAP(data, true)
	}
	return DecodeImage(data)
}

func imgSizeOK(w, h int) bool {
	return w > 0 && h > 0 && w <= imgMaxDim && h <= imgMaxDim
}

func imgU32(b []byte, off int) uint32 { return binary.LittleEndian.Uint32(b[off:]) }
func imgI32(b []byte, off int) int    { return int(int32(imgU32(b, off))) }
func imgU16(b []byte, off int) int    { return int(binary.LittleEndian.Uint16(b[off:])) }
func imgI16(b []byte, off int) int    { return int(int16(binary.LittleEndian.Uint16(b[off:]))) }

// imgSetOpaque 把 alpha 通道全部置 255。24bpp 没有 alpha 通道，
// 第 4 字节只是按 4 字节行宽存放时的填充，常为 0；若当 alpha 用会整图透明。
func imgSetOpaque(pix []byte) {
	for i := 3; i < len(pix); i += 4 {
		pix[i] = 0xFF
	}
}

func imgAlphaAllZero(pix []byte) bool {
	for i := 3; i < len(pix); i += 4 {
		if pix[i] != 0 {
			return false
		}
	}
	return true
}

// copyRowsBottomUp 把 bottom-up 的源数据逐行搬到 top-down 的 BGRA 目标。
// srcStride 和 dstStride 分开传，AP-3 的 24bpp 源行宽是 w*3。
func copyRowsBottomUp(dst, src []byte, w, h, srcBpp int) {
	dstStride := w * 4
	srcStride := w * srcBpp
	for y := 0; y < h; y++ {
		s := src[(h-1-y)*srcStride:]
		d := dst[y*dstStride:]
		switch srcBpp {
		case 4:
			copy(d[:dstStride], s[:dstStride])
		case 3:
			for x := 0; x < w; x++ {
				d[x*4] = s[x*3]
				d[x*4+1] = s[x*3+1]
				d[x*4+2] = s[x*3+2]
				d[x*4+3] = 0xFF
			}
		case 1:
			for x := 0; x < w; x++ {
				g := s[x]
				d[x*4] = g
				d[x*4+1] = g
				d[x*4+2] = g
				d[x*4+3] = 0xFF
			}
		}
	}
}

// decodeAP 处理普通 "AP" 头：'A”P', u32 w, u32 h, i16 bpp(24/32)，像素从 12 开始。
// 原版（GARbro ReadBitmapData）不管 bpp 是 24 还是 32，都按 width*4 的行宽读 BGRA。
func decodeAP(data []byte, vrmAlpha bool) (*Image, error) {
	if len(data) < 12 {
		return nil, imgErrShort
	}
	w, h := int(imgU32(data, 2)), int(imgU32(data, 6))
	bpp := imgI16(data, 10)
	if !imgSizeOK(w, h) || (bpp != 24 && bpp != 32) {
		return nil, imgErrHeader
	}
	stride := w * 4
	if int64(len(data)-12) < int64(stride)*int64(h) {
		return nil, imgErrShort
	}
	pix := make([]byte, stride*h)
	copyRowsBottomUp(pix, data[12:], w, h, 4)
	if bpp == 24 && !vrmAlpha {
		imgSetOpaque(pix)
	}
	return &Image{Width: w, Height: h, Pix: pix}, nil
}

// decodeAP0 是 8bpp 灰度：12 字节头，像素从 0xC 开始，行宽 = width，bottom-up。
func decodeAP0(data []byte) (*Image, error) {
	if len(data) < 12 {
		return nil, imgErrShort
	}
	w, h := int(imgU32(data, 4)), int(imgU32(data, 8))
	if !imgSizeOK(w, h) {
		return nil, imgErrHeader
	}
	if int64(len(data)-12) < int64(w)*int64(h) {
		return nil, imgErrShort
	}
	pix := make([]byte, w*h*4)
	copyRowsBottomUp(pix, data[12:], w, h, 1)
	return &Image{Width: w, Height: h, Pix: pix}, nil
}

// decodeAP2：偏移 4 起是 i32 offsetX/offsetY、u32 w/h，像素从 0x18 开始，bottom-up BGRA。
func decodeAP2(data []byte) (*Image, error) {
	if len(data) < 0x18 {
		return nil, imgErrShort
	}
	offX, offY := imgI32(data, 4), imgI32(data, 8)
	w, h := int(imgU32(data, 12)), int(imgU32(data, 16))
	if !imgSizeOK(w, h) {
		return nil, imgErrHeader
	}
	stride := w * 4
	if int64(len(data)-0x18) < int64(stride)*int64(h) {
		return nil, imgErrShort
	}
	pix := make([]byte, stride*h)
	copyRowsBottomUp(pix, data[0x18:], w, h, 4)
	return &Image{Width: w, Height: h, OffsetX: offX, OffsetY: offY, Pix: pix}, nil
}

// decodeAP3：与 AP-2 相同的头，但 i32 bpp 在 0x14，支持 8/24/32。
// 和普通 AP 不同，这里行宽按 bpp/8*width 计算（GARbro Ap3Format.Read）。
func decodeAP3(data []byte) (*Image, error) {
	if len(data) < 0x18 {
		return nil, imgErrShort
	}
	offX, offY := imgI32(data, 4), imgI32(data, 8)
	w, h := int(imgU32(data, 12)), int(imgU32(data, 16))
	bpp := imgI32(data, 0x14)
	if !imgSizeOK(w, h) || (bpp != 8 && bpp != 24 && bpp != 32) {
		return nil, imgErrHeader
	}
	bppx := bpp / 8
	if int64(len(data)-0x18) < int64(w)*int64(bppx)*int64(h) {
		return nil, imgErrShort
	}
	pix := make([]byte, w*h*4)
	copyRowsBottomUp(pix, data[0x18:], w, h, bppx)
	return &Image{Width: w, Height: h, OffsetX: offX, OffsetY: offY, Pix: pix}, nil
}

// decodeAO：'A”O', u32 w, u32 h, i16 bpp, i32 offsetX/offsetY，像素从 0x14 开始。
// 行宽和普通 AP 一样固定 width*4。
func decodeAO(data []byte, preserveAlpha bool) (*Image, error) {
	if len(data) < 0x14 {
		return nil, imgErrShort
	}
	w, h := int(imgU32(data, 2)), int(imgU32(data, 6))
	bpp := imgI16(data, 10)
	offX, offY := imgI32(data, 12), imgI32(data, 16)
	if !imgSizeOK(w, h) || (bpp != 24 && bpp != 32) {
		return nil, imgErrHeader
	}
	stride := w * 4
	if int64(len(data)-0x14) < int64(stride)*int64(h) {
		return nil, imgErrShort
	}
	pix := make([]byte, stride*h)
	copyRowsBottomUp(pix, data[0x14:], w, h, 4)
	if bpp == 24 && !preserveAlpha {
		imgSetOpaque(pix)
	}
	return &Image{Width: w, Height: h, OffsetX: offX, OffsetY: offY, Pix: pix}, nil
}

// decodeBMP 只支持标准 DIB 的 24/32bpp BI_RGB（原版也只遇到这种）。
func decodeBMP(data []byte) (*Image, error) {
	// 最小可用头：14 字节文件头 + 12 字节 core header。
	if len(data) < 26 {
		return nil, imgErrShort
	}
	pixOff := int(imgU32(data, 10))
	hdrSize := int(imgU32(data, 14))
	var w, h, bpp int
	topDown := false
	switch {
	case hdrSize == 12: // BITMAPCOREHEADER
		w = imgU16(data, 18)
		h = imgU16(data, 20)
		bpp = imgU16(data, 24)
	case hdrSize >= 40: // BITMAPINFOHEADER 及以上
		if len(data) < 14+40 {
			return nil, imgErrShort
		}
		w = imgI32(data, 18)
		hh := imgI32(data, 22)
		if hh < 0 {
			// 负高度表示 top-down。先转 int64 再取反，MinInt32 也不会溢出。
			topDown = true
			h = int(-int64(hh))
		} else {
			h = hh
		}
		bpp = imgU16(data, 28)
		if comp := imgU32(data, 30); comp != 0 {
			// BI_RLE/BI_BITFIELDS 不在原版素材范围内，硬解会画错，直接拒绝。
			return nil, imgErrHeader
		}
	default:
		return nil, imgErrHeader
	}
	if !imgSizeOK(w, h) || (bpp != 24 && bpp != 32) {
		return nil, imgErrHeader
	}
	// 有的 BMP 把 bfOffBits 写成 0，退回「文件头 + 信息头」的保守值。
	if pixOff < 14+hdrSize || pixOff > len(data) {
		pixOff = 14 + hdrSize
	}
	stride := ((w*bpp + 31) / 32) * 4
	if int64(len(data)-pixOff) < int64(stride)*int64(h) {
		return nil, imgErrShort
	}
	pix := make([]byte, w*h*4)
	dstStride := w * 4
	for y := 0; y < h; y++ {
		sy := y
		if !topDown {
			sy = h - 1 - y
		}
		s := data[pixOff+sy*stride:]
		d := pix[y*dstStride:]
		if bpp == 32 {
			copy(d, s[:dstStride])
		} else {
			for x := 0; x < w; x++ {
				d[x*4] = s[x*3]
				d[x*4+1] = s[x*3+1]
				d[x*4+2] = s[x*3+2]
				d[x*4+3] = 0xFF
			}
		}
	}
	// GARbro/WPF 对 32bpp BI_RGB 的处理：alpha 全 0 视为没有 alpha（Bgr32，不透明）。
	// 很多 BMP 编码器根本不写 alpha，保留 0 会让整张图透明，所以这里补成不透明；
	// 只要有一个像素带 alpha 就原样保留，避免破坏真正的透明贴图。
	if bpp == 32 && imgAlphaAllZero(pix) {
		imgSetOpaque(pix)
	}
	return &Image{Width: w, Height: h, Pix: pix}, nil
}

// decodeAPS 处理无签名的 APS：名字表 + 图块表 + 压缩描述，内部是一张普通 AP。
func decodeAPS(data []byte) (*Image, error) {
	return decodeParts(data, nil, false)
}

func decodeParts(data []byte, tiles *[]GameSysTile, preserveAlpha bool) (*Image, error) {
	if len(data) < 2 {
		return nil, imgErrShort
	}
	nameCount := imgI16(data, 0)
	pos := 2
	if nameCount <= 0 || nameCount > 1000 {
		return nil, imgErrHeader
	}
	for i := 0; i < nameCount; i++ {
		if pos+4 > len(data) {
			return nil, imgErrShort
		}
		n := int(imgU32(data, pos))
		pos += 4
		if n <= 0 || n > 260 || pos+n > len(data) {
			return nil, imgErrHeader
		}
		pos += n
	}
	if pos+2 > len(data) {
		return nil, imgErrShort
	}
	tileCount := imgI16(data, pos)
	pos += 2
	if tileCount <= 0 || tileCount > 1000 {
		return nil, imgErrHeader
	}
	for i := 0; i < tileCount; i++ {
		if pos+4 > len(data) {
			return nil, imgErrShort
		}
		n := int(imgU32(data, pos))
		pos += 4
		if n <= 0 || n > 260 || n+4 > len(data)-pos {
			return nil, imgErrHeader
		}
		pos += n
		// 老 APS 的图块可以是一段动画。计数包含末尾的哨兵项，
		// 每项由 4 字节图号和 28 字节矩形、偏移及持续时间组成。
		// 早期固定记录把计数留零，实际仍占一帧和一个哨兵。
		count := imgI16(data,pos+2)
		if count == 0 {
			count = 2
		}
		if count < 2 || count > 1001 || count > (len(data)-pos-4)/32 {
			return nil, imgErrHeader
		}
		if tiles != nil {
			m := data[pos+4+count*4:]
			// 悬停动画常从普通图开始。静态状态选择首个独立的高亮帧。
			if count > 2 && imgI16(data,pos) == 1 {
				m = m[28:]
			}
			x, y := imgI32(m,0), imgI32(m,4)
			*tiles = append(*tiles, GameSysTile{Index:i, Left:x, Top:y, Width:imgI32(m,8)-x, Height:imgI32(m,12)-y, Ticks:imgI32(m,24)})
		}
		pos += 4 + 32*count
	}
	if tiles != nil {
		return nil, nil
	}
	return decodeAPSData(data, pos, preserveAlpha)
}

// decodeAPS3 处理 "\x04APS3"：条目表 + data_size + 压缩描述。
func decodeAPS3(data []byte, preserveAlpha bool) (*Image, error) {
	if len(data) < 9 || data[4] != '3' {
		return nil, imgErrHeader
	}
	pos := 5
	count := imgI32(data, pos)
	pos += 4
	if count < 0 || count > 1000 {
		return nil, imgErrHeader
	}
	for i := 0; i < count; i++ {
		if pos+4 > len(data) {
			return nil, imgErrShort
		}
		pos += 4 // 未知 int32
		if pos >= len(data) {
			return nil, imgErrShort
		}
		n := int(data[pos])
		pos++
		if pos+n+16+12 > len(data) {
			return nil, imgErrShort
		}
		pos += n + 16 + 12
	}
	if pos+4 > len(data) {
		return nil, imgErrShort
	}
	dataSize := int64(imgU32(data, pos))
	pos += 4
	if dataSize > int64(len(data)-pos) {
		return nil, imgErrShort
	}
	return decodeAPSData(data, pos, preserveAlpha)
}

// decodeAPSData 读压缩描述并解出内部的 AP 图。
// compression=0：u32 unpackedSize；compression=1：u32 packedSize + u32 unpackedSize。
func decodeAPSData(data []byte, pos int, preserveAlpha bool) (*Image, error) {
	if pos+2 > len(data) {
		return nil, imgErrShort
	}
	compression := imgI16(data, pos)
	pos += 2
	var packedSize, unpackedSize int
	switch compression {
	case 0:
		if pos+4 > len(data) {
			return nil, imgErrShort
		}
		unpackedSize = int(imgU32(data, pos))
		pos += 4
	case 1:
		if pos+8 > len(data) {
			return nil, imgErrShort
		}
		packedSize = int(imgU32(data, pos))
		unpackedSize = int(imgU32(data, pos+4))
		pos += 8
	default:
		return nil, imgErrHeader
	}
	var raw []byte
	if compression == 0 {
		if unpackedSize <= 0 || pos+unpackedSize > len(data) {
			return nil, imgErrShort
		}
		raw = data[pos : pos+unpackedSize]
	} else {
		if packedSize <= 0 || pos+packedSize > len(data) {
			return nil, imgErrShort
		}
		// 单个回引用以 17 bit 生成最多 17 字节，压缩流的展开上限为 8 倍。
		if unpackedSize <= 0 || unpackedSize > imgMaxUnpacked || int64(unpackedSize) > int64(packedSize)*8+64 {
			return nil, imgErrHeader
		}
		raw = imgLZUnpack(data[pos:pos+packedSize], unpackedSize)
	}
	return decodeAP(raw, preserveAlpha)
}

// imgLZUnpack 是 Kaguya 的 MSB-first LZ（GARbro LzReader 的移植）：
// 1 bit 标志 + 8 bit 字面量，或 0 + 12 bit 环形窗口偏移 + 4 bit (长度-2)。
// 窗口是 4096 字节的环形缓冲，frame_pos 从 1 开始（不是 0），这点必须照抄。
func imgLZUnpack(data []byte, unpacked int) []byte {
	out := make([]byte, unpacked)
	frame := make([]byte, 4096)
	framePos := 1
	var r imgBitReader
	r.data = data
	dst := 0
	for dst < len(out) {
		bit, ok := r.readBits(1)
		if !ok {
			break
		}
		if bit != 0 {
			v, ok := r.readBits(8)
			if !ok {
				break
			}
			out[dst] = byte(v)
			dst++
			frame[framePos] = byte(v)
			framePos = (framePos + 1) & 4095
		} else {
			off, ok := r.readBits(12)
			if !ok || off == 0 {
				break
			}
			cnt, ok := r.readBits(4)
			if !ok {
				break
			}
			cnt += 2
			for i := 0; i < cnt && dst < len(out); i++ {
				v := frame[(off+i)&4095]
				out[dst] = v
				dst++
				frame[framePos] = v
				framePos = (framePos + 1) & 4095
			}
		}
	}
	// 和 GARbro 一样容忍流提前结束：剩余字节保持 0，由上层 AP 头校验兜底。
	return out
}

type imgBitReader struct {
	data []byte
	pos  int
	bit  uint
}

// readBits 读 n 个 bit（MSB 在前）。越界返回 ok=false，调用方负责停止。
func (r *imgBitReader) readBits(n int) (int, bool) {
	v := 0
	for i := 0; i < n; i++ {
		if r.pos >= len(r.data) {
			return 0, false
		}
		v = v<<1 | int((r.data[r.pos]>>(7-r.bit))&1)
		r.bit++
		if r.bit == 8 {
			r.bit = 0
			r.pos++
		}
	}
	return v, true
}
