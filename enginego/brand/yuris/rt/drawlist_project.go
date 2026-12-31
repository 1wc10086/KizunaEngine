package rt

import (
	"bytes"
	"image"
	"math"

	"kizuna/enginego/core"
)

// texKey 标识纹理来源，ID 不依赖出现在哪一份清单。离屏组与同名加工层
// 分开登记：它们即使共享一个层名，也不一定指向同一块像素。
type texKey struct {
	kind       core.TexKind
	asset      string
	copyID     uint64
	rgba       uint32
	group      bool
	mask       bool
	movie      bool
	movieLayer bool
	movieFrame uint32
	tile       uint16 // 0 = whole surface; 1..n = resident upload tile
}

type drawListBuilder struct {
	r         *renderCtx
	textures  []core.TexDesc
	surfaces  map[uint32]*rsSurface
	tiles     map[uint32]uploadTile
	tileLimit int
}

func (b *drawListBuilder) tex(key texKey, surface *rsSurface) uint32 {
	return b.texForArea(key, surface, nil)
}

func (b *drawListBuilder) texForArea(key texKey, surface *rsSurface, tile *uploadTile) uint32 {
	if surface == nil {
		return 0
	}
	g := b.r.c.state
	if g.texIDsByKey == nil {
		g.texIDsByKey = make(map[texKey]uint32)
	}
	id, ok := g.texIDsByKey[key]
	if !ok {
		g.texNextID++
		id = g.texNextID
		g.texIDsByKey[key] = id
	}
	if _, ok := b.surfaces[id]; !ok {
		b.surfaces[id] = surface
		w, h := surface.w, surface.h
		if tile != nil {
			if b.tiles == nil {
				b.tiles = make(map[uint32]uploadTile)
			}
			b.tiles[id] = *tile
			w, h = tile.area.Dx(), tile.area.Dy()
		}
		b.textures = append(b.textures, core.TexDesc{
			ID: id, Kind: key.kind, Asset: key.asset, CopyID: key.copyID,
			W: uint32(w), H: uint32(h), RGBA: key.rgba, MaskRed: key.mask,
		})
	}
	return id
}

const maxRetainedTextureIDs = 4096

// projectDrawList 只下发屏幕 pass。组与加工项仍按 GfxFrame 原顺序在 Go
// 执行；宿主使用其烘焙纹理，不需要上传组内部的素材再画一次。
func (g *GfxState) projectDrawList(frame *GfxFrame, version uint32, listID uint64,
	r *renderCtx, caps core.DrawListCapabilities) (core.DrawList, *drawListBuilder) {
	dl := core.DrawList{
		Version: version,
		ListID:  listID,
		Width:   int32(frame.Width),
		Height:  int32(frame.Height),
		Nearest: filterIsNearest(frame.Filter),
		Clear:   rgbaToARGB(frame.Clear),
	}
	screen := core.DrawPass{Target: core.PassScreen, Clear: dl.Clear,
		W: uint32(frame.Width), H: uint32(frame.Height)}
	b := &drawListBuilder{r: r, surfaces: make(map[uint32]*rsSurface)}
	if dl.Nearest && caps&core.DrawListUploadTiles != 0 {
		b.tileLimit = maxUploadTiles * 2
	}
	if sp := screenPassOf(frame); sp != nil {
		screen.Ops = b.translateOps(sp.Ops)
		dl.Textures = referencedScreenTextures(b.textures, screen.Ops)
	}
	dl.Passes = []core.DrawPass{screen}
	if len(g.texIDsByKey) > maxRetainedTextureIDs {
		// Temporary sprite/snapshot names can accumulate for the whole game.
		// Keep live keys and never recycle the IDs held by an older host frame.
		live := make(map[uint32]struct{}, len(dl.Textures))
		for _, tex := range dl.Textures {
			live[tex.ID] = struct{}{}
		}
		for key, id := range g.texIDsByKey {
			if _, ok := live[id]; !ok {
				delete(g.texIDsByKey, key)
			}
		}
	}
	return dl, b
}

func referencedScreenTextures(textures []core.TexDesc, ops []core.DrawOp) []core.TexDesc {
	ids := make(map[uint32]bool, len(textures))
	for i := range ops {
		ids[ops[i].Tex] = true
		if mask := ops[i].MaskTex; mask != 0 {
			ids[mask] = true
		}
	}
	out := textures[:0]
	for _, t := range textures {
		if ids[t.ID] {
			out = append(out, t)
		}
	}
	return out
}

func (b *drawListBuilder) translateOps(ops []Op) []core.DrawOp {
	out := make([]core.DrawOp, 0, len(ops))
	for i := range ops {
		op := &ops[i]
		if op.Layer == nil || !op.Layer.Visible {
			continue
		}
		var d core.DrawOp
		var ok bool
		switch op.Kind {
		case OpLayer:
			key := texKey{kind: core.TexOffscreen, asset: string(op.Layer.ID)}
			if b.r.surfaces[key.asset] == nil {
				if tiled, done := b.translateTiles(op.Layer, op.Layer.surface, key, out); done {
					out = tiled
					continue
				}
			}
			d, ok = b.translateLayer(op.Layer, b.layerTexture(op.Layer))
		case OpGroup:
			if op.Group == nil {
				continue
			}
			id := string(op.Group.Offscreen)
			group := b.r.ensureGroup(id)
			key := texKey{kind: core.TexOffscreen, asset: id, group: true}
			if tiled, done := b.translateTiles(op.Layer, group, key, out); done {
				out = tiled
				continue
			}
			d, ok = b.translateLayer(op.Layer, b.tex(key, group))
			d.Kind = core.OpKindGroup
		case OpTransition:
			d, ok = b.translateTransition(op.Transition)
		}
		if ok {
			out = append(out, d)
		}
	}
	return out
}

// Split only 1:1 point-sampled normal layers. Each tile is a nonoverlapping
// part of the original draw. Filtering, layer scaling and transition sampling
// still need a contiguous texture, and the Go rasterizer never uses the split.
func (b *drawListBuilder) translateTiles(l *Layer, s *rsSurface, key texKey, ops []core.DrawOp) ([]core.DrawOp, bool) {
	if b.tileLimit == 0 || s == nil || s.tiles == nil || l.Blend.EngineEffective() != BlendNormal ||
		len(s.tiles.cells) > b.tileLimit {
		return ops, false
	}
	d, ok := layerGeometry(l, s)
	if !ok || d.W != int32(s.w) || d.H != int32(s.h) {
		return ops, false
	}
	visible := s.bounds().Intersect(image.Rect(-int(d.X), -int(d.Y),
		b.r.frame.Width-int(d.X), b.r.frame.Height-int(d.Y)))
	if d.Clip != nil {
		clip := *d.Clip
		visible = visible.Intersect(image.Rect(int(clip[0])-int(d.X), int(clip[1])-int(d.Y),
			int(clip[2])-int(d.X), int(clip[3])-int(d.Y)))
	}
	if visible.Empty() {
		return ops, true
	}
	for y := visible.Min.Y / uploadTileHeight; y <= (visible.Max.Y-1)/uploadTileHeight; y++ {
		for x := visible.Min.X / uploadTileWidth; x <= (visible.Max.X-1)/uploadTileWidth; x++ {
			tile := s.uploadTile(y*s.tiles.cols + x)
			if !s.uploadTileVisible(tile) {
				continue
			}
			key.tile = uint16(tile.index + 1)
			draw := d
			draw.Tex = b.texForArea(key, s, &tile)
			draw.X += int32(tile.area.Min.X)
			draw.Y += int32(tile.area.Min.Y)
			draw.W, draw.H = int32(tile.area.Dx()), int32(tile.area.Dy())
			ops = append(ops, draw)
			b.tileLimit--
		}
	}
	return ops, true
}

func (b *drawListBuilder) translateLayer(l *Layer, texID uint32) (core.DrawOp, bool) {
	if texID == 0 {
		return core.DrawOp{}, false
	}
	d, ok := layerGeometry(l, b.surfaces[texID])
	d.Tex = texID
	return d, ok
}

// layerGeometry shares the normal layer transform with the upload tile path.
func layerGeometry(l *Layer, surface *rsSurface) (core.DrawOp, bool) {
	// 几何与 drawSurface 同口径：自然尺寸 → ImageSize 覆盖 → 仿射缩放 → round。
	baseW, baseH := int32(surface.w), int32(surface.h)
	if size := l.ImageSize(); size != nil {
		if size.Width > 0 {
			baseW = int32(size.Width)
		}
		if size.Height > 0 {
			baseH = int32(size.Height)
		}
	}
	sx, sy := l.AffineScale()
	dw := int32(math.Round(float64(baseW) * sx))
	dh := int32(math.Round(float64(baseH) * sy))
	if dw == 0 || dh == 0 {
		return core.DrawOp{}, false
	}
	x := int32(math.Round(l.Transform.X))
	y := int32(math.Round(l.Transform.Y))
	// 负尺寸 = 翻转（与 drawSurface 的 flipX/flipY 同义，且左上角随之平移）。
	if dw < 0 {
		x -= -dw
	}
	if dh < 0 {
		y -= -dh
	}
	d := core.DrawOp{
		Kind:  core.OpKindLayer,
		X:     x,
		Y:     y,
		W:     dw,
		H:     dh,
		Alpha: layerAlphaUnit(l.Alpha),
		Blend: blendCode(l.Blend),
	}
	if l.Clip != nil {
		// Use the same half-open clip as the software rasterizer.
		if l.Clip.Width <= 0 || l.Clip.Height <= 0 {
			return core.DrawOp{}, false
		}
		clip := [4]int32{
			int32(l.Clip.X), int32(l.Clip.Y),
			int32(l.Clip.X + l.Clip.Width),
			int32(l.Clip.Y + l.Clip.Height),
		}
		d.Clip = &clip
	}
	return d, true
}

// translateTransition 与 CPU 同样先取本层加工表面，遮罩则优先取配对层基图。
func (b *drawListBuilder) translateTransition(tr *TransitionDraw) (core.DrawOp, bool) {
	if tr == nil || tr.Layer == nil {
		return core.DrawOp{}, false
	}
	fromID := b.transitionTexture(tr.FromLayer, tr.From, false)
	if fromID == 0 {
		return b.translateLayer(tr.Layer, b.layerTexture(tr.Layer))
	}
	d, ok := b.translateLayer(tr.Layer, fromID)
	if !ok || tr.TA < 1 {
		return d, ok
	}
	maskID := b.textureRefVariant(tr.ToBase, b.r.transitionBaseFill(tr.ToLayer), true)
	if maskID == 0 {
		maskID = b.transitionTexture(tr.ToLayer, tr.To, true)
	} else {
		d.MaskTransform = uint8(tr.MaskTransform)
	}
	if maskID != 0 {
		d.Kind = core.OpKindTransition
		d.MaskTex = maskID
		d.Fade = tr.Fade
		d.TA = int32(tr.TA)
		d.Alpha = float32(pscLayerAlpha8(int32(tr.Layer.Alpha))) / 255
	}
	return d, true
}

func (b *drawListBuilder) layerTexture(l *Layer) uint32 {
	return b.layerTextureVariant(l, false)
}

func (b *drawListBuilder) layerTextureVariant(l *Layer, mask bool) uint32 {
	id := string(l.ID)
	if s := b.r.surfaces[id]; s != nil {
		return b.tex(texKey{kind: core.TexOffscreen, asset: id, mask: mask}, s)
	}
	if l.surface != nil {
		return b.tex(texKey{kind: core.TexOffscreen, asset: id, mask: mask}, l.surface.dense())
	}
	if copyID := l.DisplayRect; copyID != nil {
		if tex := b.textureRefVariant(TextureSnapshotRef(*copyID), nil, mask); tex != 0 {
			return tex
		}
	}
	if l.Texture.Kind == TextureKindMovie {
		// YMV is decoded by Go. Keep one upload ID per layer so a long clip
		// replaces its preceding frame instead of filling the host image cache.
		return b.tex(texKey{kind: core.TexOffscreen, asset: id, movieLayer: true, mask: mask},
			b.r.resolveTexture(l.Texture, nil, id, resolveBlankBlack))
	}
	return b.textureRefVariant(l.Texture, l.Fill, mask)
}

func (b *drawListBuilder) transitionTexture(id *LayerID, t TextureRef, mask bool) uint32 {
	var l *Layer
	if id != nil {
		key := string(*id)
		if s := b.r.surfaces[key]; s != nil {
			return b.tex(texKey{kind: core.TexOffscreen, asset: key, mask: mask}, s)
		}
		l = b.r.layers[key]
		if l != nil && l.surface != nil {
			return b.layerTextureVariant(l, mask)
		}
	}
	if l != nil && t.Kind == TextureKindMovie && l.Texture.Kind == t.Kind &&
		l.Texture.Frame == t.Frame && bytes.Equal(l.Texture.Asset, t.Asset) {
		return b.layerTextureVariant(l, mask)
	}
	var fill *[4]uint8
	if l != nil {
		fill = l.Fill
	}
	if tex := b.textureRefVariant(t, fill, mask); tex != 0 {
		return tex
	}
	if l != nil {
		return b.layerTextureVariant(l, mask)
	}
	return 0
}

// A source that also appears as a visible layer gets two handles: changing its
// upload format in place would corrupt the ordinary image (or erase mask R).
func (b *drawListBuilder) textureRefVariant(t TextureRef, fill *[4]uint8, mask bool) uint32 {
	var key texKey
	switch t.Kind {
	case TextureKindAsset:
		key = texKey{kind: core.TexAsset, asset: string(t.Asset)}
	case TextureKindSolidBlack1x1:
		rgba := uint32(0xFF000000)
		if fill != nil {
			rgba = rgbaToARGB(*fill)
		}
		key = texKey{kind: core.TexSolid, rgba: rgba}
	case TextureKindSnapshot:
		key = texKey{kind: core.TexSnapshot, copyID: uint64(t.CopyID)}
	case TextureKindOffscreen:
		key = texKey{kind: core.TexOffscreen, asset: string(t.ID), group: true}
	case TextureKindMovie:
		// A command-time base can refer to a different frame than the
		// currently visible YMV layer. Use a separate immutable texture key.
		key = texKey{kind: core.TexOffscreen, asset: string(t.Asset), movie: true, movieFrame: t.Frame}
	default:
		return 0
	}
	key.mask = mask
	return b.tex(key, b.r.resolveTexture(t, fill, "", resolveBlankBlack))
}

// --- 小工具 ---

// screenPassOf 取屏幕 pass（Target.Kind == Screen）。
func screenPassOf(frame *GfxFrame) *Pass {
	for i := range frame.Passes {
		if frame.Passes[i].Target.Kind == PassTargetScreen {
			return &frame.Passes[i]
		}
	}
	return nil
}

// filterIsNearest 报告采样是否最近邻（Filter.Mag/Min 为 FilterPoint 时）。
//
// 引擎的过滤设置只有 0=POINT / 1=LINEAR / 2=ANISOTROPIC；POINT 即最近邻。
// 与 frame_render 的取样口径一致：像素采样类查询必须用最近邻才能命中
// 与 CPU 合成逐像素相同的像素。
func filterIsNearest(f TextureFilter) bool {
	return f.Mag == FilterPoint || f.Min == FilterPoint
}

// layerAlphaUnit 把官方 A（0..256）折成 0..1，与 drawSurface 的 clamp 一致。
func layerAlphaUnit(a int16) float32 {
	if a <= 0 {
		return 0
	}
	if a > 255 {
		return 1
	}
	return float32(a) / 255
}

// rgbaToARGB 把 GfxFrame.Clear（RGBA8）转成 0xAARRGGBB。
func rgbaToARGB(c [4]uint8) uint32 {
	return uint32(c[3])<<24 | uint32(c[0])<<16 | uint32(c[1])<<8 | uint32(c[2])
}

// blendCode 把 BlendMode 折成宿主侧常量（与 Flutter 的映射见 Dart 侧）。
//
// 只发 EngineEffective 归一后的值，避免宿主把"官方无实现"的 MODE 4/8/10..18
// 当成真实混合模式。
func blendCode(m BlendMode) uint8 {
	switch m.EngineEffective() {
	case BlendNormal:
		return 0
	case BlendAdd:
		return 1
	case BlendSubtract:
		return 2
	case BlendMultiply:
		return 3
	case BlendScreen:
		return 4
	case BlendLighten:
		return 5
	case BlendDarken:
		return 6
	case BlendDifference:
		return 7
	case BlendExclusion:
		return 8
	default:
		return 0
	}
}

// DrawListUnsupported 报告本帧是否存在**清单和烘焙都无法表达**的内容。
//
// 关键区分（这是 GPU 合成架构的核心判断）：
//   - `OpCopy`/`OpImage` 是"渲染到纹理"的像素加工，**Go 侧烘焙器会执行它们**
//     （BakeDrawList 跑 texturePass + 组离屏 pass），产出的是纹理像素。
//     宿主只需把纹理按几何叠起来。⇒ **不算不支持**。
//   - `OpMask`（MID 外部掩码）需要双采样器 shader 且官方本身未取证，
//     Stage 1 暂不表达 ⇒ 退回位图。
//
// 之前的实现把 Copy/Image 也判成不支持，导致**每一帧都退回位图**（实测
// 300/300 fallback）——因为 VN 每帧都有 CGACT（文字缓冲清屏、按钮快照）。
// 那样这套清单路径等于完全没生效。
func (g *GfxState) DrawListUnsupported(frame *GfxFrame) string {
	return g.DrawListUnsupportedFor(frame, 0)
}

func (g *GfxState) DrawListUnsupportedFor(frame *GfxFrame, caps core.DrawListCapabilities) string {
	for pi := range frame.Passes {
		for oi := range frame.Passes[pi].Ops {
			if frame.Passes[pi].Ops[oi].Kind == OpMask {
				return "mask"
			}
		}
	}
	if frame.Movie != nil {
		// Full-screen MOVIE is handled by the device player. Decoded YMV
		// layer surfaces and already-baked YMV groups are ordinary textures.
		return "movie"
	}
	// 屏幕上的非 Normal 模式必须由 Go 合成；Flutter 的 BlendMode 与引擎的
	// 固定管线不等价。组和纹理 pass 已在 Go 烘焙，只需要检查实际呈现的 pass。
	for i := range frame.Passes {
		p := &frame.Passes[i]
		if p.Target.Kind != PassTargetScreen {
			continue
		}
		for j := range p.Ops {
			op := &p.Ops[j]
			if op.Layer == nil || !op.Layer.Visible {
				continue
			}
			if op.Kind == OpTransition && (caps&core.DrawListTransitionPSC == 0 || !filterIsNearest(frame.Filter)) {
				// The shader consumes an opaque raw-R mask and point samples at
				// engine-pixel centers. Other presenters/filters keep the soft path.
				return "transition"
			}
			if op.Layer.Blend.EngineEffective() != BlendNormal {
				return "blend"
			}
		}
	}
	return ""
}
