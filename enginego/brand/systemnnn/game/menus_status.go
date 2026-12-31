package game

// 本文件移植 PRINTSTATUS / PRINTPARTY 菜单与状态 overlay：
// 菜单变量读写、状态页、队伍页、自由打印叠加层，以及进度写入。

import (
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/script"

	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
)

// modalVariables 把原始字节变量名解析成带当前值的读取器；story 非空时
// 非系统变量优先取预览剧情里的副本。
func (s *Session) modalVariables(story *nnnruntime.PreviewStoryState) nnnruntime.InventoryReadVariable {
	return func(name string) (nnnruntime.InventoryVariable, bool) {
		id := s.variableID(name)
		if id >= script.Word(VariableCount) {
			return nnnruntime.InventoryVariable{}, false
		}
		value := s.GetVarData(id)
		if story != nil && !s.systemVariable(id) {
			value = story.Vars[id]
		}
		return nnnruntime.InventoryVariable{ID: id, Value: value}, true
	}
}

// commitModalWrites 先校验全部写入（系统段比较交换），再统一提交；
// 任何一项过期都整体失败，不留下半更新的变量。
func (s *Session) commitModalWrites(writes []nnnruntime.InventoryVariableWrite) bool {
	var system []nnnruntime.SystemVariableWrite
	for _, write := range writes {
		if write.ID >= script.Word(VariableCount) {
			return false
		}
		if s.systemVariable(write.ID) {
			system = append(system, nnnruntime.SystemVariableWrite{
				Index: int(write.ID) - FirstSystemVariable, Expected: write.Expected, Value: write.Value,
			})
		} else if s.vars[write.ID] != write.Expected {
			return false
		}
	}
	if len(system) != 0 && !s.runtime.CompareExchangeSystemVariables(system) {
		return false
	}
	for _, write := range writes {
		if s.systemVariable(write.ID) {
			s.updateVariableLayers(write.ID, write.Value)
		} else {
			s.SetVarData(write.ID, write.Value)
		}
	}
	if len(system) != 0 {
		s.systemSaveRequested = true
	}
	return true
}

// statusIndex 把模式映射到状态目录下标（0 状态、1 队伍）。
func statusIndex(mode nnnruntime.RuntimeMode) int {
	if mode == nnnruntime.ModePrintParty {
		return 1
	}
	return 0
}

// prepareStatus 建立状态/队伍目录；结果缓存。
func (s *Session) prepareStatus(index int) bool {
	if index < 0 || index >= len(s.statusAvailable) || !s.statusAvailable[index] {
		return false
	}
	if catalog := s.statusCatalogs[index]; catalog != nil {
		return catalog.Configured()
	}
	party := index != 0
	name := "printStatus.xtx"
	if party {
		name = "printParty.xtx"
	}
	setup := s.readOptionalSetup(name)
	faces := ""
	if party && setup != "" && configInt(setup, "oldVersion", 0) == 0 {
		faces = s.readOptionalSetup("faceStatusList.xtx")
	}
	catalog, err := nnnruntime.NewStatusCatalog(party, setup, faces)
	if err != nil {
		s.warn(name + ": " + err.Error())
		s.statusAvailable[index] = false
		return false
	}
	s.statusCatalogs[index] = catalog
	s.statusMusic[index] = modalMusic(setup)
	if catalog.Configured() {
		return true
	}
	s.warn(name + " has no usable status data")
	return false
}

// setStatusPage 刷新并生成当前状态/队伍页。
func (s *Session) setStatusPage(request *ScriptModal) {
	index := statusIndex(request.Mode)
	catalog := s.statusCatalogs[index]
	if catalog == nil || s.statusVisit == nil {
		return
	}
	read := s.modalVariables(nil)
	catalog.Refresh(s.statusVisit, read)
	s.statusRows(request, catalog, *s.statusVisit, read, false, nil)
}

// statusRows 填充一页状态行：控件、命名绑定、本地/系统文本。
func (s *Session) statusRows(request *ScriptModal, catalog *nnnruntime.StatusCatalog,
	visit nnnruntime.StatusVisit, read nnnruntime.InventoryReadVariable,
	overlay bool, story *nnnruntime.PreviewStoryState) {
	request.Group = int(catalog.Preset(read))
	if overlay {
		request.Selection = 100
	} else {
		request.Selection = int(catalog.Progress(visit))
	}
	request.Rows = nil
	for _, control := range catalog.Controls(visit, read) {
		flags := 0
		if !overlay && control.Enabled {
			flags |= ModalRowEnabled
		}
		if control.Checked {
			flags |= ModalRowSelected
		}
		request.Rows = append(request.Rows, ScriptModalRow{
			ID: int(control.ID), Flags: flags, Detail: itoa(int(control.Value)),
		})
	}
	next := 10000
	for i, binding := range catalog.Bindings() {
		request.Rows = append(request.Rows, ScriptModalRow{
			ID: next, Flags: 0, Label: binding.Key, Detail: itoa(int(catalog.Data(visit, i, read))),
		})
		next++
	}
	if catalog.LocalText() {
		for i := 0; i < nnnruntime.RuntimeReplacementCount; i++ {
			request.Rows = append(request.Rows, ScriptModalRow{
				ID: next, Flags: 0, Label: "local" + itoa(i), Detail: s.localReplacementFrom(i, story),
			})
			next++
		}
	}
	if catalog.SystemText() {
		text := s.runtime.RuntimeText()
		for i := range text.SystemReplacements {
			request.Rows = append(request.Rows, ScriptModalRow{
				ID: next, Flags: 0, Label: "system" + itoa(i), Detail: text.SystemReplacements[i],
			})
			next++
		}
	}
}

// StatusOverlays 生成当前模式下的状态/队伍自由打印叠加层，供宿主绘制。
func (s *Session) StatusOverlays(mode nnnruntime.RuntimeMode, preferStory bool) []ScriptModal {
	return s.statusOverlays(mode, preferStory)
}

// HasStatusOverlays avoids querying optional catalogues each frame in games
// without either status class.
func (s *Session) HasStatusOverlays() bool {
	return s.statusAvailable[0] || s.statusAvailable[1]
}

// statusOverlays 按 OMAKECLASS 挂接表生成叠加层。
//
// 挂接项的高位是子模式、低 8 位是标志：2 = 重新计算、4 = 绘制。
// 未挂接的目录只要配置了当前模式的自由打印也会出现。
func (s *Session) statusOverlays(mode nnnruntime.RuntimeMode, preferStory bool) []ScriptModal {
	types := [2]nnnruntime.RuntimeMode{nnnruntime.ModePrintStatus, nnnruntime.ModePrintParty}
	const calculate, paint = 2, 4
	flags := [2]int{-1, -1}
	order := make([]int, 0, 2)
	parent := int(mode)
	if s.omake != nil && parent < save.PCOmakeParentCount {
		for slot := 0; slot < save.PCOmakeSlots; slot++ {
			word := (*s.omake)[parent*save.PCOmakeSlots+slot]
			if word == 0 {
				continue
			}
			child := nnnruntime.RuntimeMode(word / 256)
			if child != types[0] && child != types[1] {
				s.warn("Unavailable OMAKECLASS controller " + itoa(int(word/256)))
				continue
			}
			index := statusIndex(child)
			if flags[index] >= 0 {
				continue
			}
			flags[index] = int(word & 0xff)
			order = append(order, index)
		}
	}
	for i := range flags {
		if flags[i] < 0 {
			s.attachedStatus[i] = nil
			order = append(order, i)
		}
	}
	var story *nnnruntime.PreviewStoryState
	if preferStory {
		story = s.runtime.PreviewStory()
	}
	read := s.modalVariables(story)
	var overlays []ScriptModal
	for _, index := range order {
		if !s.prepareStatus(index) {
			continue
		}
		catalog := s.statusCatalogs[index]
		attached := flags[index] >= 0
		live := s.attachedStatus[index]
		if attached && live == nil {
			visit := catalog.Begin(read)
			s.attachedStatus[index] = &visit
			live = s.attachedStatus[index]
		}
		if attached && flags[index]&calculate != 0 {
			catalog.Refresh(live, read)
		}
		paintAttached := attached && flags[index]&paint != 0
		if !paintAttached && !catalog.OverlayFor(mode) {
			continue
		}
		visit := catalog.Begin(read)
		if paintAttached {
			visit = *live
		}
		if !catalog.OverlayVisible(visit, read) {
			continue
		}
		overlay := ScriptModal{Mode: types[index]}
		s.statusRows(&overlay, catalog, visit, read, true, story)
		overlays = append(overlays, overlay)
	}
	return overlays
}

// cloneStatusVisit 深拷贝访问状态；Apply 会原地修改切片，失败时不能污染原状态。
func cloneStatusVisit(visit nnnruntime.StatusVisit) nnnruntime.StatusVisit {
	out := visit
	out.Places = append([]script.Value(nil), visit.Places...)
	out.Parameters = append([]script.Value(nil), visit.Parameters...)
	out.InitialData = append([]script.Value(nil), visit.InitialData...)
	return out
}

// actStatus 处理状态/队伍菜单的移动、预设与选择。
func (s *Session) actStatus(request *ScriptModal, action ModalAction, value int) ModalResult {
	if action == ModalBack {
		s.dismissModal()
		return ModalExit
	}
	if action != ModalChoose && action != ModalPage && action != ModalGroup {
		return ModalRejected
	}
	native := nnnruntime.StatusActionChoose
	switch action {
	case ModalPage:
		native = nnnruntime.StatusActionMove
	case ModalGroup:
		native = nnnruntime.StatusActionPreset
	}
	index := statusIndex(request.Mode)
	catalog := s.statusCatalogs[index]
	if catalog == nil || s.statusVisit == nil {
		return ModalRejected
	}
	next := cloneStatusVisit(*s.statusVisit)
	read := s.modalVariables(nil)
	catalog.Refresh(&next, read)
	writes, ok := catalog.Apply(&next, native, script.Value(value), read)
	if !ok || !s.commitModalWrites(writes) {
		return ModalRejected
	}
	s.statusVisit = &next
	s.setStatusPage(request)
	request.Request = s.newModalRequest()
	return ModalUpdated
}

// advanceStatusModal 推进状态页的显现动画并同步进度百分比。
func (s *Session) advanceStatusModal(frames uint32) {
	if s.frame.Modal.Mode != nnnruntime.ModePrintStatus || s.statusVisit == nil ||
		s.statusCatalogs[0] == nil {
		return
	}
	catalog := s.statusCatalogs[0]
	catalog.Advance(s.statusVisit, uint(frames))
	s.frame.Modal.Selection = int(catalog.Progress(*s.statusVisit))
}
