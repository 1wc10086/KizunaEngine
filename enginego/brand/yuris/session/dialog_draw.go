package session

import (
	"kizuna/enginego/brand/yuris/rt"
	"kizuna/enginego/core"
)

// DIALOG 模态窗的帧内绘制。位图、TextRuns 与 Pointer 热区必须共享同一布局，
// 否则长文本折行或小屏按钮缩放时，画面位置和命中位置会分离。
const promptDialogFont = int32(24)

type promptLayout struct {
	w, h                           int
	bx, by, bw, bh                 int
	textX                          int
	titleY, promptY                int
	inputX, inputY, inputW, inputH int
	inputTextX, inputTextY         int
	iconX, iconY                   int
	fontSize                       int32
	buttonW, buttonGap, buttonFont int32
	buttons                        []core.PromptButton
}

func promptLayoutFor(w, h int, dialog *core.PromptDialog) promptLayout {
	bw := min(w-40, max(480, w*2/5))
	if bw < 1 {
		bw = max(1, w)
	}
	if bw > w {
		bw = w
	}

	const padTop, padBottom, contentGap = 24, 20, 14
	maxHeight := max(1, h-16)
	fontSize := min(promptDialogFont, int32(max(10, maxHeight/10)))
	lineStep := int(fontSize) + 8
	contentW := max(int(fontSize), bw-48)
	if dialog.Icon != 0 {
		contentW = max(int(fontSize), contentW-44)
	}
	titleLines := 0
	if dialog.Title != "" {
		titleLines = 1
	}
	promptLines := max(1, promptTextLines(dialog.Prompt, contentW, int(fontSize)))

	buttonGap := int(promptGap)
	buttonW := min(int(promptButtonW), max(1, (bw-48-max(0, len(dialog.Buttons)-1)*buttonGap)/max(1, len(dialog.Buttons))))
	if len(dialog.Buttons) > 1 {
		buttonGap = min(buttonGap, max(0, (bw-48-len(dialog.Buttons)*buttonW)/(len(dialog.Buttons)-1)))
	}
	buttonH := min(int(promptButtonH), max(12, maxHeight/5))
	buttonFont := min(fontSize, int32(max(10, min(buttonW/6, buttonH/2))))
	inputHeight := 0
	if !dialog.YesNo {
		inputHeight = min(44, buttonH)
	}

	// Reserve fixed controls first; reveal as many whole prompt rows as fit.
	fixedHeight := padTop + titleLines*lineStep + 2*contentGap + inputHeight + buttonH + padBottom
	availableTextHeight := max(0, maxHeight-fixedHeight)
	promptLines = min(promptLines, max(1, availableTextHeight/max(1, lineStep)))
	textHeight := titleLines*lineStep + promptLines*lineStep
	bh := min(maxHeight, fixedHeight+promptLines*lineStep)
	bx, by := (w-bw)/2, (h-bh)/2
	textX := bx + 24
	titleY := by + padTop + int(fontSize)
	promptY := by + padTop + titleLines*lineStep + int(fontSize)
	layout := promptLayout{
		w: w, h: h, bx: bx, by: by, bw: bw, bh: bh,
		textX: textX, titleY: titleY, promptY: promptY,
		fontSize: fontSize,
	}
	if dialog.Icon != 0 {
		layout.iconX, layout.iconY = bx+20, promptY-int(fontSize)
	}

	contentY := by + padTop + textHeight
	if !dialog.YesNo {
		layout.inputX, layout.inputY = textX-12, contentY+contentGap
		layout.inputW, layout.inputH = max(1, bw-72), inputHeight
		layout.inputTextX = layout.inputX + 12
		layout.inputTextY = layout.inputY + min(32, inputHeight-4)
		contentY = layout.inputY + layout.inputH
	}
	buttonY := min(by+bh-buttonH-padBottom, contentY+contentGap)
	buttonTotal := len(dialog.Buttons)*buttonW + max(0, len(dialog.Buttons)-1)*buttonGap
	buttonX := bx + (bw-buttonTotal)/2
	layout.buttons = append([]core.PromptButton(nil), dialog.Buttons...)
	for i := range layout.buttons {
		layout.buttons[i].X = int32(buttonX + i*(buttonW+buttonGap))
		layout.buttons[i].Y = int32(buttonY)
		layout.buttons[i].W = int32(buttonW)
		layout.buttons[i].H = int32(buttonH)
	}
	layout.buttonW, layout.buttonGap, layout.buttonFont = int32(buttonW), int32(buttonGap), buttonFont
	return layout
}

func promptTextWidthCells(text string) int {
	width := 0
	for _, r := range text {
		if wideTextRune(r) {
			width += 2
		} else {
			width++
		}
	}
	return width
}

func promptTextLines(text string, width, size int) int {
	if text == "" || width <= 0 || size <= 0 {
		return 1
	}
	columns := max(1, width/size)
	lines, used := 1, 0
	for _, r := range text {
		if r == 10 || r == 13 {
			lines++
			used = 0
			continue
		}
		cell := 1
		if wideTextRune(r) {
			cell = 2
		}
		if used+cell > columns {
			lines++
			used = 0
		}
		used += cell
	}
	return lines
}

func wideTextRune(r rune) bool {
	return r >= 0x1100 && (r <= 0x11ff || r >= 0x2e80 && r <= 0xa4cf ||
		r >= 0xac00 && r <= 0xd7af || r >= 0xf900 && r <= 0xfaff ||
		r >= 0xfe30 && r <= 0xfe6f || r >= 0xff00 && r <= 0xff60 ||
		r >= 0x1f300 && r <= 0x1faff)
}

func (s *Session) promptIMETextLocked() string {
	if s.promptDialogID != 0 && s.promptDialogID != s.currentDialogID() {
		return ""
	}
	return s.promptDefault
}

func (s *Session) promptRuns(dialog *core.PromptDialog) []core.TextRun {
	if dialog == nil {
		return nil
	}
	imeText := s.promptIMETextLocked()
	layout := promptLayoutFor(s.info.Width, s.info.Height, dialog)
	if layout.w <= 0 || layout.h <= 0 {
		return nil
	}
	var runs []core.TextRun
	textX := int32(layout.textX)
	if dialog.Title != "" {
		runs = append(runs, core.TextRun{Text: dialog.Title, X: textX, Y: int32(layout.titleY), Size: layout.fontSize,
			Color: 0xFFF0F0F8, Width: int32(layout.bw - 48)})
	}
	if dialog.Prompt != "" {
		promptX, promptWidth := textX, int32(layout.bw-48)
		if dialog.Icon != 0 {
			promptX += 44
			promptWidth -= 44
		}
		runs = append(runs, core.TextRun{Text: dialog.Prompt, X: promptX, Y: int32(layout.promptY), Size: layout.fontSize,
			Color: 0xFFF0F0F8, Width: promptWidth})
	}
	if icon := promptIconMark(dialog.Icon); icon != "" {
		runs = append(runs, core.TextRun{Text: icon, X: int32(layout.iconX), Y: int32(layout.iconY + int(layout.fontSize)),
			Size: layout.fontSize, Color: promptIconColor(dialog.Icon), Bold: true})
	}
	if !dialog.YesNo {
		edit := imeText
		if edit == "" {
			edit = dialog.Edit
		}
		if edit != "" {
			runs = append(runs, core.TextRun{Text: edit, X: int32(layout.inputTextX), Y: int32(layout.inputTextY),
				Size: layout.fontSize, Color: 0xFF141414, Width: int32(layout.inputW - 24)})
		}
	}
	for i, button := range layout.buttons {
		label := promptButtonLabel(button.ID)
		if label == "" {
			continue
		}
		y := button.Y + button.H/2 + layout.buttonFont/2 - 6
		x := button.X + (button.W - int32(promptTextWidthCells(label))*layout.buttonFont/2)
		if x < button.X+4 {
			x = button.X + 4
		}
		runs = append(runs, core.TextRun{Text: label, X: x, Y: y, Size: layout.buttonFont,
			Color: 0xFFF5F8FC, Bold: dialog.DefaultButton > 0 && i+1 == dialog.DefaultButton, Width: button.W - 8})
	}
	return runs
}

func paintPromptRects(layout promptLayout, dialog *core.PromptDialog, paint func(x, y, w, h int, color uint32)) {
	paint(0, 0, layout.w, layout.h, 0x96080A12)
	paint(layout.bx, layout.by, layout.bw, layout.bh, 0xFF10141C)
	paint(layout.bx, layout.by, layout.bw, 3, 0xFFDCE6F0)
	paint(layout.bx, layout.by, 3, layout.bh, 0xFFDCE6F0)
	paint(layout.bx, layout.by+layout.bh-3, layout.bw, 3, 0xFF5A6472)
	paint(layout.bx+layout.bw-3, layout.by, 3, layout.bh, 0xFF5A6472)
	if promptIconMark(dialog.Icon) != "" {
		paint(layout.iconX, layout.iconY+2, 34, 34, promptIconColor(dialog.Icon)&0xFFFFFF|0xE6000000)
	}
	if !dialog.YesNo {
		paint(layout.inputX, layout.inputY, layout.inputW, layout.inputH, 0xFFFAFCFF)
	}
	for i, button := range layout.buttons {
		x, y, w, h := int(button.X), int(button.Y), int(button.W), int(button.H)
		color := uint32(0xFF3A4250)
		if button.ID == core.PromptButtonYes || button.ID == core.PromptButtonConfirm {
			color = 0xFF2078D7
		}
		paint(x, y, w, h, color)
		if i+1 == dialog.DefaultButton {
			const focus = 0xFFFFDC70
			paint(x, y, w, 2, focus)
			paint(x, y+h-2, w, 2, focus)
			paint(x, y, 2, h, focus)
			paint(x+w-2, y, 2, h, focus)
		}
	}
}

func (s *Session) drawPromptOverlay(dst []byte) bool {
	return s.drawPromptOverlayFor(dst, s.promptDialogLockedDialog())
}

func (s *Session) drawPromptOverlayFor(dst []byte, dialog *core.PromptDialog) bool {
	w, h := s.info.Width, s.info.Height
	if dialog == nil || w <= 0 || h <= 0 {
		return false
	}
	paintPromptRects(promptLayoutFor(w, h, dialog), dialog, func(x, y, rw, rh int, color uint32) {
		fillRectBlend(dst, w*4, w, h, x, y, rw, rh,
			int(color>>16&0xff), int(color>>8&0xff), int(color&0xff), int(color>>24))
	})
	return true
}

// promptList caches the geometry independent of IME text. Both backends have
// the same fill order and coordinates; the host renders no game logic.
func (s *Session) promptList(base core.DrawList, dialog *core.PromptDialog, geometrySig uint64) core.DrawList {
	if dialog == nil {
		return base
	}
	if !s.promptListReady || s.promptListBase != base.Sig || s.promptListGeometry != geometrySig {
		layout := promptLayoutFor(int(base.Width), int(base.Height), dialog)
		ops := make([]core.DrawOp, 0, 24)
		paintPromptRects(layout, dialog, func(x, y, w, h int, color uint32) {
			ops = append(ops, core.DrawOp{Kind: core.OpKindSolid, X: int32(x), Y: int32(y), W: int32(w), H: int32(h), Color: color})
		})
		passes := make([]core.DrawPass, len(base.Passes), len(base.Passes)+1)
		copy(passes, base.Passes)
		s.promptPasses = append(passes, core.DrawPass{Target: core.PassScreen, Ops: ops})
		s.promptListReady, s.promptListBase, s.promptListGeometry = true, base.Sig, geometrySig
	}
	base.Passes = s.promptPasses
	// The base signature identifies geometry as well as texture content.
	base.Sig = (base.Sig ^ geometrySig) * 1099511628211
	if base.Sig == 0 {
		base.Sig = 1
	}
	return base
}

// fillRectBlend 把一个 RGBA 矩形按源 alpha 混合进 BGRA 画布。
//
// 模态窗是自绘位图覆盖层：引擎没有对应的图层/混合命令，只能用固定色块。
// 颜色分量按**画布字节序**写入（dst 是 BGRA），否则窗口会偏色。
// alpha 用整数乘加（srcA*255 + dstA*(255-srcA) + 127）/255，与参考的
// 8 位舍入口径一致；矩形先按画布裁剪，越界不写。
func fillRectBlend(dst []byte, stride, w, h, x, y, rw, rh, r, g, b, a int) {
	if a <= 0 || rw <= 0 || rh <= 0 {
		return
	}
	if a > 255 {
		a = 255
	}
	x0, y0 := max(0, x), max(0, y)
	x1, y1 := min(w, x+rw), min(h, y+rh)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	for row := y0; row < y1; row++ {
		i := row*stride + x0*4
		for col := x0; col < x1; col++ {
			// 画布是 BGRA：r/b 位置互换。
			dst[i+0] = byte((int(b)*a + int(dst[i+0])*(255-a) + 127) / 255)
			dst[i+1] = byte((int(g)*a + int(dst[i+1])*(255-a) + 127) / 255)
			dst[i+2] = byte((int(r)*a + int(dst[i+2])*(255-a) + 127) / 255)
			dst[i+3] = byte((int(255)*a + int(dst[i+3])*(255-a) + 127) / 255)
			i += 4
		}
	}
}

func (s *Session) promptDrawUnsupported() string {
	if s.vm == nil || len(s.vm.Dialogs()) == 0 {
		return ""
	}
	return "dialog"
}

func promptIconMark(icon int) string {
	switch rt.DialogIcon(icon) {
	case rt.DialogIconInformation:
		return "i"
	case rt.DialogIconQuestion:
		return "?"
	case rt.DialogIconWarning:
		return "!"
	case rt.DialogIconError:
		return "X"
	default:
		return ""
	}
}

func promptIconColor(icon int) uint32 {
	switch rt.DialogIcon(icon) {
	case rt.DialogIconInformation:
		return 0xFF55B7FF
	case rt.DialogIconQuestion:
		return 0xFFFFD166
	case rt.DialogIconWarning:
		return 0xFFFFB454
	case rt.DialogIconError:
		return 0xFFFF6B6B
	default:
		return 0xFFFFFFFF
	}
}

func promptButtonLabel(id string) string {
	switch id {
	case core.PromptButtonYes:
		return "はい"
	case core.PromptButtonNo:
		return "いいえ"
	case core.PromptButtonConfirm:
		return "OK"
	case core.PromptButtonCancel:
		return "キャンセル"
	default:
		return ""
	}
}

func (s *Session) currentDialogID() uint64 {
	dialogs := s.vmDialogs()
	if len(dialogs) == 0 {
		return 0
	}
	return dialogs[0].ID
}

func (s *Session) promptDialogLockedDialog() *core.PromptDialog {
	dialogs := s.vmDialogs()
	if len(dialogs) == 0 {
		return nil
	}
	dialog := s.promptDialogLocked(dialogs[0])
	return &dialog
}

func promptRasterSignature(dialog *core.PromptDialog, viewportW, viewportH int) uint64 {
	if dialog == nil {
		return 0
	}
	layout := promptLayoutFor(viewportW, viewportH, dialog)
	h := uint64(14695981039346656037)
	mix := func(value uint32) { h = (h ^ uint64(value)) * 1099511628211 }
	paintPromptRects(layout, dialog, func(x, y, w, height int, color uint32) {
		mix(uint32(x))
		mix(uint32(y))
		mix(uint32(w))
		mix(uint32(height))
		mix(color)
	})
	return h
}
