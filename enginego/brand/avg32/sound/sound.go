// Package sound 是 AVG32 的音频系统（对应 Rust crates/avg32/src/sound.rs）。
//
// 架构约定:声音的**播放**由 Flutter 的音频宿主完成,Go 只保留原引擎的状态机
// （播放中/停止/音量/等待条件）并发出 AudioEvent。原版里 kira 直接在 Go 侧
// 播放,这里把每个通道的 "handle" 换成"播放状态 + 事件":
//   - 散盘文件直接给出绝对路径;
//   - 封包内的 WAV、KOEPAC 语音、AFS/ADX 语音和 CD-DA 音轨需要先解码成标准
//     WAV,写到会话的媒体临时目录,再把路径交给宿主。
//
// 解码代码（WAV 解析、KOEPAC DPCM、ADX、CD 音轨）与 Rust 版一一对应,因为它们
// 决定玩家听到的内容;真正被替换掉的只有 kira 的播放调用。
package sound

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"kizuna/enginego/brand/avg32/ini"
	"kizuna/enginego/brand/avg32/resource"
)

// 通道编号与 Rust 版一致。
const (
	ChannelBGM = 0
	ChannelWAV = 1
	ChannelKOE = 2
	ChannelSE  = 3
)

// 与 Flutter 的 KzAudioKind 对齐的事件类型。
const (
	EventBGM       = 0 // 开始播放 BGM
	EventSE        = 1 // 播放音效
	EventVoice     = 2 // 播放语音
	EventStopBGM   = 3
	EventStopVoice = 4
	EventStopSE    = 5
	EventVolume    = 7
	EventFadeOut   = 8
	EventStopAll   = 9
)

// Event 是一条交给宿主的音频动作。
type Event struct {
	Kind    int32
	Path    string // 要播放的文件(已解出的资源写到临时目录)
	Name    string // 逻辑名(日志/排查用)
	Loop    bool
	Volume  float64
	FadeMS  uint32
	Channel int32 // -1 表示无通道
	Serial      uint32
	LoopStartMS uint32
	LoopEndMS   uint32
}

// Clip 保存供宿主播放的 WAV 或从 WAVE 容器取出的 MP3。
type Clip struct {
	WAV       []byte
	MP3       []byte
	LoopStart int // 循环起点在 PCM 载荷里的字节偏移;-1 表示无
	ByteRate  uint32
	converted bool
	// DurationMS 是按载荷长度算出的时长;0 表示未知。
	DurationMS uint64
}

type koeEntry struct {
	id       int32
	blocks   int
	position uint32
	rate     uint32
	end      uint32
}

type cdTrack struct {
	image       string
	firstSector int
	sectorCount int
}

// handle 替代 kira 的播放句柄:记录谁在播、播什么、何时自然结束。
type handle struct {
	serial  uint32
	path    string
	name    string
	looped  bool
	playing bool
	// eventKey 是宿主侧的播放键(停止/音量事件必须带同一个键)。
	eventKey int32
	// endsAt 是自然结束的引擎时钟(毫秒);0 表示"不知道",靠宿主通知或停止。
	endsAt uint64
}

// Sound 是音频状态机。
type Sound struct {
	gameRoot string
	mediaDir string
	silent   bool

	bgm     *handle
	bgmName string
	bgmLoop bool
	waves   map[int32]*handle
	koe     *handle
	se      *handle
	movie   *handle

	koeEnabled bool
	// Volumes/Muted 是四个通道(0-255)的音量与静音状态:BGM、WAV、KOE、SE。
	Volumes [4]int32
	Muted   [4]bool

	koeTables map[int32][]koeEntry
	cdTracks  map[int]cdTrack
	events    []Event
	serial    uint32
	now       uint64
}

// New 建一个会发事件的音频状态机。
func New(gameRoot string) *Sound {
	return &Sound{
		gameRoot:   gameRoot,
		waves:      make(map[int32]*handle),
		koeEnabled: true,
		Volumes:    [4]int32{255, 255, 255, 255},
		koeTables:  make(map[int32][]koeEntry),
	}
}

// Silent 建一个不发事件的实例(无头工具与测试)。
func Silent(gameRoot string) *Sound {
	s := New(gameRoot)
	s.silent = true
	return s
}

// SetMediaDir 指定解出的音频写到哪里。会话通常传缓存目录下的 media 子目录;
// 为空时退回系统临时目录。
func (s *Sound) SetMediaDir(dir string) { s.mediaDir = dir }

// SetNow 更新引擎时钟(毫秒),用于判定有已知时长的通道是否播完。
func (s *Sound) SetNow(now uint64) { s.now = now }

// Update 让已知时长的通道按时结束。宿主不回调 AudioDone 时也要能解除等待。
func (s *Sound) Update(now uint64) {
	s.now = now
	expire := func(h **handle) {
		if *h != nil && (*h).playing && (*h).endsAt != 0 && now >= (*h).endsAt {
			(*h).playing = false
		}
	}
	expire(&s.bgm)
	expire(&s.koe)
	expire(&s.se)
	expire(&s.movie)
	for _, h := range s.waves {
		if h.playing && h.endsAt != 0 && now >= h.endsAt {
			h.playing = false
		}
	}
}

// DrainEvents 取走自上次调用以来产生的事件。
func (s *Sound) DrainEvents() []Event {
	events := s.events
	s.events = nil
	return events
}

func (s *Sound) emit(event Event) {
	if s.silent {
		return
	}
	s.events = append(s.events, event)
}

// HasDevice 在现代宿主上恒为 true:播放设备由 Flutter 提供。
func (s *Sound) HasDevice() bool { return true }

// Volume 返回通道的混合增益 0..1。
func (s *Sound) Volume(channel int) float64 {
	if channel < 0 || channel >= 4 {
		return 1
	}
	if s.Muted[channel] {
		return 0
	}
	volume := s.Volumes[channel]
	if volume < 0 {
		volume = 0
	}
	if volume > 255 {
		volume = 255
	}
	return float64(volume) / 255
}

// mediaPath 把解出的字节写到媒体目录并返回绝对路径。
//
// 文件名带序号，完成回调可以区分同一通道前后两次播放。
func (s *Sound) mediaPath(serial uint32, name string, clip *Clip) (string, error) {
	extension, encoded := ".wav", clip.WAV
	if clip.MP3 != nil {
		extension, encoded = ".mp3", clip.MP3
	}
	dir := s.mediaDir
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	safe := make([]byte, 0, len(name))
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			safe = append(safe, c)
		} else {
			safe = append(safe, '_')
		}
	}
	path := filepath.Join(dir, fmt.Sprintf("avg32-%08d-%s%s", serial, safe, extension))
	if err := os.WriteFile(path, encoded, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// start 登记一个正在播放的句柄并发播放事件。
//
// eventChannel 是宿主侧的播放键:同一个键上的新声音会替换旧的,停止事件
// 也必须带同一个键,否则宿主会在错误的通道上停音(例如停止语音却停掉 BGM)。
func (s *Sound) start(clip *Clip, looped bool, channel int, fadeInMS uint32, name, path string, eventChannel int32) *handle {
	if clip == nil {
		return nil
	}
	s.serial++
	h := &handle{
		serial:   s.serial,
		path:     path,
		name:     name,
		looped:   looped,
		playing:  true,
		eventKey: eventChannel,
	}
	if !looped && clip.DurationMS > 0 {
		h.endsAt = s.now + clip.DurationMS
	}
	kind := EventSE
	switch channel {
	case ChannelBGM:
		kind = EventBGM
	case ChannelKOE:
		kind = EventVoice
	case ChannelSE:
		kind = EventSE
	default:
		kind = EventSE
	}
	event := Event{
		Kind:    int32(kind),
		Path:    path,
		Name:    name,
		Loop:    looped,
		Volume:  s.Volume(channel),
		FadeMS:  fadeInMS,
		Channel: eventChannel,
		Serial:  h.serial,
	}
	if looped && clip.LoopStart > 0 {
		// DSTRACK encodes the loop point in PCM bytes. The host's existing
		// audio protocol represents loop regions in milliseconds.
		from := durationMS(clip.LoopStart, clip.ByteRate)
		if from < clip.DurationMS && clip.DurationMS <= uint64(^uint32(0)) {
			event.LoopStartMS = uint32(from)
			event.LoopEndMS = uint32(clip.DurationMS)
		}
	}
	s.emit(event)
	return h
}

func (s *Sound) stop(h **handle, fadeMS uint32, stopKind int32, eventChannel int32) {
	if *h == nil {
		return
	}
	current := *h
	current.playing = false
	if stopKind >= 0 {
		s.emit(Event{
			Kind:    stopKind,
			Name:    current.name,
			FadeMS:  fadeMS,
			Channel: eventChannel,
			Serial:  current.serial,
		})
	}
	*h = nil
}

// NotifyCompleted 由会话在宿主报告播放完成时调用(AudioNotifier)。
func (s *Sound) NotifyCompleted(file string, voice bool, channel, serial uint32) {
	clear := func(h *handle) {
		if h == nil {
			return
		}
		if serial != 0 && h.serial == serial {
			h.playing = false
		} else if serial == 0 && file != "" && h.path == file {
			h.playing = false
		}
	}
	if voice {
		clear(s.koe)
		return
	}
	clear(s.bgm)
	clear(s.se)
	for _, h := range s.waves {
		clear(h)
	}
}

// ---- BGM -------------------------------------------------------------------

// CurrentBgm 返回当前 BGM 名。
func (s *Sound) CurrentBgm() string { return s.bgmName }

// BgmPlaying 报告 BGM 通道是否在播。
func (s *Sound) BgmPlaying() bool { return s.bgm != nil && s.bgm.playing }

// BgmPlay 开始播放 BGM(可淡入)。
func (s *Sound) BgmPlay(config *ini.Ini, resources *resource.Resources, name string, looped bool, fadeInMS uint32) {
	s.BgmStop(0)
	s.bgmName = name
	s.bgmLoop = looped
	clip, path, ok := s.bgmClip(config, resources, name)
	if !ok {
		return
	}
	s.bgm = s.start(clip, looped, ChannelBGM, fadeInMS, name, path, 0)
}

// BgmStop 停止 BGM。
func (s *Sound) BgmStop(fadeMS uint32) {
	s.stop(&s.bgm, fadeMS, EventStopBGM, 0)
	s.bgmName = ""
	s.bgmLoop = false
}

// bgmClip 解析 BGM 来源并返回可播放的 WAV 与路径。
func (s *Sound) bgmClip(config *ini.Ini, resources *resource.Resources, name string) (*Clip, string, bool) {
	if config.MusicType == 2 {
		var track *ini.DsTrack
		for i := range config.Dsound {
			if config.Dsound[i].Name == name {
				track = &config.Dsound[i]
				break
			}
		}
		if track == nil {
			return nil, "", false
		}
		path := findFile(s.gameRoot, config.BgmDir, track.File+".WAV")
		if path == "" {
			return nil, "", false
		}
		bytes, err := os.ReadFile(path)
		if err != nil {
			return nil, "", false
		}
		clip, err := WavClip(bytes, config.MusicLinear != 0)
		if err != nil {
			return nil, "", false
		}
		if track.CutSize > 0 {
			cut := int(track.CutSize)
			if config.MusicLinear != 0 {
				clip.LoopStart = cut / 2 * 2
			} else {
				clip.LoopStart = cut
			}
		}
		if clip.converted {
			path, err = s.mediaPath(s.serial+1, name, clip)
			if err != nil {
				return nil, "", false
			}
		}
		return clip, path, true
	}
	// CD-DA:名字经 #CDTRACK 映射到音轨号。
	track := -1
	for number, trackName := range config.CD {
		if trackName == name {
			track = number
			break
		}
	}
	if track < 0 {
		if parsed, err := strconv.Atoi(strings.TrimSpace(name)); err == nil {
			track = parsed
		}
	}
	if track < 0 {
		return nil, "", false
	}
	candidates := []string{
		fmt.Sprintf("%s.WAV", name),
		fmt.Sprintf("%s.OGG", name),
		fmt.Sprintf("TRACK%02d.WAV", track),
		fmt.Sprintf("TRACK%02d.OGG", track),
		fmt.Sprintf("%02d.WAV", track),
		fmt.Sprintf("%02d.OGG", track),
	}
	for _, candidate := range candidates {
		path := findFile(s.gameRoot, config.BgmDir, candidate)
		if path == "" {
			path = findFile(s.gameRoot, "BGM", candidate)
		}
		if path == "" {
			continue
		}
		bytes, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if clip, err := WavClip(bytes, false); err == nil {
			if clip.converted {
				path, err = s.mediaPath(s.serial+1, name, clip)
				if err != nil {
					continue
				}
			}
			return clip, path, true
		}
		// 非 WAV(OGG 等)交给宿主按扩展名解码,不需要在 Go 侧转码。
		return &Clip{WAV: bytes}, path, true
	}
	if bytes, err := resources.Read("BGM", name); err == nil {
		if clip, err := WavClip(bytes, false); err == nil {
			path, _ := s.mediaPath(s.serial+1, name, clip)
			return clip, path, true
		}
	}
	if s.cdTracks == nil {
		s.cdTracks = discoverCDTracks(s.gameRoot)
	}
	if cd, ok := s.cdTracks[track]; ok {
		if clip, err := decodeCDTrack(cd); err == nil {
			path, _ := s.mediaPath(s.serial+1, fmt.Sprintf("cd%02d", track), clip)
			return clip, path, true
		}
	}
	return nil, "", false
}

// ---- WAV -------------------------------------------------------------------

// WavPlay 播放音效(可循环,可指定通道)。
func (s *Sound) WavPlay(config *ini.Ini, resources *resource.Resources, name string, looped bool, channel *int32) {
	key := int32(-1)
	if channel != nil {
		key = *channel
	}
	if existing, ok := s.waves[key]; ok {
		existing.playing = false
		s.emit(Event{Kind: EventStopSE, Channel: wavEventKey(key), Serial: existing.serial})
		delete(s.waves, key)
	}
	bytes, err := resources.Read("WAV", name)
	if err != nil {
		return
	}
	clip, err := WavClip(bytes, config.WavLinear != 0)
	if err != nil {
		return
	}
	path, err := s.mediaPath(s.serial+1, name, clip)
	if err != nil {
		return
	}
	if h := s.start(clip, looped, ChannelWAV, 0, name, path, wavEventKey(key)); h != nil {
		s.waves[key] = h
	}
}

// wavEventKey 是 WAV 在宿主侧的播放键。
//
// 没有指定通道的 WAV(脚本最常见)在 Rust 里共用 map key -1;宿主不能收到
// Channel=-1,否则停止它会清空整个效果槽(连 SE 一起停)。用一个远离正常
// 通道号的哨兵值,既保持"无通道 WAV 互相替换"的原语义,又不误伤 SE。
const wavEventKeyNoChannel int32 = 0x40000000

func wavEventKey(key int32) int32 {
	if key < 0 {
		return wavEventKeyNoChannel
	}
	return key
}

// WavStop 停止指定通道或全部 WAV。
func (s *Sound) WavStop(channel *int32) {
	if channel != nil {
		if existing, ok := s.waves[*channel]; ok {
			existing.playing = false
			s.emit(Event{Kind: EventStopSE, Channel: wavEventKey(*channel), Serial: existing.serial})
			delete(s.waves, *channel)
		}
		return
	}
	for key, existing := range s.waves {
		existing.playing = false
		s.emit(Event{Kind: EventStopSE, Channel: wavEventKey(key), Serial: existing.serial})
	}
	s.waves = make(map[int32]*handle)
}

// WavPlaying 报告是否有 WAV 在播。
func (s *Sound) WavPlaying() bool {
	for _, h := range s.waves {
		if h.playing {
			return true
		}
	}
	return false
}

// SePlay 播放 `#SE.nnn`,占用独立通道,不会打断环境音循环。
func (s *Sound) SePlay(config *ini.Ini, resources *resource.Resources, index int32) {
	if index < 0 || int(index) >= len(config.SE) {
		return
	}
	name := config.SE[index]
	if name == "" {
		return
	}
	bytes, err := resources.Read("WAV", name)
	if err != nil {
		return
	}
	clip, err := WavClip(bytes, config.WavLinear != 0)
	if err != nil {
		return
	}
	path, err := s.mediaPath(s.serial+1, name, clip)
	if err != nil {
		return
	}
	if s.se != nil {
		s.emit(Event{Kind: EventStopSE, Channel: ChannelSE, Serial: s.se.serial})
	}
	s.se = s.start(clip, false, ChannelSE, 0, name, path, ChannelSE)
}

// ---- KOE -------------------------------------------------------------------

// KoeEnable 开关语音。
func (s *Sound) KoeEnable(enabled bool) { s.koeEnabled = enabled }

// KoePlaying 报告语音是否在播。
func (s *Sound) KoePlaying() bool { return s.koe != nil && s.koe.playing }

// KoeStop 停止语音。
func (s *Sound) KoeStop() {
	s.stop(&s.koe, 0, EventStopVoice, ChannelKOE)
}

// KoePlay 播放语音:id 打包了封包(Z###)和条目号。
//
// 版本 >= 1714 时是 id/100000 与 id%100000,旧版是 /10000 与 %10000。这个
// 基数差别是原版 #KOE_DOUBLE_PAC 的遗留,不能统一。
func (s *Sound) KoePlay(config *ini.Ini, version int32, id int32) {
	s.KoeStop()
	if !s.koeEnabled {
		return
	}
	var archive, entry int32
	if version >= 1714 {
		archive, entry = id/100_000, id%100_000
	} else {
		archive, entry = id/10_000, id%10_000
	}
	clip, path, ok := s.koeFromPac(config, archive, entry)
	if !ok {
		clip, path, ok = s.koeFromWav(config, archive, entry)
	}
	if !ok {
		if decoded, err := DecodeAFSVoice(s.gameRoot, uint32(id)); err == nil {
			clip = decoded
			path, _ = s.mediaPath(s.serial+1, fmt.Sprintf("voice%08x", uint32(id)), clip)
			ok = true
		}
	}
	if ok {
		s.koe = s.start(clip, false, ChannelKOE, 0, fmt.Sprintf("%d", id), path, ChannelKOE)
	}
}

func (s *Sound) koeFromPac(config *ini.Ini, archive, entry int32) (*Clip, string, bool) {
	path := findFile(s.gameRoot, config.KoeDir, fmt.Sprintf("Z%03d.KOE", archive))
	if path == "" {
		return nil, "", false
	}
	if _, ok := s.koeTables[archive]; !ok {
		table, err := readKoeTable(path)
		if err != nil {
			return nil, "", false
		}
		s.koeTables[archive] = table
	}
	var found *koeEntry
	for i := range s.koeTables[archive] {
		if s.koeTables[archive][i].id == entry {
			found = &s.koeTables[archive][i]
			break
		}
	}
	if found == nil {
		return nil, "", false
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return nil, "", false
	}
	pcm, err := decodeKoeEntry(bytes, *found)
	if err != nil {
		return nil, "", false
	}
	clip := pcmClip(found.rate, 1, pcm)
	media, err := s.mediaPath(s.serial+1, fmt.Sprintf("koe%03d-%05d", archive, entry), &clip)
	if err != nil {
		return nil, "", false
	}
	return &clip, media, true
}

func (s *Sound) koeFromWav(config *ini.Ini, archive, entry int32) (*Clip, string, bool) {
	name := fmt.Sprintf("Z%03d%04d.WAV", archive, entry)
	path := findFile(s.gameRoot, fmt.Sprintf("%s/V/%03d", config.KoeDir, archive), name)
	if path == "" {
		path = findFile(s.gameRoot, config.KoeDir, name)
	}
	if path == "" {
		return nil, "", false
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return nil, "", false
	}
	clip, err := WavClip(bytes, config.KoeLinear != 0)
	if err != nil {
		return nil, "", false
	}
	if clip.converted {
		path, err = s.mediaPath(s.serial+1, name, clip)
		if err != nil {
			return nil, "", false
		}
	}
	return clip, path, true
}

// ---- movie ------------------------------------------------------------------

const movieAudioKey int32 = 0x40000001

// MoviePlayPCM 把 AVI 的 PCM 音轨交给设备音频后端。独立播放键保证停止影片
// 时环境音、语音以及脚本原有的 SE 通道可以继续播放。
func (s *Sound) MoviePlayPCM(rate uint32, channels, bits uint16, pcm []byte) error {
	s.MovieStop()
	if s.silent || len(pcm) == 0 {
		return nil
	}
	if rate == 0 || channels == 0 || channels > 8 || bits == 0 || bits > 32 || bits%8 != 0 {
		return errors.New("avg32: invalid movie PCM format")
	}
	byteRate := rate * uint32(channels) * uint32(bits/8)
	clip := &Clip{
		WAV:        wrapPCMAsWav(rate, channels, bits, pcm),
		ByteRate:   byteRate,
		LoopStart:  -1,
		DurationMS: durationMS(len(pcm), byteRate),
	}
	path, err := s.mediaPath(s.serial+1, "movie", clip)
	if err != nil {
		return err
	}
	s.movie = s.start(clip, false, ChannelWAV, 0, "movie", path, movieAudioKey)
	return nil
}

func (s *Sound) MovieStop() {
	s.stop(&s.movie, 0, EventStopSE, movieAudioKey)
}

// ---- volume ------------------------------------------------------------------

// SetVolume 设置通道音量并通知宿主。
func (s *Sound) SetVolume(channel int, volume int32) {
	if channel < 0 || channel >= 4 {
		return
	}
	s.Volumes[channel] = clamp(volume, 0, 255)
	s.applyVolume(channel)
}

// SetMute 设置通道静音。
func (s *Sound) SetMute(channel int, muted bool) {
	if channel < 0 || channel >= 4 {
		return
	}
	s.Muted[channel] = muted
	s.applyVolume(channel)
	if channel == ChannelKOE {
		s.koeEnabled = !muted
	}
}

func (s *Sound) applyVolume(channel int) {
	volume := s.Volume(channel)
	emit := func(h *handle) {
		if h == nil {
			return
		}
		s.emit(Event{Kind: EventVolume, Volume: volume, Channel: h.eventKey, Serial: h.serial})
	}
	// 原版把新音量应用到该通道上**所有**正在播的句柄;宿主按播放键逐个改,
	// 所以必须为每个句柄各发一条,而不是只发一个通道号。
	switch channel {
	case ChannelBGM:
		emit(s.bgm)
	case ChannelKOE:
		emit(s.koe)
	case ChannelSE:
		emit(s.se)
	default:
		for _, h := range s.waves {
			emit(h)
		}
		emit(s.movie)
	}
}

// StopAll 停止全部声音。
func (s *Sound) StopAll() {
	s.BgmStop(0)
	s.WavStop(nil)
	s.KoeStop()
	s.MovieStop()
}

// ---- 解复用/解码 ---------------------------------------------------------------

// FindFile 在 root 下逐段大小写不敏感地查找 dir/name(dir 可含 /)。
func FindFile(root, dir, name string) string { return findFile(root, dir, name) }

func findFile(root, dir, name string) string {
	current := root
	for _, component := range strings.FieldsFunc(dir, func(r rune) bool {
		return r == '/' || r == '\\' || r == ':'
	}) {
		next, ok := resource.FindComponent(current, component)
		if !ok {
			return ""
		}
		current = next
	}
	path, ok := resource.FindComponent(current, name)
	if !ok {
		return ""
	}
	return path
}

// linearSample 是 AVG32 的"伪 8 位"样本展开:二次曲线而不是简单 ×256。
func linearSample(b byte) int16 {
	value := int32(b) - 0x80
	return int16(value * 2 * abs32(value))
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// WavClip 解析 RIFF WAVE(扫描 data 块),linear 时把伪线性 8 位 PCM 展开成 16 位。
func WavClip(bytes []byte, linear bool) (*Clip, error) {
	if len(bytes) < 44 || string(bytes[0:4]) != "RIFF" || string(bytes[8:12]) != "WAVE" {
		return nil, errors.New("avg32: not a RIFF WAVE file")
	}
	at := 12
	var format []byte
	var data []byte
	var sampleCount uint32
	for at+8 <= len(bytes) {
		id := string(bytes[at : at+4])
		size := int(binary.LittleEndian.Uint32(bytes[at+4 : at+8]))
		body := at + 8
		end := body + size
		if end > len(bytes) {
			end = len(bytes)
		}
		if id == "fmt " && end-body >= 16 {
			format = bytes[body:end]
		} else if id == "fact" && end-body >= 4 {
			sampleCount = binary.LittleEndian.Uint32(bytes[body : body+4])
		} else if id == "data" {
			data = bytes[body:end]
			break
		}
		at = body + size + size&1
	}
	if format == nil {
		return nil, errors.New("avg32: WAVE file has no fmt chunk")
	}
	if data == nil {
		return nil, errors.New("avg32: WAVE file has no data chunk")
	}
	tag := binary.LittleEndian.Uint16(format)
	channels := uint32(binary.LittleEndian.Uint16(format[2:]))
	rate := binary.LittleEndian.Uint32(format[4:])
	bits := uint32(binary.LittleEndian.Uint16(format[14:]))
	if tag == 0x55 {
		// 两款汉化版把 MP3 帧装进 RIFF WAVE。保留压缩帧，由已有的
		// MP3 后端解码；把它们写成 PCM 会产生噪声和错误的等待时长。
		byteRate := binary.LittleEndian.Uint32(format[8:])
		duration := durationMS(len(data), byteRate)
		if rate != 0 && sampleCount != 0 {
			duration = uint64(sampleCount) * 1000 / uint64(rate)
		}
		return &Clip{
			MP3: data, LoopStart: -1, ByteRate: byteRate, DurationMS: duration, converted: true,
		}, nil
	}
	if tag != 1 {
		return nil, fmt.Errorf("avg32: unsupported WAVE format %#x", tag)
	}
	if bits == 8 && linear {
		pcm := make([]int16, len(data))
		for i, b := range data {
			pcm[i] = linearSample(b)
		}
		clip := pcmClip(rate, uint16(channels), pcm)
		clip.converted = true
		return &clip, nil
	}
	block := max(channels, 1) * max(bits, 8) / 8
	return &Clip{
		WAV:        wrapPCMAsWav(rate, uint16(channels), uint16(bits), data),
		LoopStart:  -1,
		ByteRate:   rate * block,
		DurationMS: durationMS(len(data), rate*block),
	}, nil
}

func durationMS(bytes int, byteRate uint32) uint64 {
	if byteRate == 0 {
		return 0
	}
	return uint64(bytes) * 1000 / uint64(byteRate)
}

func pcmClip(rate uint32, channels uint16, samples []int16) Clip {
	bytes := make([]byte, 0, len(samples)*2)
	for _, sample := range samples {
		bytes = append(bytes, byte(uint16(sample)), byte(uint16(sample)>>8))
	}
	byteRate := rate * uint32(max(channels, 1)) * 2
	return Clip{
		WAV:        wrapPCMAsWav(rate, channels, 16, bytes),
		LoopStart:  -1,
		ByteRate:   byteRate,
		DurationMS: durationMS(len(bytes), byteRate),
	}
}

// WrapPCMAsWav 给裸 PCM 加标准 44 字节 WAV 头。
func WrapPCMAsWav(sampleRate uint32, channels, bitsPerSample uint16, data []byte) []byte {
	return wrapPCMAsWav(sampleRate, channels, bitsPerSample, data)
}

func wrapPCMAsWav(sampleRate uint32, channels, bitsPerSample uint16, data []byte) []byte {
	blockAlign := uint16(max(channels, 1)) * (max(bitsPerSample, 8) / 8)
	wav := make([]byte, 0, 44+len(data))
	wav = append(wav, "RIFF"...)
	wav = binary.LittleEndian.AppendUint32(wav, uint32(36+len(data)))
	wav = append(wav, "WAVEfmt "...)
	wav = binary.LittleEndian.AppendUint32(wav, 16)
	wav = binary.LittleEndian.AppendUint16(wav, 1)
	wav = binary.LittleEndian.AppendUint16(wav, channels)
	wav = binary.LittleEndian.AppendUint32(wav, sampleRate)
	wav = binary.LittleEndian.AppendUint32(wav, sampleRate*uint32(blockAlign))
	wav = binary.LittleEndian.AppendUint16(wav, blockAlign)
	wav = binary.LittleEndian.AppendUint16(wav, bitsPerSample)
	wav = append(wav, "data"...)
	wav = binary.LittleEndian.AppendUint32(wav, uint32(len(data)))
	wav = append(wav, data...)
	return wav
}

// readKoeTable 读 KOEPAC 目录。
func readKoeTable(path string) ([]koeEntry, error) {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(bytes) < 32 || string(bytes[0:6]) != "KOEPAC" {
		return nil, fmt.Errorf("avg32: %s is not a KOEPAC archive", path)
	}
	count := int(leU32(bytes, 16))
	rate := leU32(bytes, 24)
	if rate == 0 {
		rate = 22_050
	}
	if count == 0 || count >= 1024 {
		return nil, fmt.Errorf("avg32: KOEPAC entry count %d is out of range", count)
	}
	if 32+count*8 > len(bytes) {
		return nil, errors.New("avg32: truncated KOEPAC table")
	}
	entries := make([]koeEntry, 0, count)
	for index := 0; index < count; index++ {
		at := 32 + index*8
		id := int32(int16(binary.LittleEndian.Uint16(bytes[at : at+2])))
		blocks := int(binary.LittleEndian.Uint16(bytes[at+2 : at+4]))
		position := leU32(bytes, at+4)
		entries = append(entries, koeEntry{id: id, blocks: blocks, position: position, rate: rate})
	}
	fileEnd := uint32(len(bytes))
	for index := 0; index < count; index++ {
		if index+1 < count {
			entries[index].end = entries[index+1].position
		} else {
			entries[index].end = fileEnd
		}
	}
	return entries, nil
}

// decodeKoeEntry 是 KOEPAC 的 DPCM 解码器。
func decodeKoeEntry(bytes []byte, entry koeEntry) ([]int16, error) {
	tableAt := int(entry.position)
	sizes := make([]int, 0, entry.blocks)
	for block := 0; block < entry.blocks; block++ {
		at := tableAt + block*2
		if at+2 > len(bytes) {
			return nil, errors.New("avg32: truncated KOE block table")
		}
		sizes = append(sizes, int(binary.LittleEndian.Uint16(bytes[at:at+2])))
	}
	dataAt := tableAt + entry.blocks*2
	total := 0
	for _, size := range sizes {
		total += size
	}
	if total > int(entry.end-uint32(entry.position)) {
		return nil, fmt.Errorf("avg32: KOE entry %d is larger than its archive slot", entry.id)
	}
	if dataAt+total > len(bytes) {
		return nil, errors.New("avg32: truncated KOE sample data")
	}
	data := bytes[dataAt : dataAt+total]
	delta := func(code byte) byte {
		n := uint32(code >> 1)
		if code&1 != 0 {
			n ^= 0xff
		}
		return byte((256 - n) & 0xff)
	}
	output := make([]int16, 0)
	at := 0
	for _, size := range sizes {
		switch size {
		case 0:
			for i := 0; i < 0x400; i++ {
				output = append(output, 0)
			}
		case 0x400:
			for i := 0; i < 0x400; i++ {
				output = append(output, linearSample(data[at+i]))
			}
			at += 0x400
		default:
			if at+size > len(data) {
				return nil, errors.New("avg32: truncated KOE block")
			}
			block := data[at : at+size]
			nibble := func(index int) byte {
				if index>>1 >= len(block) {
					return 0
				}
				return (block[index>>1] >> ((index & 1) << 2)) & 15
			}
			sample := byte(0)
			index := 0
			for index < size*2 {
				code := nibble(index)
				index++
				if code == 15 {
					code = nibble(index) | (nibble(index+1) << 4)
					index += 2
				}
				sample = sample + delta(code)
				output = append(output, linearSample(sample))
			}
			at += size
		}
	}
	return output, nil
}

// DecodeAFSVoice 读 AFS 里的 CRI ADX 语音(AIR 的 Dreamcast 语音补丁)。
func DecodeAFSVoice(gameRoot string, voiceID uint32) (*Clip, error) {
	group := (voiceID >> 16) & 0xff
	index := uint64(voiceID & 0xffff)
	name := fmt.Sprintf("VOICE%02d.AFS", group)
	path := ""
	for _, directory := range AFSDirectories(gameRoot) {
		if found := findFile(directory, "", name); found != "" {
			path = found
			break
		}
	}
	if path == "" {
		return nil, fmt.Errorf("%s not found", name)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	header := make([]byte, 8)
	if _, err := file.Read(header); err != nil {
		return nil, err
	}
	if string(header[:3]) != "AFS" {
		return nil, fmt.Errorf("AVG32 voice archive %s is not AFS", path)
	}
	count := uint64(binary.LittleEndian.Uint32(header[4:8]))
	if index >= count {
		return nil, fmt.Errorf("AVG32 voice %#x is outside %d entries", voiceID, count)
	}
	entry := make([]byte, 8)
	if _, err := file.Seek(int64(8+index*8), 0); err != nil {
		return nil, err
	}
	if _, err := file.Read(entry); err != nil {
		return nil, err
	}
	offset := binary.LittleEndian.Uint32(entry[:4])
	length := binary.LittleEndian.Uint32(entry[4:])
	adx := make([]byte, length)
	if _, err := file.Seek(int64(offset), 0); err != nil {
		return nil, err
	}
	if _, err := file.Read(adx); err != nil {
		return nil, errors.New("AVG32 AFS entry lies outside archive")
	}
	rate, pcm, err := decodeADX(adx)
	if err != nil {
		return nil, err
	}
	clip := pcmClip(rate, 1, pcm)
	return &clip, nil
}

func decodeADX(adx []byte) (uint32, []int16, error) {
	if len(adx) < 4 || adx[0] != 0x80 || adx[1] != 0x00 {
		return 0, nil, errors.New("AVG32 voice entry is not CRI ADX")
	}
	dataOffset := int(beU16(adx, 2)) + 4
	sampleRate := beU32(adx, 8)
	sampleCount := int(beU32(adx, 12))
	output := make([]int16, 0, sampleCount)
	cursor := dataOffset
	var previous, previousPrevious int32
	for len(output) < sampleCount {
		if cursor+2 > len(adx) {
			break
		}
		scale := int32(beU16(adx, cursor))
		cursor += 2
		if cursor+16 > len(adx) {
			return 0, nil, errors.New("truncated ADX block")
		}
		packed := adx[cursor : cursor+16]
		cursor += 16
		for _, b := range packed {
			for _, nibble := range [2]byte{b >> 4, b & 0x0f} {
				value := int32(nibble)
				if nibble&8 != 0 {
					value -= 16
				}
				sample := (value*scale*0x7f00 + 0x7298*previous - 0x3350*previousPrevious) >> 14
				if sample < -32768 {
					sample = -32768
				}
				if sample > 32767 {
					sample = 32767
				}
				previousPrevious = previous
				previous = sample
				output = append(output, int16(sample))
				if len(output) == sampleCount {
					return sampleRate, output, nil
				}
			}
		}
	}
	return sampleRate, output, nil
}

// discoverCDTracks 找游戏目录及相邻目录里的 CloneCD 镜像音轨。
func discoverCDTracks(gameRoot string) map[int]cdTrack {
	directories := []string{gameRoot}
	if parent := filepath.Dir(gameRoot); parent != "" && parent != gameRoot {
		directories = append(directories, parent)
		if entries, err := os.ReadDir(parent); err == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					directories = append(directories, filepath.Join(parent, entry.Name()))
				}
			}
		}
	}
	// 一张作品可能有多张盘(数据盘 + 音乐盘):所有镜像的音轨合并,
	// 目录顺序在前的优先。
	tracks := make(map[int]cdTrack)
	for _, directory := range directories {
		for number, track := range parseCCD(directory) {
			if _, exists := tracks[number]; !exists {
				tracks[number] = track
			}
		}
	}
	return tracks
}

func parseCCD(directory string) map[int]cdTrack {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil
	}
	ccd := ""
	for _, entry := range entries {
		if strings.EqualFold(filepath.Ext(entry.Name()), ".ccd") {
			ccd = filepath.Join(directory, entry.Name())
			break
		}
	}
	if ccd == "" {
		return nil
	}
	image := ""
	for _, extension := range []string{"img", "IMG"} {
		candidate := strings.TrimSuffix(ccd, filepath.Ext(ccd)) + "." + extension
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			image = candidate
			break
		}
	}
	if image == "" {
		return nil
	}
	text, err := os.ReadFile(ccd)
	if err != nil {
		return nil
	}
	entriesByPoint := make(map[int]int)
	dataTracks := make(map[int]bool)
	point := -1
	control := 0
	for _, raw := range strings.Split(string(text), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "[Entry ") {
			point = -1
			control = 0
		} else if value, ok := strings.CutPrefix(line, "Point=0x"); ok {
			if parsed, err := strconv.ParseInt(value, 16, 32); err == nil {
				point = int(parsed)
			} else {
				point = -1
			}
		} else if value, ok := strings.CutPrefix(line, "Control=0x"); ok {
			if parsed, err := strconv.ParseInt(value, 16, 32); err == nil {
				control = int(parsed)
			}
		} else if value, ok := strings.CutPrefix(line, "PLBA="); ok {
			if lba, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && point >= 0 {
				entriesByPoint[point] = lba
				// Control 的第 2 位标记数据轨。
				if control&0x04 != 0 && point >= 1 && point <= 99 {
					dataTracks[point] = true
				}
			}
		}
	}
	leadOut := entriesByPoint[0xa2]
	tracks := make(map[int]cdTrack)
	for track := 1; track <= 99; track++ {
		start, ok := entriesByPoint[track]
		if !ok || dataTracks[track] {
			continue
		}
		end := leadOut
		for next := track + 1; next <= 99; next++ {
			if value, ok := entriesByPoint[next]; ok {
				end = value
				break
			}
		}
		if end > start {
			tracks[track] = cdTrack{image: image, firstSector: start, sectorCount: end - start}
		}
	}
	return tracks
}

func decodeCDTrack(track cdTrack) (*Clip, error) {
	const sector = 2352
	file, err := os.Open(track.image)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if _, err := file.Seek(int64(track.firstSector*sector), 0); err != nil {
		return nil, err
	}
	data := make([]byte, track.sectorCount*sector)
	if _, err := file.Read(data); err != nil {
		return nil, err
	}
	return &Clip{
		WAV:        wrapPCMAsWav(44_100, 2, 16, data),
		LoopStart:  -1,
		ByteRate:   44_100 * 4,
		DurationMS: durationMS(len(data), 44_100*4),
	}, nil
}

func leU32(bytes []byte, at int) uint32 {
	if at < 0 || at+4 > len(bytes) {
		return 0
	}
	return binary.LittleEndian.Uint32(bytes[at : at+4])
}

func beU16(bytes []byte, at int) uint16 {
	if at < 0 || at+2 > len(bytes) {
		return 0
	}
	return binary.BigEndian.Uint16(bytes[at : at+2])
}

func beU32(bytes []byte, at int) uint32 {
	if at < 0 || at+4 > len(bytes) {
		return 0
	}
	return binary.BigEndian.Uint32(bytes[at : at+4])
}

func clamp(value, low, high int32) int32 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

// AFSDirectories 列出 AFS 语音封包可能所在的目录。
func AFSDirectories(root string) []string {
	directories := []string{root, filepath.Join(root, "DAT"), filepath.Join(root, "KOE")}
	if parent := filepath.Dir(root); parent != "" && parent != root {
		directories = append(directories, filepath.Join(parent, "vair_for_win_mixer"), parent)
	}
	return directories
}

// sortedTrackNumbers 只用于测试/诊断。
func sortedTrackNumbers(tracks map[int]cdTrack) []int {
	numbers := make([]int, 0, len(tracks))
	for number := range tracks {
		numbers = append(numbers, number)
	}
	sort.Ints(numbers)
	return numbers
}
