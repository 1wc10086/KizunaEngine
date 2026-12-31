package game

// 本文件移植原生菜单（ScriptModal）基础设施：进入/挂起/恢复/关闭、
// 请求号、页面数据，以及 NAMEINPUT、KANJIINPUT、SELECTHINT/PRINTHINT、
// SELECTZUKAN、SELECTHEROIN、SELECTOBJECT、SELECTPLACE2 这些纯数据模态。
//
// 其余菜单类按主题分文件：menus_terms.go、menus_voice.go、menus_status.go、
// menus_inventory.go、menus_result.go、menus_chart.go。chart 的页面数据在
// chart_view_model.go，图表状态在 chart_state.go。

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

// ModalAction 是宿主对菜单的原生操作，数值与参考一致。
type ModalAction int

const (
	ModalBack ModalAction = iota
	ModalChoose
	ModalPage
	ModalHover
	ModalConfirm
	ModalGroup
	ModalResume
	ModalScroll
	ModalCommit
)

// ModalResult 是 ActModal 的返回码。
type ModalResult int

const (
	ModalRejected    ModalResult = -1
	ModalUpdated     ModalResult = 0
	ModalChangedMode ModalResult = 1
	ModalExit        ModalResult = 2
	ModalUnavailable ModalResult = 3
	ModalLeaveReady  ModalResult = 4
	ModalEnterStory  ModalResult = 5
)

// ModalMusic 是菜单 BGM 配置。
type ModalMusic struct {
	Number  int
	Plays   int
	Volume  int
	Fade    int
	Restart bool
}

// SuspendedModal 保存被嵌套菜单压住的外层请求。
type SuspendedModal struct {
	Request    ScriptModal
	ModeBefore script.Value
	WaitBefore Wait
	Caller     *nnnruntime.RuntimeMode
}

// newModalRequest 生成递增请求号；溢出时从 0 重来。
func (s *Session) newModalRequest() int {
	if s.nextModalRequest == int(^uint(0)>>1) {
		s.nextModalRequest = 0
	}
	s.nextModalRequest++
	return s.nextModalRequest
}

// playModalMusic 把菜单音乐作为普通音频事件交给宿主。
func (s *Session) playModalMusic(music ModalMusic) {
	if music.Number < 0 {
		return
	}
	parameters := []script.Value{script.Value(music.Number), script.Value(music.Plays),
		script.Value(music.Volume), script.Value(music.Fade)}
	if music.Restart {
		parameters = append(parameters, 0)
	} else {
		parameters = append(parameters, -1)
	}
	s.queueAudio(script.SystemEvent{Opcode: audioMusic, Parameters: parameters})
}

// enterModal 建立/嵌套一个菜单请求。
func (s *Session) enterModal(request ScriptModal, music ModalMusic, caller *nnnruntime.RuntimeMode) {
	if caller == nil {
		s.location()
	}
	if s.frame.Wait == WaitModal && s.frame.HasModal {
		s.suspendedModal = &SuspendedModal{
			Request:    s.frame.Modal,
			ModeBefore: s.modeBeforeModal,
			WaitBefore: s.waitBeforeModal,
			Caller:     s.modalCaller,
		}
		request.ReturnMode = s.suspendedModal.Request.Mode
		request.HasReturnMode = true
	}
	s.modeBeforeModal = s.runtime.Mode()
	s.waitBeforeModal = s.frame.Wait
	s.modalCaller = caller
	if request.Mode != nnnruntime.ModeSelectChart {
		s.runtime.SetSkipActive(false)
	}
	s.ClearSkipFlags()
	s.playModalMusic(music)
	request.Request = s.newModalRequest()
	s.setMode(request.Mode)
	s.frame.Modal = request
	s.frame.HasModal = true
	s.frame.Wait = WaitModal
}

// canNestModal 只允许在 chart/heroine/object 选择器内部再开子菜单。
func (s *Session) canNestModal(mode, caller nnnruntime.RuntimeMode) bool {
	if s.suspendedModal != nil || !s.frame.HasModal || caller != s.frame.Modal.Mode || mode == caller {
		return false
	}
	if caller == nnnruntime.ModeSelectChart {
		return s.chartVisit != nil && s.chartVisit.Pending < 0 && s.chartVisit.Staged < 0
	}
	return caller == nnnruntime.ModeSelectHeroin || caller == nnnruntime.ModeSelectObject
}

// setModalPage 把 runtime 参考页转换成宿主菜单行。
func setModalPage(request *ScriptModal, page nnnruntime.ReferencePage) {
	rows := make([]ScriptModalRow, 0, len(page.Rows))
	for _, row := range page.Rows {
		rows = append(rows, ScriptModalRow{
			ID: row.ID, Flags: row.Flags, Label: row.Label, Asset: row.Asset, Detail: row.Detail,
		})
	}
	request.Page = page.Page
	request.Pages = page.Pages
	request.Group = page.Group
	request.Selection = page.Selection
	request.Rows = rows
}

// beginModal 打开一个菜单；返回是否真的进入新请求。
func (s *Session) beginModal(mode nnnruntime.RuntimeMode, args []script.Value, backMode *nnnruntime.RuntimeMode, fromTitle bool) bool {
	nested := s.frame.Wait == WaitModal
	if nested && (fromTitle || backMode == nil || !s.canNestModal(mode, *backMode)) {
		return false
	}
	// 标题画面的图表基于预览故事；失败时不能留下半初始化的故事。
	if fromTitle && mode == nnnruntime.ModeSelectChart && !s.seedChartTitleStory() {
		return false
	}
	previous := 0
	if nested {
		previous = s.frame.Modal.Request
	}
	// 没有调用者模式（标题/鉴赏）时菜单使用自己的固定返回模式。
	fixedReturn := backMode == nil || fromTitle
	// VM 参数切片只在回调期间有效；模态会跨帧存活，必须复制。
	arguments := append([]script.Value(nil), args...)
	request := ScriptModal{Mode: mode, Arguments: arguments}
	if backMode != nil {
		request.ReturnMode = *backMode
		request.HasReturnMode = true
	}
	switch mode {
	case nnnruntime.ModeNameInput:
		if !s.nameInputAvailable {
			break
		}
		fallback := s.runtime.InitialNames()
		if s.nameInput.GameDefault {
			fallback = s.runtime.GameDefaultNames()
		}
		start := fallback
		if !s.nameInput.GameDefault {
			text := s.runtime.RuntimeText()
			start = [2]string{text.Surname, text.GivenName}
		}
		for i := range start {
			if s.nameInput.Fixed[i] {
				start[i] = s.nameInput.FixedText[i]
			}
			if s.nameInput.Editable[i] {
				start[i] = nnnruntime.BoundText(start[i], s.nameInput.Limits[i])
			}
		}
		request.Text = []string{start[0], start[1], fallback[0], fallback[1]}
		request.ByteLimits = []int{s.nameInput.Limits[0], s.nameInput.Limits[1]}
		s.enterModal(request, s.nameInput.Music, backMode)

	case nnnruntime.ModeKanjiInput:
		if !s.kanjiInputAvailable {
			break
		}
		target := script.Value(0)
		if len(args) > 1 {
			target = args[1]
		}
		if target < 0 || int(target) >= len(s.kanjiInput.Limits) {
			s.warn("Invalid KANJIINPUT target type " + itoa(int(target)))
			return false
		}
		limit := s.kanjiInput.Limits[target]
		request.Text = []string{""}
		request.ByteLimits = []int{limit}
		if limit == 0 {
			s.warn("KANJIINPUT has no usable text capacity")
			return false
		}
		s.enterModal(request, s.kanjiInput.Music, backMode)

	case nnnruntime.ModeSelectHint:
		if !s.selectHintAvailable {
			break
		}
		if page, ok := s.selectHintPage(); ok {
			setModalPage(&request, page)
			s.enterModal(request, s.hintMusic(true), backMode)
		} else {
			s.warn("SELECTHINT has no available hint groups")
		}

	case nnnruntime.ModePrintHint:
		if !s.printHintAvailable {
			break
		}
		if page, ok := s.firstHintPage(s.hintGroup); ok {
			setModalPage(&request, page)
			s.enterModal(request, s.hintMusic(false), backMode)
		} else {
			s.warn("PRINTHINT group has no usable pictures: " + itoa(s.hintGroup))
		}

	case nnnruntime.ModeSelectZukan:
		if !s.zukanAvailable {
			break
		}
		s.zukan.Clear(s.referenceWrite())
		setModalPage(&request, s.zukan.Grid(s.referenceRead(), 0))
		s.enterModal(request, s.zukanMusicValue(), backMode)

	case nnnruntime.ModeSelectHeroin:
		if s.setupHeroine(&request, s.lastHeroine) {
			s.enterModal(request, modalMusic(s.heroineConfig), backMode)
		}

	case nnnruntime.ModeSelectObject:
		if len(args) > 0 {
			s.SetVarData(s.objectType, args[0])
		}
		if s.setupObjects(&request) {
			s.SetVarData(s.objectHover, 0)
			s.enterModal(request, modalMusic(s.objectConfig), backMode)
		}

	case nnnruntime.ModeSelectPlace2:
		if backMode != nil && !fromTitle && s.selectPlace2.Available && s.checkPlace(mode, &s.selectPlace2) {
			s.enterModal(request, s.selectPlace2.Music, backMode)
		}

	case nnnruntime.ModePrintTerm:
		if s.termAvailable && s.prepareTerms() {
			s.setTermPage(&request, s.termGroup, 0, 0)
			s.enterModal(request, s.termMusic, backMode)
		}

	case nnnruntime.ModeListenVoice:
		if s.voiceAvailable && s.prepareVoices() {
			if fixedReturn {
				request.ReturnMode = nnnruntime.ModeOmake
				request.HasReturnMode = true
			}
			s.setVoicePage(&request, 0, 0)
			s.enterModal(request, s.voiceMusic, backMode)
		}

	case nnnruntime.ModePrintAchievement:
		if s.prepareAchievements() {
			if fixedReturn {
				request.ReturnMode = nnnruntime.ModeOmake
				request.HasReturnMode = true
			}
			for _, entry := range s.achievementCatalog.Entries(s.runtime) {
				flags := 0
				if entry.Completed {
					flags = ModalRowSelected
				}
				request.Rows = append(request.Rows, ScriptModalRow{
					ID: int(entry.ID) + 1, Flags: flags, Detail: itoa(int(entry.Percent)),
				})
			}
			s.enterModal(request, s.achievementMusic, backMode)
		}

	case nnnruntime.ModeMyPrintResult:
		if s.prepareResults() {
			if fixedReturn {
				request.ReturnMode = s.resultCatalog.NextMode()
				request.HasReturnMode = true
			}
			visit := s.resultCatalog.Begin(s.runtime)
			s.resultVisit = &visit
			s.setResultPage(&request)
			s.enterModal(request, s.resultMusic, backMode)
		}

	case nnnruntime.ModePrintItem:
		if s.prepareItems() {
			s.setInventoryPage(&request, 0, 0, 0)
			s.enterModal(request, s.itemMusic, backMode)
		}

	case nnnruntime.ModeShop:
		if s.prepareShop() {
			visit := s.shopCatalog.Begin(s.modalVariables(nil))
			s.shopVisit = &visit
			s.setInventoryPage(&request, 0, 0, 0)
			s.enterModal(request, s.shopMusic, backMode)
		}

	case nnnruntime.ModePrintStatus, nnnruntime.ModePrintParty:
		index := statusIndex(mode)
		if s.prepareStatus(index) {
			visit := s.statusCatalogs[index].Begin(s.modalVariables(nil))
			s.statusVisit = &visit
			s.setStatusPage(&request)
			s.enterModal(request, s.statusMusic[index], backMode)
		}

	case nnnruntime.ModeSelectChart:
		if s.prepareChartView(&request, backMode != nil) {
			s.enterModal(request, s.chartMusic, backMode)
		} else if fromTitle {
			s.chartTitleStory = nil
		}

	default:
		switch mode {
		case nnnruntime.ModePrintCalendar:
			s.warn("PRINTCALENDAR has no default class in upstream SystemNNN")
		case nnnruntime.ModeCardSystem:
			s.warn("CARDSYSTEM upstream class has no completion or cancel action")
		}
	}
	return s.frame.Wait == WaitModal && s.frame.HasModal && s.frame.Modal.Request != previous
}

// dismissModal 关闭当前菜单并恢复调用者状态。
func (s *Session) dismissModal() {
	if !s.frame.HasModal {
		return
	}
	// 与参考一致：离开菜单时丢弃一次性的浏览状态。
	switch s.frame.Modal.Mode {
	case nnnruntime.ModeMyPrintResult:
		s.resultVisit = nil
	case nnnruntime.ModeShop:
		s.shopVisit = nil
	case nnnruntime.ModePrintStatus, nnnruntime.ModePrintParty:
		s.statusVisit = nil
	case nnnruntime.ModeSelectChart:
		if s.chartVisit != nil {
			s.chartScroll = int(s.chartVisit.Visit.ScrollY)
			s.chartVisit = nil
			s.chartTitleStory = nil
		}
	}
	if s.suspendedModal != nil {
		parent := *s.suspendedModal
		s.suspendedModal = nil
		s.modeBeforeModal = parent.ModeBefore
		s.waitBeforeModal = parent.WaitBefore
		s.modalCaller = parent.Caller
		s.frame.Modal = parent.Request
		s.frame.HasModal = true
		s.setMode(parent.Request.Mode)
		if parent.Request.Mode == nnnruntime.ModeSelectChart {
			s.playModalMusic(s.chartMusic)
		} else if parent.Request.Mode == nnnruntime.ModeSelectHeroin {
			s.playModalMusic(modalMusic(s.heroineConfig))
		} else if parent.Request.Mode == nnnruntime.ModeSelectObject {
			s.playModalMusic(modalMusic(s.objectConfig))
		}
		return
	}
	target := s.frame.Modal.ReturnMode
	mode := s.modeBeforeModal
	if s.modalCaller == nil && s.frame.Modal.HasReturnMode {
		mode = script.Value(target)
	}
	s.runtime.SetModeValue(mode)
	s.frame.Modal = ScriptModal{}
	s.frame.HasModal = false
	s.frame.Wait = s.waitBeforeModal
}

// resetMenuVisits 丢弃一次性的菜单浏览状态（读档/恢复时调用）。
func (s *Session) resetMenuVisits() {
	s.resultVisit = nil
	s.shopVisit = nil
	s.statusVisit = nil
	s.attachedStatus = [2]*nnnruntime.StatusVisit{}
}

// resumeStoryAfterModal 在外部地点选择确认后回到脚本。
func (s *Session) resumeStoryAfterModal() {
	s.suspendedModal = nil
	s.modalCaller = nil
	if s.frame.HasModal {
		s.frame.Modal.HasReturnMode = false
	}
	s.frame.HasSelection = false
	s.frame.Selection = script.ScriptSelection{}
	s.frame.ChoiceLimitMS = 0
	s.frame.ChoiceRemainingMS = 0
	s.choiceAppearRemaining = 0
	s.frame.ChoiceTimedOut = false
	s.modeBeforeModal = script.Value(nnnruntime.ModeNothing)
	s.waitBeforeModal = WaitRunning
	s.dismissModal()
}

// abortModal 取消一个菜单请求；返回外部调用者模式，或 0 表示恢复脚本。
func (s *Session) abortModal(request int, reason string, elapsed uint32) int {
	if s.frame.Wait != WaitModal || !s.frame.HasModal || s.frame.Modal.Request != request {
		return -1
	}
	mode := s.frame.Modal.Mode
	if len(reason) > 256 {
		reason = reason[:256]
	}
	s.warn("Optional mode " + itoa(int(mode)) + " aborted: " + reason)
	if mode == nnnruntime.ModeNameInput {
		s.SetVarData(s.nameInput.Status, 0)
		s.SetVarData(s.nameInput.Time, script.Value(min(elapsed, 9999)))
	} else if mode == nnnruntime.ModeSelectZukan && s.zukan != nil {
		s.zukan.Clear(s.referenceWrite())
	}
	caller := s.modalCaller
	if caller == nil && s.frame.HasModal {
		s.frame.Modal.HasReturnMode = false
	}
	titleChart := s.chartTitleStory != nil
	s.dismissModal()
	if !titleChart {
		s.publishPreviewStory(s.modalCaller != nil)
	}
	if caller != nil {
		return int(*caller)
	}
	return 0
}

// CompleteModal 提交 NAMEINPUT/KANJIINPUT 的编辑结果。
func (s *Session) CompleteModal(request int, accepted bool, elapsed uint32, values []string) bool {
	if s.frame.Wait != WaitModal || !s.frame.HasModal || s.frame.Modal.Request != request {
		return false
	}
	switch s.frame.Modal.Mode {
	case nnnruntime.ModeNameInput:
		if !s.commitNameInput(&s.frame.Modal, accepted, elapsed, values) {
			return false
		}
	case nnnruntime.ModeKanjiInput:
		if !accepted || !s.commitKanjiInput(&s.frame.Modal, values) {
			return false
		}
	default:
		return false
	}
	s.dismissModal()
	return true
}

// commitNameInput 校验并写回姓名。
func (s *Session) commitNameInput(request *ScriptModal, accepted bool, elapsed uint32, values []string) bool {
	if !accepted && !s.nameInput.Cancel {
		return false
	}
	if accepted {
		if len(values) != 2 {
			return false
		}
		var result [2]string
		for i := range result {
			if !s.nameInput.Editable[i] {
				if i < len(request.Text) {
					result[i] = request.Text[i]
				}
			} else if values[i] == "" {
				if !s.nameInput.AllowEmpty {
					return false
				}
				if i+2 < len(request.Text) {
					result[i] = request.Text[i+2]
				}
			} else {
				limit := 0
				if i < len(request.ByteLimits) {
					limit = request.ByteLimits[i]
				}
				if len(values[i]) > limit ||
					(values[i] != request.Text[i] && !validEditedText(values[i], s.oneByteText, false)) {
					return false
				}
				result[i] = values[i]
			}
		}
		if !s.runtime.SetSystemName(&result[0], &result[1]) {
			return false
		}
		s.surname, s.givenName = result[0], result[1]
		s.systemSaveRequested = true
	}
	status := script.Value(0)
	if accepted {
		status = 1
	}
	s.SetVarData(s.nameInput.Status, status)
	s.SetVarData(s.nameInput.Time, script.Value(min(elapsed, 9999)))
	return true
}

// commitKanjiInput 写回替换表/系统替换/姓名。
func (s *Session) commitKanjiInput(request *ScriptModal, values []string) bool {
	if len(values) != 1 || values[0] == "" || len(request.ByteLimits) == 0 ||
		len(values[0]) > request.ByteLimits[0] || !validEditedText(values[0], s.oneByteText, true) {
		return false
	}
	target := script.Value(0)
	if len(request.Arguments) > 0 {
		target = request.Arguments[0]
	}
	kind := script.Value(0)
	if len(request.Arguments) > 1 {
		kind = request.Arguments[1]
	}
	text := values[0]
	if kind < 2 && (target < 0 || int(target) >= nnnruntime.RuntimeReplacementCount) {
		s.warn("Invalid KANJIINPUT replacement index " + itoa(int(target)))
		return true
	}
	switch kind {
	case 0:
		index := int(target)
		if index < len(s.replacements) {
			s.replacements[index] = text
		} else {
			next := append([]string(nil), s.replacements...)
			for i := len(next); i < index; i++ {
				next = append(next, s.localReplacement(i))
			}
			next = append(next, text)
			s.replacements = next
		}
	case 1:
		if !s.runtime.SetSystemReplacement(int(target), text) {
			return false
		}
	default:
		name := text
		if kind == 2 {
			if !s.runtime.SetSystemName(&name, nil) {
				return false
			}
			s.surname = name
		} else {
			if !s.runtime.SetSystemName(nil, &name) {
				return false
			}
			s.givenName = name
		}
	}
	if kind != 0 {
		s.systemSaveRequested = true
	}
	return true
}

// ActModal 执行一个菜单原生操作。
func (s *Session) ActModal(request, action, value int) int {
	return int(s.actModal(request, ModalAction(action), value))
}

func (s *Session) actModal(id int, action ModalAction, value int) ModalResult {
	if s.frame.Wait != WaitModal || !s.frame.HasModal || s.frame.Modal.Request != id {
		return ModalRejected
	}
	request := &s.frame.Modal
	switch request.Mode {
	case nnnruntime.ModeSelectHeroin:
		return s.actHeroine(request, action, value)
	case nnnruntime.ModeSelectObject:
		return s.actObject(request, action, value)
	case nnnruntime.ModeSelectPlace2:
		if action != ModalChoose || s.modalCaller == nil || !s.canChoosePlace(&s.selectPlace2, uint32(value)) ||
			!s.discardModalSelection() {
			return ModalRejected
		}
		s.commitPlace(&s.selectPlace2, script.Value(value))
		s.resumeStoryAfterModal()
		return ModalEnterStory
	case nnnruntime.ModeSelectHint:
		if action == ModalBack {
			s.dismissModal()
			return ModalExit
		}
		if action == ModalChoose {
			for _, row := range request.Rows {
				if row.ID != value {
					continue
				}
				if page, ok := s.firstHintPage(value); ok {
					s.changeHintMode(nnnruntime.ModePrintHint, page, s.hintMusic(false))
					s.hintGroup = value
					return ModalChangedMode
				}
				if parent, ok := s.selectHintPage(); ok {
					setModalPage(request, parent)
					return ModalUpdated
				}
				s.dismissModal()
				return ModalExit
			}
		}
	case nnnruntime.ModePrintHint:
		if action == ModalBack {
			if page, ok := s.selectHintPage(); ok {
				s.changeHintMode(nnnruntime.ModeSelectHint, page, s.hintMusic(true))
				return ModalChangedMode
			}
			s.dismissModal()
			return ModalExit
		}
		if action == ModalPage && value >= 0 && value < request.Pages && value != request.Page {
			setModalPage(request, s.hints.Pictures(s.referenceRead(), s.hintGroup, value))
			return ModalUpdated
		}
	case nnnruntime.ModeSelectZukan:
		if request.Selection != 0 {
			if action != ModalBack && action != ModalConfirm {
				break
			}
			s.zukan.Clear(s.referenceWrite())
			setModalPage(request, s.zukan.Grid(s.referenceRead(), 0))
			request.Request = s.newModalRequest()
			return ModalUpdated
		}
		if action == ModalBack {
			s.dismissModal()
			return ModalExit
		}
		if action == ModalChoose && s.zukan.Choose(s.referenceRead(), s.referenceWrite(), value) {
			setModalPage(request, s.zukan.Grid(s.referenceRead(), value))
			request.Request = s.newModalRequest()
			return ModalUpdated
		}
	case nnnruntime.ModePrintAchievement:
		if action == ModalBack {
			s.dismissModal()
			return ModalExit
		}
	case nnnruntime.ModePrintTerm:
		return s.actTerm(request, action, value)
	case nnnruntime.ModeListenVoice:
		return s.actVoice(request, action, value)
	case nnnruntime.ModeMyPrintResult:
		return s.actResult(request, action, value)
	case nnnruntime.ModePrintItem, nnnruntime.ModeShop:
		return s.actInventory(request, action, value)
	case nnnruntime.ModePrintStatus, nnnruntime.ModePrintParty:
		return s.actStatus(request, action, value)
	case nnnruntime.ModeSelectChart:
		return s.actChart(request, action, value)
	}
	return ModalRejected
}

// PrepareModal 以宿主方式打开一个菜单模式；语义同脚本命令触发的菜单。
func (s *Session) PrepareModal(mode nnnruntime.RuntimeMode, args []script.Value,
	backMode *nnnruntime.RuntimeMode, fromTitle bool) bool {
	return s.beginModal(mode, args, backMode, fromTitle)
}

// AdvanceModal 推进菜单动画：状态页显现与结果页滚动/语音计时。
func (s *Session) AdvanceModal(request int, frames uint32) {
	if s.frame.Wait != WaitModal || !s.frame.HasModal || s.frame.Modal.Request != request {
		return
	}
	switch s.frame.Modal.Mode {
	case nnnruntime.ModePrintStatus:
		s.advanceStatusModal(frames)
	case nnnruntime.ModeMyPrintResult:
		s.advanceResultModal(frames)
	}
}

// referenceRead/Write 是 hint/zukan 的变量访问器。
func (s *Session) referenceRead() nnnruntime.ReferenceRead {
	return func(name string) script.Value { return s.GetVarData(s.variableID(name)) }
}

func (s *Session) referenceWrite() nnnruntime.ReferenceWrite {
	return func(name string, value script.Value) { s.SetVarData(s.variableID(name), value) }
}

// hintMusic 返回选择/打印 hint 的菜单音乐。
func (s *Session) hintMusic(selectMode bool) ModalMusic {
	if selectMode {
		return modalMusic(s.readOptionalSetup("selectHint.xtx"))
	}
	return modalMusic(s.readOptionalSetup("printHint.xtx"))
}

// zukanMusicValue 读取图鉴菜单音乐。
func (s *Session) zukanMusicValue() ModalMusic {
	return modalMusic(s.readOptionalSetup("selectZukan.xtx"))
}

// firstHintPage 找到某组第一页含可用图片的 hint 页。
func (s *Session) firstHintPage(group int) (nnnruntime.ReferencePage, bool) {
	if s.hints == nil {
		return nnnruntime.ReferencePage{}, false
	}
	read := s.referenceRead()
	first := s.hints.Pictures(read, group, 0)
	hasPicture := func(page nnnruntime.ReferencePage) bool {
		for _, row := range page.Rows {
			if s.hintPicturePresent(row.Asset) {
				return true
			}
		}
		return false
	}
	if hasPicture(first) {
		return first, true
	}
	for page := 1; page < first.Pages; page++ {
		candidate := s.hints.Pictures(read, group, page)
		if hasPicture(candidate) {
			return candidate, true
		}
	}
	return nnnruntime.ReferencePage{}, false
}

// selectHintPage 列出所有"有可用图片"的 hint 组。
func (s *Session) selectHintPage() (nnnruntime.ReferencePage, bool) {
	if !s.selectHintAvailable || !s.printHintAvailable || s.hints == nil {
		return nnnruntime.ReferencePage{}, false
	}
	page := s.hints.Groups(s.referenceRead())
	rows := page.Rows[:0]
	for _, row := range page.Rows {
		if _, ok := s.firstHintPage(row.ID); ok {
			rows = append(rows, row)
		}
	}
	page.Rows = rows
	if len(page.Rows) == 0 {
		return nnnruntime.ReferencePage{}, false
	}
	return page, true
}

// hintPicturePresent 带缓存地判断 hint 图片是否存在。
func (s *Session) hintPicturePresent(name string) bool {
	key := resource.NormalizeCP932Path(name)
	if key == "" {
		return false
	}
	if !strings.Contains(key, "/") {
		key = "sys/" + key
	}
	if value, ok := s.hintPicturePresence[key]; ok {
		return value
	}
	if len(s.hintPicturePresence) >= 4096 {
		return false
	}
	exists := s.assets.HasImage(key)
	s.hintPicturePresence[key] = exists
	return exists
}

func containsRune(text string, value byte) bool {
	for i := 0; i < len(text); i++ {
		if text[i] == value {
			return true
		}
	}
	return false
}

// changeHintMode 在 SELECTHINT/PRINTHINT 之间切换。
func (s *Session) changeHintMode(mode nnnruntime.RuntimeMode, page nnnruntime.ReferencePage, music ModalMusic) {
	request := &s.frame.Modal
	setModalPage(request, page)
	request.Request = s.newModalRequest()
	request.Mode = mode
	s.setMode(mode)
	s.playModalMusic(music)
}

// heroineSlots 返回可选女主角数。
func (s *Session) heroineSlots() int {
	return clampInt(configInt(s.heroineConfig, "heroinPrintMax", 4), 1, HeroineLimit)
}

// setupHeroine 填充 SELECTHEROIN 行。
func (s *Session) setupHeroine(request *ScriptModal, preferred int) bool {
	if s.heroineConfig == "" || s.heroineResult >= script.Word(VariableCount) {
		s.warn("SELECTHEROIN has no usable setup or return variable")
		return false
	}
	count := s.heroineSlots()
	nextVar := s.variableID(configText(s.heroineConfig, "nextButtonVarName", ""))
	if configInt(s.heroineConfig, "nextButtonFlag", 0) != 0 && s.GetVarData(nextVar) != 0 {
		request.Group |= 1
	}
	for id := 0; id < count; id++ {
		suffix := strconv.Itoa(id + 1)
		variable := s.variableID(configText(s.heroineConfig, "heroinVarName"+suffix, ""))
		face := s.GetVarData(variable)
		if face <= 0 {
			continue
		}
		index := uint64(face-1)*uint64(count) + uint64(id)
		if index >= uint64(len(s.heroinePictures)) {
			continue
		}
		asset := s.heroinePictures[index]
		if asset == "" {
			continue
		}
		if !containsRune(asset, '/') {
			asset = "ta/" + asset
		}
		if !s.assets.HasImage(asset) {
			continue
		}
		if id == preferred {
			request.Page = len(request.Rows)
		}
		request.Rows = append(request.Rows, ScriptModalRow{
			ID: id + 1, Flags: ModalRowEnabled,
			Label: configText(s.heroineConfig, "heroinName"+suffix, ""), Asset: asset,
		})
	}
	if len(request.Rows) != 0 && configInt(s.heroineConfig, "okButtonFlag", 1) != 0 {
		request.Group |= 2
	}
	if request.Group == 0 {
		s.warn("SELECTHEROIN has no available selection or Next action")
		return false
	}
	if len(request.Rows) != 0 {
		if request.Page < 0 || request.Page >= len(request.Rows) {
			request.Page = 0
		}
		request.Pages = len(request.Rows)
		selected := &request.Rows[request.Page]
		request.Selection = selected.ID
		selected.Flags |= ModalRowSelected
	}
	return true
}

// actHeroine 处理 SELECTHEROIN 的翻页与确认。
func (s *Session) actHeroine(request *ScriptModal, action ModalAction, value int) ModalResult {
	if action == ModalResume {
		return s.resumeSelection(request)
	}
	if action == ModalPage && value >= 0 && value < len(request.Rows) &&
		len(request.Rows) >= configInt(s.heroineConfig, "minTurnNumber", 1) {
		if request.Page >= 0 && request.Page < len(request.Rows) {
			request.Rows[request.Page].Flags &^= ModalRowSelected
		}
		request.Page = value
		row := &request.Rows[value]
		request.Selection = row.ID
		row.Flags |= ModalRowSelected
		s.lastHeroine = row.ID - 1
		return ModalUpdated
	}
	if action != ModalConfirm {
		return ModalRejected
	}
	if value == 0 {
		if request.Group&1 == 0 {
			return ModalRejected
		}
	} else if request.Group&2 == 0 || value != request.Selection {
		return ModalRejected
	}
	result := script.Value(value)
	if value == 0 {
		result = 1
	}
	s.SetVarData(s.heroineResult, result)
	s.dismissModal()
	return ModalExit
}

// resumeSelection 在变量变化后重建选择器。
func (s *Session) resumeSelection(request *ScriptModal) ModalResult {
	rebuilt := ScriptModal{Mode: request.Mode, ReturnMode: request.ReturnMode, HasReturnMode: request.HasReturnMode,
		Arguments: request.Arguments}
	if request.Mode == nnnruntime.ModeSelectObject {
		s.SetVarData(s.objectHover, 0)
	}
	ok := false
	if request.Mode == nnnruntime.ModeSelectObject {
		ok = s.setupObjects(&rebuilt)
	} else {
		ok = s.setupHeroine(&rebuilt, s.lastHeroine)
	}
	if !ok {
		s.dismissModal()
		return ModalExit
	}
	rebuilt.Request = s.newModalRequest()
	*request = rebuilt
	return ModalUpdated
}

// objectTypes 返回可用的物件类型数。
func (s *Session) objectTypes() int {
	return clampInt(configInt(s.objectConfig, "selectObjectMax", 256), 0, ObjectLimit)
}

// objectSetup 读取某类型的物件配置。
func (s *Session) objectSetup(kind int) string {
	return s.readOptionalSetup("selectObjectType" + strconv.Itoa(kind) + ".xtx")
}

// setupObjects 填充 SELECTOBJECT 行。
func (s *Session) setupObjects(request *ScriptModal) bool {
	if s.objectConfig == "" || s.objectResult >= script.Word(VariableCount) {
		s.warn("SELECTOBJECT has no usable setup or result variable")
		return false
	}
	kind := s.GetVarData(s.objectType)
	if kind < 1 || int(kind) > s.objectTypes() {
		s.warn("SELECTOBJECT has an invalid type: " + itoa(int(kind)))
		return false
	}
	request.Group = int(kind)
	config := s.objectSetup(int(kind))
	count := clampInt(configInt(config, "objectNumber", 0), 0, ObjectLimit)
	additions := clampInt(configInt(config, "addObjectNumber", 0), 0, ObjectLimit)
	attachedOnly := configInt(config, "addOnlyFlag", 0) != 0
	owner := make([]int, additions+1)
	attached := make([]int, count+1)
	visible := make([]bool, count+1)
	for add := 1; add <= additions; add++ {
		variable := s.variableID(configText(config, "addVarName"+strconv.Itoa(add), ""))
		place := s.GetVarData(variable)
		if place > 0 && int(place) <= count {
			owner[add] = int(place)
			attached[place] = add
		}
	}
	picture := ""
	for id := 1; id <= count; id++ {
		key := strconv.Itoa(id)
		appear := s.variableID(configText(config, "objectAppearVarName"+key, ""))
		selectable := s.variableID(configText(config, "objectSelectOkVarName"+key, ""))
		picture = configText(config, "object"+key+"FileName", picture)
		visible[id] = appear >= script.Word(VariableCount) || s.GetVarData(appear) != 0
		if !visible[id] {
			continue
		}
		ok := (selectable >= script.Word(VariableCount) || s.GetVarData(selectable) != 0) &&
			(!attachedOnly || attached[id] != 0)
		flags := 0
		if ok {
			flags = ModalRowEnabled
		}
		request.Rows = append(request.Rows, ScriptModalRow{
			ID: id, Flags: flags, Label: configText(config, "object"+key+"Name", ""),
			Asset: picture, Detail: itoa(attached[id]),
		})
	}
	picture = ""
	for add := 1; add <= additions; add++ {
		key := strconv.Itoa(add)
		picture = configText(config, "add"+key+"FileName", picture)
		place := owner[add]
		if place == 0 {
			continue
		}
		ok := visible[place] && attached[place] == add
		flags := 0
		if ok {
			flags = ModalRowEnabled
		}
		request.Rows = append(request.Rows, ScriptModalRow{
			ID: -add, Flags: flags, Label: configText(config, "add"+key+"Name", ""),
			Asset: picture, Detail: itoa(place),
		})
	}
	any := false
	for _, row := range request.Rows {
		if row.Flags&ModalRowEnabled != 0 {
			any = true
			break
		}
	}
	if !any {
		s.warn("SELECTOBJECT has no available selection for type " + itoa(int(kind)))
		return false
	}
	return true
}

// objectHoverValid 校验悬停行。
func (s *Session) objectHoverValid(request *ScriptModal, value int) bool {
	if value == 0 {
		return true
	}
	if value < 0 {
		return false
	}
	for _, row := range request.Rows {
		if row.ID == value {
			return row.Flags&ModalRowEnabled != 0 || configInt(s.objectConfig, "autoPicCannotOk", 0) != 0
		}
	}
	return false
}

// actObject 处理 SELECTOBJECT 的悬停与选择。
func (s *Session) actObject(request *ScriptModal, action ModalAction, value int) ModalResult {
	if action == ModalResume {
		return s.resumeSelection(request)
	}
	if action == ModalHover {
		if !s.objectHoverValid(request, value) {
			return ModalRejected
		}
		s.SetVarData(s.objectHover, script.Value(value))
		request.Selection = value
		return ModalUpdated
	}
	var found *ScriptModalRow
	for i := range request.Rows {
		if request.Rows[i].ID == value {
			found = &request.Rows[i]
			break
		}
	}
	if action != ModalChoose || found == nil || found.Flags&ModalRowEnabled == 0 {
		return ModalRejected
	}
	result := script.Value(value)
	detail := script.Value(number(found.Detail, 0))
	if value > 0 {
		s.SetVarData(s.objectResult, result)
		s.SetVarData(s.objectAddResult, detail)
	} else {
		s.SetVarData(s.objectResult, detail)
		s.SetVarData(s.objectAddResult, script.Value(-value))
	}
	s.dismissModal()
	return ModalExit
}

// discardModalSelection 丢弃挂起的 SELECT，或报告本来就没有。
func (s *Session) discardModalSelection() bool {
	if s.vm == nil {
		return true
	}
	active := s.vm.GetVM(s.vm.ActiveMode())
	if active == nil || active.PendingSelection() == nil {
		return true
	}
	return s.vm.DiscardPendingSelection()
}

// modalSavable 报告当前菜单能否写进存档。
func (s *Session) modalSavable() bool {
	if s.hasUIMode || s.replayActive() {
		// 参考的 modal_savable 只服务主剧情；装饰预览与回放不写存档。
		return false
	}
	if s.externalPlace() {
		return true
	}
	if s.frame.Wait != WaitModal || !s.frame.HasModal || s.modalCaller != nil || s.frame.Modal.HasReturnMode ||
		s.waitBeforeModal != WaitRunning {
		return false
	}
	switch s.frame.Modal.Mode {
	case nnnruntime.ModeSelectHeroin, nnnruntime.ModeSelectObject:
		return true
	case nnnruntime.ModeSelectChart:
		return s.chartRun != nil && s.chartVisit != nil &&
			s.chartVisit.Pending < 0 && s.chartVisit.Staged < 0
	}
	return false
}
