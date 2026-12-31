package gamesys

import (
	"fmt"
	"image"

	"kizuna/enginego/core"
)

// Native controls carry their own coordinates for labels and tabs. Sliders
// and check marks are templates positioned by the executable per release.
type menuGauge struct {
	fill tile
	knob []tile
	max int
	reverse bool
}

func (s *Session) buildSettings() {
	if isLegacyBoard(s.progress.product) {
		s.buildLegacySettings()
		return
	}
	page := s.menu.kind
	s.menuButton("", "setting/con_"+page+"_bg")
	for _, key := range []string{"snd", "scr", "mes", "def", "back"} {
		if key == "def" && compactLayout(s.progress.product) != 0 {
			// Some discs retain an unused con_reset at the Back button's
			// coordinates. None of these menus has a default confirmation.
			continue
		}
		action := key
		if key == "back" {
			action = "close"
		}
		s.menuButton(action, "setting/con_tab_"+key).selected = page == key
	}
	if compactLayout(s.progress.product) != 0 {
		s.compactSettings(page)
		return
	}
	if _, ok := earlyVoices[s.progress.product]; ok && (s.progress.product != "KA-0111" || page == "snd") {
		switch page {
		case "snd":
			s.earlySoundSettings()
		case "mes":
			s.earlyMessageSettings()
		case "scr":
			s.earlyScreenSettings()
		}
		return
	}
	switch page {
	case "snd":
		s.buildSoundSettings()
	case "mes":
		s.buildMessageSettings()
	case "scr":
		// Order follows the button resources, not CEnvData's field order.
		for i, shortcut := range []int{3,2,1,5,0,4} {
			s.settingLabel(string(rune('a'+i)),0x54,shortcut,false)
		}
		for i, offset := range []int{0x58,0x68,0x5c,0x60,0x64,0x6c,0x38,0x2c,0x30,0x34} {
			s.settingLabel(string(rune('g'+i)),offset,-1,false)
		}
		s.settingLabel("q",0x364,1280,false)
		s.settingLabel("r",0x364,1024,false)
	}
}

func (s *Session) settingLabel(suffix string, offset, level int, invert bool) {
	m := &s.menu
	key := "option:"+suffix
	label := s.menuButton(key, "setting/con_"+m.kind+"_"+suffix)
	r := label.bounds
	label.offset, label.level = offset,level
	asset := "setting/con_chbox"
	on := s.env.enabled(offset) != invert
	if level >= 0 {
		asset = "setting/con_radiobutton"
		on = s.env.value(offset) == level
	}
	frames := s.menuArt(asset)
	x,y := r.Min.X-frames[0].rect.Dx()-9, r.Min.Y+(r.Dy()-frames[0].rect.Dy())/2
	// Extend the label's hit area to include the checkbox. Hover frames
	// from the atlas can extend outside these bounds without moving them.
	label.bounds = r.Union(image.Rect(x,y,x+frames[0].rect.Dx(),y+frames[0].rect.Dy()))
	index := 0
	if on {
		index = 1
	}
	index = min(index, len(frames)-1)
	m.add("", positioned(frames,x,y)[index:index+1])
}

func (s *Session) buildMessageSettings() {
	for i, offset := range []int{0x40,0x44,0x3c,0x48,0x28,0x88} {
		s.settingLabel(string(rune('a'+i)), offset, -1, false)
	}
	for i := range 6 {
		s.settingLabel(string(rune('g'+i)),0x4c+(i/3)*4,i%3,false)
	}
	if !s.classicControls() {
		s.settingLabel("m",0x358,-1,false)
	}
	for i, limit := range []int{100,5000,255} {
		x,y := 147,224+i*86
		if s.env.dorm {
			x,y = 122-8*i,244+i*89
		}
		s.addGauge("mes",x,y,0x1c+i*4,limit,i==2)
	}
}

func (s *Session) buildSoundSettings() {
	s.settingLabel("a",0x10,-1,false)
	suffix := "ab"
	if s.env.dorm || s.classicControls() {
		suffix = "b"
	}
	// The label says “do not cut off voice on advance”; the saved value
	// is msg_cut_voice, so the checkbox has the opposite polarity.
	s.settingLabel(suffix,0x350,-1,true)
	for i, mute := range []int{0x08,0x0c,0x14,0x18} {
		x, y, buttonX := 166,205+i*66,82
		if s.env.dorm {
			x, y = 334-i*9,200+i*54
			buttonX = x-72
		}
		s.addGauge("snd",x,y,0x74+4*i,100,false)
		s.addMute("snd",buttonX,y,mute)
	}
	count := 4
	if s.env.dorm {
		count = 2
	} else if s.progress.product == "KA-0125" || s.progress.product == "KA-0120" {
		count = 3
	}
	for i := range count {
		if s.env.dorm {
			x := 556+358*i
			s.addGauge("chara",x,425,0x22c+i*4,100,false)
			s.addMute("chara",x-6,534,0x9c+4*i)
			s.addMute("chara",x+128,534,0x164+4*i)
		} else {
			x,y := 681+(i%2)*374,326+(i/2)*224
			s.addGauge("chara",x,y,0x22c+i*4,100,false)
			s.addMute("chara",x+107,y-66,0x9c+4*i)
			s.addMute("chara",x+107,y-33,0x164+4*i)
		}
	}
}

func (s *Session) addMute(group string,x,y,offset int) {
	name := s.firstArt("setting/con_mutebutton", "setting/con_snd_mutebutton")
	if s.env.dorm {
		name = "setting/con_"+group+"_mutebutton"
	}
	frames := s.menuArt(name)
	c := s.menu.add(fmt.Sprintf("mute:%d",offset),positioned(frames,x,y-frames[0].rect.Dy()/2))
	c.offset = offset
	c.bounds = c.bounds.Inset(-4)
	if !s.env.enabled(offset) {
		c.normal = 1
	}
	c.hover = c.normal
}

func (s *Session) addGauge(group string,x,y,offset,limit int,reverse bool) {
	name := "setting/con_"+group
	volume := name+"_volume"
	if group == "message" || group == "window" {
		volume = "setting/con_mes_"+group
	} else if group == "charavolume" {
		volume = "setting/con_chara_charavolume"
	}
	frames := s.menuArt(volume)
	knobName := s.firstArt(name+"_slider","setting/con_slider")
	if group == "charavolume" && s.archives["parts"].Has("setting/con_slider_char.ap3") {
		knobName = "setting/con_slider_char"
	}
	knob := s.menuArt(knobName)
	y -= frames[0].rect.Dy()/2
	track := positioned(frames,x,y)
	fill := track[0]
	if s.archives["parts"].Has(volume+"_inside.ap3") {
		fill = s.menuArt(volume+"_inside")[0]
		fill.x, fill.y = x+2,y+2
	} else if len(track) > 1 {
		track[0], fill = track[1], track[0]
	}
	// TitleLayer reserves volume:* for coordinate input. A regular
	// button would replace the actual drag with a tap at the midpoint.
	c := s.menu.add(fmt.Sprintf("volume:%d", offset), track)
	c.offset = offset
	c.gauge = &menuGauge{fill:fill,knob:knob,max:limit,reverse:reverse}
	c.bounds = c.bounds.Inset(-7)
}

func (s *Session) drawGauge(c menuControl, hover bool) {
	g := c.gauge
	track, fill := c.frames[0],g.fill
	s.drawTile(track)
	value := s.settingPosition(c)
	if g.reverse {
		value = g.max-value
	}
	fill.rect.Max.X = fill.rect.Min.X+value*fill.rect.Dx()/g.max
	s.drawTile(fill)
	knob := g.knob[0]
	if hover && len(g.knob) > 1 {
		knob = g.knob[1]
	}
	knob.x = track.x+track.rect.Dx()*value/g.max-knob.rect.Dx()/2
	knob.y = track.y+(track.rect.Dy()-knob.rect.Dy())/2
	s.drawTile(knob)
}

func (s *Session) adjustGauge(c menuControl, x int) {
	track,g := c.frames[0], c.gauge
	width := max(1,track.rect.Dx())
	value := (max(0,min(width,x-track.x))*g.max+width/2)/width
	if g.reverse {
		value = g.max-value
	}
	if g.max == 4 {
		if c.offset == 0x20 {
			value *= 500
		} else {
			value = legacyDelay[value]
		}
	}
	if value == s.env.value(c.offset) {
		return
	}
	s.env.set(c.offset,value)
	if s.menu.kind == "snd" {
		s.refreshGains()
	}
	s.dirty = true
}

func (s *Session) previewSetting(offset int) {
	if voices, ok := earlyVoices[s.progress.product]; ok && offset >= 0x22c {
		if i := (offset-0x22c)/4; i < len(voices) && voices[i] != "" {
			s.playVoice(voices[i]+"0001")
		}
		return
	}
	switch offset {
	case 0x7c:
		s.playSound("wav","ガーン",1,0x11ff)
	case 0x80:
		s.playSound("wav","電車走行",1,0x11ff)
	case 0x22c,0x230,0x234,0x238:
		voices := []string{"rub0005","aqu0021","kag0001","dai0009"}
		if s.env.dorm {
			voices = []string{"tow0007","set0008"}
		} else if s.progress.product == "KA-0125" {
			voices = []string{"mok0001", "aki0001", "kok0001"}
		} else if s.progress.product == "KA-0120" {
			voices = []string{"sha0001", "rin0001", "kur0001"}
		} else if s.progress.product == "KA-0115" {
			voices = []string{"lux0001", "ame0001", "pur0001", "mil0001"}
		}
		if i := (offset-0x22c)/4; i < len(voices) {
			s.playVoice(voices[i])
		}
	}
}

func (s *Session) selectSetting(c menuControl) (core.Step,error) {
	switch c.key {
	case "snd","mes","scr":
		return s.openMenu(c.key)
	case "display":
		value := 1-s.env.value(0)
		s.env.set(0,value)
		if value == 1 {
			s.raiseRequest("fullscreen:on")
		} else {
			s.raiseRequest("fullscreen:off")
		}
		return s.refreshSettings()
	case "def":
		return s.confirmMenu("default", "def_verify", 0x64)
	}
	if c.offset < 0 || c.gauge != nil {
		return s.step,nil
	}
	if c.level >= 0 {
		s.env.set(c.offset,c.level)
		if c.offset == 0x364 {
			// Window size is a Windows host preference. The script canvas
			// and APS3 hit geometry remain 1280×720 at either display size.
			s.env.set(0x368,c.level*9/16)
		}
	} else {
		s.env.set(c.offset,1-s.env.value(c.offset))
	}
	s.refreshGains()
	return s.refreshSettings()
}

func (s *Session) resetSettings() (core.Step,error) {
	// Reset only the controls on this page. Leave user key mappings,
	// unknown flags, display names and settings on the other tabs intact.
	defaults := gameEnvironment{data:defaultEnvironment(s.env.dorm)}
	for _, c := range s.menu.controls {
		if c.offset >= 0 {
			s.env.set(c.offset,defaults.value(c.offset))
			if c.offset == 0x364 {
				s.env.set(0x368,defaults.value(0x368))
			}
		}
	}
	s.refreshGains()
	return s.refreshSettings()
}

func (s *Session) refreshSettings() (core.Step,error) {
	s.menu.controls = s.menu.controls[:0]
	s.menu.runs = s.menu.runs[:0]
	s.buildSettings()
	s.dirty = true
	return s.step,s.menu.err
}

// The earlier APS3 controls have separate fill sprites, a shorter message
// tab and the same locked thumbnail name in both gallery modes.
func (s *Session) classicControls() bool {
	switch s.progress.product {
	case "KA-0111", "KA-0115", "KA-0120", "KA-0125":
		return true
	}
	return false
}
