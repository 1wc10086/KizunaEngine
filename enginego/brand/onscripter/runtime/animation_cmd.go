package runtime

import (
	"kizuna/enginego/brand/onscripter/archive"
	"kizuna/enginego/core"
)

// 本文件是 ONScripter_animation.cpp 的移植：动画的推进、带标签图片名的
// 解析、动画信息初始化、合成与光标加载。
//
// 字符串精灵与原版一样在建立各状态时栅格化，逐帧呈现复用同一张表面。

// DefaultCursorWait / DefaultCursorNewpage 对应原版的两个默认光标。
const (
	DefaultCursorWait    = ":l/3,160,2;cursor0.bmp"
	DefaultCursorNewpage = ":l/3,160,2;cursor1.bmp"
)

// CalcDurationToNextAnimation 对应 ONScripter::calcDurationToNextAnimation：
// 返回距下一个动画帧最近的毫秒数，0 表示没有待推进的动画。
func (e *Engine) CalcDurationToNextAnimation() int {
	minTime := 0 // 最小下一帧时间
	update := func(anim *Animation) {
		if anim.Visible && anim.IsAnimatable {
			if minTime == 0 || minTime > anim.NextTime {
				minTime = anim.NextTime
			}
		}
	}

	for i := 0; i < 3; i++ {
		update(&e.TachiInfo[i])
	}
	for i := range e.SpriteInfo {
		update(&e.SpriteInfo[i])
	}
	for i := range e.Sprite2Info {
		update(&e.Sprite2Info[i])
	}

	if e.TextgosubLabel == "" &&
		(e.ClickstrState == ClickWait || e.ClickstrState == ClickNewpage) {
		anim := &e.CursorInfo[0] // CLICK_WAIT
		if e.ClickstrState == ClickNewpage {
			anim = &e.CursorInfo[1]
		}
		update(anim)
	}

	if e.Lua != nil && !e.Script.IsExternalScript() {
		state := luaBindStateFor(e.Lua)
		if state.isAnimatable && (minTime == 0 || minTime > state.nextTime) {
			minTime = state.nextTime
		}
	}
	return minTime
}

// ProceedAnimation 对应 ONScripter::proceedAnimation：推进所有动画，
// 并把发生变化的区域标记为脏区。
func (e *Engine) ProceedAnimation(currentTime int) {
	refresh := e.RefreshMode()
	if e.DrawCursorFlag {
		refresh |= RefreshCursorMode
	}

	// All cells for this tick are advanced before recomposing. Several
	// overlapping sprites (especially a fullscreen layer) need only one pass.
	dirty := DirtyRect{ScreenWidth: e.ScreenWidth, ScreenHeight: e.ScreenHeight}
	for i := range e.TachiInfo {
		if e.TachiInfo[i].ProceedAnimation(currentTime) {
			dirty.Add(e.TachiInfo[i].Pos)
		}
	}
	for i := len(e.SpriteInfo) - 1; i >= 0; i-- {
		anim := &e.SpriteInfo[i]
		if anim.TransMode == TransLayer {
			if anim.Visible && anim.IsAnimatable && anim.NextTime <= currentTime {
				if layer := e.LayerAt(anim.LayerNo); layer != nil && layer.Handler != nil {
					layer.Handler.Update()
					anim.NextTime = currentTime + max(1, int(layer.Interval))
					dirty.Add(anim.Pos)
				}
			}
		} else if anim.ProceedAnimation(currentTime) {
			dirty.Add(anim.Pos)
		}
	}
	for i := len(e.Sprite2Info) - 1; i >= 0; i-- {
		if anim := &e.Sprite2Info[i]; anim.ProceedAnimation(currentTime) {
			dirty.Add(anim.BoundingRect)
		}
	}
	e.proceedLuaAnimation(currentTime)

	if e.TextgosubLabel == "" &&
		(e.ClickstrState == ClickWait || e.ClickstrState == ClickNewpage) {
		anim := &e.CursorInfo[0] // CLICK_WAIT
		if e.ClickstrState == ClickNewpage {
			anim = &e.CursorInfo[1]
		}

		if anim.ProceedAnimation(currentTime) {
			dstRect := anim.Pos
			if !anim.AbsFlag {
				dstRect.X += e.SentenceFont.X(true) * e.ScreenRatio1 / e.ScreenRatio2
				dstRect.Y += e.SentenceFont.Y(true) * e.ScreenRatio1 / e.ScreenRatio2
			}
			// 防止光标被重复绘制成宽条
			if dstRect.W > dstRect.H {
				dstRect.W = dstRect.H
			}
			dirty.Add(dstRect)
		}
	}
	if !dirty.BoundingBox.Empty() {
		e.FlushDirect(dirty.BoundingBox, refresh)
	}
}

// SetupAnimationInfo 对应 ONScripter::setupAnimationInfo：按标签解析的
// 结果加载图片或排版文字，填充 anim 的表面、位置和尺寸。
func (e *Engine) SetupAnimationInfo(anim *Animation, info *Font) {
	if anim.TransMode != TransString &&
		anim.FileName != "" && anim.SurfaceName != "" &&
		anim.FileName == anim.SurfaceName &&
		((anim.MaskFileName == "" && anim.MaskSurfaceName == "") ||
			(anim.MaskFileName != "" && anim.MaskSurfaceName == "" &&
				anim.MaskFileName == anim.MaskSurfaceName)) {
		return
	}

	anim.DeleteSurface(true)
	anim.AbsFlag = true
	anim.SurfaceName = anim.FileName
	if anim.MaskFileName != "" {
		anim.MaskSurfaceName = anim.MaskFileName
	}

	if anim.TransMode == TransString {
		fInfo := e.SentenceFont
		if info != nil {
			fInfo = *info
		}
		fInfo.RubyOnFlag = anim.IsRubyDrawable

		if anim.FontSizeXY[0] >= 0 { // Sprite / lsp 字符串
			fInfo.SetTateyokoMode(0)
			fInfo.TopXY[0] = anim.OrigPos.X
			fInfo.TopXY[1] = anim.OrigPos.Y
			if anim.IsSingleLine {
				fInfo.SetLineArea(len(anim.FileName)/2 + 1)
			}
			fInfo.Clear()

			fInfo.FontSizeXY[0] = anim.FontSizeXY[0]
			fInfo.FontSizeXY[1] = anim.FontSizeXY[1]
			fInfo.PitchXY[0] = anim.FontPitch[0]
			fInfo.PitchXY[1] = anim.FontPitch[1]
		}

		var pos Rect
		if anim.IsTightRegion {
			color := [3]uint8{}
			if anim.CurrentCell >= 0 && anim.CurrentCell < len(anim.ColorList) {
				color = anim.ColorList[anim.CurrentCell]
			}
			pos = Rect{
				X: fInfo.X(true),
				Y: fInfo.Y(true),
				W: e.MeasureText(&fInfo, []byte(anim.FileName)),
				H: fInfo.FontSizeXY[1],
			}
			e.DrawString(anim.FileName, color, &fInfo, false, nil, &pos, nil, false)
		} else {
			xyBak := fInfo.XY
			fInfo.SetXY(fInfo.NumXY[0]-1, fInfo.NumXY[1]-1)
			pos = fInfo.CalcUpdatedArea([2]int{0, 0})
			fInfo.XY = xyBak
		}

		if info != nil {
			info.XY = fInfo.XY
		}

		anim.OrigPos.W = pos.W
		anim.OrigPos.H = pos.H
		// scalePosWH：只缩放宽高
		anim.Pos.W = anim.OrigPos.W * e.ScreenRatio1 / e.ScreenRatio2
		anim.Pos.H = anim.OrigPos.H * e.ScreenRatio1 / e.ScreenRatio2
		anim.AllocImage(anim.Pos.W*anim.NumOfCells, anim.Pos.H)
		anim.Fill(0, 0, 0, 0)

		fInfo.TopXY[0], fInfo.TopXY[1] = 0, 0
		currentCell := anim.CurrentCell
		for i := 0; i < anim.NumOfCells; i++ {
			anim.CurrentCell = i
			fInfo.Clear()
			color := [3]uint8{}
			if i < len(anim.ColorList) {
				color = anim.ColorList[i]
			}
			e.DrawString(anim.FileName, color, &fInfo, false, nil, nil, anim, false)
		}
		anim.CurrentCell = currentCell
		return
	}

	// 图层动画：文件名 "*n" 表示第 n 个内建图层。
	if len(anim.FileName) > 0 && anim.FileName[0] == '*' {
		anim.TransMode = TransLayer
		no := 0
		for i := 1; i < len(anim.FileName) && anim.FileName[i] >= '0' && anim.FileName[i] <= '9'; i++ {
			no = no*10 + int(anim.FileName[i]) - '0'
		}
		anim.LayerNo = no
		if li := e.LayerAt(no); li != nil && li.Handler != nil {
			anim.Pos = Rect{X: 0, Y: 0, W: e.ScreenWidth, H: e.ScreenHeight}
			li.Handler.SetSpriteInfo(e.SpriteInfo, anim)
			anim.DurationList = []int{int(li.Interval)}
			anim.NextTime = e.Now() + int(li.Interval)
			anim.IsAnimatable = true
			core.Logf("setup a sprite for layer %d", no)
		} else {
			anim.LayerNo = -1
		}
		return
	}

	// 图片类转场
	hasAlpha := false
	location := 0
	alphaBuf := []byte{anim.DefaultAlpha}
	surface := e.LoadImage(anim.FileName, &hasAlpha, &location, alphaBuf)
	anim.DefaultAlpha = alphaBuf[0]

	var surfaceM *Surface
	if anim.TransMode == TransMask {
		surfaceM = e.LoadImage(anim.MaskFileName, nil, nil, nil)
	}
	surface = anim.SetupImageAlpha(surface, surfaceM, hasAlpha)

	if surface != nil &&
		e.ScreenRatio2 != e.ScreenRatio1 &&
		(!e.DisableRescaleFlag || location == archive.ArchiveTypeNone) {
		srcS := surface
		w := srcS.W * e.ScreenRatio1 / e.ScreenRatio2
		if w == 0 {
			w = 1
		}
		h := srcS.H * e.ScreenRatio1 / e.ScreenRatio2
		if h == 0 {
			h = 1
		}
		surface = NewTransparentSurface(w, h)
		ResizeSurface(srcS, surface)
	}

	anim.SetImage(surface)
}

// ParseTaggedString 对应 ONScripter::parseTaggedString：把 ":l/3,160,2;file"
// 这类图片名拆成转场模式、cell 数、每格时长、颜色与真实文件名。
func (e *Engine) ParseTaggedString(anim *Animation) {
	if anim.ImageName == "" {
		return
	}
	anim.RemoveTag()

	buffer := anim.ImageName
	pos := 0
	anim.NumOfCells = 1
	anim.TransMode = e.TransMode

	if buffer[0] == ':' {
		pos++
		for pos < len(buffer) && buffer[pos] == ' ' {
			pos++
		}

		if pos < len(buffer) {
			switch buffer[pos] {
			case 'a':
				anim.TransMode = TransAlpha
				pos++
			case 'l':
				anim.TransMode = TransTopLeft
				pos++
			case 'r':
				anim.TransMode = TransTopRight
				pos++
			case 'c':
				anim.TransMode = TransCopy
				pos++
			case 's':
				anim.TransMode = TransString
				pos++
				anim.NumOfCells = 0
				if pos < len(buffer) && buffer[pos] == '/' {
					pos++
					anim.FontSizeXY[0], _ = animCmdReadInt(buffer, &pos)
					var comma bool
					anim.FontSizeXY[1], comma = animCmdReadInt(buffer, &pos)
					anim.FontPitch[0] = anim.FontSizeXY[0]
					anim.FontPitch[1] = anim.FontSizeXY[0] // dummy
					if comma {
						var delta int
						delta, comma = animCmdReadInt(buffer, &pos)
						anim.FontPitch[0] += delta
						if comma {
							animCmdReadInt(buffer, &pos) // 0=normal 1=no AA 2=Fukuro
						}
					}
				} else {
					anim.FontSizeXY = e.SentenceFont.FontSizeXY
					anim.FontPitch = e.SentenceFont.PitchXY
				}

				for pos < len(buffer) && buffer[pos] != '#' {
					pos++
				}
				i := 0
				for pos+i < len(buffer) && buffer[pos+i] == '#' {
					anim.NumOfCells++
					i += 7
				}
				anim.ColorList = make([][3]uint8, anim.NumOfCells)
				for j := 0; j < anim.NumOfCells; j++ {
					if pos < len(buffer) {
						e.ReadColor(&anim.ColorList[j], buffer[pos:])
						pos += 7
					}
				}
			case 'm':
				anim.TransMode = TransMask
				pos++
				start := pos
				for pos < len(buffer) && buffer[pos] != ';' && buffer[pos] != 0x0a {
					pos++
				}
				if pos < len(buffer) && buffer[pos] == ';' {
					e.SetStr(&anim.MaskFileName, buffer[start:pos], -1)
				}
			case '#':
				anim.TransMode = TransDirect
				e.ReadColor(&anim.DirectColor, buffer[pos:])
				pos += 7
			case '!':
				anim.TransMode = TransPallette
				pos++
				anim.PalletteNumber = e.getNumberFromBuffer(buffer, &pos)
			}
		}

		if anim.TransMode != TransString {
			for pos < len(buffer) && buffer[pos] != '/' && buffer[pos] != ';' {
				pos++
			}
		}
	}

	if pos < len(buffer) && buffer[pos] == '/' && anim.TransMode != TransString {
		pos++
		anim.NumOfCells = e.getNumberFromBuffer(buffer, &pos)
		if anim.NumOfCells == 0 {
			core.Logf("ONScripter::parseTaggedString  The number of cells is 0")
			return
		}

		anim.DurationList = make([]int, anim.NumOfCells)
		if pos < len(buffer) && buffer[pos] == ',' {
			pos++
			if pos < len(buffer) && buffer[pos] == '<' {
				pos++
				for i := 0; i < anim.NumOfCells; i++ {
					anim.DurationList[i] = e.getNumberFromBuffer(buffer, &pos)
					pos++
				}
			} else {
				anim.DurationList[0] = e.getNumberFromBuffer(buffer, &pos)
				for i := 1; i < anim.NumOfCells; i++ {
					anim.DurationList[i] = anim.DurationList[0]
				}
			}
			anim.NextTime = e.Now() + anim.DurationList[0]
			pos++
			if pos < len(buffer) {
				anim.LoopMode = int(buffer[pos]) - '0' // 3...无动画
				pos++
			}
		} else {
			for i := range anim.DurationList {
				anim.DurationList[i] = 0
			}
			anim.LoopMode = 3 // 3...无动画
		}
		if anim.LoopMode != 3 {
			anim.IsAnimatable = true
		}

		for pos < len(buffer) && buffer[pos] != ';' {
			pos++
		}
	}

	if pos < len(buffer) && buffer[pos] == ';' && anim.TransMode != TransString {
		pos++
	}

	if anim.TransMode == TransString && pos < len(buffer) && buffer[pos] == '$' {
		anim.FileName = e.animCmdExpandText(buffer[pos:])
	} else if pos <= len(buffer) {
		anim.FileName = buffer[pos:]
	}
}

// DrawTaggedSurface 对应 ONScripter::drawTaggedSurface：把 anim 混合到 dst。
func (e *Engine) DrawTaggedSurface(dst *Surface, anim *Animation, clip Rect) {
	if anim.TransMode == TransLayer {
		if anim.LayerNo >= 0 {
			if li := e.LayerAt(anim.LayerNo); li != nil && li.Handler != nil {
				li.Handler.Refresh(dst, clip)
			}
		}
		return
	}
	polyRect := anim.Pos
	if !anim.AbsFlag {
		polyRect.X += e.SentenceFont.X(true) * e.ScreenRatio1 / e.ScreenRatio2
		polyRect.Y += e.SentenceFont.Y(true) * e.ScreenRatio1 / e.ScreenRatio2
	}


	if !anim.AffineFlag {
		anim.BlendOnSurface(dst, polyRect.X, polyRect.Y, clip, anim.Trans)
	} else {
		anim.BlendOnSurface2(dst, polyRect.X, polyRect.Y, clip, anim.Trans)
	}
}

// StopAnimation 对应 ONScripter::stopAnimation：把光标所在区域标脏。
func (e *Engine) StopAnimation(click int) {
	if e.TextgosubLabel != "" {
		return
	}

	var no int
	switch click {
	case ClickWait:
		no = 0
	case ClickNewpage:
		no = 1
	default:
		return
	}

	if e.CursorInfo[no].ImageSurface == nil {
		return
	}

	dstRect := e.CursorInfo[no].Pos
	if !e.CursorInfo[no].AbsFlag {
		dstRect.X += e.SentenceFont.X(true) * e.ScreenRatio1 / e.ScreenRatio2
		dstRect.Y += e.SentenceFont.Y(true) * e.ScreenRatio1 / e.ScreenRatio2
	}
	e.FlushDirect(dstRect, e.RefreshMode())
}

// LoadCursor 对应 ONScripter::loadCursor：解析并加载点击等待光标。
func (e *Engine) LoadCursor(no int, str string, x, y int, absFlag bool) {
	ai := &e.CursorInfo[no]

	if str != "" {
		ai.SetImageName(str)
	} else if no == 0 {
		ai.SetImageName(DefaultCursorWait)
	} else {
		ai.SetImageName(DefaultCursorNewpage)
	}

	ai.OrigPos.X = x
	ai.OrigPos.Y = y
	// scalePosXY：只缩放左上角坐标
	ai.Pos.X = ai.OrigPos.X * e.ScreenRatio1 / e.ScreenRatio2
	ai.Pos.Y = ai.OrigPos.Y * e.ScreenRatio1 / e.ScreenRatio2

	e.ParseTaggedString(ai)
	e.SetupAnimationInfo(ai, nil)

	if e.FilelogFlag {
		// 存档日志需要记录光标文件
		e.Script.FindAndAddLog(&e.Script.LogInfo[FileLog], ai.FileName, true)
	}
	ai.AbsFlag = absFlag
	if ai.ImageSurface != nil {
		ai.Visible = true
	} else {
		ai.Remove()
	}

	if str == "" {
		ai.DeleteImageName()
	}
}

// animCmdReadInt 从 s 的 *pos 处读一个十进制整数；若后面跟着逗号则一并
// 跳过，comma 返回是否吃到了逗号（对应原版 readInt 里的 checkComma）。
func animCmdReadInt(s string, pos *int) (value int, comma bool) {
	skipSpace := func() {
		for *pos < len(s) && (s[*pos] == ' ' || s[*pos] == '\t') {
			(*pos)++
		}
	}
	skipSpace()

	sign := 1
	if *pos < len(s) && (s[*pos] == '-' || s[*pos] == '+') {
		if s[*pos] == '-' {
			sign = -1
		}
		(*pos)++
	}
	for *pos < len(s) && s[*pos] >= '0' && s[*pos] <= '9' {
		value = value*10 + int(s[*pos]-'0')
		(*pos)++
	}
	value *= sign

	skipSpace()
	if *pos < len(s) && s[*pos] == ',' {
		comma = true
		(*pos)++
		skipSpace()
	}
	return value, comma
}

// animCmdExpandText 展开 "$变量" 形式的文本（$123 或 $别名）。
// 更复杂的表达式原样保留，交给文字层处理。
func (e *Engine) animCmdExpandText(str string) string {
	if len(str) == 0 || str[0] != '$' {
		return str
	}

	i := 1
	if i < len(str) && str[i] >= '0' && str[i] <= '9' {
		no := 0
		for i < len(str) && str[i] >= '0' && str[i] <= '9' {
			no = no*10 + int(str[i]-'0')
			i++
		}
		return e.Script.GetVariableData(no).Str + str[i:]
	}

	start := i
	for i < len(str) && str[i] != '+' && str[i] != ',' && str[i] != ';' {
		i++
	}
	name := str[start:i]
	for j := range e.Script.StrAliases {
		if e.Script.StrAliases[j].Alias != name {
			continue
		}
		if e.Script.StrAliases[j].Str != "" {
			return e.Script.StrAliases[j].Str + str[i:]
		}
		return e.Script.GetVariableData(e.Script.StrAliases[j].Num).Str + str[i:]
	}
	return str
}
