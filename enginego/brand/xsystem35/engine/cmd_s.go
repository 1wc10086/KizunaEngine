// S 系列命令：cmds.c 的忠实移植。
//
// 对应上游 src/cmds.c，实现 SS/SC/SD/SR/SL/SI/SG/SP/ST/SU/SV/SQ/SO/SW/SM/SX。
// 参数一律按上游顺序从剧本读取（原始字节或 cali 表达式），变量写入通过
// variable.go 的 VarRef 解析。
//
// 音频映射：MIDI/PCM/mixer 命令全部转到 Engine.Music（MusicEngine 接口）。
package engine

// cmds.c 的函数内 static 状态。
var (
	// cmdSDummyPCMInPlay 对应 dummy_pcm_in_play：ぱにょ〜ん 的异常剧本
	// 对策。PCM 已经停止但脚本仍会查询播放状态时，用它来回翻转报告
	// “还在播”，避免脚本卡死（上游注释 XXX for panyon_new）。
	cmdSDummyPCMInPlay bool
	// cmdSMidiLoopCount 对应 commandSG 里的 static loopcnt：SG4 指定、
	// SG1 消费。
	cmdSMidiLoopCount int
)

// commandSS 对应 cmds.c 的 commandSS：CD 演奏开始/停止。
func (e *Engine) commandSS() {
	num := e.getCaliValue()

	if num == 0 {
		e.cmdSCDStop()
	} else {
		e.cmdSCDStart(num+1, e.cdNextLoop)
	}
	e.cdNextLoop = 0
}

// commandSC 对应 cmds.c 的 commandSC：取 CD 播放时间（分/秒/帧）写进 4 个连续变量。
//
// 上游用 getCaliVariable() 后连续 4 次 *var++。Go 没有指针算术，这里用
// getCaliArray：它与 getCaliVariable 读剧本的字节完全一致（getVar + OP_END），
// 只是额外带回 VarRef，可以逐个解析并写回。数组不够长时像 cmd_d.go 一样
// 停在第一个越界位置（上游此处是越界写，属未定义行为）。
func (e *Engine) commandSC() {
	var ref VarRef
	if !e.getCaliArray(&ref) {
		// 上游会解引用 NULL；Go 里安全地放弃这次写入。
		return
	}

	values := [4]VMVar{999, 999, 999, 999}
	var t, m, s, f int
	if e.cmdSCDGetPosition(&t, &m, &s, &f) {
		values[0] = VMVar(t - 1)
		values[1] = VMVar(m)
		values[2] = VMVar(s)
		values[3] = VMVar(f)
	}

	p := e.vResolveRef(&ref)
	for i := 0; i < len(values) && p != nil; i++ {
		*p = values[i]
		ref.Index++
		p = e.vResolveRef(&ref)
	}
}

// commandSD 对应 cmds.c 的 commandSD：开始演奏音乐（默认 CD-DA）。
// 上游本身没有实现，只打印 TRACE_UNIMPLEMENTED。
func (e *Engine) commandSD() {
	num1 := e.getCaliValue()
	num2 := e.getCaliValue()
	e.logInfo("SD %d,%d: not implemented by upstream", num1, num2)
}

// commandSR 对应 cmds.c 的 commandSR：查询演奏信息。
//
//	num   = 设备（0=CD，其它=MIDI）
//	var   = 演奏曲号（0=停止）
//	var+1 = 循环次数
//	var+2 = 演奏位置
//	var+3 = 淡入/淡出中
//
// 上游只写 var 一个变量（后面的字段没有实现），这里保持同样行为。
func (e *Engine) commandSR() {
	// 参数可能是单字节原始值，也可能是 cali 表达式：先把下一字节
	// 偷看一下（不消费），小于 0x40 就按原始字节读，否则交给 cali。
	c := e.slGetcAt(e.slGetIndex())
	var num int
	if c < 0x40 {
		num = int(e.slGetc())
	} else {
		num = e.getCaliValue()
	}
	v := e.getCaliVariable()

	if num == 0 {
		var t, m, s, f int
		if e.cmdSCDGetPosition(&t, &m, &s, &f) {
			// System3.5 返回曲号-1，3.6 以后返回曲号。
			if v != nil {
				if len(e.SCO) >= 4 && string(e.SCO[:4]) == "S350" {
					*v = VMVar(t - 1)
				} else {
					*v = VMVar(t)
				}
			}
		} else if v != nil {
			*v = 0
		}
	} else {
		var st MidiPlayState
		e.Music.MidiGetPlayPosition(&st)
		if v != nil {
			// MidiPlayState.Current 对应上游 midiplaystate.play_no。
			*v = VMVar(st.Current)
		}
	}
}

// commandSL 对应 cmds.c 的 commandSL：指定下一首 CD 音乐的循环次数。
func (e *Engine) commandSL() {
	e.cdNextLoop = e.getCaliValue()
}

// commandSI 对应 cmds.c 的 commandSI：查询指定音源的连接状态。
func (e *Engine) commandSI() {
	typ := int(e.slGetc())
	v := e.getCaliVariable()
	if v == nil {
		return
	}
	switch typ {
	case 0: // MIDI
		*v = boolVar(e.Music.MidiGetState())
	case 1: // PCM
		*v = boolVar(e.Music.PCMGetState())
	case 2: // CD
		*v = boolVar(e.cmdSCDIsAvailable())
	}
}

// commandSG 对应 cmds.c 的 commandSG：MIDI 控制/查询。
func (e *Engine) commandSG() {
	sw := int(e.slGetc())

	switch sw {
	case 0:
		// 停止演奏中的 MIDI。
		e.getCaliValue() // num：只用于 TRACE
		e.Music.MidiStop()
	case 1:
		// 演奏 MIDI。曲号 0 表示停止。
		num := e.getCaliValue()
		if num == 0 {
			e.Music.MidiStop()
		} else {
			e.Music.MidiStart(num, cmdSMidiLoopCount)
		}
	case 2:
		// 演奏位置（1/100 秒）。
		v := e.getCaliVariable()
		var st MidiPlayState
		e.Music.MidiGetPlayPosition(&st)
		if v != nil {
			// MidiPlayState.Time 对应上游 midiplaystate.loc_ms。
			*v = VMVar(st.Time / 10)
		}
	case 3:
		// 0=暂停，非 0=解除暂停。
		num := e.getCaliValue()
		if num == 0 {
			e.Music.MidiPause()
		} else {
			e.Music.MidiUnpause()
		}
	case 4:
		// 下一次 SG1 的重复次数。
		cmdSMidiLoopCount = e.getCaliValue()
	case 5, 6:
		// 设置 MIDI flag（mode 0/1）。
		fnum := e.getCaliValue() & 0x7f
		num := e.getCaliValue()
		e.Music.MidiSetFlag(sw-5, fnum, num)
	case 7, 8:
		// 读取 MIDI flag（mode 0/1）。
		fnum := e.getCaliValue() & 0x7f
		v := e.getCaliVariable()
		if v != nil {
			*v = VMVar(e.Music.MidiGetFlag(sw-7, fnum))
		}
	default:
		e.fatal("Unknown SG command %d", sw)
	}
}

// commandSP 对应 cmds.c 的 commandSP：演奏 PCM。曲号 0 表示停止。
func (e *Engine) commandSP() {
	no := e.getCaliValue()
	loop := e.getCaliValue()

	if !e.Music.PCMGetState() {
		cmdSDummyPCMInPlay = true
	}
	if no == 0 {
		e.Music.PCMStop(0)
	} else {
		e.Music.PCMStart(no, loop)
	}
}

// commandST 对应 cmds.c 的 commandST：用给定毫秒数淡出并停止 PCM。
func (e *Engine) commandST() {
	msec := e.getCaliValue()

	if !e.Music.PCMGetState() {
		cmdSDummyPCMInPlay = false
	}
	e.Music.PCMStop(msec)
}

// commandSU 对应 cmds.c 的 commandSU：把 PCM 演奏状态写进两个变量。
//
// 第一变量是“是否在播放”，第二变量是播放位置。dummy 标志与
// 闘神都市II 的强制归零都按上游保留。
func (e *Engine) commandSU() {
	var1 := e.getCaliVariable()
	var2 := e.getCaliVariable()

	if !e.Music.PCMGetState() {
		if var1 != nil {
			*var1 = boolVar(cmdSDummyPCMInPlay)
		}
		if var2 != nil {
			*var2 = 0
		}
		if cmdSDummyPCMInPlay {
			cmdSDummyPCMInPlay = false
		}
	} else {
		pos := VMVar(0)
		if var2 != nil {
			*var2 = 0
			e.Music.PCMGetPlayPosition(var2)
			pos = *var2
		} else {
			e.Music.PCMGetPlayPosition(&pos)
		}
		if var1 != nil {
			*var1 = boolVar(pos != 0)
		}
		// XXX for panyon_new：位置为 0 时报告 dummy 标志并翻转它，
		// 让依赖“播放中”的脚本继续走下去。
		if pos == 0 {
			if var1 != nil {
				*var1 = boolVar(cmdSDummyPCMInPlay)
			}
			cmdSDummyPCMInPlay = !cmdSDummyPCMInPlay
		}
	}
	// 闘神都市II 异常剧本对策：强制报告未播放。
	if gameID == gameTT2 {
		// 与 C 的 *var1 = *var2 = 0 相同的写入顺序（先 var2 后 var1）。
		if var2 != nil {
			*var2 = 0
		}
		if var1 != nil {
			*var1 = 0
		}
	}
}

// commandSV 对应 cmds.c 的 commandSV：设置音量（Rance4 v2）。
func (e *Engine) commandSV() {
	device := e.getCaliValue()
	volume := e.getCaliValue()
	e.Music.MixerSetLevel(device, volume)
}

// commandSQ 对应 cmds.c 的 commandSQ：左右声道分别取不同 PCM 数据混合演奏。
func (e *Engine) commandSQ() {
	noL := e.getCaliValue()
	noR := e.getCaliValue()
	loop := e.getCaliValue()

	if !e.Music.PCMGetState() {
		cmdSDummyPCMInPlay = true
	}
	if noL < 1 || noR < 1 {
		e.Music.PCMStop(0)
		return
	}
	e.Music.PCMMix(noL, noR, loop != 0)
}

// commandSO 对应 cmds.c 的 commandSO：取 PCM 设备支持信息。
// 上游没有实现（只打印 TRACE_UNIMPLEMENTED），这里保持不写变量。
func (e *Engine) commandSO() {
	v := e.getCaliVariable()
	e.logInfo("SO %p: not implemented by upstream", v)
}

// commandSW 对应 cmds.c 的 commandSW：检查指定数据格式能否播放。
// 上游只区分“PCM 设备可用（2）/不可用（0）”，格式参数只用于 TRACE。
func (e *Engine) commandSW() {
	v := e.getCaliVariable()
	e.getCaliValue() // channel：只用于 TRACE
	e.getCaliValue() // Srate：只用于 TRACE
	e.getCaliValue() // bit：只用于 TRACE

	if v == nil {
		return
	}
	if e.Music.PCMGetState() {
		*v = 2
	} else {
		*v = 0
	}
}

// commandSM 对应 cmds.c 的 commandSM：把 PCM 数据预载进内存。
func (e *Engine) commandSM() {
	no := e.getCaliValue()
	e.Music.PCMLoad(no)
}

// commandSX 对应 cmds.c 的 commandSX：mixer 淡出/音量控制。
//
//	device = sl_getc()，sw = sl_getc()：
//	1 = 开始淡出，2 = 查询淡出是否结束，3 = 强制结束，4 = 取音量
func (e *Engine) commandSX() {
	device := int(e.slGetc())
	sw := int(e.slGetc())

	switch sw {
	case 1:
		msec := e.getCaliValue()
		volume := e.getCaliValue()
		stop := e.getCaliValue()
		e.Music.MixerFadeoutStart(device, msec, volume, stop)
	case 2:
		v := e.getCaliVariable()
		st := e.Music.MixerFadeoutGetState(device)
		if v != nil {
			// 注意是反的：0 表示淡出中，1 表示已结束。
			if st {
				*v = 0
			} else {
				*v = 1
			}
		}
	case 3:
		e.Music.MixerFadeoutStop(device)
	case 4:
		v := e.getCaliVariable()
		if v != nil {
			*v = VMVar(e.Music.MixerGetLevel(device))
		}
	default:
		e.fatal("Unknown SX command")
	}
}
