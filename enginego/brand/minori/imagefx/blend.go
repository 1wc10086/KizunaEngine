package imagefx

import (
	"math"

	"kizuna/enginego/brand/minori/gfx"
)

// gradient 把 1 像素宽的渐变素材（sc_*.png / or_*.png）按扫描线取色。
//
// 渐变比图层矮时，原程序先建一张与图层等高的临时渐变，上方用渐变第 (0,0)
// 像素补齐。取色按底端对齐：图层最后一行对应渐变最后一行；立绘再减去底边
// 裁切量。原程序对 600 高以内的图正是这样取的；更高的图（800x1200 的竖长
// 背景配 _1200p 渐变）字面公式会越界，素材另配了 611/621/1201 高的渐变，
// 说明本意就是底端对齐，这里统一按底端对齐处理。
type gradient struct {
	img *gfx.Image
}

// pixel 返回渐变第 row 行的 RGB（0 号列），越界时夹到首/末行。
func (g *gradient) pixel(row int64) [3]byte {
	im := g.img
	if im == nil || im.W <= 0 || im.H <= 0 || !im.Valid() {
		return [3]byte{}
	}
	h := int64(im.H)
	if row < 0 {
		row = 0
	} else if row > h-1 {
		row = h - 1
	}
	i := int(row) * im.W * 4
	return [3]byte{im.RGBA[i], im.RGBA[i+1], im.RGBA[i+2]}
}

// rowColor 返回图层第 r 行（共 h 行，底边裁切 ob）对应的渐变颜色。
func (g *gradient) rowColor(r, h, ob int64) [3]byte {
	if g.img == nil {
		return [3]byte{}
	}
	t := int64(g.img.H)
	tmpH := t
	if h > tmpH {
		tmpH = h
	}
	pad := tmpH - t
	gr := tmpH - h - ob + r
	if gr < pad {
		return g.pixel(0)
	}
	return g.pixel(gr - pad)
}

// blendRows 按扫描线把渐变颜色 f(渐变, 像素) 混进 img。logicalH 决定渐变
// 被拉伸的逻辑行数，立绘的底边裁切由 ob 传入；alpha 为 0 的像素不处理。
func blendRows(img, grad *gfx.Image, ob int64, f func(s, d byte) byte) {
	if grad == nil || grad.W == 0 || grad.H == 0 {
		return
	}
	if img == nil || !img.Valid() {
		return
	}
	g := &gradient{img: grad}
	w, h := img.W, img.H
	dens := float32(h) / maxF32(img.LogicalH, 1)
	logicalH := roundToI64(img.LogicalH)
	for y := 0; y < h; y++ {
		r := int64(float32(y) / maxF32(dens, 0.01))
		c := g.rowColor(r, logicalH, ob)
		row := img.RGBA[y*w*4 : (y+1)*w*4]
		for x := 0; x+3 < len(row); x += 4 {
			if row[x+3] == 0 {
				continue
			}
			row[x] = f(c[0], row[x])
			row[x+1] = f(c[1], row[x+1])
			row[x+2] = f(c[2], row[x+2])
		}
	}
}

// ScreenChannel 复现原程序 0x51ff70 的滤色公式：
// `255 - ((255-s)*(255-d) >> 8) - 1`。
func ScreenChannel(s, d byte) byte {
	v := 255 - ((int(255-s) * int(255-d)) >> 8) - 1
	return clampByte(int32(v))
}

// OverlayChannel 复现原程序 0x5202c0 的叠加公式。
func OverlayChannel(s, d byte) byte {
	si, di := int32(s), int32(d)
	if di < 128 {
		v := ((si*di + 255) >> 8) & 0xff
		return clampByte(2 * v)
	}
	v := (((255-si)*(255-di) + 255) >> 8) & 0xff
	return clampByte(255 - minI32(2*v, 255))
}

func minI32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

// maxF32 与 Rust f32::max 一致：一方为 NaN 时返回另一方。
func maxF32(a, b float32) float32 {
	if a != a {
		return b
	}
	if b != b {
		return a
	}
	if a > b {
		return a
	}
	return b
}

// roundToI64 对应 Rust `logical_h.round() as i64`：四舍五入（.5 远离 0），
// 再按 as 转换的饱和语义夹到 int64 范围，NaN 为 0。
func roundToI64(v float32) int64 {
	f := math.Round(float64(v))
	switch {
	case math.IsNaN(f):
		return 0
	case f >= float64(math.MaxInt64):
		return math.MaxInt64
	case f <= float64(math.MinInt64):
		return math.MinInt64
	}
	return int64(f)
}

// Bake 按原程序顺序烘焙一张图层：HSV → overlay → screen。前景不做 HSV；
// 立绘取底边裁切量。gradient 取渐变素材，返回 nil 时跳过对应一步。
// base 不会被修改。
func Bake(base *gfx.Image, fx LayerFx, gradient func(string) *gfx.Image) *gfx.Image {
	if base == nil {
		return nil
	}
	img := cloneImage(base)
	if fx.Kind != LayerForeground {
		ApplyHSV(img.RGBA, fx.Sat, fx.Val)
	}
	var ob int64
	if fx.Kind == LayerStand {
		ob = int64(base.Offsets[3])
	}
	if fx.Overlay != "" {
		if g := lookupGradient(gradient, fx.Overlay); g != nil {
			blendRows(img, g, ob, OverlayChannel)
		}
	}
	if fx.Screen != "" {
		if g := lookupGradient(gradient, fx.Screen); g != nil {
			blendRows(img, g, ob, ScreenChannel)
		}
	}
	return img
}

func lookupGradient(lookup func(string) *gfx.Image, name string) *gfx.Image {
	if lookup == nil {
		return nil
	}
	return lookup(name)
}

// cloneImage 复制图像与像素缓冲，避免烘焙改到缓存里的原图。
func cloneImage(src *gfx.Image) *gfx.Image {
	dst := *src
	if src.RGBA != nil {
		dst.RGBA = append([]byte(nil), src.RGBA...)
	}
	return &dst
}
