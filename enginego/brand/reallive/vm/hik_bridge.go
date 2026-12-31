package vm

import (
	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
)

// LoadHikBackground resolves and starts the animated background at the
// requested clock origin. A missing HIK lets the caller try a still image;
// a present but malformed script reports its parse error.
func (s *Sys) LoadHikBackground(name string, offset [2]int32, start uint64) (bool, error) {
	bytes, ok := s.Resources.Read(format.KindHik, name)
	if !ok {
		return false, nil
	}
	script, err := HikScriptParse(bytes, s.LoadImage)
	if err != nil {
		return false, err
	}
	s.hik = NewHikRenderer(name, script, start)
	s.Gfx.HaikeiImage = nil
	s.Gfx.HaikeiPos = offset
	s.Gfx.Hik = &gfx.HikState{Name: name, Offset: offset}
	s.Gfx.Dirty = true
	return true, nil
}

func (s *Sys) stopHikBackground() {
	s.hik = nil
	s.Gfx.Hik = nil
}

// HikBackgroundActive reports if the scene currently has an animated
// background. The renderer belongs to this Sys and follows its clock.
func (s *Sys) HikBackgroundActive() bool { return s.hik != nil && s.Gfx.Hik != nil }

// DrawHikBackground renders directly over DC 0's picture, as the reference
// does. The same path is used by transitions, captures and live playback.
func (s *Sys) DrawHikBackground(frame *gfx.Surface, now uint64) {
	if s.HikBackgroundActive() {
		s.hik.Offset = s.Gfx.Hik.Offset
		s.hik.Render(frame, now)
	}
}
