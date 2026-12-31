package game

// 本文件移植 SELECTPLACE / SELECTPLACE2：配置解析、地点状态
// （隐藏/禁用/可选）、脚本请求时进入 WaitPlace、玩家提交后写回变量。

import (
	"strconv"

	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

// Place 是一个地点的三个绑定变量。
type Place struct {
	Appear     script.Word
	Selectable script.Word
	Character  script.Word
}

// PlaceConfig 是一套 SELECTPLACE 配置与运行状态。
type PlaceConfig struct {
	Command       *script.Word
	Available     bool
	Choices       []Place
	Result        script.Word
	Hover         script.Word
	TestAppear    bool
	TestSelect    bool
	HasCharacter  bool
	TestCharacter bool
	Music         ModalMusic
	Previews      [32]string
}

// configurePlaces 解析 selectPlace(.2).xtx。
func (s *Session) configurePlaces(command *script.Word, config string) PlaceConfig {
	setup := PlaceConfig{Command: command, Available: true}
	count := clampInt(configInt(config, "placeNumber", 1), 1, 64)
	setup.TestAppear = configInt(config, "placeAppearFlag", 0) != 0
	setup.TestSelect = configInt(config, "selectFlag", 0) != 0
	setup.HasCharacter = configInt(config, "charaFlag", 0) != 0
	setup.TestCharacter = setup.HasCharacter && configInt(config, "charaOnlyFlag", 1) != 0
	setup.Result = s.variableID(configText(config, "selectedPlaceVarName", "\x8f\xea\x8f\x8a\x91\x49\x91\xf0\x94\xd4\x8d\x86"))
	setup.Hover = s.variableID(configText(config, "onButtonVarName", ""))
	for i := 1; i <= count; i++ {
		index := strconv.Itoa(i)
		setup.Choices = append(setup.Choices, Place{
			Appear:     s.variableID(configText(config, "placeAppearVarName"+index, "")),
			Selectable: s.variableID(configText(config, "placeSelectOkVarName"+index, "")),
			Character:  s.variableID(configText(config, "placeCharaVarName"+index, "")),
		})
	}
	setup.Music = modalMusic(config)
	if configInt(config, "autoPicLoad", 0) != 0 {
		for i := range setup.Previews {
			setup.Previews[i] = configText(config, "autoPicLayerTag"+strconv.Itoa(i), "")
		}
	}
	return setup
}

// placeConfig 按模式返回配置；没有待选时返回 nil。
func (s *Session) placeConfig(mode script.Value) *PlaceConfig {
	switch nnnruntime.RuntimeMode(mode) {
	case nnnruntime.ModeSelectPlace:
		if s.selectPlace.Available {
			return &s.selectPlace
		}
	case nnnruntime.ModeSelectPlace2:
		if s.selectPlace2.Available {
			return &s.selectPlace2
		}
	}
	return nil
}

// placeState 返回 0 隐藏、1 禁用、2 可选。
func (s *Session) placeState(setup *PlaceConfig, place Place) int {
	if setup.TestAppear && s.GetVarData(place.Appear) == 0 {
		return 0
	}
	if (setup.TestSelect && s.GetVarData(place.Selectable) == 0) ||
		(setup.TestCharacter && s.GetVarData(place.Character) <= 0) {
		return 1
	}
	return 2
}

// checkPlace 校验结果变量与（SELECTPLACE2 的）可选项。
func (s *Session) checkPlace(mode nnnruntime.RuntimeMode, setup *PlaceConfig) bool {
	if setup.Result >= script.Word(VariableCount) {
		command := "SELECTPLACE"
		if mode == nnnruntime.ModeSelectPlace2 {
			command = "SELECTPLACE2"
		}
		s.warn(command + " has no valid selectedPlaceVarName")
		return false
	}
	if mode == nnnruntime.ModeSelectPlace2 {
		any := false
		for _, place := range setup.Choices {
			if s.placeState(setup, place) == 2 {
				any = true
				break
			}
		}
		if !any {
			s.warn("SELECTPLACE2 has no selectable places")
			return false
		}
	}
	return true
}

// canChoosePlace 报告某个 1 基选项当前是否可选。
func (s *Session) canChoosePlace(setup *PlaceConfig, choice uint32) bool {
	return choice > 0 && int(choice) <= len(setup.Choices) &&
		s.placeState(setup, setup.Choices[choice-1]) == 2
}

// commitPlace 把选择写回结果变量与悬停变量。
func (s *Session) commitPlace(setup *PlaceConfig, choice script.Value) {
	s.SetVarData(setup.Result, choice)
	s.SetVarData(setup.Hover, choice)
}

// beginPlace 进入地点选择等待。
func (s *Session) beginPlace(mode nnnruntime.RuntimeMode, setup *PlaceConfig) {
	if !s.checkPlace(mode, setup) {
		return
	}
	s.location()
	s.SetVarData(setup.Hover, 0)
	s.runtime.SetSkipActive(false)
	s.ClearSkipFlags()
	if music := setup.Music; music.Number > 0 {
		// 菜单 BGM 通过普通音频事件交给宿主，不在这里混音。
		event := script.SystemEvent{
			Opcode:     audioMusic,
			Parameters: []script.Value{script.Value(music.Number), script.Value(music.Plays), script.Value(music.Volume), script.Value(music.Fade)},
		}
		if music.Restart {
			event.Parameters = append(event.Parameters, 0)
		} else {
			event.Parameters = append(event.Parameters, -1)
		}
		s.queueAudio(event)
	}
	s.frame.Wait = WaitPlace
	s.setMode(mode)
}

// externalPlace 报告 SELECTPLACE2 是否作为模态被外部脚本打开。
func (s *Session) externalPlace() bool {
	return s.frame.Wait == WaitModal && s.frame.HasModal && s.frame.Modal.Mode == nnnruntime.ModeSelectPlace2
}
