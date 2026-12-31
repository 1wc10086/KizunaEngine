// SPDX-License-Identifier: MPL-2.0

package session

func (h *hostBridge) cancelPointerPress() {
	// An OS cancellation is not a mouse-up edge. Do not let WAIT_KEY or a
	// keep-pressed button interpret it as a selection.
	if h.pointerDown {
		h.keyDownSeen = false
	}
	h.pointerDown = false
	h.stopDecideHeld = false
	h.backlogView.holding = false
	h.backlogView.controls.sliderHeld = false
	if h.pointerStage != nil {
		h.pointerStage.CancelButtonPress()
	}
	h.pointerStage, h.pointerOnChoice = nil, false
	f := h.forms
	f.vkDown[vkLButton], f.vkDownStock[vkLButton], f.vkUpStock[vkLButton] = false, false, false
	f.vkDownUpStock[vkLButton] = 0
	f.vkFlickStartSet[vkLButton], f.vkFlickStock[vkLButton] = false, false
	if st, ok := f.extra["selbtn"].(*selbtnState); ok && st.pressedIndex >= 0 {
		st.pressedIndex, st.pressedInside = -1, false
		h.selbtnSyncVisuals()
	}
}
