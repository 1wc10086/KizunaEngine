package rt

// 清屏颜色与证据等级(对应参考 yu-gfx/src/frame.rs 的 Clear/ClearSource)。
//
// 为什么要标"来源":引擎并未在帧入口显式清屏(D3D9 设备初始化后可见背景就是
// 不透明黑),这是**推断**而非取证。把推断与事实分开标记,后续拿到官方截图或
// 设备状态时才知道该复核哪一处 —— 混在一起会让"猜的"看起来像"证的"。

// ClearSource 是清屏颜色的来源。
type ClearSource int

const (
	// ClearEngineDefaultBlack:引擎默认背景(未在帧入口显式 Clear;
	// 旧线 §3 指出 Clear 只出现在调试分支)。
	ClearEngineDefaultBlack ClearSource = iota
	// ClearExplicit:调用方显式设定。
	ClearExplicit
)

func (s ClearSource) String() string {
	if s == ClearExplicit {
		return "explicit"
	}
	return "engine_default_black"
}

// AsStr 是 JSON 契约名（参考实现的 clear source 字符串）。
func (s ClearSource) AsStr() string { return s.String() }

// Clear 是清屏颜色与来源。RGBA8 按存储值,不做线性化。
type Clear struct {
	RGBA   [4]uint8
	Source ClearSource
}

// DefaultClearBlack 返回引擎缺省清屏色(不透明黑,推断)。
func DefaultClearBlack() Clear {
	return Clear{RGBA: [4]uint8{0, 0, 0, 255}, Source: ClearEngineDefaultBlack}
}

// EvidenceLevel 是某条语义的证据等级。
//
// 参考实现全篇用这个分级标注"哪些是取证的、哪些是合理推断"。移植时保留它,
// 因为两者对后续排查的价值完全不同:Confirmed 可以直接依赖,Likely 需要在
// 实机验证时优先复核。
type EvidenceLevel int

const (
	// EvidenceSpec 来自手册/格式规范(一手文档)。
	EvidenceSpec EvidenceLevel = iota
	// EvidenceConfirmed 来自引擎机器码或官方产物逐字节验证。
	EvidenceConfirmed
	// EvidenceLikely 合理推断,未取得一手证据。
	EvidenceLikely
	// EvidenceUnverified 尚未取证,行为可能随版本变化。
	EvidenceUnverified
)

func (e EvidenceLevel) String() string {
	switch e {
	case EvidenceSpec:
		return "spec"
	case EvidenceConfirmed:
		return "confirmed"
	case EvidenceLikely:
		return "likely"
	default:
		return "unverified"
	}
}

// FrameSemantics 汇总本帧各语义项的证据等级(诊断与审计用)。
type FrameSemantics struct {
	// Clear 清屏色的证据等级(引擎未显式清屏 ⇒ Likely)。
	Clear EvidenceLevel
	// ColorSpace 混合空间的证据等级(sRGB 存储值混合 ⇒ Likely)。
	ColorSpace EvidenceLevel
	// LayerOrder 图层序的证据等级(Z + 创建序号,同 Z tie-break ⇒ Spec+自定)。
	LayerOrder EvidenceLevel
}

// DefaultFrameSemantics 是本移植当前的证据等级快照。
func DefaultFrameSemantics() FrameSemantics {
	return FrameSemantics{
		Clear:      EvidenceLikely,
		ColorSpace: EvidenceLikely,
		LayerOrder: EvidenceSpec,
	}
}
