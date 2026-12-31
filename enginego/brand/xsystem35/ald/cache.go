// cache.go 对应上游 src/cache.c / src/cache.h：带引用计数钉住的 LRU 缓存。
//
// 结构与上游一致：1024 个哈希桶 + 双向 LRU 链表；插入时从链表尾淘汰未钉住的
// 条目，容量按“代价”（对 ALD 是数据项大小）计算。键和值的类型在 Go 里用泛型
// 表达，对应上游的 CacheOps（hash/equal/destroy/is_pinned 回调）。
//
// 本文件只实现缓存本身，不依赖 ALD 类型；manager.go 用 cache[int, *Data]
// 实例化它，并在 destroy/is_pinned 回调里实现 dridata 的引用计数语义。
package ald

const cacheBuckets = 1024

// cacheInsertResult 对应 CacheInsertResult。
type cacheInsertResult int

const (
	cacheInsertOK cacheInsertResult = iota
	cacheInsertExists
	cacheInsertFull
	cacheInsertNoMem
)

// cacheStats 对应 CacheStats。
type cacheStats struct {
	count    int
	size     int
	capacity int
	hits     int
	misses   int
}

// cacheOps 对应 CacheOps。key_size 由 Go 的 K 类型代替。
type cacheOps[K comparable, V any] struct {
	hash     func(K) uint32
	equal    func(K, K) bool
	destroy  func(V)
	isPinned func(V) bool
}

// cacheEntry 对应 CacheEntry。key 由 C 的柔性数组成员变成普通字段。
type cacheEntry[K comparable, V any] struct {
	hashNext *cacheEntry[K, V]
	lruPrev  *cacheEntry[K, V]
	lruNext  *cacheEntry[K, V]
	hash     uint32
	cost     int
	data     V
	key      K
}

// cache 对应 struct Cache。
type cache[K comparable, V any] struct {
	ops      cacheOps[K, V]
	buckets  [cacheBuckets]*cacheEntry[K, V]
	lruHead  *cacheEntry[K, V]
	lruTail  *cacheEntry[K, V]
	capacity int
	size     int
	count    int
	hits     int
	misses   int
}

// cacheNew 对应 cache_new。ops 不完整时返回 nil（上游同样返回 NULL）。
func cacheNew[K comparable, V any](capacity int, ops cacheOps[K, V]) *cache[K, V] {
	if ops.hash == nil || ops.equal == nil || ops.destroy == nil {
		return nil
	}
	return &cache[K, V]{ops: ops, capacity: capacity}
}

// isPinned 对应 is_pinned：没有 is_pinned 回调时视为不钉住。
func (c *cache[K, V]) isPinned(entry *cacheEntry[K, V]) bool {
	return c.ops.isPinned != nil && c.ops.isPinned(entry.data)
}

// lruRemove 对应 lru_remove。
func (c *cache[K, V]) lruRemove(entry *cacheEntry[K, V]) {
	if entry.lruPrev != nil {
		entry.lruPrev.lruNext = entry.lruNext
	} else {
		c.lruHead = entry.lruNext
	}
	if entry.lruNext != nil {
		entry.lruNext.lruPrev = entry.lruPrev
	} else {
		c.lruTail = entry.lruPrev
	}
}

// lruPrepend 对应 lru_prepend。
func (c *cache[K, V]) lruPrepend(entry *cacheEntry[K, V]) {
	entry.lruPrev = nil
	entry.lruNext = c.lruHead
	if c.lruHead != nil {
		c.lruHead.lruPrev = entry
	} else {
		c.lruTail = entry
	}
	c.lruHead = entry
}

// removeEntry 对应 remove_entry：从哈希桶和 LRU 链表摘下、归还容量并销毁数据。
func (c *cache[K, V]) removeEntry(entry *cacheEntry[K, V]) {
	link := &c.buckets[entry.hash%cacheBuckets]
	for *link != entry {
		link = &(*link).hashNext
	}
	*link = entry.hashNext
	c.lruRemove(entry)
	c.size -= entry.cost
	c.count--
	c.ops.destroy(entry.data)
}

// findEntry 对应 find_entry。
func (c *cache[K, V]) findEntry(key K, hash uint32) *cacheEntry[K, V] {
	for entry := c.buckets[hash%cacheBuckets]; entry != nil; entry = entry.hashNext {
		if entry.hash == hash && c.ops.equal(entry.key, key) {
			return entry
		}
	}
	return nil
}

// destroy 对应 cache_destroy。上游不避开钉住的条目（进程退出时调用）。
func (c *cache[K, V]) destroy() {
	if c == nil {
		return
	}
	for c.lruTail != nil {
		c.removeEntry(c.lruTail)
	}
}

// get 对应 cache_get。命中时把条目移到 LRU 头。
func (c *cache[K, V]) get(key K) (V, bool) {
	var zero V
	if c == nil {
		return zero, false
	}
	entry := c.findEntry(key, c.ops.hash(key))
	if entry == nil {
		c.misses++
		return zero, false
	}
	c.hits++
	c.lruRemove(entry)
	c.lruPrepend(entry)
	return entry.data, true
}

// insert 对应 cache_insert：成功时数据所有权转移给缓存。
func (c *cache[K, V]) insert(key K, data V, cost int) cacheInsertResult {
	if c == nil {
		return cacheInsertNoMem
	}
	hash := c.ops.hash(key)
	if c.findEntry(key, hash) != nil {
		return cacheInsertExists
	}
	if cost > c.capacity {
		return cacheInsertFull
	}

	entry := &cacheEntry[K, V]{hash: hash, cost: cost, data: data, key: key}

	// 从最久未使用的尾部开始淘汰，直到腾出 cost 空间；钉住的条目跳过。
	// 注意 prev 必须在删除前取，删除会改链。
	for old := c.lruTail; old != nil && c.size > c.capacity-cost; {
		prev := old.lruPrev
		if !c.isPinned(old) {
			c.removeEntry(old)
		}
		old = prev
	}
	if c.size > c.capacity-cost {
		return cacheInsertFull
	}

	entry.hashNext = c.buckets[hash%cacheBuckets]
	c.buckets[hash%cacheBuckets] = entry
	c.lruPrepend(entry)
	c.size += cost
	c.count++
	return cacheInsertOK
}

// remove 对应 cache_remove：钉住的条目不能删。
func (c *cache[K, V]) remove(key K) bool {
	if c == nil {
		return false
	}
	entry := c.findEntry(key, c.ops.hash(key))
	if entry == nil || c.isPinned(entry) {
		return false
	}
	c.removeEntry(entry)
	return true
}

// clear 对应 cache_clear：删除所有未钉住的条目，返回剩余条目数。
func (c *cache[K, V]) clear() int {
	if c == nil {
		return 0
	}
	for entry := c.lruTail; entry != nil; {
		prev := entry.lruPrev
		if !c.isPinned(entry) {
			c.removeEntry(entry)
		}
		entry = prev
	}
	return c.count
}

// getStats 对应 cache_get_stats。
func (c *cache[K, V]) getStats() cacheStats {
	if c == nil {
		return cacheStats{}
	}
	return cacheStats{
		count:    c.count,
		size:     c.size,
		capacity: c.capacity,
		hits:     c.hits,
		misses:   c.misses,
	}
}
