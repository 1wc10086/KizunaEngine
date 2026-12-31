package session

import (
	"unicode/utf8"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

type backlogRow struct {
	line   textlayout.Line
	voices []string
	jump   uint64
	next   int
}

func (s *Session) openBacklog() {
	if s.title != nil || s.movie.active {
		return
	}
	f := s.uiFields("backlog")
	n, v := textlayout.Number, textlayout.Value
	bg := textlayout.Clamp(n(f, "bgMode", 0), 0, 3)
	scripted := n(f, "backScriptFlag", 0) != 0
	if scripted {
		bg = 3
	}
	color := [3]int{n(f, "backColorR", 0), n(f, "backColorG", 0), n(f, "backColorB", 0)}
	var backdrop render.Surface
	if bg == 2 || scripted && n(f, "screenToGetPutFlag", 0) != 0 {
		backdrop = s.captureMenuStory(f, true)
	}
	p := s.newPanelInitial(rt.ModeBacklog, f, "", func(layer *game.Session) {
		if backdrop.Valid() {
			layer.SetUISavedScreen(backdrop, true)
		}
	})
	p.picture = nil
	if bg == 1 {
		p.picture = s.engine.UITexture(v(f, "backlogBGFileName", "bg_backlog"))
	}
	p.backdrop = backdrop
	full := render.Rect{Width: s.info.Width, Height: s.info.Height}
	font := textlayout.Clamp(n(f, "fontSize", 24), 8, 100)
	step := textlayout.Clamp(n(f, "nextY", font), 8, 120)
	x := textlayout.Clamp(n(f, "printX", 110), 0, s.info.Width-1)
	top := textlayout.Clamp(n(f, "printY", 32), -s.info.Height, s.info.Height)
	y := top + step*3
	visible := textlayout.Clamp(n(f, "printLines", 15), 1, 64)
	space := textlayout.Clamp(n(f, "space", 1), -font/2, font/2)
	gap := textlayout.Clamp(n(s.uiFields("printmessage"), "logPrintCR", 1), 0, 8)
	voiceCount := textlayout.Clamp(n(f, "voiceMultiCount", 1), 1, 8)
	maxWidth := max(font, s.info.Width-x-max(font, s.info.Width/10))
	var rows []backlogRow
	bodyColor := s.message.color
	if bodyColor == 0 {
		bodyColor = 0xffffffff
	}
	appendRows := func(markup textlayout.Markup, color uint32, voices []string, jump uint64) {
		layout := textlayout.Build(markup, messageMetrics{font: font, spacing: space, height: step}, textlayout.Options{
			MaxWidth: maxWidth, FontSize: font, Color: color, Reveal: markup.GlyphCount, MarkupStyle: s.message.markup,
		})
		for _, line := range layout.Lines {
			rows = append(rows, backlogRow{line: line, voices: voices, jump: jump})
			voices, jump = nil, 0
		}
	}
	for _, entry := range s.engine.Backlog() {
		var voices []string
		if n(f, "voiceFlag", 1) != 0 {
			for _, key := range entry.Voices[:min(voiceCount, len(entry.Voices))] {
				if key != "" {
					voices = append(voices, key)
				}
			}
		}
		jump := entry.JumpID
		if _, ok := s.engine.BacklogJump(jump); !ok {
			jump = 0
		}
		color := bodyColor
		if entry.Color < 0 {
			for range gap {
				rows = append(rows, backlogRow{})
			}
		} else {
			color = 0xff000000 | uint32(entry.Color)
		}
		if entry.Speaker != "" {
			speaker := s.decodeGameText(entry.Speaker)
			nameColor := s.message.nameColor
			if custom, exists := s.message.palette[speaker]; exists {
				nameColor = custom
			}
			if nameColor == 0 {
				nameColor = bodyColor
			}
			appendRows(textlayout.ParseMarkup(speaker, s.engine.OneByteText(), true), nameColor, voices, jump)
			voices, jump = nil, 0
		}
		appendRows(textlayout.ParseMarkupBacklog(s.decodeGameText(entry.Text), s.engine.OneByteText(), true), color, voices, jump)
	}
	first := max(0, len(rows)-visible)
	titleImage := s.engine.UITexture(v(f, "titlePicFileName", "ta_backlog_title"))
	paintTitle := func(out *render.Surface) {
		if titleImage != nil && n(f, "titlePicPrintFlag", 0) != 0 {
			render.PaintTexture(out, titleImage, fullTexture(titleImage), render.Point{X: n(f, "titlePicPrintX", 0), Y: n(f, "titlePicPrintY", 0)}, 100)
		}
	}
	p.custom = func(out *render.Surface) {
		if bg == 0 || p.layer == nil && p.picture == nil && !p.backdrop.Valid() {
			render.PaintRectangle(out, full, color, 100)
		}
		if n(f, "titlePicUpperFlag", 0) == 0 {
			paintTitle(out)
		}
	}
	if n(f, "titlePicUpperFlag", 0) != 0 {
		p.overlay = paintTitle
	}
	var rebuild func()
	move := func(delta int) {
		if next := textlayout.Clamp(first+delta, 0, max(0, len(rows)-visible)); next != first {
			first = next
			rebuild()
		}
	}
	rebuild = func() {
		p.controls, p.runs = p.controls[:0], p.runs[:0]
		p.held, p.hover = -1, -1
		p.revision++
		if caption := v(f, "titleMessage", ""); caption != "" && n(f, "titlePrintFlag", 1) != 0 {
			caption = textlayout.ParseMarkupBacklog(s.decodeGameText(caption), s.engine.OneByteText(), false).Text
			p.runs = append(p.runs, messageRun(caption, n(f, "titlePrintX", s.info.Width/2-font*3), n(f, "titlePrintY", top)+font, font, 0xffffffff, 0xff111111, false))
		}
		for i := first; i < min(len(rows), first+visible); i++ {
			row := &rows[i]
			lineTop := y + (i-first)*step
			for _, run := range row.line.Runs {
				runX, baseline := x+run.X, lineTop+font
				p.runs = append(p.runs, messageRun(run.Text, runX, baseline, font, run.Style.Color, s.message.shade, false))
				if ruby := run.Style.RubyText; ruby != "" {
					size := max(1, font*s.message.markup.Percent/100)
					left := runX + (utf8.RuneCountInString(run.Text)*font-utf8.RuneCountInString(ruby)*size)/2
					p.runs = append(p.runs, messageRun(ruby, left, baseline-font-run.Style.RubyOffsetY, size, s.message.markup.Color, s.message.shade, false))
				}
			}
			s.backlogRowControls(p, row, x, lineTop, font)
		}
		for _, up := range []bool{true, false} {
			if up && first == 0 || !up && first+visible >= len(rows) {
				continue
			}
			tag, label, art, delta := "downArrow", "▼", "ta_backlog_down", 1
			if up {
				tag, label, art, delta = "upArrow", "▲", "ta_backlog_up", -1
			}
			w, h := textlayout.Clamp(n(f, "updownArrowSizeX", font), 1, 512), textlayout.Clamp(n(f, "updownArrowSizeY", font), 1, 512)
			dy := y + visible*step
			if up {
				dy = y - step
			}
			r := render.Rect{X: n(f, tag+"PrintX", (s.info.Width-w)/2), Y: n(f, tag+"PrintY", dy), Width: w, Height: h}
			name := v(f, tag+"FileName", art)
			if n(f, "updownArrowAnimeFlag", 0) == 0 {
				name = v(f, "filenameUpdownArrow", "ta_backlog_updown")
			}
			control := s.backlogIcon(p, "updownArrow", name, label, r, n(f, "updownArrowPicFlag", 0) != 0, func() {
				s.controls.pendingSE = n(f, tag+"ClickSound", 0)
				move(delta)
			})
			if value := v(f, tag+"Message", ""); value != "" && control.art == nil {
				control.label = s.decodeGameText(value)
			}
			p.controls = append(p.controls, control)
		}
		back := f
		if v(back, "BackFileName", "") == "" {
			back = s.uiFields("load")
		}
		w, h := slotSize(n(back, "BackSizeX", 220)), slotSize(n(back, "BackSizeY", 54))
		p.controls = append(p.controls, s.panelButton(back, "Back", "返回", render.Rect{X: s.info.Width - w - 25, Y: s.info.Height - h - 10, Width: w, Height: h}, s.panelBack))
	}
	p.wheel = func(delta int) {
		if delta < 0 {
			move(-1)
		} else {
			move(1)
		}
	}
	var down int
	var dragging bool
	p.input = func(op uint32, x, y int) bool {
		switch op {
		case pointerPress:
			down, dragging = y, true
		case pointerRelease:
			if dragging {
				movement := down - y
				if movement < -8 || movement > 8 {
					lines := (movement + flag(movement > 0)*step/2 - flag(movement < 0)*step/2) / step
					if lines == 0 {
						lines = 2*flag(movement > 0) - 1
					}
					move(lines)
				}
			}
			dragging = false
		}
		return true
	}
	p.back = func() {
		s.stopBacklogVoice()
		if p.returnToView != nil {
			p.returnToView()
			return
		}
		s.closePanel()
	}
	if previous := s.panel; previous != nil {
		p.returnToView = previous.returnToView
	}
	s.openPanel(p)
	rebuild()
}

func (s *Session) backlogRowControls(p *gamePanel, row *backlogRow, x, y, font int) {
	f, n, v := p.config, textlayout.Number, textlayout.Value
	if len(row.voices) == 0 && row.jump == 0 {
		return
	}
	bounds := func(key string) render.Rect {
		w, h := textlayout.Clamp(n(f, key+"SizeX", font), 1, 512), textlayout.Clamp(n(f, key+"SizeY", font), 1, 512)
		return render.Rect{X: x + n(f, key+"PrintX", -font), Y: y + n(f, key+"PrintY", 0), Width: w, Height: h}
	}
	voice, jump := bounds("voice"), bounds("jump")
	if len(row.voices) > 0 && row.jump != 0 && voice.X < jump.X+jump.Width && jump.X < voice.X+voice.Width &&
		voice.Y < jump.Y+jump.Height && jump.Y < voice.Y+voice.Height {
		if v(f, "jumpPrintX", "") == "" {
			jump.X = voice.X - jump.Width
			if jump.X < 0 {
				jump.X = voice.X + voice.Width
			}
		} else if v(f, "voicePrintX", "") == "" {
			voice.X = jump.X + jump.Width
		}
	}
	if row.jump != 0 {
		p.controls = append(p.controls, s.backlogIcon(p, "jumpPic", v(f, "filenameJump", ""), s.decodeGameText(v(f, "jumpMessage", "⇒")), jump,
			n(f, "jumpPicFlag", 0) != 0, func() { s.jumpFromBacklog(row.jump) }))
	}
	if len(row.voices) > 0 {
		p.controls = append(p.controls, s.backlogIcon(p, "voicePic", v(f, "filenameVoice", "ta_backlogvoice"), s.decodeGameText(v(f, "voiceMessage", "♪")), voice,
			n(f, "voicePicFlag", 0) != 0, func() {
				s.replayBacklogVoice(row.voices[row.next])
				row.next = (row.next + 1) % len(row.voices)
			}))
	}
}

func (s *Session) backlogIcon(p *gamePanel, tag, name, label string, r render.Rect, showArt bool, action func()) panelControl {
	c := panelControl{bounds: r, label: label, onRelease: true, action: func(int, int) { action() }}
	if !showArt {
		return c
	}
	c.art = s.engine.UITexture(name)
	if c.art == nil {
		return c
	}
	n := textlayout.Number
	art := titleArt{count: 1, speed: 1, kind: 1}
	if n(p.config, tag+"AnimeFlag", 0) != 0 {
		art.count = textlayout.Clamp(n(p.config, tag+"AnimePattern", 2), 1, 256)
		art.speed = textlayout.Clamp(n(p.config, tag+"AnimeSpeed", 10), 1, 1000)
		art.kind = n(p.config, tag+"AnimeType", 5)
	}
	states := [4]titleArt{art, art, art, art}
	if art.count > 1 {
		states[1].x, states[2].x = r.Width, r.Width
	}
	c.source = render.Rect{Width: r.Width, Height: r.Height}
	c.buttonArt = &titleButton{texture: c.art, states: states, item: core.TitleMenuItem{Width: uint32(r.Width), Height: uint32(r.Height)}}
	return c
}

const backlogVoiceChannel = uiSoundChannel - 1

func (s *Session) replayBacklogVoice(name string) {
	if s.audio != nil {
		if path, ok := s.audio.voicePath(name); ok {
			s.uiAudio = append(s.uiAudio, core.AudioEvent{Kind: audioKzVoice, Channel: backlogVoiceChannel, Path: path, Volume: 1})
		}
	}
}

func (s *Session) stopBacklogVoice() {
	s.uiAudio = append(s.uiAudio, core.AudioEvent{Kind: audioKzStopVoice, Channel: backlogVoiceChannel})
}

func (s *Session) jumpFromBacklog(id uint64) {
	point, ok := s.engine.BacklogJump(id)
	if !ok {
		return
	}
	s.leavePanel(func() {
		if s.engine.RestoreBacklogJump(id, point.JournalCursor) {
			s.stopBacklogVoice()
			s.closePanel()
			s.step = mapWait(s.engine.State().Wait)
			s.input = game.DefaultInput()
			s.input.MouseX, s.input.MouseY = point.MouseX, point.MouseY
			s.messageHidden, s.haveReveal = false, false
			s.lastMessageRuns = messageRunKey{}
			s.updateReveal(s.engine.State(), 0)
		}
	})
}
