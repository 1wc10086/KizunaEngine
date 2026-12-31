// Package session adapts the SoftPAL VM to the Kizuna core.Engine contract.
//
// The split follows the project architecture: the Go side owns script
// semantics and layout, while the Flutter host owns audio decoding, movie
// playback and glyph rasterization. Text is therefore published as laid-out
// runs, audio as commands, and the frame as composited sprite pixels.
package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"kizuna/enginego/brand/softpal/config"
	"kizuna/enginego/brand/softpal/format"
	"kizuna/enginego/brand/softpal/gfx"
	"kizuna/enginego/brand/softpal/vm"
	"kizuna/enginego/core"
)

const (
	defaultTitle  = "SoftPAL"
	engineVersion = "softpal-go/0.1"
	// defaultBudget bounds one Run slice when the host passes 0. The native
	// engine executes a whole frame's worth of instructions; 16384 matches
	// the reference default and keeps boot scripts from needing many ticks.
	defaultBudget = 16384
	// maxFrameDelta clamps host stalls so a backgrounded app does not fast
	// forward minutes of script timers in one tick.
	maxFrameDelta = 250 * time.Millisecond
)

var errNotOpen = errors.New("softpal: session is not open")

// Compile-time contract checks: the optional interfaces are what the host
// uses to route text, audio and input without brand-specific code.
var (
	_ core.Engine              = (*Session)(nil)
	_ core.OpenerExtras        = (*Session)(nil)
	_ core.TextRunReporter     = (*Session)(nil)
	_ core.AudioNotifier       = (*Session)(nil)
	_ core.SerialAudioNotifier = (*Session)(nil)
	_ core.KeyReceiver         = (*Session)(nil)
	_ core.WheelReceiver       = (*Session)(nil)
	_ core.Closer              = (*Session)(nil)
	_ core.StepReporter        = (*Session)(nil)
	_ core.MovieExposer        = (*Session)(nil)
	_ core.PlaybackFrameDriver = (*Session)(nil)
)

// Session is one running SoftPAL game.
type Session struct {
	mu sync.Mutex

	info     core.Info
	root     string
	cacheDir string
	saveDir  string
	nativeKoikake bool
	checkpoint []byte
	checkpointThumbnail vm.Thumbnail
	historyNext int32
	nls      format.Nls

	rm      *format.ResourceManager
	assets  vm.Assets
	machine *vm.Machine

	started bool
	hostAuto, hostSkip bool
	step    core.Step
	lastErr string

	lastTick time.Time
	totalMS  uint32

	// wait bookkeeping: the VM parks and the host owns completion.
	waiting    vm.Wait
	hasWait    bool
	waitStart  time.Time
	waitFrames int32
	parkedWait *parkedWait

	// pending input edges for the next VM slice.
	pendingClick   bool
	pendingCancel  bool
	pendingKey     uint32
	pendingPull uint32
	heldKeys uint32
	pointerCaptured bool
	mouseX, mouseY int32
	wheel          float32

	textRuns []core.TextRun
	bitmapRuns []vm.TextLine
	audioOut []core.AudioEvent
	audioSeq uint32
	audioMix audioMixer
	audioFiles map[string]string
	audioCacheRoot string
	voiceUnits []string
	voiceUnitsLoaded bool
	surfaceMovies map[*vm.SpriteMovie]*surfaceMovie
	surfaceMovieSerial uint32
	surfaceRevision uint32

	// decoded sprite textures keyed by resolved asset name.
	textures decodedTextureCache
	paintedSurfaces map[uint32]paintedSurface
	paintedBytes int
	// asset cache for ReadAsset/AssetSize round-trips.
	assetsCache map[string][]byte

	// frame reuse: only recompose when the VM state signature changed.
	lastSig     uint64
	opaqueBlend bool
	effectSerial uint32
	transition *sceneTransition
	framePixels []byte
	scenePixels []byte
	sceneSig uint64
	sceneOpaque bool
	list core.DrawList
	listCaps core.DrawListCapabilities
	listDraws []spriteDraw
	listOverlay gpuSceneOverlay
	listDisplayed bool
	nextTextureID uint32
	listTextures, previousListTextures map[uint32]*decodedTexture
	listSurfaces map[*byte]*decodedTexture
	listTints map[drawTextureTint]*decodedTexture
	bitmapLines map[bitmapLineKey]vm.Sprite
	outlineFont *gfx.OutlineFont
	outlineProbed bool
	waitMarkCache waitMarkCache
	fadePixels [2][]byte
	effectPixels []byte
}

// New returns a closed session.
func New() *Session {
	return &Session{
		assetsCache: make(map[string][]byte),
		nls:         format.NlsShiftJIS,
	}
}

// Open opens a game directory without host extras.
func (s *Session) Open(dir string) (core.Info, error) {
	return s.OpenExtras(dir, nil, "")
}

// OpenExtras opens the game with a host cache directory for streamed media.
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root := dir
	if st, err := os.Stat(root); err == nil && !st.IsDir() {
		root = filepath.Dir(root)
	}
	if detectedRoot, ok := format.FindGameRoot(root); ok {
		root = detectedRoot
	}

	nls := s.nls
	registered := config.HasRegisteredDispatchExports(root)
	rm, err := format.BootstrapWithPathOrder(root, nls, "", registered)
	if err != nil {
		return core.Info{}, fmt.Errorf("softpal: bootstrap %s: %w", root, err)
	}
	assets, err := loadAssets(rm, registered)
	if err != nil {
		_ = rm.Close()
		return core.Info{}, err
	}
	// Commit the new installation only after it has loaded. This keeps a
	// failed reopen from discarding a live session or leaking its archives.
	if s.rm != nil {
		_ = s.rm.Close()
	}
	s.root = root
	s.cacheDir = cacheDir
	s.saveDir = filepath.Join(root, "save")
	s.nativeKoikake = config.IsAuditedKoikake(root)
	s.rm = rm
	s.resetPlaybackLocked()
	assets.SystemINI = loadSystemIni(rm, nls)
	assets.OpenResource = func(name string) ([]byte, error) {
		asset, err := rm.Open(name)
		if err != nil {
			return nil, err
		}
		return asset.Bytes, nil
	}
	assets.ResourceExists = rm.Exists
	assets.SelectArchiveProfile = func(profile int) error {
		err := rm.SelectArchiveProfile(profile)
		// PAL replaces the search list even when an index is absent.
		// Force Compose to draw again if names now resolve to different pixels.
		s.textures.clear()
		clear(s.assetsCache)
		// Active host players can still be reading files from the old
		// archive profile. Invalidate lookup only and retire files on close.
		clear(s.audioFiles)
		s.voiceUnits, s.voiceUnitsLoaded = nil, false
		s.resetDrawListLocked()
		s.framePixels, s.scenePixels = nil, nil
		return err
	}
	width, height := config.IniGraphicsSize(assets.SystemINI, 1280, 720)
	assets.Width, assets.Height = int32(width), int32(height)
	assets.ImageLayout = s.imageLayoutLocked
	assets.RenderTarget = s.renderTargetLocked
	assets.CopySpritePixels = s.copySpritePixelsLocked
	assets.SaveCheckpoint = s.captureSavepointLocked
	assets.NextHistoryCheckpoint = s.nextHistoryIDLocked
	assets.WriteHistoryCheckpoint = s.writeHistoryCheckpointLocked
	assets.ReadHistoryCheckpoint = s.readHistoryCheckpointLocked
	assets.ReadVoicePlaylist = s.readVoicePlaylistLocked
	assets.VoiceUnit = s.voiceUnitLocked
	assets.AudioSampleRate = s.audioSampleRateLocked
	assets.HostStatus = s.hostStatus
	assets.WriteSystemData = s.writeSystemDataLocked
	assets.DeleteSaveSlot = s.deleteSlotLocked
	assets.CopySaveSlot = s.copySlotLocked
	assets.CaptureThumbnail = s.saveThumbnailLocked
	assets.HistoryCheckpointExists = func(id int32) bool {
		info, err := os.Stat(s.historyCheckpointPath(id))
		return err == nil && info.Mode().IsRegular()
	}
	assets.Thumbnail = s.loadThumbnailLocked
	s.assets = assets
	title := filepath.Base(strings.TrimRight(root, string(filepath.Separator)))
	if title == "." || title == "" {
		title = defaultTitle
	}
	s.info = core.Info{
		Width:      int(width),
		Height:     int(height),
		Title:      title,
		Version:    engineVersion,
		EntryCount: assets.Points.Len(),
	}
	return s.info, nil
}

func (s *Session) resetPlaybackLocked() {
	s.outlineFont.Close()
	s.outlineFont, s.outlineProbed = nil, false
	s.clearMovieLocked()
	s.clearSurfaceMoviesLocked()
	s.machine = nil
	s.started = false
	s.hostAuto, s.hostSkip = false, false
	s.step = core.StepContinue
	s.lastErr = ""
	s.lastTick, s.waitStart = time.Time{}, time.Time{}
	s.totalMS = 0
	s.waiting, s.hasWait, s.waitFrames = vm.Wait{}, false, 0
	s.clearInputEdgesLocked()
	s.heldKeys = 0
	s.mouseX, s.mouseY, s.wheel = 0, 0, 0
	s.textRuns, s.audioOut, s.bitmapRuns = nil, nil, nil
	s.audioMix = audioMixer{}
	s.audioFiles = nil
	if s.audioCacheRoot != "" {
		_ = os.RemoveAll(s.audioCacheRoot)
		s.audioCacheRoot = ""
	}
	s.voiceUnits, s.voiceUnitsLoaded = nil, false
	s.textures.clear()
	clear(s.assetsCache)
	s.lastSig, s.sceneSig = 0, 0
	s.framePixels, s.scenePixels, s.effectPixels = nil, nil, nil
	s.fadePixels = [2][]byte{}
	s.resetDrawListLocked()
	s.opaqueBlend = false
	s.effectSerial, s.transition = 0, nil
	s.parkedWait = nil
	s.checkpoint, s.checkpointThumbnail, s.historyNext = nil, vm.Thumbnail{}, 0
}

// loadSystemIni reads SYSTEM.INI from the game root or the archive; a missing
// file is not an error (the engine falls back to 1280x720 and its defaults).
func loadSystemIni(rm *format.ResourceManager, nls format.Nls) config.IniFile {
	if b, err := os.ReadFile(filepath.Join(rm.Root(), "SYSTEM.INI")); err == nil {
		if ini, err := config.ParseSystemIni(b, nls); err == nil {
			return ini
		}
	}
	if asset, err := rm.Open("SYSTEM.INI"); err == nil {
		if ini, err := config.ParseSystemIni(asset.Bytes, nls); err == nil {
			return ini
		}
	}
	return nil
}

// Start boots the VM at entry (0 selects the script header's entry PC).
func (s *Session) Start(entry uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rm == nil {
		return core.StepFaulted, errNotOpen
	}
	if entry == 0 {
		entry = s.assets.Script.EntryPC()
	}
	if s.machine == nil {
		s.startLocked(entry)
	}
	s.started = true
	return s.pumpLocked(0)
}

// Run advances one frame with an instruction budget (0 = default).
func (s *Session) Run(budget uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pumpLocked(budget)
}

// pumpLocked is the per-frame loop: clock, wait resolution, VM slice, then
// presentation collection. Kept in one place so Run/Advance/replay all share
// the same ordering.
func (s *Session) pumpLocked(budget uint32) (core.Step, error) {
	if s.rm == nil {
		return core.StepFaulted, errNotOpen
	}
	if !s.started {
		s.startLocked(s.assets.Script.EntryPC())
	}
	now := time.Now()
	delta := int64(0)
	if !s.lastTick.IsZero() {
		delta = now.Sub(s.lastTick).Milliseconds()
	}
	s.lastTick = now
	if delta < 0 {
		delta = 0
	}
	if delta > maxFrameDelta.Milliseconds() {
		delta = maxFrameDelta.Milliseconds()
	}
	s.totalMS += uint32(delta)
	m := s.machine
	m.SetTime(s.totalMS)
	m.HostTouch = hostTouchAvailable()
	m.RefreshSkipState()
	m.AdvanceActions(&s.assets)
	m.UpdateVoicePan(s.assets.Width)
	m.SetInput(vm.Input{
		MouseX: s.mouseX, MouseY: s.mouseY,
		ClickPush: s.pendingClick, CancelPush: s.pendingCancel,
		KeyPush: s.pendingKey, KeyPull: s.pendingPull,
		KeyOn: s.heldKeys &^ s.pendingKey, Wheel: s.wheel,
	})
	if effect := s.transition; effect != nil && effect.cancelOnClick && m.Input.ClickPush {
		s.transition = nil
	}
	m.UpdateButtonHover(s.mouseX, s.mouseY)
	m.PollSystemButtons((m.Registered || s.assets.TextDatMultilingual) && m.Buttons.ReleaseMode(), s.pointerCaptured)
	if s.hasWait && s.waiting.IsClickWait() {
		m.QueueTipsTick(&s.assets)
	}

	// Resolve a parked wait before running: the host owns completion.
	if s.hasWait && s.waiting.IsClickWait() && s.parkedWait == nil && m.InterruptWait(&s.assets) {
		s.parkedWait = &parkedWait{wait: s.waiting, elapsed: now.Sub(s.waitStart)}
		s.hasWait = false
		s.waiting = vm.Wait{}
	}
	if s.hasWait && s.waitSatisfiedLocked(now) {
		if s.waiting.IsClickWait() || s.waiting.Kind == vm.WaitTextReveal {
			m.FinishTipsText()
			m.FlushDeferredActions(&s.assets)
		}
		m.Resume()
		s.hasWait = false
		s.waiting = vm.Wait{}
	}
	b := int(budget)
	if b == 0 {
		b = defaultBudget
	}
	workerStatus := m.RunThread(&s.assets, b)
	switch workerStatus.Kind {
	case vm.StatusUnsupportedCommand, vm.StatusUnsupportedExtCall, vm.StatusFaulted:
		m.Status = workerStatus
		s.clearInputEdgesLocked()
		s.updateStepLocked(vm.Tick{Status: workerStatus})
		s.collectLocked()
		return s.step, nil
	}
	s.clearInputEdgesLocked()
	if s.hasWait {
		s.prepareSurfaceMoviesLocked()
		s.captureTransitionLocked()
		s.prepareMovieLocked()
		s.processSaveRequestsLocked()

		s.collectLocked()
		return s.step, nil
	}

	tick := m.RunFrame(&s.assets, b)
	if m.HistoryRestored {
		m.HistoryRestored = false
		s.parkedWait = nil
		s.restoreSceneLocked()
		tick = vm.Tick{Status: m.Status}
	}
	s.captureTransitionLocked()
	if tick.HasWait {
		s.waiting = tick.Wait
		s.hasWait = true
		s.waitStart = now
		if m.Save.Armed && !m.Save.Locked && tick.AdvWait && s.parkedWait == nil {
			s.captureSavepointLocked(m, false)
		}
		if tick.Wait.Kind == vm.WaitFrame {
			s.waitFrames = tick.Wait.N
		}
	}
	if tick.ModalReturned && s.parkedWait != nil {
		s.waiting = s.parkedWait.wait
		s.waitStart = now.Add(-s.parkedWait.elapsed)
		s.parkedWait = nil
		s.hasWait = true
		m.CurrentWait = s.waiting
	}
	s.prepareMovieLocked()
	s.prepareSurfaceMoviesLocked()
	s.updateStepLocked(tick)
	s.processSaveRequestsLocked()
	s.collectLocked()
	return s.step, nil
}

// startLocked boots the machine at the script entry PC. It does not run a
// frame: pumpLocked does that right after, keeping one frame per host call.
func (s *Session) startLocked(entry uint32) {
	if !s.outlineProbed {
		s.outlineFont, s.outlineProbed = gfx.OpenOutlineFont(), true
	}
	s.assets.OutlineFont = s.outlineFont
	s.machine = vm.Boot(entry)
	s.machine.LoadMemDat(s.assets.MemDat)
	s.machine.Registered = s.assets.Registered
	s.machine.Extended = s.assets.Extended
	s.machine.ConfigureFonts(&s.assets)
	s.loadSystemDataLocked(s.machine)
	s.refreshSlotsLocked()
	s.started = true
	s.lastTick = time.Now()
}

type parkedWait struct {
	wait    vm.Wait
	elapsed time.Duration
}

// waitSatisfiedLocked decides whether a parked wait may resume. Waits are
// host-owned: click waits need an input edge, time waits a clock, and frame
// waits a frame count.
func (s *Session) waitSatisfiedLocked(now time.Time) bool {
	w := s.waiting
	if s.machine.HistoryReplaying() {
		return true
	}
	elapsed := now.Sub(s.waitStart)
	text := &s.machine.Text
		input := s.machine.Input
	click := input.ClickPush || input.CancelPush || input.KeyPush&(vm.KeyReturn|vm.KeySpace|vm.KeyEscape) != 0
	if w.Kind == vm.WaitClick || w.Kind == vm.WaitAutoClickOrTime {
		if s.machine.SkipState != 0 && (s.machine.System.SkipGate != 0 || s.machine.CurrentLineRead) {
			text.RevealMS = 0
			return true
		}
		if text.Visible && text.RevealMS != 0 && s.totalMS-text.RevealStartMS < text.RevealMS {
			if click {
				text.RevealMS = 0
				s.waitStart = now
			}
			return false
		}
	}
	switch w.Kind {
	case vm.WaitClick:
		return click
	case vm.WaitClickOrTime:
		return click || elapsed.Milliseconds() >= int64(w.N)
	case vm.WaitAutoClickOrTime:
		return click || (!s.machine.VoicePlaying(-1) && elapsed.Milliseconds() >= int64(w.N)+int64(text.RevealMS))
	case vm.WaitTime, vm.WaitTextReveal:
		return elapsed.Milliseconds() >= int64(w.N)
	case vm.WaitFrame:
		if w.N < 0 {
			return input.ClickPush
		}
		s.waitFrames--
		return s.waitFrames <= 0
	case vm.WaitSoundEffect:
		return s.machine.SoundEffectWaitReady(w.N)
	case vm.WaitSpriteMovie:
		return s.machine.SpriteMovieWaitReady(w.N)
	case vm.WaitSpriteFx:
		return s.machine.SpriteFxWaitReady(w.N)
	}
	return true
}

// updateStepLocked maps the VM state onto the host step enum.
func (s *Session) updateStepLocked(tick vm.Tick) {
	m := s.machine
	switch tick.Status.Kind {
	case vm.StatusHalted:
		s.step = core.StepFinished
	case vm.StatusUnsupportedCommand, vm.StatusUnsupportedExtCall, vm.StatusFaulted:
		s.lastErr = formatStatus(tick.Status)
		s.step = core.StepFaulted
	default:
		switch {
		case m.Movie.Playing:
			s.step = core.StepAwaitMovie
		case m.Select.Active:
			s.step = core.StepAwaitChoice
		case s.hasWait && s.waiting.IsClickWait():
			s.step = core.StepAwaitInput
		case s.hasWait:
			s.step = core.StepWait
		default:
			s.step = core.StepContinue
		}
	}
}

// formatStatus renders a VM status for the host error line.
func formatStatus(st vm.Status) string {
	base := fmt.Sprintf("softpal: status %d at pc=0x%08X", st.Kind, st.PC)
	if st.Opcode != 0 {
		base += fmt.Sprintf(" opcode=%d", st.Opcode)
	}
	if st.Name != "" {
		base += " " + st.Name
	}
	if st.Category != 0 || st.Index != 0 {
		base += fmt.Sprintf(" ext(%d,%d)", st.Category, st.Index)
	}
	if st.Message != "" {
		base += ": " + st.Message
	}
	return base
}

// Advance delivers a click and runs one slice.
func (s *Session) Advance() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingClick = true
	return s.pumpLocked(0)
}

// Choose answers the active select menu.
func (s *Session) Choose(index uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return core.StepFaulted, errNotOpen
	}
	if s.machine.Select.Active && uint64(index) < uint64(len(s.machine.Select.Options)) {
		s.machine.Select.Chosen = int32(index)
	}
	return s.pumpLocked(0)
}

// Pointer records a pointer event. Op encoding follows the Kizuna convention:
// 0 move, 1 press, 2 release, 3 tap, 4 right click, 5 cancel, 6 drag.
func (s *Session) Pointer(op uint32, x int32, y int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pointerLocked(op, x, y)
}

// pointerLocked records one pointer edge and advances a slice. The caller
// holds the session lock.
func (s *Session) pointerLocked(op uint32, x int32, y int32) (core.Step, error) {
	if s.rm == nil {
		return core.StepFaulted, errNotOpen
	}
	if s.machine == nil {
		s.startLocked(s.assets.Script.EntryPC())
	}
	s.mouseX, s.mouseY = x, y
	m := s.machine
	suppression := m.System.InputCancelKeys
	switch op {
	case 1, 3:
		if suppression&vm.KeyMouseLeft == 0 {
			s.pendingKey |= vm.KeyMouseLeft
			s.heldKeys |= vm.KeyMouseLeft
			s.pointerCaptured = m.PressButton(x, y)
			if s.pointerCaptured && (op == 3 || !m.Buttons.ReleaseMode()) {
				s.activateButtonLocked(m.ReleaseButton(x, y))
			}
			s.pendingClick = !s.pointerCaptured
			if op == 3 {
				s.heldKeys &^= vm.KeyMouseLeft
				s.pendingPull |= vm.KeyMouseLeft
			}
		}
	case 2:
		s.heldKeys &^= vm.KeyMouseLeft
		s.pendingPull |= vm.KeyMouseLeft
		if suppression&vm.KeyMouseLeft == 0 {
			btn := m.ReleaseButton(x, y)
			s.pointerCaptured = btn != nil
			s.activateButtonLocked(btn)
		} else {
			m.Buttons.CancelPress()
		}
	case 4, 5:
		s.pendingKey |= vm.KeyMouseRight
		s.pendingPull |= vm.KeyMouseRight
		s.pendingCancel = true
	case core.PointerCancelPress:
		s.heldKeys &^= vm.KeyMouseLeft
		m.Buttons.CancelPress()
	}
	return s.pumpLocked(0)
}

func (s *Session) activateButtonLocked(btn *vm.Button) {
	if btn != nil && btn.GosubPoint > 0 {
		s.machine.PendingGosubPoints = append(s.machine.PendingGosubPoints, uint32(btn.GosubPoint))
	}
}

func (s *Session) keyEdgeLocked(code uint32) {
	mask := vm.InputKeyBit(code & 0xFFFF)
	if code&0x10000 == 0 {
		s.pendingKey |= mask &^ s.heldKeys
		s.heldKeys |= mask
	} else {
		s.pendingPull |= s.heldKeys & mask
		s.heldKeys &^= mask
	}
}

func (s *Session) clearInputEdgesLocked() {
	s.pendingClick, s.pendingCancel, s.pointerCaptured = false, false, false
	s.pendingKey, s.pendingPull, s.wheel = 0, 0, 0
}

// RunPlaybackFrame is the display-driven input path: the host samples exactly
// one discrete input per display update, so the engine never merges edges.
// Auto/skip are latched into the VM's cached skip state before the slice.
func (s *Session) RunPlaybackFrame(in core.PlaybackInput, auto, skip bool) (core.Step, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rm == nil {
		return core.StepFaulted, false, errNotOpen
	}
	if s.machine == nil {
		s.startLocked(s.assets.Script.EntryPC())
	}
	if in.GPUDrawList {
		s.machine.HostGPURenderer = true
	}
	if auto != s.hostAuto {
		s.machine.AutoMode, s.hostAuto = auto, auto
	}
	if skip != s.hostSkip {
		s.machine.SkipEnabled, s.hostSkip = skip, skip
	}
	if in.HasCursor {
		s.mouseX, s.mouseY = in.X, in.Y
	}
	switch in.Kind {
	case core.PlaybackPointer:
		step, err := s.pointerLocked(in.PointerOp, in.X, in.Y)
		return step, true, err
	case core.PlaybackKey:
		s.keyEdgeLocked(in.Key)
	case core.PlaybackWheel:
		s.wheel += float32(in.Wheel)
	case core.PlaybackAdvance:
		s.pendingClick = true
	case core.PlaybackReleaseAll:
		s.clearInputEdgesLocked()
		s.heldKeys = 0
		s.machine.Buttons.CancelPress()
	}
	step, err := s.pumpLocked(0)
	return step, true, err
}

// PressKey forwards a key edge (KeyReceiver).
func (s *Session) PressKey(code uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keyEdgeLocked(code)
	return s.pumpLocked(0)
}

// Wheel forwards a wheel delta (WheelReceiver).
func (s *Session) Wheel(delta int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wheel += float32(delta)
	return s.pumpLocked(0)
}

// CurrentStep reports the last step without advancing (StepReporter).
func (s *Session) CurrentStep() core.Step { return s.step }

// Info returns the cached game info.
func (s *Session) Info() core.Info { return s.info }

// LastError returns the last fatal VM message.
func (s *Session) LastError() string { return s.lastErr }

// Close releases archives and decoded textures.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rm != nil {
		var persistErr error
		if s.machine != nil {
			persistErr = s.writeSystemDataLocked(s.machine)
		}
		err := s.rm.Close()
		s.rm = nil
		s.resetPlaybackLocked()
		s.assets = vm.Assets{}
		return errors.Join(err, persistErr)
	}
	return nil
}

// ComposeWritesBGRA skips a second color swap in the shared bridge.
func (s *Session) ComposeWritesBGRA() bool { return true }
