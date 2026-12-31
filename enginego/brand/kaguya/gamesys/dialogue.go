package gamesys

import (
	"kizuna/enginego/brand/kaguya/format"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
	"kizuna/enginego/core"
)

// Some translated editions use a Windows font hook to substitute characters
// after CP932 decoding. Only the displayed UF01 strings use this mapping.
// Applying it to archive keys or DAT fields would break native lookups.
func (s *Session) applyCharacterSubstitution() {
	raw, err := readBounded(filepath.Join(s.root, "uif_config.json"), 1<<20)
	if err != nil {
		return
	}
	replace := format.DisplaySubstitution(raw)
	if replace == nil {
		return
	}
	for pos, text := range s.textOffsets {
		s.textOffsets[pos] = strings.Map(replace, text)
	}
	for i := range s.strings {
		s.strings[i].Text = strings.Map(replace, s.strings[i].Text)
	}
}

type textReveal struct {
	end int
	next time.Time
	interval time.Duration
}

func (s *Session) startReveal() {
	s.visual.cursorStart = time.Time{}
	s.reveal = textReveal{}
	delay := s.env.value(0x1c)
	if s.skip || delay <= 0 || s.text.Text == "" {
		return
	}
	s.reveal.interval = time.Duration(min(delay, 1000))*time.Millisecond
	s.reveal.next = time.Now()
	s.sampleReveal(s.reveal.next)
}

func (s *Session) finishReveal() {
	s.reveal = textReveal{}
	s.dirty = true
}

// Publish the last character in the same Compose that ends the animation.
// Slicing at rune boundaries avoids rebuilding a []rune on each display tick.
func (s *Session) sampleReveal(now time.Time) {
	r := &s.reveal
	for !r.next.IsZero() && !now.Before(r.next) {
		_, size := utf8.DecodeRuneInString(s.text.Text[r.end:])
		r.end += size
		// Line delimiters occupy no cell and consume no reveal interval.
		for r.end < len(s.text.Text) && (s.text.Text[r.end] == '\n' || s.text.Text[r.end] == '\r') {
			r.end++
		}
		if r.end >= len(s.text.Text) {
			s.finishReveal()
			return
		}
		r.next = r.next.Add(r.interval)
	}
}

func (s *Session) visibleText() string {
	if !s.reveal.next.IsZero() && s.step == core.StepAwaitInput {
		return s.text.Text[:s.reveal.end]
	}
	return s.text.Text
}
