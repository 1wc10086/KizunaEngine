package vfs

import "sync"

// lruEntry 是一条缓存记录：值、字节开销和最后一次访问的时钟。
type lruEntry[V any] struct {
	value V
	cost  int
	tick  uint64
}

// ByteLru 是按字节预算淘汰的 LRU，对应 Rust 的 ByteLru。
//
// Rust 版本用 RefCell 单线程共享；Go 版本加锁，允许 UI 与后台加载并发访问。
// 淘汰时至少保留一项：单个超大资源不会导致缓存永远为空。
type ByteLru[V any] struct {
	mu      sync.Mutex
	entries map[string]lruEntry[V]
	bytes   int
	clock   uint64
	budget  int
}

// NewByteLru 创建给定字节预算的缓存。
func NewByteLru[V any](budget int) *ByteLru[V] {
	return &ByteLru[V]{entries: make(map[string]lruEntry[V]), budget: budget}
}

// Get 取出一项并刷新它的访问时钟。
func (l *ByteLru[V]) Get(key string) (V, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.entries[key]
	if !ok {
		var zero V
		return zero, false
	}
	l.clock++
	entry.tick = l.clock
	l.entries[key] = entry
	return entry.value, true
}

// ContainsKey 只查询存在性，不刷新时钟。
func (l *ByteLru[V]) ContainsKey(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := l.entries[key]
	return ok
}

// Insert 写入一项并返回被淘汰的值。
//
// 同键旧值先被替换；随后按访问时钟从旧到新淘汰，直到回到预算内。
func (l *ByteLru[V]) Insert(key string, value V, cost int) []V {
	if cost < 0 {
		cost = 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.entries == nil {
		l.entries = make(map[string]lruEntry[V])
	}
	var evicted []V
	l.clock++
	if old, ok := l.entries[key]; ok {
		l.bytes -= old.cost
		evicted = append(evicted, old.value)
	}
	l.entries[key] = lruEntry[V]{value: value, cost: cost, tick: l.clock}
	l.bytes += cost
	for l.bytes > l.budget && len(l.entries) > 1 {
		victim := ""
		var oldest lruEntry[V]
		first := true
		for candidate, entry := range l.entries {
			if first || entry.tick < oldest.tick || (entry.tick == oldest.tick && candidate < victim) {
				victim, oldest, first = candidate, entry, false
			}
		}
		if first {
			break
		}
		delete(l.entries, victim)
		l.bytes -= oldest.cost
		evicted = append(evicted, oldest.value)
	}
	if l.bytes < 0 {
		l.bytes = 0
	}
	return evicted
}

// Remove 删除一项并返回旧值。
func (l *ByteLru[V]) Remove(key string) (V, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.entries[key]
	if !ok {
		var zero V
		return zero, false
	}
	delete(l.entries, key)
	l.bytes -= entry.cost
	if l.bytes < 0 {
		l.bytes = 0
	}
	return entry.value, true
}

// Bytes 返回当前占用的字节数。
func (l *ByteLru[V]) Bytes() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.bytes
}

// Len 返回当前条目数。
func (l *ByteLru[V]) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}
