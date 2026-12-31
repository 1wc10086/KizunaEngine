package session

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"kizuna/enginego/brand/dxlib/resource"
	"kizuna/enginego/brand/dxlib/script"
	"kizuna/enginego/brand/dxlib/stage"
	"kizuna/enginego/core"
	"kizuna/enginego/core/layers"
)

const runBudget = 1024

var errNotOpen = errors.New("dxlib: no game is open")

// Session owns all native game decisions. The bridge only delivers inputs and
// presents the resulting image layers, glyph runs and media events.
type Session struct {
	mu       sync.Mutex
	pack     *resource.Set
	vm       *script.Machine
	cfg      stage.Config
	info     core.Info
	edition  string
	gameDir  string
	cacheDir string
	gfx      *layers.Renderer
	mix      mixer

	maps    map[string]stage.Map
	views   map[int]stage.GalleryView
	bgTable stage.Composites
	sprites stage.Composites
	quick   []stage.QuickButton
	waitArt image.Point
	scenes  []core.Scene

	step            core.Step
	err             error
	clock           gameClock
	waitUntil       time.Duration
	waitKind        waitKind
	autoAt          time.Duration
	version, bitmap uint64
	frame           layers.Frame
	frameVersion    uint64
	frameOnly       bool
	visual          visualState

	message         message
	speaker         string
	lineVoice       string
	showWindow      bool
	hidden          bool
	seen            map[lineKey]bool
	history         []historyEntry
	historyAt       int
	choice          choiceState
	panel           panelState
	cursor          image.Point
	keyChoice       int
	pressed         bool
	auto, skip      bool
	ctrlDown        bool
	skipStop        bool
	req, movie      string
	reqID           uint32
	movieID         int
	sceneTitle      string
	replay          *checkpoint
	replayPanel     panelState
	replayHistory   []historyEntry
	replayHistoryAt int
	scriptKey       string
	settings        settings
	names           [2]string

	// Native UI-lock state. The executable keeps these as three separate
	// globals and the quick-button table branches on each of them, so they
	// must not be folded into one "permission" number:
	//
	//   quickFlag  <- 0x6d8a10. The title script writes 1 before its menu and
	//                the extra mode writes 2; it gates save/load in the strip.
	//   escPending <- mirrors the native key-latch test (0x41422c) used by the
	//                status button; a held ESC must not open the status screen.
	quickFlag  byte
	escPending bool

	// Information-window state. Native 0x6ec1e8 holds the displayed text and
	// 0x6f4368/0x6f2518 the two image handles; the draw entry 0x418d50 blits
	// the day plate (day_%02d) and the vertical number strip (SYS_VWNUM).
	infoVisible bool
	infoDay     int
	infoText    string

	// Text-presentation latch for the native fast-reveal path. The host's
	// PlaybackPaintBarrier holds the next advancing input until Go reports
	// that a "finish the typing" request has actually reached a frame; without
	// this interface the barrier waits for a picture that never comes and
	// every later click is queued forever (the "click freezes the game" bug).
	revealPending bool

	// Read/write delegates never use the playback cache directory as a save
	// namespace: the two formats have different lifetimes and ownership.
	saves saveState
}

type gameClock struct {
	now  time.Duration
	last time.Time
}

func (c *gameClock) sample(at time.Time, paused uint32) {
	// PausedMS is reported only on ReleaseAll. A zero pause on any other frame
	// means "the app is foregrounded and this frame is the next vsync", so the
	// wall-clock delta is the real elapsed game time.
	if !c.last.IsZero() {
		delta := at.Sub(c.last) - time.Duration(paused)*time.Millisecond
		c.now += max(0, delta)
	}
	c.last = at
}

type waitKind byte

const (
	waitTimer waitKind = iota
	waitClick
	waitEffect
)

type message struct {
	speaker, text, voice string
	shown, total         int
	next                 time.Duration
	unread               bool
}

type lineKey struct {
	file string
	line uint16
}

type historyEntry struct {
	line, voice string
	note        checkpoint
}

type settings struct {
	textSpeed, autoSpeed, windowOpacity byte
	stopVoiceOnClick, skipUnread        bool
	graphicsEffects, lowMemory          bool
	rightClick, displayMode, skipMode   byte
	muteCharacter                       [16]bool
	preset                              [4]byte
	// effectSound holds the five 効果音 switches (射精音/フェラ音/キス＆舐め音/
	// 挿入音/打ち付け音). They are persisted with the other option words and
	// drawn from the SEH1..SEH5 hit cells.
	effectSound [5]bool
}

type checkpoint struct {
	VM                    script.State
	Visual                visualState
	Message               message
	Speaker, Title        string
	BGM, LoopSE, Voice    string
	WindowVisible, Hidden bool
	Step                  core.Step
}

func New() *Session { return &Session{} }

var (
	_ core.Engine                     = (*Session)(nil)
	_ core.OpenerExtras               = (*Session)(nil)
	_ core.Closer                     = (*Session)(nil)
	_ core.StepReporter               = (*Session)(nil)
	_ core.PlaybackFrameDriver        = (*Session)(nil)
	_ core.PlaybackTextPresenter      = (*Session)(nil)
	_ core.DrawListReporter           = (*Session)(nil)
	_ core.DrawListCapabilityReporter = (*Session)(nil)
	_ core.TextRunReporter            = (*Session)(nil)
	_ core.DrawListBakeProvider       = (*Session)(nil)
)

func (s *Session) Open(dir string) (core.Info, error) {
	return s.OpenExtras(dir, nil, "")
}

func (s *Session) OpenExtras(dir string, extras []string, cache string) (core.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.closeLocked(); err != nil {
		return core.Info{}, err
	}
	pack, err := resource.Open(dir, extras...)
	if err != nil {
		return core.Info{}, err
	}
	failed := true
	defer func() {
		if failed {
			_ = pack.Close()
			if s.cacheDir != "" {
				_ = os.RemoveAll(s.cacheDir)
				s.cacheDir = ""
			}
			s.pack, s.vm, s.gfx = nil, nil, nil
		}
	}()
	configPath := foldedGameFile(pack.Dir(), "_CONFIG.MED")
	if configPath == "" {
		return core.Info{}, fmt.Errorf("dxlib: _CONFIG.MED missing from %s", pack.Dir())
	}
	f, err := os.Open(configPath)
	if err != nil {
		return core.Info{}, err
	}
	data := make([]byte, 0x800)
	info, err := f.Stat()
	if err == nil && info.Size() != int64(len(data)) {
		err = fmt.Errorf("dxlib: _CONFIG.MED is not a 2048-byte startup record")
	}
	if err == nil {
		_, err = f.ReadAt(data, 0)
	}
	_ = f.Close()
	if err != nil {
		return core.Info{}, err
	}
	cfg, err := stage.ParseConfig(data)
	if err != nil {
		return core.Info{}, err
	}
	var key string
	switch strings.ToLower(cfg.GameID) {
	case "pure-goddess":
		key = "VISHNU"
	case "soretuma":
		key = "NANAMI"
	default:
		return core.Info{}, fmt.Errorf("dxlib: unknown scenario variant %q", cfg.GameID)
	}
	load := func(name string) ([]byte, error) { return pack.Read(resource.Scripts, name) }
	s.scriptKey = key
	loadTable := func(name string) ([]string, error) {
		raw, err := load(name)
		if err != nil {
			return nil, err
		}
		p, err := script.Parse(raw, []byte(key))
		if err != nil {
			return nil, fmt.Errorf("dxlib: %s: %w", name, err)
		}
		return p.Text, nil
	}
	bgText, err := loadTable("_BGSET")
	if err != nil {
		return core.Info{}, err
	}
	bg, err := stage.ParseComposites(bgText)
	if err != nil {
		return core.Info{}, err
	}
	sprText, err := loadTable("_SPRSET")
	if err != nil {
		return core.Info{}, err
	}
	spr, err := stage.ParseComposites(sprText)
	if err != nil {
		return core.Info{}, err
	}
	mapText, err := loadTable("_MAP")
	if err != nil {
		return core.Info{}, err
	}
	maps, err := stage.ParseMaps(mapText)
	if err != nil {
		return core.Info{}, err
	}
	viewText, err := loadTable("_VIEW")
	if err != nil {
		return core.Info{}, err
	}
	views, err := stage.ParseGallery(viewText)
	if err != nil {
		return core.Info{}, err
	}
	vm := script.NewVM(load, []byte(key))
	if err := vm.Start("_START"); err != nil {
		return core.Info{}, err
	}
	cache = core.GameCacheDir(cache, pack.Dir())
	if cache != "" && !core.EnsureDir(cache) {
		cache = ""
	}
	privateCache, err := os.MkdirTemp(cache, "kizuna-dxlib-")
	if err != nil {
		return core.Info{}, err
	}
	s.cfg, s.edition, s.cacheDir, s.gameDir = cfg, strings.ToLower(cfg.GameID), privateCache, pack.Dir()
	s.vm, s.pack = vm, pack
	s.bgTable, s.sprites, s.maps, s.views = bg, spr, maps, views
	s.gfx = layers.NewRenderer(cfg.Size.X, cfg.Size.Y, false, s.image)
	s.mix = newMixer(pack, privateCache)
	s.reset()
	s.quick = cfg.QuickRects(s.assetDimensions)
	s.waitArt, _ = s.assetDimensions("SYS_CLICKW")
	if err := s.openSaves(); err != nil {
		return core.Info{}, err
	}
	s.vm.BindSceneFlags(s.sceneUnlocked, s.markSceneUnlock)
	// CG unlock indexes must exist before the first image is marked read.
	s.assetNames()
	s.info = core.Info{Width: cfg.Size.X, Height: cfg.Size.Y, Title: cfg.Title, Version: "MED 2011", EntryCount: 1}
	s.scenes = s.sceneCatalog()
	s.info.SceneCount = len(s.scenes)
	failed = false
	return s.info, nil
}

func foldedGameFile(dir, name string) string {
	if dir == "" || name == "" || filepath.Base(name) != name || strings.ContainsAny(name, "/\\:\x00") || name == "." || name == ".." {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var hit string
	for _, ent := range entries {
		if ent.Type().IsRegular() && strings.EqualFold(ent.Name(), name) {
			if ent.Name() == name {
				return filepath.Join(dir, ent.Name())
			}
			if hit != "" {
				return ""
			}
			hit = filepath.Join(dir, ent.Name())
		}
	}
	return hit
}

func (s *Session) reset() {
	s.err = nil
	s.clock, s.reqID = gameClock{}, 0
	s.auto, s.skip = false, false
	s.seen = make(map[lineKey]bool)
	s.names = [2]string{s.cfg.DefaultName, s.cfg.DefaultSurname}
	s.clearScenario()
}

func (s *Session) clearScenario() {
	s.clearTransition()
	s.step, s.choice, s.panel = core.StepContinue, choiceState{}, panelState{}
	s.autoAt, s.waitUntil, s.waitKind = 0, 0, waitTimer
	s.speaker, s.lineVoice, s.sceneTitle, s.movie, s.req, s.movieID = "", "", "", "", "", 0
	s.message, s.visual = message{}, visualState{}
	s.showWindow, s.hidden, s.pressed = false, false, false
	s.ctrlDown, s.skipStop = false, false
	// The native title/extra strip state is per-scenario too: it is set when
	// the title menu is entered and cleared when the strip is torn down. It
	// must not survive a return to the title or a load, or the quick-button
	// availability table would keep the title-only buttons on a scenario.
	s.quickFlag, s.escPending = 0, false
	s.history, s.historyAt = nil, -1
	s.replay, s.replayPanel, s.replayHistory = nil, panelState{}, nil
	s.cursor, s.keyChoice = image.Pt(-1, -1), -1
	s.dirty()
}

func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *Session) closeLocked() error {
	var closeErr error
	if s.pack != nil {
		closeErr = errors.Join(s.flushSaves(), s.pack.Close())
	}
	if s.cacheDir != "" {
		closeErr = errors.Join(closeErr, os.RemoveAll(s.cacheDir))
	}
	s.pack, s.vm, s.gfx = nil, nil, nil
	s.cacheDir, s.gameDir = "", ""
	s.replay = nil
	return closeErr
}

func (s *Session) Info() core.Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info
}

func (s *Session) Start(entry uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if entry != 0 {
		return s.step, fmt.Errorf("dxlib: invalid startup entry %d", entry)
	}
	if err := s.vm.Start("_START"); err != nil {
		return s.fail(err)
	}
	s.clearScenario()
	s.mix.stopAll()
	s.err = nil
	// Seed the clock here. RunPlaybackFrame samples it on entry, and without a
	// baseline the first wait (the LOGO scene's opening 0x26) would compare
	// against a zero clock and never expire — the engine sits on the first
	// frame forever, which is the "click does nothing" deadlock.
	s.clock.sample(time.Now(), 0)
	return s.runLocked(runBudget)
}

func (s *Session) Run(budget uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock.sample(time.Now(), 0)
	return s.runLocked(min(max(1, budget), 8*runBudget))
}

func (s *Session) runLocked(budget uint32) (core.Step, error) {
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	s.updateTimed()
	if s.step == core.StepFaulted {
		return s.step, s.err
	}
	for i := uint32(0); i < budget && s.step == core.StepContinue; i++ {
		cmd, done, err := s.vm.Next()
		if err != nil {
			return s.fail(err)
		}
		if done {
			if s.replay != nil {
				return s.step, s.endReplay()
			}
			s.step = core.StepFinished
			break
		}
		p := s.vm.Program()
		if err := s.command(p, cmd); err != nil {
			return s.fail(fmt.Errorf("dxlib: %s line %d pc %#x opcode %#02x: %w", p.Name, cmd.Line, cmd.Off, cmd.Op, err))
		}
	}
	return s.step, nil
}

func (s *Session) CurrentStep() core.Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.step
}

func (s *Session) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err.Error()
	}
	return ""
}

func (s *Session) fail(err error) (core.Step, error) {
	s.err, s.step = err, core.StepFaulted
	return s.step, err
}

func (s *Session) dirty() { s.version++ }

func (s *Session) request(name string) {
	s.req = name
	s.reqID++
}
