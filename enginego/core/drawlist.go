package core

// DrawList 是"图层绘制清单"：GPU 合成模式下引擎交给宿主的唯一画面数据。
//
// 为什么要有它：位图模式（Compose）要求引擎在 CPU 上逐像素混合 92 万像素
// （1280×720 实测 7–10ms），再跨 isolate 传 3.7MB、Dart 再解码成 ui.Image，
// 每帧总成本 20–28ms。而画面本质只是"背景 + 立绘 + 对话框 + 按钮 + 文字"
// 几十个纹理的深度排序叠加——这是 GPU 的原生工作。清单只有几 KB，纹理解码
// 一次常驻显存，合成降到 0.3–1ms。
//
// 与 Compose 的关系：**二选一**。引擎实现 DrawListReporter 时宿主走清单路径，
// 否则继续走 Compose 位图路径（其余 7 个品牌都在后者，不受影响）。
//
// 语义必须与 CPU 合成器（rt/frame_render.go）逐像素一致：
//   - 所有坐标/尺寸在 Go 侧已 round 成整数，宿主不得再取整；
//   - 负的宽/高表示翻转（层级 flip，见 drawSurface 的 flipX/flipY）；
//   - alpha 已 clamp 到 0..1；混合模式已过 EngineEffective 归约；
//   - 组离屏表面与屏幕表面最终都**强制不透明**（官方 alpha 写掩码语义），
//     宿主在离屏 pass 结束时必须 dstOver 一层不透明黑。
type DrawList struct {
	// Version 是协议版本（宿主不认识就退回位图路径）。
	Version uint32
	// ListID 是清单序号（单调递增）。宿主据此淘汰旧清单引用的纹理。
	ListID uint64
	// Sig describes the geometry and baked texture revisions. A host that has
	// published the matching list can retain those resources.
	Sig uint64
	// TextOnly is an engine-side reuse hint, not a host acknowledgement.
	// Script text baked into a texture still changes the list's signature.
	TextOnly bool
	// Width/Height 是画布尺寸（引擎坐标系，宿主据此映射点击与文字坐标）。
	Width, Height int32
	// Nearest 为真时纹理采样用最近邻（对应 GfxConfig.Filter 的 non-bilinear）。
	Nearest bool
	// Clear 是屏幕清屏色 0xAARRGGBB（GfxFrame.Clear）。
	Clear uint32
	// Unsupported 非空表示本帧含清单表达不了的内容（"copy"/"image"/"mask"），
	// 宿主必须改走 Compose 位图路径，否则会丢内容。
	Unsupported string
	// Partial 为真表示本帧的纹理像素还没传完（受单次 RPC 字节预算限制）。
	// 宿主应把缺纹理的层留空，后续帧会补上；不要因此判定"引擎坏了"。
	Partial bool

	// Textures 是本清单引用到的纹理描述（去重后的并集）。
	Textures []TexDesc
	// Passes 按执行顺序排列：先离屏 pass（后序，子组在前），最后屏幕 pass。
	Passes []DrawPass
	// Baked 是本次需要**新上传**的纹理像素（只含内容变化的那几张）。
	// 稳态约 36KB/帧（位图路径是 3600KB/帧），这是清单路径的主要收益。
	//
	// 注意：清单路径**不使用**这个字段（它走 OpBakeTexture 零拷贝下发）。
	// 保留是为了让"内联像素"这条兼容路径仍然可用（调试/旧宿主）。
	Baked []BakedTex
	// NeedTextures 是本帧需要、但宿主缓存里可能没有的纹理 ID 列表。
	// 宿主据此调 OpBakeTexture 逐张补齐（单次几十字节，不阻塞 UI 线程）。
	NeedTextures []uint32
}

// HasTransition reports whether presenting this list uses the psC path.
func (dl DrawList) HasTransition() bool {
	for _, pass := range dl.Passes {
		for _, op := range pass.Ops {
			if op.Kind == OpKindTransition {
				return true
			}
		}
	}
	return false
}

// BakedTex 是一张烘焙好的图层表面（BGRA，与帧输出同字节序）。
type BakedTex struct {
	TexID uint32
	W, H  int
	Rev   uint32
	BGRA  []byte
}

// TexKind 决定纹理的身份与生命周期。
type TexKind uint8

const (
	// TexAsset 是解码后的资产图（常驻，宿主按 ID 缓存，永不释放）。
	TexAsset TexKind = iota
	// TexSolid 是 1×1 实色（Layer.Fill 或 CG[FILE=""]）。常驻。
	TexSolid
	// TexOffscreen 是组离屏合成结果，按帧修订（宿主按 (ID,Rev) 缓存）。
	TexOffscreen
	// TexSnapshot 是 COPY/COPY2 的冻结结果（按 CopyID 缓存，跨帧有效）。
	TexSnapshot
	// TexMovie 是宿主平台解码的影片帧（引擎不产像素）。
	TexMovie
)

// TexDesc 描述一张纹理的来历。
//
// ID 是**权威句柄**：同一 ID 永远指同一张图，宿主可长期缓存。Hash 只是
// 去重提示（内容相同可共享一张上传）。Asset 为空且 Kind=TexSolid 时用 RGBA。
type TexDesc struct {
	ID   uint32
	Kind TexKind
	// Asset 是资产键（引擎已解析好扩展名探测，宿主直接用它读图）。
	Asset string
	// W/H 是纹理自然尺寸（像素）。
	W, H uint32
	// RGBA 是 TexSolid 的 0xAARRGGBB。
	RGBA uint32
	// CopyID 是 TexSnapshot 的快照号（宿主按它缓存）。
	CopyID uint64
	// Rev 是内容修订号：Kind=TexOffscreen 时每帧可能变化，宿主按 (ID,Rev) 缓存。
	Rev uint32

	// MaskRed marks a shader-only texture. BakeTextureInto sends its straight
	// red channel in an opaque BGRA image, even where the source alpha was zero.
	MaskRed bool

	// BlankAsTransparent 只在 CG[FILE=""] 的 1×1 空白面上有意义：
	// DIV-GFX-085 已取证，官方在两个消费点读到不同像素——
	//   - 直接绘制 / 过渡取样：不透明黑（手册「1x1サイズの黒画像」）；
	//   - 像素运算（CGACT 的源）：四字节全 0（透明）。
	// 宿主必须按这一位选对口径，否则黑幕淡入会整屏闪黑。
	BlankAsTransparent bool
}

// DrawPass 是一次绘制目标。屏幕 pass 的 Target=PassScreen；离屏 pass 是
// 组合成（Target=PassOffscreen，写入 ID 指定的纹理）。
type DrawPass struct {
	Target PassTarget
	// TexID 是离屏 pass 的输出纹理（屏幕 pass 为 0）。
	TexID uint32
	W, H  uint32
	// Clear 是离屏 pass 的清屏色 0xAARRGGBB（屏幕 pass 用 DrawList.Clear）。
	Clear uint32
	Ops   []DrawOp
}

// PassTarget 区分屏幕与离屏目标。
type PassTarget uint8

const (
	PassScreen PassTarget = iota
	PassOffscreen
)

// DrawOpKind 是绘制项种类。
type DrawOpKind uint8

// DrawBlendSiglusSubtract removes premultiplied RGB from an opaque destination.
const DrawBlendSiglusSubtract uint8 = 9

const (
	// OpKindLayer 是单张纹理按几何/alpha/混合画上去（最常见）。
	OpKindLayer DrawOpKind = iota
	// OpKindGroup 是把某个离屏 pass 的结果当一层画上去（属性取 Layer）。
	OpKindGroup
	// OpKindTransition 是双纹理过渡（带遮罩，fragment shader）。
	OpKindTransition
	// OpKindSolid is a rectangle drawn without a texture.
	OpKindSolid
)

// DrawOp 是一条绘制项。
//
// 只有 OpKindLayer / OpKindGroup 需要 Tex；过渡额外需要 MaskTex。
type DrawOp struct {
	Kind DrawOpKind
	// Tex 是主纹理（OpKindLayer 的图、OpKindGroup 指向的离屏纹理）。
	Tex uint32
	// X/Y 是目标左上角（引擎像素，已 round）。
	X, Y int32
	// W/H 是目标尺寸（已 round）；**负数表示翻转**（drawSurface 的 flipX/flipY）。
	W, H int32
	// Alpha 是层 alpha，0..1（已 clamp；官方 A 原值 0..256 折半后结果）。
	Alpha float32
	// Blend 是混合模式（已过 EngineEffective 归约；见 BlendMode 常量）。
	Blend uint8
	// Order/Layer is the source sprite's draw sorter in the engine render
	// tree. Hosts use it to merge the frame's text runs (which carry the same
	// sorter space) into this op stream in the original stable draw order.
	// Ops that are not stage sprites (groups/transitions) leave both zero;
	// the Siglus cursor uses the terminal (MaxInt32, MaxInt32).
	Order, Layer int32
	// Seq is the 1-based index of the sprite in the engine's flattened DFS
	// sprite stream. Text runs carry the same stream's insertion ordinal for
	// their object group, so Seq is the primary merge key and (Order,Layer)
	// only breaks ties inside one group. 0 means "no sequence"
	// (group/transition ops).
	Seq int32
	// Color holds 0xAARRGGBB for OpKindSolid. Text remains in the frame's runs.
	Color uint32
	// Clip 非空时是裁剪矩形 [x0,y0,x1,y1]（引擎像素，已 round）。
	Clip *[4]int32

	// ---- 过渡专用（Kind=OpKindTransition）----
	// MaskTex 是遮罩纹理（读它的 R 通道）。
	MaskTex uint32
	// Fade 是过渡进度（GfxState 已算好的 FadeValue，0..1）。
	Fade float64
	// TA 是过渡 TA 原值（0..256），参与覆盖度公式。
	TA int32
	// MaskTransform uses bits 0/1/2 for invert red, flip X and flip Y.
	MaskTransform uint8

	// Affine maps source pixels to engine coordinates in column order
	// [xx,yx,xy,yy,tx,ty]. Source uses texture pixel bounds.
	Affine *[6]float64
	Source *[4]int32

	// FxMode 是 OpKindTransition 的附加 shader 转场族（0=纯遮罩交叉淡化，
	// 旧行为）。非 0 时 FxMode 直接填 Rust wipe 类型号（50/200/210…243，
	// 页翻 300/301 另见 page_wipe.wgsl），FxParams 填该族的 option 原值
	// 数组（下标与 wipe.wgsl 的 option(i) 对齐，最多 16 项）。语义以
	// wipe.wgsl 的 affected_color 为准（current=新场景、next=旧场景），
	// Dart 侧 engine_transition.frag 必须逐式复刻。
	FxMode   uint32
	FxParams [16]float64
}

// DrawListReporter 由支持 GPU 合成清单的引擎实现（目前只有 yuris）。
//
// 实现方约定：
//   - DrawList() 在 Compose 之前调用（宿主每帧取一次，不需要 dst 指针）；
//   - 返回的清单在下次 Compose/Advance 之前有效；
//   - TextRuns() 仍然照旧提供文字覆盖层（复用现有 f104..f122 字段）。
//
// 为什么用"先取清单"而不是"Compose 带清单"：清单路径完全不需要宿主提供
// 位图缓冲，复用 Compose 的 dst 参数会强迫宿主继续分配 3.7MB 缓冲。
type DrawListReporter interface {
	DrawList() DrawList
}

// DrawListCapabilities describes optional rendering operations the presenter can
// actually execute. Keeping this opt-in preserves the RGBA bitmap fallback for
// older native/Flutter combinations and devices without a shader backend.
type DrawListCapabilities uint32

const (
	DrawListTransitionPSC DrawListCapabilities = 1 << iota
	DrawListSolidRects
	// UploadTiles opts into adjacent point-sampled image draws with hard edges.
	DrawListUploadTiles
	DrawListAffineLayers
	DrawListSiglusMask
	// Exact saturated subtraction on opaque Siglus render targets.
	DrawListSiglusBlend
)

type DrawListCapabilityReporter interface {
	DrawListWithCapabilities(DrawListCapabilities) DrawList
}

// BakedTexInfo 是一张纹理的尺寸/修订信息（不含像素）。
type BakedTexInfo struct {
	W, H int
	Rev  uint32
}

// DrawListBakeProvider 由支持"按需取纹理像素"的引擎实现。
//
// 与 DrawListReporter 配套使用：Reporter 给清单，Provider 给像素。
// 拆成两步是为了让单次 RPC 都很小（见 wire.OpBakeTexture 的注释）。
type DrawListBakeProvider interface {
	// BakeTextureInto 把 texID 的像素写进 dst（BGRA，最多 len(dst) 字节），
	// 返回实际写入字节数与纹理信息。写不下或未就绪时返回 0。
	BakeTextureInto(texID uint32, dst []byte) (BakedTexInfo, int)
}
