package rt

// 影片信息结构(对应参考 yu-rt/src/event.rs 的 MovieInfo/MovieGeometry/
// MovieFrame/MovieAudioInfo)。
//
// 这些字段来自**容器头**,不是解码结果:内核只读元信息决定"怎么播、播多久",
// 实际解码与呈现归 Flutter(fvp 已支持 MPEG-1 program stream)。

// MovieCodecKind 是影片编码种类(官方 MOVIEINFO[CODEC] 取值域)。
type MovieCodecKind int

// MovieInfo 是一部影片的元信息。
type MovieInfo struct {
	// File 是资产路径(CP932 原始字节)。
	File []byte
	// Codec 是官方 codec 号(由容器头 5 字节探测)。
	Codec int64
	// HasAudio 表示流里含音轨。
	HasAudio bool
	// Geometry 是画面几何。
	Geometry MovieGeometry
	// DurationMS 是总时长(毫秒;未知为 0)。
	DurationMS int64
	// FPS 是标称帧率(未知为 0)。
	FPS float64
	// Frames 是容器头里的帧数(YMV 容器 +0x08)。0 = 未知/非 YMV。
	Frames uint32
	// HasAlpha 表示第二平面存在且为 alpha(YMV 容器 +0x0C == 1)。
	//
	// 官方据此置层 [+0x86]；YMV 挂接时同步写到 Layer.AlphaAware。
	HasAlpha bool
}

// MovieGeometry 是影片画面尺寸。
type MovieGeometry struct {
	Width  int64
	Height int64
	// SARNum/SARDen 是采样宽高比(1/1 = 未指定)。
	SARNum, SARDen int64
	// Rotation 是显示旋转角度(0/90/180/270;未知 0)。
	Rotation int64
}

// DisplaySize 返回按旋转校正后的显示尺寸。
func (g MovieGeometry) DisplaySize() (int64, int64) {
	if g.Rotation == 90 || g.Rotation == 270 {
		return g.Height, g.Width
	}
	return g.Width, g.Height
}

// MovieFrameIndex 把时间映射到帧号(供宿主 seek 用)。
//
// 用帧率而非逐帧索引表:官方按时间戳播,宿主拿到目标时间后自己换算;
// 内核只需要给出帧率。fps<=0 时返回 -1(无法换算)。
func MovieFrameIndex(info MovieInfo, timeMS int64) int64 {
	if info.FPS <= 0 {
		return -1
	}
	return int64(float64(timeMS) * info.FPS / 1000.0)
}

// MovieAudioInfo 是影片音轨信息。
type MovieAudioInfo struct {
	Channels   int64
	SampleRate int64
	// Codec 是音频编码(如 "mp2");未知为空。
	Codec string
}

// MovieHost 是宿主的影片播放器接口(Flutter fvp 实现)。
type MovieHost interface {
	// Open 打开一个影片;失败返回原因。
	Open(path string, info MovieInfo) error
	// Close 关闭当前影片。
	Close()
	// Playing 报告是否正在播放(决定脚本是否继续推进)。
	Playing() bool
	// SeekTo 跳到指定毫秒。
	SeekTo(ms int64)
}

// MovieHostFactory 建一个新的播放器实例(每部影片一个,避免状态串台)。
type MovieHostFactory func() MovieHost

// MovieEffectivePlaying 报告"影片是否真的还在播"，有宿主后端时以后端为准。
//
// 官方 `MOVIEINFO[PLAY]` 读的 `[0x801760]` 是**播放器结束事件**清 0 的位
// （解码到 EOS、设备报错都走这条）。`Vm.MoviePlaying()` 只是 `MOVIE[PLAY]`
// 写下的意图位：后端自己播完后它仍是 1，于是脚本的轮询永远读到 1，进程停在
// AwaitMovie 黑屏等一个不会来的事件。宿主的 step 判定应读本方法。
//
// 只读、无副作用：清意图位的动作由会话在判定"结束"时做一次
// （`SetMoviePlaying(false)`），因为本方法可能在任意查询路径上被反复调用。
func (v *Vm) MovieEffectivePlaying() bool {
	if v == nil {
		return false
	}
	if !v.moviePlaying {
		return false
	}
	if v.movieHost != nil && !v.movieHost.IsPlaying() {
		return false
	}
	return true
}
