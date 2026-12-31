package game

// 本文件移植 load_pc_save：把一个 PC 原生存档应用到会话。
//
// 参考实现是在一个全新的候选 Impl 上加载，成功后才 data_.swap(candidate)，
// 因此失败时旧会话完全不变。Go 侧没有可交换的候选对象，所以这里先把所有
// 可失败步骤（VM 重建、变量/扩展解析、图层纹理与矩形、对白/选项校验、
// 音频参数）放进 stagedPCSave，全部通过后才按参考顺序提交。

import (
	"math"
	"strings"

	"kizuna/enginego/brand/systemnnn/game/panel"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/script"
)

// inactivePCLayer 保留未启用图层的原始 EFFECT 记录与文件名；
// 导出时原样写回，避免读档再存盘丢图层。
type inactivePCLayer struct {
	Present  bool
	Effect   save.PCEffect
	Filename string
}

// stagedLayer 是一条待提交的图层记录。
type stagedLayer struct {
	apply      bool
	layer      render.Layer
	mesh       *render.FragmentMesh
	sourceFlag int
}

// stagedPCSave 是 PC 读档的全部暂存字段。
type stagedPCSave struct {
	mode  nnnruntime.RuntimeMode
	wait  Wait
	vm    *script.ScriptScheduler
	frame FrameState

	vars         [VariableCount]script.Value
	replacements []string

	faces        Faces
	cutin        save.CutinWords
	restoreCutin bool
	omake        save.OmakeWords
	restoreOmake bool

	layerVariables [32]script.Value
	hidden         uint32
	layers         [save.PCLayerCount]stagedLayer
	inactive       [save.PCLayerCount]inactivePCLayer

	renameLayers    uint32
	filmSkipEnabled bool
	pcSaveSlotArt   script.Value
	lastHeroine     int

	backlog        []BacklogEntry
	replaceBacklog bool

	messages           [save.PCMessageLimit]string
	loadedPreview      [4]string
	loadedMessageWidth int
	logLayout          save.PCLogLayout
	logVoices          int
	hasLog             bool

	audioEvents     []AudioEvent
	audio           AudioSaveState
	messageHasVoice bool
	messageVoiceMS  uint32

	windowType  int
	fontType    int
	autoMessage int
	cannotClick int
	cannotSkip  int
	surname     string
	givenName   string
	period      uint32
	hasPeriod   bool

	choice bool

	// nativePanel 是模式 51 的候选面板；nil 表示不是原生面板存档。
	nativePanel *NativePanelRun
	// chartRun 是 chart EXT 解析出的候选运行态；nil 表示存档没有 chart 扩展。
	chartRun *nnnruntime.ChartRunState
	// chartRequest/chartVisit 是 SELECTCHART 恢复时已校验的菜单请求与浏览位置。
	chartRequest *ScriptModal
	chartVisit   *ChartInteraction
}

// RestorePCSave 导入一个 PC 原生存档；失败时当前会话不变。
// 对应参考 GameSession::restore_pc_save。
func (s *Session) RestorePCSave(data []byte) error {
	if s.hasUIMode || s.replayActive() {
		return errPCInvalid("Cannot import a PC save in this mode")
	}
	saved, err := save.ParsePCSave(data, s.pcSaveHeader)
	if err != nil {
		return err
	}
	return s.restoreParsedPCSave(saved, s)
}

// ApplyPCSave 实现 save.PCRestoreTarget：只接受已经完整解析的存档，
// 与 RestorePCSave 一样先校验后提交。
func (s *Session) ApplyPCSave(saved *save.PCSave) error {
	if saved == nil {
		return errPCInvalid("nil save")
	}
	if s.hasUIMode || s.replayActive() {
		return errPCInvalid("Cannot import a PC save in this mode")
	}
	return s.restoreParsedPCSave(saved, s)
}

// LoadPCSaveCandidate 把存档导入一个全新的故事会话；previous 只用于
// 存档没有 LOG 块时继承回想。对应参考 GameSession::load_pc_save_candidate。
func (s *Session) LoadPCSaveCandidate(data []byte, previous *Session) error {
	if s.hasUIMode || s.replayActive() {
		return errPCInvalid("Cannot import a PC save in this mode")
	}
	if s.frame.Wait != WaitRunning || s.frame.Word != 0 {
		return errPCInvalid("PC save candidate must be a fresh story session")
	}
	if previous != nil {
		if previous == s {
			return errPCInvalid("PC backlog source must be another story session for the same game")
		}
		if previous.replayActive() {
			return errPCInvalid("PC backlog source must be another story session for the same game")
		}
		if pcCleanRoot(previous.root) != pcCleanRoot(s.root) {
			return errPCInvalid("PC backlog source must be another story session for the same game")
		}
	}
	saved, err := save.ParsePCSave(data, s.pcSaveHeader)
	if err != nil {
		return err
	}
	return s.restoreParsedPCSave(saved, previous)
}

// restoreParsedPCSave 是 staged 导入的主体。
func (s *Session) restoreParsedPCSave(saved *save.PCSave, previous *Session) error {
	status := &saved.Status
	if len(saved.UnsupportedBlocks) != 0 {
		return errPCInvalid("unsupported PC save block " + itoa(int(saved.UnsupportedBlocks[0].Header.Code)))
	}
	version := uint32(saved.Info.Version)
	if saved.Info.Version < 0 || version > s.gameVersion || version>>8 != s.gameVersion>>8 {
		return errPCInvalid("PC save version differs from this game")
	}
	for i := int(s.layerLimit); i < saved.LayerRecords; i++ {
		if saved.Effects[i].Flag != 0 {
			return errPCInvalid("PC save uses layer " + itoa(i+1) + ", but this game restores only " + itoa(int(s.layerLimit)) + " layers")
		}
	}

	relocate := version < s.gameVersion
	mode := s.internalPCMode(status.GameMode)
	native := s.assignmentAvailable && status.GameMode == int(panel.SelectionMode)
	place := s.placeConfig(script.Value(mode))
	if native {
		place = nil
	}
	chart := mode == nnnruntime.ModeSelectChart
	if !native && place == nil && !chart && mode != nnnruntime.ModePrintMessage && mode != nnnruntime.ModeSelectMessage {
		return errPCInvalid("unsupported PC save mode " + itoa(status.GameMode))
	}
	if (native || place != nil || chart) && relocate && status.AdjustVersion == 0 {
		return errPCInvalid("PC command save needs the matching script version")
	}
	dialogue := mode == nnnruntime.ModePrintMessage
	positions, err := s.pcPositions(status)
	if err != nil {
		return err
	}
	id := script.Word(status.LastSelectID)
	if dialogue {
		id = script.Word(status.LastMessageID)
	}
	waiting := script.PcScriptWaitCommand
	if dialogue {
		waiting = script.PcScriptWaitDialogue
	} else if !native && place == nil && !chart {
		waiting = script.PcScriptWaitSelection
	}
	nextVM := s.makeScheduler()
	if result := nextVM.RestorePCPositions(script.ScriptMode(status.RunMode), &positions,
		status.AdjustVersion != 0, waiting, id, relocate); !result.OK() {
		return errPCInvalid(result.Detail)
	}

	staged := &stagedPCSave{
		mode: mode, vm: nextVM, loadedMessageWidth: saved.MessageWidth,
		messages: saved.Messages, loadedPreview: status.LogMessages,
	}
	if active := nextVM.GetVM(nextVM.ActiveMode()); active != nil {
		staged.frame.Script = active.Identity()
		staged.frame.Word = uint32(active.GetPC())
	}

	// GAMEVAR：只恢复本地段。系统段 200..system_variable_end 由
	// RuntimeContext 持有（参考在 fork 的 runtime 上保留旧值）。
	extended := s.systemVariableEnd == 1200
	localEnd := 1000
	expectedVars := 1024
	if extended {
		localEnd = 2200
		expectedVars = 2224
	}
	if len(saved.Vars) != expectedVars {
		return errPCInvalid("PC save variable layout differs from this game")
	}
	staged.vars = s.vars
	for i := 0; i < FirstSystemVariable; i++ {
		staged.vars[i] = script.Value(saved.Vars[i])
	}
	for i := s.systemVariableEnd; i < localEnd; i++ {
		staged.vars[i] = script.Value(saved.Vars[i])
	}

	if s.cutins.Enabled() {
		staged.restoreCutin = true
		if saved.Cutin != nil {
			staged.cutin = *saved.Cutin
		}
	}
	if s.omake != nil {
		staged.restoreOmake = true
		if saved.Omake != nil {
			staged.omake = *saved.Omake
		}
	}

	// 扩展块：FACE 在副本上校验，OKIKAE 只解析成表，chart 扩展
	// 暂存成候选运行态（提交时才写入会话）；game-defined 扩展交给 assignment。
	staged.faces = s.faces
	staged.faces.Reset()
	staged.replacements = nil
	okikae := false
	if s.saveLayout != nil && s.saveLayout.Executable.RegistersOkikae != nil {
		okikae = *s.saveLayout.Executable.RegistersOkikae
	}
	order, err := s.pcExtensionOrder(okikae)
	if err != nil {
		return err
	}
	if len(order) != len(saved.Extensions) {
		okikae = !okikae
		if order, err = s.pcExtensionOrder(okikae); err != nil {
			return err
		}
	}
	if len(order) != len(saved.Extensions) {
		return errPCInvalid("PC extension count differs from this game")
	}
	var assignmentBlocks panel.AssignmentBlocks
	assignmentIndex := 0
	for i, payload := range saved.Extensions {
		switch order[i] {
		case PcExtensionEmpty:
			if len(payload) != 0 {
				return errPCInvalid("unexpected data in a PC extension")
			}
		case PcExtensionOkikae:
			table, err := save.ReadOkikae(payload)
			if err != nil {
				return err
			}
			staged.replacements = table
		case PcExtensionFace:
			if err := staged.faces.RestorePC(payload); err != nil {
				return errPCInvalid(err.Error())
			}
		case PcExtensionChart:
			if !s.configureChart() {
				return errPCInvalid("missing PC chart configuration")
			}
			run := s.chartGraph.RunDefaults()
			if len(payload) != len(run.CanSelect)*4+len(run.MoveRoad) {
				return errPCInvalid("PC chart extension has a different layout")
			}
			in := save.NewSnapshotReader(payload)
			for i := range run.CanSelect {
				run.CanSelect[i] = script.Word(in.U32())
			}
			copy(run.MoveRoad, in.Raw(len(run.MoveRoad)))
			if in.Err() != nil {
				return errPCInvalid(in.Err().Error())
			}
			staged.chartRun = &run
		case PcExtensionGame:
			if !s.assignmentAvailable {
				return errPCInvalid("unsupported game-defined PC extension")
			}
			if assignmentIndex >= len(assignmentBlocks) {
				return errPCInvalid("too many assignment extensions")
			}
			assignmentBlocks[assignmentIndex] = payload
			assignmentIndex++
		}
	}
	var assignment *panel.AssignmentMemory
	if s.assignmentAvailable {
		if assignmentIndex != len(assignmentBlocks) {
			return errPCInvalid("invalid assignment extension state")
		}
		memory, ok := panel.ImportAssignment(assignmentBlocks)
		if !ok {
			return errPCInvalid("invalid assignment extension state")
		}
		assignment = &memory
	}

	// 图层：先校验计数/矩形并解析纹理，提交时再写入 renderer。
	for i := 0; i < int(s.layerLimit); i++ {
		packed := uint32(status.LayerVariables[i%16])
		var binding, limit uint32
		if s.layerLimit == 16 {
			binding, limit = packed, 32767
		} else {
			binding, limit = (packed>>(uint(i/16)*8))&255, 127
		}
		if binding <= limit {
			staged.layerVariables[i] = script.Value(binding)
		}
		if i >= saved.LayerRecords {
			continue
		}
		source := &saved.Effects[i]
		if source.Flag != 0 && (source.Count < 0 || source.CountMax < 0 || source.Count > 10000000) {
			return errPCInvalid("invalid PC layer effect counter")
		}
		entry := &staged.layers[i]
		entry.apply = true
		entry.sourceFlag = source.Flag
		entry.layer.Enabled = source.Flag != 0
		entry.layer.Opaque = source.NotTransparent
		entry.layer.Effect = source.Command
		entry.layer.Count = uint32(clampInt(source.Count, 0, 10000000))
		if entry.layer.Source, err = pcRectangle(source.Src); err != nil {
			return err
		}
		if entry.layer.From, err = pcRectangle(source.DstFrom); err != nil {
			return err
		}
		if entry.layer.To, err = pcRectangle(source.DstTo); err != nil {
			return err
		}
		entry.layer.Parameters = append([]int32(nil), source.Parameters[:]...)
		// PC MOVE 把持续时间放在 countMax，而参数 0 从不赋值。
		if entry.layer.Effect == 52 {
			entry.layer.Parameters[0] = int32(source.CountMax)
		}
		filename := saved.Filenames[i]
		if entry.layer.Enabled && filename != "" {
			texture, err := s.assets.Image(filename, true)
			if err != nil {
				return errPCInvalid(err.Error())
			}
			entry.layer.Texture = texture
		}
		if !entry.layer.Enabled {
			staged.inactive[i] = inactivePCLayer{Present: true, Effect: *source, Filename: filename}
		}
	}
	staged.hidden = status.LayerOff

	staged.renameLayers = uint32(status.RenameLayer)
	staged.filmSkipEnabled = status.SkipFilm != 0
	staged.pcSaveSlotArt = script.Value(status.Remaining)
	if status.LastHeroine >= 0 && status.LastHeroine < HeroineLimit {
		staged.lastHeroine = status.LastHeroine
	}

	staged.windowType = max(0, status.WindowNumber)
	staged.fontType = max(0, status.FontType)
	staged.frame.ConfigMask = status.ConfigMask
	staged.frame.ScriptCursor = status.CursorNumber
	staged.frame.ScriptMouse = status.MouseNumber
	staged.autoMessage = status.AutoMessage
	staged.cannotClick = status.CannotClick
	staged.cannotSkip = status.CannotSkip
	staged.surname = status.Surname
	staged.givenName = status.GivenName
	if !nnnruntime.ValidText(staged.surname, nnnruntime.RuntimeNameBytes) ||
		!nnnruntime.ValidText(staged.givenName, nnnruntime.RuntimeNameBytes) {
		return errPCInvalid("invalid PC save names")
	}
	if status.FrameMS > 0 {
		if status.FrameMS > 1000 {
			return errPCInvalid("invalid PC frame time")
		}
		staged.period = uint32(status.FrameMS)
		staged.hasPeriod = true
	}

	// LOG：回想文本要用已暂存的替换表展开。
	if saved.Log != nil {
		staged.replaceBacklog = true
		staged.logLayout = saved.Log.Layout
		staged.logVoices = saved.Log.VoiceCount
		staged.hasLog = true
		expander := *s
		expander.replacements = staged.replacements
		expander.surname = staged.surname
		expander.givenName = staged.givenName
		for _, old := range saved.Log.Entries {
			line := BacklogEntry{Text: expander.replaceDialogue(old.Text), Color: int(old.Color & 0xffffff)}
			for j := range line.Voices {
				if j < len(old.Voices) {
					line.Voices[j] = old.Voices[j]
				}
			}
			staged.backlog = append(staged.backlog, line)
		}
		// 参考的 remember 只保留最近 BacklogCapacity 行。
		if len(staged.backlog) > BacklogCapacity {
			staged.backlog = staged.backlog[len(staged.backlog)-BacklogCapacity:]
		}
	}

	// 用一个浅拷贝做分支校验：它持有暂存变量/替换/扩展，但不会写回会话。
	candidate := *s
	candidate.vars = staged.vars
	candidate.replacements = staged.replacements
	candidate.faces = staged.faces
	candidate.cutins = s.cutins
	candidate.cutins.Words = save.CutinWords{}
	if staged.restoreCutin {
		candidate.cutins.Words = staged.cutin
	}
	candidate.vm = nextVM
	candidate.frame = staged.frame
	candidate.surname = staged.surname
	candidate.givenName = staged.givenName
	candidate.messages = nil
	candidate.reported = make(map[string]struct{})

	active := nextVM.GetVM(nextVM.ActiveMode())
	if active == nil {
		return errPCInvalid("PC save has no active script")
	}
	if !native && assignment != nil {
		// 普通对白存档也保留上一次 assignment 的六个 EXT 块
		// （参考 load_pc_extensions 无条件写 native_panel.memory）。
		staged.nativePanel = &NativePanelRun{Memory: *assignment}
	}
	switch {
	case native:
		command, ok := active.SavedUserCommand()
		if !ok || assignment == nil || !assignment.Choosing {
			return errPCInvalid("PC assignment save does not match its script command")
		}
		modeValue, mapped := s.nativePanelCommands[command.Command]
		if !mapped || modeValue != panel.SelectionMode {
			return errPCInvalid("PC assignment save does not match its script command")
		}
		values, ok := panel.ReadAssignmentValues(s.nativePanelVariables(&staged.vars), s.assignmentSlowPattern)
		if !ok {
			return errPCInvalid("invalid PC assignment panel variables")
		}
		area, ok := panel.Enter(panel.SelectionMode, values, *assignment)
		if !ok {
			return errPCInvalid("cannot restore PC assignment panel")
		}
		run := newNativePanelRun()
		run.Area = area
		run.Memory = area.Memory()
		run.PreviousMode = script.Value(nnnruntime.ModePrintMessage)
		run.Command = command.Command
		run.ArgumentCount = command.ArgumentCount
		staged.nativePanel = &run
		staged.wait = WaitNativePanel
	case place != nil:
		command, ok := active.SavedUserCommand()
		if !ok || place.Command == nil || command.Command != *place.Command ||
			!candidate.checkPlace(mode, place) {
			return errPCInvalid("PC save place does not match the script or game configuration")
		}
		staged.wait = WaitPlace
	case chart:
		if err := s.stagePCChart(&candidate, staged); err != nil {
			return err
		}
	case dialogue:
		if err := s.stagePCDialogue(&candidate, staged, active, status); err != nil {
			return err
		}
	default:
		if err := s.stagePCSelection(&candidate, staged, active, status); err != nil {
			return err
		}
	}
	staged.frame.Script = candidate.frame.Script
	staged.frame.Word = candidate.frame.Word

	audioEvents, audio, hasVoice, err := s.stagePCAudio(status, &staged.vars, staged.frame.Script, staged.frame.Word)
	if err != nil {
		return err
	}
	staged.audioEvents = audioEvents
	staged.audio = audio
	staged.messageHasVoice = hasVoice
	staged.messageVoiceMS = 0

	// 全部校验通过，提交。
	s.commitPCSave(staged, previous)
	return nil
}

// stagePCDialogue 复刻 load_pc_save 的 MESSAGE 分支。
func (s *Session) stagePCDialogue(candidate *Session, staged *stagedPCSave, active *script.CExecScript, status *save.PCStatus) error {
	message, ok := active.SavedDialogue()
	if !ok || status.MessageCount <= 0 {
		return errPCInvalid("missing PC save message")
	}
	if status.MessageCount > save.PCMessageLimit {
		return errPCInvalid("invalid PC save message count")
	}
	line := &staged.frame.Dialogue
	line.Script = staged.frame.Script
	line.RawBytes = message.Text
	line.Command = uint32(message.Command)
	line.LayoutCommand = uint32(printCommand)
	if status.MessageSubMode == int(lprintCommand) {
		line.LayoutCommand = uint32(lprintCommand)
	}
	line.TableIndex = uint32(message.TableIndex)
	line.MessageID = uint32(candidate.identity(script.Value(message.ID & 0xffff)))
	line.Sequence = 1
	line.WindowType = staged.windowType
	line.FontType = staged.fontType
	line.WindowVisible = status.WindowVisible
	for i := 0; i < status.MessageCount; i++ {
		if i != 0 {
			line.DisplayBytes += "\r\n"
		}
		line.DisplayBytes += candidate.replaceDialogue(savedMessageRow(staged, i))
	}

	expectedText := candidate.replaceDialogue(message.Text)
	hadRawContent := compactMessage(expectedText) != ""
	if candidate.cutins.Active() {
		rows := candidate.cutinMessageRows(expectedText, int(message.Cutin), message.Command)
		for i := range rows {
			rows[i] = rows[i][candidate.dialogueConnect(rows[i], message.Command):]
		}
		limit := save.PCMessageLimit
		if line.LayoutCommand == uint32(lprintCommand) {
			limit = s.fullMessageMax
		}
		if len(rows) > limit {
			rows = rows[len(rows)-limit:]
		}
		expectedText = joinMessageRows(rows)
	} else if line.LayoutCommand == uint32(lprintCommand) {
		rows := messageRows(expectedText)
		if message.Command == appendCommand && s.appendSkipName && len(rows) != 0 {
			if _, known := s.speakerNames[rows[0]]; known {
				rows = rows[1:]
			}
		}
		for i := range rows {
			rows[i] = rows[i][candidate.dialogueConnect(rows[i], message.Command):]
		}
		if len(rows) > s.fullMessageMax {
			rows = rows[len(rows)-s.fullMessageMax:]
		}
		expectedText = joinMessageRows(rows)
	}
	expected := compactMessage(expectedText)
	actual := compactMessage(line.DisplayBytes)
	strippedSpeaker := !candidate.cutins.Active() && line.LayoutCommand == uint32(lprintCommand) &&
		message.Command == appendCommand && s.appendSkipName && hadRawContent &&
		expected == "" && actual != ""
	if !strippedSpeaker && (expected == "" || !strings.Contains(actual, expected)) {
		return errPCInvalid("PC save dialogue does not match this installation")
	}
	if !candidate.cutins.Active() {
		line.Speaker = candidate.speaker(line.DisplayBytes)
	}
	staged.frame.Word = uint32(message.Word)
	candidate.frame.Word = staged.frame.Word
	staged.wait = WaitDialogue
	return nil
}

// savedMessageRow 读取 staged 里保存的 MESSAGE 行。
func savedMessageRow(staged *stagedPCSave, index int) string {
	if index < 0 || index >= len(staged.messages) {
		return ""
	}
	return staged.messages[index]
}

// stagePCSelection 复刻 load_pc_save 的 SELECT 分支。
func (s *Session) stagePCSelection(candidate *Session, staged *stagedPCSave, active *script.CExecScript, status *save.PCStatus) error {
	pending := active.PendingSelection()
	if pending == nil {
		return errPCInvalid("PC save has no pending selection")
	}
	optionCount := status.SelectCount - status.SelectAddCount
	if optionCount < 0 || optionCount > save.PCMessageLimit || optionCount != len(pending.Options) ||
		status.SelectAddCount < 0 || status.SelectAddCount+optionCount > save.PCMessageLimit {
		return errPCInvalid("PC save selection differs from the script")
	}
	for i := 0; i < optionCount; i++ {
		original := savedMessageRow(staged, status.SelectAddCount+i)
		if compactMessage(original) != compactMessage(pending.Options[i]) {
			return errPCInvalid("PC save option does not match this installation")
		}
	}
	staged.frame.Selection = *pending
	staged.frame.Selection.Options = append([]string(nil), pending.Options...)
	staged.frame.Selection.Messages = append([]string(nil), pending.Messages...)
	staged.frame.Selection.AutoSelect = script.Value(status.AutoSelect)
	staged.frame.Selection.Special = script.Value(status.SpecialFlag)
	staged.frame.ChoiceLimitMS = uint32(max(0, status.SelectTimeLimit))
	limit := 0
	if status.SelectTimeLimit > 0 {
		limit = status.SelectTimeLimit
	}
	staged.frame.ChoiceRemainingMS = uint32(clampInt(status.SelectTimeCount, 0, limit))
	staged.frame.HasSelection = true
	staged.wait = WaitChoice
	staged.choice = true
	return nil
}

// stagePCChart 复刻 load_pc_save 的 SELECTCHART 分支。
//
// 参考在变量与扩展已经写进候选 Impl 之后调用 prepare_chart_view(external)，
// 失败就抛错、旧会话保持不变。这里在浅拷贝的候选会话上重建菜单，
// 只把校验过的请求/浏览位置暂存起来，提交时才真正 enter_modal。
func (s *Session) stagePCChart(candidate *Session, staged *stagedPCSave) error {
	if !s.configureChart() {
		return errPCInvalid("missing PC chart configuration")
	}
	candidate.vars = staged.vars
	candidate.reported = make(map[string]struct{})
	candidate.messages = nil
	candidate.chartRun = staged.chartRun
	read := candidate.chartVariables(&staged.vars)
	if candidate.chartRun == nil {
		// 没有 chart EXT 时参考会从当前槽位的节点检查点取运行态。
		if current, ok := read(s.chartGraph.Setup().SlotVar); ok && s.chartGraph.Node(current) != nil {
			if checkpoint, err := s.chartStore.Read(current, s.chartAdapter()); err == nil && checkpoint != nil {
				run := nnnruntime.ChartRunState(checkpoint.Run)
				candidate.chartRun = &run
			}
		}
	}
	if candidate.chartRun == nil {
		// 与 currentChartRun 相同，但不写共享 RuntimeContext：校验失败不能有副作用。
		run := s.chartGraph.RunDefaults()
		if inherited := s.runtime.ChartSelection(); !s.legacyChartActive && inherited != nil &&
			inherited.Slots == s.chartGraph.SlotCapacity() && len(inherited.Enabled) == len(run.CanSelect) {
			run.CanSelect = append([]script.Word(nil), inherited.Enabled...)
		}
		candidate.chartRun = &run
	}
	request := ScriptModal{Mode: nnnruntime.ModeSelectChart}
	if !candidate.prepareChartView(&request, true) {
		return errPCInvalid("PC chart save does not match this game's chart")
	}
	staged.chartRequest = &request
	staged.chartVisit = candidate.chartVisit
	staged.chartRun = candidate.chartRun
	staged.wait = WaitModal
	return nil
}

// stagePCAudio 复刻 restore_pc_audio：校验 BGM，构造事件并更新音频状态副本。
func (s *Session) stagePCAudio(status *save.PCStatus, vars *[VariableCount]script.Value, scriptName string, word uint32) ([]AudioEvent, AudioSaveState, bool, error) {
	audio := s.audio
	work := *s
	work.audio = audio
	var events []AudioEvent
	submit := func(cue script.SystemEvent) {
		work.observeAudio(&cue)
		events = append(events, AudioEvent{
			Script:  scriptName,
			Word:    word,
			Command: copySystemEvent(cue),
		})
	}
	if status.BGMNumber >= 0 {
		if status.BGMNumber == math.MaxInt32 || status.BGMVolume < 0 || status.BGMVolume > 100 {
			return nil, audio, false, errPCInvalid("invalid PC save BGM")
		}
		bgm := status.BGMNumber
		if s.adjustLoadBGMEnabled && bgm < len(s.adjustLoadBGMTable) {
			mapped := s.adjustLoadBGMTable[bgm]
			if mapped >= 0 && (s.adjustLoadBGMVar == script.Word(VariableCount) ||
				s.stagedVariable(vars, s.adjustLoadBGMVar) != 0) {
				bgm = mapped
			}
		}
		volume := clampInt(int(s.runtime.GetSystemParameter(nnnruntime.ParamMusicVolume)), 0, 100)
		submit(pcMusicEvent(script.Value(bgm+1), script.Value(status.BGMPlays), script.Value(status.BGMVolume-volume)))
	} else {
		submit(script.SystemEvent{Opcode: audioMusic, Parameters: []script.Value{-1, 0}})
	}
	sample := func(channel int, voice bool, name string, values *[16]int32) {
		parameters := make([]script.Value, 0, 12)
		parameters = append(parameters,
			script.Value(max(0, int(values[1]))), script.Value(channel), script.Value(values[2]),
			script.Value(values[0]))
		for i := 3; i <= 10; i++ {
			parameters = append(parameters, script.Value(values[i]))
		}
		cue := script.SystemEvent{Opcode: audioSound, Parameters: parameters}
		if voice {
			cue.Opcode = audioVoice
			cue.Text = name
			cue.HasText = name != ""
		}
		submit(cue)
	}
	for i := 0; i < len(status.LoopSound); i++ {
		if status.LoopSound[i][0] != 0 {
			sample(i, false, "", &status.LoopSound[i])
		}
	}
	for i := 0; i < len(status.LoopVoice); i++ {
		voice := status.LoopVoice[i]
		name := status.LoopVoiceNames[i]
		if name != "" && (voice[0] != 0 ||
			(status.GameMode == int(nnnruntime.ModePrintMessage) && status.VoiceExistCount[i] != 0 &&
				s.jumpVoiceMask&(1<<uint(i)) != 0)) {
			sample(i, true, name, &voice)
		}
	}
	audio = work.audio
	// PC 状态是权威的：BGM 保留原值，语音通道恢复存档计数。
	if status.BGMNumber >= 0 {
		audio.BGMVolume = script.Value(status.BGMVolume)
		audio.BGMPlays = script.Value(status.BGMPlays)
	} else {
		audio.BGMPlays = 0
		audio.BGMVolume = 0
	}
	for i := 0; i < 4; i++ {
		audio.Voice[i] = script.Value(status.LoopVoice[i][0])
		audio.VoiceName[i] = status.LoopVoiceNames[i]
		audio.VoiceSeen[i] = uint32(status.VoiceExistCount[i])
	}
	hasVoice := false
	for i := range audio.Voice {
		if audio.Voice[i] != 0 {
			hasVoice = true
		}
	}
	return events, audio, hasVoice, nil
}

// stagedVariable 在暂存变量表上复刻 variable_value：
// 系统段仍由 RuntimeContext 持有，本地段读取暂存值。
func (s *Session) stagedVariable(vars *[VariableCount]script.Value, id script.Word) script.Value {
	if id >= FirstSystemVariable && int(id) < s.systemVariableEnd {
		return s.runtime.SystemVariable(int(id) - FirstSystemVariable)
	}
	if id < script.Word(len(vars)) {
		return vars[id]
	}
	return 0
}

// commitPCSave 按参考顺序把暂存状态写进会话。
func (s *Session) commitPCSave(staged *stagedPCSave, previous *Session) {
	s.loadedSaveMessageWidth = staged.loadedMessageWidth
	if staged.hasLog {
		s.pcLogLayout = staged.logLayout
		s.pcLogVoices = staged.logVoices
	}
	s.vars = staged.vars
	s.replacements = staged.replacements
	s.cutins.Words = staged.cutin
	s.cutins.WaitClick = false
	if staged.restoreOmake && s.omake != nil {
		*s.omake = staged.omake
	}
	s.faces = staged.faces
	s.loadedPCPreview = staged.loadedPreview
	s.renameLayers = staged.renameLayers
	s.filmSkipEnabled = staged.filmSkipEnabled
	s.pcSaveSlotArt = staged.pcSaveSlotArt
	s.lastHeroine = staged.lastHeroine
	if staged.chartRun != nil {
		s.chartRun = staged.chartRun
		if s.chartGraph != nil {
			s.runtime.SetChartSelection(s.chartGraph.SlotCapacity(), s.chartRun.CanSelect, s.chartStorageLayout())
		}
	}
	if s.renderer.Overlapping() {
		s.renderer.FinishOverlap()
	}
	s.renderer.ClearAll()
	s.renderer.SetSpeaking(false)
	s.renderer.HideLayers(staged.hidden)
	for i := range staged.layers {
		entry := &staged.layers[i]
		if !entry.apply {
			continue
		}
		if err := s.renderer.RestoreLayer(uint(i), entry.layer, entry.mesh); err != nil && entry.sourceFlag != 0 {
			s.warn("PC save effect " + itoa(entry.layer.Effect) + " uses basic alpha drawing")
		}
	}
	s.inactivePCLayers = staged.inactive
	s.layerVariables = staged.layerVariables
	if staged.hasPeriod {
		s.period = staged.period
		s.remainder %= s.period
		s.pacing.SetFrame(int(s.period))
	}
	s.windowType = staged.windowType
	s.fontType = staged.fontType
	s.autoMessage = staged.autoMessage
	s.cannotClick = staged.cannotClick
	s.cannotSkip = staged.cannotSkip
	s.surname = staged.surname
	s.givenName = staged.givenName

	if staged.replaceBacklog {
		s.backlog = staged.backlog
		s.backlogVoices = [4]string{}
		s.clearJumps()
	}
	s.frame = staged.frame
	s.frame.Modal = ScriptModal{}
	s.frame.HasModal = false
	s.frame.EndReason = EndNone
	s.frame.Error = ""
	if staged.choice {
		s.choiceSequence++
	}
	s.audio = staged.audio
	s.audioEvents = append(s.audioEvents, staged.audioEvents...)

	s.waitBeforeModal = WaitRunning
	s.modalCaller = nil
	s.suspendedModal = nil
	s.resetMenuVisits()
	s.sampledClock = nil
	s.pendingVoice = false
	s.effectGate = false
	s.ctrlSkip = false
	s.ClearSkipFlags()
	s.optionOff = 0
	s.nextWindow = -1
	s.nextMessageSpeed = 0
	s.nextMessageEffect = 0
	s.nextMessageType = DefaultNextMessageType
	s.choiceAppearRemaining = 0
	s.choiceDrawsScene = false
	s.messageHasVoice = staged.messageHasVoice
	s.messageVoiceMS = staged.messageVoiceMS
	s.speakingMS = 0
	s.appendPrefixBytes = 0
	s.vm = staged.vm
	if staged.chartRequest != nil {
		// 参考：frame.wait=Running → prepare_chart_view(external) → enter_modal，
		// 之后才 set_mode(mode)。mode_before_modal 因此保留读档前的模式。
		s.chartVisit = staged.chartVisit
		s.frame.Wait = WaitRunning
		s.enterModal(*staged.chartRequest, s.chartMusic, nil)
	}
	s.runtime.SetMode(staged.mode)
	s.pacing.Clear()
	if s.clearAutoAfterLoad {
		s.runtime.SetSkipActive(false)
		s.runtime.SetSystemParameter(nnnruntime.ParamAutoMode, 0)
	}
	s.initialCalendar = false
	s.renderer.Surface()
	global := s.runtime.RuntimeText()
	if s.surname != global.Surname || s.givenName != global.GivenName {
		surname, given := s.surname, s.givenName
		if s.runtime.SetSystemName(&surname, &given) {
			s.systemSaveRequested = true
		}
	}
	if staged.nativePanel != nil {
		s.nativePanel = *staged.nativePanel
		if staged.wait == WaitNativePanel {
			s.paintNativePanel(&s.nativePanel)
		}
	}
	if staged.wait != WaitPlace && staged.wait != WaitNativePanel && staged.wait != WaitModal {
		if staged.wait == WaitDialogue {
			s.selectDialogueFace()
		}
		s.beginLine(staged.messageHasVoice, staged.messageVoiceMS, 0, false)
	}
	if !staged.replaceBacklog && previous != nil {
		// inherit_backlog：每条跳转自带完整检查点，ID、游标、语音名要一起继承，
		// 不保留指向旧会话的引用。
		s.backlog = append([]BacklogEntry(nil), previous.backlog...)
		s.jumps = append([]jumpPoint(nil), previous.jumps...)
		s.nextJumpID = previous.nextJumpID
		s.jumpBytes = previous.jumpBytes
		s.jumpPending = false
		s.backlogVoices = [4]string{}
	}
	s.hasPresentedPCThumbnail = false
	s.frame.Wait = staged.wait
}
