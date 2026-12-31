// SPDX-License-Identifier: MPL-2.0

package session

import (
	"strings"
	"time"

	"kizuna/enginego/brand/siglus/vm"
)

type mouseCursorSelection struct {
	number, speedMS int64
	name            string
	loaded          bool
}

// slotMouseCursor holds script state, not host pointer coordinates. The
// elapsed time preserves the animation phase when a slot is restored.
type slotMouseCursor struct {
	Number, HideOn, HideTime int64
	DisplayOff               bool
	ElapsedMS                int32
}

func (h *hostBridge) mouseCursorElapsed(now time.Time) int64 {
	if h.mouseCursorEpoch.IsZero() {
		return 0
	}
	return max(0, now.Sub(h.mouseCursorEpoch).Milliseconds())
}

func (h *hostBridge) snapshotMouseCursor() *slotMouseCursor {
	return &slotMouseCursor{
		Number: h.script.cursorNo, HideOn: h.script.mouseCursorHideOnoff,
		HideTime: h.script.mouseCursorHideTime, DisplayOff: h.script.cursorDispOff,
		ElapsedMS: origClampI32(h.mouseCursorElapsed(time.Now())),
	}
}

func (h *hostBridge) restoreMouseCursor(saved *slotMouseCursor) {
	if saved == nil {
		return // Older .kzs slots did not store script cursor state.
	}
	h.script.cursorNo = saved.Number
	h.script.cursorDispOff = saved.DisplayOff
	h.script.mouseCursorHideOnoff, h.script.mouseCursorHideTime = saved.HideOn, saved.HideTime
	h.restoreMouseCursorTime(saved.ElapsedMS)
}

func (h *hostBridge) restoreMouseCursorTime(ms int32) {
	now := time.Now()
	if h.lastMouseMove.IsZero() {
		h.lastMouseMove = now
	}
	h.mouseCursorEpoch = now.Add(-time.Duration(max(0, ms)) * time.Millisecond)
}

func (s *Session) mouseCursorCount() int64 {
	if s.gameexe != nil {
		if n, ok := s.gameexe.GetI64("MOUSE_CURSOR.CNT"); ok && n >= 0 {
			return min(n, 256)
		}
	}
	return 16
}

func (s *Session) mouseCursorHideOnDefault() int64 {
	return clampInt64(cfgInt(s.gameexe, "CONFIG.MOUSE_CURSOR_HIDE_ONOFF", 0), 0, 1)
}

func (s *Session) mouseCursorHideTimeDefault() int64 {
	return max(0, cfgInt(s.gameexe, "CONFIG.MOUSE_CURSOR_HIDE_TIME", 5000))
}

func (s *Session) mouseCursorFor(no int64) mouseCursorSelection {
	c := &s.host.mouseCursor
	if !c.loaded || c.number != no {
		*c = mouseCursorSelection{number: no, speedMS: 100, loaded: true}
		if no >= 0 && no < s.mouseCursorCount() {
			c.name = strings.TrimSpace(cfgFieldStr(s.gameexe, "MOUSE_CURSOR", int(no), "FILE"))
			raw := cfgFieldStr(s.gameexe, "MOUSE_CURSOR", int(no), "SPEED")
			if value, ok := parseTableNumber(raw); ok {
				c.speedMS = value
			}
		}
	}
	return *c
}

// syncMouseCursor runs under the session mutex. Animation uses wall time even
// while a script or the stage is paused, as in the reference window host.
func (s *Session) syncMouseCursor(now time.Time) bool {
	h := s.host
	if h == nil || s.stage == nil {
		return false
	}
	script := &h.script
	hideOn := script.mouseCursorHideOnoff
	if hideOn != 0 && hideOn != 1 {
		hideOn = h.cfgGetInt(vm.ELM_SYSCOM_GET_MOUSE_CURSOR_HIDE_ONOFF, s.mouseCursorHideOnDefault())
	}
	hideTime := script.mouseCursorHideTime
	if hideTime < 0 {
		hideTime = h.cfgGetInt(vm.ELM_SYSCOM_GET_MOUSE_CURSOR_HIDE_TIME, s.mouseCursorHideTimeDefault())
	}
	lastMove := h.lastMouseMove
	if lastMove.IsZero() {
		lastMove = h.mouseCursorEpoch
	}
	hidden := script.cursorDispOff ||
		(hideOn != 0 && hideTime > 0 && !lastMove.IsZero() && now.Sub(lastMove).Milliseconds() >= hideTime)

	cursor := s.mouseCursorFor(script.cursorNo)
	elapsed := h.mouseCursorElapsed(now)
	f := h.forms
	inside := f.mousePosValid && f.mouseX >= 0 && f.mouseY >= 0 &&
		int(f.mouseX) < s.info.Width && int(f.mouseY) < s.info.Height
	custom := s.stage.SetMouseCursor(cursor.name, f.mouseX, f.mouseY, cursor.speedMS, elapsed, !hidden && inside)
	return hidden || custom
}

func (s *Session) PlaybackNativeCursorHidden() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.syncMouseCursor(time.Now())
}
