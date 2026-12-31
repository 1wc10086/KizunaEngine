package vm

// Minori VM 的宿主接口。
//
// Rust 的 Host trait 带默认方法；Go 的接口没有默认实现，所以完整方法集留在
// Host 里，另外提供可嵌入的 HostDefaults 作为默认实现，宿主只需覆盖关心的
// 方法。VM 自身不做平台、渲染或音频工作。

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/minori/format"
)

// ScreenKeys/OverlayKeys/HsvKeys 是 .screen/.overlay/.HSVfilter 对应的存档键。
// 下标 0/1/2 依次是前景、背景、立绘；滤镜的 6 个值依次是 bgH,bgS,bgV,stH,stS,stV。
var (
	ScreenKeys  = [3]string{"screen_FGFilename", "screen_BGFilename", "screen_STFilename"}
	OverlayKeys = [3]string{"overlay_FGFilename", "overlay_BGFilename", "overlay_STFilename"}
	HsvKeys     = [6]string{"bgH", "bgS", "bgV", "stH", "stS", "stV"}
)

// StageFilters 是 .screen/.overlay/.HSVfilter 的当前值。
type StageFilters struct {
	Screen  [3]string
	Overlay [3]string
	Hsv     [6]int64
}

// StageFiltersFromSystem 从存档变量表读出滤镜状态；缺省为全部不套。
// `*` 与原程序一样表示清空。
func StageFiltersFromSystem(system map[string]string) StageFilters {
	name := func(k string) string {
		if v := system[k]; v != "*" {
			return v
		}
		return ""
	}
	integer := func(k string) int64 {
		v, err := strconv.ParseInt(strings.TrimSpace(system[k]), 10, 64)
		if err != nil {
			return 0
		}
		return v
	}
	var f StageFilters
	for i, k := range ScreenKeys {
		f.Screen[i] = name(k)
	}
	for i, k := range OverlayKeys {
		f.Overlay[i] = name(k)
	}
	for i, k := range HsvKeys {
		f.Hsv[i] = integer(k)
	}
	return f
}

// Host 是 VM 的平台回调；方法集与原 Rust Host trait 一一对应。
type Host interface {
	Message(msg *format.Message, isRead bool)
	MessageIsRead(messageNo uint32) bool
	MessageComplete() bool
	VoicePlaying() bool
	Stage(s *format.Stage)
	CharCmd(c *format.CharCmd)
	Select(s *format.Select)
	Transition(t *format.Transition)
	ScrollVH(vertical bool, a, b int64)
	Scroll(x, y, n int64)
	ScrollXf(s *format.ScrollXf)
	EndScroll(flag bool) bool
	ShakeScreen(mode string, a, b int64)
	Effect(e *format.Effect)
	Effect2(e *format.Effect)
	PlayBgm(p *format.PlayBgm)
	PlaySe(p *format.PlaySe)
	PlayVoice(name string, rest []format.Arg)
	Movie(m *format.Movie)
	Panel(p *format.Panel) bool
	Pragma(name string)
	End()
	LoadScript(name string) *format.ScriptIR
	Unknown(raw *format.Raw)
	// ScriptEdition 是当前演出脚本版本：带 `[x]` 前缀的指令只在 x 与它相同时执行。
	ScriptEdition() rune
	// StageFilters 在 .screen/.overlay/.HSVfilter 改变后收到完整滤镜状态，
	// 从下一次 .stage 起生效。
	StageFilters(filters *StageFilters)
	Frame(file string)
	Cutin(c *format.Cutin)
	RotateFG(r *format.Rotate)
	// LocalVarSet 在局部变量被 .set 改写之后调用（原程序对个别变量名有钩子）。
	LocalVarSet(name, value string)
}

// HostDefaults 提供 Host 的全部默认实现，嵌入后只需覆盖关心的方法。
type HostDefaults struct{}

var _ Host = HostDefaults{}

func (HostDefaults) Message(*format.Message, bool)      {}
func (HostDefaults) MessageIsRead(uint32) bool          { return false }
func (HostDefaults) MessageComplete() bool              { return true }
func (HostDefaults) VoicePlaying() bool                 { return false }
func (HostDefaults) Stage(*format.Stage)                {}
func (HostDefaults) CharCmd(*format.CharCmd)            {}
func (HostDefaults) Select(*format.Select)              {}
func (HostDefaults) Transition(*format.Transition)      {}
func (HostDefaults) ScrollVH(bool, int64, int64)        {}
func (HostDefaults) Scroll(int64, int64, int64)         {}
func (HostDefaults) ScrollXf(*format.ScrollXf)          {}
func (HostDefaults) EndScroll(bool) bool                { return false }
func (HostDefaults) ShakeScreen(string, int64, int64)   {}
func (HostDefaults) Effect(*format.Effect)              {}
func (HostDefaults) Effect2(*format.Effect)             {}
func (HostDefaults) PlayBgm(*format.PlayBgm)            {}
func (HostDefaults) PlaySe(*format.PlaySe)              {}
func (HostDefaults) PlayVoice(string, []format.Arg)     {}
func (HostDefaults) Movie(*format.Movie)                {}
func (HostDefaults) Panel(*format.Panel) bool           { return false }
func (HostDefaults) Pragma(string)                      {}
func (HostDefaults) End()                               {}
func (HostDefaults) LoadScript(string) *format.ScriptIR { return nil }
func (HostDefaults) Unknown(*format.Raw)                {}
func (HostDefaults) ScriptEdition() rune                { return 'e' }
func (HostDefaults) StageFilters(*StageFilters)         {}
func (HostDefaults) Frame(string)                       {}
func (HostDefaults) Cutin(*format.Cutin)                {}
func (HostDefaults) RotateFG(*format.Rotate)            {}
func (HostDefaults) LocalVarSet(string, string)         {}
