package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

type settingDefinition struct {
	name, label   string
	param, toggle script.Word
	maximum       int
}

var volumeSettings = [...]settingDefinition{
	{"messageSpeed", "文字速度", rt.ParamMessageSpeed, 0, 3},
	{"music", "音乐", rt.ParamMusicVolume, rt.ParamMusicSwitch, 100},
	{"sound", "音效", rt.ParamSoundVolume, rt.ParamSoundSwitch, 100},
	{"voice", "语音", rt.ParamVoiceVolume, rt.ParamVoiceSwitch, 100},
	{"movie", "影片", rt.ParamMovieVolume, rt.ParamMovieSwitch, 100},
	{"soundvoice", "动作语音", rt.ParamSoundVoiceVolume, rt.ParamSoundVoiceSwitch, 100},
	{"windowPercent", "消息窗透明度", rt.ParamWindowPercent, 0, 100},
	{"autoSpeed", "自动速度", rt.ParamAutoSpeedSlider, 0, 2},
	{"total", "总音量", rt.ParamTotalVolume, rt.ParamTotalSwitch, 100},
	{"scriptse", "剧情音效", rt.ParamScriptSeVolume, rt.ParamScriptSeSwitch, 100},
}

func (s *Session) openSettings() {
	fields := s.uiFields("config")
	if s.settingsPage < 1 || textlayout.Number(fields, "mustStartPage1Flag", 0) != 0 {
		s.settingsPage = 1
	}
	s.buildSettings(fields, true)
}

func (s *Session) buildSettings(fields map[string]string, first bool) {
	n, v := textlayout.Number, textlayout.Value
	pages := textlayout.Clamp(n(fields, "modePageMax", 1), 1, 16)
	page := textlayout.Clamp(s.settingsPage, 1, pages)
	background := v(fields, "filenameBG", "ta_cnf_bg0"+strconv.Itoa(page))
	for i := 1; i <= page; i++ {
		background = v(fields, "filenameBG"+strconv.Itoa(i), background)
	}
	p := s.panel
	if first {
		previous := p
		p = s.newPanelInitial(rt.ModeConfig, fields, background, func(layer *game.Session) {
			layer.SetUIVariable(v(fields, "pageNumberVarName", ""), int32(page))
		})
		p.loop = n(fields, "backScriptLoopFlag", 1) != 0
		if previous != nil {
			p.returnToView = previous.returnToView
		}
		s.openPanel(p)
	} else {
		p.controls, p.runs = p.controls[:0], p.runs[:0]
		p.revision++
	}
	if p.layer == nil {
		p.picture = s.engine.UITexture(background)
	}
	context := s.engine.Runtime()
	resolvePage := func(key string, defaultPage int) bool { return n(fields, key, defaultPage) == page }
	w, h := n(fields, "volumeSizeX", min(338, s.info.Width/2)), n(fields, "volumeSizeY", 26)
	for i, def := range volumeSettings[:textlayout.Clamp(n(fields, "volumeNumber", len(volumeSettings)), 0, len(volumeSettings))] {
		tag := def.name
		w = textlayout.Clamp(n(fields, "volumeSizeX"+panelIndex(i), w), 1, s.info.Width)
		h = textlayout.Clamp(n(fields, "volumeSizeY"+panelIndex(i), h), 1, s.info.Height)
		if n(fields, tag+"VolumeExistFlag", flag(i < 6 || len(fields) == 0)) == 0 {
			continue
		}
		x, y := n(fields, tag+"VolumePrintX", s.info.Width/3), n(fields, tag+"VolumePrintY", 38+i*max(h, 30))
		if !resolvePage(tag+"VolumePrintPage", 1) {
			continue
		}
		bounds := render.Rect{X: x, Y: y, Width: w, Height: h}
		bar := s.engine.UITexture(v(fields, tag+"BarFileName", "ta_opt_bar"))
		barControl := panelControl{bounds: bounds, art: bar, label: def.label, drag: true,
			source: render.Rect{Width: bounds.Width, Height: bounds.Height},
			fraction: func() int {
				value := textlayout.Clamp(int(context.GetSystemParameter(def.param)), 0, def.maximum)
				if def.param == rt.ParamWindowPercent {
					value = 100 - value
				}
				return value * 100 / def.maximum
			},
			action: func(x, _ int) {
				steps := textlayout.Clamp(n(fields, tag+"VolumeDevide", def.maximum), 1, 10000)
				pixel := textlayout.Clamp(x-bounds.X, 0, bounds.Width)
				tick := (pixel*steps + bounds.Width/2) / bounds.Width
				value := (tick*def.maximum + steps/2) / steps
				if def.param == rt.ParamWindowPercent {
					value = 100 - value
				}
				context.SetSystemParameter(def.param, int32(value))
				s.updateSettingSound(def)
				p.revision++
			}}
		if def.toggle != 0 && context.GetSystemParameter(def.toggle) == 0 {
			barControl.action = nil
		}
		p.controls = append(p.controls, barControl)
		if def.toggle != 0 {
			on := context.GetSystemParameter(def.toggle) != 0
			bt := tag + "Button"
			actual := bt + strconv.Itoa(flag(on)+1)
			pos := render.Rect{X: n(fields, bt+"PrintX", x-106), Y: n(fields, bt+"PrintY", y),
				Width: n(fields, "musicButton1SizeX", 100), Height: n(fields, "musicButton1SizeY", h)}
			b := s.panelButton(fields, actual, def.label, pos, func() {
				context.SetSystemParameter(def.toggle, int32(flag(!on)))
				s.updateSettingSound(def)
				s.buildSettings(fields, false)
			})
			b.onRelease = true
			p.controls = append(p.controls, b)
		}
	}
	for _, mode := range []struct {
		key, label string
		id         script.Word
	}{
		{"screen", "显示模式", rt.ParamScreenMode}, {"skip", "快进范围", rt.ParamSkipMode}, {"auto", "自动播放", rt.ParamAutoMode},
	} {
		if n(fields, mode.key+"ModeButtonExistFlag", flag(len(fields) != 0)) == 0 || !resolvePage(mode.key+"ModeButtonPrintPage", 1) {
			continue
		}
		for option := 0; option < 2; option++ {
			id := option
			tag := mode.key + panelIndex(option) + "Button"
			if v(fields, tag+"1FileName", "") == "" && v(fields, tag+"2FileName", "") == "" {
				continue
			}
			selected := context.GetSystemParameter(mode.id) == int32(id)
			b := s.panelButton(fields, tag+strconv.Itoa(flag(selected)+1), mode.label,
				originalButtonBounds(fields, tag, render.Rect{X: 30 + option*115, Y: s.info.Height - 135, Width: 110, Height: 36}), func() {
					context.SetSystemParameter(mode.id, int32(id))
					s.buildSettings(fields, false)
				})
			b.selected, b.normalOnly, b.onRelease = selected, selected, true
			p.controls = append(p.controls, b)
		}
	}
	for i, key := range []string{"autoContinue", "autoSkip", "changeReadColor", "changeSelectColor", "continueVoice"} {
		if n(fields, key+"CheckButtonExistFlag", 0) == 0 || !resolvePage(key+"CheckButtonPrintPage", 1) {
			continue
		}
		id := rt.ParamAutoContinueSwitch + script.Word(i)
		s.addSettingCheck(p, fields, key+"Check", key, id)
	}
	for i := 0; i < textlayout.Clamp(n(fields, "expCheckNumber", 0), 0, 16); i++ {
		key := "exp" + panelIndex(i) + "Check"
		if resolvePage(key+"PrintPage", 1) {
			s.addSettingCheck(p, fields, key, key, rt.ParamExpCheck+script.Word(i))
		}
	}
	for i := 0; i < textlayout.Clamp(n(fields, "expRadioNumber", 0), 0, 16); i++ {
		key := "exp" + panelIndex(i) + "Radio"
		if !resolvePage(key+"PrintPage", 1) {
			continue
		}
		param := rt.ParamExpMode + script.Word(i)
		for k := 0; k < textlayout.Clamp(n(fields, key, 2), 0, 32); k++ {
			option := int32(k)
			tag := key + panelIndex(k) + "Button"
			selected := context.GetSystemParameter(param) == option
			b := s.panelButton(fields, tag+strconv.Itoa(flag(selected)+1), panelIndex(k),
				render.Rect{X: 18 + k*48, Y: 205 + i*32, Width: 46, Height: 30}, func() {
					context.SetSystemParameter(param, option)
					s.buildSettings(fields, false)
				})
			b.selected, b.normalOnly, b.onRelease = selected, selected, true
			if i < 8 && s.engine.State().ConfigMask&(1<<i) != 0 {
				b.action, b.normalOnly = nil, false
			}
			p.controls = append(p.controls, b)
		}
	}
	if resolvePage("voicePrintPage", 1) && n(fields, "voiceCutButtonFlag", 1) != 0 {
		s.addCharacterSettings(p, fields)
	}
	previewIndex := -1
	if n(fields, "windowPrintFlag", max(0, s.message.counts.Config-1)) != 0 && resolvePage("windowPrintPage", 1) {
		x, y := n(fields, "windowPrintX", 0), n(fields, "windowPrintY", 0)
		dim := s.message.geometry
		previewIndex = len(p.controls)
		p.controls = append(p.controls, panelControl{bounds: render.Rect{X: x, Y: y, Width: dim.WindowWidth, Height: dim.WindowHeight},
			action: func(int, int) {
				context.SetMessageWindow((context.MessageWindow() + 1) % int32(max(1, s.message.counts.Config)))
				p.revision++
			}})
		color := textlayout.ConfigColor(fields, "messageColor", 0xffffffff)
		font := textlayout.Clamp(n(fields, "messageFontSize", 24), 8, 72)
		for i := 0; i < textlayout.Clamp(n(fields, "windowMessageNumber", 0), 0, 32); i++ {
			line := v(fields, "windowMessage"+panelIndex(i), "")
			if line != "" && line != "@" {
				p.runs = append(p.runs, messageRun(s.decodeGameText(line),
					x+n(fields, "messagePrintX", 0)+i*n(fields, "messageNextX", 0),
					y+n(fields, "messagePrintY", 0)+font+i*max(font, n(fields, "messageNextY", 30)), font, color, 0xff171717, true))
			}
		}
		if label := v(fields, "nameWindowMessage", ""); label != "" {
			font := textlayout.Clamp(n(fields, "nameFontSize", 22), 8, 72)
			p.runs = append(p.runs, messageRun(s.decodeGameText(label), x+n(fields, "namePrintX", 60),
				y+n(fields, "namePrintY", 0)+font, font, textlayout.ConfigColor(fields, "nameColor", color), 0xff181818, true))
		}
	}
	p.overlay = func(out *render.Surface) {

		if previewIndex >= 0 && previewIndex < len(p.controls) {
			b := p.controls[previewIndex].bounds
			index := textlayout.LayoutIndex(s.message.counts, 0, int(context.MessageWindow()), 0)
			s.skin(s.message.windows[index], b, 0).paint(out, s.engine.WindowOpacityPercent(), true)
			if s.message.nameWindow {
				g := s.message.geometry
				name := render.Rect{X: b.X + g.NameX - g.WindowX, Y: b.Y + g.NameY - g.WindowY, Width: g.NameWidth, Height: g.NameHeight}
				s.skin(s.message.nameImages[index], name, 0).paint(out, s.engine.WindowOpacityPercent(), false)
			}
		}
	}
	changePage := func(next int) {
		if next < 1 || next > pages || next == page {
			return
		}
		s.settingsPage = next
		if p.layer != nil {
			p.layer.SetUIVariable(v(fields, "pageNumberVarName", ""), int32(next))
			if n(fields, "changePageRestartScriptFlag", 0) != 0 {
				p.script = v(fields, "backScriptName", "")
				p.layer.StartUIBackground(p.script, int(rt.ModeConfig), false)
				p.layer.StepUIBackground(game.DefaultInput(), p.loop, 1)
			}
		}
		s.buildSettings(fields, false)
	}
	p.wheel = func(delta int) {
		if delta < 0 {
			changePage(page - 1)
		} else {
			changePage(page + 1)
		}
	}
	mode := n(fields, "pageMode", flag(pages > 1))
	if mode == 2 {
		previous := panelControl{bounds: render.Rect{Width: 16, Height: 16}}
		reset := n(s.uiFields("game"), "notSrcCopyFlagEnable", 0) != 0
		for i := 1; i <= pages; i++ {
			tag := "tab" + strconv.Itoa(i) + "Button"
			bounds := previous.bounds
			if i > 1 {
				bounds.X += bounds.Width
			}
			off := s.panelButton(fields, tag+"1", strconv.Itoa(i), bounds, func() { changePage(i) })
			off = s.inheritPanelArt(fields, tag+"1", previous, off, reset)
			on := s.panelButton(fields, tag+"2", strconv.Itoa(i), off.bounds, nil)
			on = s.inheritPanelArt(fields, tag+"2", off, on, false)
			previous = on
			if i == page {
				on.normalOnly, on.selected = true, true
				p.controls = append(p.controls, on)
			} else {
				off.onRelease = true
				p.controls = append(p.controls, off)
			}
		}
	} else if mode == 1 {
		if page > 1 {
			p.controls = append(p.controls, s.panelButton(fields, "Up", "上一页", render.Rect{X: s.info.Width * 616 / 1280, Y: 16, Width: 48, Height: 48}, func() { changePage(page - 1) }))
		}
		if page < pages {
			p.controls = append(p.controls, s.panelButton(fields, "Down", "下一页", render.Rect{X: s.info.Width * 616 / 1280, Y: s.info.Height * 646 / 720, Width: 48, Height: 48}, func() { changePage(page + 1) }))
		}
	} else {
		p.wheel = nil
	}
	p.controls = append(p.controls, s.panelBackButton(p))
	p.back = func() {
		s.persistSettings()
		if p.returnToView != nil {
			p.returnToView()
			return
		}
		s.closePanel()
	}
	s.settingsSample(p, page)
}

func (s *Session) settingsSample(p *gamePanel, page int) {
	p.extraText, p.tick = nil, nil
	f, n, v := p.config, textlayout.Number, textlayout.Value
	if n(f, "useSampleText", 0) == 0 || n(f, "sampleTextPrintPage", 1) != page {
		p.animate = false
		return
	}
	var samples []textlayout.Markup
	for i := 0; i < textlayout.Clamp(n(f, "sampleTextGyo", 1), 0, 32); i++ {
		raw := s.decodeGameText(v(f, "sampleText"+panelIndex(i), ""))
		samples = append(samples, textlayout.ParseMarkup(raw, s.engine.OneByteText(), true))
	}
	if len(samples) == 0 {
		return
	}
	size := textlayout.Clamp(n(f, "sampleTextFontSize", 24), 8, 128)
	x, y := n(f, "sampleTextPrintX", 0), n(f, "sampleTextPrintY", 0)
	dy := max(size, n(f, "sampleTextNextY", 28))
	color := textlayout.ConfigColor(f, "sampleTextColor", 0xffffffff)
	ctx := s.engine.Runtime()
	speed := int32(-1)
	start := max(p.age, p.revealFrom+uint32(p.reveal.wait+p.reveal.frames)*s.frameMSLocked())
	var durations []uint64
	var total uint64
	p.tick = func() {
		if current := ctx.GetSystemParameter(rt.ParamMessageSpeed); current != speed {
			if speed >= 0 {
				start = p.age
			}
			speed = current
			rate := s.engine.SettingsTextRate(int(speed), ctx.GetSystemParameter(rt.ParamAutoMode) != 0)
			durations, total = durations[:0], 0
			for _, row := range samples {
				length := uint64(row.GlyphCount)
				duration := (length*1000 + uint64(max(1, rate)) - 1) / uint64(max(1, rate))
				if rate == 0 {
					duration = 0
				}
				durations = append(durations, duration)
				total += duration
			}
		}
		p.animate = total > 0 && (p.age < start || uint64(p.age-start) < total || n(f, "sampleTextLoop", 0) != 0)
	}
	p.tick()
	p.extraText = func(runs []core.TextRun) []core.TextRun {
		elapsed := uint64(p.age - min(p.age, start))
		if n(f, "sampleTextLoop", 0) != 0 && total > 0 {
			elapsed %= total + uint64(max(0, n(f, "sampleTextWait", 5000)))
		}
		for i, row := range samples {
			reveal := row.GlyphCount
			duration := durations[i]
			if duration > elapsed {
				reveal = int(uint64(reveal) * elapsed / duration)
			}
			if reveal == 0 && row.GlyphCount > 0 {
				break
			}
			layout := textlayout.Build(row, messageMetrics{font: size, height: dy}, textlayout.Options{FontSize: size, Color: color, Reveal: reveal, MarkupStyle: s.message.markup})
			for _, line := range layout.Lines {
				for _, run := range line.Runs {
					runs = append(runs, messageRun(run.Text, x+run.X, y+i*dy+run.Y, size, run.Style.Color, 0xff121212, false))
				}
			}
			if duration > elapsed {
				break
			}
			elapsed -= duration
		}
		return runs
	}
}

func (s *Session) addSettingCheck(p *gamePanel, fields map[string]string, key, label string, id script.Word) {
	context := s.engine.Runtime()
	on := context.GetSystemParameter(id) != 0
	c := s.panelButton(fields, key+strconv.Itoa(flag(on)+1), label, render.Rect{X: 35, Y: 310, Width: 155, Height: 36},
		func() { context.SetSystemParameter(id, int32(flag(!on))); s.buildSettings(fields, false) })
	c.selected = on
	c.onRelease = true
	if offset := id - rt.ParamExpCheck; id >= rt.ParamExpCheck && offset < 8 && s.engine.State().ConfigMask&(1<<(offset+8)) != 0 {
		c.action = nil
	}
	p.controls = append(p.controls, c)
}

func (s *Session) addCharacterSettings(p *gamePanel, f map[string]string) {
	n := textlayout.Number
	context := s.engine.Runtime()
	for i := 0; i < textlayout.Clamp(n(f, "voiceCutButtonNumber", 0), 0, 72); i++ {
		index := panelIndex(i)
		groupSize := 1
		if n(f, "voiceCutButtonCustomFlag", 0) != 0 {
			groupSize = textlayout.Clamp(n(f, "voiceOffNumberByButton"+index, 1), 0, 256)
		}
		ids := make([]int, 0, groupSize)
		for j := 0; j < groupSize; j++ {
			id := n(f, "voiceOffButton"+index+"chara"+panelIndex(j), i+j+1)
			if id >= 1 && id < 1024 {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			continue
		}
		off := context.VoiceOff()
		on := true
		heard := false
		for _, id := range ids {
			on = on && off[id/32]&(1<<uint(id%32)) == 0
			heard = heard || context.VoiceRoleHeard(int32(id))
		}
		if !heard && n(f, "voiceCutButtonCheckAppearFlag", 0) != 0 {
			continue
		}
		tag := "voice" + index + "Button"
		x, y := n(f, "voiceAutoLinePrintX", 18), n(f, "voiceAutoLinePrintY", 210)
		cols := max(1, n(f, "voiceAutoLineNumberX", 5))
		if rows := n(f, "voiceAutoLineNumberY", 0); rows > 0 {
			x += (i / rows) * n(f, "voiceAutoLineNextX", 100)
			y += (i % rows) * n(f, "voiceAutoLineNextY", 30)
		} else {
			x += (i % cols) * n(f, "voiceAutoLineNextX", 100)
			y += (i / cols) * n(f, "voiceAutoLineNextY", 30)
		}
		b := s.panelButton(f, tag+strconv.Itoa(flag(on)+1), "语音 "+index,
			originalButtonBounds(f, tag, render.Rect{X: x, Y: y, Width: n(f, "voice1Button1SizeX", 90), Height: n(f, "voice1Button1SizeY", 29)}), func() {
				flags := context.VoiceOff()
				for _, id := range ids {
					if on {
						flags[id/32] |= 1 << uint(id%32)
					} else {
						flags[id/32] &^= 1 << uint(id%32)
					}
				}
				context.SetVoiceOff(flags)
				s.buildSettings(f, false)
			})
		b.selected = on
		b.onRelease = true
		p.controls = append(p.controls, b)
		if n(f, "charaVoiceVolumeFlag", 0) != 0 {
			low := textlayout.Clamp(n(f, "charaVoiceVolumeMin", -15), -15, 15)
			high := textlayout.Clamp(n(f, "charaVoiceVolumeMax", 15), low, 15)
			id := rt.ParamCharaVoiceVolume + script.Word(i)
			r := render.Rect{X: b.bounds.X + n(f, "charaVolumePrintX", 0), Y: b.bounds.Y + n(f, "charaVolumePrintY", 30),
				Width: textlayout.Clamp(n(f, "charaVolumeSizeX", 200), 1, s.info.Width), Height: textlayout.Clamp(n(f, "charaVolumeSizeY", 20), 1, s.info.Height)}
			bar := panelControl{bounds: r, art: s.engine.UITexture(textlayout.Value(f, "filenameCharaVoiceVolume", "ta_bar02")),
				label: "语音音量 " + index, drag: true, fraction: func() int {
					return (textlayout.Clamp(int(context.GetSystemParameter(id)), low, high) - low) * 100 / max(1, high-low)
				}}
			if on {
				bar.action = func(x, y int) {
					value := low + (textlayout.Clamp(x-r.X, 0, r.Width)*(high-low)+r.Width/2)/r.Width
					context.SetSystemParameter(id, int32(value))
					p.revision++
				}
			}
			p.controls = append(p.controls, bar)
		}
	}
}

func originalButtonBounds(fields map[string]string, tag string, bounds render.Rect) render.Rect {
	n := textlayout.Number
	return render.Rect{X: n(fields, tag+"1PrintX", bounds.X), Y: n(fields, tag+"1PrintY", bounds.Y), Width: n(fields, tag+"1SizeX", bounds.Width), Height: n(fields, tag+"1SizeY", bounds.Height)}
}

type storedSettings struct {
	Values   []rt.ParameterWrite
	Window   int32
	VoiceOff [32]uint32
}

func (s *Session) restoreSettings() {
	if s.cacheDir == "" {
		return
	}
	data, err := os.ReadFile(filepath.Join(s.cacheDir, "systemnnn-settings.json"))
	if err != nil || len(data) > 32<<10 {
		return
	}
	var stored storedSettings
	if json.Unmarshal(data, &stored) == nil {
		ctx := s.engine.Runtime()
		ctx.UpdateSystemParameters(stored.Values)
		ctx.SetMessageWindow(stored.Window)
		ctx.SetVoiceOff(stored.VoiceOff)
	}
}

func (s *Session) persistSettings() {
	if s.cacheDir == "" {
		return
	}
	ctx := s.engine.Runtime()
	out := storedSettings{Window: ctx.MessageWindow(), VoiceOff: ctx.VoiceOff()}
	for _, id := range settingIDs() {
		out.Values = append(out.Values, rt.ParameterWrite{ID: id, Value: ctx.GetSystemParameter(id)})
	}
	data, err := json.Marshal(out)
	if err == nil {
		_ = writeGameCache(s.cacheDir, "systemnnn-settings.json", data)
	}
}

func settingIDs() []script.Word {
	ids := []script.Word{rt.ParamScreenMode, rt.ParamSkipMode}
	for _, d := range volumeSettings {
		ids = append(ids, d.param)
		if d.toggle != 0 {
			ids = append(ids, d.toggle)
		}
	}
	for i := 0; i < 5; i++ {
		ids = append(ids, rt.ParamAutoContinueSwitch+script.Word(i))
	}
	for i := 0; i < rt.CharacterVolumeCount; i++ {
		ids = append(ids, rt.ParamCharaVoiceVolume+script.Word(i))
	}
	for i := 0; i < 16; i++ {
		ids = append(ids, rt.ParamExpMode+script.Word(i), rt.ParamExpCheck+script.Word(i))
	}
	return ids
}

func (s *Session) updateSettingSound(def settingDefinition) {
	if def.param != rt.ParamMovieVolume {
		s.settingGainDirty = true
	}
}
