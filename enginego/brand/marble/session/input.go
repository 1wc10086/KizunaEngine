package session

import (
	"image"
	"time"

	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/core"
)

const (
	pointerMove uint32 = iota
	pointerPress
	pointerRelease
	pointerTap
	pointerRight
	pointerCancel
	pointerDrag
)

func timeNow() time.Time { return time.Now() }

func (s *Session) RunPlaybackFrame(in core.PlaybackInput, auto, skip bool) (core.Step, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.playbackAt(in, auto, skip, timeNow())
}

func (s *Session) playbackAt(in core.PlaybackInput, auto, skip bool, at time.Time) (core.Step, bool, error) {
	if s.vm == nil {
		return core.StepFaulted, false, errNotOpen
	}
	s.frameInput, s.revealQueuedThisTick = true, false
	defer func() { s.frameInput, s.revealQueuedThisTick = false, false }()
	pause := uint32(0)
	if in.Kind == core.PlaybackReleaseAll {
		pause = in.PausedMS
		s.pressed, s.dragging = false, false
	}
	s.clock.sample(at, pause)
	if s.lastAuto != auto || s.lastSkip != skip {
		s.lastAuto, s.lastSkip = auto, skip
		s.dirty()
	}
	if !auto {
		s.advanceAt, s.autoBlocked = 0, false
	}
	if !skip {
		s.skipBlocked = false
	}
	if in.HasCursor || in.Kind == core.PlaybackPointer {
		s.moveCursor(int(in.X), int(in.Y))
	}
	// The real stage consumes exactly one discrete input per display update.
	// Press applies on its rising edge; the subsequent release never advances.
	var err error
	switch in.Kind {
	case core.PlaybackPointer:
		_, err = s.pointerLocked(in.PointerOp, int(in.X), int(in.Y))
	case core.PlaybackKey:
		_, err = s.keyLocked(in.Key)
	case core.PlaybackWheel:
		_, err = s.wheelLocked(int(in.Wheel))
	case core.PlaybackAdvance:
		_, err = s.advanceLocked(false)
	}
	if err != nil {
		return s.step, true, err
	}
	if in.Kind == core.PlaybackNoInput && s.ui.kind == panelNone && !s.pressed {
		if index, ok := s.recordedChoice(); ok {
			step, err := s.selectLocked(index)
			return step, true, err
		}
		s.advanceAutomatically(auto, skip)
	}
	step, err := s.pump(defaultBudget)
	return step, true, err
}

func (s *Session) updateTimed() bool {
	visual := s.advanceAnimation()
	if s.updateObjects() {
		visual = true
	}
	if s.advanceClip() || s.mapClockActive() {
		visual = true
	}
	if s.visual.FlashUntil != 0 {
		visual = true
		if s.clock.now >= s.visual.FlashUntil {
			s.visual.FlashUntil = 0
		}
	}
	if s.gaugeAt != 0 {
		visual = true
		if s.clock.now-s.gaugeAt >= time.Second {
			s.gaugeAt = 0
		}
	}
	if seq := &s.visual.ProgramEffect; seq.Length != 0 {
		visual = true
		if s.clock.now-seq.At >= seq.Length {
			*seq = effectSequence{}
			s.releasedEffects()
		}
	}
	if tr := &s.visual.Transition; tr.Duration > 0 {
		step := 0
		if tr.Tick > 0 {
			step = int(max(0, s.clock.now-tr.At) / tr.Tick)
		}
		if s.clock.now-tr.At >= tr.Duration {
			*tr = transition{}
			s.releasedEffects()
			visual = true
		} else if step != s.effectStep {
			s.effectStep = step
			visual = true
		}
	}
	if sh := &s.visual.Shake; sh.Duration > 0 {
		visual = true
		if s.clock.now-sh.At >= sh.Duration {
			*sh = shake{}
		}
	}
	if s.bgmStopAt != 0 && s.clock.now >= s.bgmStopAt {
		s.stopMusic()
	}
	if s.voice != "" && s.voiceUntil > 0 && s.clock.now >= s.voiceUntil {
		s.voice, s.voiceUntil = "", 0
	}
	if s.revealRequested > 0 && !(s.frameInput && s.revealQueuedThisTick) {
		s.reveal = s.glyphs
		s.revealRequested = 0
		visual = true
	}
	if s.textCueWaitBase >= 0 && s.step == core.StepWait && s.clock.now >= s.waitUntil {
		s.finishCueWait()
	}
	if s.reveal < s.glyphs && s.ui.kind == panelNone && s.textCueWaitBase < 0 {
		delay := time.Duration(s.settings().TextSpeed*12) * time.Millisecond
		if delay <= 0 {
			s.reveal = s.glyphs
			visual = true
		} else {
			for s.reveal < s.glyphs && s.clock.now >= s.nextGlyph {
				s.reveal++
				s.nextGlyph += delay + inlineWait(s.message.Text, s.reveal)
				visual = true
				if s.glyphCue < len(s.glyphCues) && s.glyphCues[s.glyphCue].at <= s.reveal {
					break
				}
			}
		}
	}
	if s.step == core.StepAwaitInput && s.ui.kind == panelNone && s.textCueWaitBase < 0 {
		for s.glyphCue < len(s.glyphCues) && s.glyphCues[s.glyphCue].at <= s.reveal {
			cue := s.glyphCues[s.glyphCue]
			s.glyphCue++
			if err := s.setGraphic(cue.graphic, false); err != nil {
				_, _ = s.fail(err)
				break
			}
			visual = true
			if s.step == core.StepWait {
				s.textCueWaitBase = s.clock.now
				break
			}
		}
	}
	if s.ui.kind == panelNone && s.step == core.StepAwaitInput && s.reveal >= s.glyphs &&
		s.messageOpen && !s.hidden && !s.lastSkip && s.edition.WaitFrames > 0 {
		if s.cursorFrame < 0 {
			s.waitStarted = s.clock.now
		}
		frame := int(max(0, s.clock.now-s.waitStarted)/s.waitCursorInterval()) % s.edition.WaitFrames
		if frame != s.cursorFrame {
			s.cursorFrame = frame
			visual = true
		}
	} else {
		s.cursorFrame = -1
	}
	return visual
}

func (s *Session) revealAll() {
	s.reveal, s.revealRequested = s.glyphs, 0
	s.dirty()
}

func (s *Session) PlaybackTextPresentationPending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Only a fast-reveal request starts this signal; natural typing does not
	// delay clicks. The scheduled tick completes it, then the host waits for
	// that returned generation to paint before forwarding the next advance.
	return s.revealRequested != 0
}

func (s *Session) advanceAutomatically(auto, skip bool) {
	if s.step != core.StepAwaitInput {
		if skip && !s.skipBlocked && s.settings().SuppressEffects && s.step == core.StepWait && s.stopOnInput {
			s.endTimedWait()
		}
		return
	}
	if skip && !s.skipBlocked && (!s.unread || s.settings().SkipUnread) {
		s.revealAll()
		s.stopVoice()
		s.discardForward()
		s.step = core.StepContinue
		return
	}
	if !auto || s.autoBlocked || s.reveal < s.glyphs {
		return
	}
	if s.advanceAt == 0 {
		speed := 100 - s.settings().AutoSpeed
		s.advanceAt = s.clock.now + time.Duration(200+speed*(5+min(45, s.reveal)/3))*time.Millisecond
		return
	}
	if s.clock.now >= s.advanceAt && (s.voice == "" || s.settings().StopVoiceOnClick) {
		s.stopVoice()
		s.advanceAt = 0
		s.discardForward()
		s.step = core.StepContinue
	}
}

func (s *Session) Advance() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock.sample(timeNow(), 0)
	return s.advanceLocked(false)
}

func (s *Session) advanceLocked(user bool) (core.Step, error) {
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if s.ui.kind != panelNone {
		return s.step, nil
	}
	if s.hidden {
		s.hidden = false
		s.dirty()
		return s.step, nil
	}
	if user {
		s.autoBlocked = true
	}
	switch s.step {
	case core.StepWait:
		if s.stopOnInput {
			// The original sets S019 on an interrupted paint/sleep. Title
			// scripts test it immediately to jump to the interactive screen.
			s.vm.SetVar("S019", script.IntValue(1))
			s.endTimedWait()
		}
	case core.StepAwaitInput:
		if s.reveal < s.glyphs {
			if s.frameInput {
				s.revealRequested, s.revealQueuedThisTick = s.glyphs, true
			} else {
				s.revealAll()
			}
			return s.step, nil
		}
		if !s.settings().StopVoiceOnClick && s.voice != "" {
			return s.step, nil
		}
		s.stopVoice()
		s.discardForward()
		s.step = core.StepContinue
	}
	return s.pump(defaultBudget)
}

func (s *Session) endTimedWait() {
	if s.clip.stream != nil {
		if err := s.finishClip(true); err != nil {
			_, _ = s.fail(err)
			return
		}
	}
	s.skipObjectWait()
	s.visual.FlashUntil = 0
	s.visual.ProgramEffect = effectSequence{}
	s.visual.Transition = transition{}
	s.releasedEffects()
	s.visual.Shake = shake{}
	s.waitUntil, s.waitVoice, s.stopOnInput = 0, false, false
	if s.textCueWaitBase >= 0 {
		s.finishCueWait()
	} else {
		s.step = core.StepContinue
	}
	s.dirty()
}

func (s *Session) finishCueWait() {
	s.nextGlyph += s.clock.now - s.textCueWaitBase
	s.textCueWaitBase = -1
	s.waitUntil, s.stopOnInput = 0, false
	s.step = core.StepAwaitInput
}

func (s *Session) moveCursor(x, y int) {
	if x != s.x || y != s.y {
		s.x, s.y = x, y
		s.keyboardItem = -1
		if s.ui.kind != panelNone || len(s.selection.Rows) != 0 || s.messageOpen {
			s.dirty()
		}
	}
}

func (s *Session) Pointer(op uint32, x, y int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock.sample(timeNow(), 0)
	return s.pointerLocked(op, int(x), int(y))
}

func (s *Session) pointerLocked(op uint32, x, y int) (core.Step, error) {
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	previousY := s.lastDragY
	s.moveCursor(x, y)
	pt := image.Pt(x, y)
	switch op {
	case pointerMove:
		s.dragging = false
		return s.step, nil
	case pointerRelease:
		s.pressed, s.dragging = false, false
		return s.step, nil
	case pointerCancel:
		// Wire op 5 cancels a map, not the entire game. A map command owns
		// its return register and has to resume the script on cancellation.
		s.pressed, s.dragging = false, false
		if s.ui.kind == panelWorldMap || s.ui.kind == panelRoute || s.ui.kind == panelTournamentTraining {
			return s.backPanel()
		}
		return s.step, nil
	case pointerRight:
		s.pressed, s.dragging = false, false
		return s.rightLocked()
	case pointerDrag:
		if s.dragging {
			s.dragPanel(pt, previousY)
		}
		s.dragging, s.lastDragY = true, y
		return s.step, nil
	case pointerPress:
		if s.pressed {
			return s.step, nil
		}
		s.pressed = true
	case pointerTap:
		s.pressed, s.dragging = false, false
	default:
		return s.step, nil
	}
	if s.ui.kind != panelNone {
		return s.clickPanel(pt)
	}
	if s.hidden {
		s.hidden = false
		s.dirty()
		return s.step, nil
	}
	if s.messageOpen && s.step != core.StepAwaitTitle {
		if handled, err := s.clickQuick(pt); handled {
			return s.step, err
		}
	}
	if len(s.selection.Rows) > 0 {
		if n := s.choiceIndexAt(pt); n >= 0 {
			return s.selectLocked(n)
		}
		return s.step, nil
	}
	return s.advanceLocked(true)
}

func (s *Session) PressKey(code uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock.sample(timeNow(), 0)
	return s.keyLocked(code)
}

func (s *Session) keyLocked(code uint32) (core.Step, error) {
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	switch code {
	case 0x0d, 0x20, 'Z', 'z':
		if s.ui.kind == panelNames && code == 0x0d {
			if err := s.finishNames(true); err != nil {
				return s.step, err
			}
			return s.pump(defaultBudget)
		}
		if s.ui.kind != panelNone {
			return s.clickPanel(image.Pt(s.x, s.y))
		}
		if len(s.selection.Rows) > 0 {
			if s.keyboardItem >= 0 && s.keyboardItem < len(s.selection.Rows) {
				return s.selectLocked(s.selection.Rows[s.keyboardItem].Index)
			}
			if n := s.choiceIndexAt(image.Pt(s.x, s.y)); n >= 0 {
				return s.selectLocked(n)
			}
			return s.selectLocked(s.selection.Rows[0].Index)
		}
		return s.advanceLocked(true)
	case 0x1b, 'X', 'x':
		return s.rightLocked()
	case 0x26, 0x28:
		d := -1
		if code == 0x28 {
			d = 1
		}
		if n := len(s.selection.Rows); n != 0 && s.ui.kind == panelNone {
			if s.keyboardItem < 0 {
				s.keyboardItem = 0
			} else {
				s.keyboardItem = (s.keyboardItem + n + d) % n
			}
			s.dirty()
		} else if s.ui.kind == panelBacklog {
			s.scrollBacklog(d)
		}
	case 0x25:
		return s.step, s.rewind(-1)
	case 0x27:
		return s.step, s.rewind(1)
	case 0x08:
		if s.ui.kind == panelBacklog {
			s.dismissPanel()
		} else if s.ui.kind == panelNone && s.reg("S000") == 0 {
			s.openBacklog()
		}
	case 'S', 's':
		if s.ui.kind == panelNone && s.canSave() {
			s.openSlots(true)
		}
	case 'L', 'l':
		if s.ui.kind == panelNone {
			s.openSlots(false)
		}
	case 'W', 'w':
		if s.ui.kind == panelNone && s.messageOpen {
			s.hidden = !s.hidden
			s.dirty()
		}
	case 0x10, 0x11:
		skip := (code == 0x11) != s.settings().SwapModifiers
		if skip {
			s.request("skip")
		} else {
			s.request("auto")
		}
	}
	return s.step, nil
}

func (s *Session) Wheel(delta int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wheelLocked(int(delta))
}

func (s *Session) wheelLocked(delta int) (core.Step, error) {
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if delta == 0 {
		return s.step, nil
	}
	if s.ui.kind == panelBacklog {
		s.scrollBacklog(delta)
	} else if s.ui.kind == panelGallery {
		s.galleryWheel(delta)
	} else if s.ui.kind == panelRecollection {
		s.scrollRecollection(delta)
	} else if s.ui.kind == panelSlots {
		s.slotPage(delta)
	} else if s.ui.kind == panelNone && s.reg("S000") == 0 {
		switch s.settings().Wheel {
		case 0:
			return s.step, s.rewind(delta)
		case 1:
			s.openBacklog()
			s.scrollBacklog(delta)
		case 2:
			if delta > 0 {
				return s.advanceLocked(true)
			}
		}
	}
	return s.step, nil
}

func (s *Session) rightLocked() (core.Step, error) {
	if s.ui.kind != panelNone {
		return s.backPanel()
	}
	if s.hidden {
		s.hidden = false
		s.dirty()
		return s.step, nil
	}
	if s.selection.Title || s.reg("S000") == 2 {
		return s.step, nil
	}
	switch s.settings().RightClick {
	case 1:
		s.hidden = true
		s.dirty()
	case 2:
		s.request("skip")
	case 3:
		s.request("auto")
	case 4:
		return s.step, s.openPanic()
	default:
		s.openPanel(panelMenu)
		s.ui.origin = image.Pt(s.x, s.y)
	}
	return s.step, nil
}

func (s *Session) SetOption(_ uint32, _ bool) {
	// The Marble configuration is held by its own saved controls. Host
	// toggles for a synthetic message frame must not hide its native UI.
}
