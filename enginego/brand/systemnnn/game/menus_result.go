package game

// 本文件移植 PRINTACHIEVEMENT / PRINTRESULT（成绩与结果鉴赏）：
// 目录、结果页、确认与悬停时钟。

import (
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

// prepareAchievements 建立成就目录；结果缓存。
func (s *Session) prepareAchievements() bool {
	if !s.achievementAvailable {
		return false
	}
	if s.achievementCatalog != nil {
		return s.achievementCatalog.Configured()
	}
	catalog, err := nnnruntime.NewAchievementCatalog(s.root, s.filenameEncoder)
	if err != nil {
		s.warn("PRINTACHIEVEMENT: " + err.Error())
		s.achievementAvailable = false
		return false
	}
	s.achievementMusic = modalMusic(s.readConfig("init", "printAchievement.xtx"))
	s.achievementCatalog = catalog
	if catalog.Configured() {
		return true
	}
	s.warn("PRINTACHIEVEMENT has no configured achievements")
	return false
}

// prepareResults 建立结果目录；结果缓存。
func (s *Session) prepareResults() bool {
	if !s.resultAvailable {
		return false
	}
	if s.resultCatalog != nil {
		return s.resultCatalog.Configured()
	}
	catalog, err := nnnruntime.NewResultCatalog(s.root, s.filenameEncoder)
	if err != nil {
		s.warn("PRINTRESULT: " + err.Error())
		s.resultAvailable = false
		return false
	}
	s.resultMusic = modalMusic(s.readConfig("init", "printResult.xtx"))
	s.resultCatalog = catalog
	if catalog.Configured() {
		return true
	}
	s.warn("PRINTRESULT has no usable result setup")
	return false
}

// setResultPage 生成结果页：网格行、确认对话框图、详情文本。
func (s *Session) setResultPage(request *ScriptModal) {
	if s.resultCatalog == nil || s.resultVisit == nil {
		return
	}
	visit := s.resultVisit
	perPage := int(s.resultCatalog.PerPage())
	page := nnnruntime.ReferencePage{
		Page:      int(visit.Page),
		Pages:     int(s.resultCatalog.PageCount()),
		Group:     int(visit.Hovered) + 1,
		Selection: int(visit.PendingAck) + 1,
	}
	first := int(visit.Page) * perPage
	end := min(int(s.resultCatalog.ResultCount()), first+perPage)
	plate := s.resultCatalog.PlateName(visit.Page)
	for id := first; id < end; id++ {
		row, ok := s.resultCatalog.Entry(script.Value(id), *visit)
		if !ok || (!row.Visible && id != int(visit.PendingAck)) {
			continue
		}
		flags := 0
		if row.Hoverable {
			flags = ModalRowEnabled
		}
		if id == int(visit.PendingAck) {
			flags |= ModalRowNew
		}
		if id == int(visit.Hovered) {
			flags |= ModalRowSelected
		}
		asset := plate
		if id == int(visit.PendingAck) {
			asset = s.resultCatalog.DialogName(script.Value(id))
		}
		page.Rows = append(page.Rows, nnnruntime.ReferenceRow{
			ID: id + 1, Flags: flags, Label: row.Label, Asset: asset,
		})
	}
	setModalPage(request, page)
	request.Text = nil
	if row, ok := s.resultCatalog.Entry(visit.Hovered, *visit); ok {
		switch s.resultCatalog.DescriptionType() {
		case 0:
			request.Text = row.Lines
		case 1:
			if row.ScrollingText != "" {
				request.Text = []string{row.ScrollingText}
			}
		}
	}
}

// actResult 处理结果页的返回、确认、翻页与悬停。
func (s *Session) actResult(request *ScriptModal, action ModalAction, value int) ModalResult {
	if s.resultCatalog == nil || s.resultVisit == nil {
		return ModalRejected
	}
	visit := s.resultVisit
	if action == ModalBack && visit.PendingAck == -1 {
		// 参考实现会挂起脚本音频；本移植没有 PCM 播放层，无需处理。
		s.dismissModal()
		return ModalExit
	}
	switch action {
	case ModalConfirm:
		if value <= 0 || !s.resultCatalog.Acknowledge(visit, script.Value(value-1), s.runtime) {
			return ModalRejected
		}
		s.systemSaveRequested = true
		request.Request = s.newModalRequest()
	case ModalPage:
		if !s.resultCatalog.SetPage(visit, script.Value(value)) {
			return ModalRejected
		}
	case ModalHover:
		if value < 0 || !s.resultCatalog.Hover(visit, script.Value(value-1)) {
			return ModalRejected
		}
	default:
		return ModalRejected
	}
	s.setResultPage(request)
	return ModalUpdated
}

// advanceResultModal 推进结果页的滚动与语音计时；语音到点后交给宿主播放。
func (s *Session) advanceResultModal(frames uint32) {
	if s.resultCatalog == nil || s.resultVisit == nil || s.resultVisit.Hovered < 0 {
		return
	}
	visit := s.resultVisit
	if frames > 1000 {
		frames = 1000
	}
	for frames > 0 && (visit.VoiceRemaining > 0 || visit.ScrollTicks < visit.ScrollLimit) {
		frames--
		if voice := s.resultCatalog.TickHover(visit); voice != "" {
			s.queueAudio(script.SystemEvent{
				Opcode: audioVoice, Parameters: []script.Value{0, 0}, Text: voice, HasText: true,
			})
		}
	}
}
