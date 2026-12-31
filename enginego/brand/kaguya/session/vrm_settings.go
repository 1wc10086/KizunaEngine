package session

import (
	"fmt"
	"image"
	"strconv"

	"kizuna/enginego/core"
)

var settingTabs = [...]string{"SYSTEM", "SYSTEM2", "SYSTEM3", "サウンド"}

type vrmVolume struct {
	key   string
	label string
	y     int
}

var originalVolumes = [...]vrmVolume{
	{"bgm", "ＢＧＭ", 219},
	{"voice", "音声", 263},
	{"effects", "ＳＥ", 307},
}

func (s *Session) originalSettingsButtons() []vrmButton {
	if s.shortPage()!=nil { return s.shortSettings(false) }
	var buttons []vrmButton
	for i, tab := range settingTabs {
		button := vrmButton{
			key: fmt.Sprintf("tab:%d", i), label: tab, enabled: true,
			base: "システム画面オフ" + tab + ".alp", target: "システム画面ターゲット" + tab + ".alp",
			click: "システム画面クリック" + tab + ".alp",
		}
		if s.vrmSettingsTab == i {
			button.base = button.target
		}
		buttons = append(buttons, button)
	}
	buttons = append(buttons,
		vrmButton{key: "back", label: "設定完了", base: "システム画面ターゲットキャンセル.alp", click: "システム画面クリックキャンセル.alp", enabled: true},
		vrmButton{key: "quit", label: "ゲーム終了", base: "システム画面ターゲットゲーム終了.alp", click: "システム画面クリックゲーム終了.alp", enabled: true},
		vrmButton{key: "reset-settings", label: "初期設定に戻す", base: "システム画面ターゲット初期設定に戻す.alp", click: "システム画面クリック初期設定に戻す.alp", enabled: true},
	)
	switch s.vrmSettingsTab {
	case 0:
		if s.linkPreferences() {
			buttons = append(buttons,
				vrmButton{key: "text-speed", label: "テキストの速度", enabled: true, rect: s.settingsTrack("text-speed").bounds()},
				vrmButton{key: "opacity-level", label: "テキストウィンドウの透明度", enabled: true, rect: s.settingsTrack("opacity-level").bounds()})
		}
	case 1:
		for _, item := range []struct{ key, label string }{
			{"save", "セーブ画面"}, {"load", "ロード画面"},
			{"auto", "メッセージオート"}, {"skip", "メッセージスキップ"},
			{"dialogue-hide", "メッセージウィンドウの消去"},
		} {
			button := vrmButton{key: "right-click:" + item.key, label: item.label, enabled: true,
				base: "システム画面2オフ" + item.label + ".alp",
				target: "システム画面2ターゲット" + item.label + ".alp",
				click: "システム画面2クリック" + item.label + ".alp"}
			if s.vrmRightClick == item.key {
				button.base = button.target
				if s.smallLINK() {
					button.base = "システム画面2オン" + item.label + ".alp"
				}
			}
			buttons = append(buttons, button)
		}
		buttons = append(buttons, vrmButton{key: "windowed", label: "ウィンドウ", enabled: true,
			base: "システム画面2オフウィンドウ.alp", target: "システム画面2ターゲットウィンドウ.alp", click: "システム画面2クリックウィンドウ.alp"},
			vrmButton{key: "fullscreen", label: "フルスクリーン", enabled: true,
				base: "システム画面2オフフルスクリーン.alp", target: "システム画面2ターゲットフルスクリーン.alp", click: "システム画面2クリックフルスクリーン.alp"})
	case 2:
		buttons = append(buttons, vrmButton{key: "name-change", label: "名前を変更する", base: "システム画面3オン名前を変更する.alp",
			target: "システム画面3ターゲット名前を変更する.alp", click: "システム画面3クリック名前を変更する.alp", enabled: true})
	case 3:
		for i, control := range originalVolumes {
			key := control.key
			m := vrmButton{key: "mute:" + key, label: control.label, base: "サウンド画面ミュートオフ.alp",
				target: "サウンド画面ミュートターゲット.alp", click: "サウンド画面ミュートクリック.alp", enabled: true,
				rect: image.Rect(491, control.y-16, 531, control.y+16), drawAt: true}
			if s.smallLINK() {
				y := 121 + i*41
				m.rect = image.Rect(287, y, 339, y+19)
				m.base, m.target, m.click = "ミュートオフ小.alp", "ミュートターゲット小.alp", "ミュートクリック小.alp"
				if s.originalVolume(key) == 0 {
					m.base = "ミュートオン小.alp"
				}
			} else if s.originalVolume(key) == 0 {
				m.base = "サウンド画面ミュートオン.alp"
			}
			buttons = append(buttons, m, vrmButton{
				key: "volume:" + key, label: control.label, enabled: true,
				rect: s.volumeTrack(i, control.y).bounds(),
			})
		}
		if s.linkControls() {
			buttons = s.linkSoundButtons(buttons)
		}
	}
	if s.smallLINK() {
		return s.smallSettingsButtons(buttons)
	}
	if s.linkPreferences() {
		return s.advancedButtons(buttons)
	}
	return buttons
}

func (s *Session) originalVolume(key string) int {
	if i := summerChannel(key); s.audio.island != nil && i >= 0 {
		return s.audio.island.levels[i]
	}
	switch key {
	case "bgm":
		return s.audio.mixer.BGM
	case "voice":
		return s.audio.mixer.Voice
	case "effects":
		return s.audio.mixer.Effects
	}
	return 0
}

func (s *Session) writeOriginalVolume(key string, v int) error {
	s.stopSample()
	mix := s.audio.mixer
	v = min(max(v, 0), 100)
	if i := summerChannel(key); s.audio.island != nil && i >= 0 {
		return s.writeSummerLevel(i, v)
	}
	switch key {
	case "bgm":
		mix.BGM = v
	case "voice":
		mix.Voice = v
	case "effects":
		mix.Effects = v
	}
	return s.setMixer(mix)
}

func (s *Session) drawOriginalSettings() {
	if s.shortPage()!=nil { s.shortSettings(true); return }
	s.vrmSprite("システム画面.alp")
	switch s.vrmSettingsTab {
	case 0:
		s.vrmSprite("システム画面1.alp")
		if s.linkPreferences() {
			s.drawLINKDisplay()
		} else {
			s.vrmSprite("システム画面1サンプルメッセージウィンドウ.alp")
		}
	case 1:
		s.vrmSprite("システム画面2.alp")
	case 2:
		s.vrmSprite("システム画面3.alp")
		if s.smallLINK() {
			s.drawSmallSystem()
		} else if s.linkPreferences() {
			s.drawAdvancedSystem()
		}
	case 3:
		s.vrmSprite("サウンド画面.alp")
		for i, control := range originalVolumes {
			value := s.originalVolume(control.key)
			if s.vrmPressed == "volume:"+control.key {
				value = s.vrmVolumeDrag
			}
			s.volumeTrack(i, control.y).draw(s, value, 100)
		}
		if s.smallLINK() {
			return
		}
		if s.linkControls() {
			s.drawLINKSound()
			return
		}
		for i := range 4 {
			name := fmt.Sprintf("サウンド画面キャラ音声%d.alp", i+1)
			if i == 3 && !s.originalCharacterAvailable(3) {
				name = "サウンド画面キャラ音声4解放前.alp"
			}
			s.vrmAt(name, 911, 180+i*94)
		}
		s.vrmSprite("サウンド画面キャラ音声_ページ送り1.alp")
	}
}

func (s *Session) activateVRMSettings(key string) (core.Step, error) {
	if index, err := strconv.Atoi(key); err == nil && index >= 0 && index < max(len(settingTabs),len(s.shortAlbum.pages)) {
		s.vrmSettingsTab = index
		if index == 2 && s.linkPreferences() && s.camoVersions == [2]string{} {
			s.camoVersions = readCamoVersions(s.root)
		}
		s.invalidate()
	}
	return s.step, nil
}
