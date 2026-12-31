package game

// 本文件移植 GameSession::Impl 构造函数里的全部配置解析：
// init/*.xtx、var.fxf、project.xtx、command.xtx、movielist、namecol、
// selectmessage、printmessage、mainControl、exesetup、backlog、dataFile、
// title、minigame、chart、face/cutin、菜单扩展变量与 PC 扩展配置。
//
// 与参考一样：配置文件缺失时静默使用默认值；配置存在但内容损坏时
// 记录 warn 并继续。只有入口脚本无法装载才让 NewSession 返回 error。

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/game/panel"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/script"
)

// PcExtension 是 PC 存档扩展块在保存顺序中的种类。
type PcExtension int

const (
	PcExtensionEmpty PcExtension = iota
	PcExtensionChart
	PcExtensionFace
	PcExtensionOkikae
	PcExtensionGame
)

// PcExtensions 是按配置解析出的 PC 扩展序列。
type PcExtensions struct {
	Entries []PcExtension
	SubEnd  int
	Valid   bool
}

// Order 返回实际写入顺序；automaticOkikae 决定是否自动补 OKIKAE 块。
func (p PcExtensions) Order(automaticOkikae bool) []PcExtension {
	if !p.Valid {
		return nil
	}
	result := make([]PcExtension, 0, len(p.Entries)+1)
	for i := 0; i <= len(p.Entries); i++ {
		if i == p.SubEnd && automaticOkikae {
			result = append(result, PcExtensionOkikae)
		}
		if i < len(p.Entries) && (p.Entries[i] != PcExtensionOkikae || automaticOkikae) {
			result = append(result, p.Entries[i])
		}
	}
	return result
}

// NameInput 是 NAMEINPUT 模态的配置与运行状态。
type NameInput struct {
	Editable    [2]bool
	Fixed       [2]bool
	FixedText   [2]string
	Limits      [2]int
	Status      script.Word
	Time        script.Word
	GameDefault bool
	AllowEmpty  bool
	Cancel      bool
	Music       ModalMusic
}

// KanjiInput 是 KANJIINPUT 模态的配置。
type KanjiInput struct {
	Limits [4]int
	Music  ModalMusic
}

// readConfig 读取 init/nya 等目录下的配置；缺失或不可读时返回空串，
// 与参考的 nnn::game_config::read 一致。
func (s *Session) readConfig(folder, name string) string {
	text, err := nnnruntime.Read(s.root, folder, name, s.filenameEncoder)
	if err != nil {
		return ""
	}
	return text
}

// readScriptConfig 读取 spt 目录下的配置文件（.xtx 缺失时回退 .fxf）。
func (s *Session) readScriptConfig(name string) string {
	return fileText(s.assets.Config(name))
}

// makeScheduler 建立四槽调度器；reader 复用资源目录的脚本查找。
func (s *Session) makeScheduler() *script.ScriptScheduler {
	var registry *script.FunctionRegistry
	if s.hasRegistry {
		registry = &s.registry
	}
	return script.NewScriptScheduler(s, s.scriptReader, registry)
}

// scriptReader 先查 spt 目录，再按顺序查 ExtraDirs。
func (s *Session) scriptReader(filename string) script.ReadResult {
	result := s.assets.Script(filename)
	if result.Status.Code != script.ErrorNotFound || len(s.options.ExtraDirs) == 0 {
		return result
	}
	key := resource.NormalizeCP932Path(filename)
	key = strings.TrimPrefix(key, "spt/")
	for _, dir := range s.options.ExtraDirs {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, key)
		if info, err := os.Stat(candidate); err != nil || info.IsDir() {
			continue
		}
		return script.ReadScriptFile(candidate)
	}
	return result
}

// makeRenderer 建立图层合成器，并按配置关闭/过滤动画纹理。
func (s *Session) makeRenderer(width, height int) (*render.Layers, error) {
	if width <= 0 {
		width = 800
	}
	if height <= 0 {
		height = 600
	}
	layers, err := render.NewLayers(width, height, int(s.renderLayerCount))
	if err != nil {
		return nil, err
	}
	layers.SetAnimationOff(s.animationOff)
	return layers, nil
}

// configure 解析全部配置并装载入口脚本。
func (s *Session) configure() error {
	init := s.readConfig("init", "game.xtx")
	printConfig := s.readConfig("init", "printmessage.xtx")
	mainControl := s.readConfig("init", "mainControl.xtx")
	s.appendSkipName = configInt(printConfig, "appendSkipName", 1) != 0
	s.printName = configInt(printConfig, "nameFlag", 1) != 0
	s.autoNameWindow = configInt(printConfig, "autoNameWindowFlag", 0) != 0
	s.messageFontSize = clampInt(configInt(printConfig, "fontSize", 24), 1, 72)
	s.printX = configInt(printConfig, "printX", 100)
	s.printY = configInt(printConfig, "printY", 100)
	s.nextX = configInt(printConfig, "nextX", 0)
	s.nextY = configInt(printConfig, "nextY", s.messageFontSize+6)
	s.lprintX = configInt(printConfig, "LPrintX", 100)
	s.lprintY = configInt(printConfig, "LPrintY", 100)
	s.lnextX = configInt(printConfig, "LNextX", s.nextX)
	s.lnextY = configInt(printConfig, "LNextY", s.nextY)
	s.windowMessageMax = clampInt(configInt(printConfig, "windowMessageNumber", 4), 1, save.PCMessageLimit)
	s.titleBGMNumber = configInt(s.readConfig("init", "title.xtx"), "bgmNumber", 1)

	s.drawWindowWithMessage = configInt(printConfig, "drawWindowWithMessageFlag", 0) != 0
	s.overlapMessageWindow = configInt(init, "noMessageWindowFlag", 0) == 0
	if s.overlapMessageWindow {
		s.overlapWindowConfig = s.readConfig("init", "messageWindow.xtx")
	}
	s.longBackgroundMode = max(0, configInt(printConfig, "LPrintBGMode", 0))
	if configInt(printConfig, "LPrintAddImageFlag", 0) != 0 {
		s.longImageName = configText(printConfig, "FilenameLPrintImage", "lprintimage")
	}
	s.longImageOffWithWindow = configInt(printConfig, "addLPrintImageOffWithWindow", 0) != 0

	seed := configInt(mainControl, "initRandomSeed", -1)
	if s.options.RandomSeed != nil {
		s.legacyRandomState = *s.options.RandomSeed
		s.seedFromClock = false
	} else {
		s.legacyRandomState = 1
		if seed > 0 {
			s.legacyRandomState = uint32(seed)
		}
		s.seedFromClock = seed == -1
	}
	s.randomState = s.legacyRandomState
	if s.seedFromClock {
		s.randomState = uint32(time.Now().Unix())
	}

	header := configText(init, "saveHeaderName", "SAVEDATA")
	if len(header) > 15 {
		header = header[:15]
	}
	s.pcSaveHeader = header
	versionPart := func(key string) uint32 {
		return uint32(clampInt(configInt(init, key, 0), 0, 255))
	}
	s.gameVersion = versionPart("highVersion")<<16 | versionPart("middleVersion")<<8 | versionPart("lowVersion")
	s.layerLimit = 16
	if configInt(init, "layerExpand", 16) >= 32 {
		s.layerLimit = 32
	}

	if depth := configInt(init, "facePrintMode", 0); depth != 0 && configInt(init, "noScriptFlag", 0) == 0 && !s.decorativePreview {
		if err := s.faces.Configure(depth, s.root, s.filenameEncoder); err != nil {
			s.warn("Face configuration: " + err.Error())
		}
	}
	if configInt(init, "useCutinFlag", 0) != 0 && !s.decorativePreview {
		if err := s.cutins.Configure(s.root, s.filenameEncoder); err != nil {
			s.warn("CUTIN configuration: " + err.Error())
		}
	}
	if configInt(init, "useExtClass", 0) != 0 && !s.decorativePreview {
		var words save.OmakeWords
		s.omake = &words
	}
	s.configurePCExtensions(init)
	s.clearAutoAfterLoad = configInt(init, "clearAutoAfterLoad", 0) != 0

	logConfig := s.readConfig("init", "backlog.xtx")
	s.pcLogVoices = clampInt(configInt(logConfig, "voiceMultiCount", 1), 1, 8)
	if s.pcLogVoices > 1 {
		s.pcLogLayout = save.PCLogLayoutMultiVoice
	}
	dataFile := s.readConfig("init", "dataFile.xtx")
	s.pcThumbnailWidth = clampInt(configInt(dataFile, "picSizeX", configInt(dataFile, "areaSizeX", 132)), 1, 512)
	s.pcThumbnailHeight = clampInt(configInt(dataFile, "picSizeY", configInt(dataFile, "areaSizeY", 100)), 1, 512)
	s.pcDialogueThumbnailWithoutMessage = configInt(init, "messageMiniCGNoMessageFlag", 0) != 0
	s.pcChoiceThumbnailWithoutMessage = configInt(init, "selectMiniCGNoMessageFlag", 0) != 0
	s.oneByteText = configInt(init, "codeByte", 2) == 1
	if !s.decorativePreview {
		s.initializeBacklog(logConfig)
	}
	s.syncRuntimeNames()
	s.sceneListEnabled = configInt(init, "noSceneListFlag", 0) == 0
	s.resultEnabled = configInt(init, "resultFlag", 0) != 0
	s.autoResultNotice = configInt(init, "autoResultNotice", 0)
	if count := clampInt(configInt(init, "answerStringNumber", 0), 0, 4096); count > 0 {
		for i := 1; i <= count; i++ {
			value := configText(init, "answerString"+strconv.Itoa(i), "")
			if len(value) > 126 {
				value = value[:126]
			}
			s.answerStrings = append(s.answerStrings, value)
		}
	}
	for _, line := range linesOf(s.readConfig("spt", "namecol.xtx")) {
		tokens := strings.Fields(line)
		if len(tokens) < 4 || tokens[0][0] == '@' || strings.HasPrefix(tokens[0], "//") {
			continue
		}
		name := tokens[0]
		for i := 1; i+3 < len(tokens); i++ {
			name += " " + tokens[i]
		}
		s.speakerNames[name] = struct{}{}
	}
	s.jumpEnabled = configInt(init, "jumpFlag", 0) != 0
	s.appendJump = configInt(init, "enableAppendJump", 0) != 0
	s.jumpVoiceMask = uint32(configInt(init, "playLoadVoiceFlag", 0)) & 15
	s.jumpFinishFades = configInt(init, "enableJumpToFade", 0) != 0
	config := s.readConfig("init", "config.xtx")
	s.animationOff = configInt(config, "expRadioNumber", 0) > 0 && configInt(config, "initAnimeSwitch", -1) > 0
	s.scriptNotices = configInt(init, "noticeFlag", 0) != 0

	selectConfig := s.readConfig("init", "selectmessage.xtx")
	s.choiceDrawsScene = configInt(selectConfig, "backPrintMode", 0) == 2
	s.choiceHeading = configText(selectConfig, "backlogMessage", "[SELECT]")
	s.choiceHeadingColor = configRGB(selectConfig, "backlogMessageColor", 64, 192, 255)
	s.choiceColor = configRGB(selectConfig, "backlogSelectColor", 192, 232, 255)
	s.choiceDotColor = configRGB(selectConfig, "dotColor", 128, 128, 128)
	s.choiceTimeup = configText(selectConfig, "timeupMessage", "Time out")
	s.choiceTimeupColor = configRGB(selectConfig, "timeupColor", 255, 64, 128)
	if configInt(selectConfig, "firstAppearType", 0) != 0 {
		s.choiceAppearFrames = uint32(clampInt(configInt(selectConfig, "firstAppearTime", 10), 0, 1000))
	}
	s.requireVariantGraphic = configInt(init, "varControlLoadDWQErrorPrint", 0) != 0
	dots := clampInt(configInt(selectConfig, "selectedDotNumber", 3), 0, 8)
	for i := 1; i <= dots; i++ {
		s.choiceSeparator = append(s.choiceSeparator, configText(selectConfig, "selectedDotMessage"+strconv.Itoa(i), "                        ."))
	}
	s.autoMessageKillShift = configInt(init, "autoMessageCheckKillShift", 0) != 0
	s.cannotSkipKillShift = configInt(init, "cannotSkipCheckKillShift", 0) != 0
	s.backgroundUnlocks = configInt(init, "backScriptSetCGOkFlag", 0) != 0
	s.skipCG = configInt(init, "mustSetCGFlag", 1) != 0
	s.skipFilm = configInt(init, "mustSetFilmFlag", 1) != 0
	s.filmSkipButton = configInt(init, "skipFilmButtonCreateFlag", 0) != 0
	s.markSkippedMessages = configInt(init, "mustSetMessageFlag", 1) != 0
	s.skipMusic = configInt(init, "mustSetMusicFlag", 1) != 0
	s.skipVoiceRoles = configInt(init, "mustSetVoiceFlag", 1) != 0
	s.ignoreHiddenCG = configInt(init, "offLayerDontSetCG", 0) != 0

	setup := fileText(s.assets.Config("exesetup.xtx"))
	configuredWidth := configInt(setup, "mainScreenWindowSizeX1", configInt(mainControl, "windowSizeX", 800))
	configuredHeight := configInt(setup, "mainScreenWindowSizeY1", configInt(mainControl, "windowSizeY", 600))
	width := configuredWidth
	height := configuredHeight
	if s.options.Width != 0 {
		width = s.options.Width
	}
	if s.options.Height != 0 {
		height = s.options.Height
	}
	s.layoutWidth = configuredWidth
	s.layoutHeight = configuredHeight
	if s.options.Width >= 200 {
		s.layoutWidth = s.options.Width
	}
	if s.options.Height >= 200 {
		s.layoutHeight = s.options.Height
	}
	defaultFullRows := 4
	if s.lnextY > 0 {
		defaultFullRows = (s.layoutHeight-s.lprintY)/s.lnextY - 1
	}
	s.fullMessageMax = clampInt(configInt(printConfig, "fullMessageNumber", defaultFullRows), 1, save.PCMessageLimit)
	if s.longBackgroundMode != 0 && !s.decorativePreview {
		s.longBackgroundConfig = printConfig
	}
	s.period = uint32(clampInt(configInt(init, "frameTime", 20), 1, 1000))
	if s.options.FrameMS != 0 {
		s.period = s.options.FrameMS
	}
	s.defaultPeriod = s.period
	s.pacing.Configure(int(s.period), clampInt(configInt(init, "maxSkipFrame", 2), 1, 64),
		clampInt(configInt(init, "skipAdjustFrame", 10), 1, 1000))
	s.maxBackgroundFrames = uint32(clampInt(configInt(init, "maxSkipFrameBackScript", s.pacing.MaxFrames()), 1, 64))

	varfile := s.assets.Config("var2.fxf")
	classicVarfile := s.assets.Config("var.fxf")
	s.renderLayerCount = renderLayerCapacity(s.layerLimit, varfile != "", classicVarfile != "")
	s.pcSaveLog = configInt(init, "saveLog", boolInt(s.renderLayerCount != 16)) != 0
	renderer, err := s.makeRenderer(width, height)
	if err != nil {
		return err
	}
	s.renderer = renderer

	extended := varfile != "" && (configInt(init, "varType", 1) != 0 || classicVarfile == "")
	s.systemVariableEnd = 300
	if extended {
		s.systemVariableEnd = 1200
	}
	if !extended {
		varfile = classicVarfile
	}
	names := fieldsOf(fileText(varfile))
	for i := 0; i < len(names) && i < len(s.vars); i++ {
		if names[i] != "" {
			if _, exists := s.ids[resource.FoldCP932(names[i])]; !exists {
				s.ids[resource.FoldCP932(names[i])] = script.Word(i)
			}
		}
	}
	s.configureMenuExtensions(init)
	s.compareResultVar = s.variableID(configText(init, "compareResultVarName", ""))
	s.getResultVar = s.variableID(configText(init, "getResultVarName", ""))
	if configInt(init, "specialNumberForSaveSetFlag", 0) != 0 {
		const defaultSlotArt = "\x8e\x63\x82\xe8\x93\xfa\x90\x94" // 残り日数 (CP932)
		s.saveSlotArtVar = s.variableID(configText(init, "specialNumberForSaveVarName", defaultSlotArt))
	}
	s.adjustLoadBGMEnabled = configInt(init, "adjustLoadBGMFlag", 0) != 0
	if gate := configText(init, "adjustLoadBGMVarName", ""); gate != "" {
		s.adjustLoadBGMVar = s.variableID(gate)
	}
	if s.adjustLoadBGMEnabled && configInt(init, "noBGMFlag", 0) == 0 {
		bgmList := s.readConfig("spt", "bgmlist.xtx")
		cursor := 0
		tokens := 0
		for {
			if _, ok := nnnruntime.NameToken(bgmList, &cursor); !ok {
				break
			}
			tokens++
		}
		count := min(4096, tokens/2)
		s.adjustLoadBGMTable = make([]int, count)
		for i := range s.adjustLoadBGMTable {
			s.adjustLoadBGMTable[i] = -1
		}
		initSetup := nnnruntime.NewNameListSetup(init)
		for i := 0; i < count; i++ {
			if raw, ok := initSetup.Field("adjustLoadBGMNumber" + strconv.Itoa(i+1)); ok {
				target := number(raw, 0)
				if target >= 1 {
					s.adjustLoadBGMTable[i] = target - 1
				}
			}
		}
	}
	s.loadVariableDefaults(&s.vars, &s.legacySystemSeed)
	for _, group := range [][2]interface{}{
		{"expmode", nnnruntime.ParamExpMode},
		{"expcheck", nnnruntime.ParamExpCheck},
	} {
		prefix := group[0].(string)
		base := group[1].(script.Word)
		for i := script.Word(0); i < 5; i++ {
			if id, ok := s.ids[prefix+strconv.Itoa(int(i)+1)]; ok {
				s.extendedVariables[id] = base + i
			}
		}
	}
	s.bindVariable("mode", &s.modeID)
	s.bindVariable("mousex", &s.xID)
	s.bindVariable("mousey", &s.yID)
	s.bindVariable("trig1", &s.triggerID)
	s.bindVariable("click1", &s.clickID)
	s.bindVariable("rnd", &s.randomID)
	s.bindVariable("date", &s.dateID)
	s.bindVariable("week", &s.weekID)
	s.bindVariable("holiday", &s.holidayID)
	if configInt(init, "notUseYearVar", 0) == 0 {
		s.bindVariable("year", &s.yearID)
	}
	for i, name := range ClockFields {
		s.bindVariable(name, &s.clockIDs[i])
	}
	s.bindVariable("direct3d", &s.direct3dID)
	s.bindVariable("pixelshader", &s.pixelShaderID)
	s.bindVariable("vertexshader", &s.vertexShaderID)
	s.bindVariable("cgpercent", &s.cgPercentID)
	s.bindVariable("scenepercent", &s.scenePercentID)
	if s.holidayID != script.Word(VariableCount) && configInt(init, "useSaijistu", 0) != 0 {
		entries, err := pcList(s.readConfig("nya", "saijitsu.xtx"), false)
		if err != nil {
			s.warn(err.Error())
		} else {
			for i := 0; i+2 < len(entries); i += 3 {
				s.holidays = append(s.holidays, [3]int{number(entries[i], 0), number(entries[i+1], 0), number(entries[i+2], 0)})
			}
		}
	}
	for i := 0; i < len(s.layerVariables); i++ {
		id := s.variableID(configText(init, "layerOffVar"+strconv.Itoa(i), ""))
		if id < script.Word(VariableCount) {
			s.layerVisibility[id] |= uint32(1) << uint(i)
		}
	}
	s.renameVariable = s.variableID(configText(init, "renameLayerVar", ""))
	if s.renameVariable < script.Word(VariableCount) {
		count := clampInt(configInt(init, "renameTagNumber", 0), 0, 4096)
		for i := 1; i <= count; i++ {
			value := configText(init, "renameTag"+strconv.Itoa(i), "")
			if len(value) > 62 {
				value = value[:62]
			}
			s.renameTags = append(s.renameTags, value)
		}
	}

	project := fileText(s.assets.Config("project.xtx"))
	projectCursor := 0
	for {
		entry, ok := nnnruntime.NameToken(project, &projectCursor)
		if !ok {
			break
		}
		index := script.Word(len(s.projectScripts))
		name := scriptStem(entry)
		s.projectScripts = append(s.projectScripts, name)
		if _, exists := s.scriptIDs[name]; !exists {
			s.scriptIDs[name] = index
		}
	}
	s.movieCount = min(4096, len(fieldsOf(fileText(s.assets.Config("movielist.xtx"))))/2)

	commands := fileText(s.assets.Config("command.xtx"))
	s.configureAssignment(init, commands)
	registeredCommandID := func(name string) (script.Word, bool) {
		cursor := 0
		for index := script.Word(0); ; index++ {
			token, ok := nnnruntime.NameToken(commands, &cursor)
			if !ok {
				return 0, false
			}
			if resource.FoldCP932(token) == name {
				return index / 2, true
			}
		}
	}
	commandID := func(name string) (script.Word, bool) {
		if configInt(init, name+"IsDefault", 0) == 0 || !optionalClassCreated(init, name) {
			return 0, false
		}
		return registeredCommandID(name)
	}
	if s.movieCount != 0 {
		if id, ok := commandID("printmovie"); ok {
			s.movieCommand = id
			s.hasMovieCommand = true
		}
		movieConfig := s.readConfig("init", "printMovie.xtx")
		s.movieFillExitScreen = configInt(movieConfig, "fillExitScreenFlag", 1) != 0
		for i, key := range []string{"exitFadeOutColorR", "exitFadeOutColorG", "exitFadeOutColorB"} {
			s.movieExitRGB[i] = byte(clampInt(configInt(movieConfig, key, 0), 0, 255))
		}
	}
	if optionalClassCreated(init, "selectplace") {
		if id, ok := commandID("selectplace"); ok {
			s.selectPlace = s.configurePlaces(&id, s.readConfig("init", "selectPlace.xtx"))
		} else {
			s.selectPlace = s.configurePlaces(nil, s.readConfig("init", "selectPlace.xtx"))
		}
	}
	if optionalClassCreated(init, "selectplace2") {
		if id, ok := commandID("selectplace2"); ok {
			s.selectPlace2 = s.configurePlaces(&id, s.readConfig("init", "selectPlace2.xtx"))
		} else {
			s.selectPlace2 = s.configurePlaces(nil, s.readConfig("init", "selectPlace2.xtx"))
		}
	}
	s.nameInputAvailable = optionalClassCreated(init, "nameinput")
	s.kanjiInputAvailable = optionalClassCreated(init, "kanjiinput")
	if s.nameInputAvailable {
		if id, ok := commandID("nameinput"); ok {
			s.modalCommands[id] = nnnruntime.ModeNameInput
		}
		s.configureNameInput(s.readConfig("init", "nameInput.xtx"))
	}
	if s.kanjiInputAvailable {
		if id, ok := commandID("kanjiinput"); ok {
			s.modalCommands[id] = nnnruntime.ModeKanjiInput
		}
		s.configureKanjiInput(s.readConfig("init", "kanjiInput.xtx"), s.readConfig("nya", "softkey.xtx"))
	}
	s.configureReferences(init)
	s.configureSelectionModes(init)
	s.termAvailable = optionalClassCreated(init, "printterm")
	s.voiceAvailable = optionalClassCreated(init, "listenvoice")
	s.achievementAvailable = optionalClassCreated(init, "printachievement")
	s.resultAvailable = optionalClassCreated(init, "printresult")
	s.itemAvailable = optionalClassCreated(init, "printitem")
	s.shopAvailable = optionalClassCreated(init, "shop")
	s.statusAvailable = [2]bool{optionalClassCreated(init, "printstatus"), optionalClassCreated(init, "printparty")}
	s.legacyChartActive = save.LegacyRecognizes(s.root, chartHost{root: s.root, encode: s.filenameEncoder})
	s.chartAvailable = s.legacyChartActive || optionalClassCreated(init, "selectchart")
	if s.legacyChartActive {
		if id, ok := registeredCommandID("chartmap"); ok {
			s.modalCommands[id] = nnnruntime.ModeSelectChart
		}
	}
	for _, pair := range []struct {
		name string
		mode nnnruntime.RuntimeMode
	}{
		{"selecthint", nnnruntime.ModeSelectHint},
		{"printhint", nnnruntime.ModePrintHint},
		{"selectzukan", nnnruntime.ModeSelectZukan},
		{"printterm", nnnruntime.ModePrintTerm},
		{"listenvoice", nnnruntime.ModeListenVoice},
		{"printachievement", nnnruntime.ModePrintAchievement},
		{"printresult", nnnruntime.ModeMyPrintResult},
		{"selectheroin", nnnruntime.ModeSelectHeroin},
		{"selectobject", nnnruntime.ModeSelectObject},
		{"printitem", nnnruntime.ModePrintItem},
		{"shop", nnnruntime.ModeShop},
		{"printstatus", nnnruntime.ModePrintStatus},
		{"printparty", nnnruntime.ModePrintParty},
		{"selectchart", nnnruntime.ModeSelectChart},
		{"printcalendar", nnnruntime.ModePrintCalendar},
		{"cardsystem", nnnruntime.ModeCardSystem},
	} {
		if id, ok := commandID(pair.name); ok {
			s.modalCommands[id] = pair.mode
		}
	}
	movieConfig := s.readConfig("init", "printMovie.xtx")
	if opening := configInt(movieConfig, "mustOpeningMovieFlagOn", 0); opening > 0 && opening <= s.movieCount && !s.decorativePreview {
		s.runtime.UnlockGallery(nnnruntime.GalleryMovie, 0, script.Word(opening-1))
	}
	if funcfile := s.assets.Config("function.xtx"); funcfile != "" {
		text := fileText(funcfile)
		registry, status := script.ParseFunctionRegistry([]byte(text))
		if !status.OK() {
			return &configError{detail: status.Detail}
		}
		s.registry = registry
		s.hasRegistry = true
	}
	if s.zukan != nil {
		for i := 0; i < s.registry.Size(); i++ {
			if name, ok := s.registry.GetName(i); ok && resource.FoldCP932(name) == "zukanon" {
				s.zukanFunction = script.Word(i)
				s.hasZukanFunction = true
				break
			}
		}
	}
	s.vm = s.makeScheduler()
	if diagnostic := s.runtime.DefaultsDiagnostic(); diagnostic != "" {
		s.warn(diagnostic)
	}
	if s.decorativePreview {
		// 与参考构造函数末尾一致：预览不装载入口脚本，只接住初始变量与
		// Nothing 模式；真正的菜单脚本由 StartUIBackground 装载。
		s.uiInitialVars = s.vars
		s.uiMode = script.Value(nnnruntime.ModeNothing)
		s.hasUIMode = true
		return nil
	}

	entryName := s.options.Entry
	if entryName == "" {
		entryName = "sys.spt"
	}
	entry := "spt/" + scriptStem(entryName) + ".spt"
	if status := s.vm.LoadFile(entry, script.DefaultDecodeParameters()); !status.OK() {
		return &scriptLoadError{entry: entry, detail: status.Detail}
	}
	if len(s.replayFilms) != 0 {
		if len(s.replayFilms) > 4096 {
			return &configError{detail: "Too many replay films"}
		}
		// 逆序校验再 Seek：每部影片都必须先通过标签范围检查，
		// 最终根 VM 停在播放顺序的第一部。
		for i := len(s.replayFilms) - 1; i >= 0; i-- {
			seek := s.vm.SeekFilm(s.replayFilms[i])
			if !seek.OK() {
				return &scriptLoadError{entry: entry, detail: seek.Detail}
			}
		}
		s.renderer.HideLayers(s.options.ReplayHiddenLayers)
	}
	s.frame.Script = entry
	return nil
}

// configError 表示配置损坏但仍可报错的构造失败。
type configError struct{ detail string }

func (e *configError) Error() string { return e.detail }

type scriptLoadError struct {
	entry  string
	detail string
}

func (e *scriptLoadError) Error() string { return e.entry + ": " + e.detail }

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// bindVariable 按变量名绑定脚本变量下标；缺失时保持哨兵值。
func (s *Session) bindVariable(name string, id *script.Word) {
	if found, ok := s.ids[name]; ok {
		*id = found
	}
}

// variableID 返回变量名对应的下标；未定义返回 variable_count 哨兵。
func (s *Session) variableID(name string) script.Word {
	if id, ok := s.ids[resource.FoldCP932(name)]; ok {
		return id
	}
	return script.Word(VariableCount)
}

// configureMenuExtensions 读取 expModeCheckByVar* 菜单可用性表。
func (s *Session) configureMenuExtensions(init string) {
	if !strings.Contains(nnnruntime.AsciiLower(init), "expmodecheckbyvarnumber") {
		return
	}
	setup := nnnruntime.NewNameListSetup(init)
	if setup.Err() != nil {
		s.warn("System menu extension checks: " + setup.Err().Error())
		return
	}
	count := clampInt(int(setup.Integer("expModeCheckByVarNumber", 0)), 0, 4096)
	for i := 1; i <= count; i++ {
		suffix := strconv.Itoa(i)
		mode := int(setup.Integer("expModeCheckByVarMode"+suffix, 0))
		if mode <= 0 || mode >= len(s.menuExtensionVars) {
			continue
		}
		if name, ok := setup.Field("expModeCheckByVarName" + suffix); ok {
			s.menuExtensionVars[mode] = s.variableID(name)
		}
	}
}

// MenuExtensionEnabled 报告某个系统模式在当前进度下是否可用。
func (s *Session) MenuExtensionEnabled(mode nnnruntime.RuntimeMode) bool {
	return s.menuExtensionEnabled(mode)
}

// menuExtensionEnabled 报告某个系统模式在当前进度下是否可用。
func (s *Session) menuExtensionEnabled(mode nnnruntime.RuntimeMode) bool {
	index := int(mode)
	if index == 0 || index >= len(s.menuExtensionVars) {
		return false
	}
	if mode == nnnruntime.ModeSelectPlace2 &&
		(!s.selectPlace2.Available || s.selectPlace2.Result >= script.Word(VariableCount) ||
			s.runtime.Mode() == script.Value(mode)) {
		return false
	}
	id := s.menuExtensionVars[index]
	return id == 0 || id >= script.Word(VariableCount) || s.variableValue(id) != 0
}

// syncRuntimeNames 从 RuntimeContext 同步主角姓名。
func (s *Session) syncRuntimeNames() {
	if s.runtime.ResetNameOnTitle() {
		defaults := s.runtime.GameDefaultNames()
		s.surname, s.givenName = defaults[0], defaults[1]
	} else {
		text := s.runtime.RuntimeText()
		s.surname, s.givenName = text.Surname, text.GivenName
	}
	s.previewStoryDirty = true
}

// configureNameInput 读取 NAMEINPUT 配置。
func (s *Session) configureNameInput(config string) {
	sharedLimit := configInt(config, "max", 4)
	for i := range s.nameInput.Editable {
		prefix := "sei"
		if i == 1 {
			prefix = "mei"
		}
		s.nameInput.Editable[i] = configInt(config, prefix+"Flag", 1) != 0
		s.nameInput.Fixed[i] = !s.nameInput.Editable[i] && configInt(config, prefix+"FixFlag", 0) != 0
		if s.nameInput.Fixed[i] {
			fallback := "\x8e\x4f\x90\xe7\x89\x40"
			if i == 1 {
				fallback = "\x82\xe0\x82\xe5\x82\xe0\x82\xc6"
			}
			s.nameInput.FixedText[i] = nnnruntime.BoundText(configText(config, prefix+"FixData", fallback), nnnruntime.RuntimeNameBytes)
		}
		s.nameInput.Limits[i] = min(nnnruntime.RuntimeNameBytes,
			2*clampInt(configInt(config, prefix+"Max", sharedLimit), 0, nnnruntime.RuntimeNameBytes))
	}
	if !s.nameInput.Editable[0] && !s.nameInput.Editable[1] {
		s.nameInput.Editable[0] = true
	}
	s.nameInput.Status = s.variableID(configText(config, "statusVarName", ""))
	s.nameInput.Time = s.variableID(configText(config, "timeVarName", ""))
	s.nameInput.GameDefault = configInt(config, "useDefaultName", 0) != 0
	s.nameInput.AllowEmpty = configInt(config, "nullNameOk", 0) != 0
	s.nameInput.Cancel = configInt(config, "returnOk", 1) != 0
	s.nameInput.Music = modalMusic(config)
}

// configureKanjiInput 读取 KANJIINPUT 配置。
func (s *Session) configureKanjiInput(config, softkey string) {
	fallback := configInt(softkey, "kakuteiTextMax", 6)
	for i := range s.kanjiInput.Limits {
		override := configInt(config, "kakuteiTextMax"+strconv.Itoa(i+1), 0)
		storage := nnnruntime.RuntimeNameBytes
		if i < 2 {
			storage = nnnruntime.RuntimeReplacementBytes
		}
		width := 2
		if s.oneByteText {
			width = 1
		}
		value := fallback
		if override > 0 {
			value = override
		}
		s.kanjiInput.Limits[i] = width * clampInt(value, 0, storage/width)
	}
	s.kanjiInput.Music = modalMusic(config)
}

// referenceSetup 把键值配置包装成 runtime.ReferenceSetup。
func referenceSetup(config string) nnnruntime.ReferenceSetup {
	fields := make(map[string]string)
	cursor := 0
	for {
		key, ok := nnnruntime.NameToken(config, &cursor)
		if !ok {
			break
		}
		value, ok := nnnruntime.NameToken(config, &cursor)
		if !ok {
			break
		}
		folded := resource.FoldCP932(key)
		if _, exists := fields[folded]; !exists {
			fields[folded] = value
		}
	}
	return nnnruntime.ReferenceSetup{
		Number: func(key string, fallback int) int {
			value, ok := fields[resource.FoldCP932(key)]
			if !ok {
				return fallback
			}
			return number(value, 0)
		},
		Text: func(key, fallback string) string {
			if value, ok := fields[resource.FoldCP932(key)]; ok {
				return value
			}
			return fallback
		},
	}
}

// readOptionalSetup 读取可选配置文件；缺失时返回空串并 warn。
func (s *Session) readOptionalSetup(name string) string {
	text, err := nnnruntime.Read(s.root, "init", name, s.filenameEncoder)
	if err != nil {
		s.warn(name + ": " + err.Error())
		return ""
	}
	return text
}

// configureReferences 读取 hint/zukan 配置。
func (s *Session) configureReferences(init string) {
	selectConfig := ""
	printConfig := ""
	if optionalClassCreated(init, "selecthint") {
		selectConfig = s.readOptionalSetup("selectHint.xtx")
	}
	if optionalClassCreated(init, "printhint") {
		printConfig = s.readOptionalSetup("printHint.xtx")
	}
	s.selectHintAvailable = selectConfig != ""
	s.printHintAvailable = printConfig != ""
	if s.selectHintAvailable || s.printHintAvailable {
		s.hints = nnnruntime.NewHints(referenceSetup(selectConfig), referenceSetup(printConfig))
	}
	if optionalClassCreated(init, "selectzukan") {
		config := s.readOptionalSetup("selectZukan.xtx")
		s.zukanAvailable = config != ""
		s.zukan = nnnruntime.NewZukan(referenceSetup(config))
	}
}

// configureSelectionModes 读取 SELECTHEROIN / SELECTOBJECT 配置。
func (s *Session) configureSelectionModes(init string) {
	if optionalClassCreated(init, "selectheroin") {
		s.heroineConfig = s.readOptionalSetup("selectHeroin.xtx")
		s.heroineResult = s.variableID(configText(s.heroineConfig, "returnVarName", ""))
		if s.heroineConfig != "" {
			list, err := nnnruntime.Read(s.root, "nya", "heroin.xtx", s.filenameEncoder)
			if err != nil {
				s.warn("SELECTHEROIN portrait list: " + err.Error())
			} else {
				cursor := 0
				for len(s.heroinePictures) < 4096 {
					picture, ok, err := nnnruntime.BoundedNameToken(list, &cursor)
					if err != nil || !ok {
						break
					}
					s.heroinePictures = append(s.heroinePictures, picture)
				}
			}
		}
	}
	if optionalClassCreated(init, "selectobject") {
		s.objectConfig = s.readOptionalSetup("selectObject.xtx")
		s.objectType = s.variableID(configText(s.objectConfig, "objectTypeVarName", ""))
		s.objectHover = s.variableID(configText(s.objectConfig, "onButtonVarName", ""))
		s.objectResult = s.variableID(configText(s.objectConfig, "resultVarName",
			"\x94\xc4\x97\x70\x91\x49\x91\xf0\x94\xd4\x8d\x86"))
		s.objectAddResult = s.variableID(configText(s.objectConfig, "resultAddVarName",
			"\x94\xc4\x97\x70\x92\xc7\x89\xc1\x91\x49\x91\xf0\x94\xd4\x8d\x86"))
		if configInt(s.objectConfig, "autoPicLoad", 0) != 0 {
			for i := range s.objectPreviews {
				s.objectPreviews[i] = configText(s.objectConfig, "autoPicLayerTag"+strconv.Itoa(i), "")
			}
		}
	}
}

// configurePCExtensions 解析 PC 扩展块序列。
func (s *Session) configurePCExtensions(init string) {
	s.pcExtensions = configuredPCExtensions(init, s.faces.Enabled())
}

// configuredPCExtensions 对应参考的 configured_pc_extensions。
func configuredPCExtensions(init string, faceEnabled bool) PcExtensions {
	var result PcExtensions
	setup := nnnruntime.NewNameListSetup(init)
	for i := 1; i <= save.PCMaxExtensions; i++ {
		value, ok := setup.Field("autoExtDataMode" + strconv.Itoa(i))
		if !ok {
			break
		}
		name := resource.FoldCP932(value)
		if name == "selectchart" {
			result.Entries = append(result.Entries, PcExtensionChart)
		} else if name != "" && knownSystemModeName(name) {
			result.Entries = append(result.Entries, PcExtensionEmpty)
		}
	}
	for i := 1; i <= save.PCMaxExtensions; i++ {
		value, ok := setup.Field("autoExtDataSub" + strconv.Itoa(i))
		if !ok {
			break
		}
		name := resource.FoldCP932(value)
		if name == "face" {
			if faceEnabled {
				result.Entries = append(result.Entries, PcExtensionFace)
			} else {
				result.Entries = append(result.Entries, PcExtensionEmpty)
			}
		}
		if name == "okikae" {
			result.Entries = append(result.Entries, PcExtensionOkikae)
		}
	}
	if configInt(init, "facePrintMode", 0) != 0 {
		if faceEnabled {
			result.Entries = append(result.Entries, PcExtensionFace)
		} else {
			result.Entries = append(result.Entries, PcExtensionEmpty)
		}
	}
	result.SubEnd = len(result.Entries)
	count := configInt(init, "extSaveDataNumber", 0)
	result.Valid = count >= 0 && count <= save.PCMaxExtensions && result.SubEnd+count <= save.PCMaxExtensions
	if result.Valid {
		for i := 0; i < count; i++ {
			result.Entries = append(result.Entries, PcExtensionGame)
		}
	}
	return result
}

// knownSystemModeName 判断名字是否在系统模式表里（用于 PC 扩展占位）。
func knownSystemModeName(name string) bool {
	for _, candidate := range nnnruntime.SystemModeNames {
		if candidate != "" && candidate == name {
			return true
		}
	}
	return false
}

// configureAssignment 识别 area-assignment 扩展。
//
// 与参考 configure_assignment 一致：先要求 EXT 布局恰好是六个
// game-defined 块，再核对命令表、变量绑定与全部原始资产。任何一项不满足
// 都保持"不可用"，而不是把日期/地点面板误当成 assignment。
func (s *Session) configureAssignment(init, commands string) {
	s.assignmentAvailable = false
	s.assignmentSlowPattern = 1
	if s.saveLayout == nil || len(s.saveLayout.ExtensionSizes) == 0 {
		return
	}
	sizes := make([]int, 0, len(s.saveLayout.ExtensionSizes))
	for _, size := range s.saveLayout.ExtensionSizes {
		sizes = append(sizes, size.Bytes)
	}
	var names []string
	cursor := 0
	for token := 0; ; token++ {
		name, ok := nnnruntime.NameToken(commands, &cursor)
		if !ok {
			break
		}
		if token&1 == 0 {
			names = append(names, resource.FoldCP932(name))
		}
	}
	order, err := s.pcExtensionOrder(s.pcRegistersOkikae())
	if err != nil || len(order) != 6 {
		return
	}
	for _, extension := range order {
		if extension != PcExtensionGame {
			return
		}
	}
	hasVariable := func(name string) bool { return s.variableID(name) < script.Word(VariableCount) }
	hasAsset := func(name string) bool { return s.assets.HasImage(name) }
	if !panel.RecognizeAssignmentContract(names, configInt(init, "extSaveDataNumber", 0), sizes, hasVariable, hasAsset) {
		return
	}
	slow := configInt(init, "slowPattern", 1)
	if slow <= 0 || slow > int(^uint32(0)>>1)/32 {
		s.warn("Invalid area assignment slowPattern")
		return
	}
	s.assignmentAvailable = true
	s.assignmentSlowPattern = slow
	for i, name := range names {
		mode := 0
		switch name {
		case "printdate":
			mode = nnnruntime.DateMode
		case "selectplace":
			mode = panel.SelectionMode
		case "result":
			mode = panel.ResultMode
		}
		if mode != 0 {
			s.nativePanelCommands[script.Word(i)] = mode
		}
	}
}

// modalMusic 读取菜单 BGM 配置。
func modalMusic(config string) ModalMusic {
	return ModalMusic{
		Number:  configInt(config, "bgmNumber", -1),
		Plays:   configInt(config, "bgmLoop", 0),
		Volume:  configInt(config, "bgmVolume", 0),
		Fade:    configInt(config, "bgmFadeInTime", -1),
		Restart: configInt(config, "bgmRestartFlag", 0) != 0,
	}
}
