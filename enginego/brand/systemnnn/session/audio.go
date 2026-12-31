package session

// SystemNNN 的音频不是普通文件：VAW/WGQ 是带 64 字节头的容器，VPK/VTB
// 是语音归档，真正的负载是 Ogg Vorbis 或裸 PCM。Flutter 的播放器只认
// 标准容器，所以宿主侧必须在把事件交给它之前把负载"物化"成 .ogg/.wav。
//
// 这里只做容器拆解与 PCM 包装，不解码、不混音：解码与播放仍归 Flutter。

import (
	"encoding/binary"
	"errors"
	"hash/fnv"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
	"kizuna/enginego/core"
)

// 音频事件种类，数值与 Dart 的 KzAudioKind 对齐。
const (
	audioKzBGM       uint32 = 0
	audioKzSE        uint32 = 1
	audioKzVoice     uint32 = 2
	audioKzStopBGM   uint32 = 3
	audioKzStopVoice uint32 = 4
	audioKzStopSE    uint32 = 5
	audioKzVolume    uint32 = 7
	audioKzStopAll   uint32 = 9
	audioKzPause     uint32 = 10
	audioKzResume    uint32 = 11
	seChannelBase    uint32 = 0x1000
	voiceChannelBase uint32 = 0x2000
	uiSoundChannel   uint32 = 0x3000
	audioKzNoTarget         = ^uint32(0)
)

// SystemNNN 音频操作码（与 game_audio.hpp / scriptcommand 表一致）。
const (
	opMusic         script.Word = 0x33330007
	opVoice         script.Word = 0x33330008
	opSound         script.Word = 0x33330009
	opNextFadeSE    script.Word = 0x33330066
	opNextFadeVoice script.Word = 0x33330067
	opVolumeSE      script.Word = 0x33330068
	opVolumeVoice   script.Word = 0x33330069
	opVolumeMusic   script.Word = 0x3333006a
	opSetVoiceFlag  script.Word = 0x3333006c
)

// audioMaterializer 把脚本音频事件解析成宿主可播放的文件。
//
// 资源索引（runtime.AudioAssets）与已物化文件都按需建立：
// 没有音频命令的作品不会为它付出扫描成本。
type audioMaterializer struct {
	root      string
	cacheDir  string
	assets    *nnnruntime.AudioAssets
	assetsErr error
	resolved  map[string]string
	failed    map[string]bool
}

func newAudioMaterializer(root, cacheDir string) *audioMaterializer {
	return &audioMaterializer{
		root:     root,
		cacheDir: cacheDir,
		resolved: make(map[string]string),
		failed:   make(map[string]bool),
	}
}

func (m *audioMaterializer) ensureAssets() (*nnnruntime.AudioAssets, error) {
	if m.assets != nil {
		return m.assets, nil
	}
	if m.assetsErr != nil {
		return nil, m.assetsErr
	}
	assets, err := nnnruntime.NewAudioAssets(m.root, 64<<20, nil)
	if err != nil {
		m.assetsErr = err
		return nil, err
	}
	m.assets = assets
	return assets, nil
}

// event 把一个脚本音频命令翻译成宿主事件。
//
// ok=false 表示这不是宿主该播放的事件（例如只改变淡入时长的命令）。
func (m *audioMaterializer) event(ev *script.SystemEvent) (core.AudioEvent, bool) {
	a := ev.Parameters
	switch ev.Opcode {
	case opMusic:
		if len(a) == 0 {
			return core.AudioEvent{}, false
		}
		switch id := a[0]; {
		case id == -1:
			return core.AudioEvent{Kind: audioKzStopBGM, Channel: 0}, true
		case id == -2:
			if len(a) < 2 {
				return core.AudioEvent{}, false
			}
			return core.AudioEvent{Kind: audioKzVolume, Channel: 0, Volume: gain(a[1])}, true
		case id > 0:
			path, ok := m.bgmPath(int(id))
			if !ok {
				return core.AudioEvent{}, false
			}
			return core.AudioEvent{Kind: audioKzBGM, Path: path, Loop: true, Channel: 0, Volume: gain(parameter(a, 2))}, true
		}
		return core.AudioEvent{}, false
	case opVoice:
		if len(a) < 2 {
			return core.AudioEvent{}, false
		}
		channel := voiceChannelBase + uint32(clampAudioChannel(a[1]))
		if a[0] == -1 {
			return core.AudioEvent{Kind: audioKzStopVoice, Channel: channel}, true
		}
		if a[0] < 0 || !ev.HasText {
			return core.AudioEvent{}, false
		}
		path, ok := m.voicePath(ev.Text)
		if !ok {
			return core.AudioEvent{}, false
		}
		return core.AudioEvent{Kind: audioKzVoice, Path: path, Channel: channel, Volume: gain(parameter(a, 2))}, true
	case opSound:
		if len(a) < 2 {
			return core.AudioEvent{}, false
		}
		channel := seChannelBase + uint32(clampAudioChannel(a[1]))
		if a[0] == -1 {
			return core.AudioEvent{Kind: audioKzStopSE, Channel: channel}, true
		}
		path, ok := m.sePath(int(a[0]), false)
		if !ok {
			return core.AudioEvent{}, false
		}
		return core.AudioEvent{Kind: audioKzSE, Path: path, Channel: channel, Volume: gain(parameter(a, 2))}, true
	case opVolumeVoice, opVolumeSE:
		if len(a) < 2 {
			return core.AudioEvent{}, false
		}
		base := seChannelBase
		if ev.Opcode == opVolumeVoice {
			base = voiceChannelBase
		}
		return core.AudioEvent{Kind: audioKzVolume, Channel: base + uint32(clampAudioChannel(a[0])), Volume: gain(a[1])}, true
	case opVolumeMusic:
		if len(a) < 1 {
			return core.AudioEvent{}, false
		}
		return core.AudioEvent{Kind: audioKzVolume, Channel: 0, Volume: gain(a[0])}, true
	default:
		// NEXTFADE 只影响后续淡入时长，SETVOICEFLAG 是进度位：都不产生播放。
		return core.AudioEvent{}, false
	}
}

// The platform maps channels globally, whereas the PC engine numbers each
// of BGM, SE and speech independently. Keep those namespaces disjoint.
func clampAudioChannel(value script.Value) script.Value { return min(0xfff, max(0, value)) }

func parameter(values []script.Value, index int) script.Value {
	if index < len(values) {
		return values[index]
	}
	return -9999
}

// gain 把 SystemNNN 的 -100..100 音量增量换算成 0..1 线性增益。
// -9999 表示命令没带音量参数，按原音量（1.0）处理。
func gain(delta script.Value) float64 {
	if delta == -9999 {
		return 1
	}
	value := 100 + float64(delta)
	if value < 0 {
		value = 0
	}
	if value > 100 {
		value = 100
	}
	return value / 100
}

func (m *audioMaterializer) bgmPath(id int) (string, bool) {
	assets, err := m.ensureAssets()
	if err != nil {
		return "", false
	}
	name, err := assets.BgmName(id)
	if err != nil || name == "" {
		return "", false
	}
	if path, ok := assets.Wgq[name]; ok {
		return m.materialize(path, 0, 0, true)
	}
	// MML 序列由多个 WGQ 片段组成；宿主无法把序列当单文件播放，
	// 暂时报缺失而不是随便播第一段（会截断整首 BGM）。
	return "", false
}

func (m *audioMaterializer) galleryMusicPath(name string) (string, bool) {
	assets, err := m.ensureAssets()
	if err != nil {
		return "", false
	}
	if path, ok := assets.Wgq[resource.FoldCP932(name)]; ok {
		return m.materialize(path, 0, 0, true)
	}
	if track := assets.BgmNumber(name); track > 0 {
		return m.bgmPath(track)
	}
	return "", false
}

func (m *audioMaterializer) voicePath(raw string) (string, bool) {
	assets, err := m.ensureAssets()
	if err != nil {
		return "", false
	}
	path, begin, end, err := assets.Speech(raw)
	if err != nil {
		return "", false
	}
	return m.materialize(path, begin, end, false)
}

func (m *audioMaterializer) sePath(id int, system bool) (string, bool) {
	assets, err := m.ensureAssets()
	if err != nil {
		return "", false
	}
	name, err := assets.SoundName(id)
	if system {
		name, err = assets.SystemSoundName(id)
	}
	if err != nil || name == "" {
		return "", false
	}
	if path, ok := assets.Se[name]; ok {
		return m.materialize(path, 0, 0, false)
	}
	if path, ok := assets.Sys[name]; ok {
		return m.materialize(path, 0, 0, false)
	}
	if path, ok := assets.Wgq[name]; ok {
		return m.materialize(path, 0, 0, true)
	}
	return "", false
}

// materialize 读取容器区间，拆出 Ogg 或包装成 WAV，并缓存到磁盘。
//
// begin/end 为 0 时表示整个文件（runtime.AudioAssets 对散盘文件就是这么返回的）。
func (m *audioMaterializer) materialize(path string, begin, end uint32, music bool) (string, bool) {
	if path == "" {
		return "", false
	}
	key := path + "@" + strconv.FormatUint(uint64(begin), 10) + ":" + strconv.FormatUint(uint64(end), 10)
	if cached, ok := m.resolved[key]; ok {
		return cached, true
	}
	if m.failed[key] {
		return "", false
	}
	fail := func() (string, bool) {
		m.failed[key] = true
		return "", false
	}
	file, err := os.Open(path)
	if err != nil {
		return fail()
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fail()
	}
	start, stop := int64(begin), int64(end)
	if stop <= start {
		start, stop = 0, info.Size()
	}
	if start < 0 || stop > info.Size() || stop-start > 64<<20 {
		return fail()
	}
	bytes := make([]byte, stop-start)
	if _, err := file.ReadAt(bytes, start); err != nil {
		return fail()
	}
	payload, ext, err := extractAudio(bytes, music)
	if err != nil {
		return fail()
	}
	if m.cacheDir == "" {
		// 没有可写缓存时只能返回原路径：松散 Ogg 文件仍可播放，
		// 容器负载则无法交给宿主，明确失败。
		if ext == ".ogg" && len(payload) == len(bytes) {
			m.resolved[key] = path
			return path, true
		}
		return fail()
	}
	dir := filepath.Join(m.cacheDir, "audio")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fail()
	}
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(key))
	hash.Write(payload[:min(len(payload), 4096)])
	out := filepath.Join(dir, strconv.FormatUint(hash.Sum64(), 16)+ext)
	if err := writeIfChanged(out, payload); err != nil {
		return fail()
	}
	m.resolved[key] = out
	return out, true
}

// extractAudio 识别负载：Ogg 页面原样保留；VAW 裸 PCM 补上标准 WAV 头。
func extractAudio(bytes []byte, music bool) ([]byte, string, error) {
	offset, err := wrapperOffset(bytes, music)
	if err != nil {
		return nil, "", err
	}
	if !music && len(bytes) > 57 && bytes[57] == '0' {
		if offset < 4 || offset > len(bytes) {
			return nil, "", errors.New("VAW 数据越界")
		}
		format := int(binary.LittleEndian.Uint16(bytes[84:]))
		channels := int(binary.LittleEndian.Uint16(bytes[86:]))
		rate := int(binary.LittleEndian.Uint32(bytes[88:]))
		align := int(binary.LittleEndian.Uint16(bytes[96:]))
		bits := int(binary.LittleEndian.Uint16(bytes[98:]))
		sampleBytes := bits / 8
		if format != 1 || channels < 1 || channels > 2 || rate <= 0 || rate > 192000 ||
			(bits != 8 && bits != 16 && bits != 24) || align != channels*sampleBytes {
			return nil, "", errors.New("VAW PCM 格式非法")
		}
		size := int(binary.LittleEndian.Uint32(bytes[offset-4:]))
		if size < 0 || size > len(bytes)-offset {
			return nil, "", errors.New("VAW PCM 长度非法")
		}
		wav, err := pcmToWAV(bytes[offset:offset+size], channels, rate, bits, align)
		if err != nil {
			return nil, "", err
		}
		return wav, ".wav", nil
	}
	if offset > len(bytes) || len(bytes)-offset < 4 || string(bytes[offset:offset+4]) != "OggS" {
		return nil, "", errors.New("不支持的音频负载")
	}
	return bytes[offset:], ".ogg", nil
}

// wrapperOffset 对应参考 audio_assets.cpp 的 wrapper_offset：
// 前 64 字节是容器头，其余偏移由 PACKTYPE/RIFF fmt 区块决定。
func wrapperOffset(bytes []byte, music bool) (int, error) {
	if len(bytes) < 68 {
		return 0, errors.New("音频容器被截断")
	}
	header := string(bytes[:64])
	at := 64
	if music {
		if bytes[57] == '2' {
			if len(bytes) < 84 {
				return 0, errors.New("WGQ PACKTYPE=2 头被截断")
			}
			extra := int(binary.LittleEndian.Uint32(bytes[80:]))
			if extra > len(bytes)-84 {
				return 0, errors.New("WGQ PACKTYPE=2 偏移非法")
			}
			at = 84 + extra
		} else if !strings.Contains(header, "PACKTYPE=6") || !strings.Contains(header, "OGG") {
			return 0, errors.New("WGQ 头非法")
		}
		return at, nil
	}
	if bytes[57] != '0' && bytes[57] != '2' {
		return 0, errors.New("不支持的 VAW PACKTYPE")
	}
	if len(bytes) < 108 || string(bytes[64:68]) != "RIFF" || string(bytes[72:76]) != "WAVE" ||
		string(bytes[76:80]) != "fmt " {
		return 0, errors.New("VAW RIFF/WAVE 头非法")
	}
	format := int(binary.LittleEndian.Uint32(bytes[80:]))
	if format < 16 || format > len(bytes)-92 || string(bytes[84+format:88+format]) != "data" {
		return 0, errors.New("VAW fmt/data 边界非法")
	}
	return 92 + format, nil
}

// pcmToWAV 把裸 PCM 包成标准 RIFF/WAVE。
// 保留原始位深与声道数：播放器能直接解 8/16/24 位 PCM，
// 在这里降成 16 位反而会引入一次无谓的全量拷贝。
func pcmToWAV(pcm []byte, channels, rate, bits, align int) ([]byte, error) {
	if len(pcm) == 0 || len(pcm)%align != 0 {
		return nil, errors.New("PCM 长度不是帧对齐的")
	}
	// 0xFFFFFFFF-36 在 32 位平台超过 int 上限，转 uint64 比较避免常量溢出。
	if uint64(len(pcm)) > uint64(0xFFFFFFFF-36) {
		return nil, errors.New("PCM 超过 WAV 长度域")
	}
	out := make([]byte, 44+len(pcm))
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:], uint32(36+len(pcm)))
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:], 16)
	binary.LittleEndian.PutUint16(out[20:], 1)
	binary.LittleEndian.PutUint16(out[22:], uint16(channels))
	binary.LittleEndian.PutUint32(out[24:], uint32(rate))
	binary.LittleEndian.PutUint32(out[28:], uint32(rate*align))
	binary.LittleEndian.PutUint16(out[32:], uint16(align))
	binary.LittleEndian.PutUint16(out[34:], uint16(bits))
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:], uint32(len(pcm)))
	copy(out[44:], pcm)
	return out, nil
}

func writeIfChanged(path string, payload []byte) error {
	if old, err := os.ReadFile(path); err == nil && len(old) == len(payload) {
		same := true
		for i := range old {
			if old[i] != payload[i] {
				same = false
				break
			}
		}
		if same {
			return nil
		}
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".audio-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	if _, err := temp.Write(payload); err != nil {
		temp.Close()
		os.Remove(name)
		return err
	}
	if err := temp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}
