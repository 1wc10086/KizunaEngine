package session

import (
	"image"
	"strconv"
)

func (s *Session) advancedButtons(buttons []vrmButton) []vrmButton {
	pair := func(key string, x, y int, inverse bool) {
		value := *s.preference(key)
		for i, label := range [...]string{"する", "しない"} {
			on := (i == 0) != inverse
			b := vrmStates("pref:"+key+":"+strconv.Itoa(boolValue(on)), label,
				"システム画面共通ボタン"+label, "オフ", "ターゲット", "クリック", "", true)
			if value == on {
				b.base = b.target
			}
			left := x+91*i
			b.rect, b.drawAt = image.Rect(left, y, left+68+18*i, y+31), true
			buttons = append(buttons, b)
		}
	}
	switch s.vrmSettingsTab {
	case 0:
		for i, key := range sharedOptions[:9] {
			y := 188+45*i
			if i >= 5 {
				y += 58
			}
			pair(key, 480, y, false)
		}
		buttons = append(buttons, vrmButton{key: "text-wait", label: "テキストの待ち時間", enabled: true,
			rect: image.Rect(986, 233, 1151, 262)})
		for i, label := range []string{"通常シーン", "Hシーン"} {
			b := vrmButton{key: "window-sample:"+strconv.Itoa(i), label: label, enabled: true,
				base: "システム画面1オフ"+label+".alp", target: "システム画面1ターゲット"+label+".alp",
				click: "システム画面1クリック"+label+".alp"}
			if (i == 1) == s.advanced.eventPreview {
				b.base = b.target
			}
			buttons = append(buttons, b)
		}
	case 1:
		for i, name := range confirmationKeys {
			pair("ask-"+name, 327, 188+45*i, false)
		}
		for i, key := range sharedOptions[9:12] {
			pair(key, 928, 352+45*i, false)
		}
	case 2:
		pair("hide-startup", 406, 226, true)
		pair("hide-name", 406, 395, true)
		pair("disable-effects", 406, 565, true)
		buttons = append(buttons, vrmButton{key: "effect-speed", label: "エフェクトの速度",
			enabled: !s.camoSettings.DisableEffects, rect: image.Rect(301, 612, 467, 646)})
		buttons = s.sceneButtons(buttons)
	case 3:
		pair("loop", 333, 627, false)
	}
	return buttons
}

func (s *Session) sceneButtons(buttons []vrmButton) []vrmButton {
	for _, r := range []struct{
		index, y, first int
		items []string
	}{
		{2, 227, -1, []string{"選択肢の表示", "膣内に出す", "膣外に出す"}},
		{3, 276, -1, []string{"選択肢の表示", "口内に出す", "口外に出す"}},
		{5, 349, -1, []string{"非表示", "左表示", "右表示"}},
		{6, 398, 0, []string{"小サイズ", "中サイズ", "大サイズ"}},
		{7, 447, 0, []string{"表示カラーホワイト", "表示カラーグレー"}},
	} {
		// These editions only ship the two choice rows. Do not register
		// invisible countdown buttons over their empty background.
		if s.earlyTitle && r.index > 3 {
			return buttons
		}
		for i, label := range r.items {
			x := [...]int{852, 1002, 1127}[i]
			width := [...]int{129, 110, 110}[i]
			value := r.first+i
			if r.index == 5 && value >= 0 {
				value = 1-value
			}
			b := vrmButton{key: "scene-pref:"+strconv.Itoa(r.index)+":"+strconv.Itoa(value), label: label,
				enabled: true, base: "システム画面3オフ"+label+".alp", target: "システム画面3ターゲット"+label+".alp",
				click: "システム画面3クリック"+label+".alp", rect: image.Rect(x, r.y, x+width, r.y+31), drawAt: true}
			if r.index > 5 && int16(s.programWords[5]) < 0 {
				b.enabled = false
			}
			if int(int16(s.programWords[r.index])) == value {
				b.base = b.target
			}
			buttons = append(buttons, b)
		}
	}
	b := vrmButton{key: "scene-pref:8:1", label: "色半透明", enabled: true, rect: image.Rect(705,447,834,478),
		target: "システム画面3ターゲット表示カラー半透明.alp", click: "システム画面3クリック表示カラー半透明.alp"}
	b.enabled = int16(s.programWords[5]) >= 0
	if s.programWords[8] != 0 {
		b.key = "scene-pref:8:0"
		b.base = "システム画面3オン表示カラー半透明.alp"
		b.target = "システム画面3オンターゲット表示カラー半透明.alp"
		b.click = "システム画面3オンクリック表示カラー半透明.alp"
	}
	return append(buttons, b)
}

func (s *Session) drawAdvancedSystem() {
	const ink = 0xff714861
	s.vrmText("KizunaEngine", 280, 298, 20, ink)
	s.vrmText(s.vrmLastName+" "+s.vrmFirstName, 280, 467, 20, ink)
	versionY := 586
	if s.earlyTitle {
		// The two-row variants place version boxes directly below the choices.
		versionY = 434
	}
	s.vrmText(s.camoVersions[0], 933, versionY, 18, ink)
	s.vrmText(s.camoVersions[1], 933, versionY+48, 18, ink)
	if !s.earlyTitle && int16(s.programWords[5]) < 0 {
		s.vrmSprite("システム画面3ミュート状態カウントダウン設定.alp")
	}
	if s.camoSettings.DisableEffects {
		s.vrmSprite("システム画面3ミュート状態エフェクトの速度.alp")
	} else {
		s.vrmAt("共通カーソルオン.alp", 302+50*s.sliderPosition("effect-speed", s.advanced.effectSpeed), 619)
	}
}

func linkSlider(key string) bool {
	return key == "text-speed" || key == "text-wait" || key == "effect-speed"
}

func sliderAt(key string, x int32) int {
	if key == "effect-speed" {
		return min(3, max(0, (int(x)-308+25)/50))
	}
	if key == "text-wait" {
		return min(4, max(0, ((int(x)-993)*4+75)/150))
	}
	return linkSpeedAt(x)
}

func (s *Session) sliderPosition(key string, step int) int {
	if s.vrmPressed == key {
		return s.vrmVolumeDrag
	}
	return step
}
