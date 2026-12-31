package engine

import (
	"kizuna/enginego/brand/minori/stage"
	"kizuna/enginego/brand/minori/state"
	"kizuna/enginego/brand/minori/ui"
	"kizuna/enginego/core"
)

// refreshTitleAssets 重新探测标题/鉴赏素材。素材需求变化（例如通关后）
// 只在进入对应界面时发生，不需要每帧读图。
func (r *Runtime) refreshTitleAssets() {
	exists := func(name string) bool { return r.Vfs != nil && r.Vfs.Image(name) != nil }
	progress := r.Global.Progress.Values()
	hasProgress := state.HasRouteClear(progress)
	hasOp := state.Nonzero(progress["OP_CLEAR"])
	if r.Profile.EdenUI {
		hasProgress = state.Nonzero(progress["eden_D001"])
		hasOp = state.Nonzero(progress["eden_B006"])
	} else {
		if !hasProgress && state.HasAnyFlag(progress) && r.Vfs != nil {
			if r.endingFlags == nil {
				var facts []state.ScriptFacts
				for _,name := range r.Vfs.ScriptNames() {
					facts=append(facts,state.ScriptFactsFromIR(r.Vfs.ScriptUncached(name)))
				}
				r.endingFlags=state.EndingFlags(facts)
			}
			hasProgress=state.HasEndingFlag(progress,r.endingFlags)
		}
		hasOp=hasOp || hasProgress
	}
	memoriesUnlocked := !r.Profile.EdenUI || hasProgress
	family := r.uiFamily()
	r.titleHasOp, r.titleHasClear, r.memoriesUnlock = hasOp, hasProgress, memoriesUnlocked
	r.titleAssets = ResolveTitleAssets(exists, family, hasProgress, hasOp, memoriesUnlocked)
	hasFlashbacks := len(r.Scenes()) > 0
	r.memoriesAssets = ResolveMemoriesAssets(exists, family, r.Profile.EdenUI, hasFlashbacks)
}

func (r *Runtime) uiFamily() ui.UiFamily {
	return ui.UiFamilyOf(r.Profile.EdenUI, float32(r.Width), float32(r.Height))
}

// activeTitleItems 返回当前标题层应显示的菜单项。
func (r *Runtime) activeTitleItems() []core.TitleMenuItem {
	if r.routeActive || r.ask!=nil || r.confirm!=nil {
		// 路线选择期间由宿主选择肢接管，标题热区必须让位。
		return nil
	}
	switch r.Phase.Kind {
	case PhaseTitle:
		return TitleMenuItems(r.titleAssets, r.memoriesUnlock)
	case PhaseMemories:
		return MemoriesMenuItems(r.memoriesAssets, len(r.Scenes()) > 0)
	default:
		return nil
	}
}

// TitleMenu 实现 core.TitleMenuExposer。
func (r *Runtime) TitleMenu() []core.TitleMenuItem { return r.activeTitleItems() }

// moveTitleSelection 在可用项之间循环移动。
func (r *Runtime) moveTitleSelection(direction int) {
	items := r.activeTitleItems()
	if len(items) == 0 {
		return
	}
	index := r.Phase.TitleSelection
	if index < 0 || index >= len(items) {
		index = 0
	}
	for tries := 0; tries < len(items); tries++ {
		index = (index + direction + len(items)) % len(items)
		if items[index].Enabled {
			break
		}
	}
	r.Phase.TitleSelection = index
	r.Phase.TitleHover = index
}

// activateTitleIndex 提交当前项；禁用项不响应。
func (r *Runtime) activateTitleIndex(index int) {
	items := r.activeTitleItems()
	if index < 0 || index >= len(items) || !items[index].Enabled {
		return
	}
	_, _ = r.SelectTitleItem(items[index].Key)
}

// SelectTitleItem 实现 core.TitleMenuExposer。
func (r *Runtime) SelectTitleItem(key string) (core.Step, error) {
	switch r.Phase.Kind {
	case PhaseTitle:
		switch key {
		case "start":
			r.startNewGame()
			r.advance(0)
		case "load":
			r.OpenSaveLoadScreen(1, false)
		case "config":
			r.OpenConfigScreen()
			r.step = core.StepAwaitInput
		case "museum":
			r.Phase = Phase{Kind: PhaseMemories, TitleSelection: 0, TitleHover: -1}
			r.refreshTitleAssets()
			r.step = core.StepAwaitTitle
		case "quit":
			r.openConfirm(ui.SubdirConfirmExit)
		}
	case PhaseMemories:
		switch key {
		case "return":
			r.Phase = TitlePhase()
			r.Phase.TitleHover = -1
			r.refreshTitleAssets()
		case "movie":
			// 影片鉴赏直接用原版 memOp.sc；没有时回退 movie.sc。
			script := "memop.sc"
			if r.Vfs.Script(script) == nil {
				script = "movie.sc"
			}
			if r.Vfs.Script(script) != nil {
				r.Phase = Phase{Kind: PhaseGame}
				r.Scene = stage.NewScene()
				r.Host.Scene = r.Scene
				r.returnToMemories=true
				if err := r.restartVM(script); err != nil {
					r.lastErr = err.Error()
				}
			}
		case "snaps":
			r.OpenCgScreen()
		case "music":
			r.OpenMusicScreen()
		case "scene":
			if r.deriveRecallBoard()==nil || state.Nonzero(r.Global.Progress.Get("ALL_CLEAR")) || !r.openAsk(ui.SubdirAskKind{Tag:ui.SubdirAskRecall}) {
				r.OpenFlashbackScreen()
			}
		default:
			r.lastErr = "Minori: unsupported memories item " + key
		}
	}
	r.setStepFromVM()
	return r.step, nil
}

// HostRequest 是最近一次请求；供 session 的 State 使用。
func (r *Runtime) HostRequestState() (string, uint32) { return r.request, r.requestSerial }
