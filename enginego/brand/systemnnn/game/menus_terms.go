package game

// 本文件移植 PRINTTERM（词条鉴赏）：目录、正文缓存、分页与分组。

import (
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

// catalogPage 把分组/分页裁剪到目录范围，供 TERM/VOICE 共用。
func catalogPage(group, page, perPage, count int) nnnruntime.ReferencePage {
	var result nnnruntime.ReferencePage
	result.Group = group
	result.Pages = max(1, (count+perPage-1)/perPage)
	result.Page = clampInt(page, 0, result.Pages-1)
	return result
}

// prepareTerms 建立并检查 TERM 目录；结果缓存。
func (s *Session) prepareTerms() bool {
	if s.termCatalog != nil {
		return s.usableTerms
	}
	catalog, err := nnnruntime.NewTermCatalog(s.root, s.filenameEncoder)
	if err != nil {
		s.warn("PRINTTERM: " + err.Error())
		return false
	}
	s.termMusic = modalMusic(s.readOptionalSetup("printTerm.xtx"))
	s.termCatalog = catalog
	if catalog.Configured() {
		for group := 0; group < catalog.CategoryCount(); group++ {
			for _, entry := range catalog.Entries(script.Value(group), s.runtime) {
				if s.termBodyAvailable(int(entry.ID)) {
					s.usableTerms = true
					return true
				}
			}
		}
	}
	s.warn("PRINTTERM has no usable term entries")
	return false
}

// termDescription 读取词条正文；出错只 warn。
func (s *Session) termDescription(id int) []string {
	if s.termCatalog == nil {
		return nil
	}
	text, err := s.termCatalog.Text(script.Value(id))
	if err != nil {
		s.warn("PRINTTERM description: " + err.Error())
		return nil
	}
	return text
}

// termBodyAvailable 缓存"该词条是否有正文"。
func (s *Session) termBodyAvailable(id int) bool {
	if id < 0 || id >= len(s.termBodyState) {
		return false
	}
	state := &s.termBodyState[id]
	if *state == 0 {
		if len(s.termDescription(id)) == 0 {
			*state = -1
		} else {
			*state = 1
		}
	}
	return *state > 0
}

// setTermPage 生成当前 TERM 页的行数据。
func (s *Session) setTermPage(request *ScriptModal, group, page, selected int) {
	if s.termCatalog == nil {
		return
	}
	entries := s.termCatalog.Entries(script.Value(group), s.runtime)
	filtered := entries[:0]
	for _, entry := range entries {
		if s.termBodyAvailable(int(entry.ID)) {
			filtered = append(filtered, entry)
		}
	}
	perPage := int(s.termCatalog.PerPage())
	result := catalogPage(group, page, perPage, len(filtered))
	result.Selection = selected
	first := result.Page * perPage
	end := min(len(filtered), first+perPage)
	unknown := s.termCatalog.UnknownTitle(s.oneByteText)
	for i := first; i < end; i++ {
		entry := filtered[i]
		id := int(entry.ID) + 1
		flags := ModalRowEnabled
		title := entry.Title
		if entry.Unlocked {
			if entry.IsNew {
				flags |= ModalRowNew
			}
			if id == selected {
				flags |= ModalRowSelected
			}
		} else {
			// 原版显示问号标题，但仍允许打开词条说明。
			flags |= ModalRowLocked
			title = unknown
		}
		result.Rows = append(result.Rows, nnnruntime.ReferenceRow{ID: id, Flags: flags, Label: title})
	}
	setModalPage(request, result)
}

// actTerm 处理 TERM 菜单的切页、分组与选择。
func (s *Session) actTerm(request *ScriptModal, action ModalAction, value int) ModalResult {
	if action == ModalBack {
		s.dismissModal()
		return ModalExit
	}
	if action == ModalGroup && value >= 0 && s.termCatalog != nil && value < s.termCatalog.CategoryCount() {
		s.setTermPage(request, value, 0, 0)
		request.Text = nil
		s.termGroup = value
		return ModalUpdated
	}
	if action == ModalPage && value >= 0 && value < request.Pages && value != request.Page {
		s.setTermPage(request, request.Group, value, 0)
		request.Text = nil
		return ModalUpdated
	}
	if action != ModalChoose {
		return ModalRejected
	}
	found := false
	for _, row := range request.Rows {
		if row.ID == value {
			found = true
			break
		}
	}
	if !found {
		return ModalRejected
	}
	if request.Selection == value {
		return ModalUpdated
	}
	description := s.termDescription(value - 1)
	if len(description) == 0 {
		if value-1 >= 0 && value-1 < len(s.termBodyState) {
			s.termBodyState[value-1] = -1
		}
		s.setTermPage(request, request.Group, request.Page, 0)
		request.Text = nil
		return ModalUpdated
	}
	if s.runtime.SetTermRead(script.Value(value-1), true) {
		s.systemSaveRequested = true
	}
	s.setTermPage(request, request.Group, request.Page, value)
	request.Text = description
	return ModalUpdated
}
