package session

import (
	"time"

	fvpsys "kizuna/enginego/brand/fvp/syscall"
	"kizuna/enginego/core"
)

var (
	_ core.PlaybackFrameDriver   = (*Session)(nil)
	_ core.PlaybackTextPresenter = (*Session)(nil)
)

// RunPlaybackFrame samples one input before advancing the VM, using the
// display-driven bridge already used by the other frame-based engines.
func (s *Session) RunPlaybackFrame(input core.PlaybackInput, _, skip bool) (core.Step, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.world
	if w == nil {
		return core.StepFaulted, false, errNotOpen
	}
	if s.step == core.StepFinished || s.step == core.StepFaulted {
		return s.step, true, nil
	}
	if input.HasCursor && input.Kind != core.PlaybackPointer {
		s.recordPointerLocked(0, input.X, input.Y)
	}
	switch input.Kind {
	case core.PlaybackPointer:
		s.recordPointerLocked(input.PointerOp, input.X, input.Y)
	case core.PlaybackKey:
		s.recordKeyLocked(input.Key)
	case core.PlaybackWheel:
		s.recordWheelLocked(input.Wheel)
	case core.PlaybackAdvance:
		s.tapLocked()
	case core.PlaybackReleaseAll:
		fvpsys.InputFlash(w, nil)
		s.lastTick = time.Now()
	}
	if skip {
		fvpsys.ControlPulse(w, nil)
	}
	s.revealPresented = s.revealHold
	step, err := s.pumpLocked(0)
	return step, true, err
}

func (s *Session) PlaybackTextPresentationPending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revealPresented
}
