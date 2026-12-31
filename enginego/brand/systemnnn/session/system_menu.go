package session

import (
	"strconv"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

var systemMenuSlots = [...]string{
	"saveButton", "loadButton", "configButton", "windowButton", "messageSkipButton",
	"backlogButton", "autoModeButton", "cancelButton", "exitButton",
}

func (s *Session) openOriginalSystemMenu(fields map[string]string) {
	s.openSystemMenuWithPreview(fields, nil)
}

func (s *Session) openSystemMenuWithPreview(fields map[string]string, preview *render.Surface) {
	n, v := textlayout.Number, textlayout.Value
	backgroundType := n(fields, "backScreenType", 2)
	if n(fields, "backScriptFlag", 0) != 0 {
		backgroundType = 3
	}
	var backdrop render.Surface
	if backgroundType == 2 || backgroundType == 3 && n(fields, "screenToGetPutFlag", 0) != 0 {
		backdrop = s.captureMenuScreen(fields, false, preview)
	}
	p := s.newPanelInitial(rt.ModeSystemMenu, fields, "", func(layer *game.Session) {
		if backdrop.Valid() {
			layer.SetUISavedScreen(backdrop, true)
		}
	})
	p.picture = nil
	if backgroundType == 1 {
		p.picture = s.engine.UITexture(v(fields, "backScreenFileName", ""))
	}
	p.backdrop = backdrop
	p.viewPreview = preview
	p.systemReveal = true
	base := s.engine.UITexture(v(fields, "filenameMenuBase", ""))
	at := render.Point{X: n(fields, "basePrintX", 0), Y: n(fields, "basePrintY", 0)}
	var controls []panelControl
	var warning bool
	var menuBefore render.Surface
	warningVisible := n(fields, "warningMenuPrintFlag", 1) != 0
	p.custom = func(out *render.Surface) {
		if warning && warningVisible && menuBefore.Valid() {
			copy(out.RGB, menuBefore.RGB)
		} else if base != nil && (!warning || warningVisible) {
			render.PaintTexture(out, base, fullTexture(base), at, 100)
		}
		if warning && (warningVisible || p.layer == nil) {
			d := menuDialogRect(s.info, fields)
			if tex := s.engine.UITexture(v(fields, "filenameDialog", "ta_dialog_quit")); tex != nil {
				render.PaintTextureRect(out, tex, fullTexture(tex), d, 100)
			} else if warningVisible {
				render.PaintRectangle(out, d, [3]int{26, 36, 51}, 100)
			}
		}
	}

	replay := s.replayStory != nil || s.engine.ReplayActive()
	finish := func() {
		s.leavePanel(func() {
			s.closePanel()
			if s.replayStory != nil {
				s.finishGalleryReplay()
			} else {
				s.returnToTitle()
			}
		})
	}
	showWarning := func() {
		if replay || n(fields, "warningPrintFlag", 1) == 0 {
			finish()
			return
		}
		warning = true
		if warningVisible {
			menuBefore = s.capturePanelFrame([3]int{})
		}
		s.controls.pendingSE = n(fields, "exitWarningSound", 0)
		r := menuDialogRect(s.info, fields)
		ok := s.menuDialogButton(p, r, "dialogOk", "确认返回标题", 125, 54, finish, warningVisible)
		cancel := s.menuDialogButton(p, r, "dialogCancel", "不结束", 323, 54, func() { s.panelBack() }, warningVisible)
		p.controls = []panelControl{ok, cancel}
		p.hover, p.held = -1, -1
		p.revision++
	}
	p.cancel = func() bool {
		if !warning {
			return false
		}
		warning = false
		p.controls = controls
		return false
	}

	ys := [...]int{67, 115, 163, 259, 307, 211, 357, 404, 525}
	standard := make(map[int]bool, len(systemMenuSlots))
	fallback := "menu1Button1"
	wait := s.engine.State().Wait
	for i, key := range systemMenuSlots {
		physical := n(fields, key, i+1)
		if physical <= 0 || physical > 256 {
			continue
		}
		if wait == game.WaitNativePanel && (i == 3 || i == 4 || i == 5 || i == 6) {
			continue
		}
		if wait == game.WaitPlace && (i == 3 || i == 4 || i == 6 || i == 5 && n(s.uiFields("selectplace"), "backLogOk", 0) == 0) {
			continue
		}
		standard[physical] = true
		tag := "menu1Button" + strconv.Itoa(physical)
		label := systemMenuCommands[i].label
		var action func()
		if !(replay && i < 2) && n(fields, tag+"EnableFlag", 1) != 0 {
			action = func() { s.systemMenuAction(i) }
			if i == 8 {
				action = showWarning
			}
		}
		box := render.Rect{X: s.info.Width * 940 / 1280, Y: s.info.Height * ys[i] / 720,
			Width: s.info.Width * 320 / 1280, Height: s.info.Height * 72 / 720}
		button := s.panelButtonWithDefaults(fields, tag, fallback, label, box, action)
		if replay && i >= 7 {
			sprite := "systemMenuSceneBackFileName"
			if i == 8 {
				sprite = "systemMenuSceneEndFileName"
			}
			if tex := s.engine.UITexture(v(fields, sprite, "")); tex != nil {
				button.art = tex
				if button.buttonArt != nil {
					button.buttonArt.texture = tex
				}
			}
		}
		button.onRelease = true
		controls = append(controls, button)
	}
	if wait != game.WaitNativePanel {
		controls = s.addSystemMenuExtensions(p, controls, standard)
	}
	p.controls = controls
	s.openPanel(p)
}

func (s *Session) addSystemMenuExtensions(p *gamePanel, controls []panelControl, standard map[int]bool) []panelControl {
	f, n, v := p.config, textlayout.Number, textlayout.Value
	options := textlayout.Clamp(n(f, "optionNumber", 9), 0, 256)
	basic := textlayout.Clamp(n(f, "basicButtonNumber", options), 0, 256)
	extra := 0
	if n(f, "extModeNumber", 0) > 0 {
		extra = textlayout.Clamp(n(f, "extButtonNumber", 1), 0, 256)
	}
	prev := panelControl{bounds: render.Rect{Width: 16, Height: 16}}
	dx, dy := n(f, "menuNextX", 0), n(f, "menuNextY", n(f, "menu1Button1SizeY", 16))
	for slot := 1; slot <= min(options, basic+extra); slot++ {
		tag := "menu1Button" + strconv.Itoa(slot)
		box := prev.bounds
		if slot > 1 {
			box.X, box.Y = box.X+dx, box.Y+dy
		}
		mode := rt.RuntimeMode(n(f, "expOptionMode"+strconv.Itoa(slot), 0))
		var action func()
		if !s.engine.ReplayActive() && s.engine.MenuExtensionEnabled(mode) && n(f, tag+"EnableFlag", 1) != 0 {
			action = func() {
				s.leavePanel(func() {
					if s.engine.OpenModal(mode, rt.ModeSystemMenu, false) {
						s.releasePanel()
						s.step = mapWait(s.engine.State().Wait)
						s.lastComposeValid = false
						s.presentOriginalView()
					}
				})
			}
		}
		button := s.panelButtonWithDefaults(f, tag, "", s.decodeGameText(v(f, tag+"Name", "菜单项 "+strconv.Itoa(slot))), box, action)
		button = s.inheritPanelArt(f, tag, prev, button, false)
		prev = button
		if slot <= 9 || standard[slot] || rt.SystemModeName(mode) == "" || n(f, tag+"ExistFlag", flag(slot <= basic)) == 0 || button.art == nil {
			continue
		}
		button.onRelease = true
		controls = append(controls, button)
	}
	return controls
}

func (s *Session) systemMenuAction(index int) {
	if index < 0 || index >= len(systemMenuCommands) {
		return
	}
	command := systemMenuCommands[index].key
	switch command {
	case "save", "load":
		s.openSlots(command == "save")
	case "settings":
		s.openSettings()
	case "backlog":
		s.openBacklog()
	case "cancel":
		s.panelBack()
	case "title":
		s.leavePanel(func() { s.closePanel(); s.returnToTitle() })
	default:
		s.closePanel()
		switch command {
		case "window":
			s.messageHidden = true
		case "skip":
			s.engine.SetSkipActive(true)
		case "auto":
			s.engine.Runtime().SetSystemParameter(rt.ParamAutoMode, 1)
		}
	}
}

func menuDialogRect(info core.Info, fields map[string]string) render.Rect {
	n := textlayout.Number
	w := slotSize(n(fields, "dialogSizeX", min(618, info.Width*4/5)))
	h := slotSize(n(fields, "dialogSizeY", min(143, info.Height/3)))
	return render.Rect{X: n(fields, "dialogX", (info.Width-w)/2), Y: n(fields, "dialogY", info.Height*277/720), Width: w, Height: h}
}

func (s *Session) menuDialogButton(p *gamePanel, bounds render.Rect, tag, label string, x, y int, action func(), visible bool) panelControl {
	button := s.panelButton(p.config, tag, label, render.Rect{X: x, Y: y, Width: 192, Height: 72}, action)
	button.bounds.X += bounds.X
	button.bounds.Y += bounds.Y
	button.onRelease = true
	if !visible {
		button.art, button.buttonArt, button.label = nil, nil, ""
	}
	return button
}

// captureMenuStory applies the original screen filter once per visit. Keeping
// the frozen scene separate from the transition lets a script use the same image.
func (s *Session) captureMenuStory(fields map[string]string, backlog bool) render.Surface {
	return s.captureMenuScreen(fields, backlog, nil)
}

func (s *Session) captureMenuScreen(fields map[string]string, backlog bool, preview *render.Surface) render.Surface {
	n := textlayout.Number
	base := s.engine.Surface()
	if !backlog || n(fields, "backScriptFlag", 0) != 0 {
		erase := "messageMiniCGNoMessageFlag"
		if s.engine.State().Wait == game.WaitChoice {
			erase = "selectMiniCGNoMessageFlag"
		}
		if n(s.uiFields("game"), erase, 0) == 0 && n(fields, "getWithMessageFlag", 1) != 0 &&
			s.lastRasterKey.panel == nil && s.lastPresented != nil && s.lastPresented.Valid() {
			base = s.lastPresented
		}
	}
	if preview != nil && preview.Valid() {
		base = preview
	}
	if base == nil || !base.Valid() {
		return render.Surface{}
	}
	screen := base.Clone()
	grey, negative := n(fields, "backScreenEffectGrey", 0) != 0, n(fields, "backScreenEffectNega", 0) != 0
	scale, add := [3]int{100, 100, 100}, [3]int{}
	for i, ch := range []string{"R", "G", "B"} {
		switch {
		case backlog && n(fields, "backScriptFlag", 0) == 0 && n(fields, "bgMode", 0) == 2:
			scale[i], add[i] = n(fields, "backMulti"+ch, scale[max(0, i-1)]), n(fields, "backDelta"+ch, add[max(0, i-1)])
		default:
			if n(fields, "backScreenEffectAddSub", 0) != 0 {
				add[i] = n(fields, "backScreenColor"+ch, 0)
			}
			if n(fields, "backScreenEffectMulti", 0) != 0 {
				scale[i] = n(fields, "backScreenMulti"+ch, 100)
				if i > 0 && scale[i] == -1 {
					scale[i] = scale[i-1]
				}
			}
		}
	}
	for i := range scale {
		scale[i] = textlayout.Clamp(scale[i], 0, 100) * 256 / 100
		add[i] = textlayout.Clamp(add[i], -255, 255)
	}
	for off := 0; off+2 < len(screen.RGB); off += 3 {
		r, g, b := int(screen.RGB[off]), int(screen.RGB[off+1]), int(screen.RGB[off+2])
		if negative {
			r, g, b = 255-r, 255-g, 255-b
		}
		if grey {
			y := (r*76 + g*150 + b*29) >> 8
			r, g, b = y, y, y
		}
		screen.RGB[off] = byte(textlayout.Clamp((r*scale[0]>>8)+add[0], 0, 255))
		screen.RGB[off+1] = byte(textlayout.Clamp((g*scale[1]>>8)+add[1], 0, 255))
		screen.RGB[off+2] = byte(textlayout.Clamp((b*scale[2]>>8)+add[2], 0, 255))
	}
	return screen
}

func buttonHit(item core.TitleMenuItem, x, y int32) bool {
	return x >= item.X && y >= item.Y && int64(x)-int64(item.X) < int64(item.Width) &&
		int64(y)-int64(item.Y) < int64(item.Height)
}
