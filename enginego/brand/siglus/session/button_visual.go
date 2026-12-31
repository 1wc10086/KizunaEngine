// SPDX-License-Identifier: MPL-2.0

package session

// 普通 OBJECT 按钮的 BUTTON.ACTION 模板来源（stage.ButtonActionTable 实现）。
//
// 表在 loadTablesLocked（tables_load.go）里从 Gameexe 解析，这里只把它
// 暴露给舞台的 5 状态视觉路径（stage/button_visual.go），避免舞台重复解析
// Gameexe，也不改 tables_load.go 的默认值口径。

import (
	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
)

// SystemButtonState ports button_syscom_mode_visible and
// syscom_feature_enabled_for_button. A different mode hides the whole
// variant; a disabled feature still displays its disabled artwork.
func (h *hostBridge) SystemButtonState(kind, _ int32, mode int32) (visible, enabled bool) {
	current, enabled := int64(0), true
	switch kind {
	case 1, 9:
		enabled = h.checkSyscomFeature(vm.ELM_SYSCOM_CHECK_SAVE_ENABLE)
	case 2, 10:
		enabled = h.checkSyscomFeature(vm.ELM_SYSCOM_CHECK_LOAD_ENABLE)
	case 3:
		current = h.cfgGetInt(vm.ELM_SYSCOM_GET_READ_SKIP_ONOFF_FLAG, 0)
		enabled = h.checkSyscomFeature(vm.ELM_SYSCOM_CHECK_READ_SKIP_ENABLE) && (h.allowsUnreadSkip() || !h.unreadFlag)
	case 4:
		current = h.cfgGetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_ONOFF_FLAG, 0)
		enabled = h.checkSyscomFeature(vm.ELM_SYSCOM_CHECK_AUTO_MODE_ENABLE)
	case 5:
		enabled = h.checkSyscomFeature(vm.ELM_SYSCOM_CHECK_RETURN_TO_SEL_ENABLE)
	case 6:
		enabled = h.checkSyscomFeature(vm.ELM_SYSCOM_CHECK_HIDE_MWND_ENABLE)
	case 7:
		enabled = h.checkSyscomFeature(vm.ELM_SYSCOM_CHECK_MSG_BACK_ENABLE)
	case 12:
		current = h.cfgGetInt(localExtraKey(0, 0), 0)
		enabled = h.cfgGetInt(localExtraKey(0, 1), 1) != 0 && h.cfgGetInt(localExtraKey(0, 2), 1) != 0
	case 13:
		current = h.cfgGetInt(localExtraKey(0, 3), 0)
		enabled = h.cfgGetInt(localExtraKey(0, 4), 1) != 0 && h.cfgGetInt(localExtraKey(0, 5), 1) != 0
	}
	return current == int64(mode), enabled
}

func (h *hostBridge) SystemButtonTouchDisabled() bool {
	return h.forms != nil && h.forms.mwndBtnTouchDisable
}

func (h *hostBridge) invalidateSystemButtons() {
	if h.s == nil {
		return
	}
	if h.s.stage != nil {
		h.s.stage.InvalidateSystemButtons()
	}
	if h.s.excall != nil {
		h.s.excall.InvalidateSystemButtons()
	}
}

// PatternFor 返回 action_no/state 对应的 BUTTON.ACTION 行。
// 动作号越界或表缺失时回落 Rust ButtonActionTemplate::default()。
func (h *hostBridge) PatternFor(actionNo, state int32) stage.ButtonActionPattern {
	if h == nil || h.forms == nil || actionNo < 0 || int(actionNo) >= len(h.forms.buttonActionTempl) {
		return stage.DefaultButtonActionPattern(state)
	}
	si := int(state)
	if si < 0 {
		si = 0
	}
	if si >= len(h.forms.buttonActionTempl[actionNo].states) {
		si = len(h.forms.buttonActionTempl[actionNo].states) - 1
	}
	row := h.forms.buttonActionTempl[actionNo].states[si]
	return stage.ButtonActionPattern{
		RepPatNo:  row[0],
		RepPosX:   row[1],
		RepPosY:   row[2],
		RepTR:     row[3],
		RepBright: row[4],
		RepDark:   row[5],
	}
}
