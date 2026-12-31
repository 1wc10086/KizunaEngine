package rt

import "math"

// 图层/混合/变换契约（对应参考 yu-gfx/src/layer.rs）。
//
// 证据来源（详见 docs/render-parity.md）：
//   - 手册 cg/cg.html（CG 参数与 MODE 0..18 名称）、basic/layer.html（ID/路径/Z/图层组）；
//   - 官方引擎 0.495 yu-ris.exe（sha256 4f5eefa3…）Ghidra 反编译：
//     FUN_00414ba4（逐层绘制，A 的 clamp、MODE 状态序列、FadeVal 公式）、
//     FUN_00413dc8（递归遍历，E/纹理判空与子层先画）。
//
// **本文件只保存引擎单位与原始值**：不做颜色归一化、不做几何取整、
// 不把 A 换成 0..1 浮点。后端按后端契约执行。

// LayerID 是图层 ID / 规范化后的路径（CP932 原始字节；引擎按字节比较，大小写敏感）。
type LayerID []byte

// Display 是稳定显示形式：可打印 ASCII 原样，其余字节 `\xNN`。
func (id LayerID) Display() string {
	out := make([]byte, 0, len(id))
	for _, b := range id {
		if b >= 0x20 && b < 0x7F {
			out = append(out, b)
		} else {
			out = append(out, '\\', 'x', hexDigit(b>>4), hexDigit(b&0xF))
		}
	}
	return string(out)
}

// Bytes 返回底层字节（避免到处写 []byte(id)）。
func (id LayerID) Bytes() []byte { return id }

func hexDigit(v byte) byte {
	if v < 10 {
		return '0' + v
	}
	return 'a' + v - 10
}

// EngineValue 是引擎标量（参数原值）。字符串保留 CP932 字节。
type EngineValue struct {
	Kind  ValueKind
	Int   int64
	Float float64
	Str   []byte
}

// EngineValueFromValue 把运行核 Value 投影成引擎标量（复制字符串）。
func EngineValueFromValue(v Value) EngineValue {
	switch v.Kind {
	case ValueInt:
		return EngineValue{Kind: ValueInt, Int: v.Int}
	case ValueFloat:
		return EngineValue{Kind: ValueFloat, Float: v.Float}
	default:
		return EngineValue{Kind: ValueStr, Str: append([]byte(nil), v.Str...)}
	}
}

// AsInt 取整数；浮点仅当小数部分为 0 时接受（引擎 as_int 口径）。
func (e EngineValue) AsInt() (int64, bool) {
	switch e.Kind {
	case ValueInt:
		return e.Int, true
	case ValueFloat:
		if e.Float == math.Trunc(e.Float) && !math.IsInf(e.Float, 0) && !math.IsNaN(e.Float) {
			return int64(e.Float), true
		}
	}
	return 0, false
}

// AsF64 取浮点（整数原值也接受）。
func (e EngineValue) AsF64() (float64, bool) {
	switch e.Kind {
	case ValueInt:
		return float64(e.Int), true
	case ValueFloat:
		return e.Float, true
	}
	return 0, false
}

// AsPx 是**需要整数像素**的槽读取：整数取原值，浮点四舍五入。
//
// 只用于语义上确实是整数的槽：层 Z（排序键）、层 SX/SY（纹理尺寸）。
// 位置类（CG[X/Y]、CGACT 源区域）一律走 AsF64 保留亚像素 —— 取整会把
// 慢速移动量化成阶梯（2026-10-26 实测）。与 AsInt 的区别只在这里：
// 后者遇 fract()!=0 返回 false（调用方会当成「参数未给」）。
func (e EngineValue) AsPx() (int64, bool) {
	switch e.Kind {
	case ValueInt:
		return e.Int, true
	case ValueFloat:
		if isFinite(e.Float) {
			return int64(math.Round(e.Float)), true
		}
	}
	return 0, false
}

// AsBytes 取字符串原字节。
func (e EngineValue) AsBytes() ([]byte, bool) {
	if e.Kind == ValueStr {
		return e.Str, true
	}
	return nil, false
}

// Truthy 是引擎参数真值判定（数值非零 / 字符串非空）。
func (e EngineValue) Truthy() bool {
	switch e.Kind {
	case ValueInt:
		return e.Int != 0
	case ValueFloat:
		return e.Float != 0.0
	case ValueStr:
		return len(e.Str) > 0
	}
	return false
}

func isFinite(v float64) bool { return !math.IsInf(v, 0) && !math.IsNaN(v) }

// SizeU32 是引擎屏幕/离屏尺寸（像素）。
type SizeU32 struct {
	Width  uint32
	Height uint32
}

// RectI 是引擎整数矩形（左上 + 宽高，像素，不做半像素修正）。
type RectI struct {
	X      int64
	Y      int64
	Width  int64
	Height int64
}

// TextureKind 是纹理引用种类。
type TextureKind int

const (
	// TextureKindNone 是尚未解析（例如只给了 RID/MID 的层）。
	//
	// **必须是 0**：Go 的零值 TextureRef{} 在大量「命令时刻未取到纹理」的
	// 路径上直接当默认值用；若 Asset 是 0，零值会被误读成「有资产但 key 为空」。
	TextureKindNone TextureKind = iota
	// TextureKindAsset 是逻辑资产路径（CP932 原始字节；不在这里做扩展名探测）。
	TextureKindAsset
	// TextureKindSolidBlack1x1 是 CG[FILE=""]：手册「1x1 サイズの黒画像生成」。
	//
	// 官方空串分支把 1×1 新缓冲的四个字节全写 0（REA 0x40c5f8），所以
	// **同一个符号有两个消费口径**：像素运算（CGACT[SIZE/COPY/MERGE] 的源、
	// 文本基面）读到四零透明；直接绘制/双纹理过渡取样按手册呈现为黑。
	// 区分由渲染后端的 resolve_ref(blank=…) 承担，不能把符号本身改成透明。
	TextureKindSolidBlack1x1
	// TextureKindOffscreen 是图层组的实时离屏合成纹理（组自身不落盘）。
	TextureKindOffscreen
	// TextureKindSnapshot 是 CGACT[COPY/COPY2] 或 CGACT[TEXCOPY] 产生的纹理快照。
	TextureKindSnapshot
	// TextureKindMovie 是 YMV[FRAME]：影片的某一帧（颜色 + alpha 双平面），
	// 像素由资产管线按 (资产, 帧号) 物化。
	TextureKindMovie
)

// TextureRef 是纹理引用：后端句柄/资产 key，**不是像素字节或 GPU 类型**。
type TextureRef struct {
	Kind TextureKind
	// Asset 用于 Asset / Movie 的资产 key（CP932 原字节）。
	Asset []byte
	// ID 用于 Offscreen / Snapshot。
	ID LayerID
	// CopyID 用于 Snapshot。
	CopyID CopyID
	// Frame 用于 Movie（已钳位的帧号）。
	Frame uint32
}

// TextureAssetRef 构造资产纹理引用。
func TextureAssetRef(key []byte) TextureRef {
	return TextureRef{Kind: TextureKindAsset, Asset: key}
}

// TextureOffscreenRef 构造离屏组纹理引用。
func TextureOffscreenRef(id LayerID) TextureRef {
	return TextureRef{Kind: TextureKindOffscreen, ID: id}
}

// TextureSnapshotRef 构造快照纹理引用。
func TextureSnapshotRef(id CopyID) TextureRef {
	return TextureRef{Kind: TextureKindSnapshot, CopyID: id}
}

// TextureMovieRef 构造影片帧纹理引用。
func TextureMovieRef(asset []byte, frame uint32) TextureRef {
	return TextureRef{Kind: TextureKindMovie, Asset: asset, Frame: frame}
}

// IsAssetLike 报告该引用是否能被像素加工解析成像素（Asset/SolidBlack/Snapshot/Movie）。
func (t TextureRef) IsAssetLike() bool {
	switch t.Kind {
	case TextureKindAsset, TextureKindSolidBlack1x1, TextureKindSnapshot, TextureKindMovie:
		return true
	}
	return false
}

// MovieState 是图层当前挂接的影片（官方 [层+0xa0] 指向的 0x24 字节结构）。
type MovieState struct {
	// Asset 是影片资产 key（YMV[FILE] 原字节）。
	Asset []byte
	// Info 是容器元数据（gfx 不读文件，由 VM/宿主注入）。
	Info MovieInfo
	// Frame 是当前帧（已钳位）。
	Frame uint32
}

// CopyID 是纹理快照编号（稳定、单调；只在复制项存活期内有效）。
type CopyID uint64

// ImageFormat 是引擎 yscfg 扩展名探测码的**规范化形态**。
//
// 为什么不再直接等于引擎码：0.500 换了码表（1/2 互换、5 从 `.psb` 换成
// `.ydg`、新增 6..9），同一引擎码在不同版本指向不同格式。若 ImageFormat
// 直接存原始码，JSON 诊断里的 name/code 就会随版本漂移，而参考实现
// （yu-gfx/src/layer.rs `ImageFormat` + json.rs `image_format`）用的是
// **规范化枚举**：name 是格式名，code 是诊断码（Png=1 … Avif=10），
// 与引擎码无关。这里逐项对齐该表。
//
// 证据：0.495 及更早 `FUN_0040c9b4`（1→.png 2→.bmp 3→.jpg 4→.gif
// 5→.psb）；0.500 `FUN_0046fb18`（1→.bmp 2→.png 3→.jpg 4→.gif 5→.ydg
// 6→.webp 7→.jxl 8→.qoi 9→.avif）。两表由 format.ImageExtension 提供
// 单一真值，本类型的 Extension 必须与它逐项一致。
type ImageFormat uint8

const (
	ImageFormatPng ImageFormat = 1
	ImageFormatBmp ImageFormat = 2
	ImageFormatJpg ImageFormat = 3
	ImageFormatGif ImageFormat = 4
	ImageFormatPsb ImageFormat = 5
	// ImageFormatWebp 是通用扩展名能力（不来自 yscfg 码表；0.500 码 6）。
	ImageFormatWebp ImageFormat = 6
	// ImageFormatYdg 是 0.500 码 5（与旧表 5=psb 撞号，故诊断码顺延）。
	ImageFormatYdg ImageFormat = 7
	// ImageFormatJxl / Qoi / Avif 是 0.500 码 7/8/9。
	ImageFormatJxl  ImageFormat = 8
	ImageFormatQoi  ImageFormat = 9
	ImageFormatAvif ImageFormat = 10
	// ImageFormatOther 是表内未定义码的归类（名称 "other"）。
	ImageFormatOther ImageFormat = 11
	// imageFormatUnknownBase 是未定义码的承载基线：未定义码 c 存为
	// 0x80+c，Code() 反推回 c（与参考 `Other(c)` 的诊断码一致）。
	imageFormatUnknownBase ImageFormat = 0x80
)

// ImageFormatFromCode 解析 0.495 及更早的探测码（1=png 2=bmp 3=jpg
// 4=gif 5=psb）；未定义码保留原值（0x80+c，见 imageFormatUnknownBase）。
func ImageFormatFromCode(code uint8) ImageFormat {
	switch code {
	case 1:
		return ImageFormatPng
	case 2:
		return ImageFormatBmp
	case 3:
		return ImageFormatJpg
	case 4:
		return ImageFormatGif
	case 5:
		return ImageFormatPsb
	}
	return unknownImageFormat(code)
}

// ImageFormatFromCodeV500 解析 0.500 商业分支的探测码
// （1=bmp 2=png 3=jpg 4=gif 5=ydg 6=webp 7=jxl 8=qoi 9=avif）。
//
// 证据：0.500 `<v500-relirium>` `FUN_0046fb18`；yscfg 实测序
// `05 01 02 06 07 08 09 03`（ydg→bmp→png→webp→jxl→qoi→avif→jpg）。
func ImageFormatFromCodeV500(code uint8) ImageFormat {
	switch code {
	case 1:
		return ImageFormatBmp
	case 2:
		return ImageFormatPng
	case 3:
		return ImageFormatJpg
	case 4:
		return ImageFormatGif
	case 5:
		return ImageFormatYdg
	case 6:
		return ImageFormatWebp
	case 7:
		return ImageFormatJxl
	case 8:
		return ImageFormatQoi
	case 9:
		return ImageFormatAvif
	}
	return unknownImageFormat(code)
}

// unknownImageFormat 把未定义码装进 0x80+c；c ≥ 0x80 时上溢无位可表达，
// 归到 ImageFormatOther（真实 yscfg 码表只有 1..9，不会走到这里）。
func unknownImageFormat(code uint8) ImageFormat {
	if code >= 0x80 {
		return ImageFormatOther
	}
	return imageFormatUnknownBase + ImageFormat(code)
}

// imageFormatV500 报告 yscm 版本是否使用 0.500 扩展码表。
//
// 门控是**精确 500**，与参考实现四处消费点一致（yu-engine、yu-gfx、
// handlers/file_io、handlers/media_info 全写 `yscm.version == 500`）。
// 555 无该码表取证样本，不能拿 isCommercial5xx 的 500..=555 家族门控
// 来选表；0.481（版本字 0x1E1，BETA4）更不能混入商业族。
func imageFormatV500(yscmVersion uint32) bool { return yscmVersion == 500 }

// Extension 返回扩展名（未定义码返回 false）。
//
// 必须与 format.ImageExtension 同一张表：渲染侧画得出、VM 侧量不到尺寸
// 会让 CGINFO[SX/SY] 归零，按钮命中矩形退化成点。
func (f ImageFormat) Extension() (string, bool) {
	switch f {
	case ImageFormatPng:
		return ".png", true
	case ImageFormatBmp:
		return ".bmp", true
	case ImageFormatJpg:
		return ".jpg", true
	case ImageFormatGif:
		return ".gif", true
	case ImageFormatPsb:
		return ".psb", true
	case ImageFormatWebp:
		return ".webp", true
	case ImageFormatYdg:
		return ".ydg", true
	case ImageFormatJxl:
		return ".jxl", true
	case ImageFormatQoi:
		return ".qoi", true
	case ImageFormatAvif:
		return ".avif", true
	}
	return "", false
}

// Name 返回短名（诊断/JSON 用）。
func (f ImageFormat) Name() string {
	switch f {
	case ImageFormatPng:
		return "png"
	case ImageFormatBmp:
		return "bmp"
	case ImageFormatJpg:
		return "jpg"
	case ImageFormatGif:
		return "gif"
	case ImageFormatPsb:
		return "psb"
	case ImageFormatWebp:
		return "webp"
	case ImageFormatYdg:
		return "ydg"
	case ImageFormatJxl:
		return "jxl"
	case ImageFormatQoi:
		return "qoi"
	case ImageFormatAvif:
		return "avif"
	}
	return "other"
}

// Code 返回诊断码（Png=1 … Avif=10，与参考 json.rs `image_format` 同值；
// 未定义码反推回原始码）。注意：这不是引擎码，跨版本不可互比。
func (f ImageFormat) Code() uint8 {
	// ImageFormatOther 是归类哨兵（11），不是任何原始码的载体：它只在
	// 原始码 ≥0x80（无位可表达）时出现，此时原码不可知，报 0。
	if f == ImageFormatOther {
		return 0
	}
	if f >= imageFormatUnknownBase {
		return uint8(f - imageFormatUnknownBase)
	}
	return uint8(f)
}

// ProbeOrderFromCodes 把 yscfg 的 8 字节转成探测顺序（0.495 及更早码表）。
// 尾部 0 不计入；未知码保留为 Other。
func ProbeOrderFromCodes(codes [8]byte) []ImageFormat {
	out := make([]ImageFormat, 0, 8)
	for _, c := range codes {
		if c == 0 {
			break
		}
		out = append(out, ImageFormatFromCode(c))
	}
	return out
}

// ProbeOrderFromCodesV500 是 0.500 码表版本（1/2 互换、5=ydg、6=webp…）。
func ProbeOrderFromCodesV500(codes [8]byte) []ImageFormat {
	out := make([]ImageFormat, 0, 8)
	for _, c := range codes {
		if c == 0 {
			break
		}
		out = append(out, ImageFormatFromCodeV500(c))
	}
	return out
}

// ProbeOrderForVersion 按 yscm 版本选表（精确 500 → v500 表，否则旧表）。
//
// 这是 render/VM 两处探测链的**唯一**版本门控入口，避免两处各写一份
// 版本比较（一边认 .ydg 一边不认就会出现「画得出、SX/SY=0」）。
func ProbeOrderForVersion(codes [8]byte, yscmVersion uint32) []ImageFormat {
	if imageFormatV500(yscmVersion) {
		return ProbeOrderFromCodesV500(codes)
	}
	return ProbeOrderFromCodes(codes)
}

// AppendWebpFallback 在探测序尾部追加 `.webp`（已在序内则不重复）。
//
// 为什么不是码表项：`.webp` 是**通用扩展名能力**，不在任何一版 yscfg 码表
// 里（0.500 码 6 是 webp，但旧表没有；把 webp 塞进旧表会凭空发明引擎码）。
// 参考实现在候选构造之后追加一次（yu-render texture.rs `candidates`、
// handlers/media_info.rs `resolve_asset_size`、file_io.rs `cg_file_exists`）。
//
// hasExt=true（key 已带扩展名）时不追加：官方只在无扩展名时补探测序，
// 已带扩展名的名字按原样查。调用方负责传 hasExt。
func AppendWebpFallback(order []ImageFormat, hasExt bool) []ImageFormat {
	if hasExt {
		return order
	}
	for _, f := range order {
		if f == ImageFormatWebp {
			return order
		}
	}
	out := make([]ImageFormat, len(order), len(order)+1)
	copy(out, order)
	return append(out, ImageFormatWebp)
}

// DefaultProbeOrder 是手册 cg/cg.html 的默认扩展名顺序 .PNG .BMP .JPG .GIF。
//
// 只用于「宿主显式注入」场景；from_tables 不内置兜底（A5）。
func DefaultProbeOrder() []ImageFormat {
	return []ImageFormat{ImageFormatPng, ImageFormatBmp, ImageFormatJpg, ImageFormatGif}
}

// BlendMode 是手册 cg/cg.html 的 MODE=0..18（共 19 项）。
//
// 引擎值序必须逐一对应：错位会让整幅画面换成另一种混合效果（极难察觉但
// 确实错误）。参考实现（BlendMode::ALL）的顺序即此表。
type BlendMode int

// 混合模式常量（顺序即引擎值）。
const (
	BlendNormal BlendMode = iota
	BlendAdd
	BlendSubtract
	BlendMultiply
	BlendDivide
	BlendScreen
	BlendLighten
	BlendDarken
	BlendDifference
	BlendExclusion
	BlendOverlay
	BlendColorDodge
	BlendColorBurn
	BlendLinearBurn
	BlendHardLight
	BlendSoftLight
	BlendVividLight
	BlendLinearLight
	BlendPinLight
)

// BlendModeCount 是引擎模式数（0..18）。
const BlendModeCount = 19

// BlendModeAll 是全部模式（按引擎值序）。
var BlendModeAll = [BlendModeCount]BlendMode{
	BlendNormal, BlendAdd, BlendSubtract, BlendMultiply, BlendDivide, BlendScreen,
	BlendLighten, BlendDarken, BlendDifference, BlendExclusion, BlendOverlay,
	BlendColorDodge, BlendColorBurn, BlendLinearBurn, BlendHardLight, BlendSoftLight,
	BlendVividLight, BlendLinearLight, BlendPinLight,
}

// BlendModeFromCode 按引擎值解析混合模式；越界返回 false。
func BlendModeFromCode(code int64) (BlendMode, bool) {
	if code < 0 || code >= BlendModeCount {
		return BlendNormal, false
	}
	return BlendMode(code), true
}

// FromBlendCode 是 BlendModeFromCode 的旧名（保留给既有调用方）。
func FromBlendCode(code int64) (BlendMode, bool) { return BlendModeFromCode(code) }

// Code 返回引擎值。
func (b BlendMode) Code() uint8 { return uint8(b) }

// Name 返回稳定英文名（JSON/诊断用）。
func (b BlendMode) Name() string {
	switch b {
	case BlendNormal:
		return "normal"
	case BlendAdd:
		return "add"
	case BlendSubtract:
		return "subtract"
	case BlendMultiply:
		return "multiply"
	case BlendDivide:
		return "divide"
	case BlendScreen:
		return "screen"
	case BlendLighten:
		return "lighten"
	case BlendDarken:
		return "darken"
	case BlendDifference:
		return "difference"
	case BlendExclusion:
		return "exclusion"
	case BlendOverlay:
		return "overlay"
	case BlendColorDodge:
		return "color_dodge"
	case BlendColorBurn:
		return "color_burn"
	case BlendLinearBurn:
		return "linear_burn"
	case BlendHardLight:
		return "hard_light"
	case BlendSoftLight:
		return "soft_light"
	case BlendVividLight:
		return "vivid_light"
	case BlendLinearLight:
		return "linear_light"
	case BlendPinLight:
		return "pin_light"
	}
	return "unknown"
}

// ManualName 是手册日文名（只用于文档/诊断，不进 JSON 契约）。
func (b BlendMode) ManualName() string {
	switch b {
	case BlendNormal:
		return "通常"
	case BlendAdd:
		return "加算"
	case BlendSubtract:
		return "減算"
	case BlendMultiply:
		return "乗算"
	case BlendDivide:
		return "除算"
	case BlendScreen:
		return "スクリーン"
	case BlendLighten:
		return "比較(明)"
	case BlendDarken:
		return "比較(暗)"
	case BlendDifference:
		return "差分"
	case BlendExclusion:
		return "除外"
	case BlendOverlay:
		return "オーバーレイ"
	case BlendColorDodge:
		return "覆い焼きカラー"
	case BlendColorBurn:
		return "焼き込みカラー"
	case BlendLinearBurn:
		return "焼き込みリニア"
	case BlendHardLight:
		return "ハードライト"
	case BlendSoftLight:
		return "ソフトライト"
	case BlendVividLight:
		return "ビビッドライト"
	case BlendLinearLight:
		return "リニアライト"
	case BlendPinLight:
		return "ピンライト"
	}
	return ""
}

// EngineEffective 归约到**官方固定管线实际执行**的模式。
//
// 证据（REA 0.495 FUN_00414ba4）：绘制体按 MODE 走 if/else 链，分支只有
// 0/1/2/3/5/6/7/9；4/8/10..18 落进最后的 else，一条 D3D 纹理阶段/混合
// 状态都不设。手册列了这些名字（除算/差分/Overlay..PinLight），但引擎没
// 实现 —— 是 unsupported-by-official，不是「手册缺页」。
//
// 因此内核把这 11 个值按「无模式特有状态」对齐 = 按通常路径绘制，
// 而不是把整层丢掉。
func (b BlendMode) EngineEffective() BlendMode {
	switch b {
	case BlendDivide, BlendDifference, BlendOverlay, BlendColorDodge, BlendColorBurn,
		BlendLinearBurn, BlendHardLight, BlendSoftLight, BlendVividLight,
		BlendLinearLight, BlendPinLight:
		return BlendNormal
	}
	return b
}

// BlendConfidence 是混合模式取证等级。
type BlendConfidence int

const (
	// BlendConfidenceConfirmed：手册 + 引擎状态 + 真实使用，语义可执行。
	BlendConfidenceConfirmed BlendConfidence = iota
	// BlendConfidenceLikely：手册 + 引擎状态；D3D 阶段级联的可见结果仍待像素对拍。
	BlendConfidenceLikely
	// BlendConfidenceUnverified：固定管线状态表已取证，但辅助纹理/运算本体未取证。
	BlendConfidenceUnverified
	// BlendConfidenceUnimplemented：只有手册名；着色器本体未定位。
	BlendConfidenceUnimplemented
	// BlendConfidenceUnsupported：**官方引擎没有这个模式的实现**。
	BlendConfidenceUnsupported
)

func (c BlendConfidence) String() string {
	switch c {
	case BlendConfidenceConfirmed:
		return "confirmed"
	case BlendConfidenceLikely:
		return "likely"
	case BlendConfidenceUnverified:
		return "unverified"
	case BlendConfidenceUnimplemented:
		return "unimplemented"
	default:
		return "unsupported"
	}
}

// Confidence 返回取证等级。
func (b BlendMode) Confidence() BlendConfidence {
	switch b {
	case BlendNormal:
		return BlendConfidenceLikely
	case BlendAdd, BlendSubtract:
		return BlendConfidenceConfirmed
	case BlendMultiply, BlendScreen, BlendLighten, BlendDarken, BlendExclusion:
		return BlendConfidenceLikely
	}
	return BlendConfidenceUnsupported
}

// NeedsShader 报告是否需要着色器路径。**恒 false**：官方 0.495 的 3 个
// ps_2_0 blob 是转场/缩放 pass，不是 Photoshop 混合模式；MODE 4/8/10..18
// 在固定管线上也没有 case。保留本方法只为 JSON 的 "path" 字段兼容。
func (b BlendMode) NeedsShader() bool { return false }

// StageOp 是 D3D9 D3DTOP_*（仅本引擎用到的值）。
type StageOp int

const (
	StageOpDisable StageOp = iota
	StageOpSelectArg1
	StageOpSelectArg2
	StageOpModulate
	StageOpModulateAlphaAddColor
)

func (o StageOp) D3DCode() uint8 {
	switch o {
	case StageOpDisable:
		return 1
	case StageOpSelectArg1:
		return 2
	case StageOpSelectArg2:
		return 3
	case StageOpModulate:
		return 4
	default:
		return 16
	}
}

func (o StageOp) Name() string {
	switch o {
	case StageOpDisable:
		return "disable"
	case StageOpSelectArg1:
		return "select_arg1"
	case StageOpSelectArg2:
		return "select_arg2"
	case StageOpModulate:
		return "modulate"
	default:
		return "modulate_alpha_add_color"
	}
}

// StageArg 是 D3D9 D3DTA_*。
type StageArg int

const (
	StageArgDiffuse StageArg = iota
	StageArgCurrent
	StageArgTexture
	StageArgTFactor
)

func (a StageArg) D3DCode() uint8 { return uint8(a) }

func (a StageArg) Name() string {
	switch a {
	case StageArgDiffuse:
		return "diffuse"
	case StageArgCurrent:
		return "current"
	case StageArgTexture:
		return "texture"
	default:
		return "tfactor"
	}
}

// BlendFactor 是 D3D9 D3DBLEND_*。
type BlendFactor int

const (
	BlendFactorZero BlendFactor = iota
	BlendFactorOne
	BlendFactorSrcColor
	BlendFactorInvSrcColor
	BlendFactorSrcAlpha
	BlendFactorInvSrcAlpha
	BlendFactorDestColor
	BlendFactorInvDestColor
)

func (f BlendFactor) D3DCode() uint8 {
	switch f {
	case BlendFactorZero:
		return 1
	case BlendFactorOne:
		return 2
	case BlendFactorSrcColor:
		return 3
	case BlendFactorInvSrcColor:
		return 4
	case BlendFactorSrcAlpha:
		return 5
	case BlendFactorInvSrcAlpha:
		return 6
	case BlendFactorDestColor:
		return 9
	default:
		return 10
	}
}

func (f BlendFactor) Name() string {
	switch f {
	case BlendFactorZero:
		return "zero"
	case BlendFactorOne:
		return "one"
	case BlendFactorSrcColor:
		return "src_color"
	case BlendFactorInvSrcColor:
		return "inv_src_color"
	case BlendFactorSrcAlpha:
		return "src_alpha"
	case BlendFactorInvSrcAlpha:
		return "inv_src_alpha"
	case BlendFactorDestColor:
		return "dest_color"
	default:
		return "inv_dest_color"
	}
}

// BlendOp 是 D3D9 D3DBLENDOP_*。
type BlendOp int

const (
	BlendOpAdd BlendOp = iota
	BlendOpSubtract
	BlendOpRevSubtract
	BlendOpMin
	BlendOpMax
)

func (o BlendOp) D3DCode() uint8 { return uint8(o) + 1 }

func (o BlendOp) Name() string {
	switch o {
	case BlendOpAdd:
		return "add"
	case BlendOpSubtract:
		return "subtract"
	case BlendOpRevSubtract:
		return "rev_subtract"
	case BlendOpMin:
		return "min"
	default:
		return "max"
	}
}

// StageState 是一个纹理阶段（最终状态，后写覆盖先写）。
type StageState struct {
	ColorOp   StageOp
	ColorArg1 *StageArg
	ColorArg2 *StageArg
	AlphaOp   StageOp
	AlphaArg1 *StageArg
	AlphaArg2 *StageArg
}

// DisabledStage 是「两路都关掉」的阶段。
func DisabledStage() StageState {
	return StageState{ColorOp: StageOpDisable, AlphaOp: StageOpDisable}
}

// TextureFactorRule 是 D3DRS_TEXTUREFACTOR 的来源规则。
type TextureFactorRule int

const (
	// TextureFactorAlphaGray = (A<<24)|(A<<16)|(A<<8)|A，A = min(max(A,0),255)。
	TextureFactorAlphaGray TextureFactorRule = iota
	// TextureFactorOpaqueWhite = 0xFFFFFFFF（MODE 3/7 分支内显式覆盖）。
	TextureFactorOpaqueWhite
)

func (r TextureFactorRule) Name() string {
	if r == TextureFactorOpaqueWhite {
		return "opaque_white"
	}
	return "alpha_gray"
}

// FixedPipelineState 是固定管线最终状态（逐层每部件下发）。
type FixedPipelineState struct {
	Stages        [2]StageState
	TextureFactor TextureFactorRule
	SrcBlend      BlendFactor
	DstBlend      BlendFactor
	BlendOp       BlendOp
}

func stageArgPtr(a StageArg) *StageArg { v := a; return &v }

// FixedState 返回 D3D9 固定管线状态（最终状态，后写覆盖先写）。
//
// 状态序列逐条取自 FUN_00414ba4 对应分支；归约到 EngineEffective 之后
// 每种模式都有状态：官方无 case 的模式取通常路径。其余（官方无分支且
// 不在归约集）返回 ok=false。
func (b BlendMode) FixedState() (FixedPipelineState, bool) {
	use := func(op StageOp, c1, c2, a1, a2 StageArg) StageState {
		s := StageState{ColorOp: op, ColorArg1: stageArgPtr(c1)}
		if op == StageOpModulate || op == StageOpModulateAlphaAddColor {
			s.ColorArg2 = stageArgPtr(c2)
		}
		if op == StageOpModulate {
			s.AlphaOp = StageOpModulate
			s.AlphaArg1 = stageArgPtr(a1)
			s.AlphaArg2 = stageArgPtr(a2)
		} else {
			// 其余阶段 alpha 通道按 SelectArg1(Current) 或 Disable。
			s.AlphaOp = op
			s.AlphaArg1 = stageArgPtr(a1)
		}
		return s
	}
	disabled := DisabledStage()
	switch b.EngineEffective() {
	case BlendNormal:
		return FixedPipelineState{
			Stages: [2]StageState{
				{
					ColorOp: StageOpSelectArg1, ColorArg1: stageArgPtr(StageArgTexture),
					AlphaOp: StageOpModulate, AlphaArg1: stageArgPtr(StageArgTexture), AlphaArg2: stageArgPtr(StageArgTFactor),
				},
				{
					ColorOp: StageOpSelectArg1, ColorArg1: stageArgPtr(StageArgTexture),
					AlphaOp: StageOpDisable,
				},
			},
			TextureFactor: TextureFactorAlphaGray,
			SrcBlend:      BlendFactorSrcAlpha,
			DstBlend:      BlendFactorInvSrcAlpha,
			BlendOp:       BlendOpAdd,
		}, true
	case BlendAdd:
		return FixedPipelineState{
			Stages: [2]StageState{
				{
					ColorOp: StageOpSelectArg1, ColorArg1: stageArgPtr(StageArgTexture),
					AlphaOp: StageOpModulate, AlphaArg1: stageArgPtr(StageArgTexture), AlphaArg2: stageArgPtr(StageArgDiffuse),
				},
				disabled,
			},
			TextureFactor: TextureFactorAlphaGray,
			SrcBlend:      BlendFactorSrcAlpha,
			DstBlend:      BlendFactorOne,
			BlendOp:       BlendOpAdd,
		}, true
	case BlendSubtract:
		return FixedPipelineState{
			Stages: [2]StageState{
				use(StageOpModulate, StageArgDiffuse, StageArgTexture, StageArgDiffuse, StageArgTexture),
				disabled,
			},
			TextureFactor: TextureFactorAlphaGray,
			SrcBlend:      BlendFactorSrcAlpha,
			DstBlend:      BlendFactorOne,
			BlendOp:       BlendOpRevSubtract,
		}, true
	case BlendMultiply:
		return FixedPipelineState{
			Stages: [2]StageState{
				use(StageOpModulate, StageArgDiffuse, StageArgTexture, StageArgDiffuse, StageArgTexture),
				{
					ColorOp: StageOpModulateAlphaAddColor, ColorArg1: stageArgPtr(StageArgCurrent), ColorArg2: stageArgPtr(StageArgTexture),
					AlphaOp: StageOpSelectArg1, AlphaArg1: stageArgPtr(StageArgCurrent),
				},
			},
			TextureFactor: TextureFactorOpaqueWhite,
			SrcBlend:      BlendFactorZero,
			DstBlend:      BlendFactorSrcColor,
			BlendOp:       BlendOpAdd,
		}, true
	case BlendScreen:
		return FixedPipelineState{
			Stages: [2]StageState{
				use(StageOpModulate, StageArgTexture, StageArgDiffuse, StageArgTexture, StageArgDiffuse),
				{
					ColorOp: StageOpModulateAlphaAddColor, ColorArg1: stageArgPtr(StageArgCurrent), ColorArg2: stageArgPtr(StageArgTexture),
					AlphaOp: StageOpSelectArg1, AlphaArg1: stageArgPtr(StageArgCurrent),
				},
			},
			TextureFactor: TextureFactorAlphaGray,
			SrcBlend:      BlendFactorInvDestColor,
			DstBlend:      BlendFactorOne,
			BlendOp:       BlendOpAdd,
		}, true
	case BlendLighten:
		return FixedPipelineState{
			Stages: [2]StageState{
				use(StageOpModulate, StageArgTexture, StageArgDiffuse, StageArgTexture, StageArgDiffuse),
				disabled,
			},
			TextureFactor: TextureFactorAlphaGray,
			SrcBlend:      BlendFactorOne,
			DstBlend:      BlendFactorOne,
			BlendOp:       BlendOpMax,
		}, true
	case BlendDarken:
		return FixedPipelineState{
			Stages: [2]StageState{
				use(StageOpModulate, StageArgTexture, StageArgDiffuse, StageArgTexture, StageArgDiffuse),
				{
					ColorOp: StageOpModulateAlphaAddColor, ColorArg1: stageArgPtr(StageArgCurrent), ColorArg2: stageArgPtr(StageArgTFactor),
					AlphaOp: StageOpSelectArg1, AlphaArg1: stageArgPtr(StageArgCurrent),
				},
			},
			TextureFactor: TextureFactorOpaqueWhite,
			SrcBlend:      BlendFactorOne,
			DstBlend:      BlendFactorOne,
			BlendOp:       BlendOpMin,
		}, true
	case BlendExclusion:
		return FixedPipelineState{
			Stages: [2]StageState{
				use(StageOpModulate, StageArgTexture, StageArgDiffuse, StageArgTexture, StageArgDiffuse),
				disabled,
			},
			TextureFactor: TextureFactorAlphaGray,
			SrcBlend:      BlendFactorInvDestColor,
			DstBlend:      BlendFactorInvSrcColor,
			BlendOp:       BlendOpAdd,
		}, true
	}
	return FixedPipelineState{}, false
}

// Affine 是图层的仿射/滤镜字段，逐项对应引擎 0.495 图层结构（+0x1b0..+0x214）。
//
// 绑定证据（REA 0.495 CG 处理体 0x42a514 的属性块；槽号 = 命令参数声明下标）：
//
//	X  → +0x1b0 i64（X*100）       FX → +0x1b0 i64（直写）
//	Y/FY → +0x1b8                  FBX → +0x1c0   FBY → +0x1c8
//	FCX → +0x1d0                   FCY → +0x1d8
//	FEX → +0x1e0                   FEY → +0x1e8   FEZ → +0x1f0
//	FRX/FRY/FRZ → +0x1f8/1fc/200 f32
//	FSD → +0x204 i32               FMD → +0x208 i32
//	FQU → +0x20c i8                F  → +0x214 i16
//
// 绘制侧把 +0x1b0/1b8/1c0/1c8/1d0/1d8 与 +0x1f8/1fc/200 统一 /100.0。
// 本结构一律存**引擎 +0x1xx 原值**（百分位 / 角度×100 / 位掩码），不做换算。
type Affine struct {
	// BX/BY 是 FBX/FBY：基准缩放百分位（+0x1c0/+0x1c8）。
	BX, BY float64
	// CX/CY 是 FCX/FCY：旋转枢轴（+0x1d0/+0x1d8）。
	//
	// 普通图层网格只做 -C/+C 两次平移，无旋转矩阵介于其间 ⇒ 净效果为零；
	// 主窗口分支才把它当旋转/缩放中心。
	CX, CY float64
	// RX/RY/RZ 是 FRX/FRY/FRZ：角度原值（度×100；引擎存 f32）。
	//
	// 0.495 普通图层网格只载入 FRX/FRY 后不再读取；FRZ 只在主窗口分支
	// 按 *π/180/100 旋转。
	RX, RY, RZ float64
	// EX/EY/EZ 是 FEX/FEY/FEZ：附加偏移（+0x1e0/1e8/1f0）。
	EX, EY, EZ float64
	// SD 是 FSD：滤镜强度（+0x204）。
	SD int32
	// MD 是 FMD：滤镜模式（+0x208）。
	MD int32
	// QU 是 FQU：滤镜质量（+0x20c，引擎按有符号字节存取）。
	QU int8
	// Flags 是 F：滤镜开关位（+0x214，引擎按有符号字存取）。
	Flags int16
}

// EngineDefaultAffine 是引擎层构造函数 FUN_00465730 的初值：
// +0x1c0/+0x1c8 = 10000（绘制侧 ÷100 = 100%）、+0x204 = 0x80、
// +0x208 = 0x808080，其余零初始化。
func EngineDefaultAffine() Affine {
	return Affine{BX: 10000.0, BY: 10000.0, SD: 0x80, MD: 0x00808080}
}

// IsDefault 报告是否仍是引擎初值（用于判断本层是否带仿射/滤镜）。
func (a Affine) IsDefault() bool { return a == EngineDefaultAffine() }

// HasUnimplementedEffectFields 报告是否含**普通图层绘制未实现**的效果字段。
//
// 0.495 FUN_00414ba4 的普通图层网格只消费 X/Y + FBX/FBY；rz/ex/ey 属主窗口
// 分支，sd/md 属滤镜，flags 是 MODE 3 fade。rx/ry 全二进制无绘制读取，
// cx/cy 平移相消，ez/qu 绘制不读 ⇒ 这些不算「未实现」。
func (a Affine) HasUnimplementedEffectFields() bool {
	return a.RZ != 0.0 || a.EX != 0.0 || a.EY != 0.0 ||
		a.SD != 0x80 || a.MD != 0x00808080 || a.Flags != 0
}

// Transform 是图层变换：引擎单位的位置 + 仿射/滤镜字段。
type Transform struct {
	// X/Y 是 CG[X=...] 的**原始浮点**像素位置。
	//
	// 引擎 D3D9 顶点是 float，脚本逐帧算出的位置本身就是浮点（实测推近
	// 镜头每帧只走 1.08px）。写入时四舍五入会量化成「一帧不动、下一帧
	// 跳 1px」的阶梯；所以保留浮点，量化只发生在后端顶点构造。
	X, Y float64
	// Affine 是 FX/FBX/FRX/... 仿射与滤镜字段（引擎 +0x1b0..+0x214）。
	Affine Affine
}

// Transition 是过渡状态（CG[T=... TA=... TID=...]）。
//
// 默认值来自引擎层构造 FUN_00465730：+0x82(T)=0x100、+0x84(TA) 零初始化。
// TID 默认空 = 不配对。
type Transition struct {
	// T 原值（手册 0..256）。
	T int16
	// TA 原值（手册 0..256；<1 时引擎不走过渡 pass）。
	TA int16
	// TID 配对图层（规范化后的路径；nil = 无配对）。
	TID *LayerID
	// TIDRaw 是脚本原样给的 TID 字符串（引擎 +0x4c 保存原文，CGINFO 返回它）。
	TIDRaw []byte
	// TIDNo 是 TIDNO 十进制后缀（先追加 "." 再 __ultoa 基数 10）。
	TIDNo *int64
}

// DefaultTransition 返回引擎缺省过渡状态。
func DefaultTransition() Transition { return Transition{T: 256} }

// FadeValue 计算引擎 YS_FadeVal 公式（FUN_00414ba4 行 905-909）：
// T / (256 / (256/TA + 128)) * (1/256)。TA < 1 = 无过渡（引擎门控），返回 false。
func (t *Transition) FadeValue() (float64, bool) {
	if t.TA < 1 {
		return 0, false
	}
	ta := float64(t.TA)
	denom := 256.0 / (256.0/ta + 128.0)
	return float64(t.T) / denom * (1.0 / 256.0), true
}

// IsComplete 报告过渡完成（T >= 256）。
//
// YS_FadeVal(256) = 0.5 + 1/TA，psC 覆盖度对任意 mask∈[0,1] 都恰好为 1，
// 不需要单独的「满覆盖」分支。
func (t *Transition) IsComplete() bool { return t.T >= 256 }

// FixedPipelineAlpha 是固定管线路径的层不透明度：min(max(A,0),255)/255。
//
// 证据：FUN_00414ba4 行 116/135-140（A 存 s16，clamp 0..255）与行 149-150
// （TFACTOR = A 灰度复制）；MODE 0/1/2/3/5/6/7/9 走此路径。A=256 在固定管线里与 255 等值。
func FixedPipelineAlpha(a int16) float64 {
	v := a
	if v < 0 {
		v = 0
	} else if v > 255 {
		v = 255
	}
	return float64(v) / 255.0
}

// ShaderAlpha 是着色器路径的层不透明度：A / 256。
//
// 证据：FUN_00414ba4 行 910-913（SetFloat("YS_AlphaVal", A/256)）；
// A=256 恰为 1.0，不经过 clamp。两条路径不得混用同一缩放。
func ShaderAlpha(a int16) float64 { return float64(a) / 256.0 }

// Part 是图层的一个部件（基图之外的立绘差分/叠加图）。
//
// 引擎证据：FUN_00414ba4 的逐部件 SetTexture(0, 基址+步进+0x21c)。**几何
// 语义未取证**：Raw 原样保存引擎整数表，Texture 只表示部件图；非空 Parts
// 的图层在 gfx 里标 Unimplemented（DIV-GFX-004）。
type Part struct {
	Texture TextureRef
	// Raw 是引擎部件表的原始 i32 序列（未解释）。
	Raw []int32
}

// LayerKind 是图层种类与尺寸。
//
// 图像层的 Size 是引擎层矩形的 +0x78/+0x7c：
//   - 手册 cg/cg.html 说 SX/SY 只对图层组有效；
//   - 但真实 ERIS 用 CG[FILE="" SX=800 SY=600] 画全屏黑幕，引擎层结构确实
//     保存独立宽高（FUN_00465730 默认 1，FUN_0043772c 按 SX/SY 写回）。
//
// 因此 FILE="" + SX/SY 按该尺寸绘制；资源图的 SX/SY 缩放语义未取证，
// 由 LayerStatus 的 Unimplemented 挡住。
type LayerKind struct {
	// Group 为 true 表示图层组（离屏合成）。
	Group bool
	// Size 是显式绘制尺寸（像素；nil = 纹理自然尺寸）。
	Size *SizeU32
}

// LayerStatus 是图层执行状态（依赖未实现语义的图层由后端跳过）。
type LayerStatus struct {
	Executable bool
	// Reason 是 Unimplemented 时的稳定原因码（供宿主显示/审计）。
	Reason string
}

// LayerExecutableStatus 是「可执行」。
func LayerExecutableStatus() LayerStatus { return LayerStatus{Executable: true} }

// LayerUnimplementedStatus 构造「未实装」状态。
func LayerUnimplementedStatus(reason string) LayerStatus {
	return LayerStatus{Executable: false, Reason: reason}
}

// Layer 是一个合成层（图像层或图层组）。
type Layer struct {
	// ID 是规范化路径（:/W0/ABC；组没有尾部 /）。
	ID LayerID
	// Seq 是创建序号（同 Z 的确定性 tie-break；手册称同 Z 不確定）。
	Seq uint64
	// Z 是引擎 Z（i64；排序用）。
	Z int64
	// Alpha 是 A 原值 0..256（不 clamp、不归一化）。
	Alpha int16
	// Blend 是 MODE。
	Blend BlendMode
	// Visible 是 E（0 = 不显示；组 = 整组不合成到父层，但子层仍可被 COPY 使用）。
	Visible bool
	Kind    LayerKind
	Texture TextureRef
	// Committed pixels belong to the layer, not to the frame that happens to
	// present it. Sharing is safe: each write publishes a new immutable surface.
	surface    *rsSurface
	surfaceRev uint64
	textDraws  []TextDraw
	// scaleBase preserves the unscaled mask source used by the TID path.
	scaleBase     TextureRef
	maskTransform TransitionMaskTransform
	// DisplayRect 是显示/命中矩形的来源：非 nil = 最近一次 COPY/COPY2
	// 写入该层的快照区域矩形（CGINFO[SX/SY] / ONMOUSE* 查询用它）。
	//
	// **不是** LayerKind.Size：后者是绘制缩放尺寸；COPY 的区域矩形若写进去
	// 会把源合图压扁（DIV-GFX-077）。这里只存**来源**而不是冻结的宽高：
	// 快照区域尺寸由 GfxState.snapshotDisplaySize 动态解析。
	DisplayRect *CopyID
	// Fill 是 CG[FILE=""] 的 1×1 符号表面被**整层** RECTPAINT* 改写后的实色
	// （RGBA）。非 nil = 该层表面是均匀色，渲染器不再按 texture 的 1×1 黑绘制。
	Fill *[4]uint8
	// Parts 是基图之外的部件（首屏为空；引擎多部件几何未取证）。
	Parts     []Part
	Transform Transform
	// Mask 是 MID 外部掩码层。
	Mask *LayerID
	// Transition 是 T/TA/TID。
	Transition *Transition
	// Clip 是范围裁剪（目前只由显式数据填充；组尺寸由离屏 RT 天然裁剪）。
	Clip *RectI
	// Tex 是 CG[TEX=] 的**写入值留档**（不是 CGINFO[TEX] 的读回源）。
	//
	// REA 0.495：CGINFO[TEX] 直接读**图层种类**（1=图像，2=组），不是本字段。
	// CG[TEX=1] 在官方是把空层转成图像层的动作，其它值无副作用。保留原值
	// 仅供 trace/JSON 审计。
	Tex int64
	// AlphaAware 是官方 [层+0x86]：该层像素**带需要处理的 alpha**（逐层标志）。
	//
	// 文本绘制体入口无条件置 1；RECTPAINT/2/3 值 >=2 时置 1；RESIZE 改尺寸后
	// 置 1。对模糊族的意义：BLUR 族在 0 时只平均 R/G/B；BLUR6 在 1 时改为
	// alpha-only 阴影遮罩。
	AlphaAware bool
	// Movie 是当前挂接的 YMV 影片（官方 [层+0xa0]；nil = 未挂接）。
	Movie *MovieState
	// Status 是有效状态（= TextureStatus 优先，否则 ParamStatus）。
	Status LayerStatus
	// TextureStatus 是纹理级状态（CGACT 复制/图像加工留下）。
	TextureStatus LayerStatus
	// ParamStatus 是属性级状态（MODE/MID/滤镜/部件等参数留下）。
	ParamStatus LayerStatus
	// Extra 是已识别但未解释/非视觉的参数（LINT/LINT2/TEX/...），原样保留。
	Extra map[string]EngineValue
}

// NewLayer 建一个可执行的空白图层（不含纹理）。
func NewLayer(id LayerID, seq uint64) *Layer {
	return &Layer{
		ID:            id,
		Seq:           seq,
		Alpha:         256,
		Blend:         BlendNormal,
		Visible:       true,
		Texture:       TextureRef{Kind: TextureKindNone},
		Transform:     Transform{Affine: EngineDefaultAffine()},
		Status:        LayerExecutableStatus(),
		TextureStatus: LayerExecutableStatus(),
		ParamStatus:   LayerExecutableStatus(),
		Extra:         map[string]EngineValue{},
	}
}

// IsGroup 报告是否为图层组。
func (l *Layer) IsGroup() bool { return l.Kind.Group }

// GroupSize 返回组尺寸（图像层返回 nil）。
func (l *Layer) GroupSize() *SizeU32 {
	if l.Kind.Group {
		return l.Kind.Size
	}
	return nil
}

// ImageSize 返回图像层显式尺寸（组返回 nil）。
func (l *Layer) ImageSize() *SizeU32 {
	if !l.Kind.Group {
		return l.Kind.Size
	}
	return nil
}

// AffineScale 返回引擎普通图层的有效缩放：FBX/10000、FBY/10000。
//
// 证据：0.495 FUN_00414ba4 网格循环 x1 = x0 + (FBX/10000)*tileWidth、y1 同型。
// 默认 10000 = 1.0；0 = 零尺寸。FRX/FRY/FRZ 不参与普通图层绘制。
func (l *Layer) AffineScale() (float64, float64) {
	return l.Transform.Affine.BX / 10000.0, l.Transform.Affine.BY / 10000.0
}

// RefreshStatus 重算有效状态。纹理级 Unimplemented 优先（后端不能跳过纹理
// 却执行属性）。
func (l *Layer) RefreshStatus() {
	if !l.TextureStatus.Executable {
		l.Status = l.TextureStatus
		return
	}
	l.Status = l.ParamStatus
}

// SetTextureStatus 写纹理级状态并重算有效状态。
func (l *Layer) SetTextureStatus(status LayerStatus) {
	l.TextureStatus = status
	l.RefreshStatus()
}

// ResetStatus 换图/新建：纹理与属性都回到可执行基线。
func (l *Layer) ResetStatus() {
	l.TextureStatus = LayerExecutableStatus()
	l.ParamStatus = LayerExecutableStatus()
	l.RefreshStatus()
}

// MarkParamUnimplemented 只在属性级仍是可执行时降级（诊断只在参数出现时发）。
func (l *Layer) MarkParamUnimplemented(reason string) {
	if l.ParamStatus.Executable {
		l.ParamStatus = LayerUnimplementedStatus(reason)
		l.RefreshStatus()
	}
}

// CopyLayerAttributes 把源层的属性复制到目标（CGACT COPY 的属性级语义）。
//
// 官方 CGACT 的 COPY 分支把 [+0x86] 从源层复制给目标层。
func CopyLayerAttributes(src *Layer, dst *Layer) {
	dst.Alpha = src.Alpha
	dst.Blend = src.Blend
	dst.Visible = src.Visible
	dst.Z = src.Z
	dst.AlphaAware = src.AlphaAware
	dst.Transform = src.Transform
	dst.Parts = src.Parts
	dst.Mask = src.Mask
	dst.Transition = src.Transition
	dst.Clip = src.Clip
	dst.Extra = src.Extra
	dst.TextureStatus = src.TextureStatus
	dst.ParamStatus = src.ParamStatus
	dst.RefreshStatus()
}

// MovieOverlay 是 MOVIE 全屏影片画面（宿主注入）。
//
// MOVIE 不是图层：官方把它画在**所有层之上**，进入影片模式后其他层一律
// 不显示，直到 MOVIEEND（手册 movie/movie.html 例 3）。内核因此不新建
// 脚本可见图层，只把这个 overlay 投影成「清屏 + 一张全屏纹理」的一帧。
type MovieOverlay struct {
	// Asset 是宿主注入的合成资产 key（像素经 TextureStore insert_rgba 提供）。
	Asset []byte
	// Rect 是画面在窗口坐标系里的目标矩形（SX*win_w/movie_w 已由宿主换算）。
	Rect RectI
}

// WindowState 是一个窗口的状态（手册 window/window.html；NO=0 = 主窗口）。
//
// gfx 只对**主窗口**执行 Screen 合成；1..3 的状态原样输出给 window/host 会话。
// X/Y/SX/SY 是窗口几何，不是图层偏移。
type WindowState struct {
	// Number 是 NO（0..3）。
	Number uint8
	// LayerSet 是 CGID 指定的显示图层组；nil = 未指定（主窗口回退到配置默认）。
	LayerSet *LayerID
	// Visible 是 E/A（β4 的 A 只表示显示/非显示）。
	Visible bool
	// Alpha 是 A 原值 0..256。
	Alpha int16
	X     int64
	Y     int64
	// Size 是 SX/SY。
	Size *SizeU32
	// Z 是窗口叠放（0 前面 / 1 常前 / 2 最背 / 3 主窗口后）；gfx 只记录。
	Z int64
	// OuterSize 是 WSX/WSY：含边框的窗口整体尺寸；缺省 = 与客户区同值。
	OuterSize *SizeU32
	// DisplayNo 是 DISPLAYNO：显示器序号。
	DisplayNo int64
	// Fullscreen 是 FULLSCREEN。
	Fullscreen int64
	// FullscreenButton 是 FULLSCREENBUTTON。
	FullscreenButton int64
	// Minimized 是 MINIMIZE（IsIconic；headless 恒 false）。
	Minimized bool
	// CloseMode 是 CLOSEMODE（0..2 = 点关闭按钮时的行为；只存值，行为交宿主）。
	CloseMode int64
	// MaxMode 是 MAXMODE（最大化按钮开关；缺省 1 是 Likely）。
	MaxMode int64
	// MinMode 是 MINMODE（最小化按钮开关；缺省 1 是 Likely）。
	MinMode int64
	// Caption 是 CAPTION（未设置 = -1）。
	Caption int64
}

// NewWindowState 建缺省窗口状态（Size/OuterSize 未指定）。
func NewWindowState(number uint8, layerSet *LayerID) WindowState {
	return WindowState{
		Number: number, LayerSet: layerSet,
		Visible: true, Alpha: 256,
		MaxMode: 1, MinMode: 1, Caption: -1,
	}
}
