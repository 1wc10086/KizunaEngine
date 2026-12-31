package session

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"kizuna/enginego/brand/shiinario/archive"
	"kizuna/enginego/brand/shiinario/fileops"
	"kizuna/enginego/brand/shiinario/game"
	"kizuna/enginego/brand/shiinario/graphicsops"
	"kizuna/enginego/brand/shiinario/mediaops"
	"kizuna/enginego/brand/shiinario/miscops"
	"kizuna/enginego/brand/shiinario/nativeops"
	runtime "kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/textops"
	"kizuna/enginego/core"
	"kizuna/enginego/core/textcodec"
	"kizuna/enginego/library"
)

var (
	errNotOpen = errors.New("shiinario: game is not open")
	errClosed  = errors.New("shiinario: session is closed")
)

// Session adapts the interpreter and WARC-backed GameData to Kizuna's common
// engine contract. The session owns all per-game state; archive tables and the
// immutable Formats.Json manager are process-wide read-only data.
type Session struct {
	mu sync.Mutex

	dir       string
	extraDirs []string
	cacheDir  string
	manager   *archive.Manager
	// schemeName is the Formats.Json scheme that opened the archives
	// ("Helter Skelter"); ExeFileName keys the GameMap lookup off it, the
	// same way native ScnVm keys it off its Game (scheme) name.
	schemeName string
	data       *game.GameData
	setup     game.GameSetup
	machine   *runtime.Machine
	mediaOps  *mediaops.State
	fonts     *textops.Fonts
	media     *mediaMaterializer

	info       core.Info
	opened     bool
	started    bool
	disposed   bool
	step       core.Step
	lastErr    string
	startTime  time.Time
	active     bool
	mouseX     int
	mouseY     int
	buttons    int
	keys       map[int]bool
	fullScreen bool
	title      string

	frame     runtime.Frame
	textRuns  []core.TextRun
	audio     []core.AudioEvent
	audioTracks map[int]*audioTrack
	audioChannelHandle map[uint32]int
	moviePaths map[int]string
	movieVolumes map[int]int
	frameCounter int
	textLogs     int
	deadLogged   bool
	lastComposedGen uint64
	lastComposeAddr uintptr
	lastComposeLen int

	movie movieCycle
	surfaceMovies map[int]*movieCycle
	movieSequence uint32
	movieFrameSequence uint64
	movieMat *mediaMaterializer

	pendingDialog *runtime.DialogRequest
	promptEdit    string
}

var (
	_ core.Engine                = (*Session)(nil)
	_ core.OpenerExtras          = (*Session)(nil)
	_ core.Closer                = (*Session)(nil)
	_ core.StepReporter          = (*Session)(nil)
	_ core.TextRunReporter       = (*Session)(nil)
	_ core.PlaybackFrameDriver   = (*Session)(nil)
	_ core.NamePrompter          = (*Session)(nil)
	_ core.YesNoPrompter         = (*Session)(nil)
	_ core.AudioNotifier         = (*Session)(nil)
	_ core.MovieExposer          = (*Session)(nil)
	_ core.MovieFinisher         = (*Session)(nil)
	_ core.PromptDialogExposer   = (*Session)(nil)
	_ core.PromptTextSetter      = (*Session)(nil)
)

// New creates a closed session. OpenExtras owns all resources acquired later.
func New() *Session {
	return &Session{
		active:             true,
		keys:               make(map[int]bool),
		audioTracks:        make(map[int]*audioTrack),
		audioChannelHandle: make(map[uint32]int),
		moviePaths:         make(map[int]string),
		movieVolumes:       make(map[int]int),
		step:               core.StepContinue,
	}
}

func (s *Session) Open(dir string) (core.Info, error) {
	return s.OpenExtras(dir, nil, "")
}

// OpenExtras selects the game's encryption scheme, opens the primary and
// companion WAR archives, then creates the versioned SCN machine. Cache data is
// namespaced by the game directory. Saves live in the game's save/ directory.
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	if strings.TrimSpace(dir) == "" {
		return core.Info{}, errors.New("shiinario: empty game directory")
	}
	stat, err := os.Stat(dir)
	if err != nil || !stat.IsDir() {
		return core.Info{}, fmt.Errorf("shiinario: game directory is unavailable: %s", dir)
	}

	gameDir := dir
	if resolved, ok := library.FindShiinaRioDataDirectory(dir); ok {
		gameDir = resolved
	}
	dir = gameDir

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.closeLocked(); err != nil {
		core.Logf("shiinario: previous session close: %v", err)
	}

	manager := archive.EnsureDefaultManager()
	if manager == nil || len(manager.KnownSchemes()) == 0 {
		return core.Info{}, errors.New("shiinario: embedded Formats.Json has no usable schemes")
	}
	scheme, err := selectScheme(gameDir, extraDirs, manager)
	if err != nil {
		return core.Info{}, err
	}
	data, err := game.OpenGameDataWithExtras(gameDir, extraDirs, scheme.Name, warcOpener{manager: manager})
	if err != nil {
		// Native throws when no archive opens under the exe-mapped scheme.
		// Retry once with the detector's pick (renamed/missing exe case)
		// before giving up, and say so in the log.
		if alt := detectSchemeName(gameDir, extraDirs, manager); alt != "" && alt != scheme.Name {
			core.Logf("shiinario: scheme %q opened no archive (%v); retrying with detected scheme %q", scheme.Name, err, alt)
			if altData, altErr := game.OpenGameDataWithExtras(gameDir, extraDirs, alt, warcOpener{manager: manager}); altErr == nil {
				if altScheme := manager.Scheme(alt); altScheme != nil {
					scheme, data, err = altScheme, altData, nil
				}
			}
		}
	}
	if err != nil {
		core.Logf("shiinario: open archives failed dir=%s scheme=%q err=%v", gameDir, scheme.Name, err)
		return core.Info{}, err
	}
	if err := data.LoadEVB(""); err != nil {
		core.Logf("%v", err)
	}
	fail := func(openErr error) (core.Info, error) {
		_ = data.Close()
		return core.Info{}, openErr
	}

	setup, err := game.ReadGameSetup(data)
	if err != nil {
		return fail(err)
	}
	// The legacy path is a read-only source. A clean install creates only
	// the game's save/ folder, while older saves remain available to migrate.
	if legacy := legacySaveRoot(cacheDir); legacy != "" {
		migrateSaveFolder(filepath.Join(legacy, game.FolderName(setup.Game)), setup.SaveFolder)
	}
	// Native has no size guard (WindowWidth=0 yields a 0-size window), but a
	// zero/absurd INI size here means unparsable config, not a real game:
	// fall back to the 800x600 defaults and log, instead of refusing to open.
	if setup.Width <= 0 || setup.Height <= 0 {
		core.Logf("shiinario: invalid screen size %dx%d in INI, using 800x600", setup.Width, setup.Height)
		setup.Width, setup.Height = 800, 600
	}
	if setup.Width > 8192 || setup.Height > 8192 || int64(setup.Width)*int64(setup.Height) > 16<<20 {
		return fail(fmt.Errorf("shiinario: screen size %dx%d exceeds safe session limits", setup.Width, setup.Height))
	}
	// Native LoadModule reads the boot module through the host's ReadFile,
	// which is GameData.Read: an archive stem lookup only, so a loose .scn in
	// the game folder is not a boot fallback (the loose fallback belongs to
	// ReadScriptFile for files the scripts open). Keep the archive as the
	// authoritative source, but fall back to a loose boot script with a log
	// line instead of refusing to open: LoadBootModule reads through
	// readGameFile (archive-first, then loose), so this only deviates for
	// loose-only installs that native would reject outright.
	if bootSize, ok := data.Size(setup.StartScript); !ok {
		if _, loose := data.LooseFile(setup.StartScript); !loose {
			return fail(fmt.Errorf("shiinario: boot script %q is missing from the archives", setup.StartScript))
		}
		core.Logf("shiinario: boot script %q not in archives; using loose file (deviation from native)", setup.StartScript)
	} else {
		core.Logf("shiinario: open scheme=%q version=%s start=%q (%d bytes) screen=%dx%d bpp=%d save=%s",
			scheme.Name, setup.Version, setup.StartScript, bootSize, setup.Width, setup.Height, setup.Bpp, setup.SaveFolder)
	}
	cache := core.GameCacheDir(cacheDir, dir)
	if cache == "" {
		cache = filepath.Join(os.TempDir(), "kizuna-shiinario")
	}

	// Host callbacks are made during machine construction and boot-module loading,
	// so publish the resolved paths and GameData before creating the VM.
	s.dir = dir
	s.extraDirs = append(s.extraDirs[:0], extraDirs...)
	s.cacheDir = cache
	s.manager = manager
	s.schemeName = scheme.Name
	s.data = data
	s.setup = setup
	s.media = newMediaMaterializer(filepath.Join(cache, "media"))
	s.movieMat = s.media
	s.frame = runtime.Frame{}
	s.textRuns = s.textRuns[:0]
	s.audio = s.audio[:0]
	clear(s.audioTracks)
	clear(s.audioChannelHandle)
	clear(s.moviePaths)
	clear(s.movieVolumes)
	s.lastComposedGen = 0
	s.lastComposeAddr = 0
	s.lastComposeLen = 0
	s.movie = movieCycle{handle: -1}
	clear(s.surfaceMovies)
	s.pendingDialog = nil
	s.promptEdit = ""
	s.frameCounter = 0
	s.textLogs = 0
	s.deadLogged = false
	s.started = false
	s.disposed = false
	s.lastErr = ""
	s.startTime = time.Now()
	s.active = true
	s.mouseX, s.mouseY, s.buttons = 0, 0, 0
	clear(s.keys)

	version, err := engineVersion(setup.Version)
	if err != nil {
		return fail(err)
	}
	// RIO.INI's Bpp (parsed in ReadGameSetup, default 24) drives the surface
	// Native never reads Bpp from RIO.INI: MakePages always creates 24-bit
	// pages (ScnVm::Bpp = 24 constant) and the blend kernels assume 3-byte
	// rows. Passing an INI Bpp=32 through would silently black every page
	// surface, so the parsed value is logged and ignored.
	if setup.Bpp != 24 {
		core.Logf("shiinario: RIO.INI Bpp=%d ignored (native pages are always 24-bit)", setup.Bpp)
	}
	// Vram follows native MakePages: 0 maps to 1 page, negative to none.
	vramPages := setup.Vram
	if vramPages == 0 {
		vramPages = 1
	}
	machine, err := runtime.NewMachine(runtime.Config{
		EngineVersion:     version,
		Version:           setup.Version,
		Game:              setup.Game,
		ScreenWidth:       setup.Width,
		ScreenHeight:      setup.Height,
		Bpp:               24,
		VramPages:         vramPages,
		Background:        setup.Background,
		SaveFolder:        setup.SaveFolder,
		LargeAddressAware: scheme.LargeAddressAware,
	}, hostAdapter{s})
	if err != nil {
		return fail(err)
	}
	s.machine = machine
	s.fonts = textops.NewFonts()
	// Native hosts log every passed-over script error (GameSession.Log →
	// <SaveFolder>/engine.log); without this callback boot faults are
	// invisible. Throttle: the first 100 lines verbatim, then every 500th,
	// so a fault-looping script cannot flood the log or the frame path.
	var passedErrors int64
	machine.ScriptErrorPassed = func(message string) {
		passedErrors++
		if passedErrors <= 100 || passedErrors%500 == 0 {
			core.Logf("shiinario: script error passed over (#%d): %s", passedErrors, message)
		}
	}
	textops.Register(machine)
	graphicsops.Register(machine)
	fileops.Register(machine)
	s.mediaOps = mediaops.Register(machine)
	miscops.Register(machine)
	nativeops.Register(machine)
	bootScript, err := textcodec.EncodeCP932(setup.StartScript)
	if err != nil {
		fileops.Close(machine)
		miscops.Close(machine)
		nativeops.Close(machine)
		s.machine = nil
		_ = machine.Close()
		return fail(fmt.Errorf("shiinario: encode boot script path: %w", err))
	}
	if err := machine.LoadBootModule(string(bootScript)); err != nil {
		fileops.Close(machine)
		miscops.Close(machine)
		nativeops.Close(machine)
		s.machine = nil
		_ = machine.Close()
		return fail(err)
	}
	entryCount := len(data.Names(".SCN"))
	if entryCount == 0 {
		entryCount = 1
	}
	s.info = core.Info{
		Width: setup.Width, Height: setup.Height, Title: setup.Game,
		Version: setup.Version, SceneCount: entryCount, EntryCount: entryCount,
	}
	s.title = setup.Game
	core.Logf("shiinario: opened %q dir=%s scheme=%q version=%s scenes=%d", setup.Game, dir, scheme.Name, setup.Version, entryCount)
	s.opened = true
	s.disposed = false
	s.step = core.StepContinue
	return s.info, nil
}

// migrateSaveFolder copies top-level save files from the previous
// app-support saves location into the game folder's save/ once. Existing
// destination files always win; subdirectories are skipped (ShiinaRio save
// files are flat).
func migrateSaveFolder(from, to string) {
	if from == "" || to == "" || from == to {
		return
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		return
	}
	copied := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		dst := filepath.Join(to, entry.Name())
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(from, entry.Name()))
		if err != nil {
			continue
		}
		if err := os.WriteFile(dst, data, 0o644); err == nil {
			copied++
		}
	}
	if copied > 0 {
		core.Logf("shiinario: migrated %d save file(s) %s -> %s", copied, from, to)
	}
}

func legacySaveRoot(cacheDir string) string {
	if strings.TrimSpace(cacheDir) == "" {
		return ""
	}
	// player_screen supplies <app-support>/cache/kizuna. Older builds placed
	// ShiinaRio saves in the neighboring app-support saves directory.
	return filepath.Join(filepath.Dir(filepath.Dir(cacheDir)), "saves", "shiinario")
}

func engineVersion(text string) (int, error) {
	// Native: lround(stod(Version) * 100), no range check — unlisted
	// versions fall back to the newest layout table (ops_v249) inside
	// vm.LoadOpcodes. Rounding (not truncation) matters for spellings
	// like "2.475".
	text = strings.TrimSpace(text)
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("shiinario: invalid engine version %q", text)
	}
	return int(math.Round(value * 100)), nil
}

func (s *Session) closeLocked() error {
	var closeErr error
	if s.fonts != nil {
		s.fonts.Close()
		s.fonts = nil
	}
	if s.machine != nil {
		fileops.Close(s.machine)
		miscops.Close(s.machine)
		nativeops.Close(s.machine)
		closeErr = s.machine.Close()
		s.machine = nil
	}
	if s.data != nil {
		if err := s.data.Close(); err != nil && closeErr == nil {
			closeErr = err
		}
		s.data = nil
	}
	s.mediaOps = nil
	s.schemeName = ""
	s.opened = false
	s.started = false
	s.disposed = true
	s.frame = runtime.Frame{}
	s.textRuns = s.textRuns[:0]
	s.audio = s.audio[:0]
	clear(s.audioTracks)
	clear(s.audioChannelHandle)
	clear(s.moviePaths)
	clear(s.movieVolumes)
	s.lastComposedGen = 0
	s.lastComposeAddr = 0
	s.lastComposeLen = 0
	s.pendingDialog = nil
	s.movie = movieCycle{handle: -1}
	clear(s.surfaceMovies)
	return closeErr
}

// Close releases interpreter-owned memory before closing archive files so no
// scheduler or prefetch callback can read through a closed archive handle.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *Session) AssetSize(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.data == nil {
		return 0
	}
	if size, ok := s.data.Size(decodeScriptPath(path)); ok && size >= 0 {
		if size > int64(int(^uint(0)>>1)) {
			return 0
		}
		return int(size)
	}
	if loose, ok := s.data.LooseFile(decodeScriptPath(path)); ok {
		if info, err := os.Stat(loose); err == nil && info.Size() <= int64(int(^uint(0)>>1)) {
			return int(info.Size())
		}
	}
	return 0
}

func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	if dst == nil || n <= 0 {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.data == nil {
		return 0
	}
	data, ok := s.readGameFile(decodeScriptPath(path))
	if !ok || len(data) == 0 {
		return 0
	}
	if len(data) > n {
		data = data[:n]
	}
	copy(unsafe.Slice((*byte)(dst), len(data)), data)
	return len(data)
}

// readGameFile is the Host.ReadFile order: the mounted archives first
// (GameData.Read stem lookup), loose game-folder files only on an archive
// miss, matching ReadScriptFile's archive-then-loose visibility. The boot
// module also goes through here (see OpenExtras: archive first, loose
// fallback logged).
func (s *Session) readGameFile(name string) ([]byte, bool) {
	if s.data == nil || name == "" {
		return nil, false
	}
	if data, err := s.data.Read(name); err == nil {
		return data, true
	}
	path, ok := s.data.LooseFile(name)
	if !ok {
		return s.data.ReadEVB(name)
	}
	data, err := os.ReadFile(path)
	return data, err == nil
}

func decodeScriptPath(name string) string {
	// Runtime Host strings preserve the bytes of the original SCN path, which is
	// CP932 on disk. Decode at the filesystem boundary; ASCII paths are unchanged.
	return game.DecodeCP932([]byte(name))
}
