package session

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/core"
)

// command is the interpreter's device-facing instruction boundary. Opcode
// parsing and calls/branches belong to script.Machine; nothing in here changes
// the meaning of a register or a block by inventing a different script path.
func (s *Session) command(in script.Instruction) error {
	name := strings.TrimLeft(in.Name, "*@")
	args := strings.TrimSpace(in.Args)
	switch name {
	case "mark":
		// Mark numbers are stable across archive placement and form the native
		// read flag namespace. Saving an individual byte offset is still needed
		// because several instructions can share one mark.
		s.globalDirty = true
	case "speaker":
		s.pageSpeaker = s.substituteNames(strings.Trim(args, "><"))
	case "text":
		text := s.substituteNames(in.Args)
		s.page = append(s.page, message{Speaker: s.pageSpeaker, Text: text, Voice: s.voice,
			File: in.File, Offset: in.Offset, Mark: s.vm.CurrentMark()})
	case "page":
		s.flushPage(true)
	case "gra":
		return s.setGraphic(args, false)
	case "bg":
		return s.setBackgroundImage(args)
	case "grb":
		return s.setGraphic(args, true)
	case "obj_load", "obj_fix", "obj_del", "obj_b_make", "obj_b_reset", "obj_b_set", "obj_b_show", "obj_b_end", "ovr", "efxanim", "scroll":
		return s.objectCommand(name, args)
	case "spr":
		return s.sprites(args)
	case "clrb":
		mode, err := integer(args)
		if err != nil {
			return err
		}
		old := s.sceneAt()
		s.visual.Actor = [3]string{}
		s.buildPicture()
		s.playTransition(old, mode)
	case "wipeset":
		if args == "" {
			return fmt.Errorf("missing wipe mask name")
		}
		if _, err := s.render.Image(args); err != nil {
			return err
		}
		s.visual.WipeMask = args
	case "special":
		if args != "0" {
			return fmt.Errorf("unknown special effect %q", args)
		}
		if !s.lastSkip || !s.settings().SuppressEffects {
			// KUNOICHI's special 0 blits white and the previous screen for
			// 20 ms each, seven times. Neither image replaces the base layer.
			const span = 280 * time.Millisecond
			s.visual.FlashUntil = s.clock.now + span
			s.wait(span, true)
			s.dirty()
		}
	case "anim":
		return s.startClip(args)
	case "movie":
		return s.startMovie(args)
	case "bg_anim":
		return s.bgAnimation(args)
	case "shake":
		return s.shakeScreen(args)
	case "music":
		return s.music(args)
	case "voice", "cv":
		return s.playVoice(fields(args)[0])
	case "se", "seloop":
		return s.sound(args, name == "seloop")
	case "seoff":
		s.stopSounds()
	case "vend", "wait_v_end":
		if s.voice != "" {
			s.waitVoice = true
			s.step = core.StepWait
		}
	case "sleep":
		ms, err := integer(args)
		if err != nil || ms < 0 || ms > 600000 {
			return fmt.Errorf("invalid sleep %q", args)
		}
		if ms == 0 {
			s.flushPage(false)
			s.revealAll()
			s.step = core.StepAwaitInput
			s.rememberCheckpoint()
		} else if !s.lastSkip || !s.settings().SuppressEffects {
			s.wait(time.Duration(ms)*time.Millisecond, true)
		}
	case "break":
		// `break` clears the text wait/reveal buffer; it is not an early
		// return from a script. The logo uses it before its first image.
		s.page, s.pageSpeaker, s.message, s.reveal, s.glyphs = nil, "", message{}, 0, 0
		s.dirty()
	case "win_close", "win_open", "tw_set":
		on := name == "win_open" || name == "tw_set" && args != "0"
		s.messageOpen, s.hidden = on, false
		if !on {
			s.page, s.pageSpeaker = nil, ""
		}
		s.dirty()
	case "partsload":
		if _, err := s.render.Image(args); err != nil {
			return err
		}
		s.visual.Parts = args
		s.dirty()
	case "map", "counter":
		return s.openNativeMap(args)
	case "seltree":
		return s.openTree(args)
	case "rec":
		s.beginRecording()
	case "select", "clickmap":
		s.flushPage(false)
		return s.openSelection(name, args)
	case "title":
		s.caption = args
	case "backto":
		if s.canSave() {
			s.rememberCheckpoint()
		}
	case "setname":
		s.beginNames()
	case "gameinit":
		if s.replay == nil && s.isImage("SS_KAISO") && s.routeRecord == nil {
			s.routeRecord = &routeRecord{}
		}
		s.choicePreset = [3]int{}
		s.checkpoints, s.history, s.page = nil, nil, nil
		s.checkpointIndex = -1
	case "gameclr":
		s.saveRecording()
		s.global.Clears++
		s.globalDirty = true
		return s.writeProgress()
	case "chgprm":
		// The original flashes between the previously painted value and the
		// current V80x at 100 ms intervals, five times.
		s.gaugeAt = s.clock.now
		s.gaugePrevious = s.gaugeLast
		if s.gaugePrevious != s.gaugeValue() {
			s.wait(time.Second, true)
		}
		s.dirty()
	case "kaisou":
		return s.openRecollections()
	case "viewer":
		return s.openGallery(args)
	case "exitgame":
		s.confirm("ゲームを終了しますか？", actionExit)
	case "load", "save":
		s.openSlots(name == "save")
	case "exit":
		return s.finishReplay()
	case "mode":
		// `mode n` toggles the "full-screen text" presentation. The original
		// (L0044EF5C case 0x10) stores the operand in engine field 13184 and
		// swaps between the two text layouts; it is a display mode, not a
		// script branch. Anything that is not a valid small integer is ignored
		// by the original reader, so keep the previous mode.
		if n, err := integer(args); err == nil && n >= 0 && n <= 1 {
			s.textMode = n
			s.dirty()
		}
	case "char":
		// `char <graphic>,<effect>` is GRA with a different entry offset: the
		// original (case 0x43) calls the same graphic loader as `spr` and then
		// records the prepared surface and coordinates. Treat it as a sprite
		// so the same resources and transitions apply.
		return s.sprites(args)
	case "fix", "update":
		// Commit the prepared back buffer and rebuild its visible layers.
		s.commitPrepared()
		s.buildPicture()
	case "direct":
		// `direct <name>` is a straight blit with no transition (case 0x1f
		// calls L0042ED9C). Reuse the graphic loader with effect 0.
		return s.setGraphic(args, false)
	case "roll", "sroll":
		// `roll`/`sroll` move the current surface by a pixel offset. The
		// original (cases 0x27/0x36) drives the same scroll routine that
		// objectCommand already implements for `scroll`.
		return s.objectCommand("scroll", args)
	case "cgfull":
		s.unlockAllGalleryCG()
	case "effect":
		return s.runNamedEffect(args)
	case "manpu":
		return s.emotionOverlay(args)
	case "sprmv":
		// `sprmv` moves a sprite without changing its image (case 0x3e).
		return s.sprites(args)
	case "config":
		// `config` opens the in-game settings panel (case 0x41).
		s.openPanel(panelConfig)
	case "web":
		link, err := url.Parse(args)
		if err == nil && link.Host != "" && (link.Scheme == "https" || link.Scheme == "http") {
			s.request("url:" + link.String())
		}
	case "fadein", "fadeout":
		return s.fadeScreen(name == "fadeout", args)
	default:
		if in.Kind == script.KindVar {
			// System registers are applied inside the interpreter. A render may
			// still need updating, e.g. the story turns the gauge on at a choice.
			s.globalDirty = true
			s.dirty()
			return nil
		}
		// The original dispatcher indexes a 71-entry table and returns 0 for
		// any operand above it (L0044EF5C: `if (_t967 > 70) return`). A record
		// the Go build does not model must therefore be skipped, not treated
		// as a fatal script error: shipped scenarios contain authoring notes
		// and edition-specific commands that never affect play.
		core.Logf("marble: skipping unsupported instruction %q at %s:%d", in.Name, in.File, in.Line)
	}
	return nil
}

func (s *Session) flushPage(waitForInput bool) {
	if len(s.page) == 0 {
		if waitForInput {
			s.step = core.StepAwaitInput
		}
		return
	}
	m := s.page[0]
	if len(s.page) > 1 {
		var text strings.Builder
		for i, part := range s.page {
			if i > 0 {
				text.WriteByte('\n')
			}
			text.WriteString(part.Text)
			if part.Voice != "" {
				m.Voice = part.Voice
			}
		}
		m.Text = text.String()
	}
	s.page, s.pageSpeaker = s.page[:0], ""
	s.beginMessage(m, waitForInput)
}
