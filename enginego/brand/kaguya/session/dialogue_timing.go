package session

import (
	"time"
	"unicode/utf8"
)

// Both generations of LINK store the fastest setting as 1. The slider
// runs in the opposite direction, with the slowest choice on the left.
// One tick at speed 1 reveals a pair together, even on a 120 Hz display.
var linkIntervals = [...]time.Duration{tickTime(1) / 2, tickTime(1), tickTime(3), tickTime(5)}

func (s *Session) nativeTiming() bool {
	return s.linkPreferences() || s.desktopDialogs()
}

func (s *Session) textIntervals() [4]time.Duration {
	if s.nativeTiming() {
		return linkIntervals
	}
	return camoTextSpeeds
}

// The original message task starts its countdown after the last glyph.
// Use a deadline so hover, composition and state polling cannot restart it.
func (s *Session) armAuto(now time.Time) {
	s.autoReadyAt = time.Time{}
	if !s.nativeTiming() || !s.vrmAuto || s.vrmSkip || !s.awaitingText || s.screen != menuNone {
		return
	}
	if s.vrmReveal.end.After(now) {
		now = s.vrmReveal.end
	}
	length := max(30, utf8.RuneCountInString(s.text))
	s.autoReadyAt = now.Add(tickTime(int64(length) * int64(s.advanced.wait)))
}

func (s *Session) autoDelay(now time.Time) time.Duration {
	if s.autoReadyAt.IsZero() || s.vrmSkip || !s.vrmAuto {
		return 0
	}
	if delay := s.autoReadyAt.Sub(now); delay > 0 {
		return delay
	}
	// AudioDone arrives independently of frame rendering. Only poll while
	// speech outlasts the countdown. A lost decoder callback must not hang AUTO.
	if s.lineVoice.path != "" && now.Before(s.lineVoice.until) {
		return 80 * time.Millisecond
	}
	return 0
}
