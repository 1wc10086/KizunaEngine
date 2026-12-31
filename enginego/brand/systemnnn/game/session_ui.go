package game

// 本文件移植参考实现的"装饰性 UI 预览会话"（create_ui_preview 及其
// start/step/tick/reset/claim 家族）与 ui_mode 的会话状态。
//
// 为什么要独立会话：系统菜单、配置、鉴赏等界面的背景脚本有自己的
// VM、等待状态和随机数状态。它们与主剧情共用资源缓存和运行时快照，
// 但绝不能改写主剧情的脚本栈、变量、图层或 RuntimeContext。参考实现
// 用同一个 GameSession 类型加 ui_mode 字段实现；这里照做，并用
// RuntimeContext.Fork 深拷贝保证隔离。

import (
	"errors"
	"path/filepath"
	"strconv"
	"time"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

// NewUIPreview 建立一个装饰性 UI 预览会话。
//
// assetPeer 非 nil 时必须是与 root 相同的装饰性会话：两者共享同一套
// 已解码资源与归档索引（参考 create_ui_preview 的 peer 约束），调用方
// 负责串行访问这个缓存。预览会话不装载入口脚本，也不建立回想/立绘；
// 菜单脚本由 StartUIBackground/ResetUIBackground 装载。
func NewUIPreview(root string, options Options, assetPeer *Session) (*Session, error) {
	var assets *Assets
	if assetPeer != nil {
		if !assetPeer.decorativePreview {
			return nil, errors.New("UI asset peer must be a decorative session for the same game")
		}
		if filepath.Clean(assetPeer.root) != filepath.Clean(root) {
			return nil, errors.New("UI asset peer belongs to another game directory")
		}
		assets = assetPeer.assets
	}
	return newSession(root, options, true, assets)
}

// BindUIRuntime 接管主会话运行时的一个 fork。
//
// 参考实现里预览直接持有传入的 RuntimeContext，再靠 preview_state 比较
// 拒绝被菜单脚本改脏的候选；Go 端口在绑定这一刻就 Fork，系统变量、
// 模式、读取/鉴赏集合都是深拷贝，预览脚本无论怎么跑都改不到主会话。
// 绑定后立即用运行时里的 PreviewStoryState 播种变量。预览持有的是绑定
// 时刻的快照：主会话发布新故事后应重新 Bind。
func (s *Session) BindUIRuntime(runtime *nnnruntime.Context) error {
	if runtime == nil {
		return errors.New("UI runtime is nil")
	}
	if runtime == s.runtime {
		return nil
	}
	if filepath.Clean(runtime.Root()) != filepath.Clean(s.root) {
		return errors.New("UI runtime directory differs from the game directory")
	}
	s.runtime = runtime.Fork()
	// 完成度缓存按鉴赏表修订号失效；换了运行时后必须重算。
	s.cgRevision, s.sceneRevision = 0, 0
	s.cgHasRevision, s.sceneHasRevision = false, false
	s.seedUIStory()
	return nil
}

// SeedUIStory 用主会话发布的 PreviewStoryState 重播菜单变量。
//
// 有预览故事时整表复制（系统变量段清零），名字与替换表也一起带入；
// 没有时回到构造时的初始变量并重新同步全局名字。替换表显式复制，
// 否则菜单脚本改替换文本会穿透到主会话的切片。
func (s *Session) SeedUIStory() { s.seedUIStory() }

func (s *Session) seedUIStory() {
	if seed := s.runtime.PreviewStory(); seed != nil {
		s.vars = seed.Vars
		s.replacements = append([]string(nil), seed.Replacements...)
		s.surname, s.givenName = seed.Surname, seed.GivenName
		s.initialCalendar = false
	} else {
		s.vars = s.uiInitialVars
		s.replacements = nil
		s.syncRuntimeNames()
		s.initialCalendar = true
	}
}

// previewSeed 把当前故事快照交给预览会话：变量表、替换表与姓名。
// 系统变量段在参考实现里由 RuntimeContext 提供，快照里清零。
func (s *Session) previewSeed() *nnnruntime.PreviewStoryState {
	seed := &nnnruntime.PreviewStoryState{Vars: s.vars, Surname: s.surname, GivenName: s.givenName}
	for i := FirstSystemVariable; i < s.systemVariableEnd && i < len(seed.Vars); i++ {
		seed.Vars[i] = 0
	}
	seed.Replacements = append([]string(nil), s.replacements...)
	return seed
}

// publishPreviewStory 把主剧情快照发布到运行时，供 UI 预览播种。
//
// 装饰会话自己永远不发布；ui_mode 下（菜单背景）除非是外部模态，
// 也不发布，避免菜单脚本把半成品状态当成故事状态。
func (s *Session) publishPreviewStory(externalModal bool) {
	if !s.previewStoryDirty || s.decorativePreview || (s.hasUIMode && !externalModal) || s.replayActive() {
		return
	}
	s.runtime.SetPreviewStory(s.previewSeed())
	s.previewStoryDirty = false
}

// StartUIBackground 装载一个菜单背景脚本并把会话切到 ui_mode。
//
// entry 为空表示只保留模式（宿主显示静态背景图）。fresh 会重建图层合成器；
// 非 fresh 且脚本相同则是翻页重启：保留图层（菜单脚本用 MAE 复用背景），
// 只重置 VM 执行与等待。
func (s *Session) StartUIBackground(entry string, mode int, fresh bool) {
	if s.vm == nil || s.renderer == nil {
		s.warn("UI background requires a configured session")
		return
	}
	path := ""
	if entry != "" {
		path = "spt/" + scriptStem(entry) + ".spt"
	}
	restarting := path != "" && !fresh && s.hasUIMode && s.uiScript == path
	if path != "" && !s.vm.RestartRoot(path) {
		if status := s.vm.LoadFile(path, script.DefaultDecodeParameters()); !status.OK() {
			s.warn(path + ": " + status.Detail)
			// 脚本缺失时不 panic：丢掉半初始化的预览，宿主回到主画面。
			s.uiScript = ""
			s.hasUIMode = false
			s.hasUIClick = false
			return
		}
	}
	if (mode == int(nnnruntime.ModeOpening) || mode == int(nnnruntime.ModeTitle)) &&
		(!s.hasUIMode || s.uiMode != script.Value(mode) || fresh) {
		s.setPeriod(s.defaultPeriod)
	}
	if !restarting || s.uiMode != script.Value(mode) {
		s.pacing.Clear()
	}
	s.uiMode = script.Value(mode)
	s.hasUIMode = true
	if !restarting {
		s.hasUIClick = false
	}
	s.uiScript = path
	// CBackExecClass::ReStart 重置执行、DRAW 等待与 overlap 计数，但保留
	// 特效图层；菜单脚本用 MAE 复用这些图层，这里清空会丢背景。
	if fresh {
		width, height := s.renderer.Width(), s.renderer.Height()
		renderer, err := s.makeRenderer(width, height)
		if err != nil {
			s.warn("UI renderer: " + err.Error())
			return
		}
		s.renderer = renderer
	} else if !restarting {
		s.renderer.ClearAll()
	} else if s.renderer.Overlapping() {
		s.renderer.FinishOverlap()
	}
	scriptMouse := 0
	if restarting {
		scriptMouse = s.frame.ScriptMouse
	}
	s.frame = FrameState{Script: path, ScriptMouse: scriptMouse}
	s.drawRemaining = 0
	s.remainder = 0
	s.frame.Movie = 0
}

// ResetUIBackground 开始一次新的菜单访问：绑定运行时、重启脚本、播种变量。
//
// 与翻页重启不同，一次新访问必须丢掉旧图层、旧保存画面与旧输入状态；
// RestartRoot 仍保留已解码的脚本，所以只有脚本变化时才重新读盘。
func (s *Session) ResetUIBackground(entry string, mode int, runtime *nnnruntime.Context) {
	if runtime != nil {
		if err := s.BindUIRuntime(runtime); err != nil {
			s.warn(err.Error())
			return
		}
	}
	s.StartUIBackground(entry, mode, s.uiScript != "")
	if !s.hasUIMode {
		return
	}
	s.seedUIStory()
	s.layerVariables = [32]script.Value{}
	s.renameLayers = 0
	s.lastInput = InputState{}
	s.sampledClock = nil
	if s.seedFromClock {
		s.randomState = uint32(time.Now().Unix())
	} else {
		s.randomState = s.legacyRandomState
	}
	s.setPeriod(s.defaultPeriod)
	s.windowType, s.fontType, s.nextMessageSpeed, s.nextMessageEffect = 0, 0, 0, 0
	s.nextWindow = -1
	s.autoMessage, s.cannotClick, s.cannotSkip, s.optionOff = 0, 0, 0, 0
	s.choiceAppearRemaining = 0
	s.effectGate = false
	s.messageHasVoice = false
	s.messageVoiceMS, s.speakingMS = 0, 0
	s.beginLine(false, 0, 0, false)
	s.ClearSkipFlags()
}

// StepUIBackground 以固定帧数推进菜单背景，返回最新帧。
//
// loop 为 true 时脚本 END 后立即重启同一脚本（标题/循环背景）。
func (s *Session) StepUIBackground(input InputState, loop bool, frames uint32) FrameState {
	return s.advanceUIBackground(input, loop, frames, 0, false)
}

// TickUIBackground 按墙钟毫秒推进菜单背景；帧债由 FrameDebt 偿还，
// 每次更新最多推进 maxSkipFrameBackScript 帧。
func (s *Session) TickUIBackground(input InputState, loop bool, elapsedMS uint32) FrameState {
	return s.advanceUIBackground(input, loop, 0, elapsedMS, true)
}

// ResetFramePacing 清空帧债（切页/恢复时调用）。
func (s *Session) ResetFramePacing() { s.pacing.Clear() }

func (s *Session) advanceUIBackground(input InputState, loop bool, frames, elapsedMS uint32, timed bool) FrameState {
	if s.uiScript == "" {
		s.warn("No decorative script")
		return s.frame
	}
	period := s.period
	noSkip := s.runtime.NoSkipFrame()
	if timed {
		s.pacing.BeginFrame(elapsedMS, noSkip)
	}
	s.step(FrameTiming{}, input)
	if loop && s.frame.Wait == WaitEnded {
		s.StartUIBackground(s.uiScript, int(s.uiMode), false)
		s.step(FrameTiming{}, input)
	}
	// CBackExecClass 在等待到期后执行脚本，再推进特效并消耗一帧等待，
	// 进入等待的那一帧也算一帧。
	if s.frame.Wait == WaitError || s.frame.Wait == WaitEnded || s.frame.Wait == WaitModal {
		if timed {
			s.pacing.Clear()
		}
		return s.frame
	}
	wanted := 1
	if s.frame.Wait == WaitDraw {
		wanted = max(1, int(s.drawRemaining))
	} else if s.frame.Wait == WaitOverlap {
		wanted = max(1, int(s.renderer.OverlapRemaining()))
	}
	var ticks uint32
	if timed {
		maxFrames := s.maxBackgroundFrames
		if maxFrames == 0 {
			maxFrames = 1
		}
		ticks = uint32(s.pacing.RepayFrames(min(wanted, int(maxFrames))))
	} else {
		limit := uint32(1)
		if !noSkip && period == s.period {
			limit = max(1, frames)
		}
		ticks = uint32(min(wanted, int(limit)))
	}
	s.renderer.Advance(ticks, render.Point{X: s.lastInput.MouseX, Y: s.lastInput.MouseY})
	if s.frame.Wait == WaitDraw {
		s.drawRemaining -= min(s.drawRemaining, ticks)
		s.frame.RemainingFrames = s.drawRemaining
	}
	if s.frame.Wait == WaitOverlap {
		s.frame.RemainingFrames = s.renderer.OverlapRemaining()
		if !s.renderer.Overlapping() {
			s.frame.Wait = WaitRunning
		}
	}
	return s.frame
}

// SetUISavedScreen 保存一张菜单底图，供转场/特效读取。
//
// background 表示这张图作为背景而不是一次性 capture 使用。
func (s *Session) SetUISavedScreen(frame render.Surface, background bool) {
	if !s.hasUIMode {
		s.warn("Saved screen requires a decorative session")
		return
	}
	s.renderer.SavedScreen(frame, background)
}

// SetUIVariable 按原始字节变量名写入一个菜单变量。
func (s *Session) SetUIVariable(name string, value script.Value) {
	id, ok := s.ids[resource.FoldCP932(name)]
	if !ok {
		return
	}
	s.SetCalcuVarData(id, value)
}

// SetUIPlacePreview 把地点/物件预览页写进悬停变量并绑定预览图层。
//
// 参考实现从 ui_mode 对应的 SELECTPLACE/SELECTOBJECT 配置里取
// autoPicLayerTagN；没有这类配置时什么也不做。
func (s *Session) SetUIPlacePreview(place uint32) {
	tags := s.uiPreviewTags()
	if tags == nil {
		return
	}
	setup := (*PlaceConfig)(nil)
	if s.hasUIMode {
		setup = s.placeConfig(s.uiMode)
	}
	limit := ObjectLimit
	if setup != nil {
		limit = len(setup.Choices)
	}
	if place > uint32(limit) {
		return
	}
	hover := s.objectHover
	if setup != nil {
		hover = setup.Hover
	}
	s.SetVarData(hover, script.Value(place))
	suffix := strconv.Itoa(int(place))
	for i := 0; i < int(s.renderLayerCount); i++ {
		tag := tags[i]
		if tag == "" {
			continue
		}
		s.renderer.Bind(uint(i), s.texture(tag+suffix), true)
	}
}

// uiPreviewTags 返回当前 ui_mode 的自动预览图层标签表。
func (s *Session) uiPreviewTags() *[32]string {
	if !s.hasUIMode {
		return nil
	}
	if setup := s.placeConfig(s.uiMode); setup != nil {
		return &setup.Previews
	}
	if s.uiMode == script.Value(nnnruntime.ModeSelectObject) && s.objectConfig != "" {
		return &s.objectPreviews
	}
	return nil
}

// OpenModal 是宿主/菜单打开系统界面的入口。
//
// 与参考 open_modal 一致：装饰预览、结束/错误帧和菜单扩展变量关闭的
// 模式都拒绝；成功进入后把当前故事发布给 UI 预览（外部模态允许）。
func (s *Session) OpenModal(mode, backMode nnnruntime.RuntimeMode, fromTitle bool) bool {
	if s.decorativePreview || s.replayActive() || (fromTitle && s.frame.Wait == WaitModal) ||
		(!fromTitle && (s.frame.Wait == WaitEnded || s.frame.Wait == WaitError || !s.menuExtensionEnabled(mode))) {
		return false
	}
	back := backMode
	if fromTitle && mode == nnnruntime.ModeSelectChart {
		// 标题图表用预览故事构图；失败时不能留下半初始化的故事。
		if s.beginModal(mode, nil, &back, true) {
			return true
		}
		s.chartTitleStory = nil
		return false
	}
	if fromTitle {
		if seed := s.runtime.PreviewStory(); seed != nil {
			s.vars = seed.Vars
			s.replacements = append([]string(nil), seed.Replacements...)
			s.initialCalendar = false
			s.previewStoryDirty = true
		}
	}
	if !s.beginModal(mode, nil, &back, fromTitle) {
		return false
	}
	s.publishPreviewStory(true)
	return true
}
