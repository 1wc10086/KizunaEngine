package rt

import "math"

// 一个声音"层"= 官方 layer->+0x34 的声音对象 + 名字节点。
//
// 对应参考 yu-sound/src/state.rs 的 Layer。与旧实现（扁平节点表、字段语义混用）
// 的差别是这里把官方 `+0x105/+0x107/+0x108/...` 各字段**分开**建模：
//
//   - meta（+0x105/+0x107/+0x1ba/+0x1bc/+0x1c6）来自容器头探测，卸载后**保留**，
//     所以 SOUNDEND 之后 SOUNDINFO[EXIST] 仍是 1、CHANNEL/BIT/SAMPLING 仍可查；
//   - start/restart/end 是三个**不同**的定位量，不能折叠成一个"起点"；
//   - volume_current（+0x148）与 volume_target（+0x150）是淡变的前后两端，
//     SOUNDINFO[VOLUME] 返回**当前**值而不是目标值；
//   - state（+0x108）是 0..4 的播放状态，PLAY 查询按 `{2,3,4}` 判真。
//
// 解码/混音（yu-sound 的 stream/mixer/render）不在本包范围：真实音频由 Flutter
// 播放器完成。这里只保留"应该播什么"的状态与宿主投影事件。

// PlayState 是播放状态，数值与引擎 `+0x108` 对齐。
//
// 为什么顺序与数值必须锁死：SOUNDINFO[PLAY] 的判真条件就是 `+0x108 ∈ {2,3,4}`，
// 多一个或少一个状态都会让脚本的"播放中"判断翻转。FadingOut(4) 仍算在播
// （淡出期间引擎还没停），这一点与"停止即不可听"的直觉相反。
type PlayState int

const (
	PlayStopped   PlayState = 0
	PlayLoaded    PlayState = 1
	PlayPlaying   PlayState = 2
	PlaySteady    PlayState = 3
	PlayFadingOut PlayState = 4
)

// Audible 报告该状态是否计入 SOUNDINFO[PLAY]（引擎 `+0x108 ∈ {2,3,4}`）。
func (p PlayState) Audible() bool {
	return p == PlayPlaying || p == PlaySteady || p == PlayFadingOut
}

// soundFileType 是引擎 `+0x105` 的内部文件类型（**不是**对外 CODEC）。
//
// 0.495 处理体：FILE 解析结果 5 → `+0x105=2`，6 → `+0x105=1`；解码器再写
// `+0x107`（对外 CODEC 0/1/2）。SOUNDINFO[FILETYPE] 查的是这个内部字段：
// `0=None / 1=Ogg / 2=Wav`，且 **ACM 也映射成 Wav(2)**（容器是 WAVE，
// 只是编码要转换）。把 FILETYPE 当 CODEC 用会把 ACM 报成 3 之类不存在的值。
type soundFileType int

const (
	soundFileNone soundFileType = 0
	soundFileOgg  soundFileType = 1
	soundFileWav  soundFileType = 2
)

func (f soundFileType) value() int64 { return int64(f) }

// soundFade 是一次线性淡变（引擎 FUN_00423718：单位 ms、固定点 1/1024）。
//
// 为什么保存 from/to 而不是只存 duration：PLAY/PAUSE/VOLUME 在淡变中途再来一条
// 命令时，引擎从**当前**音量重算淡变（start_play 的 state 2/3 分支），
// 没有 from/to 就无法重算到同一个终点。
type soundFade struct {
	active     bool
	startMS    int64
	durationMS int64
	from       int64
	to         int64
}

func noSoundFade() soundFade { return soundFade{} }

// soundMeta 是解码器建立的格式元数据（引擎 `+0x105/+0x107/+0x1ba/+0x1bc/+0x1c6`）。
//
// 卸载（type 0xe → `0x423940`）只释放 PCM 缓冲，**不清**这些字段；
// 因此 EXIST/CODEC/CHANNEL/BIT/SAMPLING 在卸载后仍返回旧值。
type soundMeta struct {
	fileType   soundFileType
	codec      AudioCodec
	channels   uint16
	bits       uint16
	sampleRate uint32
	// totalMS 是头部可得的 TOTALTIME；0 = 时长不可知（ACM/畸形容器）。
	// 为什么存在 meta 而不是每次都查 AudioMeta：卸载不重新探测，而
	// SOUNDINFO[TOTALTIME] 在菜单帧会被反复查询。
	totalMS int64
}

// soundLayer 是一个声音层（叶子或路径容器）。
type soundLayer struct {
	// container 对应引擎 `+0x30 = 1`：由 `SOUND[ID="BGM/" …]`（末尾 `/`、
	// 无 FILE）建出的路径容器，没有自己的解码流，但可以承载 VOLUME/E，
	// 并沿树向下继承。
	container bool
	// fileRaw 是 `SOUND[FILE=]` 的**脚本原始参数**（未归一、未探测）。
	// 只用于"同文件重发"的快速判定：SOUNDINFO[FILE] 报的是探测命中名，
	// 而脚本每帧重发的永远是原始参数，拿命中名去比会让快速路径永不命中。
	fileRaw []byte
	// fileArg 是 `SOUND[FILE=]` 经扩展名探测后命中的名字（SOUNDINFO[FILE] 的来源）。
	// 注意：不是脚本原始参数，也不是小写归一前的字节。
	fileArg []byte
	// resolved 是探测命中的候选名（与 fileArg 相同；分开保留是为了让
	// "解析命中/未命中"与"对外文件名"语义解耦，诊断用）。
	resolved []byte
	// probeOpus 记录 fileArg 是由哪一档候选表解析出来的（0.495 旧序 vs
	// 0.500/0.555 商业族序）。同文件快速路径只有在产生命中名的表仍是当前表
	// 时才可复用：切表后同一脚本 FILE 可能指向另一个文件（`.ogg` ↔ `.wav`），
	// 继续复用等于用旧字节播新解析结果。
	probeOpus bool
	// meta 在卸载后保留（见类型注释）。
	meta *soundMeta
	// enabled 对应 E（`+0x106`）：0 = 节点不参与混音但仍在表中。
	enabled bool
	state   PlayState
	paused  bool
	// loopSetting 对应 `+0x10c`；0 = 无限，N = 第 N 次 END 边界停止。
	loopSetting int64
	loopCount   int64
	// fadeMS 是最近一次 FADE 参数（不是淡变进度，进度在 fade 里）。
	fadeMS    int64
	startMS   int64
	restartMS int64
	endMS     int64
	pan       int64
	pitch     int64
	// volumeCurrent 是 `+0x148`（淡变中的**当前**音量），SOUNDINFO[VOLUME] 读它。
	volumeCurrent int64
	// volumeTarget 是 `+0x150`（淡变目标）。
	volumeTarget int64
	// hasStream 表示"有可播放的数据对象"（官方 stream Option 的等价物）。
	// 本包不解码，因此它只表示"装载成功、字节曾在手"；SOUNDEND 会清掉它，
	// 但 meta 保留。
	hasStream bool
	// positionMS 是播放头整数投影（TIME）。
	positionMS int64
	// playheadMS 是块间连续的浮点播放头：每个 tick 从整数毫秒重开会丢相位。
	playheadMS float64
	totalMS    int64
	fade       soundFade
	// delayMS 是负 START/RESTART 的延迟剩余（ms）。引擎侧是 64 位字节累加器
	// `+0x190/+0x194`，换算回 ms 只差一个 block 对齐的亚毫秒截断；用浮点存储
	// 可以避免 tick 之间反复取整累积误差。
	delayMS float64
	// channel 是给宿主的事件通道号（Flutter 按 channel 定位同一个 voice）。
	// 内核语义里没有这个字段，它只用于把"该节点"的 volume/stop 事件路由到
	// 正确的播放器实例。初值取 channelNone（0xFFFFFFFF）而不是 0：Flutter 把
	// 0 当成一个**真实通道**，未分配的层若发 channel=0 的 stop/volume 会误伤
	// 别的声音；channelNone 才会让它按 kind 落到兜底槽。
	channel uint32
	// completionNotedFor 是"宿主回报未改变状态"的诊断去重键（按回报文件名）。
	// 无限循环 BGM 每放完一遍宿主都会回报 EOF，不去重会每遍刷一条诊断。
	completionNotedFor string
}

// newSoundLayer 建一个叶子节点，默认值按官方停止态的字段初值：
// PAN/PITCH=256、音量=256（引擎停止时把音量字段重置为 0x100）。
func newSoundLayer() *soundLayer {
	return &soundLayer{
		enabled:       true,
		state:         PlayStopped,
		pan:           256,
		pitch:         256,
		volumeCurrent: 256,
		volumeTarget:  256,
		channel:       channelNone,
	}
}

// newContainerSoundLayer 是路径容器节点（引擎在建路径时给中间段分配的
// `+0x30 = 1` 节点，自带一个空的声音对象）。
func newContainerSoundLayer() *soundLayer {
	l := newSoundLayer()
	l.container = true
	return l
}

// setSoundPosition 写播放头。定位是懒的（解码在宿主），这里只记账。
// 返回 true 表示位置确实变了（供 seeks 计数）。
func setSoundPosition(l *soundLayer, ms int64) bool {
	changed := l.positionMS != ms
	l.positionMS = ms
	l.playheadMS = float64(ms)
	return changed
}

// audibleVolume 是当前可听音量（0..256）：E=0 时强制 0（引擎 `+0x106` × `+0x148`）。
func (l *soundLayer) audibleVolume() int64 {
	if !l.enabled {
		return 0
	}
	return clampInt64(l.volumeCurrent, 0, 256)
}

// releaseSoundLayer 是 type 0xe（`0x4253b8`）的释放语义：**只**在 state != 0
// 时动作，清文件名、停播、释放解码流、清 START/RESTART、state=0；
// 元数据/TOTALTIME/播放位置/PAN/PITCH/LOOP/LOOPCOUNT/E/VOLUME 全部保留
// （SOUNDINFO[EXIST] 仍为 1，TIME 保留最后位置）。
//
// 为什么必须保留：脚本常在 SOUNDEND 之后继续查 EXIST/FILE/TOTALTIME 做
// "播完了吗"的判断；删节点或清元数据会让这些查询突然变成 0。
func releaseSoundLayer(l *soundLayer) {
	if l.state == PlayStopped {
		return
	}
	l.fileRaw = nil
	l.fileArg = nil
	l.resolved = nil
	l.hasStream = false
	l.startMS = 0
	l.restartMS = 0
	l.fade = noSoundFade()
	l.state = PlayStopped
}

// resetSoundForLoad 是引擎 type 1（`0x424614`）装载前的重置。
//
// E(`+0x106`)/VOLUME(`+0x148`)/LOOP(`+0x10c`)/LOOPCOUNT(`+0x110`) **不**在此处
// 重置 —— 换文件不应改变音量/循环设置；PAN/PITCH 回 256、START/RESTART/END/
// 位置清零。
func resetSoundForLoad(l *soundLayer) {
	l.pan = 256
	l.pitch = 256
	l.startMS = 0
	l.restartMS = 0
	l.endMS = 0
	setSoundPosition(l, 0)
	l.delayMS = 0
	l.fade = noSoundFade()
}

// startSoundPlay 是引擎 type 2（`0x424950`）的起播分支组合。
func startSoundPlay(l *soundLayer, fadeMS int64) {
	if !l.hasStream {
		// 有 ID 无 FILE：保持 Stopped；引擎 type 2 在 `*pcVar2==0` 时返回 1。
		return
	}
	switch l.state {
	case PlayStopped, PlayLoaded:
		// state 0 分支：`if (END <= START) START = 0;` 然后 seek 到 START。
		// `endMS <= 0`（总长不可知）时不做这条改写：官方世界里 END 恒等于
		// 已知的 TOTALTIME，而适配器路径可能只有文件名没有时长，照抄会把
		// 合法的 START 抹成 0。
		if l.endMS > 0 && l.endMS <= l.startMS {
			l.startMS = 0
		}
		// 负 START 的延迟排程（REA `0x423f9c/0x424424`）：|ms| 进字节累加器、
		// 数据从字节 0 开始填充 ⇒ 起始位置钉在 0，用静音区间兑现延迟。
		// 延迟期间 TIME 冻结在 0、PLAY 保持 1。
		if l.startMS < 0 {
			l.delayMS = float64(-l.startMS)
		} else {
			l.delayMS = 0
		}
		pos := l.startMS
		if pos < 0 {
			pos = 0
		}
		if pos > l.totalMS {
			pos = l.totalMS
		}
		setSoundPosition(l, pos)
		// type 2 不写 `+0x110`（LOOPCOUNT 只由循环边界 0x464960 清零）。
		l.state = PlayPlaying
		if fadeMS > 0 {
			l.volumeCurrent = 0
			l.fade = soundFade{active: true, startMS: 0, durationMS: fadeMS, from: 0, to: l.volumeTarget}
		} else {
			l.volumeCurrent = l.volumeTarget
			l.fade = noSoundFade()
		}
	case PlayPlaying, PlaySteady:
		// state 2/3 分支：从**当前**音量向目标重算淡变。
		if fadeMS > 0 {
			l.fade = soundFade{active: true, startMS: 0, durationMS: fadeMS, from: l.volumeCurrent, to: l.volumeTarget}
		} else {
			l.volumeCurrent = l.volumeTarget
		}
	case PlayFadingOut:
		// state 4 分支：交换淡变当前/目标后立即停止（`0x424950`）。
		l.fade = noSoundFade()
		l.state = PlayStopped
	}
}

// stopSoundPlay 是引擎 type 2 的停止分支。
func stopSoundPlay(l *soundLayer, fadeMS int64) {
	if !l.state.Audible() {
		return
	}
	if fadeMS > 0 {
		l.state = PlayFadingOut
		l.fade = soundFade{active: true, startMS: 0, durationMS: fadeMS, from: l.volumeCurrent, to: 0}
		return
	}
	l.state = PlayStopped
	l.fade = noSoundFade()
	l.delayMS = 0
	// 引擎淡出完成后把音量字段重置为 0x100（FUN_00423718）。
	l.volumeCurrent = 256
	l.volumeTarget = 256
}

// soundAdvanceResult 描述一次推进对宿主可观察状态的改动。
//
// 内核状态机本身不产事件；Go 侧必须把"音量变了/停了"投影成 AudioEvent 交给
// Flutter（真实播放是宿主的职责）。返回这几个标志位，让投影只在该动的时候动。
type soundAdvanceResult struct {
	volumeChanged bool
	stopped       bool
	seeked        bool
	// replayed 表示"内核必须让宿主重新开一遍"：宿主无法自行演对的循环
	// （RESTART/END 与文件边界不一致）在每次回绕时都要 stop + start 强制重开。
	replayed bool
}

// advanceSoundLayer 按毫秒推进一个层（与 Rust advance_layer 逐分支同式）。
//
// 顺序固定：先进淡变，再消费负 START/RESTART 延迟，最后推进播放头并检查
// END 边界。三条分支都依赖同一套 div_round/PITCH 公式，改任何一处都会让
// TIME/LOOPCOUNT 与官方出现偏差。
func advanceSoundLayer(l *soundLayer, deltaMS float64) soundAdvanceResult {
	var out soundAdvanceResult
	if !l.state.Audible() || l.paused {
		return out
	}
	// 淡变（引擎 FUN_00423718：线性、单位 ms、固定点 1/1024）。
	if l.fade.active {
		l.fade.startMS += int64(math.Round(deltaMS))
		if l.fade.startMS >= l.fade.durationMS {
			l.volumeCurrent = l.fade.to
			l.fade.active = false
			out.volumeChanged = true
			switch l.state {
			case PlayPlaying:
				l.state = PlaySteady
			case PlayFadingOut:
				// 淡出完成 = 真正停止：音量字段回 256（与立即停止同型）。
				l.state = PlayStopped
				l.volumeCurrent = 256
				l.volumeTarget = 256
				l.fade = noSoundFade()
				l.delayMS = 0
				out.stopped = true
				return out
			}
		} else {
			num := (l.fade.to - l.fade.from) * l.fade.startMS
			den := l.fade.durationMS
			if den <= 0 {
				den = 1
			}
			newVolume := l.fade.from + divRound(num, den)
			// 只在整数音量真的变了才置位：淡变每 tick 都重算，但音量是
			// 0..256 的整数；按"重算过"发事件会在一次 3 秒淡变里重复产生
			// 大量同一增益的宿主事件，按值变化发则事件数 = 音量台阶数。
			if newVolume != l.volumeCurrent {
				l.volumeCurrent = newVolume
				out.volumeChanged = true
			}
		}
	}

	// 延迟窗口（`+0x190/+0x194` 消费）：只烧掉时间，位置/TIME 冻结。
	if l.delayMS > 0 {
		take := deltaMS
		if take > l.delayMS {
			take = l.delayMS
		}
		l.delayMS -= take
		return out
	}
	// 引擎 SetFrequency：base*(pitch+256)/512（0→0.5x, 256→1x, 512→1.5x）。
	speed := clampInt64(l.pitch, 0, 512)
	advance := deltaMS * float64(speed+256) / 512.0
	l.playheadMS += advance
	l.positionMS = int64(math.Round(l.playheadMS))

	// END 边界：每个音频块检查一次（与引擎的回调检查同频）。
	//
	// `endMS <= 0` 视为"总长不可知 ⇒ 无边界"：官方世界里 END 初值等于
	// TOTALTIME（解码器已给出精确总长），不存在 END=0 且 state 可听 的层；
	// 本移植的解码在宿主侧，适配器路径可能拿到"只知道文件名、不知道时长"
	// 的层。此时若照抄 `position >= END` 会在第一个 tick 就判定过一次边界，
	// 表现为 16ms 后声音立刻重播/停止 —— 必须显式关掉边界检查。
	// END 边界只在已知总长时成立（endMS == totalMS）：totalMS 不可知时 endMS
	// 被清成 0，此时无边界可判（见 advanceSoundLayer 的适配器注记）。
	if l.endMS > 0 && l.positionMS >= l.endMS {
		next := l.loopCount + 1
		// 引擎是 `count+1 == LOOP`，不是 `>=`（REA 0x464960）。
		if l.loopSetting != 0 && next == l.loopSetting {
			l.loopSetting = 0
			l.loopCount = 0
			if setSoundPosition(l, 0) {
				out.seeked = true
			}
			// 0x464960 在这条分支调用 FUN_00423940：释放缓冲并清 START/RESTART。
			l.startMS = 0
			l.restartMS = 0
			l.delayMS = 0
			l.state = PlayStopped
			out.stopped = true
			return out
		}
		l.loopCount = next
		// 负 RESTART 的延迟与 PLAY 起点同型（`0x424424` 累加器分支）：
		// 数据从字节 0 重灌，延迟以静音区间兑现。
		if l.restartMS < 0 {
			l.delayMS = float64(-l.restartMS)
			if setSoundPosition(l, 0) {
				out.seeked = true
			}
		} else {
			l.delayMS = 0
			if setSoundPosition(l, l.restartMS) {
				out.seeked = true
			}
		}
		// 宿主能否自己把这一遍演对：RESTART=0 且 END=TOTALTIME 时，宿主的
		// 原生循环（loop=true）每次回绕都等于"文件尾→从头"，与内核回绕等价；
		// 有限次数（LOOP=N）也交给宿主循环，由内存在第 N 次边界发 stop。
		// 其余组合（自定义 END / 非零 RESTART）宿主做不到，必须由内核在每次
		// 边界 stop+start 强制重开（宿主侧 loop=false）。
		out.replayed = !l.hostSelfLoop()
	}
	return out
}

// hostSelfLoop reports whether the device should loop at file EOF. The VM
// still decides when a finite loop ends and handles custom restart offsets.
func (l *soundLayer) hostSelfLoop() bool {
	// An unknown duration cannot be policed by the VM. Only a script-declared
	// infinite loop may loop in the host in that case; otherwise a one-shot SE
	// must end at the decoder, not repeat forever because 0 == 0.
	if l.totalMS <= 0 && l.endMS <= 0 {
		return l.restartMS == 0 && l.loopSetting == 0
	}
	// One-shots never need decoder looping. A late engine tick must not allow
	// the decoder to start an unwanted second copy before the stop arrives.
	return l.loopSetting != 1 && l.restartMS == 0 && l.endMS == l.totalMS
}

// divRound 是 Rust div_round 的整数四舍五入（远离零取整）。
// 淡变插值逐点用它，换成 Go 的浮点除法会在中点附近差 1 个音量单位。
func divRound(num, den int64) int64 {
	if den == 0 {
		return 0
	}
	if num >= 0 {
		return (num + den/2) / den
	}
	return -((-num + den/2) / den)
}

// normalizeSoundStart 是 START/RESTART 的引擎边界（REA `0x4251d8/0x425238`）：
// 负值保留（延迟播放）；`>= total` 写 0；否则原值。
//
// 为什么 >=total 归零而不是夹到 total：引擎的原意是"越界起点视为从头"，
// 夹到 total 会让声音立即越过 END 边界并立刻触发循环，与官方不同。
func normalizeSoundStart(value, totalMS int64) int64 {
	if value < 0 {
		return value
	}
	if value >= totalMS {
		return 0
	}
	return value
}
