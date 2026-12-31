package session

import (
	"image"
	"strconv"
)

// The earlier releases share the display settings record but have their own
// mixer and slot layout. Do not use this predicate to index grouped voices.
func (s *Session) linkPreferences() bool {
	return s.linkControls() || s.earlyTitle || s.edition == mamaPicker
}

func (s *Session) smallLINK() bool {
	return s.earlyTitle && s.params != nil && s.params.Width == 1024
}

// The track endpoints are the centres of the thumb at either extreme.
// Drawing and dragging must use the same interval, including on touch-up.
type linkTrack struct {
	left, right, y int
}

func (t linkTrack) bounds() image.Rectangle {
	return image.Rect(t.left-7, t.y-14, t.right+8, t.y+15)
}

func (t linkTrack) value(x int32, limit int) int {
	width := t.right - t.left
	return min(limit, max(0, ((int(x)-t.left)*limit+width/2)/width))
}

func (t linkTrack) draw(s *Session, level, limit int) {
	x := t.left + (t.right-t.left)*min(limit, max(0, level))/limit
	s.vrmAt("共通カーソルオン.alp", x-6, t.y-9)
}

func (s *Session) storyOpacity() linkTrack {
	if s.prestar {
		return linkTrack{913, 985, 457}
	}
	if s.smallLINK() {
		return linkTrack{699, 783, 565}
	}
	return linkTrack{846, 1007, 671}
}

func (s *Session) volumeTrack(i, y int) linkTrack {
	if s.smallLINK() {
		return linkTrack{150, 282, 148 + i*41}
	}
	return linkTrack{278, 404, y}
}

func (s *Session) settingsTrack(key string) linkTrack {
	if s.smallLINK() {
		switch key {
		case "text-speed":
			return linkTrack{790, 940, 130}
		case "text-wait":
			return linkTrack{790, 940, 164}
		case "effect-speed":
			return linkTrack{266, 432, 438}
		default:
			return linkTrack{554, 974, 227}
		}
	}
	switch key {
	case "text-speed":
		return linkTrack{993, 1143, 213}
	case "text-wait":
		return linkTrack{993, 1143, 247}
	case "effect-speed":
		return linkTrack{308, 458, 628}
	default:
		return linkTrack{750, 1170, 331}
	}
}

func (s *Session) linkSliderAt(key string, x int32) int {
	if !s.smallLINK() {
		return sliderAt(key, x)
	}
	limit := 3
	if key == "text-wait" {
		limit = 4
	}
	return s.settingsTrack(key).value(x, limit)
}

// At 1024×600 the entire option row is a single authored checkbox. The
// hover image for a checked row is ターゲット2, not the unchecked highlight.
func (s *Session) smallSettingsButtons(buttons []vrmButton) []vrmButton {
	prefix := "システム画面" + strconv.Itoa(s.vrmSettingsTab+1)
	toggle := func(key, label string, inverted bool) {
		on := *s.preference(key)
		state, hover := "オフ", "ターゲット"
		if on != inverted {
			state, hover = "オン", "ターゲット2"
		}
		buttons = append(buttons, vrmButton{
			key: "pref:" + key + ":" + strconv.Itoa(boolValue(!on)), label: label, enabled: true,
			base: prefix + state + label + ".alp", target: prefix + hover + label + ".alp",
			click: prefix + "クリック" + label + ".alp",
		})
	}
	switch s.vrmSettingsTab {
	case 0:
		for i, label := range [...]string{
			"文字に影をつける", "文字にアンチエイリアスを使用する", "音声再生時にメッセージウィンドウを消去する",
			"次のメッセージへ進むとき音声を消去する", "既読色を非表示にする", "未読文章をスキップする",
			"選択後スキップを継続する", "スキップ中音声を消去する", "スキップ中効果音を消去する",
		} {
			toggle(sharedOptions[i], label, sharedOptions[i] == "read-color")
		}
		buttons = append(buttons, vrmButton{key: "text-wait", label: "テキストの待ち時間", enabled: true,
			rect: s.settingsTrack("text-wait").bounds()})
		for i, label := range []string{"通常シーン", "Hシーン"} {
			state := "オフ"
			if (i == 1) == s.advanced.eventPreview {
				state = "オン"
			}
			buttons = append(buttons, vrmButton{key: "window-sample:" + strconv.Itoa(i), label: label, enabled: true,
				base: prefix + state + label + ".alp", target: prefix + "ターゲット" + label + ".alp",
				click: prefix + "クリック" + label + ".alp"})
		}
	case 1:
		for i, label := range [...]string{
			"セーブ", "ロード", "上書きセーブ", "クイックセーブ", "クイックロード",
			"セーブデータ削除", "全データ削除", "タイトルに戻る", "ゲーム終了", "初期設定に戻す",
		} {
			toggle("ask-"+confirmationKeys[i], label+"確認", false)
		}
		toggle("thumb", "セーブするときサムネイルを作成する", false)
		toggle("history", "メッセージ履歴をセーブする", false)
		toggle("autosave", "選択肢が表示する時に自動でセーブする", false)
		for i, row := range [2][3]string{
			{"挿入選択肢の表示", "膣内に出す", "膣外に出す"},
			{"フェラチオ選択肢の表示", "口内に出す", "口外に出す"},
		} {
			for j, label := range row {
				state := "オフ"
				if int(int16(s.programWords[2+i])) == j-1 {
					state = "オン"
				}
				buttons = append(buttons, vrmButton{key: "scene-pref:" + strconv.Itoa(2+i) + ":" + strconv.Itoa(j-1),
					label: label, enabled: true, base: prefix + state + label + ".alp",
					target: prefix + "ターゲット" + label + ".alp", click: prefix + "クリック" + label + ".alp"})
			}
		}
	case 2:
		toggle("hide-startup", "起動設定ダイアログ", true)
		toggle("hide-name", "名前変更ダイアログ", true)
		toggle("disable-effects", "画面エフェクトを使用しない", false)
		buttons = append(buttons, vrmButton{key: "effect-speed", label: "エフェクトの速度",
			enabled: !s.camoSettings.DisableEffects, rect: s.settingsTrack("effect-speed").bounds()})
	case 3:
		buttons = append(buttons, vrmButton{key: "pref:loop:" + strconv.Itoa(boolValue(!s.advanced.loop)),
			label: "音声ループ", enabled: true, base: "サウンド画面オン音声ループ.alp", backdrop: !s.advanced.loop,
			target: "サウンド画面ターゲット音声ループ.alp", click: "サウンド画面クリック音声ループ.alp"})
		if s.advanced.loop {
			buttons[len(buttons)-1].target = "サウンド画面ターゲット2音声ループ.alp"
		}
	}
	return buttons
}

func (s *Session) drawSmallSystem() {
	s.vrmText("KizunaEngine", 240, 171, 18, desktopInk)
	s.vrmText(s.vrmLastName+" "+s.vrmFirstName, 222, 296, 18, desktopInk)
	s.vrmText(s.camoVersions[0], 795, 504, 16, desktopInk)
	s.vrmText(s.camoVersions[1], 795, 540, 16, desktopInk)
	if !s.camoSettings.DisableEffects {
		s.settingsTrack("effect-speed").draw(s, s.sliderPosition("effect-speed", s.advanced.effectSpeed), 3)
	}
}
