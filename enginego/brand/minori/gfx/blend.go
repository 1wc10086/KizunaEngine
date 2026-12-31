package gfx

import "strings"

// BlendMode 对应 Rust 参考 gpu.rs 的 SpriteBlend。
//
// GPU 上四种模式用不同的 BlendState 实现，软件合成必须逐条复现：
//
//	Normal   : color = src + dst*(1-src.a)      （PREMULTIPLIED_ALPHA_BLENDING）
//	Screen   : color = src*(1-dst) + dst        （OneMinusDst / One）
//	Multiply : color = dst * (1-a + src*a)      （fs_multiply 着色器，Zero / Src）
//	Additive : color = src + dst               （One / One）
//
// 这里 src 是预乘后的颜色（即 RGB 先乘有效 alpha a）。Surface 存储非预乘
// 像素，所以下文的 blendSpan 会在公式内部先做这一步乘法，而不是忽略 alpha。
// Normal 的目标端与 GPU 渲染目标一样按预乘语义处理：半透明源落在全透明
// 目标上时 RGB 会随 alpha 衰减；实际合成通常已在 opaque 背景上进行。
type BlendMode uint8

const (
	BlendNormal BlendMode = iota
	BlendScreen
	BlendMultiply
	BlendAdditive
)

// BlendForName 按原程序 0x41cee0 的资源名后缀规则选择混合模式：
// _sc.png 滤色、_ml.png 正片叠底、_ad.png 加法，其余为 Normal。
func BlendForName(name string) BlendMode {
	base := name
	if i := strings.LastIndexAny(base, "/\\"); i >= 0 {
		base = base[i+1:]
	}
	if len(base) < 7 {
		return BlendNormal
	}
	switch strings.ToLower(base[len(base)-7:]) {
	case "_sc.png":
		return BlendScreen
	case "_ml.png":
		return BlendMultiply
	case "_ad.png":
		return BlendAdditive
	}
	return BlendNormal
}

// mul255 计算 round(a*b/255)，a、b ∈ [0,255]。
//
// 定点公式在 x = a*b ≤ 255*255 时等价于四舍五入除法，内层循环因此不需要
// 真正的除法指令（ARM64 上整数除法很慢）。见 benchmark 里的热点说明。
func mul255(a, b uint32) uint32 {
	t := a*b + 128
	return (t + (t >> 8)) >> 8
}

// blendSpan 把一行 RGBA8888（非预乘）源像素按 BlendMode 合成到 dst 上，
// n 是像素数，alpha 是调用方给的额外透明度（0..255）。
//
// 和 GPU 一致：Normal 会同时更新目标 alpha；Screen/Multiply/Additive 的
// alpha 因子是 Zero/One，目标 alpha 保持不变。switch 放在行循环之外，
// 每个像素只走一条已确定的分支。
func blendSpan(dst, src []byte, n int, alpha uint8, mode BlendMode) {
	if n <= 0 || alpha == 0 {
		return
	}
	a := uint32(alpha)
	switch mode {
	case BlendNormal:
		for i := 0; i < n; i++ {
			o := i * 4
			sa := mul255(uint32(src[o+3]), a)
			if sa == 0 {
				continue
			}
			if sa == 255 {
				// 不透明覆盖是最常见的情形，直接拷贝。
				dst[o] = src[o]
				dst[o+1] = src[o+1]
				dst[o+2] = src[o+2]
				dst[o+3] = 255
				continue
			}
			inv := 255 - sa
			dst[o] = uint8(mul255(uint32(src[o]), sa) + mul255(uint32(dst[o]), inv))
			dst[o+1] = uint8(mul255(uint32(src[o+1]), sa) + mul255(uint32(dst[o+1]), inv))
			dst[o+2] = uint8(mul255(uint32(src[o+2]), sa) + mul255(uint32(dst[o+2]), inv))
			dst[o+3] = uint8(sa + mul255(uint32(dst[o+3]), inv))
		}
	case BlendScreen:
		for i := 0; i < n; i++ {
			o := i * 4
			sa := mul255(uint32(src[o+3]), a)
			if sa == 0 {
				continue
			}
			for c := 0; c < 3; c++ {
				m := mul255(uint32(src[o+c]), sa)
				dst[o+c] = uint8(uint32(dst[o+c]) + mul255(m, 255-uint32(dst[o+c])))
			}
		}
	case BlendMultiply:
		for i := 0; i < n; i++ {
			o := i * 4
			sa := mul255(uint32(src[o+3]), a)
			if sa == 0 {
				continue
			}
			base := 255 - sa
			for c := 0; c < 3; c++ {
				f := base + mul255(uint32(src[o+c]), sa)
				dst[o+c] = uint8(mul255(uint32(dst[o+c]), f))
			}
		}
	case BlendAdditive:
		for i := 0; i < n; i++ {
			o := i * 4
			sa := mul255(uint32(src[o+3]), a)
			if sa == 0 {
				continue
			}
			for c := 0; c < 3; c++ {
				v := uint32(dst[o+c]) + mul255(uint32(src[o+c]), sa)
				if v > 255 {
					v = 255
				}
				dst[o+c] = uint8(v)
			}
		}
	}
}
