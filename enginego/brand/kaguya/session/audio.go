package session

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/vm"
	"kizuna/enginego/core"
)

// 与 Dart 的 KzAudioKind 对齐的事件种类。
const (
	audioBGM       uint32 = 0
	audioSE        uint32 = 1
	audioVoice     uint32 = 2
	audioStopBGM   uint32 = 3
	audioStopVoice uint32 = 4
	audioStopSE    uint32 = 5
	audioVolume    uint32 = 7
	audioStopAll   uint32 = 9
	// 原版的 SE 分 8 个通道组（opcode 9 的首字节 0..7），
	// 用高位区分，避免和 BGM(0)/语音冲突。
	seChannelBase uint32 = 0x1000
	voiceChannel  uint32 = 0x2000
	audioNoTarget        = ^uint32(0)
)

// audioMaterializer 把 Kaguya 的声音文件 id 变成宿主能播放的真实路径。
//
// 原版声音 id 就是 params 全局文件表的下标（实测 122 → bgm:\BGM19.ogg、
// 326 → sed:\効果音【布ずれ音】.ogg），所以不需要另建声音索引。
//
// Flutter 的播放器只能读文件系统里的标准容器，而这些音频都在 LINK6 封包里；
// 因此按需解包到缓存目录，同一个 id 只写一次。OGG 是自包含容器，直接落盘即可，
// 不需要像 SystemNNN 那样拆 VAW 头。
type audioMaterializer struct {
	res     *resourceLoader
	cache   string
	files   []string
	written map[int32]string
	failed  map[int32]bool
	mixer   mixerSettings
	island  *summerMixer
}

func newAudioMaterializer(res *resourceLoader, files []string, cacheDir string) *audioMaterializer {
	return &audioMaterializer{
		res:     res,
		cache:   cacheDir,
		files:   files,
		written: make(map[int32]string),
		failed:  make(map[int32]bool),
	}
}

// path 返回声音 id 对应的本地文件路径。
func (a *audioMaterializer) path(id int32) (string, bool) {
	if id < 0 || int(id) >= len(a.files) {
		return "", false
	}
	if p, ok := a.written[id]; ok {
		return p, true
	}
	if a.failed[id] || a.cache == "" {
		return "", false
	}
	name := format.ResolveLINKAudio(a.files[id])
	if name == "" {
		a.failed[id] = true
		return "", false
	}
	ext := strings.ToLower(path.Ext(name))
	if ext == "" {
		ext = ".ogg"
	}
	// 文件名可能含日文/斜杠：只保留 basename 并做一次可逆的清洗，
	// 用 id 前缀保证唯一，避免不同目录的同名文件互相覆盖。
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	base = strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', 0:
			return '_'
		}
		return r
	}, base)
	if !strings.HasSuffix(strings.ToLower(base), ext) {
		base += ext
	}
	target := filepath.Join(a.cache, idString(id)+"_"+base)
	if _, err := os.Stat(target); err != nil {
		data, ok := a.res.readAsset(name)
		if !ok {
			a.failed[id] = true
			return "", false
		}
		if err := os.MkdirAll(a.cache, 0o755); err != nil {
			a.failed[id] = true
			return "", false
		}
		// 先写临时文件再 rename：中途被杀不会留下半个 OGG，
		// 播放器也不会读到未写完的文件。
		tmp := target + ".tmp"
		if err := os.WriteFile(tmp, data, 0o644); err != nil {
			a.failed[id] = true
			return "", false
		}
		if err := os.Rename(tmp, target); err != nil {
			_ = os.Remove(tmp)
			a.failed[id] = true
			return "", false
		}
	}
	a.written[id] = target
	return target, true
}

func idString(id int32) string {
	if id == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	n := int64(id)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// bgmEvent 处理 opcode 10：track 是文件 id，-1 表示停止。
func (a *audioMaterializer) bgmEvent(track int32) core.AudioEvent {
	if track < 0 {
		return core.AudioEvent{Kind: audioStopBGM, Channel: 0}
	}
	p, ok := a.path(track)
	if !ok {
		return core.AudioEvent{Kind: audioStopBGM, Channel: 0}
	}
	return core.AudioEvent{Kind: audioBGM, Path: p, Loop: true, Channel: 0, Volume: float64(a.mixer.BGM) / 100}
}

// seEvent 处理 opcode 9：type 是 SE 通道组，id 是文件 id，-1 表示停止该组。
func (a *audioMaterializer) seEvent(id int32, group int32) core.AudioEvent {
	channel := seChannelBase + uint32(group&0xf)
	if id < 0 {
		return core.AudioEvent{Kind: audioStopSE, Channel: channel}
	}
	p, ok := a.path(id)
	if !ok {
		return core.AudioEvent{Kind: audioStopSE, Channel: channel}
	}
	return core.AudioEvent{Kind: audioSE, Path: p, Channel: channel, Volume: a.channelGain(a.files[id], false)}
}

func (s *Session) clearLoopEffects() {
	for i := range s.loopEffects {
		s.loopEffects[i] = -1
	}
}

func (s *Session) changeLoopEffect(group int32, id int32) {
	id = max(-1, id)
	if s.loopEffects[group] == id {
		return
	}
	s.loopEffects[group] = id
	event := s.audio.seEvent(id, group)
	event.Loop = event.Kind == audioSE
	s.audioEvents = append(s.audioEvents, event)
}

// In the v5.8 scripts, each nonnegative TextCmd slot matches the latest
// opcode 9 for that same channel 0–5. The record supplies the active loops
// when a line is reached via a jump or restored directly from disk.
func (s *Session) applyTextAudio(command vm.TextCmd) {
	if (!s.hasOriginalUI() && !s.camoUI) || s.audio == nil {
		return
	}
	if command.MessageResource != s.bgmTrack {
		host{s}.Bgm(command.MessageResource)
	}
	for group, id := range command.ResourceSlots {
		if (s.camoUI || s.linkPreferences()) && s.vrmSkip && s.camoSettings.SkipEffects {
			id = -1
		}
		s.changeLoopEffect(int32(group), id)
	}
}

// voiceEvents 处理对白附带的语音：先停掉上一句，再依次播放。
func (a *audioMaterializer) voiceEvents(names []string) []core.AudioEvent {
	return a.voicePlayback(names, nil)
}

func (a *audioMaterializer) voicePlayback(names []string, previewGain *float64) []core.AudioEvent {
	if len(names) == 0 || a.cache == "" {
		return nil
	}
	events := []core.AudioEvent{{Kind: audioStopVoice, Channel: voiceChannel}}
	for _, logical := range names {
		name := format.ResolveLINKAudio(logical)
		gain := a.channelGain(name, true)
		if previewGain != nil {
			gain = *previewGain
		}
		if gain == 0 && a.island != nil {
			continue
		}
		base := path.Base(strings.ReplaceAll(name, "\\", "/"))
		target := filepath.Join(a.cache, "voice_"+strings.Map(func(r rune) rune {
			switch r {
			case '/', '\\', ':', '*', '?', '"', '<', '>', '|', 0:
				return '_'
			}
			return r
		}, base))
		if _, err := os.Stat(target); err != nil {
			data, ok := a.res.readAsset(name)
			if !ok {
				continue
			}
			if err := os.MkdirAll(a.cache, 0o755); err != nil {
				continue
			}
			tmp := target + ".tmp"
			if err := os.WriteFile(tmp, data, 0o644); err != nil {
				continue
			}
			if err := os.Rename(tmp, target); err != nil {
				_ = os.Remove(tmp)
				continue
			}
		}
		events = append(events, core.AudioEvent{Kind: audioVoice, Path: target, Channel: voiceChannel, Volume: gain})
	}
	return events
}
