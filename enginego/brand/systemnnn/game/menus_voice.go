package game

// 本文件移植 LISTENVOICE（语音鉴赏）：语音目录、资源存在性缓存、
// 分页/分组与试听事件。

import (
	"kizuna/enginego/brand/systemnnn/asset/resource"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

// prepareVoices 建立语音目录并检查是否存在可试听的条目；结果缓存。
func (s *Session) prepareVoices() bool {
	if s.voiceCatalog != nil {
		return s.usableVoices
	}
	catalog, err := nnnruntime.NewVoiceCatalog(s.root, s.filenameEncoder)
	if err != nil {
		s.warn("LISTENVOICE: " + err.Error())
		return false
	}
	s.voiceMusic = modalMusic(s.readConfig("init", "listenVoice.xtx"))
	s.voiceCatalog = catalog
	if catalog.FlagTableError() != "" {
		s.warn("LISTENVOICE: " + catalog.FlagTableError())
	}
	if catalog.MissingFlagRanges() != 0 {
		s.warn("LISTENVOICE: disabled entries without a named voice flag range: " +
			itoa(catalog.MissingFlagRanges()))
	}
	s.usableVoices = catalog.Configured() && s.hasUsableVoice()
	if s.usableVoices {
		return true
	}
	s.warn("LISTENVOICE has no usable voice entries")
	return false
}

// voiceVariable 把语音控制名解析成语音类型号；未定义返回 -1。
func (s *Session) voiceVariable() nnnruntime.VoiceResolveVariable {
	return func(name string) script.Value {
		id := s.variableID(name)
		if id >= script.Word(VariableCount) {
			return -1
		}
		return script.Value(id)
	}
}

// voiceValue 读取语音类型开关。
func (s *Session) voiceValue() nnnruntime.VoiceReadVariable {
	return func(id script.Value) script.Value {
		return s.GetVarData(script.Word(id))
	}
}

// menuVoiceAssets 懒加载音频资源索引；失败后不再重试。
func (s *Session) menuVoiceAssets() *nnnruntime.AudioAssets {
	if s.voiceAssets == nil && !s.voiceAssetsFailed {
		assets, err := nnnruntime.NewAudioAssets(s.root, 0, s.filenameEncoder)
		if err != nil {
			s.voiceAssetsFailed = true
			s.warn("LISTENVOICE: " + err.Error())
		} else {
			s.voiceAssets = assets
		}
	}
	return s.voiceAssets
}

// voicePresent 带缓存地判断语音文件是否存在。
func (s *Session) voicePresent(filename string) bool {
	key := resource.FoldCP932(filename)
	if found, ok := s.voiceSources[key]; ok {
		return found
	}
	assets := s.menuVoiceAssets()
	present := assets != nil && assets.HasSpeech(filename)
	s.voiceSources[key] = present
	return present
}

// hasUsableVoice 报告目录里是否有"可用且资源存在"的语音。
func (s *Session) hasUsableVoice() bool {
	if s.voiceCatalog == nil {
		return false
	}
	resolve := s.voiceVariable()
	read := s.voiceValue()
	for group := 0; group < s.voiceCatalog.CharacterCount(); group++ {
		for _, entry := range s.voiceCatalog.Entries(script.Value(group), s.runtime, resolve, read) {
			if entry.ValidSource && s.voicePresent(entry.Filename) {
				return true
			}
		}
	}
	return false
}

// setVoicePage 生成当前 VOICE 页的行数据。
func (s *Session) setVoicePage(request *ScriptModal, group, page int) {
	if s.voiceCatalog == nil {
		return
	}
	count := s.voiceCatalog.EntryCount(script.Value(group))
	resolve := s.voiceVariable()
	read := s.voiceValue()
	hasFlags := s.voiceCatalog.HasFlagTable()
	var visible []script.Value
	if !hasFlags {
		for i := 0; i < count; i++ {
			index := script.Value(i)
			if entry, ok := s.voiceCatalog.Entry(script.Value(group), index, s.runtime, resolve, read); ok &&
				!entry.FlagDependent {
				visible = append(visible, index)
			}
		}
	}
	visibleCount := count
	if !hasFlags {
		visibleCount = len(visible)
	}
	perPage := int(s.voiceCatalog.PerPage())
	result := catalogPage(group, page, perPage, visibleCount)
	first := result.Page * perPage
	end := min(visibleCount, first+perPage)
	for i := first; i < end; i++ {
		index := script.Value(i)
		if !hasFlags {
			index = visible[i]
		}
		entry, ok := s.voiceCatalog.Entry(script.Value(group), index, s.runtime, resolve, read)
		if ok && entry.Available && s.voicePresent(entry.Filename) {
			result.Rows = append(result.Rows, nnnruntime.ReferenceRow{
				ID: int(index) + 1, Flags: ModalRowEnabled, Label: entry.Title, Asset: entry.Filename,
			})
		} else {
			result.Rows = append(result.Rows, nnnruntime.ReferenceRow{
				ID: int(index) + 1, Flags: ModalRowLocked, Label: s.voiceCatalog.UnknownTitle(s.oneByteText),
			})
		}
	}
	setModalPage(request, result)
}

// actVoice 处理 VOICE 菜单的切页、分组与试听。
func (s *Session) actVoice(request *ScriptModal, action ModalAction, value int) ModalResult {
	if action == ModalBack {
		s.dismissModal()
		return ModalExit
	}
	if action == ModalGroup && value >= 0 && s.voiceCatalog != nil &&
		value < s.voiceCatalog.CharacterCount() {
		s.setVoicePage(request, value, 0)
		return ModalUpdated
	}
	if action == ModalPage && value >= 0 && value < request.Pages && value != request.Page {
		s.setVoicePage(request, request.Group, value)
		return ModalUpdated
	}
	if action != ModalChoose {
		return ModalRejected
	}
	found := false
	for _, row := range request.Rows {
		if row.ID == value && row.Flags&ModalRowEnabled != 0 {
			found = true
			break
		}
	}
	if !found {
		return ModalRejected
	}
	entry, ok := s.voiceCatalog.Entry(script.Value(request.Group), script.Value(value-1),
		s.runtime, s.voiceVariable(), s.voiceValue())
	if !ok || !entry.Available || !s.voicePresent(entry.Filename) {
		return ModalRejected
	}
	// 参考实现交给 playback.replay_menu_voice；本移植没有 PCM 层，
	// 作为普通语音事件交给宿主播放器。
	s.queueAudio(script.SystemEvent{
		Opcode: audioVoice, Parameters: []script.Value{0, 0}, Text: entry.Filename, HasText: true,
	})
	return ModalUpdated
}
