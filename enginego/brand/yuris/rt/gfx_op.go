package rt

// 显示列表操作（Op）与 pass 契约（对应参考 yu-gfx/src/op.rs、pass.rs、
// group.rs、transition.rs）。
//
// 后端只执行 Op；任何语义缺项都用 OpStatus 的 Unimplemented 显式标记，
// 不允许后端「猜」公式或静默跳过。
//
// 为什么内核需要「操作」这一层而不只是图层列表：同一帧里 COPY/图像加工
// 会改变后续绘制的内容（渲染到纹理），而过渡/掩码改变图层的可见形态。
// 这些是**帧语义**的一部分，Flutter 需要按正确的顺序看到它们；把一切
// 压平成就层列表会丢掉次序，出现「先画后擦」之类的错误结果。

// OpKind 是帧内操作种类。
type OpKind int

const (
	// OpLayer 是普通纹理层。
	OpLayer OpKind = iota
	// OpGroup 是图层组的离屏合成结果作为一层绘制。
	OpGroup
	// OpTransition 是双纹理过渡。
	OpTransition
	// OpMask 是带外部掩码（MID）的层。
	OpMask
	// OpCopy 是 CGACT[COPY/COPY2/TEXCOPY/TEXSSCOPY]（渲染到纹理）。
	OpCopy
	// OpImage 是 CGACT 图像加工（涂色/滤波/旋转/文字烘焙）。
	OpImage
)

// OpStatus 是操作可执行性。
type OpStatus struct {
	// Executable 为 true 表示语义已取证，后端应执行。
	Executable bool
	// Reason 是 Unimplemented 时的稳定原因码。
	Reason string
}

// OpExecutableStatus 是「可执行」。
func OpExecutableStatus() OpStatus { return OpStatus{Executable: true} }

// OpUnimplementedStatus 构造「未实装」状态（Reason 必填，用于审计）。
func OpUnimplementedStatus(reason string) OpStatus {
	return OpStatus{Executable: false, Reason: reason}
}

// MaskDraw 是外部掩码层。
type MaskDraw struct {
	// Layer 是被掩码的层（其 Mask 字段同时给出掩码 ID）。
	Layer *Layer
	// Mask 是掩码层 ID。
	Mask LayerID
}

// GroupDraw 是把组的离屏合成纹理作为普通层画到父层。
//
// 手册 cg/cg.html「レイヤセットについて」与 basic/layer.html：组先把子层
// 合成到自己的离屏目标，组的 A/MODE 作用于**合成后的位图**；E=0 的整组
// 不显示，但组内子层仍可被 CGACT[COPY2] 截图。
type GroupDraw struct {
	// Layer 是组自身属性（A/MODE/E/Z/变换）。组层没有 texture。
	Layer *Layer
	// Offscreen 是组的离屏目标 ID（等于组的 LayerID）。
	Offscreen LayerID
}

// TransitionMaskTransform tracks display operations on the paired layer. psC
// samples its original base texture, so it must apply these operations once.
type TransitionMaskTransform uint8

const (
	MaskReverse TransitionMaskTransform = 1 << iota
	MaskFlipX
	MaskFlipY
)

func maskTransformForAction(action ImageActionKind) TransitionMaskTransform {
	switch action {
	case ImageActionReverse:
		return MaskReverse
	case ImageActionHorizontal:
		return MaskFlipX
	case ImageActionVertical:
		return MaskFlipY
	default:
		return 0
	}
}

// TransitionDraw 是一次双纹理过渡绘制（对应参考 transition.rs）。
//
// 手册 cg/cg.html：T 过渡进行度、TA 过渡精度、TID 过渡图层 ID。
// 引擎证据：FUN_00414ba4 行 905-909 计算 YS_FadeVal；双纹理 YS_Texture1
// （本层）/YS_Texture2（配对层）在 effect Pass1 下取样。
//
// 官方路径：双纹理门控 = 配对层指针非空 && TA >= 1；配对缺失或 TA<1
// 回退单纹理普通层。psC 取配对纹理 **R 通道**作为 mask。
type TransitionDraw struct {
	// Layer 是本层属性（纹理、alpha、blend、变换）。
	Layer *Layer
	// From 是本层纹理（引擎 YS_Texture1）。
	From TextureRef
	// To 是配对纹理（引擎 YS_Texture2；TID 解析结果；Kind=None = 无配对）。
	To TextureRef
	// ToBase 是配对层的**基图**（引擎 YS_Texture2 = 层+0x21c）。
	//
	// 官方转场取样的是层基图，不是 CGACT 加工表面（+0x90）。配对层本身是
	// FILE="" 的 1×1 空层、图案由 CGACT[ID=$TRBUF ID2=$TR1 SIZE=1] 做进
	// 表面时，基图取自该加工命令的 source_texture；没有基图时后端回退
	// To + ToLayer 的加工表面。
	ToBase TextureRef
	// Fade 是 YS_FadeVal 原式计算结果（不 clamp）。
	Fade float64
	// T 原值；>= 256 时覆盖度为满。
	T int16
	// TA 原值（审计；<1 不会产生本 op）。
	TA int16
	// TID 是配对层 ID（原始语义，便于审计）。
	TID *LayerID
	// FromLayer 是 From 实际所属的图层（用于取该层**加工后**的纹理）。
	//
	// ERIS 精灵系统在 _DXMODE=0 下先 CGACT[REVERSE=1] 反色 mask 缓冲层
	// 再交给转场；引擎读的是该层当前像素，因此后端必须把图像加工的覆盖
	// 纹理也用于过渡取样。
	FromLayer *LayerID
	// ToLayer 是 To（mask）实际所属的图层（同上）。
	ToLayer *LayerID
	// MaskTransform applies only when sampling the paired layer's base texture.
	MaskTransform TransitionMaskTransform
}

// Complete 报告是否已完成（T >= 256）：后端直接把覆盖度视为满。
func (t *TransitionDraw) Complete() bool { return t.T >= 256 }

// CopyKind 是复制种类（手册 cg/cgact.html）。
type CopyKind int

const (
	// CopyKindCopy 是 COPY=1：图像 + 属性。
	CopyKindCopy CopyKind = iota
	// CopyKindCopy2 是 COPY2=1：仅图像。
	CopyKindCopy2
	// CopyKindTexCopy 是 TEXCOPY：纹理复制（官方 PASTESPRITE）。
	CopyKindTexCopy
	// CopyKindTexSSCopy 是 TEXSSCOPY（官方 GETSS）。
	CopyKindTexSSCopy
)

// String 是官方命令键名（JSON/诊断用）。
func (k CopyKind) String() string {
	switch k {
	case CopyKindCopy2:
		return "copy2"
	case CopyKindTexCopy:
		return "texcopy"
	case CopyKindTexSSCopy:
		return "texsscopy"
	default:
		return "copy"
	}
}

// CopyKindName 是 String 的显式别名（参考实现的 name() 口径）。
func (k CopyKind) CopyKindName() string { return k.String() }

// CopySourceKind 是复制源种类。
//
// **类型即后端需要读取的像素来源**，后端不得再按窗口表推断：
//
//	Layer  — 源层当前表面 + 冻结的 source_texture/texts
//	Group  — 组内成员层的命令时刻像素（逐成员现绘到离屏）
//	Screen — 主窗口 :/W0/：上次呈现帧（或命令时刻屏幕快照）
type CopySourceKind int

const (
	CopySourceLayer CopySourceKind = iota
	CopySourceGroup
	CopySourceScreen
)

// CopySource 是复制源。
//
// Screen 是主窗口 :/W0/：官方 es_Scenario.yst 的 _DXMODE=0 ELSE 分支直接
// COPY2 :/W0/。它不是离屏组，也不能零拷贝别名/延迟物化 —— 屏幕表面每帧
// 被呈现改写，别名会让快照随下一帧变化。
type CopySource struct {
	Kind CopySourceKind
	// ID 是层/组 id；Screen 时是主窗口组标识（像素语义仍是屏幕，
	// 仅用于诊断/日志定位）。
	ID LayerID
}

// CopySourceLayerRef 构造单层源。
func CopySourceLayerRef(id LayerID) CopySource { return CopySource{Kind: CopySourceLayer, ID: id} }

// CopySourceGroupRef 构造组源。
func CopySourceGroupRef(id LayerID) CopySource { return CopySource{Kind: CopySourceGroup, ID: id} }

// CopySourceScreenRef 构造屏幕源。
func CopySourceScreenRef(id LayerID) CopySource { return CopySource{Kind: CopySourceScreen, ID: id} }

// IsScreen 报告是否为主窗口屏幕（后端只读屏幕表面，不组合成员层）。
func (s CopySource) IsScreen() bool { return s.Kind == CopySourceScreen }

// LayerIDRef 返回源标识（Layer/Group 返回层/组 id；Screen 返回窗口组 id）。
func (s CopySource) LayerIDRef() (LayerID, bool) {
	if len(s.ID) == 0 {
		return nil, false
	}
	return s.ID, true
}

// CopyRegionKind 是复制区域种类。
type CopyRegionKind int

const (
	// CopyRegionFull 是未给区域（整幅复制）。
	CopyRegionFull CopyRegionKind = iota
	// CopyRegionPartial 是局部区域。
	CopyRegionPartial
)

// CopyRegion 是复制区域（引擎 X/Y/X2/Y2 原值；Full = 未给区域）。
//
// 未指定的字段 = **源整幅范围**，不是 0。证据：
//   - 手册 cg/cgact.html 例 29/30 只给部分坐标时仍是整层截图；
//   - ERIS 按钮切片 CGACT[ID="BT.OFF.TMP" ID2=$off COPY2=1 X=0 X2=@sx-1]
//     不带 Y/Y2，官方 title 按钮是整高切片（不是 1px 高）。
//
// 旧实现把缺省值填 0，导致只复制首行（DIV-GFX-054）。
type CopyRegion struct {
	Kind         CopyRegionKind
	X, Y, X2, Y2 *int64
}

// CopyRegionFullValue 返回整幅区域。
func CopyRegionFullValue() CopyRegion { return CopyRegion{Kind: CopyRegionFull} }

// CopyRegionPartialValue 构造局部区域（各字段可缺省）。
func CopyRegionPartialValue(x, y, x2, y2 *int64) CopyRegion {
	return CopyRegion{Kind: CopyRegionPartial, X: x, Y: y, X2: x2, Y2: y2}
}

// Resolve 解析为源纹理上的闭区间 (x0, y0, x1, y1)。
//
// 缺省：x0/y0 = 0，x1 = 宽−1，y1 = 高−1。显式负值/越界由调用方裁剪。
func (r CopyRegion) Resolve(width, height uint32) (int64, int64, int64, int64) {
	maxX := int64(width) - 1
	if maxX < 0 {
		maxX = 0
	}
	maxY := int64(height) - 1
	if maxY < 0 {
		maxY = 0
	}
	if r.Kind == CopyRegionFull {
		return 0, 0, maxX, maxY
	}
	x0 := int64(0)
	if r.X != nil {
		x0 = *r.X
	}
	y0 := int64(0)
	if r.Y != nil {
		y0 = *r.Y
	}
	x1 := maxX
	if r.X2 != nil {
		x1 = *r.X2
	}
	y1 := maxY
	if r.Y2 != nil {
		y1 = *r.Y2
	}
	return x0, y0, x1, y1
}

// CopyTiming 决定 COPY 相对命令流的执行时刻。
//
// 官方在**命令执行时**取源层的当前状态（组源 = 立刻重绘组的当前内容）；
// 旧接手线的 last_rendered_frame 已被受控微场景 Refuted。
type CopyTiming int

const (
	// CopyTimingCommandCurrent 在当前命令处立即执行（COPY 的默认，也是唯一值）。
	//
	// 注意：参考实现删掉了额外的 FrameEnd 变体 —— 官方没有帧末批量执行；
	// 保留本注释就是为了提醒后来者不要再加回来。
	CopyTimingCommandCurrent CopyTiming = iota
)

// String 返回 JSON/诊断用的名字。
func (t CopyTiming) String() string {
	if t == CopyTimingCommandCurrent {
		return "command_current"
	}
	return "unknown"
}

// CopyOp 是一次 CGACT[COPY*] 操作（渲染到纹理）。
type CopyOp struct {
	// Seq 是命令执行序（COPY 与图像加工共用一个单调序号）。
	//
	// 证据：官方在命令处理器里**立即**执行；frame() 按本序号交错输出
	// copy/image 纹理 pass，而不是按类型分组（DIV-GFX-029）。
	Seq uint64
	// ID 是快照 ID（目标层的 TextureRef Snapshot 引用它）。
	ID     CopyID
	Kind   CopyKind
	Source CopySource
	// SourceTexture 是**命令执行时**源图像层的基础纹理（Layer 源才有）。
	//
	// 官方 COPY 在命令到达时立即取像素；源层可能在同一帧稍后被 CGEND
	// 删除（ERIS 按钮快照）。本内核的纹理 pass 在帧末回放，那时源节点
	// 已不存在；因此必须在命令时刻把基础纹理固定下来。
	SourceTexture TextureRef
	// Texts 是**命令执行时**源图层已登记的文本绘制项（Layer 源才冻结；
	// 组源为空 —— 组内层文本由后端按组当前状态合成）。
	//
	// 官方 CGACT[TEXT] 即时写层表面，COPY 天然携带已画文本；命令之后再
	// 画的文本不得进入快照。
	Texts []TextDraw
	// Dest 是复制目标图层路径。
	Dest   LayerID
	Region CopyRegion
	Timing CopyTiming
	Status OpStatus
}

// ImageActionKind 是 CGACT 图像加工种类。
type ImageActionKind int

const (
	ImageActionRectPaint ImageActionKind = iota
	ImageActionRectPaint2
	ImageActionRectPaint3
	ImageActionText
	ImageActionSizeNearest
	ImageActionSizeBilinear
	ImageActionRotation
	ImageActionResize
	ImageActionTrim
	ImageActionMerge
	ImageActionMerge2
	// ImageActionReverse 是 REVERSE=1：RGB 逐通道取反（255-x），alpha 不变。
	ImageActionReverse
	// ImageActionHorizontal 是 HORIZONTAL=1：水平镜像。
	ImageActionHorizontal
	// ImageActionVertical 是 VERTICAL=1：垂直镜像（上下翻转），alpha 不变。
	ImageActionVertical
	ImageActionOther
)

// ImageAction 是 CGACT 图像加工种类（像素语义属图像层；gfx 只记录事实）。
type ImageAction struct {
	Kind ImageActionKind
	// OtherName 在 Kind=ImageActionOther 时保存官方动作名。
	OtherName string
}

// ImageActionOf 构造具体动作。
func ImageActionOf(kind ImageActionKind) ImageAction { return ImageAction{Kind: kind} }

// ImageActionOtherOf 构造未取证动作（名字保留）。
func ImageActionOtherOf(name string) ImageAction {
	return ImageAction{Kind: ImageActionOther, OtherName: name}
}

// Name 返回稳定动作名（JSON/诊断用）。
func (a ImageAction) Name() string {
	switch a.Kind {
	case ImageActionRectPaint:
		return "rectpaint"
	case ImageActionRectPaint2:
		return "rectpaint2"
	case ImageActionRectPaint3:
		return "rectpaint3"
	case ImageActionText:
		return "text"
	case ImageActionSizeNearest:
		return "size"
	case ImageActionSizeBilinear:
		return "size2"
	case ImageActionRotation:
		return "rotation"
	case ImageActionResize:
		return "resize"
	case ImageActionTrim:
		return "trim"
	case ImageActionMerge:
		return "merge"
	case ImageActionMerge2:
		return "merge2"
	case ImageActionReverse:
		return "reverse"
	case ImageActionHorizontal:
		return "horizontal"
	case ImageActionVertical:
		return "vertical"
	}
	return a.OtherName
}

// IsScale 报告是否缩放族：SIZE/SIZE2 与 SIZE3/SIZE4/SIZE5。
//
// SIZE3/4/5 手册无页，但语料用法与 SIZE 完全同形（同为 SX/SY 目标尺寸，
// 可带源区域）。⇒ 几何语义有语料锚点；三者相对 SIZE2 的**重采样滤波差异**
// 未取证，按双线性执行。关键点：不实现会让整层被标 Unimplemented ⇒
// CG/立绘永久不上屏。
func (a ImageAction) IsScale() bool {
	switch a.Kind {
	case ImageActionSizeNearest, ImageActionSizeBilinear:
		return true
	case ImageActionOther:
		return a.OtherName == "size3" || a.OtherName == "size4" || a.OtherName == "size5"
	}
	return false
}

// IsResize 报告 RESIZE（改层尺寸、像素不重采样）。
func (a ImageAction) IsResize() bool { return a.Kind == ImageActionResize }

// IsTrim 报告 TRIM（裁掉完全透明边缘）。
func (a ImageAction) IsTrim() bool { return a.Kind == ImageActionTrim }

// IsMeido 报告 MEIDO（逐通道明度缩放，手册例 7）。
func (a ImageAction) IsMeido() bool { return a.Kind == ImageActionOther && a.OtherName == "meido" }

// IsInPlaceFilter 报告是否为逐层**原地滤镜**族（手册例 5..17 + 无页同族键）。
//
// 这些动作只改本层像素，不涉及 ID2。MERGE/MERGE2/XOR/AND 是**两图层**动作，
// 不在此列。
func (a ImageAction) IsInPlaceFilter() bool {
	switch a.Kind {
	case ImageActionRotation, ImageActionResize, ImageActionTrim:
		return true
	case ImageActionOther:
		switch a.OtherName {
		case "meido", "saido", "akarusa", "mono", "sepia", "mosaic",
			"blur", "blur2", "blur3", "blur4", "blur5", "blur6",
			"diffusion", "whirlpool", "raster", "raster1", "raster2", "raster3",
			"rotation2":
			return true
		}
	}
	return false
}

// IsLayerComposite 报告是否为两图层合成族（ID 上层、ID2 下层、结果写 ID2）。
//
// mask_alpha 不在 CGACT 参数表里，但复用同一后端路径：CG[MID] 的官方语义
// 是 target.a = mask.R。
func (a ImageAction) IsLayerComposite() bool {
	switch a.Kind {
	case ImageActionMerge, ImageActionMerge2:
		return true
	case ImageActionOther:
		return a.OtherName == "xor" || a.OtherName == "and" || a.OtherName == "mask_alpha"
	}
	return false
}

// ChangesExtent 报告这三种动作会**改变层尺寸**（像素面重建），不只是改像素。
func (a ImageAction) ChangesExtent() bool { return a.IsResize() || a.IsTrim() }

// IsBilinearScale 报告走双线性（或更高画质）重采样。
func (a ImageAction) IsBilinearScale() bool {
	if a.Kind == ImageActionSizeBilinear {
		return true
	}
	if a.Kind != ImageActionOther {
		return false
	}
	return a.OtherName == "size3" || a.OtherName == "size4" || a.OtherName == "size5"
}

// ImageActionOfName 按官方动作名解析（IMAGE_ACTIONS 表）。
func ImageActionOfName(name string) (ImageAction, bool) {
	a, ok := imageActionByName[name]
	return a, ok
}

// imageActionByName 是真实 ysc 表（0.495 ERIS）的全部图像动作参数。
//
// 表内容 = ysc.ybn 里 CGACT 的参数声明（RASTER/RASTER2/RASTER3，**没有
// RASTER1**）。引擎按**声明下标**取参数，所以不存在的名字在官方引擎里也
// 取不到值 —— 旧表里的 RASTER1 是凭手册臆测加的，已删（DIV-GFX-039）。
var imageActionByName = map[string]ImageAction{
	"RECTPAINT":   ImageActionOf(ImageActionRectPaint),
	"RECTPAINT2":  ImageActionOf(ImageActionRectPaint2),
	"RECTPAINT3":  ImageActionOf(ImageActionRectPaint3),
	"TEXT":        ImageActionOf(ImageActionText),
	"SIZE":        ImageActionOf(ImageActionSizeNearest),
	"SIZE2":       ImageActionOf(ImageActionSizeBilinear),
	"SIZE3":       ImageActionOtherOf("size3"),
	"SIZE4":       ImageActionOtherOf("size4"),
	"SIZE5":       ImageActionOtherOf("size5"),
	"ROTATION":    ImageActionOf(ImageActionRotation),
	"ROTATION2":   ImageActionOtherOf("rotation2"),
	"RESIZE":      ImageActionOf(ImageActionResize),
	"TRIM":        ImageActionOf(ImageActionTrim),
	"MERGE":       ImageActionOf(ImageActionMerge),
	"MERGE2":      ImageActionOf(ImageActionMerge2),
	"TRANSITION":  ImageActionOtherOf("transition"),
	"TRANSITION2": ImageActionOtherOf("transition2"),
	"XOR":         ImageActionOtherOf("xor"),
	"AND":         ImageActionOtherOf("and"),
	"SAIDO":       ImageActionOtherOf("saido"),
	"MEIDO":       ImageActionOtherOf("meido"),
	"SEPIA":       ImageActionOtherOf("sepia"),
	"AKARUSA":     ImageActionOtherOf("akarusa"),
	"MONO":        ImageActionOtherOf("mono"),
	"VERTICAL":    ImageActionOf(ImageActionVertical),
	"HORIZONTAL":  ImageActionOf(ImageActionHorizontal),
	"MOSAIC":      ImageActionOtherOf("mosaic"),
	"BLUR":        ImageActionOtherOf("blur"),
	"BLUR2":       ImageActionOtherOf("blur2"),
	"BLUR3":       ImageActionOtherOf("blur3"),
	"BLUR4":       ImageActionOtherOf("blur4"),
	"BLUR5":       ImageActionOtherOf("blur5"),
	"BLUR6":       ImageActionOtherOf("blur6"),
	"DIFFUSION":   ImageActionOtherOf("diffusion"),
	"REVERSE":     ImageActionOf(ImageActionReverse),
	"WHIRLPOOL":   ImageActionOtherOf("whirlpool"),
	"RASTER":      ImageActionOtherOf("raster"),
	"RASTER2":     ImageActionOtherOf("raster2"),
	"RASTER3":     ImageActionOtherOf("raster3"),
}

// imageActionOrder 是参数扫描顺序（编译器窗口顺序 = 动作出现顺序）。
var imageActionOrder = []string{
	"RECTPAINT", "RECTPAINT2", "RECTPAINT3", "TEXT", "SIZE", "SIZE2", "SIZE3",
	"SIZE4", "SIZE5", "ROTATION", "ROTATION2", "RESIZE", "TRIM", "MERGE", "MERGE2",
	"TRANSITION", "TRANSITION2", "XOR", "AND", "SAIDO", "MEIDO", "SEPIA",
	"AKARUSA", "MONO", "VERTICAL", "HORIZONTAL", "MOSAIC", "BLUR", "BLUR2",
	"BLUR3", "BLUR4", "BLUR5", "BLUR6", "DIFFUSION", "REVERSE", "WHIRLPOOL",
	"RASTER", "RASTER2", "RASTER3",
}

// ImageTargetBase 是命令时刻目标层的基面状态。
//
// 与 ImageOp.SourceTexture 对称：官方 CGACT 在命令处理体内立即执行，
// 目标层随后被 CGEND 删除**不会撤销**已经写入的像素。延迟回放到帧末时
// 目标层可能已不存在；这里冻结目标层当时的纹理、实色填充和显式尺寸，
// 后端才能按官方命令时刻重建基面。
//
// **只在目标层已被删除时使用**。目标层仍存活（包括随后被 CG[FILE] 换图）
// 时后端用活层当前像素；否则缩略图/hover 槽位会把上一张图写回来。
type ImageTargetBase struct {
	// Texture 是目标层命令时刻的纹理。
	Texture TextureRef
	// Fill 是 CG[FILE=""]/整层 RECTPAINT* 的实色像素（SolidBlack1x1 使用）。
	Fill *[4]uint8
	// Size 是目标层命令时刻的显式尺寸（nil = 纹理自然尺寸）。
	Size *SizeU32
}

// ImageOp 是一次图像加工操作。
type ImageOp struct {
	// Seq 是命令执行序（与 CopyOp.Seq 同一序列，用于交错输出）。
	Seq uint64
	// Frame identifies the logical tick for state-only audit/replay. A live
	// compositor commits its result immediately instead of replaying history.
	Frame uint64
	// Source 是源图层（ID；ID2 存在时加工结果写入目标层）。
	Source LayerID
	// Source2 是第二源图层（ID2；仅 TRANSITION 用）。
	//
	// 语料唯一用法：CGACT[TRANSITION=1 SET=@L.F2(@LNO) ID=$LB1 ID2=$LB2 ID3=$LB3]
	// —— $LB1=旧图、$LB2=新图，混合结果写进 $LB3。所以这个动作的「目标」
	// 是 **ID3**，ID2 是第二个输入。
	Source2 LayerID
	// HasSource2 区分「空路径」与「未给该源」。
	HasSource2 bool
	// Source3 是第三源图层（ID3；**仅 TRANSITION2** 的逐像素遮罩/权重图）。
	//
	// 官方 TRANSITION2 执行体：ID=源 A、ID2=源 B、ID3=遮罩、ID4=目标；
	// SET=进度、SET2=遮罩对比。
	Source3    LayerID
	HasSource3 bool
	// Target 是 ID2（复制/加工结果目标；空 = 原地加工）。
	Target LayerID
	// SourceTexture 是命令时刻源层的基图。
	//
	// 官方 CGACT 在命令到达时就**立即执行**，源层随后被 CGEND 删除不影响
	// 结果；帧末回放需要这份快照身份。
	SourceTexture TextureRef
	// TargetBase 是命令时刻目标层的基面（纹理/实色填充/显式尺寸）。
	TargetBase *ImageTargetBase
	Action     ImageAction
	// Set 是 SET 原值。
	Set    EngineValue
	HasSet bool
	// Set2 是 SET2 原值。
	Set2    EngineValue
	HasSet2 bool
	// SetStr 是 SETSTR 原文（CP932 字节）。
	SetStr []byte
	// SX/SY 是 SIZE/SIZE2 的目标宽高（**浮点**：实测 SY=825.5）。
	SX, SY *float64
	// X/Y/X2/Y2 是源区域左上与右下的**浮点**像素坐标。
	//
	// 精灵系统把位置拆成「整数部分」+「小数部分」两条参数传进来；取整会让
	// 慢速移动（每帧 0.1–0.5px）变成「几帧不动再跳 1px」的抖动。
	X, Y, X2, Y2 *float64
	// RegionFromFixed 报告源区域是否按「图层位置 + 百分位偏移」给出。
	//
	// FX/100 = X1 - LEFT_X 是**相对屏幕位置的偏移**，不是源坐标；标志为
	// true 时 frame() 输出前会把目标层的最终位置加到 x/y/x2/y2，后端因此
	// 始终只看到绝对源坐标。
	RegionFromFixed bool
	// AlphaAware 是命令时刻源层的官方 [+0x86]（模糊族消费者）。
	AlphaAware bool
	// SourceAlpha 是命令时刻**上层**（ID）的图层不透明度 [+0x80]（0..256）。
	//
	// 只有合并族（MERGE/MERGE2）消费它；MERGE2 还多一个下层的层 alpha。
	SourceAlpha int16
	// TargetAlpha 是命令时刻**下层**（ID2；缺省 = 目标）的图层不透明度。
	//
	// 仅 MERGE2 消费；MERGE 不吃。
	TargetAlpha int16
	// ResizeBase 是 RESIZE 执行前的源表面尺寸（像素）。
	//
	// 官方同时改写图层矩形：newW = srcW + X + X2、newH = srcH + Y + Y2。
	// gfx 在命令时刻已经用这个基数更新层尺寸，后端回放时若按**已更新**的
	// 矩形重建 1×1 符号表面，会把增量再加一遍，所以这里冻结执行前的基数。
	ResizeBase *SizeU32
	Status     OpStatus
}

// PassTargetKind 是 pass 目标种类。
type PassTargetKind int

const (
	// PassTargetScreen 是最终屏幕（视口尺寸 = GfxFrame.Width/Height）。
	PassTargetScreen PassTargetKind = iota
	// PassTargetOffscreen 是图层组的离屏目标。
	PassTargetOffscreen
	// PassTargetTexture 是某个图层的纹理（复制/图像加工，不直接呈现）。
	PassTargetTexture
)

// PassTarget 是 pass 目标。
type PassTarget struct {
	Kind PassTargetKind
	// ID 是离屏/纹理目标（Screen 时为空）。
	ID LayerID
}

// PassTargetScreenValue 返回屏幕目标。
func PassTargetScreenValue() PassTarget { return PassTarget{Kind: PassTargetScreen} }

// SackTargetOffscreen 构造离屏目标。
func PassTargetOffscreenValue(id LayerID) PassTarget {
	return PassTarget{Kind: PassTargetOffscreen, ID: id}
}

// PassTargetTextureValue 构造纹理目标。
func PassTargetTextureValue(id LayerID) PassTarget {
	return PassTarget{Kind: PassTargetTexture, ID: id}
}

// Name 返回 pass 目标短名（JSON/诊断用）。
func (t PassTarget) Name() string {
	switch t.Kind {
	case PassTargetScreen:
		return "screen"
	case PassTargetOffscreen:
		return "offscreen"
	default:
		return "texture"
	}
}

// Pass 是一个渲染 pass：一个目标 + 有序操作。
//
// pass 顺序是契约的一部分：
//  1. Texture(target) 的复制/图像加工（按命令顺序）；
//  2. 组的离屏 pass（后序：子组先于父组）；
//  3. 屏幕 pass（最后）。
//
// 后端不得重排；可以在不改变可见结果的前提下去重/缓存。
type Pass struct {
	Target PassTarget
	Ops    []Op
	// Clear 是离屏目标的清屏；屏幕 pass 用 GfxFrame.Clear（此处为 nil）。
	Clear *Clear
}

// Op 是一条绘制/复制/图像操作。
type Op struct {
	Kind OpKind
	// Layer 用于 OpLayer / OpMask / OpTransition / OpGroup（组的自身属性）。
	Layer *Layer
	// Group 用于 OpGroup。
	Group *GroupDraw
	// Transition 用于 OpTransition。
	Transition *TransitionDraw
	// Mask 用于 OpMask。
	Mask *MaskDraw
	// Copy 用于 OpCopy。
	Copy *CopyOp
	// Image 用于 OpImage。
	Image *ImageOp
}

// OpOfLayer 构造普通层 op。
func OpOfLayer(l *Layer) Op { return Op{Kind: OpLayer, Layer: l} }

// OpOfGroup 构造组 op。
func OpOfGroup(g *GroupDraw) Op { return Op{Kind: OpGroup, Layer: g.Layer, Group: g} }

// OpOfTransition 构造过渡 op。
func OpOfTransition(t *TransitionDraw) Op {
	return Op{Kind: OpTransition, Layer: t.Layer, Transition: t}
}

// OpOfMask 构造掩码 op。
func OpOfMask(m *MaskDraw) Op { return Op{Kind: OpMask, Layer: m.Layer, Mask: m} }

// OpOfCopy 构造复制 op。
func OpOfCopy(c *CopyOp) Op { return Op{Kind: OpCopy, Copy: c} }

// OpOfImage 构造图像加工 op。
func OpOfImage(i *ImageOp) Op { return Op{Kind: OpImage, Image: i} }

// Status 返回 op 的可执行性。
func (o Op) Status() OpStatus {
	switch o.Kind {
	case OpLayer, OpGroup, OpTransition, OpMask:
		if o.Layer == nil {
			return OpExecutableStatus()
		}
		return layerStatusToOpStatus(o.Layer.Status)
	case OpCopy:
		return o.Copy.Status
	default:
		return o.Image.Status
	}
}

func layerStatusToOpStatus(s LayerStatus) OpStatus {
	if s.Executable {
		return OpExecutableStatus()
	}
	return OpUnimplementedStatus(s.Reason)
}
