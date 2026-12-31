// sound.rs 全套。参数序（逐条核对原文，勿调换）：
//
//	AudioLoad(channel<4, path)         SoundLoad(channel<256, path)
//	AudioPlay(channel, looped)         SoundPlay(channel, looped, fadein)
//	AudioStop(channel, fadeout)        SoundStop(channel, fadeout)
//	AudioSilentOn(channel)             SoundSilentOn(channel)
//	AudioState(channel)->True/Nil      AudioType(channel, type<10)
//	AudioVol(channel, vol<=100, cross) SoundVol(channel, vol, cross)（2 参旧 ABI 见下）
//	SoundMasterVol(vol<=100)           SoundTypeVol(type<10, vol<=100)
//
// 通道键：Sound 通道号原样作键，Audio 通道加 10000 偏置（见 world.go）。
// 所有播放状态都记 AudioState 并追加 AudioCmd（Serial 自增同一序列），session 转 core.AudioEvent。
package syscall

import (
	"kizuna/enginego/brand/fvp/script"
)

const (
	audioKeyBase = 10000
	typeVolKey   = -2 // AudioCmd.Channel 哨兵：类型音量命令（session 用 Type 定位）
	// masterVolKey 曾计划作主音量命令哨兵，但 session 把 Channel<0 一律当类型音量
	// （0xF300+Type），主音量没有独立渠道；SoundMasterVol 改为逐轨重发 volume，故此值仅留档。
	masterVolKey = -1
)

// trackOf 取/建通道状态（默认音量 1.0）。
func (w *World) trackOf(key int32, bgm bool) *AudioTrackState {
	if w.AudioState == nil {
		w.AudioState = make(map[int32]*AudioTrackState)
	}
	t, ok := w.AudioState[key]
	if !ok {
		t = &AudioTrackState{Volume: 1.0, Pan: 0.5, IsBGM: bgm}
		w.AudioState[key] = t
	}
	return t
}

func (w *World) nextAudioSerial() uint32 {
	w.AudioSerial++
	return w.AudioSerial
}

// emitPlay 播放：更新轨道状态并排队 play 命令（Volume 取轨道当前值，缺省 1.0）。
func (w *World) emitPlay(key int32, channel int32, bgm bool, loop bool, fadeMS uint32) {
	t := w.trackOf(key, bgm)
	serial := w.nextAudioSerial()
	t.Playing = true
	t.Loop = loop
	t.Finished = false
	t.Serial = serial
	w.Audio = append(w.Audio, AudioCmd{
		Kind: "play", Path: t.Path, Channel: channel, Type: t.Type,
		Volume: t.Volume, Loop: loop, Serial: serial, BGM: bgm, FadeMS: fadeMS, Pan: t.Pan, HasPan: t.HasPan,
	})
}

// emitStop 停止：排队 stop 命令并置轨道停止（fade=0 立即停；>0 由宿主淡出）。
func (w *World) emitStop(key int32, channel int32, bgm bool, fadeMS uint32) {
	t := w.trackOf(key, bgm)
	serial := t.Serial
	if serial == 0 {
		serial = w.nextAudioSerial()
	}
	t.Playing = false
	w.Audio = append(w.Audio, AudioCmd{
		Kind: "stop", Path: t.Path, Channel: channel, Type: t.Type,
		Volume: t.Volume, Serial: serial, BGM: bgm, FadeMS: fadeMS,
	})
}

// emitVolume 音量变更：排队 volume 命令（Serial 沿用轨道播放序号，无则新分配）。
func (w *World) emitVolume(key int32, channel int32, bgm bool, vol float64, fadeMS uint32) {
	t := w.trackOf(key, bgm)
	t.Volume = vol
	serial := t.Serial
	if serial == 0 {
		serial = w.nextAudioSerial()
		t.Serial = serial
	}
	w.Audio = append(w.Audio, AudioCmd{
		Kind: "volume", Path: t.Path, Channel: channel, Type: t.Type,
		Volume: vol, Serial: serial, BGM: bgm, FadeMS: fadeMS,
	})
}

// fadeArg 淡入/淡出/交叉时长：Int 且 0..300000 才用，否则 0（Rust 三处同口径）。
func fadeArg(args []script.Value, i int) uint32 {
	v, ok := argInt(args, i)
	if !ok || v < 0 || v > 300000 {
		return 0
	}
	return uint32(v)
}

// loadChannel AudioLoad/SoundLoad 共用：path 为字符串装入轨道；Nil 只停播并排 stop 命令，
// 不清已装路径——Rust unload/stop 保留槽名（channels.rs unload 只释放 PCM、released_path
// 仍可取回），SoundPlay 在 SoundLoad(nil) 后还能重播被释放的路径。轨道不存在时以默认类型 0 建轨道。
func (w *World) loadChannel(key int32, channel int32, bgm bool, args []script.Value) script.Value {
	if v := argAt(args, 1); v.IsNil() {
		t := w.trackOf(key, bgm)
		if t.Path != "" || t.Playing {
			w.emitStop(key, channel, bgm, 0)
		}
		t.Playing = false
		return script.NilValue()
	}
	path, ok := argAt(args, 1).AsString()
	if !ok {
		return script.NilValue()
	}
	t := w.trackOf(key, bgm)
	t.Path = path
	t.Finished = false
	return script.NilValue()
}

// AudioLoad(channel, path)：channel∈[0,4)。
func AudioLoad(w *World, args []script.Value) script.Value {
	ch, ok := argInt(args, 0)
	if !ok || ch < 0 || ch >= 4 {
		return script.NilValue()
	}
	return w.loadChannel(audioKeyBase+ch, ch, true, args)
}

// SoundLoad(channel, path)：channel∈[0,256)。
func SoundLoad(w *World, args []script.Value) script.Value {
	ch, ok := argInt(args, 0)
	if !ok || ch < 0 || ch >= 256 {
		return script.NilValue()
	}
	return w.loadChannel(ch, ch, false, args)
}

// AudioPlay(channel, looped)：looped 按 CanBeTrue。
func AudioPlay(w *World, args []script.Value) script.Value {
	ch, ok := argInt(args, 0)
	if !ok || ch < 0 || ch >= 4 {
		return script.NilValue()
	}
	w.emitPlay(audioKeyBase+ch, ch, true, argAt(args, 1).CanBeTrue(), 0)
	return script.NilValue()
}

// SoundPlay(channel, looped, fadein)。
func SoundPlay(w *World, args []script.Value) script.Value {
	ch, ok := argInt(args, 0)
	if !ok || ch < 0 || ch >= 256 {
		return script.NilValue()
	}
	w.emitPlay(ch, ch, false, argAt(args, 1).CanBeTrue(), fadeArg(args, 2))
	return script.NilValue()
}

// AudioStop(channel, fadeout)。
func AudioStop(w *World, args []script.Value) script.Value {
	ch, ok := argInt(args, 0)
	if !ok || ch < 0 || ch >= 4 {
		return script.NilValue()
	}
	w.emitStop(audioKeyBase+ch, ch, true, fadeArg(args, 1))
	return script.NilValue()
}

// SoundStop(channel, fadeout)。
func SoundStop(w *World, args []script.Value) script.Value {
	ch, ok := argInt(args, 0)
	if !ok || ch < 0 || ch >= 256 {
		return script.NilValue()
	}
	w.emitStop(ch, ch, false, fadeArg(args, 1))
	return script.NilValue()
}

// AudioSilentOn(channel)/SoundSilentOn(channel)：Rust 的 silent_on 是明确空操作
// （channels.rs：不静音、不改音量；脚本在语音播放期间每句都调它，声音照常可闻）。
// Go 侧同样只做通道校验，绝不能像旧实现那样把音量排成 0。
func AudioSilentOn(w *World, args []script.Value) script.Value {
	ch, ok := argInt(args, 0)
	if !ok || ch < 0 || ch >= 4 {
		return script.NilValue()
	}
	return script.NilValue()
}

func SoundSilentOn(w *World, args []script.Value) script.Value {
	ch, ok := argInt(args, 0)
	if !ok || ch < 0 || ch >= 256 {
		return script.NilValue()
	}
	return script.NilValue()
}

// AudioState(channel) → 播放中 True，否则 Nil（Rust is_playing 布尔口径，非 0/1/2 码）。
func AudioState(w *World, args []script.Value) script.Value {
	ch, ok := argInt(args, 0)
	if !ok || ch < 0 || ch >= 4 {
		return script.NilValue()
	}
	t := w.AudioState[audioKeyBase+ch]
	if t != nil && t.Playing && !t.Finished {
		return script.TrueValue()
	}
	return script.NilValue()
}

// AudioType(channel, type)/SoundType(channel, type)：type∈[0,10)。
func AudioType(w *World, args []script.Value) script.Value {
	ch, ok1 := argInt(args, 0)
	typ, ok2 := argInt(args, 1)
	if !ok1 || !ok2 || ch < 0 || ch >= 4 || typ < 0 || typ >= 10 {
		return script.NilValue()
	}
	w.trackOf(audioKeyBase+ch, true).Type = typ
	return script.NilValue()
}

func SoundType(w *World, args []script.Value) script.Value {
	ch, ok1 := argInt(args, 0)
	typ, ok2 := argInt(args, 1)
	if !ok1 || !ok2 || ch < 0 || ch >= 256 || typ < 0 || typ >= 10 {
		return script.NilValue()
	}
	w.trackOf(ch, false).Type = typ
	return script.NilValue()
}

// volArg 音量参：Int∈[0,100] → 0..1；不合法返回 (0,false)，handler 直接 Nil（Rust 同径）。
func volArg(args []script.Value, i int) (float64, bool) {
	v, ok := argInt(args, i)
	if !ok || v < 0 || v > 100 {
		return 0, false
	}
	return float64(v) / 100.0, true
}

// AudioVol(channel, volume, crossfade?)：2 参走旧 ABI（无交叉淡化，Rust audio_vol_legacy_aw）。
func AudioVol(w *World, args []script.Value) script.Value {
	ch, ok := argInt(args, 0)
	if !ok || ch < 0 || ch >= 4 {
		return script.NilValue()
	}
	vol, ok := volArg(args, 1)
	if !ok {
		return script.NilValue()
	}
	w.emitVolume(audioKeyBase+ch, ch, true, vol, fadeArg(args, 2))
	return script.NilValue()
}

// SoundVol(channel, volume, crossfade?)：2 参旧 ABI 通道上限 32（sound_volume_legacy_aw），
// 3 参上限 256（sound_volume），照 Rust 两分支分界。
func SoundVol(w *World, args []script.Value) script.Value {
	ch, ok := argInt(args, 0)
	if !ok {
		return script.NilValue()
	}
	limit := int32(256)
	if len(args) == 2 {
		limit = 32
	}
	if ch < 0 || ch >= limit {
		return script.NilValue()
	}
	vol, ok := volArg(args, 1)
	if !ok {
		return script.NilValue()
	}
	w.emitVolume(ch, ch, false, vol, fadeArg(args, 2))
	return script.NilValue()
}

// SoundMasterVol(volume)：Rust master_vol 直接调后端主音量，对正在播的音频立即生效。
// Go 侧 MasterVolume 只在 session 转换 AudioCmd 时乘入，所以除更新镜像外，还要给每条
// 在播轨道重发一次自身音量的 volume 命令（session 用新主音量重算后下发到同一渠道）。
// 注意它无法表达独立乘数：淡入/淡出中的轨道会被这条立即值覆盖，属现有事件模型的上限。
func SoundMasterVol(w *World, args []script.Value) script.Value {
	vol, ok := volArg(args, 0)
	if !ok {
		return script.NilValue()
	}
	w.MasterVolume = vol
	for _, key := range sortedKeys(w.AudioState) {
		t := w.AudioState[key]
		if t == nil || !t.Playing || t.Finished {
			continue
		}
		ch := key
		bgm := t.IsBGM
		if key >= audioKeyBase {
			ch = key - audioKeyBase
			bgm = true
		}
		w.emitVolume(key, ch, bgm, t.Volume, 0)
	}
	return script.NilValue()
}

// SoundTypeVol(type, volume)：记 TypeVolumes 并排一条 type 音量命令（Channel=typeVolKey 哨兵，
// session 转 Kind=7 事件渠道 0xF300+type；无宿主对应时仅更新 World 镜像）。
func SoundTypeVol(w *World, args []script.Value) script.Value {
	typ, ok1 := argInt(args, 0)
	if !ok1 || typ < 0 || typ >= 10 {
		return script.NilValue()
	}
	volI, ok2 := argInt(args, 1)
	if !ok2 || volI < 0 || volI > 100 {
		return script.NilValue()
	}
	if w.TypeVolumes == nil {
		w.TypeVolumes = make(map[int32]int32)
	}
	w.TypeVolumes[typ] = volI
	serial := w.nextAudioSerial()
	w.Audio = append(w.Audio, AudioCmd{
		Kind: "volume", Channel: typeVolKey, Type: typ,
		Volume: float64(volI) / 100.0, Serial: serial,
	})
	return script.NilValue()
}
