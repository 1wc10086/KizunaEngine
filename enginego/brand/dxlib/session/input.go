package session

import (
	"image"
	"time"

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

const keyUpFlag = 1 << 16

func (s *Session) RunPlaybackFrame(input core.PlaybackInput, auto, skip bool) (core.Step, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, false, errNotOpen
	}
	pause := uint32(0)
	if input.Kind == core.PlaybackReleaseAll {
		pause = input.PausedMS
		s.pressed, s.ctrlDown = false, false
	}
	s.clock.sample(time.Now(), pause)
	if s.auto != auto || s.skip != skip {
		s.auto, s.skip = auto, skip
		s.autoAt, s.skipStop = 0, false
		s.dirty()
	}
	s.updateTimed()
	if input.HasCursor && input.Kind != core.PlaybackPointer {
		s.moveCursor(image.Pt(int(input.X), int(input.Y)))
	}
	// A click that only completes the typing animation is the native
	// "first click reveals, second click advances" behaviour: the click is
	// consumed here, so the host must not keep re-sending it, and the next
	// click has to wait until the revealed line is actually on screen.
	// revealPending carries that state to PlaybackTextPresentationPending.
	// Any new playback frame supersedes the previous latch; reveals are
	// re-armed below when this input is itself one. The host only clears
	// the barrier on a painted generation, so a stale latch here would only
	// ever be cleared by a real input anyway.
	s.revealPending = false

	// accepted means "this frame took the host's input". The host's queue
	// keeps a rejected discrete event and re-sends the same object on the
	// next tick — forever, at the head of the queue (see
	// PlaybackInputQueue.take/rejected). So "nothing happened because the
	// click missed / the screen swallows clicks / an effect is running"
	// must still report accepted=true: the click WAS examined and is
	// spent. Reporting false here is what made the stage lock up after a
	// click on empty space and made later inputs queue behind it.
	//
	// Idle ticks (PlaybackNoInput) do carry no host input, so they report
	// false to tell the host not to treat them as consumed.
	accepted := input.Kind != core.PlaybackNoInput
	switch input.Kind {
	case core.PlaybackPointer:
		if _, err := s.pointerLocked(input.PointerOp, image.Pt(int(input.X), int(input.Y))); err != nil {
			step, err := s.fail(err)
			return step, false, err
		}
	case core.PlaybackKey:
		if _, err := s.keyLocked(input.Key); err != nil {
			step, err := s.fail(err)
			return step, false, err
		}
	case core.PlaybackWheel:
		if _, err := s.wheelLocked(int(input.Wheel)); err != nil {
			step, err := s.fail(err)
			return step, false, err
		}
	case core.PlaybackAdvance:
		if _, err := s.advanceLocked(); err != nil {
			step, err := s.fail(err)
			return step, false, err
		}
	case core.PlaybackNoInput:
		if err := s.automatic(); err != nil {
			step, err := s.fail(err)
			return step, false, err
		}
	}
	if err := s.checkErr(); err != nil {
		return s.step, accepted, err
	}
	step, err := s.runLocked(runBudget)
	return step, accepted, err
}

// checkErr propagates a failure that an input handler recorded while the
// continuation loop has not seen it yet (handlers return only "consumed").
func (s *Session) checkErr() error {
	if s.step == core.StepFaulted {
		return s.err
	}
	return nil
}

// PlaybackTextPresentationPending reports an accepted fast-reveal click that
// the next frame must paint before the host may send another advancing input.
// It mirrors the yuris/marble presenters: only a reveal request delays the
// host's paint barrier, never natural typing.
func (s *Session) PlaybackTextPresentationPending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revealPending
}

func (s *Session) updateTimed() {
	if s.step == core.StepFaulted {
		return
	}
	now := s.clock.now
	s.mix.update(now)
	if s.updateVisual() {
		s.dirty()
	}
	if s.panel.kind == panelSpecial {
		// The radar/board screen owns its own tick counter and must keep
		// running while it is open; see updatePanel.
		if err := s.updatePanel(); err != nil {
			_, _ = s.fail(err)
		}
		return
	}
	// A modal panel must not freeze the scenario clock. The native loop keeps
	// advancing the wait timers while a system screen is up; freezing them
	// here is what left a 0x26/0x24 wait armed behind a closed panel, so the
	// next click "did nothing" until the timer happened to expire.
	if s.step == core.StepWait && now >= s.waitUntil {
		s.step, s.waitUntil = core.StepContinue, 0
		s.dirty()
	}
	if s.message.shown < s.message.total && now >= s.message.next {
		// Rates are evaluated against game time, so a delayed display tick
		// may reveal several characters without changing the script cadence.
		rate := time.Duration(s.settings.textSpeed) * time.Millisecond
		if rate == 0 {
			s.message.shown = s.message.total
		} else {
			n := 1 + int((now-s.message.next)/rate)
			n = min(n, s.message.total-s.message.shown)
			s.message.shown += n
			s.message.next += time.Duration(n) * rate
		}
		s.dirty()
	}
	if s.step == core.StepAwaitInput && s.message.shown == s.message.total && s.showWindow && !s.hidden && s.cfg.Waiting.Frames > 0 {
		// The click-wait strip is drawn in native time even on a static page.
		s.dirty()
	}
}

// automatic is the engine-side auto/skip tick. It runs on PlaybackNoInput
// frames, and it must not touch the reveal latch: a reveal is the response to
// a real click, while this path is what the host later waits on.
func (s *Session) automatic() error {
	if s.pressed || s.step != core.StepAwaitInput || s.hidden {
		s.autoAt = 0
		return nil
	}
	if s.message.shown < s.message.total && s.settings.textSpeed != 0 {
		// The native auto/skip path reveals text at the same per-character rate
		// as a click does, so the advance decision below always sees a whole
		// line. Reading the full line out while skipping is also what the
		// original does.
		s.message.shown = s.message.total
		s.dirty()
	}
	if s.skip || s.ctrlDown {
		if s.message.unread && !s.settings.skipUnread {
			if s.settings.skipMode == 0 && !s.skipStop {
				s.skipStop = true
				if s.skip {
					s.request("skip")
				}
			}
		} else if !s.skipStop {
			_, err := s.advanceLocked()
			return err
		}
	}
	if !s.auto {
		return nil
	}
	if s.autoAt == 0 {
		factor := 1 + (255-int(s.settings.autoSpeed))/16
		delay := time.Duration((5+s.message.total/15)*(factor+1)) * effectTick
		s.autoAt = max(s.clock.now+delay, s.mix.voiceEnd)
	}
	if s.clock.now >= s.autoAt {
		_, err := s.advanceLocked()
		return err
	}
	return nil
}

// advanceLocked consumes one logical advance (click or auto tick). A modal
// panel swallows it (the panel's own click handler already ran); every other
// case is the native click path, which must keep working even while a system
// screen is open so a click on empty space dismisses the hold instead of
// deadlocking the scenario. The boolean tells the playback frame whether the
// input actually did something; false means "not mine, keep it queued".
func (s *Session) advanceLocked() (bool, error) {
	if s.panel.kind == panelName || s.panel.kind == panelConfirm {
		return true, nil
	}
	if s.hidden {
		s.hidden = false
		s.dirty()
		return true, nil
	}
	switch s.step {
	case core.StepAwaitInput:
		if s.message.shown < s.message.total {
			// A click while the glyphs are still typing reveals the rest of the
			// current line and must not also advance the script. This is the
			// native two-click behavior: first click completes the line, the
			// next one moves to the following command.
			s.message.shown = s.message.total
			s.revealPending = true
			s.dirty()
			return true, nil
		}
		if s.settings.stopVoiceOnClick {
			s.mix.stop(channelVoice)
		}
		s.step, s.autoAt = core.StepContinue, 0
		s.dirty()
		return true, nil
	case core.StepWait:
		if s.waitKind == waitClick || s.waitKind == waitTimer {
			s.waitUntil, s.step = 0, core.StepContinue
			return true, nil
		}
		return false, nil
	}
	return false, nil
}

func (s *Session) Advance() (core.Step, error) {
	step, _, err := s.input(core.PlaybackInput{Kind: core.PlaybackAdvance})
	return step, err
}

func (s *Session) Pointer(op uint32, x, y int32) (core.Step, error) {
	step, _, err := s.input(core.PlaybackInput{Kind: core.PlaybackPointer, PointerOp: op, X: x, Y: y})
	return step, err
}

func (s *Session) Key(key uint32) (core.Step, error) {
	step, _, err := s.input(core.PlaybackInput{Kind: core.PlaybackKey, Key: key})
	return step, err
}

func (s *Session) Wheel(delta int32) (core.Step, error) {
	step, _, err := s.input(core.PlaybackInput{Kind: core.PlaybackWheel, Wheel: delta})
	return step, err
}

// Legacy single-input RPCs have no auto/skip payload. Preserve the last sampled
// host state rather than accidentally turning either mode off on every key.
func (s *Session) input(in core.PlaybackInput) (core.Step, bool, error) {
	s.mu.Lock()
	auto, skip := s.auto, s.skip
	s.mu.Unlock()
	return s.RunPlaybackFrame(in, auto, skip)
}

func (s *Session) moveCursor(at image.Point) {
	if at != s.cursor {
		s.cursor, s.keyChoice = at, -1
		s.dirty()
	}
}

func (s *Session) pointerLocked(op uint32, at image.Point) (bool, error) {
	previous := s.cursor
	s.moveCursor(at)
	switch op {
	case pointerMove:
		return true, nil
	case pointerDrag:
		return true, s.dragPanel(previous, at)
	case pointerRight, pointerCancel:
		s.pressed = false
		_, err := s.right()
		return true, err
	case pointerRelease:
		s.pressed = false
		return true, nil
	case pointerPress:
		if s.pressed {
			return true, nil
		}
		s.pressed = true
	case pointerTap:
		s.pressed = false
	default:
		return true, nil
	}
	return s.click(at)
}

// click mirrors the native pointer dispatcher (0x402a0c): a hit on a quick
// button is consumed by the strip; anything else advances the scenario. The
// strip is only consulted while the message window is up, and a disabled
// button (quickAvailable == false) is skipped so the click falls through to
// the advance path exactly as the native index-clearing table does.
//
// It reports whether the click did something. A click that lands in the
// middle of typing reveals the rest of the line (consumed, with revealPending
// set); a click while the game is waiting on an external host action (movie,
// or a panel the host owns) is NOT consumed, so the playback frame returns
// accepted=false and the host keeps it queued instead of losing it.
func (s *Session) click(at image.Point) (bool, error) {
	// Sync the strip layout *before* the modal checks so the painted frame
	// (whose C art depends on quickFlag) is composed with the right screen
	// state, and so a title/menu screen's own entries are evaluated by
	// quickAvailable.
	s.syncQuickFlag()
	if s.panel.kind != panelNone {
		// Every panel handles its own hit test, including the information
		// plate (which closes on any click). Swallowing clicks here for one
		// panel kind left that panel with no exit whenever the host had no
		// right-click path.
		return true, s.clickPanel(at)
	}
	// The quick strip is part of the stage chrome and is tested BEFORE the
	// choice hot zones. The native dispatcher (0x402a0c) checks the strip
	// first as well; the title/extras maps cover large parts of the right
	// half of the screen (TITLE_MAP buttons are 985..1188 wide), and with
	// the reverse order a click on 「メニュー」/「設定」/「ステータス」 was
	// consumed as "select the right-hand title branch", which jumped the
	// script (a hang from the player's point of view) and also broke
	// returning to the title.
	if s.showWindow && !s.hidden && s.message.text != "" {
		for _, b := range s.quick {
			if !s.quickAvailable(b.Index) {
				continue
			}
			if at.In(b.Rect) {
				return true, s.quickButton(b.Index)
			}
		}
	}
	if len(s.choice.items) != 0 {
		if idx := s.choiceAt(at); idx >= 0 {
			return true, s.chooseLocked(idx)
		}
		// A click on empty space in a choice screen is the native "no
		// selection" click; it does not advance the scenario.
		return false, nil
	}
	if s.step == core.StepAwaitInput && s.showWindow && s.message.shown < s.message.total {
		// Native first click: finish the line, do not advance. This holds
		// whenever a line is typing while the script waits for the click.
		// Mark the reveal so the host's paint barrier waits for this frame.
		s.message.shown = s.message.total
		s.revealPending = true
		s.dirty()
		return true, nil
	}
	return s.advanceAt(at)
}

// advanceAt is the native click path once the line is fully shown. It
// reports false when nothing could be consumed (the script is waiting for a
// timed effect, an external host action, or a modal the host owns), which is
// exactly the case where the host must not lose the event.
func (s *Session) advanceAt(at image.Point) (bool, error) {
	if s.hidden {
		s.hidden = false
		s.dirty()
		return true, nil
	}
	switch s.step {
	case core.StepAwaitInput:
		if s.settings.stopVoiceOnClick {
			s.mix.stop(channelVoice)
		}
		s.step, s.autoAt = core.StepContinue, 0
		s.dirty()
		return true, nil
	case core.StepWait:
		// A timed wait (0x26) ends early on a click, as it does in the
		// native loop; an effect sweep (0x24/0x25) keeps its own timing and
		// ignores clicks (effectOp/effectEnd), so it is the only wait that
		// swallows the click.
		if s.waitKind == waitClick || s.waitKind == waitTimer {
			s.waitUntil, s.step = 0, core.StepContinue
			s.dirty()
			return true, nil
		}
		return false, nil
	default:
		// Modal/choice/name/movie steps consume clicks through their own
		// handlers above; anything else here is not ours to consume.
		return false, nil
	}
}

// keyLocked returns whether the key was consumed. Keys a dxlib game does not
// bind (or bindings whose precondition fails) report false so the host can
// keep showing them as "not handled" instead of treating them as a click.
func (s *Session) keyLocked(key uint32) (bool, error) {
	if key&^uint32(keyUpFlag) == 0x11 {
		s.ctrlDown = key&keyUpFlag == 0
		if !s.ctrlDown {
			s.skipStop = false
		}
		return true, nil
	}
	if key&keyUpFlag != 0 {
		return false, nil
	}
	switch key {
	case 0x0d:
		if s.panel.kind == panelName || s.panel.kind == panelNamePrompt {
			return true, s.finishName(s.panel.edit)
		}
		if s.panel.kind == panelConfirm {
			return true, s.confirmResult(true)
		}
		if s.panel.kind == panelNone && len(s.choice.items) != 0 {
			if s.keyChoice < 0 {
				s.keyChoice = s.choiceAt(s.cursor)
			}
			if s.keyChoice < 0 {
				s.rotateChoice(1)
			}
			if s.keyChoice < 0 {
				return false, nil
			}
			return true, s.chooseLocked(s.keyChoice)
		}
		consumed, err := s.click(s.cursor)
		return consumed, err
	case 0x1b:
		_, err := s.right()
		return true, err
	case 0x20:
		if s.panel.kind == panelNone && len(s.choice.items) == 0 && s.showWindow {
			s.hidden = !s.hidden
			s.dirty()
			return true, nil
		}
		return false, nil
	case 0x08:
		if s.panel.kind != panelNone {
			return false, nil
		}
		s.toggleBacklog()
		return true, nil
	case 0x26, 0x28:
		delta := 1
		if key == 0x26 {
			delta = -1
		}
		if s.panel.kind == panelNone && len(s.choice.items) != 0 {
			s.rotateChoice(delta)
			return true, nil
		}
		if s.panel.kind == panelNone {
			// Native Up/Down roll the read text back and forth, not the wheel.
			return s.rewind(delta)
		}
		return s.wheelLocked(delta)
	case 'R', 'r':
		if s.mix.lastVoice != "" {
			return true, s.playVoice(s.mix.lastVoice)
		}
		return false, nil
	case 'S', 's':
		if s.canSave() {
			return true, s.quickSave()
		}
		return false, nil
	case 'L', 'l':
		if s.panel.kind == panelNone {
			return true, s.quickLoad()
		}
		return false, nil
	case 'A', 'a':
		if s.panel.kind == panelNone {
			s.request("auto")
			return true, nil
		}
		return false, nil
	case 'W', 'w':
		// The manual does not bind W; do not invent a binding here.
		return false, nil
	}
	return false, nil
}

func (s *Session) rotateChoice(delta int) {
	n := len(s.choice.items)
	for i := 0; i < n; i++ {
		if s.keyChoice < 0 {
			s.keyChoice = 0
			if delta < 0 {
				s.keyChoice = n - 1
			}
		} else {
			s.keyChoice = (s.keyChoice + delta + n) % n
		}
		if s.choice.items[s.keyChoice].enabled {
			s.dirty()
			return
		}
	}
	s.keyChoice = -1
}

func (s *Session) wheelLocked(delta int) (bool, error) {
	if delta == 0 {
		return false, nil
	}
	switch s.panel.kind {
	case panelBacklog:
		s.scrollBacklog(delta)
		return true, nil
	case panelSlots:
		s.goSlotPage(s.panel.page + delta)
		return true, nil
	case panelGallery:
		return true, s.moveGallery(delta)
	case panelNone:
		if len(s.choice.items) == 0 {
			if delta < 0 {
				// A wheel-up is the native "roll the log back one line".
				s.toggleBacklog()
				return true, nil
			}
			if s.step != core.StepAwaitInput {
				return false, nil
			}
			// Wheel-down sends the scene forward, as the manual documents
			// ("シーン送り＆巻き戻し").
			consumed, err := s.advanceAt(s.cursor)
			return consumed, err
		}
	}
	return false, nil
}

func (s *Session) right() (bool, error) {
	if s.panel.kind != panelNone {
		return true, s.cancelPanel()
	}
	if s.hidden {
		s.hidden = false
		s.dirty()
		return true, nil
	}
	if s.choice.hitmap != nil {
		return false, nil
	}
	switch s.settings.rightClick {
	case 1:
		if !s.showWindow {
			return false, nil
		}
		s.hidden = true
		s.dirty()
	case 2:
		s.request("skip")
	case 3:
		s.request("auto")
	case 4:
		if foldedGameFile(s.gameDir, "panic.bmp") != "" {
			s.setPanel(panelPanic)
		}
	default:
		// The native right click opens the game menu whenever the scenario is
		// on screen; while a system plate is up it cancels (handled above).
		if s.step != core.StepAwaitInput {
			return false, nil
		}
		s.openMenu()
	}
	return true, nil
}
