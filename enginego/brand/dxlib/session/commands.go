package session

import (
	"fmt"
	"strings"
	"time"

	"kizuna/enginego/brand/dxlib/resource"
	"kizuna/enginego/brand/dxlib/script"
	"kizuna/enginego/brand/dxlib/stage"
	"kizuna/enginego/core"
)

// command handles the presentation and game callbacks. Script control flow
// lives in Machine so the same PC/stack rules are used after a native load.
func (s *Session) command(p *script.Program, cmd script.Instr) error {
	// A recollection has its own root. The final RETURN leaves the replay
	// without executing the gallery's next instruction as part of the scene.
	if cmd.Op == 0x1f && s.vm.CallDepth() == 0 {
		if s.replay != nil {
			return s.endReplay()
		}
		return s.returnTitle()
	}
	if cmd.Op == 0x1a {
		name, err := stringAt(p, cmd.Args, 0)
		if err != nil {
			return err
		}
		root, _, _ := strings.Cut(strings.ToUpper(name), ":")
		switch root {
		case "STITLE", "_START":
			if s.replay != nil {
				return s.endReplay()
			}
			s.clearScenario()
			s.mix.stopAll()
			if err := s.flushSaves(); err != nil {
				return err
			}
		case "SMAIN", "SYMAIN":
			s.history, s.historyAt = nil, -1
			s.mix.stop(channelVoice)
			s.mix.lastVoice = ""
		}
	}
	if handled, err := s.vm.Execute(cmd); handled || err != nil {
		return err
	}
	a := cmd.Args
	str := func(at int) (string, error) { return stringAt(p, a, at) }
	integer := func(at int) (int, error) {
		v, err := words(a, at)
		return int(int16(v)), err
	}
	byteArg := func() (byte, error) {
		if len(a) == 0 {
			return 0, fmt.Errorf("missing byte operand")
		}
		return a[0], nil
	}
	switch cmd.Op {
	case 0x00, 0x02, 0x18, 0x45:
		// End marker/comments, scroll bookmark and source annotation. The
		// 2011 exception/default handler consumes these without a draw.
		return nil
	case 0x03:
		// Native "system page": the script hands the screen to the system
		// menu. STITLE, SMP, SKDT and TXKST_01_01 all sit this instruction
		// between their menu blocks outside any case body, so it opens the
		// menu bar and the script resumes when the player closes it. When
		// the menu cannot open (a panel is already up) the instruction is
		// a no-op and the script continues.
		if s.openMenu() {
			s.step = core.StepAwaitSelect
		}
		return nil
	case 0x0e:
		// Native 0x423exx-style command channel. Every shipped use is the
		// window-mode switch TW_SET <0|1>; EXIT closes the game. Unknown
		// commands are ignored instead of faulting, because SORETUMA keeps
		// emitting them on paths this port does not model.
		name, err := str(0)
		if err != nil {
			return err
		}
		return s.systemCommand(name)
		case 0x01:
			text, err := str(0)
			if err != nil {
				return err
			}
			s.presentLine(lineKey{file: p.Name, line: uint16(cmd.Line)}, text)
	case 0x04, 0x05:
		// 0x411488 sets wait flag 0x6eb6a4=1 (click-gated) while 0x4114e1
		// sets 2 (auto-advance, with the 20-frame timer at 0x419238). In both
		// cases the script yields at this instruction. Shipped scripts only
		// use 0x04, but keeping the distinction means a patched 0x05 still
		// auto-advances instead of demanding a click.
		s.step = core.StepAwaitInput
		s.autoAt = 0
		s.waitKind = waitClick
		if cmd.Op == 0x05 {
			s.waitKind = waitTimer
		}
		s.addHistory()
		s.lineVoice = ""
		s.dirty()
	case 0x0c:
		i, err := byteArg()
		if err != nil {
			return err
		}
		if i < byte(len(s.names)) {
			s.speaker = s.names[i]
		} else {
			s.speaker = ""
		}
	case 0x0d:
		name, err := str(0)
		if err != nil {
			return err
		}
		s.speaker = s.expand(name)
	case 0x10, 0x11:
		mode, err := byteArg()
		if err != nil {
			return err
		}
		name, err := str(1)
		if err != nil {
			return err
		}
		return s.setBackground(name, int(mode), cmd.Op == 0x10)
	case 0x12, 0x13:
		mode, err := byteArg()
		if err != nil {
			return err
		}
		before, err := s.visibleScene()
		if err != nil {
			return err
		}
		if cmd.Op == 0x13 {
			s.visual.standing = nil
		} else {
			if len(a) < 2 || int(a[1]) >= len(spriteCenters) || len(a) != 2+2*int(a[1]) {
				return fmt.Errorf("invalid standing sprite count")
			}
			standing := make([]string, a[1])
			for i := range standing {
				index, _ := integer(2 + 2*i)
				switch {
				case index == -1:
					standing[i] = "-"
				case index < 0 || index >= len(p.Text):
					return fmt.Errorf("invalid standing sprite reference %d", index)
				case p.Text[index] == "-":
					if i < len(s.visual.standing) {
						standing[i] = s.visual.standing[i]
					}
				default:
					standing[i] = p.Text[index]
				}
			}
			s.visual.standing = standing
		}
		return s.commitVisual(before, int(mode))
	case 0x14, 0x15, 0x16:
		name, err := str(0)
		if err != nil {
			return err
		}
		switch cmd.Op {
		case 0x14:
			s.lineVoice = name
			if s.skip || s.ctrlDown {
				s.mix.lastVoice = name
				return nil
			}
			return s.playVoice(name)
		case 0x15:
			if !s.effectSoundEnabled(name) {
				return nil
			}
			return s.mix.play(resource.Sound, name, channelSE, false, s.clock.now)
		default:
			if !s.effectSoundEnabled(name) {
				return nil
			}
			return s.mix.play(resource.Sound, name, channelLoopSE, true, s.clock.now)
		}
	case 0x17:
		s.mix.stop(channelLoopSE)
	case 0x19:
		id, err := integer(0)
		if err != nil {
			return err
		}
		// Native handler 0x411d4b: negative fades out with the absolute id
		// (0x421ee0), zero stops the current track (0x4215c0 early-out), and
		// a positive id starts M<id> (0x4215c0). Zero is not a fade request.
		if id < 0 {
			s.mix.fadeMusic(-id, s.clock.now)
			return nil
		}
		if id == 0 {
			s.mix.stop(channelBGM)
			return nil
		}
		return s.mix.play(resource.Music, fmt.Sprintf("M%02d", id), channelBGM, true, s.clock.now)
	case 0x20:
		s.showWindow = false
		s.dirty()
	case 0x21, 0x22, 0x2a:
		return s.openChoice(p, cmd)
	case 0x23:
		return s.startShake(a)
	case 0x24, 0x25:
		// Native 0x4129ec starts the fade-in counter at 0x6ec274, and 0x412a4e
		// starts the fade-out counter at 0x6ec278; both yield. beginFade owns
		// the wait, so this case must not arm a second one.
		s.beginFade(cmd.Op == 0x24)
		return nil
	case 0x26:
		ms, err := integer(0)
		if err != nil {
			return err
		}
		if !s.skip && !s.ctrlDown {
			s.wait(time.Duration(max(0, ms))*time.Millisecond, waitTimer)
		}
	case 0x2c:
		title, err := str(0)
		if err != nil {
			return err
		}
		// The operand is the current day header, shown as the plate in the
		// information window (DAY_%02d + SYS_VWNUM). SORETUMA and the
		// PURE_GODDESS KST scripts supply it right before their 0x34/0x35
		// blocks, so it doubles as the scene title used in save captions.
		s.sceneTitle = s.expand(title)
		s.infoText = s.sceneTitle
	case 0x2d:
		mode, err := byteArg()
		if err != nil {
			return err
		}
		s.panel.permission = mode
	case 0x2e:
		id, err := integer(0)
		if err != nil {
			return err
		}
		s.visual.mask = ""
		if id >= 0 {
			s.visual.mask, err = str(0)
		}
		return err
	case 0x2f:
		return s.openSpecial()
	case 0x30:
		// The 0x30 flag is the conquest-map "run mode" byte: it selects
		// which kind of special screen 0x2f opens (the map board vs the
		// SORETUMA radar) and is read by openSpecial. Every shipped use
		// precedes 0x2f, so storing it is all the script needs.
		flag, err := byteArg()
		if err != nil {
			return err
		}
		s.panel.specialMode = flag
	case 0x31:
		// Native 0x412f39: mark scene flag 999 (0x4141dc(0x3e7) sets the
		// progression bit bank) and then write save00 through 0x4285cc, i.e.
		// an unconditional progress save. No shipped script emits it, but
		// mapping it to a write keeps a patched script's intent.
		s.markSceneUnlock(999)
		return s.flushSaves()
	case 0x32:
		s.confirm(confirmExit, "ゲームを終了しますか？")
	case 0x33:
		s.openSlots(false)
	case 0x34:
		mode, err := byteArg()
		if err != nil {
			return err
		}
		if s.edition != "pure-goddess" {
			// SORETUMA never emits this instruction (0 uses in md_scr) and its
			// handler has no screen, so the byte is simply consumed.
			return nil
		}
		// This is a *display toggle*, not a modal screen. The shipped scripts
		// bracket a single line with it, e.g.
		//
		//	[34 01] speak "「これ見えてる人、いますか？」" wait [34 00]
		//
		// and 137 of the 148 uses in md_scr follow exactly that shape. The old
		// port opened a panel and set StepAwaitSelect, so the line that belonged
		// to the phone screen never ran and the player was left staring at the
		// date plate: that is the "1day appears and then the game hangs" report.
		//
		// The number on the plate is the story day, which the scripts keep in
		// E20: SMAIN assigns 0, then 1, loops while E20 <= 32 and increments it
		// at the end of the day (E20 = E20 + 1), SMP branches on 30/31, and
		// EVMP6_xx computes E36 = E20 + 3 for the post-birth delay. The plate art
		// (day_%02d) already carries the digit itself, so no number strip is
		// drawn over it.
		if mode != 0 {
			s.infoDay = s.currentDay()
			s.infoText = s.sceneTitle
			s.infoVisible = true
		} else {
			s.infoVisible = false
		}
		s.dirty()
		return nil
	case 0x35:
		// Native 0x4130xx opens the 名前入力 screen directly (no yes/no
		// confirmation); SYS_PANEL is the plate and SYS_PANEL_O/D the
		// OK/戻る pills, so the prompt is drawn by the engine and the host
		// only supplies the IME text.
		if s.panel.kind != panelNone {
			s.closePanel()
		}
		s.setPanel(panelNamePrompt)
		s.panel.edit = s.names[0]
		s.dirty()
	case 0x36:
		s.openSettings()
	case 0x37:
		n, err := byteArg()
		if err != nil {
			return err
		}
		return s.openGallery(int(n))
	case 0x38:
		return s.setViewport(p, a)
	case 0x3a:
		// Overlay mode: 0..2 select which of the three overlay layers the
		// script positions with 0x3d; 0xff clears the whole overlay bank,
		// which is how SKDT/SKST reset the standing-character strip before
		// their next screen.
		mode, err := byteArg()
		if err != nil {
			return err
		}
		if mode > 2 {
			s.visual.overlay = [50]string{}
		} else {
			s.panel.overlayMode = mode
		}
		s.dirty()
	case 0x3b:
		i, err := byteArg()
		if err != nil || int(i) >= len(s.visual.overlay) {
			return fmt.Errorf("invalid overlay index")
		}
		id, err := integer(1)
		if err != nil {
			return err
		}
		name := ""
		if id >= 0 {
			name, err = str(1)
			if err != nil {
				return err
			}
		}
		s.visual.overlay[i] = name
		s.dirty()
	case 0x3d:
		return s.setOverlayPosition(a)
	case 0x42:
		page, err := byteArg()
		if err != nil {
			return err
		}
		return s.openHelp(page)
	default:
		return fmt.Errorf("unsupported native instruction")
	}
	return nil
}

func (s *Session) expand(text string) string {
	return strings.NewReplacer("$0", s.names[0], "＄０", s.names[0], "$1", s.names[1], "＄１", s.names[1]).Replace(text)
}

// systemCommand runs the 0x0e command channel. TW_SET switches the message
// window between the in-window layout and the full-screen narration layout
// (the native text mode byte 0x207 selects which TextLayout is used); the
// value's second word is the mode index, and 1 selects the narration layout.
func (s *Session) systemCommand(command string) error {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return nil
	}
	switch strings.ToUpper(fields[0]) {
	case "TW_SET":
		mode := 0
		if len(fields) > 1 {
			fmt.Sscanf(fields[1], "%d", &mode)
		}
		if mode != 0 {
			s.cfg.TextMode = 1
		} else {
			s.cfg.TextMode = 0
		}
		s.dirty()
	case "EXIT":
		s.request("exit")
	}
	return nil
}

// dayVariable is E20, the story day. The scripts own it (SMAIN assigns 0 then
// 1, loops while E20 <= 32, and increments it once per day; SMP branches on
// specific days; EVMP6_xx derives event dates from it), so the plate must read
// the variable, not guess from a title.
const dayVariable = 0x14

// currentDay returns the story day for the L-PHONE date plate (day_%02d).
// E20 is 1-based (SMAIN starts the first day at 1 and the last at 31), so
// anything outside 1..31 is clamped instead of indexing a missing plate.
func (s *Session) currentDay() int {
	day := 0
	if s.vm != nil {
		if v, ok := s.vm.Var(dayVariable); ok {
			day = int(v)
		}
	}
	if day == 0 {
		// A save restored before the day loop ran, or a script that has not
		// reached SMAIN yet: fall back to the last known day so the plate never
		// disappears mid-scene.
		day = s.infoDay
	}
	if day < 1 {
		day = 1
	}
	if day > 31 {
		day = 31
	}
	s.infoDay = day
	return day
}

// effectSoundEnabled applies the five 効果音 switches to the H-scene effect
// cues. The sound archive names every one of them SEH<group>_<n>_<variant>
// (SEH0_S001_A, SEH3_I001_A, SEH4_U001_B, ...) and the settings sheet labels its
// switches SEH1..SEH5, so switch n gates the SEH<n-1>_ cues. SEH_F_* is a
// separate set outside the switch bank and always plays.
func (s *Session) effectSoundEnabled(name string) bool {
	up := strings.ToUpper(strings.TrimSpace(name))
	if len(up) < 4 || !strings.HasPrefix(up, "SEH") {
		return true
	}
	if up[3] < '0' || up[3] > '9' {
		return true
	}
	group := int(up[3] - '0')
	if group >= len(s.settings.effectSound) {
		return true
	}
	return s.settings.effectSound[group]
}

// presentLine starts a new dialogue line. Unread is decided BEFORE the
// read bit is set, because "skip unread" must stop on the first visit and
// the information is gone after markRead.
func (s *Session) presentLine(key lineKey, raw string) {
	line := s.expand(raw)
	s.message = message{speaker: s.speaker, text: line, voice: s.lineVoice, total: stage.Glyphs(line), next: s.clock.now, unread: !s.seen[key] && !s.wasRead(key)}
	s.seen[key] = true
	s.markRead(key)
	s.showWindow, s.hidden = true, false
	if s.settings.textSpeed == 0 {
		s.message.shown = s.message.total
	}
	s.dirty()
}

func (s *Session) wait(duration time.Duration, kind waitKind) {
	if duration <= 0 {
		return
	}
	s.waitUntil, s.waitKind, s.step = s.clock.now+duration, kind, core.StepWait
}

func (s *Session) playVoice(name string) error {
	name = strings.ToUpper(strings.TrimSpace(name))
	if s.names[0] != s.cfg.DefaultName {
		if _, ok := s.pack.Stat(resource.Voice, name+"X"); ok {
			name += "X"
		}
	}
	return s.mix.play(resource.Voice, name, channelVoice, false, s.clock.now)
}
