package game

// 本文件移植变量读写：脚本变量数组、系统变量段转发、计算变量
// （鼠标/模式/随机数/日期/时钟/鉴赏完成度）、默认值与名字替换。

import (
	"sort"

	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

// GetVarData 读取变量；系统变量段转发到 RuntimeContext。
func (s *Session) GetVarData(id script.Word) script.Value { return s.variableValue(id) }

// GetCalcuVarData 读取计算变量（脚本路径）。
func (s *Session) GetCalcuVarData(id script.Word) script.Value {
	return s.calculatedVariable(id, true, nil)
}

// SetVarData 写入变量；系统变量段转发到 RuntimeContext。
func (s *Session) SetVarData(id script.Word, value script.Value) {
	if s.systemVariable(id) {
		s.runtime.SetSystemVariable(int(id)-FirstSystemVariable, value)
	} else if id < script.Word(len(s.vars)) && s.vars[id] != value {
		s.vars[id] = value
		s.previewStoryDirty = true
	}
	s.updateVariableLayers(id, value)
}

// SetCalcuVarData 处理计算变量的特殊写入（MODE 同时更新运行时模式）。
func (s *Session) SetCalcuVarData(id script.Word, value script.Value) {
	if id == s.modeID {
		// 旧图表把 SELECTCHART 暴露成脚本模式 51。
		if s.legacyChartActive && value == 51 {
			value = script.Value(nnnruntime.ModeSelectChart)
		}
		if s.hasUIMode {
			// 装饰性预览的 MODE 只属于菜单 VM，不能写主会话的运行时。
			s.uiMode = value
		} else {
			s.runtime.SetModeValue(value)
		}
	}
	s.SetVarData(id, value)
}

// systemVariable 报告下标是否落在 RuntimeContext 持有的系统段。
func (s *Session) systemVariable(id script.Word) bool {
	return id >= FirstSystemVariable && int(id) < s.systemVariableEnd
}

// variableValue 是统一的只读变量入口。
func (s *Session) variableValue(id script.Word) script.Value {
	if s.systemVariable(id) {
		return s.runtime.SystemVariable(int(id) - FirstSystemVariable)
	}
	if id < script.Word(len(s.vars)) {
		return s.vars[id]
	}
	return 0
}

// scriptYear 返回脚本的年份变量，未绑定时按 PC 默认 2000。
func (s *Session) scriptYear() script.Value {
	if s.yearID == script.Word(VariableCount) {
		return 2000
	}
	return s.variableValue(s.yearID)
}

// clockValue 采样/复用本地时钟；脚本模式下同一帧只采样一次。
func (s *Session) clockValue(scriptMode bool) (ScriptClockSample, error) {
	if scriptMode && s.sampledClock != nil {
		return *s.sampledClock, nil
	}
	if scriptMode && s.lastInput.RecordedClock && !s.lastInput.HasClockSample {
		return ScriptClockSample{}, &clockError{detail: "The input journal is missing a system clock sample"}
	}
	var sample ScriptClockSample
	switch {
	case scriptMode && s.lastInput.HasClockSample:
		sample = s.lastInput.ClockSample
	case s.clockSource != nil:
		sample = s.clockSource()
	default:
		sample = LocalClockNow()
	}
	if !ValidClockSample(sample) {
		return ScriptClockSample{}, &clockError{detail: "Invalid script clock sample"}
	}
	if scriptMode {
		saved := sample
		s.sampledClock = &saved
	}
	return sample, nil
}

type clockError struct{ detail string }

func (e *clockError) Error() string { return e.detail }

// calculatedVariable 复刻参考 calculated_variable 的判定顺序。
func (s *Session) calculatedVariable(id script.Word, scriptMode bool, story *nnnruntime.PreviewStoryState) script.Value {
	if id&0x8000 != 0 {
		return script.Value(id & 0x7fff)
	}
	if id == s.modeID {
		mode := s.runtime.Mode()
		if s.hasUIMode {
			mode = s.uiMode
		}
		return s.scriptMode(mode)
	}
	if id == s.xID {
		return script.Value(s.lastInput.MouseX)
	}
	if id == s.yID {
		return script.Value(s.lastInput.MouseY)
	}
	if id == s.triggerID {
		if s.hasUIMode {
			if s.lastInput.Held || s.lastInput.Advance {
				return 1
			}
			return 0
		}
		if s.lastInput.Advance || s.lastInput.Choice != 0 {
			return 1
		}
		return 0
	}
	if id == s.clickID {
		if s.hasUIMode {
			if s.lastInput.Advance {
				return 1
			}
			return 0
		}
		if s.lastInput.Held || s.lastInput.Advance {
			return 1
		}
		return 0
	}
	if alias, ok := s.extendedVariables[id]; ok {
		return s.runtime.GetSystemParameter(alias)
	}
	if id >= script.Word(VariableCount) || (scriptMode && s.lastInput.LegacyCalculations) {
		return s.GetVarData(id)
	}
	if id == s.randomID {
		state := s.randomState
		if scriptMode {
			return pcRandom(&s.randomState)
		}
		return pcRandom(&state)
	}
	if id == s.weekID || id == s.holidayID {
		year := s.scriptYear()
		date := s.GetVarData(s.dateID)
		week := weekday(int64(year), int(date))
		if id == s.weekID {
			return script.Value(week)
		}
		if week == 0 || week == 6 {
			return 1
		}
		month := int(date / 100)
		day := int(date % 100)
		for _, holiday := range s.holidays {
			if holiday[0] == int(year) && holiday[1] == month && holiday[2] == day {
				return 1
			}
		}
		return 0
	}
	for i, clockID := range s.clockIDs {
		if clockID != id {
			continue
		}
		sample, err := s.clockValue(scriptMode)
		if err != nil {
			s.warn(err.Error())
			return 0
		}
		return script.Value(localClockFields(sample)[i])
	}
	if id == s.direct3dID {
		return 2
	}
	if id == s.pixelShaderID || id == s.vertexShaderID {
		return 0
	}
	if id == s.cgPercentID {
		return script.Value(s.cgCompletion())
	}
	if id == s.scenePercentID {
		return script.Value(s.sceneCompletion())
	}
	if story != nil && !s.systemVariable(id) {
		return story.Vars[id]
	}
	return s.GetVarData(id)
}

// cgCompletion 计算 CG 鉴赏完成度；解锁表变化时重算。
func (s *Session) cgCompletion() int {
	if !s.cgCountsLoaded {
		counts, err := readCGCounts(s.root)
		if err != nil {
			s.warn(err.Error())
			counts = nil
		}
		s.cgCounts = counts
		s.cgCountsLoaded = true
	}
	revision := s.runtime.GalleryRevision()
	if s.cgHasRevision && s.cgRevision == revision {
		return s.cgPercent
	}
	keys := s.runtime.SnapshotGallery()
	total := 0
	for _, count := range s.cgCounts {
		total += count
	}
	unlocked := 0
	for _, key := range keys {
		if nnnruntime.GalleryKind(key>>28) != nnnruntime.GalleryCg {
			continue
		}
		group := int((key >> 16) & 0xfff)
		index := int(key & 0xffff)
		if group < len(s.cgCounts) && index < s.cgCounts[group] {
			unlocked++
		}
	}
	s.cgRevision = revision
	s.cgHasRevision = true
	s.cgPercent = completionPercent(unlocked, total)
	return s.cgPercent
}

// sceneCompletion 计算场景鉴赏完成度。
func (s *Session) sceneCompletion() int {
	if !s.sceneListEnabled {
		return 0
	}
	if !s.sceneRequirementsLoaded {
		requirements, err := readSceneRequirements(s.root)
		if err != nil {
			s.warn(err.Error())
			requirements = nil
		}
		s.sceneRequirements = requirements
		s.sceneRequirementsLoaded = true
	}
	revision := s.runtime.GalleryRevision()
	if s.sceneHasRevision && s.sceneRevision == revision {
		return s.scenePercent
	}
	keys := s.runtime.SnapshotGallery()
	unlocked := 0
	for _, films := range s.sceneRequirements {
		complete := true
		for _, film := range films {
			index := sort.Search(len(keys), func(i int) bool { return keys[i] >= film })
			if index >= len(keys) || keys[index] != film {
				complete = false
				break
			}
		}
		if complete {
			unlocked++
		}
	}
	s.sceneRevision = revision
	s.sceneHasRevision = true
	s.scenePercent = completionPercent(unlocked, len(s.sceneRequirements))
	return s.scenePercent
}

// loadVariableDefaults 读取 varinitdata(.2).xtx；系统段写入旧系统种子。
func (s *Session) loadVariableDefaults(target *[VariableCount]script.Value, legacySystem *nnnruntime.SystemVariables) {
	name := "varinitdata.xtx"
	if s.systemVariableEnd == 1200 {
		name = "varinitdata2.xtx"
	}
	values := fieldsOf(fileText(s.assets.Config(name)))
	for i := 0; i < len(values) && i < len(target); i++ {
		if !s.systemVariable(script.Word(i)) {
			target[i] = script.Value(number(values[i], 0))
		} else if legacySystem != nil {
			index := i - FirstSystemVariable
			if index >= 0 && index < len(legacySystem) {
				legacySystem[index] = script.Value(number(values[i], 0))
			}
		}
	}
}

// updateVariableLayers 应用 layerOffVar 的可见性绑定。
func (s *Session) updateVariableLayers(id script.Word, value script.Value) {
	if mask, ok := s.layerVisibility[id]; ok {
		s.hideLayers(mask, value != 0)
	}
}

// hideLayers 合并隐藏位；hidden 为 false 时清除这些位。
func (s *Session) hideLayers(bits uint32, hidden bool) {
	if s.renderer == nil {
		return
	}
	previous := s.renderer.HiddenLayers()
	if hidden {
		s.renderer.HideLayers(previous | bits)
	} else {
		s.renderer.HideLayers(previous &^ bits)
	}
}

// localReplacement 读取本地文本替换；越界时用运行时默认表。
func (s *Session) localReplacement(index int) string {
	return s.localReplacementFrom(index, nil)
}

func (s *Session) localReplacementFrom(index int, story *nnnruntime.PreviewStoryState) string {
	table := s.replacements
	if story != nil {
		table = story.Replacements
	}
	if index >= 0 && index < len(table) {
		return table[index]
	}
	defaults := s.runtime.LocalReplacementDefaults()
	if index >= 0 && index < len(defaults) {
		return defaults[index]
	}
	return ""
}

// replaceDialogue 展开 # 替换（姓名、本地替换、系统替换）。
func (s *Session) replaceDialogue(raw string) string {
	return nnnruntime.ExpandTextReplacements(raw, s.oneByteText, s.surname, s.givenName,
		func(index int) string { return s.localReplacement(index) },
		func(index int) string { return s.runtime.SystemReplacement(index) })
}

// location 把当前活动脚本位置写进 frame。
func (s *Session) location() {
	if s.vm == nil {
		return
	}
	active := s.vm.GetVM(s.vm.ActiveMode())
	if active == nil {
		return
	}
	s.frame.Script = active.Identity()
	s.frame.Word = uint32(active.GetPC())
}

// SeedLegacyReplayVariables 把 varinitdata 里的系统段恢复到 RuntimeContext。
// 参考只在旧版回放时调用；普通会话的系统变量由 RuntimeContext 自己持有。
func (s *Session) SeedLegacyReplayVariables() { s.runtime.SetSystemVariables(s.legacySystemSeed) }

// identity 把消息序号与脚本项目号合成 32 位标识。
func (s *Session) identity(value script.Value) script.Word {
	s.location()
	serial := script.Word(uint32(value) & 0xffff)
	if file, ok := s.scriptIDs[scriptStem(s.frame.Script)]; ok {
		return (file&0xffff)<<16 | serial
	}
	return serial
}
