package session

import (
	"strconv"
	"unicode/utf8"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

type choicePlane struct {
	config               map[string]string
	script               string
	word                 uint32
	created              uint64
	ready                uint64
	confirmed            uint64
	focus, held, pending int
	page, visible        int
	revision             uint64
	textures             map[string]*render.Texture
}

func (s *Session) syncChoicePlane(frame game.FrameState) {
	if frame.Wait != game.WaitChoice || !frame.HasSelection {
		s.choiceUI = nil
		return
	}
	if s.choiceUI != nil && s.choiceUI.script == frame.Script && s.choiceUI.word == frame.Word {
		return
	}
	f := s.uiFields("selectmessage")
	if len(f) == 0 {
		s.choiceUI = nil
		return
	}
	choice := &choicePlane{config: f, script: frame.Script, word: frame.Word, created: s.visualMS, focus: -1, held: -1, pending: -1, textures: make(map[string]*render.Texture)}
	choice.visible = len(frame.Selection.Options)
	if !choice.special(frame) && textlayout.Number(f, "useScrollFlag", 0) != 0 {
		choice.visible = max(1, textlayout.Number(f, "messagePrintGyo", 4)-len(frame.Selection.Messages))
	}
	choice.ready = s.visualMS
	if textlayout.Number(f, "firstAppearType", 0) != 0 {
		choice.ready += uint64(textlayout.Clamp(textlayout.Number(f, "firstAppearTime", 10), 0, 1000)) * uint64(max(1, s.frameMSLocked()))
	}
	s.choiceUI = choice
}

func (c *choicePlane) special(frame game.FrameState) bool {
	return frame.Selection.Special > 0 && len(frame.Selection.Options) <= textlayout.Number(c.config, "useSpecialNumber", 0)
}

func (c *choicePlane) row(frame game.FrameState, i int) (box render.Rect, x, y, font int) {
	n, f := textlayout.Number, c.config
	count := strconv.Itoa(textlayout.Clamp(len(frame.Selection.Options), 1, 8))
	x, y = n(f, "messagePrintX", 66), n(f, "newMessagePrintY"+count, n(f, "messagePrintY", 383))
	x += i * n(f, "messageNextX", 0)
	y += i * n(f, "newMessageNextY"+count, n(f, "messageNextY", 30))
	prefix := "cursor"
	font = textlayout.Clamp(n(f, "fontSize", 24), 8, 128)
	if c.special(frame) && i >= len(frame.Selection.Messages) {
		j := i - len(frame.Selection.Messages)
		slot := "specialWindow" + strconv.Itoa(len(frame.Selection.Options)) + "print"
		x = n(f, slot+"X"+panelIndex(j), 0) + n(f, "specialMessagePrintX", 0)
		y = n(f, slot+"Y"+panelIndex(j), y) + n(f, "specialMessagePrintY", 0)
		prefix = "specialCursor"
		font = textlayout.Clamp(n(f, "specialFontSize", 24), 8, 128)
	}
	box = render.Rect{X: x + n(f, prefix+"DeltaX", -8), Y: y + n(f, prefix+"DeltaY", -2),
		Width: slotSize(n(f, prefix+"SizeX", 469)), Height: slotSize(n(f, prefix+"SizeY", 27))}
	return
}

func (c *choicePlane) move(frame game.FrameState, delta int) {
	page := textlayout.Clamp(c.page+delta, 0, max(0, len(frame.Selection.Options)-c.visible))
	if page != c.page {
		c.page, c.focus, c.held = page, page, -1
		c.revision++
	}
}

func (s *Session) choicePointer(op uint32, x, y int) bool {
	c := s.choiceUI
	if c == nil {
		return false
	}
	frame := s.engine.State()
	if op == pointerRightClick {
		f, n := c.config, textlayout.Number
		if frame.ChoiceLimitMS == 0 || n(f, "timeLimitOptionOk", 0) != 0 {
			if n(f, "optionOK", 0) != 0 && n(f, "disableQuickSystemMenuButton", 0) == 0 {
				s.openSystemMenu()
			} else if n(f, "backlogOK", 1) != 0 {
				s.openBacklog()
			}
		}
		return true
	}
	if s.visualMS < c.ready || c.pending >= 0 {
		return true
	}
	hit := -1
	for i := c.page; i < min(c.page+c.visible, len(frame.Selection.Options)); i++ {
		box, _, _, _ := c.row(frame, i-c.page+len(frame.Selection.Messages))
		if x >= box.X && x < box.X+box.Width && y >= box.Y && y < box.Y+box.Height {
			hit = i
			break
		}
	}
	if hit >= 0 && c.focus != hit {
		c.focus = hit
		c.revision++
	}
	switch op {
	case pointerPress:
		c.held = hit
		if hit < 0 {
			up, down := s.choiceArrowBounds(c, frame)
			if c.page > 0 && pointInPanelRect(up, x, y) {
				c.held = -2
			} else if c.page+c.visible < len(frame.Selection.Options) && pointInPanelRect(down, x, y) {
				c.held = -3
			}
		}
	case pointerTap, pointerRelease:
		if hit >= 0 && (op == pointerTap || c.held == hit) {
			s.confirmPlaneChoice(hit)
		} else if hit < 0 {
			up, down := s.choiceArrowBounds(c, frame)
			if (op == pointerTap || c.held == -2) && pointInPanelRect(up, x, y) {
				c.move(frame, -1)
			} else if (op == pointerTap || c.held == -3) && pointInPanelRect(down, x, y) {
				c.move(frame, 1)
			}
		}
		c.held = -1
	}
	return true
}

func pointInPanelRect(rect render.Rect, x, y int) bool {
	return x >= rect.X && x < rect.X+rect.Width && y >= rect.Y && y < rect.Y+rect.Height
}

func (s *Session) confirmPlaneChoice(index int) {
	c := s.choiceUI
	if c == nil || c.pending >= 0 || s.visualMS < c.ready || index < 0 || index >= len(s.engine.State().Selection.Options) {
		return
	}
	c.pending, c.confirmed = index, s.visualMS
	s.controls.pendingSE = textlayout.Number(c.config, "selectSound", 0)
	c.revision++
}

func (s *Session) choiceArrowBounds(c *choicePlane, frame game.FrameState) (render.Rect, render.Rect) {
	_, _, top, _ := c.row(frame, 0)
	_, _, bottom, _ := c.row(frame, c.visible+len(frame.Selection.Messages))
	n, f := textlayout.Number, c.config
	r := func(tag string, y int) render.Rect {
		return render.Rect{X: n(f, tag+"PrintX", s.info.Width/2-24), Y: n(f, tag+"PrintY", y),
			Width: slotSize(n(f, tag+"SizeX", 48)), Height: slotSize(n(f, tag+"SizeY", 48))}
	}
	return r("Up", top-66), r("Down", bottom+4)
}

func (s *Session) paintChoice(out *render.Surface) {
	c := s.choiceUI
	frame := s.engine.State()
	n, v, f := textlayout.Number, textlayout.Value, c.config
	picture := func(name string, r render.Rect) {
		if texture := s.choiceTexture(name); texture != nil {
			render.PaintTextureRect(out, texture, fullTexture(texture), r, 100)
		}
	}
	if !c.special(frame) {
		file, enabled := v(f, "windowFileName", "ta_win_select"), n(f, "windowPrintFlag", 1)
		r := render.Rect{X: n(f, "windowPrintX", 0), Y: n(f, "windowPrintY", 400),
			Width: slotSize(n(f, "windowSizeX", 800)), Height: slotSize(n(f, "windowSizeY", 200))}
		if frame.ChoiceLimitMS > 0 {
			file, enabled = v(f, "timeLimitWindowFileName", file), n(f, "timeLimitWindowPrintFlag", enabled)
			r = render.Rect{X: n(f, "timeLimitWindowPrintX", r.X), Y: n(f, "timeLimitWindowPrintY", r.Y),
				Width: slotSize(n(f, "timeLimitWindowSizeX", r.Width)), Height: slotSize(n(f, "timeLimitWindowSizeY", r.Height))}
		}
		if enabled != 0 {
			picture(file, r)
		}
	} else {
		for i := c.page; i < min(c.page+c.visible, len(frame.Selection.Options)); i++ {
			box, x, y, _ := c.row(frame, i-c.page+len(frame.Selection.Messages))
			picture(v(f, "filenameSpecialWindow", ""), render.Rect{X: x - n(f, "specialMessagePrintX", 0), Y: y - n(f, "specialMessagePrintY", 0),
				Width: slotSize(n(f, "specialWindowSizeX", box.Width)), Height: slotSize(n(f, "specialWindowSizeY", box.Height))})
		}
	}
	if s.visualMS >= c.ready && c.focus >= c.page && c.focus < c.page+c.visible {
		box, _, _, _ := c.row(frame, c.focus-c.page+len(frame.Selection.Messages))
		name := v(f, "cursorFileName", "ta_select01")
		pattern, period := n(f, "animePatternNumber", 8), n(f, "animeFrame", 1)
		reverse, blend := n(f, "animeReverse", 0), n(f, "animePrintType", 0)
		if c.special(frame) {
			name = v(f, "filenameSpecialCursor", name)
			pattern, period = n(f, "specialAnimePatternNumber", 1), n(f, "specialAnimeFrame", 1)
			reverse, blend = n(f, "specialAnimeReverse", 0), n(f, "specialAnimePrintType", 0)
		}
		if texture := s.choiceTexture(name); texture != nil {
			art := titleArt{kind: 1 + 2*flag(reverse != 0) + 4*flag(blend != 0), count: textlayout.Clamp(pattern, 1, 256), speed: max(1, period)}
			at := (s.visualMS - c.ready) / uint64(max(1, s.frameMSLocked()))
			spriteAtlas(texture, art, box.Width, box.Height, false, at).paint(out, texture, revealSample{area: box, clip: box, alpha: 100})
		} else {
			render.PaintRectangle(out, box, [3]int{52, 76, 116}, 85)
		}
	}
	if len(frame.Selection.Options) > c.visible {
		up, down := s.choiceArrowBounds(c, frame)
		if c.page > 0 {
			picture(v(f, "UpFileName", "ta_up_bt01"), up)
		}
		if c.page+c.visible < len(frame.Selection.Options) {
			picture(v(f, "DownFileName", "ta_down_bt01"), down)
		}
	}
	if frame.ChoiceLimitMS > 0 {
		s.paintChoiceTimer(out, frame)
	}
}

func (s *Session) choiceRuns() []core.TextRun {
	c := s.choiceUI
	frame := s.engine.State()
	if c == nil || s.visualMS < c.ready {
		return nil
	}
	f, n := c.config, textlayout.Number
	normal, selected := textlayout.ConfigColor(f, "messageColor", 0xffffffff), textlayout.ConfigColor(f, "selectedColor", 0xffff0000)
	mask := s.engine.Runtime().SelectedChoices(frame.Selection.Serial)
	change := s.engine.Runtime().GetSystemParameter(rt.ParamChangeSelectMessageColorSwitch) != 0
	var runs []core.TextRun
	add := func(raw string, row int, tone uint32) {
		box, x, y, font := c.row(frame, row)
		t := textlayout.ParseMarkup(s.decodeGameText(raw), s.engine.OneByteText(), false).Text
		center, width := "newCenteringFlag", "newCenteringSizeX"
		if c.special(frame) {
			center, width = "centeringFlag", "centerAreaSizeX"
		}
		if n(f, center, 0) != 0 {
			x += (n(f, width, box.Width) - utf8.RuneCountInString(t)*font) / 2
		}
		runs = append(runs, messageRun(t, x, y+font, font, tone, s.message.shade, false))
	}
	for i, raw := range frame.Selection.Messages {
		add(raw, i, normal)
	}
	for i := c.page; i < min(c.page+c.visible, len(frame.Selection.Options)); i++ {
		tone := normal
		if change && i < 32 && mask&(1<<uint(i)) != 0 {
			tone = selected
		}
		add(frame.Selection.Options[i], i-c.page+len(frame.Selection.Messages), tone)
	}
	return runs
}

func (s *Session) paintChoiceTimer(out *render.Surface, frame game.FrameState) {
	f, n, v := s.choiceUI.config, textlayout.Number, textlayout.Value
	kind := n(f, "timerPrintType", 1)
	image := s.choiceTexture(v(f, "fileNameTimer", ""))
	w, h := 100, 32
	if image != nil {
		w, h = image.CanvasWidth, image.CanvasHeight
	}
	w, h = slotSize(n(f, "timerPicSizeX", w)), slotSize(n(f, "timerPicSizeY", h))
	box := render.Rect{X: n(f, "timerPrintX", 0), Y: n(f, "timerPrintY", 0), Width: w, Height: h}
	total := int(max(1, frame.ChoiceLimitMS/100))
	units := min(total, int(frame.ChoiceRemainingMS/100))
	switch kind {
	case 1, 2:
		dir := n(f, "timerBarHoukou", 1)
		src := render.Rect{Width: w, Height: h}
		switch dir {
		case 0:
			src.Height = h * units / total
			src.Y = h - src.Height
		case 1:
			src.Width = w * units / total
		case 2:
			src.Height = h * units / total
		case 3:
			src.Width = w * units / total
			src.X = w - src.Width
		}
		dest := render.Rect{X: box.X + src.X, Y: box.Y + src.Y, Width: src.Width, Height: src.Height}
		if kind == 1 {
			color := [3]int{}
			for i, ch := range [...]string{"R", "G", "B"} {
				start := textlayout.Clamp(n(f, "timerColor"+ch+"1", [3]int{0, 255, 0}[i]), 0, 255)
				end := textlayout.Clamp(n(f, "timerColor"+ch+"2", [3]int{255, 0, 0}[i]), 0, 255)
				color[i] = start + (end-start)*(total-units)/total
			}
			render.PaintRectangle(out, dest, color, 100)
		} else if image != nil {
			render.PaintTextureRect(out, image, src, dest, 100)
		}
	case 3, 4:
		if image != nil {
			cols, rows := image.CanvasWidth/w, image.CanvasHeight/h
			if cols > 0 && rows > 0 {
				count := textlayout.Clamp(n(f, "timerPicNumber", 1), 1, cols*rows)
				step := max(1, total/max(1, count-1))
				cell := min(count-1, count*units/total)
				if kind == 4 {
					cell = min(count-1, units/step)
				}
				source := func(index int) render.Rect {
					return render.Rect{X: index % cols * w, Y: index / cols * h, Width: w, Height: h}
				}
				render.PaintTextureRect(out, image, source(cell), box, 100)
				if kind == 4 && cell+1 < count {
					render.PaintTextureRect(out, image, source(cell+1), box, 100*(units%step)/step)
				}
			}
		}
	}
	format := n(f, "timerTimePrintFlag", 0)
	if format < 2 {
		return
	}
	x, y := n(f, "timerTimePrintX", 0), n(f, "timerTimePrintY", 0)
	w, h = slotSize(n(f, "timerTimeFontSizeX", 16)), slotSize(n(f, "timerTimeFontSizeY", 16))
	count := textlayout.Clamp(n(f, "timerTimeKeta", 3), 1, 9)
	digits := v(f, "fileNameTimerTime", "")
	number := func(name, suffix string, value, count, x, y, w, h int) {
		face := s.choiceTexture(name)
		if face == nil || face.CanvasHeight < h {
			return
		}
		label := slotSerial(value, count, n(f, "timerTimeUpzeroFlag"+suffix, 0) != 0)
		label = label[max(0, len(label)-count):]
		advance := n(f, "timerTimeFontNextX"+suffix, w)
		if n(f, "timerTimeLeftFlag"+suffix, 0) == 0 {
			x += max(0, count-len(label)) * advance
		}
		for _, digit := range label {
			cell := int(digit - '0')
			if cell >= 0 && (cell+1)*w <= face.CanvasWidth {
				render.PaintTexture(out, face, render.Rect{X: cell * w, Width: w, Height: h}, render.Point{X: x, Y: y}, 100)
			}
			x += advance
		}
	}
	number(digits, "", int(frame.ChoiceRemainingMS/1000), count, x, y, w, h)
	if format >= 3 {
		value := int(frame.ChoiceRemainingMS % 1000)
		if format == 4 {
			value /= 10
		} else if format >= 5 {
			value /= 100
		}
		number(v(f, "fileNameTimerTime2", digits), "2", value, textlayout.Clamp(n(f, "timerTimeKeta2", format-2), 1, 9),
			n(f, "timerTimePrintX2", x+count*w), n(f, "timerTimePrintY2", y),
			slotSize(n(f, "timerTimeFontSizeX2", w)), slotSize(n(f, "timerTimeFontSizeY2", h)))
	}
}

func (s *Session) choiceTexture(name string) *render.Texture {
	c := s.choiceUI
	if image, ok := c.textures[name]; ok {
		return image
	}
	image := s.engine.UITexture(name)
	c.textures[name] = image
	return image
}
