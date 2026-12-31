package session

import (
	"strings"
	"time"
	"unsafe"

	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/core"
)

var (
	_ core.DrawListReporter           = (*Session)(nil)
	_ core.DrawListCapabilityReporter = (*Session)(nil)
	_ core.DrawListBakeProvider       = (*Session)(nil)
)

// The same projection backs both the C API's small draw-list packet and
// the bitmap fallback. Hosts cache immutable texture IDs across frames.
func (s *Session) DrawList() core.DrawList {
	return s.DrawListWithCapabilities(0)
}

func (s *Session) DrawListWithCapabilities(caps core.DrawListCapabilities) core.DrawList {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stage == nil {
		return core.DrawList{}
	}
	s.syncMouseCursor(time.Now())
	// EXCALL 已分配即进合成树（与调用 flag 无关）；按全局 sorter 与主舞台交织。
	if !s.excallVisible() {
		return s.stage.DrawListWithCapabilities(caps)
	}
	return s.stage.DrawListJoint(s.excall, s.stage.ExcallOrder(), caps)
}

func (s *Session) BakeTextureInto(id uint32, dst []byte) (core.BakedTexInfo, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stage != nil {
		if info, n := s.stage.BakeTextureInto(id, dst); n > 0 {
			return info, n
		}
	}
	if s.excall != nil {
		return s.excall.BakeTextureInto(id, dst)
	}
	return core.BakedTexInfo{}, 0
}

func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stage == nil {
		return false, errNotOpen
	}
	size := s.info.Width * s.info.Height * 4
	if dst == nil || n < size {
		return false, nil
	}
	s.syncMouseCursor(time.Now())
	buf := unsafe.Slice((*byte)(dst), size)
	if s.excallVisible() {
		return s.stage.ComposeJoint(s.excall, s.stage.ExcallOrder(), buf), nil
	}
	return s.stage.Compose(buf), nil
}

func (*Session) ComposeWritesBGRA() bool { return true }

func (s *Session) setActiveAppendLocked(dir, name string) {
	s.appendDir = strings.ReplaceAll(dir, "\\", "/")
	s.appendName = name
	s.assetRoots = s.assetRootsForAppend(dir)
	if s.stage != nil {
		s.stage.SetAssetRoots(s.assetRoots)
	}
}

func (s *Session) assetRootsForAppend(dir string) []string {
	return append(resource.AppendRoots(s.root, s.appendEntries, dir), s.extraAssetRoots...)
}
