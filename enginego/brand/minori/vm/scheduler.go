package vm

import "time"

// Scheduler 把真实时间换算成固定频率的逻辑 tick（原程序 100Hz）。
//
// Rust 版本用 u128 累加纳秒×频率以避免溢出；Go 没有 u128，这里把时长拆成
// 整秒与余数分别换算，在常用频率（如 100Hz）下与 u128 版本结果一致，且在
// time.Duration 的整个范围内都不会溢出。
type Scheduler struct {
	ticksPerSecond uint64
	acc            uint64 // 不足一个 tick 的余量，始终小于 1e9
	pending        uint64
}

// DefaultTPS 是原程序的逻辑频率。
const DefaultTPS uint64 = 100

// NewScheduler 建一个调度器；ticksPerSecond 必须为正（与原程序断言一致）。
func NewScheduler(ticksPerSecond uint64) *Scheduler {
	if ticksPerSecond == 0 {
		panic("vm: ticks_per_second 须为正")
	}
	return &Scheduler{ticksPerSecond: ticksPerSecond}
}

// TicksPerSecond 返回逻辑频率。
func (s *Scheduler) TicksPerSecond() uint64 { return s.ticksPerSecond }

// Pending 返回还没被消费的 tick 数。
func (s *Scheduler) Pending() uint64 { return s.pending }

// Advance 推进一段真实时间，返回本次新产生的 tick 数。
func (s *Scheduler) Advance(delta time.Duration) uint64 {
	nanos := delta.Nanoseconds()
	if nanos < 0 {
		// Rust Duration 不可能为负；Go 的 time.Duration 可以，按 0 处理。
		nanos = 0
	}
	whole := uint64(nanos) / 1_000_000_000
	rem := uint64(nanos) % 1_000_000_000
	scaled := rem*s.ticksPerSecond + s.acc
	produced := whole*s.ticksPerSecond + scaled/1_000_000_000
	s.acc = scaled % 1_000_000_000
	s.pending += produced
	return produced
}

// ConsumeOne 消耗一个 pending tick；没有时返回 false。
func (s *Scheduler) ConsumeOne() bool {
	if s.pending > 0 {
		s.pending--
		return true
	}
	return false
}
