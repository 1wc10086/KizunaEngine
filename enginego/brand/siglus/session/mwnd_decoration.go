// SPDX-License-Identifier: MPL-2.0

package session

import (
	"image"
	"strings"
	"time"

	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
)

func (h *hostBridge) mwndFilterConfig() uint32 {
	argb := uint32(0)
	for _, entry := range [...]struct { key int32; fallback int64 }{
		{vm.ELM_SYSCOM_GET_FILTER_COLOR_A, 128}, {vm.ELM_SYSCOM_GET_FILTER_COLOR_R, 0},
		{vm.ELM_SYSCOM_GET_FILTER_COLOR_G, 0}, {vm.ELM_SYSCOM_GET_FILTER_COLOR_B, 0},
	} {
		argb = argb<<8 | uint32(clampInt64(h.cfgGetInt(entry.key, entry.fallback), 0, 255))
	}
	return argb
}

func (h *hostBridge) syncMwndFilterConfig() {
	if h.s == nil {
		return
	}
	argb := h.mwndFilterConfig()
	for _, rt := range []*stage.Runtime{h.s.stage, h.s.excall} {
		if rt != nil {
			rt.SetMwndFilterARGB(argb)
		}
	}
}

func (h *hostBridge) syncMwndDecorations(now time.Time) {
	if h.s == nil || h.s.stage == nil {
		return
	}
	var waitingStage *stage.Runtime
	for key, st := range h.forms.mwndTexts {
		if st == nil {
			continue
		}
		stageNo, index := int32(key>>32), int32(key)
		rt := h.s.stage
		if stageNo&mwndExcallStageFlag != 0 {
			stageNo &^= mwndExcallStageFlag
			rt = h.s.excall
		}
		if rt == nil {
			continue
		}
		rt.SetMwndNamed(stageNo, index, st.name != "")
		if h.waitKind != waitMessage || h.waitMwnd != st || st.text == "" ||
			h.autoModeActive() || h.scriptSkipping() {
			continue
		}
		wait := &st.revealWait
		if wait.active() && !wait.waitingKey() {
			continue
		}
		p, ok := rt.MwndPresentation(stageNo, index, now)
		if !ok {
			continue
		}
		t := rt.MwndTemplate(int(index))
		// Keep the cursor in logical window coordinates. The native
		// decoration sprite applies the same window animation as the WAKU.
		cursor := mwndWaitCursor(t, p, st, h.forms.verticalWriting)
		elapsed := time.Duration(0)
		if !wait.started.IsZero() {
			elapsed = now.Sub(wait.started)
		} else if !h.auto.waitStarted.IsZero() {
			elapsed = now.Sub(h.auto.waitStarted)
		}
		rt.SetMwndWaitIcon(stageNo, index, wait.clearOnAdvance && t.NovelMode, cursor, elapsed)
		waitingStage = rt
	}
	for _, rt := range []*stage.Runtime{h.s.stage, h.s.excall} {
		if rt != nil && rt != waitingStage {
			rt.ClearMwndWaitIcon()
		}
	}
}

func mwndWaitCursor(t stage.MwndTemplateInfo, p stage.MwndPresentation, st *mwndTextState, vertical bool) image.Point {
	x, y := t.MessagePos[0], t.MessagePos[1]
	if t.ExtendType == 1 {
		x, y = t.MessageMargin[0], t.MessageMargin[1]
	}
	size := max(1, p.MojiSize)
	if st.sizeOverride > 0 {
		size = st.sizeOverride
	}
	columns := max(1, int(p.MojiCnt[0]))
	lines := mwndWrapCells(strings.ReplaceAll(st.text, "\a", "\n"), columns*2)
	if len(lines) == 0 {
		return image.Pt(int(x), int(y))
	}
	last := lines[len(lines)-1]
	advance := int32(last.cols)*size/2 + int32(textRuneCount(last.text))*t.MojiSpace[0]
	cross := int32(len(lines)-1)*max(size, size+t.MojiSpace[1])
	pos := st.repPos
	if n := len(st.styles); n > 0 {
		pos = st.styles[n-1].repPos
	}
	if vertical {
		return image.Pt(int(p.Size[0]-x-size-cross+pos[0]), int(y+advance+pos[1]))
	}
	return image.Pt(int(x+advance+pos[0]), int(y+cross+pos[1]))
}
