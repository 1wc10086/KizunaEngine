package glyph

import (
	"image"
)

// Image 是合成后的字形层：**直 alpha**（非预乘）RGBA，行优先、自上而下。
//
// 坐标：X 左缘相对 pen 原点（右正）；Y 顶缘相对 baseline 的 y-down 坐标
// （基线以上为负）。DrawOnto 用 (penX, baseY) 作为 pen 原点/baseline 行，
// 内部加 X/Y。
type Image struct {
	Pix     []byte // RGBA, len == W*H*4, 直 alpha
	W, H    int
	X, Y    int
	Advance int32 // 1/256 px
}

// Empty 报告是否无像素。
func (im *Image) Empty() bool { return im == nil || im.W <= 0 || im.H <= 0 }

// AlphaMass 返回 alpha 总和（测试/基准用）。
func (im *Image) AlphaMass() int {
	if im == nil {
		return 0
	}
	sum := 0
	for i := 3; i < len(im.Pix); i += 4 {
		sum += int(im.Pix[i])
	}
	return sum
}

// DrawOnto 把字形层画进 dst（RGBA、直 alpha、行优先、len==dstW*dstH*4）。
//
// (penX, baseY) 是 pen 原点与 baseline 行在 dst 中的坐标；字形按
// X/Y（相对 pen/baseline）偏移。blend=false 是 DRAWMODE=0 replace（含
// alpha=0 也覆盖）；blend=true 是 DRAWMODE=1 source-over。
func (im *Image) DrawOnto(dst []byte, dstW, dstH, penX, baseY int, blend bool) {
	if im.Empty() || len(dst) < dstW*dstH*4 {
		return
	}
	for y := 0; y < im.H; y++ {
		dy := baseY + im.Y + y
		if dy < 0 || dy >= dstH {
			continue
		}
		for x := 0; x < im.W; x++ {
			dx := penX + im.X + x
			if dx < 0 || dx >= dstW {
				continue
			}
			si := (y*im.W + x) * 4
			di := (dy*dstW + dx) * 4
			sa := uint32(im.Pix[si+3])
			if !blend {
				// replace：新像素全赢（含透明）。
				dst[di+0] = im.Pix[si+0]
				dst[di+1] = im.Pix[si+1]
				dst[di+2] = im.Pix[si+2]
				dst[di+3] = byte(sa)
				continue
			}
			if sa == 0 {
				continue
			}
			if sa == 255 {
				dst[di+0] = im.Pix[si+0]
				dst[di+1] = im.Pix[si+1]
				dst[di+2] = im.Pix[si+2]
				dst[di+3] = 255
				continue
			}
			da := uint32(dst[di+3])
			outA := sa + da*(255-sa)/255
			if outA == 0 {
				dst[di+0], dst[di+1], dst[di+2], dst[di+3] = 0, 0, 0, 0
				continue
			}
			blendCh := func(s, d uint8) uint8 {
				v := (uint32(s)*sa + uint32(d)*da*(255-sa)/255) / outA
				if v > 255 {
					v = 255
				}
				return uint8(v)
			}
			dst[di+0] = blendCh(im.Pix[si+0], dst[di+0])
			dst[di+1] = blendCh(im.Pix[si+1], dst[di+1])
			dst[di+2] = blendCh(im.Pix[si+2], dst[di+2])
			dst[di+3] = byte(outA)
		}
	}
}

// RGBA 返回 *image.RGBA（直 alpha），便于宿主直接 draw.Draw。
func (im *Image) RGBA() *image.RGBA {
	if im.Empty() {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	m := image.NewRGBA(image.Rect(0, 0, im.W, im.H))
	copy(m.Pix, im.Pix)
	return m
}

// drawOntoMask 是测试辅助：把 Image 画到 mask。
func drawOntoMask(im *Image, dst *image.Alpha, penX, baseY int) {
	if im.Empty() {
		return
	}
	for y := 0; y < im.H; y++ {
		dy := baseY + im.Y + y
		if dy < 0 || dy >= dst.Bounds().Dy() {
			continue
		}
		for x := 0; x < im.W; x++ {
			dx := penX + im.X + x
			if dx < 0 || dx >= dst.Bounds().Dx() {
				continue
			}
			si := (y*im.W + x) * 4
			if im.Pix[si+3] == 0 {
				continue
			}
			di := dst.PixOffset(dx, dy)
			// source-over 近似：只用于测试观察。
			a := uint32(im.Pix[si+3])
			dst.Pix[di] = uint8((uint32(dst.Pix[di])*(255-a) + a*255) / 255)
		}
	}
}

// Run 是单行横向排版的合成结果（参考 render_run 的便利函数，不是引擎排版）。
type Run struct {
	Pix       []byte // RGBA, 直 alpha, len == W*H*4
	W, H      int
	BaselineX int // 左 pen 起点在图内的 x
	BaselineY int // baseline 行在图内的 y（y-down）
	Advance   int32
}

// DrawOnto 把整段画到 dst 的 (originX, originY)（= Run 的左上）。
func (r *Run) DrawOnto(dst []byte, dstW, dstH, originX, originY int, blend bool) {
	if r == nil || len(r.Pix) < r.W*r.H*4 {
		return
	}
	for y := 0; y < r.H; y++ {
		dy := originY + y
		if dy < 0 || dy >= dstH {
			continue
		}
		for x := 0; x < r.W; x++ {
			dx := originX + x
			if dx < 0 || dx >= dstW {
				continue
			}
			si := (y*r.W + x) * 4
			di := (dy*dstW + dx) * 4
			sa := r.Pix[si+3]
			if !blend {
				dst[di] = r.Pix[si]
				dst[di+1] = r.Pix[si+1]
				dst[di+2] = r.Pix[si+2]
				dst[di+3] = sa
				continue
			}
			if sa == 0 {
				continue
			}
			if sa == 255 {
				dst[di] = r.Pix[si]
				dst[di+1] = r.Pix[si+1]
				dst[di+2] = r.Pix[si+2]
				dst[di+3] = 255
				continue
			}
			da := uint32(dst[di+3])
			outA := uint32(sa) + da*(255-uint32(sa))/255
			if outA == 0 {
				continue
			}
			for c := 0; c < 3; c++ {
				v := (uint32(r.Pix[si+c])*uint32(sa) + uint32(dst[di+c])*da*(255-uint32(sa))/255) / outA
				if v > 255 {
					v = 255
				}
				dst[di+c] = uint8(v)
			}
			dst[di+3] = uint8(outA)
		}
	}
}

// RGBA 返回 *image.RGBA。
func (r *Run) RGBA() *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, r.W, r.H))
	copy(m.Pix, r.Pix)
	return m
}
