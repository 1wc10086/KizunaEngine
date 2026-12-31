package game

// 本文件把原生面板（AREA ASSIGNMENT 地图 / DATE CARD）接进会话：
// 进入/退出、输入队列、系统菜单暂停/恢复、变量读写、声音请求、
// 画面绘制与快照状态。
//
// 参考实现的面板是独立的布局/按钮/动画状态机（panel::AreaAssignment、
// panel::DateCard），本移植已在 game/panel 与 runtime 里完成；这里只做
// GameSession::Impl 一侧的宿主语义。
//
// 快照：外层的 Available/Mode/Command/ArgumentCount/X/Y/Menu/Paused/
// ByteString 字段顺序保持不变（见 session_save.go）；ByteString 内部是
// 本文件私有的 JSON 负载，恢复时用 panel.Restore / RestoreDateCard
// 重新校验，损坏的存档只会报错，绝不 panic。

import (
	"encoding/json"

	"kizuna/enginego/brand/systemnnn/game/panel"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

// nativePanelStateMagic 前缀区分旧占位快照的空负载与新负载。
const nativePanelStateMagic = "NNP1"

// NativePanelInput 是一个排队的面板输入。
type NativePanelInput struct {
	PointerX, PointerY int
	Click, Cancel      bool
	SystemMode         int
}

// NativePanelRun 是当前原生面板运行状态。
//
// Mode() 对应参考 NativePanelRun::mode()：50 日期卡、51 地点分配、
// 52 结果画面、0 未打开。
type NativePanelRun struct {
	Memory        panel.AssignmentMemory
	Date          *nnnruntime.DateCard
	Area          *panel.AreaAssignment
	PreviousMode  script.Value
	Command       script.Word
	ArgumentCount uint32
	X, Y, Menu    int
	Paused        bool
	Dirty         bool
	NeedsPresent  bool
	Input         []NativePanelInput

	// Surface 是最近一次绘制出的面板画面；Presented 是交给宿主的副本
	// （参考 surface/presented 语义）。
	Surface   render.Surface
	Presented render.Surface
}

// newNativePanelRun 返回参考的原生面板默认值：待绘制、待呈现。
func newNativePanelRun() NativePanelRun {
	return NativePanelRun{Dirty: true, NeedsPresent: true}
}

// Mode 返回面板模式（0/50/51/52）。
func (n *NativePanelRun) Mode() int {
	if n.Date != nil {
		return nnnruntime.DateMode
	}
	if n.Area != nil {
		return n.Area.State().Mode
	}
	return 0
}

// Available 报告面板是否已打开。
func (n *NativePanelRun) Available() bool { return n.Mode() != 0 }

// output 返回当前帧的面板输出。日期卡与地图/结果使用同一份 Output 形状。
func (n *NativePanelRun) output() panel.Output {
	if n.Date != nil {
		return datePanelOutput(n.Date.Render())
	}
	if n.Area != nil {
		return n.Area.Render()
	}
	return panel.Output{}
}

// datePanelOutput 把 runtime 的日期卡绘制记录转成面板记录。
func datePanelOutput(out nnnruntime.DateOutput) panel.Output {
	result := panel.Output{
		Mode:         out.Mode,
		BlackPercent: out.BlackPercent,
		Finished:     out.Finished,
		Blits:        make([]panel.Blit, 0, len(out.Blits)),
	}
	for _, b := range out.Blits {
		result.Blits = append(result.Blits, panel.Blit{
			Asset: b.Asset, X: b.X, Y: b.Y, SourceX: b.SX, SourceY: b.SY,
			Width: b.W, Height: b.H, Alpha: true, OpacityPercent: 100,
		})
	}
	return result
}

// nativePanelVariables 是参考 native_panel_variables 的移植：变量名按
// CP932 折叠后查表；locals 非空且不是系统变量时优先读本地变量表。
func (s *Session) nativePanelVariables(locals *[VariableCount]script.Value) panel.ReadVariable {
	return func(name string) (int32, bool) {
		id := s.variableID(name)
		if id >= script.Word(VariableCount) {
			return 0, false
		}
		if locals != nil && !s.systemVariable(id) {
			return (*locals)[id], true
		}
		return s.GetVarData(id), true
	}
}

// nativeHit 报告资产像素是否不透明。参考在缺图时抛异常；这里只警告并
// 当作未命中，保证损坏的资源不会让会话崩溃。
func (s *Session) nativeHit(name string, x, y int) bool {
	art, err := s.assets.Image(name, false)
	if err != nil || art == nil {
		s.warn("Missing native panel image: " + name)
		return false
	}
	sx := int64(x) - int64(art.ContentX)
	sy := int64(y) - int64(art.ContentY)
	if sx < 0 || sy < 0 || sx >= int64(art.Width) || sy >= int64(art.Height) || len(art.RGBA) == 0 {
		return false
	}
	offset := (int(sy)*art.PixelWidth() + int(sx)) * 4
	if offset < 0 || offset+4 > len(art.RGBA) {
		return false
	}
	pixel := art.RGBA[offset:]
	if art.HasMask {
		return pixel[3] != 0
	}
	return pixel[0] != art.RGBA[0] || pixel[1] != art.RGBA[1] || pixel[2] != art.RGBA[2]
}

// paintNativePanel 把面板绘制记录画进 Surface。参考的 paint_native_panel
// 只在 dirty 时重画，并把结果标记为待呈现。
func (s *Session) paintNativePanel(run *NativePanelRun) {
	if run == nil || !run.Available() || !run.Dirty || s.renderer == nil {
		return
	}
	out := run.output()
	width, height := s.renderer.Width(), s.renderer.Height()
	painted := render.Surface{Width: width, Height: height, RGB: make([]byte, width*height*3)}
	for _, part := range out.Blits {
		art, err := s.assets.Image(part.Asset, false)
		if err != nil || art == nil {
			s.warn("Missing native panel image: " + part.Asset)
			continue
		}
		style := render.DefaultPictureStyle()
		style.Opacity = part.OpacityPercent
		style.Add = [3]int{part.AddRed, part.AddGreen, part.AddBlue}
		style.Alpha = part.Alpha && !part.Additive
		style.ColorKey = style.Alpha && !art.HasMask
		style.Additive = part.Additive
		switch {
		case part.Translucent:
			style.Blend = render.PicturePcTranslucent
		case part.AddRed != 0 || part.AddGreen != 0 || part.AddBlue != 0:
			style.Blend = render.PicturePcColorAdd
		default:
			style.Blend = render.PictureStandard
		}
		render.PaintTextureStyle(&painted, art,
			render.Rect{X: part.SourceX, Y: part.SourceY, Width: part.Width, Height: part.Height},
			render.Point{X: part.X, Y: part.Y}, style)
	}
	if out.BlackPercent != 0 {
		render.PaintRectangle(&painted, render.Rect{X: 0, Y: 0, Width: 800, Height: 600}, [3]int{}, out.BlackPercent)
	}
	run.Surface = painted
	run.Dirty = false
	run.NeedsPresent = true
}

// enterNativePanel 对应参考 enter_native_panel：用脚本变量与 EXT 内存
// 创建面板。失败时只警告并返回 false（参考会抛异常）。
func (s *Session) enterNativePanel(mode int, command script.Word, argumentCount uint32) bool {
	if !s.assignmentAvailable || s.hasUIMode {
		return false
	}
	candidate := newNativePanelRun()
	candidate.Memory = s.nativePanel.Memory
	candidate.PreviousMode = s.runtime.Mode()
	candidate.Command = command
	candidate.ArgumentCount = argumentCount
	if mode == nnnruntime.DateMode {
		if values, ok := nnnruntime.ReadDateValues(func(name string) (int, bool) {
			value, found := s.nativePanelVariables(nil)(name)
			return int(value), found
		}); ok {
			if card, created := nnnruntime.NewDateCard(values); created {
				candidate.Date = card
			}
		}
		candidate.Memory.Resume = false
	} else {
		if values, ok := panel.ReadAssignmentValues(s.nativePanelVariables(nil), s.assignmentSlowPattern); ok {
			if area, entered := panel.Enter(mode, values, candidate.Memory); entered {
				candidate.Area = area
			}
		}
		if candidate.Area != nil {
			candidate.Memory = candidate.Area.Memory()
		}
	}
	if !candidate.Available() {
		s.warn("Invalid native panel variables or extension state")
		return false
	}
	s.paintNativePanel(&candidate)
	s.location()
	s.nativePanel = candidate
	s.frame.Wait = WaitNativePanel
	s.frame.RemainingFrames = 0
	s.frame.HasSelection = false
	s.frame.Selection = script.ScriptSelection{}
	s.frame.HasModal = false
	s.frame.Modal = ScriptModal{}
	s.ClearSkipFlags()
	s.runtime.SetSkipActive(false)
	s.setMode(nnnruntime.RuntimeMode(mode))
	s.remainder = 0
	s.pacing.Clear()
	return true
}

// finishNativePanel 对应参考 after_present 里"最后一帧已经呈现"的收尾：
// 清空面板运行态（保留 EXT 内存），恢复调用者模式与输入。
func (s *Session) finishNativePanel() {
	memory := s.nativePanel.Memory
	mode := s.nativePanel.PreviousMode
	s.nativePanel = NativePanelRun{Memory: memory}
	if s.renderer != nil {
		s.renderer.SetPresentedSolid(0, 0, 0)
	}
	s.frame.Wait = WaitRunning
	s.frame.RemainingFrames = 0
	s.runtime.SetModeValue(mode)
	s.lastInput.Advance = false
	s.lastInput.Held = false
	s.lastInput.Choice = 0
	s.remainder = 0
	s.pacing.Clear()
}

// queueNativeInput 记录面板输入；没有面板或面板已暂停时忽略。
func (s *Session) queueNativeInput(x, y int, click, cancel bool, systemMode int) {
	if s.frame.Wait != WaitNativePanel || s.nativePanel.Paused {
		return
	}
	s.nativePanel.X = x
	s.nativePanel.Y = y
	if !click && !cancel && systemMode == 0 {
		return
	}
	if len(s.nativePanel.Input) >= 1024 {
		s.warn("Native panel input queue exceeds capacity")
		return
	}
	s.nativePanel.Input = append(s.nativePanel.Input, NativePanelInput{
		PointerX: x, PointerY: y, Click: click, Cancel: cancel, SystemMode: systemMode,
	})
}

// NativePanelInput 排队一次指针/点击/右键输入。坐标是原版 800x600 画布。
func (s *Session) NativePanelInput(x, y int, click, cancel bool) {
	s.queueNativeInput(x, y, click, cancel, 0)
}

// NativePanelMode 返回当前面板模式；0 表示没有面板。
func (s *Session) NativePanelMode() int { return s.nativePanel.Mode() }

// NativePanelCanSave 报告当前能否导出 PC 存档：等待面板、地图可保存且
// 没有待处理输入。
func (s *Session) NativePanelCanSave() bool {
	return s.frame.Wait == WaitNativePanel && s.nativePanel.Area != nil &&
		s.nativePanel.Area.CanSave() && len(s.nativePanel.Input) == 0
}

// RequestNativeMenu 请求打开系统菜单（5 读档/6 存档/12 配置/13 菜单）。
// 只有空闲的地图才能请求；请求作为一次 system-mode 输入排队。
func (s *Session) RequestNativeMenu(mode int) bool {
	if mode != 5 && mode != 6 && mode != 12 && mode != 13 {
		return false
	}
	if s.frame.Wait != WaitNativePanel || s.nativePanel.Paused || s.nativePanel.Area == nil ||
		!s.nativePanel.Area.CanOpenSystemMenu() || len(s.nativePanel.Input) != 0 {
		return false
	}
	s.queueNativeInput(s.nativePanel.X, s.nativePanel.Y, false, false, mode)
	return true
}

// TakeNativeMenu 取走面板请求的系统菜单模式；没有时为 0。
func (s *Session) TakeNativeMenu() int {
	menu := s.nativePanel.Menu
	s.nativePanel.Menu = 0
	return menu
}

// ResumeNativePanel 从系统菜单返回地图：用当前变量重新进入 51，
// 保留已有目的地与进入基线，跳过入场淡入。
func (s *Session) ResumeNativePanel() bool {
	if s.frame.Wait != WaitNativePanel || !s.nativePanel.Paused ||
		s.nativePanel.Mode() != panel.SelectionMode {
		return false
	}
	values, ok := panel.ReadAssignmentValues(s.nativePanelVariables(nil), s.assignmentSlowPattern)
	if !ok {
		s.warn("Invalid resumed native panel variables")
		return false
	}
	area, ok := panel.Enter(panel.SelectionMode, values, s.nativePanel.Memory)
	if !ok {
		s.warn("Invalid resumed native panel variables")
		return false
	}
	candidate := s.nativePanel
	candidate.Area = area
	candidate.Memory = area.Memory()
	candidate.Input = nil
	candidate.X, candidate.Y = -1, -1
	candidate.Paused = false
	candidate.Menu = 0
	candidate.Dirty = true
	s.paintNativePanel(&candidate)
	s.nativePanel = candidate
	s.lastInput.Advance = false
	s.lastInput.Held = false
	s.lastInput.Choice = 0
	s.remainder = 0
	s.pacing.Clear()
	s.setMode(nnnruntime.RuntimeMode(panel.SelectionMode))
	return true
}

// advanceNativePanel 推进面板动画并消费输入。每个原版帧最多消费一条
// 排队输入；写入变量、声音请求与系统模式都只产生一次。
func (s *Session) advanceNativePanel(frames uint32) {
	for i := uint32(0); i < frames && !s.nativePanel.Paused && !s.nativePanel.output().Finished; i++ {
		event := panel.Input{Frames: 1, PointerX: s.nativePanel.X, PointerY: s.nativePanel.Y}
		if len(s.nativePanel.Input) != 0 {
			queued := s.nativePanel.Input[0]
			s.nativePanel.Input = s.nativePanel.Input[1:]
			event.PointerX, event.PointerY = queued.PointerX, queued.PointerY
			event.Click, event.Cancel = queued.Click, queued.Cancel
			event.SystemMode = queued.SystemMode
		}
		var out panel.Output
		switch {
		case s.nativePanel.Date != nil:
			s.nativePanel.Date.Advance(nnnruntime.DateInput{Frames: 1, Click: event.Click, Confirm: event.Confirm})
			out = datePanelOutput(s.nativePanel.Date.Render())
		case s.nativePanel.Area != nil:
			out = s.nativePanel.Area.Advance(event, s.nativeHit)
			s.nativePanel.Memory = s.nativePanel.Area.Memory()
		default:
			return
		}
		for _, write := range out.Writes {
			id := s.variableID(write.Name)
			if id >= script.Word(VariableCount) {
				s.warn("Missing native panel result variable: " + write.Name)
				continue
			}
			s.SetVarData(id, write.Value)
		}
		for _, sound := range out.Sounds {
			if sound >= 0 {
				s.panelSounds = append(s.panelSounds, sound)
			}
		}
		if out.SystemMode != 0 {
			s.nativePanel.Menu = out.SystemMode
			s.nativePanel.Paused = true
			s.nativePanel.Input = nil
		}
		s.nativePanel.Dirty = true
	}
	s.paintNativePanel(&s.nativePanel)
}

// TakePanelSounds 取走面板请求的系统音效号（宿主负责映射资源）。
func (s *Session) TakePanelSounds() []int {
	if len(s.panelSounds) == 0 {
		return nil
	}
	out := s.panelSounds
	s.panelSounds = nil
	return out
}

// nativePanelState 是快照 ByteString 里的私有负载。
//
// 外层头字段（模式、命令、坐标、菜单、暂停）由 session_save.go 按原有
// 顺序编码；这里只保存无法从头部推导的面板内部状态。
type nativePanelState struct {
	Kind         int
	Memory       panel.AssignmentMemory
	Date         *nnnruntime.DateState
	Area         *panel.AssignmentState
	PreviousMode script.Value
	Input        []NativePanelInput
}

// encodeState 序列化面板内部状态；失败时返回 nil（快照写出方会拒绝）。
func (n *NativePanelRun) encodeState() []byte {
	state := nativePanelState{Memory: n.Memory, PreviousMode: n.PreviousMode, Input: n.Input}
	if n.Date != nil {
		saved := n.Date.State()
		state.Kind = 1
		state.Date = &saved
	}
	if n.Area != nil {
		saved := n.Area.State()
		state.Kind = 2
		state.Area = &saved
	}
	body, err := json.Marshal(state)
	if err != nil {
		return nil
	}
	return append([]byte(nativePanelStateMagic), body...)
}

// decodeState 校验并重建面板。mode 是外层头里的模式值，必须与负载一致。
func decodeNativePanelState(data []byte, mode int, command script.Word, argumentCount uint32,
	x, y, menu int, paused bool) (NativePanelRun, bool) {
	run := newNativePanelRun()
	if len(data) < len(nativePanelStateMagic) || string(data[:len(nativePanelStateMagic)]) != nativePanelStateMagic {
		return run, false
	}
	var state nativePanelState
	if err := json.Unmarshal(data[len(nativePanelStateMagic):], &state); err != nil {
		return run, false
	}
	if state.PreviousMode < 0 || state.PreviousMode > 255 || argumentCount > 65536 || len(state.Input) > 1024 {
		return run, false
	}
	for _, event := range state.Input {
		if event.SystemMode != 0 && event.SystemMode != 5 && event.SystemMode != 6 &&
			event.SystemMode != 12 && event.SystemMode != 13 {
			return run, false
		}
	}
	run.Memory = state.Memory
	run.PreviousMode = state.PreviousMode
	run.Command = command
	run.ArgumentCount = argumentCount
	run.X, run.Y, run.Menu, run.Paused = x, y, menu, paused
	run.Input = state.Input
	switch state.Kind {
	case 0:
		if mode != 0 || len(state.Input) != 0 {
			return run, false
		}
	case 1:
		if mode != nnnruntime.DateMode || state.Date == nil || state.Area != nil {
			return run, false
		}
		card, ok := nnnruntime.RestoreDateCard(*state.Date)
		if !ok {
			return run, false
		}
		run.Date = card
	case 2:
		if (mode != panel.SelectionMode && mode != panel.ResultMode) || state.Area == nil || state.Date != nil {
			return run, false
		}
		area, ok := panel.Restore(*state.Area)
		if !ok || area.Memory() != state.Memory {
			return run, false
		}
		run.Area = area
		run.Memory = area.Memory()
		if area.State().SystemDispatched != paused {
			return run, false
		}
	default:
		return run, false
	}
	if (paused || menu != 0) &&
		(mode != panel.SelectionMode || run.Area == nil || !run.Area.State().SystemDispatched) {
		return run, false
	}
	if menu != 0 && menu != 5 && menu != 6 && menu != 12 && menu != 13 {
		return run, false
	}
	return run, true
}
