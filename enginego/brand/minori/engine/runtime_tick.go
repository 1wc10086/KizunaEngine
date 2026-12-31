package engine

import (
	"math"
	"strconv"
	"kizuna/enginego/brand/minori/stage"
	"time"

	"kizuna/enginego/brand/minori/vm"
)

// TicksPerSecond 是 Minori 逻辑时钟的固定频率（参考 Scheduler::DEFAULT_TPS）。
const TicksPerSecond = 100

// maxTicksPerAdvance 防止宿主卡顿后一口气快进几十秒剧情。
const maxTicksPerAdvance = 16

// advance 按真实经过时间推进固定 100Hz 逻辑 tick。
//
// Kizuna 的播放 ticker 约 60Hz，而 Minori 脚本/动画按 100Hz 计时，
// 所以要累计余数而不是“一次调用算一帧”。少于一个 tick 的调用也至少推进
// 一次，保证点击后脚本立即执行一步（否则高刷屏上会出现点了没反应的一拍）。
func (r *Runtime) advance(delta time.Duration) {
	r.advanceClock(delta,true)
}

// advanceClock retains fractional time and pending ticks. Idle display frames
// below 10ms must not accelerate the script on a 120Hz screen.
func (r *Runtime) advanceClock(delta time.Duration,force bool) {
	if r.closed {
		return
	}
	now := time.Now()
	if delta <= 0 {
		delta = now.Sub(r.lastTick)
	}
	r.lastTick = now
	if delta < 0 {
		delta = 0
	}
	if delta > 250*time.Millisecond {
		delta = 250 * time.Millisecond
	}
	r.tickAccum += uint64(delta.Nanoseconds()) * TicksPerSecond
	ticks := int(r.tickAccum / uint64(time.Second))
	if ticks == 0 && force {
		ticks = 1
	}
	if ticks > maxTicksPerAdvance {
		ticks = maxTicksPerAdvance
	}
	if consumed := uint64(ticks)*uint64(time.Second); consumed <= r.tickAccum {
		r.tickAccum -= consumed
	} else {
		r.tickAccum = 0
	}
	for i := 0; i < ticks; i++ {
		r.tickOnce()
		if r.closed {
			return
		}
	}
	r.setStepFromVM()
}

// TickN 是测试与确定性回放用的显式 tick。
func (r *Runtime) TickN(n int) {
	for i := 0; i < n && !r.closed; i++ {
		r.tickOnce()
	}
	r.setStepFromVM()
}

func (r *Runtime) tickOnce() {
	if r.closed {
		return
	}
	r.frameNo++
	if r.titleFade<255 { r.titleFade=min(r.titleFade+10,255) }
	if r.routeUI!=nil { r.routeUI.Tick() }
	r.sideMenu.Tick(r.sideMenuAllowed())
	if r.nativeCornerMenu {
		r.cornerMenu.Tick(r.Phase.Kind==PhaseGame && !r.backlogOpen && !r.gameMenuActive && r.confirm==nil && r.gameMenuAllowed(),r.vmFlag("prohibitSaveLoad"),float32(r.cursorX)-(r.screenW()-1024),float32(r.cursorY)-(r.screenH()-640))
		if r.Scene!=nil { r.Scene.MsgTypePaused=r.cornerMenu.CornerPause && r.Scene.Message!=nil && !r.Scene.Message.Done() }
	}
	if r.Scene != nil {
		r.Scene.Skipping = (r.skip || r.ctrlHeld) && (r.VM==nil || !r.VM.PragmaEnabled("disable_control"))
		r.Scene.Tick()
		r.syncStageEffects()
	}
	switch r.Phase.Kind {
	case PhaseGame:
		r.backlogTick()
		if !r.backlogOpen && !r.gameMenuActive && r.confirm==nil && r.ask==nil {
			r.tickGame()
		}
	case PhaseCgGallery:
		r.CgScreenTick()
	case PhaseMusicMenu:
		r.MusicScreenTick()
	case PhaseFlashbackMenu:
		r.FlashbackScreenTick()
	case PhaseConfig:
		r.ConfigScreenTick()
	case PhaseSaveLoad:
		r.SaveLoadScreenTick()
	case PhaseTitle, PhaseMemories:
		// 标题只需要更新时间驱动的淡入；菜单由 Flutter 层处理。
	}
	r.tickStageAnimations()
	r.syncLayerMovies()
	if r.VM != nil {
		r.setStepFromVM()
	}
	r.flushPendingAudio()
	// 每 5 秒合并写一次全局状态，避免滑杆/已读标记逐帧写盘。
	if r.frameNo%500 == 0 && r.Global != nil {
		r.snapshotProgress()
		if err := r.Global.Save(false); err != nil {
			r.lastErr = err.Error()
		}
	}
}

func (r *Runtime) tickGame() {
	if r.VM == nil {
		return
	}
	if r.Scene != nil && r.Scene.RuntimeError != nil { return }
	if r.Vfs != nil && r.Vfs.LocalizationError() != "" { return }
	if r.movieActive {
		// 影片由宿主播放；在它结束前脚本必须停住，否则后面的对白会被
		// 同一轮执行掉。
		return
	}
	if r.movieFailed {
		r.movieFailed=false
		r.VM.AdvanceInput()
	}
	st := r.VM.State()
	if st.Is(vm.RunStateWaitScroll) && (r.Scene == nil || r.Scene.Scroll == nil) {
		r.VM.AdvanceScroll()
	}
	if st.Is(vm.RunStateWaitShake) && (r.Scene == nil || r.Scene.Shake == nil) {
		r.VM.AdvanceShake()
	}
	skipping := (r.skip || r.ctrlHeld) && !r.VM.PragmaEnabled("disable_control")
	if skipping && r.Scene!=nil {
		r.Scene.FinishTransition()
		r.Scene.FinishScroll()
		r.Scene.FinishShake()
	}
	if r.auto && !skipping && r.VM.State().Is(vm.RunStateAwaitInput) {
		msg:=r.Scene.Message
		if msg==nil || msg.Done() || msg.Paused() {
			r.autoTicks++
			if r.autoTicks>=uint32(min(max(r.Settings.MessageSpeedAutoPlay,0),100)*10) {
				r.autoTicks=0
				if msg!=nil && msg.Paused() { msg.RevealAll() } else {
					if r.Settings.StopVoiceAtNext!=0 { r.Host.Audio.StopVoice() }
					r.VM.AdvanceInput()
				}
			}
		} else { r.autoTicks=0 }
	} else { r.autoTicks=0 }
	r.VM.Tick()
	for guard := 0; guard < 10000; guard++ {
		st = r.VM.State()
		if !st.Is(vm.RunStateRunning) {
			break
		}
		if r.Scene != nil && (r.Scene.ActiveTr != nil ||
			(r.Scene.Rotation != nil && r.Scene.Rotation.Waiting)) {
			break
		}
		step := r.VM.Step()
		r.snapshotProgress()
		if r.Scene != nil && r.Scene.RuntimeError != nil { r.Host.Audio.StopAll(); return }
		switch step.Tag {
		case vm.StepContinue, vm.StepJumped, vm.StepChain:
			continue
		case vm.StepEnded:
			r.scriptEnded()
			return
		default:
			// 停在等待/选项/消息上。
			guard = 10000
		}
	}
	if skipping && (r.VM.State().Is(vm.RunStateAwaitInput) || r.VM.State().Is(vm.RunStateAwaitAutoMessage)) {
		msg := r.Scene.Message
		// SKIP 模式遇到未读文本停下（原版默认）；按住 Ctrl 的快进则一律跳过。
		if !r.ctrlHeld && msg != nil && !msg.IsRead {
			r.skip = false
		} else if msg != nil && !msg.Done() {
			msg.RevealAll()
		} else {
			r.VM.AdvanceInput()
		}
	}
	r.choices = nil
	if st := r.VM.State(); st.Is(vm.RunStateAwaitSelect) {
		r.choices = append(r.choices, st.Choices...)
		if r.selectHover < 0 && len(r.choices) > 0 {
			r.selectHover = 0
		}
	}
}

// handleAction 是输入归一化后的分派点。
func (r *Runtime) handleAction(a Action) {
	if r.ask!=nil || r.confirm!=nil {
		if a.Kind==ActionCancel || a.Kind==ActionRightClick { r.ask=nil;r.confirm=nil }
		if a.Kind==ActionAdvance {
			if r.ask!=nil { r.askChosen(0) } else if r.confirm!=nil { r.completeConfirm(true) }
		}
		return
	}
	if r.backlogOpen {
		r.BacklogScreenKey(a.Kind)
		return
	}
	if r.Phase.Kind == PhaseSaveLoad {
		if r.SaveLoadScreenKey(a.Kind) {
			return
		}
	}
	switch r.Phase.Kind {
	case PhaseCgGallery, PhaseMusicMenu, PhaseFlashbackMenu, PhaseConfig:
		// 模态子页优先；Pointer 已经直接处理过原始 op，这里只补键盘/推进键。
		switch a.Kind {
		case ActionCancel:
			r.screenPointer(5, r.cursorX, r.cursorY)
		case ActionAdvance:
			r.screenPointer(3, r.cursorX, r.cursorY)
		}
		return
	}
	if r.handleGameMenuAction(a) {
		return
	}
	if r.routeActive {
		switch a.Kind {
		case ActionUp, ActionLeft:
			r.moveRouteSelection(-1)
		case ActionDown, ActionRight:
			r.moveRouteSelection(1)
		case ActionAdvance:
			r.chooseRoute(r.routeHover)
		case ActionCancel:
			r.cancelRoute()
		}
		return
	}
	if r.Phase.Kind == PhaseGame && r.VM != nil && r.VM.State().Is(vm.RunStateAwaitSelect) {
		switch a.Kind {
		case ActionMouseMove:
			r.selectHover = r.selectIndexAt(a.X, a.Y)
			return
		case ActionClick:
			r.selectPressed = r.selectIndexAt(a.X, a.Y)
			return
		case ActionMouseRelease:
			hit := r.selectIndexAt(a.X, a.Y)
			if hit >= 0 && hit == r.selectPressed {
				r.chooseSelect(hit)
			}
			return
		case ActionUp:
			r.moveSelect(-1)
			return
		case ActionDown:
			r.moveSelect(1)
			return
		case ActionAdvance:
			if r.selectHover >= 0 {
				r.chooseSelect(r.selectHover)
			}
			return
		}
	}
	switch a.Kind {
	case ActionNone:
		return
	case ActionQuickSave:
		if r.Phase.Kind==PhaseGame { if err:=r.Save(1,"");err!=nil { r.lastErr=err.Error() } }
		return
	case ActionQuickLoad:
		if _,err:=r.Load(1);err!=nil { r.lastErr=err.Error() }
		return
	case ActionCtrlHeld:
		r.ctrlHeld = a.Held
		r.skip = a.Held
		return
	case ActionMouseMove:
		r.cursorX, r.cursorY = int32(a.X), int32(a.Y)
		if r.Phase.Kind == PhaseTitle || r.Phase.Kind == PhaseMemories {
			items := r.activeTitleItems()
			r.Phase.TitleHover = -1
			for i := range items {
				if items[i].Enabled && a.X >= float32(items[i].X) && a.X < float32(items[i].X+int32(items[i].Width)) &&
					a.Y >= float32(items[i].Y) && a.Y < float32(items[i].Y+int32(items[i].Height)) {
					r.Phase.TitleHover = i
					break
				}
			}
		}
		return
	case ActionToggleMessagePanel:
		if r.Phase.Kind == PhaseGame {
			r.messageHidden = !r.messageHidden
		} else if r.Phase.Kind == PhaseTitle || r.Phase.Kind == PhaseMemories {
			r.activateTitleIndex(r.Phase.TitleSelection)
		}
		return
	case ActionUp:
		if r.Phase.Kind == PhaseTitle || r.Phase.Kind == PhaseMemories {
			r.moveTitleSelection(-1)
		}
		return
	case ActionDown:
		if r.Phase.Kind == PhaseTitle || r.Phase.Kind == PhaseMemories {
			r.moveTitleSelection(1)
		}
		return
	case ActionLeft:
		if r.Phase.Kind == PhaseTitle || r.Phase.Kind == PhaseMemories {
			r.moveTitleSelection(-1)
		}
		return
	case ActionRight:
		if r.Phase.Kind == PhaseTitle || r.Phase.Kind == PhaseMemories {
			r.moveTitleSelection(1)
		}
		return
	case ActionCancel:
		if r.Phase.Kind == PhaseTitle {
			r.requestHost("exit")
		} else if r.Phase.Kind == PhaseMemories {
			r.Phase = TitlePhase()
			r.refreshTitleAssets()
		} else if r.Phase.Kind == PhaseGame {
			r.openGameMenu()
		}
		return
	case ActionRightClick:
		if r.Phase.Kind == PhaseGame {
			r.openGameMenu()
		}
		return
	case ActionAdvance, ActionClick:
		switch r.Phase.Kind {
		case PhaseTitle, PhaseMemories:
			r.activateTitleIndex(r.Phase.TitleSelection)
		case PhaseGame:
			r.gameAdvance()
		}
		return
	case ActionMouseRelease:
		return
	}
}

// gameAdvance 复刻参考 game_advance_click 的优先级：影片 → 转场 → 卷轴 →
// 震屏 → 面板淡变 → 打字机 → VM 推进。
func (r *Runtime) gameAdvance() {
	if r.VM!=nil && r.VM.PragmaEnabled("disable_control") && !r.movieActive { return }
	if r.movieActive {
		if r.movie.SkipAllowed {
			if r.VM != nil {
				r.VM.MarkMovieInterrupted()
			}
			r.finishMovie()
		}
		return
	}
	if r.Scene != nil {
		if r.Scene.ActiveTr != nil {
			r.Scene.FinishTransition()
			return
		}
		if r.Scene.Scroll != nil {
			r.Scene.FinishScroll()
			if r.VM != nil && r.VM.State().Is(vm.RunStateWaitScroll) {
				r.VM.AdvanceScroll()
			}
			return
		}
		if r.Scene.Shake != nil {
			if r.Scene.ShakeClickSkippable() {
				r.Scene.FinishShake()
				if r.VM != nil && r.VM.State().Is(vm.RunStateWaitShake) {
					r.VM.AdvanceShake()
				}
			}
			return
		}
		if r.Scene.PanelTr != nil {
			r.Scene.FinishPanelTransition()
			if r.VM != nil && r.VM.State().Is(vm.RunStateWaitFrames) {
				r.VM.Pump(math.MaxUint32)
			}
			return
		}
		if msg := r.Scene.Message; msg != nil && !msg.Done() {
			msg.RevealAll()
			return
		}
	}
	if r.VM != nil {
		if r.Settings.StopVoiceAtNext!=0 { r.Host.Audio.StopVoice() }
		r.VM.AdvanceInput()
	}
}

func (r *Runtime) flushPendingAudio() {
	if r.Host == nil || r.Host.Audio == nil {
		return
	}
	for _, cmd := range r.Host.Audio.Drain() {
		r.audioPending = append(r.audioPending, r.materializeAudio(cmd)...)
	}
}


// Stage effects can emit sounds and script-visible time independently of VM
// instruction dispatch. Drain these after each stage tick, before the script
// reads finderCounter or issues another command.
func (r *Runtime) syncStageEffects() {
	if r.Scene==nil || r.Host==nil || r.Host.Audio==nil || r.Settings==nil { return }
	for _,name:=range r.Scene.PendingSounds {
		r.Host.Audio.push(AudioCommand{Kind:AudioSE,Name:name,Channel:15,Volume:float64(r.Settings.VolumeSE)/100,Muted:r.Settings.MuteSE})
	}
	r.Scene.PendingSounds=nil
	if r.VM!=nil && r.Scene.Frame==stage.FinderFrame {
		seconds:=r.Scene.Finder.Seconds()
		if seconds!=r.Scene.FinderWritten {
			r.VM.SetLocal("finderCounter",strconv.FormatInt(seconds,10))
			r.VM.SetSystem("frameParam",strconv.FormatInt(r.Scene.Finder.Centis,10))
			r.Scene.FinderWritten=seconds
		}
	}
}
