// Package imagefx 移植自 Rust 参考 crates/engine/src/image_fx.rs：把
// .HSVfilter / .overlay / .screen 的效果烘焙进 Minori 舞台图层。
//
// 依据 ef - the first tale 的 exe：三条指令只改保存的参数（并预载渐变图），
// 真正生效是在 .stage 载入图层时把效果烘焙进图片（0x504260）。处理顺序固定为
// HSV（0x51f430）→ overlay（0x5202c0）→ screen（0x51ff70）；前景只套
// overlay/screen 的前景值、不做 HSV，背景（含事件 CG）套背景值，立绘套立绘值。
//
// 舞台层的图名在载入时换成带参数的派生名（Decorate），FxResourceStore 收到
// 派生名时取原图按原程序公式在 CPU 上算一遍并缓存。这样转场时旧画面保持旧效果、
// 读档重建舞台也能得到同样的图，渲染端不需要知道滤镜的存在。
package imagefx

import (
	"strconv"
	"strings"
)

// Mark 是派生图名里分隔原图名与滤镜参数的字符（U+0001）；正常资源名里不会出现。
const Mark = "\x01"

// LayerKind 是舞台图层类型，决定套哪一组滤镜参数。
type LayerKind uint8

const (
	// LayerForeground 前景：只套 overlay/screen 的前景值，不做 HSV。
	LayerForeground LayerKind = iota
	// LayerBackground 背景（含事件 CG）。
	LayerBackground
	// LayerStand 立绘。
	LayerStand
)

// LayerFx 是一张舞台图层要烘焙的滤镜。
type LayerFx struct {
	Kind LayerKind
	// Sat、Val 是 .HSVfilter 的 S、V（H 被原程序忽略，见 ApplyHSV）。
	Sat int32
	Val int32
	// Overlay、Screen 是渐变素材名；空串表示不做该步。
	Overlay string
	Screen  string
}

// IsIdentity 报告滤镜是否不改变画面。前景本来就不做 HSV，因此
// 只要没有 overlay/screen 就是恒等；其他图层还要求 S、V 都为 0。
func (fx LayerFx) IsIdentity() bool {
	return fx.Overlay == "" &&
		fx.Screen == "" &&
		(fx.Kind == LayerForeground || (fx.Sat == 0 && fx.Val == 0))
}

// Encode 把滤镜编码成派生名里的参数段：`F|sat|val|overlay|screen`，
// 其中首字母 F/B/S 分别对应前景、背景、立绘。
func (fx LayerFx) Encode() string {
	k := "?"
	switch fx.Kind {
	case LayerForeground:
		k = "F"
	case LayerBackground:
		k = "B"
	case LayerStand:
		k = "S"
	}
	return k + "|" +
		strconv.FormatInt(int64(fx.Sat), 10) + "|" +
		strconv.FormatInt(int64(fx.Val), 10) + "|" +
		fx.Overlay + "|" + fx.Screen
}

// Decode 解析 Encode 的结果。格式不对（未知图层类型、S/V 非 i32 数字、
// 段数不足）时返回 ok=false；与原程序一致，多余的 `|` 段会被忽略。
func Decode(spec string) (fx LayerFx, ok bool) {
	parts := strings.Split(spec, "|")
	if len(parts) < 5 {
		return LayerFx{}, false
	}
	var kind LayerKind
	switch parts[0] {
	case "F":
		kind = LayerForeground
	case "B":
		kind = LayerBackground
	case "S":
		kind = LayerStand
	default:
		return LayerFx{}, false
	}
	sat, err := strconv.ParseInt(parts[1], 10, 32)
	if err != nil {
		return LayerFx{}, false
	}
	val, err := strconv.ParseInt(parts[2], 10, 32)
	if err != nil {
		return LayerFx{}, false
	}
	return LayerFx{
		Kind:    kind,
		Sat:     int32(sat),
		Val:     int32(val),
		Overlay: parts[3],
		Screen:  parts[4],
	}, true
}

// Decorate 在有滤镜时返回派生图名，没有就原样返回。空图名保持为空。
func Decorate(base string, fx LayerFx) string {
	if base == "" || fx.IsIdentity() {
		return base
	}
	return base + Mark + fx.Encode()
}

// Split 拆出派生图名里的原图名与滤镜。普通图名或非法参数段返回 ok=false。
func Split(name string) (base string, fx LayerFx, ok bool) {
	base, spec, found := strings.Cut(name, Mark)
	if !found {
		return "", LayerFx{}, false
	}
	fx, ok = Decode(spec)
	if !ok {
		return "", LayerFx{}, false
	}
	return base, fx, true
}

// BaseName 返回派生图名对应的原图名（普通图名原样返回）。
func BaseName(name string) string {
	base, _, _ := strings.Cut(name, Mark)
	return base
}
