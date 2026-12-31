// FVP renders the prim 0 tree, overlays scene transitions, then draws the
// custom root on top. TextRun carries text geometry to the Flutter host.
package session

import (
	"fmt"
	"image"
	"math"
	"unsafe"

	fvpres "kizuna/enginego/brand/fvp/resource"
	fvpsys "kizuna/enginego/brand/fvp/syscall"
	"kizuna/enginego/core"
)

// A full-screen opaque 24-bit background is independent of earlier layers.
// Keep its filtered pixels when a foreground sprite or dialogue is moving.
type backgroundKey struct {
	image      *fvpres.Image
	generation uint64
}

// Compose 把当前帧写入宿主缓冲；状态指纹未变且已有帧时返回 (false, nil)。
func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.world == nil {
		return false, errNotOpen
	}
	width, height := s.info.Width, s.info.Height
	size := width * height * 4
	if dst == nil || n < size {
		return false, fmt.Errorf("fvp: compose buffer has %d bytes, need %d", n, size)
	}
	s.updateTextSurfacesLocked()
	sig := s.stateSignatureLocked()
	cursor := s.cursorLocked()
	target := unsafe.Slice((*byte)(dst), size)
	if sig == s.lastSig && s.lastSig != 0 && len(s.framePixels) == size && !s.wantsPrevFrame {
		if cursor == s.lastCursor {
			return false, nil
		}
		// Cursors are independent OS overlays in rfvp. Preserve that ordering
		// and keep cursor motion out of the scene's framebuffer snapshots.
		copy(target, s.framePixels)
		cursor.draw(target, width, height)
		s.lastCursor = cursor
		return true, nil
	}
	// Sprt(-1) 要画上一帧：在清屏前快照（Rust 在 render 开头抓 framebuffer）。
	// Only framebuffer-feedback sprites require two full buffers. Rotate the
	// buffers instead of copying a screen-sized image on each feedback frame.
	s.captureMaskFrameLocked(size)
	var prevFrame []byte
	if len(s.framePixels) == size && s.lastSig != 0 && s.wantsPrevFrame {
		s.framePixels, s.previousPixels = s.previousPixels, s.framePixels
		prevFrame = s.previousPixels
	}
	s.wantsPrevFrame = false
	if len(s.framePixels) != size {
		s.framePixels = make([]byte, size)
	}
	pixels := s.framePixels
	row := pixels[:width*4]
	for i := 0; i < len(row); i += 4 {
		row[i], row[i+1], row[i+2], row[i+3] = 0, 0, 0, 255
	}
	for filled := len(row); filled < size; {
		filled += copy(pixels[filled:], pixels[:filled])
	}
	s.textRuns = s.textRuns[:0]
	s.composeSeq = 0
	s.drawPrimsLocked(pixels, width, height, prevFrame)
	s.lastSig = sig
	copy(target, pixels)
	cursor.draw(target, width, height)
	s.lastCursor = cursor
	return true, nil
}

// stateSignatureLocked 状态指纹：prim 全字段 + 图槽关键字段 + 文本行 + 溶解进度桶。
// 位图内容本身（同代次内像素变化）不进指纹——靠 GraphBuff.Generation 在 Load 时递增兜底。
func (s *Session) stateSignatureLocked() uint64 {
	w := s.world
	const prime = 1099511628211
	h := uint64(14695981039346656037)
	mix := func(v uint64) {
		h ^= v
		h *= prime
	}
	if w == nil {
		return h
	}
	if w.Prims != nil {
		for id := int32(0); id <= 4095; id++ {
			p := w.Prims.Get(id)
			if p == nil || !p.Draw {
				continue
			}
			mix(uint64(id))
			mix(uint64(p.Type))
			mix(uint64(uint16(p.X)) | uint64(uint16(p.Y))<<16 | uint64(uint16(p.W))<<32 | uint64(uint16(p.H))<<48)
			mix(uint64(uint16(p.U)) | uint64(uint16(p.V))<<16 | uint64(uint16(p.OpX))<<32 | uint64(uint16(p.OpY))<<48)
			mix(uint64(uint16(p.Rotation)) | uint64(uint16(p.FactorX))<<16 | uint64(uint16(p.FactorY))<<32)
			mix(uint64(uint16(p.TextureID)) | uint64(uint16(p.Tile))<<16 | uint64(uint16(p.TextIndex))<<32)
			mix(uint64(p.Alpha) | uint64(boolBit(p.Blend))<<8 | uint64(boolBit(p.Draw))<<16 | uint64(boolBit(p.Paused))<<24)
			mix(uint64(uint16(p.Z)) | uint64(p.Attr)<<16)
			mix(uint64(uint16(p.Parent)) | uint64(uint16(p.PrevSibling))<<16 | uint64(uint16(p.NextSibling))<<32 |
				uint64(uint16(p.FirstChild))<<48)
			mix(uint64(uint16(p.Sprt)))
		}
	}
	if w.Graphs != nil {
		for i := 0; i < 4096; i++ {
			g := w.Graphs.Get(i)
			if g == nil || g.Image == nil {
				continue
			}
			mix(uint64(i))
			mix(g.Generation | uint64(boolBit(g.Dirty))<<60)
			mix(uint64(g.OffsetX) | uint64(g.OffsetY)<<16 | uint64(g.U)<<32 | uint64(g.V)<<48)
			mix(uint64(g.Width) | uint64(g.Height)<<16 | uint64(g.Typ)<<32)
			mix(uint64(uint16(g.Tile)) | uint64(uint16(g.R))<<16 | uint64(uint16(g.G))<<32 | uint64(uint16(g.B))<<48)
			if g.Image != nil {
				mix(uint64(g.Image.Width) | uint64(g.Image.Height)<<32)
			}
		}
	}
	for slot := range w.Texts {
		tmgr := w.Texts[slot]
		if tmgr == nil {
			continue
		}
		mix(uint64(tmgr.VisualRevision))
		mix(uint64(uint32(tmgr.VisibleRunes)))
	}
	if w.Colors != nil {
		for _, color := range w.Colors.Entries {
			mix(uint64(color.Uint32()))
		}
		mix(uint64(w.Colors.TileColor(-1).Uint32()))
	}
	mix(uint64(uint32(w.CustomRootID)) | boolBit(w.HasCustomRoot)<<32)
	if w.Motion != nil {
		motion := w.Motion
		mix(uint64(uint32(motion.GetV3DX())))
		mix(uint64(uint32(motion.GetV3DY())))
		mix(uint64(uint32(motion.GetV3DZ())))
		mix(uint64(motion.Dissolve.Serial)<<32 | uint64(motion.Dissolve.Type))
		mix(uint64(math.Float32bits(motion.Dissolve.Alpha)))
		mix(uint64(math.Float32bits(motion.Dissolve2.Alpha)))
		mix(uint64(motion.Dissolve.ColorID) | uint64(motion.Dissolve2.ColorID)<<32)
		for _, snow := range motion.SnowMotions() {
			if snow.Enabled {
				mix(snow.Revision)
			}
		}
	}
	if w.MoviePlaying {
		mix(0x4D4F5649)
	}
	return h
}

func boolBit(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

// drawPrimsLocked 深度优先遍历并绘制，顺带收集 TextRun。
// 主遍与自定义根遍各用一份 visit：render_tree 的 visit 数组是每遍新建的，
// 所以 PrimExitGroup 的根即使已在主遍画过，也会再画一次（原版行为）。
func (s *Session) drawPrimsLocked(pixels []byte, fw, fh int, prevFrame []byte) {
	w := s.world
	if w.Prims == nil {
		return
	}
	traverse := func(roots []int32) {
		var visited [4096]bool
		var walk func(id int32, parentX, parentY int32, depth int)
		walk = func(id int32, parentX, parentY int32, depth int) {
			if depth > 4096 {
				return
			}
			p := w.Prims.Get(id)
			if p == nil {
				return
			}
			// visit：同一遍内一个 prim 只走一次（防环也防菱形重复绘制）。
			if int(id) < len(visited) {
				if visited[id] {
					return
				}
				visited[id] = true
			}
			// Draw=false 跳过整棵子树：render_tree 在取子节点之前就 return，
			// 不是只跳过节点自身（与 prim_hit 的 Draw 链判定不同）。
			if !p.Draw {
				return
			}
			// Sprt 链：自环/超长链照 Rust 直接放弃。
			drawID := id
			sprt := p.Sprt
			for steps := 0; sprt != fvpres.InvalidPrimHandle; steps++ {
				if steps >= 4096 || sprt < 0 || int(sprt) >= w.Prims.Len() {
					return
				}
				sp := w.Prims.Get(int32(sprt))
				if sp == nil || !sp.Draw {
					return
				}
				drawID = int32(sprt)
				sprt = sp.Sprt
			}
			dp := w.Prims.Get(drawID)
			if dp == nil {
				return
			}
			nodeX := parentX + int32(p.X)
			nodeY := parentY + int32(p.Y)
			alpha := int(p.Alpha)
			s.composeSeq++
			switch dp.Type {
			case primTypeTextW:
				s.drawTextPrimLocked(pixels, fw, fh, dp, nodeX, nodeY, alpha)
			case primTypeTileW:
				s.drawTilePrimLocked(pixels, fw, fh, dp, nodeX, nodeY, alpha)
			case primTypeSprtW:
				s.drawSprtPrimLocked(pixels, fw, fh, dp, nodeX, nodeY, alpha, prevFrame)
			case primTypeSnowW:
				s.drawSnowPrimLocked(pixels, fw, fh, dp, nodeX, nodeY, alpha)
			}
			// 子链取**解析后** prim 的子节点，父位移只累加基 prim 的 X/Y：
			// render_tree 里 first_child = draw_prim.get_first_child_idx()，
			// next_parent = parent + draw_x（支点不传给子节点）。
			for child, count := dp.FirstChild, 0; child != fvpres.InvalidPrimHandle && count < len(visited); count++ {
				next := w.Prims.Get(int32(child))
				if next == nil || visited[child] {
					break
				}
				walk(int32(child), nodeX, nodeY, depth+1)
				child = next.NextSibling
			}
		}
		for _, r := range roots {
			walk(r, 0, 0, 0)
		}
	}
	traverse([]int32{0})
	s.applyDissolveLocked(pixels, fw, fh)
	if w.HasCustomRoot && w.CustomRootID != 0 {
		traverse([]int32{w.CustomRootID})
	}
}

// prim 类型数值镜像（与 syscall/graph.go 同口径，避免跨包常量依赖假设）。
const (
	primTypeTileW fvpres.PrimType = 2
	primTypeSprtW fvpres.PrimType = 4
	primTypeTextW fvpres.PrimType = 5
	primTypeSnowW fvpres.PrimType = 7
)

func (s *Session) drawTextPrimLocked(pixels []byte, fw, fh int, p *fvpres.Prim, nodeX, nodeY int32, alpha int) {
	w := s.world
	slot := int(p.TextIndex)
	if slot < 0 || slot >= len(w.Texts) || w.Texts[slot] == nil {
		return
	}
	text := w.Texts[slot]
	stamp := &s.textSurfaces[slot]
	graph := w.Graphs.Get(4064 + slot)
	raster := stamp.image != nil && graph.Image == stamp.image
	offX, offY, pivotX, pivotY := float64(text.OffsetX), float64(text.OffsetY), 0.0, 0.0
	if p.Attr&2 != 0 {
		pivotX, pivotY = float64(p.OpX), float64(p.OpY)
	} else {
		pivotX, pivotY = float64(graph.U), float64(graph.V)
	}
	requestOrigin := image.Point{}
	if raster {
		region := stamp.content
		if p.Attr&1 != 0 {
			width, height := int(p.W), int(p.H)
			if width <= 0 {
				width = graph.DisplayWidth()
			}
			if height <= 0 {
				height = graph.DisplayHeight()
			}
			requestOrigin = image.Pt(int(p.U), int(p.V))
			region = region.Intersect(image.Rectangle{Min: requestOrigin, Max: requestOrigin.Add(image.Pt(width, height))})
		}
		if region.Empty() {
			return
		}
		// Text UV is relative to TextBuff. The graph offset moves the
		// destination and must not be subtracted from the logical crop.
		drawOffset := region.Min.Sub(requestOrigin)
		xf := s.buildXform(p, nodeX, nodeY, offX+float64(drawOffset.X), offY+float64(drawOffset.Y), pivotX, pivotY)
		tw, th := float64(stamp.image.Width), float64(stamp.image.Height)
		drawTexturedQuad(pixels, fw, fh, stamp.image, xf, float64(region.Dx()), float64(region.Dy()),
			float64(region.Min.X)/tw, float64(region.Min.Y)/th, float64(region.Max.X)/tw, float64(region.Max.Y)/th,
			alpha, p.Blend, true, false)
	}
	xf := s.buildXform(p, nodeX, nodeY, offX-float64(requestOrigin.X), offY-float64(requestOrigin.Y), pivotX, pivotY)
	s.appendSlotTextLocked(text, xf, int32(p.Z), alpha, raster)
}

func (s *Session) appendSlotTextLocked(text *fvpres.TextManager, xf affXform, layer int32, alpha int, raster bool) {
	if alpha == 0 || xf.sx == 0 || xf.sy == 0 {
		return
	}
	style := text.Style
	rotation := math.Atan2(xf.sin*xf.sy, xf.cos*xf.sx) * 180 / math.Pi
	scale := math.Abs(xf.sy)
	appendRun := func(content string, x, y, size, font, outline int32, color, stroke uint32) {
		if content == "" || size <= 0 {
			return
		}
		posX, posY := xf.apply(float64(x), float64(y))
		family, _ := s.world.FontNameByID(font)
		run := core.TextRun{
			Text:        content,
			X:           int32(math.Round(posX)),
			Y:           int32(math.Round(posY)),
			Size:        max(1, int32(math.Round(float64(size)*scale))),
			FontFamily:  family,
			Color:       color,
			StrokeColor: stroke,
			StrokeWidth: outline,
			ShadowX:     style.ShadowDist,
			ShadowY:     style.ShadowDist,
			ShadowColor: style.Color3,
			Order:       s.composeSeq,
			Layer:       layer,
			Seq:         s.composeSeq,
			Rotation:    rotation,
			Alpha:       float32(alpha) / 255,
			HasAlpha:    alpha < 255,
		}
		if raster {
			run.Align |= core.TextRunPixelsPresent
		}
		s.textRuns = append(s.textRuns, run)
	}
	for _, line := range text.VisibleLines() {
		appendRun(line.Text, line.X, line.Y, line.Size, line.StyleFont, style.OutlineSize, line.Color, line.Color2)
		for _, ruby := range line.RubyRuns {
			appendRun(ruby.Text, ruby.X, ruby.Y, ruby.Size, ruby.Font, ruby.Outline, ruby.Color, ruby.Color2)
		}
	}
}

// drawTilePrimLocked Tile prim：整块填色。位置只累加父位移 + 自身 X/Y，
// 不应用支点/旋转/缩放（renderer.rs draw_tile_prim 的注释：draw_color_tile 只用
// parent position + tile X/Y + W/H）；alpha = prim.Alpha × 调色板 A /255。
func (s *Session) drawTilePrimLocked(pixels []byte, fw, fh int, p *fvpres.Prim, nodeX, nodeY int32, alpha int) {
	w := s.world
	dw, dh := int32(p.W), int32(p.H)
	if dw <= 0 || dh <= 0 {
		return
	}
	var c fvpres.ColorItem
	if w.Colors != nil {
		c = w.Colors.TileColor(p.Tile)
	}
	a := alpha * int(c.A) / 255
	if a <= 0 {
		return
	}
	x0 := max32(nodeX, 0)
	y0 := max32(nodeY, 0)
	x1 := min32(nodeX+dw, int32(fw))
	y1 := min32(nodeY+dh, int32(fh))
	for y := y0; y < y1; y++ {
		row := int(y) * fw * 4
		for x := x0; x < x1; x++ {
			i := row + int(x)*4
			if p.Blend {
				pixels[i] = clampByte(int(pixels[i]) + int(c.R)*a/255)
				pixels[i+1] = clampByte(int(pixels[i+1]) + int(c.G)*a/255)
				pixels[i+2] = clampByte(int(pixels[i+2]) + int(c.B)*a/255)
				continue
			}
			pixels[i] = blendChan(pixels[i], c.R, a)
			pixels[i+1] = blendChan(pixels[i+1], c.G, a)
			pixels[i+2] = blendChan(pixels[i+2], c.B, a)
		}
	}
}

// drawSnowPrimLocked Snow prim（type 7）：TextureID 是**雪套编号**，不是图槽；
// 每片雪花再按 sm.TextureID + variant 选图（renderer.rs draw_snow_prim）。
// 只做平移：位置 = 父位移 + prim X/Y + 片坐标 - 半片尺寸；不应用旋转/缩放/支点。
func (s *Session) drawSnowPrimLocked(pixels []byte, fw, fh int, p *fvpres.Prim, nodeX, nodeY int32, alpha int) {
	w := s.world
	snowID := int32(p.TextureID)
	if snowID < 0 || w.Motion == nil || w.Graphs == nil {
		return
	}
	sm := w.Motion.SnowMotionAt(uint32(snowID))
	if sm == nil || !sm.Enabled || sm.FlakeCount <= 0 ||
		sm.TextureID < 0 || sm.FlakeW <= 1 || sm.FlakeH <= 1 {
		return
	}
	// 三段 alpha 插值：a0/a1/a2 对应 Rust 的 color_r / color_b_or_extra / color_g。
	// 注意 resource.SnowMotion 的命名：ColorB 装的是 color_b_or_extra（第二段，不是蓝色），
	// ColorG 才是第三段（见 SetSnowMotion 的参数顺序 a15/a16/a18）。
	a0 := float64(sm.ColorR)
	a1 := float64(sm.ColorB)
	a2 := float64(sm.ColorG)
	p0 := float64(sm.PeriodMin)
	p1 := float64(sm.TimeOverride)
	p2 := float64(sm.PeriodMax)
	baseTex := sm.TextureID
	vcnt := sm.VariantCount
	if vcnt < 1 {
		vcnt = 1
	}
	tileWCfg := float64(sm.FlakeW - 1)
	tileHCfg := float64(sm.FlakeH - 1)
	count := int(sm.FlakeCount)
	if count > len(sm.FlakePtrs) {
		count = len(sm.FlakePtrs)
	}
	if count > 1024 {
		count = 1024
	}
	for j := 0; j < count; j++ {
		idx := sm.FlakePtrs[j]
		if idx < 0 || idx >= len(sm.Flakes) {
			continue
		}
		flake := &sm.Flakes[idx]
		period := float64(flake.Period)
		var au8 float64
		switch {
		case period <= p0 || p1 <= p0:
			au8 = a0
		case period <= p1:
			au8 = a0 + (period-p0)*(a1-a0)/(p1-p0)
		case period <= p2 && p2 > p1:
			au8 = a1 + (period-p1)*(a2-a1)/(p2-p1)
		default:
			au8 = a2
		}
		au8 = clampF(au8, 0, 255)
		// Rust: alpha = (alpha_u8/255) * draw_alpha；blit 的 alpha 参数已是 0..255，
		// 故这里折成 au8*primAlpha/255 再交给 blit 乘像素 A。
		a := int(au8 * float64(alpha) / 255)
		graphID := baseTex + int32(flake.VariantIdx%uint32(vcnt))
		if graphID < 0 {
			continue
		}
		g := w.Graphs.Get(int(graphID))
		if g == nil || g.Image == nil {
			continue
		}
		tw, th := g.Image.Width, g.Image.Height
		if tw <= 0 || th <= 0 {
			continue
		}
		scale := 1.0
		if period > 0 {
			scale = 1000.0 / float64(period)
		}
		tileW := clampF(math.Min(tileWCfg, float64(tw)-1), 0, float64(tw))
		tileH := clampF(math.Min(tileHCfg, float64(th)-1), 0, float64(th))
		ww := tileW * scale
		hh := tileH * scale
		// 平移矩阵：粒子中心对齐（Mat4::from_translation）。
		xf := affXform{
			ox:  float64(nodeX) + float64(flake.X) - ww/2,
			oy:  float64(nodeY) + float64(flake.Y) - hh/2,
			cos: 1, sin: 0, sx: 1, sy: 1,
		}
		drawTexturedQuad(pixels, fw, fh, g.Image, xf, ww, hh,
			0, 0, tileW/float64(tw), tileH/float64(th), a, p.Blend, g.LoadKind == fvpres.GraphLoadGaijiGlyph, false)
	}
}

// drawSprtPrimLocked Sprt prim：按 TextureID 选图（-1 上一帧、-2 影片面、>=0 图槽），
// 再按 Attr&1 决定源矩形，Attr&2/图槽 U/V 决定支点，最后走仿射四边形。
func (s *Session) drawSprtPrimLocked(pixels []byte, fw, fh int, p *fvpres.Prim, nodeX, nodeY int32, alpha int, prevFrame []byte) {
	w := s.world
	texID := int32(p.TextureID)
	if texID == -1 {
		s.wantsPrevFrame = true
		s.drawPrevFramePrimLocked(pixels, fw, fh, p, nodeX, nodeY, alpha, prevFrame)
		return
	}
	var graphID int32
	switch {
	case texID >= 0:
		graphID = texID
	case texID == -2:
		graphID = fvpsys.MovieGraphID
	default:
		return
	}
	if w.Graphs == nil {
		return
	}
	g := w.Graphs.Get(int(graphID))
	if g == nil || g.Image == nil {
		return
	}
	tw, th := g.Image.Width, g.Image.Height
	if tw <= 0 || th <= 0 {
		return
	}
	// 源矩形与裁剪照 draw_sprite_prim：Attr&1 才用 prim 的 U/V/W/H，
	// 否则整图 (0,0,graph.Width,graph.Height)。
	var dw, dh, u, v, clipX, clipY float64
	if p.Attr&1 != 0 {
		dw, dh = float64(p.W), float64(p.H)
		if dw <= 0 {
			dw = float64(g.Width)
		}
		if dh <= 0 {
			dh = float64(g.Height)
		}
		u = float64(p.U) - float64(g.OffsetX)
		v = float64(p.V) - float64(g.OffsetY)
		if u < 0 {
			clipX = -u
			dw += u
			u = 0
		}
		if v < 0 {
			clipY = -v
			dh += v
			v = 0
		}
		if dw > float64(tw)-u {
			dw = float64(tw) - u
		}
		if dh > float64(th)-v {
			dh = float64(th) - v
		}
	} else {
		dw, dh = float64(g.Width), float64(g.Height)
	}
	if dw <= 0 || dh <= 0 {
		return
	}
	// 支点：Attr&2 用 OP，否则用图槽 U/V（不是 0）。
	pivotX, pivotY := float64(g.U), float64(g.V)
	if p.Attr&2 != 0 {
		pivotX, pivotY = float64(p.OpX), float64(p.OpY)
	}
	xf := s.buildXform(p, nodeX, nodeY,
		float64(g.OffsetX)+clipX, float64(g.OffsetY)+clipY, pivotX, pivotY)
	opaque := graphID < fvpsys.MovieGraphID && alpha == 255 && !p.Blend && g.LoadKind == fvpres.GraphLoadTexture &&
		g.Typ == uint16(fvpres.TextureSingle24Bit)
	if opaque &&
		xf.ox == 0 && xf.oy == 0 && xf.cos == 1 && xf.sx == 1 && xf.sy == 1 &&
		u == 0 && v == 0 && dw == float64(fw) && dh == float64(fh) && tw == fw && th == fh {
		key := backgroundKey{image: g.Image, generation: g.Generation}
		if s.backgroundKey != key || len(s.backgroundPixels) != len(pixels) {
			if len(s.backgroundPixels) != len(pixels) {
				s.backgroundPixels = make([]byte, len(pixels))
			}
			drawTexturedQuad(s.backgroundPixels, fw, fh, g.Image, xf, dw, dh, 0, 0, 1, 1, 255, false, false, true)
			s.backgroundKey = key
		}
		copy(pixels, s.backgroundPixels)
		return
	}
	drawTexturedQuad(pixels, fw, fh, g.Image, xf, dw, dh,
		u/float64(tw), v/float64(th), (u+dw)/float64(tw), (v+dh)/float64(th), alpha, p.Blend,
		graphID >= 4064 || g.LoadKind == fvpres.GraphLoadGaijiGlyph, opaque)
}

// drawPrevFramePrimLocked Sprt(-1)：把上一帧整幅拉伸到屏幕（Attr&1 时用 prim W/H）。
// Rust 的支点默认是 (0,0)（不是图槽 U/V），且 U/V 不参与采样（总是整帧 0..1）。
func (s *Session) drawPrevFramePrimLocked(pixels []byte, fw, fh int, p *fvpres.Prim, nodeX, nodeY int32, alpha int, prevFrame []byte) {
	if prevFrame == nil || alpha <= 0 {
		return
	}
	dw, dh := int32(fw), int32(fh)
	if p.Attr&1 != 0 {
		dw, dh = int32(p.W), int32(p.H)
	}
	if dw <= 0 || dh <= 0 {
		return
	}
	pivotX, pivotY := 0.0, 0.0
	if p.Attr&2 != 0 {
		pivotX, pivotY = float64(p.OpX), float64(p.OpY)
	}
	xf := s.buildXform(p, nodeX, nodeY, 0, 0, pivotX, pivotY)
	frame := &fvpres.Image{Width: fw, Height: fh, RGBA: prevFrame}
	drawTexturedQuad(pixels, fw, fh, frame, xf, float64(dw), float64(dh),
		0, 0, 1, 1, alpha, p.Blend, true, false)
}

// affXform applies rotation before axis scaling, in the same order as
// rfvp's build_draw_model. Inverse mapping keeps sprite clipping in UV space.
type affXform struct {
	ox, oy   float64
	cos, sin float64
	sx, sy   float64
}

func (t affXform) apply(x, y float64) (float64, float64) {
	return t.ox + (x*t.cos-y*t.sin)*t.sx, t.oy + (x*t.sin+y*t.cos)*t.sy
}

func (t affXform) invert(px, py float64) (float64, float64) {
	dx, dy := (px-t.ox)/t.sx, (py-t.oy)/t.sy
	return dx*t.cos + dy*t.sin, -dx*t.sin + dy*t.cos
}

func (s *Session) buildXform(p *fvpres.Prim, nodeX, nodeY int32, offX, offY, pivotX, pivotY float64) affXform {
	theta := -float64(p.Rotation) * 2 * math.Pi / 3600
	fx, fy := float64(p.FactorX), float64(p.FactorY)
	xf := affXform{
		ox: float64(nodeX) + pivotX, oy: float64(nodeY) + pivotY,
		cos: math.Cos(theta), sin: math.Sin(theta), sx: fx / 1000, sy: fy / 1000,
	}
	if motion := s.world.Motion; p.Attr&4 != 0 && motion != nil {
		if fx == 0 {
			fx = 1
		}
		if fy == 0 {
			fy = 1
		}
		depth := float64(p.Z) - float64(motion.GetV3DZ())
		if depth == 0 {
			depth = 1
		}
		xf.sx, xf.sy = fx/depth, fy/depth
		xf.ox = float64(s.info.Width)/2 + xf.sx*(float64(nodeX)-1000*float64(motion.GetV3DX())/fx)
		xf.oy = float64(s.info.Height)/2 + xf.sy*(float64(nodeY)-1000*float64(motion.GetV3DY())/fy)
	}
	xf.ox, xf.oy = xf.apply(offX-pivotX, offY-pivotY)
	return xf
}

// drawTexturedQuad maps pixel centers back into the sprite. Normal graph
// textures use bilinear filtering while bitmap glyphs and frame captures
// retain their original nearest-neighbor sampling.
func drawTexturedQuad(dst []byte, fw, fh int, img *fvpres.Image, xf affXform,
	dstW, dstH, u0, v0, u1, v1 float64, alpha int, additive, nearest, opaque bool) {
	if img == nil || img.Width <= 0 || img.Height <= 0 ||
		len(img.RGBA) < img.Width*img.Height*4 ||
		dstW <= 0 || dstH <= 0 || alpha <= 0 || xf.sx == 0 || xf.sy == 0 {
		return
	}
	// 四角包围盒（旋转后仍覆盖整块）。
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, c := range [4][2]float64{{0, 0}, {dstW, 0}, {0, dstH}, {dstW, dstH}} {
		x, y := xf.apply(c[0], c[1])
		minX, minY = math.Min(minX, x), math.Min(minY, y)
		maxX, maxY = math.Max(maxX, x), math.Max(maxY, y)
	}
	x0, y0 := int(math.Floor(minX)), int(math.Floor(minY))
	x1, y1 := int(math.Ceil(maxX)), int(math.Ceil(maxY))
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > fw {
		x1 = fw
	}
	if y1 > fh {
		y1 = fh
	}
	if x0 >= x1 || y0 >= y1 {
		return
	}
	// In the axis-aligned case one source column is reused by every row.
	// Most FVP draws are backgrounds, portraits and HUD sprites of this form.
	if xf.sin == 0 {
		blitAxisAligned(dst, fw, img, xf, dstW, dstH, u0, v0, u1, v1, x0, y0, x1, y1, alpha, additive, nearest, opaque)
		return
	}
	tw, th := img.Width, img.Height
	du, dv := (u1-u0)/dstW, (v1-v0)/dstH
	stepX, stepY := xf.cos/xf.sx, -xf.sin/xf.sx
	for y := y0; y < y1; y++ {
		row := y * fw * 4
		lx, ly := xf.invert(float64(x0)+0.5, float64(y)+0.5)
		for x := x0; x < x1; x++ {
			if lx >= 0 && ly >= 0 && lx < dstW && ly < dstH {
				u := clampF(u0+du*lx, 0, 1) * float64(tw-1)
				v := clampF(v0+dv*ly, 0, 1) * float64(th-1)
				if nearest {
					tx, ty := int(u+0.5), int(v+0.5)
					blitPixel(dst, row+x*4, img.RGBA, (ty*tw+tx)*4, alpha, additive)
				} else {
					color := sampleLinear(img, u, v)
					blitPixel(dst, row+x*4, color[:], 0, alpha, additive)
				}
			}
			lx, ly = lx+stepX, ly+stepY
		}
	}
}

type sampleColumn struct {
	a, b int
	frac float64
	weight int32
}

const bilinearScale = 1024

func blitAxisAligned(dst []byte, fw int, img *fvpres.Image, xf affXform,
	dw, dh, u0, v0, u1, v1 float64, x0, y0, x1, y1, alpha int, additive, nearest, opaque bool) {
	var inline [2048]sampleColumn
	var cols []sampleColumn
	if span := x1-x0; span <= len(inline) {
		cols = inline[:span]
	} else {
		cols = make([]sampleColumn, span)
	}
	srcW, srcH := img.Width, img.Height
	du, dv := (u1-u0)/dw, (v1-v0)/dh
	for x := x0; x < x1; x++ {
		lx := (float64(x)+0.5-xf.ox)/xf.sx*xf.cos
		c := &cols[x-x0]
		if lx < 0 || lx >= dw {
			c.a = -1
			continue
		}
		u := clampF(u0+du*lx, 0, 1) * float64(srcW-1)
		if nearest {
			c.a = int(u+0.5)*4
		} else {
			lo := int(u)
			c.a, c.b, c.frac = lo*4, min(lo+1, srcW-1)*4, u-float64(lo)
			if opaque {
				c.weight = int32(c.frac*bilinearScale + 0.5)
			}
		}
	}
	for y := y0; y < y1; y++ {
		ly := (float64(y)+0.5-xf.oy)/xf.sy*xf.cos
		if ly < 0 || ly >= dh {
			continue
		}
		v := clampF(v0+dv*ly, 0, 1) * float64(srcH-1)
		row := (y*fw+x0)*4
		if nearest {
			src := int(v+0.5)*srcW*4
			for x, c := range cols {
				if c.a >= 0 {
					blitPixel(dst, row+x*4, img.RGBA, src+c.a, alpha, additive)
				}
			}
			continue
		}
		iy := int(v)
		r0, r1 := iy*srcW*4, min(iy+1, srcH-1)*srcW*4
		ty := v-float64(iy)
		top, bottom := img.RGBA[r0:r0+srcW*4], img.RGBA[r1:r1+srcW*4]
		if opaque {
			blitOpaqueLinearRow(dst[row:row+len(cols)*4], top, bottom, cols, int32(ty*bilinearScale+0.5))
			continue
		}
		for x, c := range cols {
			if c.a < 0 {
				continue
			}
			var pixel [4]byte
			a, b := top[c.a:c.a+4], top[c.b:c.b+4]
			d, e := bottom[c.a:c.a+4], bottom[c.b:c.b+4]
			for i := range pixel {
				t := float64(a[i])*(1-c.frac)+float64(b[i])*c.frac
				b := float64(d[i])*(1-c.frac)+float64(e[i])*c.frac
				pixel[i] = byte(t*(1-ty)+b*ty+0.5)
			}
			blitPixel(dst, row+x*4, pixel[:], 0, alpha, additive)
		}
	}
}

// The title zoom draws an opaque 24-bit texture over most of every frame.
// Filter its three color channels directly and skip the alpha/blend path.
func blitOpaqueLinearRow(dst, top, bottom []byte, cols []sampleColumn, wy int32) {
	for x := range cols {
		c := &cols[x]
		if c.a < 0 {
			continue
		}
		a, b := top[c.a:c.a+4], top[c.b:c.b+4]
		d, e := bottom[c.a:c.a+4], bottom[c.b:c.b+4]
		out := dst[x*4 : x*4+4]
		for i := range 3 {
			hi := int32(a[i])*bilinearScale + (int32(b[i])-int32(a[i]))*c.weight
			lo := int32(d[i])*bilinearScale + (int32(e[i])-int32(d[i]))*c.weight
			value := hi*(bilinearScale-wy) + lo*wy
			out[i] = byte((value + bilinearScale*bilinearScale/2) / (bilinearScale * bilinearScale))
		}
		out[3] = 255
	}
}

func sampleLinear(img *fvpres.Image, u, v float64) [4]byte {
	x0, y0 := int(u), int(v)
	x1, y1 := min(x0+1, img.Width-1), min(y0+1, img.Height-1)
	tx, ty := u-float64(x0), v-float64(y0)
	t0, t1 := (y0*img.Width+x0)*4, (y0*img.Width+x1)*4
	b0, b1 := (y1*img.Width+x0)*4, (y1*img.Width+x1)*4
	var rgba [4]byte
	for c := range rgba {
		top := float64(img.RGBA[t0+c])*(1-tx) + float64(img.RGBA[t1+c])*tx
		bottom := float64(img.RGBA[b0+c])*(1-tx) + float64(img.RGBA[b1+c])*tx
		rgba[c] = byte(math.Round(top*(1-ty) + bottom*ty))
	}
	return rgba
}

// blitPixel 单像素合成：src 是直通 RGBA，不做色调乘法（Graph 的 R/G/B 色调
// 已由 GraphBuff.SetColorTone 改写进像素；软渲染器只传 (1,1,1,alpha)）。
func blitPixel(dst []byte, di int, src []byte, si int, alpha int, additive bool) {
	if di+3 >= len(dst) || si+3 >= len(src) {
		return
	}
	a := int(src[si+3]) * alpha / 255
	if a <= 0 {
		return
	}
	if a == 255 && !additive {
		copy(dst[di:di+4], src[si:si+4])
		return
	}
	r, g, b := int(src[si]), int(src[si+1]), int(src[si+2])
	if additive {
		dst[di] = clampByte(int(dst[di]) + r*a/255)
		dst[di+1] = clampByte(int(dst[di+1]) + g*a/255)
		dst[di+2] = clampByte(int(dst[di+2]) + b*a/255)
		return
	}
	dst[di] = uint8((r*a + int(dst[di])*(255-a)) / 255)
	dst[di+1] = uint8((g*a + int(dst[di+1])*(255-a)) / 255)
	dst[di+2] = uint8((b*a + int(dst[di+2])*(255-a)) / 255)
}

func blendChan(dst, src uint8, a int) uint8 {
	return uint8((int(src)*a + int(dst)*(255-a)) / 255)
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampByte(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func min32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}
