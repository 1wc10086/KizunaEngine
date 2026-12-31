package session

import (
	"image"

	"kizuna/enginego/brand/dxlib/resource"
	"kizuna/enginego/core"
	"kizuna/enginego/core/layers"
)

func (s *Session) openSettings() {
	// The settings plate is modal like the save/load screens: close whatever
	// system screen is up first, then show the sheet and hand it the step.
	if s.panel.kind != panelNone {
		s.closePanel()
	}
	s.setPanel(panelSettings)
	s.step = core.StepAwaitSelect
}

// Option indices are the hit-table slots the shipped _CONFIG record defines:
//
//	0..2    screen mode (windowed / fullscreen 16:9 / fullscreen 4:3)
//	3..4    message speed (instant / gradual)
//	5..6    graphics effects (on / off)
//	7..8    stop voice on click (stop / keep)
//	9..10   memory use (normal / low)
//	11..13  skip unread messages (3 states)
//	14..18  right-click assignment (menu / erase / skip / auto / panic)
//	19..22  BGM/voice/SE/loop-SE mute boxes (master is always on)
//	23..27  the five volume sliders
//	28      voice test  29  window opacity slider  32  auto-speed slider
//	33..37  SEH1..SEH5 effect-sound switches
//	38..44  C01..C07 heroine voice switches
//	45..56  ejaculation-choice presets (4 rows of 3)
//	57..59  OK / cancel / default pills
const (
	optionSEHFirst    = 33
	optionSEHLast     = 37
	optionVoiceFirst  = 38
	optionVoiceLast   = 44
	optionPresetFirst = 45
	optionPresetLast  = 56
	optionPillFirst   = 57
)

func (s *Session) settingsSelected(index int) bool {
	c := &s.settings
	switch {
	case index < 3:
		return index == int(c.displayMode)
	case index < 5:
		return (index == 4) == (c.textSpeed == 0)
	case index < 7:
		return (index == 5) == c.graphicsEffects
	case index < 9:
		return (index == 7) == c.stopVoiceOnClick
	case index < 11:
		return (index == 10) == c.lowMemory
	case index < 14:
		return index-11 == int(c.skipMode)
	case index < 19:
		return index-14 == int(c.rightClick)
	case index < 23:
		return s.mix.enabled[index-18]
	case index >= optionSEHFirst && index <= optionSEHLast:
		// The effect-sound switches start enabled; the checked art is the
		// enabled state, so the drawn state is the flag itself.
		return c.effectSound[index-optionSEHFirst]
	case index >= optionVoiceFirst && index <= optionVoiceLast:
		// The voice grid: an unchecked box means the character is muted, so
		// the *selected* state is the inverse of the mute bit.
		return !c.muteCharacter[index-optionVoiceFirst]
	case index >= optionPresetFirst && index <= optionPresetLast:
		// Four rows of three presets; column (index-45)%3 is the chosen variant
		// of row (index-45)/3.
		row, col := (index-optionPresetFirst)/3, (index-optionPresetFirst)%3
		return col == int(c.preset[row])
	}
	return false
}

func (s *Session) slider(index int) (byte, bool) {
	switch {
	case index >= 23 && index < 28:
		return s.mix.volume[index-23], true
	case index == 29:
		return s.settings.windowOpacity, true
	case index == 32:
		return s.settings.autoSpeed, true
	}
	return 0, false
}

func (s *Session) paintSettings(f *layers.Frame) {
	// SYS_CFG1 is the complete settings sheet; SYS_CFG2 is the same sheet
	// with every control's hover/selected overlay already composited in. The
	// native screen blits CFG1 and then copies only the *changed rectangles*
	// from CFG2 (the hovered button, the active radio, the selected preset).
	// Painting CFG2 over a rect instead of copying from it would put the
	// whole-sheet pixels there and smear the neighbouring controls, which is
	// why the hover art looked broken.
	if _, ok := s.pack.Stat(resource.Graphics, "SYS_CFG1"); ok {
		f.Scene.Background("SYS_CFG1")
	} else if _, ok := s.pack.Stat(resource.Graphics, "SYS_CFG2"); ok {
		f.Scene.Background("SYS_CFG2")
	} else {
		f.Scene.Background("")
		f.Add(layers.Rect(image.Rectangle{Max: s.cfg.Size}, 0xf01a1a1a))
	}
	f.Text = f.Text[:0]
	knob, _ := s.assetDimensions("SYS_CFG3")
	sheet, _ := s.assetDimensions("SYS_CFG2")
	for index, r := range s.cfg.Options {
		// The hover overlay is copied from the SYS_CFG2 sheet at the same
		// coordinates, so it needs the sheet to be decodable and rectangular;
		// a missing/broken sheet only disables the highlight, never the
		// control (the click handler still works off the same rects).
		if r.Empty() || sheet.X <= 0 || sheet.Y <= 0 {
			continue
		}
		if v, slider := s.slider(index); slider {
			x := r.Min.X + (r.Dx()-knob.X)*int(v)/255
			f.Add(layers.Sprite("SYS_CFG3", x, (r.Min.Y+r.Max.Y-knob.Y)/2))
			continue
		}
		if s.cursor.In(r) || s.settingsSelected(index) {
			// Copy the identical rect out of CFG2: same coordinates, same
			// size, so the source rect is {r.Min, r.Max}.
			f.Add(layers.Piece("SYS_CFG2", r, r.Min.X, r.Min.Y))
		}
	}
}

func (s *Session) clickSettings(at image.Point, drag bool) error {
	for index, r := range s.cfg.Options {
		if !at.In(r) {
			continue
		}
		if _, slider := s.slider(index); slider {
			knob, _ := s.assetDimensions("SYS_CFG3")
			x := at.X - r.Min.X - knob.X/2
			value := byte(max(0, min(255, x*255/max(1, r.Dx()-knob.X))))
			switch index {
			case 29:
				// 「ウィンドウ濃度」: 0 would erase the window, and the
				// original slider's lowest usable stop is 1 (the art ramp
				// needs at least a hint of alpha). The parsed config default
				// already keeps 255, so a full-left drag never blanks it.
				s.settings.windowOpacity = max(1, value)
			case 32:
				// 「オートクリック スピード」: saved as 0..255; 0 means
				// "instant" and is a valid stored value.
				s.settings.autoSpeed = value
			default:
				group := index - 23
				s.mix.setVolume(group, value, s.mix.enabled[group])
			}
			s.saveSettings()
			s.dirty()
			return nil
		}
		if drag {
			return nil
		}
		c := &s.settings
		switch {
		case index < 3:
			c.displayMode = byte(index)
			if index == 0 {
				s.request("fullscreen:off")
			} else {
				s.request("fullscreen:on")
			}
		case index < 5:
			c.textSpeed = defaultTextSpeed
			if index == 4 {
				c.textSpeed = 0
			}
		case index < 7:
			// 「演出優先」(5) enables the transition effects; 「高速」(6)
			// disables them (the original stores the inverted flag).
			c.graphicsEffects = index == 5
		case index < 9:
			// 「止める」(7) stops the voice on a click; 「止めない」(8) keeps
			// it playing.
			c.stopVoiceOnClick = index == 7
		case index < 11:
			// 「通常」(9) / 「節約する」(10): the second shrinks the texture
			// cache budget, which is the original memory setting.
			c.lowMemory = index == 10
			s.gfx.LowMemory(c.lowMemory)
		case index < 14:
			c.skipMode = byte(index - 11)
			c.skipUnread = c.skipMode == 2
		case index < 19:
			c.rightClick = byte(index - 14)
		case index < 23:
			group := index - 18
			s.mix.setVolume(group, s.mix.volume[group], !s.mix.enabled[group])
		case index == 28:
			if _, ok := s.pack.Stat(resource.Voice, "CV_TEST"); ok {
				return s.mix.play(resource.Voice, "CV_TEST", channelVoice, false, s.clock.now)
			}
		case index >= optionSEHFirst && index <= optionSEHLast:
			c.effectSound[index-optionSEHFirst] = !c.effectSound[index-optionSEHFirst]
		case index >= optionVoiceFirst && index <= optionVoiceLast:
			c.muteCharacter[index-optionVoiceFirst] = !c.muteCharacter[index-optionVoiceFirst]
		case index >= optionPresetFirst && index <= optionPresetLast:
			row, col := (index-optionPresetFirst)/3, (index-optionPresetFirst)%3
			c.preset[row] = byte(col)
		case index == optionPillFirst, index == optionPillFirst+1:
			// OK and キャンセル both leave the sheet. Every control already
			// persisted its value when clicked, and the native screen has no
			// undo buffer, so cancel persists too.
			s.saveSettings()
			s.closePanel()
			s.dirty()
			return nil
		case index == optionPillFirst+2:
			s.setDefaultSettings()
		}
		s.saveSettings()
		s.dirty()
		return nil
	}
	return nil
}

const defaultTextSpeed = 32

// The original saves raw 0–255 slider values and stores a separate mute bit
// for each sound category. A gain of zero is a valid saved setting.
const (
	optionDisplay    = 60
	optionInstant    = 61
	optionEffectsOff = 62
	optionVoiceKeep  = 63
	optionLowMemory  = 64
	optionSkipMode   = 65
	optionRightClick = 66
	optionOpacity    = 67
	optionAutoSpeed  = 69
	optionVoiceMute  = 70
	// optionEffectSound is the first of five 効果音 words (71..75), which both
	// shipped save00 records leave zeroed.
	optionEffectSound = 71
	optionPreset      = 86
	optionGain        = 90
	optionMute        = 95
)

func (s *Session) setDefaultSettings() {
	s.settings = settings{textSpeed: defaultTextSpeed, autoSpeed: 127, windowOpacity: s.cfg.DefaultOpacity,
		stopVoiceOnClick: true, graphicsEffects: true}
	// The five effect-sound switches default to ON, which is what the manual
	// documents ("デフォルトではON").
	for i := range s.settings.effectSound {
		s.settings.effectSound[i] = true
	}
	s.applyMixerOptions(s.cfg.DefaultVolumes, [4]bool{})
	if s.gfx != nil {
		s.gfx.LowMemory(false)
	}
}

func (s *Session) applyMixerOptions(volume [5]byte, muted [4]bool) {
	for i, gain := range volume {
		s.mix.setVolume(i, gain, i == 0 || !muted[i-1])
	}
}

func (s *Session) applyOptions(options *[100]uint32) {
	c := &s.settings
	c.displayMode = byte(min(2, options[optionDisplay]))
	if options[optionInstant] != 0 {
		c.textSpeed = 0
	}
	c.graphicsEffects = options[optionEffectsOff] == 0
	c.stopVoiceOnClick = options[optionVoiceKeep] == 0
	c.lowMemory = options[optionLowMemory] != 0
	c.skipMode = byte(min(2, options[optionSkipMode]))
	c.skipUnread = c.skipMode == 2
	c.rightClick = byte(min(4, options[optionRightClick]))
	// A zero opacity in the saved option block means "never set": the
	// original save00 ships with every option zeroed, and the window art
	// must keep its own ramp until the player actually moves the slider.
	// (The settings screen's own default writes a non-zero value.)
	if value := options[optionOpacity]; value > 0 && value <= 255 {
		c.windowOpacity = byte(value)
	}
	if value := options[optionAutoSpeed]; value <= 255 {
		c.autoSpeed = byte(value)
	}
	for i := range c.muteCharacter {
		c.muteCharacter[i] = options[optionVoiceMute+i] != 0
	}
	// Effect sounds are stored as "muted" words; the shipped save00 leaves
	// them zeroed, i.e. all five effects enabled.
	for i := range c.effectSound {
		c.effectSound[i] = options[optionEffectSound+i] == 0
	}
	for i := range c.preset {
		c.preset[i] = byte(min(3, options[optionPreset+i]))
	}
	volume := s.mix.volume
	var muted [4]bool
	for i := range volume {
		if value := options[optionGain+i]; value <= 255 {
			volume[i] = byte(value)
		}
	}
	for i := range muted {
		muted[i] = options[optionMute+i] != 0
	}
	s.applyMixerOptions(volume, muted)
	if s.gfx != nil {
		s.gfx.LowMemory(c.lowMemory)
	}
}

func (s *Session) storeOptions(options *[100]uint32) {
	c := &s.settings
	options[optionDisplay] = uint32(c.displayMode)
	options[optionInstant] = uint32(boolInt(c.textSpeed == 0))
	options[optionEffectsOff] = uint32(boolInt(!c.graphicsEffects))
	options[optionVoiceKeep] = uint32(boolInt(!c.stopVoiceOnClick))
	options[optionLowMemory] = uint32(boolInt(c.lowMemory))
	options[optionSkipMode] = uint32(c.skipMode)
	options[optionRightClick] = uint32(c.rightClick)
	options[optionOpacity] = uint32(c.windowOpacity)
	options[optionAutoSpeed] = uint32(c.autoSpeed)
	for i, muted := range c.muteCharacter {
		options[optionVoiceMute+i] = uint32(boolInt(muted))
	}
	for i, enabled := range c.effectSound {
		options[optionEffectSound+i] = uint32(boolInt(!enabled))
	}
	for i, preset := range c.preset {
		options[optionPreset+i] = uint32(preset)
	}
	for i, gain := range s.mix.volume {
		options[optionGain+i] = uint32(gain)
	}
	for i := 1; i < len(s.mix.enabled); i++ {
		options[optionMute+i-1] = uint32(boolInt(!s.mix.enabled[i]))
	}
}
