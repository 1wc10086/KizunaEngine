package rt

import "math"

// BindLayerPixels makes COPY, image processing and text write their result
// before the next script command. Frame passes then need only present the live
// layers; audit-only users can leave the compositor unbound.
func (c *FrameComposer) BindLayerPixels() { c.state.pixelComposer = c }

func (g *GfxState) setLayerSurface(layer *Layer, surface *rsSurface) {
	if layer.surface != surface {
		layer.surface = surface
		layer.surfaceRev = g.nextTextureSeq()
	}
	if surface == nil {
		return
	}
	// Publishing the same pixels to a second layer makes them an alias: the
	// new holder may not mutate them in place any more, and neither may the
	// previous owner. A surface that was never published takes this layer as
	// its sole owner.
	if surface.owner != nil && surface.owner != layer {
		surface.shared = true
	} else {
		surface.owner = layer
	}
}

// commandRenderCtx resolves named operands directly from the live layer tree.
// A graphics command must not build or replay the whole frame to process one
// image. The old per-frame resolver is still used for standalone pass tests.
func (c *FrameComposer) commandRenderCtx() renderCtx {
	return renderCtx{c: c, command: true, order: c.state.config.ImageProbeOrder}
}

func (r *renderCtx) commandOperand(id string) *Layer {
	if n := r.c.state.nodes[id]; n != nil {
		return n.layer
	}
	return nil
}

func (r *renderCtx) commandSurface(layer *Layer, displaySize bool) *rsSurface {
	if layer == nil || layer.IsGroup() {
		return nil
	}
	r.c.state.flushLayerText(layer)
	return r.baseCommandSurface(layer, displaySize)
}

func (r *renderCtx) commandSparseSurface(id string) *rsSurface {
	if !r.command {
		return nil
	}
	l := r.commandOperand(id)
	if l == nil || l.IsGroup() {
		return nil
	}
	r.c.state.flushLayerText(l)
	if l.surface != nil && l.surface.crop != nil {
		return l.surface
	}
	return nil
}

func (r *renderCtx) baseCommandSurface(layer *Layer, displaySize bool) *rsSurface {
	base := layer.surface.dense()
	if base == nil {
		base = r.resolveTexture(layer.Texture, layer.Fill, "", resolveBlankEmpty)
		if base == nil && layer.blankCanvas() {
			// A FILE-less scratch layer has an extent but may not yet have
			// pixels. TEXT and image commands read a transparent base, not an
			// absent layer. Allocate it only when a command reads or writes it.
			size := layer.ImageSize()
			base = r.c.blankPixels(int(size.Width), int(size.Height), resolveBlankEmpty)
		}
	}
	if base == nil || !displaySize {
		return base
	}
	if size := layer.ImageSize(); size != nil && size.Width != 0 && size.Height != 0 &&
		(size.Width != uint32(base.w) || size.Height != uint32(base.h)) {
		if !validLayerSurfaceSize(int64(size.Width), int64(size.Height)) {
			return nil
		}
		if base.w == 1 && base.h == 1 {
			return r.c.blankPixels(int(size.Width), int(size.Height), [4]uint8(base.pix[:4]))
		}
		return resizeNearest(base, int(size.Width), int(size.Height))
	}
	return base
}

// A game can request dimensions larger than an Android device can allocate. A
// rejected command keeps the previous surface rather than publishing a partial one.
func validLayerSurfaceSize(w, h int64) bool {
	const maxPixels = (64 << 20) / 4
	return w > 0 && h > 0 && w <= 0x2000 && h <= 0x2000 && w*h <= maxPixels
}

func validLayerScale(w, h *float64) bool {
	if w == nil || h == nil || !(*w > 0 && *w <= 0x2000 && *h > 0 && *h <= 0x2000) {
		return false
	}
	return validLayerSurfaceSize(int64(math.Round(*w)), int64(math.Round(*h)))
}

func (l *Layer) blankCanvas() bool {
	if l.Texture.Kind != TextureKindNone || l.IsGroup() {
		return false
	}
	size := l.ImageSize()
	return size != nil && validLayerSurfaceSize(int64(size.Width), int64(size.Height))
}

func (l *Layer) hasPixelSource() bool {
	return l.surface != nil || l.Texture.IsAssetLike() || l.blankCanvas()
}

func (g *GfxState) commitCopy(kind CopyKind, source, dest LayerID, src *Layer, screen bool, x, y, x2, y2 *float64) {
	// Coordinates are inclusive source texels; omitted ends use the actual
	// surface extent, even after an earlier resize or crop within this tick.
	toInt := func(v *float64) *int64 {
		if v == nil {
			return nil
		}
		n := coordFloor(math.Round(*v))
		return &n
	}
	region := CopyRegionFullValue()
	if x != nil || y != nil || x2 != nil || y2 != nil {
		region = CopyRegionPartialValue(toInt(x), toInt(y), toInt(x2), toInt(y2))
	}
	op := CopyOp{Kind: kind, Dest: dest, Region: region, Status: OpExecutableStatus()}
	switch {
	case screen:
		op.Source = CopySourceScreenRef(source)
	case src.IsGroup():
		op.Source = CopySourceGroupRef(source)
	default:
		op.Source = CopySourceLayerRef(source)
	}
	surface := g.pixelComposer.copyCurrentSurface(&op)
	if surface == nil {
		g.pushDiag("CGACT", gfxRecoverable(gfxCodeCopyUnsupported, "复制源 `%s` 没有可用像素", source.Display()))
		return
	}
	layer := g.nodes[string(dest)].layer
	g.discardLayerText(layer)
	if kind == CopyKindCopy && !src.IsGroup() {
		copyLayerAttributes(layer, src)
	}
	layer.Fill = nil

	// 快照表面尺寸与显示矩形分离（参考 state.rs:5620-5660）：
	//
	//   - 表面 = Layer 源整幅尺寸（区域块在 (0,0)、其余透明），所以绘制按
	//     自然表面尺寸（Kind.Size 清空 ⇒ 不拉伸）；
	//   - CGINFO[SX/SY]/ONMOUSE 的显示/命中矩形 = COPY 区域尺寸（DisplayRect
	//     指向的 snapshotSizes）。
	//
	// 旧实现在此处把 Kind.Size 设成表面尺寸且 DisplayRect 置 nil：对 Layer
	// 源的局部复制，表面被裁成区域，后续 SIZE 把小块横向拉伸（DIV-GFX-077
	// 的 <game-b> 按钮误高亮症状）。整幅复制时两者相等，行为不变。
	//
	// 只写 snapshotSizes（显示尺寸）：活层的 Texture/DisplayRect 是该快照唯一
	// 引用，DisplayRect 的 CGINFO/ONMOUSE 走 snapshotDisplaySize，只需这张表。
	// 不写 regions/origins/sources —— 命令时刻提交表面走 committed 采样路径，
	// 不需要它们，少一份需清理的元数据。
	copyID := CopyID(g.nextCopy())
	var display SizeU32
	if op.Source.Kind == CopySourceLayer {
		var ok bool
		display, _, ok = snapshotRegionDisplay(
			SizeU32{Width: uint32(surface.w), Height: uint32(surface.h)}, region)
		if !ok {
			display = SizeU32{Width: uint32(surface.w), Height: uint32(surface.h)}
		}
	} else {
		// Group/Screen 源表面本身已是区域尺寸，显示矩形即其尺寸。
		display = SizeU32{Width: uint32(surface.w), Height: uint32(surface.h)}
	}
	g.snapshotSizes[copyID] = display
	layer.Kind.Size = nil
	layer.DisplayRect = &copyID
	// A snapshot ID describes the layer's texture kind for queries and
	// tracing; its storage is owned exclusively by the live layer.
	layer.Texture = TextureSnapshotRef(copyID)
	layer.scaleBase = TextureRef{}
	layer.maskTransform = 0
	layer.TextureStatus = LayerExecutableStatus()
	layer.RefreshStatus()
	g.setLayerSurface(layer, surface)
	g.clearLayerTexts(dest)
	// 只在 snapshotSizes 超过软上界时回收一次，避免每条 COPY 都 O(节点数) 扫描。
	// 上界保险：即便长时间不触发，条目数也不会超过 cap + 活层引用数。
	if len(g.snapshotSizes) > snapshotMetaSoftCap {
		g.pruneUnreferencedSnapshotSizes()
	}
}

// snapshotMetaSoftCap 是 live 路径快照显示尺寸条目的软上界（每项几字节）。
const snapshotMetaSoftCap = 512

// pruneUnreferencedSnapshotSizes 丢弃不再被任何活层引用的快照显示尺寸。
//
// 命令时刻像素提交（BindLayerPixels）不写 copyLog，快照 ID 只由活层的
// Texture/DisplayRect 引用。目标层后来被 CG/CGEND 重建或删除时，旧 ID 的
// snapshotSizes 会残留；这里按活层集合 + copyLog 回收，保证反复开关菜单/
// 换图时元数据不随轮次增长（与参考 state.rs::prune_copy_log 同一目标）。
func (g *GfxState) pruneUnreferencedSnapshotSizes() {
	live := make(map[CopyID]bool, len(g.nodes))
	for _, n := range g.nodes {
		if n == nil || n.layer == nil {
			continue
		}
		if n.layer.Texture.Kind == TextureKindSnapshot {
			live[n.layer.Texture.CopyID] = true
		}
		if n.layer.DisplayRect != nil {
			live[*n.layer.DisplayRect] = true
		}
	}
	for i := range g.copyLog {
		live[g.copyLog[i].ID] = true
	}
	for id := range g.snapshotSizes {
		if !live[id] {
			delete(g.snapshotSizes, id)
		}
	}
}

func (c *FrameComposer) copyCurrentSurface(op *CopyOp) *rsSurface {
	r := c.commandRenderCtx()
	var src *rsSurface
	switch op.Source.Kind {
	case CopySourceScreen:
		src = c.commandScreen()
	case CopySourceGroup:
		// A group may be invisible on the main screen but still be a valid
		// copy source. Generate its children using the same offscreen passes.
		g := c.state
		frame := g.RenderFrame()
		nested := c.newRenderCtx(&frame)
		nested.isolated = true
		id := string(op.Source.ID)
		src = nested.ensureGroup(id)
		if src == nil {
			if l := nested.layers[id]; l != nil {
				if size := l.GroupSize(); size != nil && validLayerSurfaceSize(int64(size.Width), int64(size.Height)) {
					src = c.blankPixels(int(size.Width), int(size.Height), resolveBlankBlack)
				}
			}
		}
	case CopySourceLayer:
		layer := r.commandOperand(string(op.Source.ID))
		expandBlank := layer != nil && layer.surface == nil && layer.Texture.Kind == TextureKindSolidBlack1x1
		src = r.commandSurface(layer, expandBlank)
		if op.Kind == CopyKindCopy2 {
			if sparse := newSparseCopy(src, op.Region); sparse != nil {
				return sparse
			}
		}
	}
	// Layer 源保持源整幅尺寸（DIV-GFX-077）；Group/Screen 源裁成区域尺寸。
	// 与渲染回放路径 copySnapshotSurface 同一规范，见其注释与参考
	// soft render.rs:1042-1101。
	return copySnapshotSurface(src, op.Region, op.Source.Kind == CopySourceLayer)
}

func (c *FrameComposer) commandScreen() *rsSurface {
	frame := c.state.RenderFrame()
	if !validLayerSurfaceSize(int64(frame.Width), int64(frame.Height)) {
		return nil
	}
	r := c.newRenderCtx(&frame)
	// The surface is shared by a snapshot and must not alias the next frame's
	// reusable screen or group buffers.
	r.isolated = true
	r.execute()
	return r.screen
}

func (c *FrameComposer) blankPixels(w, h int, fill [4]uint8) *rsSurface {
	if !validLayerSurfaceSize(int64(w), int64(h)) {
		return nil
	}
	if w == 1 && h == 1 {
		r := c.commandRenderCtx()
		return solidSurfaceOf(&r, &fill)
	}
	out := newRSSurface(w, h)
	if fill != ([4]uint8{}) {
		out.fill(fill)
	}
	return out
}

func (c *FrameComposer) applyCurrentImage(op *ImageOp) bool {
	r := c.commandRenderCtx()
	target := string(op.Target)
	if target == "" {
		target = string(op.Source)
	}
	layer := r.commandOperand(target)
	if layer == nil || layer.IsGroup() {
		return false
	}
	if op.RegionFromFixed && op.Action.IsScale() {
		// CGACT consumes FX/100 relative to the subpixel part of the layer
		// position. Take that position now, not from a later frame.
		fx := layer.Transform.X - math.Floor(layer.Transform.X)
		fy := layer.Transform.Y - math.Floor(layer.Transform.Y)
		op.X, op.X2 = addF64Ptr(op.X, fx), addF64Ptr(op.X2, fx)
		op.Y, op.Y2 = addF64Ptr(op.Y, fy), addF64Ptr(op.Y2, fy)
	}
	r.surfaces = make(map[string]*rsSurface, 1)
	r.imageOp(op)
	result := r.surfaces[target]
	if result == nil {
		return false
	}
	g := c.state
	if op.Action.IsScale() && string(op.Source) != target {
		if src := r.commandOperand(string(op.Source)); src != nil {
			layer.scaleBase = src.Texture
			if src.scaleBase.Kind != TextureKindNone {
				layer.scaleBase = src.scaleBase
			}
		}
	}
	g.setLayerSurface(layer, result)
	// Record the paired layer's display operations (REVERSE/mirror) so a
	// transition sampling its base applies them once (DIV-GFX-098 helper).
	g.applyLayerMaskTransformFrom(layer, op)
	return true
}

// CaptureCurrentLayer supplies native pixels (straight RGBA), including
// modifications earlier in the same script tick. A missing layer is not a
// request for a screen capture.
//
// The caller receives a VIEW of the layer surface (SAVE packs it immediately
// and may run several ticks later). The surface is therefore marked shared: a
// later pixel command copies before writing, so the capture keeps observing
// the command-time bytes it was handed.
func (c *FrameComposer) CaptureCurrentLayer(id []byte) (CapturedImage, bool) {
	r := c.commandRenderCtx()
	path := NormalizePath(id, nil, false).Path
	layer := r.commandOperand(string(path))
	var s *rsSurface
	if layer != nil && layer.IsGroup() {
		if !c.state.isMainGroup(layer.ID) {
			return CapturedImage{}, false
		}
		s = c.commandScreen()
	} else {
		s = r.commandSurface(layer, false)
	}
	if s == nil {
		return CapturedImage{}, false
	}
	// Shared surfaces may be pinned by COPY or a texture upload. Never mutate
	// the pixels in this capture, even when SAVE writes it several ticks later.
	s.markShared()
	return CapturedImage{Width: uint32(s.w), Height: uint32(s.h), RGBA: s.pix}, true
}
