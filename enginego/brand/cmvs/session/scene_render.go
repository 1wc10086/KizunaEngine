// 场景渲染：对应 Rust render/scene_render.rs（绘制队列组装、排序、CPU 光栅化）、
// render/scene_render/cvns.rs 的软件合成核心、render/scene_render/shader.h 的参数语义、
// render/fade.rs 的淡变层、render/capture.rs 的抓屏持有。
//
// 实现范围：普通 2D 图层 / 投影图层 / 旋转图层 / 纯色层 / 淡变层的组装与排序；
// 最近邻、双线性、带掩码与屏幕掩码的软件合成；CVNS 精灵着色（tint/alpha/additive）；
// 抓屏请求、取帧与交给场景对象。GPU 着色器打包（shader.rs 的 uniform 布局）与
// CVNS 幕布/过滤器状态机依赖本包尚未建模的宿主类型，这里只保留 CPU 合成所需的语义。
//
// 所有新符号以 sr 前缀；blit/border 等既有函数在 scene.go，不改动、不重名。
package session

import (
	"fmt"
	"math"
	"sort"

	"kizuna/enginego/brand/cmvs/format"
)

// ---------------- 混合模式（Blend） ----------------

// srBlend 对应 Rust scene_render::Blend（设备固定功能混合状态）。
type srBlend int

const (
	srBlendReplace srBlend = iota
	srBlendAlpha
	srBlendAdditive
	srBlendBlackReplace
	srBlendBlackAlpha
	srBlendBlackAdditive
)

// srSubtractWhite 对应 Blend::subtract_white：纹理减法把颜色变黑但保留 alpha。
func srSubtractWhite(b srBlend) srBlend {
	switch b {
	case srBlendReplace, srBlendBlackReplace:
		return srBlendBlackReplace
	case srBlendAlpha, srBlendBlackAlpha:
		return srBlendBlackAlpha
	default:
		return srBlendBlackAdditive
	}
}

// srAlphaMode 对应 Blend::alpha：屏幕掩码要求源 alpha 混合。
func srAlphaMode(b srBlend) srBlend {
	switch b {
	case srBlendBlackReplace, srBlendBlackAlpha, srBlendBlackAdditive:
		return srBlendBlackAlpha
	default:
		return srBlendAlpha
	}
}

// srPut 对应 Rust put：在设备混合状态下写一个目标像素（源为直通 8 位颜色）。
func srPut(target []byte, source [3]byte, alpha uint32, blend srBlend) {
	if alpha > 255 {
		alpha = 255
	}
	src := source
	switch blend {
	case srBlendBlackReplace, srBlendBlackAlpha, srBlendBlackAdditive:
		src = [3]byte{}
	}
	for c := 0; c < 3; c++ {
		s, t := uint32(src[c]), uint32(target[c])
		switch blend {
		case srBlendReplace, srBlendBlackReplace:
			target[c] = src[c]
		case srBlendAlpha, srBlendBlackAlpha:
			target[c] = byte((s*alpha + t*(255-alpha) + 127) / 255)
		case srBlendAdditive, srBlendBlackAdditive:
			v := t + (s*alpha+127)/255
			if v > 255 {
				v = 255
			}
			target[c] = byte(v)
		}
	}
}

// ---------------- 图层与渲染帧 ----------------

// srLayerKind 是 CPU 合成需要的图层种类（Rust Layer 枚举的子集）。
type srLayerKind int

const (
	srKindImage srLayerKind = iota
	srKindProjected
	srKindProjectedMasked
	srKindRotated
	srKindSolid
	srKindFade
	srKindBillboard
	srKindCvnsTile
	srKindCvnsTransformed
)

// srLayer 对应 Rust Layer：一个已校验的绘制命令。字段按种类复用。
type srLayer struct {
	Kind       srLayerKind
	Image      *format.Image
	Rect       [4]int64      // Image/Projected/Solid 的源矩形；Solid 为覆盖像素范围
	RectF      [4]float32    // Rotated 的源矩形（世界网格可能落在纹素分数上）
	Corner     [2]int64      // Image 的目标左上角
	Quad       [4]float32    // Projected 的 left/top/right/bottom
	Corners    [4][2]float32 // Rotated 的设备角点：TL、TR、BL、BR
	Color      [3]byte
	Alpha      uint32
	Mask       *srMaskTransition
	ScreenMask *format.Image
	Blend      srBlend
	Fade       *fadeState
	// CVNS 图块/仿射字段（cvns.rs Source::Tile / Source::Transformed）。
	CvnsRect     [4]int32 // 裁剪后的设备边界 left/top/right/bottom
	CvnsSrc      [2]int32 // 图块源起点
	CvnsSrcRect  [4]int32 // 仿射：纹理边界
	CvnsBase     [2]int64 // 仿射：左上像素的 UV，10 位小数
	CvnsStepX    [2]int64
	CvnsStepY    [2]int64
	CvnsUseAlpha bool
	Shade        srShade
}

// srChild 是挂在主条目子列表里的图层（0x14003de80 的 flag bit 1）。
type srChild struct {
	Order float32
	Layer srLayer
}

// srEntry 是主队列条目：自身图层 + 紧跟其后的子图层。
type srEntry struct {
	Order    float32
	Layer    *srLayer
	Children []srChild
}

// srRenderFrame 对应 Rust RenderFrame：与渲染设备无关的已校验逻辑帧。
type srRenderFrame struct {
	Width, Height uint32
	Clear         [4]byte
	Commands      []srLayer
	Precomposited *format.Image
}

// srRenderCPU 对应 RenderFrame::render_cpu：用可移植光栅器执行命令队列。
func (f *srRenderFrame) srRenderCPU() (*format.Image, error) {
	if f.Precomposited != nil {
		return rasterCloneImage(f.Precomposited), nil
	}
	count := uint64(f.Width) * uint64(f.Height)
	if f.Width == 0 || f.Height == 0 || count > uint64(rasterMaxPayload)/4 {
		return nil, fmt.Errorf("invalid scene surface dimensions")
	}
	pixels := make([]byte, count*4)
	for i := 0; i < len(pixels); i += 4 {
		pixels[i] = f.Clear[0]
		pixels[i+1] = f.Clear[1]
		pixels[i+2] = f.Clear[2]
		pixels[i+3] = f.Clear[3]
	}
	for i := range f.Commands {
		srDraw(pixels, f.Width, f.Height, &f.Commands[i])
	}
	return &format.Image{W: int(f.Width), H: int(f.Height), RGBA: pixels}, nil
}

// srClearRGBA 把 0x00RRGGBB 清屏色转成 RGBA，alpha 恒为不透明。
func srClearRGBA(color uint32) [4]byte {
	return [4]byte{byte(color >> 16), byte(color >> 8), byte(color), 255}
}

// ---------------- 掩码过渡 ----------------

// srMaskTransition 对应 render/scene/mask.rs 的像素着色路径：
// 掩码纹理的绿色通道经 256 项覆盖率表缩放对象 alpha。
type srMaskTransition struct {
	Put     bool
	Slot    uint8
	Ramp    uint32
	Width   uint32
	Elapsed uint32
	Mask    *format.Image
}

// srDuration 对应 MaskTransition::duration（ramp.wrapping_add(width)）。
func (m *srMaskTransition) srDuration() uint32 { return m.Ramp + m.Width }

// srProgress 对应 progress：0..=2 的进度，结束时直接返回端点（避免除零）。
func (m *srMaskTransition) srProgress() float32 {
	duration := m.srDuration()
	if m.Elapsed >= duration {
		if m.Put {
			return 2.0
		}
		return 0.0
	}
	ratio := float32(m.Elapsed) / float32(duration) * 2.0
	if m.Put {
		return ratio
	}
	return 2.0 - ratio
}

// srCoverageAt 对应 coverage_at：阈值前为 0，越过阈值后线性到 1。
func (m *srMaskTransition) srCoverageAt(green uint8, progress float32) float32 {
	value := float32(green) / 255.0
	threshold := value
	if !m.Put {
		threshold = 1.0 - value
	}
	if threshold-progress >= 0.0 {
		return 0.0
	}
	return rasterMinF32(progress-threshold, 1.0)
}

// srCoverage 对应 coverage。
func (m *srMaskTransition) srCoverage(green uint8) float32 {
	return m.srCoverageAt(green, m.srProgress())
}

// srFillCoverage 一次填满 256 项绿通道查表。
func (m *srMaskTransition) srFillCoverage(out *[256]float32) {
	progress := m.srProgress()
	for green := 0; green < 256; green++ {
		out[green] = m.srCoverageAt(uint8(green), progress)
	}
}

// srAdvance 对应 advance：推进后钳制到总时长；返回是否完成。
func (m *srMaskTransition) srAdvance(delta uint32) bool {
	m.Elapsed += delta
	duration := m.srDuration()
	if m.Elapsed < duration {
		return false
	}
	m.Elapsed = duration
	return true
}

// srTransitionSampler 对应 Rust TransitionSampler：按源图归一化 UV 采样掩码，
// 含裁剪偏移。
type srTransitionSampler struct {
	pixels   []byte
	size     [2]int
	scale    [2]float32
	coverage [256]float32
}

// srNewTransitionSampler 构造采样器；image 是主图，mask 提供掩码纹理与覆盖率。
func srNewTransitionSampler(image *format.Image, mask *srMaskTransition) srTransitionSampler {
	t := srTransitionSampler{}
	if mask.Mask != nil {
		t.pixels = mask.Mask.RGBA
		t.size = [2]int{mask.Mask.W, mask.Mask.H}
	}
	mask.srFillCoverage(&t.coverage)
	if image != nil && image.W > 0 && image.H > 0 {
		t.scale = [2]float32{
			float32(t.size[0]) / float32(image.W),
			float32(t.size[1]) / float32(image.H),
		}
	}
	return t
}

// srAlpha 对应 TransitionSampler::alpha。
func (t *srTransitionSampler) srAlpha(uv [2]float32, alpha uint32) uint32 {
	if t.size[0] <= 0 || t.size[1] <= 0 || len(t.pixels) == 0 {
		return alpha
	}
	at := func(i int) int {
		v := int(uv[i] * t.scale[i])
		if v < 0 {
			v = 0
		}
		if v > t.size[i]-1 {
			v = t.size[i] - 1
		}
		return v
	}
	x, y := at(0), at(1)
	green := t.pixels[(y*t.size[0]+x)*4+1]
	return uint32(math.Round(float64(float32(alpha) * t.coverage[green])))
}

// ---------------- 几何工具 ----------------

// srTruncate 对应 cvttss2si：NaN 与越界给整数不定值。
func srTruncate(v float32) int32 {
	if math.IsNaN(float64(v)) || v < -2147483648.0 || v >= 2147483648.0 {
		return math.MinInt32
	}
	return int32(v)
}

// srSatI64 对应 Rust 浮点转 i64 的饱和语义（NaN 为 0）。
func srSatI64(v float32) int64 {
	if math.IsNaN(float64(v)) {
		return 0
	}
	if v >= 9223372036854775807.0 {
		return math.MaxInt64
	}
	if v <= -9223372036854775808.0 {
		return math.MinInt64
	}
	return int64(v)
}

func srMinI64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func srMaxI64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func srClampI64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func srClampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// srTotalCmp 对应 Rust f32::total_cmp（NaN 有确定顺序，+NaN 最大）。
func srTotalCmp(a, b float32) int {
	ai := int32(math.Float32bits(a))
	bi := int32(math.Float32bits(b))
	ai ^= int32(uint32(ai>>31) >> 1)
	bi ^= int32(uint32(bi>>31) >> 1)
	switch {
	case ai < bi:
		return -1
	case ai > bi:
		return 1
	default:
		return 0
	}
}

// srOrder 对应 order：层号 word 按 i32 解释再转 f32。
func srOrder(words *[22]uint32) float32 {
	return float32(int32(words[10]))
}

// ---------------- 绘制状态校验 ----------------

// srCheck 对应 Rust check：只允许混合模式 1/2、裁剪、原点、位置、层级、不透明度
// 与构造值不同；投影对象还保留世界坐标和投影输入。缩放必须有限非负，旋转任意。
func srCheck(words *[22]uint32, projected bool) error {
	allowed := newDrawState().Words
	if words[1] == 1 || words[1] == 2 {
		allowed[1] = words[1]
	}
	copy(allowed[2:11], words[2:11])
	if projected {
		allowed[0] = words[0]
		copy(allowed[11:14], words[11:14])
		copy(allowed[15:17], words[15:17])
	}
	for i := 18; i < 20; i++ {
		scale := math.Float32frombits(words[i])
		if !math.IsNaN(float64(scale)) && !math.IsInf(float64(scale), 0) && scale >= 0 {
			allowed[i] = words[i]
		}
	}
	if !projected {
		allowed[14] = words[14]
	}
	allowed[17] = words[17]
	allowed[20] = words[20]
	if words[21] <= 256 {
		allowed[21] = words[21]
	}
	if *words != allowed {
		return fmt.Errorf("unsupported scene transform or blend mode")
	}
	return nil
}

// srCheckScreen 对应 check_screen：0x411120 的跳表把模式 0 和 1 送到同一分支，
// 保留存储的模式用于子对象匹配，只在校验副本里归一化。
func srCheckScreen(words *[22]uint32, allowModeOne bool) error {
	checked := *words
	if allowModeOne && checked[0] == 1 {
		checked[0] = 0
	}
	return srCheck(&checked, false)
}

// ---------------- 图层构造 ----------------

// srBlendFor 对应 Rust blend：决定设备混合模式。
// 文件图像按源通道选择混合。动态表面在缺少源格式时按像素判定。
func srBlendFor(words *[22]uint32, image *format.Image, alpha int64, masked bool) (srBlend, error) {
	if masked {
		if words[1] != 1 {
			return 0, fmt.Errorf("mask transition on an additive object is not verified")
		}
		return srBlendAlpha, nil
	}
	sourceAlpha, known := image.SourceAlpha()
	if alpha >= 255 && (known && !sourceAlpha || !known && rasterIsOpaque(image)) {
		return srBlendReplace, nil
	}
	if words[1] == 2 {
		return srBlendAdditive, nil
	}
	return srBlendAlpha, nil
}

// srInherited 是子对象从父绘制状态继承的位置与缩放。
type srInherited struct {
	Position [2]float32
	Scale    [2]float32
}

// srImageLayer 对应 image_layer：构造图像图层；对象什么都不画时返回 nil。
func srImageLayer(image *format.Image, words *[22]uint32, position [2]int64, alpha int64, mask *srMaskTransition, inherited *srInherited, screenScale float32) (*srLayer, error) {
	sx := int64(int16(words[2]))
	sy := int64(int16(words[3]))
	w := int64(int16(words[4]))
	h := int64(int16(words[5]))
	if w <= 0 || h <= 0 || alpha <= 0 {
		return nil, nil
	}
	scale := [2]float32{math.Float32frombits(words[18]), math.Float32frombits(words[19])}
	// 0x140022500 把带符号的百分之一度除以 100；只有零角度跳过旋转。
	degrees := float32(int32(words[20])) / 100.0
	if degrees != 0.0 {
		if mask != nil {
			return nil, fmt.Errorf("rotated 2D mask rendering is not verified")
		}
		pos := [2]float32{float32(position[0]), float32(position[1])}
		sc := scale
		if inherited != nil {
			pos, sc = inherited.Position, inherited.Scale
		}
		if sc[0] == 0 || sc[1] == 0 {
			return nil, nil
		}
		origin := [2]int64{int64(int16(words[6])), int64(int16(words[7]))}
		corners := srRotatedCorners(pos, sc, origin, [2]int64{w, h}, degrees, screenScale)
		for _, c := range corners {
			for _, v := range c {
				if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
					return nil, fmt.Errorf("rotated 2D image extent is not finite")
				}
			}
		}
		blend, err := srBlendFor(words, image, alpha, false)
		if err != nil {
			return nil, err
		}
		alphaU := uint32(alpha)
		if alphaU > 255 {
			alphaU = 255
		}
		return &srLayer{
			Kind: srKindRotated, Image: image,
			RectF:   [4]float32{float32(sx), float32(sy), float32(w), float32(h)},
			Corners: corners, Alpha: alphaU, Blend: blend,
		}, nil
	}
	if inherited != nil || scale != [2]float32{1, 1} || screenScale != 1.0 {
		if mask != nil && screenScale == 1.0 {
			return nil, fmt.Errorf("scaled 2D mask rendering is not verified")
		}
		pos := [2]float32{float32(position[0]), float32(position[1])}
		sc := scale
		if inherited != nil {
			pos, sc = inherited.Position, inherited.Scale
		}
		if sc[0] == 0 || sc[1] == 0 {
			return nil, nil
		}
		origin := [2]float32{float32(int16(words[6])), float32(int16(words[7]))}
		quad := [4]float32{
			pos[0] - origin[0]*sc[0],
			pos[1] - origin[1]*sc[1],
			pos[0] + (float32(w)-origin[0])*sc[0],
			pos[1] + (float32(h)-origin[1])*sc[1],
		}
		for i := range quad {
			quad[i] = quad[i]*screenScale - 0.5
			if math.IsNaN(float64(quad[i])) || math.IsInf(float64(quad[i]), 0) {
				return nil, fmt.Errorf("scaled 2D image extent is not finite")
			}
		}
		alphaU := uint32(alpha)
		if alphaU > 255 {
			alphaU = 255
		}
		if mask != nil {
			blend, err := srBlendFor(words, image, alpha, true)
			if err != nil {
				return nil, err
			}
			return &srLayer{
				Kind: srKindProjectedMasked, Image: image,
				Rect: [4]int64{sx, sy, w, h}, Quad: quad, Alpha: alphaU,
				Mask: mask, Blend: blend,
			}, nil
		}
		blend, err := srBlendFor(words, image, alpha, false)
		if err != nil {
			return nil, err
		}
		return &srLayer{
			Kind: srKindProjected, Image: image,
			Rect: [4]int64{sx, sy, w, h}, Quad: quad, Alpha: alphaU, Blend: blend,
		}, nil
	}
	blend, err := srBlendFor(words, image, alpha, mask != nil)
	if err != nil {
		return nil, err
	}
	alphaU := uint32(alpha)
	if alphaU > 255 {
		alphaU = 255
	}
	return &srLayer{
		Kind: srKindImage, Image: image,
		Rect:   [4]int64{sx, sy, w, h},
		Corner: [2]int64{position[0] - int64(int16(words[6])), position[1] - int64(int16(words[7]))},
		Alpha:  alphaU, Mask: mask, Blend: blend,
	}, nil
}

// srSolidLayer 对应 solid_layer：无纹理的 2D 矩形。
// Go 的颜色约定是 0x00RRGGBB（与 scene.go 一致），alpha 字节仍按 Rust 的 BGRA 布局取。
func srSolidLayer(words *[22]uint32, position [2]int64, alpha int64, screenScale float32) (*srLayer, error) {
	w := int64(int16(words[4]))
	h := int64(int16(words[5]))
	if w <= 0 || h <= 0 || alpha <= 0 {
		return nil, nil
	}
	if words[18] != math.Float32bits(1) || words[19] != math.Float32bits(1) {
		return nil, fmt.Errorf("scaled solid rectangle rendering is not verified")
	}
	if words[20] != 0 {
		return nil, fmt.Errorf("rotated solid rectangle rendering is not verified")
	}
	color := [3]byte{byte(words[14] >> 16), byte(words[14] >> 8), byte(words[14])}
	rect := [4]int64{position[0] - int64(int16(words[6])), position[1] - int64(int16(words[7])), w, h}
	if screenScale != 1.0 {
		// 原生顶点乘法后再 -0.5，按像素中心取整。
		l := int64(math.Ceil(float64(float32(rect[0])*screenScale - 0.5)))
		t := int64(math.Ceil(float64(float32(rect[1])*screenScale - 0.5)))
		r := int64(math.Ceil(float64(float32(rect[0]+w)*screenScale - 0.5)))
		b := int64(math.Ceil(float64(float32(rect[1]+h)*screenScale - 0.5)))
		rect = [4]int64{l, t, r - l, b - t}
	}
	var blend srBlend
	if alpha >= 255 {
		blend = srBlendReplace
	} else if words[1] == 2 {
		blend = srBlendAdditive
	} else {
		blend = srBlendAlpha
	}
	alphaU := uint32(alpha)
	if alphaU > 255 {
		alphaU = 255
	}
	return &srLayer{Kind: srKindSolid, Rect: rect, Color: color, Alpha: alphaU, Blend: blend}, nil
}

// srChildLayer 对应 child_layer：顶层对象的子对象绘制。
// 没有自己的图像时，只有 +56 颜色字的 alpha 字节为 0 才继承父图。
// flag bit 0 让子对象继承父对象的位置、缩放与不透明度。
func srChildLayer(parent *sceneObject, parentWords *[22]uint32, child *sceneObject, words *[22]uint32, screenScale float32) (*srLayer, error) {
	image := child.Image
	if image == nil && words[14]&0xff000000 == 0 {
		image = parent.Image
	}
	own := [2]int64{int64(int32(words[8])), int64(int32(words[9]))}
	var position [2]int64
	var alpha int64
	if child.Flags&1 != 0 {
		opacity := int32(words[17])
		parentOpacity := int32(parentWords[17])
		if opacity < 0 || parentOpacity < 0 {
			return nil, fmt.Errorf("negative opacity with parent inheritance is not verified")
		}
		base := [2]int64{int64(int32(parentWords[8])), int64(int32(parentWords[9]))}
		position = [2]int64{base[0] + own[0], base[1] + own[1]}
		inner := uint32((opacity * parentOpacity) / 255)
		alpha = int64(int32(uint32(words[21])*uint32(parentWords[21])*inner) >> 16)
	} else {
		position = own
		alpha = int64(int32(uint32(words[17])*uint32(words[21])) >> 8)
	}
	var inherited *srInherited
	if child.Flags&1 != 0 && (parentWords[18] != math.Float32bits(1) || parentWords[19] != math.Float32bits(1)) {
		parentScale := [2]float32{math.Float32frombits(parentWords[18]), math.Float32frombits(parentWords[19])}
		// 父对象 X 缩放同时作用于子对象位置的 X/Y 分量；局部角点用对应轴缩放之积。
		inherited = &srInherited{
			Position: [2]float32{
				float32(own[0])*parentScale[0] + float32(int32(parentWords[8])),
				float32(own[1])*parentScale[0] + float32(int32(parentWords[9])),
			},
			Scale: [2]float32{
				math.Float32frombits(words[18]) * parentScale[0],
				math.Float32frombits(words[19]) * parentScale[1],
			},
		}
	}
	if image != nil {
		return srImageLayer(image, words, position, alpha, nil, inherited, screenScale)
	}
	if inherited != nil && int16(words[4]) > 0 && int16(words[5]) > 0 {
		return nil, fmt.Errorf("scaled solid child rendering is not verified")
	}
	return srSolidLayer(words, position, alpha, screenScale)
}

// srLogicalScreenScale 对应 logical_screen_scale：HASSAKU 0x140033d40 沿父链
// 找到继承源后，用设备宽除以该祖先的逻辑宽。Go 侧直接实现了缩放公式本身。
func srLogicalScreenScale(screenWidth uint32, object *sceneObject, parentScale float32, hasParent bool) (float32, error) {
	if object.Flags&1 != 0 && hasParent {
		return parentScale, nil
	}
	width := object.LogicalSize[0]
	if width == 0 {
		return 1.0, nil
	}
	return float32(screenWidth) / float32(width), nil
}

// srRequireUnitProjectionScale 对应 require_unit_projection_scale：
// 相机投影的顶点构造目前只验证单位缩放。
func srRequireUnitProjectionScale(factor float32) error {
	if factor == 1.0 {
		return nil
	}
	return fmt.Errorf("logical screen scaling of camera projections is not modeled")
}

// ---------------- 旋转角点 ----------------

// srRotatedLocal 对应 rotated_local：原点偏移按轴缩放后的局部四角，
// θ = (360 − degrees)·0.017453292，x' = s·y + c·x、y' = c·y − x·s，
// 每个分量向零截断到百分位。Rust 的 CRT cosf/sinf 用 f64 结果舍入近似。
func srRotatedLocal(scale [2]float32, origin [2]int64, size [2]int64, degrees float32) [4][2]float32 {
	left := float32(-origin[0]) * scale[0]
	right := float32(size[0]-origin[0]) * scale[0]
	top := float32(-origin[1]) * scale[1]
	bottom := float32(size[1]-origin[1]) * scale[1]
	theta := (360.0 - degrees) * 0.017453292
	sin := float32(math.Sin(float64(theta)))
	cos := float32(math.Cos(float64(theta)))
	hundredths := func(v float32) float32 { return float32(srTruncate(v*100.0)) / 100.0 }
	corners := [4][2]float32{{left, top}, {right, top}, {left, bottom}, {right, bottom}}
	for i, c := range corners {
		x, y := c[0], c[1]
		corners[i] = [2]float32{hundredths(sin*y + cos*x), hundredths(cos*y - x*sin)}
	}
	return corners
}

// srRotatedCorners 对应 rotated_corners：旋转后的局部角点加上位置与设备半像素偏移。
func srRotatedCorners(position [2]float32, scale [2]float32, origin [2]int64, size [2]int64, degrees float32, screenScale float32) [4][2]float32 {
	local := srRotatedLocal(scale, origin, size, degrees)
	for i, c := range local {
		local[i] = [2]float32{
			(c[0]+position[0])*screenScale - 0.5,
			(c[1]+position[1])*screenScale - 0.5,
		}
	}
	return local
}

// srProjectedParentRotation 对应 projected_parent_rotation：
// 绕父原点旋转投影后的缩放子角点，再整数截断到百分位。
func srProjectedParentRotation(point [2]float32, degrees float32) [2]float32 {
	theta := float32((360.0 - float64(degrees)) * float64(float32(0.017453292)))
	sin := float32(math.Sin(float64(theta)))
	cos := float32(math.Cos(float64(theta)))
	x, y := float64(point[0]), float64(point[1])
	values := [2]float64{
		float64(sin)*y + float64(cos)*x,
		float64(cos)*y - x*float64(sin),
	}
	var out [2]float32
	for i, v := range values {
		scaled := v * 100.0
		integer := int32(math.MinInt32)
		if !math.IsNaN(scaled) && scaled >= -2147483648.0 && scaled < 2147483648.0 {
			integer = int32(scaled)
		}
		out[i] = float32(float64(integer) / 100.0)
	}
	return out
}

// srCameraRollPoint 对应 camera_roll_point：坐标先四舍五入到整数，再绕相机画面
// 中心旋转，结果截断到百分位；只有正 roll 才应用。
func srCameraRollPoint(point [2]float32, center [2]float32, roll int32) [2]float32 {
	var xy [2]float32
	for i := 0; i < 2; i++ {
		xy[i] = float32(math.Floor(float64(point[i])+0.5)) - center[i]
	}
	theta := (360.0 - float32(roll)/100.0) * 0.017453292
	sin := float32(math.Sin(float64(theta)))
	cos := float32(math.Cos(float64(theta)))
	x, y := xy[0], xy[1]
	rotated := [2]float32{
		sin*y + cos*x,
		cos*y - x*sin,
	}
	var out [2]float32
	for i := 0; i < 2; i++ {
		out[i] = float32(srTruncate(rotated[i]*100.0))/100.0 + center[i]
	}
	return out
}

// ---------------- 投影图层（模式 2/3） ----------------

// srProjectedLayer 对应 projected_layer：相机投影对象的图层构造。
// 返回 nil 表示该对象不入队。
func srProjectedLayer(sc *sceneState, cameras *[2]cameraState, object *sceneObject, draw *drawState, parent *sceneObject) (*srLayer, error) {
	if object.Secondary != nil {
		return nil, fmt.Errorf("projected second texture rendering is not verified")
	}
	if cameras == nil {
		return nil, fmt.Errorf("camera projection needs the camera state")
	}
	words := &draw.Words
	cameraIndex := int(words[0] - 2)
	if cameraIndex < 0 || cameraIndex >= len(cameras) {
		return nil, fmt.Errorf("camera index outside 0..1")
	}
	camera := &cameras[cameraIndex]
	var inheritedDraw *drawState
	if parent != nil && object.Flags&1 != 0 {
		inheritedDraw = parent.Draw
	}
	keyDraw := draw
	if inheritedDraw != nil {
		keyDraw = inheritedDraw
	}
	key := camQueueKey(camera, math.Float32frombits(keyDraw.Words[13]), math.Float32frombits(keyDraw.DepthBias))
	if math.IsNaN(float64(key)) || key <= 0 {
		return nil, nil
	}
	if err := srCheck(words, true); err != nil {
		return nil, err
	}
	if words[0] == 3 && !camEnabled(camera) {
		return nil, nil
	}
	if camEffect(camera) != 0 {
		return nil, fmt.Errorf("camera effect targets (0x209c) are not modeled")
	}
	cameraRoll := srTruncate(camFloat(camera, 14)*100.0) % 36000
	var inherited *[22]uint32
	if parent != nil && object.Flags&1 != 0 && parent.Draw != nil {
		inherited = &parent.Draw.Words
	}
	image := object.Image
	if image == nil && parent != nil && parent.Image != nil && words[14]&0xff000000 == 0 {
		image = parent.Image
	}
	if image == nil {
		return nil, nil
	}
	projectionWords := words
	if inherited != nil {
		projectionWords = inherited
	}
	world := [3]float32{
		math.Float32frombits(projectionWords[11]),
		math.Float32frombits(projectionWords[12]),
		math.Float32frombits(projectionWords[13]),
	}
	offset := math.Float32frombits(projectionWords[16])
	reference := math.Float32frombits(projectionWords[15])
	var projection camObjectProjection
	var ok bool
	var err error
	if camera.words[0] == 3 {
		projection, ok, err = camProjectObject(camera, world, offset, reference)
	} else {
		// 无 profile 配置时按最完整的 1/2/3 类型集合分派。
		projection, ok, err = camProjectTypes12(camera, world, offset, reference)
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	// 不透明度乘构造函数淡变因子 256 再 >>8；随后乘深度淡变 /255。
	var opacity int32
	if inherited != nil {
		own := int32(words[17])
		parentOpacity := int32(inherited[17])
		if own < 0 || parentOpacity < 0 {
			return nil, fmt.Errorf("negative opacity with parent inheritance is not verified")
		}
		inner := uint32((own * parentOpacity) / 255)
		opacity = int32(uint32(words[21])*uint32(inherited[21])*inner) >> 16
	} else {
		opacity = int32(uint32(words[17])*uint32(words[21])) >> 8
	}
	alpha := projection.Fade * opacity / 255
	sx := int64(int16(words[2]))
	sy := int64(int16(words[3]))
	w := int64(int16(words[4]))
	h := int64(int16(words[5]))
	if alpha <= 0 || projection.Scale <= 0 || w <= 0 || h <= 0 {
		return nil, nil
	}
	px, py := projection.Position[0], projection.Position[1]
	scale := [2]float32{projection.Scale, projection.Scale}
	if inherited != nil {
		scale[0] *= math.Float32frombits(inherited[18])
		scale[1] *= math.Float32frombits(inherited[19])
	}
	if scale[0] <= 0 || scale[1] <= 0 {
		return nil, nil
	}
	mask := (*srMaskTransition)(nil)
	blend, err := srBlendFor(words, image, int64(alpha), mask != nil)
	if err != nil {
		return nil, err
	}
	if mask == nil && draw.TextureSubtract != 0 {
		blend = srSubtractWhite(blend)
	}
	alphaU := uint32(alpha)
	if alphaU > 255 {
		alphaU = 255
	}
	var cornerOffset [2]float32
	if inherited != nil {
		for i := 0; i < 2; i++ {
			cornerOffset[i] = float32(int16(uint16(inherited[6+i]) - uint16(words[8+i])))
		}
	}
	origin := [2]float32{-float32(int16(words[6])), -float32(int16(words[7]))}
	local := [2]float32{math.Float32frombits(words[18]), math.Float32frombits(words[19])}
	parentAngle := int32(0)
	if inherited != nil {
		parentAngle = int32(inherited[20])
	}
	degrees := float32(int32(words[20])) / 100.0
	if degrees != 0 || parentAngle != 0 || cameraRoll > 0 {
		var corners [4][2]float32
		if degrees != 0 {
			originI := [2]int64{int64(int16(words[6])), int64(int16(words[7]))}
			corners = srRotatedLocal(local, originI, [2]int64{w, h}, degrees)
		} else {
			corners = [4][2]float32{{0, 0}, {float32(w), 0}, {0, float32(h)}, {float32(w), float32(h)}}
			for i := range corners {
				for a := 0; a < 2; a++ {
					corners[i][a] = (corners[i][a] + origin[a]) * local[a]
				}
			}
		}
		for i := range corners {
			for a := 0; a < 2; a++ {
				corners[i][a] = (corners[i][a] - cornerOffset[a]) * scale[a]
			}
		}
		for _, c := range corners {
			for _, v := range c {
				if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
					return nil, fmt.Errorf("projected object has a non-finite extent")
				}
			}
		}
		for i := range corners {
			if parentAngle != 0 {
				corners[i] = srProjectedParentRotation(corners[i], float32(float64(parentAngle)/100.0))
			}
			corners[i][0] += px
			corners[i][1] += py
		}
		for _, c := range corners {
			for _, v := range c {
				if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
					return nil, fmt.Errorf("projected object has a non-finite extent")
				}
			}
		}
		for i := range corners {
			if cameraRoll > 0 {
				corners[i] = srCameraRollPoint(corners[i],
					[2]float32{camFloat(camera, 9) * 0.5, camFloat(camera, 10) * 0.5}, cameraRoll)
			}
			corners[i][0] -= 0.5
			corners[i][1] -= 0.5
		}
		for _, c := range corners {
			for _, v := range c {
				if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
					return nil, fmt.Errorf("projected object has a non-finite extent")
				}
			}
		}
		return &srLayer{
			Kind: srKindRotated, Image: image,
			RectF:   [4]float32{float32(sx), float32(sy), float32(w), float32(h)},
			Corners: corners, Alpha: alphaU, Mask: mask, Blend: blend,
		}, nil
	}
	quad := [4]float32{
		((origin[0]*local[0]-cornerOffset[0])*scale[0] + px) - 0.5,
		((origin[1]*local[1]-cornerOffset[1])*scale[1] + py) - 0.5,
		(((float32(w)+origin[0])*local[0]-cornerOffset[0])*scale[0] + px) - 0.5,
		(((float32(h)+origin[1])*local[1]-cornerOffset[1])*scale[1] + py) - 0.5,
	}
	for _, v := range quad {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return nil, fmt.Errorf("projected object has a non-finite extent")
		}
	}
	kind := srKindProjected
	if mask != nil {
		kind = srKindProjectedMasked
	}
	return &srLayer{
		Kind: kind, Image: image,
		Rect: [4]int64{sx, sy, w, h}, Quad: quad, Alpha: alphaU, Mask: mask, Blend: blend,
	}, nil
}

// ---------------- 队列组装 ----------------

// srQueuedObject 是收集阶段的一个对象（槽位或宿主附加对象）。
type srQueuedObject struct {
	Slot       int // -1 表示附加对象/替换旧图
	Object     *sceneObject
	Additional bool
}

// srCollectObject 对应 Rust collect：只收对象自身与替换过渡的旧图；
// 子对象由队列循环按父对象 flag bit 31 处理。
func srCollectObject(out *[]srQueuedObject, slot int, object *sceneObject, additional bool) {
	if object == nil || !object.Shown {
		return
	}
	if object.Change != nil && object.Change.Prev != nil {
		srCollectObject(out, -1, object.Change.Prev, additional)
	}
	*out = append(*out, srQueuedObject{Slot: slot, Object: object, Additional: additional})
}

// srSortedChildKeys 返回有序子对象编号，保证同层绘制顺序可复现。
func srSortedChildKeys(o *sceneObject) []int {
	keys := make([]int, 0, len(o.Children))
	for id := range o.Children {
		keys = append(keys, int(id))
	}
	sort.Ints(keys)
	return keys
}

// srShifted 对应 shifted：地震偏移只移动图层的目标位置。
func srShifted(layer srLayer, by [2]int64) srLayer {
	switch layer.Kind {
	case srKindImage:
		layer.Corner[0] += by[0]
		layer.Corner[1] += by[1]
	case srKindProjected, srKindProjectedMasked:
		x, y := float32(by[0]), float32(by[1])
		layer.Quad[0] += x
		layer.Quad[1] += y
		layer.Quad[2] += x
		layer.Quad[3] += y
	case srKindRotated:
		x, y := float32(by[0]), float32(by[1])
		for i := range layer.Corners {
			layer.Corners[i][0] += x
			layer.Corners[i][1] += y
		}
	case srKindSolid:
		layer.Rect[0] += by[0]
		layer.Rect[1] += by[1]
	}
	return layer
}

// srTextureOperation 对应 texture_operation：纹理减法只影响普通纹理路径。
func srTextureOperation(layer srLayer, enabled bool) srLayer {
	if !enabled {
		return layer
	}
	switch layer.Kind {
	case srKindImage:
		if layer.Mask == nil {
			layer.Blend = srSubtractWhite(layer.Blend)
		}
	case srKindProjected:
		layer.Blend = srSubtractWhite(layer.Blend)
	case srKindRotated:
		if layer.Mask == nil {
			layer.Blend = srSubtractWhite(layer.Blend)
		}
	}
	return layer
}

// srScreenMask 对应 screen_mask：模式 4 的第二纹理映射到设备视口，
// 0x140030a70 把绿通道复制进纹理 alpha。
func srScreenMask(layer srLayer, object, parent *sceneObject) (srLayer, error) {
	inherited := parent
	if inherited != nil && object.Flags&1 == 0 {
		inherited = nil
	}
	draw := object.Draw
	if inherited != nil && inherited.Draw != nil {
		draw = inherited.Draw
	}
	texture := object.Secondary
	if texture == nil && inherited != nil && draw != nil && draw.TextureMode == 4 {
		texture = inherited.Secondary
	}
	if texture == nil {
		return layer, nil
	}
	if draw == nil || draw.TextureMode != 4 {
		return layer, fmt.Errorf("second texture mapping mode is not verified")
	}
	switch layer.Kind {
	case srKindImage:
		if layer.Mask != nil {
			return layer, fmt.Errorf("second texture on transformed or masked object is not verified")
		}
		layer.ScreenMask = texture
		layer.Blend = srAlphaMode(layer.Blend)
	case srKindSolid:
		layer.ScreenMask = texture
		layer.Blend = srAlphaMode(layer.Blend)
	default:
		return layer, fmt.Errorf("second texture on transformed or masked object is not verified")
	}
	return layer, nil
}

// srQuakeOffset 取场景地震偏移（Go 的 quakeState 只有一组偏移）。
func srQuakeOffset(q *quakeState) [2]int64 {
	if q == nil {
		return [2]int64{}
	}
	return [2]int64{int64(q.Offset[0]), int64(q.Offset[1])}
}

// srPrepareScene 对应 prepare_scene：校验并排序场景命令，不做像素合成。
// additional 是宿主附带的窗口/字形对象，按输入顺序参与同层排序。
func srPrepareScene(sc *sceneState, cameras *[2]cameraState, additional []*sceneObject, width, height uint32) (*srRenderFrame, error) {
	count := uint64(width) * uint64(height)
	if width == 0 || height == 0 || count > uint64(rasterMaxPayload)/4 {
		return nil, fmt.Errorf("invalid scene surface dimensions")
	}
	var objects []srQueuedObject
	for slot := 0; slot < 256; slot++ {
		if object, ok := sc.Objects[uint8(slot)]; ok {
			srCollectObject(&objects, slot, object, false)
		}
	}
	for _, object := range additional {
		srCollectObject(&objects, -1, object, true)
	}
	entries := make([]srEntry, 0, len(objects))
	projected := [2][]srEntry{}
	for _, item := range objects {
		object := item.Object
		if !object.Shown || object.Draw == nil {
			continue
		}
		draw := object.Draw
		screenScale, err := srLogicalScreenScale(width, object, 0, false)
		if err != nil {
			return nil, err
		}
		if object.Secondary != nil && (draw.Words[0] == 2 || draw.Words[0] == 3) {
			return nil, fmt.Errorf("projected second texture rendering is not verified")
		}
		d := &draw.Words
		by := [2]int64{}
		if sc.Quake != nil && object.Flags&0x100 != 0 {
			by = srQuakeOffset(sc.Quake)
		}
		if d[0] == 2 || d[0] == 3 {
			if err := srRequireUnitProjectionScale(screenScale); err != nil {
				return nil, err
			}
			if cameras == nil {
				return nil, fmt.Errorf("camera projection needs the camera state")
			}
			cameraIndex := int(d[0] - 2)
			if cameraIndex < 0 || cameraIndex >= len(cameras) {
				return nil, fmt.Errorf("camera index outside 0..1")
			}
			camera := &cameras[cameraIndex]
			key := camQueueKey(camera, math.Float32frombits(d[13]), math.Float32frombits(draw.DepthBias))
			if math.IsNaN(float64(key)) || key <= 0 || (d[0] == 3 && !camEnabled(camera)) {
				continue
			}
			layer, err := srProjectedLayer(sc, cameras, object, draw, nil)
			if err != nil {
				return nil, err
			}
			entry := srEntry{Order: key}
			if layer != nil {
				shifted := srShifted(*layer, by)
				entry.Layer = &shifted
			}
			if object.Flags&0x80000000 != 0 {
				for _, id := range srSortedChildKeys(object) {
					child := object.Children[uint16(id)]
					if child == nil || !child.Shown {
						continue
					}
					if child.Draw == nil {
						return nil, fmt.Errorf("shown child object has no draw state")
					}
					childDraw := child.Draw
					if childDraw.Words[0] != d[0] {
						continue
					}
					if child.Change != nil {
						return nil, fmt.Errorf("nested projected children or child image replacement is not verified")
					}
					hasShownChild := false
					for _, grand := range child.Children {
						if grand != nil && grand.Shown {
							hasShownChild = true
							break
						}
					}
					if hasShownChild {
						return nil, fmt.Errorf("nested projected children or child image replacement is not verified")
					}
					childScale, err := srLogicalScreenScale(width, child, screenScale, true)
					if err != nil {
						return nil, err
					}
					if err := srRequireUnitProjectionScale(childScale); err != nil {
						return nil, err
					}
					if child.Flags&3 != 3 {
						return nil, fmt.Errorf("independent projected children are not verified")
					}
					childDepth := math.Float32frombits(childDraw.DepthBias) + math.Float32frombits(childDraw.Words[13])
					childKey := key + childDepth
					if math.IsNaN(float64(childKey)) || math.IsInf(float64(childKey), 0) {
						return nil, fmt.Errorf("projected child has a non-finite queue key")
					}
					childLayer, err := srProjectedLayer(sc, cameras, child, childDraw, object)
					if err != nil {
						return nil, err
					}
					if childLayer != nil {
						shifted := srShifted(*childLayer, by)
						entry.Children = append(entry.Children, srChild{Order: childKey, Layer: shifted})
					}
				}
			}
			projected[d[0]-2] = append(projected[d[0]-2], entry)
			continue
		}
		if err := srCheckScreen(d, false); err != nil {
			return nil, err
		}
		position := [2]int64{int64(int32(d[8])), int64(int32(d[9]))}
		alpha := int64(int32(uint32(d[17])*uint32(d[21])) >> 8)
		var layer *srLayer
		if object.Image != nil {
			layer, err = srImageLayer(object.Image, d, position, alpha, nil, nil, screenScale)
		} else {
			layer, err = srSolidLayer(d, position, alpha, screenScale)
		}
		if err != nil {
			return nil, err
		}
		var shifted *srLayer
		if layer != nil {
			l := srTextureOperation(*layer, draw.TextureSubtract != 0)
			l, err = srScreenMask(l, object, nil)
			if err != nil {
				return nil, err
			}
			l = srShifted(l, by)
			shifted = &l
		}
		entry := srEntry{Order: srOrder(d), Layer: shifted}
		var independent []srEntry
		if object.Flags&0x80000000 != 0 {
			for _, id := range srSortedChildKeys(object) {
				child := object.Children[uint16(id)]
				if child == nil || !child.Shown {
					continue
				}
				if child.Change != nil {
					return nil, fmt.Errorf("image replacement transition rendering is not implemented")
				}
				if child.Draw == nil {
					return nil, fmt.Errorf("shown child object has no draw state")
				}
				words := &child.Draw.Words
				if words[0] != d[0] || srOrder(words) < 0 {
					continue
				}
				childScale, err := srLogicalScreenScale(width, child, screenScale, true)
				if err != nil {
					return nil, err
				}
				if err := srCheckScreen(words, false); err != nil {
					return nil, err
				}
				childLayer, err := srChildLayer(object, d, child, words, childScale)
				if err != nil {
					return nil, err
				}
				if childLayer == nil {
					continue
				}
				l := srTextureOperation(*childLayer, child.Draw.TextureSubtract != 0)
				l, err = srScreenMask(l, child, object)
				if err != nil {
					return nil, err
				}
				l = srShifted(l, by)
				if child.Flags&2 != 0 {
					entry.Children = append(entry.Children, srChild{Order: srOrder(words), Layer: l})
				} else {
					li := l
					independent = append(independent, srEntry{Order: srOrder(words), Layer: &li})
				}
			}
		}
		entries = append(entries, entry)
		entries = append(entries, independent...)
	}
	// 0x14003ddd0 在等键后插入、大 order 在前；遍历时条目子列表紧跟条目。
	sort.SliceStable(entries, func(i, j int) bool {
		return srTotalCmp(entries[i].Order, entries[j].Order) > 0
	})
	for q := range projected {
		queue := projected[q]
		sort.SliceStable(queue, func(i, j int) bool {
			return srTotalCmp(queue[i].Order, queue[j].Order) > 0
		})
	}
	var commands []srLayer
	// CVNS 幕布填充在场景最底层（与 composeFrameLocked 的绘制次序一致）。
	if fill := sc.CvnsFill; fill != nil && fill.W > 0 && fill.H > 0 {
		commands = append(commands, srLayer{
			Kind:  srKindSolid,
			Rect:  [4]int64{int64(fill.X), int64(fill.Y), int64(fill.W), int64(fill.H)},
			Color: [3]byte{byte(fill.Color >> 16), byte(fill.Color >> 8), byte(fill.Color)},
			Alpha: 255, Blend: srBlendAlpha,
		})
	}
	appendEntry := func(entry srEntry) {
		sort.SliceStable(entry.Children, func(i, j int) bool {
			return srTotalCmp(entry.Children[i].Order, entry.Children[j].Order) > 0
		})
		if entry.Layer != nil {
			commands = append(commands, *entry.Layer)
		}
		for _, child := range entry.Children {
			commands = append(commands, child.Layer)
		}
	}
	for _, entry := range projected[0] {
		appendEntry(entry)
	}
	for _, entry := range projected[1] {
		appendEntry(entry)
	}
	for _, entry := range entries {
		appendEntry(entry)
	}
	// Go compose 的覆盖层次序：CVNS 层淡变，然后脚本淡变。
	if sc.LayerFadeAlpha >= 0 {
		if alpha := clampInt(int(sc.LayerFadeAlpha), 0, 255); alpha > 0 {
			commands = append(commands, srLayer{
				Kind:  srKindSolid,
				Rect:  [4]int64{0, 0, int64(width), int64(height)},
				Color: [3]byte{byte(sc.LayerFadeColor >> 16), byte(sc.LayerFadeColor >> 8), byte(sc.LayerFadeColor)},
				Alpha: uint32(alpha), Blend: srBlendAlpha,
			})
		}
	}
	if fade := srFadeLayer(sc.Fade, sc.Quake, width, height); fade != nil {
		commands = append(commands, *fade)
	}
	return &srRenderFrame{
		Width: width, Height: height,
		Clear:    srClearRGBA(sc.ClearColor),
		Commands: commands,
	}, nil
}

// srFadeLayer 对应 fade.rs + scene_render 的淡变命令：无地震偏移时是全屏 Fade 层，
// 有偏移时展开为覆盖矩形（PURIRING 0x42ab20/0x407c90 的队列偏移）。
func srFadeLayer(fade *fadeState, quake *quakeState, width, height uint32) *srLayer {
	if fade == nil {
		return nil
	}
	offset := srQuakeOffset(quake)
	x, y := offset[0], offset[1]
	if x == 0 && y == 0 {
		return &srLayer{Kind: srKindFade, Fade: fade}
	}
	return &srLayer{
		Kind:  srKindSolid,
		Rect:  [4]int64{x, y, int64(width), int64(height)},
		Color: srFadeRGB(fade),
		Alpha: uint32(clampInt(int(fade.Opacity), 0, 255)),
		Blend: srBlendAlpha,
	}
}

// srFadeRGB 把 0x00RRGGBB 淡变色调拆成 RGB。
func srFadeRGB(fade *fadeState) [3]byte {
	return [3]byte{byte(fade.Color >> 16), byte(fade.Color >> 8), byte(fade.Color)}
}

// ---------------- CPU 光栅器（scene_render::draw） ----------------

// srDraw 对应 Rust draw：执行一条图层命令。
func srDraw(pixels []byte, width, height uint32, layer *srLayer) {
	switch layer.Kind {
	case srKindBillboard:
		srDrawProjected(pixels, [2]uint32{width, height}, layer.Image,
			[4]int64{0, 0, int64(layer.Image.W), int64(layer.Image.H)},
			layer.Quad, layer.Alpha, srBlendAlpha, nil, true)
		return
	case srKindProjected:
		srDrawProjected(pixels, [2]uint32{width, height}, layer.Image, layer.Rect, layer.Quad, layer.Alpha, layer.Blend, nil, false)
		return
	case srKindProjectedMasked:
		srDrawProjected(pixels, [2]uint32{width, height}, layer.Image, layer.Rect, layer.Quad, layer.Alpha, layer.Blend, layer.Mask, false)
		return
	case srKindRotated:
		srDrawRotated(pixels, [2]uint32{width, height}, layer.Image, layer.RectF, layer.Corners, layer.Alpha, layer.Blend, layer.Mask)
		return
	case srKindSolid:
		rect := layer.Rect
		for y := srMaxI64(rect[1], 0); y < srMinI64(rect[1]+rect[3], int64(height)); y++ {
			for x := srMaxI64(rect[0], 0); x < srMinI64(rect[0]+rect[2], int64(width)); x++ {
				alpha := layer.Alpha
				if layer.ScreenMask != nil {
					alpha = srScreenMaskAlpha(layer.ScreenMask, [2]uint32{width, height}, [2]int64{x, y}, alpha)
				}
				dst := (y*int64(width) + x) * 4
				srPut(pixels[dst:dst+3], layer.Color, alpha, layer.Blend)
			}
		}
		return
	case srKindFade:
		alpha := uint32(clampInt(int(layer.Fade.Opacity), 0, 255))
		rgb := srFadeRGB(layer.Fade)
		for i := 0; i < len(pixels); i += 4 {
			for c := 0; c < 3; c++ {
				pixels[i+c] = byte((uint32(rgb[c])*alpha + uint32(pixels[i+c])*(255-alpha) + 127) / 255)
			}
		}
		return
	case srKindCvnsTile:
		srDrawCvnsTile(pixels, width, layer)
		return
	case srKindCvnsTransformed:
		srDrawCvnsTransformed(pixels, width, layer)
		return
	}
	image := layer.Image
	sx, sy, w, h := layer.Rect[0], layer.Rect[1], layer.Rect[2], layer.Rect[3]
	left, top := layer.Corner[0], layer.Corner[1]
	opacity := layer.Alpha
	mask := layer.Mask
	screenMask := layer.ScreenMask
	blend := layer.Blend
	if mask == nil && screenMask == nil && (blend == srBlendReplace || blend == srBlendAlpha) {
		x0 := srMaxI64(left, 0)
		x1 := srMinI64(left+w, int64(width))
		y0 := srMaxI64(top, 0)
		y1 := srMinI64(top+h, int64(height))
		if x0 >= x1 || y0 >= y1 {
			return
		}
		sourceX := sx + x0 - left
		sourceY := sy + y0 - top
		columns := int(x1 - x0)
		sourceWidth := int64(image.W)
		if sourceX >= 0 && sourceX+int64(columns) <= sourceWidth &&
			sourceY >= 0 && sourceY+(y1-y0) <= int64(image.H) {
			// 连续未缩放行不需要逐像素坐标钳制；保留目标 alpha，只有 RGB 全替换时绕过混合。
			sourceAlpha, known := image.SourceAlpha()
			opaque := known && !sourceAlpha
			if opaque && blend == srBlendReplace {
				for y := y0; y < y1; y++ {
					start := int((sourceY+y-y0)*sourceWidth+sourceX) * 4
					target := int(y*int64(width)+x0) * 4
					copy(pixels[target:target+columns*4], image.RGBA[start:start+columns*4])
				}
				return
			}
			replace := blend == srBlendReplace
			for y := y0; y < y1; y++ {
				sourceAt := int((sourceY+y-y0)*sourceWidth+sourceX) * 4
				targetAt := int(y*int64(width)+x0) * 4
				for j := 0; j < columns; j++ {
					s := sourceAt + j*4
					t := targetAt + j*4
					alpha := uint32(image.RGBA[s+3])
					if opacity != 255 {
						alpha = (alpha*opacity + 127) / 255
					}
					if replace || alpha == 255 {
						copy(pixels[t:t+3], image.RGBA[s:s+3])
					} else if alpha != 0 {
						inverse := 255 - alpha
						for c := range 3 {
							pixels[t+c] = byte((uint32(image.RGBA[s+c])*alpha + uint32(pixels[t+c])*inverse + 127) / 255)
						}
					}
				}
			}
			return
		}
	}
	var maskSampler *srTransitionSampler
	if mask != nil {
		s := srNewTransitionSampler(image, mask)
		maskSampler = &s
	}
	for y := srMaxI64(top, 0); y < srMinI64(top+h, int64(height)); y++ {
		for x := srMaxI64(left, 0); x < srMinI64(left+w, int64(width)); x++ {
			// 场景队列使用 D3DTADDRESS_CLAMP：保留四边形、钳制纹理坐标，
			// 包括带符号原点和超出图像的源矩形。
			sourceX := srClampI64(sx+x-left, 0, int64(image.W)-1)
			sourceY := srClampI64(sy+y-top, 0, int64(image.H)-1)
			src := (sourceY*int64(image.W) + sourceX) * 4
			dst := (y*int64(width) + x) * 4
			alpha := (uint32(image.RGBA[src+3])*opacity + 127) / 255
			if maskSampler != nil {
				alpha = maskSampler.srAlpha(
					[2]float32{float32(sx+x-left) + 0.5, float32(sy+y-top) + 0.5}, alpha)
			}
			if screenMask != nil {
				alpha = srScreenMaskAlpha(screenMask, [2]uint32{width, height}, [2]int64{x, y}, alpha)
			}
			srPut(pixels[dst:dst+3], [3]byte{image.RGBA[src], image.RGBA[src+1], image.RGBA[src+2]}, alpha, blend)
		}
	}
}

// srScreenMaskAlpha 对应 screen_mask_alpha：模式 4 的第二纹理按设备视口采样，
// 绿通道缩放 alpha。
func srScreenMaskAlpha(texture *format.Image, size [2]uint32, at [2]int64, alpha uint32) uint32 {
	tx := float32(at[0])*float32(texture.W)/float32(size[0]) - 0.5
	ty := float32(at[1])*float32(texture.H)/float32(size[1]) - 0.5
	texel := srBilinear(texture, tx, ty)
	return (alpha*uint32(texel[1]) + 127) / 255
}

// srDrawProjected 对应 draw_projected：设备空间四边形按双线性采样。
// wrap 为真时按纹理尺寸回绕（世界 billboard），否则钳制。
func srDrawProjected(pixels []byte, size [2]uint32, image *format.Image, rect [4]int64, quad [4]float32, opacity uint32, blend srBlend, mask *srMaskTransition, wrap bool) {
	width, height := size[0], size[1]
	sx, sy, w, h := rect[0], rect[1], rect[2], rect[3]
	left, top, right, bottom := quad[0], quad[1], quad[2], quad[3]
	var maskSampler *srTransitionSampler
	if mask != nil {
		s := srNewTransitionSampler(image, mask)
		maskSampler = &s
	}
	step := [2]float32{float32(w) / (right - left), float32(h) / (bottom - top)}
	span := func(from, to float32, limit uint32) (int64, int64) {
		limitF := float32(limit)
		lo := rasterClampF32(float32(math.Ceil(float64(from))), 0, limitF)
		hi := rasterClampF32(float32(math.Ceil(float64(to))), 0, limitF)
		return srSatI64(lo), srSatI64(hi)
	}
	x0, x1 := span(left, right, width)
	y0, y1 := span(top, bottom, height)
	for y := y0; y < y1; y++ {
		ty := float32(sy) + (float32(y)-top)*step[1] - 0.5
		for x := x0; x < x1; x++ {
			tx := float32(sx) + (float32(x)-left)*step[0] - 0.5
			texel := srBilinearAddress(image, tx, ty, wrap)
			alpha := (uint32(texel[3])*opacity + 127) / 255
			if maskSampler != nil {
				alpha = maskSampler.srAlpha([2]float32{tx + 0.5, ty + 0.5}, alpha)
			}
			dst := (y*int64(width) + x) * 4
			srPut(pixels[dst:dst+3], [3]byte{texel[0], texel[1], texel[2]}, alpha, blend)
		}
	}
}

// srBilinear 对应 bilinear：钳制寻址的纹素中心采样。
func srBilinear(image *format.Image, tx, ty float32) [4]byte {
	return srBilinearAddress(image, tx, ty, false)
}

// srBilinearAddress 对应 bilinear_address：纹素中心为整数的双线性采样。
// wrap 为真时对纹理尺寸取欧几里得模，否则钳制。
func srBilinearAddress(image *format.Image, tx, ty float32, wrap bool) [4]byte {
	sizeX, sizeY := int64(image.W), int64(image.H)
	wx := tx - float32(math.Floor(float64(tx)))
	wy := ty - float32(math.Floor(float64(ty)))
	address := func(index, size int64) int64 {
		if wrap {
			return rasterRemEuclid(index, size)
		}
		return srClampI64(index, 0, size-1)
	}
	row0 := address(int64(math.Floor(float64(ty))), sizeY)
	row1 := address(int64(math.Floor(float64(ty)))+1, sizeY)
	col0 := address(int64(math.Floor(float64(tx))), sizeX)
	col1 := address(int64(math.Floor(float64(tx)))+1, sizeX)
	texel := func(row, col int64, c int) float32 {
		return float32(image.RGBA[(row*sizeX+col)*4+int64(c)])
	}
	var out [4]byte
	for c := 0; c < 4; c++ {
		upper := texel(row0, col0, c)*(1-wx) + texel(row0, col1, c)*wx
		lower := texel(row1, col0, c)*(1-wx) + texel(row1, col1, c)*wx
		out[c] = byte(rasterClampF32(float32(math.Round(float64(upper*(1-wy)+lower*wy))), 0, 255))
	}
	return out
}

// srDrawRotated 对应 draw_rotated：旋转四边形拆成三角形 (0,1,2)、(1,3,2)，
// 仿射纹理坐标 + 双线性采样，边上的像素中心按左上规则只覆盖一次。
func srDrawRotated(pixels []byte, size [2]uint32, image *format.Image, rect [4]float32, corners [4][2]float32, opacity uint32, blend srBlend, mask *srMaskTransition) {
	width, height := size[0], size[1]
	var maskSampler *srTransitionSampler
	if mask != nil {
		s := srNewTransitionSampler(image, mask)
		maskSampler = &s
	}
	u0, v0 := float64(rect[0]), float64(rect[1])
	u1, v1 := float64(rect[0]+rect[2]), float64(rect[1]+rect[3])
	texture := [4][2]float64{{u0, v0}, {u1, v0}, {u0, v1}, {u1, v1}}
	var point [4][2]float64
	for i, c := range corners {
		point[i] = [2]float64{float64(c[0]), float64(c[1])}
	}
	edge := func(a, b, q [2]float64) float64 {
		return (b[0]-a[0])*(q[1]-a[1]) - (b[1]-a[1])*(q[0]-a[0])
	}
	topLeft := func(a, b [2]float64) bool {
		return b[1] < a[1] || (b[1] == a[1] && b[0] > a[0])
	}
	for _, triangle := range [3][3]int{{0, 1, 2}, {1, 3, 2}} {
		var p [3][2]float64
		var t [3][2]float64
		for i, index := range triangle {
			p[i] = point[index]
			t[i] = texture[index]
		}
		area := edge(p[0], p[1], p[2])
		if area == 0 {
			continue
		}
		if area < 0 {
			p[1], p[2] = p[2], p[1]
			t[1], t[2] = t[2], t[1]
			area = -area
		}
		edges := [3][2]int{{1, 2}, {2, 0}, {0, 1}}
		bound := func(axis int, limit uint32) (int64, int64) {
			low := math.Inf(1)
			high := math.Inf(-1)
			for _, v := range p {
				low = math.Min(low, v[axis])
				high = math.Max(high, v[axis])
			}
			return int64(srClampF64(math.Floor(low), 0, float64(limit))),
				int64(srClampF64(math.Ceil(high)+1, 0, float64(limit)))
		}
		x0, x1 := bound(0, width)
		y0, y1 := bound(1, height)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				q := [2]float64{float64(x), float64(y)}
				var weights [3]float64
				for i, e := range edges {
					weights[i] = edge(p[e[0]], p[e[1]], q)
				}
				inside := true
				for i, e := range edges {
					w := weights[i]
					if !(w > 0 || (w == 0 && topLeft(p[e[0]], p[e[1]]))) {
						inside = false
						break
					}
				}
				if !inside {
					continue
				}
				// weights[i] 是顶点 i 的对边权重。
				var uv [2]float32
				for axis := 0; axis < 2; axis++ {
					sum := 0.0
					for i := 0; i < 3; i++ {
						sum += weights[i] * t[i][axis]
					}
					uv[axis] = float32(sum/area) - 0.5
				}
				texel := srBilinear(image, uv[0], uv[1])
				alpha := (uint32(texel[3])*opacity + 127) / 255
				if maskSampler != nil {
					alpha = maskSampler.srAlpha([2]float32{uv[0] + 0.5, uv[1] + 0.5}, alpha)
				}
				dst := (y*int64(width) + x) * 4
				srPut(pixels[dst:dst+3], [3]byte{texel[0], texel[1], texel[2]}, alpha, blend)
			}
		}
	}
}

// ---------------- CVNS 着色（cvns.rs 的 shade 核心） ----------------

// srShade 对应 cvns::ShadeParams。
type srShade struct {
	Alpha    uint16
	Tint     [3]byte
	Weight   uint16
	Additive bool
}

// srUnpackRGB 对应 unpack_rgb：0x00RRGGBB -> [r,g,b]。
func srUnpackRGB(color uint32) [3]byte {
	return [3]byte{byte(color >> 16), byte(color >> 8), byte(color)}
}

// srResolveShadeParams 对应 resolve_shade_params：把精灵颜色强度与 CVNS 淡变混合。
func srResolveShadeParams(alpha uint16, color uint32, colorStrength int16, blendMode int16, exemptFade bool, fadeColor uint32, fadeLevel uint16) srShade {
	strength := colorStrength
	if strength < 0 {
		strength = 0
	} else if strength > 256 {
		strength = 256
	}
	spStrength := uint16(strength)
	spRGB := srUnpackRGB(color)
	fdRGB := srUnpackRGB(fadeColor)
	var tint [3]byte
	var weight uint16
	switch {
	case exemptFade || fadeLevel >= 256:
		tint, weight = spRGB, spStrength
	case fadeLevel == 0:
		tint, weight = fdRGB, 0
	case spStrength == 256:
		tint, weight = fdRGB, fadeLevel
	default:
		inv := uint32(256 - uint32(fadeLevel))
		for c := 0; c < 3; c++ {
			s := int32(spRGB[c])
			f := int32(fdRGB[c])
			v := s + (int32(inv)*(f-s))>>8
			if v < 0 {
				v = 0
			} else if v > 255 {
				v = 255
			}
			tint[c] = byte(v)
		}
		sub := uint16((inv * uint32(spStrength)) >> 8)
		if sub >= spStrength {
			weight = 0
		} else {
			weight = spStrength - sub
		}
	}
	if alpha > 256 {
		alpha = 256
	}
	return srShade{Alpha: alpha, Tint: tint, Weight: weight, Additive: blendMode == 1}
}

// srApplyTint 对应 apply_tint：按强度在源色与色调间做 8 位插值。
func srApplyTint(rgb [3]byte, shade srShade) [3]byte {
	if shade.Weight >= 256 {
		return rgb
	}
	if shade.Weight == 0 {
		return shade.Tint
	}
	w := shade.Weight
	inv := 256 - w
	return [3]byte{
		byte((w*uint16(rgb[0]) + inv*uint16(shade.Tint[0])) >> 8),
		byte((w*uint16(rgb[1]) + inv*uint16(shade.Tint[1])) >> 8),
		byte((w*uint16(rgb[2]) + inv*uint16(shade.Tint[2])) >> 8),
	}
}

// srBlendPixel 对应 blend_pixel：CVNS 的 alpha/加性合成，每写一次都截断。
func srBlendPixel(dst []byte, srcRGB [3]byte, srcAlpha uint16, shade srShade) {
	if srcAlpha == 0 || shade.Alpha == 0 {
		return
	}
	var effA uint16
	if srcAlpha == 255 {
		effA = shade.Alpha
	} else {
		effA = (shade.Alpha * srcAlpha) >> 8
	}
	if effA == 0 {
		return
	}
	c := srApplyTint(srcRGB, shade)
	if shade.Additive {
		for ch := 0; ch < 3; ch++ {
			var add uint16
			if effA >= 256 {
				add = uint16(c[ch])
			} else {
				add = (effA * uint16(c[ch])) >> 8
			}
			v := uint16(dst[ch]) + add
			if v > 255 {
				v = 255
			}
			dst[ch] = byte(v)
		}
		return
	}
	if effA >= 256 {
		dst[0], dst[1], dst[2] = c[0], c[1], c[2]
		dst[3] = 255
		return
	}
	inv := 256 - effA
	for ch := 0; ch < 3; ch++ {
		dst[ch] = byte((inv*uint16(dst[ch]) + effA*uint16(c[ch])) >> 8)
	}
	dst[3] = 255
}

// srCvnsAdditionalObject 对应 cvns::draw_additional_object：
// 窗口/字形对象在 CVNS 路径下的绘制（含子对象的 alpha 继承）。
func srCvnsAdditionalObject(queue *[]srLayer, fbW, fbH int32, sc *sceneState, obj *sceneObject, fadeColor uint32, fadeLevel uint16) {
	if obj == nil || !obj.Shown {
		return
	}
	qoff := [2]int64{}
	if obj.Flags&8 == 0 {
		qoff = srQuakeOffset(sc.Quake)
	}
	draw := obj.Draw
	if draw == nil {
		return
	}
	parentAlpha := uint16(256)
	if draw.Words[17] != 0 {
		parentAlpha = uint16(draw.Words[17])
		if parentAlpha > 256 {
			parentAlpha = 256
		}
	}
	parentX := int32(draw.Words[8])
	parentY := int32(draw.Words[9])
	if len(obj.Children) > 0 {
		for _, id := range srSortedChildKeys(obj) {
			child := obj.Children[uint16(id)]
			if child == nil || !child.Shown || child.Draw == nil || child.Image == nil {
				continue
			}
			cdraw := child.Draw
			rawAlpha := uint16((cdraw.Words[17] * uint32(parentAlpha)) >> 8)
			if rawAlpha == 0 {
				continue
			}
			alpha32 := uint32(rawAlpha) * 256 / 255
			if alpha32 > 256 {
				alpha32 = 256
			}
			alpha := uint16(alpha32)
			shade := srResolveShadeParams(alpha, 0, 256, 0, child.Flags&1 != 0, fadeColor, fadeLevel)
			w := int32(int16(cdraw.Words[4]))
			if limit := int32(child.Image.W); w > limit {
				w = limit
			}
			h := int32(int16(cdraw.Words[5]))
			if limit := int32(child.Image.H); h > limit {
				h = limit
			}
			if w <= 0 || h <= 0 {
				continue
			}
			srCvnsTile(queue, fbW, fbH, child.Image, !rasterIsOpaque(child.Image),
				int32(qoff[0])+parentX+int32(cdraw.Words[8]),
				int32(qoff[1])+parentY+int32(cdraw.Words[9]),
				w, h, shade)
		}
		return
	}
	alpha := uint16(draw.Words[17])
	if alpha > 256 {
		alpha = 256
	}
	if alpha == 0 {
		return
	}
	sx := int32(int16(draw.Words[2]))
	sy := int32(int16(draw.Words[3]))
	w := int32(int16(draw.Words[4]))
	h := int32(int16(draw.Words[5]))
	ox := int32(int16(draw.Words[6]))
	oy := int32(int16(draw.Words[7]))
	scaleX := int32(math.Round(float64(math.Float32frombits(draw.Words[18]) * 1000.0)))
	scaleY := int32(math.Round(float64(math.Float32frombits(draw.Words[19]) * 1000.0)))
	if draw.Words[18] == 0 {
		scaleX = 1000
	}
	if draw.Words[19] == 0 {
		scaleY = 1000
	}
	rot := int32(draw.Words[20])
	shade := srResolveShadeParams(alpha, draw.Words[14], 256, int16(srBoolToU32(draw.Words[16] != 0)), obj.Flags&1 != 0, fadeColor, fadeLevel)
	if obj.Image == nil {
		return
	}
	if scaleX == 1000 && scaleY == 1000 && rot == 0 {
		srCvnsTile(queue, fbW, fbH, obj.Image, !rasterIsOpaque(obj.Image),
			int32(qoff[0])+parentX-ox, int32(qoff[1])+parentY-oy, w, h, shade)
	} else {
		srCvnsTransformed(queue, fbW, fbH, obj.Image, !rasterIsOpaque(obj.Image), sx, sy, w, h, parentX, parentY, ox, oy, scaleX, scaleY, rot, int32(qoff[0]), int32(qoff[1]), shade)
	}
}

func srBoolToU32(v bool) uint32 {
	if v {
		return 1
	}
	return 0
}

// srCvnsTile 把 CVNS 图块裁到目标面内并入队（对应 draw_rgba_tile 的 CPU 子集）。
func srCvnsTile(queue *[]srLayer, fbW, fbH int32, img *format.Image, useAlpha bool, dx, dy, w, h int32, shade srShade) {
	if img == nil || shade.Alpha == 0 {
		return
	}
	x0 := dx
	if x0 < 0 {
		x0 = 0
	}
	y0 := dy
	if y0 < 0 {
		y0 = 0
	}
	x1 := dx + w
	if x1 > fbW {
		x1 = fbW
	}
	y1 := dy + h
	if y1 > fbH {
		y1 = fbH
	}
	if x1 <= x0 || y1 <= y0 {
		return
	}
	sx := x0 - dx
	sy := y0 - dy
	*queue = append(*queue, srLayer{
		Kind: srKindCvnsTile, Image: img,
		CvnsRect: [4]int32{x0, y0, x1, y1}, CvnsSrc: [2]int32{sx, sy},
		CvnsUseAlpha: useAlpha, Shade: shade,
	})
}

// srDrawCvnsTile 对应 render_tile：逐像素（或整行拷贝）合成 CVNS 图块。
func srDrawCvnsTile(pixels []byte, width uint32, layer *srLayer) {
	img := layer.Image
	if img == nil {
		return
	}
	x0, y0, x1, y1 := layer.CvnsRect[0], layer.CvnsRect[1], layer.CvnsRect[2], layer.CvnsRect[3]
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > int32(width) {
		x1 = int32(width)
	}
	sx0, sy0 := layer.CvnsSrc[0], layer.CvnsSrc[1]
	// 无 alpha 通道、无着色时整行拷贝，alpha 强制 255（Rust render_tile 的快路径）。
	if !layer.CvnsUseAlpha && layer.Shade.Alpha == 256 && layer.Shade.Weight == 256 && !layer.Shade.Additive {
		cw := int(x1 - x0)
		if rem := img.W - int(sx0); cw > rem {
			cw = rem
		}
		if cw > 0 {
			for row := y0; row < y1; row++ {
				sy := sy0 + row - y0
				if sy < 0 || sy >= int32(img.H) {
					continue
				}
				s := (int(sy)*img.W + int(sx0)) * 4
				d := (int(row)*int(width) + int(x0)) * 4
				copy(pixels[d:d+cw*4], img.RGBA[s:s+cw*4])
				for i := d + 3; i < d+cw*4; i += 4 {
					pixels[i] = 255
				}
			}
			return
		}
	}
	for row := y0; row < y1; row++ {
		sy := sy0 + row - y0
		if sy < 0 || sy >= int32(img.H) {
			continue
		}
		dy := int(row)
		for col := x0; col < x1; col++ {
			sx := sx0 + col - x0
			if sx < 0 || sx >= int32(img.W) {
				continue
			}
			s := (int(sy)*img.W + int(sx)) * 4
			d := (dy*int(width) + int(col)) * 4
			var srcA uint16 = 255
			if layer.CvnsUseAlpha {
				srcA = uint16(img.RGBA[s+3])
			}
			srBlendPixel(pixels[d:d+4],
				[3]byte{img.RGBA[s], img.RGBA[s+1], img.RGBA[s+2]}, srcA, layer.Shade)
		}
	}
}

// srDrawCvnsTransformed 对应 render_transformed：仿射 UV 以 10 位小数步进。
func srDrawCvnsTransformed(pixels []byte, width uint32, layer *srLayer) {
	img := layer.Image
	if img == nil {
		return
	}
	x0, y0, x1, y1 := layer.CvnsRect[0], layer.CvnsRect[1], layer.CvnsRect[2], layer.CvnsRect[3]
	sx0, sy0, sx1, sy1 := layer.CvnsSrcRect[0], layer.CvnsSrcRect[1], layer.CvnsSrcRect[2], layer.CvnsSrcRect[3]
	baseU, baseV := layer.CvnsBase[0], layer.CvnsBase[1]
	stepXX, stepXY := layer.CvnsStepX[0], layer.CvnsStepX[1]
	stepYX, stepYY := layer.CvnsStepY[0], layer.CvnsStepY[1]
	iw, ih := int32(img.W), int32(img.H)
	for row := y0; row < y1; row++ {
		u, v := baseU, baseV
		dy := int(row)
		for col := x0; col < x1; col++ {
			sx := sx0 + int32(u>>10)
			sy := sy0 + int32(v>>10)
			if sx >= sx0 && sx < sx1 && sy >= sy0 && sy < sy1 &&
				sx >= 0 && sx < iw && sy >= 0 && sy < ih {
				s := (int(sy)*img.W + int(sx)) * 4
				d := (dy*int(width) + int(col)) * 4
				var srcA uint16 = 255
				if layer.CvnsUseAlpha {
					srcA = uint16(img.RGBA[s+3])
				}
				srBlendPixel(pixels[d:d+4],
					[3]byte{img.RGBA[s], img.RGBA[s+1], img.RGBA[s+2]}, srcA, layer.Shade)
			}
			u += stepXX
			v += stepXY
		}
		baseU += stepYX
		baseV += stepYY
	}
}

// srSatI32Add 对应 i32 的饱和加法。
func srSatI32Add(a, b int32) int32 {
	v := int64(a) + int64(b)
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	if v < math.MinInt32 {
		return math.MinInt32
	}
	return int32(v)
}

// srCvnsTransformed 对应 draw_rgba_transformed：计算仿射 UV 基与步进并入队。
// UV 以 10 位小数表示；旋转分支先把四边形包围盒旋到设备空间。
func srCvnsTransformed(queue *[]srLayer, fbW, fbH int32, img *format.Image, useAlpha bool, sx0, sy0, sw, sh int32, pivX, pivY, originX, originY, scaleX, scaleY, rotation int32, qx, qy int32, shade srShade) {
	if img == nil || sw <= 0 || sh <= 0 {
		return
	}
	avgScale := (scaleX + scaleY) / 2
	if avgScale < 1 {
		avgScale = 1
	}
	var dstLeft, dstTop, dstW, dstH int32
	var stepXX, stepXY, stepYX, stepYY, baseU, baseV int64
	if rotation == 0 {
		dstLeft = srSatI32Add(qx, pivX-scaleX*originX/1000)
		dstTop = srSatI32Add(qy, pivY-scaleY*originY/1000)
		dstW = sw * scaleX / 1000
		dstH = sh * scaleY / 1000
		stepXX = int64(1024000 / srMaxI32(scaleX, 1))
		stepYY = int64(1024000 / srMaxI32(scaleY, 1))
	} else {
		rev := float64(360-rotation) / 180.0 * math.Pi
		fwd := float64(rotation) / 180.0 * math.Pi
		sinR := int64(math.Sin(rev) * 1024.0)
		cosR := int64(math.Cos(rev) * 1024.0)
		sinF := int32(math.Sin(fwd) * 1024.0)
		cosF := int32(math.Cos(fwd) * 1024.0)
		stepXX = 1000 * cosR / int64(avgScale)
		stepXY = 1000 * sinR / int64(avgScale)
		stepYX = 1000 * int64(math.Cos(math.Pi/2+rev)*1024.0) / int64(avgScale)
		stepYY = 1000 * int64(math.Sin(math.Pi/2+rev)*1024.0) / int64(avgScale)
		side := sw
		if sh > side {
			side = sh
		}
		boxX := pivX - originX
		if sw <= sh {
			boxX -= (sh - sw) / 2
		}
		boxY := pivY - originY
		if sw > sh {
			boxY -= (sw - sh) / 2
		}
		minX, minY := int32(9999), int32(9999)
		maxX, maxY := int32(0), int32(0)
		for _, c := range [4][2]int32{{boxX, boxY}, {boxX + side, boxY}, {boxX, boxY + side}, {boxX + side, boxY + side}} {
			rx := pivX + ((cosF*(c[0]-pivX) - sinF*(c[1]-pivY) + 512) >> 10)
			ry := pivY + ((sinF*(c[0]-pivX) + cosF*(c[1]-pivY) + 512) >> 10)
			if rx < minX {
				minX = rx
			}
			if ry < minY {
				minY = ry
			}
			if rx > maxX {
				maxX = rx
			}
			if ry > maxY {
				maxY = ry
			}
		}
		bw := maxX - minX
		bh := maxY - minY
		baseU = (int64(sw/2) << 10) + cosR*int64(-(bw/2)) - sinR*int64(-(bh/2))
		baseV = (int64(sh/2) << 10) + cosR*int64(-(bh/2)) + sinR*int64(-(bw/2))
		dstLeft = srSatI32Add(qx, pivX-avgScale*(pivX-minX)/1000)
		dstTop = srSatI32Add(qy, pivY-avgScale*(pivY-minY)/1000)
		dstW = avgScale*bw/1000 + 1
		dstH = avgScale*bh/1000 + 1
	}
	x0, y0 := dstLeft, dstTop
	x1 := srSatI32Add(dstLeft, dstW)
	if x1 > fbW {
		x1 = fbW
	}
	y1 := srSatI32Add(dstTop, dstH)
	if y1 > fbH {
		y1 = fbH
	}
	var clipX, clipY int64
	if x0 < 0 {
		clipX = -int64(x0)
		x0 = 0
	}
	if y0 < 0 {
		clipY = -int64(y0)
		y0 = 0
	}
	if x1 <= x0 || y1 <= y0 {
		return
	}
	baseU += stepXX*clipX + stepYX*clipY
	baseV += stepXY*clipX + stepYY*clipY
	if shade.Alpha != 0 {
		*queue = append(*queue, srLayer{
			Kind: srKindCvnsTransformed, Image: img,
			CvnsRect:     [4]int32{x0, y0, x1, y1},
			CvnsSrcRect:  [4]int32{sx0, sy0, sx0 + sw, sy0 + sh},
			CvnsBase:     [2]int64{baseU, baseV},
			CvnsStepX:    [2]int64{stepXX, stepXY},
			CvnsStepY:    [2]int64{stepYX, stepYY},
			CvnsUseAlpha: useAlpha,
			Shade:        shade,
		})
	}
}

func srMaxI32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// ---------------- 抓屏（capture.rs） ----------------

// srScreenCapture 对应 Rust ScreenCapture：0x2304 请求，帧结束时取帧，
// 0x203c 交给场景对象。
type srScreenCapture struct {
	Requested bool
	Image     *format.Image
}

// srRequest 对应 0x304：请求下一次帧结束时抓屏。
func (c *srScreenCapture) srRequest() { c.Requested = true }

// srRelease 对应 0x305：丢弃请求与已抓取的图像。
func (c *srScreenCapture) srRelease() { *c = srScreenCapture{} }

// srAvailable 是 0x2305 查询结果（结果 0 = 是否有抓取图）。
func (c *srScreenCapture) srAvailable() bool { return c.Image != nil }

// srTake 对应 take：把渲染完成的帧存为延迟抓屏，并强制 alpha 为 0xff。
func (c *srScreenCapture) srTake(frame *format.Image) error {
	opaque, err := srOpaqueImage(frame)
	if err != nil {
		return err
	}
	c.Image = opaque
	c.Requested = false
	return nil
}

// srGive 对应 give（0x203c）：把抓取图交给已存在的场景对象并清空抓屏。
func (c *srScreenCapture) srGive(object *sceneObject) error {
	if object == nil {
		return fmt.Errorf("screen image needs an existing object in slots 0..255 itself")
	}
	if c.Image == nil {
		return fmt.Errorf("screen image without a capture leaves an empty image object")
	}
	object.Image = c.Image
	c.Image = nil
	return nil
}

// srOpaqueImage 对应 opaque：32 位读回按 A8R8G8B8/X8R8G8B8 处理，alpha 强制 0xff。
func srOpaqueImage(frame *format.Image) (*format.Image, error) {
	if frame == nil {
		return nil, fmt.Errorf("invalid or oversized RGBA image")
	}
	out := rasterCloneImage(frame)
	for i := 3; i < len(out.RGBA); i += 4 {
		out.RGBA[i] = 0xff
	}
	return out, nil
}
