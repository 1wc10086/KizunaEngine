package game

// 本文件移植 GameSession::Impl::step：帧节奏、等待状态（对白/选择/
// DRAW/OVERLAP/影片/地点/菜单）以及一帧内 vm->Step(remaining) 的循环与
// return_code 处理。

import (
	"errors"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/script"
)

// maxScriptWork 是一帧的脚本工作预算，与参考 250000 一致。
const maxScriptWork = 250000

// Step 推进一帧并返回可见状态。
//
// 每帧结束后把故事快照发布给运行时，供装饰性 UI 预览会话播种；发布放在
// 包装层，保证所有提前返回（对白/选择/菜单等待）都走同一条路径。
func (s *Session) Step(timing FrameTiming, input InputState) FrameState {
	frame := s.step(timing, input)
	s.publishPreviewStory(false)
	return frame
}

func (s *Session) step(timing FrameTiming, input InputState) FrameState {
	resumeMovie := s.frame.Wait == WaitMovie
	if !resumeMovie {
		s.sampledClock = nil
	}
	s.frame.ChoiceTimedOut = false
	s.applyParameters()
	if s.frame.Wait == WaitNativePanel {
		if input.Advance {
			s.queueNativeInput(input.MouseX, input.MouseY, true, false, 0)
		}
		if s.nativePanel.Paused {
			s.lastInput = input
			return s.frame
		}
		if s.nativePanel.output().Finished {
			// 参考在 after_present 里收尾。宿主没有单独的呈现回调，
			// 因此把"最后一帧已返回给宿主"视为已呈现，下一步退出。
			s.finishNativePanel()
			s.lastInput = input
			return s.frame
		}
		time := uint64(s.remainder) + uint64(timing.AnimationMS)
		ticks := uint32(time / uint64(s.period))
		s.remainder = uint32(time % uint64(s.period))
		s.advanceNativePanel(ticks)
		s.lastInput = input
		return s.frame
	}
	if s.frame.Wait == WaitEnded || s.frame.Wait == WaitError || s.frame.Wait == WaitModal {
		s.lastInput = input
		return s.frame
	}
	if s.frame.Wait != WaitOverlap {
		s.renderer.ResumeOverlapScene()
	}
	if s.initialCalendar {
		s.initialCalendar = false
		if !input.LegacyCalculations {
			s.SetVarData(s.dateID, 101)
			s.SetVarData(s.yearID, 2000)
		}
	}
	if s.frame.Wait == WaitPlace {
		setup := s.placeConfig(s.runtime.Mode())
		if setup == nil || !s.canChoosePlace(setup, input.Choice) {
			s.lastInput = input
			return s.frame
		}
		s.commitPlace(setup, script.Value(input.Choice))
		s.frame.Wait = WaitRunning
	}
	if resumeMovie {
		if s.movieFillExitScreen {
			s.renderer.SetPresentedSolid(s.movieExitRGB[0], s.movieExitRGB[1], s.movieExitRGB[2])
		} else {
			s.renderer.SetPresentedSolid(0, 0, 0)
		}
		s.frame.Wait = WaitRunning
		s.frame.Movie = 0
	} else {
		s.lastInput = input
	}
	if input.HasSkip && !resumeMovie && !s.hasUIMode {
		s.runtime.SetSkipActive(input.Skip)
		if s.frame.Wait == WaitDialogue {
			s.runtime.CheckDialogueSkip(s.frame.Dialogue.MessageID)
		}
	}
	if s.hasUIMode {
		if input.Advance {
			s.uiClickX, s.uiClickY = input.MouseX, input.MouseY
			s.hasUIClick = true
		}
		// 装饰脚本里的点击是变量更新，不是跳过当前 DRAW/OVERLAP 的请求。
		input.Advance = false
		s.lastInput = input
	}
	s.syncSkip()
	skipFilmWait := s.GetSkipFlags().SkipToFilmEnd
	time := uint64(s.remainder)
	if !resumeMovie {
		time += uint64(timing.AnimationMS)
	}
	ticks := uint32(time / uint64(s.period))
	s.remainder = uint32(time % uint64(s.period))
	if !resumeMovie && s.speakingMS != 0 {
		s.speakingMS -= min(s.speakingMS, timing.ElapsedMS)
		if s.speakingMS == 0 {
			s.renderer.SetSpeaking(false)
		}
	}
	s.renderer.Advance(ticks, render.Point{X: input.MouseX, Y: input.MouseY})
	if s.frame.Wait == WaitDialogue && !input.Advance && !skipFilmWait {
		return s.frame
	}
	if s.frame.Wait == WaitDialogue {
		s.markCurrentRead()
	}
	if s.frame.Wait == WaitChoice {
		if !s.frame.HasSelection {
			return s.frame
		}
		chosen := input.Choice
		timeout := chosen == TimeoutChoice && s.frame.ChoiceLimitMS != 0
		if chosen == 0 && s.choiceAppearRemaining != 0 {
			s.choiceAppearRemaining -= min(s.choiceAppearRemaining, ticks)
			return s.frame
		}
		if chosen == 0 && s.frame.ChoiceLimitMS != 0 {
			s.frame.ChoiceRemainingMS -= min(s.frame.ChoiceRemainingMS, timing.ElapsedMS)
			timeout = input.ExpireChoices && s.frame.ChoiceRemainingMS == 0
		}
		if timeout {
			target := s.frame.Selection.AutoSelect
			if target == 0 {
				chosen = uint32(len(s.frame.Selection.Options)) + 1
			} else {
				chosen = uint32(target)
			}
		} else if chosen == 0 || chosen > uint32(len(s.frame.Selection.Options)) {
			return s.frame
		}
		status := s.vm.Choose(chosen, timeout)
		if !status.OK() {
			s.frame.Error = status.Detail
			s.frame.Wait = WaitError
			return s.frame
		}
		if !s.hasUIMode {
			s.confirmChoice(&s.frame.Selection, chosen, timeout)
			s.runtime.CompleteChoice()
			s.syncSkip()
		}
		s.frame.ChoiceTimedOut = timeout
		s.frame.ChoiceLimitMS = 0
		s.frame.ChoiceRemainingMS = 0
		s.choiceAppearRemaining = 0
		s.frame.HasSelection = false
		s.frame.Selection = script.ScriptSelection{}
		s.counters.Choices++
	}
	if s.frame.Wait == WaitDraw {
		s.drawRemaining -= min(s.drawRemaining, ticks)
		s.frame.RemainingFrames = s.drawRemaining
		if s.drawRemaining != 0 && !input.Advance && !skipFilmWait {
			return s.frame
		}
	}
	if s.frame.Wait == WaitOverlap {
		if (input.Advance || skipFilmWait) && s.frame.DemoMode == 0 && s.renderer.Overlapping() {
			s.renderer.FinishOverlap()
		}
		s.frame.RemainingFrames = s.renderer.OverlapRemaining()
		if !s.renderer.Overlapping() {
			s.frame.Wait = WaitRunning
		}
		if !skipFilmWait {
			return s.frame
		}
	}
	s.frame.Wait = WaitRunning
	s.frame.RemainingFrames = 0
	clickX, clickY, hadClick := s.uiClickX, s.uiClickY, s.hasUIClick
	s.hasUIClick = false
	if hadClick {
		// 参考在 VM 执行前恢复点击，脚本里的 trig1/click1 才能看到它。
		input.Advance = true
		input.MouseX, input.MouseY = clickX, clickY
		s.lastInput = input
	}
	finish := func(reason EndReason) FrameState {
		if hadClick {
			s.uiClickX, s.uiClickY = clickX, clickY
			s.hasUIClick = true
		}
		s.location()
		s.frame.Wait = WaitEnded
		s.frame.EndReason = reason
		return s.frame
	}
	remaining := uint64(maxScriptWork)
	for remaining != 0 {
		result := s.vm.Step(remaining, s.hasUIMode)
		if !result.Status.OK() {
			if result.Status.Code == script.ErrorBudgetExhausted {
				return s.frame
			}
			s.location()
			s.frame.Error = result.Status.Detail
			s.frame.Wait = WaitError
			break
		}
		remaining -= min(remaining, result.WorkUsed)
		s.counters.FileTransfers += uint64(result.Transitions)
		if result.Transitions != 0 {
			continue
		}
		if s.frame.Wait == WaitPlace || s.frame.Wait == WaitModal || s.frame.Wait == WaitNativePanel {
			return s.frame
		}
		// CBackExecClass 每帧只 Exec 一次：装饰脚本在这些返回码处让出一帧。
		if s.hasUIMode && (result.ReturnCode == endKoma || result.ReturnCode == endFilm ||
			result.ReturnCode == userCommand || result.ReturnCode == endIf) {
			return s.frame
		}
		if s.frame.Movie != 0 {
			if input.PlayMovies {
				s.frame.Wait = WaitMovie
				s.setMode(nnnruntime.ModePrintMovie)
				return s.frame
			}
			s.frame.Movie = 0
		}
		skipFilmCommand := s.GetSkipFlags().SkipToFilmEnd
		switch result.ReturnCode {
		case printCommand:
			s.frame.Wait = WaitDialogue
			s.setMode(nnnruntime.ModePrintMessage)
			if !skipFilmCommand {
				return s.frame
			}
			if s.markSkippedMessages {
				s.markCurrentRead()
			}
			s.frame.Wait = WaitRunning
		case selectCommand:
			active := s.vm.GetVM(s.vm.ActiveMode())
			if active == nil || active.PendingSelection() == nil {
				s.frame.Error = "SELECT has no pending selection"
				s.frame.Wait = WaitError
				return s.frame
			}
			selection := *active.PendingSelection()
			// 参考按值保存选择肢；Go 切片需要显式复制，避免宿主改动 VM 内部。
			selection.Options = append([]string(nil), selection.Options...)
			selection.Messages = append([]string(nil), selection.Messages...)
			s.frame.Selection = selection
			s.frame.HasSelection = true
			s.frame.ChoiceLimitMS = s.choiceLimit(selection.TimeLimit, &s.vars)
			s.frame.ChoiceRemainingMS = s.frame.ChoiceLimitMS
			s.choiceAppearRemaining = s.choiceAppearFrames
			s.rememberChoice(selection)
			s.choiceSequence++
			s.frame.Wait = WaitChoice
			s.setMode(nnnruntime.ModeSelectMessage)
			return s.frame
		case drawCommand:
			if skipFilmCommand {
				break
			}
			s.frame.Wait = WaitDraw
			s.frame.RemainingFrames = s.drawRemaining
			s.setMode(nnnruntime.ModeDraw)
			return s.frame
		case overlapCommand:
			if skipFilmCommand {
				break
			}
			s.frame.Wait = WaitOverlap
			s.frame.RemainingFrames = s.renderer.OverlapRemaining()
			s.setMode(nnnruntime.ModePrintOverlap)
			return s.frame
		case endFilm:
			if skipFilmCommand {
				s.ClearSkipFlags()
				s.filmSkipEnabled = false
			}
			if len(s.replayFilms) == 0 {
				break
			}
			s.replayFilm++
			if s.replayFilm == len(s.replayFilms) {
				return finish(EndReplayComplete)
			}
			if seek := s.vm.SeekFilm(s.replayFilms[s.replayFilm]); !seek.OK() {
				s.location()
				s.frame.Error = seek.Detail
				s.frame.Wait = WaitError
				return s.frame
			}
		case endCommand:
			if s.hasUIMode || s.replayActive() || s.standaloneScript {
				return finish(EndEnd)
			}
			control := s.vm.GetVM(script.ScriptModeControl)
			if control == nil || !s.vm.RestartRoot(control.Identity()) {
				s.location()
				s.frame.Error = "Unable to restart the control script"
				s.frame.Wait = WaitError
				return s.frame
			}
		case nextCommand:
			return finish(EndNext)
		case exitScript:
			if !s.hasUIMode && !s.replayActive() && !s.standaloneScript {
				s.saveChartExit()
				s.runtime.SetSkipActive(false)
				s.setMode(nnnruntime.ModeTitle)
			}
			return finish(EndExit)
		}
	}
	return s.frame
}

// Pace 把墙钟时间换算成本帧允许推进的动画毫秒预算。
func (s *Session) Pace(elapsed uint32) uint32 {
	frames := func(count uint32) int { return clampInt(int(count), 1, 1<<20) }
	noSkip := s.runtime.NoSkipFrame()
	limit := s.pacing.MaxFrames()
	if noSkip {
		limit = 1
	}
	wanted := limit
	switch s.frame.Wait {
	case WaitRunning, WaitDialogue:
	case WaitDraw:
		wanted = frames(s.drawRemaining)
	case WaitOverlap:
		wanted = frames(s.renderer.OverlapRemaining())
	case WaitChoice:
		s.pacing.Clear()
		if elapsed != 0 {
			return s.period
		}
		return 0
	default:
		s.pacing.Clear()
		return min(elapsed, uint32(limit)*s.period)
	}
	return uint32(s.pacing.Repay(elapsed, wanted, noSkip)) * s.period
}

// applyParameters 把 RuntimeContext 的有效参数同步进本地参数表。
// PlayerBehavior 持有 &s.parameters，因此不需要重新绑定。
func (s *Session) applyParameters() {
	s.parameters = s.runtime.SnapshotEffectiveParameters()
}

// beginLine 开始一行消息的显示节奏。
func (s *Session) beginLine(hasVoice bool, voiceMS uint32, speed int, appendText bool) {
	if s.behavior == nil {
		return
	}
	s.applyParameters()
	s.behavior.BeginLine(hasVoice, voiceMS, speed, appendText)
}

// choiceLimit 解析选择肢时限：正值是毫秒，负值是变量下标。
func (s *Session) choiceLimit(limit script.Value, values *[VariableCount]script.Value) uint32 {
	if limit >= 0 {
		return uint32(limit)
	}
	index := uint64(-int64(limit))
	if index >= uint64(len(values)) {
		return 0
	}
	id := script.Word(index)
	var value script.Value
	if s.systemVariable(id) {
		value = s.runtime.SystemVariable(int(id) - FirstSystemVariable)
	} else {
		value = values[id]
	}
	if value < 0 {
		return 0
	}
	return uint32(value)
}

// FilmSkipAvailable 报告 PC 影片跳过按钮是否可用。
func (s *Session) FilmSkipAvailable() bool {
	return !s.hasUIMode && s.filmSkipButton && s.filmSkipEnabled && !s.replayActive() &&
		s.frame.DemoMode == 0 &&
		(s.frame.Wait == WaitDialogue || s.frame.Wait == WaitDraw || s.frame.Wait == WaitOverlap)
}

// RequestFilmSkip 请求跳到影片结尾。
func (s *Session) RequestFilmSkip() bool {
	if !s.FilmSkipAvailable() {
		return false
	}
	s.filmSkipEnabled = false
	s.SetSkipFlags(script.SkipFlags{SkipF5Mode: true, SkipNextCommand: true, SkipEffectCommand: true, SkipToFilmEnd: true})
	return true
}

// TextCharacters 推进文字显示并返回新增可见字符数。
func (s *Session) TextCharacters(elapsed uint32) uint32 {
	if s.behavior == nil {
		return 0
	}
	s.applyParameters()
	revealForSkip := s.frame.Wait == WaitDialogue && s.SkipEffective()
	if !revealForSkip || s.behavior.TextComplete() {
		return s.behavior.TextCharacters(elapsed)
	}
	visible := s.behavior.VisibleText()
	s.behavior.RequestAdvance()
	return s.behavior.VisibleText() - visible
}

// TextDelayMS 返回当前文字速度对应的字符间隔。
func (s *Session) TextDelayMS() int {
	if s.behavior == nil {
		return 0
	}
	s.applyParameters()
	return s.behavior.TextDelayMs()
}

// SettingsTextRate 返回某个速度档的每字符速率。
func (s *Session) SettingsTextRate(index int, automatic bool) uint32 {
	if s.behavior == nil {
		return 0
	}
	s.applyParameters()
	return s.behavior.SettingsTextRate(index, automatic)
}

// SettingsAutoSpeed 返回自动模式速度档。
func (s *Session) SettingsAutoSpeed() int {
	if s.behavior == nil {
		return 0
	}
	s.applyParameters()
	return int(s.behavior.AutoSpeedIndex())
}

// AppendPrefix 返回追加消息中属于旧文本的前缀。
func (s *Session) AppendPrefix() string {
	text := s.frame.Dialogue.DisplayBytes
	length := min(s.appendPrefixBytes, len(text))
	return text[:length]
}

// SetTextLength 设置本行文本长度；追加前缀存在时忽略 visible。
func (s *Session) SetTextLength(length uint32, visible *uint32) {
	if s.appendPrefixBytes == 0 {
		visible = nil
	}
	if s.behavior != nil {
		s.applyParameters()
		s.behavior.SetTextLength(length, visible)
	}
	s.appendPrefixBytes = 0
}

// VisibleText 返回已显示字符数。
func (s *Session) VisibleText() uint32 {
	if s.behavior == nil {
		return 0
	}
	s.applyParameters()
	return s.behavior.VisibleText()
}

// TextFraction 返回显示进度（0..某个分母）。
func (s *Session) TextFraction() uint {
	if s.behavior == nil {
		return 0
	}
	s.applyParameters()
	return s.behavior.TextFraction()
}

// TextLength 返回本行总字符数。
func (s *Session) TextLength() uint32 {
	if s.behavior == nil {
		return 0
	}
	s.applyParameters()
	return s.behavior.TextLength()
}

// TextComplete 报告本行是否已完全显示。
func (s *Session) TextComplete() bool {
	if s.behavior == nil {
		return true
	}
	s.applyParameters()
	return s.behavior.TextComplete()
}

// RequestAdvance 请求立刻显示完当前行。
func (s *Session) RequestAdvance() bool {
	if s.frame.Wait == WaitDraw || s.frame.Wait == WaitOverlap {
		return !s.clickBlocked()
	}
	if s.autoMessage > 0 || s.behavior == nil {
		return false
	}
	s.applyParameters()
	if s.cannotClick > 0 && !s.behavior.TextComplete() {
		return false
	}
	advance := s.behavior.RequestAdvance()
	if advance {
		s.markCurrentRead()
	}
	return advance
}

// AutoReady 报告自动模式是否已等待足够时间。
func (s *Session) AutoReady(elapsed uint32, complete bool) bool {
	if s.behavior == nil {
		return false
	}
	s.applyParameters()
	return s.behavior.AutoReady(elapsed, complete, s.autoMessage > 0)
}

// AutoRemainingMS 返回自动模式剩余等待。
func (s *Session) AutoRemainingMS() int64 {
	if s.behavior == nil {
		return 0
	}
	s.applyParameters()
	return s.behavior.AutoRemainingMs()
}

// ContinueVoice 报告自动模式是否应继续等待语音。
func (s *Session) ContinueVoice() bool {
	if s.behavior == nil {
		return false
	}
	s.applyParameters()
	return s.behavior.ContinueVoice()
}

// AutoContinue 报告自动模式是否继续。
func (s *Session) AutoContinue() bool {
	if s.behavior == nil {
		return false
	}
	s.applyParameters()
	return s.behavior.AutoContinue()
}

// AutoSkip 报告自动模式是否请求跳过。
func (s *Session) AutoSkip() bool {
	if s.behavior == nil {
		return false
	}
	s.applyParameters()
	return s.behavior.AutoSkip()
}

// SkipReadOnly 报告跳过是否只作用于已读文本。
func (s *Session) SkipReadOnly() bool {
	if s.behavior == nil {
		return true
	}
	s.applyParameters()
	return s.behavior.SkipReadOnly()
}

// SetSkipActive 切换跳过并同步运行时状态。
func (s *Session) SetSkipActive(enabled bool) {
	if s.hasUIMode {
		return
	}
	s.runtime.SetSkipActive(enabled)
	if s.frame.Wait == WaitDialogue {
		s.runtime.CheckDialogueSkip(s.frame.Dialogue.MessageID)
	}
	s.syncSkip()
}

// SetCtrlSkip 设置 Ctrl 跳过。
func (s *Session) SetCtrlSkip(enabled bool) { s.ctrlSkip = enabled && !s.hasUIMode }

// SkipActive 返回运行时跳过开关。
func (s *Session) SkipActive() bool { return !s.hasUIMode && s.runtime.SkipActive() }

// SkipEffective 返回当前是否真的可以跳过。
func (s *Session) SkipEffective() bool {
	return !s.hasUIMode && !s.skipBlocked() && (s.SkipActive() || s.ctrlCanSkipMessage(s.frame.Dialogue.MessageID))
}

// ScriptRestrictions 返回脚本请求的交互限制。
func (s *Session) ScriptRestrictions() ScriptRestrictions {
	return ScriptRestrictions{AutoMessage: s.autoMessage, CannotClick: s.cannotClick,
		CannotSkip: s.cannotSkip, OptionOff: s.optionOff}
}

// OptionsEnabled 报告系统菜单是否可用。
func (s *Session) OptionsEnabled() bool { return s.optionOff == 0 && s.autoMessage <= 0 }

// DrawMessage 对应参考的 draw_message：DRAW 等待时消息窗口的画法。
func (s *Session) DrawMessage() DrawMessage {
	if s.frame.Wait != WaitDraw || s.hasUIMode {
		return DrawNone
	}
	switch s.nextMessageType {
	case 1, 2:
		return DrawLongBackground
	case 0, 3:
		if s.frame.Dialogue.WindowVisible {
			if s.drawWindowWithMessage {
				return DrawRetainedMessage
			}
			return DrawWindow
		}
	}
	return DrawNone
}

// DialogueVisuals 输出立绘/cutin 行样式；像素由宿主绘制。
func (s *Session) DialogueVisuals() DialogueVisuals {
	var result DialogueVisuals
	if s.hasUIMode || (s.frame.Wait != WaitDialogue && s.DrawMessage() != DrawRetainedMessage) {
		return result
	}
	if s.cutins.Active() {
		s.cutins.Visuals(&result, len(messageRows(s.frame.Dialogue.DisplayBytes)))
	} else {
		s.faces.Visuals(&result)
	}
	return result
}

// SceneSurface 返回不含消息平面的场景画面。
func (s *Session) SceneSurface() *render.Surface {
	if s.frame.Wait == WaitNativePanel {
		return s.Surface()
	}
	return s.renderer.SceneSurface()
}

// Layers 返回底层图层合成器，供宿主读取图层状态。
func (s *Session) Layers() *render.Layers { return s.renderer }

// ModalSavable 报告当前菜单能否写入存档。
func (s *Session) ModalSavable() bool { return s.modalSavable() }

// Variable 读取计算变量，越界返回 0。
func (s *Session) Variable(index uint32) script.Value {
	if index >= VariableCount {
		return 0
	}
	return s.calculatedVariable(script.Word(index), false, nil)
}

// NamedVariable 按原始字节变量名读取；preferStory 优先读预览故事状态。
func (s *Session) NamedVariable(name string, preferStory bool, fallback script.Value) script.Value {
	id, ok := s.ids[resource.FoldCP932(name)]
	if !ok {
		return fallback
	}
	var story *nnnruntime.PreviewStoryState
	if preferStory {
		story = s.runtime.PreviewStory()
	}
	return s.calculatedVariable(id, false, story)
}

// SetStoryVariable 按变量名写入故事变量。
func (s *Session) SetStoryVariable(name string, value script.Value) bool {
	id, ok := s.ids[resource.FoldCP932(name)]
	if !ok {
		return false
	}
	s.SetVarData(id, value)
	return true
}

// ScriptRandomState 返回脚本随机数状态。
func (s *Session) ScriptRandomState() uint32 { return s.randomState }

// SetScriptRandomState 恢复脚本随机数状态。
func (s *Session) SetScriptRandomState(state uint32) { s.randomState = state }

// ScriptClockSample 返回本帧已采样的时钟（未采样为 nil）。
func (s *Session) ScriptClockSample() *ScriptClockSample {
	if s.sampledClock == nil {
		return nil
	}
	sample := *s.sampledClock
	return &sample
}

// GetSystemParameter 读取运行时参数。
func (s *Session) GetSystemParameter(id script.Word) script.Value {
	return s.runtime.GetSystemParameter(id)
}

// SetSystemParameter 写入运行时参数并同步本地参数表。
func (s *Session) SetSystemParameter(id script.Word, value script.Value) bool {
	if !s.runtime.SetSystemParameter(id, value) {
		return false
	}
	s.applyParameters()
	return true
}

// UpdateSystemParameters 批量写入运行时参数。
func (s *Session) UpdateSystemParameters(values []nnnruntime.ParameterWrite) bool {
	if !s.runtime.UpdateSystemParameters(values) {
		return false
	}
	s.applyParameters()
	return true
}

// SnapshotParameters 返回运行时参数副本。
func (s *Session) SnapshotParameters() nnnruntime.RuntimeParameters {
	return s.runtime.SnapshotParameters()
}

// ApplyRuntimeParameters 把运行时参数同步给文字行为。
func (s *Session) ApplyRuntimeParameters() { s.applyParameters() }

// BeginPlayerLine 开始一行玩家可见文本。
func (s *Session) BeginPlayerLine(hasVoice bool, voiceMS uint32, speed int) {
	s.beginLine(hasVoice, voiceMS, speed, false)
}

// FullMessageNumber 返回长消息窗口行数。
func (s *Session) FullMessageNumber() int { return s.fullMessageMax }

// WindowOpacityPercent 返回消息窗口不透明度。
func (s *Session) WindowOpacityPercent() int {
	return 100 - clampInt(int(s.runtime.GetSystemParameter(nnnruntime.ParamWindowPercent)), 0, 100)
}

// YearVariableIndex 返回年份变量下标，未绑定为 -1。
func (s *Session) YearVariableIndex() int {
	if s.yearID < script.Word(VariableCount) {
		return int(s.yearID)
	}
	return -1
}

// DateVariableIndex 返回日期变量下标，未绑定为 -1。
func (s *Session) DateVariableIndex() int {
	if s.dateID < script.Word(VariableCount) {
		return int(s.dateID)
	}
	return -1
}

// SaveSlotArt 返回存档槽位显示的剩余天数艺术字变量值。
func (s *Session) SaveSlotArt() script.Value {
	if s.saveSlotArtVar < script.Word(VariableCount) {
		return s.variableValue(s.saveSlotArtVar)
	}
	return s.pcSaveSlotArt
}

// InspectSnapshot 只解析快照头（不改变会话），供菜单预览位置。
func InspectSnapshot(data []byte) (FrameState, error) {
	in := save.NewSnapshotReader(data)
	var frame FrameState
	if magic := in.U32(); magic != SnapshotMagic {
		return frame, errors.New("Unsupported native session snapshot")
	}
	if version := in.U32(); version != SnapshotVersion {
		return frame, errors.New("Unsupported native session snapshot version")
	}
	_ = in.U8()
	frame.ScriptCursor = int(in.U32())
	_ = in.I32()
	_ = in.U32()
	frame.Wait = Wait(in.U8())
	frame.Script = in.String()
	frame.Word = in.U32()
	frame.RemainingFrames = in.U32()
	if in.Err() != nil {
		return FrameState{}, in.Err()
	}
	return frame, nil
}
