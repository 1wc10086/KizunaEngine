package runtime

import (
	"fmt"

	"kizuna/enginego/core"
)

// 本文件是 ONScripter_command.cpp 从 btndefCommand 到 stopSMPEG 的移植。
// SDL 纹理/渲染器相关的部分只保留逻辑状态：blt 直接缩放拷贝到背景表面，
// 影片解码交给宿主。

// BtndefCommand 对应 ONScripter::btndefCommand。
func (e *Engine) BtndefCommand() int {
	if e.Script.IsName("bclear") {
		// bclear：只清空按钮定义
	} else if e.Script.CompareString("clear") {
		e.Script.ReadLabel()
	} else {
		buf := e.Script.ReadStr()

		e.BtndefInfo.Remove()
		e.BltTextureSrcRect = Rect{}

		if len(buf) > 0 {
			e.BtndefInfo.SetImageName(string(buf))
			e.ParseTaggedString(&e.BtndefInfo)
			e.BtndefInfo.TransMode = TransCopy
			e.SetupAnimationInfo(&e.BtndefInfo, nil)
		}
	}

	e.BtntimeValue = -1
	e.TransbtnFlag = false
	e.DeleteButtonLink()
	e.DisableGetButtonFlag()

	return RetContinue
}

// BtnCommand 对应 ONScripter::btnCommand。
func (e *Engine) BtnCommand() int {
	button := &ButtonLink{}

	button.No = e.Script.ReadInt()
	button.ImageRect.X = e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	button.ImageRect.Y = e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	button.ImageRect.W = e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	button.ImageRect.H = e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	button.SelectRect = button.ImageRect

	srcRect := Rect{}
	srcRect.X = e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	srcRect.Y = e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	if e.BtndefInfo.ImageSurface != nil &&
		srcRect.X+button.ImageRect.W > e.BtndefInfo.ImageSurface.W {
		button.ImageRect.W = e.BtndefInfo.ImageSurface.W - srcRect.X
	}
	if e.BtndefInfo.ImageSurface != nil &&
		srcRect.Y+button.ImageRect.H > e.BtndefInfo.ImageSurface.H {
		button.ImageRect.H = e.BtndefInfo.ImageSurface.H - srcRect.Y
	}
	srcRect.W = button.ImageRect.W
	srcRect.H = button.ImageRect.H

	ai := NewAnimation()
	button.Anim[0] = ai
	ai.NumOfCells = 1
	ai.TransMode = TransCopy
	ai.Pos.X = button.ImageRect.X
	ai.Pos.Y = button.ImageRect.Y
	ai.AllocImage(button.ImageRect.W, button.ImageRect.H)
	ai.Fill(0, 0, 0, 0)
	ai.CopySurface(e.BtndefInfo.ImageSurface, &srcRect, nil)

	// ButtonLink::insert：插在表头之后
	button.Next = e.RootButtonLink.Next
	e.RootButtonLink.Next = button

	return RetContinue
}

// BspCommand 对应 ONScripter::bspCommand。
func (e *Engine) BspCommand() int {
	no := e.Script.ReadInt()
	if no < 0 || no >= MaxSpriteNum ||
		no >= len(e.SpriteInfo) || e.SpriteInfo[no].ImageSurface == nil {
		for i := 0; i < 3; i++ {
			if e.Script.GetEndStatus()&EndComma != 0 {
				e.Script.ReadStr()
			}
		}
		return RetContinue
	}

	bl := &ButtonLink{}
	bl.Next = e.RootButtonLink.Next
	e.RootButtonLink.Next = bl

	bl.ButtonType = SpriteButton
	bl.SpriteNo = no
	bl.No = no

	if e.SpriteInfo[no].ImageSurface != nil ||
		e.SpriteInfo[no].TransMode == TransString {
		bl.ImageRect = e.SpriteInfo[no].Pos
		bl.SelectRect = bl.ImageRect
	}

	for i := 0; i < 3; i++ {
		if e.Script.GetEndStatus()&EndComma != 0 {
			e.SetStr(&bl.ExbtnCtl[i], string(e.Script.ReadStr()), -1)
		}
	}

	return RetContinue
}

// BrCommand 对应 ONScripter::brCommand。
func (e *Engine) BrCommand() int {
	e.EnterTextDisplayMode(true)

	e.SentenceFont.NewLine()
	if e.CurrentPage != nil {
		e.CurrentPage.Add(0x0a)
	}

	return RetContinue
}

// cmdEScalePosXY 对应 AnimationInfo::scalePosXY。
func cmdEScalePosXY(a *Animation, screenRatio1, screenRatio2 int) {
	a.Pos.X = a.OrigPos.X * screenRatio1 / screenRatio2
	a.Pos.Y = a.OrigPos.Y * screenRatio1 / screenRatio2
}

// cmdEScalePosWH 对应 AnimationInfo::scalePosWH。
func cmdEScalePosWH(a *Animation, screenRatio1, screenRatio2 int) {
	a.Pos.W = a.OrigPos.W * screenRatio1 / screenRatio2
	a.Pos.H = a.OrigPos.H * screenRatio1 / screenRatio2
}

// cmdEBlitScaled 对应 SDL_BlitScaled 的标量最近邻实现。
func cmdEBlitScaled(src *Surface, srcRect Rect, dst *Surface, dstRect Rect) {
	if src == nil || dst == nil ||
		srcRect.W <= 0 || srcRect.H <= 0 || dstRect.W <= 0 || dstRect.H <= 0 {
		return
	}
	x0, y0 := srcRect.X, srcRect.Y
	x1, y1 := srcRect.X+srcRect.W, srcRect.Y+srcRect.H
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > src.W {
		x1 = src.W
	}
	if y1 > src.H {
		y1 = src.H
	}
	if x0 >= x1 || y0 >= y1 {
		return
	}
	for y := 0; y < dstRect.H; y++ {
		dy := dstRect.Y + y
		if dy < 0 || dy >= dst.H {
			continue
		}
		sy := y0 + y*(y1-y0)/dstRect.H
		for x := 0; x < dstRect.W; x++ {
			dx := dstRect.X + x
			if dx < 0 || dx >= dst.W {
				continue
			}
			sx := x0 + x*(x1-x0)/dstRect.W
			dst.Pix[dy*dst.W+dx] = src.Pix[sy*src.W+sx]
		}
	}
}

// cmdESetMaximumTextureRect 对应 createMaximumTexture 里对纹理源矩形的裁剪。
func cmdESetMaximumTextureRect(bltRect *Rect, srcRect Rect, surface *Surface, maxW, maxH int) {
	w := surface.W - srcRect.X
	if w > maxW {
		w = maxW
	}
	h := surface.H - srcRect.Y
	if h > maxH {
		h = maxH
	}
	bltRect.X = srcRect.X
	bltRect.Y = srcRect.Y
	bltRect.W = w
	bltRect.H = h
}

// BltCommand 对应 ONScripter::bltCommand。
func (e *Engine) BltCommand() int {
	dx := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	dy := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	dw := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	dh := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	sx := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	sy := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	sw := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2
	sh := e.Script.ReadInt() * e.ScreenRatio1 / e.ScreenRatio2

	img := e.BtndefInfo.ImageSurface
	if img == nil {
		return RetContinue
	}
	if dw == 0 || dh == 0 || sw == 0 || sh == 0 {
		return RetContinue
	}

	if sx >= 0 && sy >= 0 && sw > 0 && sh > 0 {
		if sx+sw > img.W {
			sw = img.W - sx
		}
		if sy+sh > img.H {
			sh = img.H - sy
		}
		if dx+dw > e.ScreenWidth {
			dw = e.ScreenWidth - dx
		} else if dx+dw < 0 {
			dx = -dx
		}
		if dy+dh > e.ScreenHeight {
			dh = e.ScreenHeight - dy
		} else if dy+dh < 0 {
			dh = -dy
		}
		srcRect := Rect{X: sx, Y: sy, W: sw, H: sh}
		dstRect := Rect{X: dx, Y: dy, W: dw, H: dh}

		// 原版用 SDL 纹理缓存；这里只维护它代表的源区域。
		maxW, maxH := e.MaxTextureWidth, e.MaxTextureHeight
		if maxW <= 0 {
			maxW = img.W
		}
		if maxH <= 0 {
			maxH = img.H
		}
		if e.BltTextureSrcRect.W == 0 {
			if img.W > maxW || img.H > maxH {
				core.Logf("Texture too large")
				cmdESetMaximumTextureRect(&e.BltTextureSrcRect, srcRect, img, maxW, maxH)
			} else {
				e.BltTextureSrcRect = Rect{W: img.W, H: img.H}
			}
		} else if srcRect.X < e.BltTextureSrcRect.X || srcRect.Y < e.BltTextureSrcRect.Y ||
			srcRect.X+srcRect.W > e.BltTextureSrcRect.X+e.BltTextureSrcRect.W ||
			srcRect.Y+srcRect.H > e.BltTextureSrcRect.Y+e.BltTextureSrcRect.H {
			cmdESetMaximumTextureRect(&e.BltTextureSrcRect, srcRect, img, maxW, maxH)
		}
		srcRect.X -= e.BltTextureSrcRect.X
		srcRect.Y -= e.BltTextureSrcRect.Y
		e.ScreenDirtyFlag = true

		// Android 路径：直接缩放拷贝到背景表面再刷新。
		if e.BgInfo.ImageSurface != nil {
			cmdEBlitScaled(img, srcRect, e.BgInfo.ImageSurface, dstRect)
			e.FlushDirect(dstRect, RefreshNormalMode)
		}
		e.DirtyRect.Clear()
	} else {
		core.Logf("blt:Wrong arguments.")
	}

	return RetContinue
}

// BgcopyCommand 对应 ONScripter::bgcopyCommand。
func (e *Engine) BgcopyCommand() int {
	e.OfscopyCommand()

	e.SetStr(&e.BgInfo.FileName, "*bgcpy", -1)
	e.BgInfo.NumOfCells = 1
	e.BgInfo.TransMode = TransCopy
	e.BgInfo.Pos.X = 0
	e.BgInfo.Pos.Y = 0
	e.BgInfo.CopySurface(e.AccumulationSurface, nil, nil)

	return RetContinue
}

// BgCommand 对应 ONScripter::bgCommand。
func (e *Engine) BgCommand() int {
	e.LeaveTextDisplayMode(false)

	var buf string
	if e.Script.CompareString("white") {
		buf = "white"
		e.Script.ReadLabel()
	} else if e.Script.CompareString("black") {
		buf = "black"
		e.Script.ReadLabel()
	} else {
		buf = string(e.Script.ReadStr())
	}

	for i := 0; i < 3; i++ {
		e.TachiInfo[i].Remove()
	}

	e.BgInfo.Remove()
	e.SetStr(&e.BgInfo.FileName, buf, -1)

	e.CreateBackground()
	e.DirtyRect.Fill(e.ScreenWidth, e.ScreenHeight)

	el := e.ParseEffect(true)
	if e.SetEffect(el) {
		return RetContinue
	}
	for e.DoEffect(el, true) {
	}

	return RetContinue
}

// BdownCommand 对应 ONScripter::bdownCommand。
func (e *Engine) BdownCommand() int {
	e.BtndownFlag = true

	return RetContinue
}

// BarclearCommand 对应 ONScripter::barclearCommand。
func (e *Engine) BarclearCommand() int {
	for i := 0; i < MaxParamNum; i++ {
		if e.BarInfo[i] != nil {
			e.DirtyRect.Add(e.BarInfo[i].Pos)
			e.BarInfo[i] = nil
		}
	}
	return RetContinue
}

// BarCommand 对应 ONScripter::barCommand。
func (e *Engine) BarCommand() int {
	no := e.Script.ReadInt()
	valid := no >= 0 && no < len(e.BarInfo)

	var ai *Animation
	if valid {
		ai = e.BarInfo[no]
	}
	if ai != nil {
		e.DirtyRect.Add(ai.Pos)
		ai.Remove()
	} else {
		ai = NewAnimation()
		if valid {
			e.BarInfo[no] = ai
		}
	}

	ai.TransMode = TransCopy
	ai.NumOfCells = 1
	ai.SetCell(0)

	ai.Param = e.Script.ReadInt()
	ai.OrigPos.X = e.Script.ReadInt()
	ai.OrigPos.Y = e.Script.ReadInt()
	ai.MaxWidth = e.Script.ReadInt()
	ai.OrigPos.W = 0
	ai.OrigPos.H = e.Script.ReadInt()
	ai.MaxParam = e.Script.ReadInt()

	cmdEScalePosXY(ai, e.ScreenRatio1, e.ScreenRatio2)

	buf := e.Script.ReadStr()
	e.ReadColor(&ai.Color, string(buf))

	w := 0
	if ai.MaxParam != 0 {
		w = ai.MaxWidth * ai.Param / ai.MaxParam
	}
	if ai.MaxWidth > 0 && w > 0 {
		ai.OrigPos.W = w
	}

	cmdEScalePosWH(ai, e.ScreenRatio1, e.ScreenRatio2)
	ai.AllocImage(ai.Pos.W, ai.Pos.H)
	ai.Fill(ai.Color[0], ai.Color[1], ai.Color[2], 0xff)
	if valid {
		e.DirtyRect.Add(ai.Pos)
	}

	return RetContinue
}

// AviCommand 对应 ONScripter::aviCommand。
func (e *Engine) AviCommand() int {
	e.Script.ReadStr()
	saveBuf := e.Script.SaveStringBuffer()

	clickFlag := e.Script.ReadInt() == 1

	e.StopBGM(false)
	if e.PlayAVI(string(saveBuf), clickFlag) != 0 {
		e.EndCommand()
	}

	return RetContinue
}

// Automode_timeCommand 对应 ONScripter::automode_timeCommand。
func (e *Engine) Automode_timeCommand() int {
	e.AutomodeTime = int64(e.Script.ReadInt())

	return RetContinue
}

// AutoclickCommand 对应 ONScripter::autoclickCommand。
func (e *Engine) AutoclickCommand() int {
	e.AutoclickTime = int64(e.Script.ReadInt())

	return RetContinue
}

// AmspCommand 对应 ONScripter::amspCommand。
func (e *Engine) AmspCommand() int {
	e.LeaveTextDisplayMode(false)

	amsp2Flag := e.Script.IsName("amsp2")

	no := e.Script.ReadInt()
	var ai *Animation
	if amsp2Flag {
		if no >= 0 && no < len(e.Sprite2Info) {
			ai = &e.Sprite2Info[no]
		} else {
			ai = NewAnimation()
		}
		e.DirtyRect.Add(ai.BoundingRect)
	} else {
		if no >= 0 && no < len(e.SpriteInfo) {
			ai = &e.SpriteInfo[no]
		} else {
			ai = NewAnimation()
		}
		e.DirtyRect.Add(ai.Pos)
	}

	ai.OrigPos.X = e.Script.ReadInt()
	ai.OrigPos.Y = e.Script.ReadInt()
	cmdEScalePosXY(ai, e.ScreenRatio1, e.ScreenRatio2)
	if amsp2Flag {
		ai.ScaleX = e.Script.ReadInt()
		ai.ScaleY = e.Script.ReadInt()
		ai.Rot = e.Script.ReadInt()
		ai.CalcAffineMatrix()
		e.DirtyRect.Add(ai.BoundingRect)
	} else {
		e.DirtyRect.Add(ai.Pos)
	}

	if e.Script.GetEndStatus()&EndComma != 0 {
		ai.Trans = e.Script.ReadInt()
		if ai.Trans < 0 {
			ai.Trans = 0
		} else if ai.Trans > 255 {
			ai.Trans = 255
		}
	}

	return RetContinue
}

// Allsp2resumeCommand 对应 ONScripter::allsp2resumeCommand。
func (e *Engine) Allsp2resumeCommand() int {
	e.AllSprite2HideFlag = false

	for i := 0; i < MaxSprite2Num; i++ {
		ai := &e.Sprite2Info[i]
		if ai.ImageSurface != nil && ai.Visible {
			e.DirtyRect.Add(ai.BoundingRect)
		}
	}
	return RetContinue
}

// AllspresumeCommand 对应 ONScripter::allspresumeCommand。
func (e *Engine) AllspresumeCommand() int {
	e.AllSpriteHideFlag = false

	for i := 0; i < 3; i++ {
		ai := &e.TachiInfo[i]
		if ai.ImageSurface != nil && ai.Visible {
			e.DirtyRect.Add(ai.Pos)
		}
	}

	for i := 0; i < MaxSpriteNum; i++ {
		ai := &e.SpriteInfo[i]
		if ai.ImageSurface != nil && ai.Visible {
			e.DirtyRect.Add(ai.Pos)
		}
	}

	return RetContinue
}

// Allsp2hideCommand 对应 ONScripter::allsp2hideCommand。
func (e *Engine) Allsp2hideCommand() int {
	e.AllSprite2HideFlag = true

	for i := 0; i < MaxSprite2Num; i++ {
		ai := &e.Sprite2Info[i]
		if ai.ImageSurface != nil && ai.Visible {
			e.DirtyRect.Add(ai.BoundingRect)
		}
	}
	return RetContinue
}

// AllsphideCommand 对应 ONScripter::allsphideCommand。
func (e *Engine) AllsphideCommand() int {
	e.AllSpriteHideFlag = true

	for i := 0; i < 3; i++ {
		ai := &e.TachiInfo[i]
		if ai.ImageSurface != nil && ai.Visible {
			e.DirtyRect.Add(ai.Pos)
		}
	}

	for i := 0; i < MaxSpriteNum; i++ {
		ai := &e.SpriteInfo[i]
		if ai.ImageSurface != nil && ai.Visible {
			e.DirtyRect.Add(ai.Pos)
		}
	}

	return RetContinue
}

// NSDCallCommand 对应 ONScripter::NSDCallCommand：把纹理当字体画一段文字。
func (e *Engine) NSDCallCommand(texnum int, str1 string, proc int, str2 string) {
	if texnum < 0 || texnum >= MaxTextureNum {
		return
	}

	e.NSDLoadCommand(texnum, str1)

	if proc != 1 { // 只有 deffontd.dll 的 Font 类型需要绘制
		return
	}

	fInfo := e.SentenceFont
	fInfo.RubyOnFlag = false
	fInfo.SetTateyokoMode(0)
	fInfo.TopXY[0], fInfo.TopXY[1] = 0, 0
	fInfo.Clear()

	rsOld := e.RubyStruct
	e.RubyStruct.FontName = ""

	var start [8]string
	start[0] = str2
	numParam := 1
	for i := 0; i < len(str2) && numParam < 8; i++ {
		if str2[i] == ',' {
			start[numParam] = str2[i+1:]
			numParam++
		}
	}

	parseNum := func(s string) int {
		v := 0
		for j := 0; j < len(s) && s[j] >= '0' && s[j] <= '9'; j++ {
			v = v*10 + int(s[j]-'0')
		}
		return v
	}

	switch numParam {
	case 8, 7:
		for i := 0; i < 2; i++ {
			e.RubyStruct.FontSizeXY[i] = parseNum(start[4+i])
		}
		fallthrough
	case 5:
		for i := 0; i < len(start[3]) && start[3][i] != ','; i++ {
			if start[3][i] == 'r' {
				fInfo.RubyOnFlag = true
				break
			}
		}
		fallthrough
	case 4, 3:
		for i := 0; i < 2; i++ {
			fInfo.FontSizeXY[i] = parseNum(start[i])
		}
		fInfo.FontSizeXY[0] *= 2
		fInfo.PitchXY[0] = fInfo.FontSizeXY[0]
		fInfo.PitchXY[1] = fInfo.FontSizeXY[1]
	}

	color := [3]uint8{0xff, 0xff, 0xff}
	buf := []byte(start[numParam-1])
	out := make([]byte, 0, len(buf))

	isTwoByte := func(b byte) bool { return b > 0x80 && b != 0xff }
	utf8NByte := func(b byte) int {
		switch {
		case b&0x80 == 0x00:
			return 1
		case b&0xe0 == 0xc0:
			return 2
		case b&0xf0 == 0xe0:
			return 3
		case b&0xf8 == 0xf0:
			return 4
		}
		return 0
	}

	for p := 0; p < len(buf); {
		b := buf[p]
		if isTwoByte(b) {
			n := 2
			if e.Script.ForceUTF8 && utf8NByte(b) == 3 {
				n = 3
			}
			for k := 0; k < n && p < len(buf); k++ {
				out = append(out, buf[p])
				p++
			}
		} else if b == '%' {
			p++
			if p < len(buf) {
				if buf[p] == '%' || buf[p] == '(' || buf[p] == ')' {
					out = append(out, buf[p])
					p++
				} else if buf[p] == '#' {
					e.ReadColor(&color, string(buf[p:]))
					p += 7
				}
			}
		} else {
			out = append(out, b)
			p++
		}
	}

	e.DrawString(string(out), color, &fInfo, false, nil, nil, &e.TextureInfo[texnum], false)

	e.RubyStruct = rsOld
}

// NSDDeleteCommand 对应 ONScripter::NSDDeleteCommand。
func (e *Engine) NSDDeleteCommand(texnum int) {
	if texnum < 0 || texnum >= MaxTextureNum {
		return
	}

	e.TextureInfo[texnum].Remove()
}

// NSDLoadCommand 对应 ONScripter::NSDLoadCommand。
func (e *Engine) NSDLoadCommand(texnum int, str string) {
	if texnum < 0 || texnum >= MaxTextureNum {
		return
	}

	ai := &e.TextureInfo[texnum]
	if str == "" || str[0] != '*' {
		ai.SetImageName(str)
		ai.Trans = -1
	} else {
		var val [6]int // width, height, R, G, B, alpha
		c, n := 1, 0
		for c < len(str) && n < 6 {
			if str[c] >= '0' && str[c] <= '9' {
				val[n] = val[n]*10 + int(str[c]-'0')
			}
			if str[c] == ',' {
				n++
			}
			c++
		}

		buf := fmt.Sprintf(">%d,%d,#%02x%02x%02x", val[0], val[1], val[2], val[3], val[4])
		ai.SetImageName(buf)
		ai.DefaultAlpha = uint8(val[5])
	}

	ai.Visible = true
	e.ParseTaggedString(ai)
	ai.TransMode = TransAlpha
	e.SetupAnimationInfo(ai, nil)
}

// NSDPresentRectCommand 对应 ONScripter::NSDPresentRectCommand。
func (e *Engine) NSDPresentRectCommand(x1, y1, x2, y2 int) {
	clipSrc := Rect{X: x1, Y: y1, W: x2 - x1 + 1, H: y2 - y1 + 1}

	clip := Rect{}
	if e.AccumulationSurface != nil {
		clip.W = e.AccumulationSurface.W
		clip.H = e.AccumulationSurface.H
	}
	if doClipping(&clip, clipSrc, nil) != 0 {
		return
	}

	for i := MaxTextureNum - 1; i > 0; i-- {
		if e.TextureInfo[i].ImageSurface != nil && e.TextureInfo[i].Visible {
			e.DrawTaggedSurface(e.AccumulationSurface, &e.TextureInfo[i], clip)
		}
	}

	e.FlushDirect(clip, RefreshNoneMode)
}

// NSDSp2Command 对应 ONScripter::NSDSp2Command。
func (e *Engine) NSDSp2Command(texnum, dcx, dcy, sx, sy, w, h, xs, ys, rot, alpha int) {
	if texnum < 0 || texnum >= MaxTextureNum {
		return
	}

	ai := &e.TextureInfo[texnum]
	ai.OrigPos.X = dcx
	ai.OrigPos.Y = dcy
	cmdEScalePosXY(ai, e.ScreenRatio1, e.ScreenRatio2)
	ai.ScaleX = xs
	ai.ScaleY = ys
	ai.Rot = rot
	ai.Trans = alpha

	ai.AffinePos.X = sx * e.ScreenRatio1 / e.ScreenRatio2
	ai.AffinePos.Y = sy * e.ScreenRatio1 / e.ScreenRatio2
	ai.AffinePos.W = w * e.ScreenRatio1 / e.ScreenRatio2
	ai.AffinePos.H = h * e.ScreenRatio1 / e.ScreenRatio2
	ai.CalcAffineMatrix()
	ai.AffineFlag = true
}

// NSDSetSpriteCommand 对应 ONScripter::NSDSetSpriteCommand。
func (e *Engine) NSDSetSpriteCommand(spnum, texnum int, tag string) {
	if spnum < 0 || spnum >= MaxSpriteNum || texnum < 0 || texnum >= MaxTextureNum {
		return
	}

	ais := &e.SpriteInfo[spnum]
	ait := &e.TextureInfo[texnum]
	*ais = *ait
	ais.Visible = true

	var buf string
	if tag != "" {
		buf = tag + ait.FileName
	} else {
		buf = ":a;" + ait.FileName
	}
	ais.SetImageName(buf)
	e.ParseTaggedString(ais)

	if ais.AffineFlag {
		ais.OrigPos.X = ait.OrigPos.X
		if ait.NumOfCells > 0 {
			ais.OrigPos.X -= ait.OrigPos.W / ait.NumOfCells / 2
		} else {
			ais.OrigPos.X -= ait.OrigPos.W / 2
		}
		ais.OrigPos.Y = ait.OrigPos.Y - ait.OrigPos.H/2
		cmdEScalePosXY(ais, e.ScreenRatio1, e.ScreenRatio2)
		ais.AffineFlag = false
	}
}

// StopSMPEG 对应 ONScripter::stopSMPEG：停止影片状态，解码归宿主。
func (e *Engine) StopSMPEG() {
	e.LayerSmpegBuffer = nil
	e.LayerSmpegLoopFlag = false
	e.SmpegInfo = nil
	e.MoviePath = ""
}
