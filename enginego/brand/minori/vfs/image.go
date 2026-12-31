package vfs

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"strconv"
	"strings"

	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/gfx"
)

// pngSignature 是 PNG 文件头。
var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// pngOffsetKeys 把 PNG 文本块关键字映射到裁剪边距下标。
var pngOffsetKeys = map[string]int{"ol": 0, "or": 1, "ot": 2, "ob": 3}

// DecodePNG 解码 PNG 为 RGBA8888 非预乘位图。
//
// 除像素外还读取 tEXt/zTXt 里的 ol/or/ot/ob 裁剪边距（Musica 立绘使用）。
// 逻辑尺寸默认等于像素尺寸。
func DecodePNG(data []byte) (*gfx.Image, error) {
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	bounds := decoded.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width < 0 || height < 0 {
		return nil, fmt.Errorf("png: 尺寸无效")
	}
	rgba := make([]byte, 0, width*height*4)
	switch source := decoded.(type) {
	case *image.NRGBA:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			start := source.PixOffset(bounds.Min.X, y)
			rgba = append(rgba, source.Pix[start:start+width*4]...)
		}
	case *image.Gray:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				v := source.Pix[source.PixOffset(x, y)]
				rgba = append(rgba, v, v, v, 255)
			}
		}
	default:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				pixel := color.NRGBAModel.Convert(decoded.At(x, y)).(color.NRGBA)
				rgba = append(rgba, pixel.R, pixel.G, pixel.B, pixel.A)
			}
		}
	}
	return &gfx.Image{
		RGBA:     rgba,
		W:        width,
		H:        height,
		LogicalW: float32(width),
		LogicalH: float32(height),
		Offsets:  pngTextOffsets(data),
	}, nil
}

// pngTextOffsets 从 tEXt/zTXt 块读取裁剪边距。
//
// 只解析元数据，不参与像素解码；块长度来自文件本身，
// 因此每一步都先检查剩余长度，损坏的 PNG 不会越界读。
func pngTextOffsets(data []byte) [4]int32 {
	var offsets [4]int32
	if len(data) < 8 || !bytes.Equal(data[:8], pngSignature) {
		return offsets
	}
	position := 8
	for position+8 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[position : position+4]))
		kind := string(data[position+4 : position+8])
		start := position + 8
		if length < 0 || start > len(data)-length {
			break
		}
		chunk := data[start : start+length]
		switch kind {
		case "tEXt":
			if key, text, ok := bytes.Cut(chunk, []byte{0}); ok {
				storePNGOffset(&offsets, string(key), string(text))
			}
		case "zTXt":
			key, rest, ok := bytes.Cut(chunk, []byte{0})
			if ok && len(rest) > 1 && rest[0] == 0 {
				reader, err := zlib.NewReader(bytes.NewReader(rest[1:]))
				if err == nil {
					text, err := io.ReadAll(io.LimitReader(reader, 1<<16))
					reader.Close()
					if err == nil {
						storePNGOffset(&offsets, string(key), string(text))
					}
				}
			}
		}
		position = start + length + 4
	}
	return offsets
}

// storePNGOffset 解析一个文本值；非整数或未知关键字直接忽略。
func storePNGOffset(offsets *[4]int32, key, text string) {
	index, ok := pngOffsetKeys[key]
	if !ok {
		return
	}
	value, err := strconv.ParseInt(strings.TrimSpace(text), 10, 32)
	if err != nil {
		return
	}
	offsets[index] = int32(value)
}

// CloneImage 深拷贝一张位图。
func CloneImage(source *gfx.Image) *gfx.Image {
	if source == nil {
		return nil
	}
	return &gfx.Image{
		RGBA:     append([]byte(nil), source.RGBA...),
		W:        source.W,
		H:        source.H,
		LogicalW: source.LogicalW,
		LogicalH: source.LogicalH,
		Offsets:  source.Offsets,
	}
}

// CompositeAni 把 ANI 的一帧按 alpha 合成到目标位图上。
//
// 帧坐标可以超出目标边界，超出部分被裁剪；返回是否写入过像素。
func CompositeAni(target *gfx.Image, ani *format.Ani, frame int) bool {
	if target == nil || ani == nil || frame < 0 || frame >= len(ani.Frames) {
		return false
	}
	f := ani.Frames[frame]
	x0, y0 := int(f.X), int(f.Y)
	wrote := false
	for row := 0; row < int(f.H); row++ {
		dy := y0 + row
		if dy < 0 || dy >= target.H {
			continue
		}
		for col := 0; col < int(f.W); col++ {
			dx := x0 + col
			if dx < 0 || dx >= target.W {
				continue
			}
			src := (row*int(f.W) + col) * 4
			dst := (dy*target.W + dx) * 4
			if src+4 > len(f.RGBA) || dst+4 > len(target.RGBA) {
				continue
			}
			alpha := uint32(f.RGBA[src+3])
			if alpha == 0 {
				continue
			}
			if alpha == 255 {
				copy(target.RGBA[dst:dst+4], f.RGBA[src:src+4])
			} else {
				for channel := 0; channel < 3; channel++ {
					s := uint32(f.RGBA[src+channel])
					d := uint32(target.RGBA[dst+channel])
					target.RGBA[dst+channel] = byte((s*alpha + d*(255-alpha)) / 255)
				}
				target.RGBA[dst+3] = 255
			}
			wrote = true
		}
	}
	return wrote
}

// Bitmap 解码汉化补丁里的 32 位 BMP。
//
// 原始 BI_RGB 位图保留第 4 字节（Rust 参考称“reserved alpha”）。
// bfSize 为 0 表示对原版 PAZ 纹理做逐字节 XOR 的差分图，此时必须提供原图。
// 参考：ShinkiEMU common/molebox.luau 与 common/perseus.luau（MIT）。
func Bitmap(data []byte, original *gfx.Image) (*gfx.Image, error) {
	if len(data) < 54 || string(data[:2]) != "BM" {
		return nil, fmt.Errorf("汉化图像不是 BMP")
	}
	u16 := func(at int) uint16 { return binary.LittleEndian.Uint16(data[at : at+2]) }
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(data[at : at+4]) }
	if u32(10) != 54 || u32(14) != 40 || u16(26) != 1 || u16(28) != 32 || u32(30) != 0 {
		return nil, fmt.Errorf("不支持的汉化 BMP 布局")
	}
	width := int32(u32(18))
	signedHeight := int32(u32(22))
	if signedHeight == math.MinInt32 {
		return nil, fmt.Errorf("BMP 高度溢出")
	}
	height := signedHeight
	if height < 0 {
		height = -height
	}
	if width <= 0 || height <= 0 || int64(width)*int64(height) > 16*1024*1024 {
		return nil, fmt.Errorf("BMP 尺寸超过边界")
	}
	w, h := int(width), int(height)
	pixels := w * h * 4
	if len(data) < 54+pixels {
		return nil, fmt.Errorf("BMP 像素数据截断")
	}
	tail := len(data) - (54 + pixels)
	delta := u32(2) == 0
	validTail := tail == 0 || (!delta && tail == 2 && data[len(data)-2] == 0 && data[len(data)-1] == 0)
	validSize := delta || int(u32(2)) == len(data)
	if !validTail || !validSize {
		return nil, fmt.Errorf("BMP 数据长度不匹配")
	}
	if size := u32(34); size != 0 && int(size) != pixels+tail {
		return nil, fmt.Errorf("BMP 像素长度字段不匹配")
	}
	offsets := [4]int32{}
	if original != nil {
		offsets = original.Offsets
	}
	rgba := make([]byte, pixels)
	if delta {
		if original == nil {
			return nil, fmt.Errorf("汉化 XOR 图像缺少原始 PAZ 图像")
		}
		if original.W != w || original.H != h || len(original.RGBA) != pixels {
			return nil, fmt.Errorf("汉化 XOR 与原始图像尺寸不符")
		}
		copy(rgba, original.RGBA)
	}
	for y := 0; y < h; y++ {
		row := y
		if signedHeight > 0 {
			row = h - 1 - y
		}
		for x := 0; x < w; x++ {
			src := 54 + (row*w+x)*4
			dst := (y*w + x) * 4
			for channel, source := range [4]int{2, 1, 0, 3} {
				value := data[src+source]
				if delta {
					rgba[dst+channel] ^= value
				} else {
					rgba[dst+channel] = value
				}
			}
		}
	}
	return &gfx.Image{
		RGBA:     rgba,
		W:        w,
		H:        h,
		LogicalW: float32(w),
		LogicalH: float32(h),
		Offsets:  offsets,
	}, nil
}
