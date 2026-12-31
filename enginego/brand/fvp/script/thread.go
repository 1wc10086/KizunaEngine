package script

import "fmt"

// ThreadRequestKind 是线程请求队列的元素种类，对照 Rust thread_wrapper 的
// ThreadRequest 变体（声明顺序一致）。
type ThreadRequestKind int

const (
	// RequestStart：Start(id, addr)，启动/重启线程。
	RequestStart ThreadRequestKind = iota
	// RequestWait：Wait(ms)，令当前线程等待。
	RequestWait
	// RequestDissolveWait：DissolveWait()，等溶解结束。
	RequestDissolveWait
	// RequestSleep：Sleep(ms)，已废弃的睡眠请求。
	RequestSleep
	// RequestRaise：Raise(time)，唤醒满足怪癖条件的睡眠线程。
	RequestRaise
	// RequestNext：Next()，当前线程让出本帧。
	RequestNext
	// RequestTextWait：TextWait(id)。
	RequestTextWait
	// RequestTextResume：TextResume(id)。
	RequestTextResume
	// RequestExit：Exit(Option<id>)，HasID=false 表示 None（当前线程，Runner 语义下）。
	RequestExit
	// RequestShouldBreak：ShouldBreak()，中断当前上下文并置全局 BreakAll。
	RequestShouldBreak
)

// ThreadRequest 是一次线程请求。字段按种类取用：Start 用 ID+Addr，
// Wait/Sleep/Raise 用 Time，TextWait/TextResume/Exit 用 ID（Exit 的 HasID 区分
// None 与 Some(id)），其余种类无负载。
type ThreadRequest struct {
	Kind  ThreadRequestKind
	ID    uint32
	Addr  uint32
	Time  uint32
	HasID bool
}

// ThreadManager 管理 32 个 Context，对照 Rust thread_manager。
type ThreadManager struct {
	Contexts  []*Context
	CurrentID uint32
	BreakAll  bool

	globals *GlobalStore
}

// NewThreadManager 建 32 个空上下文（id 0..31，均未启动）。
func NewThreadManager(globals *GlobalStore) *ThreadManager {
	tm := &ThreadManager{globals: globals, Contexts: make([]*Context, 32)}
	for i := range tm.Contexts {
		tm.Contexts[i] = NewContext(0, uint32(i), globals)
	}
	return tm
}

func (tm *ThreadManager) contextAt(id uint32) *Context {
	if tm == nil || int(id) >= len(tm.Contexts) {
		return nil
	}
	return tm.Contexts[id]
}

func (tm *ThreadManager) currentContext() *Context {
	if tm == nil {
		return nil
	}
	return tm.contextAt(tm.CurrentID)
}

// Context 取 id 号上下文；越界返回 nil。
func (tm *ThreadManager) Context(id uint32) *Context { return tm.contextAt(id) }

// Status 取 id 号上下文的状态位；越界为 ThreadNone。
func (tm *ThreadManager) Status(id uint32) ThreadState {
	if ctx := tm.contextAt(id); ctx != nil {
		return ctx.State
	}
	return ThreadNone
}

// StartMain 启动主线程（id 0）到 entry。
func (tm *ThreadManager) StartMain(entry uint32) { tm.ThreadStart(0, entry) }

// ThreadStart 启动线程 id 到 addr。id==0 时先把 32 个上下文全重置为
// None+ShouldBreak 并清 BreakAll（Rust thread_start 的重启主线程分支），
// 然后把目标槽换成以 addr 起步、状态 Running 的新上下文。
func (tm *ThreadManager) ThreadStart(id, addr uint32) {
	if tm == nil {
		return
	}
	if id == 0 {
		tm.BreakAll = false
		for i := range tm.Contexts {
			ctx := NewContext(0, uint32(i), tm.globals)
			ctx.State = ThreadNone
			ctx.ShouldBreak = true
			tm.Contexts[i] = ctx
		}
	}
	if int(id) >= len(tm.Contexts) {
		return
	}
	ctx := NewContext(addr, id, tm.globals)
	ctx.State = ThreadRunning
	tm.Contexts[id] = ctx
}

// ThreadWait 令当前线程进入 WAIT：记等待毫秒、请求本帧中断、
// 状态置 Wait 并清 Running。
func (tm *ThreadManager) ThreadWait(ms uint32) {
	ctx := tm.currentContext()
	if ctx == nil {
		return
	}
	ctx.ShouldBreak = true
	ctx.WaitMS = uint64(ms)
	ctx.State = ctx.State.With(ThreadWait).Without(ThreadRunning)
}

// ThreadDissolveWait 令当前线程等溶解完成：置 DissolveWait、清 Running。
func (tm *ThreadManager) ThreadDissolveWait() {
	ctx := tm.currentContext()
	if ctx == nil {
		return
	}
	ctx.ShouldBreak = true
	ctx.State = ctx.State.With(ThreadDissolveWait).Without(ThreadRunning)
}

// ThreadSleep 令当前线程进入 SLEEP：记睡眠毫秒、置 Sleep 并清 Running。
func (tm *ThreadManager) ThreadSleep(ms uint32) {
	ctx := tm.currentContext()
	if ctx == nil {
		return
	}
	ctx.ShouldBreak = true
	ctx.SleepMS = uint64(ms)
	ctx.State = ctx.State.With(ThreadSleep).Without(ThreadRunning)
}

// ThreadRaise 遍历全部线程：状态含 Sleep 且 WaitMS==time 者清 Sleep 并置 Running。
// 条件里的“比对等的是等待时间而非睡眠时间”是 Rust 原文怪癖（注释自承 wtf），保留。
func (tm *ThreadManager) ThreadRaise(time uint32) {
	if tm == nil {
		return
	}
	for _, ctx := range tm.Contexts {
		if ctx != nil && ctx.State.Has(ThreadSleep) && ctx.WaitMS == uint64(time) {
			ctx.State = ctx.State.Without(ThreadSleep).With(ThreadRunning)
		}
	}
}

// ThreadNext 只令当前线程在本帧中断（让出时间片）。
func (tm *ThreadManager) ThreadNext() {
	if ctx := tm.currentContext(); ctx != nil {
		ctx.ShouldBreak = true
	}
}

// ThreadExit 退出线程：hasID=false 时目标为 CurrentID。目标 id==0 时把 32 个
// 上下文全重置为 None+ShouldBreak 并置 BreakAll；否则只重置目标槽。
func (tm *ThreadManager) ThreadExit(id uint32, hasID bool) {
	if tm == nil {
		return
	}
	if !hasID {
		id = tm.CurrentID
	}
	if id == 0 {
		for i := range tm.Contexts {
			ctx := NewContext(0, uint32(i), tm.globals)
			ctx.State = ThreadNone
			ctx.ShouldBreak = true
			tm.Contexts[i] = ctx
		}
		tm.BreakAll = true
		return
	}
	if int(id) >= len(tm.Contexts) {
		return
	}
	ctx := NewContext(0, id, tm.globals)
	ctx.State = ThreadNone
	ctx.ShouldBreak = true
	tm.Contexts[id] = ctx
}

// SetTextWait 给线程 id 置 Text 位并清 Running（Rust run_one_context 的 TextWait 分支）。
func (tm *ThreadManager) SetTextWait(id uint32) {
	if ctx := tm.contextAt(id); ctx != nil {
		ctx.State = ctx.State.With(ThreadText).Without(ThreadRunning)
	}
}

// TextResume 恢复因文本等待而停的线程：仅当含 Text 位时清 Text 并置 Running。
func (tm *ThreadManager) TextResume(id uint32) {
	ctx := tm.contextAt(id)
	if ctx == nil {
		return
	}
	if ctx.State.Has(ThreadText) {
		ctx.State = ctx.State.Without(ThreadText).With(ThreadRunning)
	}
}

// AdvanceTimers 按帧时长推进全部线程的计时器，对照 vm_runner
// advance_timers_and_state。WAIT/SLEEP 到期清标志并置 Running；
// DISSOLVE_WAIT 仅 dissolveDone 时清。保留 Rust 的快照怪癖：三个分支都基于
// 进入函数时取到的 status 快照构造新状态，后一分支可能把前一分支已清的标志写回
// （多标志同帧到期时要下一帧再清一次）。
func (tm *ThreadManager) AdvanceTimers(frameMS uint64, dissolveDone bool) {
	if tm == nil {
		return
	}
	for _, ctx := range tm.Contexts {
		if ctx == nil {
			continue
		}
		status := ctx.State
		if status.Has(ThreadWait) {
			if ctx.WaitMS > frameMS {
				ctx.WaitMS -= frameMS
			} else {
				ctx.WaitMS = 0
				ctx.State = status.Without(ThreadWait).With(ThreadRunning)
			}
		}
		if status.Has(ThreadSleep) {
			if ctx.SleepMS > frameMS {
				ctx.SleepMS -= frameMS
			} else {
				ctx.SleepMS = 0
				ctx.State = status.Without(ThreadSleep).With(ThreadRunning)
			}
		}
		if status.Has(ThreadDissolveWait) && dissolveDone {
			ctx.State = status.Without(ThreadDissolveWait).With(ThreadRunning)
		}
	}
}

// Runner 是驱动 ThreadManager 的请求队列与单步执行器（thread_wrapper + vm_runner
// 的 run_one_context 合体）。syscall 实现在执行期经 Enqueue 投递请求，
// RunSlice 在每条指令后排空队列。
type Runner struct {
	TM       *ThreadManager
	Requests []ThreadRequest
}

// Enqueue 排入一条线程请求（FIFO）。
func (r *Runner) Enqueue(req ThreadRequest) {
	r.Requests = append(r.Requests, req)
}

// CancelTextRequests 丢弃队列中指向 id 的 TextWait/TextResume 请求
// （对照 thread_wrapper：保留谓词为 id!=0 且 target!=id，故 id==0 时全部文本请求丢弃，
// 其它种类的请求一律保留）。
func (r *Runner) CancelTextRequests(id uint32) {
	if r == nil {
		return
	}
	kept := make([]ThreadRequest, 0, len(r.Requests))
	for _, req := range r.Requests {
		if req.Kind == RequestTextWait || req.Kind == RequestTextResume {
			if !(id != 0 && req.ID != id) {
				continue
			}
		}
		kept = append(kept, req)
	}
	r.Requests = kept
}

// ProcessDeferred 是每帧 Run 前的延迟处理：只立即处理 TextResume，其余请求原样留队
// 到下一条指令后 drain（对照 vm_runner process_deferred_text_requests）。
func (r *Runner) ProcessDeferred() {
	if r == nil || r.TM == nil {
		return
	}
	kept := make([]ThreadRequest, 0, len(r.Requests))
	for _, req := range r.Requests {
		if req.Kind == RequestTextResume {
			r.TM.TextResume(req.ID)
		} else {
			kept = append(kept, req)
		}
	}
	r.Requests = kept
}

// drainRequests 排空请求队列并逐条应用（vm_runner 与 run_one_context 一致的 match），
// 返回是否需要让出本时间片（must_yield）。Start/Exit 先取消目标的文本请求再换上下文。
func (r *Runner) drainRequests(tid uint32) bool {
	mustYield := false
	for len(r.Requests) > 0 {
		req := r.Requests[0]
		r.Requests = r.Requests[1:]
		switch req.Kind {
		case RequestStart:
			r.CancelTextRequests(req.ID)
			r.TM.ThreadStart(req.ID, req.Addr)
		case RequestWait:
			r.TM.ThreadWait(req.Time)
			mustYield = true
		case RequestDissolveWait:
			r.TM.ThreadDissolveWait()
			mustYield = true
		case RequestSleep:
			r.TM.ThreadSleep(req.Time)
			mustYield = true
		case RequestRaise:
			r.TM.ThreadRaise(req.Time)
			mustYield = true
		case RequestNext:
			r.TM.ThreadNext()
			mustYield = true
		case RequestTextWait:
			r.TM.SetTextWait(req.ID)
			mustYield = true
		case RequestTextResume:
			r.TM.TextResume(req.ID)
		case RequestExit:
			target := req.ID
			if !req.HasID {
				target = tid
			}
			r.CancelTextRequests(target)
			r.TM.ThreadExit(req.ID, req.HasID)
			mustYield = true
		case RequestShouldBreak:
			if ctx := r.TM.Context(tid); ctx != nil {
				ctx.ShouldBreak = true
			}
			r.TM.BreakAll = true
			mustYield = true
		}
	}
	return mustYield
}

// RunSlice 推进本帧全部可运行的上下文，对照 vm_runner::tick 的 tid 循环：
// 逐槽看状态位，只有含 RUNNING 且不含 WAIT/SLEEP/TEXT/DISSOLVE_WAIT 的线程才执行
// （等待位由 AdvanceTimers/TextResume 负责清除，不能在这里硬跑）。
// 旧实现只跑 TM.CurrentID 且不看状态位，ThreadStart 起的新线程永远不执行、
// WAIT/SLEEP 也不会真正停住脚本。
// budget 是单个上下文的指令预算（防止脚本死循环卡死宿主；Rust 靠 should_break
// 自然让出）。budget<=0 表示不限条数。
// 帧首延迟处理不在此处做：session 应在每帧 Run 前先调 ProcessDeferred。
func (r *Runner) RunSlice(sys Syscaller, p *Parser, budget int) error {
	if r == nil || r.TM == nil {
		return fmt.Errorf("script: RunSlice: nil runner or thread manager")
	}
	if p == nil {
		return fmt.Errorf("script: RunSlice: nil parser")
	}
	for tid := 0; tid < len(r.TM.Contexts); tid++ {
		ctx := r.TM.Context(uint32(tid))
		if ctx == nil {
			continue
		}
		st := ctx.State
		if !st.Has(ThreadRunning) || st.Has(ThreadWait|ThreadSleep|ThreadText|ThreadDissolveWait) {
			continue
		}
		// 与 Rust 一致：执行前把 CurrentID 对齐到本线程，syscall 里的
		// “当前线程”查询（ThreadNext/ThreadExit(None) 等）才指向正确目标。
		r.TM.CurrentID = uint32(tid)
		if err := r.runOneContext(sys, p, budget); err != nil {
			return err
		}
	}
	return nil
}

// runOneContext 执行 TM.CurrentID 直到 ShouldBreak 置位、线程退出或预算用尽。
// 与 Rust run_one_context 的顺序一致：每条指令后先查 ShouldExit（取消该线程文本请求
// 并 ThreadExit 后停，不看本条指令的错误），再传播 Dispatch 错误，再 drain 请求队列；
// 产生 must_yield 的请求会令本片提前结束。
func (r *Runner) runOneContext(sys Syscaller, p *Parser, budget int) error {
	tid := r.TM.CurrentID
	ctx := r.TM.Context(tid)
	if ctx == nil {
		return nil
	}
	ctx.ShouldBreak = false

	executed := 0
	for {
		// 每次迭代重新取上下文：请求里的 Start 可能已把目标槽换成新 Context。
		ctx = r.TM.Context(tid)
		if ctx == nil || ctx.ShouldBreak {
			return nil
		}
		if budget > 0 && executed >= budget {
			return nil
		}
		err := ctx.Dispatch(sys, p)
		executed++
		if ctx.ShouldExit {
			r.CancelTextRequests(tid)
			r.TM.ThreadExit(tid, true)
			return nil
		}
		if err != nil {
			return fmt.Errorf("script: thread %d pc %#x: %w", tid, ctx.Cursor, err)
		}
		if r.drainRequests(tid) {
			if cur := r.TM.Context(tid); cur != nil {
				cur.ShouldBreak = true
			}
			return nil
		}
	}
}
