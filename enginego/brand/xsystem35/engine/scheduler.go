// 忙循环让出调度：scheduler.c 的移植。
//
// System3.x 的脚本大量是“轮询输入/计时器直到状态变化”的忙循环。这里用与
// 上游相同的 Bloom 过滤器检测“同一批剧本位置反复轮询”，命中就主动让出
// 一帧，避免在手机上空转耗电。
package engine

// scheduler 事件（scheduler.h）。
const (
	schedSleep = iota
	schedInputCheckMiss
	schedInputCheckHit
	schedTimerCheck
	schedAudioCheck
	schedVAStatusCheck
)

const schedBloomHashes = 4

// 主机可同时持有多个会话，睡眠或输入事件只能重置本 VM 的调度器。
type vmScheduler struct {
	yieldRequested bool
	cmdCount       int
	prevCmdCount   int
	bloom          uint64
}

// schedHash 是 Knuth 乘法哈希（与上游一致）。
func schedHash(x uint32, s int) uint32 {
	return uint32(uint64(x) * 2654435761 >> s)
}

// schedOnEvent 对应 scheduler_on_event。
func (e *Engine) schedOnEvent(event int) {
	switch event {
	case schedSleep:
		e.sched.yieldRequested = false
		e.sched.bloom = 0
		e.sched.cmdCount = 0
		e.sched.prevCmdCount = -1
	case schedInputCheckMiss, schedInputCheckHit, schedTimerCheck, schedAudioCheck, schedVAStatusCheck:
		// 一条命令可能触发多次事件：同一命令计数只处理一次。
		if e.sched.prevCmdCount == e.sched.cmdCount {
			return
		}
		e.sched.prevCmdCount = e.sched.cmdCount
		if event == schedInputCheckHit {
			e.sched.bloom = 0
			return
		}
		h1 := schedHash(uint32(e.slGetPage()), 7)
		h2 := schedHash(uint32(e.slGetIndex()), 15)
		var bits uint64
		for i := 0; i < schedBloomHashes; i++ {
			h := (h1 + uint32(i+1)*h2) % 64
			bits |= 1 << h
		}
		if e.sched.bloom&bits == bits {
			e.sched.yieldRequested = true
			e.sched.bloom = 0
		} else {
			e.sched.bloom |= bits
		}
	}
}

// schedOnCommand 对应 scheduler_on_command：每 10000 条命令强制让出一次。
func (e *Engine) schedOnCommand() {
	e.sched.cmdCount++
	if e.sched.cmdCount >= 10000 {
		e.sched.yieldRequested = true
	}
}

// schedYield 对应 scheduler_yield：按作品类型给出不同的休眠节奏。
func (e *Engine) schedYield() {
	e.tickBackgroundAnimation()
	switch gameID {
	case gameAgake:
		e.sleep(6)
	case gamePersiom:
		e.sleep(10)
	default:
		e.sleep(16) // 相当于 sys_wait_vsync
	}
}
