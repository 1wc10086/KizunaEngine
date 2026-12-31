package glyph

import (
	"container/list"
	"sync"
)

// bytesCache 是有界 LRU 的字体文件字节缓存（路径 → 字节）。
//
// 只服务**系统字体**：Android Noto CJK TTC 单文件 20MB+，若每个字形/
// 度量调用都 ReadFile，一句话一帧就是几十 MB 的重复 IO（参考实现实测
// 单次 ~1.5ms，一句话 ~50ms 尖峰）。有界避免无上限驻留。
type bytesCache struct {
	mu       sync.Mutex
	maxBytes int64
	bytes    int64
	m        map[string]*list.Element
	order    *list.List // Front = LRU
}

type bytesEntry struct {
	path string
	data []byte
}

func newBytesCache(maxBytes int64) *bytesCache {
	if maxBytes <= 0 {
		maxBytes = 64 << 20 // 默认 64 MiB
	}
	return &bytesCache{maxBytes: maxBytes, m: map[string]*list.Element{}, order: list.New()}
}

func (c *bytesCache) get(path string) ([]byte, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.m[path]; ok {
		c.order.MoveToBack(el)
		return el.Value.(*bytesEntry).data, true
	}
	return nil, false
}

func (c *bytesCache) put(path string, data []byte) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	size := int64(len(data))
	if size > c.maxBytes {
		return // 单个文件就超预算：不缓存，调用方每次读（病态文件）
	}
	if el, ok := c.m[path]; ok {
		e := el.Value.(*bytesEntry)
		c.bytes += size - int64(len(e.data))
		e.data = data
		c.order.MoveToBack(el)
	} else {
		c.m[path] = c.order.PushBack(&bytesEntry{path: path, data: data})
		c.bytes += size
	}
	for c.bytes > c.maxBytes && c.order.Len() > 1 {
		front := c.order.Front()
		if front == nil {
			break
		}
		e := front.Value.(*bytesEntry)
		c.order.Remove(front)
		delete(c.m, e.path)
		c.bytes -= int64(len(e.data))
	}
}

func (c *bytesCache) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m = map[string]*list.Element{}
	c.order.Init()
	c.bytes = 0
}
