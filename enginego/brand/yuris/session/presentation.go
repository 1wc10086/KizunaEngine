package session

import (
	"time"
	"unsafe"

	"kizuna/enginego/brand/yuris/rt"
	"kizuna/enginego/core"
)

// renderFrameLocked 让同一 VM 状态的清单探测和位图回退共用一次投影。
// 文本与模态不依赖这个缓存：IME 更新不推进 VM，也必须立即投影到文字层。
func (s *Session) renderFrameLocked() *rt.GfxFrame {
	rev, epoch := s.gfx.PresentationRevision()
	if f := s.frameCache; f != nil && s.frameRev == rev && s.frameEpoch == epoch &&
		f.Width == s.info.Width && f.Height == s.info.Height {
		return f
	}
	start := time.Now()
	f := s.gfx.RenderFrame()
	f.Width, f.Height = s.info.Width, s.info.Height
	s.frameCache = &f
	s.frameRev, s.frameEpoch = rev, epoch
	s.perf.projection.add(time.Since(start))
	return &f
}

// Compose 写 BGRA 位图。dirty=false 时不触碰 dst；宿主模态文字仍独立下发。
func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || s.disposed || s.composer == nil {
		return false, errNotOpen
	}
	w, h := s.info.Width, s.info.Height
	if dst == nil || w <= 0 || h <= 0 || n/4/w < h {
		return false, errNotOpen
	}
	pixels := unsafe.Slice((*byte)(dst), w*h*4)
	frame := s.renderFrameLocked()
	dialog := s.promptDialogLockedDialog()
	promptVisible := dialog != nil
	var promptSig uint64
	if promptVisible {
		promptSig = promptRasterSignature(dialog, s.info.Width, s.info.Height)
	}
	// 切回位图时宿主可能没有可重用的像素。模态窗也是位图的一部分，但不在图层投影里。
	force := s.gpuFrameActive || promptVisible != s.lastPromptVisible ||
		(promptVisible && promptSig != s.lastPromptSig)
	rev := frame.ProjectionSig
	start := time.Now()
	var wrote, ok bool
	if force {
		// 强制重绘仍登记原始修订，避免紧跟着再白画一次相同画面。
		wrote, ok = s.composer.ComposeForced(frame, pixels, rev)
	} else {
		wrote, ok = s.composer.ComposeDirty(frame, pixels, rev)
	}
	s.perf.addRenderReuse(s.composer.TakeRenderReuseStats())
	if !ok {
		return false, nil
	}
	if wrote {
		s.drawPromptOverlayFor(pixels, dialog)
		s.gpuFrameActive = false
		s.lastPromptVisible = promptVisible
		s.lastPromptSig = promptSig
		s.perf.raster.add(time.Since(start))
	} else {
		s.perf.rasterRetained++
	}
	s.buildTextRunsFor(dialog)
	s.perf.report()
	return wrote, nil
}

// drawListVersion 保持现有 wire 布局；屏幕引用的离屏纹理仍按 ID 和修订号读取。
const drawListVersion uint32 = 1

// DrawList 准备一帧清单以及可按需取回的烘焙纹理。相同画面复用上次清单，
// 不重跑昂贵的组、加工与快照 pass；文字与画面在同一个 RPC 中返回。
func (s *Session) DrawList() core.DrawList {
	return s.DrawListWithCapabilities(0)
}

func (s *Session) DrawListWithCapabilities(caps core.DrawListCapabilities) core.DrawList {
	caps &= core.DrawListTransitionPSC | core.DrawListSolidRects | core.DrawListUploadTiles
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || s.disposed || s.composer == nil || s.bake == nil {
		return core.DrawList{}
	}

	s.listSeq++
	if caps&core.DrawListSolidRects == 0 {
		if reason := s.promptDrawUnsupported(); reason != "" {
			return s.unsupportedListLocked(reason)
		}
	}
	dialog := s.promptDialogLockedDialog()
	if dialog == nil {
		s.promptListReady = false
		s.promptPasses = nil
	}
	frame := s.renderFrameLocked()
	// A retained signature was already checked for unsupported screen passes.
	// Check the live dialog separately above: it is not part of that signature.
	if frame.ProjectionSig != 0 && s.lastListRev == frame.ProjectionSig && s.lastListCaps == caps &&
		s.lastList.Width == int32(frame.Width) && s.lastList.Height == int32(frame.Height) {
		s.buildTextRunsFor(dialog)
		s.gpuFrameActive = true
		dl := s.lastList
		dl.ListID = s.listSeq
		dl.TextOnly = true
		// 描述仍带每张纹理的准确 Rev：上次未能上传时，宿主能用它继续补齐。
		dl.NeedTextures = nil
		s.perf.reusedLists++
		if dl.HasTransition() {
			s.perf.transitionLists++
		}
		s.perf.report()
		return s.promptList(dl, dialog, promptRasterSignature(dialog, frame.Width, frame.Height))
	}

	if reason := s.gfx.DrawListUnsupportedFor(frame, caps); reason != "" {
		return s.unsupportedListLocked(reason)
	}
	s.buildTextRunsFor(dialog)
	s.gpuFrameActive = true
	start := time.Now()
	dl, baked := s.composer.PrepareDrawListWithCapabilities(frame, drawListVersion, s.listSeq, s.bake, caps)
	s.perf.addRenderReuse(s.composer.TakeRenderReuseStats())
	s.perf.bake.add(time.Since(start))
	s.perf.dirtyTextures += len(baked.Dirty)
	dl.TextOnly = dl.Sig == s.lastList.Sig
	if len(baked.Dirty) != 0 {
		dl.NeedTextures = make([]uint32, 0, len(baked.Dirty))
		for _, texture := range baked.Dirty {
			dl.NeedTextures = append(dl.NeedTextures, texture.TexID)
		}
	}
	s.lastList = dl // Do not pin inline payloads in the retained-list cache.
	s.lastListRev = frame.ProjectionSig
	s.lastListCaps = caps
	if caps&core.DrawListUploadTiles != 0 {
		dl.Baked = s.bake.InlineTiles(baked.Dirty, 128<<10)
		for _, texture := range dl.Baked {
			s.perf.uploadBytes += int64(len(texture.BGRA))
		}
	}
	if dl.HasTransition() {
		s.perf.transitionLists++
	}
	s.perf.report()
	return s.promptList(dl, dialog, promptRasterSignature(dialog, frame.Width, frame.Height))
}

func (s *Session) unsupportedListLocked(reason string) core.DrawList {
	// 保留 gpuFrameActive，直到真正写了一帧位图，不能在探测回退时就清标记。
	s.lastListRev = 0
	s.textRuns = s.textRuns[:0] // Compose 将提交位图和与之配对的文字。
	s.perf.fallback(reason)
	s.perf.report()
	return core.DrawList{Version: drawListVersion, ListID: s.listSeq, Unsupported: reason,
		Width: int32(s.info.Width), Height: int32(s.info.Height)}
}

// BakeTextureInto 将变化纹理直接写进宿主本次调用提供的缓冲，不经帧响应传像素。
func (s *Session) BakeTextureInto(texID uint32, dst []byte) (core.BakedTexInfo, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bake == nil || texID == 0 || len(dst) == 0 {
		return core.BakedTexInfo{}, 0
	}
	info, n := s.bake.HandOut(texID, dst)
	if n > 0 {
		s.perf.uploadBytes += int64(n)
	}
	return info, n
}
