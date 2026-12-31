// jpeg.go 对应上游 src/jpeg.c：JPEG CG。
//
// 上游嵌入 nanojpeg 并关闭双三次色度滤波；本移植改用标准库 image/jpeg。
// 两者的共同点：输出都是 24bpp RGB，所以这里再做一次 RGB -> BGR，
// 与 CG 的统一像素布局对齐（见 cg.go）。
// 上游明确拒绝灰度 JPEG（njIsColor），这里用 ColorModel 保持同样语义。
//
// 本文件是 xsystem35（GPL-2.0-or-later）的移植，同样按 GPL-2.0-or-later 分发。

package gfx

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
)

// JpegCheckfmt 对应 jpeg_checkfmt：SOI 标记。
func JpegCheckfmt(data []byte) bool {
	return len(data) >= 2 && data[0] == 0xff && data[1] == 0xd8
}

// jpegDimensions 在真正解码前从 SOF 段读出宽高。
// 标准库解码器会先按头里的尺寸分配整块图像；损坏文件声明 65535x65535
// 时会直接 OOM。先探测再按 cgCheckSize 拒绝，保证不会 panic/OOM。
func jpegDimensions(data []byte) (w, h int, ok bool) {
	if len(data) < 2 || data[0] != 0xff || data[1] != 0xd8 {
		return 0, 0, false
	}
	i := 2
	for i+1 < len(data) {
		if data[i] != 0xff {
			return 0, 0, false
		}
		// 标记前可以有多个 0xff 填充字节。
		for i < len(data) && data[i] == 0xff {
			i++
		}
		if i >= len(data) {
			return 0, 0, false
		}
		m := data[i]
		i++
		switch {
		case m == 0x01 || (m >= 0xd0 && m <= 0xd8):
			// 无长度字段的标记（TEM/RSTn/SOI）。
			continue
		case m == 0xd9 || m == 0xda:
			// 到 EOI/SOS 还没见到 SOF，无法探测。
			return 0, 0, false
		}
		if i+2 > len(data) {
			return 0, 0, false
		}
		l := int(data[i])<<8 | int(data[i+1])
		if l < 2 || i+l > len(data) {
			return 0, 0, false
		}
		// SOF0..SOF15，排除 DHT(0xc4)、JPG(0xc8)、DAC(0xcc)。
		if m >= 0xc0 && m <= 0xcf && m != 0xc4 && m != 0xc8 && m != 0xcc {
			if l < 7 {
				return 0, 0, false
			}
			// 段内：精度(1) 高(2) 宽(2) 分量数(1)。
			h = int(data[i+3])<<8 | int(data[i+4])
			w = int(data[i+5])<<8 | int(data[i+6])
			return w, h, true
		}
		i += l
	}
	return 0, 0, false
}

// JpegExtract 对应 jpeg_extract。
func JpegExtract(data []byte) (*CG, bool) {
	w, h, ok := jpegDimensions(data)
	if !ok || !cgCheckSize(w, h, 4) {
		return nil, false
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	// 上游：灰色 JPEG 不支持（njIsColor() == false 时直接返回 NULL）。
	// 标准库把灰度 JPEG 解成 *image.Gray；这里用类型断言判断，
	// 不能比较 color.Model 接口（它的动态类型是函数，== 会 panic）。
	if _, gray := img.(*image.Gray); gray {
		return nil, false
	}
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	if !cgCheckSize(w, h, 4) {
		return nil, false
	}
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	cg := cgNew(CGJPEG, 0, 0, w, h, 24)
	cg.Pic = make([]byte, w*h*3)
	for i := 0; i < w*h; i++ {
		cg.Pic[i*3] = rgba.Pix[i*4+2]   // B
		cg.Pic[i*3+1] = rgba.Pix[i*4+1] // G
		cg.Pic[i*3+2] = rgba.Pix[i*4]   // R
	}
	return cg, true
}
