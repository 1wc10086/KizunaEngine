// Package sound 是 xsystem35 音频控制层的 Go 移植。
//
// 对应上游 src/ 下的 music.c、music_pcm.h/pcm.sdlmixer.c、music_midi.h/
// music_midi.c、midi.c/midi.portmidi.c、midifile.c、music_cdrom.c、
// mixer.sdl2mixer.c 与 audio_meta.c。
//
// 设计边界（PORTING.md 的第 3 类改动）：
//   - 不真正播放音频，也不做设备混音。Manager 维护与上游一致的通道状态机
//     （MIDI 一台、PCM slot 0–128），把播放/停止/淡出/音量变化记录成
//     Event 队列；session 把 Event 转成 core.AudioEvent 交给 Flutter。
//   - PCM 数据解码后物化成 WAV（MIDI 物化成 .mid）写到 cacheDir/audio，
//     Event.Path 是绝对路径。声音数据由 Init 的 load 回调从 ALD 读出。
//   - 时间由宿主注入：Tick(ms) 推进 m.nowMS；等待（WavWaitEnd/WavWaitTime）
//     不阻塞，用 Pending() 查询。
//
// 与其它文件的边界：
//   - pcm.go   WAV/AIFF 解析、WAV 输出、WAI；
//   - midi.go  MIDI 音序器与 flag/variable；
//   - midifile.go SMF 解析；
//   - pms.go   FM 合成兜底；
//   - events.go 宿主事件类型与通道编号。
//
// 跳过的上游函数（按 PORTING.md 的要求列出）：
//   - mixer.sdl2mixer.c 的真实设备/混音函数（mixer_init、Mix_*）：由宿主
//     播放器替代，本层只保留通道状态；
//   - pcm.sdlmixer.c 的 muspcm_pause/muspcm_unpause：上游命令层没有调用者，
//     接口也没有对应命令；
package sound

import (
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"

	"kizuna/enginego/brand/xsystem35/engine"
	"kizuna/enginego/core"
)

// ALD 资源类型。数值与上游 ald_manager.h 的 DRIFILETYPE 一致，
// 也是 Init 的 load 回调收到的 kind。
const (
	ResScenario = 0 // DRIFILE_SCO
	ResCG       = 1 // DRIFILE_CG
	ResWave     = 2 // DRIFILE_WAVE
	ResMIDI     = 3 // DRIFILE_MIDI
	ResData     = 4 // DRIFILE_DATA
	ResRSC      = 5 // DRIFILE_RSC
	ResBGM      = 6 // DRIFILE_BGM
)

// 混音设备号（music.h 的 enum MixDevice）。
const (
	MixMaster = 0
	MixCD     = 1
	MixMIDI   = 2
	MixPCM    = 3
)

// PCM slot 数：0 是 S 命令用；1–128 是 wavXXX 用（上游 PCM_SLOTS）。
const pcmSlots = 128 + 1

// volume valancer 的固定通道（music.h）。
const (
	bgmVolValCh = 0 // BGM 固定映射到 0
	seVolValCh  = 1 // 没有 VolumeValancer 时的音效通道
)

// maxVolValCh 是 volume valancer 支持的最大通道数（volume.c 的 MAXVOLCH）。
const maxVolValCh = 16

// Manager 实现 engine.MusicEngine：它是音乐/音效的通道状态机。
type Manager struct {
	audioDir string
	// load 从 ALD 读资源：kind 是 Res*，no 是 0 基条目号。
	load func(kind int, no int) []byte

	// nowMS 是注入时钟（毫秒），只由 Tick 前进。
	nowMS int64

	events []Event
	serial uint32

	// pcmValid/midiValid 对应上游 prv.pcm_valid/prv.midi_valid。
	// 事件模型下宿主总能播放，二者在 Init 成功后为 true。
	pcmValid  bool
	midiValid bool

	// 游戏内音量设置（music_private.h 的 vol_*）。volMaster 目前不参与增益，
	// 与上游一样只保存。
	volMaster int
	volPCM    int
	volMIDI   int
	volCD     int

	// volVal 是各 valancer 通道的音量（0–100），volPCMSub 是每个 slot
	// 使用的 valancer 通道（music_private.h 的 vol_pcm_sub）。
	volVal    [maxVolValCh]int
	volPCMSub [pcmSlots]int

	slots [pcmSlots]pcmSlot

	midi             midiPlayer
	midiCurrentTrack int
	// midiVolume 是游戏请求的 MIDI 音量（midi.sdlmixer.c 的 current_vol）。
	midiVolume int
	midiFade   fadeState

	// wai 是 .wai 的通道映射；nil 表示没有（上游 wai_loaded() == false）。
	wai *WAITable
	bgi map[int]bgmInfo
	bgm bgmPlayback
	bgmKind, bgmBase int

	wait waitState
}

// pcmSlot 对应上游 pcm.sdlmixer.c 的 slots[] 一项，外加事件模型需要的
// 播放时钟与淡出状态。
type pcmSlot struct {
	sound *PCMData
	path  string
	// volume 是游戏设置的通道音量 0–100（mixer 的 channel volume）。
	volume  int
	playing bool
	// startMS 是起播时刻；endMS 是等待语义的结束时刻：
	// 无限循环时是一遍结束，有限循环时是全部遍数结束。
	startMS int64
	endMS   int64
	// playsLeft 是剩余遍数，-1 表示无限。
	playsLeft int
	fade      fadeState
}

// fadeState 是一个通道的淡入淡出状态。
//
// 上游把这些交给 SDL_mixer 的 Mix_FadeOutChannel/Mix_FadeOutMusic；事件模型
// 里由状态机推进，EventFade 把"从当前音量到目标音量、历时多久"告诉宿主。
type fadeState struct {
	active     bool
	startMS    int64
	durationMS int
	fromVol    int
	toVol      int
	stop       bool
}

// waitKind 是等待的种类。
type waitKind uint8

const (
	waitNone waitKind = iota
	// waitEnd 对应 WavWaitEnd：等通道播放结束（无限循环只等一遍）。
	waitEnd
	// waitTime 对应 WavWaitTime：命令发出时正在播放则等满指定时间。
	waitTime
)

// waitState 是一次非阻塞等待。
type waitState struct {
	kind    waitKind
	channel int
	untilMS int64
}

// 编译期确认 Manager 实现了 engine.MusicEngine。
var _ engine.MusicEngine = (*Manager)(nil)

// NewManager 建立未初始化的音频管理器；Init 会按上游 mus_init 重置全部状态。
func NewManager() *Manager { return &Manager{} }

// Init 对应 mus_init：建立通道表、valancer 初值并准备缓存目录。
//
// load 收到的 no 是 0 基 ALD 条目号（上游的 ald_getdata(type, no-1)）。
func (m *Manager) Init(cacheDir string, load func(kind int, no int) []byte) error {
	*m = Manager{
		load:       load,
		pcmValid:   true,
		midiValid:  true,
		volMaster:  100,
		volPCM:     100,
		volMIDI:    100,
		volCD:      100,
		midiVolume: 100,
		bgmKind: ResBGM,
	}
	for i := range m.volVal {
		m.volVal[i] = 100
	}
	for i := range m.slots {
		m.slots[i].volume = 100
	}
	if cacheDir != "" {
		dir := filepath.Join(cacheDir, "audio")
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			m.pcmValid = false
			m.midiValid = false
			return fmt.Errorf("xsystem35 sound: create audio cache: %w", err)
		}
		m.audioDir = dir
	}
	return nil
}

// Exit 对应 mus_exit：停止一切并释放通道。
func (m *Manager) Exit() {
	m.Reset()
	m.midi.path = ""
	m.wait = waitState{}
}

// Reset 对应 mus_reset：停止 MIDI，卸载全部 PCM slot。
func (m *Manager) Reset() {
	m.MidiStop()
	m.BGMStop(0, 0)
	for i := range m.slots {
		m.unloadSlot(i)
	}
	m.wait = waitState{}
}

// Tick 推进注入时钟并处理到期的状态变化。
//
// ms 是时间增量（不是绝对时刻）：session 每帧传入与上一帧的差值即可。
// 负数按 0 处理，保证时钟单调。
func (m *Manager) Tick(ms int64) {
	if ms < 0 {
		ms = 0
	}
	m.nowMS += ms
	m.tickMIDI()
	if m.bgm.endMS > 0 && m.nowMS >= m.bgm.endMS {
		m.BGMStop(0, 0)
	}
	for i := range m.slots {
		m.tickSlot(i)
	}
	m.tickWait()
}

// NowMS 返回当前注入时钟（毫秒）。
func (m *Manager) NowMS() int64 { return m.nowMS }

// Pending 报告是否还有未完成的等待（WavWaitEnd/WavWaitTime）。
//
// VM 在等待期间让出；宿主再次 Advance 时调用 Tick 推进，然后重新查询。
func (m *Manager) Pending() bool {
	if m.wait.kind == waitNone {
		return false
	}
	if !m.waitActive() {
		m.wait = waitState{}
		return false
	}
	return true
}

// DrainEvents 转换为现有宿主协议。停止音效与停止语音的编号和播放顺序不同。
func (m *Manager) DrainEvents() []engine.MusicEvent {
	out := make([]engine.MusicEvent, 0, len(m.events))
	for _, ev := range m.events {
		bgm := ev.Channel == ChannelMIDI || ev.Channel == ChannelPCMBase || ev.Channel == ChannelBGM
		event := engine.MusicEvent{
			Channel: uint32(ev.Channel), Path: ev.Path, Volume: ev.Volume,
			Loop: ev.Loop, Serial: ev.Serial,
			LoopStartMS: ev.LoopStartMS, LoopEndMS: ev.LoopEndMS,
		}
		switch ev.Kind {
		case EventPlay:
			if !bgm {
				event.Kind = 1
			}
			event.FadeMS = uint32(ev.FadeMS)
		case EventStop:
			event.Kind = 3
			if !bgm {
				event.Kind = 5
			}
		case EventFade:
			// 宿主淡出以 60 Hz 帧数表示，面向背景音乐通道。
			if !ev.Stop || !bgm || ev.FadeMS <= 0 {
				continue
			}
			event.Kind = 8
			event.Frames = uint32((int64(ev.FadeMS)*60 + 999) / 1000)
		case EventVolume:
			event.Kind = 7
		case EventPause:
			event.Kind = 10
		case EventResume:
			event.Kind = 11
		}
		out = append(out, event)
	}
	m.events = nil
	return out
}

// emit 追加一条事件并分配序号。
func (m *Manager) emit(ev Event) {
	m.serial++
	ev.Serial = m.serial
	m.events = append(m.events, ev)
}

// LoadWAI 注入 .wai 数据（可选）。
//
// WAI 是游戏目录里的独立文件而不是 ALD 资源，Init 的回调拿不到；session
// 读到文件后调用这里。没有 WAI 时与上游一致：PCM 通道归到 seVolValCh。
func (m *Manager) LoadWAI(data []byte) bool {
	w := ParseWAI(data)
	if w == nil {
		return false
	}
	m.wai = w
	return true
}

// ---- MIDI ----

// MidiStart 对应 mus_midi_start：no 是 1 基文件号，loop 为 0 表示无限。
//
// 与上游一致：同一首曲子正在播放时直接返回 true，不重新开始。
func (m *Manager) MidiStart(no, loop int) bool {
	if !m.midiValid {
		return false
	}
	if no <= 0 {
		return false
	}
	if m.midiCurrentTrack == no {
		return true
	}
	if m.load == nil {
		return false
	}
	data := m.load(ResMIDI, no-1)
	if len(data) == 0 {
		return false
	}
	info := MfReadMidifile(data)
	if info == nil {
		core.Logf("xsystem35: sound: invalid MIDI file %d", no)
		return false
	}
	path := m.materializeMIDI(no, data)
	m.midi.stop()
	m.midiFade = fadeState{}
	m.midi.start(info, loop, m.nowMS)
	m.midi.path = path
	m.midiCurrentTrack = no
	m.emit(Event{
		Kind:    EventPlay,
		Channel: ChannelMIDI,
		Path:    path,
		Volume:  m.midiGainFor(m.midiVolume),
		Loop:    loop != 1,
	})
	return true
}

// MidiStop 对应 mus_midi_stop。
func (m *Manager) MidiStop() {
	if !m.midiValid {
		return
	}
	wasPlaying := m.midi.playing
	path := m.midi.path
	m.midi.stop()
	m.midiCurrentTrack = 0
	m.midiFade = fadeState{}
	if wasPlaying {
		m.emit(Event{Kind: EventStop, Channel: ChannelMIDI, Path: path})
	}
}

// MidiPause 对应 mus_midi_pause。
func (m *Manager) MidiPause() {
	if !m.midiValid {
		return
	}
	if m.midi.pause(m.nowMS) {
		m.emit(Event{Kind: EventPause, Channel: ChannelMIDI, Path: m.midi.path})
	}
}

// MidiUnpause 对应 mus_midi_unpause。
func (m *Manager) MidiUnpause() {
	if !m.midiValid {
		return
	}
	if m.midi.unpause(m.nowMS) {
		m.emit(Event{Kind: EventResume, Channel: ChannelMIDI, Path: m.midi.path})
	}
}

// MidiGetPlayPosition 对应 mus_midi_get_playposition。
//
// Current 是当前曲号（上游 midiplaystate.play_no），Time 是已播放毫秒
// （loc_ms），Total 是一遍曲子的名义长度。没有播放时全部为 0，并像上游
// 一样清除当前曲号。
func (m *Manager) MidiGetPlayPosition(state *engine.MidiPlayState) {
	if state == nil {
		return
	}
	var out engine.MidiPlayState
	if m.midiValid && m.midiCurrentTrack != 0 {
		if m.midi.playing {
			out.Current = m.midiCurrentTrack
			out.Time = m.midi.elapsed(m.nowMS)
			out.Total = MidiTotalMS(m.midi.info)
		} else {
			m.midiCurrentTrack = 0
		}
	}
	*state = out
}

// MidiSetFlag 对应 mus_midi_set_flag：mode 0 = flag，其它 = variable。
func (m *Manager) MidiSetFlag(mode, index, val int) bool {
	if !m.midiValid {
		return false
	}
	return m.midi.setFlag(mode, index, val)
}

// MidiGetFlag 对应 mus_midi_get_flag。
func (m *Manager) MidiGetFlag(mode, index int) int {
	if !m.midiValid {
		return 0
	}
	return m.midi.getFlag(mode, index)
}

// MidiGetState 对应 mus_midi_get_state。
func (m *Manager) MidiGetState() bool { return m.midiValid }

// tickMIDI 推进 MIDI 音序器与淡出。
func (m *Manager) tickMIDI() {
	m.midi.tick(m.nowMS)
	if m.midiFade.active && m.fadeDone(m.midiFade, m.nowMS) {
		f := m.midiFade
		m.midiFade = fadeState{}
		m.midiVolume = f.toVol
		m.emitMIDIVolume()
		if f.stop {
			m.MidiStop()
		}
	}
}

// midiGainFor 返回给定原始音量下的有效增益（0–1）。
func (m *Manager) midiGainFor(vol int) float64 {
	return float64(m.volVal[bgmVolValCh]*vol) / 10000.0
}

// emitMIDIVolume 通知宿主当前 MIDI 音量。
func (m *Manager) emitMIDIVolume() {
	if !m.midi.playing {
		return
	}
	m.emit(Event{
		Kind:    EventVolume,
		Channel: ChannelMIDI,
		Path:    m.midi.path,
		Volume:  m.midiGainFor(m.midiVolume),
	})
}

// midiFadeStart 开始 MIDI 淡出/淡入。
func (m *Manager) midiFadeStart(ms, volume int, stop bool) bool {
	if !m.midiValid {
		return false
	}
	from := m.midiVolume
	if m.midiFade.active {
		from = m.fadeCurrent(m.midiFade, m.nowMS)
	}
	if ms <= 0 {
		m.midiVolume = volume
		m.emitMIDIVolume()
		if stop {
			m.MidiStop()
		}
		return true
	}
	m.midiFade = fadeState{
		active: true, startMS: m.nowMS, durationMS: ms,
		fromVol: from, toVol: volume, stop: stop,
	}
	m.emit(Event{
		Kind:    EventFade,
		Channel: ChannelMIDI,
		Path:    m.midi.path,
		Volume:  m.midiGainFor(volume),
		Stop:    stop,
		FadeMS:  ms,
	})
	return true
}

// ---- PCM ----

// PCMStart 对应 mus_pcm_start（S 命令）。
func (m *Manager) PCMStart(no, loop int) bool {
	if !m.pcmValid {
		return false
	}
	if !m.loadSlot(0, no) {
		return false
	}
	return m.startSlot(0, loop)
}

// PCMMix 对应 mus_pcm_mix：左右两个 WAV 合成后播放。
func (m *Manager) PCMMix(noL, noR int, loop bool) {
	if !m.pcmValid {
		return
	}
	if m.load == nil || noL < 1 || noR < 1 {
		return
	}
	l := ParsePCM(m.load(ResWave, noL-1))
	r := ParsePCM(m.load(ResWave, noR-1))
	mixed := MixLR(l, r)
	if mixed == nil {
		return
	}
	if !m.installSlot(0, mixed) {
		return
	}
	m.volPCMSub[0] = seVolValCh
	count := 1
	if loop {
		count = 0 // 无限
	}
	m.startSlot(0, count)
}

// PCMStop 对应 mus_pcm_stop：msec 毫秒内淡出后停止，0 表示立即停止。
func (m *Manager) PCMStop(msec int) {
	if !m.pcmValid {
		return
	}
	if msec <= 0 {
		m.haltSlot(0)
		return
	}
	m.startFade(0, msec, 0, true)
}

// PCMLoad 对应 mus_pcm_load。
func (m *Manager) PCMLoad(no int) bool {
	if !m.pcmValid {
		return false
	}
	return m.loadSlot(0, no)
}

// PCMGetPlayPosition 对应 mus_pcm_get_playposition。
//
// 上游把 int 毫秒赋给 vmvar_t（uint16），高位自然截断；这里显式转成
// engine.VMVar 保留同样的截断。
func (m *Manager) PCMGetPlayPosition(pos *engine.VMVar) bool {
	if pos == nil {
		return false
	}
	if !m.pcmValid {
		return false
	}
	*pos = engine.VMVar(m.slotPosition(0))
	return true
}

// PCMGetState 对应 mus_pcm_get_state。
func (m *Manager) PCMGetState() bool { return m.pcmValid }

// ---- mixer / fader ----

// MixerFadeoutStart 对应 mus_mixer_fadeout_start。
//
// 上游只实现 MIX_MIDI（且只有目标音量 0），其余设备只打 WARNING。事件模型
// 能表达任意目标音量和停止标志，所以这里把 MIDI/PCM（以及同时作用于两者
// 的 MASTER）都实现；MIX_CD 没有对应播放器，保持返回 false。
func (m *Manager) MixerFadeoutStart(device, ms, volume, stop int) bool {
	switch device {
	case MixMIDI:
		return m.midiFadeStart(ms, volume, stop != 0)
	case MixPCM:
		return m.startFade(0, ms, volume, stop != 0)
	case MixMaster:
		okMIDI := m.midiFadeStart(ms, volume, stop != 0)
		okPCM := m.startFade(0, ms, volume, stop != 0)
		return okMIDI || okPCM
	default:
		core.Logf("xsystem35: [WARNING] mixer_fadeout_start(device=%d) not implemented", device)
		return false
	}
}

// MixerFadeoutGetState 对应 mus_mixer_fadeout_get_state。
func (m *Manager) MixerFadeoutGetState(device int) bool {
	switch device {
	case MixMIDI:
		return m.midiFade.active
	case MixPCM:
		return m.slots[0].fade.active
	case MixMaster:
		return m.midiFade.active || m.slots[0].fade.active
	default:
		return false
	}
}

// MixerFadeoutStop 对应 mus_mixer_fadeout_stop。
//
// 上游是空实现（只 WARNING）；这里取消淡出并停在当前插值音量。
func (m *Manager) MixerFadeoutStop(device int) {
	switch device {
	case MixMIDI:
		m.cancelMIDIFade()
	case MixPCM:
		m.cancelFade(0)
	case MixMaster:
		m.cancelMIDIFade()
		m.cancelFade(0)
	}
}

// MixerGetLevel 对应 mus_mixer_get_level。
//
// 上游的 SDL 后端没有实现，恒返回 0。事件模型自己维护每个设备的音量，
// 所以这里返回真实值（0–100）；MIX_CD 没有播放器，返回 0。
func (m *Manager) MixerGetLevel(device int) int {
	switch device {
	case MixMIDI:
		return m.midiVolume
	case MixPCM:
		return m.slots[0].volume
	case MixMaster:
		return m.volMaster
	default:
		return 0
	}
}

// MixerSetLevel 对应 mus_mixer_set_level。
//
// 上游只实现 MIX_PCM（且只作用于 slot 0）。事件模型额外支持 MIX_MIDI：
// MIDI 音量本来就是音乐层维护的状态（current_vol）。
func (m *Manager) MixerSetLevel(device, level int) bool {
	switch device {
	case MixPCM:
		m.slots[0].volume = level
		m.emitVolume(0)
		return true
	case MixMIDI:
		m.midiVolume = level
		m.emitMIDIVolume()
		return true
	default:
		core.Logf("xsystem35: [WARNING] mixer_set_level(device=%d) not implemented", device)
		return false
	}
}

// ---- wav (command2F / ShSound) ----

// WavLoad 对应 mus_wav_load：ch 是 0–127 的 ShSound 通道。
//
// 上游的边界检查是 ch < 0 || ch > 128（允许 128），随后 slot ch+1 再由
// PCM 层检查，所以 ch=128 实际失败。这里保留同样的双重检查语义。
func (m *Manager) WavLoad(ch, num int) bool {
	if !m.pcmValid {
		return false
	}
	if ch < 0 || ch >= pcmSlots-1 {
		return false
	}
	return m.loadSlot(ch+1, num)
}

// WavLoadData 对应 mus_wav_load_data：从内存加载 WAV。
func (m *Manager) WavLoadData(ch int, buf []byte) bool {
	if !m.pcmValid {
		return false
	}
	if ch < 0 || ch >= pcmSlots-1 {
		return false
	}
	pcm := ParsePCM(buf)
	if pcm == nil {
		return false
	}
	// 上游 load_data 不查 WAI，统一使用音效 valancer 通道。
	m.volPCMSub[ch+1] = seVolValCh
	return m.installSlot(ch+1, pcm)
}

// WavUnload 对应 mus_wav_unload。
func (m *Manager) WavUnload(ch int) {
	if !m.pcmValid {
		return
	}
	if ch < 0 || ch >= pcmSlots-1 {
		return
	}
	m.unloadSlot(ch + 1)
}

// WavPlay 对应 mus_wav_play。loop 语义与上游 mixer_channel_play(slot, snd, loop-1)
// 一致：0 无限，1 只播一遍，n 播 n 遍。
func (m *Manager) WavPlay(ch, loop int) bool {
	if !m.pcmValid {
		return false
	}
	if ch < 0 || ch >= pcmSlots-1 {
		return false
	}
	return m.startSlot(ch+1, loop)
}

// WavStop 对应 mus_wav_stop。
func (m *Manager) WavStop(ch int) {
	if !m.pcmValid {
		return
	}
	if ch < 0 || ch >= pcmSlots-1 {
		return
	}
	m.haltSlot(ch + 1)
}

// WavGetPlayPosition 对应 mus_wav_get_playposition。
//
// 上游没有 ch 检查，直接 muspcm_getpos(ch+1)：ch=-1 会落到 slot 0。
// 这里保留该行为（slotPosition 只做 slot 越界检查）。
func (m *Manager) WavGetPlayPosition(ch int) int {
	return m.slotPosition(ch + 1)
}

// WavFadeoutStart 对应 mus_wav_fadeout_start。
//
// 上游只在 volume==0 && stop 时真正淡出，其它组合 WARNING 并返回 false
// （SDL_mixer 后端只能淡出）。事件协议带目标音量和 Stop 标志，所以这里
// 对所有 0–100 的目标音量都启动淡出状态机。
func (m *Manager) WavFadeoutStart(ch, ms, volume, stop int) bool {
	if !m.pcmValid {
		return false
	}
	return m.startFade(ch+1, ms, volume, stop != 0)
}

// WavFadeoutStop 对应 mus_wav_fadeout_stop：取消淡出。
func (m *Manager) WavFadeoutStop(ch int) { m.cancelFade(ch + 1) }

// WavFadeoutGetState 对应 mus_wav_fadeout_get_state。
func (m *Manager) WavFadeoutGetState(ch int) bool {
	slot := ch + 1
	if slot < 0 || slot >= pcmSlots {
		return false
	}
	return m.slots[slot].fade.active
}

// WavWaitEnd 对应 mus_wav_waitend：等通道播放结束。
//
// 上游 SDL 后端是空实现；这里记录一个非阻塞等待。无限循环时只等第一遍
// （与 cmd2F.c 的注释一致），有限循环等到全部遍数结束。
func (m *Manager) WavWaitEnd(ch int) {
	if !m.pcmValid {
		return
	}
	if ch < 0 || ch >= pcmSlots-1 {
		return
	}
	slot := ch + 1
	if !m.slots[slot].playing {
		return
	}
	m.wait = waitState{
		kind:    waitEnd,
		channel: PCMChannel(slot),
		untilMS: m.slots[slot].endMS,
	}
}

// WavWaitTime 对应 mus_wav_waittime。
//
// 语义（cmd2F.c 注释）：命令发出的瞬间正在播放才等待；即使播放先结束，
// 也要等满指定时间。没有播放时立即返回。
func (m *Manager) WavWaitTime(ch, ms int) {
	if !m.pcmValid {
		return
	}
	slot := ch + 1
	if slot < 0 || slot >= pcmSlots || !m.slots[slot].playing {
		return
	}
	if ms <= 0 {
		return
	}
	until := m.nowMS + int64(ms)
	if until < m.nowMS { // 溢出
		until = int64(^uint64(0) >> 1)
	}
	m.wait = waitState{kind: waitTime, channel: PCMChannel(slot), untilMS: until}
}

// WavWavTime 对应 mus_wav_wavtime：数据时长（毫秒），65535 饱和。
func (m *Manager) WavWavTime(ch int) int {
	slot := ch + 1
	if slot < 0 || slot >= pcmSlots || m.slots[slot].sound == nil {
		return 0
	}
	ms := m.slots[slot].sound.DurationMS()
	if ms > 65535 {
		ms = 65535
	}
	return ms
}

// WavLoadLRSW 对应 mus_wav_load_lrsw：加载后交换左右声道。
//
// 上游 SDL 后端未实现（返回 false）。这里实现它：解码后的立体声样本
// 交换 L/R，再重新物化缓存文件。
func (m *Manager) WavLoadLRSW(ch, num int) bool {
	if !m.WavLoad(ch, num) {
		return false
	}
	s := &m.slots[ch+1]
	if s.sound == nil || s.sound.Channels < 2 || s.sound.Raw != nil {
		return true
	}
	for i := 0; i+1 < len(s.sound.Samples); i += s.sound.Channels {
		s.sound.Samples[i], s.sound.Samples[i+1] = s.sound.Samples[i+1], s.sound.Samples[i]
	}
	s.path = m.materializePCM(ch+1, s.sound)
	return true
}

// ---- volume valancer ----

// VolSetValance 对应 mus_vol_set_valance：设置各 valancer 通道音量并
// 重新应用到所有正在播放的通道。
func (m *Manager) VolSetValance(vols []int) bool {
	num := len(vols)
	if num > maxVolValCh {
		num = maxVolValCh
	}
	copy(m.volVal[:num], vols[:num])
	for i := range m.slots {
		if m.slots[i].playing {
			m.emitVolume(i)
		}
	}
	m.emitMIDIVolume()
	m.BGMFade(0, m.bgm.volume)
	return true
}

// valanceChannel 返回 slot 使用的 valancer 通道（越界归 0，对应上游
// 对坏 WAI 数据的 `(unsigned)ch >= 16 -> 0` 保护）。
func (m *Manager) valanceChannel(slot int) int {
	ch := m.volPCMSub[slot]
	if ch < 0 || ch >= maxVolValCh {
		return 0
	}
	return ch
}

// slotGain 返回 slot 当前有效增益（0–1）。
func (m *Manager) slotGain(slot int) float64 {
	return float64(m.volVal[m.valanceChannel(slot)]*m.slots[slot].volume) / 10000.0
}

// emitVolume 通知宿主 slot 的当前音量。
func (m *Manager) emitVolume(slot int) {
	s := &m.slots[slot]
	if !s.playing {
		return
	}
	m.emit(Event{
		Kind:    EventVolume,
		Channel: PCMChannel(slot),
		Path:    s.path,
		Volume:  m.slotGain(slot),
	})
}

// ---- PCM slot 状态机 ----

// loadSlot 对应 muspcm_load_no：从 ALD 读 WAV，按 WAI 决定 valancer 通道。
func (m *Manager) loadSlot(slot, no int) bool {
	if slot < 0 || slot >= pcmSlots || no < 1 || m.load == nil {
		return false
	}
	pcm := ParsePCM(m.load(ResWave, no-1))
	if pcm == nil {
		core.Logf("xsystem35: sound: DRIFILE_WAVE %d: not a valid wav file", no-1)
		return false
	}
	// 有 .wai 时按波形号映射；否则归到音效通道（上游 pcm.sdlmixer.c）。
	if m.wai != nil {
		ch := m.wai.MixChannel(no)
		if ch < 0 {
			ch = 0
		}
		m.volPCMSub[slot] = ch
	} else {
		m.volPCMSub[slot] = seVolValCh
	}
	return m.installSlot(slot, pcm)
}

// WavLoadBGM 对应 muspcm_load_bgm，供 S3xMusic 的第二路使用。
func (m *Manager) WavLoadBGM(ch, no int) bool {
	slot := ch + 1
	if slot < 1 || slot >= pcmSlots || no < 1 || !m.pcmValid || m.load == nil {
		return false
	}
	pcm := ParsePCM(m.load(ResBGM, no-1))
	if pcm == nil {
		return false
	}
	m.volPCMSub[slot] = bgmVolValCh
	return m.installSlot(slot, pcm)
}

// installSlot 把解码数据放进 slot（先停掉旧的），并物化缓存文件。
func (m *Manager) installSlot(slot int, pcm *PCMData) bool {
	if slot < 0 || slot >= pcmSlots || pcm == nil {
		return false
	}
	m.unloadSlot(slot)
	m.slots[slot].sound = pcm
	m.slots[slot].path = m.materializePCM(slot, pcm)
	return true
}

// startSlot 对应 muspcm_start：开始播放并返回是否能播。
func (m *Manager) startSlot(slot, loop int) bool {
	if slot < 0 || slot >= pcmSlots {
		return false
	}
	s := &m.slots[slot]
	if s.sound == nil {
		return false
	}
	s.playing = true
	s.startMS = m.nowMS
	passMS := s.sound.DurationMS()
	if loop <= 0 {
		s.playsLeft = -1
	} else {
		s.playsLeft = loop
	}
	if s.playsLeft < 0 {
		// 无限循环：等待语义只关心第一遍。
		s.endMS = s.startMS + int64(passMS)
	} else {
		s.endMS = s.startMS + int64(passMS)*int64(s.playsLeft)
	}
	s.fade = fadeState{}
	m.emit(Event{
		Kind:    EventPlay,
		Channel: PCMChannel(slot),
		Path:    s.path,
		Volume:  m.slotGain(slot),
		Loop:    loop != 1,
	})
	return true
}

// haltSlot 停止 slot 的播放（如果正在播则产生停止事件）。
func (m *Manager) haltSlot(slot int) {
	if slot < 0 || slot >= pcmSlots {
		return
	}
	s := &m.slots[slot]
	if s.playing {
		s.playing = false
		m.emit(Event{Kind: EventStop, Channel: PCMChannel(slot), Path: s.path})
	}
	s.fade = fadeState{}
}

// unloadSlot 对应 muspcm_unload：停止并丢弃数据。
func (m *Manager) unloadSlot(slot int) {
	if slot < 0 || slot >= pcmSlots {
		return
	}
	m.haltSlot(slot)
	m.slots[slot].sound = nil
	m.slots[slot].path = ""
}

// slotPosition 对应 muspcm_getpos：没在播返回 0，否则返回起播以来的
// 毫秒数（0 用 1 代替，因为 0 表示"没在播"）。与上游一样不扣除暂停。
func (m *Manager) slotPosition(slot int) int {
	if slot < 0 || slot >= pcmSlots {
		return 0
	}
	s := &m.slots[slot]
	if !s.playing {
		return 0
	}
	pos := int(m.nowMS - s.startMS)
	if pos == 0 {
		pos = 1
	}
	return pos
}

// tickSlot 推进一个 slot 的淡出与有限循环结束。
func (m *Manager) tickSlot(slot int) {
	s := &m.slots[slot]
	if s.fade.active && m.fadeDone(s.fade, m.nowMS) {
		f := s.fade
		s.fade = fadeState{}
		s.volume = f.toVol
		m.emitVolume(slot)
		if f.stop {
			m.haltSlot(slot)
		}
	}
	if s.playing && s.playsLeft >= 0 && s.endMS > s.startMS && m.nowMS >= s.endMS {
		// 长度未知（例如 OGG 直通）时 endMS == startMS，不能在这里停：
		// 由宿主播放器决定何时结束。
		m.haltSlot(slot)
	}
}

// ---- 淡出助手 ----

// fadeDone 报告淡出是否到期。
func (m *Manager) fadeDone(f fadeState, now int64) bool {
	if !f.active {
		return false
	}
	if f.durationMS <= 0 {
		return true
	}
	return now-f.startMS >= int64(f.durationMS)
}

// fadeCurrent 返回淡出在当前时刻的插值音量。
func (m *Manager) fadeCurrent(f fadeState, now int64) int {
	if !f.active || f.durationMS <= 0 {
		return f.toVol
	}
	elapsed := now - f.startMS
	if elapsed <= 0 {
		return f.fromVol
	}
	if elapsed >= int64(f.durationMS) {
		return f.toVol
	}
	return f.fromVol + int((int64(f.toVol-f.fromVol)*elapsed)/int64(f.durationMS))
}

// startFade 开始 slot 的淡出/淡入。
func (m *Manager) startFade(slot, ms, volume int, stop bool) bool {
	if slot < 0 || slot >= pcmSlots || m.slots[slot].sound == nil {
		return false
	}
	s := &m.slots[slot]
	from := s.volume
	if s.fade.active {
		from = m.fadeCurrent(s.fade, m.nowMS)
	}
	if ms <= 0 {
		s.volume = volume
		s.fade = fadeState{}
		m.emitVolume(slot)
		if stop {
			m.haltSlot(slot)
		}
		return true
	}
	s.fade = fadeState{
		active: true, startMS: m.nowMS, durationMS: ms,
		fromVol: from, toVol: volume, stop: stop,
	}
	m.emit(Event{
		Kind:    EventFade,
		Channel: PCMChannel(slot),
		Path:    s.path,
		Volume:  m.slotGainFor(slot, volume),
		Stop:    stop,
		FadeMS:  ms,
	})
	return true
}

// slotGainFor 返回"若 slot 音量为 vol"时的有效增益。
func (m *Manager) slotGainFor(slot, vol int) float64 {
	return float64(m.volVal[m.valanceChannel(slot)]*vol) / 10000.0
}

// cancelFade 取消 slot 淡出，停在当前插值音量。
func (m *Manager) cancelFade(slot int) {
	if slot < 0 || slot >= pcmSlots {
		return
	}
	s := &m.slots[slot]
	if !s.fade.active {
		return
	}
	s.volume = m.fadeCurrent(s.fade, m.nowMS)
	s.fade = fadeState{}
	m.emitVolume(slot)
}

// cancelMIDIFade 取消 MIDI 淡出。
func (m *Manager) cancelMIDIFade() {
	if !m.midiFade.active {
		return
	}
	m.midiVolume = m.fadeCurrent(m.midiFade, m.nowMS)
	m.midiFade = fadeState{}
	m.emitMIDIVolume()
}

// ---- 等待 ----

// waitActive 报告等待是否仍在进行。
func (m *Manager) waitActive() bool {
	if m.wait.kind == waitNone {
		return false
	}
	if m.nowMS >= m.wait.untilMS {
		return false
	}
	// waitEnd 的通道被停止/卸载后，等待也随之结束。
	if m.wait.kind == waitEnd && m.wait.channel >= ChannelPCMBase {
		slot := m.wait.channel - ChannelPCMBase
		if slot >= 0 && slot < pcmSlots && !m.slots[slot].playing {
			return false
		}
	}
	return true
}

// tickWait 清理到期/失效的等待。
func (m *Manager) tickWait() {
	if !m.waitActive() {
		m.wait = waitState{}
	}
}

// ---- 物化缓存 ----

// contentTag 返回内容的短哈希，用于缓存文件名。
func contentTag(data []byte) string {
	return fmt.Sprintf("%08x", crc32.ChecksumIEEE(data))
}

// writeCache 把字节写到 cacheDir/audio/<name>.<ext>，返回绝对路径。
func (m *Manager) writeCache(name, ext string, payload []byte) string {
	if m.audioDir == "" || len(payload) == 0 {
		return ""
	}
	path := filepath.Join(m.audioDir, name+"."+ext)
	if stat, err := os.Stat(path); err == nil && stat.Size() == int64(len(payload)) {
		return path
	}
	// 同一路径可能仍被宿主解码，完整写入临时文件后再替换。
	tmp, err := os.CreateTemp(m.audioDir, ".audio-*")
	if err != nil {
		core.Logf("xsystem35: sound: create cache: %v", err)
		return ""
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(payload)
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		core.Logf("xsystem35: sound: write %s: %v", path, err)
		return ""
	}
	return path
}

// materializePCM 把 PCM 数据物化成宿主可播放的文件。
//
// 解码数据统一输出 WAV（含循环点）；OGG/MP3 原样保留扩展名，由宿主解码。
func (m *Manager) materializePCM(slot int, p *PCMData) string {
	if p == nil {
		return ""
	}
	var payload []byte
	if p.Raw != nil {
		payload = p.Raw
	} else {
		payload = p.WAVBytes()
	}
	if len(payload) == 0 {
		return ""
	}
	name := fmt.Sprintf("pcm_%d_%s", slot, contentTag(payload))
	return m.writeCache(name, p.Extension(), payload)
}

// materializeMIDI 把 MIDI 数据拆掉 RMID 外壳后物化成 .mid。
func (m *Manager) materializeMIDI(no int, data []byte) string {
	payload := UnwrapRMID(data)
	if len(payload) == 0 {
		return ""
	}
	name := fmt.Sprintf("midi_%d_%s", no, contentTag(payload))
	return m.writeCache(name, "mid", payload)
}
