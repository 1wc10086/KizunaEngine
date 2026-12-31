package session

import (
	"time"

	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

type vrmWipe struct {
	clock              effectClock
	from               *gfx.Surface
	start              time.Time
	active             bool
	fade               bool
	mask               []byte
	revealOnFinish     bool
	holdStoryAnimation bool
	storyVisibleAt     time.Time
}

func (t *vrmWipe) finish() {
	t.start = time.Time{}
	t.active = false
	t.revealOnFinish = false
}

func (s *Session) beginVRMWipe(next menuScreen) {
	if s.frame == nil || s.screen == next || s.vrmWipe.active {
		return
	}
	if s.camoUI {
		if !s.camoSettings.DisableEffects && (camoPanel(s.screen) || camoPanel(next)) {
			s.captureVRMWipe(false)
			s.beginCamoMask(false)
		}
		return
	}
	if !s.hasOriginalUI() || s.linkPreferences() && s.camoSettings.DisableEffects {
		return
	}
	gallery := func(screen menuScreen) bool {
		return screen == menuCG || screen == menuScenes || screen == menuMusic
	}
	titleLoad := s.screen == menuTitle && next == menuLoad ||
		s.screen == menuLoad && next == menuTitle
	if !titleLoad && !(s.screen == menuTitle && gallery(next) || gallery(s.screen) && next == menuTitle ||
		gallery(s.screen) && gallery(next)) {
		return
	}
	s.captureVRMWipe(false)
	s.vrmWipe.active = true
	s.vrmWipe.start = time.Now()
}

func camoPanel(screen menuScreen) bool {
	switch screen {
	case menuSettings, menuLoad, menuSave, menuCG, menuScenes, menuMusic, menuViewer, menuBacklog:
		return true
	}
	return false
}

func (s *Session) startCamoStory(fileID int32, offset int, replay bool) (core.Step, error) {
	if s.camoSettings.DisableEffects {
		return s.startScript(fileID, offset, replay)
	}
	s.captureVRMWipe(false)
	step, err := s.startScript(fileID, offset, replay)
	if err == nil {
		s.beginCamoMask(!replay)
		s.invalidate()
	}
	return step, err
}

func (s *Session) beginCamoMask(opening bool) {
	t := &s.vrmWipe
	t.active, t.fade, t.start = true, false, time.Now()
	t.revealOnFinish = opening
	if opening {
		t.holdStoryAnimation, t.storyVisibleAt = true, t.start.Add(t.clock.duration(true))
	}
	if len(t.mask) == s.frame.W*s.frame.H {
		return
	}
	asset := s.res.load("bgd:プラインド（下から上へ）.alp")
	if asset == nil {
		t.fade = true
		if opening {
			t.storyVisibleAt = t.start.Add(t.clock.duration(false))
		}
		return
	}
	mask := asset.image
	t.mask = make([]byte, s.frame.W*s.frame.H)
	for y := range s.frame.H {
		src := mask.Pix[(y%mask.Height)*mask.Width*4:]
		for x := range s.frame.W {
			t.mask[y*s.frame.W+x] = 255 - src[(x%mask.Width)*4]
		}
	}
}

func (s *Session) startVRMStory() (core.Step, error) {
	if !s.hasOriginalUI() || s.frame == nil || s.linkPreferences() && s.camoSettings.DisableEffects {
		return s.startScript(s.bootFile(), 0, false)
	}
	s.captureVRMWipe(true)
	step, err := s.startScript(s.bootFile(), 0, false)
	if err == nil && s.screen == menuNone {
		s.vrmWipe.active = true
		s.vrmWipe.revealOnFinish = true
		s.vrmWipe.start = time.Now()
		s.invalidate()
	}
	return step, err
}

func (s *Session) captureVRMWipe(story bool) {
	s.vrmWipe.clock = s.newEffectClock()
	s.vrmWipe.fade = false
	if s.vrmWipe.from == nil || s.vrmWipe.from.W != s.frame.W || s.vrmWipe.from.H != s.frame.H {
		s.vrmWipe.from = gfx.New(s.frame.W, s.frame.H)
	}
	// Compose writes into a borrowed C API buffer, so the session's regular
	// scratch frame need not contain the last displayed pixels.
	frame, runs := s.frame, s.textRuns
	s.frame, s.textRuns = s.vrmWipe.from, nil
	if story {
		s.frame.Clear(0xff000000)
		s.drawNameBackdrop()
	} else if s.screen == menuNone {
		s.frame.Clear(0xff000000)
		s.renderStory(time.Now(), true)
		s.drawVRMButtons()
	} else {
		s.drawVRMMenu(time.Now())
	}
	s.frame, s.textRuns = frame, runs
	s.vrmWipe.start = time.Time{}
}

// The animation deadline belongs to the engine clock, not to Compose.
// A paused or throttled Flutter renderer must not keep input locked.
func (s *Session) finishExpiredVRMWipe(now time.Time) {
	wipe := &s.vrmWipe
	if !wipe.active || wipe.start.IsZero() || now.Sub(wipe.start) < wipe.clock.duration(s.camoUI && !wipe.fade) {
		return
	}
	if wipe.revealOnFinish && s.screen == menuNone && s.awaitingText && !s.vrmSkip {
		s.startMessageReveal(now, s.vrmTextInterval)
		s.armAuto(now)
	}
	wipe.finish()
	s.invalidate()
}

func (s *Session) drawVRMWipe(now time.Time) {
	t := &s.vrmWipe
	if !t.active {
		return
	}
	if t.start.IsZero() {
		t.start = now
	}
	mask := s.camoUI && !t.fade && len(t.mask) == s.frame.W*s.frame.H
	if now.Sub(t.start) >= t.clock.duration(mask) {
		t.finish()
		return
	}
	level, next := t.clock.sample(t.start, now, mask)
	s.scheduleAnimation(next)
	s.textRuns = s.textRuns[:0]
	if t.fade {
		alpha := 256 - level
		s.frame.Blend(t.from, 0, 0, alpha)
		return
	}
	if mask {
		// The AP-0 mask repeats every 64 rows. Use the same soft threshold
		// compositor as script-driven masks so the feathered edge is preserved.
		t.clock.wipe(s.frame, t.from, s.frame, t.mask, level)
		return
	}
	// Each closed part is a contiguous strip. Copy only those rows rather
	// than allocating a full-screen threshold map for this menu transition.
	const bandHeight = 60
	opened := level * bandHeight / 256
	for y := 0; y < s.frame.H; y += bandHeight {
		first := y + opened
		if height := min(y+bandHeight, s.frame.H) - first; height > 0 {
			s.frame.BlitRect(t.from, 0, first, s.frame.W, height, 0, first)
		}
	}
}
