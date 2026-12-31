package rt

import (
	"fmt"
	"math"
	"sort"
	"time"

	"kizuna/enginego/brand/yuris/diag"
)

// 声音域状态机：层路径树 + 注入时钟推进 + SOUNDINFO 查询。
//
// 对应参考 yu-sound/src/state.rs 的 SoundState。核心语义：
//
//   - 声音层是一棵**名字树**（根 "S0"），不是扁平通道表；ID 先经
//     NormalizeSoundID，再按 `/` 逐段下行。容器节点只承载 VOLUME/E 并向下继承，
//     叶子节点才有解码流。
//   - 播放位置只由注入的时钟推进（Advance/AdvanceMS/AdvanceSamples）；
//     同一时刻重复推进无副作用，时钟回绕按"本帧无推进"处理。
//   - 内核只产出"应该播什么"的宿主事件（开始/停止/音量/暂停），**真实音频输出
//     由 Flutter 播放器完成**：解码、混音、重采样、ACM 转换、流式环都不在本包。
//     参考实现里那些架构（stream/mixer/render）在 Go 侧对应宿主播放器，
//     这里刻意不复制，否则会出现两套解码状态互相打架。
//   - 诊断码直接用参考实现的 `snd.*` 命名空间（diag/console.go 已把 `snd.` 前缀
//     映射到 sound 频道），细节文本说明业务含义。

// SoundLoaderFunc 是按工程内相对路径读取资产字节的回调。
//
// 返回 (nil,false) 表示"不存在"；它对应参考 `SoundLoader::load → Ok(None)`。
// 装载器由宿主/会话注入，声音域不反向依赖 VFS（A2/A5）。
type SoundLoaderFunc func(name []byte) ([]byte, bool)

// SoundDecodeStats 是声音缓存/解码计数（逐帧增量；TakeDecodeStats 取走即清零）。
//
// 为什么保留这份计数：参考实现用它证明"重复 SOUND 只解一次"、定位代价与
// 窗口欠载。Go 侧不做 DSP 解码（那是 Flutter 的职责），因此 DecodedFrames
// 恒为 0，其余项用于证明名字解析缓存与容器头探测的命中率。
type SoundDecodeStats struct {
	// FullDecodes 是 WAVE/ACM 整段装载（或头部探测未命中缓存）的次数。
	FullDecodes uint64
	// DecodeUS 是容器头探测/读取耗时（微秒）。
	DecodeUS uint64
	// TickDecodeUS 是其中落在 VM tick（SOUND 命令 + 查询）的部分。
	TickDecodeUS uint64
	// DecodedFrames 恒为 0（本包不解码）。
	DecodedFrames uint64
	// Seeks 是定位次数（PLAY/START/RESTART/循环回绕）。
	Seeks uint64
	// SeekUS 是定位耗时（本包只记账，不解码，恒 0）。
	SeekUS uint64
	// SlowSeeks 是单次定位 >2ms 的次数。
	SlowSeeks uint64
	// Underruns 是"需要样本但窗口未覆盖"的次数（宿主职责，恒 0）。
	Underruns uint64
	// DecodeErrors 是流内解码错误次数（宿主职责，恒 0）。
	DecodeErrors uint64
}

// SoundSnapshot 是一个层的只读快照（诊断/真实语料核对用，不参与查询语义）。
type SoundSnapshot struct {
	ID              string
	File            []byte
	State           PlayState
	TimeMS          int64
	TotalMS         int64
	LoopSetting     int64
	LoopCount       int64
	Volume          int64
	EffectiveVolume int64
	Pan             int64
	Pitch           int64
	Enabled         bool
	Paused          bool
	Container       bool
}

// resolveEntry 是候选名探测缓存的一项：Found=false 表示"所有候选都不存在"。
type resolveEntry struct {
	found bool
	name  []byte
}

// 缓存上限（防止病态脚本用无限变体把表撑大）。满了整表清空：命中率回落只影响
// 性能，探测结果与诊断文本逐字节不变。
const (
	soundResolveCacheCap = 4096
	soundMetaCacheCap    = 4096
	// soundPCMCacheCap 是 WAV 原始字节缓存上限（96MiB，与参考 PCM_CACHE_CAP
	// 同量级）。单条超过上限不缓存（本次仍可用），避免一份巨大 BGM 挤空整表。
	soundPCMCacheCap = 96 * 1024 * 1024
)

// channelNone 是"未分配宿主通道"（Flutter 约定 0xFFFFFFFF = 按 kind 兜底）。
const channelNone = uint32(0xFFFFFFFF)

// SoundState 是声音域状态机（单线程；位置只由注入时钟推进）。
type SoundState struct {
	layers map[string]*soundLayer
	// loader 是资产读取回调（nil = 未接线，FILE 探测全部失败）。
	loader SoundLoaderFunc
	// metaCache 缓存"命中名 → 容器头元数据"：同一资产在会话内不会变，
	// 而 SOUNDINFO[TOTALTIME] 会被菜单帧反复查询。
	metaCache map[string]soundMeta
	// resolveCache 缓存 `SOUND[FILE]` 原始字节 → 命中的候选名（None = 全不中）。
	// 实测每条 SOUND 的候选探测是固定成本（压缩条目还要解压），而菜单帧
	// 会反复下发同一批音效。
	resolveCache     map[string]resolveEntry
	resolveCacheHits uint64
	metaCacheHits    uint64
	// pcmCache 缓存"命中名 → WAV 原始字节"，只服务 DATALEFT/DATARIGHT 的按字节
	// 取样（官方在同一份 PCM 缓冲上 Lock 一帧）。为什么不复用 metaCache：
	// 元数据不含样本，而每次查询都重读整个文件在菜单帧是灾难（一份 90s BGM
	// 约 15MB）。上限按字节计，超出后整表清空（缓存只加速，不改变查询结果）。
	pcmCache      map[string][]byte
	pcmCacheBytes int
	pcmCacheHits  uint64
	// materializer 把包内音频名落成宿主可打开的真实文件（见
	// sound_materialize.go）。nil = 不物化，AudioEvent.Path 保留包内名。
	materializer *soundMaterializer
	clockMS      int64
	// externalClock 为 true 时 Advance 只更新时钟，不推进层（位置由设备回调
	// 经 AdvanceSamples 推进）。
	externalClock bool
	// advancePaused 为 true 时所有时钟入口只维护基准、不推进层（宿主失焦/
	// 切后台）。与参考 Engine::suspend 同义：暂停期间的真实时间被丢弃，
	// 恢复后增量从 0 起算，不会出现「切后台十分钟回来，BGM 一次跳到 END
	// 并误触循环」。
	advancePaused bool
	// pausedClockSampled 记录挂起期间宿主**是否注入过**绝对时钟。
	//
	// 两种宿主行为都要覆盖：还在 tick 的会调 Advance（基准被实时更新）；
	// 停泵的根本不再调 Advance（基准留在挂起前那一刻）。后者恢复后的第一次
	// Advance 若照常算差值，会把整段后台时间当成增量 —— 这正是参考
	// `Engine::resume()` 里 `clock.reset(Instant::now())` 要挡掉的瞬移。
	pausedClockSampled bool
	// resyncClock 为 true 时下一次绝对时钟只做基准重置（增量为 0）。
	resyncClock bool
	diags       []diag.Diag
	frame       uint64
	// stepMS 是 SetFrame 兼容适配器使用的每帧毫秒（默认 16）。
	stepMS   uint32
	counters SoundDecodeStats
	// events 是给宿主的音频事件（drain 语义；由 Vm 转交给会话）。
	events []AudioEvent
	// nextChannel 是给叶子节点分配宿主通道号的递增器（避免多个声音挤在
	// Flutter 的同一个 channel 上互相顶替）。
	nextChannel uint32
	// probeOpus 选择 0.500/0.555 商业族的候选扩展名表（`.wav → .ogg → .opus`）。
	//
	// 参考实现把这条门控放在**引擎装配层**：构造 SoundState 后立刻按
	// `SemanticProfile::is_v555_family()` 调 `set_probe_opus`；yu-sound 自己
	// 不看版本号。Go 侧同样只提供开关，由 Vm 在 Boot 后按 yscm 版本设置，
	// 声音域不反向依赖表。
	probeOpus bool
}

// NewSoundState 建声音状态：官方初始化建根层 "S0"（`0x4625be` 用前缀建路径，
// 节点自带声音对象、`+0x30 = 1`）；脚本的 `SOUND[ID=":/S0/"]` 就是这个节点，
// 主音量经它向全树继承。
func NewSoundState() *SoundState {
	s := &SoundState{
		layers:       map[string]*soundLayer{},
		metaCache:    map[string]soundMeta{},
		pcmCache:     map[string][]byte{},
		resolveCache: map[string]resolveEntry{},
		stepMS:       16,
	}
	s.layers[string(SoundRoot)] = newContainerSoundLayer()
	return s
}

// SetLoader 注入资产装载器（Nil = 清除）。
//
// 必须在任何 SOUND 之前注入，否则 FILE 探测只能报 snd.file.missing；如果只运行
// 了 SOUNDINFO，queryField 的 loader 会在首次查询时被吸收作后续装载器
// （见 queryField 注释），这是为了让既有 handler 不改签名也能获得元数据。
func (s *SoundState) SetLoader(fn SoundLoaderFunc) { s.loader = fn }

// SetProbeOpus 选择 0.500/0.555 商业族的候选扩展名表（`.wav → .ogg → .opus`）。
//
// 参考实现同义：引擎在构造 SoundState 后立刻按 `is_v555_family()` 调一次
// `set_probe_opus`，本域只看开关。关闭时清掉解析缓存，避免沿用带 `.opus`
// 的旧候选（参考实现同样 clear）；缓存键是脚本原始 FILE 字节，清空只影响
// 性能，不改变探测结果。
func (s *SoundState) SetProbeOpus(on bool) {
	if s.probeOpus == on {
		return
	}
	s.probeOpus = on
	s.resolveCache = map[string]resolveEntry{}
	// 物化器必须与装载器同表，否则内核按新序命中 `.wav`、宿主播放器拿到旧序
	// 命中的 `.ogg`（TOTALTIME 与设备实际播放字节会来自两个文件）。
	syncMaterializerProbeOpus(s, on)
}

// ProbeOpus 报告是否使用商业族候选序（诊断/测试用）。
func (s *SoundState) ProbeOpus() bool { return s.probeOpus }

// Loader 返回当前装载器（诊断/测试用）。
func (s *SoundState) Loader() SoundLoaderFunc { return s.loader }

// SetFrameStep 设置 SetFrame 兼容适配器的每帧毫秒（0 视为 16）。
func (s *SoundState) SetFrameStep(ms uint32) {
	if ms == 0 {
		ms = 16
	}
	s.stepMS = ms
}

// SetExternalClock 切换外部时钟（设备回调驱动位置）；Advance 只更新时钟。
func (s *SoundState) SetExternalClock(on bool) { s.externalClock = on }

// ExternalClock 报告是否处于外部时钟模式。
func (s *SoundState) ExternalClock() bool { return s.externalClock }

// SetAdvancePaused 暂停/恢复声音域的时间推进（宿主失焦、切后台）。
//
// 语义与参考 `Engine::suspend` 一致：**丢弃暂停期间的真实时间**，恢复后
// 第一次 Advance 只把时钟基准挪到"现在"，增量按 0 处理。不这么做时后台放
// 十分钟再回来，第一帧会一次性灌进 600000ms，所有层的 TIME 直接越过 END
// （表现是 BGM 忽然从头重播、SE 连响、LOOPCOUNT 乱跳）。
//
// 暂停期间设备侧仍可继续播已排队的样本（那是宿主的事）；内核只是不再
// 推进位置。幂等。
func (s *SoundState) SetAdvancePaused(paused bool) {
	if s.advancePaused == paused {
		return
	}
	s.advancePaused = paused
	if paused {
		s.pausedClockSampled = false
		return
	}
	// 恢复：若挂起期间宿主压根没有注入绝对时钟（泵被关掉），基准还停在
	// 挂起前那一刻。下一个 Advance 必须只做基准重置，不能把整段后台时间
	// 当成增量 —— 与参考 `Engine::resume()` 的 `clock.reset(Instant::now())`
	// 同义。挂起期间仍在 tick 的宿主已经把基准挪到了"现在"，无需再重置。
	if !s.pausedClockSampled {
		s.resyncClock = true
	}
}

// AdvancePaused 报告是否处于"只走时钟不推进"的挂起态。
func (s *SoundState) AdvancePaused() bool { return s.advancePaused }

// ClockMS 返回注入时钟的当前值（诊断/测试用）。
func (s *SoundState) ClockMS() int64 { return s.clockMS }

// Frame 返回最近一次 SetFrame/Advance 记录的逻辑帧号（诊断用）。
func (s *SoundState) Frame() uint64 { return s.frame }

// LevelsLen 返回层表大小（诊断用；含根容器）。
func (s *SoundState) LevelsLen() int { return len(s.layers) }

// SoundPlaying 报告某脚本 ID 的层是否在播（SOUNDINFO[PLAY] 同口径：状态可听）。
func (s *SoundState) SoundPlaying(id []byte) bool {
	n, ok := NormalizeSoundID(id)
	if !ok {
		return false
	}
	l := s.layers[string(n.Key)]
	return l != nil && l.state.Audible()
}

// SoundVolume 返回某脚本 ID 的**当前**音量（0..256，SOUNDINFO[VOLUME] 同口径）。
func (s *SoundState) SoundVolume(id []byte) float64 {
	n, ok := NormalizeSoundID(id)
	if !ok {
		return 0
	}
	l := s.layers[string(n.Key)]
	if l == nil {
		return 0
	}
	return float64(l.volumeCurrent)
}

// TakeEvents 取走待发给宿主的音频事件（drain 语义）。
func (s *SoundState) TakeEvents() []AudioEvent {
	out := s.events
	s.events = nil
	return out
}

// PushAudio 追加一条宿主音频事件（兼容既有 Vm 转发路径）。
func (s *SoundState) PushAudio(ev AudioEvent) { s.events = append(s.events, ev) }

// TakeDiags 取走声音域诊断（最旧在前）。
func (s *SoundState) TakeDiags() []diag.Diag {
	out := s.diags
	s.diags = nil
	return out
}

// Diags 返回声音域诊断的只读视图。
func (s *SoundState) Diags() []diag.Diag { return s.diags }

// Snapshot 返回所有层的只读快照（按 ID 排序，确定性输出）。
func (s *SoundState) Snapshot() []SoundSnapshot {
	keys := make([]string, 0, len(s.layers))
	for k := range s.layers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]SoundSnapshot, 0, len(keys))
	for _, k := range keys {
		l := s.layers[k]
		out = append(out, SoundSnapshot{
			ID:              k,
			File:            append([]byte(nil), l.fileArg...),
			State:           l.state,
			TimeMS:          l.positionMS,
			TotalMS:         l.totalMS,
			LoopSetting:     l.loopSetting,
			LoopCount:       l.loopCount,
			Volume:          l.volumeCurrent,
			EffectiveVolume: s.effectiveForKey(k),
			Pan:             l.pan,
			Pitch:           l.pitch,
			Enabled:         l.enabled,
			Paused:          l.paused,
			Container:       l.container,
		})
	}
	return out
}

// PcmCacheHits 是 WAV 原始字节缓存命中次数（参考 pcm_cache_hits 同义）。
func (s *SoundState) PcmCacheHits() uint64 { return s.pcmCacheHits }

// MetaCacheHits 是容器头元数据缓存命中次数（TOTALTIME 反复查询的加速证据）。
func (s *SoundState) MetaCacheHits() uint64 { return s.metaCacheHits }

// ResolveCacheHits 是候选名解析缓存命中次数（诊断用）。
func (s *SoundState) ResolveCacheHits() uint64 { return s.resolveCacheHits }

// TakeDecodeStats 取走自上次调用以来的缓存/解码增量（逐帧记账）。
func (s *SoundState) TakeDecodeStats() SoundDecodeStats {
	out := s.counters
	s.counters = SoundDecodeStats{}
	return out
}

// DecodeStats 返回累计计数（不重置；诊断用）。
func (s *SoundState) DecodeStats() SoundDecodeStats { return s.counters }

// effectiveForKey 是有效音量（官方 `FUN_00424dfc`）：自身 `(E==1) × VOLUME`，
// 再逐级乘上祖先的**有效**音量并 `>> 8`（每级截断，不是一次性浮点积）。
//
// 祖先链止于根层 "S0"（它的父节点是名字为空的表头，不在表里、不参与折叠）。
// `SOUND[ID=":/S0/" VOLUME=v]` 改的就是根层自身，所以主音量滑杆经这里乘进
// 每一条声音（台账 N0-14）。缺层不补：路径上某个容器不存在时该级被跳过，
// 这与官方"逐段查、查到就乘"一致。
func (s *SoundState) effectiveForKey(key string) int64 {
	var acc int64
	have := false
	start := 0
	for {
		next := -1
		for i := start; i < len(key); i++ {
			if key[i] == '/' {
				next = i
				break
			}
		}
		end := len(key)
		if next >= 0 {
			end = next
		}
		if l, ok := s.layers[key[:end]]; ok {
			own := int64(0)
			if l.enabled {
				own = clampInt64(l.volumeCurrent, 0, 256)
			}
			if !have {
				acc = own
				have = true
			} else {
				acc = (own * acc) >> 8
			}
		}
		if next < 0 {
			break
		}
		start = next + 1
	}
	if !have {
		return 0
	}
	return acc
}

// EffectiveForKey 是 effectiveForKey 的导出形态（音频回调/测试用）。
func (s *SoundState) EffectiveForKey(key []byte) int64 { return s.effectiveForKey(string(key)) }

// EffectiveVolume 按脚本 ID 取有效音量（测试/诊断用）。
func (s *SoundState) EffectiveVolume(id []byte) int64 {
	n, ok := NormalizeSoundID(id)
	if !ok {
		return 0
	}
	return s.effectiveForKey(string(n.Key))
}

// ApplySound 是既有 handler 的入口（参数类型见 soundCommand）。
//
// 保留它是为了不改 handlers_extra.go 的调用签名；内部把零值语义转成带在场
// 标记的 SoundCommand，再交给 ApplySoundCommand。**已知损失**：handler 只在
// 参数能被 AsInt/AsFloat 解析时赋值，且把"值为 0"与"参数缺席"混为一谈，
// 所以 E=0 / PLAY=0 / PAUSE=0 / START=0 / END=0 / LOOP=0 / PAN=0 / PITCH=0 /
// RESTART 在 handler 路径上无法表达（详见报告）。需要全量语义的调用方应直接
// 用 ApplySoundCommand。
func (s *SoundState) ApplySound(cmd soundCommand) bool {
	return s.ApplySoundCommand(legacySoundCommand(cmd))
}

// legacySoundCommand 把 handler 的零值参数投影成 SoundCommand。
//
// 在场判定规则：值非零视为"参数出现"。这不是猜——handler 的结构就是这样
// （每个 case 里 `if n, ok := value.AsInt(); ok { cmd.x = n }`），所以非零即
// 出现是唯一可恢复的信息；显式的 *Present 标志给新调用方补这一位。
func legacySoundCommand(cmd soundCommand) SoundCommand {
	vol := int64(math.Round(cmd.volume))
	out := SoundCommand{
		ID:          append([]byte(nil), cmd.id...),
		File:        append([]byte(nil), cmd.file...),
		FilePresent: cmd.filePresent,
		// 旧 handler 在 SOUND 时刻拿不到 VFS（会话的资产源不在 Vm 上），
		// 若按官方口径探测，每条 SOUND[FILE] 都会"文件不存在"而整条命令失效，
		// 既有脚本会突然静音。因此适配器在装载器未接线时放行未验证文件名。
		AllowUnverifiedFile: cmd.filePresent && len(cmd.file) > 0,
	}
	if cmd.enabled != 0 || cmd.ePresent {
		out.E = int64Ptr(cmd.enabled)
	}
	if cmd.play != 0 || cmd.playPresent {
		out.Play = int64Ptr(cmd.play)
	}
	if cmd.pause != 0 || cmd.pausePresent {
		out.Pause = int64Ptr(cmd.pause)
	}
	if cmd.fade != 0 || cmd.fadePresent {
		out.Fade = int64Ptr(cmd.fade)
	}
	if cmd.start != 0 || cmd.startPresent {
		out.Start = int64Ptr(cmd.start)
	}
	if cmd.restart != 0 || cmd.restartPresent {
		out.Restart = int64Ptr(cmd.restart)
	}
	if cmd.end != 0 || cmd.endPresent {
		out.End = int64Ptr(cmd.end)
	}
	if cmd.loop != 0 || cmd.loopPresent {
		out.Loop = int64Ptr(cmd.loop)
	}
	if cmd.hasVolume {
		out.Volume = &vol
	}
	if cmd.pan != 0 || cmd.panPresent {
		out.Pan = int64Ptr(cmd.pan)
	}
	if cmd.pitch != 0 || cmd.pitchPresent {
		out.Pitch = int64Ptr(cmd.pitch)
	}
	return out
}

func int64Ptr(v int64) *int64 { return &v }

// NotifyCompleted 处理宿主播放器回报的"这个通道已经没有声音了"。
//
// 为什么需要这条入口：本移植的解码在宿主侧，只有宿主知道设备是否真的放完
// 或**打不开**。官方世界里 `FUN_0040c9b4()==1`（装载/解码失败）会把层直接
// 退回 Stopped，于是脚本 `SOUNDINFO[PLAY]` 立刻读回 0 并继续；我们这边
// 层的 `hasStream` 只表示"字节曾在手"，宿主解码器拒绝时内核仍认为在播，
// 轮询 `PLAY` 的脚本会一直等下去（表现为"卡在某个音效上不动"）。
//
// 语义边界（保守，不发明行为）：
//   - 只有**最终一轮**才由宿主提前收口。此时按官方 END 边界的同一套字段动作
//     停止（清 START/RESTART、LOOP 归零、位置回 0、state=0），并补发 stop 事件。
//   - 其余情况（自定义 END/RESTART 的循环、LOOP=0 无限循环）宿主的一次
//     EOF 只是"这一遍放完"，内核还要在下一个边界重新开流；这里**不改状态**，
//     只留一条 Info 诊断，避免宿主的一次回调把多轮循环的 BGM 提前掐掉。
//
// channel 是主定位键，但不是唯一判据：宿主回报里的 Path 是**物化后**的
// 绝对路径（缓存目录 + 内容哈希 + 扩展名），而层里存的是包内命中名。这里
// 只在能证明"回报确实属于这个层当前这次起播"时才收口：
//
//   - channel 找不到任何层 ⇒ 无副作用；
//   - file 非空且与当前命中的物化路径/包内名都对不上 ⇒ 视为**已替换的旧
//     声音的迟到回调**，无副作用（否则换片后上一部的一次 EOF 会掐掉新的）。
//
// An unidentified completion must not stop a possibly newer voice. The VM
// clock still handles that layer's natural end when no device identity is sent.
func (s *SoundState) NotifyCompleted(file string, voice bool, channel uint32) bool {
	if channel == channelNone || channel == 0 {
		// 未分配通道的层不会给宿主发过可寻址事件，回报不可信。
		return false
	}
	var target *soundLayer
	var targetKey string
	for k, l := range s.layers {
		if l == nil || l.container || l.channel != channel {
			continue
		}
		// 同一个通道只会分配给一个层（allocChannel 单调递增）；
		// 若有历史遗留重复，取按 key 最小的那个，保证确定性。
		if target == nil || k < targetKey {
			target, targetKey = l, k
		}
	}
	if target == nil {
		return false
	}
	if !target.state.Audible() {
		// 已经停了（SOUNDEND / 内核边界先到）：回报是无害的迟到消息。
		return true
	}
	if file == "" || !completionMatchesLayer(s, target, file) {
		// 通道号相同但文件名对不上：换片/换曲后旧播放器的迟到回调。
		// **绝不**据此改状态。
		//
		// 去重键必须按"回报的文件名"分桶，而不是每层一个布尔：换片后旧回调
		// 与新片自己的忽略诊断是两个不同的事实，共用一个位会把后者吞掉。
		noteCompletionIgnored(target, file, s, fmt.Sprintf(
			"宿主报告通道 %d 播完但文件名不匹配(回报 %q，当前 %q)：视为迟到回调，不改状态",
			channel, file, string(target.fileArg)))
		return false
	}
	if !completionEndsLayer(target) {
		noteCompletionIgnored(target, file, s, fmt.Sprintf(
			"宿主报告通道 %d 播完，但内核仍有后续循环（LOOP=%d LOOPCOUNT=%d TIME=%d END=%d）：保持状态，由边界重开",
			channel, target.loopSetting, target.loopCount, target.positionMS, target.endMS))
		return false
	}
	s.stopAtEndBoundary(targetKey, target)
	return true
}

// completionMatchesLayer 判断宿主回报的文件名是否属于该层当前这次起播。
//
// Match the exact script name or the path emitted to the device. Basenames
// alone are insufficient when different packs contain identically named files.
func completionMatchesLayer(s *SoundState, l *soundLayer, file string) bool {
	if file == "" || len(l.fileArg) == 0 {
		return false
	}
	if file == string(l.fileArg) {
		return true
	}
	if s.materializer != nil {
		return file == s.materializer.resolved[string(l.fileArg)]
	}
	return false
}

// noteCompletionIgnored 记一条"回报未改变状态"的 Info，并按回报文件名去重。
//
// 为什么按文件名而不是每层一个布尔：无限循环 BGM 每放完一遍都会回报一次
// EOF，同一文件名重复回报必须只记一次；但换片后旧文件名的迟到回调与新片
// 自己的循环忽略是两个不同事实，不能互相吞掉。
func noteCompletionIgnored(l *soundLayer, file string, s *SoundState, detail string) {
	if l.completionNotedFor == file {
		return
	}
	l.completionNotedFor = file
	s.reportSound(infoSound(soundCodeCompleteIgnored, detail))
}

// completionEndsLayer accepts device EOF on the final iteration even before
// the VM reaches END. Nonfinal/infinite loops stay owned by the VM clock so
// an old callback after a timed restart cannot end the whole track.
func completionEndsLayer(l *soundLayer) bool {
	return l.loopSetting > 0 && l.loopCount+1 == l.loopSetting
}

// stopAtEndBoundary 执行官方 END 边界的停止动作并投影 stop 事件。
//
// 与 advanceSoundLayer 的终态分支逐字段一致：LOOP 归零、LOOPCOUNT 归零、
// 位置回 0、清 START/RESTART 与延迟、state=0。多一个"补发 stop"是因为
// 这里是宿主驱动、没有下一次 tick 的投影机会。
func (s *SoundState) stopAtEndBoundary(key string, l *soundLayer) {
	wasAudible := l.state.Audible()
	l.loopSetting = 0
	l.loopCount = 0
	setSoundPosition(l, 0)
	l.startMS = 0
	l.restartMS = 0
	l.delayMS = 0
	l.state = PlayStopped
	if wasAudible {
		s.emitStopFor(string(l.fileArg), l)
	}
	// 事件投影仍需让表里的层保持最新（map 里放的是同一指针，这里只是防御）。
	s.layers[key] = l
}

// soundVolumeGain 把 0..256 的引擎音量折成宿主的振幅增益（0..1）。
//
// 官方 `0x424e4c` 把音量写成 `DSBVOLUME = round(4000*log10(v/256))`（1/100 dB），
// DirectSound 的振幅是 `10^(dB/20)`，两者合起来恰好是 `(v/256)^2`，**不是
// 线性**。把线性值交给宿主，半音量听起来会明显偏响（128 应为 0.25，不是 0.5）。
// 参考 `yu-sound::mixer::volume_gain` 与本函数逐式相同；影片音轨
// （`MOVIE[VOLUME]`，COM `IBasicAudio::put_Volume` 同一曲线）也走这里。
func soundVolumeGain(volume int64) float64 {
	v := float64(clampInt64(volume, 0, 256)) / 256.0
	return v * v
}

// ApplySoundCommand 应用一条 SOUND 命令（Option 语义，与参考 apply_sound 同序）。
//
// 返回 false = 整条命令未应用（ID 非法 / 建节点规则拒绝 / 缺父层 / FILE 探测
// 全失败），此时同一命令里的 PLAY/VOLUME/START 等参数都不生效。
func (s *SoundState) ApplySoundCommand(cmd SoundCommand) bool {
	// ID 先过官方 `FUN_004141e4`（前缀 S0、`:/` 绝对写法、`//`/`./`/`../` 折叠）。
	// 慢路径的空格检查失败 ⇒ 官方返回 -1、整条命令不应用。
	n, ok := NormalizeSoundID(cmd.ID)
	if !ok {
		s.reportSound(recoverableSound(soundCodeLayerInvalidID,
			fmt.Sprintf("SOUND[ID] 含空格且含路径字符:官方规范化返回 -1,整条命令不应用(%s)", DisplaySoundBytes(cmd.ID))))
		return false
	}
	key := string(n.Key)
	// FILE 存在性：字符串值本身也说明参数在场（兼容只填 File 的构造方）；
	// FilePresent 额外覆盖"参数在但值类型不符"的边角。
	//
	// 两个不同的"有 FILE"：
	//   - filePresent（参数槽存在）决定**建节点**（官方 `0x684162 != 0`）；
	//   - attemptLoad（值能当字符串用）决定**装载**（官方 `if let Some(file)`）。
	// 槽在但值类型不符时，官方既建叶子节点、又完全不装载（PLAY 无流可播）。
	// 把两者混成一个布尔会让"FILE 值非法"蜕变成"缺文件 ⇒ 整条命令不应用"。
	filePresent := cmd.FilePresent || cmd.File != nil
	attemptLoad := cmd.File != nil

	l, exists := s.layers[key]
	if !exists {
		// 节点创建规则（官方 `0x44ef31..0x44f245`）：
		//   带 FILE 且 ID 不以 `/` 结尾 ⇒ 建叶子（+0x30=0）；
		//   不带 FILE 且 ID 以 `/` 结尾 ⇒ 建容器（+0x30=1）；
		//   带 FILE 且以 `/` 结尾 ⇒ 错误 0x18bac，命令不应用；
		//   其余（无 FILE、无末尾 `/`）⇒ 直接丢弃，不建节点。
		container := false
		switch {
		case filePresent && !n.TrailingSlash:
			container = false
		case !filePresent && n.TrailingSlash:
			container = true
		case filePresent && n.TrailingSlash:
			s.reportSound(recoverableSound(soundCodeLayerInvalidID,
				fmt.Sprintf("SOUND[ID] 以 `/` 结尾且带 FILE:官方返回错误(0x18bac),命令不应用(%s)", DisplaySoundBytes(cmd.ID))))
			return false
		default:
			return false
		}
		// 父链必须已存在（`FUN_00461328` 逐段查找，缺段即失败）；频道容器由
		// 脚本 `es.SND.INIT` 的 `SOUND[ID="BGM/" …]` 预建。
		if !s.parentExists(key) {
			s.reportSound(recoverableSound(soundCodeLayerMissing,
				fmt.Sprintf("SOUND[ID] 的父层不存在:官方不补建中间节点(0x18786),命令不应用(%s)", DisplaySoundBytes(cmd.ID))))
			return false
		}
		if container {
			l = newContainerSoundLayer()
		} else {
			l = newSoundLayer()
		}
		// 立刻入表：下面的有效音量折叠（emitStart/emitVolume 要沿祖先链查表）
		// 与容器的后代投影都假定目标层已在表里。官方实现是先 remove 再在末尾
		// insert，观察不到差异；这里必须提前入表，否则新层的自身音量会漏乘。
		s.layers[key] = l
	}

	prevState := l.state
	prevVolume := l.volumeCurrent
	prevPaused := l.paused
	prevEnabled := l.enabled
	prevFile := string(l.fileArg)

	// 1) FILE：装载 + 头部探测（引擎在参数写回前完成文件装入）。
	//
	// 同文件快速路径：FILE 参数逐字节相同 **且** 已有解码流/元数据时，重装
	// 等价于已经持有的状态。必须同时满足"流仍在"：SOUNDEND/装载失败会把
	// hasStream 清掉，此时复用等于不出声 —— 那是行为改变，不是优化。
	//
	// 参考实现只比较 `file_arg`（命中名）；本移植额外允许"脚本原始 FILE 相同"
	// 命中，因为演出里逐帧重复下发的是**未归一**的名字（`bgm/t01`，命中名是
	// `bgm/t01.ogg`），只比命中名会让这条优化永远不生效。额外判定必须绑定
	// 产生该命中名的候选表：`SetProbeOpus` 切表后同一原始 FILE 可能指向另一个
	// 文件（`.ogg` ↔ `.wav`），此时 reuse 会把旧文件继续播下去、TOTALTIME 也
	// 停在旧值。
	sameFileReuse := attemptLoad && len(l.fileArg) > 0 &&
		l.probeOpus == s.probeOpus &&
		(bytesEqual(l.fileRaw, cmd.File) || bytesEqual(l.fileArg, cmd.File)) &&
		len(l.resolved) > 0 &&
		l.meta != nil &&
		l.hasStream
	if attemptLoad {
		switch {
		case sameFileReuse:
			s.reuseSoundFile(l)
		case s.loader == nil:
			// 装载器未接线（旧 handler 在 SOUND 时刻拿不到 VFS）：只有适配器
			// 允许时才按候选名记录文件名；忠实路径必须报缺文件并拒绝命令。
			if cmd.AllowUnverifiedFile {
				s.adoptUnverifiedFile(l, cmd.File)
			} else if s.loadFile(l, cmd.File) == loadNotFound {
				s.finishMissingFile(key, l, prevState, prevFile)
				return false
			}
		default:
			if s.loadFile(l, cmd.File) == loadNotFound {
				// 官方语义：整条命令 return 0。适配器路径退化为"未验证但照常"
				// （见 SoundCommand.AllowUnverifiedFile 注释），保证既有 handler
				// 在装载器接线前后行为一致。
				if !cmd.AllowUnverifiedFile {
					s.finishMissingFile(key, l, prevState, prevFile)
					return false
				}
				s.adoptUnverifiedFile(l, cmd.File)
			}
		}
	}

	// 2) E
	if cmd.E != nil {
		l.enabled = *cmd.E != 0
	}

	// 3) VOLUME
	if cmd.Volume != nil {
		v := *cmd.Volume
		if v < 0 || v > 256 {
			s.reportSound(recoverableSound(soundCodeArgRange,
				fmt.Sprintf("SOUND[VOLUME=%d] 越界(0..256)，按引擎语义钳制", v)))
		}
		target := clampInt64(v, 0, 256)
		l.volumeTarget = target
		if cmd.Play != nil {
			// 有 PLAY：引擎 type 6 只写目标（+0x150；旧目标→+0x154），
			// 当前音量由 PLAY 的 FADE 决定（REA 0x425164）。
			l.fadeMS = maxInt64(0, deref(cmd.Fade))
		} else {
			// 无 PLAY：引擎 type 5 立即写 +0x148/+0x154/+0x150 并 SetVolume
			// （REA 0x42511c）；正在进行的淡入被目标覆盖后收敛（state 2→3）。
			l.volumeCurrent = target
			if l.state == PlayPlaying {
				l.state = PlaySteady
				l.fade = noSoundFade()
			} else if l.state != PlayFadingOut {
				// 淡出中（state 4）引擎不改状态，淡出仍会走完并停止。
				l.fade = noSoundFade()
			}
		}
	}

	// 4) PAN / PITCH：引擎越界回 256（REA 0x424fbc / 0x423614）。
	if cmd.Pan != nil {
		if *cmd.Pan < 0 || *cmd.Pan > 512 {
			s.reportSound(recoverableSound(soundCodeArgRange,
				fmt.Sprintf("SOUND[PAN=%d] 越界(0..512)，引擎回默认 256", *cmd.Pan)))
			l.pan = 256
		} else {
			l.pan = *cmd.Pan
		}
	}
	if cmd.Pitch != nil {
		if *cmd.Pitch < 0 || *cmd.Pitch > 512 {
			s.reportSound(recoverableSound(soundCodeArgRange,
				fmt.Sprintf("SOUND[PITCH=%d] 越界(0..512)，引擎回默认 256", *cmd.Pitch)))
			l.pitch = 256
		} else {
			l.pitch = *cmd.Pitch
		}
	}

	// 5) LOOP：负数未取证，按 0（无限）处理并挂号；写 LOOP 同时清 LOOPCOUNT。
	if cmd.Loop != nil {
		if *cmd.Loop < 0 {
			s.reportSound(recoverableSound(soundCodeArgRange,
				fmt.Sprintf("SOUND[LOOP=%d] <0；引擎未取证，按 0(无限)处理", *cmd.Loop)))
			l.loopSetting = 0
		} else {
			l.loopSetting = *cmd.Loop
		}
		l.loopCount = 0
	}

	// 6) START / RESTART / END：只写字段，**不移动**当前位置（TIME 不变）。
	// 负值原样保留（延迟播放）；START/RESTART >= total 写 0；END > total 写 total。
	// 负值的延迟排程发生在 PLAY/循环边界的 seek 时刻（REA 0x423f9c/0x424424）。
	//
	// total 不可知（0，适配器路径）时不做 `>= total` 改写：官方世界里 total 恒
	// 已知，照抄会把脚本明确给的起点抹成 0。
	if cmd.Start != nil {
		if l.totalMS > 0 {
			l.startMS = normalizeSoundStart(*cmd.Start, l.totalMS)
		} else {
			l.startMS = *cmd.Start
		}
	}
	if cmd.Restart != nil {
		if l.totalMS > 0 {
			l.restartMS = normalizeSoundStart(*cmd.Restart, l.totalMS)
		} else {
			l.restartMS = *cmd.Restart
		}
	}
	if cmd.End != nil {
		// END > total -> total（官方写回规则）。total 不可知（0，适配器路径）
		// 时不夹：夹成 0 会让 END 完全失效，而脚本明确给的边界比"猜总长"
		// 更有信息量。
		if l.totalMS > 0 && *cmd.End > l.totalMS {
			l.endMS = l.totalMS
		} else {
			l.endMS = *cmd.End
		}
	}

	// 7) PLAY（FADE 只在这里生效）
	if cmd.Play != nil {
		fade := maxInt64(0, deref(cmd.Fade))
		l.fadeMS = fade
		if *cmd.Play != 0 {
			startSoundPlay(l, fade)
		} else {
			stopSoundPlay(l, fade)
		}
	}

	// 8) PAUSE：引擎在 PLAY 之后检查（0x684163 先于 0x684164）；PLAY 不会清
	// 暂停位，暂停只由 PAUSE=0 解除（这是脚本能"暂停后继续播"的基础）。
	if cmd.Pause != nil {
		l.paused = *cmd.Pause != 0
	}

	if cmd.File != nil && cmd.Play == nil && l.hasStream {
		// 手册例：SOUND[FILE=] 只装载，不自动播放。装载/探测失败时保持 Stopped。
		l.state = PlayLoaded
	}

	if l.hasStream && (l.channel == 0 || l.channel == channelNone) {
		l.channel = s.allocChannel()
	}

	// 事件投影：状态/音量/暂停真的变了才发，避免每帧重复下发把宿主播放队列刷屏。
	s.propagateAfterSound(key, l, prevState, prevVolume, prevPaused, prevEnabled, prevFile, cmd)

	s.layers[key] = l
	return true
}

// finishMissingFile 收口"缺文件"：如果释放让层从可听变不可听，补发 stop，
// 再把层写回表并返回 false（调用方据此跳过后续参数）。
//
// 为什么 stop 必须在这里补：loadFile 的释放只改状态（清文件名/流/START），
// 事件投影在主流程末尾，而缺文件分支提前 return 了 —— 不补的话宿主旧声音
// 会一直响，状态机却已认为它停了。
func (s *SoundState) finishMissingFile(key string, l *soundLayer, prevState PlayState, prevFile string) {
	if prevState.Audible() && !l.state.Audible() {
		s.emitStopFor(prevFile, l)
	}
	s.layers[key] = l
}

// deref 取可选 int64；nil 返回 0。
func deref(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// parentExists 报告父节点是否已存在（官方建节点前 `FUN_00461328` 逐段解析；
// 顶层节点挂在名字为空的表头下，恒存在）。
func (s *SoundState) parentExists(key string) bool {
	pos := -1
	for i := len(key) - 1; i >= 0; i-- {
		if key[i] == '/' {
			pos = i
			break
		}
	}
	if pos < 0 {
		return true
	}
	_, ok := s.layers[key[:pos]]
	return ok
}

// allocChannel 分配一个宿主通道号（0 保留为"未分配"）。
func (s *SoundState) allocChannel() uint32 {
	s.nextChannel++
	if s.nextChannel == 0 || s.nextChannel == channelNone {
		s.nextChannel = 1
	}
	return s.nextChannel
}

// propagateAfterSound 把一次命令造成的可见变化投影成宿主事件。
//
// 为什么容器（VOLUME/E）改动要发后代音量：宿主播放器手里是"某条声音的音量"，
// 而引擎的继承发生在混音时。不重发后代音量，S0 主音量滑杆对正在播的 BGM
// 就没有效果（表现为"设置里拉音量条没反应"）。
func (s *SoundState) propagateAfterSound(key string, l *soundLayer, prevState PlayState, prevVolume int64, prevPaused, prevEnabled bool, prevFile string, cmd SoundCommand) {
	started := !prevState.Audible() && l.state.Audible()
	stopped := prevState.Audible() && !l.state.Audible()
	if stopped {
		// 停止事件的分类必须按**命令前**的文件名：换文件/装载失败/缺文件都会
		// 清或改 fileArg，此时宿主手里还是旧声音，用新名字会把 stopSe 发成
		// stopBgm（channel 未分配时就会停错槽）。
		s.emitStopFor(prevFile, l)
		return
	}
	// An explicit FILE reload resets the playhead even when the path is the
	// same. A bare PLAY=1 on an already-playing layer only updates its fade.
	if !started && l.state.Audible() && (cmd.File != nil || prevFile != string(l.fileArg)) {
		started = true
	}
	if started {
		if prevState.Audible() && l.delayMS > 0 {
			s.emitStopFor(prevFile, l)
		}
		s.emitStart(key, l)
	}

	// PAUSE 可能紧跟在起播之后（`SOUND[FILE PLAY=1 PAUSE=1]`）：不能因为刚
	// 起播就跳过暂停投影，否则宿主的播放器会一直播而引擎认为已暂停。
	// An already paused layer may replace its device playback. Apply pause
	// again after that start rather than relying on a flag on the old voice.
	pausedChanged := prevPaused != l.paused || started && l.paused && l.delayMS <= 0
	if pausedChanged {
		if l.paused {
			s.pushSoundEvent(AudioEvent{Kind: AudioKindPause, Channel: l.channel})
		} else {
			s.pushSoundEvent(AudioEvent{Kind: AudioKindResume, Channel: l.channel})
		}
	}

	// 音量只在"本来就在播"时补发：起播事件里已经带上当前有效音量。
	// E 翻转也要提高音量事件：E=1 时 volume_current 没变，但有效音量从 0
	// 变成实际值（audibleVolume 的 E 门），宿主若只看当前音量会一直静音。
	if prevState.Audible() && l.state.Audible() &&
		(prevVolume != l.volumeCurrent || prevEnabled != l.enabled) {
		s.emitVolume(key, l)
	}
	if l.container && (cmd.Volume != nil || cmd.E != nil) {
		// 容器音量/开关改动 ⇒ 重发所有可听后代的音量（含容器自身不算播放）。
		prefix := key + "/"
		keys := make([]string, 0, len(s.layers))
		for k := range s.layers {
			if k == key {
				continue
			}
			if len(k) > len(prefix) && k[:len(prefix)] == prefix {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			child := s.layers[k]
			if child == nil || child.container || !child.state.Audible() {
				continue
			}
			s.emitVolume(k, child)
		}
	}
}

// emitStart 发"开始播放"事件（kind 由路径分类决定，与既有宿主协议一致）。
//
// Loop 位表示"到此为止是否按无限循环起播"，与引擎的 LOOP 次数**不等价**：
// 只有宿主能自行演对的边界（RESTART=0 且 END=TOTALTIME）才置 true；此时
// LOOP=N 也让宿主先无限循环（避免每遍重新 open 造成间隙），由内核在第 N 次
// END 边界发 stop 停掉。其余组合 loop=false，只在每次回绕时 stop+start 强制
// 重开（见 advanceSoundLayer 的 replayed）。StartMS 字段把自定义起点传给能
// seek 的宿主；不读该字段的宿主仍按 0 起播（旧行为不变）——这是可选增强，
// 不是协议硬性字段。
func (s *SoundState) emitStart(key string, l *soundLayer) {
	if l.delayMS > 0 {
		return // The device must remain silent until the VM delay expires.
	}
	s.emitStartFrom(key, l, l.startMS)
}

// emitStartFrom 是 emitStart 的起点显式版：fromMS **直接**作为 StartMS hint，
// 不回退到任何字段。
//
// 为什么调用方必须显式给：START 与 RESTART 是两个不同的定位量 —— 首帧用
// START，END 边界回绕用 RESTART。若 fromMS<=0 时回退到 l.startMS，会让
// "RESTART=0 + 自定义 END"的第二遍错误地从 START 起播（这正是 hostSelfLoop
// 为 false 的常见形态：START!=0、END<总长、RESTART=0）。
func (s *SoundState) emitStartFrom(key string, l *soundLayer, fromMS int64) {
	// Path 必须是宿主能直接打开的真实文件：包内名（bgm/t01）在 Flutter 侧
	// 会被 `File(path).existsSync()` 拒掉，事件被静默丢弃 ⇒ 全程无声。
	// 物化失败时退回包内名：那不是可播路径，但至少让宿主日志能看见原名。
	path := string(l.fileArg)
	if m := s.materialize(l.fileArg); m != "" {
		path = m
	}
	// 本次起播的起点 = 调用方给定的 fromMS，**不回退**（见函数注释）。
	// 负值是延迟播放（内核用静音区间兑现，不交给宿主 seek）⇒ 归 0。
	startHint := fromMS
	if startHint < 0 {
		startHint = 0
	}
	s.pushSoundEvent(AudioEvent{
		Kind:    audioKindFor(l.fileArg),
		Path:    path,
		Volume:  soundVolumeGain(s.effectiveForKey(key)),
		Loop:    l.hostSelfLoop(),
		Channel: l.channel,
		// 自定义 START（非 0 起播）在宿主无法自行 seek 时是已知协议缺口：
		// 带 StartMS 让能定位的播放器从正确位置起播，避免整段从头放。
		// RESTART>0 的回绕同样经这里的 stop+start 表达（起点 = restartMS）；
		// RESTART=0 且 END=TOTALTIME 的常见形态不带该字段（保持旧行为）。
		StartMS: startHint,
	})
}

// emitVolume 发"该通道音量变更"事件（宿主振幅增益 0..1）。
func (s *SoundState) emitVolume(key string, l *soundLayer) {
	s.pushSoundEvent(AudioEvent{
		Kind:    AudioKindVolume,
		Volume:  soundVolumeGain(s.effectiveForKey(key)),
		Channel: l.channel,
	})
}

// emitStop 发"停止"事件（按当前资产路径决定 stopBgm/stopSe/stopVoice）。
func (s *SoundState) emitStop(l *soundLayer) { s.emitStopFor(string(l.fileArg), l) }

// emitStopFor 按给定文件名分类停止事件（见 propagateAfterSound 的注释）。
func (s *SoundState) emitStopFor(file string, l *soundLayer) {
	kind := audioKindFor([]byte(file))
	switch kind {
	case AudioKindVoice:
		kind = AudioKindStopVoice
	case AudioKindSE:
		kind = AudioKindStopSE
	default:
		kind = AudioKindStopBGM
	}
	s.pushSoundEvent(AudioEvent{Kind: kind, Path: file, Channel: l.channel})
}

func (s *SoundState) pushSoundEvent(ev AudioEvent) { s.events = append(s.events, ev) }

// ApplySoundend 是 SOUNDEND 入口：官方处理体 `0x44f308` 只把目标层（或带 `/`
// 结尾时整棵子树）入队 type 0xe，**不删除节点**。
//
//   - 单个：state==0 时无操作；否则清文件名、停播、释放流、清 START/RESTART、
//     state=0；保留元数据/TOTAL/位置/PAN/PITCH/LOOP/LOOPCOUNT/E/VOLUME
//     （SOUNDINFO[EXIST] 仍为 1，TIME 保留最后位置）。
//   - 带 `/` 结尾：递归停止所有**叶子**后代，中间容器保留，最后再释放目标自身。
//
// 返回 true 表示目标层存在（命令被处理，哪怕 state==0 无动作）。
func (s *SoundState) ApplySoundend(id []byte) bool {
	n, ok := NormalizeSoundID(id)
	if !ok {
		s.reportSound(recoverableSound(soundCodeLayerInvalidID,
			fmt.Sprintf("SOUNDEND[ID] 含空格且含路径字符:官方规范化返回 -1,命令不应用(%s)", DisplaySoundBytes(id))))
		return false
	}
	key := string(n.Key)
	if _, exists := s.layers[key]; !exists {
		// 官方只查不建：层不存在时 SOUNDEND 是 no-op（0x44f369 je）。
		return false
	}
	if n.TrailingSlash {
		prefix := key + "/"
		keys := make([]string, 0, len(s.layers))
		for k, l := range s.layers {
			if l.container {
				continue
			}
			if len(k) > len(prefix) && k[:len(prefix)] == prefix {
				keys = append(keys, k)
			}
		}
		keys = append(keys, key)
		sort.Strings(keys)
		for _, k := range keys {
			s.releaseAndNotify(k)
		}
		return true
	}
	s.releaseAndNotify(key)
	return true
}

// releaseAndNotify 先按释放前的字段发停止事件，再执行 release_layer。
// 顺序必须这样：release 会清文件名，之后就无法判断 stopBgm/stopSe/stopVoice。
func (s *SoundState) releaseAndNotify(key string) {
	l := s.layers[key]
	if l == nil {
		return
	}
	if l.state.Audible() {
		s.emitStop(l)
	}
	releaseSoundLayer(l)
}

// --- 装载 ---

type loadOutcome int

const (
	loadLoaded loadOutcome = iota
	loadNotFound
)

// loadFile 装载。返回"文件解析是否成功"（不代表解码成功）。
//
// 引擎 `FUN_0040c9b4` 返回 1（无候选文件）时，SOUND 处理体直接 return 0，
// 后续参数全部不应用；返回 0 才继续处理参数（探测失败也会继续）。
func (s *SoundState) loadFile(l *soundLayer, file []byte) loadOutcome {
	rawKey := string(file)
	var foundName []byte
	var foundBytes []byte
	probed := false
	if entry, ok := s.resolveCache[rawKey]; ok {
		s.resolveCacheHits++
		if entry.found {
			if bytes, ok := s.loadFileBytes(entry.name); ok {
				foundName, foundBytes = entry.name, bytes
			} else {
				// 缓存里的名字这次读不出来（数据目录被外部改动/文件被替换）:
				// 清掉过期项，按未命中重新走完整候选探测（不静默改用旧内容）。
				delete(s.resolveCache, rawKey)
				probed = true
			}
		}
	} else {
		probed = true
	}
	if probed {
		candidates := SoundLoadCandidatesFor(file, s.probeOpus)
		for _, name := range candidates {
			if bytes, ok := s.loadFileBytes(name); ok {
				foundName, foundBytes = name, bytes
				break
			}
		}
		if len(s.resolveCache) >= soundResolveCacheCap {
			s.resolveCache = map[string]resolveEntry{}
		}
		s.resolveCache[rawKey] = resolveEntry{found: foundName != nil, name: append([]byte(nil), foundName...)}
	}
	if foundName == nil {
		// 无候选文件：引擎先执行过 type 0xe（仅当 state != 0）：清文件名、
		// Stop、释放、清 START/RESTART、state=0；保留元数据/TOTAL/位置/
		// PAN/PITCH/LOOP/LOOPCOUNT/E/VOLUME。若本来 state==0，则不做这一步。
		// 停止事件不在这里发：ApplySoundCommand 末尾的事件投影统一处理
		// （它保留着命令前的状态，能判断"从可听变不可听"，也能在 release 清掉
		// 文件名后仍用旧名字分类 stopBgm/stopSe/stopVoice）。这里发会造成
		// 同一次命令两条 stop。
		releaseSoundLayer(l)
		// 诊断必须带**归一化后真正尝试的候选名**：脚本原始参数与实际查找键
		// 可能不同（小写归一/扩展名探测），只打原始参数会让"名字被改写"与
		// "文件确实不存在"在日志里完全同形。
		candidates := SoundLoadCandidatesFor(file, s.probeOpus)
		tried := ""
		for i, c := range candidates {
			if i > 0 {
				tried += ", "
			}
			tried += DisplaySoundBytes(c)
		}
		// 级别是 Verbose 而不是 Recoverable：官方 `FUN_0040c9b4()==1`（无候选
		// 文件）时 SOUND 处理体直接 return 0，不报错、不弹窗。商业包（v500/v555）
		// 里存在「脚本请求但包内确实没有」的系统音效，按 WARN 会每次启动刷出
		// 十几条噪声，把真正的缺资产淹掉。码不变，宿主仍可按频道过滤。
		s.reportSound(soundDiag(soundCodeFileMissing, diag.SeverityVerbose,
			fmt.Sprintf("SOUND 文件未找到: %s（已尝试: %s）", DisplaySoundBytes(file), tried)))
		return loadNotFound
	}

	// 换文件：释放旧流（本包只清 hasStream；解码器/窗口在宿主侧，按 channel
	// 的 stop 事件让宿主回收）。
	prevMeta := l.meta
	prevTotal := l.totalMS
	// 引擎 type 1（0x424614）在装载前重置：PAN/PITCH→256、START/RESTART/END/
	// 位置清零；E/VOLUME/LOOP/LOOPCOUNT 保留。
	resetSoundForLoad(l)
	l.hasStream = false
	l.fileRaw = append([]byte(nil), file...)
	l.fileArg = append([]byte(nil), foundName...)
	l.resolved = append([]byte(nil), foundName...)
	// 命中名是由当前候选表解析出来的，同文件复用必须带上这一位。
	l.probeOpus = s.probeOpus

	// 头部元数据（不整段解码）。OGG 走官方架构：ov_open + ov_time_total 的
	// 等价物，只解析容器头与 granule（0x422ab0 → 0x4806c5，随后 0x422c65
	// 只建 0.5s 环，不解码）。
	started := time.Now()
	meta, ok := s.probeMeta(foundName, foundBytes)
	us := uint64(time.Since(started).Microseconds())
	s.counters.DecodeUS += us
	s.counters.TickDecodeUS += us
	if !ok {
		s.failLoad(l, prevMeta, prevTotal, foundName)
		return loadLoaded
	}
	installMeta(l, meta)
	return loadLoaded
}

// reuseSoundFile 是"同文件重复装载"的快速路径：不重读盘、不重新探测
// （字节与已持有的逐字节相同，探测结果必然相同），只做 type 1 的字段重置。
//
// 唯一与参考实现不同的地方：reset 之后**必须**把 END 恢复成 TOTALTIME。
// 参考 `state.rs` 该分支没有重写 `end_ms`（它只在真正 install_stream 时写），
// END 变 0 会让下一 tick 的 `position >= END` 立刻成立 —— TIME 永远停 0、
// LOOPCOUNT 每 tick +1。引擎的 type 1 装载完成后解码器一定重写 END
// （`+0x134` 装载时默认 = TOTALTIME），所以这是参考实现重构时漏掉的分支，
// 不是引擎行为。其余（位置回 0、PAN/PITCH/START/RESTART/END 重置）与参考一致。
func (s *SoundState) reuseSoundFile(l *soundLayer) {
	resetSoundForLoad(l)
	if l.meta != nil && l.hasStream {
		l.endMS = l.totalMS
	}
}

// adoptUnverifiedFile 是适配器折中：装载器未接线时按引擎文件名规则记录候选名，
// 不解码、不探测，把层推进到 Loaded。
//
// 为什么仍要归一文件名：SOUNDINFO[FILE] 与诊断里显示的是**实际查找键**
// （小写 + 扩展名探测后的名字），而不是脚本原始参数。这里取候选序列的第一项
// （"原样名"），保证 FILE 查询至少给出归一后的形式；候选命中前面的 `.ogg`
// 这类信息当然拿不到（没有 VFS 就无法知道哪个存在）。
func (s *SoundState) adoptUnverifiedFile(l *soundLayer, file []byte) {
	resetSoundForLoad(l)
	l.hasStream = false
	candidates := SoundLoadCandidatesFor(file, s.probeOpus)
	name := file
	if len(candidates) > 0 {
		name = candidates[0]
	}
	l.fileRaw = append([]byte(nil), file...)
	l.fileArg = append([]byte(nil), name...)
	l.resolved = append([]byte(nil), name...)
	l.probeOpus = s.probeOpus
	l.meta = nil
	l.totalMS = 0
	l.endMS = 0
	setSoundPosition(l, 0)
	l.state = PlayLoaded
	l.hasStream = true
	l.delayMS = 0
}

// loadFileBytes 调装载器读一个候选名。
func (s *SoundState) loadFileBytes(name []byte) ([]byte, bool) {
	if s.loader == nil || len(name) == 0 {
		return nil, false
	}
	return s.loader(name)
}

// probeMeta 探测容器头；命中 metaCache 直接复用（同资产在会话内不变）。
func (s *SoundState) probeMeta(name, bytes []byte) (soundMeta, bool) {
	cacheKey := string(name)
	if m, ok := s.metaCache[cacheKey]; ok {
		s.metaCacheHits++
		return m, true
	}
	am, ok := ProbeAudioMeta(name, bytes)
	if !ok {
		return soundMeta{}, false
	}
	m := metaFromAudio(am)
	if len(s.metaCache) >= soundMetaCacheCap {
		s.metaCache = map[string]soundMeta{}
	}
	s.metaCache[cacheKey] = m
	s.counters.FullDecodes++
	return m, true
}

// metaFromAudio 把头部探测结果投影成引擎字段（`+0x105` 与 `+0x107` 是**两个**
// 字段）：FILETYPE 只看容器（ACM 仍算 Wav），CODEC 才是 0/1/2。
func metaFromAudio(am AudioMeta) soundMeta {
	m := soundMeta{
		codec:      am.Codec,
		channels:   am.Channels,
		bits:       am.Bits,
		sampleRate: am.SampleRate,
		totalMS:    am.TotalMS(),
	}
	switch am.Codec {
	case AudioCodecOgg:
		m.fileType = soundFileOgg
	default:
		// Wav 与 Acm 的容器都是 RIFF WAVE：`0x105=2`。
		m.fileType = soundFileWav
	}
	return m
}

// installMeta 安装解码头元数据并进入 Loaded：TOTALTIME 取头部总长
// （OGG = 最后 page granule，WAVE = data 长度/block_align），END 初始 = 总长，
// 位置归零。
func installMeta(l *soundLayer, m soundMeta) {
	l.meta = &m
	l.totalMS = metaTotalMS(m)
	l.endMS = l.totalMS
	setSoundPosition(l, 0)
	l.state = PlayLoaded
	l.hasStream = true
	l.delayMS = 0
}

// metaTotalMS 是 TOTALTIME 的取值点。值在 probeMeta 阶段已由 AudioMeta.TotalMS()
// 算好（与参考 Pcm::total_ms 同式：四舍五入），这里只做一次防御性下界。
// 为什么不在查询时重算：卸载后元数据保留，重算需要重新读文件字节，
// 会让 SOUNDINFO[TOTALTIME] 在菜单帧产生不必要的 I/O。
func metaTotalMS(m soundMeta) int64 {
	if m.totalMS < 0 {
		return 0
	}
	return m.totalMS
}

// failLoad 是装载失败：名字已写入、流清空；元数据/TOTALTIME 保留旧值
// （官方 type 1 不重置 +0x105/+0x107/+0x120）。
func (s *SoundState) failLoad(l *soundLayer, prevMeta *soundMeta, prevTotal int64, name []byte) {
	l.meta = prevMeta
	l.totalMS = prevTotal
	l.hasStream = false
	l.endMS = 0
	setSoundPosition(l, 0)
	l.state = PlayStopped
	s.reportSound(recoverableSound(soundCodeDecodeFailed,
		fmt.Sprintf("无法识别的声音容器或头部损坏: %s", DisplaySoundBytes(name))))
}

// --- 时钟推进 ---

// Advance 注入帧时钟（毫秒，绝对时刻）。只按**差值**推进；同一时刻无副作用。
//
// 32 位时钟回绕/重启：now 小于上次记录时按"本帧无推进"处理并重设基准，
// 避免一次巨大负值把 TIME/LOOP 打穿（引擎用 32 位毫秒计时，长会话必然回绕）。
func (s *SoundState) Advance(nowMS uint32) {
	now := int64(nowMS)
	if now < s.clockMS {
		s.clockMS = now
		return
	}
	if s.advancePaused {
		// 挂起期间宿主仍在 tick：只维护基准，并标记"后台期间采过钟"，恢复时
		// 不必再做一次基准重置（见 SetAdvancePaused）。
		s.clockMS = now
		s.pausedClockSampled = true
		return
	}
	delta := now - s.clockMS
	s.clockMS = now
	if s.resyncClock {
		// 挂起期间没采过钟（基准停在挂起前）：这一帧只重置基准，增量为 0。
		s.resyncClock = false
		return
	}
	if s.externalClock {
		// 位置由设备回调（AdvanceSamples）推进；这里只更新时钟基准。
		return
	}
	s.advanceDelta(float64(delta))
}

// AdvanceMS 按毫秒差值推进（单测/离线回放用；与 Advance 同语义但不管绝对时刻）。
func (s *SoundState) AdvanceMS(deltaMS uint32) {
	if deltaMS == 0 {
		return
	}
	// 挂起期间连基准也不前移：恢复后按"暂停期间不存在"计。
	if s.advancePaused {
		return
	}
	s.clockMS += int64(deltaMS)
	s.advanceDelta(float64(deltaMS))
}

// AdvanceSamples 按实际渲染的输出帧数推进播放头（设备回调/环形缓冲用）。
//
// 时间单位是输出帧而不是整数毫秒 —— 块边界不丢相位，长期不漂移。
// `frames==0` 或 `outRate==0` 时无操作。
func (s *SoundState) AdvanceSamples(frames int, outRate uint32) {
	if frames <= 0 || outRate == 0 {
		return
	}
	// 设备回调在挂起期间仍会被调用（宿主还没来得及关设备）：这时只丢样本、
	// 不推进位置，恢复后播放头与暂停前一致。
	if s.advancePaused {
		return
	}
	deltaMS := float64(frames) * 1000.0 / float64(outRate)
	s.advanceDelta(deltaMS)
}

// SetFrame 是兼容适配器：按帧号差 × 每帧毫秒推进（默认 16ms，可用
// SetFrameStep 调整）。旧调用点只给帧号，没有毫秒差，因此这是唯一可恢复的
// 推进口径；需要精确时钟的调用方应改用 Advance(nowMS) 或 AdvanceSamples。
func (s *SoundState) SetFrame(frame uint64) {
	if frame <= s.frame {
		s.frame = frame
		return
	}
	deltaFrames := frame - s.frame
	s.frame = frame
	if s.advancePaused {
		return
	}
	step := s.stepMS
	if step == 0 {
		step = 16
	}
	s.clockMS += int64(deltaFrames) * int64(step)
	s.advanceDelta(float64(deltaFrames) * float64(step))
}

// advanceDelta 推进所有层，并把"音量变了/停了/定位了"投影成宿主事件。
//
// 迭代按 key 排序：Go 的 map 顺序随机，若直接 range，同一帧内多个层的
// 音量/停止事件顺序会漂移，宿主队列与 golden 都无法对拍。
func (s *SoundState) advanceDelta(deltaMS float64) {
	if deltaMS <= 0 {
		return
	}
	keys := make([]string, 0, len(s.layers))
	for k := range s.layers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		l := s.layers[k]
		if l == nil {
			continue
		}
		wasDelayed := l.delayMS > 0
		res := advanceSoundLayer(l, deltaMS)
		if res.seeked {
			s.counters.Seeks++
		}
		if wasDelayed && l.delayMS <= 0 && l.state.Audible() {
			s.emitStartFrom(k, l, 0)
		} else if res.volumeChanged && l.state.Audible() && l.delayMS <= 0 {
			s.emitVolume(k, l)
		}
		if res.replayed {
			// A custom END or RESTART requires a new device playback. Keep an
			// ordered stop before start for old clients that treat starts as gains.
			s.emitStopFor(string(l.fileArg), l)
			if l.delayMS <= 0 {
				s.emitStartFrom(k, l, l.restartMS)
			}
		}
		if res.stopped {
			s.emitStopFor(string(l.fileArg), l)
		}
	}
}

// --- SOUNDINFO ---

// Query 执行 SOUNDINFO 多字段查询（与参考 `SoundState::query` 同序）。
//
// 多字段同调（REA `0x44f4bc` 原始汇编）：
//   - 前 7 个字段 EXIST..PITCH 各带独立 ret，按固定顺序**首个命中即返回**，
//     后续字段不再写；
//   - 若这 7 个都不在请求里，FILETYPE/FILE/START/.../CODEC 连续执行，全部写
//     同一个 LET，**最后者胜出**；多字段时记一条 snd.query.multi 的 Info。
func (s *SoundState) Query(id []byte, fields []SoundQuery) Value {
	if len(fields) == 0 {
		s.reportSound(recoverableSound(soundCodeArgMissing, "SOUNDINFO 缺查询字段"))
		return IntValue(0)
	}
	ordered := soundQueryInOrder[:]
	var requested [SndQueryCount]bool
	for _, q := range fields {
		// 负值与越界都跳过：查询字段由 soundQueryName 解析，正常不会越界；
		// 但 Query 是导出 API，宿主可能传非法值，直接下标会 panic。
		if int(q) < 0 || int(q) >= len(requested) {
			continue
		}
		requested[q] = true
	}
	// 短路字段选择：请求里有任一命中（顺序 0..6），只执行序最靠前的那个。
	// 这就是"首个命中即返回"的位集形态：不是"遇到第一个就 break"，而是
	// 只让序最靠前的那个字段执行，后面的短路字段一个都不执行。
	var effective [SndQueryCount]bool
	count := 0
	firstShort := -1
	for i := 0; i <= 6; i++ {
		if requested[i] {
			firstShort = i
			break
		}
	}
	if firstShort >= 0 {
		effective[firstShort] = true
		count = 1
	} else {
		for i := range ordered {
			if requested[i] {
				effective[i] = true
				count++
			}
		}
	}
	if count > 1 {
		s.reportSound(infoSound(soundCodeQueryMulti,
			"SOUNDINFO 多字段同调（无短路字段）：按引擎检查顺序逐个写 LET，最后者胜出"))
	}
	hasFile := requested[soundQueryFileOrder]

	n, ok := NormalizeSoundID(id)
	if !ok {
		s.reportSound(recoverableSound(soundCodeLayerInvalidID,
			fmt.Sprintf("SOUNDINFO[ID] 含空格且含路径字符:官方规范化返回 -1(%s)", DisplaySoundBytes(id))))
		return s.defaultQueryValue(hasFile)
	}
	l := s.layers[string(n.Key)]
	if l == nil {
		// 引擎缺层分支：把 LET 写成 0（字符串目标写空串）。
		return s.defaultQueryValue(hasFile)
	}
	var value Value
	haveValue := false
	for i := range ordered {
		if !effective[i] {
			continue
		}
		value = s.queryOne(l, ordered[i])
		haveValue = true
	}
	if !haveValue {
		return IntValue(0)
	}
	return value
}

// defaultQueryValue 是"层不存在/ID 非法"时的写回值：字符串目标写空串，
// 数值目标写 0（引擎缺层分支的原样口径）。
func (s *SoundState) defaultQueryValue(file bool) Value {
	if file {
		return StrValue(nil)
	}
	return IntValue(0)
}

// queryOne 计算单个字段的值（层的默认值语义与 Rust 逐项对齐）。
func (s *SoundState) queryOne(l *soundLayer, q SoundQuery) Value {
	switch q {
	case SndQueryExist:
		if l.fileType() != soundFileNone {
			return IntValue(1)
		}
		return IntValue(0)
	case SndQueryE:
		return boolValue(l.enabled)
	case SndQueryPlay:
		return boolValue(l.state.Audible())
	case SndQueryPause:
		return boolValue(l.paused)
	case SndQueryVolume:
		return IntValue(l.volumeCurrent)
	case SndQueryPan:
		return IntValue(l.pan)
	case SndQueryPitch:
		return IntValue(l.pitch)
	case SndQueryFileType:
		return IntValue(l.fileType().value())
	case SndQueryFile:
		return StrValue(append([]byte(nil), l.fileArg...))
	case SndQueryStart:
		return IntValue(l.startMS)
	case SndQueryRestart:
		return IntValue(l.restartMS)
	case SndQueryEnd:
		return IntValue(l.endMS)
	case SndQueryLoop:
		return IntValue(l.loopSetting)
	case SndQueryLoopCount:
		return IntValue(l.loopCount)
	case SndQueryTime:
		return IntValue(l.positionMS)
	case SndQueryTotalTime:
		return IntValue(l.totalMS)
	case SndQueryChannel:
		return IntValue(metaField(l, func(m *soundMeta) int64 { return int64(m.channels) }))
	case SndQueryBit:
		return IntValue(metaField(l, func(m *soundMeta) int64 { return int64(m.bits) }))
	case SndQuerySampling:
		return IntValue(metaField(l, func(m *soundMeta) int64 { return int64(m.sampleRate) }))
	case SndQueryCodec:
		return IntValue(metaField(l, func(m *soundMeta) int64 { return m.codec.Value() }))
	case SndQueryDataLeft:
		return IntValue(s.dataSample(l, false))
	case SndQueryDataRight:
		return IntValue(s.dataSample(l, true))
	}
	return IntValue(0)
}

// fileType 返回引擎 `+0x105` 的内部文件类型；无元数据 = None（EXIST=0）。
func (l *soundLayer) fileType() soundFileType {
	if l.meta == nil {
		return soundFileNone
	}
	return l.meta.fileType
}

func metaField(l *soundLayer, f func(*soundMeta) int64) int64 {
	if l.meta == nil {
		return 0
	}
	return f(l.meta)
}

// queryField 是既有 handler 的单字段适配器。
//
// loader 参数来自 handler（v.openAssetBytes）。首次查询会把 loader 吸收为
// 后续装载器：handler 路径下 ApplySound 拿不到 VFS，若不这样，SOUND[FILE=]
// 永远只会报"文件不存在"。这是**适配器的折中**，不是官方语义；正式接线应由
// 会话调用 SetLoader。
func (s *SoundState) queryField(id []byte, q SoundQuery, loader func(path []byte) ([]byte, bool)) Value {
	if loader != nil && s.loader == nil {
		s.loader = SoundLoaderFunc(loader)
	}
	// 层已有文件名但缺元数据（例如装载时没有装载器，后来查询才拿到 loader）：
	// 懒补一次头部探测，让 TOTALTIME/CHANNEL/BIT/SAMPLING 仍然可用。
	// 只填元数据与总长，不改变播放状态（避免查询悄悄"装载"出声音）。
	n, ok := NormalizeSoundID(id)
	if ok {
		if l := s.layers[string(n.Key)]; l != nil && l.meta == nil && len(l.fileArg) > 0 && s.loader != nil {
			s.lazyInstallMeta(l)
		}
	}
	return s.Query(id, []SoundQuery{q})
}

// lazyInstallMeta 只补元数据（含 totalMS/endMS 的初值），不动 state。
func (s *SoundState) lazyInstallMeta(l *soundLayer) {
	started := time.Now()
	bytes, ok := s.loader(l.fileArg)
	if !ok {
		return
	}
	meta, ok := s.probeMeta(l.fileArg, bytes)
	if !ok {
		return
	}
	us := uint64(time.Since(started).Microseconds())
	s.counters.DecodeUS += us
	s.counters.TickDecodeUS += us
	l.meta = &meta
	if l.totalMS == 0 {
		l.totalMS = metaTotalMS(meta)
	}
	if l.endMS == 0 {
		l.endMS = l.totalMS
	}
}

// pcmBytes 取一个 WAV 资产的原始字节（带容量上限缓存）。
//
// 只缓存 WAV：OGG/ACM 的样本要真正解码（宿主职责），这里无从取样。
// 缓存按"命中名"而非脚本原始参数——探测序已把 .ogg/.wav 判定完，同一命中名
// 在同一会话内必然指向同一份字节。
func (s *SoundState) pcmBytes(name []byte) ([]byte, bool) {
	if len(name) == 0 {
		return nil, false
	}
	key := string(name)
	if raw, ok := s.pcmCache[key]; ok {
		s.pcmCacheHits++
		return raw, true
	}
	if s.loader == nil {
		return nil, false
	}
	raw, ok := s.loader(name)
	if !ok {
		return nil, false
	}
	// 单条超过上限就不缓存（仍然本次可用），避免一份巨大 BGM 把整表挤空。
	if len(raw) <= soundPCMCacheCap {
		if s.pcmCacheBytes+len(raw) > soundPCMCacheCap {
			s.pcmCache = map[string][]byte{}
			s.pcmCacheBytes = 0
		}
		s.pcmCache[key] = raw
		s.pcmCacheBytes += len(raw)
	}
	return raw, true
}

// dataSample 实现 DATALEFT/DATARIGHT 的帧采样（REA 0x44fe3c / 0x44ff58）。
//
// 官方在播放光标处 Lock 一帧，取样本绝对值后按 i16 回绕截断（-32768 仍是
// -32768）。三个已知怪癖一并保留：
//   - **DATARIGHT 的 16-bit 分支读 word[ptr+4]** —— 越过 4 字节锁区，实际是
//     **下一帧的左声道**，不是同帧右声道；
//   - DATARIGHT 的 8-bit 立体声读同帧第二采样 `ptr[1]`（锁区内）；
//   - 单声道 DATARIGHT = -1。
//
// 本包不解码：PCM WAVE 直接按字节读（这是容器直读，不是解码），OGG/ACM
// 返回 -1（DSP 解码在宿主）。8-bit 的样本域口径与官方锁区一致：读原始字节 b
// 后取 `|b-0x80|`（官方 8-bit WAVE 是无符号偏移码），不再先归一化成 i16 ——
// 归一化后的值域是 0..128，与官方缓冲字节域相同，所以这里直接返回
// abs(b-0x80)。光标越过数据末尾时官方读环缓冲的回绕字节（不可预测），
// 这里显式 -1。
func (s *SoundState) dataSample(l *soundLayer, right bool) int64 {
	if l.meta == nil || l.meta.channels < 1 || l.meta.channels > 2 ||
		(l.meta.bits != 8 && l.meta.bits != 16) {
		return -1
	}
	if l.meta.codec != AudioCodecWav || !l.hasStream {
		return -1
	}
	raw, ok := s.pcmBytes(l.resolved)
	if !ok {
		return -1
	}
	dataOff, dataLen, ok := wavChunk(raw, "data")
	if !ok || dataLen <= 0 {
		return -1
	}
	rate := float64(l.meta.sampleRate)
	if rate <= 0 {
		return -1
	}
	frame := int64(math.Floor(l.playheadMS * rate / 1000.0))
	if frame < 0 {
		return -1
	}
	ch := int64(l.meta.channels)
	if right && ch == 1 {
		return -1
	}
	sampleIndex := frame
	channelIndex := int64(0)
	bytesPer := int64(2)
	if l.meta.bits == 8 {
		bytesPer = 1
	}
	switch {
	case right && ch == 2 && l.meta.bits == 16:
		// 官方 16-bit 怪癖：读下一帧左声道（ptr+4 = 4 字节之后）。
		sampleIndex = frame + 1
	case right && ch == 2:
		// 8-bit 立体声：同帧右采样（锁区内 ptr[1]）。
		channelIndex = 1
	}
	// 帧号越过 data 末尾：官方会读环缓冲回绕字节（不可预测），显式 -1。
	if sampleIndex < 0 || (sampleIndex+1)*ch*bytesPer > int64(dataLen) {
		return -1
	}
	off := dataOff + int((sampleIndex*ch+channelIndex)*bytesPer)
	if off < dataOff || off+int(bytesPer) > dataOff+dataLen || off+int(bytesPer) > len(raw) {
		return -1
	}
	if l.meta.bits == 8 {
		// 8-bit WAVE 是无符号偏移码（0x80 = 静音）：官方取 |b-0x80|。
		b := int64(raw[off])
		if b >= 0x80 {
			return b - 0x80
		}
		return 0x80 - b
	}
	// 用 uint16 先拼位再转 int16：直接对 int16 做 <<8 在负半轴依赖
	// 有符号移位语义，读起来容易误判；位模式本身与官方锁区里的 little-endian
	// i16 完全一致。
	v := int16(uint16(raw[off]) | uint16(raw[off+1])<<8)
	return absInt16(v)
}

// absInt16 复现官方"32 位 abs 后截断回 i16"：-32768 因回绕仍是 -32768。
func absInt16(v int16) int64 {
	a := int32(v)
	if a < 0 {
		a = -a
	}
	return int64(int16(a))
}
