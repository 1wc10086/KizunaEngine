package gamesys

import (
	"fmt"
	"image"
	"os"
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

func (s *Session) atlas(name string) ([]tile, error) {
	name = s.artName(name)
	raw, err := s.archives["parts"].Read(name)
	if os.IsNotExist(err) && strings.HasSuffix(name, ".ap3") {
		// 早期菜单把整幅底图存成 PRS，只有按钮才带 APS3 帧表。
		if alt := strings.TrimSuffix(name, ".ap3") + ".prs"; s.archives["parts"].Has(alt) {
			pixels, e := s.archives["parts"].Read(alt)
			if e != nil {
				return nil, e
			}
			img, e := format.DecodeGameSysPicture(pixels)
			if e != nil {
				return nil, e
			}
			return []tile{menuImage(img)}, nil
		}
	}
	if err != nil {
		return nil, err
	}
	frames, err := format.GameSysTiles(raw)
	if err != nil {
		return nil, err
	}
	img, err := format.DecodeGameSysPicture(raw)
	if err != nil {
		return nil, err
	}
	result := make([]tile, 0, len(frames))
	for _, frame := range frames {
		rect := image.Rect(frame.Left, frame.Top, frame.Left+frame.Width, frame.Top+frame.Height)
		if rect.Empty() || !rect.In(image.Rect(0, 0, img.Width, img.Height)) {
			return nil, fmt.Errorf("kaguya: sprite %s has a tile outside its atlas", name)
		}
		result = append(result, tile{image: img, rect: rect, x: frame.X, y: frame.Y, group: frame.Index, ticks: frame.Ticks})
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("kaguya: sprite %s has no drawable tiles", name)
	}
	return result, nil
}

func (s *Session) artworkSize() image.Point {
	size := s.title.rect.Size()
	// KA-065 trims the last transparent scanline of the title sprite.
	// Confirm the full viewport against the bottom-aligned dialogue plate.
	t := s.messagePlate
	if size == image.Pt(1024, 599) && t.x == 0 && t.rect.Dx() == size.X && t.y+t.rect.Dy() == 600 {
		size.Y = 600
	}
	return size
}

func (s *Session) loadArtwork() error {
	if s.archives["parts"].Has("title/title_bg_01.prs") {
		raw, err := s.archives["parts"].Read("title/title_bg_01.prs")
		if err != nil {
			return err
		}
		img, err := format.DecodeGameSysPicture(raw)
		if err != nil {
			return err
		}
		s.title = tile{image: img, rect: image.Rect(0, 0, img.Width, img.Height)}
	} else {
		title, err := s.atlas("title/title_bg_01.ap3")
		if err != nil {
			return err
		}
		s.title = title[0]
	}
	plate, err := s.atlas("adv/avg_mes_window.ap3")
	if err != nil {
		return err
	}
	s.messagePlate = plate[0]
	s.choicePlate, err = s.atlas("adv/avg_sel_window.ap3")
	if err != nil {
		return err
	}
	for _, button := range []menuButton{
		{key: "start", label: "はじめから"}, {key: "load", label: "つづきから"},
		{key: "visual", label: "CG鑑賞"}, {key: "scene", label: "シーン鑑賞"},
		{key: "sound", label: "音楽鑑賞"}, {key: "exit", label: "終了"},
	} {
		frames, err := s.atlas("title/title_"+button.key+".ap3")
		if button.key == "sound" && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		button.states = frames
		s.titleButtons = append(s.titleButtons, button)
	}
	for _, key := range []string{"save", "load", "qsave", "qload", "auto", "skip", "voice", "close", "back", "opacity"} {
		frames, err := s.atlas("adv/avg_button_"+key+".ap3")
		if (key == "opacity" || key == "save" || key == "load") && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		s.storyButtons = append(s.storyButtons, menuButton{key: key, states: frames})
	}
	frames, err := s.atlas("adv/sys_button.ap3")
	if err != nil {
		return err
	}
	system := menuButton{key: "system", label: "システム", states: frames}
	s.storyButtons = append(s.storyButtons, system)
	if s.archives["parts"].Has("title_sys_button.ap3") {
		system.states, err = s.atlas("title_sys_button.ap3")
		if err != nil {
			return err
		}
	}
	// MiniPai 和 Sperman 的鉴赏页复用了主菜单的四个槽位。
	// 分开存放两页，绘制、CAPI 枚举与触控共同读取当前页。
	parts := s.archives["parts"]
	if parts.Has("title/title_option.ap3") && parts.Has("title/title_back.ap3") && len(s.titleButtons) == 6 {
		option, err := s.atlas("title/title_option.ap3")
		if err != nil {
			return err
		}
		back, err := s.atlas("title/title_back.ap3")
		if err != nil {
			return err
		}
		all := s.titleButtons
		s.titleButtons = []menuButton{all[0], all[1], {key: "extras", label: "おまけ", states: option}, all[5]}
		s.extraButtons = []menuButton{all[2], all[3], all[4], {key: "back", label: "戻る", states: back}, system}
	}
	s.titleButtons = append(s.titleButtons, system)
	return s.loadMap()
}

// Tiles are cropped once per draw into the frame; offset is the position
// encoded by the APS3 record rather than the atlas coordinates.
func (s *Session) drawTile(t tile) {
	img := t.image
	if img == nil {
		return
	}
	src := gfx.Surface{W: img.Width, H: img.Height, Pix: img.Pix}
	s.frame.BlendRect(&src, t.rect, t.x, t.y)
}

func (s *Session) draw() {
	if s.menu.active() {
		s.drawMenu()
		return
	}
	s.drawStage()
}

func (s *Session) activeTitleButtons() []menuButton {
	if s.showExtras {
		return s.extraButtons
	}
	return s.titleButtons
}

func (s *Session) drawStage() {
	if s.step == core.StepAwaitTitle {
		s.frame.Clear(0xff000000)
		if s.choosingRoute {
			s.drawMap()
			return
		}
		s.drawTile(s.title)
		s.drawButtons(s.activeTitleButtons())
		return
	}
	s.drawScene()
	if s.trainHUD && s.routeMap.train != nil {
		for _, part := range s.routeMap.decor {
			s.drawTile(part)
		}
	}
	if s.showWindow && (s.step == core.StepAwaitInput || s.step == core.StepAwaitChoice) {
		s.drawMessagePlate()
		if s.text.Speaker != "" && s.namePlate.image != nil {
			s.drawTile(s.namePlate)
		}
		if s.lineRead {
			s.drawTile(s.readMark)
		}
	}
	if s.showWindow && s.step == core.StepAwaitInput {
		s.drawToolbar()
		if s.reveal.next.IsZero() && !s.opacityOpen {
			s.drawMessageCursor()
		}
	}
	if s.step == core.StepAwaitChoice {
		for i := range s.choices {
			r := s.choiceBounds(i)
			state := 0
			if s.buttonHover == "choice:"+strconv.Itoa(i) {
				state = 1
			}
			art := s.choicePlate[min(state, len(s.choicePlate)-1)]
			art.x, art.y = r.Min.X, r.Min.Y
			s.drawTile(art)
		}
	}
}

func (s *Session) drawButtons(buttons []menuButton) {
	for _, button := range buttons {
		i := 0
		if s.buttonHover == button.key {
			i = 1
			if s.buttonPress == button.key {
				i = 2
			}
		}
		s.drawTile(button.states[min(i, len(button.states)-1)])
	}
}

func (s *Session) TextRuns() []core.TextRun {
	if s.menu.active() {
		return s.menu.runs
	}
	if s.step == core.StepAwaitTitle {
		return nil
	}
	var runs []core.TextRun
	if s.showWindow && (s.step == core.StepAwaitInput || s.step == core.StepAwaitChoice) {
		runs = s.dialogueRuns()
	}
	if s.step == core.StepAwaitChoice {
		layout := s.messageLayout()
		for i, choice := range s.choices {
			at := s.choiceBounds(i).Min.Add(layout.choice)
			runs = append(runs, messageRun(choice.Name, at.X, at.Y, layout.choiceSize))
		}
	}
	return runs
}

func (s *Session) TitleMenu() []core.TitleMenuItem {
	if s.menu.active() {
		return s.menuItems()
	}
	var out []core.TitleMenuItem
	if s.step == core.StepAwaitTitle {
		if s.choosingRoute {
			return s.mapMenu()
		}
		for _, b := range s.activeTitleButtons() {
			state := b.states[0]
			out = append(out, core.TitleMenuItem{Key: b.key, Label: b.label, Enabled: true, X: int32(state.x), Y: int32(state.y), Width: uint32(state.rect.Dx()), Height: uint32(state.rect.Dy())})
		}
	} else if s.step == core.StepAwaitInput && s.showWindow {
		return s.toolbarItems()
	} else if s.step == core.StepAwaitChoice {
		for i, choice := range s.choices {
			r := s.choiceBounds(i)
			out = append(out, core.TitleMenuItem{Key: "choice:"+strconv.Itoa(i), Label: choice.Name, Enabled: true, X: int32(r.Min.X), Y: int32(r.Min.Y), Width: uint32(r.Dx()), Height: uint32(r.Dy())})
		}
	}
	return out
}

func (s *Session) SelectTitleItem(key string) (core.Step, error) {
	if s.menu.active() {
		return s.selectMenu(key)
	}
	if s.step == core.StepAwaitChoice {
		if value, ok := strings.CutPrefix(key, "choice:"); ok {
			i, err := strconv.ParseUint(value, 10, 32)
			if err == nil {
				return s.Choose(uint32(i))
			}
		}
	} else if s.step == core.StepAwaitTitle {
		if s.choosingRoute {
			return s.chooseRoute(key)
		}
		if len(s.extraButtons) != 0 {
			for _, b := range s.activeTitleButtons() {
				if b.key == key && (key == "extras" || key == "back") {
					s.showExtras, s.dirty = key == "extras", true
					s.buttonHover, s.buttonPress = "", ""
					return s.step, nil
				}
			}
		}
		switch key {
		case "start":
			return s.startStory()
		case "load", "system", "visual", "scene", "sound":
			return s.openMenu(key)
		case "exit":
			return s.confirmMenu("exit", "exit_verify", 0x68)
		}
	} else if s.step == core.StepAwaitInput {
		return s.activateTool(key)
	}
	return s.step, nil
}

func (s *Session) raiseRequest(request string) {
	s.request = request
	s.requestSerial++
	s.dirty = true
}

func (s *Session) setBackground(name string) error {
	if s.background.name != name {
		s.visual.backgroundX, s.visual.backgroundY = 0, 0
	}
	s.visual.pending = true
	if name == "" {
		s.background = picture{}
		return nil
	}
	if s.background.name == name {
		return nil
	}
	image, err := s.readPicture(name, "bg_", "cg_", "cgw")
	if err != nil {
		return err
	}
	s.background = picture{name: name, image: image}
	return nil
}

func (s *Session) setSprite(layer uint16, name string) error {
	return s.setActor(layer, s.visual.bases[layer].name, name)
}

func (s *Session) setForeground(name string) error {
	s.visual.pending = true
	if name != s.foreground.name {
		s.visual.foregroundX, s.visual.foregroundY = 0, 0
		s.visual.animation = eventAnimation{}
		if strings.HasSuffix(strings.ToLower(name), ".anm") {
			return s.setAnimation(name)
		}
	}
	if name == "" {
		s.foreground = picture{}
		return nil
	}
	if s.foreground.name == name {
		return nil
	}
	img, err := s.readPicture(name, "cg_", "cgw")
	if err == nil {
		s.foreground = picture{name: name, image: img}
	}
	return err
}

func (s *Session) readPicture(name string, sources ...string) (*format.Image, error) {
	for _, key := range sources {
		if archive := s.archives[key]; archive != nil {
			data, err := archive.Read(name+".prs")
			if err == nil {
				return format.DecodeGameSysPicture(data)
			}
			if !isMissing(err) {
				return nil, err
			}
		}
	}
	return nil, fmt.Errorf("kaguya: GAME_SYS image %q not found", name)
}
