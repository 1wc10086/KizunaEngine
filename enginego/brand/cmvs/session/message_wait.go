// 对应 Rust render/message/wait.rs（0x2153 / 0x2158 的消息等待）以及 output.rs 里
// RecordedGlyph::advance 的揭示计时。本文件把等待条件做成与宿主无关的状态机：
// 输入、标志与自动推进参数都显式传入，Session 的适配方法在文件末尾。
//
// 与 Rust 的差别只在接口形状：原版直接改窗口场景对象的 draw 状态与按钮记录；
// 这里返回 msgWaitOutcome（是否完成、是否消费按键、光标位置），由调用方落盘。
package session

import "fmt"

// msgWaitSettings 对应 host::settings::AutoAdvanceSettings。
type msgWaitSettings struct {
	Base         uint32
	PerGlyph     uint32
	Acceleration uint32
	VoiceWait    uint32
	SyncVoice    bool
}

// defaultMsgWaitSettings 对应 AutoAdvanceSettings::default（base 10，同步语音）。
func defaultMsgWaitSettings() msgWaitSettings {
	return msgWaitSettings{Base: 10, SyncVoice: true}
}

// msgWaitTextDelay 是 settings.text_delay_ms 的逐行移植：线性基准加上可选的加速折减。
func msgWaitTextDelay(settings msgWaitSettings, glyphs int) (uint32, error) {
	if glyphs > 4096 {
		return 0, fmt.Errorf("auto advance glyph count exceeds research limit")
	}
	n := uint32(glyphs)
	linear := 5 * (n*settings.PerGlyph + 20*settings.Base)
	if settings.Acceleration == 0 || settings.PerGlyph == 0 {
		return linear, nil
	}
	target := float32(int32(settings.PerGlyph * 5))
	increment := float32(int32(settings.Acceleration)) * 0.25
	var sum, step float32
	for i := 0; i < glyphs; i++ {
		sum += step
		if target > step {
			step += increment
		}
	}
	// x64 CVTTSS2SI 对越界浮点返回 INT_MIN；Go 的转换结果依实现而异，这里显式模拟。
	var reduction int32
	if !(sum >= -2147483648.0 && sum < 2147483648.0) {
		reduction = -1 << 31
	} else {
		reduction = int32(sum)
	}
	result := linear - uint32(reduction)
	if result > 65535 {
		result = linear
	}
	if min := settings.Base * 100; result < min {
		result = min
	}
	return result, nil
}

// msgWaitInput 是 0x2153 只读的输入快照。动作编号与原版一致：
// 0 = 确认/左键，20 = Enter，7 = skip 键，8 = Shift（read skip）。
type msgWaitInput struct {
	Pressed0   bool
	Released0  bool
	Released20 bool
	Held0      bool
	Held7      bool
	Held8      bool
	PointerX   int32
	PointerY   int32
	// Voice 是脚本给的语音通道（负数表示无语音）。
	Voice int32
}

// msgWaitFlags 对应 MessageFlags 的 skip/auto/bypass。
type msgWaitFlags struct {
	Skip        bool
	Bypass      bool
	AutoAdvance bool
}

// msgWaitContext 对应 AutoAdvanceContext：显式帧时间、手势结果与语音状态查询。
type msgWaitContext struct {
	Settings      msgWaitSettings
	DeltaMS       uint32
	GestureResult bool
	ReadEligible  bool
	Screen        [2]uint32
	// VoicePlaying 查询语音通道是否仍在播放；nil 表示没有可用的音频后端。
	VoicePlaying func(channel uint8) (bool, error)
}

// msgWaitOutcome 是等待一帧的结果。
type msgWaitOutcome struct {
	Done      bool
	Consume0  bool
	Consume20 bool
	Advance   bool
	Cursor    [2]int32
	HasCursor bool
	Elapsed   uint32
}

// msgWaitCursorPosition 计算等待光标位置（原版 cursor_mode 3 把光标子对象放在笔 + 偏移）。
func msgWaitCursorPosition(window *msgWindow, text *textObj) ([2]int32, bool) {
	if window.CursorMode != 3 {
		return [2]int32{}, false
	}
	return [2]int32{
		text.Cursor[0] + int32(window.CursorOffset[0]),
		text.Cursor[1] + int32(window.CursorOffset[1]),
	}, true
}

// msgWaitHandleWindow 是 0x2153 / 0x14005e220 的完整条件判断。
// autoElapsed 指向宿主保留的全局自动推进计时（对应 dword_1401015c4，暂停时保留）。
func (m *messageState) msgWaitHandleWindow(slot int, in msgWaitInput, flags msgWaitFlags, ctx msgWaitContext, autoElapsed *uint32) (msgWaitOutcome, error) {
	window := m.window(slot)
	if window == nil {
		return msgWaitOutcome{}, fmt.Errorf("missing message window sets an unmodeled flag")
	}
	text := m.text(window.TextIndex)
	if text == nil {
		return msgWaitOutcome{}, fmt.Errorf("message window without its text object")
	}
	if window.Hidden {
		// 隐藏的窗口即使字已揭示完或 skip 有效也继续等待。
		return msgWaitOutcome{Elapsed: *autoElapsed}, nil
	}
	done := !ctx.GestureResult &&
		(in.Held7 || ((flags.Skip || in.Held8) && ctx.ReadEligible) || flags.Bypass)
	consume := false
	advance := false
	elapsed := *autoElapsed
	pressedButton := window.PressedButton
	if !done {
		if in.Pressed0 {
			pressedButton = -1
		}
		screenX, screenY := ctx.Screen[0], ctx.Screen[1]
		if screenX == 0 {
			screenX = 1
		}
		if screenY == 0 {
			screenY = 1
		}
		px := int32(uint32(in.PointerX) * uint32(text.LogicalSize[0]) / screenX)
		py := int32(uint32(in.PointerY) * uint32(text.LogicalSize[1]) / screenY)
		hovered := false
		for index, button := range window.Buttons {
			if !button.Enabled {
				continue
			}
			x, y, w, h := button.Hit[0], button.Hit[1], button.Hit[2], button.Hit[3]
			left := window.Position[0] + x
			top := window.Position[1] + y
			// 0x14005e220 的右/下边界是包含式（与 0x215f 不同）。
			if left <= px && top <= py && px <= left+w && py <= top+h {
				hovered = true
				if in.Pressed0 {
					pressedButton = int32(index)
				}
				if in.Released0 {
					consume = true
				}
			}
		}
		if in.Released0 && pressedButton >= 0 {
			consume = true
			pressedButton = -1
		}
		if !in.Held0 {
			pressedButton = -1
		}
		// 0x14005e48f：按钮检查之后剩下的 0 号松开沿，或 20 号松开沿，推进并消费两个动作。
		if !hovered && !ctx.GestureResult && ((in.Released0 && !consume) || in.Released20) {
			done = true
			consume = true
			advance = true
		}
		if !done && flags.AutoAdvance && !ctx.GestureResult {
			elapsed += ctx.DeltaMS
			if in.Voice >= 0 && ctx.Settings.SyncVoice {
				playing := false
				if ctx.VoicePlaying != nil {
					p, err := ctx.VoicePlaying(uint8(in.Voice % 4))
					if err != nil {
						return msgWaitOutcome{}, fmt.Errorf("voice status query failed during automatic advance")
					}
					playing = p
				}
				if playing {
					elapsed = 0
				} else {
					done = elapsed >= ctx.Settings.VoiceWait*100+250
				}
			} else {
				duration, err := msgWaitTextDelay(ctx.Settings, len(text.Glyphs))
				if err != nil {
					return msgWaitOutcome{}, err
				}
				done = elapsed >= duration
			}
		}
	}
	cursor, hasCursor := [2]int32{}, false
	if !done {
		cursor, hasCursor = msgWaitCursorPosition(window, text)
		// 原版要求光标子对象 2/3 存在 draw 状态。
		if hasCursor && window.Object != nil {
			for _, id := range []uint16{2, 3} {
				if child := window.Object.Children[id]; child != nil && child.Draw == nil {
					return msgWaitOutcome{}, fmt.Errorf("wait cursor child has no draw state")
				}
			}
		}
	}
	window.PressedButton = pressedButton
	if done {
		*autoElapsed = 0
	} else {
		*autoElapsed = elapsed
	}
	return msgWaitOutcome{
		Done:      done,
		Consume0:  consume,
		Consume20: advance,
		Advance:   advance,
		Cursor:    cursor,
		HasCursor: hasCursor,
		Elapsed:   *autoElapsed,
	}, nil
}

// msgWaitHandleTimed 是 0x2158 / 0x14005d4e0：与手动输入、脚本 auto/skip 标志
// 和 0x2153 的计时器都无关的定时等待。
func (m *messageState) msgWaitHandleTimed(slot int, in msgWaitInput, ctx msgWaitContext) (msgWaitOutcome, error) {
	window := m.window(slot)
	if window == nil {
		return msgWaitOutcome{}, fmt.Errorf("missing window sets an unmodeled flag")
	}
	text := m.text(window.TextIndex)
	if text == nil {
		return msgWaitOutcome{}, fmt.Errorf("window without text object")
	}
	if window.Hidden {
		return msgWaitOutcome{Elapsed: m.timedElapsed}, nil
	}
	elapsed := m.timedElapsed + ctx.DeltaMS
	var done bool
	if in.Voice >= 0 && ctx.Settings.SyncVoice {
		playing := false
		if ctx.VoicePlaying != nil {
			p, err := ctx.VoicePlaying(uint8(in.Voice % 4))
			if err != nil {
				return msgWaitOutcome{}, fmt.Errorf("voice status query failed during timed wait")
			}
			playing = p
		}
		if playing {
			elapsed = 0
			done = false
		} else {
			done = elapsed >= ctx.Settings.VoiceWait*100+250
		}
	} else {
		duration, err := msgWaitTextDelay(ctx.Settings, len(text.Glyphs))
		if err != nil {
			return msgWaitOutcome{}, err
		}
		done = elapsed >= duration
	}
	cursor, hasCursor := [2]int32{}, false
	if !done {
		cursor, hasCursor = msgWaitCursorPosition(window, text)
		if hasCursor && window.Object != nil {
			for _, id := range []uint16{2, 3} {
				if child := window.Object.Children[id]; child != nil && child.Draw == nil {
					return msgWaitOutcome{}, fmt.Errorf("wait cursor child has no draw state")
				}
			}
		}
	}
	if done {
		m.timedElapsed = 0
	} else {
		m.timedElapsed = elapsed
	}
	return msgWaitOutcome{
		Done:      done,
		Cursor:    cursor,
		HasCursor: hasCursor,
		Elapsed:   m.timedElapsed,
	}, nil
}

// advance 对应 output::RecordedGlyph::advance：推进延迟与揭示动画。
func (g *glyphRun) advance(delta uint32) {
	if !g.Active {
		return
	}
	available := uint32(0)
	if delta > g.DelayMS {
		available = delta - g.DelayMS
	}
	if delta >= g.DelayMS {
		g.DelayMS = 0
	} else {
		g.DelayMS -= delta
	}
	if available == 0 && (g.DelayMS != 0 || g.RevealMode != 0) {
		return
	}
	g.Shown = true
	g.ElapsedMS += available
	if g.RevealMode == 0 || g.ElapsedMS >= g.DurationMS {
		g.finish()
		return
	}
	switch g.RevealMode {
	case 1:
		g.Opacity = 255 * g.ElapsedMS / g.DurationMS
	case 2:
		g.RevealWidth = g.ElapsedMS * (uint32(g.Size) + 4) / g.DurationMS
	default:
		g.finish()
	}
}

// finish 对应 RecordedGlyph::finish：立即完全揭示。
func (g *glyphRun) finish() {
	g.Active = false
	g.DelayMS = 0
	g.Shown = true
	g.Opacity = 255
	g.RevealWidth = uint32(g.Size) + 4
}

// advanceGlyphs 对应 MessageHost::advance_frame 的文本部分：逐字推进揭示计时。
func (t *textObj) advanceGlyphs(delta uint32) {
	if t == nil {
		return
	}
	for i := range t.Glyphs {
		t.Glyphs[i].advance(delta)
	}
}

// ---------------- Session 适配 ----------------

// msgWaitSettings 从会话设置构造自动推进参数。
func (s *Session) msgWaitSettings() msgWaitSettings {
	return msgWaitSettings{
		Base:      s.autoBaseU,
		PerGlyph:  s.autoPerGlyphU,
		VoiceWait: s.autoVoiceWaitU,
		SyncVoice: s.autoSyncVoice,
	}
}

// msgWaitInput 取当前输入快照。
func (s *Session) msgWaitInput(voice int32) msgWaitInput {
	return msgWaitInput{
		Pressed0:   s.pressedAct[actionLeft],
		Released0:  s.releasedAct[actionLeft],
		Released20: s.releasedAct[actionEnter],
		Held0:      s.heldAct[actionLeft],
		Held7:      s.heldAct[actionSkipKey],
		Held8:      s.heldAct[actionShift],
		PointerX:   s.pointerX,
		PointerY:   s.pointerY,
		Voice:      voice,
	}
}

// msgWaitContext 取当前等待上下文；delta 是帧间隔毫秒。
func (s *Session) msgWaitContext(delta uint32, gestureResult, readEligible bool) msgWaitContext {
	ctx := msgWaitContext{
		Settings:      s.msgWaitSettings(),
		DeltaMS:       delta,
		GestureResult: gestureResult,
		ReadEligible:  readEligible,
		Screen:        [2]uint32{uint32(s.screenW), uint32(s.screenH)},
	}
	ctx.VoicePlaying = func(channel uint8) (bool, error) {
		if int(channel) >= len(s.voicePlaying) {
			return false, nil
		}
		return s.voicePlaying[channel], nil
	}
	return ctx
}

// The two waits share cursor placement while using independent timers.
func (s *Session) msgWaitHandle(slot int, voice int32, readEligible bool) (msgWaitOutcome, error) {
	out, err := s.message.msgWaitHandleWindow(slot, s.msgWaitInput(voice), msgWaitFlags{
		Skip:        s.flags.skip,
		Bypass:      s.flags.bypass,
		AutoAdvance: s.flags.auto,
	}, s.msgWaitContext(s.deltaMS, s.gesture.get(88) >= 0, readEligible), &s.autoElapsed)
	if err == nil {
		s.updateWaitCursor(slot, out)
	}
	return out, err
}

func (s *Session) msgWaitHandleTimed(slot int, voice int32) (msgWaitOutcome, error) {
	out, err := s.message.msgWaitHandleTimed(slot, s.msgWaitInput(voice), s.msgWaitContext(s.deltaMS, false, true))
	if err == nil {
		s.updateWaitCursor(slot, out)
	}
	return out, err
}

func (s *Session) updateWaitCursor(slot int, outcome msgWaitOutcome) {
	window := s.message.window(slot)
	if window == nil || window.Hidden || window.Object == nil {
		return
	}
	for _, id := range [...]uint16{2, 3} {
		child := window.Object.Children[id]
		if child == nil {
			continue
		}
		if visible := !outcome.Done; child.Shown != visible {
			child.Shown = visible
			s.dirty = true
		}
		if outcome.HasCursor {
			x, y := uint32(outcome.Cursor[0]), uint32(outcome.Cursor[1])
			if child.Draw.Words[8] != x || child.Draw.Words[9] != y {
				child.Draw.Words[8], child.Draw.Words[9] = x, y
				s.dirty = true
			}
		}
	}
}
