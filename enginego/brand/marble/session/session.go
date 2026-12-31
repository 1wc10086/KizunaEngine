// Package session owns one Marble player. The interpreter controls execution,
// the stage paints an immutable projection, and the host owns only device I/O.
package session

import (
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"kizuna/enginego/brand/marble/persist"
	"kizuna/enginego/brand/marble/resource"
	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
	"kizuna/enginego/core"
)

const (
	defaultBudget = 384
	maxBudget     = 8192
	defaultTitle  = "Marble Engine"
)

var errNotOpen = errors.New("marble: session is not open")

var (
	_ core.Engine              = (*Session)(nil)
	_ core.OpenerExtras        = (*Session)(nil)
	_ core.Closer              = (*Session)(nil)
	_ core.StepReporter        = (*Session)(nil)
	_ core.PlaybackFrameDriver = (*Session)(nil)
)

type message struct {
	Speaker, Text, Voice string
	File                 string
	Offset               int
	Mark                 int
}

type Session struct {
	mu sync.Mutex

	info        core.Info
	root        string
	cache       string
	ownTemp     bool
	packs       *resource.Set
	vm          *script.Machine
	render      *stage.Renderer
	store       persist.Store
	slotRows    map[uint32]slotRow
	edition     edition
	global      globalState
	native      persist.NativeProgress
	nativeKaiso persist.NativeKaiso
	globalDirty bool

	step    core.Step
	lastErr string
	clock   clock

	visual               picture
	clip                 clipPlayback
	moviePath            string
	movieSerial          int
	effectPixels         effectSurfaces
	effectStep           int
	message              message
	page                 []message
	pageSpeaker          string
	history              []message
	reveal               int
	revealRequested      int
	revealQueuedThisTick bool
	frameInput           bool
	glyphs               int
	glyphCues            []glyphDirective
	glyphCue             int
	textCueWaitBase      time.Duration
	nextGlyph            time.Duration
	waitStarted          time.Duration
	cursorFrame          int
	advanceAt            time.Duration
	messageOpen          bool
	messageAtTop         bool
	hidden               bool
	unread               bool
	waitUntil            time.Duration
	waitVoice            bool
	stopOnInput          bool
	caption              string
	// textMode selects the text presentation layout. The original stores the
	// `mode` operand in engine field 13184 and swaps between the windowed and
	// full-screen layouts; 0 is the default windowed layout.
	textMode      int
	gaugeAt       time.Duration
	gaugePrevious int
	gaugeLast     int
	x, y          int
	pressed       bool
	keyboardItem  int
	dragging      bool
	lastDragY     int

	maps            map[string][]hotspot
	titleMap        string
	world           roadMap
	training        map[int]trainingLevel
	tree            [][]treeNode
	actorSets       map[string][]actorPiece
	backgroundSets  map[string][]actorPiece
	selection       selection
	ui              panelState
	checkpoints     []checkpoint
	checkpointIndex int
	choicePreset    [3]int
	replay          *replayState
	replayIndex     []replayIndex
	routeRecord     *routeRecord
	appearance      image.Image
	generated       map[string]image.Image
	generatedID     uint64

	bgm         string
	voice       string
	voiceUntil  time.Duration
	lastVoice   string
	pending     []core.AudioEvent
	trackCache  map[trackKey]trackFile
	curSounds   map[uint32]string
	bgmStopAt   time.Duration
	lastAuto    bool
	lastSkip    bool
	autoBlocked bool
	skipBlocked bool

	openRequest string
	requestID   uint32

	frameOnly    bool // an active GPU list makes the next bitmap a forced write
	lastPixels   uint64
	textRuns     []core.TextRun
	frame        stage.Frame
	frameKey     uint64
	curRevision  uint64
	galleries    map[string]gallery
	replayThumbs map[string]string
}

type clock struct {
	started time.Time
	paused  time.Duration
	now     time.Duration
}

func (c *clock) sample(at time.Time, paused uint32) {
	if c.started.IsZero() {
		c.started = at
	}
	c.paused += time.Duration(paused) * time.Millisecond
	c.now = max(c.now, at.Sub(c.started)-c.paused)
}

func New() *Session {
	return &Session{}
}

func (s *Session) Open(dir string) (core.Info, error) {
	return s.OpenExtras(dir, nil, "")
}

func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.packs != nil {
		return core.Info{}, errors.New("marble: a session cannot be reopened")
	}
	root := resource.FindGameDir(dir)
	if root == "" {
		return core.Info{}, fmt.Errorf("marble: missing mg_data.mbl and mg_gra.mbl under %s", dir)
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return core.Info{}, err
	}
	packs, err := resource.Open(root, extraDirs)
	if err != nil {
		return core.Info{}, err
	}
	cache := core.GameCacheDir(cacheDir, root)
	owned := false
	if !core.EnsureDir(cache) {
		cache, err = os.MkdirTemp("", "kizuna-marble-")
		if err != nil {
			_ = packs.Close()
			return core.Info{}, err
		}
		owned = true
	}
	s.root, s.packs, s.cache, s.ownTemp = root, packs, cache, owned
	for _, diagnostic := range packs.Diagnostics {
		core.Logf("marble: %s", diagnostic)
	}
	s.store = persist.New(root)
	s.edition = s.embeddedEdition()
	if _, ok := packs.Stat(resource.Script, "_config"); ok {
		data, err := packs.Read(resource.Script, "_config")
		if err == nil {
			s.edition, err = readEdition(s.edition, data)
		}
		if err != nil {
			_ = s.closeLocked()
			return core.Info{}, err
		}
	}
	if len(s.edition.QuickButtons) == 0 {
		s.edition.QuickButtons = legacyQuickButtons(packs.ScriptEdition())
	}
	s.edition.AutoSpeed = readAutoSpeed(s.edition.NativeConfig, packs.ScriptEdition())
	s.global = newGlobal()
	s.global.Options = s.edition.defaults()
	if err := s.store.ReadGlobal(&s.global); err != nil {
		_ = s.closeLocked()
		return core.Info{}, err
	}
	s.global.init()
	s.importNativeProgress()
	s.render = stage.NewRenderer(s.image)
	s.render.LowMemory(s.settings().SaveMemory)
	s.generated = make(map[string]image.Image)
	s.trackCache = make(map[trackKey]trackFile)
	s.curSounds = make(map[uint32]string)
	s.vm = script.New(s.scriptBytes)
	for name, value := range s.global.Flags {
		s.vm.SetVar(name, value)
	}
	if data, err := packs.Read(resource.Script, "map"); err == nil {
		s.maps, err = readMaps(data)
		if err != nil {
			_ = s.closeLocked()
			return core.Info{}, err
		}
	}
	s.titleMap = s.findTitleMap()
	if _, ok := packs.Stat(resource.Script, "_sprset"); ok {
		data, err := packs.Read(resource.Script, "_sprset")
		if err == nil {
			s.actorSets, err = parseActorSets(data)
		}
		if err != nil {
			_ = s.closeLocked()
			return core.Info{}, err
		}
	}
	if _, ok := packs.Stat(resource.Script, "_bgset"); ok {
		data, err := packs.Read(resource.Script, "_bgset")
		if err == nil {
			s.backgroundSets, err = parseGraphicSets("_BGSET", data)
		}
		if err != nil {
			_ = s.closeLocked()
			return core.Info{}, err
		}
	}
	if data, err := packs.Read(resource.Script, "view"); err == nil {
		s.galleries, err = readGalleries(data)
		if err != nil {
			_ = s.closeLocked()
			return core.Info{}, err
		}
		s.importNativeViewed()
	}
	if data, err := s.scriptBytes("sys_flashbak"); err == nil {
		for _, item := range readReplayIndex(data) {
			file, _, _ := strings.Cut(item.Script, ":")
			if _, ok := packs.Stat(resource.Script, "k_"+file); ok {
				// The native selector starts its wrapper (music, scene setup),
				// not the raw gameplay entry named by the catalogue.
				item.NativeTarget = "k_" + file
				s.replayIndex = append(s.replayIndex, item)
			} else if _, ok := packs.Stat(resource.Script, file); ok {
				s.replayIndex = append(s.replayIndex, item)
			}
		}
		if kaiso, err := persist.ReadKaiso(s.root); err == nil {
			s.nativeKaiso = kaiso
		} else if !errors.Is(err, os.ErrNotExist) {
			core.Logf("marble: cannot import original recollection: %v", err)
		}
	}
	title := s.edition.Title
	if title == "" {
		title = filepath.Base(root)
	}
	if title == "" || title == "." {
		title = defaultTitle
	}
	s.info = core.Info{
		Width: stage.Width, Height: stage.Height, Title: title, Version: "Marble",
		SceneCount: len(s.scenesLocked()), EntryCount: len(packs.Names(resource.Script)),
	}
	s.visual.Scene.Clear = 0xff000000
	s.x, s.y, s.keyboardItem = -1, -1, -1
	s.dirty()
	return s.info, nil
}

func (s *Session) scriptBytes(name string) ([]byte, error) {
	if _, ok := s.packs.Stat(resource.Script, name); !ok {
		return nil, fmt.Errorf("%w: %s", script.ErrNotFound, name)
	}
	return s.packs.Read(resource.Script, name)
}

func (s *Session) image(name string) (image.Image, error) {
	if img, ok := s.generated[name]; ok {
		return img, nil
	}
	if name, ok := strings.CutPrefix(name, backgroundSourcePrefix); ok {
		return s.packs.Image(name)
	}
	if overlay, ok := strings.CutPrefix(name, overlayTexturePrefix); ok {
		return s.overlayTexture(overlay)
	}
	if object, ok := strings.CutPrefix(name, objectTexturePrefix); ok {
		return s.objectTexture(object)
	}
	if emotion, ok := strings.CutPrefix(name, emotionTexturePrefix); ok {
		return s.emotionTexture(emotion)
	}
	if training, ok := strings.CutPrefix(name, trainingTexturePrefix); ok {
		return s.trainingHighlight(training)
	}
	if clip, ok := strings.CutPrefix(name, clipStillPrefix); ok {
		return s.clipStill(clip)
	}
	if key, ok := strings.CutPrefix(name, "#"); ok {
		key = strings.ToUpper(key)
		if len(s.backgroundSets[key]) != 0 {
			return s.compositeBackground(key)
		}
		if len(s.actorSets[key]) != 0 {
			return s.compositeActor(key)
		}
	}
	img, err := s.packs.Image(name)
	if err != nil {
		return nil, err
	}
	if mask := s.actorMask(name); mask != "" {
		coverage, err := s.packs.Image(mask)
		if err != nil {
			return nil, err
		}
		return stage.ActorCoverage(img, coverage)
	}
	if s.usesPackedActors() {
		b := img.Bounds()
		upper := strings.ToUpper(name)
		if strings.HasPrefix(upper, "B") && b.Dx() >= 2 && b.Dx()%2 == 0 {
			// Standing sprites and expression patches store coverage to the
			// right of their color plane on the later engines.
			return sheetCoverage(img, b.Dx()/2, b.Dy(), 0)
		}
		if strings.HasPrefix(upper, "A") && b.Dx() == 2*stage.Width && b.Dy() > stage.Height {
			// Tall stills used by SCROLL also have a right-hand mask. Keep
			// the full height of the color plane for the moving viewport.
			if cropper, ok := img.(interface {
				SubImage(image.Rectangle) image.Image
			}); ok {
				return cropper.SubImage(image.Rect(b.Min.X, b.Min.Y, b.Min.X+stage.Width, b.Max.Y)), nil
			}
		}
	}
	return img, nil
}

func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *Session) closeLocked() error {
	if s.packs == nil {
		return nil
	}
	err := errors.Join(s.writeProgress(), s.packs.Close())
	s.packs, s.vm, s.render = nil, nil, nil
	s.frame = stage.Frame{}
	s.generated, s.trackCache, s.textRuns, s.pending = nil, nil, nil, nil
	if s.ownTemp {
		err = errors.Join(err, os.RemoveAll(s.cache))
	}
	return err
}

func (s *Session) Info() core.Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info
}

func (s *Session) CurrentStep() core.Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.step
}

func (s *Session) Start(entry uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if entry != 0 {
		return s.step, fmt.Errorf("marble: unknown entry %d", entry)
	}
	s.clock.sample(time.Now(), 0)
	return s.startLocked("main")
}

func (s *Session) startLocked(target string) (core.Step, error) {
	if err := s.resetScenario(target); err != nil {
		return s.fail(err)
	}
	return s.pump(defaultBudget)
}

func (s *Session) resetScenario(target string) error {
	if err := s.vm.Start(target); err != nil {
		return err
	}
	for name, value := range s.global.Flags {
		s.vm.SetVar(name, value)
	}
	s.vm.SetNameMode(s.settings().Names != s.edition.Names)
	s.step = core.StepContinue
	s.lastErr = ""
	s.ui = panelState{}
	s.selection = selection{}
	s.waitUntil, s.waitVoice, s.stopOnInput = 0, false, false
	s.page, s.history, s.checkpoints = nil, nil, nil
	s.message, s.reveal, s.glyphs = message{}, 0, 0
	s.glyphCues, s.glyphCue, s.textCueWaitBase, s.revealRequested = nil, 0, -1, 0
	s.bgAnimationStop()
	s.clearClip()
	s.clearClipStill()
	s.moviePath = ""
	s.releasedEffects()
	s.visual = picture{}
	s.messageOpen, s.hidden = false, false
	s.textMode, s.messageAtTop = 0, false
	s.cutAudio()
	s.dirty()
	return nil
}

func (s *Session) Run(budget uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock.sample(time.Now(), 0)
	return s.pump(int(min(budget, maxBudget)))
}

func (s *Session) pump(budget int) (core.Step, error) {
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if s.updateTimed() {
		s.dirty()
	}
	if s.ui.kind != panelNone || s.step == core.StepFaulted || s.step == core.StepFinished {
		return s.step, nil
	}
	if s.step == core.StepWait && s.clock.now >= s.waitUntil && (!s.waitVoice || s.voice == "") {
		s.waitUntil, s.waitVoice, s.stopOnInput = 0, false, false
		s.step = core.StepContinue
	}
	if budget <= 0 {
		budget = defaultBudget
	}
	for i := 0; i < budget && s.step == core.StepContinue; i++ {
		in, err := s.vm.Next()
		if errors.Is(err, io.EOF) {
			if s.replay != nil {
				if err := s.finishReplay(); err != nil {
					return s.fail(err)
				}
				continue
			}
			s.saveRecording()
			s.step = core.StepFinished
			break
		}
		if err != nil {
			return s.fail(err)
		}
		if err := s.command(in); err != nil {
			return s.fail(fmt.Errorf("marble: %s:%d (byte %d), %s: %w", in.File, in.Line, in.Offset, in.Name, err))
		}
	}
	return s.step, nil
}

func (s *Session) fail(err error) (core.Step, error) {
	s.lastErr = err.Error()
	s.step = core.StepFaulted
	// Publish the terminal step; the batched host fetches LastError only after
	// receiving a valid step. Returning an RPC error here would stall polling.
	return s.step, nil
}

func (s *Session) reg(name string) int {
	v, _ := s.vm.Var(name)
	return int(v.Int)
}

func (s *Session) dirty() { s.curRevision++ }

func (s *Session) beginMessage(m message, waitForInput bool) {
	s.message = m
	if file := strings.ToLower(m.File); file != "" && s.replay == nil && !s.global.SceneVisits[file] {
		s.global.SceneVisits[file] = true
		s.globalDirty = true
	}
	s.revealRequested = 0
	s.cursorFrame, s.waitStarted = 0, s.clock.now
	s.unread = !s.global.Read[messageKey(m)] && (m.Mark <= 0 || !persist.HasBit(s.native.Read[:], m.Mark))
	s.global.Read[messageKey(m)] = true
	s.globalDirty = true
	s.messageOpen = s.reg("S000") == 0
	s.hidden = false
	s.glyphs = glyphCount(m.Text)
	s.glyphCues, s.glyphCue, s.textCueWaitBase = graphicCues(m.Text), 0, -1
	s.reveal, s.nextGlyph = 0, s.clock.now+inlineWait(m.Text, 0)
	s.advanceAt = 0
	if s.settings().TextSpeed == 0 || !s.messageOpen {
		s.reveal = s.glyphs
	}
	if len(s.history) == maxHistory {
		copy(s.history, s.history[1:])
		s.history = s.history[:len(s.history)-1]
	}
	s.history = append(s.history, m)
	if waitForInput {
		s.step = core.StepAwaitInput
		s.rememberCheckpoint()
	}
	s.dirty()
}

func (s *Session) wait(d time.Duration, skippable bool) {
	if d <= 0 {
		return
	}
	s.vm.SetVar("S019", script.IntValue(0))
	s.waitUntil = s.clock.now + d
	s.stopOnInput = skippable
	s.step = core.StepWait
}

func (s *Session) request(name string) {
	s.openRequest = name
	s.requestID++
}

func (s *Session) Text() core.TextState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return core.TextState{Speaker: s.message.Speaker, Text: displayText(s.message.Text), Awaiting: uint32(s.step)}
}

func (s *Session) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastErr
}

func (s *Session) TextList() []core.TextUnit {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.packs == nil {
		return nil
	}
	var out []core.TextUnit
	for _, name := range s.packs.Names(resource.Script) {
		data, err := s.packs.Read(resource.Script, name)
		if err != nil {
			continue
		}
		for _, row := range script.DialogueRecords(data) {
			out = append(out, core.TextUnit{ID: fmt.Sprintf("%s:%d", name, row.Offset), File: name, Text: row.Text})
		}
	}
	return out
}
