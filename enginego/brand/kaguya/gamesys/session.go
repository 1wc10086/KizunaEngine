// Package gamesys runs the AF01/UF01 branch independently of the LINK VM.
package gamesys

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/brand/kaguya/media"
	"kizuna/enginego/core"
)

type Session struct {
	messageTools
	rows []messageRow
	reveal textReveal
	startupDone bool
	moviePath string
	movieSerial int
	skipTarget int32
	actorDefaults *[5]actorLayer
	centers map[string][2]int
	voiceGroups map[string]string
	voiceGroup string
	slotThumbs map[uint32]slotThumbnail
	info core.Info
	step core.Step
	root, cache, saveDir string
	ready bool
	progress nativeProgress
	scenarios []scriptFlag
	messageLog []byte
	logDirty bool
	resumePC int
	slotMeta *nativeSave
	scriptRuntime
	visual visualState
	menu gameMenu
	env gameEnvironment
	loops [4]string
	archives map[string]*format.GameSysArchive
	strings []format.GameSysText
	textOffsets map[int32]string
	flags []byte
	flagsDirty bool
	lastError string
	request string
	requestSerial uint32

	scriptName string
	code []byte
	pc int
	variables map[int32]int32
	choiceVariable int32
	choiceOffsets []int32
	lastLinePC int
	choicePreference int32
	choices []core.Choice
	text core.TextState
	lastMessage int32
	backlog []core.TextUnit
	lineRead, showWindow, skip bool

	frame *gfx.Surface
	dirty bool
	title, messagePlate tile
	choicePlate []tile
	titleButtons []menuButton
	extraButtons []menuButton
	showExtras bool
	storyButtons []menuButton
	mapBackground tile
	mapButtons []menuButton
	choosingRoute bool
	trainHUD bool
	buttonHover, buttonPress string
	background picture
	foreground picture
	sprites map[uint16]picture

	events []core.AudioEvent
	bgm string
	voice bool
	lastVoice string
}

type picture struct {
	name string
	image *format.Image
}

type tile struct {
	group, ticks int
	image *format.Image
	rect image.Rectangle
	x, y int
}

type menuButton struct {
	key, label string
	states []tile
}

func (s *Session) Open(dir string) (core.Info, error) { return s.OpenExtras(dir, nil, "") }

func (s *Session) OpenExtras(dir string, _ []string, cacheDir string) (info core.Info, err error) {
	root, ok := format.FindGameDir(dir)
	if !ok {
		return info, errors.New("kaguya: missing GAME_SYS installation")
	}
	script := format.LegacyScriptPath(root)
	if script == "" {
		return info, errors.New("kaguya: missing AF01 scenario archive")
	}
	*s = Session{root: root, archives: make(map[string]*format.GameSysArchive), variables: make(map[int32]int32), sprites: make(map[uint16]picture), showWindow: true, lastMessage: -1}
	defer func() {
		if err != nil {
			s.Close()
		}
	}()
	// Flutter plays extracted files by path. Keep them per installation
	// and separate from the native SAVE directory copied between devices.
	s.cache = media.AudioDir(cacheDir, root)
	s.saveDir = filepath.Join(root, "SAVE")
	if err := os.MkdirAll(s.saveDir, 0o755); err != nil {
		return info, err
	}
	if !core.EnsureDir(s.cache) {
		s.cache = ""
	}
	archiveDir := filepath.Dir(script)
	items, err := os.ReadDir(archiveDir)
	if err != nil {
		return info, err
	}
	for _, item := range items {
		key := strings.TrimSuffix(strings.ToLower(item.Name()), ".arc")
		switch key {
		case "tblstr", "tblstr.chs":
			if key == "tblstr.chs" && len(s.strings) != 0 {
				continue
			}
			path := filepath.Join(archiveDir, item.Name())
			stat, err := os.Stat(path)
			if err != nil {
				return info, err
			}
			if stat.Size() > 32<<20 {
				return info, errors.New("kaguya: UF01 string table exceeds size limit")
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return info, err
			}
			s.strings, s.textOffsets, err = format.ReadGameSysText(path, data)
			if err != nil {
				return info, err
			}
		case "parts", "scr", "bg_", "sp_", "cg_", "cgw", "bgm", "wav", "vo1", "vo2", "anm01", "anm02", "anm03":
			archive, err := format.OpenGameSysArchive(filepath.Join(archiveDir, item.Name()))
			if err != nil {
				return info, err
			}
			s.archives[key] = archive
		}
	}
	// 部分中文包在保留原版 ARC 的同时提供整包替换。必须等目录
	// 扫描完再处理，避免文件名排序决定最终使用哪个版本。
	for _, item := range items {
		name := strings.ToLower(item.Name())
		key, ok := strings.CutSuffix(name, ".chsarc")
		if !ok || (key != "parts" && key != "bg_" && key != "cg_" && key != "sp_") {
			continue
		}
		patch, err := format.OpenGameSysArchive(filepath.Join(archiveDir, item.Name()))
		if err != nil {
			if s.archives[key] == nil {
				return info, err
			}
			continue
		}
		if base := s.archives[key]; base != nil {
			// 只替换完整的包，残缺的安装不能导致原有按钮和背景消失。
			complete := true
			for _, resource := range base.Names() {
				if !patch.Has(resource) {
					complete = false
					break
				}
			}
			if !complete {
				patch.Close()
				continue
			}
			base.Close()
		}
		s.archives[key] = patch
	}
	if len(s.strings) == 0 || s.archives["scr"] == nil || s.archives["parts"] == nil {
		return info, errors.New("kaguya: incomplete GAME_SYS installation")
	}
	s.applyCharacterSubstitution()
	if err := s.loadArtwork(); err != nil {
		return info, err
	}
	size := s.artworkSize()
	s.info = core.Info{Title: filepath.Base(root), Version: "GAME_SYS AF01/UF01/WFL1", Width: size.X, Height: size.Y}
	s.frame = gfx.New(s.info.Width, s.info.Height)
	s.flags = make([]byte, len(s.strings))
	if err := s.loadProgress(); err != nil {
		return info, err
	}
	if err := s.loadMessageArt(); err != nil {
		return info, err
	}
	s.loadEnvironment()
	s.loadActorLayout()
	s.resetVisual()
	s.ready = true
	return s.info, nil
}

func (s *Session) Close() error {
	err := s.Checkpoint()
	s.ready = false
	for k, a := range s.archives {
		err = errors.Join(err, a.Close())
		delete(s.archives, k)
	}
	return err
}

func (s *Session) Info() core.Info { return s.info }
func (s *Session) CurrentStep() core.Step { return s.step }
func (s *Session) Text() core.TextState { return s.text }
func (s *Session) Choices() []core.Choice { return s.choices }
func (s *Session) TextList() []core.TextUnit { return s.backlog }
func (s *Session) LastError() string { return s.lastError }
func (s *Session) ComposeWritesBGRA() bool { return true }

func (s *Session) State() core.State {
	visible := s.step == core.StepAwaitInput && s.showWindow && !s.menu.active()
	return core.State{
		PC: uint32(s.pc), Bgm: s.bgm, MessageWindowVisible: visible, EngineMessageWindow: true,
		MessageUnread: visible && !s.lineRead, CeaseSkip: !s.env.enabled(0x44),
		ReplayActive: s.menu.replaying, SkipUnread: s.env.enabled(0x3c), AutoWait: s.env.autoWait(),
		Animating: s.visualAnimating(), WaitMs: s.visualWaitMs(),
		HostRequest: s.request, HostRequestSerial: s.requestSerial,
	}
}

const exitRequested = "exit"

func (s *Session) SetOption(key uint32, value bool) {
	switch key {
	case 0:
		s.showWindow = value
	case 2:
		s.auto = value
		if value && s.repeating {
			s.finishVoice()
		}
	case 1:
		s.skip = value
		if value {
			s.finishVoice()
			s.finishReveal()
		}
	}
	s.dirty = true
}

func (s *Session) Start(entry uint32) (core.Step, error) {
	if s.frame == nil {
		return s.fail(errors.New("GAME_SYS session is closed"))
	}
	s.resetMenu()
	s.showExtras = false
	s.moviePath = ""
	s.finishReveal()
	s.skipTarget = 0
	s.resetScript()
	s.resetVisual()
	s.resetScenarios()
	s.finishVoice()
	for i, name := range s.loops {
		if name != "" {
			s.stopLoop(uint32(i))
		}
	}
	s.slotMeta, s.messageLog, s.resumePC = nil, nil, 0
	s.request = ""
	s.stopPlaybackMode()
	s.resetTools()
	s.showWindow, s.skip = true, false
	s.buttonHover, s.buttonPress = "", ""
	s.pc, s.lastMessage = 0, -1
	s.step, s.dirty = core.StepAwaitTitle, true
	s.text, s.lastError = core.TextState{}, ""
	s.lastVoice = ""
	s.choices, s.backlog, s.rows, s.history = nil, nil, nil, nil
	s.choosingRoute = false
	clear(s.sprites)
	clear(s.variables)
	s.background, s.foreground = picture{}, picture{}
	// Only the initial boot runs logo.scr. prog.scr subsequently enters
	// the title through opcode 54, including after the staff roll.
	if !s.startupDone && s.ready {
		s.startupDone = true
		if err := s.loadScript("logo.scr"); err != nil {
			return s.fail(err)
		}
		s.step = core.StepContinue
		return s.Run(4096)
	}
	archive := s.archives["bgm"]
	if archive == nil {
		return s.step, nil
	}
	for _, name := range archive.Names() {
		if strings.HasPrefix(name, "01") {
			return s.step, s.startBGM(strings.TrimSuffix(name, ".ogg"))
		}
	}
	return s.step, nil
}

func (s *Session) startStory() (core.Step, error) {
	return s.startScenario()
}

func (s *Session) fail(err error) (core.Step, error) {
	s.step, s.lastError = core.StepFaulted, err.Error()
	return s.step, err
}

func (s *Session) Run(budget uint32) (core.Step, error) {
	if s.menu.active() {
		return s.step, nil
	}
	if s.step == core.StepWait && !s.visualWaiting() {
		s.step = core.StepContinue
	}
	if s.step != core.StepContinue {
		return s.step, nil
	}
	if budget == 0 {
		budget = 4096
	}
	for range min(budget, 65536) {
		address := s.pc
		in, next, err := s.instructionAt(address)
		if err == nil {
			s.pc = next
			err = s.execute(in)
			if err == nil {
				s.recordInstruction(in, address)
			}
		}
		if err != nil {
			return s.fail(fmt.Errorf("kaguya: %s at %#x: %w", s.scriptName, address, err))
		}
		if s.step != core.StepContinue {
			s.dirty = true
			break
		}
	}
	return s.step, nil
}

func (s *Session) Advance() (core.Step, error) {
	if s.menu.active() {
		return s.step, nil
	}
	if s.opacityOpen || s.step == core.StepAwaitInput && s.auto && s.env.enabled(0x28) && s.voice {
		return s.step, nil
	}
	if s.step == core.StepAwaitInput && !s.reveal.next.IsZero() {
		s.finishReveal()
		return s.step, nil
	}
	// Flutter also sends Advance when the timer expires. A completed
	// fade in logo.scr must continue to the next cue, not skip the reel.
	if s.step == core.StepWait && !time.Now().Before(s.visual.effect.end) {
		return s.Run(4096)
	}
	if s.step == core.StepWait && s.skipTarget > 0 {
		if err := s.jump(s.skipTarget); err != nil {
			return s.fail(err)
		}
		s.skipTarget = 0
		s.finishVisual()
		s.step = core.StepContinue
	}
	if s.step == core.StepWait && s.env.enabled(0x38) {
		s.finishVisual()
		s.step = core.StepContinue
	}
	if s.step == core.StepAwaitInput {
		if s.repeating {
			s.finishVoice()
		}
		s.step = core.StepContinue
	}
	return s.Run(4096)
}

func (s *Session) Choose(index uint32) (core.Step, error) {
	if s.menu.active() {
		return s.step, nil
	}
	if s.step != core.StepAwaitChoice || uint64(index) >= uint64(len(s.choices)) {
		return s.step, nil
	}
	if s.textOffsets != nil && int(index) < len(s.choiceOffsets) && !s.menu.replaying {
		s.recordLegacyChoice(s.choiceOffsets[index])
	}
	s.variables[s.choiceVariable] = s.choices[index].Value
	s.choices = nil
	s.step = core.StepContinue
	return s.Run(4096)
}

// Android forwards Escape and a secondary pointer click as the same
// operation. A modal always consumes it before the story shortcut.
func (s *Session) secondaryClick() (core.Step, error) {
	if s.step == core.StepAwaitTitle && !s.menu.active() && !s.choosingRoute && s.showExtras {
		return s.SelectTitleItem("back")
	}
	if s.opacityOpen {
		return s.closeOpacity()
	}
	if !s.menu.active() && s.stopPlaybackMode() {
		return s.step, nil
	}
	if s.menu.active() || s.step != core.StepAwaitInput {
		return s.menuBack()
	}
	switch s.env.value(0x54) {
	case 0:
		s.showWindow, s.dirty = !s.showWindow, true
	case 1:
		return s.openMenu("snd")
	case 2:
		return s.openMenu("save")
	case 3:
		return s.openMenu("load")
	case 4:
		s.raiseRequest("skip")
	case 5:
		s.raiseRequest("auto")
	default:
		return s.menuBack()
	}
	return s.step, nil
}

func (s *Session) Pointer(op uint32, x, y int32) (core.Step, error) {
	if op == 4 {
		return s.secondaryClick()
	}
	if s.menu.active() {
		return s.menuPointer(op, x, y)
	}
	if s.step == core.StepAwaitInput {
		return s.storyPointer(op, int(x), int(y))
	}
	key := ""
	for _, item := range s.TitleMenu() {
		if item.Enabled && image.Pt(int(x), int(y)).In(image.Rect(int(item.X), int(item.Y), int(item.X)+int(item.Width), int(item.Y)+int(item.Height))) {
			key = item.Key
			break
		}
	}
	if s.buttonHover != key {
		if s.choosingRoute && s.progress.product == "KA-065" {
			s.routeMap.heartStart = time.Time{}
		}
		s.buttonHover, s.dirty = key, true
	}
	switch op {
	case 1:
		s.buttonPress, s.dirty = key, true
	case 7:
		s.buttonPress, s.buttonHover, s.dirty = "", "", true
	case 2, 3:
		pressed := s.buttonPress
		s.buttonPress, s.dirty = "", true
		if op == 2 && pressed != key {
			return s.step, nil
		}
		if key != "" {
			return s.SelectTitleItem(key)
		}
		return s.Advance()
	}
	return s.step, nil
}

func (s *Session) PressKey(key uint32) (core.Step, error) {
	if key == 27 {
		return s.secondaryClick()
	}
	if key == 13 || key == 32 {
		if s.opacityOpen {
			return s.closeOpacity()
		}
		if s.step == core.StepAwaitInput && !s.menu.active() {
			return s.storyPointer(3, -1, -1)
		}
		return s.Advance()
	}
	return s.step, nil
}

func (s *Session) Wheel(delta int32) (core.Step, error) {
	if s.menu.kind == "history" {
		return s.scrollHistory(int(delta))
	}
	if !s.menu.active() && delta < 0 && s.step == core.StepAwaitInput && !s.opacityOpen {
		return s.activateTool("back")
	}
	if s.menu.active() {
		return s.step, nil
	}
	if delta > 0 {
		return s.Advance()
	}
	return s.step, nil
}

func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	if s.frame == nil || dst == nil || n < len(s.frame.Pix) {
		return false, errors.New("kaguya: invalid GAME_SYS frame buffer")
	}
	if len(s.menu.thumbnails) != 0 {
		s.nextThumbnail()
	}
	if !s.dirty && !s.visualDue() {
		return false, nil
	}
	if s.step == core.StepAwaitInput && !s.menu.active() {
		s.sampleReveal(time.Now())
		// OpCompose always publishes TextRuns, even when the bitmap is
		// unchanged. Only the final glyph needs to reveal the cursor.
		if !s.dirty && !s.reveal.next.IsZero() && s.visual.animation.clip == nil {
			return false, nil
		}
	}
	s.draw()
	copy(unsafe.Slice((*byte)(dst), len(s.frame.Pix)), s.frame.Pix)
	s.dirty = false
	return true, nil
}

func (s *Session) Scenes() []core.Scene { return nil }
func (s *Session) AssetSize(string) int { return 0 }
func (s *Session) ReadAsset(string, unsafe.Pointer, int) int { return 0 }

var (
	_ core.Engine = (*Session)(nil)
	_ core.OpenerExtras = (*Session)(nil)
	_ core.TitleMenuExposer = (*Session)(nil)
	_ core.TextRunReporter = (*Session)(nil)
)
