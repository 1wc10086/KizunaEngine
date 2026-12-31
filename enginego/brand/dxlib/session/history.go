package session

import (
	"fmt"
	"image"

	"kizuna/enginego/brand/dxlib/resource"
	"kizuna/enginego/brand/dxlib/stage"
	"kizuna/enginego/core"
	"kizuna/enginego/core/layers"
)

const historyLimit = 256

// snapshot captures the scenario state. The VM snapshot is taken *after*
// the 0x01 text command advanced the PC, so a restore points at the next
// instruction, while the message fields keep the line that was on screen.
func (s *Session) snapshot() checkpoint {
	return checkpoint{
		VM: s.vm.Snapshot(), Visual: s.visual.clone(), Message: s.message,
		Speaker: s.speaker, Title: s.sceneTitle, BGM: s.mix.playing[channelBGM],
		LoopSE: s.mix.playing[channelLoopSE], Voice: s.mix.lastVoice,
		WindowVisible: s.showWindow, Hidden: s.hidden, Step: s.step,
	}
}

func (s *Session) restore(cp checkpoint) error {
	if err := s.vm.Restore(cp.VM); err != nil {
		return err
	}
	// The history snapshot is taken at the click wait (0x04), after the 0x01
	// text command: the PC already points at the *next* instruction and the
	// snapshot's message is the line that was on screen. Restoring therefore
	// means "show that line again and wait for the click", exactly like a
	// native rewind; the next click resumes at the stored PC.
	s.visual, s.message = cp.Visual.clone(), cp.Message
	s.speaker, s.sceneTitle = cp.Speaker, cp.Title
	s.showWindow, s.hidden = cp.WindowVisible, cp.Hidden
	s.step, s.choice = core.StepAwaitInput, choiceState{}
	s.waitUntil, s.autoAt = 0, 0
	s.clearTransition()
	s.message.shown, s.message.next = s.message.total, s.clock.now
	s.mix.stop(channelVoice)
	s.mix.lastVoice = cp.Voice
	if err := s.mix.play(resource.Music, cp.BGM, channelBGM, true, s.clock.now); err != nil {
		return err
	}
	if err := s.mix.play(resource.Sound, cp.LoopSE, channelLoopSE, true, s.clock.now); err != nil {
		return err
	}
	s.dirty()
	return nil
}

func (s *Session) addHistory() {
	if s.message.text == "" {
		return
	}
	caption := s.message.text
	if s.message.speaker != "" {
		caption = s.message.speaker + "：" + caption
	}
	if s.historyAt+1 < len(s.history) {
		s.history = s.history[:s.historyAt+1]
	}
	if len(s.history) == historyLimit {
		copy(s.history, s.history[1:])
		s.history = s.history[:len(s.history)-1]
	}
	s.history = append(s.history, historyEntry{line: caption, voice: s.message.voice, note: s.snapshot()})
	s.historyAt = len(s.history) - 1
}

// rewind implements the native Up/Down keys and the wheel in the dialogue
// view: Up rolls the text back one line and Down forward. At the newest line
// Down does nothing, leaving the click path to advance the script normally.
func (s *Session) rewind(delta int) (bool, error) {
	if len(s.history) == 0 || s.panel.kind != panelNone || s.step != core.StepAwaitInput {
		return false, nil
	}
	at := min(len(s.history)-1, max(0, s.historyAt+delta))
	if at == s.historyAt || s.history[at].note.VM.FileName == "" {
		return false, nil
	}
	s.historyAt = at
	return true, s.restore(s.history[at].note)
}

// toggleBacklog opens the native 回想 screen. The original opens it even
// before the first line exists (the log is an empty sheet there), so the
// guard only rejects a second copy while another system screen is up.
func (s *Session) toggleBacklog() {
	if s.panel.kind == panelBacklog {
		s.closePanel()
	} else if s.panel.kind == panelNone {
		s.setPanel(panelBacklog)
		s.panel.backlog = max(0, len(s.history)-1)
	}
}

func (s *Session) scrollBacklog(delta int) {
	if len(s.history) == 0 {
		return
	}
	s.panel.backlog = min(len(s.history)-1, max(0, s.panel.backlog+delta))
	s.dirty()
}

// The native backlog screen is the SYS_BL_BASE sheet with a scroll bar on
// its right edge: the bar's up/down arrows sit at the top and bottom of the
// track, and the cursor rides between them. The art sizes drive the geometry
// (SYS_BL_BAR is 48x611, SYS_BL_UP1/DOWN1 are 48x46), so the track is placed
// at the right margin of the log window and the arrows at its ends.
func (s *Session) backlogBar() image.Rectangle {
	bar, _ := s.assetDimensions("SYS_BL_BAR")
	at := image.Pt(s.cfg.Size.X-16-bar.X, (s.cfg.Size.Y-bar.Y)/2)
	return image.Rectangle{Min: at, Max: at.Add(bar)}
}

func (s *Session) backlogArrow(down bool) image.Rectangle {
	bar := s.backlogBar()
	btn, _ := s.assetDimensions("SYS_BL_UP1")
	if down {
		return image.Rect(bar.Min.X, bar.Max.Y-btn.Y, bar.Min.X+btn.X, bar.Max.Y)
	}
	return image.Rect(bar.Min.X, bar.Min.Y, bar.Min.X+btn.X, bar.Min.Y+btn.Y)
}

func (s *Session) clickBacklog(at image.Point) error {
	switch {
	case at.In(s.backlogArrow(false)):
		s.scrollBacklog(-1)
	case at.In(s.backlogArrow(true)):
		s.scrollBacklog(1)
	default:
		for _, line := range s.backlogLines() {
			if at.In(line.button) && line.voice != "" {
				return s.playVoice(line.voice)
			}
		}
	}
	return nil
}

func (s *Session) paintBacklog(f *layers.Frame) {
	if _, ok := s.pack.Stat(resource.Graphics, "SYS_BL_BASE"); ok {
		f.Scene.Background("SYS_BL_BASE")
	} else {
		f.Scene.Background("")
		f.Add(layers.Rect(image.Rectangle{Max: s.cfg.Size}, 0xf0121212))
	}
	f.Text = f.Text[:0]
	bar, up, down := s.backlogBar(), s.backlogArrow(false), s.backlogArrow(true)
	if _, ok := s.pack.Stat(resource.Graphics, "SYS_BL_BAR"); ok {
		f.Add(layers.Sprite("SYS_BL_BAR", bar.Min.X, bar.Min.Y))
	}
	// The cursor rides inside the bar, between the two arrows, at a position
	// proportional to the visible newest line.
	if cursor, ok := s.assetDimensions("SYS_BL_CUR"); ok {
		track := max(1, down.Min.Y-up.Max.Y-cursor.Y)
		y := up.Max.Y
		if last := len(s.history) - 1; last > 0 {
			y += track * s.panel.backlog / last
		}
		f.Add(layers.Sprite("SYS_BL_CUR", bar.Min.X, y))
	}
	for _, b := range []struct {
		box  image.Rectangle
		name string
	}{{up, "SYS_BL_UP"}, {down, "SYS_BL_DOWN"}} {
		state := "1"
		if s.cursor.In(b.box) {
			state = "2"
		}
		f.Add(layers.Sprite(b.name+state, b.box.Min.X, b.box.Min.Y))
	}
	for _, line := range s.backlogLines() {
		stage.AddText(f, line.text, line.at, s.cfg.FontSize, 0xffffffff)
		if line.voice != "" {
			asset := "SYS_BL_VR1"
			if s.cursor.In(line.button) {
				asset = "SYS_BL_VR2"
			}
			f.Add(layers.Sprite(asset, line.button.Min.X, line.button.Min.Y))
		}
	}
}

type backlogLine struct {
	text, voice string
	at          image.Point
	button      image.Rectangle
}

func (s *Session) backlogLines() []backlogLine {
	layout := s.cfg.Backlog
	// The backlog record's "box" words are not a window: ParseConfig gives it
	// the full canvas so the stored area origin (20,10) is the text origin,
	// which is what the 1280x720 SYS_BL_BASE sheet expects (the old (100,660)
	// origin put the first line on the bottom edge). Wrap applies the same
	// box+area rule, so the two agree.
	origin := layout.Box.Min.Add(layout.Area.Min)
	var lines []backlogLine
	for i := max(0, s.panel.backlog-layout.Rows); i <= s.panel.backlog && i < len(s.history); i++ {
		entry := s.history[i]
		for j, line := range stage.Wrap(entry.line, layout) {
			x := backlogLine{text: line.Text}
			if j == 0 {
				x.voice = entry.voice
			}
			lines = append(lines, x)
		}
	}
	if len(lines) > layout.Rows {
		lines = lines[len(lines)-layout.Rows:]
	}
	button, _ := s.assetDimensions("SYS_BL_VR1")
	for i := range lines {
		y := origin.Y + i*layout.Pitch.Y
		lines[i].at = image.Pt(origin.X, y)
		at := image.Pt(max(0, origin.X-button.X-8), y)
		lines[i].button = image.Rectangle{Min: at, Max: at.Add(button)}
	}
	return lines
}

func (s *Session) State() core.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := core.State{
		Bgm: s.mix.playing[channelBGM], MessageWindowVisible: s.showWindow && !s.hidden,
		EngineMessageWindow: true,
		// Both prompt screens paint themselves (SYS_PANEL plate), so the host
		// only adds a transparent IME layer; AwaitingName is reported for the
		// name screen, which stays in AwaitSelect to keep the script parked.
		AwaitingName: s.step == core.StepAwaitName || s.panel.kind == panelNamePrompt,
		EnginePrompt: s.step == core.StepAwaitName || s.panel.kind == panelNamePrompt,
		PromptIsYesNo: s.panel.kind == panelConfirm,
		BackLogActive: s.panel.kind == panelBacklog, ReplayActive: s.replay != nil, HostRequest: s.req, HostRequestSerial: s.reqID,
		MessageUnread: s.message.unread, CeaseSkip: true, SkipUnread: s.settings.skipUnread,
		AutoWait: int(s.settings.autoSpeed) * 100 / 255,
		Animating: s.visualAnimating() || s.panel.kind == panelSpecial || s.message.shown < s.message.total ||
			// A wait timer with a non-zero duration is an animation frame:
			// the host must keep composing while it runs, otherwise the
			// effect sweep (fade/shake/transition) freezes on one frame.
			s.step == core.StepWait ||
			// The click-wait strip is a timed animation as well; the host
			// must keep composing while it is visible or the strip freezes
			// on a single frame between clicks.
			s.step == core.StepAwaitInput && s.showWindow && !s.hidden && s.cfg.Waiting.Frames != 0 &&
				s.message.shown >= s.message.total,
	}
	if s.vm != nil {
		pc := s.vm.Position()
		st.PC, st.InstructionStart = uint32(max(0, pc)), uint32(max(0, pc))
	}
	if s.step == core.StepWait && s.waitUntil > s.clock.now {
		st.WaitMs = uint32((s.waitUntil - s.clock.now).Milliseconds())
	}
	switch s.panel.kind {
	case panelName, panelNamePrompt:
		st.NamePrompt, st.PromptMaxLength = "名前入力", 8
	case panelConfirm:
		st.NamePrompt = s.panel.prompt
	}
	if s.infoVisible && s.infoDay >= 0 {
		// The information plate is a scenario overlay (the host never draws
		// it, but the date is still useful telemetry); State.Scene is the
		// protocol's free numeric slot for it.
		st.Scene = uint32(s.infoDay)
	}
	return st
}

func (s *Session) Text() core.TextState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return core.TextState{Speaker: s.message.speaker, Text: s.message.text, Awaiting: uint32(s.step)}
}

func (s *Session) Audio() []core.AudioEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.mix.pending
	s.mix.pending = nil
	return out
}

func (s *Session) TextList() []core.TextUnit {
	s.mu.Lock()
	defer s.mu.Unlock()
	// The host's backlog overlay is off for dxlib (the engine has its own
	// 回想 screen), but TextList is still the brand-agnostic transcript the
	// host may show elsewhere; it returns the in-memory history.
	var text []core.TextUnit
	for i, h := range s.history {
		text = append(text, core.TextUnit{ID: fmt.Sprint(i), File: h.note.VM.FileName, Text: h.line})
	}
	return text
}
