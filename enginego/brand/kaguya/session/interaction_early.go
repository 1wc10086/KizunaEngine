package session

import (
	"fmt"
	"image"
	"strconv"
	"time"

	"kizuna/enginego/brand/kaguya/gfx"
)

// Program 19 is an in-scene command menu in these two editions. Its
// zero-based result goes in the ordinary choice variable. The script
// owns repeat counts, stat changes, failure thresholds and retries.
const earlyCommandProgram = 19

func (s *Session) earlyCommand() bool {
	return s.routePicker.program == earlyCommandProgram &&
		(s.edition == campusPicker || s.edition == lovePicker)
}

func (s *Session) commandButtons() []vrmButton {
	buttons := make([]vrmButton,0,11)
	switch s.edition {
	case campusPicker:
		for i,name := range [...]string{"話す","課題をする","見つめる","近づく"} {
			stem := "ADV画面_コマンド_"+name
			b := vrmStates("pick:"+strconv.Itoa(i),name,stem,"","_target","_click","",true)
			b.base = stem+".alp"
			buttons = append(buttons,b)
		}
	case lovePicker:
		if s.machine.Variables().Get(13) == 1 {
			for i, label := range []string{"儀式承諾する", "儀式断る"} {
				buttons = append(buttons, vrmStates("pick:"+strconv.Itoa(i), label,
					"儀式可否_"+label, "_on", "_target", "_click", "", true))
			}
			break
		}
		// Executable table 0x57af58 alternates top and bottom icons.
		for i,name := range [...]string{"会話","趣味","勉強","恋愛","食"} {
			buttons = append(buttons,camoHot("pick:"+strconv.Itoa(i),name,
				"ADV画面_コマンドボタン","_target_"+name,"_click_"+name,true))
		}
	}
	return buttons
}

func (s *Session) drawEarlyCommand(now time.Time) {
	s.drawScene(s.frame,now)
	v := s.machine.Variables()
	if s.edition == campusPicker {
		s.vrmSprite("ADV画面_コマンド_ベース.alp")
		s.drawCommandGauge(int(v.Get(commandGaugeVar(s.edition, s.res.fileName(s.fileID)))))
		return
	}
	if v.Get(13) == 0 {
		s.vrmSprite("ADV画面_コマンドボタン.alp")
		s.drawCommandGauge(int(v.Get(commandGaugeVar(s.edition, s.res.fileName(s.fileID)))))
	}
}

func (s *Session) drawCommandGauge(value int) {
	value = min(100,max(0,value))
	switch s.edition {
	case campusPicker:
		v := s.machine.Variables()
		x,y := int(v.Get(36)),int(v.Get(37))
		s.vrmAt("ときめきゲージ_ベースゲージ.alp",x,y)
		// AP-2 offsets are relative to the movable gauge, not the stage.
		name := fmt.Sprintf("ときめきゲージ_%02d.alp",min(98,value/2*2))
		if img := s.vrmImage(name); img != nil {
			s.vrmAt(name,x+img.OffsetX,y+img.OffsetY)
		}
	case lovePicker:
		s.vrmSprite("ADV画面_好感度ゲージ枠.alp")
		if img := s.vrmImage("ADV画面_好感度ゲージ.alp"); img != nil && value>0 {
			src := gfx.Surface{W:img.Width,H:img.Height,Pix:img.Pix}
			s.frame.BlendRect(&src,image.Rect(0,0,img.Width*value/100,img.Height),img.OffsetX,img.OffsetY)
		}
		camoDigits(value,"ADV画面_好感度数値","",94,97,13,s.vrmAt)
	}
}

// KOZUKURI starts on July 29. Its map loop increments the day directly,
// then compares it to 21. Carry only at the picker boundary so loading
// a normalized save does not advance the calendar a second time.
func (s *Session) normalizeFamilyDate() {
	if s.mapStyle != &familyMap || s.machine == nil {
		return
	}
	v := s.machine.Variables()
	if v.Get(24)==7 && v.Get(25)>31 {
		v.Set(24,8)
		v.Set(25,v.Get(25)-31)
	}
}
