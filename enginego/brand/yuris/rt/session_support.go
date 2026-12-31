package rt

import (
	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/vfs"
)

// 会话支撑 API：把运行核的内部状态暴露成宿主可消费的形式。
// 这些方法**只做投影**，不改变运行核语义。

// Scenes 返回场景列表（从 yst_list 投影）。
func (v *Vm) Scenes() []SceneInfo {
	out := make([]SceneInfo, 0, len(v.tables.Boot.Scripts.Entries))
	for _, e := range v.tables.Boot.Scripts.Entries {
		out = append(out, SceneInfo{
			ID:    e.Index,
			Name:  format.DecodeText(e.Path),
			Title: format.DecodeText(e.Path),
		})
	}
	return out
}

// SceneInfo 是一个场景的可观测信息。
type SceneInfo struct {
	ID    uint32
	Name  string
	Title string
}

// CurrentText 返回当前文本（最近一次 RETURNCODE 的文本行）。
func (v *Vm) CurrentText() string {
	return v.currentText
}

// AppendText 追加文本到当前文本缓冲（宿主显示用）。
func (v *Vm) AppendText(s string) { v.currentText += s }

// Waiting 报告是否有任务让出（等待输入/计时）。
func (v *Vm) Waiting() bool { return v.sched.TextWaiting() }

// AudioEvents 返回待消费的音频事件（域事件翻译）。
func (v *Vm) AudioEvents() []AudioEvent {
	out := v.audioEvents
	v.audioEvents = nil
	return out
}

// PushAudio 追加一条音频事件。
func (v *Vm) PushAudio(ev AudioEvent) { v.audioEvents = append(v.audioEvents, ev) }

// AudioEvent 是音频事件（宿主协议形状）。
//
// StartMS 是本内核**可选**扩展字段（默认 0 = 从头播，与既有宿主行为一致）：
// 仅当某层用自定义 START 起播、宿主又无法自行定位时携带，用于把「从 N ms
// 起播」显式传给能 seek 的播放器。它不改 Kind/Loop/Channel 的原有语义，也
// 不影响不读该字段的宿主。
type AudioEvent struct {
	Kind    uint32
	Path    string
	Volume  float64
	Loop    bool
	Channel uint32
	// StartMS 是建议起始位置（毫秒）；0 = 从头。见类型注释。
	StartMS int64
}

// SetTextLayerProbe 注入 TEXT[ID] 的目标层尺寸探针（返回 (宽, 高, 是否命中)）。
//
// TEXT[ID] 未命中时官方报错并返回 -1（保留旧层、后续参数跳过）；探针未注入
// 时（纯内核单测）无条件接受 ID，由宿主判定。
func (v *Vm) SetTextLayerProbe(probe func(id []byte) (int64, int64, bool)) {
	v.textLayerProbe = probe
}

// SetTextWindow 注入目标层表面尺寸（宿主每 tick 从 gfx 当前状态查询后推入）。
func (v *Vm) SetTextWindow(width, height int64) { v.text.SetWindow(width, height) }

// SetLocalTime 注入 @_TIME 的宿主本地时间基准（nil = 注入毫秒的 UTC 回退）。
func (v *Vm) SetLocalTime(t *HostLocalTime) { v.localTime = t }

// SetArgv 注入 @_ARGV 的命令行参数。
func (v *Vm) SetArgv(argv [][]byte) { v.argv = argv }

// MenuCode 返回最后选中的菜单项 CODE 值（@_MENUCODE）。
func (v *Vm) MenuCode() int64 { return v.menuCode }

// SetMenuCode 注入菜单域宿主选中项的 CODE（@_MENUCODE）。
func (v *Vm) SetMenuCode(code int64) { v.menuCode = code }

// SetWindowExec 注入 @_WINDOW_EXEC_MAX/MIN/CLOSE/CAPTION 状态。
// which ∈ {MAX, MIN, CLOSE, CAPTION}（与脚本变量名尾段一致）。
func (v *Vm) SetWindowExec(which string, value int64) {
	switch which {
	case "MAX":
		v.windowExec[0] = int64(int8(value))
	case "MIN":
		v.windowExec[1] = int64(int8(value))
	case "CLOSE":
		v.windowExec[2] = int64(int8(value))
	case "CAPTION":
		v.windowExec[3] = int64(int8(value))
	}
}

// WindowExec 读取 @_WINDOW_EXEC_* 状态（有符号字节语义）。
func (v *Vm) WindowExec(which string) int64 {
	switch which {
	case "MAX":
		return v.windowExec[0]
	case "MIN":
		return v.windowExec[1]
	case "CLOSE":
		return v.windowExec[2]
	case "CAPTION":
		return v.windowExec[3]
	}
	return 0
}

// MovieGeometry 返回 MOVIE 命令当前的画面几何。
func (v *Vm) MovieGeometry() MovieGeometryXY { return v.movieGeometry }

// MovieVolume 返回 MOVIE 命令当前的音量。
func (v *Vm) MovieVolume() int64 { return v.movieVolume }

// SetMoviePlaying 注入播放位（宿主播放器结束事件时清 0）。
func (v *Vm) SetMoviePlaying(playing bool) { v.moviePlaying = playing }

// SetMovieHost 注入 MOVIE 播放后端（宿主实现 MovieBackendHost；nil = 无播放器）。
func (v *Vm) SetMovieHost(host MovieBackendHost) { v.movieHost = host }

// MovieHost 返回已注入的播放后端（诊断/测试用）。
func (v *Vm) MovieHost() MovieBackendHost { return v.movieHost }

// SetFontFamilies 注入已安装字体族清单（FONTINFO[NO]/NUM 的数据源）。
func (v *Vm) SetFontFamilies(fams [][]byte) {
	v.fontFamilies = make([][]byte, len(fams))
	for i := range fams {
		v.fontFamilies[i] = append([]byte(nil), fams[i]...)
	}
}

// SetLayerRestorer 注入 LOAD[ID] 的图层像素回写钩子（session 用
// GfxCaptureState.Restore 实现；nil = 不支持，LOAD[ID] 只报诊断）。
func (v *Vm) SetLayerRestorer(fn func(id []byte, img CapturedImage) (bool, diag.Diag)) {
	v.layerRestorer = fn
}

// SavePath 返回宿主注入的存档路径。
func (v *Vm) SavePath() []byte { return v.paths.SavePath }

// ParamName 按工程 ysc 表解析参数名（命令名 + 槽位）。
func (v *Vm) ParamName(cmd string, slot int) string {
	if slot < 0 {
		return ""
	}
	idx := v.tables.Boot.Yscm.IndexOf(cmd)
	if idx < 0 {
		return ""
	}
	if decl := v.tables.Boot.Yscm.Command(idx); decl != nil && slot < len(decl.Params) {
		return decl.Params[slot].Name
	}
	return ""
}

// PackVariables 把变量域打包成 YSSD 值载荷（存档用）。
//
// 形态 = YSSD 的 STR 数组：`ty=3 + 维数=1 + 边界=N + 数据长 + 逐元素
// {u32 长度 + 字节}`。元素内容用变量的文本化表示（名字 + 值），
// 保证读档时能逐项还原；引擎的原生块是按变量 id 分块的，这里把整域
// 打成一个 STR 数组是为了让宿主侧的读档路径保持单一。
func PackVariables(store *VariableStore) []byte {
	rows := store.Iter()
	out := make([]byte, 0, len(rows)*16)
	out = appendLE32(out, 3) // ty = STR
	out = appendLE32(out, 1) // 维数
	out = appendLE32(out, uint32(len(rows)))
	// 数据长先占位，回填在下面。
	lengthAt := len(out)
	out = appendLE32(out, 0)
	dataStart := len(out)
	for _, row := range rows {
		cell := append([]byte(row.Ref.Display()), '=')
		cell = append(cell, []byte(row.Slot.Data[0].EventRepr())...)
		out = appendLE32(out, uint32(len(cell)))
		out = append(out, cell...)
	}
	putLE32At(out, lengthAt, uint32(len(out)-dataStart))
	return out
}

func appendLE32(dst []byte, v uint32) []byte {
	return append(dst, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

func putLE32At(dst []byte, at int, v uint32) {
	dst[at] = byte(v)
	dst[at+1] = byte(v >> 8)
	dst[at+2] = byte(v >> 16)
	dst[at+3] = byte(v >> 24)
}

// EncodeVarBlock 编码一个变量块（btype 0）。
func EncodeVarBlock(btype, strict byte, varID uint16, raw []byte) []byte {
	return format.EncodeBlockBody(btype, strict, varID, raw)
}

// TileCache keeps small, frequently requested raw assets. Decoded images
// have their own cache; retaining every raw archive entry costs memory
// without improving repeated drawing.
type TileCache struct {
	src   vfs.DataSource
	codec format.Codec
	cache map[string][]byte
	bytes int
}

func NewTileCache(src vfs.DataSource, codec format.Codec) *TileCache {
	return &TileCache{src: src, codec: codec, cache: make(map[string][]byte)}
}

func (t *TileCache) Read(path string) ([]byte, diag.Diag) {
	if data, ok := t.cache[path]; ok {
		return data, diag.Diag{}
	}
	key, d := vfs.NewLookupKey([]byte(path), t.codec)
	if d.Code != "" {
		return nil, d
	}
	data, d := t.src.Open(key)
	if d.Code != "" {
		return nil, d
	}
	const budget = 8 << 20
	if len(data) <= budget/4 {
		if t.bytes+len(data) > budget || len(t.cache) >= 256 {
			clear(t.cache)
			t.bytes = 0
		}
		t.cache[path] = data
		t.bytes += len(data)
	}
	return data, diag.Diag{}
}
