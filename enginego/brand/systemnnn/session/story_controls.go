package session

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

type storyControl struct {
	button titleButton
	hit    render.Rect
	delta  render.Point
	pixel  bool
	sound  int
	key    string
}

type storyControls struct {
	buttons     []storyControl
	transition  bool
	quickSlot   uint32
	quickExists bool
	pendingSE   int
	hovered     string
	hoverSince  uint64
}

var storyControlModes = [...]struct{ config, action string }{
	{"optionButton", "menu"},
	{"quickSaveButton", "quick-save"},
	{"quickLoadButton", "quick-load"},
	{"quickConfigButton", "settings"},
	{"quickBacklogButton", "backlog"},
	{"freeSaveButton", "saveFile"},
	{"freeLoadButton", "loadFile"},
	{"freeAutoButton", "auto"},
	{"freeSkipButton", "skip"},
	{"freeWindowOffButton", "hide"},
	{"skipFilmButton", "film-skip"},
}

func (s *Session) configureStoryControls() {
	gameConfig := uiConfig(s.engine.UIConfig("game"))
	print := uiConfig(s.engine.UIConfig("printmessage"))
	data := uiConfig(s.engine.UIConfig("dataFile"))
	number, value := textlayout.Number, textlayout.Value
	s.controls = storyControls{
		transition: number(print, "drawOverrapOptionFlag", 1) != 0,
		quickSlot:  uint32(textlayout.Clamp(number(data, "quickSlotNumber", 1)-1, 0, game.MaxSlotCount-1)),
	}
	save := number(gameConfig, "quickSaveEnable", 0) != 0
	load := number(gameConfig, "quickLoadEnable", flag(save)) != 0
	for i, entry := range storyControlModes {
		if number(gameConfig, entry.config+"CreateFlag", flag(i == 0)) == 0 ||
			i == 1 && !save || i == 2 && !load {
			continue
		}
		fields := uiConfig(s.engine.UIConfig(entry.config))
		tag := entry.config
		file := value(fields, tag+"FileName", "")
		if file == "" {
			continue
		}
		texture := s.engine.UITexture(file)
		if texture == nil {
			continue
		}
		w := textlayout.Clamp(number(fields, tag+"SizeX", 16), 1, 4096)
		h := textlayout.Clamp(number(fields, tag+"SizeY", 16), 1, 4096)
		button := titleButton{texture: texture, sideways: number(fields, tag+"TateYoko", 0) != 0,
			item: core.TitleMenuItem{Key: entry.action, Enabled: true,
				X:     int32(textlayout.Clamp(number(fields, tag+"PrintX", 0), -4096, 4096)),
				Y:     int32(textlayout.Clamp(number(fields, tag+"PrintY", 0), -4096, 4096)),
				Width: uint32(w), Height: uint32(h)}}
		for j := range button.states {
			button.states[j] = titleArt{count: 1, speed: 1, kind: 1}
		}
		readTitleArt(fields, tag, &button.states)
		hit := render.Rect{
			X:      number(fields, tag+"CheckPicX", button.states[0].x),
			Y:      number(fields, tag+"CheckPicY", button.states[0].y),
			Width:  textlayout.Clamp(number(fields, tag+"CheckSizeX", w), 1, 4096),
			Height: textlayout.Clamp(number(fields, tag+"CheckSizeY", h), 1, 4096),
		}
		delta := render.Point{X: textlayout.Clamp(number(fields, tag+"CheckDeltaX", 0), -4096, 4096),
			Y: textlayout.Clamp(number(fields, tag+"CheckDeltaY", 0), -4096, 4096)}
		s.controls.buttons = append(s.controls.buttons, storyControl{button: button, hit: hit, delta: delta,
			pixel: number(fields, tag+"PrintMode", 1) != 0, sound: number(fields, tag+"ClickSound", 0),
			key: nnnruntime.AsciiLower(value(fields, tag+"AccelKey1", ""))})
	}
	if save || load {
		s.updateQuickSlot()
	}
}

func (s *Session) updateQuickSlot() {
	for _, info := range s.engine.Slots() {
		if info.Index == s.controls.quickSlot && info.Exists && !info.Corrupt {
			s.controls.quickExists = true
			return
		}
	}
	_, s.controls.quickExists = s.inspectPCSlot(s.controls.quickSlot, false)
}

func (s *Session) showStoryControls() bool {
	if s.title != nil || s.hostMenu || s.messageHidden || !s.engine.OptionsEnabled() {
		return false
	}
	switch s.engine.State().Wait {
	case game.WaitDialogue, game.WaitChoice:
		return true
	case game.WaitDraw, game.WaitOverlap:
		return s.controls.transition
	}
	return false
}

func (s *Session) controlEnabled(control storyControl) bool {
	switch control.button.item.Key {
	case "quick-load":
		return s.controls.quickExists
	case "film-skip":
		return s.engine.FilmSkipAvailable()
	default:
		return true
	}
}

func (control storyControl) contains(x, y int32) bool {
	item, bounds := control.button.item, control.hit
	relativeX := int(x) - int(item.X) - control.delta.X
	relativeY := int(y) - int(item.Y) - control.delta.Y
	if relativeX < 0 || relativeX >= bounds.Width || relativeY < 0 || relativeY >= bounds.Height {
		return false
	}
	texture := control.button.texture
	if !control.pixel || !texture.HasMask {
		return true
	}
	xp, yp := relativeX+bounds.X-texture.ContentX, relativeY+bounds.Y-texture.ContentY
	return xp >= 0 && xp < texture.Width && yp >= 0 && yp < texture.Height &&
		texture.RGBA[(yp*texture.Width+xp)*4+3] != 0
}

func (s *Session) storyControlPointer(op uint32, x, y int32) (core.Step, bool, error) {
	if !s.showStoryControls() {
		return s.step, false, nil
	}
	for i := len(s.controls.buttons) - 1; i >= 0; i-- {
		control := s.controls.buttons[i]
		if !control.contains(x, y) || !s.controlEnabled(control) {
			continue
		}
		if s.controls.hovered != control.button.item.Key {
			s.controls.hovered, s.controls.hoverSince = control.button.item.Key, s.visualMS
		}
		if op == pointerPress || op == pointerTap {
			step, err := s.actStoryControl(control)
			return step, true, err
		}
		return s.step, true, nil
	}
	s.controls.hovered = ""
	return s.step, false, nil
}

func (s *Session) actStoryControl(control storyControl) (core.Step, error) {
	s.controls.pendingSE = control.sound
	switch action := control.button.item.Key; action {
	case "menu":
		s.openSystemMenu()
	case "settings":
		s.openSettings()
	case "backlog":
		s.openBacklog()
	case "quick-save":
		if err := s.saveSlotLocked(s.controls.quickSlot, "", true, nil); err != nil {
			return s.step, err
		}
	case "quick-load":
		return s.loadLocked(s.controls.quickSlot)
	case "saveFile", "loadFile":
		s.openSlots(action == "saveFile")
	case "film-skip":
		if s.engine.RequestFilmSkip() {
			return s.stepLocked(s.input), nil
		}
	case "hide":
		s.messageHidden = true
	case "skip":
		s.engine.SetSkipActive(!s.engine.SkipActive())
	case "auto":
		context := s.engine.Runtime()
		context.SetSystemParameter(nnnruntime.ParamAutoMode, int32(flag(context.GetSystemParameter(nnnruntime.ParamAutoMode) == 0)))
	default:
		s.requestHost(action)
	}
	return s.step, nil
}

type cursorSample struct {
	name  string
	src   render.Rect
	at    render.Point
	alpha int
}

func (s *Session) messageCursor() cursorSample {
	if s.step != core.StepAwaitInput || !s.engine.TextComplete() || s.messageHidden ||
		s.hostMenu || len(s.cursorSetup) == 0 {
		return cursorSample{}
	}
	d := s.engine.Text()
	fields := s.cursorSetup
	n := textlayout.Number
	kind := flag(s.engine.Runtime().GetSystemParameter(nnnruntime.ParamAutoMode) != 0)
	if d.IsLongMessage() {
		kind += 2
	}
	suffix := strconv.Itoa(kind + 1)
	fallback := func(name string, def int) int {
		return n(fields, name+suffix, n(fields, name+"1", def))
	}
	name := textlayout.CursorName(fields, kind, d.WindowType, int(s.engine.Runtime().CursorVariants()[0]))
	texture := s.skin(name, render.Rect{}, 0).texture
	if texture == nil {
		return cursorSample{}
	}
	w := textlayout.Clamp(fallback("sizeX", 32), 1, 512)
	h := textlayout.Clamp(fallback("sizeY", 32), 1, 512)
	x, y := n(fields, "printX"+suffix, 0), n(fields, "printY"+suffix, 0)
	if kind >= 2 {
		layout := textlayout.SelectTextLayout(s.message.long, d.FontType)
		body := s.prepareMessage(d).body.Text
		lines := strings.Count(body, "\n")
		metrics := messageMetrics{font: max(1, layout.Font), spacing: layout.Space}
		if n(fields, "fullFixX", 0) == 0 {
			x += textlayout.LineX(layout, lines, s.info.Width)
			for _, r := range body[strings.LastIndexByte(body, '\n')+1:] {
				x += metrics.Advance(r)
			}
		}
		if n(fields, "fullFixY", 0) == 0 {
			y += layout.Y + lines*layout.NextY
		}
	}
	startAlpha := textlayout.Clamp(fallback("percentStart", 100), 0, 100)
	endAlpha := textlayout.Clamp(fallback("percentEnd", 100), 0, 100)
	duration := uint64(textlayout.Clamp(fallback("percentLoop", 1), 1, 10000))
	if s.cursorMode != kind || s.cursorSequence != d.Sequence {
		s.cursorMode, s.cursorSequence, s.cursorSince = kind, d.Sequence, s.visualMS
	}
	frame := (s.visualMS - s.cursorSince) / uint64(s.engine.FrameMS())
	alphaFrame := frame % duration
	if fallback("percentReverse", 1) != 0 {
		alphaFrame = frame % (2 * duration)
		alphaFrame = min(alphaFrame, 2*duration-alphaFrame)
	}
	art := titleArt{kind: 1, count: textlayout.Clamp(fallback("animePattern", 1), 1, 256),
		speed: textlayout.Clamp(fallback("animeSpeed", 1), 1, 1000)}
	if fallback("animeReverse", 0) != 0 {
		art.kind = 3
	}
	return cursorSample{name: name, at: render.Point{X: x, Y: y},
		src:   spriteSource(texture, art, w, h, true, frame),
		alpha: startAlpha + (endAlpha-startAlpha)*int(alphaFrame)/int(duration)}
}
