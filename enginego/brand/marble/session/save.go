package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"strconv"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"

	"kizuna/enginego/brand/marble/persist"
	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
	"kizuna/enginego/core"
)

const (
	manualSlots     = 60
	quickSlot       = 99
	maxHistory      = 1024
	checkpointLimit = 96
)

type options struct {
	Fullscreen       bool
	GraphicSpeed     int
	TextSpeed        int
	AutoSpeed        int
	RightClick       int
	Wheel            int
	SwapModifiers    bool
	SkipUnread       bool
	CeaseSkip        bool
	SaveMemory       bool
	SuppressEffects  bool
	SoundEnabled     [3]bool // music, effects, voice
	Volume           [4]int  // master, then music, effects and voice
	StopVoiceOnClick bool
	FontBold         bool
	FontSize         int
	FontSmoothing    int
	TextBackground   uint32
	Names            [2]string
	FontFamily       int
	MaleVoice        bool
	SEDetail         [5]bool
}

func defaultOptions() options {
	return options{
		GraphicSpeed: 2, TextSpeed: 2, AutoSpeed: 50,
		CeaseSkip: true, SaveMemory: true, MaleVoice: true,
		SoundEnabled: [3]bool{true, true, true}, Volume: [4]int{100, 100, 100, 100},
		SEDetail:         [5]bool{true, true, true, true, true},
		StopVoiceOnClick: true, FontSize: 22, TextBackground: 0xa0000000,
		Names: [2]string{"想念", "琢磨"},
	}
}

type globalState struct {
	Options     options
	Flags       map[string]script.Value
	Read        map[string]bool
	Images      map[string]bool
	Clears      int
	LastSlot    uint32
	Routes      []routeRecord
	SceneVisits map[string]bool
}

func newGlobal() globalState {
	g := globalState{Options: defaultOptions()}
	g.init()
	return g
}

func (g *globalState) init() {
	if g.Flags == nil {
		g.Flags = make(map[string]script.Value)
	}
	if g.Read == nil {
		g.Read = make(map[string]bool)
	}
	if g.Images == nil {
		g.Images = make(map[string]bool)
	}
	if g.SceneVisits == nil {
		g.SceneVisits = make(map[string]bool)
	}
	if len(g.Routes) > maxRoutes {
		g.Routes = g.Routes[len(g.Routes)-maxRoutes:]
	}
	for i := range g.Routes {
		g.Routes[i].Inputs = g.Routes[i].Inputs[:min(maxRouteInputs, len(g.Routes[i].Inputs))]
	}
	g.Options.GraphicSpeed = min(max(0, g.Options.GraphicSpeed), 4)
	g.Options.TextSpeed = min(max(0, g.Options.TextSpeed), 4)
	g.Options.AutoSpeed = min(max(0, g.Options.AutoSpeed), 100)
	g.Options.FontSize = min(max(18, g.Options.FontSize), 24)
	for i, v := range g.Options.Volume {
		g.Options.Volume[i] = min(max(0, v), 100)
	}
}

func (s *Session) settings() *options { return &s.global.Options }

func (s *Session) importNativeProgress() {
	old, err := persist.ImportNativeProgress(s.root)
	if err != nil {
		core.Logf("marble: cannot import legacy progress: %v", err)
		return
	}
	s.native = old
	for i := 0; i < 1000; i++ {
		if persist.HasBit(old.Flags[:], i) {
			s.global.Flags[fmt.Sprintf("E%03d", i)] = script.IntValue(1)
		}
	}
}

func (s *Session) importNativeViewed() {
	// View bits belong to entries in the original gallery table. Archive
	// placement and host-side sorting do not change their ordinals.
	for _, entry := range galleryViewedEntries(s.galleries) {
		if persist.HasBit(s.native.Viewed[:], entry.Bit) {
			s.global.Images[galleryId(entry.Name)] = true
		}
	}
}

func messageKey(m message) string {
	if m.Mark > 0 {
		return strconv.Itoa(m.Mark)
	}
	return strings.ToLower(m.File) + ":" + strconv.Itoa(m.Offset)
}

func (s *Session) writeProgress() error {
	if s.vm == nil || !s.globalDirty {
		return nil
	}
	for name, value := range s.vm.Flags() {
		if strings.HasPrefix(strings.ToUpper(name), "E") && value.Int != 0 {
			s.global.Flags[name] = value
		}
	}
	if err := s.store.WriteGlobal(s.global); err != nil {
		return err
	}
	if err := s.saveNativeProgress(); err != nil {
		// Portable state has already been saved. Leave the progress dirty so a
		// later save can retry writing the compatibility copy.
		core.Logf("marble: native progress export: %v", err)
		return nil
	}
	s.globalDirty = false
	return nil
}

func (s *Session) unlockGraphic(name string) {
	name = strings.ToUpper(name)
	if !s.global.Images[name] {
		s.global.Images[name] = true
		s.globalDirty = true
	}
}

type position struct {
	VM                          script.State
	Visual                      picture
	Message                     message
	Page                        []message
	PageSpeaker                 string
	Step                        core.Step
	Selection                   selection
	MessageOpen, Hidden, Unread bool
	MessageAtTop                bool
	TextMode                    int
	Bgm, LastVoice, Caption     string
	BgmStopAt                   time.Duration
	Route                       *routeRecord
	Clock                       time.Duration
	Reveal                      int
	GlyphCue                    int
	TextCueWaitBase             time.Duration
	TextCueWaiting              bool
	NextGlyph                   time.Duration
	WaitUntil                   time.Duration
	WaitVoice, StopOnInput      bool
	ChoicePreset                [3]int
}

type slotState struct {
	Position position
	History  []message
}

type checkpoint struct {
	Position position
	History  int
}

func (s *Session) position() position {
	v := s.visual
	v.Scene = v.Scene.Clone()
	v.Objects = v.Objects.clone()
	v.Transition.Before = v.Transition.Before.Clone()
	step := s.step
	if s.ui.kind != panelNone {
		step = s.ui.previous
	}
	var recording *routeRecord
	if r := s.routeRecord; r != nil {
		recording = &routeRecord{Inputs: append([]routeInput(nil), r.Inputs...), Title: r.Title, Start: r.Start}
	}
	return position{
		VM: s.vm.Snapshot(), Visual: v, Message: s.message,
		Page: append([]message(nil), s.page...), PageSpeaker: s.pageSpeaker,
		Step: step, Selection: s.selection, MessageOpen: s.messageOpen, Hidden: s.hidden,
		MessageAtTop: s.messageAtTop, TextMode: s.textMode,
		Unread: s.unread, Bgm: s.bgm, LastVoice: s.lastVoice, Caption: s.caption, BgmStopAt: s.bgmStopAt, Route: recording,
		Clock: s.clock.now, Reveal: s.reveal, NextGlyph: s.nextGlyph, WaitUntil: s.waitUntil,
		GlyphCue: s.glyphCue, TextCueWaitBase: s.textCueWaitBase, TextCueWaiting: s.textCueWaitBase >= 0,
		WaitVoice: s.waitVoice, StopOnInput: s.stopOnInput, ChoicePreset: s.choicePreset,
	}
}

func (s *Session) restore(p position) error {
	if p.Step < core.StepContinue || p.Step > core.StepAwaitTitle || p.Step == core.StepAwaitName ||
		len(p.Visual.Scene.Layers) > 128 || len(p.Visual.Transition.Before.Layers) > 128 || len(p.Page) > 64 ||
		len(p.Selection.Rows) > 128 || len(p.Selection.Hot) > 128 || len(p.Visual.Animation.Frames) > 128 || len(p.Visual.Animation.Order) > 128 ||
		p.Route != nil && len(p.Route.Inputs) > maxRouteInputs || !p.Visual.Objects.valid() {
		return fmt.Errorf("marble: invalid save position")
	}
	for _, index := range p.Visual.Animation.Order {
		if index < 0 || index >= len(p.Visual.Animation.Frames) {
			return fmt.Errorf("marble: invalid save animation frame %d", index)
		}
	}
	if p.Visual.Animation.Index < -1 || (len(p.Visual.Animation.Order) > 0 && p.Visual.Animation.Index >= len(p.Visual.Animation.Order)) {
		return fmt.Errorf("marble: invalid save animation position")
	}
	if p.Selection.Title {
		for _, row := range p.Selection.Rows {
			if row.Index < 0 || row.Index >= len(p.Selection.Hot) {
				return fmt.Errorf("marble: invalid saved title hotspot")
			}
		}
	}
	// Build a replacement interpreter, then publish it. A failed Restore must
	// not leave half of a corrupt slot on top of the position the player had.
	vm := script.New(s.scriptBytes)
	if err := vm.Restore(p.VM); err != nil {
		return err
	}
	for name, value := range s.global.Flags {
		vm.SetVar(name, value) // original global unlock bits outlive a save slot
	}
	now := s.clock.now
	delta := now - p.Clock
	p.Visual.Objects = p.Visual.Objects.clone()
	p.Visual.Objects.shiftClock(delta)
	if p.WaitUntil != 0 {
		p.WaitUntil += delta
	}
	if p.Visual.Transition.Duration != 0 {
		p.Visual.Transition.At += delta
	}
	if p.Visual.ProgramEffect.Length != 0 {
		p.Visual.ProgramEffect.At += delta
	}
	if p.Visual.Animation.Interval != 0 {
		p.Visual.Animation.At += delta
	}
	if p.Visual.Shake.Duration != 0 {
		p.Visual.Shake.At += delta
	}
	if p.Visual.FlashUntil != 0 {
		p.Visual.FlashUntil += delta
	}
	if p.Bgm != "" {
		if _, err := s.materializeMusic(p.Bgm); err != nil {
			return err
		}
	}
	s.clearClip()
	s.clearClipStill()
	s.moviePath = ""
	s.releasedEffects()
	s.vm, s.visual, s.message, s.page, s.pageSpeaker = vm, p.Visual, p.Message, p.Page, p.PageSpeaker
	s.step, s.selection = p.Step, p.Selection
	s.messageOpen, s.hidden, s.unread = p.MessageOpen, p.Hidden, p.Unread
	s.messageAtTop, s.textMode = p.MessageAtTop, p.TextMode
	s.waitUntil, s.waitVoice, s.stopOnInput = p.WaitUntil, p.WaitVoice, p.StopOnInput
	s.glyphs = glyphCount(p.Message.Text)
	s.glyphCues = graphicCues(p.Message.Text)
	s.glyphCue = min(len(s.glyphCues), max(0, p.GlyphCue))
	s.textCueWaitBase = -1
	if p.TextCueWaiting && p.Step == core.StepWait {
		s.textCueWaitBase = max(0, p.TextCueWaitBase+delta)
	}
	s.reveal = min(max(0, p.Reveal), s.glyphs)
	s.revealRequested = 0
	s.cursorFrame = -1
	s.nextGlyph, s.advanceAt = max(now, p.NextGlyph+delta), 0
	s.lastVoice, s.caption, s.choicePreset = p.LastVoice, p.Caption, p.ChoicePreset
	s.routeRecord = nil
	if r := p.Route; r != nil {
		s.routeRecord = &routeRecord{Inputs: append([]routeInput(nil), r.Inputs...), Title: r.Title, Start: r.Start}
	}
	s.ui, s.keyboardItem = panelState{}, -1
	s.cutAudio()
	if p.Bgm != "" {
		if err := s.startMusic(p.Bgm); err != nil {
			return err
		}
		if remaining := p.BgmStopAt - p.Clock; p.BgmStopAt != 0 && remaining > 0 && remaining < 10*time.Minute {
			s.bgmStopAt = now + remaining
			s.emit(core.AudioEvent{Kind: audioFade, Frames: uint32((remaining*60 + time.Second - 1) / time.Second)}, channelMusic)
		}
	}
	s.dirty()
	return nil
}

func (s *Session) rememberCheckpoint() {
	if !s.canSave() {
		return
	}
	if len(s.checkpoints) == checkpointLimit {
		copy(s.checkpoints, s.checkpoints[1:])
		s.checkpoints = s.checkpoints[:len(s.checkpoints)-1]
	}
	s.checkpoints = append(s.checkpoints, checkpoint{Position: s.position(), History: len(s.history)})
	s.checkpointIndex = len(s.checkpoints) - 1
}

func (s *Session) rewind(delta int) error {
	if len(s.checkpoints) == 0 || s.ui.kind != panelNone {
		return nil
	}
	i := min(max(0, s.checkpointIndex+delta), len(s.checkpoints)-1)
	if i == s.checkpointIndex {
		return nil
	}
	p := s.checkpoints[i]
	if err := s.restore(p.Position); err != nil {
		return err
	}
	s.checkpointIndex = i
	s.revealAll()
	return nil
}

func (s *Session) discardForward() {
	i := s.checkpointIndex
	if i < 0 || i >= len(s.checkpoints)-1 {
		return
	}
	n := min(len(s.history), s.checkpoints[i].History)
	s.history = s.history[:n]
	s.checkpoints = s.checkpoints[:i+1]
}

func (s *Session) canSave() bool {
	frame := s.step
	if s.ui.kind == panelMenu || s.ui.kind == panelSlots || s.ui.kind == panelConfirm {
		frame = s.ui.previous
	} else if s.ui.kind != panelNone {
		return false
	}
	return s.vm != nil && s.reg("S000") == 0 && s.replay == nil && s.clip.stream == nil && s.moviePath == "" &&
		frame != core.StepFaulted && frame != core.StepFinished
}

func (s *Session) Save(slot uint32, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked(slot, title)
}

func (s *Session) saveLocked(slot uint32, title string) error {
	if !s.canSave() || !validSlot(slot) {
		return fmt.Errorf("marble: cannot save slot %d at this position", slot)
	}
	if title == "" {
		title = s.caption
		if title == "" {
			title = s.vm.File()
		}
	}
	b, err := json.Marshal(slotState{s.position(), append([]message(nil), s.history...)})
	if err != nil {
		return err
	}
	// The thumbnail excludes the save/load sheet itself. It belongs to the
	// state being saved, even when a confirmation is currently drawn on top.
	img, err := s.render.Raster(s.sceneAt())
	if err != nil {
		return err
	}
	thumb := image.NewRGBA(image.Rect(0, 0, 160, 120))
	xdraw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), img, img.Bounds(), xdraw.Src, nil)
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, thumb); err != nil {
		return err
	}
	rec := persist.Record{Title: title, Speaker: s.message.Speaker, Text: displayText(s.message.Text), Thumb: pngData.Bytes(), Data: b}
	if err := s.store.Write(slot, rec); err != nil {
		return err
	}
	if err := s.saveNativeSlot(slot, title, thumb); err != nil {
		core.Logf("marble: native slot %d export: %v", slot, err)
	}
	s.forgetThumbnails()
	if slot != quickSlot {
		s.global.LastSlot = slot
	}
	s.globalDirty = true
	return s.writeProgress()
}

func (s *Session) Load(slot uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked(slot)
}

func (s *Session) loadLocked(slot uint32) (core.Step, error) {
	if s.vm == nil || !validSlot(slot) {
		return s.step, fmt.Errorf("marble: invalid slot %d", slot)
	}
	rec, err := s.store.Read(slot)
	if errors.Is(err, os.ErrNotExist) {
		native, nativeErr := s.nativeSlot(slot)
		if nativeErr != nil {
			return s.step, portableOrNativeError(err, nativeErr)
		}
		step, err := s.loadNativePosition(native)
		if err != nil || step == core.StepFaulted {
			return step, err
		}
		s.global.LastSlot, s.globalDirty = slot, true
		return step, s.writeProgress()
	}
	if err != nil {
		return s.step, err
	}
	var saved slotState
	if err = json.Unmarshal(rec.Data, &saved); err != nil {
		return s.step, err
	}
	if len(saved.History) > maxHistory {
		return s.step, fmt.Errorf("marble: invalid backlog in slot %d", slot)
	}
	if err = s.restore(saved.Position); err != nil {
		return s.step, err
	}
	s.history, s.checkpoints = saved.History, nil
	s.rememberCheckpoint()
	s.global.LastSlot, s.globalDirty = slot, true
	return s.step, s.writeProgress()
}

func (s *Session) Slots() []core.Slot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return nil
	}
	indices := make([]uint32, manualSlots+1)
	for i := range manualSlots {
		indices[i] = uint32(i + 1)
	}
	indices[manualSlots] = quickSlot
	records := s.store.Slots(indices)
	for i := range records {
		if records[i].Exists || s.store.Exists(records[i].Index) {
			continue
		}
		if src, err := s.nativeSlot(records[i].Index); err == nil {
			records[i].Title, records[i].Summary = src.Title, src.Summary
			records[i].SavedAt, records[i].Exists = src.SavedAt.Format(time.RFC3339), true
		}
	}
	return records
}

func validSlot(slot uint32) bool {
	return slot == quickSlot || slot > 0 && slot <= manualSlots
}

func (s *Session) PreviewSlot(slot uint32) (core.SlotPreview, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || !validSlot(slot) {
		return core.SlotPreview{}, false
	}
	rec, err := s.store.Read(slot)
	if errors.Is(err, os.ErrNotExist) {
		src, err := s.nativeSlot(slot)
		if err != nil {
			return core.SlotPreview{}, false
		}
		return core.SlotPreview{SavedAt: src.SavedAt.Format(time.RFC3339), Summary: src.Summary, Text: src.Summary, Thumb: slotFrame(src.Thumb)}, true
	}
	if err != nil {
		return core.SlotPreview{}, false
	}
	return core.SlotPreview{SavedAt: rec.SavedAt.Format(time.RFC3339), Summary: rec.Text, Text: rec.Text, Speaker: rec.Speaker,
		Thumb: slotFrame(slotBitmap(rec.Thumb))}, true
}

func slotBitmap(thumb []byte) image.Image {
	r := bytes.NewReader(thumb)
	cfg, err := png.DecodeConfig(r)
	if err != nil || cfg.Width != 160 || cfg.Height != 120 {
		return nil
	}
	_, _ = r.Seek(0, 0)
	img, err := png.Decode(r)
	if err != nil {
		return nil
	}
	return img
}

func slotFrame(img image.Image) core.Frame {
	if img == nil {
		return core.Frame{}
	}
	px := make([]byte, 160*120*4)
	stage.EncodeBGRA(px, img)
	return core.Frame{Width: 160, Height: 120, Pixels: px}
}
