package vfs

import (
	"fmt"
	"sync"

	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/gfx"
)

// ResourceGroup 是 PAZ 槽位的逻辑分组。
type ResourceGroup uint8

const (
	GroupScr ResourceGroup = iota
	GroupBg
	GroupSt
	GroupSys
	GroupBgm
	GroupVoice
	GroupSe
	GroupMov
)

// Name 返回组名（同时也是归档前缀）。
func (g ResourceGroup) Name() string {
	switch g {
	case GroupScr:
		return "scr"
	case GroupBg:
		return "bg"
	case GroupSt:
		return "st"
	case GroupSys:
		return "sys"
	case GroupBgm:
		return "bgm"
	case GroupVoice:
		return "voice"
	case GroupSe:
		return "se"
	case GroupMov:
		return "mov"
	default:
		return "?"
	}
}

// ResourceStateKind 是资源状态的判别标签。
type ResourceStateKind uint8

const (
	// ResourceReady 表示资源已就绪。
	ResourceReady ResourceStateKind = iota
	// ResourcePending 表示请求已开始、尚未完成。
	ResourcePending
	// ResourceMissing 表示资源不存在。
	ResourceMissing
	// ResourceFailed 表示加载失败。
	ResourceFailed
)

// ResourceState 对应 Rust 的 ResourceState<T> 枚举。
//
// Go 没有和枚举负载，这里用标签 + 字段表达；零值是 Ready，
// 因此构造时应始终使用 ReadyState/PendingState/MissingState/FailedState。
type ResourceState[T any] struct {
	kind  ResourceStateKind
	value T
	err   string
}

// ReadyState 构造就绪状态。
func ReadyState[T any](value T) ResourceState[T] {
	return ResourceState[T]{kind: ResourceReady, value: value}
}

// PendingState 构造进行中状态。
func PendingState[T any]() ResourceState[T] {
	return ResourceState[T]{kind: ResourcePending}
}

// MissingState 构造缺失状态。
func MissingState[T any]() ResourceState[T] {
	return ResourceState[T]{kind: ResourceMissing}
}

// FailedState 构造失败状态。
func FailedState[T any](err error) ResourceState[T] {
	message := ""
	if err != nil {
		message = err.Error()
	}
	return ResourceState[T]{kind: ResourceFailed, err: message}
}

// Kind 返回状态标签。
func (s ResourceState[T]) Kind() ResourceStateKind { return s.kind }

// IsTerminal 报告请求是否已经结束（非 Pending）。
func (s ResourceState[T]) IsTerminal() bool { return s.kind != ResourcePending }

// Ready 在就绪时返回值。
func (s ResourceState[T]) Ready() (T, bool) {
	if s.kind == ResourceReady {
		return s.value, true
	}
	var zero T
	return zero, false
}

// Err 返回失败信息。
func (s ResourceState[T]) Err() string { return s.err }

// ResourceRequestCache 是“每个键只加载一次”的状态表。
//
// 与 Rust 的 RefCell<HashMap> 对应；Go 版本加锁，允许加载线程与 UI 并发请求。
// 零值可直接使用。
type ResourceRequestCache[K comparable, T any] struct {
	mu      sync.Mutex
	entries map[K]ResourceState[T]
}

// StartOrGet 开始一个新请求或返回已有状态。
//
// 第一个返回值表示调用方是否应当真正开始加载。
func (c *ResourceRequestCache[K, T]) StartOrGet(key K) (bool, ResourceState[T]) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if state, ok := c.entries[key]; ok {
		return false, state
	}
	if c.entries == nil {
		c.entries = make(map[K]ResourceState[T])
	}
	state := PendingState[T]()
	c.entries[key] = state
	return true, state
}

// Finish 写入最终状态；Pending 不是合法终态，直接 panic 暴露调用错误。
func (c *ResourceRequestCache[K, T]) Finish(key K, state ResourceState[T]) {
	if !state.IsTerminal() {
		panic("resource completion must be terminal")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[K]ResourceState[T])
	}
	c.entries[key] = state
}

// Retry 删除已结束的状态，让下一次请求重新加载。
func (c *ResourceRequestCache[K, T]) Retry(key K) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if state, ok := c.entries[key]; ok && state.IsTerminal() {
		delete(c.entries, key)
	}
}

// Clear 清空全部状态。
func (c *ResourceRequestCache[K, T]) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = nil
}

// ResourceStore 是宿主访问资源的抽象。
type ResourceStore interface {
	RequestBytes(group ResourceGroup, name string) ResourceState[[]byte]
	RequestImage(name string) ResourceState[*gfx.Image]
	Script(name string) *format.ScriptIR
	Pump()
	InvalidateImage(name string)
}

// NativeResourceStore 把 ResourceStore 直接转发给 Vfs。
type NativeResourceStore struct {
	vfs *Vfs
}

// NewNativeResourceStore 包装一个 Vfs。
func NewNativeResourceStore(vfs *Vfs) *NativeResourceStore {
	return &NativeResourceStore{vfs: vfs}
}

// Vfs 返回底层 VFS。
func (s *NativeResourceStore) Vfs() *Vfs { return s.vfs }

// RequestBytes 实现 ResourceStore。
func (s *NativeResourceStore) RequestBytes(group ResourceGroup, name string) ResourceState[[]byte] {
	return s.vfs.RequestBytes(group, name)
}

// RequestImage 实现 ResourceStore。
func (s *NativeResourceStore) RequestImage(name string) ResourceState[*gfx.Image] {
	return s.vfs.RequestImage(name)
}

// Script 实现 ResourceStore。
func (s *NativeResourceStore) Script(name string) *format.ScriptIR { return s.vfs.Script(name) }

// Pump 实现 ResourceStore；原生后端没有异步队列。
func (s *NativeResourceStore) Pump() {}

// InvalidateImage 实现 ResourceStore。
func (s *NativeResourceStore) InvalidateImage(name string) { s.vfs.InvalidateImage(name) }

// RequestBytes 读取一个资源；失败统一视为缺失。
func (v *Vfs) RequestBytes(group ResourceGroup, name string) ResourceState[[]byte] {
	if bytes, ok := v.ReadEntryDebug(group.Name(), name); ok {
		return ReadyState(bytes)
	}
	return MissingState[[]byte]()
}

// RequestImage 解码一张图片；失败统一视为缺失。
func (v *Vfs) RequestImage(name string) ResourceState[*gfx.Image] {
	if image := v.Image(name); image != nil {
		return ReadyState(image)
	}
	return MissingState[*gfx.Image]()
}

// Pump 是 ResourceStore 的空实现。
func (v *Vfs) Pump() {}

// ResourceRequestError 把状态转成可读错误，供需要错误文本的调用方使用。
func ResourceRequestError[T any](state ResourceState[T]) error {
	switch state.kind {
	case ResourceMissing:
		return fmt.Errorf("resource missing")
	case ResourceFailed:
		return fmt.Errorf("resource failed: %s", state.err)
	case ResourcePending:
		return fmt.Errorf("resource pending")
	default:
		return nil
	}
}
