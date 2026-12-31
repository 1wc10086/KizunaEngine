package runtime

import (
	"fmt"
	"time"

	"kizuna/enginego/core"
)

// timeAfterMS 是 time.After 的毫秒封装（单测可替换）。
func timeAfterMS(ms int) <-chan time.Time {
	return time.After(time.Duration(ms) * time.Millisecond)
}

// HostEventKind 是宿主注入引擎的离散事件。
//
// 原版从 SDL 事件队列取事件；移植后由 session 把 wire 上的指针/按键调用
// 转成这些事件。命名保持"输入语义"而不是 SDL 结构，便于事件处理函数移植。
type HostEventKind int

const (
	HostTick HostEventKind = iota
	HostPointerMove
	HostPointerDown
	HostPointerUp
	HostPointerTap
	HostRightClick
	HostWheel
	HostKeyDown
	HostKeyUp
	HostTextInput
	HostMovieDone
	HostNameInput
	HostYesNo
	HostChoice
	HostAudioDone
	HostReleaseAll
	HostCancelPress
	HostLoadSlot
	HostShutdown
)

// HostEvent 是一个宿主事件。
type HostEvent struct {
	Kind     HostEventKind
	X, Y     int
	Button   int // 1=左 2=中 3=右（SDL 约定）
	Key      int // SDL 键码风格的虚拟键
	Mod      int
	Wheel    int
	Text     string
	Yes      bool
	Choice   int
	Voice    bool
	Channel  uint32
	Serial   uint32
	PausedMS uint32
}

// HostBridge 是 VM 协程与宿主 API 之间的通道。
//
// 为什么用协程：ONScripter 的 waitEvent 是阻塞式调用，命令函数（clickWait、
// btnwait、effect、movie）在调用栈深处等输入。Go 没有续体，但一个专用
// goroutine + 两个无缓冲通道就能完整保留原版的调用栈语义，且每次交互只做
// 两次通道操作，不影响每帧合成性能。
type HostBridge struct {
	ResumeCh chan HostEvent
	YieldCh  chan core.Step
	// ShutdownCh 关闭后，卡在 yieldAndReceive 的 VM 协程会 panic 并退出；
	// DoneCh 在协程结束时关闭，供 Shutdown 同步等待。
	ShutdownCh chan struct{}
	DoneCh     chan struct{}

	// EventQueue 是"已经到达但还没被 waitEvent 处理"的事件。
	EventQueue []HostEvent

	// NowMS 是引擎时钟（毫秒）。宿主每 tick 推进 TickMS，
	// 由它计算动画与 wait 的超时，不直接读系统时钟。
	NowMS  int64
	TickMS int64

	// Budget 是本次 Run 剩余可执行的脚本行数；<=0 时在 ExecuteLabel
	// 的循环边界让出，避免一次 Run 跑完整章。
	Budget int

	VMStarted bool
	VMDone    bool
	LastStep  core.Step

	// TimerDeadline 是下一个定时器到期时间（原版 SDL_AddTimer）。
	TimerDeadline int64

	// Quit 由 end 命令设置；ExecuteLabel 看到后正常返回。
	Quit bool

	// Fault 记录 VM 协程里的 panic（FatalError 或真正的 bug）。
	Fault string
	// NeedsRestart 表示 VM 在读档后需要以新状态重启协程。
	NeedsRestart bool

	// PendingText 是 input 命令等待的宿主文本；PendingYesNo 同理。
	PendingText     string
	HasPendingText  bool
	PendingYesNo    bool
	HasPendingYesNo bool
}

// InitBridge 初始化通道。Engine 在构造时调用一次。
func (e *Engine) InitBridge() {
	e.Bridge = HostBridge{
		ResumeCh:   make(chan HostEvent),
		YieldCh:    make(chan core.Step, 1),
		ShutdownCh: make(chan struct{}),
		DoneCh:     make(chan struct{}),
		TickMS:     16,
		LastStep:   core.StepContinue,
	}
}

// PushHostEvent 把事件放进队列（内部产生的 break/timer 事件也走这里）。
func (e *Engine) PushHostEvent(ev HostEvent) {
	e.Bridge.EventQueue = append(e.Bridge.EventQueue, ev)
}

// PopHostEvent 取出最早的事件。
func (e *Engine) PopHostEvent() (HostEvent, bool) {
	if len(e.Bridge.EventQueue) == 0 {
		return HostEvent{}, false
	}
	ev := e.Bridge.EventQueue[0]
	e.Bridge.EventQueue = e.Bridge.EventQueue[1:]
	return ev, true
}

// vmShutdown 只用于让解释器协程退出，不会传到宿主。
type vmShutdown struct{}

func (vmShutdown) Error() string { return "onscripter: vm shutdown" }

// vmRestart 表示读档完成，调用栈已失效，需要在新的协程里从存档位置继续。
type vmRestart struct{}

func (vmRestart) Error() string { return "onscripter: vm restart" }

// yieldAndReceive 把当前让出原因交给宿主，并阻塞等待下一个事件。
//
// 这是 waitEvent 的唯一阻塞点：调用栈停在命令函数内部，恢复时原样继续。
// 会话关闭时 ShutdownCh 关闭，协程以 panic 退出，不会泄漏。
func (e *Engine) yieldAndReceive(step core.Step) HostEvent {
	e.Bridge.YieldCh <- step
	select {
	case ev := <-e.Bridge.ResumeCh:
		return ev
	case <-e.Bridge.ShutdownCh:
		panic(vmShutdown{})
	}
}

// StartVM 启动解释器协程（只启动一次）。
func (e *Engine) StartVM() {
	if e.Bridge.VMStarted {
		return
	}
	e.Bridge.VMStarted = true
	go func() {
		defer func() {
			// 顺序很重要：先把最后一次让出放进 YieldCh（容量 1），再关闭 DoneCh。
			// 反过来的话，等待方可能先看到 DoneCh、再取不到还没写入的 step。
			r := recover()
			e.Bridge.VMDone = true
			switch v := r.(type) {
			case nil:
				e.Bridge.YieldCh <- core.StepFinished
			case vmShutdown:
			case vmRestart:
				e.Bridge.NeedsRestart = true
			case *FatalError:
				e.Bridge.Fault = v.Message
				e.LastErrorText = v.Message
				e.Bridge.YieldCh <- core.StepFaulted
			default:
				e.Bridge.Fault = "onscripter: engine panic"
				e.LastErrorText = fmt.Sprint(v)
				core.Logf("onscripter: panic in VM: %v", v)
				e.Bridge.YieldCh <- core.StepFaulted
			}
			close(e.Bridge.DoneCh)
		}()
		e.ExecuteLabel()
	}()
}

// StepVM 把一个宿主事件交给 VM 并等待它下一次让出。
func (e *Engine) StepVM(ev HostEvent) core.Step {
	if !e.Bridge.VMStarted {
		if step := e.StartVMIfNeeded(); step == core.StepFinished || step == core.StepFaulted {
			return step
		}
	}
	// 协程可能已经退出，但最后一次让出还在 YieldCh 缓冲里：
	// 先确认 DoneCh，再把它取回来，否则最终 step 会永远丢失。
	select {
	case <-e.Bridge.DoneCh:
		return e.drainStep()
	default:
	}
	if e.Bridge.Budget <= 0 {
		e.Bridge.Budget = 4096
	}
	select {
	case e.Bridge.ResumeCh <- ev:
	case <-e.Bridge.DoneCh:
		return e.drainStep()
	}
	return e.waitStep()
}

// waitStep receives the state corresponding to the just-started or resumed VM.
// The initial yield must be consumed before sending the first host event.
func (e *Engine) waitStep() core.Step {
	select {
	case step := <-e.Bridge.YieldCh:
		e.Bridge.LastStep = step
		return step
	case <-e.Bridge.DoneCh:
		return e.drainStep()
	case <-timeAfterMS(4000):
		// VM 没能在预算内让出：视为卡死，避免整个播放页被一次 RPC 拖死。
		e.Bridge.Fault = "onscripter: vm did not yield"
		return core.StepFaulted
	}
}

// drainStep 取走协程退出前最后一次让出（YieldCh 有 1 格缓冲）。
func (e *Engine) drainStep() core.Step {
	select {
	case step := <-e.Bridge.YieldCh:
		e.Bridge.LastStep = step
		return step
	default:
		return e.Bridge.LastStep
	}
}

// StepForWait 根据 waitEvent 的等待位推导给宿主的 step。
func (e *Engine) StepForWait(count int) core.Step {
	switch {
	case e.MoviePath != "":
		return core.StepAwaitMovie
	case count == 0:
		// count==0 是纯粹的定时/动画等待。
		return core.StepWait
	case count&WaitButtonMode != 0:
		if len(e.SelectLinks()) > 0 {
			return core.StepAwaitChoice
		}
		return core.StepAwaitInput
	case count&WaitInputMode != 0:
		if e.Bridge.HasPendingText {
			return core.StepAwaitName
		}
		return core.StepAwaitInput
	case count&WaitTextMode != 0:
		return core.StepAwaitInput
	case count&WaitRclickMode != 0:
		return core.StepAwaitInput
	}
	return core.StepWait
}

// SelectLinks 返回当前选择肢文本（select 命令构建的链表）。
func (e *Engine) SelectLinks() []string {
	var out []string
	for link := e.RootSelectLink.Next; link != nil; link = link.Next {
		out = append(out, link.Text)
	}
	return out
}

// WaitTimerFrame 推进一帧动画并等待宿主的下一次 tick。
//
// 原版在 fade 循环里 waitEvent(WAIT_TIMER_MODE)；这里消费一个宿主事件：
// tick 推进时钟，其它事件（点击等）放回队列，避免在淡入淡出期间吞掉输入。
func (e *Engine) WaitTimerFrame() {
	for {
		ev := e.yieldAndReceive(core.StepWait)
		switch ev.Kind {
		case HostTick:
			e.Bridge.NowMS += int64(e.Bridge.TickMS)
			e.ProceedAnimation(e.Now())
			return
		case HostShutdown:
			panic(vmShutdown{})
		default:
			e.PushHostEvent(ev)
		}
	}
}
