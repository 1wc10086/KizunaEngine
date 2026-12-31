package session

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/brand/kaguya/media"
	"kizuna/enginego/brand/kaguya/vm"
	"kizuna/enginego/core"
)

var errNotOpen = errors.New("kaguya: engine not open")

// 指针事件码，与 core 协议 KzPointerOp 对齐。
const (
	pointerMove    = uint32(0)
	pointerPress   = uint32(1)
	pointerRelease = uint32(2)
	pointerTap     = uint32(3)
	pointerRight   = uint32(4)
	pointerDrag    = uint32(6)
	pointerCancel  = uint32(7)
)

// Session 负责生命周期、输入分派与 C API 状态。脚本、帧合成和资源格式
// 分别由 vm、gfx 和 format 处理。
type Session struct {
	mu sync.Mutex

	root     string
	audioDir string

	params  *format.Params
	message *format.Message
	messageReady <-chan messageResult
	messageErr error
	warmStarted bool
	openedAt time.Time
	vfs     *format.VFS
	res     *resourceLoader
	audio   *audioMaterializer
	// scripts 缓存已解析的脚本：同一文件会被反复 follow/return。
	scripts map[int32]*format.Script

	patterns *patternStack
	machine  *vm.VM
	current  *format.Script
	fileID   int32

	screen           menuScreen
	menuParent       menuScreen
	slotMenu         slotMenu
	showMessageFrame bool
	resumeStep       core.Step
	menuPage         int
	menuHover        string

	// Original screen state belongs to the Go session so drawing and input
	// stay in sync when the host's viewport or frame rate changes.
	originalUI           bool
	earlyTitle           bool
	shortTitle, shortExtras bool
	shortAlbum shortAlbum
	shortMap shortMapPage
	prestar              bool
	prestarPanel         bool
	modeTitle            bool
	edition              pickerEdition
	statusTab            int
	camoUI               bool
	nativeDialogs        bool
	summer               bool
	mapStyle             *mapProfile
	camoSettings         camoSettings
	archiveTabs []string
	camoCG, camoScenes   [6][]camoGalleryCard
	camoReplayCard       int
	camoGalleryArt       [6]struct{ cg, replay string }
	camoGalleryParent    menuScreen
	camoGalleryPage      int
	camoDemo             camoDemo
	camoSuspended        menuScreen
	camoTitlePage        menuScreen
	camoPlaceBadges      map[int32]string
	camoPopupBranch      string
	camoPopupFullscreen  bool
	camoVersions         [2]string
	camoDialoguePlate    *messageArtwork
	camoChoicePlate      *messageArtwork
	vrmRects             map[string]image.Rectangle
	vrmCatalog           vrmGalleryCatalog
	vrmPressed           string
	vrmPointerDown       bool
	vrmDragged           bool
	vrmPointerY          int32
	vrmTop               bool
	vrmConfirm           string
	vrmSettingsTab       int
	vrmSoundPage         int
	vrmSettingsParent    menuScreen
	vrmSlotKind          int
	vrmVolumeDrag        int
	vrmUnmuted           map[string]int
	vrmCharacter         int
	vrmGalleryPage       int
	vrmGalleryHidden     bool
	vrmVariants          bool
	vrmVariantPage       int
	vrmAuto              bool
	vrmSkip              bool
	advanced             advancedSettings
	vrmOpacity           int
	vrmOpacityBeforeDrag int
	vrmOpacityOpen       bool
	vrmRightClick        string
	vrmLogOffset         int
	vrmBacklogVoices     [][]string
	vrmFirstName         string
	vrmLastName          string
	vrmNameFirst         string
	vrmNameLast          string
	vrmNamePrompt        bool
	vrmNameDraft         string
	vrmDialogue          vrmDialogueStyle
	vrmReadLine          bool
	vrmReveal            vrmReveal
	vrmWindowUntil       time.Time
	vrmTextInterval      time.Duration
	vrmHideStartupName   bool
	vrmWipe              vrmWipe
	vrmTitleMusicPending bool
	routeHeartCue        int32
	routePointCue        int32
	routeWeightCue       int32
	routeLevelCue        int32
	vrmDownCue           int32
	vrmSelectCue         int32
	vrmNamePart          string

	musicTracks      []musicTrack
	dialogueHidden   bool
	backlog          []core.TextUnit
	commandHistory   []int32
	ver4Trail        []byte
	ver4Save         bool
	readFlags        readProgress
	lastVoices       []string
	galleryItem      int
	galleryPart      int
	galleryStarted   time.Time
	replaying        bool
	progress         galleryProgress
	preview          core.Frame
	openingMovie     string
	moviePath        string
	movieSerial      int

	sceneCache sceneCache
	transition maskTransition
	frame    *gfx.Surface
	textRuns []core.TextRun

	speaker      string
	text         string
	awaitingText bool
	choices      []core.Choice
	choiceTexts  []string
	pendingMenu  vm.MenuCmd
	menuPending  bool

	step    core.Step
	lastErr string
	opened  bool
	started bool
	hasSlots bool
	hasQuickSlots bool

	// waitTicks 是 opcode 5 的倒计时（每 Run 一次减 1，约 60Hz）。
	waitTicks int
	waitUntil time.Time
	// waitSound 表示这一轮等待是在等语音播完；没有宿主回执时按超时兜底。
	waitSound bool
	// decideLatch 保存标题/菜单轮询期间的一次点击，等 program 17 来取。
	decideLatch bool
	// polling 表示本次 Run 里出现过「读输入但没输入」，run 应在预算用尽后让出。
	polling bool
	// savePoint 是最近一次 opcode 25 的槽位（存档点标记）。
	savePoint     int32
	savePointFile int32
	routePicker   routePicker
	routeStat     routeStatEffect
	routeGame     bool
	lineVoice   dialogueVoice
	voiceSerial uint32
	autoReadyAt time.Time
	// randState 是 program 7 的确定性伪随机状态。
	randState uint32

	audioEvents []core.AudioEvent

	hostRequest       string
	hostRequestSerial uint32

	titleText string
	scene     int32
	// 原版 opcode 20 的子系统状态：32 个 word + 64 个 bool。
	// 它们是游戏逻辑的一部分，必须进入存档。
	programWords [32]int32
	globalValues format.GlobalValues
	globalAvailable bool
	globalDirty bool
	programBools [64]int32
	progResult   int32

	bgmTrack int32
	loopEffects [6]int32

	// 对话框边框缓存：只在第一次 Compose 时解一次。
	windowArt   *messageArtwork
	windowTried bool

	info core.Info

	// revision 是画面状态版本号：Pattern/文字/选项任一变化就 +1。
	// Compose 只在版本变化时重新合成并拷贝，静止画面返回 dirty=false，
	// 宿主可以保留上一张位图（协议对 RasterFrameComposer 的约定）。
	revision         uint64
	composedRevision uint64
	composed         bool
	animationDue     time.Time
	messageStarted   time.Time
	clock            func() time.Time
}

var _ core.Engine = (*Session)(nil)

var (
	_ core.OpenerExtras        = (*Session)(nil)
	_ core.Closer              = (*Session)(nil)
	_ core.StepReporter        = (*Session)(nil)
	_ core.TextRunReporter     = (*Session)(nil)
	_ core.KeyReceiver         = (*Session)(nil)
	_ core.WheelReceiver       = (*Session)(nil)
	_ core.SlotPreviewer       = (*Session)(nil)
	_ core.AudioNotifier       = (*Session)(nil)
	_ core.SerialAudioNotifier = (*Session)(nil)
)

// New 创建一个未打开的会话。
func New() *Session { return &Session{} }

// Open 实现 core.Engine；没有缓存目录时使用临时目录。
func (s *Session) Open(dir string) (core.Info, error) { return s.OpenExtras(dir, nil, "") }

type messageResult struct {
	message *format.Message
	err     error
}

func readMessageTable(root string) messageResult {
	// Translation packages keep the original tables alongside the patch.
	// Never let a partial patch make the unmodified installation unbootable.
	if data, err := readSlotBytes(filepath.Join(root, "message.chs"), 128<<20); err == nil {
		if msg, err := format.ParseMessage(data); err == nil && len(msg.Commands) != 0 {
			return messageResult{message: msg}
		}
	}
	data, err := os.ReadFile(filepath.Join(root, "message.dat"))
	if errors.Is(err, os.ErrNotExist) {
		return messageResult{}
	}
	if err != nil {
		return messageResult{err: err}
	}
	message, err := format.ParseMessage(data)
	if err == nil {
		if raw, e := readSlotBytes(filepath.Join(root, "uif_config.json"), 1<<20); e == nil {
			if replace := format.DisplaySubstitution(raw); replace != nil {
				for _, list := range [][]string{message.Names, message.Choices, message.Texts} {
					for i, text := range list {
						list[i] = strings.Map(replace, text)
					}
				}
			}
		}
	}
	return messageResult{message, err}
}

func (s *Session) awaitMessages() error {
	if s.messageReady != nil {
		result := <-s.messageReady
		s.message, s.messageErr = result.message, result.err
		s.messageReady = nil
		s.readFlags = loadReadProgress(s.root, s.message, s.camoUI || s.earlyTitle && s.params.Width == 1024)
	}
	return s.messageErr
}

// OpenExtras 挂载封包并解析全局数据。
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	openedAt := time.Now()
	root, ok := FindGameDir(dir)
	if !ok {
		return core.Info{}, errNotOpen
	}
	paramsData, err := os.ReadFile(filepath.Join(root, "params.dat"))
	if err != nil {
		if os.IsNotExist(err) && format.LegacyScriptPath(root) != "" {
			return core.Info{}, errors.New("kaguya: 已识别 GAME_SYS（AF01/UF01），此版本尚未接入该脚本运行器")
		}
		return core.Info{}, err
	}
	params, err := format.ParseParams(paramsData)
	if err != nil {
		return core.Info{}, err
	}
	if params.Width <= 0 || params.Height <= 0 || int64(params.Width)*int64(params.Height) > 32<<20 {
		return core.Info{}, errors.New("kaguya: invalid canvas dimensions")
	}
	vfs := format.OpenGameVFS(root, params.Install, params.EncryptionKey)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vfs != nil {
		s.closeLocked()
	}
	s.root = root
	s.summer = false
	s.mapStyle = nil
	s.camoUI = vfs.HasEntry("vrm.arc", "タイトル画面ターゲットはじめ.alp") || (params.Width == 1280 && params.Height == 720 || params.Width == 1024 && params.Height == 600) &&
		vfs.HasEntry("vrm.arc", "タ画面はじめ.alp") &&
		(params.Width == 1024 || vfs.HasEntry("vrm.arc", "キャラ選択.bmp") || vfs.HasEntry("vrm.arc", "mapベース.bmp") ||
			vfs.HasEntry("vrm.arc", "マップ雪穂.alp"))
	// LINK 的地图和对话框是两套独立资源。没有地图的早期发行版
	// 同样调用 Win32 名称和设置窗口，不能依赖 mapStyle 推断其皮肤。
	s.nativeDialogs = s.camoUI && params.Width == 1024 &&
		!vfs.HasEntry("vrm.arc", "dialog_ベース00.alp") &&
		!vfs.HasEntry("vrm.arc", "popup_背景パーツ上.alp") &&
		!vfs.HasEntry("vrm.arc", "setting_メッセージ画面.alp")
	s.progress = loadGalleryProgress(root, params)
	s.openingMovie = findOpeningMovie(root, params.PatternFiles)
	s.dialogueHidden = false
	s.backlog = nil
	s.commandHistory = nil
	s.ver4Trail = nil
	s.readFlags = readProgress{}
	s.lastVoices = nil
	s.moviePath = ""
	// 在构造鉴赏分组之前确定版本，此时 s.vfs 还没有绑定到新游戏。
	s.prestar = vfs.HasEntry("vrm.arc", "CG鑑賞画面_陽菜.bmp") &&
		vfs.HasEntry("vrm.arc", "音楽鑑賞画面OP_シャムロックプレイ.alp")
	s.shortTitle, s.shortExtras = vfs.HasEntry("vrm.arc", "タ画面はじめ.alp") && vfs.HasEntry("vrm.arc", "タ画面オプシ.alp"), false
	s.earlyTitle = s.shortTitle || vfs.HasEntry("vrm.arc", "タイトル画面.bmp") &&
		(vfs.HasEntry("vrm.arc", "タイトル画面はじめからオフ.alp") && vfs.HasEntry("vrm.arc", "セーブ基本.alp") ||
			vfs.HasEntry("vrm.arc", "はじめタゲ.alp"))
	s.screen = menuNone
	s.routePicker = routePicker{}
	s.routeStat = routeStatEffect{}
	s.preview = core.Frame{}
	s.replaying = false
	s.composed = false
	s.animationDue = time.Time{}
	s.windowArt, s.windowTried = nil, false
	s.camoDialoguePlate, s.camoChoicePlate = nil, nil
	s.camoPopupBranch, s.camoPopupFullscreen = "", true
	s.audioDir = media.AudioDir(cacheDir, root)
	s.params = params
	s.ver4Save = false
	if s.earlyLinkSlots() {
		// 两代脚本都配过 v02 参数表，读标题页的存档时还没有 current。
		entry, err := vfs.ReadFrom("scr.arc", "スタート.scr")
		s.ver4Save = err == nil && len(entry) >= 10 && string(entry[:10]) == "[SCR-Ver4]"
	}
	if s.camoUI {
		// Both releases use the same title controls. Identify the island
		// by its own map and chooser resources, independent of folder names.
		s.summer = vfs.HasEntry("vrm.arc", "mapシーサイドの間cursor.alp") &&
			vfs.HasEntry("vrm.arc", "キャラ選択　夏音　ノーマル.alp")
		switch {
		case vfs.HasEntry("vrm.arc", "マップコマ遊佳.anm"):
			s.mapStyle = &officeMap
		case vfs.HasEntry("vrm.arc", "mapコマななこ.anm"):
			s.mapStyle = &milkMap
		case vfs.HasEntry("vrm.arc", "mapコマ一夏.anm"):
			s.mapStyle = &siblingsMap
		case vfs.HasEntry("vrm.arc", "mapコマ乃々果click.alp"):
			s.mapStyle = &innMap
		case vfs.HasEntry("vrm.arc", "mapコマ精霊click.alp"):
			s.mapStyle = &trainingMap
		case vfs.HasEntry("vrm.arc", "mapコマ莉瑚click.alp"):
			s.mapStyle = &rentalMap
		case vfs.HasEntry("vrm.arc", "mapコマくるみclick.alp"):
			s.mapStyle = &clinicMap
		case vfs.HasEntry("vrm.arc", "マップ雪穂.alp"):
			s.mapStyle = &nieceMap
		case vfs.HasEntry("vrm.arc", "mapコマ結希乃click.alp"):
			s.mapStyle = &friendMap
		case vfs.HasEntry("vrm.arc", "mapコマ凛帆click.alp"):
			s.mapStyle = &sisterMap
		case vfs.HasEntry("vrm.arc", "mapコマ乃堵架click.alp"):
			s.mapStyle = &meetMap
		case vfs.HasEntry("vrm.arc", "mapコマ朱莉click.alp"):
			s.mapStyle = &juiceMap
		case vfs.HasEntry("vrm.arc", "mapコマ凪咲click.alp"):
			s.mapStyle = &bubbleMap
		case vfs.HasEntry("vrm.arc", "mapコマ露click.alp"):
			s.mapStyle = &homeMap
		case vfs.HasEntry("vrm.arc", "mapコマ夏華click.alp"):
			s.mapStyle = &beachMap
		case vfs.HasEntry("vrm.arc", "mapコマ七菜海click.alp"):
			s.mapStyle = &lodgingMap
		case vfs.HasEntry("vrm.arc", "mapコマ愛結架click.alp"):
			s.mapStyle = &littleSisterMap
		case vfs.HasEntry("vrm.arc", "mapコマまどかclick.alp"):
			s.mapStyle = &teachersMap
		case vfs.HasEntry("vrm.arc", "mapコマ岬click.alp"):
			s.mapStyle = &familyMap
		}
		s.buildCamoPlaceBadges()
	}
	s.loadNativeGlobal()
	s.modeTitle = vfs.HasEntry("vrm.arc", "タイトル画面_CGモード_off.alp")
	s.originalUI = s.earlyTitle || params.Width == 1280 && params.Height == 720 &&
		vfs.HasEntry("vrm.arc", "タイトル画面_はじめから_off.alp") &&
		vfs.HasEntry("vrm.arc", "セーブ基本.alp")
	s.edition = noPicker
	if s.originalUI {
		switch {
		case vfs.HasEntry("vrm.arc", "選択画面_探索target.alp"):
			s.edition = estatePicker
		case vfs.HasEntry("vrm.arc", "MAP画面_渡航ゲート_target.alp"):
			s.edition = cityPicker
		case vfs.HasEntry("vrm.arc", "キャラ選択_ヒナタtarget.alp"):
			s.edition = wardPicker
		case vfs.HasEntry("vrm.arc", "MAP画面_楠国家_target.alp"):
			s.edition = sistersPicker
		case vfs.HasEntry("vrm.arc", "キャラクター選択_選択バー瑛巳_off.alp"):
			s.edition = friendPicker
		case vfs.HasEntry("vrm.arc", "個人ルート選択_ベース.bmp"):
			s.edition = bunnyPicker
		case vfs.HasEntry("vrm.arc", "キャラ選択乃絵実範囲.alp"):
			s.edition = sistersCardPicker
		case vfs.HasEntry("vrm.arc", "キャラ選択シュリ範囲.alp"):
			s.edition = petCardPicker
		case vfs.HasEntry("vrm.arc", "ＭＡＰ選択画面.bmp") && vfs.HasEntry("vrm.arc", "るりノーマル.alp"):
			s.edition = clockworkPicker
		case vfs.HasEntry("vrm.arc", "キャラ選択星花.bmp"):
			s.edition = spiritPicker
		case vfs.HasEntry("vrm.arc", "MAP選択_ベースMAP昼.bmp") && vfs.HasEntry("vrm.arc", "MAP選択_楓on.alp"):
			s.edition = islandPicker
		case vfs.HasEntry("vrm.arc", "キャラ選択律香範囲.alp"):
			s.edition = bakuPicker
		case vfs.HasEntry("vrm.arc", "MAP画面_昼on.bmp"):
			s.edition = campusPicker
		case vfs.HasEntry("vrm.arc", "MAP選択画面_紅音.alp"):
			s.edition = lovePicker
		case vfs.HasEntry("vrm.arc", "MAP選択画面_MAP.bmp"):
			s.edition = homePicker
		case vfs.HasEntry("vrm.arc", "MAP画面_べース_昼.bmp"):
			s.edition = mamaPicker
		case vfs.HasEntry("vrm.arc", "キャラクター選択画面_背景藍衣.bmp"):
			s.edition = anePicker
		}
	}
	indices := s.slotIndices()
	s.hasSlots, s.hasQuickSlots = len(indices) != 0, false
	for _, slot := range indices {
		if s.isQuickSlot(slot) {
			s.hasQuickSlots = true
			break
		}
	}
	s.routeGame = s.originalUI && vfs.HasEntry("vrm.arc", dietScreen+"_心菜ベース.bmp") &&
		vfs.HasEntry("vrm.arc", springScreen+"ベース.bmp")
	if s.routeGame {
		s.loadRouteAvailability()
	}
	if s.originalUI || s.camoUI {
		s.vrmRects = make(map[string]image.Rectangle)
	}
	if s.originalUI {
		s.shortAlbum = shortAlbum{}
		s.vrmCatalog = buildGalleryFor(params, s.galleryTabs())
		s.loadShortAlbum(params, vfs.HasEntry)
	}
	s.vrmSettingsTab, s.vrmCharacter, s.vrmOpacity = 0, 0, defaultVRMOpacity(params)
	s.vrmSoundPage = 0
	s.camoVersions = [2]string{}
	s.vrmDialogue = originalVRMDialogueStyle(params)
	s.vrmTextInterval = s.textIntervals()[1]
	if data, err := readSlotBytes(filepath.Join(root, "Save", "env.ini"), 1<<20); err == nil {
		if _, transparency, ok := format.LINKDisplay(data); ok && s.linkPreferences() {
			s.vrmOpacity = 256 - transparency
		}
		if speed, ok := format.EnvironmentTextSpeed(data); ok {
			s.vrmTextInterval = s.textIntervals()[speed-1]
		}
	}
	s.camoCG, s.camoScenes = [6][]camoGalleryCard{}, [6][]camoGalleryCard{}
	s.camoReplayCard = -1
	s.camoDemo = camoDemo{}
	s.camoSuspended = menuNone
	if s.camoUI {
		s.buildCamoGallery(vfs)
		s.loadCamoSettings()
	}
	s.loadProtagonistNames()
	s.vrmUnmuted = make(map[string]int)
	s.vrmRightClick = ""
	s.vrmHideStartupName = false
	s.loadAdvanced()
	s.vrmWipe = vrmWipe{}
	s.vrmTitleMusicPending = false
	// 标题页用不到文本表。把结果挂到当前会话的通道，进入剧情和
	// 读档时再收口。后台不修改 Session，退出重开不会串进旧结果。
	ready := make(chan messageResult, 1)
	go func() { ready <- readMessageTable(root) }()
	s.messageReady, s.message, s.messageErr = ready, nil, nil
	s.warmStarted = false
	s.openedAt = openedAt
	s.vfs = vfs
	s.res = newResourceLoader(vfs, params.PatternFiles, params.PatternFileMap)
	s.res.bindPatternGroups(params.PatternFileLists)
	audioFiles := params.PatternFiles
	if s.originalUI {
		if s.prestar {
			audioFiles, s.musicTracks = prestarMusicCatalog(params.PatternFiles)
		} else {
			audioFiles, s.musicTracks = originalMusicCatalog(params.PatternFiles)
		}
		audioFiles, s.vrmDownCue = originalAudioID(audioFiles, "sed:システム音【クリック音】.ogg")
		audioFiles, s.vrmSelectCue = originalAudioID(audioFiles, "sed:システム音【選択音】.ogg")
		if s.edition == wardPicker {
			audioFiles, s.routeHeartCue = originalAudioID(audioFiles, "sed:システム音【ステータスアップ音】.ogg")
		}
		if s.routeGame {
			audioFiles, s.routeHeartCue = originalAudioID(audioFiles, "sed:システム音【ハートアップ音】.ogg")
			audioFiles, s.routePointCue = originalAudioID(audioFiles, "sed:システム音【ポイントＵＰ音】.ogg")
			audioFiles, s.routeWeightCue = originalAudioID(audioFiles, "sed:システム音【キャンセル音】.ogg")
			audioFiles, s.routeLevelCue = originalAudioID(audioFiles, "sed:システム音【ステータスアップ音】.ogg")
		}
	} else if s.camoUI {
		audioFiles, s.musicTracks = originalMusicCatalog(params.PatternFiles)
		audioFiles, s.vrmDownCue = originalAudioID(audioFiles, "sed:クリック音.ogg")
		audioFiles, s.vrmSelectCue = originalAudioID(audioFiles, "sed:選択音.ogg")
	} else {
		s.musicTracks = musicCatalog(params.PatternFiles)
	}
	s.audio = newAudioMaterializer(s.res, audioFiles, s.audioDir)
	s.audio.mixer = readMixerSettings(root)
	if s.summer || s.mapStyle != nil {
		s.audio.island = loadCamoMixer(root, s.mapStyle, params.SoundSettings)
	} else if s.linkControls() {
		s.audio.island = loadGroupedMixer(root, s.linkSpeakers(), params.SoundSettings)
	}
	s.showMessageFrame = true
	s.scripts = make(map[int32]*format.Script)
	s.patterns = newPatternStack()
	s.frame = gfx.New(params.Width, params.Height)
	s.sceneCache = sceneCache{}
	s.transition = maskTransition{}
	s.machine = nil
	s.current = nil
	s.fileID = 0
	s.opened = true
	s.started = false
	s.step = core.StepContinue
	s.lastErr = ""
	s.textRuns = nil
	s.speaker, s.text = "", ""
	s.awaitingText = false
	s.choices, s.choiceTexts = nil, nil
	s.menuPending = false
	s.waitTicks, s.waitSound = 0, false
	s.waitUntil = time.Time{}
	s.decideLatch, s.polling = false, false
	s.lineVoice = dialogueVoice{}
	s.autoReadyAt = time.Time{}
	s.audioEvents = nil
	s.hostRequest, s.hostRequestSerial = "", 0
	s.resetProgramWords()
	s.programBools = [64]int32{}
	s.progResult = 0
	s.bgmTrack = -1
	s.clearLoopEffects()
	s.info = core.Info{
		Width:      params.Width,
		Height:     params.Height,
		Title:      params.Title,
		Version:    params.Version,
		SceneCount: len(params.SceneEntries),
		EntryCount: len(params.PatternFiles),
	}
	return s.info, nil
}

// Info 返回打开时的元数据。
func (s *Session) Info() core.Info { return s.info }

// Start(0) 显示标题菜单。没有标题资源的版本直接进入启动脚本。
func (s *Session) Start(entry uint32) (core.Step, error) {
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	if entry == 0 && s.hasTitleArt() {
		s.showTitle()
		return s.step, nil
	}
	fileID := int32(entry)
	if entry == 0 {
		fileID = s.bootFile()
	}
	return s.startScript(fileID, 0, false)
}

func (s *Session) startScript(fileID int32, offset int, replay bool) (core.Step, error) {
	if err := s.awaitMessages(); err != nil {
		s.lastErr = err.Error()
		return core.StepFaulted, err
	}
	s.resetRun()
	script, err := s.loadScript(fileID)
	if err != nil {
		s.lastErr = err.Error()
		return core.StepFaulted, err
	}
	s.machine = vm.New(script, host{s})
	if s.linkControls() || s.edition == mamaPicker {
		// Replay starts after the boot script's initial -1 assignment.
		s.machine.Variables().Set(countdownSuffix, -1)
	}
	s.machine.SetFileID(fileID)
	s.machine.Loader = s.loadScriptForVM
	if s.camoUI && !replay {
		// The native launch copies the installation's prologue setting
		// into the VM before the boot script checks it.
		s.machine.Variables().Set(camoPrologueVar, s.programWords[camoPrologueWord])
	}
	if offset != 0 {
		state := s.machine.Snapshot()
		state.PC = offset
		if err := s.machine.Restore(state); err != nil {
			return core.StepFaulted, err
		}
	}
	s.current = script
	s.fileID = fileID
	s.patterns.reset(s.layerEntries(script))
	s.started = true
	s.replaying = replay
	return s.run(4096)
}

// mainLoopFile 找主循环脚本（ルート処理.scr）的下标；找不到返回 -1。
//
// 事件脚本（章节、H 场景）结束时只是字节码跑完，没有显式跳回；
// 原版由引擎把控制权交回路线处理。按名字找而不是写死下标，
// 因为不同作品的资源顺序不同。
func (s *Session) mainLoopFile() int32 {
	for i, name := range s.params.PatternFiles {
		if strings.HasSuffix(strings.ToLower(name), "ルート処理.scr") {
			return int32(i)
		}
	}
	return -1
}

// bootFile 找启动脚本下标。
func (s *Session) bootFile() int32 {
	for i, name := range s.params.PatternFiles {
		if filepath.Base(strings.ReplaceAll(name, "\\", "/")) == "スタート.scr" {
			return int32(i)
		}
	}
	return 0
}

// resetRun 清空一局的全部可变状态（重开/读档前）。
func (s *Session) resetRun() {
	s.sceneCache.built = false
	s.dialogueHidden = false
	s.backlog = s.backlog[:0]
	s.commandHistory = s.commandHistory[:0]
	s.ver4Trail = s.ver4Trail[:0]
	clear(s.vrmBacklogVoices)
	s.vrmBacklogVoices = s.vrmBacklogVoices[:0]
	s.vrmLogOffset = 0
	s.vrmTop, s.vrmNamePrompt, s.vrmOpacityOpen, s.prestarPanel = false, false, false, false
	s.vrmPressed, s.vrmConfirm = "", ""
	s.vrmPointerDown, s.vrmDragged = false, false
	s.lastVoices = nil
	s.transition.finish()
	s.vrmWipe.finish()
	s.vrmWipe.holdStoryAnimation = false
	s.vrmTitleMusicPending = false
	s.screen = menuNone
	s.routePicker = routePicker{}
	s.routeStat = routeStatEffect{}
	s.camoReplayCard = -1
	s.camoDemo = camoDemo{}
	s.camoSuspended = menuNone
	s.savePoint, s.savePointFile = -1, -1
	s.slotMenu = slotMenu{}
	s.moviePath = ""
	s.replaying = false
	s.preview = core.Frame{}
	s.started = false
	s.animationDue = time.Time{}
	s.invalidate()
	if s.machine != nil {
		s.machine.Variables().Reset()
	}
	s.machine = nil
	s.current = nil
	s.fileID = 0
	if s.patterns == nil {
		s.patterns = newPatternStack()
	} else {
		s.patterns.reset(nil)
	}
	s.awaitingText, s.vrmReadLine = false, false
	s.vrmReveal.finish()
	s.vrmWindowUntil = time.Time{}
	s.speaker, s.text = "", ""
	s.choices, s.choiceTexts = nil, nil
	s.menuPending = false
	s.waitTicks, s.waitSound = 0, false
	s.waitUntil = time.Time{}
	s.decideLatch, s.polling = false, false
	s.lineVoice = dialogueVoice{}
	s.autoReadyAt = time.Time{}
	s.audioEvents = []core.AudioEvent{{Kind: audioStopAll}}
	s.textRuns = nil
	s.step = core.StepContinue
	s.lastErr = ""
	s.resetProgramWords()
	s.programBools = [64]int32{}
	s.progResult = 0
	s.bgmTrack = -1
	s.clearLoopEffects()
	s.titleText = ""
	s.scene = 0
}

// Close 释放封包句柄。
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *Session) closeLocked() error {
	if s.opened {
		s.flushProgress()
	}
	if s.vfs != nil {
		err := s.vfs.Close()
		s.vfs = nil
		s.opened = false
		return err
	}
	s.opened = false
	return nil
}

// ComposeWritesBGRA 告诉 capi：本引擎直接输出 BGRA，跳过每帧 3.7MB 的通道交换。
func (s *Session) ComposeWritesBGRA() bool { return true }

// CurrentStep 实现 core.StepReporter。
func (s *Session) CurrentStep() core.Step { return s.step }

// TextRuns 实现 core.TextRunReporter。
func (s *Session) TextRuns() []core.TextRun { return s.textRuns }

// Text 返回当前对白。
func (s *Session) Text() core.TextState {
	awaiting := uint32(0)
	if s.awaitingText {
		awaiting = 1
	}
	return core.TextState{Speaker: s.speaker, Text: s.text, Awaiting: awaiting}
}

// Choices 返回等待中的选项。
func (s *Session) Choices() []core.Choice {
	if s.screen != menuNone || s.hasOriginalUI() || s.camoUI {
		return nil
	}
	return s.choices
}

// State 返回协议快照。
func (s *Session) State() core.State {
	st := core.State{
		PC:                   uint32(s.pc()),
		Scene:                uint32(s.scene),
		MessageWindowVisible: s.screen == menuNone && s.vrmMessageVisible(time.Now()) && (s.awaitingText || s.menuPending),
		// 对话框由宿主文字层绘制，引擎帧里不烘焙字形。
		EngineMessageWindow: s.screen == menuNone &&
			(s.awaitingText && !s.menuPending || s.menuPending && (s.originalUI || s.camoUI)),
		Animating:            s.isAnimating(),
		ReplayActive:         s.replaying,
		HostRequest:         s.hostRequest,
		HostRequestSerial:   s.hostRequestSerial,
	}
	if s.vrmNamePrompt {
		st.AwaitingName, st.EnginePrompt, st.PromptMaxLength = true, true, 8
		st.NamePrompt = "姓"
		if s.vrmNamePart == "first" {
			st.NamePrompt = "名"
		}
	}
	if s.camoUI || s.linkPreferences() {
		if s.nativeTiming() && s.step == core.StepAwaitInput && s.awaitingText && s.screen == menuNone {
			// Zero is reserved for hosts using their default reading delay.
			delay := s.autoDelay(time.Now())
			st.WaitMs = uint32(max(1, (delay+time.Millisecond-1)/time.Millisecond))
		}
		st.MessageUnread = s.awaitingText && !s.vrmReadLine
		st.SkipUnread = s.camoSettings.SkipUnread
		st.CeaseSkip = !s.camoSettings.SkipChoice
	}
	if s.step == core.StepWait && !s.waitUntil.IsZero() {
		st.WaitMs = uint32(max(1, time.Until(s.waitUntil).Milliseconds()))
	}
	if s.audio != nil && s.bgmTrack >= 0 && int(s.bgmTrack) < len(s.audio.files) {
		st.Bgm = s.audio.files[s.bgmTrack]
	}
	return st
}

func (s *Session) pc() int {
	if s.machine == nil || s.current == nil {
		return 0
	}
	// 协议里的 PC 用文件偏移，方便和原版存档/调试对照。
	return s.machine.PC() + s.current.CodeBase()
}

// LastError 返回最近一次错误。
func (s *Session) LastError() string { return s.lastErr }

// TextList 只返回本局已显示的对白，鉴赏和未读正文不会混进回想。
func (s *Session) TextList() []core.TextUnit { return s.backlog }

// Scenes 返回鉴赏场景列表。
func (s *Session) Scenes() []core.Scene {
	if s.params == nil {
		return nil
	}
	out := make([]core.Scene, 0, len(s.params.SceneEntries))
	for i, sc := range s.params.SceneEntries {
		out = append(out, core.Scene{
			ID:    uint32(i),
			Name:  sc.Name,
			Title: sc.Name,
			Index: uint32(i),
			Group: uint32(sc.Field4),
			Unlocked: s.SceneUnlocked(i),
		})
	}
	return out
}

// Audio 取出累计的音频事件（drain 语义，与协议一致）。
func (s *Session) Audio() []core.AudioEvent {
	if (s.routeGame || s.routeStat.gainCount != 0) && s.audio != nil {
		s.updateRouteCues(time.Now())
	}
	if s.vrmTitleMusicPending {
		s.vrmTitleMusicPending = false
		track := 8
		if s.camoUI {
			track = 0 // Start.exe registers BGM01.bgm with the CAMOCAMO title.
		}
		if track < len(s.musicTracks) {
			s.playVRMMusic(s.musicTracks[track].fileID)
		}
	}
	out := s.audioEvents
	s.audioEvents = nil
	return out
}

// Wheel 滚轮：菜单里上下移动焦点，剧情里当作推进。
func (s *Session) Wheel(delta int32) (core.Step, error) {
	if s.camoUI {
		if s.screen == menuBacklog {
			s.scrollCamoLog(-int(delta))
			return s.step, nil
		}
		if delta < 0 && s.screen == menuNone && s.awaitingText && !s.menuPending {
			return s.activateCamoButton("backlog", 0)
		}
		if s.screen != menuNone || delta < 0 {
			return s.step, nil
		}
	}
	if s.hasOriginalUI() {
		if s.screen == menuBacklog {
			s.scrollOriginalLog(-int(delta))
			return s.step, nil
		}
		if s.screen != menuNone || delta < 0 {
			if s.screen == menuNone {
				return s.openSystemMenu()
			}
			return s.step, nil
		}
	}
	if s.menuPending {
		return s.step, nil
	}
	return s.manualAdvance()
}

// PressKey 处理键盘：回车/空格推进，Esc 交给宿主打开设置。
func (s *Session) PressKey(code uint32) (core.Step, error) {
	switch code {
	case 0x0d, 0x20:
		return s.manualAdvance()
	case 0x1b:
		if s.camoUI {
			step, _, err := s.camoRightClick()
			return step, err
		}
		return s.openSystemMenu()
	}
	return s.step, nil
}

// raiseHostRequest 记录一次宿主动作请求；Serial 让宿主区分重复状态轮询。
func (s *Session) raiseHostRequest(request string) {
	s.hostRequest = request
	s.hostRequestSerial++
}

// AssetSize / ReadAsset 供鉴赏读取原图。Kaguya 的资源名就是 PatternFiles
// 里的名字，直接走同一个 resourceLoader。
func (s *Session) AssetSize(path string) int {
	data, ok := s.res.readAsset(path)
	if !ok {
		return 0
	}
	return len(data)
}

func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	data, ok := s.res.readAsset(path)
	if !ok {
		return 0
	}
	if n > len(data) {
		n = len(data)
	}
	copy(unsafe.Slice((*byte)(dst), n), data[:n])
	return n
}
