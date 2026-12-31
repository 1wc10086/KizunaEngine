// Package buffer 是 AVG32 的 PDT 缓冲与像素合成（对应 Rust crates/avg32/src/buffer.rs）。
//
// AVG32 把每个编号图形缓冲存成"打包 RGB + 独立 8 位掩码平面"。带掩码的
// PDT 解出来的颜色已经按掩码预乘，所以合成公式是
// `dst = src + dst * (256 - mask) / 256`，而不是普通的 straight-alpha 混合。
package buffer

import "kizuna/enginego/brand/avg32/pdt"

const (
	Avg32Width  = 640
	Avg32Height = 480
	ScreenW     = int32(Avg32Width)
	ScreenH     = int32(Avg32Height)
)

// PdtBuffer 是一个编号图形缓冲。
type PdtBuffer struct {
	Width  int
	Height int
	// RGB 是按行排列的 R,G,B 三元组。
	RGB []byte
	// Mask 是每像素一个字节的掩码；255 表示完全不透明。
	Mask []byte
}

// New 分配一个缓冲：新建的 AVG32 缓冲是黑色、掩码全不透明的。
func New(width, height int) *PdtBuffer {
	if width < 0 {
		width = 0
	}
	if height < 0 {
		height = 0
	}
	mask := make([]byte, width*height)
	for i := range mask {
		mask[i] = 255
	}
	return &PdtBuffer{
		Width:  width,
		Height: height,
		RGB:    make([]byte, width*height*3),
		Mask:   mask,
	}
}

// Clone 深拷贝缓冲。
//
// Rust 的 PdtBuffer 是 Vec，clone() 天然深拷贝；Go 的结构体赋值只复制切片头，
// 源/目标为同一槽位时会把快照和画布指向同一块内存，重叠拷贝的结果就会和
// 参考实现不同。所有"先快照再原地画"的路径都必须走 Clone。
func (b *PdtBuffer) Clone() *PdtBuffer {
	if b == nil {
		return nil
	}
	out := &PdtBuffer{Width: b.Width, Height: b.Height}
	out.RGB = append([]byte(nil), b.RGB...)
	out.Mask = append([]byte(nil), b.Mask...)
	return out
}

// Screen 建一个 640x480 的缓冲。
func Screen() *PdtBuffer { return New(Avg32Width, Avg32Height) }

// FromImage 把解码后的 PDT 转成缓冲：颜色平面原样拷贝，alpha 变成掩码。
func FromImage(image *pdt.Image) *PdtBuffer {
	width := int(image.Width)
	height := int(image.Height)
	out := New(width, height)
	count := width * height
	for index := 0; index < count; index++ {
		copy(out.RGB[index*3:index*3+3], image.RGBA[index*4:index*4+3])
		out.Mask[index] = image.RGBA[index*4+3]
	}
	return out
}

// At 返回 (x, y) 的像素下标。
func (b *PdtBuffer) At(x, y int32) int { return int(y)*b.Width + int(x) }

// Contains 判断坐标是否在缓冲内。
func (b *PdtBuffer) Contains(x, y int32) bool {
	return x >= 0 && y >= 0 && int(x) < b.Width && int(y) < b.Height
}

// Pixel 取颜色三元组。
func (b *PdtBuffer) Pixel(index int) [3]byte {
	return [3]byte{b.RGB[index*3], b.RGB[index*3+1], b.RGB[index*3+2]}
}

// SetPixel 写颜色三元组。
func (b *PdtBuffer) SetPixel(index int, colour [3]byte) {
	copy(b.RGB[index*3:index*3+3], colour[:])
}

// CopyImage 把图片贴到缓冲左上角，按两者尺寸裁剪；图片之外不动。
func (b *PdtBuffer) CopyImage(image *pdt.Image) {
	hasMask := image.HasMask
	width := min(int(image.Width), b.Width)
	height := min(int(image.Height), b.Height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			source := (y*int(image.Width) + x) * 4
			target := y*b.Width + x
			copy(b.RGB[target*3:target*3+3], image.RGBA[source:source+3])
			if hasMask {
				b.Mask[target] = image.RGBA[source+3]
			} else {
				b.Mask[target] = 255
			}
		}
	}
}

// ToRGBA 把颜色平面转成不透明 RGBA8（供呈现使用）。
func (b *PdtBuffer) ToRGBA() []byte {
	out := make([]byte, 0, b.Width*b.Height*4)
	for i := 0; i+2 < len(b.RGB); i += 3 {
		out = append(out, b.RGB[i], b.RGB[i+1], b.RGB[i+2], 255)
	}
	return out
}

// BlendPixel 按掩码合成一个预乘源像素。
func BlendPixel(source [3]byte, destination []byte, mask byte) {
	if mask == 0 {
		return
	}
	inverse := uint32(256 - uint32(mask))
	for channel := 0; channel < 3 && channel < len(destination); channel++ {
		value := uint32(source[channel]) + (inverse * uint32(destination[channel]) >> 8)
		if value > 255 {
			value = 255
		}
		destination[channel] = byte(value)
	}
}

// FadePixel 先按掩码合成，再与旧目标按 fade/256 交叉淡化。
func FadePixel(source [3]byte, under [3]byte, destination []byte, mask, fade uint32) {
	if mask == 0 {
		return
	}
	inverse := uint32(256)
	if mask < 256 {
		inverse -= mask
	} else {
		inverse = 0
	}
	if fade > 256 {
		fade = 256
	}
	for channel := 0; channel < 3 && channel < len(destination); channel++ {
		composed := (uint32(source[channel]) + (inverse * uint32(under[channel]) >> 8))
		if composed > 255 {
			composed = 255
		}
		value := (composed*fade + (256-fade)*uint32(under[channel])) >> 8
		if value > 255 {
			value = 255
		}
		destination[channel] = byte(value)
	}
}

// BlendUnder 把**目标**盖到源上（"在源下面画"），copyWithMask 用。
func BlendUnder(source [3]byte, destination []byte, destinationMask byte) {
	if destinationMask == 0 {
		copy(destination[:3], source[:])
		return
	}
	inverse := uint32(256 - uint32(destinationMask))
	for channel := 0; channel < 3 && channel < len(destination); channel++ {
		value := uint32(destination[channel]) + (inverse * uint32(source[channel]) >> 8)
		if value > 255 {
			value = 255
		}
		destination[channel] = byte(value)
	}
}

// FadeUnder 是 BlendUnder 的淡入变体。
func FadeUnder(source [3]byte, destination []byte, destinationMask byte, fade uint32) {
	if destinationMask == 0 {
		copy(destination[:3], source[:])
		return
	}
	if fade > 256 {
		fade = 256
	}
	inverse := uint32(256 - uint32(destinationMask))
	for channel := 0; channel < 3 && channel < len(destination); channel++ {
		composed := uint32(destination[channel]) + (inverse * uint32(source[channel]) >> 8)
		if composed > 255 {
			composed = 255
		}
		value := (composed*fade + (256-fade)*uint32(source[channel])) >> 8
		if value > 255 {
			value = 255
		}
		destination[channel] = byte(value)
	}
}
