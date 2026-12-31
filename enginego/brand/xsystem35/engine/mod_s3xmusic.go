// S3xMusic 的主通道播放流式 BGM，第二通道从相同 ALD 装入 PCM 槽 128。
package engine

// s3xMusicSlot 对应上游 #define SLOT 128。
const s3xMusicSlot = 128

// s3xMusicSlotChannel 是 SLOT 在 MusicEngine wav 通道里的编号：
// 上游 PCM slot s 对应 wav 通道 s-1（sound 包的通道约定）。
const s3xMusicSlotChannel = s3xMusicSlot - 1

// s3xMusicInit 对应 Init：参数只用于 TRACE。
func s3xMusicInit(e *Engine) {
	isys3x := e.getCaliValue()
	e.logInfo("S3xMusic.Init %d", isys3x)
}

// s3xMusicCreateChannel 对应 CreateChannel：只支持 2 声道。
func s3xMusicCreateChannel(e *Engine) {
	nrChannels := e.getCaliValue()
	if nrChannels != 2 {
		e.fatal("Unsupported number of channels: %d", nrChannels)
	}
	e.logInfo("S3xMusic.CreateChannel %d", nrChannels)
}

// s3xMusicPrepare 对应 Prepare：ch==0 记住 BGM 曲号，否则把 PCM 装进 SLOT。
func s3xMusicPrepare(e *Engine) {
	ch := e.getCaliValue()
	no := e.getCaliValue()
	result := e.getCaliVariable()

	if ch == 0 {
		// BGM 只记录曲号；真正装载发生在 FadePlay。
		e.s3xMusicCurrentNo = no
		if result != nil {
			*result = 1
		}
	} else {
		ok := e.Music.WavLoadBGM(s3xMusicSlotChannel, no)
		if result != nil {
			*result = boolVar(ok)
		}
	}
	e.logInfo("S3xMusic.Prepare %d, %d", ch, no)
}

// s3xMusicUnprepare 对应 Unprepare：停止并丢弃准备好的声音。
func s3xMusicUnprepare(e *Engine) {
	ch := e.getCaliValue()

	if ch == 0 {
		if e.s3xMusicCurrentNo != 0 {
			e.Music.BGMStop(e.s3xMusicCurrentNo, 0)
			e.s3xMusicCurrentNo = 0
		}
	} else {
		e.Music.WavUnload(s3xMusicSlotChannel)
	}
	e.logInfo("S3xMusic.Unprepare %d", ch)
}

// s3xMusicPlay 对应 Play：上游没有实现（只读参数并 TRACE）。
func s3xMusicPlay(e *Engine) {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()
	e.logInfo("S3xMusic.Play %d, %d: not implemented by upstream", p1, p2)
}

// s3xMusicFadePlay 对应 FadePlay：带淡入/音量和循环次数开始播放。
func s3xMusicFadePlay(e *Engine) {
	ch := e.getCaliValue()
	fadeinTime := e.getCaliValue()
	volume := e.getCaliValue()
	loopCount := e.getCaliValue() // 0 = 无限

	if ch == 0 {
		e.Music.BGMPlay(e.s3xMusicCurrentNo, fadeinTime, volume, loopCount)
	} else {
		// MusicEngine：0=无限，1=一遍，n=n 遍；与上游的 loop_count 语义一致。
		e.Music.WavPlay(s3xMusicSlotChannel, loopCount)
	}
	e.logInfo("S3xMusic.FadePlay %d, %d, %d, %d", ch, fadeinTime, volume, loopCount)
}

// s3xMusicPlayPosSample 对应 PlayPosSample：上游没有实现。
func s3xMusicPlayPosSample(e *Engine) {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()
	p3 := e.getCaliValue()
	p4 := e.getCaliValue()
	e.logInfo("S3xMusic.PlayPosSample %d, %d, %d, %d: not implemented by upstream", p1, p2, p3, p4)
}

// s3xMusicIsPlay 对应 IsPlay：报告指定通道是否在播放。
func s3xMusicIsPlay(e *Engine) {
	ch := e.getCaliValue()
	result := e.getCaliVariable()

	playing := false
	if ch == 0 {
		playing = e.s3xMusicCurrentNo != 0 && e.Music.BGMPlaying(e.s3xMusicCurrentNo)
	} else {
		// muspcm_isplaying(SLOT)：播放位置非 0 即正在播放。
		playing = e.Music.WavGetPlayPosition(s3xMusicSlotChannel) != 0
	}
	if result != nil {
		*result = boolVar(playing)
	}
	e.logInfo("S3xMusic.IsPlay %d => %d", ch, boolVar(playing))
}

// s3xMusicStop 对应 Stop：停止 BGM 或 PCM 通道。
func s3xMusicStop(e *Engine) {
	ch := e.getCaliValue()

	if ch == 0 {
		if e.s3xMusicCurrentNo != 0 {
			e.Music.BGMStop(e.s3xMusicCurrentNo, 0)
		}
		e.s3xMusicCurrentNo = 0
	} else {
		e.Music.WavStop(s3xMusicSlotChannel)
	}
	e.logInfo("S3xMusic.Stop %d", ch)
}

// s3xMusicRestart 对应 Restart：上游没有实现。
func s3xMusicRestart(e *Engine) {
	p1 := e.getCaliValue()
	e.logInfo("S3xMusic.Restart %d: not implemented by upstream", p1)
}

// s3xMusicGetPlayPos 对应 GetPlayPos：把 BGM 播放位置拆成时/分/秒/毫秒。
func s3xMusicGetPlayPos(e *Engine) {
	ch := e.getCaliValue()
	hourVar := e.getCaliVariable()
	minVar := e.getCaliVariable()
	secVar := e.getCaliVariable()
	msecVar := e.getCaliVariable()

	hour, min, sec, msec := 0, 0, 0, 0
	if ch == 0 {
		// musbgm_getpos 的单位是 10ms；没有播放时为 0。
		t := 0
		if e.s3xMusicCurrentNo != 0 {
			t = e.Music.BGMPosition(e.s3xMusicCurrentNo)
		}
		hour = t / 360000
		min = (t / 6000) % 60
		sec = (t / 100) % 60
		msec = (t % 100) * 10
	}
	// ch!=0 上游直接写四个 0（未实现）。
	if hourVar != nil {
		*hourVar = VMVar(hour)
	}
	if minVar != nil {
		*minVar = VMVar(min)
	}
	if secVar != nil {
		*secVar = VMVar(sec)
	}
	if msecVar != nil {
		*msecVar = VMVar(msec)
	}
	e.logInfo("S3xMusic.GetPlayPos %d => %d, %d, %d, %d", ch, hour, min, sec, msec)
}

// s3xMusicGetPlayPosSample 对应 GetPlayPosSample：上游没有实现，
// 两个变量都只用于 TRACE 的 %p，不写入。
func s3xMusicGetPlayPosSample(e *Engine) {
	p1 := e.getCaliValue()
	var1 := e.getCaliVariable()
	var2 := e.getCaliVariable()
	e.logInfo("S3xMusic.GetPlayPosSample %d, %p, %p: not implemented by upstream", p1, var1, var2)
}

// s3xMusicSetRepeatStart 对应 SetRepeatStart：上游没有实现。
func s3xMusicSetRepeatStart(e *Engine) {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()
	p3 := e.getCaliValue()
	e.logInfo("S3xMusic.SetRepeatStart %d, %d, %d: not implemented by upstream", p1, p2, p3)
}

// s3xMusicSetRepeatEnd 对应 SetRepeatEnd：上游没有实现。
func s3xMusicSetRepeatEnd(e *Engine) {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()
	p3 := e.getCaliValue()
	e.logInfo("S3xMusic.SetRepeatEnd %d, %d, %d: not implemented by upstream", p1, p2, p3)
}

// s3xMusicFadeVolume 对应 FadeVolume：淡出停止或直接改音量。
func s3xMusicFadeVolume(e *Engine) {
	ch := e.getCaliValue()
	time := e.getCaliValue()
	volume := e.getCaliValue()
	stopAfterFade := e.getCaliValue()

	if ch == 0 {
		if e.s3xMusicCurrentNo == 0 {
			return
		}
		if stopAfterFade != 0 {
			// musbgm_stop(current_no, time/10)：内部按 (time/10)*10 ms 淡出，
			// 这里保留同样的 10ms 截断。
			e.Music.BGMStop(e.s3xMusicCurrentNo, time/10)
		} else {
			// musbgm_fade：SDL_mixer 不支持任意淡变，上游直接设置音量。
			e.Music.BGMFade(e.s3xMusicCurrentNo, volume)
		}
	} else {
		if stopAfterFade != 0 {
			e.Music.WavFadeoutStart(s3xMusicSlotChannel, time, 0, 1)
		} else {
			// muspcm_setvol：用 0ms 淡变立即写目标音量。
			e.Music.WavFadeoutStart(s3xMusicSlotChannel, 0, volume, 0)
		}
	}
	e.logInfo("S3xMusic.FadeVolume %d, %d, %d, %d", ch, time, volume, stopAfterFade)
}

// s3xMusicIsFade 对应 IsFade：上游没有实现，结果恒为 0。
func s3xMusicIsFade(e *Engine) {
	ch := e.getCaliValue()
	result := e.getCaliVariable()
	if result != nil {
		*result = 0
	}
	e.logInfo("S3xMusic.IsFade %d => 0: not implemented by upstream", ch)
}

// s3xMusicStopFade 对应 StopFade：上游没有实现。
func s3xMusicStopFade(e *Engine) {
	ch := e.getCaliValue()
	e.logInfo("S3xMusic.StopFade %d: not implemented by upstream", ch)
}

// s3xMusicWaitEnd 对应 WaitEnd：上游没有实现。
func s3xMusicWaitEnd(e *Engine) {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue() // IWinMsg
	e.logInfo("S3xMusic.WaitEnd %d, %d: not implemented by upstream", p1, p2)
}

// s3xMusicSleep 对应上游的 sleep（遮蔽了 libc 的 sleep）：同样没有实现。
func s3xMusicSleep(e *Engine) {
	p1 := e.getCaliValue() // IWinMsg
	e.logInfo("S3xMusic.sleep %d: not implemented by upstream", p1)
}

// s3xMusicReset 清空模块私有状态（Module.Reset 在 DLL 重置时调用）。
func s3xMusicReset(e *Engine) {
	e.s3xMusicCurrentNo = 0
}

func init() {
	registerModule(Module{
		Name: "S3xMusic",
		Funcs: []ModuleFunc{
			{Name: "CreateChannel", Entry: s3xMusicCreateChannel},
			{Name: "FadePlay", Entry: s3xMusicFadePlay},
			{Name: "FadeVolume", Entry: s3xMusicFadeVolume},
			{Name: "GetPlayPos", Entry: s3xMusicGetPlayPos},
			{Name: "GetPlayPosSample", Entry: s3xMusicGetPlayPosSample},
			{Name: "Init", Entry: s3xMusicInit},
			{Name: "IsFade", Entry: s3xMusicIsFade},
			{Name: "IsPlay", Entry: s3xMusicIsPlay},
			{Name: "Play", Entry: s3xMusicPlay},
			{Name: "PlayPosSample", Entry: s3xMusicPlayPosSample},
			{Name: "Prepare", Entry: s3xMusicPrepare},
			{Name: "Restart", Entry: s3xMusicRestart},
			{Name: "SetRepeatEnd", Entry: s3xMusicSetRepeatEnd},
			{Name: "SetRepeatStart", Entry: s3xMusicSetRepeatStart},
			{Name: "Stop", Entry: s3xMusicStop},
			{Name: "StopFade", Entry: s3xMusicStopFade},
			{Name: "Unprepare", Entry: s3xMusicUnprepare},
			{Name: "WaitEnd", Entry: s3xMusicWaitEnd},
			{Name: "sleep", Entry: s3xMusicSleep},
		},
		Reset: s3xMusicReset,
	})
}
