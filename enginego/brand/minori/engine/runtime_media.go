package engine

import (
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/minori/vfs"
	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/core"
)

// materializeAudio 把 Minori 音频命令翻译成 Kizuna 的音频事件，并把封包内的
// 资源落成 Flutter 能打开的绝对文件路径。
// Host audio channels share a single namespace across BGM, voice and SE.
const (
	bgmChannel uint32 = 0x100
	bgm2Channel uint32 = 0x101
	voiceChannel uint32 = 0x102
	musicChannel uint32 = 0x103
)

func (r *Runtime) nextAudioSerial() uint32 {
	r.audioSerial++
	if r.audioSerial==0 { r.audioSerial++ }
	return r.audioSerial
}

func audioFadeEvent(channel uint32,ticks int64) core.AudioEvent {
	return core.AudioEvent{Kind:8,Channel:channel,Group:channel,Frames:uint32(max(ticks,0)*60/100)}
}

func (r *Runtime) materializeAudio(cmd AudioCommand) []core.AudioEvent {
	logical:=cmd.Channel
	switch cmd.Kind {
	case AudioBGM,AudioStopBGM: logical=bgmChannel
	case AudioBGM2,AudioStopBGM2: logical=bgm2Channel
	case AudioVoice,AudioStopVoice: logical=voiceChannel
	case AudioStopAll:
		r.clearVoicePlayback()
		r.audioChannels=nil
		return []core.AudioEvent{{Kind:9}}
	}
	if r.audioChannels==nil { r.audioChannels=make(map[uint32]uint32) }
	channel,active:=r.audioChannels[logical]
	if !active { channel=logical }
	event:=core.AudioEvent{Channel:channel,Group:channel,Volume:cmd.Volume,Loop:cmd.Loop,FadeInMS:uint32(max(cmd.FadeIn,0)*10)}
	if cmd.Muted { event.Volume=0 }
	switch cmd.Kind {
	case AudioStopBGM,AudioStopBGM2,AudioStopSE,AudioStopVoice:
		delete(r.audioChannels,logical)
		if cmd.Kind==AudioStopVoice { r.clearVoicePlayback();event.Kind=4 } else if cmd.Kind==AudioStopSE { event.Kind=5 } else { event.Kind=3 }
		if cmd.FadeOut>0 && active { return []core.AudioEvent{audioFadeEvent(channel,cmd.FadeOut)} }
		return []core.AudioEvent{event}
	case AudioBGM,AudioBGM2: event.Kind=0
	case AudioSE: event.Kind=1
	case AudioVoice: event.Kind=2
	default: return nil
	}
	path,ok:=r.audioPath(cmd)
	if !ok {
		if cmd.Kind==AudioVoice { r.clearVoicePlayback() }
		core.Logf("minori: 音频资源缺失 %q",cmd.Name)
		return nil
	}
	var events []core.AudioEvent
	if active && cmd.FadeOut>0 && cmd.Kind!=AudioVoice {
		// Leave the old decoder on its previous channel until the independent
		// fade ends. The new track must not replace the fading decoder.
		events=append(events,audioFadeEvent(channel,cmd.FadeOut))
		r.audioNextChannel++
		channel=0x1000+r.audioNextChannel
		event.Channel,event.Group=channel,channel
	}
	r.audioChannels[logical]=channel
	event.Path=path
	event.Serial=r.nextAudioSerial()
	if cmd.Kind==AudioVoice {
		r.beginVoicePlayback(path)
		r.voiceSerial=event.Serial
	}
	events=append(events,event)
	if cmd.Pan!=0 {
		events=append(events,core.AudioEvent{Kind:13,Channel:channel,Group:channel,Serial:event.Serial,Volume:float64(cmd.Pan)/100})
	}
	return events
}

// audioPath 按通道类型优先查对应 PAZ，再退回其它组；找不到返回 false。
func (r *Runtime) audioPath(cmd AudioCommand) (string, bool) {
	if cmd.Name == "" || r.Vfs == nil {
		return "", false
	}
	groups := []vfs.ResourceGroup{vfs.GroupSe, vfs.GroupBgm, vfs.GroupVoice, vfs.GroupMov, vfs.GroupSys}
	switch cmd.Kind {
	case AudioBGM, AudioBGM2:
		groups = []vfs.ResourceGroup{vfs.GroupBgm, vfs.GroupSe, vfs.GroupSys}
	case AudioVoice:
		groups = []vfs.ResourceGroup{vfs.GroupVoice, vfs.GroupSe, vfs.GroupSys}
	}
	name := strings.ReplaceAll(cmd.Name,"\\","/")
	names:=[]string{name}
	if filepath.Ext(name)=="" {
		names=append(names,name+".ogg",name+".wav")
	}
	for _, group := range groups {
		for _, name := range names {
			if data, ok := r.Vfs.ReadEntryDebug(group.Name(), name); ok {
				return r.writeMedia(name, data), true
			}
		}
	}
	// 覆盖层或散盘文件可能已经是宿主可读的绝对路径。
	if filepath.IsAbs(cmd.Name) {
		if _, err := os.Stat(cmd.Name); err == nil {
			return cmd.Name, true
		}
	}
	return "", false
}

// writeMedia 把解码后的资源写到缓存目录，文件名带内容哈希，避免补丁换文件后
// 命中旧缓存。写临时文件再 rename，进程被杀不会留下半份媒体。
func (r *Runtime) writeMedia(name string, data []byte) string {
	base := filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if base == "" || base == "." || base == "/" {
		base = "media.bin"
	}
	if filepath.Ext(base) == "" {
		base += ".ogg"
	}
	var safe strings.Builder
	for _, c := range base {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
			safe.WriteRune(c)
		default:
			safe.WriteByte('_')
		}
	}
	h := fnv.New64a()
	_, _ = h.Write(data)
	fileName := fmt.Sprintf("%016x-%s", h.Sum64(), safe.String())
	if r.CacheDir == "" {
		return name
	}
	dir := filepath.Join(r.CacheDir, "minori-media")
	path := filepath.Join(dir, fileName)
	if _, err := os.Stat(path); err == nil {
		return path
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		r.lastErr = err.Error()
		return name
	}
	tmp, err := os.CreateTemp(dir, ".media-*")
	if err != nil {
		r.lastErr = err.Error()
		return name
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		r.lastErr = err.Error()
		return name
	}
	_ = tmp.Close()
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		r.lastErr = err.Error()
		return name
	}
	return path
}

// Audio 是 drain 语义：返回本帧事件后清空，和 Kizuna 其它品牌一致。
func (r *Runtime) Audio() []core.AudioEvent {
	out := r.audioPending
	r.audioPending = nil
	return out
}

// onMovie 把脚本请求物化成真实文件。失败时保持脚本在普通等待输入状态，
// 至少不会卡死；错误写进 LastError。
func (r *Runtime) onMovie(cue MovieCue) {
	if r.Vfs == nil {
		return
	}
	source := r.Vfs.MovieSource(cue.File)
	path, err := source.Materialize(r.CacheDir)
	if err != nil || path == "" {
		r.lastErr = fmt.Sprintf("minori: movie %s: %v", cue.File, err)
		core.Logf("%s", r.lastErr)
		r.movieActive = false
		r.movieFailed = true
		return
	}
	r.movie = cue
	r.moviePath = path
	r.movieAudioPath = ""
	if cue.AudioTrack != "" {
		if audioPath, ok := r.audioPath(AudioCommand{Kind: AudioBGM, Name: cue.AudioTrack}); ok {
			r.movieAudioPath = audioPath
			// .movie2 的视频流不带声音，独立音轨必须和画面同时开始。
			// 宿主没有专门的 movie-track 通道，用保留的 SE 通道号播放，
			// 影片结束时再按同一通道停止。
			r.audioPending = append(r.audioPending, core.AudioEvent{
				Kind: 1, Path: audioPath, Volume: 1, Channel: movieAudioChannel, Group: movieAudioChannel,
			})
		}
	}
	r.movieSerial = (r.movieSerial+1)|0x80000000
	r.movieSubtitle=nil
	r.movieFrame=nil
	r.movieFailed=false
	if data,ok:=r.Vfs.MovieSubtitle(cue.File);ok {
		if subtitle:=format.ParseAssBytes(data);subtitle!=nil && len(subtitle.Cues)>0 { r.movieSubtitle=subtitle }
	}
	r.moviePosition, r.movieLoops = 0, 0
	r.movieActive = true
}

// PlaybackMovie 实现 core.PlaybackMovieReporter。
func (r *Runtime) PlaybackMovie() core.PlaybackMovie {
	if !r.movieActive || r.moviePath == "" || r.movieSubtitle != nil {
		return core.PlaybackMovie{}
	}
	m := core.PlaybackMovie{
		Path: r.moviePath, Serial: r.movieSerial, Gain: 1,
		StartMS: r.moviePosition, Loop: false,
		X: int32(r.movie.X), Y: int32(r.movie.Y),
		W: int32(r.movie.Width), H: int32(r.movie.Height),
		KeySkip: r.movie.SkipAllowed,
	}
	return m
}

// UpdatePlaybackMovie 记录宿主的播放头，供存档恢复。
func (r *Runtime) UpdatePlaybackMovie(serial, positionMS, loops uint32) {
	if serial != r.movieSerial {
		return
	}
	r.moviePosition, r.movieLoops = positionMS, loops
}

// FinishPlaybackMovie 在宿主播完后恢复脚本。序号不匹配说明是旧影片的回告，
// 只能忽略，不能让新影片被提前结束。
func (r *Runtime) FinishPlaybackMovie(serial uint32) (core.Step, error) {
	if !r.movieActive || (serial != 0 && serial != r.movieSerial) {
		return r.step, nil
	}
	r.finishMovie()
	r.advance(0)
	return r.step, nil
}

// movieAudioChannel 是独立影片音轨使用的保留通道，不会与 se1..16 冲突。
const movieAudioChannel uint32 = 0xFFFFFFFE

func (r *Runtime) finishMovie() {
	if r.movieAudioPath != "" {
		r.audioPending = append(r.audioPending, core.AudioEvent{
			Kind: 5, Channel: movieAudioChannel, Group: movieAudioChannel,
		})
	}
	r.movieActive = false
	r.movieSubtitle=nil
	r.movieFrame=nil
	r.movie = MovieCue{}
	r.moviePath, r.movieAudioPath = "", ""
	if r.VM != nil {
		r.VM.AdvanceInput()
	}
}
