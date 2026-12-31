package session

import (
	"time"
	"unicode/utf8"

	"kizuna/enginego/brand/yuris/rt"
	"kizuna/enginego/core"
)

var (
	_ core.PlaybackFrameDriver   = (*Session)(nil)
	_ core.PlaybackTextPresenter = (*Session)(nil)
)

func (s *Session) PlaybackTextPresentationPending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || s.disposed {
		return false
	}
	// Dialogs, movies and termination can supersede the text wait. None
	// should keep the host waiting for a glyph frame that cannot be drawn.
	switch s.mappedStep() {
	case core.StepContinue, core.StepAwaitInput:
		return s.vm.TextPresentationPending()
	default:
		return false
	}
}

type playbackInputState struct {
	lastPulse string
	auto      textAutoWait
}

type textAutoWait struct {
	since time.Time
	line  int64
	delay time.Duration
}

func (w *textAutoWait) ready(now time.Time, line int64, count func() int) bool {
	if w.since.IsZero() || w.line != line {
		w.since, w.line = now, line
		// This is the host's Auto setting, not the script's per-glyph WAIT.
		w.delay = time.Duration(min(6000, 900+min(count(), 64)*80)) * time.Millisecond
		return false
	}
	return now.Sub(w.since) >= w.delay
}

// RunPlaybackFrame is the display-driven path. A pulse's release is visible
// on the next tick, never on a hidden extra tick inside the pointer RPC.
func (s *Session) RunPlaybackFrame(in core.PlaybackInput, auto, skip bool) (core.Step, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runPlaybackFrameLocked(in, auto, skip, time.Now())
}

func (s *Session) runPlaybackFrameLocked(in core.PlaybackInput, auto, skip bool, now time.Time) (core.Step, bool, error) {
	if s.vm == nil || s.disposed {
		return core.StepFaulted, false, errNotOpen
	}
	s.settleMovieCompletionLocked()
	step := s.mappedStep()
	if step == core.StepFinished || step == core.StepFaulted {
		return step, true, nil
	}

	input := s.vm.Input()
	if in.Kind == core.PlaybackReleaseAll {
		input.ClearPressed()
		s.frameInput.auto = textAutoWait{}
		s.clock.resumeBehind(now, time.Duration(in.PausedMS)*time.Millisecond)
	}
	if step == core.StepAwaitName || step == core.StepAwaitMovie {
		if in.Kind == core.PlaybackPointer && in.PointerOp == KzPointerRelease {
			input.Press("MOUSE_L", false)
		}
		if step == core.StepAwaitName && in.Kind == core.PlaybackPointer &&
			(in.PointerOp == KzPointerTap || in.PointerOp == KzPointerPress) {
			s.promptHit(in.X, in.Y)
		}
		// The modal is not an input sample. Keep an outstanding pulse edge
		// until an actual VM tick sees it released.
		s.frameInput.auto = textAutoWait{}
		return s.mappedStep(), true, nil
	}

	if in.Kind == core.PlaybackNoInput && s.idlePacer != nil && !s.idlePacer.ready(now, s.vm.FPS()) {
		if in.HasCursor {
			s.setCursorLocked(in.X, in.Y)
		}
		return step, true, nil
	}
	// A release-only tick between two rapid presses is also the tick on which
	// an automatic line can finish revealing after the first press.
	pulse := playbackPulse(in)
	edge := pulse
	if in.Kind == core.PlaybackPointer && in.PointerOp == KzPointerPress {
		edge = "MOUSE_L"
	}
	accepted := s.frameInput.acceptEdge(edge, pulse)
	if accepted {
		if in.Kind == core.PlaybackPointer || in.HasCursor {
			s.setCursorLocked(in.X, in.Y)
		}
		if in.Kind == core.PlaybackPointer {
			switch in.PointerOp {
			case KzPointerPress:
				input.Press("MOUSE_L", true)
			case KzPointerRelease:
				input.Press("MOUSE_L", false)
			}
		}
		if pulse != "" && input.SetPressed(pulse, true) {
			defer input.Press(pulse, false)
		}
	}

	idle := in.Kind == core.PlaybackNoInput
	canAdvance := (auto || skip || in.Kind == core.PlaybackAdvance) && s.vm.TextCanAdvance()
	advance := accepted && in.Kind == core.PlaybackAdvance && canAdvance
	if input.IsPressed("MOUSE_L") {
		// A user hold is still in progress; Auto must not race its release.
		auto = false
	}
	if !auto || skip || !idle || !canAdvance || step != core.StepAwaitInput {
		s.frameInput.auto = textAutoWait{}
	} else if s.frameInput.auto.ready(now, s.vm.TextLine(), func() int {
		return utf8.RuneCountInString(s.vm.DecodeText(s.vm.Text().Bytes))
	}) {
		advance = true
		s.frameInput.auto = textAutoWait{}
	}
	// Host Auto/Skip are confined to the automatic text layout; script-defined
	// keyboard/pointer state and other tasks still see the real input sample.
	s.vm.SetPlaybackAdvance(advance)
	s.vm.SetPlaybackSkip(skip && idle && canAdvance)
	defer s.vm.SetPlaybackAdvance(false)
	defer s.vm.SetPlaybackSkip(false)
	s.pumpAt(now)
	return s.mappedStep(), accepted, nil
}

func (s *Session) setCursorLocked(x, y int32) {
	s.vm.Input().SetCursor(int64(x), int64(y))
	if s.gfx != nil {
		s.gfx.SetPointer(int64(x), int64(y))
	}
}

func (s *playbackInputState) acceptEdge(edge, pulse string) bool {
	previous := s.lastPulse
	s.lastPulse = ""
	if edge != "" && edge == previous {
		// The held-set is already clear; let this tick sample the falling edge.
		// Retry only once even if the script has disabled this input source.
		return false
	}
	s.lastPulse = pulse
	return true
}

func playbackPulse(in core.PlaybackInput) string {
	switch in.Kind {
	case core.PlaybackPointer:
		switch in.PointerOp {
		case KzPointerTap:
			return "MOUSE_L"
		case KzPointerRightClick:
			return "MOUSE_R"
		}
	case core.PlaybackKey:
		return rt.VKName(in.Key)
	case core.PlaybackWheel:
		if in.Wheel < 0 {
			return "MOUSE_U"
		}
		if in.Wheel > 0 {
			return "MOUSE_D"
		}
	}
	return ""
}
