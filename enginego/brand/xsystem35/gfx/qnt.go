// qnt.go 对应上游 src/qnt.c / qnt.h：QNT CG（zlib 压缩的 24bpp + 可选 8bpp alpha）。
//
// 实现范围：两代 QNT 头（版本 0 固定 48 字节头；版本 1 的头长度放在偏移 8）、
// zlib 解压、2x2 块重排、PNG 风格的 Sub/Up/Average 反滤波，以及 alpha 平面
// 的反滤波。
//
// 与 cg.go 的边界：格式探测由 CheckCGFormat 调用 QntCheckfmt，分派在 cg.go。
//
// 本文件是 xsystem35（GPL-2.0-or-later）的移植，同样按 GPL-2.0-or-later 分发。

package gfx

import (
	"bytes"
	"compress/zlib"
	"io"
)

// qntHeader 对应 qnt.h 的 qnt_header。
type qntHeader struct {
	hdrSize   int // 头长度
	x0        int // 显示位置 x
	y0        int // 显示位置 y
	width     int
	height    int
	bpp       int
	rsv       int
	pixelSize int // 压缩后的像素数据长度
	alphaSize int // 压缩后的 alpha 数据长度
}

// qntExtractHeader 对应 qnt.c 的 extract_header。
// 偏移 4 的保留字段为 0 时是老版本：头固定 48 字节，字段从偏移 8 开始；
// 否则偏移 8 是头长度，字段整体后移 4 字节。
func qntExtractHeader(b []byte) (*qntHeader, bool) {
	if len(b) < 8 {
		return nil, false
	}
	q := &qntHeader{}
	if cgGetDW(b, 4) == 0 {
		if len(b) < 40 {
			return nil, false
		}
		q.hdrSize = 48
		q.x0 = cgGetDW(b, 8)
		q.y0 = cgGetDW(b, 12)
		q.width = cgGetDW(b, 16)
		q.height = cgGetDW(b, 20)
		q.bpp = cgGetDW(b, 24)
		q.rsv = cgGetDW(b, 28)
		q.pixelSize = cgGetDW(b, 32)
		q.alphaSize = cgGetDW(b, 36)
	} else {
		if len(b) < 44 {
			return nil, false
		}
		q.hdrSize = cgGetDW(b, 8)
		q.x0 = cgGetDW(b, 12)
		q.y0 = cgGetDW(b, 16)
		q.width = cgGetDW(b, 20)
		q.height = cgGetDW(b, 24)
		q.bpp = cgGetDW(b, 28)
		q.rsv = cgGetDW(b, 32)
		q.pixelSize = cgGetDW(b, 36)
		q.alphaSize = cgGetDW(b, 40)
	}
	return q, true
}

// QntCheckfmt 对应 qnt_checkfmt：只认开头 3 个魔数字节。
func QntCheckfmt(data []byte) bool {
	return len(data) >= 3 && data[0] == 'Q' && data[1] == 'N' && data[2] == 'T'
}

// qntInflate 把 zlib 流解压进固定大小的 dst，对应上游 uncompress()。
// 上游要求整个流能放进 dst；输出比 dst 短时 uncompress 也算成功（剩余缓冲区
// 是未初始化内存），Go 的 make 已清零，行为是确定的。
// 返回 false 表示流损坏或输出超过 dst。
func qntInflate(dst, src []byte) bool {
	zr, err := zlib.NewReader(bytes.NewReader(src))
	if err != nil {
		return false
	}
	defer zr.Close()
	if len(dst) > 0 {
		if _, err := io.ReadFull(zr, dst); err == io.ErrUnexpectedEOF {
			// 可能是“流完整但比 dst 短”，也可能是流被截断：再读一次区分，
			// 完整流在这里返回 io.EOF，截断流返回同样的错误。
			var one [1]byte
			if n, e := zr.Read(one[:]); n == 0 && e == io.EOF {
				return true
			}
			return false
		} else if err != nil {
			return false
		}
	}
	// 确认没有多余输出：上游 uncompress 在输出放不下时失败。
	var extra [1]byte
	if n, _ := zr.Read(extra[:]); n != 0 {
		return false
	}
	return true
}

// QntExtract 对应 qnt_extract。
func QntExtract(data []byte) (*CG, bool) {
	q, ok := qntExtractHeader(data)
	if !ok || q.width < 0 || q.height < 0 || q.hdrSize < 0 {
		return nil, false
	}
	w, h := q.width, q.height
	if !cgCheckSize(w, h, 3) {
		return nil, false
	}
	if q.hdrSize > len(data) {
		return nil, false
	}
	if q.pixelSize < 0 || q.hdrSize+q.pixelSize > len(data) {
		return nil, false
	}
	// QNT 以 2x2 块为单位压缩，宽高是奇数时按下一个偶数解压。
	pw := (w + 1) &^ 1
	ph := (h + 1) &^ 1

	cg := cgNew(CGQNT, q.x0, q.y0, w, h, 24)
	cg.Pic = make([]byte, w*h*3)

	raw := make([]byte, pw*ph*3)
	if !qntInflate(raw, data[q.hdrSize:q.hdrSize+q.pixelSize]) {
		return nil, false
	}
	qntDecodePixel(cg.Pic, raw, w, h)
	// 上游的 24bpp 数据是 RGB；CG 统一用 BGR（小端 24 位 = 0xRRGGBB）。
	qntSwapRB(cg.Pic)

	if q.alphaSize != 0 {
		if q.alphaSize < 0 || q.hdrSize+q.pixelSize+q.alphaSize > len(data) {
			return nil, false
		}
		araw := make([]byte, pw*ph)
		if !qntInflate(araw, data[q.hdrSize+q.pixelSize:q.hdrSize+q.pixelSize+q.alphaSize]) {
			return nil, false
		}
		cg.Alpha = make([]byte, w*h)
		qntDecodeAlpha(cg.Alpha, araw, w, h)
	}
	return cg, true
}

// qntSwapRB 交换每像素的 R/B，把上游的 RGB 布局变成 CG 统一的 BGR。
func qntSwapRB(pic []byte) {
	for i := 0; i+2 < len(pic); i += 3 {
		pic[i], pic[i+2] = pic[i+2], pic[i]
	}
}

// qntDecodePixel 对应 qnt.c 的 extract_pixel。
//
// 位布局：解压后的 raw 按 2x2 像素块排列，每个块 4 字节，一次只描述一个
// 颜色通道 i（i 从 2 到 0），所以同一块会被遍历 3 遍。块内顺序是
// (y,x) (y+1,x) (y,x+1) (y+1,x+1)。重排完之后再按 PNG 的 Sub/Up/Average
// 规则做反滤波：第一行只做左邻差分，其余像素是 (上+左)/2 的差分。
func qntDecodePixel(pic, raw []byte, w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	j := 0
	for i := 2; i >= 0; i-- {
		y := 0
		for ; y < h-1; y += 2 {
			x := 0
			for ; x < w-1; x += 2 {
				pic[(y*w+x)*3+i] = raw[j]
				pic[((y+1)*w+x)*3+i] = raw[j+1]
				pic[(y*w+x+1)*3+i] = raw[j+2]
				pic[((y+1)*w+x+1)*3+i] = raw[j+3]
				j += 4
			}
			// 宽度为奇数：最后一个 2x1 块只写左列。
			if x != w {
				pic[(y*w+x)*3+i] = raw[j]
				pic[((y+1)*w+x)*3+i] = raw[j+1]
				j += 4
			}
		}
		// 高度为奇数：最后一行单独成块。
		if y != h {
			x := 0
			for ; x < w-1; x += 2 {
				pic[(y*w+x)*3+i] = raw[j]
				pic[(y*w+x+1)*3+i] = raw[j+2]
				j += 4
			}
			if x != w {
				pic[(y*w+x)*3+i] = raw[j]
				j += 4
			}
		}
	}
	// 水平方向 Sub 反滤波：pic[x] = pic[x-1] - pic[x]。
	if w > 1 {
		for x := 1; x < w; x++ {
			for c := 0; c < 3; c++ {
				pic[x*3+c] = pic[(x-1)*3+c] - pic[x*3+c]
			}
		}
	}
	// 垂直方向：第一列是 Up，其余是 Average。
	if h > 1 {
		for y := 1; y < h; y++ {
			for c := 0; c < 3; c++ {
				pic[(y*w)*3+c] = pic[((y-1)*w)*3+c] - pic[(y*w)*3+c]
			}
			for x := 1; x < w; x++ {
				for c := 0; c < 3; c++ {
					py := pic[((y-1)*w+x)*3+c]
					px := pic[(y*w+x-1)*3+c]
					pic[(y*w+x)*3+c] = byte(((int(py) + int(px)) >> 1) - int(pic[(y*w+x)*3+c]))
				}
			}
		}
	}
}

// qntDecodeAlpha 对应 qnt.c 的 extract_alpha。
// 与像素平面不同，alpha 的解压流已经按 2x2 块重排成单个字节序列：
// 第一个像素是原值，之后每个像素是 (左+上)/2 的差分；宽度为奇数时
// 每行还有 1 字节填充（2x2 块的另一半）。
func qntDecodeAlpha(pic, raw []byte, w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	i := 0
	pic[0] = raw[i]
	i++
	for x := 1; x < w; x++ {
		pic[x] = pic[x-1] - raw[i]
		i++
	}
	if w%2 != 0 {
		i++
	}
	if h > 1 {
		for y := 1; y < h; y++ {
			pic[y*w] = pic[(y-1)*w] - raw[i]
			i++
			for x := 1; x < w; x++ {
				pax := pic[y*w+x-1]
				pay := pic[(y-1)*w+x]
				pic[y*w+x] = byte(((int(pax) + int(pay)) >> 1) - int(raw[i]))
				i++
			}
			if w%2 != 0 {
				i++
			}
		}
	}
}
