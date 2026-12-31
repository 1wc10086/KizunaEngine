package session

import "container/list"

const (
	decodedTextureBytes = 128 << 20
	decodedTextureEntries = 512
)

type decodedTextureEntry struct {
	name string
	texture *decodedTexture
	size int
}

// Decoding one 720p background allocates 3.5 MiB. Bound archive image memory
// across a long play session and keep misses bounded as well. The retained draw
// list holds its own references during asynchronous GPU uploads.
type decodedTextureCache struct {
	entries map[string]*list.Element
	recent list.List
	bytes int
}

func (c *decodedTextureCache) get(name string) (*decodedTexture, bool) {
	entry := c.entries[name]
	if entry == nil {
		return nil, false
	}
	c.recent.MoveToFront(entry)
	return entry.Value.(decodedTextureEntry).texture, true
}

// put follows a cache miss, so a key has no previous entry to remove.
func (c *decodedTextureCache) put(name string, texture *decodedTexture) {
	size := 0
	if texture != nil {
		size = len(texture.rgba)
	}
	if size > decodedTextureBytes {
		return
	}
	if c.entries == nil {
		c.entries = make(map[string]*list.Element)
	}
	for len(c.entries) >= decodedTextureEntries || c.bytes+size > decodedTextureBytes {
		last := c.recent.Back()
		entry := last.Value.(decodedTextureEntry)
		delete(c.entries, entry.name)
		c.bytes -= entry.size
		c.recent.Remove(last)
	}
	c.entries[name] = c.recent.PushFront(decodedTextureEntry{name: name, texture: texture, size: size})
	c.bytes += size
}

func (c *decodedTextureCache) clear() {
	clear(c.entries)
	c.recent.Init()
	c.bytes = 0
}
