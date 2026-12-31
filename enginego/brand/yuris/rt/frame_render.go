package rt

import (
	"encoding/binary"
	"image"
	"math"
	"sync/atomic"
)

// rsSurfaceSerial 给每块表面一个进程内单调唯一号。组离屏复用指纹用它比较
// 输入表面的**身份**：只用指针会在旧表面被 GC 后地址被新表面复用时误判
// 「输入未变」，让整组保持陈旧像素。序号不参与像素计算。
var rsSurfaceSerial atomic.Uint64

func assignSurfaceSerial(s *rsSurface) *rsSurface {
	if s != nil && s.serial == 0 {
		s.serial = rsSurfaceSerial.Add(1)
	}
	return s
}

// 帧合成器（Pass 执行版）。
//
// 为什么必须按 Pass 执行而不是直接遍历 Layers：YU-RIS 的画面不是"图层清单
// 叠起来"这么简单。同一帧里 CGACT[COPY/COPY2] 先把源图渲染进独立表面，
// CGACT[SIZE/REVERSE/RECTPAINT] 再加工这些表面，组（レイヤセット）先合成到
// 自己的离屏 RT，最后屏幕 pass 才按 Z 顺序把组/层/过渡画出来。只遍历 Layers
// 会丢掉"先写后读"的时序：按钮切片、SPL 转场、文字窗口底图都变成黑块——
// 这正是进游戏后一直黑屏的直接原因。
//
// 本文件只做像素搬运，语义全部来自 rt.GfxFrame/GfxState 投影（A5：不猜公式）。
// 每个 pass/op 都是帧契约的一部分；未取证的动作显式跳过并留诊断，不静默。

// rsSurface 是一块 RGBA8 表面（行优先、无 padding）。
type rsSurface struct {
	w, h int
	pix  []byte
	// opaque 报告整幅表面 alpha 全 255（解码资产时算一次）。
	// 为什么值得单独记：不透明+普通混合的图层可以整行 memcpy，绕开逐像素
	// 乘法与 clamp —— 屏幕/组 RT 上绝大多数图层都是这种形态，是 compose
	// 的主要成本。
	opaque bool
	// scratch 的像素会被下一帧覆写，不能作为宿主纹理的永久内容引用。
	scratch bool
	// textOwned 表示这块表面是图层当前的自动/脚本文本工作面，可在追加字形时
	// 原地更新。COPY 会因 scratch 标记另存快照，避免后续逐字绘制改写命令时像素。
	textOwned bool
	textRev   uint64
	// serial 是进程内唯一的表面身份（见 assignSurfaceSerial）。组离屏复用
	// 指纹用它判断「输入表面是否还是同一块」，避免指针地址复用造成误判。
	serial uint64
	// groupRev is nonzero once this scratch surface has been drawn. It
	// advances only on a redraw, so downstream consumers can reuse pixels.
	groupRev uint64
	// shared marks a surface whose pixels have been handed to another owner
	// (a COPY snapshot, an upload cache, a capture, ...). Pixel commands copy
	// before writing such a surface, so every alias observes the command-time
	// pixels it was given.
	shared bool
	// frozen marks a surface whose pixels never change after publication
	// (decoded asset, solid color, movie frame, rasterized screen snapshot,
	// frozen COPY result). Frozen surfaces may be aliased without copying.
	frozen bool
	// owner is the layer this surface was last published to. A pixel command
	// may write it in place only when owner matches the command target, which
	// makes exclusivity an O(1) check instead of a layer-tree scan. SWAP and
	// cache publication move or reset ownership, so stale labels fail closed.
	owner *Layer
	// writeRev advances whenever a pixel command mutates this surface in
	// place. Frame signatures and upload caches include it so a same-pointer
	// mutation is still observed as a pixel change.
	writeRev uint64
	// tiles tracks small writes for the draw-list upload boundary only. It
	// is not carried into copies of the surface, whose pixels start anew.
	tiles *uploadTiles
	// crop is a compact immutable snapshot at (0,0) in this surface's
	// larger coordinate space. Only consumers of that sparse form read it.
	crop *rsSurface
}

// markFrozen records that this surface's pixels are immutable and may be
// aliased by COPY snapshots, captures and upload caches.
func (s *rsSurface) markFrozen() {
	if s != nil {
		s.frozen = true
	}
}

// markShared records that this surface's pixels have been handed to a second
// owner and must be copied before any later write.
func (s *rsSurface) markShared() {
	if s != nil {
		s.shared = true
	}
}

// exclusiveSurface reports whether a pixel command may write this surface in
// place. Ownership is explicit: the surface must have been published to this
// very layer, must not be marked shared/frozen, and must not be a reusable
// scratch buffer. This is O(1); alias publication sites set shared instead of
// relying on a tree scan.
//
// In-place writes are restricted to the command path: a frame replay applies
// the same image log every frame, so mutating a committed surface there would
// feed the filter its own previous output.
func (r *renderCtx) exclusiveSurface(owner *Layer, s *rsSurface) bool {
	if !r.command || s == nil || s.shared || s.frozen || s.scratch || s.textOwned ||
		r.isolated || s.groupRev != 0 || owner == nil || s.owner != owner {
		return false
	}
	return true
}

// samePixels reports whether two surfaces share one pixel allocation. Two
// wrappers can alias the same buffer (asset cache views), and writing one
// would silently change the other.
func samePixels(a, b *rsSurface) bool {
	if a == nil || b == nil {
		return false
	}
	if a == b {
		return true
	}
	if len(a.pix) == 0 || len(b.pix) == 0 {
		return false
	}
	return &a.pix[0] == &b.pix[0]
}

// writeTarget picks the surface a mutating pixel command writes: the input
// itself when it is exclusively owned, otherwise a clone that leaves every
// alias untouched. alias is the command's other operand (nil for self-only
// ops); a shared pixel allocation forces the clone so the formula keeps
// reading the pre-command bytes.
//
// It returns the destination and whether the write is in place.
func (r *renderCtx) writeTarget(owner *Layer, base, alias *rsSurface) (*rsSurface, bool) {
	if base == nil {
		return nil, false
	}
	if samePixels(base, alias) || !r.exclusiveSurface(owner, base) {
		r.noteCloned()
		return base.clone(), false
	}
	return base, true
}

// noteInPlace records an in-place pixel write: the surface revision advances
// so frame signatures and upload caches observe a same-pointer mutation, and
// the owning layer gets a fresh surfaceRev for the same reason.
func (r *renderCtx) noteInPlace(owner *Layer, s *rsSurface) {
	if s == nil {
		return
	}
	s.writeRev++
	// A clone starts with opaque=false; in-place writes must match because
	// MERGE/MERGE2/mask_alpha/AND can leave alpha below 255 and even
	// RECTPAINT1 changes it. Keeping a stale opaque flag would let a later
	// blit take the memcpy fast path over transparent holes.
	s.opaque = false
	if owner != nil && owner.surface == s {
		owner.surfaceRev = r.c.state.nextTextureSeq()
	} else if owner != nil && owner.surface != nil && samePixels(owner.surface, s) {
		owner.surfaceRev = r.c.state.nextTextureSeq()
	}
	r.c.reuse.MergeInPlace++
	r.c.reuse.MergeBytesSaved += uint64(len(s.pix))
}

// noteCloned records a mutating pixel command that had to clone the whole
// target surface because it was aliased or reusable.
func (r *renderCtx) noteCloned() { r.c.reuse.MergeClones++ }

// commandOwner resolves the live layer a command target names.
func (r *renderCtx) commandOwner(id string) *Layer {
	if !r.command {
		if l := r.layers[id]; l != nil {
			return l
		}
		return nil
	}
	return r.commandOperand(id)
}

func newRSSurface(w, h int) *rsSurface {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return assignSurfaceSerial(&rsSurface{w: w, h: h, pix: make([]byte, w*h*4)})
}

// surfaceIdentity 返回表面的进程内唯一身份（首次调用时分配）。
//
// 组离屏复用指纹用它比较输入表面，而不是裸指针：裸指针在旧表面被回收后
// 可能被新分配复用，会把「输入已变」误判为「未变」，让整组保持陈旧像素。
func surfaceIdentity(s *rsSurface) uint64 {
	if s == nil {
		return 0
	}
	if s.serial == 0 {
		assignSurfaceSerial(s)
	}
	return s.serial
}

// fill 用整像素（32 位字）填充。
//
// 旧实现逐字节写 4 次并每次都做边界检查，1280×720 一帧 92 万像素 × 4 字节。
// 改成先构造 4 字节的重复模式、再按字写入：编译器能把这段下降成
// 展开的 64 位存储，且只做一次长度检查。profile 里 `fill` 曾占 5.9%。
func (s *rsSurface) fill(c [4]uint8) {
	s.opaque = c[3] == 255
	p := s.pix
	n := len(p)
	if n == 0 {
		return
	}
	// 单像素模式（小端序拼成一个 uint32），逐像素写回。
	px := uint32(c[0]) | uint32(c[1])<<8 | uint32(c[2])<<16 | uint32(c[3])<<24
	// 先填 4 个像素（16 字节），之后按 16 字节块复制，减少循环次数。
	i := 0
	for ; i+16 <= n; i += 16 {
		binary.LittleEndian.PutUint32(p[i:], px)
		binary.LittleEndian.PutUint32(p[i+4:], px)
		binary.LittleEndian.PutUint32(p[i+8:], px)
		binary.LittleEndian.PutUint32(p[i+12:], px)
	}
	for ; i+4 <= n; i += 4 {
		binary.LittleEndian.PutUint32(p[i:], px)
	}
}

func (s *rsSurface) clone() *rsSurface {
	out := newRSSurface(s.w, s.h)
	copy(out.pix, s.pix)
	return out
}

// renderCtx 是一帧的渲染上下文：纹理 pass 产出（copies/surfaces）、组离屏
// 结果与最终屏幕。所有映射键都是规范化 LayerID/字符画 CopyID（确定性）。
type renderCtx struct {
	c          *FrameComposer
	frame      *GfxFrame
	layers     map[string]*Layer
	surfaces   map[string]*rsSurface // 图像加工/复制后的层表面（层 ID 键）
	copies     map[CopyID]*rsSurface
	offscreens map[string]*rsSurface
	groupPass  map[string]*Pass
	groupBusy  map[string]bool
	screen     *rsSurface
	// isolated 标记嵌套快照渲染；隔离屏幕与组表面，避免共享可复用缓冲。
	isolated    bool
	command     bool // Operands come from the live layer tree, not a frame projection.
	localScreen *rsSurface
	localGroups map[string]*rsSurface
	// order 是工程 yscfg 的图像扩展名探测序（GfxFrame.ImageProbeOrder）。
	// YU-RIS 脚本里的 CG/按钮资产名**不带扩展名**（如 cgsys/title/back），
	// 由引擎按该顺序探测 .png/.bmp/.jpg/.gif。少了这一步所有资产都查空，
	// 表现就是"图层都建好了但整屏黑"。
	order []ImageFormat
}

func (c *FrameComposer) newRenderCtx(frame *GfxFrame) *renderCtx {
	r := &renderCtx{
		c:          c,
		frame:      frame,
		layers:     make(map[string]*Layer, len(frame.Layers)),
		surfaces:   map[string]*rsSurface{},
		copies:     map[CopyID]*rsSurface{},
		offscreens: map[string]*rsSurface{},
		groupPass:  map[string]*Pass{},
		groupBusy:  map[string]bool{},
		order:      frame.ImageProbeOrder,
	}
	for i := range frame.Layers {
		r.layers[string(frame.Layers[i].ID)] = &frame.Layers[i]
	}
	for i := range frame.Passes {
		p := &frame.Passes[i]
		if p.Target.Kind == PassTargetOffscreen {
			r.groupPass[string(p.Target.ID)] = p
		}
	}
	return r
}

// execute 按 pass 顺序执行整帧（纹理 → 组离屏 → 屏幕）。
func (r *renderCtx) execute() {
	for i := range r.frame.Passes {
		p := &r.frame.Passes[i]
		switch p.Target.Kind {
		case PassTargetTexture:
			for j := range p.Ops {
				r.textureOp(&p.Ops[j])
			}
		case PassTargetOffscreen:
			r.renderGroupPass(p)
		case PassTargetScreen:
			w, h := r.frame.Width, r.frame.Height
			if w <= 0 || h <= 0 {
				continue
			}
			var dst *rsSurface
			if r.isolated {
				if r.localScreen == nil || r.localScreen.w != w || r.localScreen.h != h {
					r.localScreen = newRSSurface(w, h)
				}
				dst = r.localScreen
			} else {
				dst = r.c.screenScratch
				if dst == nil || dst.w != w || dst.h != h {
					dst = newRSSurface(w, h)
					dst.scratch = true
					r.c.screenScratch = dst
				}
			}

			dst.fill(r.frame.Clear)
			for j := range p.Ops {
				r.drawOp(&p.Ops[j], dst)
			}
			r.screen = dst
		}
	}
}

// renderGroupPass 把组 pass 画进离屏表面。组 RT 的 alpha 在合成到父级前固定
// 为不透明（参考 soft 后端的 EVID-J-08：父级只乘组 A）。
func (r *renderCtx) renderGroupPass(p *Pass) *rsSurface {
	id := string(p.Target.ID)
	if s, ok := r.offscreens[id]; ok {
		return s
	}
	if r.groupBusy[id] {
		return nil
	}
	r.groupBusy[id] = true
	defer delete(r.groupBusy, id)
	layer := r.layers[id]
	w, h := 0, 0
	if layer != nil && layer.Kind.Size != nil {
		w, h = int(layer.Kind.Size.Width), int(layer.Kind.Size.Height)
	}
	if !validLayerSurfaceSize(int64(w), int64(h)) {
		return nil
	}
	// Command-time snapshots own their buffers so a live redraw cannot
	// overwrite the pixels they captured.
	var surf *rsSurface
	// 内容指纹在本组任何绘制之前算一次：它只摘要输入，与是否命中无关。
	var contentSig uint64
	var contentOK bool
	if !r.isolated {
		contentSig, contentOK = r.groupContentSig(p)
	}
	if r.isolated {
		if r.localGroups == nil {
			r.localGroups = map[string]*rsSurface{}
		}
		surf = r.localGroups[id]
		if surf == nil || surf.w != w || surf.h != h {
			surf = newRSSurface(w, h)
			r.localGroups[id] = surf
		}
	} else {
		surf = r.c.groupScratch[id]
		if surf == nil || surf.w != w || surf.h != h {
			surf = newRSSurface(w, h)
			surf.scratch = true
			r.c.groupScratch[id] = surf
			// New storage has no valid contents, even when this group ID is reused.
			delete(r.c.groupStamp, id)
		}
		if contentOK && surf.groupRev != 0 && r.c.groupStamp[id] == contentSig {
			r.c.reuse.GroupHits++
			r.offscreens[id] = surf
			return surf
		}
	}
	if !r.isolated {
		// 快照的隔离渲染是一次性工作，不进入跨帧复用统计。
		r.c.reuse.GroupMisses++
	}
	if p.Clear != nil {
		surf.fill(p.Clear.RGBA)
	} else {
		surf.fill([4]uint8{0, 0, 0, 0})
	}
	// Groups are still rendered by Go. Only groups fed by tracked surfaces
	// (e.g. a game that keeps its message layers in a child group) get a
	// paged upload; a static background shouldn't be split into many draws.
	trackUpload := false
	for i := range p.Ops {
		op := &p.Ops[i]
		if !trackUpload && op.Layer != nil && op.Layer.Visible {
			switch op.Kind {
			case OpLayer:
				input := r.surfaces[string(op.Layer.ID)]
				if input == nil {
					input = op.Layer.surface
				}
				trackUpload = input != nil && input.tiles != nil
			case OpGroup:
				if op.Group != nil {
					input := r.offscreens[string(op.Group.Offscreen)]
					trackUpload = input != nil && input.tiles != nil
				}
			}
		}
		r.drawOp(op, surf)
	}
	for i := 3; i < len(surf.pix); i += 4 {
		surf.pix[i] = 255
	}
	surf.opaque = true
	if !r.isolated {
		if contentOK {
			r.c.groupStamp[id] = contentSig
		} else {
			delete(r.c.groupStamp, id)
		}
		surf.groupRev++
		if trackUpload {
			surf.enableUploadTiles()
		}
		surf.dirtyUploadRect(surf.bounds())
	}
	r.offscreens[id] = surf
	return surf
}

// groupContentSig 摘要一个组 pass 的全部**绘制输入**：清屏色、每个 op 的
// 图层属性与所取源表面的身份。指纹相同 ⇒ 组像素相同（绘制是输入的纯函数）。
//
// 返回 ok=false 表示输入含不可摘要内容（未解码资产、影片帧、未知子组、
// 过渡/外部掩码），本组不得走复用快路径。
func (r *renderCtx) groupContentSig(p *Pass) (uint64, bool) {
	k := newFrameKey()
	if p.Clear != nil {
		k.color(p.Clear.RGBA)
	} else {
		k.color([4]uint8{0, 0, 0, 0})
	}
	for i := range p.Ops {
		op := &p.Ops[i]
		k.mix(uint64(op.Kind))
		switch op.Kind {
		case OpLayer:
			if op.Layer == nil || !op.Layer.Visible {
				// drawOp 直接返回：不产生像素，输入为常量。
				k.mix(0)
				continue
			}
			k.layer(op.Layer)
			sig, ok := r.layerSurfaceIdentity(op.Layer)
			if !ok {
				return 0, false
			}
			k.mix(sig)
			k.flag(sig == 0) // 区分「无像素」与某个真实身份
		case OpGroup:
			if op.Layer == nil || op.Group == nil || !op.Layer.Visible {
				// drawOp 直接返回：不产生像素。
				k.mix(0)
				continue
			}
			k.layer(op.Layer)
			gid := string(op.Group.Offscreen)
			// 子组先画完再摘它的修订号：ensureGroup 命中本帧缓存时零成本，
			// 未画时必须先画（否则会用上一帧修订，父组按陈旧子内容跳过）。
			child := r.ensureGroup(gid)
			if child == nil || child.groupRev == 0 {
				return 0, false
			}
			k.mix(surfaceIdentity(child))
			k.mix(child.groupRev)
		case OpTransition, OpMask:
			// 过渡取样与外部掩码的输入集合由 transition 线负责；在能完整
			// 摘要前不复用，避免缓存陈旧遮罩。
			return 0, false
		default:
			return 0, false
		}
	}
	return k.nonzero(), true
}

// layerSurfaceIdentity 返回 layerSurface 将解析到的表面身份，**不触发**
// 资产解码或诊断。解析顺序与 layerSurface 完全一致。
//
// 身份必须包含**内容修订**：自动/脚本文字面（textOwned）会被原地追加字形、
// 只递增 textRev，指针不变；只用表面序号会把「文字已增加」误判为未变。
func (r *renderCtx) layerSurfaceIdentity(layer *Layer) (uint64, bool) {
	withRev := func(s *rsSurface) (uint64, bool) {
		if s == nil {
			return 0, false
		}
		k := newFrameKey()
		k.mix(surfaceIdentity(s))
		k.mix(layer.surfaceRev)
		k.mix(s.groupRev)
		if s.textOwned {
			k.mix(s.textRev)
		}
		return k.nonzero(), true
	}
	if s, ok := r.surfaces[string(layer.ID)]; ok {
		return withRev(s)
	}
	if layer.surface != nil {
		return withRev(layer.surface)
	}
	if layer.DisplayRect != nil {
		if s, ok := r.copies[*layer.DisplayRect]; ok {
			return withRev(s)
		}
		if s, ok := r.c.copiedSurfaces[*layer.DisplayRect]; ok {
			return withRev(s)
		}
		// 快照既不在本帧结果也不在冻结表 ⇒ 解析结果可能随帧变化。
		return 0, false
	}
	// 直接绘制口径：纹理 → 表面。只有内容不可变且**已缓存**的形态可摘要。
	switch layer.Texture.Kind {
	case TextureKindSolidBlack1x1:
		c := resolveBlankBlack
		if layer.Fill != nil {
			c = *layer.Fill
		}
		k := newFrameKey()
		k.color(c)
		return k.nonzero(), true
	case TextureKindAsset:
		if len(layer.Texture.Asset) == 0 {
			return 0, false
		}
		if entry := r.c.cachedAsset(string(layer.Texture.Asset)); entry != nil {
			k := newFrameKey()
			k.mix(surfaceIdentity(entry.surface))
			k.mix(layer.surfaceRev)
			return k.nonzero(), true
		}
		// 未解码：本帧会解码并改变可用性 ⇒ 不复用。
		return 0, false
	case TextureKindOffscreen:
		gid := string(layer.Texture.ID)
		// 与 layerSurface 一致：离屏纹理 = 该组的合成结果。先确保本帧已画
		// （命中缓存时零成本），再取它的修订号作身份。
		child := r.ensureGroup(gid)
		if child == nil || child.groupRev == 0 {
			return 0, false
		}
		return withRev(child)
	}
	return 0, false
}

func (r *renderCtx) ensureGroup(id string) *rsSurface {
	if s, ok := r.offscreens[id]; ok {
		return s
	}
	if p := r.groupPass[id]; p != nil {
		return r.renderGroupPass(p)
	}
	return nil
}

// drawOp 执行一条绘制 op。
func (r *renderCtx) drawOp(op *Op, dst *rsSurface) {
	switch op.Kind {
	case OpLayer:
		if op.Layer == nil || !op.Layer.Visible {
			return
		}
		src := r.layerSurface(op.Layer)
		if src != nil {
			r.drawSurface(dst, src, op.Layer, nil, 0, 0, false)
		}
	case OpGroup:
		if op.Layer == nil || !op.Layer.Visible {
			return
		}
		src := r.ensureGroup(string(op.Group.Offscreen))
		if src != nil {
			r.drawSurface(dst, src, op.Layer, nil, 0, 0, false)
		}
	case OpTransition:
		r.drawTransition(op, dst)
	case OpMask:
		// 外部掩码（MID）暂未取证到可闭环的像素公式；显式跳过而不是猜。
		// 语料首屏/标题未使用，避免错误像素掩盖真正的 bug。
	}
}

// layerSurface 解析图层当前像素：加工/复制结果优先，其次 DisplayRect 指向的
// 复制快照，最后才是图层自身纹理。
func (r *renderCtx) layerSurface(layer *Layer) *rsSurface {
	if s, ok := r.surfaces[string(layer.ID)]; ok {
		return s
	}
	if layer.surface != nil {
		return layer.surface.dense()
	}
	if layer.DisplayRect != nil {
		if s, ok := r.copies[*layer.DisplayRect]; ok {
			return s
		}
		if s, ok := r.c.copiedSurfaces[*layer.DisplayRect]; ok {
			return s
		}
	}
	// 直接绘制口径：手册「1x1サイズの黒画像」。
	return r.resolveTexture(layer.Texture, layer.Fill, string(layer.ID), resolveBlankBlack)
}

// resolveBlankBlack / resolveBlankEmpty 是 CG[FILE=""] 的两种读法口径。
//
// 同一个 1×1 空白面，官方在**两个消费点**上看到的是不同的像素（DIV-GFX-085，已取证）：
//
//   - **直接绘制 / 双纹理过渡取样**：手册口径「1x1サイズの黒画像」⇒ 不透明黑。
//     黑幕、遮挡板依赖这条：把像素本身改成透明会让 A 淡出的黑幕提前消失。
//   - **CGACT[SIZE/SIZE2/COPY/MERGE] 的源、文本基面**：REA `FUN_0040c5f8`
//     写的是四个零字节（ARGB 0x00000000 = 透明）。官方同脚本同样把空白
//     BUF 放大成 1281×721，因为源是透明，结果仍是透明，**不闪黑**。
//
// 只实现一种口径（此前的实现只有黑）会让 `SIZE` 放大空白 BUF 时整屏闪黑：
// 双子の恋的标题界面实测 2000 帧里 3 段黑屏（最长 67 帧 ≈1.1 秒）。
var (
	resolveBlankBlack = [4]uint8{0, 0, 0, 255}
	resolveBlankEmpty = [4]uint8{0, 0, 0, 0}
)

// resolveTexture 把纹理引用解析成表面（不含 DisplayRect 逻辑）。
//
// blank 是「无 FILE 的 1×1 面」在本消费点的像素口径，见 resolveBlankBlack/Empty。
func (r *renderCtx) resolveTexture(tex TextureRef, fill *[4]uint8, layerID string, blank [4]uint8) *rsSurface {
	switch tex.Kind {
	case TextureKindAsset:
		if len(tex.Asset) == 0 {
			return nil
		}
		return r.c.assetSurface(tex.Asset, r.order)
	case TextureKindSnapshot:
		if s, ok := r.copies[tex.CopyID]; ok {
			return s
		}
		if s, ok := r.c.copiedSurfaces[tex.CopyID]; ok {
			return s
		}
		if r.frame != nil {
			if snap := r.frame.ScreenSnapshots[tex.CopyID]; snap != nil {
				return r.c.snapshotSurface(r.frame, snap)
			}
		}
		return nil
	case TextureKindOffscreen:
		return r.ensureGroup(string(tex.ID))
	case TextureKindSolidBlack1x1:
		// 整层 RECTPAINT 的结果（fill）在两个口径里都优先，行为不变。
		c := blank
		if fill != nil {
			c = *fill
		}
		return solidSurfaceOf(r, &c)
	case TextureKindMovie:
		// YMV frames are Go surfaces. Both software composition and texture
		// uploads read the same cached pixels; full-screen MOVIE is separate.
		if s := r.c.movieSurface(tex); s != nil {
			// A decoded frame is immutable until the decoder replaces it.
			s.markFrozen()
			return s
		}
		return nil
	}
	return nil
}

// textureOp 执行纹理 pass：COPY 到目标层或图像加工。
func (r *renderCtx) textureOp(op *Op) {
	switch op.Kind {
	case OpCopy:
		r.copyOp(op.Copy)
	case OpImage:
		r.imageOp(op.Image)
	}
}

// copyOp 把源表面（可裁剪）复制到目标层，并登记 CopyID。
func (r *renderCtx) copyOp(cp *CopyOp) {
	if cp == nil {
		return
	}
	// 同一 CopyID 的复制结果**命令时刻冻结**（参考 soft 的
	// `if snapshots.contains_key(&copy.id) { return Ok(()) }`）。
	//
	// 为什么可以跨帧复用：GfxState 每执行一次 COPY/COPY2 就发一个新 CopyID，
	// 日志里同一个 ID 永远是**同一条历史命令**的多次重放（目标层仍引用该快照）。
	// 官方在命令到达时立即取源像素并写进快照，此后源层变化不再影响快照。
	// 旧实现每帧都重新裁切/复制：整屏 COPY 一帧 3.7MB，按钮切片 ×N —— 这是
	// 转场与特殊操作期 CPU 合成的主要重复劳动之一。
	if cached := r.c.copiedSurfaces[cp.ID]; cached != nil {
		// 命中即冻结：同一条历史复制命令（目标层仍引用该快照）跨帧重放时
		// 直接复用命令时刻的像素，不再重裁切；这也让后续以该快照为
		// source_texture 的 copy/image 读到同一份冻结像素。
		r.c.reuse.CopyHits++
		r.copies[cp.ID] = cached
		r.surfaces[string(cp.Dest)] = cached
		return
	}
	var src *rsSurface
	switch cp.Source.Kind {
	case CopySourceScreen:
		if snap := r.frame.ScreenSnapshots[cp.ID]; snap != nil {
			src = r.c.snapshotSurface(r.frame, snap)
		}
	case CopySourceGroup:
		src = r.ensureGroup(string(cp.Source.ID))
	case CopySourceLayer:
		id := string(cp.Source.ID)
		if s, ok := r.surfaces[id]; ok {
			src = s
		} else if cp.SourceTexture.Kind != TextureKindNone {
			var fill *[4]uint8
			if l := r.layers[id]; l != nil {
				fill = l.Fill
			}
			// COPY 属于像素运算族（DIV-GFX-085）：空白源读到的是透明。
			src = r.resolveTexture(cp.SourceTexture, fill, id, resolveBlankEmpty)
		} else if l := r.layers[id]; l != nil {
			src = r.layerSurface(l)
		}
	}
	out := copySnapshotSurface(src, cp.Region, cp.Source.Kind == CopySourceLayer)
	if out == nil {
		return
	}
	r.copies[cp.ID] = out
	r.c.copiedSurfaces[cp.ID] = out
	r.surfaces[string(cp.Dest)] = out
	// The frozen COPY result is now reachable from the snapshot map, the
	// command-time freeze table and a live layer. It must never be written in
	// place: a later command on this layer copies instead.
	out.markFrozen()
}

// copySnapshotSurface builds the frozen COPY/COPY2 snapshot surface.
//
// 语义分两类（参考 soft render.rs:1042-1101 `apply_copy_op`）：
//
//   - **Layer 源**：快照表面保持**源整幅尺寸**；复制块写到 (0,0)，其余透明。
//     证据 EVID-T-11 / DIV-GFX-077，soft 测试 `partial_copy_keeps_source_
//     surface_size`（soft/tests/render.rs:1528-1600）。旧实现把 Layer 源也
//     裁成区域尺寸，`SIZE` 会把小块横向拉伸，`CGINFO/ONMOUSE` 的命中矩形
//     也随之缩成区域（正是参考记录的 <game-b> 按钮误高亮症状）。
//   - **Group/Screen 源**：快照表面裁成**区域尺寸**（同上函数 else 分支）。
func copySnapshotSurface(src *rsSurface, region CopyRegion, layerSource bool) *rsSurface {
	if src == nil {
		return nil
	}
	x0, y0, x1, y1 := region.Resolve(uint32(src.w), uint32(src.h))
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 >= int64(src.w) {
		x1 = int64(src.w) - 1
	}
	if y1 >= int64(src.h) {
		y1 = int64(src.h) - 1
	}
	if x1 < x0 || y1 < y0 {
		return nil
	}
	rw := int(x1-x0) + 1
	rh := int(y1-y0) + 1
	// 源表面不可变；整幅复制无需第二份缓冲，除非源来自可复用 scratch。
	if rw == src.w && rh == src.h && !src.scratch {
		// The snapshot and the source now share one pixel allocation. Mark it
		// shared so a later pixel command on the source copies instead of
		// mutating the frozen snapshot underneath the COPY consumer.
		src.markShared()
		return src
	}
	if layerSource {
		// Layer 源保持源尺寸：块贴到 (0,0)，区域外透明。
		// 整幅情形已在上面直接返回 src，这里只会是真正的局部区域。
		out := newRSSurface(src.w, src.h)
		bw := rw
		if bw > src.w {
			bw = src.w
		}
		for y := 0; y < rh && y < src.h; y++ {
			srcRow := (int(y0) + y) * src.w * 4
			dstRow := y * out.w * 4
			copy(out.pix[dstRow:dstRow+bw*4], src.pix[srcRow+int(x0)*4:srcRow+int(x0)*4+bw*4])
		}
		// 区域外透明 ⇒ 整幅 opaque 不成立。
		return out
	}
	// Group/Screen 源：裁成区域尺寸。
	out := newRSSurface(rw, rh)
	out.opaque = src.opaque
	for y := 0; y < rh; y++ {
		srcRow := (int(y0) + y) * src.w * 4
		dstRow := y * rw * 4
		copy(out.pix[dstRow:dstRow+rw*4], src.pix[srcRow+int(x0)*4:srcRow+int(x0)*4+rw*4])
	}
	return out
}

// imageOp 执行 CGACT 图像加工（写入目标层表面）。
func (r *renderCtx) imageOp(op *ImageOp) {
	if op == nil {
		return
	}
	target := string(op.Target)
	if target == "" {
		target = string(op.Source)
	}
	// 基面选取分两类，与参考实现 `apply_image_op` 一致：
	//
	//  1. **缩放族**（SIZE/SIZE2/SIZE3-5）的输入是 *source* 层，不是 target。
	//     官方语义是「把 ID 的像素缩放到 SX×SY 写进 ID2 的表面」；source 与
	//     target 常常不同（`CGACT[ID=$SPLBUF401 ID2=$SPL401 SIZE=...]`）。
	//     旧实现优先取 target 已加工的表面，于是 SPL401 先被
	//     `RECTPAINT3 SET=0` 清成透明、再被这条 SIZE「缩放的透明表面」写回，
	//     警告画面/logo 永远出不来 —— 启动后 500+ 帧纯黑。
	//
	//  2. 其余动作（RECTPAINT/REVERSE/TRIM/RESIZE…）是**原地**加工：输入就是
	//     target 自身当前的表面（含本帧更早的加工结果），与官方命令时刻
	//     立即执行、后续命令看到新像素的语义一致。
	//
	//  3. **显式 ID2 的原地滤镜**（ROTATION/RESIZE/TRIM/MEIDO/…，源 ≠ 目标）：
	//     官方读**源层**像素、加工后写目标层（DIV-GFX-099）。目标空壳时若从
	//     目标起算会旋转空白面（0.290 标题 LOGO 的中间漩涡丢失）。
	//
	// 三类的差别只在「开始时 base 从哪里取」；写回一律是 target。
	scaleOnly := op.Action.Kind == ImageActionSizeNearest || op.Action.Kind == ImageActionSizeBilinear
	// 无源区域的整幅缩放 = 纯登记：绘制期按图层 image_size() 拉伸，像素原样
	// 复用。**不 clone**：1280×720 表面 3.7MB，每帧 clone 一次就是
	// 220MB/s 的垃圾（ERIS 每帧都有 SPL 缓冲的 SIZE）。
	if !r.command && scaleOnly && op.X == nil && op.Y == nil && op.X2 == nil && op.Y2 == nil {
		if s, ok := r.surfaces[string(op.Source)]; ok {
			r.surfaces[target] = s
			return
		}
	}
	if op.Action.IsMeido() {
		// MEIDO changes RGB, not alpha; a virtual zero pixel stays zero.
		// Keep the crop compact even when the script writes a separate layer.
		if sparse := r.commandSparseSurface(string(op.Source)); sparse != nil {
			out := applyMeido(sparse.crop, op.Set.Int)
			r.surfaces[target] = assignSurfaceSerial(&rsSurface{w: sparse.w, h: sparse.h, crop: out})
			return
		}
	}
	base, extent := r.imageOpBase(op, target, scaleOnly)
	// An unanchored transition replaces the whole destination and can write
	// into a previously empty layer; the sources supply its new extent.
	wholeTransition := r.command && op.OtherNameOr() == "transition" && op.X == nil && op.Y == nil
	if base == nil && !wholeTransition {
		return
	}

	// 只有单输入加工可以按已解析的基面缓存。活层可能被前一条 CGACT 改写，
	// 相同的 SourceTexture/层名不保证相同像素；双源操作会另外查询实时输入。
	// 同一目标只留最近的结果，变化的参数不会让缓存永久积累。
	var key imageCacheKey
	cacheable := base != nil && !r.isolated && !base.scratch && cacheableImageOp(op)
	if r.command && scaleOnly {
		// Resampling the same immutable source/rectangle is common in sprite
		// tasks. Do it once per distinct input, not once per frame.
		cacheable = base != nil && !base.scratch
	}
	if cacheable {
		var k = newFrameKey()
		k.image(op)
		// A cached result is keyed by the base pointer, so the base's content
		// revision must be part of the key: an in-place pixel command can
		// mutate the same pointer between commands, which would otherwise
		// hand back the filter's own previous output.
		key = imageCacheKey{base: base, params: k.nonzero(), extent: extent,
			baseRev: baseContentRev(base)}
		if entry := r.c.opCache[target]; entry.key == key {
			r.c.reuse.ImageHits++
			r.surfaces[target] = entry.surface
			return
		}
	}
	// In-place mutation is recorded on the owning layer so the frame signature
	// and upload caches observe a same-pointer pixel change.
	var inPlace bool
	var mergeRect image.Rectangle
	var merged bool
	owner := r.commandOwner(target)
	if !scaleOnly && base != nil && !wholeTransition {
		if extent.Width > 0 && extent.Height > 0 &&
			(base.w != int(extent.Width) || base.h != int(extent.Height)) {
			if !validLayerSurfaceSize(int64(extent.Width), int64(extent.Height)) {
				return
			}
			base = resizeNearest(base, int(extent.Width), int(extent.Height))
		} else if imageWritesInPlace(op) {
			// A self-only pixel write may mutate the target in place when this
			// command exclusively owns it; otherwise clone to keep aliases.
			out, inplace := r.writeTarget(owner, base, nil)
			base, inPlace = out, inplace
		}
	}
	switch op.Action.Kind {
	case ImageActionMerge, ImageActionMerge2:
		// 两图层合成（MERGE/MERGE2）：官方 FUN_0043b33c/b8ec。
		// MERGE 只吃**上层**层 alpha，MERGE2 两层都吃 —— 这是两者的唯一区别，
		// 不能靠"下层 alpha 是否恰好 256"来推断（MERGE2 在 alpha 全 256 时
		// 公式分母仍用 (a'+1)，结果与 MERGE 差 1 LSB）。
		//
		// 主线用途：立绘差分（眨眼/口型）贴图、CG 预览白底合成、es_SPExec 部件合成。
		// 缺它会让这些演出全部失效（目标层被原样写回，差分永远贴不上）。
		merge2 := op.Action.Kind == ImageActionMerge2
		var up *rsSurface
		if !merge2 || clamp256I32(int32(op.TargetAlpha)) == 256 {
			// With this alpha the transparent padding is an identity. For
			// translucent MERGE2 destinations the padding darkens alpha too.
			if sparse := r.commandSparseSurface(string(op.Source)); sparse != nil {
				up = sparse.crop
			}
		}
		if up == nil {
			up = r.layerSurfaceOrTexture(string(op.Source), op.SourceTexture)
		}
		if up == nil {
			return
		}
		out, inplace := r.writeTarget(r.commandOwner(target), base, up)
		if out == nil {
			return
		}
		dx, dy := int(math.Round(floatOr(op.X, 0))), int(math.Round(floatOr(op.Y, 0)))
		x0, y0, x1, y1, _, _ := rsCompositeRect(out, up, dx, dy)
		mergeRect = image.Rect(x0, y0, x1, y1)
		merged = true
		base = mergeInto(out, up, merge2, dx, dy, int32(op.SourceAlpha), int32(op.TargetAlpha))
		inPlace = inplace
	case ImageActionOther:
		// `ImageActionOther` 承载了官方动作名（xor/and/mask_alpha/transition/
		// transition2 以及全部氛围滤镜）。这里按名字分派，与参考的
		// `ImageAction::Other(name)` 匹配方式一致。
		switch op.OtherNameOr() {
		case "xor", "and":
			up := r.layerSurfaceOrTexture(string(op.Source), op.SourceTexture)
			if up == nil {
				return
			}
			out, inplace := r.writeTarget(r.commandOwner(target), base, up)
			if out == nil {
				return
			}
			base = bitwiseInto(out, up, op.OtherNameOr() == "xor",
				int(math.Round(floatOr(op.X, 0))), int(math.Round(floatOr(op.Y, 0))))
			inPlace = inplace
		case "mask_alpha":
			// CG[MID]：要求两层宽高相等，逐像素 `target.a = mask.r`，RGB 不动。
			// 缺它会让所有外部掩码（MID）层不生效。
			up := r.layerSurfaceOrTexture(string(op.Source), op.SourceTexture)
			if up == nil {
				return
			}
			out, inplace := r.writeTarget(r.commandOwner(target), base, up)
			if out == nil {
				return
			}
			base = maskAlphaInto(out, up)
			if base == nil {
				return
			}
			inPlace = inplace
		case "transition", "transition2":
			// 逐帧动画混合（es_Sprite.yst:7978 一类）。缺它 sprite 动画完全失效。
			base = r.applyCgactTransition(op, base)
			if base == nil {
				return
			}
		case "saido":
			base = applySaido(base, op.Set.Int)
		case "akarusa":
			base = applyAkarusa(base, op.Set.Int)
		case "mono":
			base = applyMono(base, op.Set.Int)
		case "sepia":
			base = applySepia(base, op.Set.Int)
		case "mosaic":
			base = applyMosaic(base, op.Set.Int)
		case "meido":
			// 外字临时层 TX.GAIJI* 的 MEIDO 链（参考 state.rs:1354-1359）。
			base = applyMeido(base, op.Set.Int)
		case "blur", "blur2", "blur3", "blur4", "blur5", "blur6":
			base = applyBlur(base, op.OtherNameOr(), op.Set.Int, op.Set2.Int, op.AlphaAware)
		case "diffusion":
			base = applyDiffusion(base, op.Set.Int, op.Set2.Int)
		case "whirlpool":
			base = applyWhirlpool(base, op.Set.Int, op.Set2.Int)
		case "raster", "raster2", "raster3":
			base = applyRaster(base, op.OtherNameOr(), op.Set.Int, op.Set2.Int)
		case "rotation2":
			base = rotateSurface2(base, op.Set.Int, op.Set2.Int)
		}
	case ImageActionRotation:
		base = rotateSurface(base, op.Set.Int)
	case ImageActionRectPaint, ImageActionRectPaint2, ImageActionRectPaint3:
		if !op.HasSet {
			return
		}
		set := uint32(op.Set.Int)
		x0, y0, x1, y1 := imageRegion(op, base.w, base.h)
		if x1 < x0 || y1 < y0 {
			return
		}
		mode := op.Action.Kind
		for y := y0; y <= y1; y++ {
			row := y * base.w * 4
			for x := x0; x <= x1; x++ {
				i := row + x*4
				switch mode {
				case ImageActionRectPaint:
					base.pix[i] = byte(set >> 16)
					base.pix[i+1] = byte(set >> 8)
					base.pix[i+2] = byte(set)
					base.pix[i+3] = 255
				case ImageActionRectPaint2:
					base.pix[i+3] = byte(set)
				case ImageActionRectPaint3:
					base.pix[i] = byte(set >> 16)
					base.pix[i+1] = byte(set >> 8)
					base.pix[i+2] = byte(set)
					base.pix[i+3] = byte(set >> 24)
				}
			}
		}
	case ImageActionReverse:
		for i := 0; i+3 < len(base.pix); i += 4 {
			base.pix[i] = 255 - base.pix[i]
			base.pix[i+1] = 255 - base.pix[i+1]
			base.pix[i+2] = 255 - base.pix[i+2]
		}
	case ImageActionHorizontal:
		for y := 0; y < base.h; y++ {
			row := y * base.w * 4
			for x := 0; x < base.w/2; x++ {
				a := row + x*4
				b := row + (base.w-1-x)*4
				for k := 0; k < 4; k++ {
					base.pix[a+k], base.pix[b+k] = base.pix[b+k], base.pix[a+k]
				}
			}
		}
	case ImageActionVertical:
		for y := 0; y < base.h/2; y++ {
			a := y * base.w * 4
			b := (base.h - 1 - y) * base.w * 4
			for x := 0; x < base.w*4; x++ {
				base.pix[a+x], base.pix[b+x] = base.pix[b+x], base.pix[a+x]
			}
		}
	case ImageActionSizeNearest, ImageActionSizeBilinear:
		nw, nh := base.w, base.h
		if op.SX != nil {
			nw = int(math.Round(*op.SX))
		}
		if op.SY != nil {
			nh = int(math.Round(*op.SY))
		}
		if !validLayerSurfaceSize(int64(nw), int64(nh)) {
			return
		}
		// Later commands can read this surface. A command-time resize must
		// use the actual destination grid instead of resizing on presentation.
		hasRegion := op.X != nil || op.Y != nil || op.X2 != nil || op.Y2 != nil
		if hasRegion {
			rrx0, rry0, rrx1, rry1 := imageRegion(op, base.w, base.h)
			if rrx0 == 0 && rry0 == 0 && rrx1 == base.w-1 && rry1 == base.h-1 {
				hasRegion = false
			}
		}
		if hasRegion {
			// 区域坐标是**源**空间坐标；源可能是 1×1 实色符号或比矩形更小的
			// 中间表面，必须先按源尺寸收紧，否则取到越界行（历史代码用目标
			// 尺寸解析区域会直接 panic）。
			x0, y0, x1, y1 := imageRegion(op, base.w, base.h)
			// SIZE2/SIZE3-5 走双线性（参考 `is_bilinear_scale` 参与
			// `scale_region` 的 `bilinear` 参数）；SIZE 是最近邻。
			// 旧实现一律最近邻，`SIZE2` 这种半尺寸化/放大路径锯齿明显。
			var scaled *rsSurface
			if op.Action.IsBilinearScale() {
				scaled = resizeBilinearRegion(base, nw, nh, x0, y0, x1, y1)
			} else {
				scaled = resizeNearestRegion(base, nw, nh, x0, y0, x1, y1)
			}
			if scaled == nil {
				return
			}
			base = scaled
		} else if r.command && (nw != base.w || nh != base.h) {
			switch {
			case base.w == 1 && base.h == 1:
				base = r.c.blankPixels(nw, nh, [4]uint8(base.pix[:4]))
			case op.Action.IsBilinearScale():
				base = resizeBilinearRegion(base, nw, nh, 0, 0, base.w-1, base.h-1)
			default:
				base = resizeNearest(base, nw, nh)
			}
		}
	case ImageActionResize:
		x := floatOr(op.X, 0)
		y := floatOr(op.Y, 0)
		x2 := floatOr(op.X2, 0)
		y2 := floatOr(op.Y2, 0)
		const limit = 0x2000
		for _, n := range [...]float64{x, y, x2, y2} {
			if !(n >= -limit && n <= limit) {
				return
			}
		}
		dx, dy := int(math.Round(x)), int(math.Round(y))
		dx2, dy2 := int(math.Round(x2)), int(math.Round(y2))
		if !validLayerSurfaceSize(int64(base.w+dx+dx2), int64(base.h+dy+dy2)) {
			return
		}
		base = resizeCanvas(base, dx, dy, dx2, dy2)
	case ImageActionTrim:
		// SET 是四边裁切掩码：8=上 4=下 2=左 1=右，缺省 0 = 四边都不裁
		// （参考 imageop.rs:294-347；官方 FUN_0043c539 的 SET 缺失时值槽为 0）。
		// 旧实现恒四边全裁，`TRIM=1 SET=8`（只裁上）会变成四边过度裁剪，
		// 立绘/UI 被切掉。
		base = trimWithMask(base, op.Set.Int)
	}
	if base == nil {
		return
	}
	if merged && r.command {
		base.dirtySmallUpload(mergeRect)
	} else if inPlace {
		// Unless a command supplies exact bounds it may write any tile.
		base.dirtyUploadRect(base.bounds())
	}
	if inPlace {
		r.noteInPlace(owner, base)
	}
	r.surfaces[target] = base
	// An in-place surface is still being mutated by later commands; keeping it
	// in the op cache would hand out a pointer whose pixels have since changed.
	// A cached result is also reachable from the cache, so it must never be
	// written in place: mark it shared once it is keyed.
	if cacheable && !inPlace {
		base.markShared()
		r.c.opCache[target] = imageCacheEntry{key: key, surface: base}
		r.c.reuse.ImageMisses++
	}
}

func imageWritesInPlace(op *ImageOp) bool {
	switch op.Action.Kind {
	case ImageActionRectPaint, ImageActionRectPaint2, ImageActionRectPaint3,
		ImageActionReverse, ImageActionHorizontal, ImageActionVertical:
		return true
	}
	return false
}

func (r *renderCtx) imageOpBase(op *ImageOp, target string, scaleOnly bool) (*rsSurface, SizeU32) {
	source := string(op.Source)
	// ID2 原地滤镜（源 ≠ 目标）读写不同层：官方读**源层**像素、加工后写目标层
	// （DIV-GFX-099）。旧实现只按目标取基面，`CGACT[ROTATION ID=LOGO.BUF
	// ID2=LOGO.1]` 旋转的是空白目标，LOGO 旋转动画整段丢失。
	filterFromSource := !scaleOnly && target != source && op.Action.IsInPlaceFilter()
	if r.command {
		id := target
		if scaleOnly || filterFromSource {
			id = source
		}
		layer := r.commandOperand(id)
		base := r.commandSurface(layer, false)
		// Expand a symbolic blank canvas for a paint or composite. Asset
		// surfaces keep their natural extent regardless of display scaling.
		if !scaleOnly && !filterFromSource && base != nil && layer != nil && layer.surface == nil &&
			layer.Texture.Kind == TextureKindSolidBlack1x1 {
			if size := layer.ImageSize(); size != nil {
				return base, *size
			}
		}
		return base, SizeU32{}
	}
	if filterFromSource {
		if s := r.surfaces[source]; s != nil {
			return s, SizeU32{}
		}
		if l := r.layers[source]; l != nil {
			if s := r.layerSurface(l); s != nil {
				return s, SizeU32{}
			}
		}
		// 源层已被 CGEND 删除时按命令时刻记录的基图重放。
		return r.resolveTexture(op.SourceTexture, nil, source, resolveBlankEmpty), SizeU32{}
	}
	id := target
	if scaleOnly {
		id = source
	}
	if s := r.surfaces[id]; s != nil {
		return s, SizeU32{}
	}
	if !scaleOnly {
		if s := r.surfaces[source]; s != nil {
			return s, SizeU32{}
		}
	}
	var fill *[4]uint8
	var size *SizeU32
	if op.TargetBase != nil {
		fill, size = op.TargetBase.Fill, op.TargetBase.Size
	}
	tex := op.SourceTexture
	if tex.Kind == TextureKindNone {
		if l := r.layers[id]; l != nil {
			tex = l.Texture
			if fill == nil {
				fill = l.Fill
			}
			if size == nil {
				size = l.ImageSize()
			}
		}
	}
	var extent SizeU32
	if !scaleOnly && size != nil {
		extent = *size
	}
	return r.resolveTexture(tex, fill, id, resolveBlankEmpty), extent
}

type imageCacheKey struct {
	base    *rsSurface
	baseRev uint64
	params  uint64
	extent  SizeU32
}

// baseContentRev summarizes mutable content behind a surface so cache keys
// cannot collide after an in-place write. Frozen surfaces never change and
// return 0; text and group buffers report their own revisions.
func baseContentRev(s *rsSurface) uint64 {
	if s == nil || s.frozen {
		return 0
	}
	k := newFrameKey()
	k.mix(s.contentRevision())
	return k.nonzero()
}

// contentRevision is the revision a same-pointer write advances. Text appends
// use textRev, groups groupRev, and pixel commands writeRev.
func (s *rsSurface) contentRevision() uint64 {
	if s.textOwned {
		return s.textRev
	}
	if s.groupRev != 0 {
		return s.groupRev
	}
	return s.writeRev
}

type imageCacheEntry struct {
	key     imageCacheKey
	surface *rsSurface
}

func cacheableImageOp(op *ImageOp) bool {
	switch op.Action.Kind {
	case ImageActionMerge, ImageActionMerge2, ImageActionSizeNearest, ImageActionSizeBilinear:
		return false
	case ImageActionOther:
		switch op.Action.OtherName {
		case "xor", "and", "mask_alpha", "transition", "transition2":
			return false
		}
	}
	return true
}

func floatOr(p *float64, def float64) float64 {
	if p == nil {
		return def
	}
	return *p
}

// imageRegion intersects a rectangle of inclusive texels with the surface.
// The empty intersection uses an end coordinate below its start; a paint
// outside the layer must not get clamped to and corrupt its last pixel.
func imageRegion(op *ImageOp, w, h int) (int, int, int, int) {
	coord := func(v *float64, fallback int64) int64 {
		if v == nil {
			return fallback
		}
		return coordFloor(math.Round(*v))
	}
	x0, y0 := max(0, coord(op.X, 0)), max(0, coord(op.Y, 0))
	x1 := min(int64(w-1), coord(op.X2, int64(w-1)))
	y1 := min(int64(h-1), coord(op.Y2, int64(h-1)))
	if x0 > x1 || y0 > y1 {
		return 0, 0, -1, -1
	}
	return int(x0), int(y0), int(x1), int(y1)
}

func resizeNearest(src *rsSurface, nw, nh int) *rsSurface {
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	out := newRSSurface(nw, nh)
	for y := 0; y < nh; y++ {
		sy := y * src.h / nh
		srcRow := sy * src.w * 4
		dstRow := y * nw * 4
		for x := 0; x < nw; x++ {
			sx := x * src.w / nw
			copy(out.pix[dstRow+x*4:dstRow+x*4+4], src.pix[srcRow+sx*4:srcRow+sx*4+4])
		}
	}
	return out
}

// resizeNearestRegion 把源表面的 [x0..x1]×[y0..y1] 区域重采样到 nw×nh。
//
// 有区域的 SIZE 才是真正的「裁一块再缩放」（差分帧/口型/眨眼素材走这条），
// 无区域的整幅缩放走绘制期拉伸，见 imageOp 的注释。
func resizeNearestRegion(src *rsSurface, nw, nh, x0, y0, x1, y1 int) *rsSurface {
	if src == nil || src.w < 1 || src.h < 1 {
		return nil
	}
	// 区域先按源尺寸收紧（调用方可能给了超出源表面的坐标）。
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 >= src.w {
		x1 = src.w - 1
	}
	if y1 >= src.h {
		y1 = src.h - 1
	}
	rw, rh := x1-x0+1, y1-y0+1
	if rw < 1 || rh < 1 {
		return nil
	}
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	out := newRSSurface(nw, nh)
	for y := 0; y < nh; y++ {
		sy := y0 + y*rh/nh
		if sy > y1 {
			sy = y1
		}
		srcRow := sy * src.w * 4
		dstRow := y * nw * 4
		for x := 0; x < nw; x++ {
			sx := x0 + x*rw/nw
			if sx > x1 {
				sx = x1
			}
			copy(out.pix[dstRow+x*4:dstRow+x*4+4], src.pix[srcRow+sx*4:srcRow+sx*4+4])
		}
	}
	return out
}

// resizeBilinearRegion 把源表面区域双线性重采样到 nw×nh。
//
// SIZE2（及 SIZE3/4/5）在参考里走双线性（`is_bilinear_scale` 传给
// `scale_region` 的 `bilinear` 参数），SIZE 才是最近邻。半尺寸化/放大
// 是 sprite 与 CG 的常规路径，最近邻会明显锯齿。
//
// 采样口径与参考 soft 后端一致：以**像素中心**为基准做双线性插值，
// 边缘按钳位扩展（不读越界）。alpha 与 RGB 同权插值——参考的
// `scale_region` 对四个通道一视同仁，不做预乘。
func resizeBilinearRegion(src *rsSurface, nw, nh, x0, y0, x1, y1 int) *rsSurface {
	if src == nil || src.w < 1 || src.h < 1 {
		return nil
	}
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 >= src.w {
		x1 = src.w - 1
	}
	if y1 >= src.h {
		y1 = src.h - 1
	}
	rw, rh := x1-x0+1, y1-y0+1
	if rw < 1 || rh < 1 {
		return nil
	}
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	out := newRSSurface(nw, nh)
	// 缩放因子用「源区域 - 1」对「目标 - 1」：这样首尾像素的中心恰好落在
	// 源首尾像素中心，不会整体偏移半像素（参考 soft 的 scale_region 同口径）。
	scaleX, scaleY := 0.0, 0.0
	if nw > 1 {
		scaleX = float64(rw-1) / float64(nw-1)
	}
	if nh > 1 {
		scaleY = float64(rh-1) / float64(nh-1)
	}
	sp := src.pix
	dp := out.pix
	for oy := 0; oy < nh; oy++ {
		syf := float64(oy) * scaleY
		sy0 := int(syf)
		wy := syf - float64(sy0)
		sy1 := sy0 + 1
		if sy1 >= rh {
			sy1 = rh - 1
		}
		for ox := 0; ox < nw; ox++ {
			sxf := float64(ox) * scaleX
			sx0 := int(sxf)
			wx := sxf - float64(sx0)
			sx1 := sx0 + 1
			if sx1 >= rw {
				sx1 = rw - 1
			}
			// 源区域内的四个邻点，钳到区域边界。
			ax := x0 + sx0
			bx := x0 + sx1
			ay := y0 + sy0
			by := y0 + sy1
			i00 := (ay*src.w + ax) * 4
			i10 := (ay*src.w + bx) * 4
			i01 := (by*src.w + ax) * 4
			i11 := (by*src.w + bx) * 4
			di := (oy*nw + ox) * 4
			for c := 0; c < 4; c++ {
				v00 := float64(sp[i00+c])
				v10 := float64(sp[i10+c])
				v01 := float64(sp[i01+c])
				v11 := float64(sp[i11+c])
				top := v00 + (v10-v00)*wx
				bot := v01 + (v11-v01)*wx
				v := top + (bot-top)*wy
				// 参考用四舍五入，不是截断。
				dp[di+c] = byte(math.Round(v))
			}
		}
	}
	return out
}

func resizeCanvas(src *rsSurface, x, y, x2, y2 int) *rsSurface {
	w := src.w + x + x2
	h := src.h + y + y2
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	out := newRSSurface(w, h)
	for sy := 0; sy < src.h; sy++ {
		dy := sy + y
		if dy < 0 || dy >= h {
			continue
		}
		for sx := 0; sx < src.w; sx++ {
			dx := sx + x
			if dx < 0 || dx >= w {
				continue
			}
			copy(out.pix[dy*w*4+dx*4:dy*w*4+dx*4+4], src.pix[sy*src.w*4+sx*4:sy*src.w*4+sx*4+4])
		}
	}
	return out
}

func trimTransparent(src *rsSurface) *rsSurface {
	minX, minY, maxX, maxY := src.w, src.h, -1, -1
	for y := 0; y < src.h; y++ {
		for x := 0; x < src.w; x++ {
			if src.pix[y*src.w*4+x*4+3] != 0 {
				if x < minX {
					minX = x
				}
				if y < minY {
					minY = y
				}
				if x > maxX {
					maxX = x
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	if maxX < minX || maxY < minY {
		return newRSSurface(1, 1)
	}
	out := newRSSurface(maxX-minX+1, maxY-minY+1)
	for y := minY; y <= maxY; y++ {
		copy(out.pix[(y-minY)*out.w*4:(y-minY)*out.w*4+out.w*4], src.pix[y*src.w*4+minX*4:y*src.w*4+(maxX+1)*4])
	}
	return out
}

// drawTransition 执行双纹理过渡：本层纹理按配对遮罩的覆盖度逐像素淡入。
// 公式来自参考 soft 后端（EVID-T-05/09）：
//
//	coverage = saturate((Fade - 0.5 * (mask.R+1)/256) * TA)
func (r *renderCtx) drawTransition(op *Op, dst *rsSurface) {
	tr := op.Transition
	if tr == nil || tr.Layer == nil || !tr.Layer.Visible {
		return
	}
	layer := tr.Layer
	from := r.transitionLayerSurface(tr.FromLayer, tr.From)
	if from == nil {
		r.drawSurface(dst, r.layerSurface(layer), layer, nil, 0, 0, false)
		return
	}
	var mask *rsSurface
	var transform TransitionMaskTransform
	if tr.ToBase.Kind != TextureKindNone {
		mask = r.resolveTexture(tr.ToBase, r.transitionBaseFill(tr.ToLayer), layerIDString(tr.ToLayer), resolveBlankBlack)
		if mask != nil {
			transform = tr.MaskTransform
		}
	}
	if mask == nil {
		mask = r.transitionLayerSurface(tr.ToLayer, tr.To)
	}
	if mask == nil || tr.TA < 1 {
		r.drawSurface(dst, from, layer, nil, 0, 0, false)
		return
	}
	r.drawSurfaceWithMaskTransform(dst, from, layer, mask, tr.Fade, float64(tr.TA), true, transform)
}

func layerIDString(p *LayerID) string {
	if p == nil {
		return ""
	}
	return string(*p)
}

// transitionLayerSurface 取过渡取样用的层像素：优先图像加工覆盖表面，其次
// 图层基面/指定纹理。
func (r *renderCtx) transitionLayerSurface(layerID *LayerID, tex TextureRef) *rsSurface {
	if layerID != nil {
		if s, ok := r.surfaces[string(*layerID)]; ok {
			return s
		}
		if l := r.layers[string(*layerID)]; l != nil && l.surface != nil {
			return l.surface.dense()
		}
	}
	if tex.Kind != TextureKindNone {
		var fill *[4]uint8
		if layerID != nil {
			if l := r.layers[string(*layerID)]; l != nil {
				fill = l.Fill
			}
		}
		// 过渡取样口径：黑（手册）。
		if s := r.resolveTexture(tex, fill, layerIDString(layerID), resolveBlankBlack); s != nil {
			return s
		}
	}
	if layerID != nil {
		if l := r.layers[string(*layerID)]; l != nil {
			return r.layerSurface(l)
		}
	}
	return nil
}

// assetSurface 解码资产并缓存（键 = 资产原始路径字节）。
//
// 关键：YU-RIS 的 CG/按钮名不带扩展名。引擎按工程 yscfg 的 image_ext_order
// 依次探测（默认 .PNG/.BMP/.JPG/.GIF）。直接拿基名查 VFS 会全部落空，
// 表现为"图层都建了但整屏黑"——这是首屏黑屏的直接原因之一。
//
// `.webp` 是通用扩展能力，不在任何一版 yscfg 码表里：参考
// TextureStore::candidates 在码表候选之后追加一次（仅无扩展名时）。
// 这里用 AppendWebpFallback 保持同序，避免渲染器找得到而 VM 量不到尺寸。
func (c *FrameComposer) assetSurface(key []byte, order []ImageFormat) *rsSurface {
	k := string(key)
	if entry := c.cachedAsset(k); entry != nil {
		return entry.surface
	}
	if _, miss := c.assetMiss[k]; miss || c.loader == nil {
		return nil
	}
	data, ok := c.loader(key)
	if !ok {
		order = AppendWebpFallback(order, hasFileExtension(key))
		for _, f := range order {
			ext, valid := f.Extension()
			if !valid {
				continue
			}
			candidate := make([]byte, 0, len(key)+len(ext))
			candidate = append(candidate, key...)
			candidate = append(candidate, ext...)
			if data, ok = c.loader(candidate); ok {
				break
			}
		}
	}
	if !ok {
		c.cacheMissSigned(k)
		c.state.PushDiagMissingAsset(key)
		return nil
	}
	img, ok := c.decodeAsset(k, data)
	if !ok {
		c.state.PushDiagMissingAsset(key)
		return nil
	}
	if entry := c.cachedAsset(k); entry != nil {
		return entry.surface
	}
	s := &rsSurface{w: img.Bounds().Dx(), h: img.Bounds().Dy(), pix: img.Pix, opaque: img.Opaque()}
	// Decoded pixels are immutable even when the entry was too large to cache.
	s.markFrozen()
	return s
}

// snapshotSurface 栅格化命令时刻的屏幕快照（可按指针缓存；快照内容冻结）。
func (c *FrameComposer) snapshotSurface(frame *GfxFrame, snap *ScreenSnapshot) *rsSurface {
	if snap == nil {
		return nil
	}
	if s, ok := c.snapSurf[snap]; ok {
		c.reuse.SnapshotHits++
		return s
	}
	if c.snapBusy[snap] {
		return nil
	}
	c.snapBusy[snap] = true
	defer delete(c.snapBusy, snap)
	r := c.newRenderCtx(frame)
	// 快照渲染与当前帧表面隔离，并使用快照自己的图层与组 pass 状态。
	r.isolated = true
	r.layers = make(map[string]*Layer, len(snap.Layers))
	for _, l := range snap.Layers {
		if l != nil {
			r.layers[string(l.ID)] = l
		}
	}
	r.frame = &GfxFrame{
		Frame: snap.Frame, Width: frame.Width, Height: frame.Height,
		Clear: frame.Clear, ColorSpace: frame.ColorSpace, Filter: frame.Filter,
		Passes:          snap.Passes,
		Layers:          frame.Layers,
		ScreenSnapshots: frame.ScreenSnapshots,
		ImageProbeOrder: frame.ImageProbeOrder,
	}
	r.groupPass = map[string]*Pass{}
	for i := range snap.Passes {
		if snap.Passes[i].Target.Kind == PassTargetOffscreen {
			r.groupPass[string(snap.Passes[i].Target.ID)] = &snap.Passes[i]
		}
	}

	// 快照的 pass 目标是它自己的图层状态；buildGroupPasses 已经把组 pass 排好。
	r.execute()
	out := r.screen
	if out == nil {
		out = newRSSurface(frame.Width, frame.Height)
		out.fill(frame.Clear)
	}
	for i := 3; i < len(out.pix); i += 4 {
		out.pix[i] = 255
	}
	// A rasterized screen snapshot is frozen: COPY/captures alias its pixels,
	// and its alpha was just flattened to opaque.
	out.markFrozen()
	c.snapSurf[snap] = out
	return out
}

func (c *FrameComposer) indexFrameLayers(frame *GfxFrame) {
	c.lastFrameOrder = frame.ImageProbeOrder
	clear(c.lastLayers)
	for i := range frame.Layers {
		c.lastLayers[string(frame.Layers[i].ID)] = &frame.Layers[i]
	}
}

// renderFrame 按顺序执行 Pass 并输出 BGRA。
func (c *FrameComposer) renderFrame(frame *GfxFrame, dst []byte) bool {
	w, h := frame.Width, frame.Height
	if !validLayerSurfaceSize(int64(w), int64(h)) || len(dst) < w*h*4 {
		return false
	}
	c.pruneFrameCaches(frame)
	c.indexFrameLayers(frame)
	r := c.newRenderCtx(frame)
	r.execute()
	screen := r.screen
	if screen == nil {
		screen = newRSSurface(w, h)
		screen.fill(frame.Clear)
	}
	writeOpaqueBGRA(dst, screen.pix)
	return true
}

// The window buffer is opaque even if a layer's internal alpha was not.
func writeOpaqueBGRA(dst, rgba []byte) {
	dst = dst[:len(rgba)]
	const alpha = uint64(0xff000000ff000000)
	for i := 0; i+8 <= len(rgba); i += 8 {
		p := binary.LittleEndian.Uint64(rgba[i:])
		bgra := uint64(swapRB32(uint32(p))) | uint64(swapRB32(uint32(p>>32)))<<32
		binary.LittleEndian.PutUint64(dst[i:], bgra|alpha)
	}
	if i := len(rgba) &^ 7; i+4 <= len(rgba) {
		binary.LittleEndian.PutUint32(dst[i:], swapRB32(binary.LittleEndian.Uint32(rgba[i:]))|0xff000000)
	}
}

// swapRB32 interchanges red and blue in a packed little-endian RGBA pixel.
func swapRB32(v uint32) uint32 {
	return (v & 0xff00ff00) | ((v & 0xff) << 16) | ((v >> 16) & 0xff)
}

// SamplePixel 实现 PixelSampler（CGINFO[ONMOUSE*]/COLOR 的像素取样）。
//
// 采样口径必须与后端绘制一致：Asset 走解码后的表面、Snapshot 走最近一次
// 复制结果；越界返回 ok=false（调用方写 -1，与官方"越界无命中"同义）。
func (c *FrameComposer) SamplePixel(tex TextureRef, x, y int64) (r, g, b, a uint8, ok bool) {
	s := c.samplerSurface(tex, c.lastFrameOrder)
	if s == nil {
		return 0, 0, 0, 0, false
	}
	if x < 0 || y < 0 || int(x) >= s.w || int(y) >= s.h {
		return 0, 0, 0, 0, false
	}
	i := (int(y)*s.w + int(x)) * 4
	return s.pix[i], s.pix[i+1], s.pix[i+2], s.pix[i+3], true
}

// TextureSize 实现 PixelSampler。
func (c *FrameComposer) TextureSize(tex TextureRef) (w, h int64, ok bool) {
	s := c.samplerSurface(tex, c.lastFrameOrder)
	if s == nil {
		return 0, 0, false
	}
	return int64(s.w), int64(s.h), true
}

// samplerSurface 解析纹理到可采样表面（只读，不修改缓存外状态）。
func (c *FrameComposer) samplerSurface(tex TextureRef, order []ImageFormat) *rsSurface {
	switch tex.Kind {
	case TextureKindAsset:
		if len(tex.Asset) == 0 {
			return nil
		}
		return c.assetSurface(tex.Asset, order)
	case TextureKindSnapshot:
		if s, ok := c.copiedSurfaces[tex.CopyID]; ok {
			return s
		}
		return nil
	case TextureKindMovie:
		// 像素采样（CGINFO[ONMOUSE*]）同样要能读到影片帧，与绘制口径一致。
		return c.movieSurface(tex)
	}
	return nil
}

// pruneFrameCaches 只保留本帧仍被引用的复制/快照表面，避免长跑游戏把历史
// 按钮切片与整屏快照累积成内存泄漏。
func (c *FrameComposer) pruneFrameCaches(frame *GfxFrame) {
	liveCopies := map[CopyID]bool{}
	liveLayers := make(map[string]struct{}, len(frame.Layers))
	for i := range frame.Layers {
		l := &frame.Layers[i]
		liveLayers[string(l.ID)] = struct{}{}
		if l.DisplayRect != nil {
			liveCopies[*l.DisplayRect] = true
		}
		if l.Texture.Kind == TextureKindSnapshot {
			liveCopies[l.Texture.CopyID] = true
		}
	}
	for i := range frame.Passes {
		for j := range frame.Passes[i].Ops {
			op := &frame.Passes[i].Ops[j]
			if op.Copy != nil {
				liveCopies[op.Copy.ID] = true
				// 中间层被 CGEND 删除后，后续复制/加工仍以它的快照为
				// source_texture；该生产者必须活到消费完（参考 soft 的
				// prune_snapshots 同口径）。不保留会让冻结快照被剪掉后
				// 重新按当前状态重算，与命令时刻像素不一致。
				if op.Copy.SourceTexture.Kind == TextureKindSnapshot {
					liveCopies[op.Copy.SourceTexture.CopyID] = true
				}
			}
			if op.Image != nil && op.Image.SourceTexture.Kind == TextureKindSnapshot {
				liveCopies[op.Image.SourceTexture.CopyID] = true
			}
			if op.Transition != nil {
				if op.Transition.From.Kind == TextureKindSnapshot {
					liveCopies[op.Transition.From.CopyID] = true
				}
				if op.Transition.To.Kind == TextureKindSnapshot {
					liveCopies[op.Transition.To.CopyID] = true
				}
			}
		}
	}
	for id := range c.groupScratch {
		if _, ok := liveLayers[id]; !ok {
			delete(c.groupScratch, id)
			delete(c.groupStamp, id)
		}
	}
	for id := range c.opCache {
		if _, ok := liveLayers[id]; !ok {
			delete(c.opCache, id)
		}
	}
	for id := range c.copiedSurfaces {
		if !liveCopies[id] {
			delete(c.copiedSurfaces, id)
		}
	}
	liveSnaps := map[*ScreenSnapshot]bool{}
	for _, snap := range frame.ScreenSnapshots {
		liveSnaps[snap] = true
	}
	for snap := range c.snapSurf {
		if !liveSnaps[snap] {
			delete(c.snapSurf, snap)
		}
	}
}

// layerSurfaceOrTexture 取层当前表面；层不存在时退回命令时刻记录的纹理。
//
// 合成族（MERGE/XOR/mask_alpha）的第二源可能已被同帧 `CGEND` 删除，
// 官方在命令时刻已读取它的像素，因此必须能用 `SourceTexture` 重放。
func (r *renderCtx) layerSurfaceOrTexture(id string, tex TextureRef) *rsSurface {
	if r.command {
		return r.commandSurface(r.commandOperand(id), false)
	}
	if s, ok := r.surfaces[id]; ok {
		return s
	}
	if l := r.layers[id]; l != nil {
		if s := r.layerSurface(l); s != nil {
			return s
		}
	}
	if tex.Kind != TextureKindNone {
		// 只作绘制回退路径，按直接绘制口径（黑）。
		return r.resolveTexture(tex, nil, id, resolveBlankBlack)
	}
	return nil
}

// applyCgactTransition 执行 CGACT[TRANSITION/TRANSITION2]。
//
// 与图层过渡（layer.Transition，双纹理淡入淡出）不是同一件事：
// 这里是**图像加工**，把两源按 SET 进度混合写进目标层表面，
// 由 es_Sprite.yst 的换表情/眨眼每帧调用。
func (r *renderCtx) applyCgactTransition(op *ImageOp, base *rsSurface) *rsSurface {
	from := r.layerSurfaceOrTexture(string(op.Source), op.SourceTexture)
	if from == nil {
		return nil
	}
	toID := ""
	if op.HasSource2 {
		toID = string(op.Source2)
	}
	to := r.layerSurfaceOrTexture(toID, TextureRef{})
	if to == nil {
		return nil
	}
	dx := int(math.Round(floatOr(op.X, 0)))
	dy := int(math.Round(floatOr(op.Y, 0)))
	anchored := op.X != nil || op.Y != nil

	if op.Action.OtherNameOr() == "transition2" && op.HasSource3 {
		mask := r.layerSurfaceOrTexture(string(op.Source3), TextureRef{})
		if mask == nil {
			return nil
		}
		return transition2IntoOp(base, from, to, mask, dx, dy, op.Set.Int, op.Set2.Int)
	}
	if anchored {
		// 带落点：只写求交矩形，矩形外保留目标旧像素（参考 FUN_0043b518）。
		return transitionIntoOp(base, from, to, dx, dy, op.Set.Int)
	}
	// 无落点：整层 lerp，画布取 `to` 的尺寸（参考旧路径）。
	return blendTransitionOp(from, to, op.Set.Int)
}

// CaptureLayerSurface 捕获指定图层**自身矩形**的像素（BGRA，宽高随层）。
//
// 与整帧合成不同：官方 `SAVE[ID]` 的图像块记录的是该**图层**的内容与尺寸，
// 不是屏幕截图 —— 用整屏去填缩略图会让非全屏层（立绘/对话框）在存档预览里
// 被拉伸成扭曲的整屏图（参考 yu-save/src/image_block.rs 按层矩形存块）。
//
// 返回 (pix, w, h, ok)。pix 是 BGRA 顺序、长度 = w*h*4，可直接交给存档层。
func (c *FrameComposer) CaptureLayerSurface(id string, order []ImageFormat) ([]byte, int, int, bool) {
	l := c.lastLayers[id]
	if l == nil {
		return nil, 0, 0, false
	}
	src := c.layerSurfaceFor(l)
	if src == nil {
		return nil, 0, 0, false
	}
	w, h := src.w, src.h
	if size := l.ImageSize(); size != nil {
		if size.Width > 0 {
			w = int(size.Width)
		}
		if size.Height > 0 {
			h = int(size.Height)
		}
	}
	if w <= 0 || h <= 0 {
		return nil, 0, 0, false
	}
	// 层表面若不是目标尺寸，按最近邻缩放到层矩形（与绘制期一致的口径）。
	scaled := src
	if src.w != w || src.h != h {
		scaled = resizeNearest(src, w, h)
		if scaled == nil {
			return nil, 0, 0, false
		}
	}
	// RGBA → BGRA（存档图像块与帧输出同一字节序）。
	out := make([]byte, w*h*4)
	for i := 0; i+3 < len(scaled.pix); i += 4 {
		out[i] = scaled.pix[i+2]
		out[i+1] = scaled.pix[i+1]
		out[i+2] = scaled.pix[i]
		out[i+3] = scaled.pix[i+3]
	}
	return out, w, h, true
}

// layerSurfaceFor 是 layerSurface 的只读版本（不做 surfaces 缓存写入）。
func (c *FrameComposer) layerSurfaceFor(l *Layer) *rsSurface {
	if l.surface != nil {
		return l.surface.dense()
	}
	if l.DisplayRect != nil {
		if s, ok := c.copiedSurfaces[*l.DisplayRect]; ok {
			return s
		}
	}
	return c.samplerSurface(l.Texture, c.lastFrameOrder)
}
