package rt

import "kizuna/enginego/brand/yuris/diag"

// 声音域与 Vm 的接线适配（方法定义在 sound*.go 里，不改 vm.go/handlers）。
//
// 为什么需要这层：Vm 持有 SoundState，但资产读取（vfs.DataSource）只在 Vm 上
// 有，而 SoundState 刻意不反向依赖 VFS。既有 handler（handlers_extra.go）在
// SOUND 时刻**不传 loader**（它只在 SOUNDINFO 的 queryField 里临时给一个），
// 这让忠实路径（"缺文件则整条命令不应用"）无法通过 handler 触发。解决方案是：
//
//  1. 由会话在 Boot 后调 Vm.SetSoundLoaderFromAssets()，把 Vm 的资产读取能力
//     注入声音域；
//  2. handler 的旧路径（ApplySound/soundCommand）继续可用；装载器接线后，
//     同一条命令走的也是官方候选探测，不再是"未验证文件名"的折中。
//
// 方法定义在本包内就够了 —— 不需要修改 handlers/vm 的现有代码。

// SetSoundLoader 把资产装载器注入声音域（会话在 Boot 后调用）。
//
// 传 nil 清除注入。装载器接上之后，`SOUND[FILE=]` 的候选探测（无扩展名 →
// `.ogg` → `.wav`）、缺文件诊断与 SOUNDINFO 的元数据查询都走官方语义。
func (v *Vm) SetSoundLoader(fn SoundLoaderFunc) {
	if v == nil || v.sound == nil {
		return
	}
	v.sound.SetLoader(fn)
}

// SetSoundLoaderFromAssets 用 Vm 自身的资产源构造装载器。
//
// 这是给会话的最短接线：`openAssetBytes` 已经按工程 codec 做归一键查找，
// 这里只把它包成函数值。为何不直接在 NewSoundState 里注入：Boot 时 vm.sound
// 先于会话注入的资产源就绪，且测试需要无资产源的空状态机。
func (v *Vm) SetSoundLoaderFromAssets() {
	if v == nil || v.sound == nil {
		return
	}
	v.sound.SetLoader(func(name []byte) ([]byte, bool) { return v.openAssetBytes(name) })
	// 候选扩展名表与装载器同一次接线：参考实现在构造 SoundState 后立刻按
	// `SemanticProfile::is_v555_family()` 设 `set_probe_opus`，本移植同样只在
	// 这里看 yscm 版本（声音域本身不依赖表）。0.500/0.555 商业族是
	// `.wav → .ogg → .opus`；0.495 及更早维持 `.ogg → .wav`。
	v.sound.SetProbeOpus(v.usesOpusSoundCandidates())
}

// usesOpusSoundCandidates reports whether the project belongs to the
// 0.500/0.555 commercial family whose extension table appends `.opus`.
//
// Evidence (reference DIV-SND-006): the 0.500 exe tables are
// `.bmp … | .wav .ogg .opus` and `.png … | .ogg .wav .opus`, and the gate is
// `is_v555_family_version(version)` = `(500..=555).contains(&version)`. Go
// already has the same interval helper for the commercial runtime; reuse it
// rather than introducing a second version comparison.
func (v *Vm) usesOpusSoundCandidates() bool {
	if v == nil || v.tables.Boot.Yscm.Version == 0 {
		return false
	}
	return isCommercial5xx(v.tables.Boot.Yscm.Version)
}

// SetSoundProbeOpus 显式覆盖候选扩展名表（测试/宿主配置用）。
//
// 正常启动路径由 SetSoundLoaderFromAssets 按 yscm 版本自动设置；本入口只为
// 「同一份表在不同 yscm 版本下」的合成测试提供确定性，不改变默认行为。
func (v *Vm) SetSoundProbeOpus(on bool) {
	if v == nil || v.sound == nil {
		return
	}
	v.sound.SetProbeOpus(on)
}

// Sound 返回声音域状态机（宿主/测试读取快照、诊断与统计）。
func (v *Vm) Sound() *SoundState {
	if v == nil {
		return nil
	}
	return v.sound
}

// AdvanceSound advances sound to the same absolute timestamp as the VM frame.
// Tick and TickAt call it before script execution. A separate device clock can
// be injected via AdvanceSoundSamples when a host owns sample-exact playback.
func (v *Vm) AdvanceSound(nowMS uint32) {
	if v == nil || v.sound == nil {
		return
	}
	v.sound.Advance(nowMS)
	v.drainSoundEvents()
}

// AdvanceSoundSamples 按宿主实际渲染的输出帧数推进（设备回调驱动）。
func (v *Vm) AdvanceSoundSamples(frames int, outRate uint32) {
	if v == nil || v.sound == nil {
		return
	}
	v.sound.AdvanceSamples(frames, outRate)
	v.drainSoundEvents()
}

// AdvanceSoundMS 按毫秒差值推进（离线回放/单测）。
func (v *Vm) AdvanceSoundMS(deltaMS uint32) {
	if v == nil || v.sound == nil {
		return
	}
	v.sound.AdvanceMS(deltaMS)
	v.drainSoundEvents()
}

// SetSoundExternalClock 切换外部时钟（设备回调驱动位置）。
func (v *Vm) SetSoundExternalClock(on bool) {
	if v == nil || v.sound == nil {
		return
	}
	v.sound.SetExternalClock(on)
}

// SetSoundAdvancePaused 挂起/恢复声音推进（宿主失焦、切后台、窗口最小化）。
//
// 语义见 SoundState.SetAdvancePaused：暂停期间丢弃真实时间，恢复后增量从 0
// 起算。与参考 `Engine::suspend` 同义；设备是否继续出声由宿主决定。
func (v *Vm) SetSoundAdvancePaused(paused bool) {
	if v == nil || v.sound == nil {
		return
	}
	v.sound.SetAdvancePaused(paused)
}

// NotifySoundCompleted 处理宿主回报"某通道已经不响了"。
//
// 返回 true 表示内核认定该层已到终态并把它停了；false 表示回报被忽略
// （内核仍需继续循环，或通道号不对应任何在播层）。
func (v *Vm) NotifySoundCompleted(file string, voice bool, channel uint32) bool {
	if v == nil || v.sound == nil {
		return false
	}
	ok := v.sound.NotifyCompleted(file, voice, channel)
	v.drainSoundEvents()
	return ok
}

// drainSoundEvents 把声音域刚产生的宿主事件搬进 Vm 的事件队列。
//
// 为什么在 Vm 里搬而不是让 SoundState 直接写 audioEvents：Vm 的 audioEvents
// 是会话 drain 的唯一出口（session.go Audio()），声音域不该知道它的存在；
// 这里做一次投影，与既有 `applySoundCommand` 的搬运口径一致。
func (v *Vm) drainSoundEvents() {
	if v.sound == nil {
		return
	}
	for _, ev := range v.sound.TakeEvents() {
		v.audioEvents = append(v.audioEvents, ev)
	}
}

// TakeSoundDiagnostics 取走声音域诊断（会话在帧末与 Vm 诊断一起消费）。
//
// 为什么单独一个入口：声音域诊断挂在 SoundState 自己的环上（与 Vm 的
// diags 分离），会话若只取 Vm.TakeDiags() 会静默丢掉 snd.* 诊断。
func (v *Vm) TakeSoundDiagnostics() []diag.Diag {
	if v == nil || v.sound == nil {
		return nil
	}
	return v.sound.TakeDiags()
}

// ApplySoundCommand 是给新调用方（会话/测试）的忠实入口。
func (v *Vm) ApplySoundCommand(cmd SoundCommand) bool {
	if v == nil || v.sound == nil {
		return false
	}
	ok := v.sound.ApplySoundCommand(cmd)
	v.drainSoundEvents()
	return ok
}

// ApplySoundendCommand 是 SOUNDEND 的忠实入口（返回目标层是否存在）。
func (v *Vm) ApplySoundendCommand(id []byte) bool {
	if v == nil || v.sound == nil {
		return false
	}
	ok := v.sound.ApplySoundend(id)
	v.drainSoundEvents()
	return ok
}

// MergeSoundDiags 把声音域诊断并入 Vm 的诊断环，返回并入的条数。
//
// 为什么需要显式调用：会话的 pump 只取 `vm.TakeDiags()`（vm.go 不在本次改动
// 范围，不能改它的实现），而 snd.* 诊断挂在 SoundState 自己的环上。宿主/会话
// 在取诊断前调一次本方法，snd.* 就能与其他域诊断一起进入日志与录制。
// 不调用时诊断不会丢，只是留在 SoundState 里（可用 TakeSoundDiagnostics 取走）。
func (v *Vm) MergeSoundDiags() int {
	if v == nil || v.sound == nil {
		return 0
	}
	ds := v.sound.TakeDiags()
	v.diags = append(v.diags, ds...)
	return len(ds)
}

// QuerySoundInfo 是 SOUNDINFO 的多字段入口（返回最后写入的值）。
func (v *Vm) QuerySoundInfo(id []byte, fields []SoundQuery) Value {
	if v == nil || v.sound == nil {
		return IntValue(0)
	}
	return v.sound.Query(id, fields)
}
