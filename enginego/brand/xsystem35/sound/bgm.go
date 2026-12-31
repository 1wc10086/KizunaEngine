// ALD 流式音乐与 CD 播放列表共用一条通道，对应上游 bgm.sdlmixer.c。
package sound

import (
	"bufio"
	"bytes"
	"os"
	"strconv"
	"strings"
)

type bgmInfo struct {
	length int
	loops  int
}

type bgmPlayback struct {
	no      int
	volume  int
	startMS int64
	endMS   int64
	path    string
	serial  uint32
}

// LoadBGI 读取 audio_meta.c 的 BGI 表。文件中的每个字节高低半字节互换。
func (m *Manager) LoadBGI(data []byte) {
	decoded := make([]byte, len(data))
	for i, value := range data {
		decoded[i] = value>>4 | value<<4
	}
	m.bgi = make(map[int]bgmInfo)
	scanner := bufio.NewScanner(bytes.NewReader(decoded))
	for records := 0; records < 100 && scanner.Scan(); {
		fields := strings.SplitN(scanner.Text(), ",", 6)
		if len(fields) < 5 {
			continue
		}
		var values [5]int
		valid := true
		for i := range values {
			value, err := strconv.Atoi(strings.TrimSpace(fields[i]))
			if err != nil {
				valid = false
				break
			}
			values[i] = value
		}
		if !valid || values[4] != -1 {
			continue
		}
		no := values[0]
		if _, exists := m.bgi[no]; !exists {
			m.bgi[no] = bgmInfo{length: values[3] / 441, loops: values[1]}
		}
		records++
	}
}

func (m *Manager) BGMMetadata(no int) (length, loop int) {
	info := m.bgi[no]
	return info.length, info.loops
}

// BGMSource 对应 musbgm_init。base 为 999 时，CD 音轨 2 读取 WA 的第 1000 项。
func (m *Manager) BGMSource(kind, base int) {
	m.bgmKind, m.bgmBase = kind, base
}

func (m *Manager) BGMPlay(no, fadeTime, volume, loop int) bool {
	m.BGMStop(0, 0)
	if m.load == nil || no <= 0 {
		return false
	}
	pcm := ParsePCM(m.load(m.bgmKind, no+m.bgmBase-1))
	if pcm == nil {
		return false
	}
	path := m.materializePCM(ChannelBGM, pcm)
	return m.startBGM(no, path, pcm, fadeTime, volume, loop)
}

func (m *Manager) BGMPlayFile(path string, loop int) bool {
	m.BGMStop(0, 0)
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	pcm := ParsePCM(data)
	if pcm == nil {
		return false
	}
	// 播放列表已经给出可直接交给宿主的路径，缓存仅用于归档里的资源。
	return m.startBGM(-1, path, pcm, 0, 100, loop)
}

func (m *Manager) startBGM(no int, path string, pcm *PCMData, fadeTime, volume, loop int) bool {
	if path == "" {
		return false
	}
	m.bgm = bgmPlayback{no: no, volume: volume, startMS: m.nowMS, path: path}
	if duration := pcm.DurationMS(); loop > 0 && duration > 0 {
		m.bgm.endMS = m.nowMS + int64(duration)*int64(loop)
	}
	event := Event{
		Kind: EventPlay, Channel: ChannelBGM, Path: path,
		Volume: m.bgmGain(), Loop: loop != 1, FadeMS: fadeTime * 10,
	}
	if event.Loop && pcm.HasLoop {
		event.LoopStartMS = uint32(int64(pcm.LoopStart) * 1000 / int64(pcm.SampleRate))
		event.LoopEndMS = uint32(int64(pcm.LoopEnd) * 1000 / int64(pcm.SampleRate))
		// 有限循环保留初始段、循环段和结束段的时间。
		if loop > 1 {
			loopMS := int64(pcm.LoopEnd-pcm.LoopStart) * 1000 / int64(pcm.SampleRate)
			m.bgm.endMS = m.nowMS + int64(pcm.DurationMS()) + loopMS*int64(loop-1)
		}
	}
	m.emit(event)
	m.bgm.serial = m.serial
	return true
}

// no 为 0 时停止任何曲目，对应 SACT 的 StopAll。
func (m *Manager) BGMStop(no, fadeTime int) {
	if !m.BGMPlaying(no) {
		return
	}
	if fadeTime > 0 {
		end := m.nowMS + int64(fadeTime)*10
		if m.bgm.endMS == 0 || end < m.bgm.endMS {
			m.bgm.endMS = end
		}
		m.emit(Event{Kind: EventFade, Channel: ChannelBGM, Stop: true, FadeMS: fadeTime * 10})
		return
	}
	m.emit(Event{Kind: EventStop, Channel: ChannelBGM})
	m.bgm = bgmPlayback{}
}

func (m *Manager) BGMFade(no, volume int) {
	if m.BGMPlaying(no) {
		m.bgm.volume = volume
		m.emit(Event{Kind: EventVolume, Channel: ChannelBGM, Volume: m.bgmGain()})
	}
}

func (m *Manager) bgmGain() float64 {
	return m.midiGainFor(max(0, min(100, m.bgm.volume)))
}

func (m *Manager) BGMPlaying(no int) bool {
	return m.bgm.no != 0 && (no == 0 || no == m.bgm.no)
}

func (m *Manager) BGMPosition(no int) int {
	if !m.BGMPlaying(no) {
		return 0
	}
	return int((m.nowMS - m.bgm.startMS) / 10)
}

// CompleteBGM 忽略播放器迟到的回执，同一路径可能刚被脚本重播。
func (m *Manager) CompleteBGM(path string, channel, serial uint32) {
	if channel != ChannelBGM || !m.BGMPlaying(0) || path != m.bgm.path ||
		(serial != 0 && serial != m.bgm.serial) {
		return
	}
	m.bgm = bgmPlayback{}
}
