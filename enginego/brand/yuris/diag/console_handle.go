package diag

import "sync"

// ConsoleHandle 是跨线程共享句柄(桌面面板与门面闭包共用同一个 Console)。
//
// 锁采用"中毒恢复":Console 携带的都是可恢复状态(聚合计数、环形缓冲),
// 一次 panic 不该让全部日志能力失效。
type ConsoleHandle struct {
	mu      sync.Mutex
	console *Console
}

func NewConsoleHandle(c *Console) *ConsoleHandle {
	return &ConsoleHandle{console: c}
}

func (h *ConsoleHandle) withLock(fn func(*Console)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fn(h.console)
}

func (h *ConsoleHandle) EmitDiag(d Diag) { h.withLock(func(c *Console) { c.EmitDiag(d, 1) }) }

func (h *ConsoleHandle) EmitDiagCounted(d Diag, count int) {
	h.withLock(func(c *Console) { c.EmitDiag(d, count) })
}

func (h *ConsoleHandle) EmitFacade(level FacadeLevel, target, message string) {
	h.withLock(func(c *Console) { c.EmitFacade(level, target, message) })
}

func (h *ConsoleHandle) EmitHost(level HostLevel, channel, message string) {
	h.withLock(func(c *Console) { c.EmitHost(level, channel, message) })
}

func (h *ConsoleHandle) RecentSnapshot() []string {
	var out []string
	h.withLock(func(c *Console) { out = c.RecentSnapshot() })
	return out
}

func (h *ConsoleHandle) ClearRecent() { h.withLock(func(c *Console) { c.ClearRecent() }) }

func (h *ConsoleHandle) SummaryLines() []string {
	var out []string
	h.withLock(func(c *Console) { out = c.SummaryLines() })
	return out
}

func (h *ConsoleHandle) Flush() { h.withLock(func(c *Console) { c.Flush() }) }
