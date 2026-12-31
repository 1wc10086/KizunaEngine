package session

import (
	"image"
	"os"
	"path/filepath"
	"strconv"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
)

// These titles share the same controls, but their character list ends in
// an unnamed portrait ("その他") after either three or four named voices.
func (s *Session) linkControls() bool {
	return s.edition == sistersPicker || s.edition == friendPicker || s.edition == bunnyPicker
}

func (s *Session) linkSpeakers() []string {
	cast := s.galleryCast()
	if s.edition == sistersPicker {
		return cast[:4]
	}
	return cast[:]
}

func linkSpeedAt(x int32) int {
	return min(3, max(0, (int(x)-993+25)/50))
}

func (s *Session) linkSpeedIndex() int {
	for i, interval := range linkIntervals {
		if interval == s.vrmTextInterval {
			return i
		}
	}
	return 1
}

func (s *Session) saveLINKDisplay() error {
	path := filepath.Join(s.root, "Save", "env.ini")
	data, err := readSlotBytes(path, 1<<20)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if format.EarlyEnvironment(data) {
		if !format.SetCamoDisplay(data, s.linkSpeedIndex()+1, 256-s.vrmOpacity) {
			return nil
		}
	} else if !format.SetLINKDisplay(data, s.linkSpeedIndex()+1, 256-s.vrmOpacity) {
		return nil
	}
	return writeSaveAtomically(path, data)
}

func (s *Session) drawLINKDisplay() {
	name := "システム画面1サンプルメッセージウィンドウ.alp"
	if s.advanced.eventPreview {
		name = "システム画面1サンプルメッセージウィンドウ2.alp"
	}
	if img := s.vrmImage(name); img != nil {
		src := gfx.Surface{W: img.Width, H: img.Height, Pix: img.Pix}
		s.frame.Blend(&src, img.OffsetX, img.OffsetY, *s.messageAlpha())
	}
	s.settingsTrack("text-wait").draw(s, s.sliderPosition("text-wait", s.advanced.wait), 4)
	speed := 3 - s.linkSpeedIndex()
	if s.vrmPressed == "text-speed" {
		speed = s.vrmVolumeDrag
	}
	s.settingsTrack("text-speed").draw(s, speed, 3)
	s.settingsTrack("opacity-level").draw(s, 256-*s.messageAlpha(), 256)
}

func (s *Session) linkVoiceRange() (first, end int) {
	count := len(s.audio.island.speakers)
	if s.vrmSoundPage == 1 && count > 4 {
		return 4, count
	}
	return 0, min(4, count)
}

// The artwork contains the static tracks. Build the pointer regions and
// moving markers from the same row coordinates, including the last page.
func (s *Session) linkSoundRows(visit func(key, label string, y int, voice bool)) {
	for i, bus := range summerBuses[:summerVoiceBase] {
		visit(bus.key, bus.label, 363+44*i, false)
	}
	first, end := s.linkVoiceRange()
	for i := first; i < end; i++ {
		visit("vo"+strconv.Itoa(i), s.audio.island.speakers[i], 233+94*(i-first), true)
	}
}

func (s *Session) linkSoundButtons(buttons []vrmButton) []vrmButton {
	s.linkSoundRows(func(key, label string, y int, voice bool) {
		x, width, mx, my := 278, 126, 490, y-16
		if voice {
			x, width, mx, my = 1062, 130, 1190, y-47
		}
		if i := summerChannel(key); i >= 0 && len(s.audio.island.samples[i]) != 0 {
			preview := vrmStates("sample:"+key, label+" 試聴", "音声再生", "", "ターゲット", "クリック", "", true)
			preview.drawAt, preview.rect = true, image.Rect(mx-50, my, mx-10, my+32)
			if s.advanced.sample == key && s.advanced.loop {
				preview.base = "音声再生オン.alp"
			}
			buttons = append(buttons, preview)
		}
		mute := vrmButton{key: "mute:"+key, label: label, enabled: true, drawAt: true,
			rect: image.Rect(mx, my, mx+40, my+32), base: "サウンド画面ミュートオフ.alp",
			target: "サウンド画面ミュートターゲット.alp", click: "サウンド画面ミュートクリック.alp"}
		if s.originalVolume(key) == 0 {
			mute.base = "サウンド画面ミュートオン.alp"
		}
		buttons = append(buttons, mute, vrmButton{key: "volume:"+key, label: label, enabled: true,
			rect: image.Rect(x-5, y-14, x+width+6, y+15)})
	})
	if len(s.audio.island.speakers) > 4 {
		direction := "後へ"
		if s.vrmSoundPage == 1 {
			direction = "前へ"
		}
		buttons = append(buttons, vrmStates("sound-page", direction, "サウンド画面キャラ音声_ページ送り"+direction,
			"_off", "_target", "_click", "", true))
	}
	return buttons
}

func (s *Session) drawLINKSound() {
	first, end := s.linkVoiceRange()
	for i := first; i < end; i++ {
		name := "キャラ音声" + strconv.Itoa(i+1)
		if i == len(s.audio.island.speakers)-1 {
			name = "その他"
		}
		s.vrmAt("サウンド画面"+name+".alp", 911, 180+94*(i-first))
	}
	s.vrmSprite("サウンド画面キャラ音声_ページ送り"+strconv.Itoa(s.vrmSoundPage+1)+".alp")
	s.linkSoundRows(func(key, label string, y int, voice bool) {
		x, width := 278, 126
		if voice {
			x, width = 1062, 130
		}
		value := s.originalVolume(key)
		if s.vrmPressed == "volume:"+key {
			value = s.vrmVolumeDrag
		}
		s.vrmAt("共通カーソルオン.alp", x+width*value/100-6, y-9)
	})
}
