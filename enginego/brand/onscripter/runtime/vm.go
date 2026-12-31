package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"kizuna/enginego/brand/onscripter/layout"
	"kizuna/enginego/core"
)

// 本文件把 ONScripter 的阻塞式主循环接到 Kizuna 的 Run/Advance 模型，
// 并提供合成与状态查询的入口。

// 指针操作编号（与 wire 的 KzPointer 对应；runtime 保持独立常量）。
const (
	PointerMove            = 0
	PointerPress           = 1
	PointerRelease         = 2
	PointerTap             = 3
	PointerRightClick      = 4
	PointerCancelMapSelect = 5
	PointerDrag            = 6
	PointerCancelPress     = 7
)

// OpenGame 打开游戏：定位剧本、初始化画布，并准备解释器协程。
//
// 与原版 main() 的顺序一致：openScript -> init；executeLabel 在第一次
// Run/Start 时才启动（StartVM）。
func (e *Engine) OpenGame(dir string, extraDirs []string, cacheDir string) error {
	if dir == "" {
		return errors.New("onscripter: empty game directory")
	}
	script := layout.FindScript(dir)
	for _, extra := range extraDirs {
		if script != "" {
			break
		}
		script = layout.FindScript(extra)
	}
	if script == "" {
		return fmt.Errorf("onscripter: no script found under %s", dir)
	}

	// 以实际剧本所在目录为资源根。安装器的外层目录可能只有 Setup.exe。
	e.ArchivePath = filepath.Dir(script)
	saveDir := e.ArchivePath
	if cacheDir != "" {
		if test, err := os.CreateTemp(saveDir, ".kizuna-write-*"); err != nil {
			saveDir = filepath.Join(core.GameCacheDir(cacheDir, e.ArchivePath), "saves")
		} else {
			name := test.Name()
			test.Close()
			_ = os.Remove(name)
		}
	}
	e.SetSaveDir(saveDir)
	e.ApplyArgsFile()
	if e.OpenScript() != 0 {
		return fmt.Errorf("onscripter: could not open script %s", script)
	}
	// 原版同时写 sav/saveN.dat。使用最终生效的存档目录创建副本目录。
	_ = os.MkdirAll(filepath.Join(e.Script.SaveDir, "sav"), 0o755)
	if e.Script.ScreenWidth <= 0 || e.Script.ScreenHeight <= 0 {
		e.Script.ScreenWidth, e.Script.ScreenHeight = 640, 480
	}
	if e.Script.ScreenWidth > 8192 || e.Script.ScreenHeight > 8192 {
		return fmt.Errorf("onscripter: screen %dx%d exceeds safe limits", e.Script.ScreenWidth, e.Script.ScreenHeight)
	}
	if code := e.Init(); code != 0 {
		return errors.New("onscripter: engine initialization failed")
	}
	return nil
}

// StartVMIfNeeded 启动解释器并执行到第一次让出。
func (e *Engine) StartVMIfNeeded() core.Step {
	if e.Bridge.VMStarted {
		return e.Bridge.LastStep
	}
	if e.Bridge.Budget <= 0 {
		e.Bridge.Budget = 4096
	}
	e.StartVM()
	return e.waitStep()
}

// Run 执行脚本直到等待输入或预算用完。
func (e *Engine) Run(budget int) core.Step {
	e.Bridge.Budget = budget
	if !e.Bridge.VMStarted {
		if step := e.StartVMIfNeeded(); step == core.StepFinished || step == core.StepFaulted {
			return step
		}
	}
	return e.StepVM(HostEvent{Kind: HostTick})
}

// stepSequence 依次投递事件；最后一个事件处理完后返回让出状态。
// 中途 VM 结束时提前返回。
func (e *Engine) stepSequence(events ...HostEvent) core.Step {
	if !e.Bridge.VMStarted {
		if step := e.StartVMIfNeeded(); step == core.StepFinished || step == core.StepFaulted {
			return step
		}
	}
	var step core.Step
	for _, ev := range events {
		// 即使 VMDone 为真也交给 StepVM：它会取回缓冲里的最后一次让出，
		// 直接读 VMDone 会丢掉那个 step（旧实现的竞态）。
		step = e.StepVM(ev)
		if step == core.StepFinished || step == core.StepFaulted {
			return step
		}
	}
	return step
}

// Pointer 投递一次指针事件（op 为 Pointer* 常量）。
func (e *Engine) Pointer(op uint32, x, y int) core.Step {
	switch op {
	case PointerMove:
		return e.stepSequence(HostEvent{Kind: HostPointerMove, X: x, Y: y})
	case PointerPress:
		return e.stepSequence(HostEvent{Kind: HostPointerDown, X: x, Y: y, Button: 1})
	case PointerRelease:
		return e.stepSequence(HostEvent{Kind: HostPointerUp, X: x, Y: y, Button: 1})
	case PointerTap:
		return e.stepSequence(
			HostEvent{Kind: HostPointerDown, X: x, Y: y, Button: 1},
			HostEvent{Kind: HostPointerUp, X: x, Y: y, Button: 1})
	case PointerRightClick:
		return e.stepSequence(HostEvent{Kind: HostRightClick, X: x, Y: y, Button: 3})
	case PointerCancelPress:
		return e.stepSequence(HostEvent{Kind: HostCancelPress, X: x, Y: y})
	case PointerDrag:
		// 拖动由 session 换算成 Wheel（它保存上一个坐标）。
		return e.Bridge.LastStep
	}
	return e.Bridge.LastStep
}

// Advance 是"点击继续"：左键按下再抬起。
func (e *Engine) Advance() core.Step {
	x, y := e.LastMouseState.X, e.LastMouseState.Y
	return e.stepSequence(
		HostEvent{Kind: HostPointerDown, X: x, Y: y, Button: 1},
		HostEvent{Kind: HostPointerUp, X: x, Y: y, Button: 1})
}

// HandleReleaseAll 处理宿主进入后台时的全键释放。
func (e *Engine) HandleReleaseAll(pausedMS uint32) core.Step {
	return e.stepSequence(HostEvent{Kind: HostReleaseAll, PausedMS: pausedMS})
}

// Choose 处理选择肢点击（index 从 0 开始）。
func (e *Engine) Choose(index int) core.Step {
	return e.stepSequence(HostEvent{Kind: HostChoice, Choice: index})
}

// PressKey 投递按键（code 是 event.go 里的 Key* 常量）。
func (e *Engine) PressKey(code int) core.Step {
	return e.stepSequence(
		HostEvent{Kind: HostKeyDown, Key: code},
		HostEvent{Kind: HostKeyUp, Key: code})
}

// Wheel 投递滚轮事件。
func (e *Engine) Wheel(delta int) core.Step {
	return e.stepSequence(HostEvent{Kind: HostWheel, Wheel: delta})
}

// LoadSlot 从宿主槽位读档。
//
// 读档会替换整个脚本上下文，因此不能在旧调用栈里直接返回：
// 事件循环收到 HostLoadSlot 后抛出 vmRestart，这里再重建协程，
// 从存档里保存的脚本位置继续执行。
func (e *Engine) LoadSlot(slot int) core.Step {
	step := e.stepSequence(HostEvent{Kind: HostLoadSlot, Choice: slot})
	if e.Bridge.NeedsRestart {
		e.Bridge.NeedsRestart = false
		return e.Restart()
	}
	return step
}

// RestartVM 在以 LoadSaveFile 恢复的状态上重建解释器协程。
func (e *Engine) Restart() core.Step {
	e.Bridge.ResumeCh = make(chan HostEvent)
	e.Bridge.YieldCh = make(chan core.Step, 1)
	e.Bridge.ShutdownCh = make(chan struct{})
	e.Bridge.DoneCh = make(chan struct{})
	e.Bridge.VMStarted = false
	e.Bridge.VMDone = false
	e.Bridge.EventQueue = nil
	// 读档后不能保留读档前的点击/按下状态：select 之类的命令会先看
	// current_button_state.button，残留的 1 会让它立刻选中第一项。
	e.CurrentButtonState.Button = 0
	e.CurrentButtonState.DownFlag = false
	e.BtndownFlag = false
	e.ClickstrState = ClickNone
	// 原版读档后由外层 executeLabel 循环继续；新协程入口需要先取当前 token。
	e.ReadToken()
	return e.StartVMIfNeeded()
}

// FinishMovie 处理宿主影片播完：唤醒等待影片的脚本。
func (e *Engine) FinishMovie() core.Step {
	e.MoviePath = ""
	return e.stepSequence(HostEvent{Kind: HostMovieDone})
}

// NotifyAudioCompleted 由宿主在音频播完时调用。
func (e *Engine) NotifyAudioCompleted(channel uint32, voice bool) {
	e.NotifyAudioDone(channel, voice)
}

// ComposeFrame 把当前画面写进宿主缓冲，并重建当帧文字。
//
// 画布没有更新时宿主沿用已发布的位图，避免复制及重新解码整帧。
// 像素是 0xAARRGGBB，小端序内存即宿主需要的 BGRA。
func (e *Engine) ComposeFrame(dst unsafe.Pointer, n int) (bool, error) {
	surface := e.AccumulationSurface
	if surface == nil || surface.W <= 0 || surface.H <= 0 {
		return false, nil
	}
	size := surface.W * surface.H * 4
	if dst == nil || n < size {
		return false, fmt.Errorf("onscripter: compose buffer has %d bytes, need %d", n, size)
	}
	dirty := e.frameDirty
	if dirty {
		out := unsafe.Slice((*byte)(dst), size)
		src := unsafe.Slice((*byte)(unsafe.Pointer(&surface.Pix[0])), size)
		copy(out, src)
		e.frameDirty = false
	}

	e.FrameTextRuns = e.FrameTextRuns[:0]
	if e.DisplayMode&DisplayModeText != 0 && e.RefreshShadowTextMode&RefreshTextMode != 0 {
		e.FrameTextRuns = append(e.FrameTextRuns, e.TextRuns...)
	}
	if e.glyphs == nil {
		for bl := e.RootButtonLink.Next; bl != nil; bl = bl.Next {
			if bl.ShowFlag > 0 && bl.ShowFlag <= len(bl.Anim) {
				e.layoutAnimationText(bl.Anim[bl.ShowFlag-1], &e.FrameTextRuns)
			}
		}
	}
	if e.ShowDialogFlag {
		e.FrameTextRuns = append(e.FrameTextRuns, e.DialogTextRuns...)
	}
	return dirty, nil
}

// ComposedTextRuns 返回最近一次 ComposeFrame 的文字列表。
func (e *Engine) ComposedTextRuns() []core.TextRun {
	return e.FrameTextRuns
}

// TextState 对应 OpText 需要的当前对白状态。
func (e *Engine) TextState() core.TextState {
	var text string
	if e.CurrentPage != nil && len(e.CurrentPage.Text) > 0 {
		text = e.Script.DecodeText(e.CurrentPage.Text)
	}
	return core.TextState{Text: text, Awaiting: uint32(e.ClickstrState)}
}

// Choices 返回当前选择肢文本。
func (e *Engine) Choices() []core.Choice {
	out := make([]core.Choice, 0)
	counter := 0
	for link := e.RootSelectLink.Next; link != nil; link = link.Next {
		out = append(out, core.Choice{Name: e.Script.DecodeTextString(link.Text), Value: int32(counter)})
		counter++
	}
	return out
}

// State 返回当前引擎状态快照。
func (e *Engine) State() core.State {
	st := core.State{
		Bgm:                  e.MusicFileName,
		PC:                   uint32(max(0, e.Script.CurrentScript)),
		Animating:            e.EffectCounter > 0 && e.EffectCounter < e.EffectDuration,
		MessageWindowVisible: e.DisplayMode&DisplayModeText != 0,
		EngineMessageWindow:  e.DisplayMode&DisplayModeText != 0,
		BackLogActive:        e.SystemMenuMode == SystemLookback,
		SkipUnread:           e.KidokuskipFlag,
		CeaseSkip:            false,
	}
	if e.SystemMenuMode != SystemNull {
		st.HostRequest = ""
	}
	st.PlaybackModes = 0
	if e.SkipMode != 0 {
		st.PlaybackModes |= core.PlaybackModeSkip
	}
	if e.AutomodeFlag {
		st.PlaybackModes |= core.PlaybackModeAuto
	}
	if e.NextTime > e.Now() {
		st.WaitMs = uint32(e.NextTime - e.Now())
	}
	return st
}

// Audio 取走自上次调用以来产生的声音事件。
func (e *Engine) Audio() []core.AudioEvent {
	if len(e.AudioEvents) == 0 {
		return nil
	}
	out := e.AudioEvents
	e.AudioEvents = nil
	return out
}

// LastError 返回最近的致命错误文本。
func (e *Engine) LastError() string { return e.LastErrorText }

// Shutdown 停止解释器协程。
func (e *Engine) Shutdown() {
	if !e.Bridge.VMStarted {
		return
	}
	select {
	case <-e.Bridge.DoneCh:
		return
	default:
	}
	// StepVM 已经从 YieldCh 取走了当前 step；等待下一次让出会让
	// 正停在等待输入处的解释器收不到关闭信号。
	select {
	case <-e.Bridge.ShutdownCh:
	default:
		close(e.Bridge.ShutdownCh)
	}
	select {
	case <-e.Bridge.DoneCh:
	case <-time.After(200 * time.Millisecond):
	}
}
