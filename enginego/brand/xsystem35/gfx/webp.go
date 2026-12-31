// webp.go 对应上游 src/webp.c：WebP CG。
//
// 上游用 libwebp 解码成 ARGB8888/XRGB8888，并在发现 OVER 块时递归取 ALD 里的
// 基准 CG 做透明色替换。本移植：
//   - 解码用 golang.org/x/image/webp（纯 Go）；
//   - 只解码当前数据块：基准 CG 的合成需要 ald 资源库，不属于 gfx 层，
//     由调用方的 CG 加载器负责（ExtractCG 只拿到一块数据，拿不到 DRIFILE_CG）。
//
// 输出统一成 CG 的布局：Pic 为 B,G,R；有透明像素时 Alpha 单独保存。
//
// 本文件是 xsystem35（GPL-2.0-or-later）的移植，同样按 GPL-2.0-or-later 分发。

package gfx

import (
	"bytes"
	"image"
	"image/draw"

	"golang.org/x/image/webp"
)

// WebpCheckfmt 对应 webp_checkfmt：RIFF....WEBP。
func WebpCheckfmt(data []byte) bool {
	if len(data) < 12 {
		return false
	}
	if data[0] != 'R' || data[1] != 'I' || data[2] != 'F' || data[3] != 'F' {
		return false
	}
	if data[8] != 'W' || data[9] != 'E' || data[10] != 'B' || data[11] != 'P' {
		return false
	}
	return true
}

// webpDimensions 在解码前从 RIFF 块头读出画布尺寸（VP8X/VP8/VP8L）。
// 原因同 jpegDimensions：解码器会按头里的尺寸分配内存，必须先在 gfx 层挡住
// 损坏文件声明的天文数字。
func webpDimensions(data []byte) (w, h int, ok bool) {
	if len(data) < 20 {
		return 0, 0, false
	}
	off := 12
	for off+8 <= len(data) {
		size := cgGetDW(data, off+4)
		if size < 0 || off+8+size > len(data) {
			return 0, 0, false
		}
		p := off + 8
		switch string(data[off : off+4]) {
		case "VP8X":
			// 扩展格式：1 字节 flags、3 字节保留、3 字节宽-1、3 字节高-1。
			if size < 10 {
				return 0, 0, false
			}
			w = (int(data[p+4]) | int(data[p+5])<<8 | int(data[p+6])<<16) + 1
			h = (int(data[p+7]) | int(data[p+8])<<8 | int(data[p+9])<<16) + 1
			return w, h, true
		case "VP8 ":
			// 有损：3 字节帧标签、起始码 0x9d 0x01 0x2a，然后是 14 位宽高。
			if size < 10 {
				return 0, 0, false
			}
			if data[p+3] != 0x9d || data[p+4] != 0x01 || data[p+5] != 0x2a {
				return 0, 0, false
			}
			w = (int(data[p+6]) | int(data[p+7])<<8) & 0x3fff
			h = (int(data[p+8]) | int(data[p+9])<<8) & 0x3fff
			return w, h, true
		case "VP8L":
			// 无损：0x2f 签名，随后 4 字节里低 14 位是宽-1、再 14 位是高-1。
			if size < 5 || data[p] != 0x2f {
				return 0, 0, false
			}
			bits := uint32(data[p+1]) | uint32(data[p+2])<<8 | uint32(data[p+3])<<16 | uint32(data[p+4])<<24
			w = int(bits&0x3fff) + 1
			h = int((bits>>14)&0x3fff) + 1
			return w, h, true
		}
		off = p + size
		if size%2 != 0 {
			off++ // RIFF 块按偶数字节对齐
		}
	}
	return 0, 0, false
}

// WebpExtract 对应 webp_extract 的解码部分。
func WebpExtract(data []byte) (*CG, bool) {
	w, h, ok := webpDimensions(data)
	if !ok || !cgCheckSize(w, h, 4) {
		return nil, false
	}
	img, err := webp.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	if !cgCheckSize(w, h, 4) {
		return nil, false
	}
	// 用 NRGBA 而不是 RGBA：image.RGBA 是预乘 alpha 的，半透明像素的 RGB
	// 会被乘上 alpha；上游 WebP 解出的是直通（straight）BGRA，必须保留原值。
	nrgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(nrgba, nrgba.Bounds(), img, b.Min, draw.Src)
	cg := cgNew(CGWEBP, 0, 0, w, h, 24)
	cg.Pic = make([]byte, w*h*3)
	hasAlpha := false
	for i := 0; i < w*h; i++ {
		cg.Pic[i*3] = nrgba.Pix[i*4+2]   // B（上游解码成 ARGB8888，内存里是 BGRA）
		cg.Pic[i*3+1] = nrgba.Pix[i*4+1] // G
		cg.Pic[i*3+2] = nrgba.Pix[i*4]   // R
		if nrgba.Pix[i*4+3] != 0xff {
			hasAlpha = true
		}
	}
	if hasAlpha {
		cg.Alpha = make([]byte, w*h)
		for i := range cg.Alpha {
			cg.Alpha[i] = nrgba.Pix[i*4+3]
		}
	}
	return cg, true
}
