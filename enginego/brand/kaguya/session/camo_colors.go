package session

import (
	"image"
	"strconv"

	"kizuna/enginego/brand/kaguya/format"
)

// The two text samples have a 34 px pitch. The window sample has a
// separate, taller group. The coordinates refer to the line, not the knob.
var camoColors = [...]struct {
	key, label string
	x, y, pitch int
}{
	{"text", "未読文字色", 163, 378, 34},
	{"read", "既読文字色", 163, 549, 34},
	{"window", "ウィンドウ背景色", 904, 301, 58},
}

func (s *Session) camoColorValues() [3]uint32 {
	return [3]uint32{s.vrmDialogue.color, s.vrmDialogue.readColor, s.camoSettings.PlateColor}
}

func (s *Session) initCamoColors(data []byte) {
	s.vrmDialogue = originalVRMDialogueStyle(s.params)
	s.camoSettings.PlateColor = camoColor(s.params.ColorSettings, "ウィンドウ背景色")
	if s.camoSettings.PlateColor == 0 {
		s.camoSettings.PlateColor = 0xff60464c
	}
	if rgb, ok := format.CamoColors(data); ok {
		s.vrmDialogue.color, s.vrmDialogue.readColor, s.camoSettings.PlateColor = rgb[0], rgb[1], rgb[2]
	}
	s.camoDialoguePlate, s.camoChoicePlate = nil, nil
}

func appendCamoColors(buttons []vrmButton) []vrmButton {
	for _, group := range camoColors {
		for i, channel := range "RGB" {
			y := group.y + group.pitch*i
			buttons = append(buttons, vrmButton{
				key: "color:"+group.key+":"+string(channel), label: group.label+" "+string(channel),
				enabled: true, rect: image.Rect(group.x-20, y-14, group.x+220, y+20),
			})
		}
	}
	return buttons
}

func (s *Session) drawCamoColors() {
	colors := s.camoColorValues()
	if s.desktopDialogs() {
		for j, group := range camoColors {
			for i := 0; i < 3; i++ {
				value := byte(colors[j] >> (16-8*i))
				s.settingsText(strconv.Itoa(int(value)), group.x+223, group.y+9+group.pitch*i, 16, desktopInk)
			}
		}
		for i, r := range [...]image.Rectangle{image.Rect(250, 342, 330, 358), image.Rect(250, 517, 330, 533)} {
			r = s.settingsRect(r)
			s.frame.FillRect(r.Min.X, r.Min.Y, r.Dx(), r.Dy(), colors[i])
		}
		s.drawOpacityPreview(s.settingsRect(image.Rect(889, 568, 1150, 591)), colors[2])
		return
	}
	for j, group := range camoColors {
		for i, channel := range "RGB" {
			x, y := group.x, group.y+group.pitch*i
			value := int(byte(colors[j] >> (16-8*i)))
			key := "color:"+group.key+":"+string(channel)
			s.vrmAt("setting_バー_線.alp", x, y)
			s.vrmAt(s.camoSliderMark(key), x-20+(value*200+127)/255, y-14)
			s.vrmText(strconv.Itoa(value), x+205, y+9, 16, 0xff632b43)
		}
	}
	s.frame.FillRect(250, 342, 80, 16, colors[0])
	s.frame.FillRect(250, 517, 80, 16, colors[1])
	s.drawOpacityPreview(image.Rect(889, 568, 1150, 591), colors[2])
}

func (s *Session) drawOpacityPreview(r image.Rectangle, color uint32) {
	// Preserve the checkerboard under the transparency preview. A direct
	// blend avoids allocating and uploading a second plate during a drag.
	opacity := 256 - s.vrmOpacity
	for y := r.Min.Y; y < min(r.Max.Y, s.frame.H); y++ {
		for x := r.Min.X; x < min(r.Max.X, s.frame.W); x++ {
			p := (y*s.frame.W+x)*4
			for c := 0; c < 3; c++ {
				src := int(byte(color >> (8*c)))
				dst := int(s.frame.Pix[p+c])
				s.frame.Pix[p+c] = byte(dst + ((src-dst)*opacity >> 8))
			}
		}
	}
}

func (s *Session) setCamoColor(key string, x int32) {
	x = s.settingsInputX(x)
	for j, group := range camoColors {
		for i, channel := range "RGB" {
			if key != "color:"+group.key+":"+string(channel) {
				continue
			}
			value := uint32((min(200, max(0, int(x)-group.x))*255+100)/200)
			shift := 16-8*i
			color := s.camoColorValues()[j] &^ (uint32(255)<<shift) | value<<shift
			switch j {
			case 0:
				s.vrmDialogue.color = color
			case 1:
				s.vrmDialogue.readColor = color
			case 2:
				s.camoSettings.PlateColor = color
				s.camoDialoguePlate, s.camoChoicePlate = nil, nil
			}
			s.invalidate()
			return
		}
	}
}
