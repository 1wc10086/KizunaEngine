// SPDX-License-Identifier: MPL-2.0

package session

import (
	"time"

	"kizuna/enginego/core"
)

var (
	_ core.PlaybackFrameDriver   = (*Session)(nil)
	_ core.PlaybackTextPresenter = (*Session)(nil)
)

// PlaybackTextPresentationPending 报告本拍是否刚接受了"只补全逐字显示"的
// 点击。为真时宿主不能放行下一次推进输入，要等补全后的收尾帧上屏
// （语义见 dxlib/marble 的同名实现与 Dart 的 PlaybackPaintBarrier）。
func (s *Session) PlaybackTextPresentationPending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.host != nil && s.host.revealPending
}

// EXCALL and history menus process pointer events in their own script loop.
func (s *Session) PlaybackMenuOwnsPointer() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.host != nil && (s.host.menuStageActive() || s.host.forms.backlogActive)
}

// RunPlaybackFrame samples one input and advances one display tick. The C API
// can then read the resulting draw list, message and media events in one reply.
func (s *Session) RunPlaybackFrame(input core.PlaybackInput, _, _ bool) (core.Step, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, false, errNotOpen
	}
	if s.step == core.StepFinished || s.step == core.StepFaulted {
		return s.step, true, nil
	}

	h := s.host
	// 补全标志只对本拍有效：上一拍接受补全点击后，下一拍即使画面未变也
	// 要报告 pending=false，宿主的收尾帧屏障才能放行。
	h.revealPending = false
	if input.HasCursor && input.Kind != core.PlaybackPointer {
		h.recordPointer(0, input.X, input.Y)
	}
	switch input.Kind {
	case core.PlaybackPointer:
		h.recordPointer(input.PointerOp, input.X, input.Y)
		h.pointer(input.PointerOp)
	case core.PlaybackKey:
		if input.Key <= 255 {
			key := uint8(input.Key)
			h.vkSetDown(key)
			h.keyDownSeen = true
			defer h.vkSetUp(key)
			// 选择/标题/分组等待的键盘导航优先（箭头/Enter/Esc 不当推进键）。
			if h.handleKeyNavigation(key) {
				break
			}
			switch {
			case h.waitKind == waitKey || key == 0x0d || key == 0x58 || key == 0x20:
				h.pressAdvance()
			case key == 0x1b || key == 0x5a:
				h.pointer(4)
			}
		}
	case core.PlaybackWheel:
		h.recordWheel(input.Wheel)
	case core.PlaybackAdvance:
		h.keyDownSeen = true // 同 Advance：融合拍
		h.pressAdvance()
	case core.PlaybackReleaseAll:
		h.cancelPointerPress()
		if input.PausedMS != 0 {
			now := time.Now()
			// PCMEVENT steps only while the game host presents frames.
			h.pcmEvents().lastTick = now
			if s.stage != nil {
				s.stage.ResumeGANClock(now)
			}
			if s.excall != nil {
				s.excall.ResumeGANClock(now)
			}
		}
		if clock := &h.movie.waitClock; clock.valid && input.PausedMS != 0 {
			// Background time is not decoder progress. The next real
			// playback position still overrides the local estimate.
			paused := time.Duration(input.PausedMS) * time.Millisecond
			clock.epoch = clock.epoch.Add(min(paused, max(0, time.Since(clock.epoch))))
		}
		h.clearAllInput()
		h.useCurrentInput()
		clear(h.forms.vkFlickStartSet[:])
	}

	// Advancing a wait may run more script below. A manual input and
	// autoplay must not both consume the same display tick.
	if input.Kind == core.PlaybackNoInput && !h.pointerDown && h.waitKind == waitMessage &&
		!h.userMwndHidden() && (h.scriptSkipping() || h.autoAdvanceDue()) {
		h.advanceWait(false)
	}
	h.resumeAfterRedraw = false
	return s.pump(), true, nil
}
