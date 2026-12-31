package session

import (
	"slices"
	"kizuna/enginego/brand/softpal/vm"
	"kizuna/enginego/core"
)

// Text returns the current ADV line (core.Engine).
func (s *Session) Text() core.TextState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return core.TextState{}
	}
	awaiting := uint32(0)
	if s.step == core.StepAwaitInput {
		awaiting = 1
	}
	return core.TextState{Speaker: s.machine.Text.Name, Text: s.machine.Text.Body, Awaiting: awaiting}
}

// State returns the per-frame script snapshot (core.Engine).
func (s *Session) State() core.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := core.State{MessageWindowVisible: true}
	if s.machine == nil {
		return st
	}
	st.PC = s.machine.PC
	if s.machine.AutoMode {
		st.PlaybackModes |= core.PlaybackModeAuto
	}
	if s.machine.SkipEnabled {
		st.PlaybackModes |= core.PlaybackModeSkip
	}
	// The engine owns the ADV window even during the empty first reveal
	// frame and when the script hides it. Run count is not a UI mode switch.
	st.EngineMessageWindow = true
	st.MessageWindowVisible = s.machine.Text.Visible
	st.Animating = s.machine.VisualAnimating() ||
		s.transition != nil && s.totalMS-s.transition.started < s.transition.duration
	if s.hasWait {
		st.WaitMs = 1
	}
	if s.hasWait && s.waiting.Kind == vm.WaitTime {
		st.WaitMs = uint32(s.waiting.N)
	}
	return st
}

// Choices returns the active select menu (core.Engine).
func (s *Session) Choices() []core.Choice {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil || !s.machine.Select.Active {
		return nil
	}
	options := s.machine.Select.Options
	out := make([]core.Choice, len(options))
	for i, opt := range options {
		out[i] = core.Choice{Name: opt.Text, Value: int32(opt.Target), Disabled: opt.Flags&2 == 0}
	}
	return out
}

// TextRuns returns the laid-out ADV runs collected on the last pump. The VM
// owns the layout; the host only rasterizes glyphs at the given baseline.
func (s *Session) TextRuns() []core.TextRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.textRuns) == 0 {
		return nil
	}
	out := make([]core.TextRun, len(s.textRuns))
	copy(out, s.textRuns)
	if s.machine != nil {
		dx, dy := s.machine.Effects.ShakeOffset(s.totalMS)
		for i := range out {
			out[i].X += dx
			out[i].Y += dy
		}
	}
	return out
}

// TextList exposes the backlog records for translation tooling.
func (s *Session) TextList() []core.TextUnit {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return nil
	}
	records := s.machine.History.Records()
	out := make([]core.TextUnit, 0, len(records))
	for i, rec := range records {
		text := rec.Body
		if rec.Name != "" {
			text = rec.Name + "\n" + text
		}
		out = append(out, core.TextUnit{ID: itoa(i), Text: text})
	}
	return out
}

// Audio drains the audio commands queued by the VM since the last call.
func (s *Session) Audio() []core.AudioEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.audioOut) == 0 {
		return nil
	}
	out := s.audioOut
	s.audioOut = nil
	return out
}

// Scenes is empty for SoftPAL: scene browsing is script-driven, not a table.
func (s *Session) Scenes() []core.Scene { return nil }

// Slots reports the save slots the scripts know about.
func (s *Session) Slots() []core.Slot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return nil
	}
	slots := s.machine.Save.Slots
	out := make([]core.Slot, 0, len(slots))
	for _, slot := range slots {
		out = append(out, core.Slot{
			Index:  uint32(slot.Index),
			Title:  slot.Title,
			Exists: slot.Exists,
		})
	}
	return out
}

// collectLocked refreshes text runs and audio events from the machine. It is
// called at the end of every pump so the host always reads a snapshot that
// matches the last executed VM slice.
func (s *Session) collectLocked() {
	s.textRuns = s.textRuns[:0]
	s.bitmapRuns = s.bitmapRuns[:0]
	if s.machine == nil {
		return
	}
	s.machine.SyncHistoryIcons(&s.assets)
	if history, active := s.machine.HistoryTextRuns(); active {
		for _, line := range history {
			s.collectLineLocked(line)
		}
	} else {
		for _, line := range s.machine.ADVTextRuns() {
			s.collectLineLocked(line)
		}
	}
	hasSpriteText := false
	for _, sprite := range s.machine.Sprites.Slots() {
		if sprite != nil && sprite.Visible && sprite.Text != "" {
			hasSpriteText = true
			break
		}
	}
	if hasSpriteText {
		slots := s.machine.SceneSprites()
		ids := make([]int32, 0, len(slots))
		for id := range slots {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			sprite := slots[id]
			if sprite.Visible && sprite.Text != "" {
				s.collectLineLocked(vm.TextLine{
					Text: sprite.Text, X: sprite.X, Y: sprite.Y, Size: s.machine.Font.Size,
					Color: s.machine.Text.Color, Outline: s.machine.Text.EffectColor,
					Depth: sprite.Priority-sprite.Z, HasDepth: true,
				})
			}
		}
	}
	_, labels := s.machine.SelectVisuals()
	for _, line := range labels {
		s.collectLineLocked(line)
	}
	s.collectAudioLocked()
}

func (s *Session) collectLineLocked(line vm.TextLine) {
	// Render PAL text into the same ordered surface stream when a game
	// bitmap font or a supported system outline is available.
	probe := line
	probe.ClipWidth, probe.RevealBands = 0, nil
	if _, ok := s.bitmapLineLocked(probe); ok {
		s.bitmapRuns = append(s.bitmapRuns, line)
	} else {
		run := textRunOf(line)
		run.Order = s.machine.ADVDepth()
		if s.machine.HistoryActive() {
			run.Order = s.machine.HistoryDepth()
		}
		if line.HasDepth {
			run.Order = line.Depth
		}
		s.textRuns = append(s.textRuns, run)
	}
}

// textRunOf converts one VM line into the host's run struct.
func textRunOf(line vm.TextLine) core.TextRun {
	run := core.TextRun{
		Text:  line.Text,
		X:     line.X,
		Y:     line.Y,
		Size:  line.Size,
		Color: line.Color,
		Bold:  line.Bold,
		Align: core.TextRunTopAligned,
		Alpha: float32(line.Opacity)/255,
		HasAlpha: line.HasOpacity,
		ClipWidth: line.ClipWidth,
	}
	if len(line.RevealBands) != 0 {
		mask := &core.TextRevealMask{Bands: make([]core.TextRevealBand, 0, len(line.RevealBands))}
		for _, band := range line.RevealBands {
			if band.Right > band.Left {
				mask.Bands = append(mask.Bands, core.TextRevealBand{
					Left: band.Left, Right: band.Right, Opacity: band.Opacity,
				})
			}
		}
		run.RevealMask = mask
	}
	if line.Outline != 0 {
		run.Outline = line.Outline
		run.StrokeColor = line.Outline
	}
	if line.Size > 0 {
		run.Width = line.Size * 40
	}
	return run
}

// itoa is a tiny dependency-free index formatter used for text ids.
func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	neg := v < 0
	if neg {
		v = -v
	}
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
