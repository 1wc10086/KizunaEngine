package game

// 本文件移植 SELECTCHART 的交互与存档逻辑：
// prepare_chart_view、act_chart、select_chart_branch、restore_chart_node，
// 以及节点 checkpoint、图表函数、EXIT 保存。
//
// 宿主菜单是数据驱动的：chart 页面只填 ScriptModal 的
// Rows/Text/Page/Group/Selection，像素布局由 Flutter 负责。

import (
	"math"

	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/script"
)

// setChartPage 刷新菜单里的图表数据。
func (s *Session) setChartPage(request *ScriptModal, state ChartInteraction, progress nnnruntime.ChartProgress,
	run nnnruntime.ChartRunState, read nnnruntime.ChartReadVariable) bool {
	return s.chartViewModel.Fill(request, s.chartGraph, state, progress, run, read, s.assets)
}

// chartReadOr 读取变量，缺失时用回退值（对应 value_or）。
func chartReadOr(read nnnruntime.ChartReadVariable, name string, fallback script.Value) script.Value {
	if read != nil {
		if value, ok := read(name); ok {
			return value
		}
	}
	return fallback
}

// prepareChartView 建立/刷新图表菜单请求。
//
// external 表示从标题画面或 PC 存档进入：此时不执行 enter_plan 的节点
// checkpoint，只按当前变量定位。
func (s *Session) prepareChartView(request *ScriptModal, external bool) bool {
	if !s.configureChart() || s.replayActive() {
		return false
	}
	if !s.chartViewModel.Ready(s.chartGraph, s.assets) {
		s.warn("SELECTCHART first slot atlas is unavailable")
		return false
	}
	progress, ok := s.chartProgress()
	if !ok {
		return false
	}
	read := s.chartVariables(nil)
	setup := s.chartGraph.Setup()
	if s.legacyChartActive && !external {
		updated := save.ChartProgress(progress)
		run := save.RunState(*s.currentChartRun())
		action, err := save.LegacyApply(s.chartAdapter(), save.LegacyRefresh, nil, &updated, &run,
			save.ReadVariable(read))
		if err != nil {
			s.warn("Legacy chart refresh: " + err.Error())
		} else {
			for _, write := range action.Writes {
				s.SetVarData(s.variableID(write.Name), write.Value)
			}
			state := nnnruntime.ChartRunState(run)
			s.chartRun = &state
			if action.ProgressChanged {
				s.writeChartProgress(nnnruntime.ChartProgress(updated))
				if next, ok := s.chartProgress(); ok {
					progress = next
				} else {
					return false
				}
			}
		}
	}
	current, hasCurrent := read(setup.SlotVar)
	if !hasCurrent {
		s.warn("SELECTCHART has no bound current slot variable")
		return false
	}
	if !external && !s.legacyChartActive {
		plan := s.chartGraph.EnterPlan(current, chartReadOr(read, setup.WorkVar, 0))
		if len(plan) == 0 {
			s.warn("SELECTCHART current slot is outside the chart")
			return false
		}
		saved := false
		for _, step := range plan {
			if !s.chartCheckpoint(step, progress, nil) {
				break
			}
			saved = true
			current = step.Slot
			if next, ok := s.chartProgress(); ok {
				progress = next
			} else {
				return false
			}
		}
		if !saved {
			return false
		}
	} else if current == 0 && s.chartGraph.Node(current) == nil && s.chartGraph.Node(1) != nil {
		current = 1
	}
	if s.legacyChartActive && s.chartGraph.Node(current) == nil {
		s.warn("Legacy chart current slot is outside the chart")
		return false
	}
	next := newChartInteraction()
	next.Visit = s.chartGraph.BeginVisit(current, script.Value(s.chartScroll), read)
	if !s.setChartPage(request, next, progress, *s.currentChartRun(), read) {
		return false
	}
	s.chartVisit = &next
	return true
}

// chartPointer 把打包的 (x<<16|y) 还原成有符号坐标。
func chartPointer(packed int) nnnruntime.ChartPoint {
	bits := uint32(packed)
	signedHalf := func(half uint32) script.Value {
		value := int(half)
		if half >= 0x8000 {
			value -= 65536
		}
		return script.Value(value)
	}
	return nnnruntime.ChartPoint{X: signedHalf(bits >> 16), Y: signedHalf(bits & 0xffff)}
}

// chartSound 播放图表系统音效（0 或负数表示关闭）。
func (s *Session) chartSound(sound int) {
	if sound <= 0 {
		return
	}
	s.queueAudio(script.SystemEvent{Opcode: audioSound,
		Parameters: []script.Value{script.Value(sound - 1), 0}})
}

// selectChartBranch 处理一次已确认的分支移动。
func (s *Session) selectChartBranch(request *ScriptModal, state *ChartInteraction,
	branch nnnruntime.ChartBranch, progress nnnruntime.ChartProgress, read nnnruntime.ChartReadVariable) ModalResult {
	setup := s.chartGraph.Setup()
	target := s.chartGraph.Node(branch.To)
	if target == nil {
		return ModalUnavailable
	}
	page := target.Page
	newPage := s.chartGraph.PageAvailable(page, progress, *s.chartRun, branch.From, read) &&
		newChartPage(setup, page, read)
	external := s.modalCaller != nil
	rewind := branch.RestoreNode || s.chartTitleStory != nil
	resumed := true
	if rewind {
		resumed = s.restoreChartNode(branch)
	} else if external {
		resumed = s.discardModalSelection()
	}
	if !resumed {
		state.Pending = -1
		request.Request = s.newModalRequest()
		if s.setChartPage(request, *state, progress, *s.chartRun, read) {
			return ModalUpdated
		}
		return ModalUnavailable
	}
	if s.legacyChartActive && !branch.RestoreNode {
		s.SetVarData(s.variableID(setup.SlotVar), branch.To)
		s.SetVarData(s.variableID(setup.WorkVar), branch.To)
		if node := s.chartGraph.Node(branch.To); node != nil && node.Routes == 1 {
			s.SetVarData(s.variableID(chartLegacyReservedVar), branch.To)
		}
		s.SetVarData(s.variableID(chartLegacyCurrentVar), branch.To)
		if edge, ok := s.chartGraph.EdgeIndex(branch.From, branch.To); ok {
			s.chartGraph.RecordEdge(s.chartRun, nnnruntime.ChartRoad{From: branch.From, Edge: edge})
			if edge < 8 {
				updated := progress
				updated.Traversed = append([]byte(nil), progress.Traversed...)
				index := int(branch.From)
				if index >= 0 && index < len(updated.Traversed) {
					before := updated.Traversed[index]
					bits := before | byte(1<<uint(edge))
					if before != bits {
						updated.Traversed[index] = bits
						s.writeChartProgress(updated)
					}
				}
			}
		}
		if !external {
			s.saveLegacyChartNode(branch.To)
		}
	} else if !rewind {
		s.SetVarData(s.variableID(setup.WorkVar), branch.From)
		s.SetVarData(s.variableID(setup.SlotVar), branch.To)
	}
	if newPage {
		id := s.variableID(setup.NewMarkVar)
		value := script.Word(s.GetVarData(id)) | (script.Word(1) << uint(page))
		signed := int64(value)
		if value > math.MaxInt32 {
			signed -= 0x100000000
		}
		s.SetVarData(id, script.Value(signed))
	}
	if external {
		s.resumeStoryAfterModal()
		return ModalEnterStory
	}
	s.dismissModal()
	return ModalExit
}

// actChart 处理 SELECTCHART 的原生操作。
//
// Choose/Hover 同时接受两种坐标：
//   - 参考的打包像素坐标（x<<16|y），用于直接点图表；
//   - 当前页节点的行 ID，用于数据驱动的 Flutter 菜单（没有像素布局）。
func (s *Session) actChart(request *ScriptModal, action ModalAction, value int) ModalResult {
	if s.chartVisit == nil || s.chartRun == nil {
		return ModalUnavailable
	}
	state := s.chartVisit
	if action == ModalBack && state.Pending < 0 && s.modalCaller != nil {
		s.dismissModal()
		return ModalExit
	}
	progress, ok := s.chartProgress()
	if !ok {
		return ModalUnavailable
	}
	read := s.chartVariables(nil)
	setup := s.chartGraph.Setup()
	if state.Staged >= 0 {
		if action == ModalCommit {
			target := state.Staged
			state.Staged = -1
			if branch := s.chartGraph.Branch(progress, *s.chartRun, state.Visit.Current, target, read); branch != nil {
				return s.selectChartBranch(request, state, *branch, progress, read)
			}
			state.Pending = -1
			request.Request = s.newModalRequest()
			if s.setChartPage(request, *state, progress, *s.chartRun, read) {
				return ModalUpdated
			}
			return ModalUnavailable
		}
		if action != ModalResume {
			return ModalRejected
		}
		state.Staged = -1
		if s.setChartPage(request, *state, progress, *s.chartRun, read) {
			return ModalUpdated
		}
		return ModalUnavailable
	}
	if state.Pending >= 0 {
		if action == ModalConfirm && value == 1 {
			if s.chartGraph.Branch(progress, *s.chartRun, state.Visit.Current, state.Pending, read) != nil {
				state.Staged = state.Pending
				return ModalLeaveReady
			}
		} else if action != ModalBack && !(action == ModalConfirm && value == 0) {
			return ModalRejected
		}
		state.Pending = -1
		request.Request = s.newModalRequest()
	} else if action == ModalScroll {
		state.Visit.ScrollY = script.Value(clampInt(value,
			int(s.chartGraph.ScrollMin(state.Visit.Page)), int(s.chartGraph.ScrollLimit(state.Visit.Page))))
		state.Hit = nnnruntime.ChartHit{Candidate: -1, Description: -1}
		state.PointerY = -1
	} else if action == ModalPage {
		if !s.chartGraph.ChangePage(&state.Visit, script.Value(value), progress, *s.chartRun, read) {
			return ModalRejected
		}
		s.setChartDisplayPage(state.Visit.Page)
		state.Hit = nnnruntime.ChartHit{Candidate: -1, Description: -1}
		state.PointerY = -1
	} else if action == ModalHover || action == ModalChoose {
		pointer := chartPointer(value)
		inside := pointer.X >= 0 && pointer.Y >= 0 && pointer.X < setup.Width && pointer.Y < setup.Height
		rowSlot := script.Value(value)
		row := s.chartGraph.Node(rowSlot)
		rowHit := row != nil && row.Page == state.Visit.Page
		if action == ModalChoose && !inside && !rowHit {
			return ModalRejected
		}
		hit := nnnruntime.ChartHit{Candidate: -1, Description: -1}
		if rowHit {
			hit.Candidate = rowSlot
			hit.Access = s.chartGraph.Access(progress, *s.chartRun, state.Visit.Current, rowSlot, read)
			if s.chartGraph.Seen(progress, rowSlot) {
				hit.Description = rowSlot
			} else if current := s.chartGraph.Node(state.Visit.Current); current != nil {
				for _, next := range current.Next {
					if next == rowSlot {
						hit.Description = rowSlot
						break
					}
				}
			}
		} else if inside {
			hit = s.chartGraph.Hit(state.Visit, pointer, progress, *s.chartRun, read)
		}
		if action == ModalChoose {
			branch := s.chartGraph.Branch(progress, *s.chartRun, state.Visit.Current, hit.Candidate, read)
			if branch == nil {
				return ModalRejected
			}
			s.chartSound(int(setup.SelectSound))
			if !branch.Confirm {
				state.Staged = branch.To
				return ModalLeaveReady
			}
			state.Pending = branch.To
			request.Request = s.newModalRequest()
		} else if hit.Candidate != state.Hit.Candidate && hit.Access != nnnruntime.ChartAccessLocked {
			s.chartSound(int(setup.OverSound))
		}
		state.Hit = hit
		state.PointerY = -1
		if !rowHit && inside {
			state.PointerY = pointer.Y
		}
	} else if action != ModalResume {
		return ModalRejected
	}
	if s.setChartPage(request, *state, progress, *s.chartRun, read) {
		return ModalUpdated
	}
	return ModalUnavailable
}

// saveLegacyChartNode 立即写一个旧版图表节点（不经过 checkpoint 计划）。
func (s *Session) saveLegacyChartNode(slot script.Value) {
	status, err := s.makePCStatus(s.chartPCMode(), true, true)
	if err != nil {
		s.warn("Legacy chart checkpoint: " + itoa(int(slot)) + ": " + err.Error())
		return
	}
	saved := &save.ChartNodeSave{
		Status: *status,
		Vars: save.SavedVariables(nnnruntime.CaptureVariables(func(i int) script.Value {
			return s.GetVarData(script.Word(i))
		})),
		Run: save.RunState(*s.currentChartRun()),
	}
	if err := s.chartStore.Write(slot, saved, s.chartAdapter()); err != nil {
		s.warn("Legacy chart checkpoint: " + itoa(int(slot)) + ": " + err.Error())
	}
}

// chartCheckpoint 执行一条图表 checkpoint 计划：写节点、更新变量与运行态。
func (s *Session) chartCheckpoint(plan nnnruntime.ChartCheckpoint, progress nnnruntime.ChartProgress,
	restoreWork *script.Value) bool {
	if s.lastInput.LegacyCalculations || s.lastInput.RecordedClock {
		return false
	}
	setup := s.chartGraph.Setup()
	slot := s.variableID(setup.SlotVar)
	work := s.variableID(setup.WorkVar)
	display := s.variableID(setup.DisplayPageVar)
	status, err := s.makePCStatus(plan.Mode, false, false)
	if err != nil {
		// 参考在 make_pc_status 失败时放弃 checkpoint。本移植的 VM 在
		// USER COMMAND 回调里可能还没有 command 调整槽；版本一致时 raw
		// 位置同样可恢复，因此允许退回 raw（AdjustVersion=0）。
		status, err = s.makePCStatus(plan.Mode, true, false)
	}
	if err != nil {
		s.warn("SELECTCHART could not checkpoint node " + itoa(int(plan.Slot)) + ": " + err.Error())
		return false
	}
	saved := &save.ChartNodeSave{
		Status: *status,
		Vars: save.SavedVariables(nnnruntime.CaptureVariables(func(i int) script.Value {
			return s.GetVarData(script.Word(i))
		})),
		Run: save.RunState(*s.currentChartRun()),
	}
	if slot < script.Word(len(saved.Vars)) {
		saved.Vars[int(slot)] = plan.Slot
	}
	if work < script.Word(len(saved.Vars)) {
		saved.Vars[int(work)] = plan.WorkSlot
	}
	if plan.DisplayPage != nil && display < script.Word(len(saved.Vars)) {
		saved.Vars[int(display)] = *plan.DisplayPage
	}
	if plan.Road != nil {
		run := nnnruntime.ChartRunState(saved.Run)
		s.chartGraph.RecordEdge(&run, *plan.Road)
		saved.Run = save.RunState(run)
	}
	updated := progress
	updated.Seen = append([]byte(nil), progress.Seen...)
	marked := false
	if plan.MarkSeen != nil {
		marked = s.chartGraph.MarkRoute(&updated, *plan.MarkSeen, 0)
	}
	if err := s.chartStore.Write(plan.Slot, saved, s.chartAdapter()); err != nil {
		s.warn("SELECTCHART could not checkpoint node " + itoa(int(plan.Slot)) + ": " + err.Error())
		return false
	}
	s.SetVarData(slot, plan.Slot)
	restored := plan.WorkSlot
	if restoreWork != nil {
		restored = *restoreWork
	}
	s.SetVarData(work, restored)
	if plan.DisplayPage != nil {
		s.SetVarData(display, *plan.DisplayPage)
	}
	run := nnnruntime.ChartRunState(saved.Run)
	s.chartRun = &run
	if marked {
		s.writeChartProgress(updated)
	}
	return true
}

// chartFunction 处理脚本调用的图表函数；返回是否由图表接管。
func (s *Session) chartFunction(id script.Word, name string, args []script.Value) bool {
	if name == "" || !s.configureChart() {
		return false
	}
	if s.legacyChartActive {
		command, ok := save.LegacyFunctionKind(name)
		if !ok {
			return false
		}
		progress, ok := s.chartProgress()
		if !ok {
			return true
		}
		updated := save.ChartProgress(progress)
		run := save.RunState(*s.currentChartRun())
		action, err := save.LegacyApply(s.chartAdapter(), command, args, &updated, &run,
			save.ReadVariable(s.chartVariables(nil)))
		if err != nil {
			s.warn("Legacy chart function: " + err.Error())
			return true
		}
		for _, write := range action.Writes {
			s.SetVarData(s.variableID(write.Name), write.Value)
		}
		state := nnnruntime.ChartRunState(run)
		s.chartRun = &state
		if action.RunChanged {
			s.runtime.SetChartSelection(s.chartGraph.SlotCapacity(), state.CanSelect, s.chartStorageLayout())
		}
		if action.ProgressChanged {
			s.writeChartProgress(nnnruntime.ChartProgress(updated))
		}
		if action.SaveNode != nil {
			s.saveLegacyChartNode(*action.SaveNode)
		}
		return action.Handled
	}
	function, ok := s.chartFunctions[id]
	if !ok {
		return false
	}
	progress, ok := s.chartProgress()
	if !ok {
		return true
	}
	updated := progress
	updated.Seen = append([]byte(nil), progress.Seen...)
	action := s.chartGraph.ApplyFunction(function, args, &updated, s.currentChartRun(), s.chartVariables(nil))
	if action.Write != nil {
		s.SetVarData(s.variableID(action.Write.Name), action.Write.Value)
	}
	if action.ProgressChanged {
		s.writeChartProgress(updated)
	}
	if action.RunChanged {
		s.runtime.SetChartSelection(s.chartGraph.SlotCapacity(), s.chartRun.CanSelect, s.chartStorageLayout())
	}
	if action.SaveSystem {
		s.systemSaveRequested = true
	}
	if action.OpenSlot != nil {
		s.chartCheckpoint(action.OpenSlot.Checkpoint, progress, &action.OpenSlot.RestoreWork)
	}
	return true
}

// saveChartExit 在 EXIT 时保存当前图表位置（旧图表由回调自己保存）。
func (s *Session) saveChartExit() {
	if !s.configureChart() || s.legacyChartActive {
		return
	}
	progress, ok := s.chartProgress()
	if !ok {
		return
	}
	read := s.chartVariables(nil)
	setup := s.chartGraph.Setup()
	plan, ok := s.chartGraph.ExitPlan(chartReadOr(read, setup.SlotVar, 0), chartReadOr(read, setup.WorkVar, 0))
	if ok {
		s.chartCheckpoint(plan, progress, nil)
	}
}

// restoreChartNode 从节点 checkpoint 恢复脚本/变量/运行态。
//
// 校验顺序与参考一致：先完整解析并验证，全部通过后才交换 VM 和变量。
func (s *Session) restoreChartNode(branch nnnruntime.ChartBranch) bool {
	checkpoint := branch.From
	if branch.RestoreNode {
		checkpoint = branch.To
	}
	setup := s.chartGraph.Setup()
	slot := s.variableID(setup.SlotVar)
	fail := func(reason string) bool {
		s.warn("SELECTCHART could not resume node " + itoa(int(checkpoint)) + ": " + reason)
		return false
	}
	node, err := s.chartStore.Read(checkpoint, s.chartAdapter())
	if err != nil {
		return fail(err.Error())
	}
	if node == nil {
		return fail("Node checkpoint is missing")
	}
	status := &node.Status
	mode := s.internalPCMode(status.GameMode)
	if mode != nnnruntime.ModeSelectChart && mode != nnnruntime.ModeTitle {
		return fail("Invalid chart checkpoint mode")
	}
	if (nnnruntime.RestoresVariable(int(slot)) && node.Vars[int(slot)] != checkpoint) ||
		status.FrameMS < 0 || status.FrameMS > 1000 ||
		(status.BGMNumber >= 0 && (status.BGMNumber == math.MaxInt32 ||
			status.BGMVolume < 0 || status.BGMVolume > 100)) ||
		!nnnruntime.ValidText(status.Surname, nnnruntime.RuntimeNameBytes) ||
		!nnnruntime.ValidText(status.GivenName, nnnruntime.RuntimeNameBytes) {
		return fail("Invalid chart checkpoint values")
	}
	wait := script.PcScriptWaitCommand
	if s.legacyChartActive || mode == nnnruntime.ModeTitle {
		wait = script.PcScriptWaitRaw
	}
	positions, err := s.pcPositions(status)
	if err != nil {
		return fail(err.Error())
	}
	nextVM := s.makeScheduler()
	if result := nextVM.RestorePCPositions(script.ScriptMode(status.RunMode), &positions,
		status.AdjustVersion != 0, wait, 0, false); !result.OK() {
		return fail(result.Detail)
	}
	// 标题画面的图表基于预览故事：先替换故事变量，再套用节点变量
	// （200..299 不恢复，保留实时值）。
	title := s.chartTitleStory
	if title != nil {
		s.vars = title.Vars
		s.replacements = append([]string(nil), title.Replacements...)
		s.sampledClock = nil
		s.initialCalendar = false
		s.frame.EndReason = EndNone
		s.frame.Error = ""
		s.frame.Dialogue = DialogueState{}
		s.frame.RemainingFrames = 0
		s.drawRemaining = 0
		s.remainder = 0
		s.pacing.Clear()
		s.frame.Movie = 0
		s.frame.DemoMode = 0
		s.frame.FilmName = ""
		s.frame.StoryName = ""
		s.optionOff = 0
		s.nextMessageSpeed = 0
		s.nextMessageEffect = 0
		s.nextWindow = -1
		s.nextMessageType = DefaultNextMessageType
		s.backlog = nil
		s.backlogVoices = [4]string{}
	}
	s.frame.HasSelection = false
	s.frame.Selection = script.ScriptSelection{}
	s.frame.ChoiceLimitMS = 0
	s.frame.ChoiceRemainingMS = 0
	s.choiceAppearRemaining = 0
	s.frame.ChoiceTimedOut = false
	s.speakingMS = 0
	s.messageVoiceMS = 0
	s.messageHasVoice = false
	s.renderer.SetSpeaking(false)
	s.renameLayers = uint32(status.RenameLayer)
	s.filmSkipEnabled = status.SkipFilm != 0
	s.vm = nextVM
	s.location()
	run := nnnruntime.ChartRunState(node.Run)
	s.chartRun = &run
	s.runtime.SetChartSelection(s.chartGraph.SlotCapacity(), s.chartRun.CanSelect, s.chartStorageLayout())
	s.renderer.HideLayers(uint32(status.LayerOff))
	for i := 0; i < int(s.layerLimit); i++ {
		packed := uint32(status.LayerVariables[i%16])
		binding, limit := packed>>(uint(i/16)*8)&255, uint32(127)
		if s.layerLimit == 16 {
			binding, limit = packed, 32767
		}
		if binding <= limit {
			s.layerVariables[i] = script.Value(binding)
		} else {
			s.layerVariables[i] = 0
		}
	}
	work := s.variableID(setup.WorkVar)
	if !s.legacyChartActive && branch.RestoreNode {
		s.SetVarData(work, branch.From)
		s.SetVarData(slot, branch.To)
	}
	nnnruntime.RestoreVariables(nnnruntime.ChartSavedVariables(node.Vars), func(i int, value script.Value) {
		id := script.Word(i)
		if s.systemVariable(id) && s.GetVarData(id) != value {
			s.systemSaveRequested = true
		}
		s.SetVarData(id, value)
	})
	if !s.legacyChartActive && !branch.RestoreNode {
		s.SetVarData(work, branch.From)
		s.SetVarData(slot, branch.To)
	}
	if status.FrameMS > 0 {
		s.setPeriod(uint32(status.FrameMS))
	}
	s.lastHeroine = 0
	if status.LastHeroine >= 0 && status.LastHeroine < HeroineLimit {
		s.lastHeroine = status.LastHeroine
	}
	s.frame.ConfigMask = status.ConfigMask
	s.frame.Dialogue.WindowVisible = status.WindowVisible
	s.windowType = max(0, status.WindowNumber)
	s.fontType = max(0, status.FontType)
	s.frame.ScriptCursor = status.CursorNumber
	s.frame.ScriptMouse = status.MouseNumber
	s.autoMessage = status.AutoMessage
	s.cannotClick = status.CannotClick
	s.cannotSkip = status.CannotSkip
	s.surname = status.Surname
	s.givenName = status.GivenName
	if global := s.runtime.RuntimeText(); s.surname != global.Surname || s.givenName != global.GivenName {
		surname, given := s.surname, s.givenName
		s.runtime.SetSystemName(&surname, &given)
		s.systemSaveRequested = true
	}
	if branch.RestoreNode && s.clearAutoAfterLoad {
		s.runtime.SetSystemParameter(nnnruntime.ParamAutoMode, 0)
		s.runtime.SetSkipActive(false)
		s.ClearSkipFlags()
	}
	if events, audio, hasVoice, err := s.stagePCAudio(status, &s.vars, s.frame.Script, s.frame.Word); err == nil {
		s.audioEvents = append(s.audioEvents, events...)
		s.audio = audio
		s.messageHasVoice = hasVoice
	} else {
		s.warn("Chart checkpoint audio: " + err.Error())
	}
	return true
}
