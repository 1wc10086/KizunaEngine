package glyph

import "sort"

// CacheLimits 是缓存双上限。
type CacheLimits struct {
	MaxEntries int   // 条目数上限（默认 4096）
	MaxPixels  int64 // 像素数上限（默认 8M）
}

// DefaultCacheLimits 返回默认上限（4096 条 / 8M 像素）。
func DefaultCacheLimits() CacheLimits {
	return CacheLimits{MaxEntries: 4096, MaxPixels: 8 * 1024 * 1024}
}

func (l CacheLimits) normalized() CacheLimits {
	if l.MaxEntries <= 0 {
		l.MaxEntries = 4096
	}
	if l.MaxPixels <= 0 {
		l.MaxPixels = 8 * 1024 * 1024
	}
	return l
}

// CacheStats 是缓存计数（对应参考 CacheStats）。
type CacheStats struct {
	Hits       int64
	Misses     int64
	Insertions int64
	Evictions  int64
	Entries    int
	Pixels     int64
	MemoryBytes int64
}

// glyphKey 是完整合成字形的缓存键（face+字符+全部影响像素的字段）。
type glyphKey struct {
	face     Face
	ch       rune
	sx, sy   int
	bold     bool
	italicQ  int16
	aa       AAMode
	outW     int
	outC     uint32
	shDX     int
	shDY     int
	shC      uint32
	shBlur   int
	shOut    bool
	rot      int
	color    uint32
	color2   uint32
	grad     int
	drawMode DrawMode
}

func styleKey(f Face, ch rune, st Style) glyphKey {
	k := glyphKey{
		face: f, ch: ch, sx: st.SX, sy: st.SY, bold: st.Bold,
		italicQ: st.Italic.Quantized(), aa: st.AA,
		rot: st.Rotation, color: st.Color, color2: st.Color2,
		grad: st.Gradation, drawMode: st.DrawMode,
	}
	if st.Outline != nil {
		k.outW, k.outC = st.Outline.Width, st.Outline.Color
	}
	if st.Shadow != nil {
		k.shDX, k.shDY, k.shC = st.Shadow.DX, st.Shadow.DY, st.Shadow.Color
		k.shBlur, k.shOut = st.Shadow.Blur, st.Shadow.IncludeOutline
	}
	return k
}

type cacheEntry struct {
	im     *Image
	tick   uint64
	pixels int64
}

// glyphCache 是严格 LRU（单调 tick）的有界缓存。
type glyphCache struct {
	limits CacheLimits
	m      map[glyphKey]cacheEntry
	tick   uint64
	pixels int64
	stats  CacheStats
}

func newGlyphCache(limits CacheLimits) *glyphCache {
	return &glyphCache{limits: limits.normalized(), m: map[glyphKey]cacheEntry{}}
}

func (c *glyphCache) get(k glyphKey) (*Image, bool) {
	c.tick++
	e, ok := c.m[k]
	if !ok {
		c.stats.Misses++
		return nil, false
	}
	e.tick = c.tick
	c.m[k] = e
	c.stats.Hits++
	return e.im, true
}

func (c *glyphCache) insert(k glyphKey, im *Image) *Image {
	if im.Empty() {
		// 无墨字形（空白/控制）不进缓存：像素为 0、无合成价值，且
		// 缓存空层会让 stats.pixels 失真。
		return im
	}
	c.tick++
	pix := int64(im.W) * int64(im.H)
	if old, ok := c.m[k]; ok {
		c.pixels -= old.pixels
		delete(c.m, k)
	}
	c.m[k] = cacheEntry{im: im, tick: c.tick, pixels: pix}
	c.pixels += pix
	c.stats.Insertions++
	c.stats.MemoryBytes = c.pixels*4 + int64(len(c.m))*128
	for len(c.m) > c.limits.MaxEntries || c.pixels > c.limits.MaxPixels {
		// 找最小 tick（LRU）。
		var oldestK glyphKey
		var oldestTick uint64
		first := true
		for kk, e := range c.m {
			if first || e.tick < oldestTick {
				oldestK, oldestTick, first = kk, e.tick, false
			}
		}
		if first {
			break
		}
		e := c.m[oldestK]
		delete(c.m, oldestK)
		c.pixels -= e.pixels
		c.stats.Evictions++
	}
	c.stats.Entries = len(c.m)
	c.stats.Pixels = c.pixels
	return im
}

func (c *glyphCache) clear() {
	c.m = map[glyphKey]cacheEntry{}
	c.pixels = 0
	c.stats.Entries = 0
	c.stats.Pixels = 0
	c.stats.MemoryBytes = 0
}

// sortedKeys 供测试检查缓存内容（确定性）。
func (c *glyphCache) sortedKeys() []glyphKey {
	keys := make([]glyphKey, 0, len(c.m))
	for k := range c.m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].ch != keys[j].ch {
			return keys[i].ch < keys[j].ch
		}
		return keys[i].sx < keys[j].sx
	})
	return keys
}
