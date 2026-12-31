package runtime

import (
	"bytes"
	"unicode/utf8"

	"kizuna/enginego/core"
)

// ONScripter_text.cpp 的排版、字形合成和文字等待。游戏字体的字形直接写入正文
// 或字符串精灵的表面，参与原版的窗口、特效和截图合成；无字体时保留宿主文字回退。

// isRotationRequired 对应原版 IS_ROTATION_REQUIRED 宏。
func (e *Engine) isRotationRequired(text []byte) bool {
	if len(text) == 0 {
		return false
	}
	if e.Script.CharLen(text, 0) == 1 {
		return true
	}
	if len(text) < 2 || text[0] != 0x81 {
		return false
	}
	c := text[1]
	if c == 0x50 || c == 0x51 || c == 0x80 {
		return true
	}
	if c >= 0x5b && c <= 0x5d {
		return true
	}
	if c >= 0x60 && c <= 0x64 {
		return true
	}
	return c >= 0x69 && c <= 0x7a
}

// isTranslationRequired 对应原版 IS_TRANSLATION_REQUIRED 宏。
func (e *Engine) isTranslationRequired(text []byte) bool {
	return len(text) >= 2 && text[0] == 0x81 && text[1] >= 0x41 && text[1] <= 0x44
}

// appendRun 追加一条文字 run，并做零宽/空串过滤。
func (e *Engine) appendRun(list *[]core.TextRun, run core.TextRun) {
	if run.Text == "" {
		return
	}
	*list = append(*list, run)
}

// DrawGlyph 对应 ONScripter::drawGlyph。排版保留原版半角网格，
// 字形的覆盖范围和基线来自游戏字体。
func (e *Engine) DrawGlyph(dst *Surface, info *Font, color [3]uint8, text []byte, xy [2]int, cache *Animation, clip *Rect, dstRect *Rect) {
	if info == nil || len(text) == 0 {
		return
	}
	chLen := e.Script.CharLen(text, 0)
	// 字符宽度：双字节字符 2 个半角格，单字节 1 个。
	units := 1
	if chLen > 1 {
		units = 2
	}
	w := units * info.PitchXY[0] / 2
	h := info.FontSizeXY[1]
	if h <= 0 {
		h = info.PitchXY[1]
	}
	dstRect.X = xy[0]
	dstRect.Y = xy[1]
	dstRect.W = w
	dstRect.H = h

	// 两个目标均为空时，DrawString 只在计算紧凑文字精灵尺寸。
	if dst == nil && cache == nil && e.RunSink == nil {
		return
	}
	rotate := info.GetTateyokoMode() == TateMode && e.isRotationRequired(text)
	tateShift := 0
	if info.GetTateyokoMode() == TateMode && e.isTranslationRequired(text) {
		tateShift = info.FontSizeXY[0] / 2
	}

	display := e.Script.DecodeText(text[:chLen])
	if e.glyphs != nil && e.RunSink == nil {
		character, _ := utf8.DecodeRuneInString(display)
		size := info.FontSizeXY[1]
		if info.GetTateyokoMode() == TateMode {
			size = info.FontSizeXY[0]
		}
		size = size * e.ScreenRatio1 / e.ScreenRatio2
		if mask, ok := e.glyphs.glyph(character, size); ok {
			xy[0] += tateShift
			xy[1] -= tateShift
			*dstRect = e.drawRasterGlyph(dst, cache, info, color, mask, xy, clip, rotate)
			if dst == e.AccumulationSurface && dst != nil && !dstRect.Empty() {
				e.frameDirty = true
			}
			return
		}
	}
	run := core.TextRun{
		Text: display,
		X:    int32(dstRect.X + tateShift),
		// 原版 y 是字形顶边；宿主按基线绘制，用约 7/8 字高近似日文字形的 ascent。
		Y:        int32(dstRect.Y + h*7/8),
		Size:     int32(h),
		Color:    0xff000000 | uint32(color[0])<<16 | uint32(color[1])<<8 | uint32(color[2]),
		Bold:     info.IsBold,
		Width:    int32(w),
		Vertical: info.GetTateyokoMode() == TateMode,
	}
	if rotate {
		run.Rotation = 90
	}
	if info.IsShadow {
		if e.RenderFontOutline {
			run.StrokeWidth = 1
			run.StrokeColor = 0xff000000
			if color[0] > 0x80 && color[1] > 0x80 && color[2] > 0x80 {
				run.StrokeColor = 0xffffffff
			}
		} else {
			run.ShadowX = int32(e.ShadeDistance[0])
			run.ShadowY = int32(e.ShadeDistance[1])
			run.ShadowColor = 0x80000000
		}
	}

	if e.RunSink != nil {
		e.appendRun(e.RunSink, run)
		return
	}
	if cache != nil && cache.TransMode == TransString {
		// 按钮/对话框文字不在这里落 run：这些动画可能在任意时机被画出来，
		// 由 ComposeFrame 按当前可见性统一重放，避免重复或遗漏。
		return
	}
	if dst == e.AccumulationSurface || dst == nil {
		e.appendRun(&e.TextRuns, run)
		return
	}
	// 其它离屏文字层（回想等）由各自的合成路径重放，这里不累积。
}

// DrawChar 对应 ONScripter::drawChar。
func (e *Engine) DrawChar(text []byte, info *Font, flushFlag, lookbackFlag bool, surface *Surface, cacheInfo *Animation, clip *Rect) {
	if info == nil || len(text) == 0 {
		return
	}
	origText := text
	if info.IsEndOfLine(0) {
		info.NewLine()
		for i := 0; i < e.IndentOffset; i++ {
			if lookbackFlag && e.CurrentPage != nil {
				e.CurrentPage.Add(0x81)
				e.CurrentPage.Add(0x40)
			}
			info.AdvanceCharInHankaku(2)
		}
	}
	info.OldXY[0] = info.X(false)
	info.OldXY[1] = info.Y(false)

	chLen := e.Script.CharLen(text, 0)
	var glyph [4]byte
	text2 := glyph[:chLen]
	copy(text2, text[:chLen])

	// 原版一个循环最多画 2 个半角字符或 1 个全角字符。
	for i := 0; i < 2; i++ {
		xy := [2]int{
			info.X(true) * e.ScreenRatio1 / e.ScreenRatio2,
			info.Y(true) * e.ScreenRatio1 / e.ScreenRatio2,
		}
		color := info.Color
		var dstRect Rect
		e.DrawGlyph(surface, info, color, text2, xy, cacheInfo, clip, &dstRect)

		if surface == e.AccumulationSurface && !flushFlag &&
			(clip == nil || doClipping(&dstRect, *clip, nil) == 0) {
			e.DirtyRect.Add(dstRect)
		} else if flushFlag {
			if info.IsShadow {
				if e.RenderFontOutline {
					info.AddShadeArea(&dstRect, -1, -1, 2, 2)
				} else {
					info.AddShadeArea(&dstRect, 0, 0, e.ShadeDistance[0], e.ShadeDistance[1])
				}
			}
			e.FlushDirect(dstRect, RefreshNoneMode)
		}

		if chLen > 1 {
			info.AdvanceCharInHankaku(2)
			break
		}
		info.AdvanceCharInHankaku(1)
		if len(text) > 1 {
			text2[0] = text[1]
			text = text[1:]
		} else {
			text2[0] = 0
		}
		if text2[0] == 0 {
			break
		}
	}

	if lookbackFlag && e.CurrentPage != nil {
		for _, b := range origText {
			if b == 0 {
				break
			}
			e.CurrentPage.Add(b)
		}
	}
}

// DrawString 对应 ONScripter::drawString。
func (e *Engine) DrawString(str string, color [3]uint8, info *Font, flushFlag bool, surface *Surface, rect *Rect, cacheInfo *Animation, packHankaku bool) {
	if info == nil {
		return
	}
	startXY := [2]int{info.XY[0], info.XY[1]}
	orgColor := info.Color
	info.Color = color

	buf := []byte(str)
	pos := 0
	skipWhitespace := true
	for pos < len(buf) {
		for pos < len(buf) && buf[pos] == ' ' && skipWhitespace {
			pos++
		}
		if pos < len(buf) && buf[pos] == '`' {
			// ENABLE_1BYTE_CHAR：反引号只是模式切换，不显示。
			pos++
			skipWhitespace = false
			continue
		}
		if pos >= len(buf) {
			break
		}
		if cacheInfo != nil && !cacheInfo.IsTightRegion {
			if buf[pos] == '(' {
				e.StartRuby(buf, pos+1, info)
				pos++
				continue
			}
			if buf[pos] == '/' && e.RubyStruct.Stage == RubyBody {
				info.AddLineOffset(e.RubyStruct.Margin)
				pos = e.RubyStruct.RubyEnd
				if pos < len(buf) && buf[pos] == ')' {
					e.EndRuby(buf, false, false, surface, cacheInfo)
					pos++
				}
				continue
			}
			if buf[pos] == ')' && e.RubyStruct.Stage == RubyBody {
				e.RubyStruct.Stage = RubyNone
				pos++
				continue
			}
			if buf[pos] == '<' {
				pos++
				for pos < len(buf) && buf[pos] >= '0' && buf[pos] <= '9' {
					pos++
				}
				e.InTextbtnFlag = true
				continue
			}
			if buf[pos] == '>' && e.InTextbtnFlag {
				pos++
				e.InTextbtnFlag = false
				continue
			}
		}

		chLen := e.Script.CharLen(buf, pos)
		if chLen > 1 {
			if e.CheckLineBreak(buf[pos:], info) {
				info.NewLine()
				for i := 0; i < e.IndentOffset; i++ {
					info.AdvanceCharInHankaku(2)
				}
			}
			char := make([]byte, chLen)
			copy(char, buf[pos:pos+chLen])
			e.DrawChar(char, info, false, false, surface, cacheInfo, nil)
			pos += chLen
		} else if buf[pos] == 0x0a || (buf[pos] == '\\' && info.IsNewlineAccepted) {
			info.NewLine()
			pos++
		} else {
			char := []byte{buf[pos], 0, 0, 0, 0}
			pos++
			if pos < len(buf) && buf[pos] != 0x0a && packHankaku && e.Script.CharLen(buf, pos) == 1 {
				char[1] = buf[pos]
				pos++
			}
			e.DrawChar(char, info, false, false, surface, cacheInfo, nil)
		}
	}
	info.Color = orgColor

	clippedRect := info.CalcUpdatedArea(startXY)
	scaled := Rect{
		X: clippedRect.X * e.ScreenRatio1 / e.ScreenRatio2,
		Y: clippedRect.Y * e.ScreenRatio1 / e.ScreenRatio2,
		W: clippedRect.W * e.ScreenRatio1 / e.ScreenRatio2,
		H: clippedRect.H * e.ScreenRatio1 / e.ScreenRatio2,
	}
	if info.IsShadow {
		if e.RenderFontOutline {
			info.AddShadeArea(&scaled, -1, -1, 2, 2)
		} else {
			info.AddShadeArea(&scaled, 0, 0, e.ShadeDistance[0], e.ShadeDistance[1])
		}
	}
	if flushFlag {
		e.Flush(e.RefreshShadowTextMode, &scaled, true, false)
	}
	if rect != nil {
		*rect = clippedRect
	}
}

// RestoreTextBuffer 对应 ONScripter::restoreTextBuffer：
// 按当前页文本重新排一遍版，重建文字层。
func (e *Engine) RestoreTextBuffer(surface *Surface) {
	e.clearTextLayer()
	fInfo := e.SentenceFont
	fInfo.Clear()
	if e.CurrentPage == nil {
		return
	}
	text := e.CurrentPage.Text
	for i := 0; i < len(text); i++ {
		if text[i] == 0x0a {
			fInfo.NewLine()
			continue
		}
		if text[i] == '(' {
			e.StartRuby(text, i+1, &fInfo)
			continue
		}
		if text[i] == '/' && e.RubyStruct.Stage == RubyBody {
			fInfo.AddLineOffset(e.RubyStruct.Margin)
			i = e.RubyStruct.RubyEnd - 1
			if i+1 < len(text) && text[i+1] == ')' {
				e.EndRuby(text, false, false, surface, &e.TextInfo)
				i++
			}
			continue
		}
		if text[i] == ')' && e.RubyStruct.Stage == RubyBody {
			e.RubyStruct.Stage = RubyNone
			continue
		}
		size := e.Script.CharLen(text, i)
		if size > 1 {
			if e.CheckLineBreak(text[i:], &fInfo) {
				fInfo.NewLine()
			}
		} else if i+1 < len(text) && text[i+1] != 0x0a && e.Script.CharLen(text, i+1) == 1 {
			size++
		}
		end := min(i+size, len(text))
		e.DrawChar(text[i:end], &fInfo, false, false, surface, &e.TextInfo, nil)
		i = end - 1
	}
}

// EnterTextDisplayMode 对应 ONScripter::enterTextDisplayMode。
func (e *Engine) EnterTextDisplayMode(textFlag bool) {
	if e.LineEnterStatus <= 1 && (e.PretextgosubLabel == "" || e.SaveonFlag) && e.InternalSaveonFlag && textFlag {
		e.StoreSaveFile()
		e.InternalSaveonFlag = false
	}
	if e.DisplayMode&DisplayModeText == 0 {
		e.DirtyRect.Clear()
		e.DirtyRect.Add(e.SentenceFontInfo.Pos)
		e.DisplayMode = DisplayModeText
		if e.SetEffect(&e.WindowEffect) {
			return
		}
		for e.DoEffect(&e.WindowEffect, false) {
		}
		e.TextOnFlag = true
	}
}

// LeaveTextDisplayMode 对应 ONScripter::leaveTextDisplayMode。
func (e *Engine) LeaveTextDisplayMode(forceLeave bool) {
	if e.DisplayMode&DisplayModeText != 0 && (forceLeave || e.EraseTextWindowMode != 0) {
		e.DirtyRect.Add(e.SentenceFontInfo.Pos)
		e.DisplayMode = DisplayModeNormal
		if e.SetEffect(&e.WindowEffect) {
			return
		}
		for e.DoEffect(&e.WindowEffect, false) {
		}
	}
}

// DoClickEnd 对应 ONScripter::doClickEnd。
func (e *Engine) DoClickEnd() bool {
	ret := false
	e.DrawCursorFlag = true
	if e.AutomodeFlag {
		e.EventMode = WaitTextMode | WaitInputMode | WaitVoiceMode | WaitTimerMode
		if e.AutomodeTime < 0 {
			ret = e.WaitEvent(int(-e.AutomodeTime) * e.NumCharsInSentence)
		} else {
			ret = e.WaitEvent(int(e.AutomodeTime))
		}
	} else if e.AutoclickTime > 0 {
		e.EventMode = WaitTimerMode
		ret = e.WaitEvent(int(e.AutoclickTime))
	} else {
		e.EventMode = WaitTextMode | WaitInputMode | WaitTimerMode
		ret = e.WaitEvent(-1)
	}
	e.NumCharsInSentence = 0
	e.DrawCursorFlag = false
	return ret
}

// clickstrAt 是 script_h.getStringBuffer()+offset 的安全版本。
func (e *Engine) clickstrAt(offset int) int {
	buf := e.Script.GetStringBuffer()
	if offset < 0 || offset >= len(buf) {
		return 0
	}
	return e.Script.checkClickstrIn(buf, offset, false)
}

// byteAt 读取 string buffer 的字节，越界返回 0。
func (e *Engine) byteAt(offset int) byte {
	buf := e.Script.GetStringBuffer()
	if offset < 0 || offset >= len(buf) {
		return 0
	}
	return buf[offset]
}

// ClickWait 对应 ONScripter::clickWait。
func (e *Engine) ClickWait(outText []byte) bool {
	e.Flush(RefreshNoneMode, nil, true, false)
	e.SkipMode &^= SkipToEol

	if size := e.clickstrAt(e.StringBufferOffset); size > 0 {
		e.StringBufferOffset += size
	} else {
		e.StringBufferOffset += 2
	}

	if (e.SkipMode&(SkipNormal|SkipToEop) != 0 || e.CtrlPressedStatus != 0) && e.TextgosubLabel == "" {
		e.ClickstrState = ClickNone
		if outText != nil {
			e.DrawChar(outText, &e.SentenceFont, false, true, e.AccumulationSurface, &e.TextInfo, nil)
		} else {
			e.Flush(e.RefreshMode(), nil, true, false)
		}
		e.NumCharsInSentence = 0
		e.EventMode = IdleEventMode
		if e.WaitEvent(0) {
			return false
		}
	} else {
		if outText != nil {
			e.DrawChar(outText, &e.SentenceFont, true, true, e.AccumulationSurface, &e.TextInfo, nil)
			e.NumCharsInSentence++
		}
		for (e.Script.GetEndStatus()&End1ByteChar == 0 && e.byteAt(e.StringBufferOffset) == ' ') ||
			e.byteAt(e.StringBufferOffset) == '\t' {
			e.StringBufferOffset++
		}
		if e.TextgosubLabel != "" {
			e.SaveonFlag = false
			e.TextgosubClickstrState = ClickWait
			if e.byteAt(e.StringBufferOffset) == 0 {
				e.TextgosubClickstrState |= ClickEol
			}
			e.GosubReal(e.TextgosubLabel, e.Script.GetWait(), true)
			e.EventMode = IdleEventMode
			e.WaitEvent(0)
			return false
		}
		if e.byteAt(e.StringBufferOffset) == 0 {
			e.LineEnterStatus = 0
		}
		e.ClickstrState = ClickWait
		if e.DoClickEnd() {
			return false
		}
		e.ClickstrState = ClickNone
		if e.PagetagFlag {
			e.ProcessEOT()
		}
		e.PageEnterStatus = 0
	}
	return true
}

// ClickNewPage 对应 ONScripter::clickNewPage。
func (e *Engine) ClickNewPage(outText []byte) bool {
	if outText != nil {
		e.DrawChar(outText, &e.SentenceFont, true, true, e.AccumulationSurface, &e.TextInfo, nil)
		e.NumCharsInSentence++
	}
	e.Flush(RefreshNoneMode, nil, true, false)
	e.SkipMode &^= SkipToEol

	if size := e.clickstrAt(e.StringBufferOffset); size > 0 {
		e.StringBufferOffset += size
	} else {
		e.StringBufferOffset += 2
	}

	if (e.SkipMode&SkipNormal != 0 || e.CtrlPressedStatus != 0) && e.TextgosubLabel == "" {
		e.NumCharsInSentence = 0
		e.ClickstrState = ClickNewpage
		e.EventMode = IdleEventMode
		if e.WaitEvent(0) {
			return false
		}
	} else {
		for (e.Script.GetEndStatus()&End1ByteChar == 0 && e.byteAt(e.StringBufferOffset) == ' ') ||
			e.byteAt(e.StringBufferOffset) == '\t' {
			e.StringBufferOffset++
		}
		if e.TextgosubLabel != "" {
			e.SaveonFlag = false
			e.TextgosubClickstrState = ClickNewpage
			e.GosubReal(e.TextgosubLabel, e.Script.GetWait(), true)
			e.EventMode = IdleEventMode
			e.WaitEvent(0)
			return false
		}
		if e.byteAt(e.StringBufferOffset) == 0 {
			e.LineEnterStatus = 0
		}
		e.ClickstrState = ClickNewpage
		if e.DoClickEnd() {
			return false
		}
	}
	e.NewPage()
	e.ClickstrState = ClickNone
	return true
}

// StartRuby 对应 ONScripter::startRuby。
func (e *Engine) StartRuby(buf []byte, start int, info *Font) {
	e.RubyStruct.Stage = RubyBody
	e.RubyFont = *info
	if e.RubyStruct.FontSizeXY[0] != -1 {
		e.RubyFont.FontSizeXY[0] = e.RubyStruct.FontSizeXY[0]
	} else {
		e.RubyFont.FontSizeXY[0] = info.FontSizeXY[0] / 2
	}
	if e.RubyStruct.FontSizeXY[1] != -1 {
		e.RubyFont.FontSizeXY[1] = e.RubyStruct.FontSizeXY[1]
	} else {
		e.RubyFont.FontSizeXY[1] = info.FontSizeXY[1] / 2
	}
	e.RubyStruct.BodyCount = 0
	e.RubyStruct.RubyCount = 0
	e.RubyStruct.RubyStart = start

	// The C++ implementation keeps pointers into the complete source text.
	// Keep offsets relative to that same buffer for dialogue, sprites and lookback.
	i := start
	for {
		if i >= len(buf) || buf[i] == ')' || buf[i] == 0 {
			break
		}
		if buf[i] == '/' {
			e.RubyStruct.Stage = RubyRuby
			e.RubyStruct.RubyStart = i + 1
			i++
			continue
		}
		size := e.Script.CharLen(buf, i)
		units := 1
		if size > 1 {
			units = 2
		}
		if e.RubyStruct.Stage == RubyBody {
			e.RubyStruct.BodyCount += units
		} else {
			e.RubyStruct.RubyCount += units
		}
		i += size
	}
	e.RubyStruct.RubyEnd = i
	e.RubyStruct.Stage = RubyBody
	e.RubyStruct.Margin = e.RubyFont.InitRuby(info, e.RubyStruct.BodyCount/2, e.RubyStruct.RubyCount/2)
}

// EndRuby 对应 ONScripter::endRuby。
func (e *Engine) EndRuby(buf []byte, flushFlag, lookbackFlag bool, surface *Surface, cacheInfo *Animation) {
	if e.SentenceFont.RubyOnFlag {
		e.RubyFont.Clear()
		end := min(e.RubyStruct.RubyEnd, len(buf))
		for pos := e.RubyStruct.RubyStart; pos < end; {
			size := e.Script.CharLen(buf, pos)
			if size == 1 && pos+1 < end && e.Script.CharLen(buf, pos+1) == 1 {
				size++
			}
			next := min(pos+size, end)
			e.DrawChar(buf[pos:next], &e.RubyFont, flushFlag, lookbackFlag, surface, cacheInfo, nil)
			pos = next
		}
	}
	e.RubyStruct.Stage = RubyNone
}

// TextCommand 对应 ONScripter::textCommand。
func (e *Engine) TextCommand() int {
	if e.LineEnterStatus <= 1 && (e.PretextgosubLabel == "" || e.SaveonFlag) && e.InternalSaveonFlag {
		e.StoreSaveFile()
		e.InternalSaveonFlag = false
	}
	buf := e.Script.GetStringBuffer()

	tagFlag := true
	openBracket := e.Script.EncodeText("【")
	closeBracket := e.Script.EncodeText("】")
	matchesAt := func(offset int, pattern []byte) bool {
		if offset < 0 || offset+len(pattern) > len(buf) {
			return false
		}
		for k := range pattern {
			if buf[offset+k] != pattern[k] {
				return false
			}
		}
		return true
	}
	if e.byteAt(e.StringBufferOffset) == '[' {
		e.StringBufferOffset++
	} else if e.ZenkakkoFlag && matchesAt(e.StringBufferOffset, openBracket) {
		e.StringBufferOffset += len(openBracket)
	} else {
		tagFlag = false
	}

	startOffset := e.StringBufferOffset
	endOffset := startOffset
	for tagFlag && e.byteAt(e.StringBufferOffset) != 0 {
		if e.ZenkakkoFlag && matchesAt(e.StringBufferOffset, closeBracket) {
			endOffset = e.StringBufferOffset
			e.StringBufferOffset += len(closeBracket)
			break
		} else if e.byteAt(e.StringBufferOffset) == ']' {
			endOffset = e.StringBufferOffset
			e.StringBufferOffset++
			break
		} else {
			e.StringBufferOffset += e.Script.CharLen(buf, e.StringBufferOffset)
		}
	}

	currentScript := e.Script.GetCurrent(false)
	if e.PretextgosubLabel != "" &&
		currentScript > 0 && (e.Script.scriptAt(currentScript-1) == 0x0a || e.Script.scriptAt(currentScript-1) == 0x0d) &&
		(!e.PagetagFlag || e.PageEnterStatus == 0) &&
		e.LineEnterStatus == 0 {

		if e.CurrentPage != nil {
			if endOffset > startOffset {
				e.CurrentPage.Tag = append([]byte(nil), buf[startOffset:endOffset]...)
			} else {
				e.CurrentPage.Tag = nil
			}
		}
		e.SaveonFlag = false
		// gettag reads the bracketed fields from the original line. The script
		// offset cannot index the expanded text token in string_buffer.
		line := e.Script.ScriptBuffer[currentScript:]
		if end := bytes.IndexByte(line, '\n'); end >= 0 {
			line = line[:end]
		}
		e.PretextBuf = string(line)
		e.GosubReal(e.PretextgosubLabel, currentScript, false)
		e.LineEnterStatus = 1
		return RetContinue
	}

	e.EnterTextDisplayMode(true)
	if e.Lua != nil && e.Lua.IsCallbackEnabled(LuaText) {
		if !e.Lua.CallFunction(true, "text") {
			e.ErrorAndExit(e.Lua.ErrorStr)
		}
		e.ProcessEOT()
		return RetContinue
	}
	for e.ProcessText() {
	}
	return RetContinue
}

func bufAt(buf []byte, i int) byte {
	if i < 0 || i >= len(buf) {
		return 0
	}
	return buf[i]
}

// CheckLineBreak 对应 ONScripter::checkLineBreak（禁则处理）。
func (e *Engine) CheckLineBreak(buf []byte, fi *Font) bool {
	if !e.IsKinsoku || fi == nil {
		return false
	}
	// 起点禁则：如果把下一个字符放到行首会违反禁则，就提前换行。
	if e.IsStartKinsoku(string(buf[min(2, len(buf)):])) ||
		(len(buf) > 2 && buf[2] == '_' && e.IsStartKinsoku(string(buf[min(3, len(buf)):]))) {
		buf2 := buf
		i := 2
		if len(buf2) > 2 && buf2[2] == '_' {
			buf2 = buf2[1:]
		}
		for !fi.IsEndOfLine(i) {
			if i+2 >= len(buf2) || buf2[i+2] == 0x0a || buf2[i+2] == 0 {
				break
			} else if e.Script.CharLen(buf2, i+2) == 1 {
				buf2 = buf2[1:]
			} else if e.IsStartKinsoku(string(buf2[min(i+2, len(buf2)):])) {
				i += 2
			} else {
				break
			}
		}
		if fi.IsEndOfLine(i) {
			return true
		}
	}
	// 终点禁则：行尾不能是被禁字符。
	if e.IsEndKinsoku(string(buf)) {
		buf2 := buf
		i := 2
		for !fi.IsEndOfLine(i) {
			if i+2 >= len(buf2) || buf2[i+2] == 0x0a || buf2[i+2] == 0 {
				break
			} else if e.Script.CharLen(buf2, i+2) == 1 {
				buf2 = buf2[1:]
			} else if e.IsEndKinsoku(string(buf2[min(i, len(buf2)):])) {
				i += 2
			} else {
				break
			}
		}
		if fi.IsEndOfLine(i) {
			return true
		}
	}
	return false
}

// ProcessEOT 对应 ONScripter::processEOT。
func (e *Engine) ProcessEOT() {
	if e.SkipMode&SkipToEol != 0 {
		e.Flush(e.RefreshMode(), nil, true, false)
		e.SkipMode &^= SkipToEol
	}
	if !e.SentenceFont.IsLineEmpty() && !e.NewLineSkipFlag {
		if !e.SentenceFont.IsEndOfLine(0) && e.CurrentPage != nil {
			e.CurrentPage.Add(0x0a)
		}
		e.SentenceFont.NewLine()
	}
	if !e.NewLineSkipFlag && !e.PagetagFlag && e.LineEnterStatus == 2 {
		e.LineEnterStatus = 0
	}
}

// ProcessText 对应 ONScripter::processText：逐字处理一句话。
func (e *Engine) ProcessText() bool {
	buf := e.Script.GetStringBuffer()
	for (e.Script.GetEndStatus()&End1ByteChar == 0 && e.byteAt(e.StringBufferOffset) == ' ') ||
		e.byteAt(e.StringBufferOffset) == '\t' {
		e.StringBufferOffset++
	}
	if e.byteAt(e.StringBufferOffset) == 0 {
		e.ProcessEOT()
		return false
	}
	e.LineEnterStatus = 2
	if e.PagetagFlag {
		e.PageEnterStatus = 1
	}
	e.NewLineSkipFlag = false
	ch := e.byteAt(e.StringBufferOffset)

	if chLen := e.Script.CharLen(buf, e.StringBufferOffset); chLen > 1 {
		if e.CheckLineBreak(buf[e.StringBufferOffset:], &e.SentenceFont) {
			e.SentenceFont.NewLine()
			for i := 0; i < e.IndentOffset; i++ {
				if e.CurrentPage != nil {
					e.CurrentPage.Add(0x81)
					e.CurrentPage.Add(0x40)
				}
				e.SentenceFont.AdvanceCharInHankaku(2)
			}
		}
		outText := make([]byte, chLen)
		copy(outText, buf[e.StringBufferOffset:e.StringBufferOffset+chLen])

		if e.Script.checkClickstrIn(buf, e.StringBufferOffset, false) > 0 {
			if e.SentenceFont.GetRemainingLine() <= e.ClickstrLine {
				return e.ClickNewPage(outText)
			}
			return e.ClickWait(outText)
		}
		e.ClickstrState = ClickNone

		waitTime := e.SentenceFont.WaitTime
		if waitTime == -1 {
			waitTime = e.DefaultTextSpeed[e.TextSpeedNo]
		}
		if e.SkipMode != 0 || e.CtrlPressedStatus != 0 || waitTime == 0 {
			e.DrawChar(outText, &e.SentenceFont, false, true, e.AccumulationSurface, &e.TextInfo, nil)
		} else {
			e.DrawChar(outText, &e.SentenceFont, true, true, e.AccumulationSurface, &e.TextInfo, nil)
			e.EventMode = WaitTimerMode | WaitInputMode
			e.WaitEvent(waitTime)
		}
		e.NumCharsInSentence++
		e.StringBufferOffset += chLen
		return true
	}
	switch {
	case ch == '@':
		return e.ClickWait(nil)
	case ch == '\\':
		return e.ClickNewPage(nil)
	case ch == '_':
		e.StringBufferOffset++
		matched := e.Script.checkClickstrIn(buf, e.StringBufferOffset, true)
		if matched > 0 {
			outText := buf[e.StringBufferOffset : e.StringBufferOffset+matched]
			if outText[0] != '@' && outText[0] != '\\' {
				flushFlag := e.SkipMode == 0 && e.CtrlPressedStatus == 0
				e.DrawChar(outText, &e.SentenceFont, flushFlag, true, e.AccumulationSurface, &e.TextInfo, nil)
			}
			e.StringBufferOffset += matched
		}
		return true
	case ch == '!' && e.Script.GetEndStatus()&End1ByteChar == 0:
		e.StringBufferOffset++
		switch e.byteAt(e.StringBufferOffset) {
		case 's':
			e.StringBufferOffset++
			if e.byteAt(e.StringBufferOffset) == 'd' {
				e.SentenceFont.WaitTime = -1
				e.StringBufferOffset++
			} else {
				t := 0
				for e.byteAt(e.StringBufferOffset) >= '0' && e.byteAt(e.StringBufferOffset) <= '9' {
					t = t*10 + int(e.byteAt(e.StringBufferOffset)) - '0'
					e.StringBufferOffset++
				}
				e.SentenceFont.WaitTime = t
				for e.byteAt(e.StringBufferOffset) == ' ' || e.byteAt(e.StringBufferOffset) == '\t' {
					e.StringBufferOffset++
				}
			}
		case 'w', 'd':
			flag := e.byteAt(e.StringBufferOffset) == 'd'
			e.StringBufferOffset++
			t := 0
			for e.byteAt(e.StringBufferOffset) >= '0' && e.byteAt(e.StringBufferOffset) <= '9' {
				t = t*10 + int(e.byteAt(e.StringBufferOffset)) - '0'
				e.StringBufferOffset++
			}
			for e.byteAt(e.StringBufferOffset) == ' ' || e.byteAt(e.StringBufferOffset) == '\t' {
				e.StringBufferOffset++
			}
			if e.SkipMode == 0 && e.CtrlPressedStatus == 0 {
				e.EventMode = WaitTimerMode
				if flag {
					e.EventMode |= WaitInputMode
				}
				e.WaitEvent(t)
			}
		}
		return true
	case ch == '#' && e.Script.GetEndStatus()&End1ByteChar == 0:
		e.ReadColor(&e.SentenceFont.Color, string(buf[min(e.StringBufferOffset, len(buf)):]))
		e.ReadColor(&e.RubyFont.Color, string(buf[min(e.StringBufferOffset, len(buf)):]))
		e.StringBufferOffset += 7
		return true
	case ch == '(' && (!e.EnglishMode || e.Script.GetEndStatus()&End1ByteChar == 0):
		if e.CurrentPage != nil {
			e.CurrentPage.Add('(')
		}
		e.StartRuby(buf, e.StringBufferOffset+1, &e.SentenceFont)
		e.StringBufferOffset++
		return true
	case ch == '/' && e.Script.GetEndStatus()&End1ByteChar == 0:
		if e.RubyStruct.Stage == RubyBody {
			if e.CurrentPage != nil {
				e.CurrentPage.Add('/')
			}
			e.SentenceFont.AddLineOffset(e.RubyStruct.Margin)
			e.StringBufferOffset = e.RubyStruct.RubyEnd
			if e.byteAt(e.RubyStruct.RubyEnd) == ')' {
				if e.SkipMode != 0 || e.CtrlPressedStatus != 0 {
					e.EndRuby(buf, false, true, e.AccumulationSurface, &e.TextInfo)
				} else {
					e.EndRuby(buf, true, true, e.AccumulationSurface, &e.TextInfo)
				}
				if e.CurrentPage != nil {
					e.CurrentPage.Add(')')
				}
				e.StringBufferOffset++
			}
			return true
		}
		e.NewLineSkipFlag = true
		e.StringBufferOffset++
		if e.byteAt(e.StringBufferOffset) != 0 {
			e.ErrorAndExit("'new line' must follow '/'.")
		}
		return true
	case ch == ')' && e.Script.GetEndStatus()&End1ByteChar == 0 && e.RubyStruct.Stage == RubyBody:
		if e.CurrentPage != nil {
			e.CurrentPage.Add(')')
		}
		e.StringBufferOffset++
		e.RubyStruct.Stage = RubyNone
		return true
	case ch == '<' && (!e.EnglishMode || e.Script.GetEndStatus()&End1ByteChar == 0):
		if e.CurrentPage != nil {
			e.CurrentPage.Add('<')
		}
		e.StringBufferOffset++
		for e.byteAt(e.StringBufferOffset) >= '0' && e.byteAt(e.StringBufferOffset) <= '9' {
			if e.CurrentPage != nil {
				e.CurrentPage.Add(e.byteAt(e.StringBufferOffset))
			}
			e.StringBufferOffset++
		}
		e.InTextbtnFlag = true
		return true
	case ch == '>' && e.InTextbtnFlag && (!e.EnglishMode || e.Script.GetEndStatus()&End1ByteChar == 0):
		if e.CurrentPage != nil {
			e.CurrentPage.Add('>')
		}
		e.StringBufferOffset++
		e.InTextbtnFlag = false
		return true
	}

	outText := []byte{ch, 0}
	matched := e.Script.checkClickstrIn(buf, e.StringBufferOffset, false)
	if matched > 0 {
		if matched == 2 {
			outText[1] = e.byteAt(e.StringBufferOffset + 1)
		}
		if e.SentenceFont.GetRemainingLine() <= e.ClickstrLine {
			return e.ClickNewPage(outText)
		}
		return e.ClickWait(outText)
	} else if e.byteAt(e.StringBufferOffset+1) != 0 &&
		e.Script.checkClickstrIn(buf, e.StringBufferOffset+1, false) == 1 &&
		e.Script.GetEndStatus()&End1ByteChar != 0 {
		if e.byteAt(e.StringBufferOffset+2) != 0 && e.Script.checkClickstrIn(buf, e.StringBufferOffset+2, false) > 0 {
			e.ClickstrState = ClickNone
		} else if e.byteAt(e.StringBufferOffset+1) == '@' {
			return e.ClickWait(outText)
		} else if e.byteAt(e.StringBufferOffset+1) == '\\' {
			return e.ClickNewPage(outText)
		} else {
			outText[1] = e.byteAt(e.StringBufferOffset + 1)
			if e.SentenceFont.GetRemainingLine() <= e.ClickstrLine {
				return e.ClickNewPage(outText)
			}
			return e.ClickWait(outText)
		}
	} else {
		e.ClickstrState = ClickNone
	}

	flushFlag := true
	if e.SkipMode != 0 || e.CtrlPressedStatus != 0 {
		flushFlag = false
	}
	if e.byteAt(e.StringBufferOffset+1) != 0 && e.Script.GetEndStatus()&End1ByteChar == 0 {
		outText[1] = e.byteAt(e.StringBufferOffset + 1)
		e.DrawChar(outText, &e.SentenceFont, flushFlag, true, e.AccumulationSurface, &e.TextInfo, nil)
		e.NumCharsInSentence++
	} else if e.Script.GetEndStatus()&End1ByteChar != 0 {
		e.DrawChar(outText, &e.SentenceFont, flushFlag, true, e.AccumulationSurface, &e.TextInfo, nil)
		e.NumCharsInSentence++
	}
	waitTime := e.SentenceFont.WaitTime
	if waitTime == -1 {
		waitTime = e.DefaultTextSpeed[e.TextSpeedNo]
	}
	if e.SkipMode == 0 && e.CtrlPressedStatus == 0 && waitTime != 0 {
		e.EventMode = WaitTimerMode | WaitInputMode
		e.WaitEvent(waitTime)
	}
	if e.byteAt(e.StringBufferOffset+1) != 0 && e.Script.GetEndStatus()&End1ByteChar == 0 {
		e.StringBufferOffset++
	}
	e.StringBufferOffset++
	return true
}

// layoutAnimationText 把文字动画（按钮、对话框等）按当前坐标展开成 run。
//
// 这些动画在脚本运行期间可能被反复画，所以不在绘制时累积 run，
// 而是在合成时按"当前可见性"统一重放，避免重复或遗漏。
func (e *Engine) layoutAnimationText(anim *Animation, out *[]core.TextRun) {
	if anim == nil || anim.FileName == "" {
		return
	}
	cell := anim.CurrentCell
	if cell < 0 || cell >= len(anim.ColorList) {
		cell = 0
	}
	var color [3]uint8
	if len(anim.ColorList) > 0 {
		color = anim.ColorList[cell]
	}
	f := Font{
		FontSizeXY: [2]int{anim.FontSizeXY[0], anim.FontSizeXY[1]},
		PitchXY:    [2]int{anim.FontPitch[0], anim.FontPitch[1]},
		Color:      color,
		TopXY:      [2]int{anim.Pos.X, anim.Pos.Y},
	}
	if f.FontSizeXY[0] <= 0 {
		f.FontSizeXY[0] = DefaultFontSize
	}
	if f.FontSizeXY[1] <= 0 {
		f.FontSizeXY[1] = DefaultFontSize
	}
	if f.PitchXY[0] <= 0 {
		f.PitchXY[0] = f.FontSizeXY[0]
	}
	if f.PitchXY[1] <= 0 {
		f.PitchXY[1] = f.FontSizeXY[1] + 2
	}
	f.NumXY = [2]int{
		max(1, anim.Pos.W/(max(1, f.PitchXY[0])/2)),
		max(1, anim.Pos.H/max(1, f.PitchXY[1])),
	}
	text := []byte(anim.FileName)
	for pos := 0; pos < len(text); {
		if text[pos] == 0x0a {
			f.NewLine()
			pos++
			continue
		}
		chLen := e.Script.CharLen(text, pos)
		if f.IsEndOfLine(0) {
			f.NewLine()
		}
		x, y := f.X(true), f.Y(true)
		run := core.TextRun{
			Text:  e.Script.DecodeText(text[pos : pos+chLen]),
			X:     int32(x),
			Y:     int32(y + f.FontSizeXY[1]*7/8),
			Size:  int32(f.FontSizeXY[1]),
			Color: 0xff000000 | uint32(color[0])<<16 | uint32(color[1])<<8 | uint32(color[2]),
			Width: int32(min(chLen, 2) * f.PitchXY[0] / 2),
		}
		*out = append(*out, run)
		if chLen >= 2 {
			f.AdvanceCharInHankaku(2)
		} else {
			f.AdvanceCharInHankaku(1)
		}
		pos += chLen
	}
}
