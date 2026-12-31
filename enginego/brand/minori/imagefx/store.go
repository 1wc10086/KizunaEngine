package imagefx

import (
	"sync"

	"kizuna/enginego/brand/minori/gfx"
)

// ResourceState 是图片请求的结果状态，对应 Rust 资源层的
// ResourceState<Rc<Image>>（Ready/Pending/Missing/Failed）。
type ResourceState uint8

const (
	// ResourcePending 资源还在加载，稍后重试。
	ResourcePending ResourceState = iota
	// ResourceReady 图片可用。
	ResourceReady
	// ResourceMissing 资源不存在。
	ResourceMissing
	// ResourceFailed 加载失败。
	ResourceFailed
)

// ImageStore 是 imagefx 依赖的最小资源后端视图，由 session/vfs 以后适配实现。
type ImageStore interface {
	// RequestImage 请求一张图片。状态为 ResourceReady 时 image 非 nil；
	// Pending/Missing/Failed 时 image 为 nil。
	RequestImage(name string) (image *gfx.Image, state ResourceState)
}

// ImageStoreFunc 让普通函数实现 ImageStore。
type ImageStoreFunc func(name string) (*gfx.Image, ResourceState)

// RequestImage 实现 ImageStore。
func (f ImageStoreFunc) RequestImage(name string) (*gfx.Image, ResourceState) {
	return f(name)
}

// InvalidatingStore 是可选的缓存失效接口，对应 Rust ResourceStore::invalidate_image。
type InvalidatingStore interface {
	InvalidateImage(name string)
}

// CacheLimit 是派生图缓存上限（字节）。一屏通常只有几张派生图，超出时丢弃最久没用的。
const CacheLimit = 160 << 20

type fxEntry struct {
	img  *gfx.Image
	used uint64
}

// FxResourceStore 处理派生图名的资源包装层，其余请求原样转给内层。
// 同一派生名只烘焙一次，返回同一张图（调用方应只读）。
type FxResourceStore struct {
	inner ImageStore

	mu     sync.Mutex
	images map[string]fxEntry
	clock  uint64
	bytes  int
	limit  int
}

// NewFxResourceStore 用内层资源后端构造包装层。
func NewFxResourceStore(inner ImageStore) *FxResourceStore {
	return &FxResourceStore{
		inner:  inner,
		images: make(map[string]fxEntry),
		limit:  CacheLimit,
	}
}

// RequestImage 实现 ImageStore：派生名走烘焙缓存，其他名字原样转给内层。
func (s *FxResourceStore) RequestImage(name string) (*gfx.Image, ResourceState) {
	base, fx, ok := Split(name)
	if !ok {
		return s.inner.RequestImage(name)
	}
	if img, hit := s.cacheGet(name); hit {
		return img, ResourceReady
	}
	src, state := s.inner.RequestImage(base)
	if state != ResourceReady {
		return src, state
	}
	if src == nil {
		return nil, ResourceMissing
	}
	for _, g := range [2]string{fx.Overlay, fx.Screen} {
		if g == "" {
			continue
		}
		if _, gs := s.inner.RequestImage(g); gs == ResourcePending {
			return nil, ResourcePending
		}
	}
	img := Bake(src, fx, func(g string) *gfx.Image {
		gi, gs := s.inner.RequestImage(g)
		if gs != ResourceReady {
			return nil
		}
		return gi
	})
	s.cachePut(name, img)
	return img, ResourceReady
}

// InvalidateImage 让内层缓存失效，并清掉由这个原图或渐变派生出的缓存图。
func (s *FxResourceStore) InvalidateImage(name string) {
	base := BaseName(name)
	if inv, ok := s.inner.(InvalidatingStore); ok {
		inv.InvalidateImage(base)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, e := range s.images {
		stale := BaseName(key) == base
		if !stale {
			if _, fx, ok := Split(key); ok {
				stale = fx.Overlay == base || fx.Screen == base
			}
		}
		if stale {
			s.bytes -= len(e.img.RGBA)
			delete(s.images, key)
		}
	}
}

// cacheGet 命中时刷新使用时间并返回共享的图片。
func (s *FxResourceStore) cacheGet(name string) (*gfx.Image, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock++
	e, ok := s.images[name]
	if !ok {
		return nil, false
	}
	e.used = s.clock
	s.images[name] = e
	return e.img, true
}

// cachePut 插入缓存并按字节上限淘汰最久没用的条目（当前条目除外）。
func (s *FxResourceStore) cachePut(name string, img *gfx.Image) {
	if img == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.images[name]; ok {
		s.bytes -= len(old.img.RGBA)
	}
	s.bytes += len(img.RGBA)
	s.images[name] = fxEntry{img: img, used: s.clock}
	for s.bytes > s.limit && len(s.images) > 1 {
		oldest := ""
		var oldestUsed uint64
		found := false
		for k, e := range s.images {
			if k == name {
				continue
			}
			if !found || e.used < oldestUsed {
				oldest, oldestUsed, found = k, e.used, true
			}
		}
		if !found {
			break
		}
		s.bytes -= len(s.images[oldest].img.RGBA)
		delete(s.images, oldest)
	}
}
