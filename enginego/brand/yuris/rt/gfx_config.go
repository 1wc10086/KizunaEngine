package rt

import (
	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// 图形域配置与命令表投影（对应参考 yu-gfx/src/state.rs 的 GfxConfig /
// from_tables 与 table.rs 的 ParamTable）。
//
// 铁律：图形域**不得按槽号硬编码**。槽号来自 VmEvent.DomainCall.args[].Slot，
// 名字一律查工程 ysc.ybn。跨版本游戏换表即换语义（A5）。

// Viewport 是视口（引擎像素；来自工程 yscfg 或宿主注入）。
type Viewport struct {
	Width  uint32
	Height uint32
}

// NewViewport 建视口。
func NewViewport(width, height uint32) Viewport { return Viewport{Width: width, Height: height} }

// FilterMode 是引擎纹理过滤设置（0=POINT / 1=LINEAR / 2=ANISOTROPIC）。
type FilterMode int

const (
	FilterPoint FilterMode = iota
	FilterLinear
	FilterAnisotropic
)

// FilterModeFromCode 解析过滤码；未知返回 false。
func FilterModeFromCode(code uint8) (FilterMode, bool) {
	if code > 2 {
		return FilterPoint, false
	}
	return FilterMode(code), true
}

func (f FilterMode) AsStr() string {
	switch f {
	case FilterLinear:
		return "linear"
	case FilterAnisotropic:
		return "anisotropic"
	}
	return "point"
}

// MipFilter 是 MIP 过滤（引擎 -1 = NONE，0..2 同 FilterMode）。
type MipFilter int

const (
	MipNone        MipFilter = -1
	MipPoint       MipFilter = 0
	MipLinear      MipFilter = 1
	MipAnisotropic MipFilter = 2
)

// MipFilterFromCode 解析 MIP 码。
func MipFilterFromCode(code int8) (MipFilter, bool) {
	if code < -1 || code > 2 {
		return MipNone, false
	}
	return MipFilter(code), true
}

func (f MipFilter) AsStr() string {
	switch f {
	case MipPoint:
		return "point"
	case MipLinear:
		return "linear"
	case MipAnisotropic:
		return "anisotropic"
	}
	return "none"
}

// FilterSource 是过滤设置来源。
type FilterSource int

const (
	// FilterSourceEngineSettings 是宿主从引擎设置注入。
	FilterSourceEngineSettings FilterSource = iota
	// FilterSourcePlaceholder 是占位值（GfxConfig 默认）；后端不得把它当成已取证设置。
	FilterSourcePlaceholder
)

func (s FilterSource) AsStr() string {
	if s == FilterSourceEngineSettings {
		return "engine_settings"
	}
	return "placeholder"
}

// TextureFilter 是全局纹理过滤（来自引擎设置，逐帧下发到 stage 0/1；
// 不是逐层属性）。
//
// 证据：FUN_0043cd6c 帧入口对 stage 0/1 各下发 MAGFILTER/MINFILTER/MIPFILTER，
// 值来自 DAT_005b4804（MAG）/DAT_005b4808（MIN）/DAT_0080131c（MIP）。
// 旧线「固定 Linear」是已知 ❌，不继承。
type TextureFilter struct {
	Mag    FilterMode
	Min    FilterMode
	Mip    MipFilter
	Source FilterSource
}

// TextureFilterEngineSettings 构造宿主注入的引擎设置。
func TextureFilterEngineSettings(mag, min FilterMode, mip MipFilter) TextureFilter {
	return TextureFilter{Mag: mag, Min: min, Mip: mip, Source: FilterSourceEngineSettings}
}

// TextureFilterUnknown 返回默认占位值（后端看到 placeholder 不得声称已对齐）。
func TextureFilterUnknown() TextureFilter {
	return TextureFilter{Mag: FilterPoint, Min: FilterPoint, Mip: MipNone, Source: FilterSourcePlaceholder}
}

// GfxConfig 是图形域配置（视口/清屏/过滤/扩展名顺序/主窗口图层组）。
type GfxConfig struct {
	Viewport Viewport
	Clear    Clear
	Filter   TextureFilter
	// ImageProbeOrder 是资产扩展名探测序。**A5：不设内置默认值**。
	// 由 from_tables 从工程 yscfg 装载；yscfg 为空且这里也为空时拒绝构造。
	ImageProbeOrder []ImageFormat
	// DXMode 是引擎 @_DXMODE 的宿主注入值（0 = 固定管线）。只改脚本分支，
	// 不是渲染开关。
	DXMode uint32
	// MainLayerSet 是主窗口（WINDOW[NO=0]）显示的图层组，默认 `:/W0`。
	MainLayerSet LayerID
	// Display 是显示层 codec（逐脚本/逐载荷/隧道）。原版默认 CP932。
	Display format.Codec
	// CGTiming 是 CG 差分计时（默认关；由引擎装配从宿主参数写入）。
	CGTiming bool
}

// NewGfxConfig 建缺省配置（主组 `:/W0`、引擎缺省黑清屏、过滤占位）。
func NewGfxConfig(viewport Viewport) GfxConfig {
	return GfxConfig{
		Viewport:        viewport,
		Clear:           DefaultClearBlack(),
		Filter:          TextureFilterUnknown(),
		MainLayerSet:    LayerID(":/W0"),
		Display:         format.CodecCp932,
		ImageProbeOrder: nil,
	}
}

// WithDisplay 注入显示层 codec（链式构造）。
func (c GfxConfig) WithDisplay(d format.Codec) GfxConfig { c.Display = d; return c }

// WithImageProbeOrder 宿主显式注入资产探测序（链式构造）。
//
// 只用于工程 yscfg **没有**该字段的旧布局；from_tables 仍按 A5 拒绝
// 「无 yscfg 字段且无宿主注入」。本方法让宿主把自身已声明的默认序显式交进来，
// 不是内核内置兜底。
func (c GfxConfig) WithImageProbeOrder(order []ImageFormat) GfxConfig {
	c.ImageProbeOrder = order
	return c
}

// WithDXMode 宿主注入 _DXMODE（链式构造）。
func (c GfxConfig) WithDXMode(mode uint32) GfxConfig { c.DXMode = mode; return c }

// ParamTable 是工程命令表投影（只读；参数名唯一来源）。
//
// names 按命令序号预生成参数名表（空名已在生成期过滤为空串）。
type ParamTable struct {
	inner YscmTable
	names [][]string
}

// NewParamTable 投影工程 YscmTable。
func NewParamTable(inner YscmTable) ParamTable {
	names := make([][]string, len(inner.Commands))
	for i := range inner.Commands {
		cmd := &inner.Commands[i]
		row := make([]string, len(cmd.Params))
		for j := range cmd.Params {
			// 与 param_name 同口径：空名视为「该槽无声明」。
			if cmd.Params[j].Name != "" {
				row[j] = cmd.Params[j].Name
			}
		}
		names[i] = row
	}
	return ParamTable{inner: inner, names: names}
}

// NamesFor 返回该命令的参数名表（nil = 命令不在表内）。
func (p *ParamTable) NamesFor(command string) []string {
	index := p.inner.IndexOf(command)
	if index < 0 || index >= len(p.names) {
		return nil
	}
	return p.names[index]
}

// Known 报告命令是否在表中。
func (p *ParamTable) Known(command string) bool { return p.inner.IndexOf(command) >= 0 }

// ParamName 返回槽号 → 参数名；越界/不在表内/名字为空返回空串。
func (p *ParamTable) ParamName(command string, slot int) string {
	names := p.NamesFor(command)
	if slot < 0 || slot >= len(names) {
		return ""
	}
	return names[slot]
}

// Validate 检查命令表自身健全性：必需图形命令必须存在。
//
// CG/CGACT/CGEND 是 GfxState 的状态生产入口；缺任一条就说明拿错了工程表
// （或表不完整），必须 fail-fast，而不是运行期逐条静默跳过。
//
// 参数名可以为空：0.495 ERIS 的 PLUG 等命令存在空参数槽（引擎表原样），
// 这类槽在解析时按「名字缺失」处理，不拒绝整张表。**opcode 0 的命令名
// 允许为空**：v474 商业 ysc.ybn 的 opcode 0 是空名/0 参数的占位槽，按空名
// 拒绝会误杀整张旧表。其它位置的空名仍按表损坏拒绝（fail-fast）。
func (p *ParamTable) Validate() diag.Diag {
	for _, required := range []string{"CG", "CGACT", "CGEND"} {
		if !p.Known(required) {
			return diag.WithDetail(diag.Fatal(diag.CodeTableMissing, diag.BoundaryTable),
				"ysc.ybn 缺少图形域必需命令 `%s`", required)
		}
	}
	for i := range p.inner.Commands {
		name := p.inner.Commands[i].Name
		if name == "" && i != 0 {
			return diag.WithDetail(diag.Fatal(diag.CodeTableMissing, diag.BoundaryTable),
				"ysc.ybn: 命令 %d 名字为空（仅 opcode 0 占位槽允许）", i)
		}
	}
	return diag.Diag{}
}
