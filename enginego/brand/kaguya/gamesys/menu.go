package gamesys

import (
	"fmt"
	"image"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

// Opening a native view suspends the current wait. The VM must still report
// the original wait when serializing an ordinary save from the modal panel.
type gameMenu struct {
	desktop bool
	kind string
	log historyView
	controls []menuControl
	thumbnails []thumbnailJob
	runs []core.TextRun
	art map[string][]tile
	err error
	underlay *gfx.Surface
	page, group int
	replaying bool
	replayGroup, replayPage int
	cg []string
	variant int
	track, originalBGM string
	prompt string
	confirmOffset int
	cancel *gameMenu
}

type menuControl struct {
	key string
	bounds image.Rectangle
	frames []tile
	disabled, selected bool
	normal, hover int
	offset, level int
	gauge *menuGauge
}

func (m *gameMenu) active() bool { return m.kind != "" }

func (s *Session) resetMenu() {
	s.menu = gameMenu{}
	s.buttonPress, s.buttonHover, s.dirty = "", "", true
}

func (s *Session) dismissMenu() {
	m := s.menu
	if m.active() && !s.reveal.next.IsZero() {
		s.reveal.next = time.Now().Add(s.reveal.interval)
	}
	s.resetMenu()
	s.menu.replaying, s.menu.replayGroup, s.menu.replayPage = m.replaying, m.replayGroup, m.replayPage
}

func (s *Session) openMenu(kind string) (core.Step, error) {
	if kind == "save" && !s.menuCanSave() {
		return s.step, nil
	}
	if s.repeating {
		s.finishVoice()
	}
	prev := s.menu
	s.dismissMenu()
	m := &s.menu
	m.kind = kind
	m.art = make(map[string][]tile)
	if kind == "save" || kind == "load" {
		if prev.kind == "save" || prev.kind == "load" {
			m.page = prev.page
		}
	}
	if kind == "scene" || kind == "visual" {
		m.group = prev.group
	}
	switch kind {
	case "history":
		s.openHistory()
	case "system":
		s.drawStage()
		m.underlay = s.frame.Clone()
		s.buildSystem()
	case "snd", "scr", "mes":
		if isLegacyBoard(s.progress.product) && s.progress.product != "old-mini" {
			if prev.underlay != nil {
				m.underlay = prev.underlay
			} else {
				s.drawStage()
				m.underlay = s.frame.Clone()
			}
		}
		s.buildSettings()
	case "visual", "scene":
		s.buildGallery()
	case "sound":
		m.originalBGM = s.bgm
		s.buildMusic()
	case "save", "load":
		s.buildSlots()
	default:
		m.err = fmt.Errorf("kaguya: unknown menu %q", kind)
	}
	if err := m.err; err != nil {
		s.menu = prev
		return s.step, err
	}
	return s.step, nil
}

// A view owns only the current page's decoded atlases. A drag or pointer
// hover never decodes images or touches the game's archive directory.
func (s *Session) menuArt(name string) []tile {
	m := &s.menu
	if frames, ok := m.art[name]; ok {
		return frames
	}
	frames, err := s.atlas(name+".ap3")
	if err != nil {
		if m.err == nil {
			m.err = fmt.Errorf("kaguya: menu %s.ap3: %w", name, err)
		}
		frames = []tile{{}}
	}
	m.art[name] = frames
	return frames
}

func positioned(frames []tile, x, y int) []tile {
	out := append([]tile(nil), frames...)
	for i := range out {
		out[i].x, out[i].y = x, y
	}
	return out
}

func menuImage(img *format.Image) tile {
	return tile{image: img, x: img.OffsetX, y: img.OffsetY, rect: image.Rect(0, 0, img.Width, img.Height)}
}

func (m *gameMenu) add(key string, frames []tile) *menuControl {
	f := frames[0]
	c := menuControl{
		key: key, frames: frames, hover: 1, offset: -1, level: -1,
		bounds: image.Rect(f.x, f.y, f.x+f.rect.Dx(), f.y+f.rect.Dy()),
	}
	m.controls = append(m.controls, c)
	return &m.controls[len(m.controls)-1]
}

// Some boards share controls between modes while others ship a
// separate atlas for each. Resolve against the directory before decoding.
func (s *Session) firstArt(names ...string) string {
	for _, name := range names {
		if s.archives["parts"].Has(s.artName(name+".ap3")) || s.archives["parts"].Has(name+".prs") {
			return name
		}
	}
	return names[0]
}

func (s *Session) menuButton(key, name string) *menuControl {
	return s.menu.add(key, s.menuArt(name))
}

func (m *gameMenu) text(value string, x,y,width,size int, color uint32) {
	m.runs = append(m.runs, core.TextRun{
		Text: value, X: int32(x), Y: int32(y), Width: int32(width), Size: int32(size),
		Color: color, Outline: 0x99000000,
	})
}

func (s *Session) drawMenu() {
	m := &s.menu
	if m.underlay != nil {
		copy(s.frame.Pix, m.underlay.Pix)
	} else {
		s.frame.Clear(0xff000000)
	}
	if m.desktop {
		s.drawLegacySettings()
		return
	}
	for _, c := range m.controls {
		hover := !c.disabled && c.key != "" && s.buttonHover == c.key
		if c.gauge != nil {
			s.drawGauge(c, hover)
			continue
		}
		index := c.normal
		if c.selected {
			index = len(c.frames)-1
		} else if hover {
			index = c.hover
			if s.buttonPress == c.key && len(c.frames) == 3 {
				index = 2
			}
		}
		s.drawTile(c.frames[min(index, len(c.frames)-1)])
	}
}

func (s *Session) menuItems() []core.TitleMenuItem {
	items := make([]core.TitleMenuItem, 0, len(s.menu.controls))
	for _, c := range s.menu.controls {
		if c.key == "" {
			continue
		}
		r := c.bounds
		items = append(items, core.TitleMenuItem{
			Key: c.key, Enabled: !c.disabled, X: int32(r.Min.X), Y: int32(r.Min.Y),
			Width: uint32(r.Dx()), Height: uint32(r.Dy()),
		})
	}
	// Flutter tests a Stack from last to first. Preserve the native
	// first-hit rule where the picture close button overlaps "next".
	slices.Reverse(items)
	return items
}

func (s *Session) menuPointer(op uint32, x,y int32) (core.Step, error) {
	if s.menu.kind == "history" {
		return s.historyPointer(op, image.Pt(int(x), int(y)))
	}
	if op == 7 {
		s.buttonPress, s.buttonHover, s.dirty = "", "", true
		return s.step,nil
	}
	key := ""
	pt := image.Pt(int(x), int(y))
	for _, c := range s.menu.controls {
		if c.key == "" || c.disabled {
			continue
		}
		if c.gauge != nil && s.buttonPress == c.key && op != 1 {
			key = c.key
			break
		}
		if pt.In(c.bounds) {
			key = c.key
			break
		}
	}
	if s.buttonHover != key {
		s.buttonHover, s.dirty = key, true
	}
	if op == 1 {
		s.buttonPress, s.dirty = key, true
	}
	if key != "" && (s.buttonPress == key || op == 3) {
		for _, c := range s.menu.controls {
			if c.key == key && c.gauge != nil {
				s.adjustGauge(c, int(x))
				if op == 2 || op == 3 {
					s.buttonPress = ""
					s.previewSetting(c.offset)
				}
				return s.step, nil
			}
		}
	}
	if op == 2 || op == 3 {
		pressed := s.buttonPress
		s.buttonPress, s.dirty = "", true
		if op == 2 && pressed != key {
			return s.step, nil
		}
		if key != "" {
			return s.selectMenu(key)
		}
		if s.menu.kind == "system" {
			return s.menuBack()
		}
	}
	return s.step, nil
}

func (s *Session) menuCanSave() bool {
	return !s.menu.replaying && (s.choosingRoute || s.step == core.StepAwaitInput || s.step == core.StepAwaitChoice)
}

func (s *Session) buildSystem() {
	if s.archives["parts"].Has(s.artName("system/sys_bg.ap3")) {
		s.menuButton("", "system/sys_bg")
	}
	for _, key := range []string{"save","load","backchoice","title","full","setup","help","exit"} {
		if key == "title" && s.menu.replaying {
			key = "back"
		}
		if key == "full" && s.env.enabled(0) {
			key = "win"
		}
		name := "system/sys_btn_"+key
		if isLegacyBoard(s.progress.product) {
			short := map[string]string{"backchoice":"select", "exit":"end", "setup":"config", "win":"window"}[key]
			if short == "" {
				short = key
			}
			name = s.firstArt(name,"system/sys_btn_"+short,"system/sys_"+short)
			if key == "backchoice" && !s.archives["parts"].Has(s.artName(name+".ap3")) {
				continue
			}
		}
		c := s.menuButton(key, name)
		switch key {
		case "save":
			c.disabled = !s.menuCanSave()
		case "title":
			c.disabled = s.step == core.StepAwaitTitle && !s.choosingRoute
		case "backchoice":
			_, err := os.Stat(s.slotPath(selectionSlot))
			c.disabled = err != nil || s.menu.replaying
		case "help":
			// The Windows help command refers to an external manual.
			c.disabled = true
		}
	}
	if s.env.dorm {
		s.menuButton("", "system/sys_frame")
	}
}

func (s *Session) menuBack() (core.Step, error) {
	m := &s.menu
	switch m.kind {
	case "":
		if m.replaying {
			return s.confirmMenu("back", "backscene_verify", 0x60)
		}
		return s.openMenu("system")
	case "confirm":
		*m = *m.cancel
		s.dirty = true
		s.buttonHover, s.buttonPress = "", ""
		return s.step,nil
	case "history":
		s.finishVoice()
	case "picture":
		m.kind, m.cg = "visual", nil
		return s.rebuildGallery()
	case "sound":
		if err := s.startBGM(m.originalBGM); err != nil {
			return s.step,err
		}
	case "snd","mes","scr":
		if err := s.saveEnvironment(); err != nil {
			return s.step,err
		}
	}
	s.dismissMenu()
	return s.step,nil
}

func (s *Session) selectMenu(key string) (core.Step, error) {
	m := &s.menu
	for _, c := range m.controls {
		if c.key != key || c.disabled || key == "" {
			continue
		}
		s.buttonPress, s.buttonHover, s.dirty = "", "", true
		if key == "close" {
			return s.menuBack()
		}
		switch m.kind {
		case "history":
			return s.historyAction(key)
		case "confirm":
			if key == "accept" {
				action := m.prompt
				*m = *m.cancel
				return s.performMenuAction(action)
			}
			if key == "suppress" {
				s.env.set(m.confirmOffset, 1-s.env.value(m.confirmOffset))
				for i := range m.controls {
					if m.controls[i].key == "suppress" {
						m.controls[i].selected = !s.env.enabled(m.confirmOffset)
					}
				}
			}
		case "system":
			switch key {
			case "save","load":
				return s.openMenu(key)
			case "setup":
				return s.openMenu("snd")
			case "title":
				return s.confirmMenu(key, "title_verify", 0x5c)
			case "back":
				return s.confirmMenu(key, "backscene_verify", 0x60)
			case "backchoice":
				return s.confirmMenu(key, "backchoice_verify", 0x6c)
			case "exit":
				return s.confirmMenu(key, "exit_verify", 0x68)
			case "full","win":
				s.dismissMenu()
				if key == "full" {
					s.env.set(0,1)
					s.raiseRequest("fullscreen:on")
				} else {
					s.env.set(0,0)
					s.raiseRequest("fullscreen:off")
				}
				return s.step,s.saveEnvironment()
			}
		case "save","load":
			return s.selectSlot(key)
		case "visual","scene","picture","sound":
			return s.selectGallery(key)
		case "snd","mes","scr":
			return s.selectSetting(c)
		}
		break
	}
	return s.step,nil
}

func (s *Session) confirmMenu(action, asset string, offset int) (core.Step, error) {
	if !s.env.enabled(offset) {
		return s.performMenuAction(action)
	}
	prev := s.menu
	s.draw()
	s.menu = gameMenu{
		kind: "confirm", art: make(map[string][]tile), underlay: s.frame.Clone(),
		cancel: &prev, prompt: action, confirmOffset: offset, replaying: prev.replaying,
	}
	s.buttonHover, s.buttonPress, s.dirty = "", "", true
	s.menuButton("", "dlg/"+asset)
	s.menuButton("accept", "dlg/verify_yes")
	s.menuButton("close", "dlg/verify_no")
	label := s.menuButton("", "dlg/verify_a").bounds
	box := s.menuArt("dlg/verify_chbox")
	c := s.menu.add("suppress", positioned(box, label.Min.X-box[0].rect.Dx()-6, label.Min.Y+(label.Dy()-box[0].rect.Dy())/2))
	c.bounds = c.bounds.Union(label)
	if err := s.menu.err; err != nil {
		s.menu = prev
		return s.step, err
	}
	return s.step,nil
}

func (s *Session) performMenuAction(action string) (core.Step, error) {
	switch action {
	case "exit":
		s.dismissMenu()
		s.raiseRequest(exitRequested)
	case "back":
		err := s.finishReplay()
		return s.step,err
	case "title":
		return s.Start(0)
	case "default":
		return s.resetSettings()
	case "backchoice":
		return s.loadFromMenu(selectionSlot)
	default:
		if value, ok := strings.CutPrefix(action,"write:"); ok {
			index, err := strconv.ParseUint(value,10,32)
			if err == nil && index < 150 {
				return s.saveFromMenu(uint32(index))
			}
		}
	}
	return s.step,nil
}
