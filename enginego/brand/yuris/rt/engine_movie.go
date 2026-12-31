package rt

import (
	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// 全屏影片后端装配（对应参考 yu-engine/src/movie.rs）。
//
// 内核只做 `MOVIE` 语义（rt 的事件层），解码/呈现全部在宿主后端之后。
// 这里负责**选择**：
//
//   - MovieBuiltin → 内置软件解码（Go 侧没有内置解码器，见下）；
//   - MovieExternal → 宿主工厂创建的实例（Android: MediaExtractor + MediaCodec，
//     桌面: Flutter 侧视频插件）；
//   - MovieAuto → 外置优先，open 失败回退内置。
//
// `External` **不静默回退**：用户显式选了设备解码，文件不受支持时必须在
// 诊断/日志里可见，否则会误以为「外置能用」。`Auto` 才做回退。
//
// Go 侧本仓没有内置 MPEG 解码器（参考实现用 pl_mpeg）：`MovieBuiltin` 在
// 未注入 factory 时落到 UnavailableMovieHost，显式报「本宿主未装配内置解码」，
// 而不是假装能播 —— 播放位的轮询（MOVIEINFO[PLAY]）会因此立刻返回 false，
// 脚本不会卡死。

// MovieBackend 是影片后端选择模式。
type MovieBackend int

const (
	// MovieAuto 是外置优先、失败回退内置。
	MovieAuto MovieBackend = iota
	// MovieBuiltin 是只走内置解码。
	MovieBuiltin
	// MovieExternal 是只走宿主外置解码（不回退）。
	MovieExternal
)

// String 是稳定名字（日志/配置口径）。
func (m MovieBackend) String() string {
	switch m {
	case MovieBuiltin:
		return "builtin"
	case MovieExternal:
		return "external"
	default:
		return "auto"
	}
}

// ParseMovieBackend 解析宿主/CLI 值（大小写不敏感）。
func ParseMovieBackend(value string) (MovieBackend, bool) {
	switch lowerTrim(value) {
	case "auto", "":
		return MovieAuto, true
	case "builtin", "internal", "software":
		return MovieBuiltin, true
	case "external", "platform", "hardware", "hw":
		return MovieExternal, true
	}
	return MovieAuto, false
}

// lowerTrim 是最小的大小写折叠 + 去空白（避免为一个配置值引入 strings）。
func lowerTrim(value string) string {
	start, end := 0, len(value)
	for start < end && (value[start] == ' ' || value[start] == '\t') {
		start++
	}
	for end > start && (value[end-1] == ' ' || value[end-1] == '\t' ||
		value[end-1] == '\r' || value[end-1] == '\n') {
		end--
	}
	value = value[start:end]
	out := make([]byte, len(value))
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return string(out)
}

// MoviePlacement 是 MOVIE 命令在窗口坐标系里的几何（引擎原值）。
//
// 与 MovieGeometry 分开：MovieGeometry 是**容器头**的像素尺寸（解码结果），
// MoviePlacement 是脚本要求的目标矩形（X/Y/SX/SY），两者不同源。
type MoviePlacement struct {
	X, Y   float64
	SX, SY float64
}

// MovieFrameData 是一帧解码结果（RGBA8 双平面已合成完，或分离的 alpha 平面）。
type MovieFrameData struct {
	Width  uint32
	Height uint32
	// RGBA 是颜色平面（alpha 已由宿主合成或置 255）。
	RGBA []byte
	// Alpha 是 YMV 双平面影片的独立 alpha 平面（宽高同 RGBA；nil = 无）。
	Alpha []byte
}

// MovieBackendHost 是影片后端（宿主注入）的完整接口。
//
// 与既有 MovieHost（movie_info.go 的简化接口）并存：那个是「打开 + 播放位 +
// seek」的早期形态，会话只用它做 Step 轮询；本接口是按参考实现补齐的
// open/volume/geometry/frame/audio/label 全套。两者不合并，避免破坏既有
// 调用方（session 的 MovieExposer 只读 vm 状态，不直接用接口）。
type MovieBackendHost interface {
	// Open 打开一部影片（bytes 是影片字节；宿主可自行落临时文件）。
	Open(file []byte, bytes []byte) diag.Diag
	// SetPlaying 设置播放/暂停。
	SetPlaying(playing bool) diag.Diag
	// SetVolume 设置音量（引擎 0..256）。
	SetVolume(volume int64)
	// SetGeometry 设置画面几何（窗口坐标系）。
	SetGeometry(placement MoviePlacement)
	// IsPlaying 报告是否正在播放（MOVIEINFO[PLAY] 轮询用）。
	IsPlaying() bool
	// MediaSize 返回影片自然尺寸（未知返回 ok=false）。
	MediaSize() (uint32, uint32, bool)
	// Frame 返回 nowMS 时刻的帧（尚未就绪返回 nil）。
	Frame(nowMS uint64) *MovieFrameData
	// TakeAudio 取走已解码的音频样本（追加到 out，返回格式信息）。
	TakeAudio(out *[]int16) *MovieAudioInfo
	// BackendLabel 是后端名（日志/诊断用）。
	BackendLabel() string
	// Close 关闭当前影片。
	Close()
}

// UnavailableMovieHost 是「选了这个后端但宿主没注入」的占位实现。
//
// 不假装播放；Open 返回可恢复诊断，脚本层与日志都能看到原因。
type UnavailableMovieHost struct {
	// Reason 是失败原因（区分「外置没装」与「内置没装」）。
	Reason string
}

// Open 总是失败（可恢复诊断）。
func (h *UnavailableMovieHost) Open(file []byte, bytes []byte) diag.Diag {
	reason := h.Reason
	if reason == "" {
		reason = "本宿主未装配该影片后端"
	}
	return diag.WithDetail(diag.Recoverable(diag.CodeMoviePlayback, diag.BoundaryPlatform), "%s", reason)
}

func (h *UnavailableMovieHost) SetPlaying(playing bool) diag.Diag    { return diag.Diag{} }
func (h *UnavailableMovieHost) SetVolume(volume int64)               {}
func (h *UnavailableMovieHost) SetGeometry(placement MoviePlacement) {}

// IsPlaying 恒 false：没有解码器就不可能是「正在播放」；否则 MOVIEINFO[PLAY]
// 的轮询会永远等下去。
func (h *UnavailableMovieHost) IsPlaying() bool { return false }

func (h *UnavailableMovieHost) MediaSize() (uint32, uint32, bool)  { return 0, 0, false }
func (h *UnavailableMovieHost) Frame(nowMS uint64) *MovieFrameData { return nil }
func (h *UnavailableMovieHost) TakeAudio(out *[]int16) *MovieAudioInfo {
	return nil
}
func (h *UnavailableMovieHost) BackendLabel() string { return "unavailable" }
func (h *UnavailableMovieHost) Close()               {}

// MovieBackendFactory 建一个新的后端实例（每部影片一个，避免状态串台）。
type MovieBackendFactory func() MovieBackendHost

// MovieOptions 是影片装配选项（引擎装配层传入）。
type MovieOptions struct {
	Backend MovieBackend
	// ExternalFactory 是宿主外置后端工厂（nil = 宿主没有外置解码）。
	ExternalFactory MovieBackendFactory
	// BuiltinFactory 是内置后端工厂（nil = 本仓没有内置解码，按缺省不可用）。
	BuiltinFactory MovieBackendFactory
}

// BuildMovieHost 按选项装配一个影片后端。
//
// 每次 boot/restart 都调用一次（Auto 会同时创建内置与外置各一个实例），
// 保证新会话没有上一部影片的残留状态。
func BuildMovieHost(opts MovieOptions) MovieBackendHost {
	builtin := func() MovieBackendHost {
		if opts.BuiltinFactory != nil {
			return opts.BuiltinFactory()
		}
		return &UnavailableMovieHost{Reason: "本宿主未装配内置影片解码器(Go 侧无 pl_mpeg 等价实现)"}
	}
	switch opts.Backend {
	case MovieBuiltin:
		return builtin()
	case MovieExternal:
		if opts.ExternalFactory == nil {
			// 显式选外置但没人实现：占位实现让 Open 显式失败（不静默改走内置）。
			return &UnavailableMovieHost{
				Reason: "movie_backend=external,但本宿主没有注入外置视频解码后端;" +
					"请改选 auto/builtin,或在宿主注入外置后端",
			}
		}
		return opts.ExternalFactory()
	default:
		if opts.ExternalFactory == nil {
			return builtin()
		}
		return NewMovieHostSelector(MovieAuto, builtin(), opts.ExternalFactory())
	}
}

// activeMovieBackend 是当前被选中的实际后端。
type activeMovieBackend int

const (
	activeNone activeMovieBackend = iota
	activeBuiltin
	activeExternal
)

// MovieHostSelector 按模式分派到内置/外置后端（Auto 的回退逻辑在这里）。
type MovieHostSelector struct {
	mode     MovieBackend
	builtin  MovieBackendHost
	external MovieBackendHost
	active   activeMovieBackend
	// PendingGeometry 是 open 之前收到、待选中后端后补发的几何。
	//
	// 官方 `MOVIE` 在 `FILE` 之前就下发几何；先缓存、选中后端后补发。
	PendingGeometry    MoviePlacement
	HasPendingGeometry bool
	// PendingVolume 同上：`VOLUME` 可能先于 `FILE`。
	PendingVolume    int64
	HasPendingVolume bool
}

// NewMovieHostSelector 建选择器（mode 一般只用 MovieAuto）。
func NewMovieHostSelector(mode MovieBackend, builtin MovieBackendHost, external MovieBackendHost) *MovieHostSelector {
	if builtin == nil {
		builtin = &UnavailableMovieHost{Reason: "内置后端为空"}
	}
	return &MovieHostSelector{mode: mode, builtin: builtin, external: external, active: activeNone}
}

// activeHost 返回当前选中的后端；未选中返回 nil。
func (s *MovieHostSelector) activeHost() MovieBackendHost {
	switch s.active {
	case activeBuiltin:
		return s.builtin
	case activeExternal:
		return s.external
	default:
		return nil
	}
}

// ApplyPending 在选中后端后补发 open 之前缓存的命令。
func (s *MovieHostSelector) ApplyPending() {
	host := s.activeHost()
	if host == nil {
		return
	}
	if s.HasPendingGeometry {
		host.SetGeometry(s.PendingGeometry)
	}
	if s.HasPendingVolume {
		host.SetVolume(s.PendingVolume)
	}
}

// CloseHosts 关闭两个后端并清掉「当前选中」状态，但保留 pending 几何/音量。
//
// 换片时只清 active 不够：旧后端的 codec/extractor/临时文件以及整份影片
// 字节会一直活到 MOVIEEND。pending 值在 open 成功后仍要补发，所以不能走
// Close（它会按官方 MOVIEEND 语义清音量缓存）。
func (s *MovieHostSelector) CloseHosts() {
	// builtin 在构造函数里保证非 nil；零值选择器（直接 &MovieHostSelector{}）
	// 仍要安全 —— 这里防御一次，避免宿主装配路径漏掉构造。
	if s.builtin != nil {
		s.builtin.Close()
	}
	if s.external != nil {
		s.external.Close()
	}
	s.active = activeNone
}

func (s *MovieHostSelector) openBuiltin(file, bytes []byte) diag.Diag {
	if s.builtin == nil {
		return diag.WithDetail(diag.Recoverable(diag.CodeMoviePlayback, diag.BoundaryPlatform),
			"内置影片后端为空")
	}
	if d := s.builtin.Open(file, bytes); d.Code != "" {
		return d
	}
	s.active = activeBuiltin
	s.ApplyPending()
	return diag.Diag{}
}

func (s *MovieHostSelector) openExternal(file, bytes []byte) diag.Diag {
	if s.external == nil {
		return diag.WithDetail(diag.Recoverable(diag.CodeMoviePlayback, diag.BoundaryPlatform),
			"movie_backend=external,但本宿主没有注入外置视频解码后端")
	}
	if d := s.external.Open(file, bytes); d.Code != "" {
		return d
	}
	s.active = activeExternal
	s.ApplyPending()
	return diag.Diag{}
}

// Open 实现换片/重开的完整语义。
//
// 官方 `FILE` 成功时清播放位；`PLAY` 在命令内排在 `FILE` 之后，因此不需要
// 缓存/补发（几何与音量按官方语义保留，先缓存后补发）。旧后端的 codec/
// extractor/临时文件必须在这里真正关闭，不能只丢 active。
func (s *MovieHostSelector) Open(file, bytes []byte) diag.Diag {
	s.CloseHosts()
	// Auto 的 MPEG-1 program stream 直接走内置：Android 官方保证格式不含
	// MPEG-PS，外置 extractor 基本必然打不开；先落临时文件再失败会让每次
	// OP 播放都白付一次 I/O。判定与 `format.ProbeCodec` 是同一份 5 字节规则。
	head := bytes
	if len(head) > format.ProbeBytes {
		head = head[:format.ProbeBytes]
	}
	if s.mode == MovieAuto && s.external != nil && format.ProbeCodec(head) == format.MovieMpeg1 {
		if d := s.openBuiltin(file, bytes); d.Code == "" {
			return diag.Diag{}
		} else {
			// 头是 MPEG-1 PS 但内置解不动（损坏/非标准）：仍给外置一次机会；
			// 外置也失败时保留内置错误为主因。
			if ed := s.openExternal(file, bytes); ed.Code == "" {
				return diag.Diag{}
			}
			return d
		}
	}
	switch s.mode {
	case MovieBuiltin:
		return s.openBuiltin(file, bytes)
	case MovieExternal:
		return s.openExternal(file, bytes)
	}
	if s.external != nil {
		if d := s.openExternal(file, bytes); d.Code == "" {
			return diag.Diag{}
		} else {
			// 外置打不开不是致命：官方 MPEG-1 语料在 Android 上正是这条路径。
			// 回退内置并留痕，便于排查「为什么没走硬解」。失败后主动 close
			// 一次，清掉部分初始化的 codec/extractor/临时文件。
			s.external.Close()
		}
	}
	if d := s.openBuiltin(file, bytes); d.Code == "" {
		return diag.Diag{}
	} else {
		// 外置失败原因已经在上面的 info 日志里；这里只补合并语义。
		if len(d.Detail) == 0 {
			return diag.WithDetail(d, "内置与可选外置后端都无法解析该影片")
		}
		return d
	}
}

// SetPlaying 转发播放位。
//
// 没有后端时只保留 VM 的播放意图；后端一旦 Open，`FILE` 会清播放位，
// 之后的 `PLAY` 再走这里转发。
func (s *MovieHostSelector) SetPlaying(playing bool) diag.Diag {
	if host := s.activeHost(); host != nil {
		return host.SetPlaying(playing)
	}
	return diag.Diag{}
}

// SetVolume 缓存并转发音量。
func (s *MovieHostSelector) SetVolume(volume int64) {
	s.PendingVolume, s.HasPendingVolume = volume, true
	if host := s.activeHost(); host != nil {
		host.SetVolume(volume)
	}
}

// SetGeometry 缓存并转发几何。
func (s *MovieHostSelector) SetGeometry(placement MoviePlacement) {
	s.PendingGeometry, s.HasPendingGeometry = placement, true
	if host := s.activeHost(); host != nil {
		host.SetGeometry(placement)
	}
}

// IsPlaying 报告是否正在播放。
func (s *MovieHostSelector) IsPlaying() bool {
	if host := s.activeHost(); host != nil {
		return host.IsPlaying()
	}
	return false
}

// MediaSize 返回当前影片自然尺寸。
func (s *MovieHostSelector) MediaSize() (uint32, uint32, bool) {
	if host := s.activeHost(); host != nil {
		return host.MediaSize()
	}
	return 0, 0, false
}

// Frame 返回 nowMS 时刻的帧。
func (s *MovieHostSelector) Frame(nowMS uint64) *MovieFrameData {
	if host := s.activeHost(); host != nil {
		return host.Frame(nowMS)
	}
	return nil
}

// TakeAudio 取音频样本。
func (s *MovieHostSelector) TakeAudio(out *[]int16) *MovieAudioInfo {
	if host := s.activeHost(); host != nil {
		return host.TakeAudio(out)
	}
	return nil
}

// BackendLabel 返回当前实际后端名。
func (s *MovieHostSelector) BackendLabel() string {
	switch s.active {
	case activeBuiltin:
		if s.builtin != nil {
			return s.builtin.BackendLabel()
		}
		return "builtin"
	case activeExternal:
		if s.external != nil {
			return s.external.BackendLabel()
		}
		return "external"
	default:
		return "none"
	}
}

// Close 实现 MOVIEEND：关闭两端并丢弃音量缓存。
//
// `MOVIEEND` 把官方音量重置 256；丢掉缓存，下一部影片没给 VOLUME 时让后端
// 用自己的默认值（而不是上一部的残留）。
func (s *MovieHostSelector) Close() {
	s.CloseHosts()
	s.PendingVolume, s.HasPendingVolume = 0, false
	// 几何按官方语义保留（MOVIEEND 不清 X/Y/SX/SY）。
}

// compile-time 断言：选择器实现后端接口。
var _ MovieBackendHost = (*MovieHostSelector)(nil)
var _ MovieBackendHost = (*UnavailableMovieHost)(nil)
