// SPDX-License-Identifier: MPL-2.0

package session

import "kizuna/enginego/brand/siglus/vm"

func (h *hostBridge) setReadSkip(on bool) {
	if !on {
		h.stopReadSkip()
		return
	}
	if !h.skipDisabled && h.checkSyscomFeature(vm.ELM_SYSCOM_CHECK_READ_SKIP_ENABLE) &&
		(h.allowsUnreadSkip() || !h.unreadFlag) {
		h.autoSkipNeedsInput = false
		h.cfgSetInt(vm.ELM_SYSCOM_GET_READ_SKIP_ONOFF_FLAG, 1)
		h.cfgSetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_ONOFF_FLAG, 0)
	}
}

func (h *hostBridge) stopReadSkip() {
	h.cfgSetInt(vm.ELM_SYSCOM_GET_READ_SKIP_ONOFF_FLAG, 0)
	h.autoSkipNeedsInput = true
	h.skipByTrigger = false
}

// Auto-skip may resume when the player enters another read message. After
// an unread boundary or explicit stop it must first see fresh user input.
func (h *hostBridge) updateAutoSkip() {
	if !h.autoSkipNeedsInput &&
		h.cfgGetInt(vm.ELM_SYSCOM_GET_AUTO_SKIP_ONOFF_FLAG, 0) != 0 &&
		h.checkSyscomFeature(vm.ELM_SYSCOM_CHECK_AUTO_SKIP_ENABLE) {
		h.setReadSkip(true)
	}
}

func (h *hostBridge) autoModeActive() bool {
	return h.cfgGetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_ONOFF_FLAG, 0) != 0
}

func (h *hostBridge) setAutoMode(on bool) {
	if on {
		if !h.checkSyscomFeature(vm.ELM_SYSCOM_CHECK_AUTO_MODE_ENABLE) {
			return
		}
		h.stopReadSkip()
	}
	h.cfgSetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_ONOFF_FLAG, boolInt64(on))
}

func (h *hostBridge) stopPlaybackOnDecide() bool {
	if h.waitKind != waitMessage || h.menuStageActive() || h.userMwndHidden() {
		return false
	}
	h.autoSkipNeedsInput = false
	if h.readSkipActive() && !h.script.notStopSkipByClick {
		h.stopReadSkip()
		return true
	}
	if h.autoModeActive() {
		h.setAutoMode(false)
		return true
	}
	return false
}

func (h *hostBridge) excallActive() bool {
	return h.globals != nil && h.globals.ExcallState.ExCallFlag
}

// WAKU user callbacks can open a modal EXCALL stage via an ordinary FARCALL.
// The script disables the main system menu and every main-window button before
// installing its own controls. It need not turn off the story window itself.
func (h *hostBridge) menuStageActive() bool {
	if h.excallActive() {
		return true
	}
	if !h.forms.excallReady {
		return false
	}
	return h.hideMessages || (h.forms.mwndBtnDisableAll &&
		h.cfgGetInt(vm.ELM_SYSCOM_SET_SYSCOM_MENU_DISABLE, 0) != 0)
}

func (h *hostBridge) userMwndHidden() bool {
	return h.cfgGetInt(vm.ELM_SYSCOM_GET_HIDE_MWND_ONOFF_FLAG, 0) != 0
}
