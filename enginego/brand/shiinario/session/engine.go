package session

import (
	"cmp"
	"slices"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	runtime "kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/core"
)

const slotCount = 20

// Start runs the first SCN frame. LoadBootModule only prepares slot 0, matching
// OpenShiina's rule that os_create loads the script but does not execute it.
func (s *Session) Start(entry uint32) (core.Step, error) {
	_ = entry // ShiinaRio's boot script is selected by RIO.INI, not a scene index.
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	s.started = true
	s.startTime = time.Now()
	core.Logf("shiinario: start (boot script running)")
	return s.runFrameLocked()
}

func (s *Session) Run(budget uint32) (core.Step, error) {
	_ = budget // The machine owns its per-round budget and frame pacing.
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	return s.runFrameLocked()
}

func (s *Session) runFrameLocked() (core.Step, error) {
	if s.pendingDialog != nil {
		return core.StepAwaitName, nil
	}
	result, err := s.machine.RunFrame()
	if result.Frame.Pixels != nil {
		// Keep the presented frame even on error: RunFrame presents the
		// display surface before returning the fault, and the player must
		// show it instead of staying on an empty (black) seed.
		s.frame = result.Frame
	}
	if err != nil {
		if s.lastErr != err.Error() {
			// First occurrence of each distinct fault: this is the line
			// that explains a black screen in engine.log.
			core.Logf("shiinario: frame fault: %v", err)
		}
		s.lastErr = err.Error()
		s.step = core.StepFaulted
		return s.step, err
	}
	s.step = result.CurrentStep
	if s.pendingDialog != nil {
		s.step = core.StepAwaitName
	}
	if result.Quit {
		s.step = core.StepFinished
	}
	s.frameCounter++
	// A frame that ends with no running task and no quit is the black-screen
	// signature (boot script ended itself, e.g. at an error dialog's end):
	// the step stays Continue because timer/click slots may still restart a
	// task, but say it once instead of spinning silently forever.
	if !result.Quit && s.machine.Tasks().ActiveCount() == 0 && !s.deadLogged {
		s.deadLogged = true
		dbg := s.machine.DebugState()
		core.Logf("shiinario: no running tasks after frame=%d last=%s op=%04X paints=%d (script ended without quit; last error dialog lines above say why)",
			s.frameCounter, dbg.Module, dbg.LastOpcode, dbg.Paints)
	}
	if s.frameCounter == 1 || s.frameCounter%60 == 0 {
		// Periodic triage line: where execution sits, whether surfaces hold
		// pixels, and what the machine is waiting on. This is what
		// distinguishes "script stuck before drawing" from "drew but did
		// not present" in engine.log.
		dbg := s.machine.DebugState()
		core.Logf("shiinario: frame=%d gen=%d paints=%d last=%s op=%04X slot=%d wait=%d sleep=%d movie=%d tasks=%d textPending=%d surf0=%d surf1=%d step=%d",
			s.frameCounter, dbg.FrameGen, dbg.Paints, dbg.Module, dbg.LastOpcode, dbg.LastSlot,
			dbg.Wait, dbg.SleepMS, dbg.ActiveMovie, dbg.RunningTasks, dbg.TextPending,
			dbg.Surface0Bytes, dbg.Surface1Bytes, s.step)
	}
	return s.step, nil
}

func (s *Session) ensureOpen() error {
	if s.disposed {
		return errClosed
	}
	if !s.opened || s.machine == nil {
		return errNotOpen
	}
	return nil
}

// Advance is the shared auto/skip action. It creates one left-button down edge;
// the matching up edge is queued after the frame so SCN polling can observe both.
func (s *Session) Advance() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	s.postPointerLocked(runtime.InputMouseDown, 1, s.mouseX, s.mouseY)
	step, err := s.runFrameLocked()
	s.postPointerLocked(runtime.InputMouseUp, 1, s.mouseX, s.mouseY)
	return step, err
}

// Choose is unused by ShiinaRio: choices are scene sprites hit through Pointer.
func (s *Session) Choose(index uint32) (core.Step, error) {
	_ = index
	return s.Advance()
}

// Pointer updates the game-coordinate mouse state and advances only on button
// edges. A tap is one script frame with the button down; release is visible on
// the following input poll, matching DirectInput's edge-triggered scripts.
func (s *Session) Pointer(op uint32, x, y int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	s.mouseX, s.mouseY = int(x), int(y)
	s.machine.PostInput(runtime.InputEvent{Kind: runtime.InputMouseMove, X: int(x), Y: int(y)})
	switch op {
	case 0, 5, 6: // move, cancel-map, drag: update position only
		return s.step, nil
	case 1:
		s.postPointerLocked(runtime.InputMouseDown, 1, int(x), int(y))
		return s.runFrameLocked()
	case 2:
		s.postPointerLocked(runtime.InputMouseUp, 1, int(x), int(y))
		return s.runFrameLocked()
	case 3:
		s.postPointerLocked(runtime.InputMouseDown, 1, int(x), int(y))
		step, err := s.runFrameLocked()
		s.postPointerLocked(runtime.InputMouseUp, 1, int(x), int(y))
		return step, err
	case 4:
		s.postPointerLocked(runtime.InputMouseDown, 2, int(x), int(y))
		step, err := s.runFrameLocked()
		s.postPointerLocked(runtime.InputMouseUp, 2, int(x), int(y))
		return step, err
	default:
		return s.step, nil
	}
}

func (s *Session) postPointerLocked(kind runtime.InputKind, button, x, y int) {
	if kind == runtime.InputMouseDown {
		s.buttons |= button
	} else if kind == runtime.InputMouseUp {
		s.buttons &^= button
	}
	// Window message callbacks can poll host button state synchronously.
	s.machine.PostInput(runtime.InputEvent{Kind: kind, Button: button, X: x, Y: y})
}

func (s *Session) PressKey(code uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	key := int(code)
	s.keys[key] = true
	s.machine.PostInput(runtime.InputEvent{Kind: runtime.InputKeyDown, Key: key})
	step, err := s.runFrameLocked()
	delete(s.keys, key)
	s.machine.PostInput(runtime.InputEvent{Kind: runtime.InputKeyUp, Key: key})
	return step, err
}

func (s *Session) Wheel(delta int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	s.machine.PostWheel(int(delta))
	return s.runFrameLocked()
}

// RunPlaybackFrame combines one display-tick input and one engine frame so the
// Flutter ticker does not queue a separate input RPC behind a long SCN round.
func (s *Session) RunPlaybackFrame(input core.PlaybackInput, auto, skip bool) (core.Step, bool, error) {
	_ = auto
	_ = skip // Scene-level auto/skip flags are read from the script's own settings.
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, false, err
	}
	switch input.Kind {
	case core.PlaybackPointer:
		s.mouseX, s.mouseY = int(input.X), int(input.Y)
		s.machine.PostInput(runtime.InputEvent{Kind: runtime.InputMouseMove, X: int(input.X), Y: int(input.Y)})
		switch input.PointerOp {
		case 1:
			s.postPointerLocked(runtime.InputMouseDown, 1, int(input.X), int(input.Y))
		case 2:
			s.postPointerLocked(runtime.InputMouseUp, 1, int(input.X), int(input.Y))
		case 3:
			s.postPointerLocked(runtime.InputMouseDown, 1, int(input.X), int(input.Y))
		case 4:
			s.postPointerLocked(runtime.InputMouseDown, 2, int(input.X), int(input.Y))
		}
	case core.PlaybackKey:
		key := int(input.Key)
		s.keys[key] = true
		s.machine.PostInput(runtime.InputEvent{Kind: runtime.InputKeyDown, Key: key})
	case core.PlaybackWheel:
		s.machine.PostWheel(int(input.Wheel))
	case core.PlaybackReleaseAll:
		for key := range s.keys {
			delete(s.keys, key)
			s.machine.PostInput(runtime.InputEvent{Kind: runtime.InputKeyUp, Key: key})
		}
		if s.buttons != 0 {
			s.postPointerLocked(runtime.InputMouseUp, s.buttons, s.mouseX, s.mouseY)
		}
		if input.PausedMS != 0 {
			s.startTime = s.startTime.Add(-time.Duration(input.PausedMS) * time.Millisecond)
		}
	case core.PlaybackAdvance:
		s.postPointerLocked(runtime.InputMouseDown, 1, s.mouseX, s.mouseY)
	}
	step, err := s.runFrameLocked()
	if input.Kind == core.PlaybackPointer && (input.PointerOp == 3 || input.PointerOp == 4) {
		button := 1
		if input.PointerOp == 4 {
			button = 2
		}
		s.postPointerLocked(runtime.InputMouseUp, button, int(input.X), int(input.Y))
	}
	if input.Kind == core.PlaybackKey {
		key := int(input.Key)
		delete(s.keys, key)
		s.machine.PostInput(runtime.InputEvent{Kind: runtime.InputKeyUp, Key: key})
	}
	if input.Kind == core.PlaybackAdvance {
		s.postPointerLocked(runtime.InputMouseUp, 1, s.mouseX, s.mouseY)
	}
	return step, true, err
}

func (s *Session) Scenes() []core.Scene {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.data == nil {
		return nil
	}
	names := s.data.Names(".SCN")
	out := make([]core.Scene, 0, len(names))
	for index, name := range names {
		out = append(out, core.Scene{ID: uint32(index), Name: name, Title: name})
	}
	return out
}

func (s *Session) Slots() []core.Slot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.setup.SaveFolder == "" {
		return nil
	}
	out := make([]core.Slot, slotCount)
	for slot := range out {
		info := core.Slot{Index: uint32(slot), Title: fmt.Sprintf("Slot %02d", slot+1)}
		if save, ok := s.readSlotLocked(uint32(slot)); ok {
			info.Exists = true
			info.SavedAt = save.SavedAt.Format(time.RFC3339)
			info.Summary = save.Title
			if info.Summary == "" {
				info.Summary = save.SavedAt.Format("2006-01-02 15:04")
			}
		}
		out[slot] = info
	}
	return out
}

func (s *Session) Save(slot uint32, title string) error {
	return s.SaveWithMedia(slot, title, nil, nil)
}

func (s *Session) SaveWithMedia(slot uint32, title string, audio []core.AudioPosition, movies []core.PlaybackMoviePosition) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return err
	}
	if slot >= slotCount {
		return fmt.Errorf("shiinario: save slot %d out of range", slot)
	}
	snapshot, err := json.Marshal(s.machine.Snapshot())
	if err != nil {
		return err
	}
	media, err := s.captureMedia(audio, movies)
	if err != nil {
		return err
	}
	envelope := slotEnvelope{Version: 1, Title: title, SavedAt: time.Now(), Snapshot: snapshot, Media: media}
	data, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	return s.WriteSaveFile(slotFilename(slot), data)
}

func (s *Session) Load(slot uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	save, ok := s.readSlotLocked(slot)
	if !ok {
		return s.step, fmt.Errorf("shiinario: save slot %d is empty", slot)
	}
	var snapshot runtime.Snapshot
	if err := json.Unmarshal(save.Snapshot, &snapshot); err != nil {
		return core.StepFaulted, err
	}
	if err := s.machine.Restore(snapshot); err != nil {
		return core.StepFaulted, err
	}
	s.pendingDialog = nil
	// The slot dialog releases the old timeline's input, including a press
	// the previous frame accepted before Flutter opened the dialog.
	if s.buttons != 0 {
		s.postPointerLocked(runtime.InputMouseUp, s.buttons, s.mouseX, s.mouseY)
	}
	for key := range s.keys {
		delete(s.keys, key)
		s.machine.PostInput(runtime.InputEvent{Kind: runtime.InputKeyUp, Key: key})
	}
	s.restoreMedia(save.Media)
	s.started = true
	// Frame buffers are reused. The next Compose must copy the restored pixels
	// even when it receives the same host pointer as the frame before load.
	s.lastComposedGen = 0
	s.lastComposeAddr = 0
	s.lastComposeLen = 0
	return s.runFrameLocked()
}

type slotEnvelope struct {
	Version  int             `json:"version"`
	Title    string          `json:"title"`
	SavedAt  time.Time       `json:"savedAt"`
	Snapshot json.RawMessage `json:"snapshot"`
	Media *slotMedia `json:"media,omitempty"`
}

func slotFilename(slot uint32) string { return fmt.Sprintf(".kizuna-slot-%03d.json", slot) }

func (s *Session) readSlotLocked(slot uint32) (slotEnvelope, bool) {
	if slot >= slotCount {
		return slotEnvelope{}, false
	}
	path := filepath.Join(s.setup.SaveFolder, slotFilename(slot))
	data, err := os.ReadFile(path)
	if err != nil {
		return slotEnvelope{}, false
	}
	var save slotEnvelope
	if json.Unmarshal(data, &save) != nil || save.Version != 1 || len(save.Snapshot) == 0 {
		return slotEnvelope{}, false
	}
	return save, true
}

func (s *Session) Text() core.TextState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.textRuns) == 0 {
		return core.TextState{}
	}
	var text strings.Builder
	for i := range s.textRuns {
		if s.textRuns[i].Text != "" {
			text.WriteString(s.textRuns[i].Text)
		}
	}
	return core.TextState{Text: text.String()}
}

func (s *Session) TextRuns() []core.TextRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]core.TextRun(nil), s.textRuns...)
}

func (s *Session) Choices() []core.Choice { return nil }

func (s *Session) State() core.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return core.State{}
	}
	state := s.machine.State()
	state.EngineMessageWindow = true
	state.MessageWindowVisible = state.MessageWindowVisible || len(s.textRuns) > 0
	if s.pendingDialog != nil {
		state.AwaitingName = true
		state.PromptIsYesNo = true
		state.EnginePrompt = false
		state.NamePrompt = s.pendingDialog.UTF8Text
	}
	return state
}

func (s *Session) TextList() []core.TextUnit { return nil }

func (s *Session) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastErr
}

func (s *Session) Info() core.Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info
}

func (s *Session) CurrentStep() core.Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentStepLocked()
}

func (s *Session) currentStepLocked() core.Step {
	if s.pendingDialog != nil {
		return core.StepAwaitName
	}
	if s.machine == nil || s.step == core.StepFaulted {
		return s.step
	}
	return s.machine.CurrentStatus()
}

func (s *Session) PromptDialog() core.PromptDialog {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pendingDialog == nil {
		return core.PromptDialog{}
	}
	dialog := s.pendingDialog
	buttons := messageBoxButtons(dialog.Kind)
	return core.PromptDialog{
		Active: true,
		Serial: uint32(dialog.ID),
		YesNo: true,
		Title: dialog.UTF8Caption,
		Prompt: dialog.UTF8Text,
		Buttons: buttons,
		DefaultButton: 1 + min(len(buttons)-1, (dialog.Kind>>8)&0xF),
	}
}

func messageBoxButtons(kind int) []core.PromptButton {
	ok := core.PromptButton{ID: core.PromptButtonConfirm, Code: 1}
	cancel := core.PromptButton{ID: core.PromptButtonCancel, Code: 2}
	yes := core.PromptButton{ID: core.PromptButtonYes, Code: 6}
	no := core.PromptButton{ID: core.PromptButtonNo, Code: 7}
	// OpenShiina's MessageDialog uses OK for the remaining Win32 kinds.
	switch kind & 0xF {
	case 1:
		return []core.PromptButton{ok, cancel}
	case 3:
		return []core.PromptButton{yes, no, cancel}
	case 4:
		return []core.PromptButton{yes, no}
	default:
		return []core.PromptButton{ok}
	}
}

func (s *Session) SubmitPromptButton(serial, code uint32) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pendingDialog == nil || uint32(s.pendingDialog.ID) != serial {
		return false
	}
	for _, button := range messageBoxButtons(s.pendingDialog.Kind) {
		if button.Code == code {
			return s.answerDialogLocked(code)
		}
	}
	return false
}

// SubmitYesNo also supports clients built before the named button RPC.
func (s *Session) SubmitYesNo(yes bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pendingDialog == nil {
		return false
	}
	buttons := messageBoxButtons(s.pendingDialog.Kind)
	index := 0
	if !yes && len(buttons) > 1 {
		index = 1
	}
	return s.answerDialogLocked(buttons[index].Code)
}

func (s *Session) SubmitName(_ string) bool {
	return false
}

func (s *Session) answerDialogLocked(code uint32) bool {
	if s.machine == nil {
		return false
	}
	s.machine.AnswerDialog(s.pendingDialog.ID, int(code))
	s.pendingDialog = nil
	return true
}

func (s *Session) SetPromptText(value string) {
	s.mu.Lock()
	s.promptEdit = value
	s.mu.Unlock()
}

func (s *Session) MovieSerial() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.movie.serial
}

func (s *Session) CurrentMovie() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.movie.open {
		return ""
	}
	return s.movie.path
}

func (s *Session) FinishMovie() (core.Step, error) {
	return s.FinishPlaybackMovie(0)
}

func (s *Session) FinishPlaybackMovie(serial uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	if serial != 0 {
		for _, cycle := range s.surfaceMovies {
			if cycle.open && uint32(cycle.serial) == serial {
				s.machine.NotifyMovieDone(cycle.handle)
				cycle.finish()
				return s.currentStepLocked(), nil
			}
		}
	}
	if !s.movie.open || (serial != 0 && serial != uint32(s.movie.serial)) {
		return s.currentStepLocked(), nil
	}
	s.machine.NotifyMovieDone(s.movie.handle)
	s.movie.finish()
	return s.runFrameLocked()
}

func (s *Session) MovieAudioGain() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.movieGainLocked()
}

func (s *Session) movieGainLocked() float64 {
	if volume, ok := s.movieVolumes[s.movie.handle]; s.movie.open && ok {
		return musicGain(volume)
	}
	return 1
}

func (s *Session) PlaybackMovie() core.PlaybackMovie {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.movie.open {
		return core.PlaybackMovie{Gain: 1}
	}
	return core.PlaybackMovie{
		Path: s.movie.path, Serial: uint32(s.movie.serial), StartMS: s.movie.start,
		Paused: s.movie.paused, Loop: s.movie.loop, Gain: s.movieGainLocked(),
	}
}

func (s *Session) PlaybackSurfaceMovies() []core.PlaybackMovie {
	s.mu.Lock()
	defer s.mu.Unlock()
	movies := make([]core.PlaybackMovie, 0, len(s.surfaceMovies))
	for handle, cycle := range s.surfaceMovies {
		if !cycle.open {
			continue
		}
		gain := 1.0
		if volume, ok := s.movieVolumes[handle]; ok {
			gain = musicGain(volume)
		}
		movies = append(movies, core.PlaybackMovie{
			Path: cycle.path, Serial: uint32(cycle.serial), StartMS: cycle.start,
			Paused: cycle.paused, Loop: cycle.loop, Gain: gain,
		})
	}
	slices.SortFunc(movies, func(a, b core.PlaybackMovie) int { return cmp.Compare(a.Serial, b.Serial) })
	return movies
}

var _ core.AudioNotifier = (*Session)(nil)
var _ core.PromptDialogExposer = (*Session)(nil)
var _ core.PromptTextSetter = (*Session)(nil)
var _ core.MovieExposer = (*Session)(nil)
var _ core.MovieFinisher = (*Session)(nil)
var _ core.PlaybackMovieReporter = (*Session)(nil)
