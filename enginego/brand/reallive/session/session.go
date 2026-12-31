// Package session adapts the RealLive VM to Kizuna's core.Engine contract.
//
// The engine owns script execution, text layout and presentation state;
// Flutter only paints the frame, the text runs and plays the audio events.
// This mirrors the split of the reference reallive_player binary.
package session

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm"
	"kizuna/enginego/brand/reallive/vm/audio"
	"kizuna/enginego/brand/reallive/vm/gfx"
	"kizuna/enginego/brand/reallive/vm/sysenv"
	"kizuna/enginego/core"
)

const (
	defaultTitle  = "RealLive"
	engineVersion = "reallive-go/0.1"
)

var errNotOpen = errors.New("reallive: session is not open")

var (
	_ core.Engine       = (*Session)(nil)
	_ core.OpenerExtras = (*Session)(nil)
	_ core.Closer       = (*Session)(nil)
	_ core.StepReporter = (*Session)(nil)
)

// Session is one running RealLive game.
type Session struct {
	mu sync.Mutex

	info    core.Info
	saveDir string

	gameexe *format.Gameexe
	archive *format.Archive
	sys     *vm.Sys
	machine *vm.Machine
	nls     format.Nls

	step    core.Step
	lastErr string

	// lastTick is the wall clock of the previous Run, for the engine clock.
	lastTick time.Time
	// textRuns are the runs produced by the last Compose.
	textRuns []core.TextRun
	// Retain the displayed pixels in manual mode across host buffers.
	shownPixels []byte
	composePixels []byte
	baseFrame *gfx.Surface
	baseKey sceneCacheKey
	baseRuns []core.TextRun
	// requestSerial numbers HostRequest actions (see State).
	requestSerial uint32
	global globalPersistence
}

// New returns a closed session.
func New() *Session { return &Session{} }

// Open prepares a RealLive game directory.
func (s *Session) Open(dir string) (core.Info, error) {
	return s.OpenExtras(dir, nil, "")
}

// OpenExtras supplies the host cache for media and imports older private saves.
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.openLocked(dir, cacheDir); err != nil {
		s.lastErr = err.Error()
		return core.Info{}, err
	}
	return s.info, nil
}

func (s *Session) openLocked(dir, cacheDir string) error {
	dataDir, ok := format.FindGameDir(dir)
	if !ok {
		return fmt.Errorf("reallive: no Gameexe.ini with a RealLive SEEN.TXT under %s", dir)
	}
	ini, ok := format.FindConfigFile(dataDir)
	if !ok {
		return fmt.Errorf("reallive: no Gameexe.ini in %s", dataDir)
	}
	seen, ok := format.FindSeenArchive(dataDir)
	if !ok {
		return fmt.Errorf("reallive: no SEEN.TXT or loose scenario in %s", dataDir)
	}
	gameexe, err := format.OpenGameexe(ini, format.Sjis)
	if err != nil {
		return err
	}
	regname, _ := gameexe.Str("REGNAME")
	nls := format.Sjis
	archive, err := format.OpenArchive(seen, regname, nls)
	if err != nil {
		return err
	}
	if probable, ok := archive.ProbableEncoding(); ok {
		nls = probable
		// Re-open with the RLdev-declared encoding: file names and
		// configuration text use the same code page as the scenarios.
		if archive, err = format.OpenArchive(seen, regname, nls); err != nil {
			return err
		}
		if gameexe, err = format.OpenGameexe(ini, nls); err != nil {
			return err
		}
	}
	gameCache := core.GameCacheDir(cacheDir, dataDir)
	saveDir, saveSources := resolveSaveDirectory(dataDir, gameCache)
	sys := vm.NewSys(gameexe, dataDir, vm.SysOptions{
		VirtualClock: false,
		Audio:        true,
		Persist:      true,
		SaveDir:      saveDir,
		Nls:          nls,
	})
	sys.Log = core.Logf
	if gameCache != "" {
		sys.PrepareAudio(filepath.Join(gameCache, "reallive-audio"))
	}
	machine, err := vm.NewMachine(archive, gameexe, sys)
	if err != nil {
		return err
	}
	width, height := gfx.ScreenSize(gameexe)
	if width <= 0 || height <= 0 {
		width, height = 640, 480
	}
	title := defaultTitle
	if caption, ok := gameexe.Str("CAPTION"); ok && caption != "" {
		title = caption
	}
	s.saveDir = saveDir
	s.gameexe = gameexe
	s.archive = archive
	s.sys = sys
	s.machine = machine
	s.sys.LoadLegacySlot = s.decodeSave
	s.loadGlobalSave(saveSources)
	s.global = globalPersistence{}
	s.global.remember(s.machine)
	s.machine.MarkSavepoint()
	s.sys.SyncAudioSettings()
	s.nls = nls
	s.info = core.Info{
		Width:      int(width),
		Height:     int(height),
		Title:      title,
		Version:    engineVersion,
		SceneCount: len(archive.Numbers()),
		EntryCount: len(archive.Numbers()),
	}
	s.shownPixels = nil
	s.composePixels = nil
	s.baseFrame = nil
	s.baseRuns = nil
	s.textRuns = nil
	s.step = core.StepContinue
	s.lastErr = ""
	s.lastTick = time.Now()
	return nil
}

// Info is the game metadata.
func (s *Session) Info() core.Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info
}

// CurrentStep is the step of the last Run without advancing.
func (s *Session) CurrentStep() core.Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.step
}

// Start begins (or resumes) script execution. entry 0 is #SEEN_START.
func (s *Session) Start(entry uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return core.StepFaulted, errNotOpen
	}
	if entry != 0 {
		// Non-zero entries address a scenario number directly, which is how
		// the gallery jumps into a scene.
		if err := s.machine.Jump(int32(entry), 0); err != nil {
			s.lastErr = err.Error()
			return core.StepFaulted, nil
		}
	}
	s.lastTick = time.Now()
	return s.pumpLocked(1)
}

// Run advances the engine by one frame.
func (s *Session) Run(budget uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pumpLocked(int(budget))
}

// pumpLocked advances the clock by the elapsed wall time, executes one VM
// slice and refreshes the services.
func (s *Session) pumpLocked(budget int) (core.Step, error) {
	if s.machine == nil {
		return core.StepFaulted, errNotOpen
	}
	now := time.Now()
	elapsed := now.Sub(s.lastTick).Milliseconds()
	s.lastTick = now
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed > 250 {
		// A stalled host must not fast-forward minutes of script in one
		// frame: animations would jump and voices would be skipped.
		elapsed = 250
	}
	s.sys.Clock.Advance(uint64(elapsed))
	s.sys.Input.Now = s.sys.Now()
	vm.UIDrawStartRequests(s.machine)
	// Single-step callers keep the historical complete VM tick. The
	// continuous player supplies an instruction slice to bound frame latency.
	if budget <= 1 {
		s.machine.RunFrame()
	} else {
		s.machine.RunFrameBudget(budget)
	}
	s.updateServices()
	s.step = s.stepLocked()
	if s.machine.Halted && s.step == core.StepContinue {
		s.step = core.StepFinished
	}
	if s.sys.QuitRequested {
		s.step = core.StepFinished
	}
	s.checkpointGlobal(s.step == core.StepFinished)
	return s.step, nil
}

// updateServices advances the subsystems that are not driven by opcodes.
func (s *Session) updateServices() {
	now := s.sys.Now()
	s.sys.SyncAudioSettings()
	s.sys.Sound.Update(now)
	audioUpdateAll(s)
	_, transitionDriven := s.machine.CurrentLongOp().(*vm.LongOpTransition)
	s.sys.Gfx.UpdateAfterScript(now, transitionDriven)
	s.sys.Input.EndFrame()
}

func audioUpdateAll(s *Session) {
	// PCMEVENT entries advance with the same clock and emit their sound
	// through the session's Sound queue.
	clip := func(name string) audio.Clip { return s.sys.Clip(name, format.KindWav) }
	audio.UpdateAll(s.sys.PCMEvents, s.sys.Now(), s.sys.Sound, s.sys.Random, clip)
}

// stepLocked maps the VM state onto the host protocol.
func (s *Session) stepLocked() core.Step {
	if s.machine.Halted || s.sys.QuitRequested {
		return core.StepFinished
	}
	if s.sys.Selection != nil {
		return core.StepAwaitChoice
	}
	top := s.machine.CurrentLongOp()
	if top == nil {
		return core.StepContinue
	}
	switch top.Name() {
	case "name entry":
		return core.StepAwaitName
	case "pause", "show background", "select", "select_objbtn", "message box", "system menu", "slot menu", "settings dialog":
		return core.StepAwaitInput
	case "movie":
		return core.StepAwaitMovie
	default:
		return core.StepWait
	}
}

// Advance delivers a confirm click and runs a frame.
func (s *Session) Advance() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return core.StepFaulted, errNotOpen
	}
	s.sys.Input.Push(sysenv.PressEvent(sysenv.ButtonLeft))
	s.lastTick = time.Now()
	return s.pumpLocked(1)
}

// Choose answers the running selection.
func (s *Session) Choose(index uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return core.StepFaulted, errNotOpen
	}
	s.machine.Choose(index)
	s.lastTick = time.Now()
	return s.pumpLocked(1)
}

// Pointer translates the host protocol into RealLive input edges. A tap
// includes the release because object-button selections decide on release.
func (s *Session) Pointer(op uint32, x, y int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return core.StepFaulted, errNotOpen
	}
	input := s.sys.Input
	input.Now = s.sys.Now()
	input.Mouse = [2]int32{x, y}
	switch op {
	case 1:
		input.Push(sysenv.PressEvent(sysenv.ButtonLeft))
	case 2:
		input.Push(sysenv.ReleaseEvent(sysenv.ButtonLeft))
	case 3:
		input.Push(sysenv.PressEvent(sysenv.ButtonLeft))
		input.Push(sysenv.ReleaseEvent(sysenv.ButtonLeft))
	case 4:
		input.Push(sysenv.PressEvent(sysenv.ButtonRight))
		input.Push(sysenv.ReleaseEvent(sysenv.ButtonRight))
	case 7:
		input.CancelLeftPress()
	}
	s.lastTick = time.Now()
	return s.pumpLocked(1)
}

// Close releases the session, persisting the in-game player settings.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sys != nil {
		s.sys.ReleaseDrawingFonts()
		s.sys.CloseAudioResources()
	}
	var err error
	if s.machine != nil {
		err = vm.SaveNativeStoreGlobal(s.machine)
		if err != nil {
			core.Logf("reallive: save global state: %v", err)
		}
		s.machine.ClearLongOps()
	}
	s.machine = nil
	s.sys = nil
	s.forgetHostRequest()
	s.archive = nil
	s.gameexe = nil
	s.step = core.StepFinished
	return err
}

// LastError is the most recent failure message.
func (s *Session) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastErr == "" && s.machine != nil && len(s.machine.Diagnostics.Errors) > 0 {
		return s.machine.Diagnostics.Errors[len(s.machine.Diagnostics.Errors)-1]
	}
	return s.lastErr
}

// sanitizeTitle keeps a user title single-line for the slot list.
func sanitizeTitle(title string) string {
	title = strings.ReplaceAll(title, "\n", " ")
	title = strings.TrimSpace(title)
	if chars := []rune(title); len(chars) > 80 {
		title = string(chars[:80])
	}
	return title
}
