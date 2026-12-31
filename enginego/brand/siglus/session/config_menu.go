// SPDX-License-Identifier: MPL-2.0

package session

import (
	"fmt"
	"slices"

	"kizuna/enginego/brand/siglus/vm"
)

type configAction struct {
	label string
	apply func()
}

const configBack int64 = 1000

func (h *hostBridge) beginFallbackConfig(page int32, returns bool) {
	if h.hostMenuWait == nil {
		h.beginHostMenuWait("config", returns)
	} else {
		h.hostMenuWait.kind = "config"
		h.hostMenuWait.configReturnToMenu = true
	}
	channel := int64(0)
	if page == vm.ELM_SYSCOM_CALL_CONFIG_VOLUME_MENU {
		channel = -2
	}
	h.showConfigPage(page, channel, nil)
}

func (h *hostBridge) showConfigPage(page int32, channel int64, back func()) {
	title, actions := h.configActions(page, channel, back)
	buttons := make([]promptButton, 0, len(actions)+1)
	for i, action := range actions {
		buttons = append(buttons, promptButton{Label: action.label, Value: int64(i+1)})
	}
	buttons = append(buttons, promptButton{Label: "戻る / Back", Value: configBack})
	h.beginPrompt(promptState{kind: promptMenu, title: title, buttons: buttons}, promptWaiter{
		onDone: func(result int64) {
			if result == configBack {
				if back != nil {
					back()
					return
				}
				h.s.writeNativeConfig()
				if h.hostMenuWait != nil && h.hostMenuWait.configReturnToMenu {
					h.hostMenuWait.kind = "title"
					h.waitKind = waitModal
				} else {
					h.clearHostMenuWait()
				}
				return
			}
			if result > 0 && result <= int64(len(actions)) {
				actions[result-1].apply()
			}
		},
	})
}

func (h *hostBridge) configActions(page int32, channel int64, back func()) (string, []configAction) {
	again := func() { h.showConfigPage(page, channel, back) }
	toggle := func(label string, get int32, defaultValue int64, apply func(bool)) configAction {
		on := h.cfgGetInt(get, defaultValue) != 0
		return configAction{label: fmt.Sprintf("%s (%s)", label, configOnOff(on)), apply: func() {
			if apply == nil {
				h.cfgSetInt(get, boolInt64(!on))
			} else {
				apply(!on)
			}
			again()
		}}
	}
	cycle := func(label string, get int32, def int64, choices []int64, apply func(int64)) configAction {
		current := h.cfgGetInt(get, def)
		return configAction{label: fmt.Sprintf("%s (%d)", label, current), apply: func() {
			next := choices[(slices.Index(choices, current)+1)%len(choices)]
			if apply == nil {
				h.cfgSetInt(get, next)
			} else {
				apply(next)
			}
			again()
		}}
	}
	open := func(label string, subpage int32, channel int64) configAction {
		return configAction{label: label, apply: func() { h.showConfigPage(subpage, channel, again) }}
	}
	switch page {
	case vm.ELM_SYSCOM_CALL_CONFIG_MENU:
		return "CONFIG", []configAction{
			open("画面 / Display", vm.ELM_SYSCOM_CALL_CONFIG_WINDOW_MODE_MENU, 0),
			open("音量 / Volume", vm.ELM_SYSCOM_CALL_CONFIG_VOLUME_MENU, -2),
			open("メッセージ / Message", vm.ELM_SYSCOM_CALL_CONFIG_MESSAGE_SPEED_MENU, 0),
			open("オートモード / Auto Mode", vm.ELM_SYSCOM_CALL_CONFIG_AUTO_MODE_MENU, 0),
			open("フォント / Font", vm.ELM_SYSCOM_CALL_CONFIG_FONT_MENU, 0),
			open("その他 / Other", vm.ELM_SYSCOM_CALL_CONFIG_SYSTEM_MENU, 0),
		}
	case vm.ELM_SYSCOM_CALL_CONFIG_WINDOW_MODE_MENU:
		return "CONFIG - DISPLAY", []configAction{
			toggle("フルスクリーン / Fullscreen", vm.ELM_SYSCOM_GET_WINDOW_MODE, 0, func(on bool) {
				h.cfgSetInt(vm.ELM_SYSCOM_GET_WINDOW_MODE, boolInt64(on))
				h.requestHost(map[bool]string{true: "fullscreen:on", false: "fullscreen:off"}[on])
			}),
			cycle("拡大率 / Scale %", vm.ELM_SYSCOM_GET_WINDOW_MODE_SIZE, 100, []int64{50, 75, 100, 150, 200}, nil),
		}
	case vm.ELM_SYSCOM_CALL_CONFIG_VOLUME_MENU:
		if channel == -2 || channel >= 5 {
			actions := []configAction{open("ALL", page, -1)}
			for i, label := range [...]string{"BGM", "KOE", "PCM", "SE", "MOV"} {
				actions = append(actions, open(label, page, int64(i)))
			}
			return "CONFIG - VOLUME", actions
		}
		current, get := h.getVolumeByType(channel), h.soundOnOffKey(channel)
		if channel == -1 {
			current = h.cfgGetInt(vm.ELM_SYSCOM_GET_ALL_VOLUME, 255)
			get = vm.ELM_SYSCOM_GET_ALL_ONOFF
		}
		actions := []configAction{toggle("再生 / Playback", get, 1, nil)}
		for i, value := range [...]int64{0, 64, 128, 191, 255} {
			label := fmt.Sprintf("%d%%", i*25)
			if value == current {
				label += " ✓"
			}
			actions = append(actions, configAction{label: label, apply: func() {
				if channel == -1 {
					h.cfgSetInt(vm.ELM_SYSCOM_GET_ALL_VOLUME, value)
				} else {
					h.setVolumeByType(channel, value)
				}
				again()
			}})
		}
		return "CONFIG - VOLUME", actions
	case vm.ELM_SYSCOM_CALL_CONFIG_MESSAGE_SPEED_MENU:
		return "CONFIG - MESSAGE", []configAction{
			cycle("メッセージ速度 / Message speed", vm.ELM_SYSCOM_GET_MESSAGE_SPEED, 20, []int64{0, 10, 20, 40, 60, 80, 100}, nil),
			toggle("瞬間表示 / Instant", vm.ELM_SYSCOM_GET_MESSAGE_NOWAIT, 0, func(on bool) {
				h.script.msgNowait = on
				h.cfgSetInt(vm.ELM_SYSCOM_GET_MESSAGE_NOWAIT, boolInt64(on))
			}),
		}
	case vm.ELM_SYSCOM_CALL_CONFIG_AUTO_MODE_MENU:
		return "CONFIG - AUTO MODE", []configAction{
			cycle("文字待ち時間 / Character wait (ms)", vm.ELM_SYSCOM_GET_AUTO_MODE_MOJI_WAIT, 70, []int64{0, 20, 40, 70, 100, 150, 250, 500}, func(v int64) {
				h.auto.perCharMS = v
				h.cfgSetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_MOJI_WAIT, v)
			}),
			cycle("最低待ち時間 / Minimum wait (ms)", vm.ELM_SYSCOM_GET_AUTO_MODE_MIN_WAIT, 300, []int64{0, 100, 200, 300, 500, 750, 1000, 1500, 2000, 3000, 5000}, func(v int64) {
				h.auto.minWaitMS = v
				h.cfgSetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_MIN_WAIT, v)
			}),
		}
	case vm.ELM_SYSCOM_CALL_CONFIG_FONT_MENU:
		return "CONFIG - FONT", []configAction{
			toggle("太字 / Bold", vm.ELM_SYSCOM_GET_FONT_BOLD, 0, nil),
			cycle("装飾 / Decoration", vm.ELM_SYSCOM_GET_FONT_DECORATION, 2, []int64{0, 1, 2, 3}, nil),
		}
	case vm.ELM_SYSCOM_CALL_CONFIG_FILTER_COLOR_MENU:
		levels := []int64{0, 64, 128, 191, 255}
		return "CONFIG - FILTER", []configAction{
			cycle("R", vm.ELM_SYSCOM_GET_FILTER_COLOR_R, 0, levels, nil),
			cycle("G", vm.ELM_SYSCOM_GET_FILTER_COLOR_G, 0, levels, nil),
			cycle("B", vm.ELM_SYSCOM_GET_FILTER_COLOR_B, 0, levels, nil),
			cycle("A", vm.ELM_SYSCOM_GET_FILTER_COLOR_A, 128, levels, nil),
		}
	case vm.ELM_SYSCOM_CALL_CONFIG_BGMFADE_MENU:
		return "CONFIG - BGM FADE", []configAction{
			toggle("フェード / Fade", vm.ELM_SYSCOM_GET_BGMFADE_ONOFF, 0, nil),
			cycle("音量 / Volume", vm.ELM_SYSCOM_GET_BGMFADE_VOLUME, 128, []int64{0, 64, 128, 191, 255}, nil),
		}
	case vm.ELM_SYSCOM_CALL_CONFIG_KOEMODE_MENU:
		return "CONFIG - VOICE MODE", []configAction{
			cycle("音声モード / Voice mode", vm.ELM_SYSCOM_GET_KOEMODE, 0, []int64{0, 1, 2}, nil),
		}
	case vm.ELM_SYSCOM_CALL_CONFIG_JITAN_MENU:
		return "CONFIG - JITAN", []configAction{
			toggle("通常 / Normal", vm.ELM_SYSCOM_GET_JITAN_NORMAL_ONOFF, 0, nil),
			toggle("オート / Auto", vm.ELM_SYSCOM_GET_JITAN_AUTO_MODE_ONOFF, 0, nil),
			toggle("履歴 / Replay", vm.ELM_SYSCOM_GET_JITAN_KOE_REPLAY_ONOFF, 0, nil),
			cycle("速度 / Rate %", vm.ELM_SYSCOM_GET_JITAN_SPEED, 100, []int64{100, 125, 150, 200, 300, 400}, nil),
		}
	case vm.ELM_SYSCOM_CALL_CONFIG_CHARAKOE_MENU:
		actions := make([]configAction, 0, 12)
		profileCount := h.s.configChrkoeCount()
		for i := int(channel); i < min(profileCount, int(channel)+8); i++ {
			actions = append(actions, toggle(fmt.Sprintf("音声 / Voice %d", i+1), cfgKeyCharakoeOnOffBase+int32(i), 1, nil))
		}
		if channel >= 8 {
			actions = append(actions, configAction{label: "前へ / Previous", apply: func() { h.showConfigPage(page, channel-8, back) }})
		}
		if int(channel)+8 < profileCount {
			actions = append(actions, configAction{label: "次へ / Next", apply: func() { h.showConfigPage(page, channel+8, back) }})
		}
		return "CONFIG - CHARACTER VOICE", actions
	case vm.ELM_SYSCOM_CALL_CONFIG_MOVIE_MENU:
		return "CONFIG - MOVIE", []configAction{open("ムービー音量 / Movie volume", vm.ELM_SYSCOM_CALL_CONFIG_VOLUME_MENU, 4)}
	}
	return "CONFIG - OTHER", []configAction{
		toggle("ホイール / Wheel advances message", vm.ELM_SYSCOM_GET_WHEEL_NEXT_MESSAGE_ONOFF, 1, nil),
		toggle("未読もスキップ / Skip unread", vm.ELM_SYSCOM_GET_SKIP_UNREAD_MESSAGE_ONOFF, 0, nil),
		toggle("カーソル自動非表示 / Auto-hide cursor", vm.ELM_SYSCOM_GET_MOUSE_CURSOR_HIDE_ONOFF, 0, nil),
		toggle("演出省略 / Disable transitions", vm.ELM_SYSCOM_GET_NO_WIPE_ANIME_ONOFF, 0, nil),
		toggle("ウィンドウ演出省略 / Disable window animation", vm.ELM_SYSCOM_GET_NO_MWND_ANIME_ONOFF, 0, nil),
		toggle("セーブ確認 / Save/load confirmation", vm.ELM_SYSCOM_GET_SAVELOAD_ALERT_ONOFF, 1, nil),
	}
}

func configOnOff(on bool) string {
	if on {
		return "ON"
	}
	return "OFF"
}
