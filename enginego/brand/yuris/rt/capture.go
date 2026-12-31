package rt

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"sync"

	xdraw "golang.org/x/image/draw"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/vfs"
)

// 图层像素捕获（对应参考 yu-engine/src/capture.rs）。
//
// SAVE[ID] / LOAD[ID] 的图层像素通道：
//
//   - **读取**（SAVE[ID]）：官方在命令处理器里直接读图层表面。本内核的层表面
//     常驻在渲染器/合成器里，抓帧器只保留**按需**取得的快照像素：
//     `observe` 只补「本帧 SAVE 已登记、但当帧尚未渲染」的 wanted。
//   - **写入**（LOAD[ID]）：把图像编码成 PNG，写入工程的合成资产叠层
//     （vfs.SharedMem，内容哈希命名），再把图层纹理指到该资产并注入尺寸。
//     渲染器走常规资产管线，无需任何后端改动。
//
// 为什么必须有「命令时刻快照」：官方 SAVE 命令执行时抓屏；取帧末画面会把
// 之后才画的图层内容一起抓进去（存档缩略图存成 UI 截图就是这条路径出错）。

// GfxCapture 是宿主的图层捕获实现（由会话注入）。
//
// 保留为既有契约：宿主（Flutter/Android）实现它，会话把它包成 func 注入 VM。
// 内核侧更完整的实现见 GfxCaptureState（实现同一个「抓一层」语义 + 快照链）。
type GfxCapture interface {
	// Capture 抓取指定图层的 RGBA8 像素与尺寸。
	Capture(id []byte) (image []byte, width, height int, ok bool)
}

// PixelSurface 是一张未编码的 RGBA8 表面（行序从上到下）。
type PixelSurface struct {
	Width  uint32
	Height uint32
	RGBA   []byte
}

// NewPixelSurface 构造一张表面（rgba 长度不足补齐，超长截断）。
func NewPixelSurface(width, height uint32, rgba []byte) *PixelSurface {
	want := int(width) * int(height) * 4
	out := make([]byte, want)
	copy(out, rgba)
	return &PixelSurface{Width: width, Height: height, RGBA: out}
}

// SnapshotSource 是「按 CopyID 读回上一帧快照」的宿主端口（wgpu/GPU 后端用）。
//
// 参考实现同名接口叫 SnapshotSource；Go 侧用同一个名字，语义是：SAVE 命令
// 时刻同步读回**上一帧已冻结**的快照像素。返回 nil = 该快照尚不可读。
type SnapshotSource interface {
	ReadSnapshot(id CopyID) *PixelSurface
}

// AssetPixelResolver 把纹理引用解析成像素（资产/影片帧）。
//
// 由会话注入（解码归渲染侧）；nil = 抓帧器只能处理快照与已镜像内容。
type AssetPixelResolver func(ref TextureRef) (*PixelSurface, bool)

// GfxCaptureState 是内核侧抓帧器（快照像素缓存 + 运行时合成资产叠层）。
//
// 与参考实现的结构一一对应（seen/pixels/wanted/source/eager/lastScreen），
// 但把「软渲染回放」抽成可注入的 ReplayFunc：Go 侧的合成入口是
// FrameComposer（整屏合成），不是可寻址的离屏快照表，硬编码一条假路径
// 只会让缩略图在无人察觉的情况下变成整屏截图。
type GfxCaptureState struct {
	// overlay 是合成资产叠层（LOAD[ID] 写入点；渲染器与 VM 共享）。
	overlay *vfs.SharedMem
	// lastScreen 是上一帧呈现面（`COPY ID=:/W0/` 的回放输入；引擎每帧注入）。
	lastScreen *PixelSurface
	// seen 是 eager 路径已镜像过的快照（渲染后去重）。
	seen map[CopyID]bool
	// pixels 是快照像素（**按需**读回/软后端直接借用；不是每帧镜像）。
	pixels map[CopyID]*PixelSurface
	// wanted 是抓帧时仍缺像素的快照（下一帧渲染后由宿主补齐）。
	wanted map[CopyID]bool
	// source 是 SAVE 命令时刻的按需快照读回端口（GPU 后端用）。
	source SnapshotSource
	// eager 表示是否在渲染后主动镜像所有新快照（CPU 合成后端：便宜且旧语义）。
	eager bool
	// MissingPixels 是抓帧缺像素次数（显式计数，不静默）。
	MissingPixels uint64
	// SnapshotReplays 是命令时刻软回放次数（诊断：同 tick COPY2→SAVE 兜底）。
	SnapshotReplays uint64
	// resolve 是资产/影片帧 → 像素的注入端口。
	resolve AssetPixelResolver
	// replay 是「按帧软回放」的注入端口（拿不到就只计数，不伪造像素）。
	replay func(state *GfxState, id CopyID) *PixelSurface
	// composer 是整帧合成器（replay 缺省时用它对整屏回放一次）。
	composer *FrameComposer
}

// NewGfxCaptureState 建抓帧器。
//
// eager 缺省为 true：未注入按需端口时仍镜像新快照，避免独立使用抓帧器时
// 悄悄丢 SAVE 像素（参考实现的默认值）；GPU 会话显式关掉。
func NewGfxCaptureState(overlay *vfs.SharedMem) *GfxCaptureState {
	return &GfxCaptureState{
		overlay:         overlay,
		seen:            map[CopyID]bool{},
		pixels:          map[CopyID]*PixelSurface{},
		wanted:          map[CopyID]bool{},
		eager:           true,
		MissingPixels:   0,
		SnapshotReplays: 0,
	}
}

// SetSource 注入按需快照读回端口（GPU 后端）。
func (c *GfxCaptureState) SetSource(source SnapshotSource) { c.source = source }

// SetEager 设置渲染后是否主动镜像所有新快照。
func (c *GfxCaptureState) SetEager(eager bool) { c.eager = eager }

// Eager 返回当前 eager 值（诊断用）。
func (c *GfxCaptureState) Eager() bool { return c.eager }

// SetLastScreen 记录上一帧呈现面（`COPY ID=:/W0/` 的回放输入；引擎每帧注入）。
func (c *GfxCaptureState) SetLastScreen(screen *PixelSurface) { c.lastScreen = screen }

// SetOverlay 换绑合成资产叠层（LOAD 写入点）。
func (c *GfxCaptureState) SetOverlay(overlay *vfs.SharedMem) { c.overlay = overlay }

// SetAssetResolver 注入资产像素解析端口。
func (c *GfxCaptureState) SetAssetResolver(resolve AssetPixelResolver) { c.resolve = resolve }

// SetReplay 注入软回放端口（拿不到就只计数）。
func (c *GfxCaptureState) SetReplay(replay func(state *GfxState, id CopyID) *PixelSurface) {
	c.replay = replay
}

// SetComposer 注入整帧合成器（replay 缺省时用于「捞不回快照」的兜底）。
func (c *GfxCaptureState) SetComposer(composer *FrameComposer) { c.composer = composer }

// Observe 在 frame 渲染后调用：返回需要宿主读回像素的 CopyID。
//
//   - GPU：只返回本帧 `SAVE[ID]` 已登记、但当帧尚未渲染的 wanted；
//     上一帧快照由 SnapshotSource 在 SAVE 命令时刻按需同步读回。
//   - CPU（eager）：镜像所有新快照（表面拷贝，不是 GPU 同步等待），
//     保证下一帧 SAVE 也能拿到像素。
func (c *GfxCaptureState) Observe(frame *GfxFrame) []CopyID {
	// 即使没有 wanted 也要清理死快照，避免 pixels/seen 长期滞留。
	c.RetainLive(frame)
	if !c.eager {
		c.wanted = retainNotInPixels(c.wanted, c.pixels)
		wanted := make([]CopyID, 0, len(c.wanted))
		for id := range c.wanted {
			wanted = append(wanted, id)
		}
		sortCopyIDs(wanted)
		return wanted
	}
	var fresh []CopyID
	if frame != nil {
		for pi := range frame.Passes {
			pass := &frame.Passes[pi]
			for oi := range pass.Ops {
				op := &pass.Ops[oi]
				if op.Kind != OpCopy || op.Copy == nil {
					continue
				}
				if !op.Copy.Status.Executable {
					continue
				}
				if !c.seen[op.Copy.ID] {
					c.seen[op.Copy.ID] = true
					fresh = append(fresh, op.Copy.ID)
				}
			}
		}
	}
	if len(fresh) == 0 && len(c.wanted) == 0 {
		return nil
	}
	for id := range c.pixels {
		if !c.seen[id] {
			delete(c.pixels, id)
		}
	}
	c.wanted = retainNotInPixels(c.wanted, c.pixels)
	for id := range c.wanted {
		already := false
		for _, f := range fresh {
			if f == id {
				already = true
				break
			}
		}
		if !already {
			fresh = append(fresh, id)
		}
	}
	return fresh
}

// retainNotInPixels 丢掉已有像素的 wanted（参考 `retain(|id| !pixels.contains_key(id))`）。
func retainNotInPixels(wanted map[CopyID]bool, pixels map[CopyID]*PixelSurface) map[CopyID]bool {
	out := make(map[CopyID]bool, len(wanted))
	for id := range wanted {
		if _, ok := pixels[id]; !ok {
			out[id] = true
		}
	}
	return out
}

func sortCopyIDs(ids []CopyID) {
	// CopyID 是单调序号，升序即「命令时刻顺序」，诊断输出因此稳定。
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j] < ids[j-1]; j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}
}

// RetainLive 清理已不存在的快照（seen/pixels/wanted）。
//
// 快照只在其复制项/引用它的图层存活期间有意义；不清理会让 pixels 随运行
// 时间线性增长（发行版一段剧情几千次 COPY）。
func (c *GfxCaptureState) RetainLive(frame *GfxFrame) {
	if frame == nil {
		return
	}
	live := map[CopyID]bool{}
	for pi := range frame.Passes {
		pass := &frame.Passes[pi]
		for oi := range pass.Ops {
			if op := &pass.Ops[oi]; op.Kind == OpCopy && op.Copy != nil {
				live[op.Copy.ID] = true
			}
		}
	}
	for li := range frame.Layers {
		layer := &frame.Layers[li]
		if layer.Texture.Kind == TextureKindSnapshot {
			live[layer.Texture.CopyID] = true
		}
	}
	for id := range c.seen {
		if !live[id] {
			delete(c.seen, id)
		}
	}
	for id := range c.pixels {
		if !live[id] {
			delete(c.pixels, id)
		}
	}
	for id := range c.wanted {
		if !live[id] {
			delete(c.wanted, id)
		}
	}
}

// InsertMirror 写入一张从渲染器读回的快照像素（宿主在 Observe 之后调用）。
func (c *GfxCaptureState) InsertMirror(id CopyID, width, height uint32, rgba []byte) {
	delete(c.wanted, id)
	c.pixels[id] = NewPixelSurface(width, height, rgba)
}

// Pixels 返回按 CopyID 的已镜像像素（诊断/测试用）。
func (c *GfxCaptureState) Pixels(id CopyID) (*PixelSurface, bool) {
	p, ok := c.pixels[id]
	return p, ok
}

// Wanted 返回仍缺像素的快照集合（诊断用）。
func (c *GfxCaptureState) Wanted() []CopyID {
	out := make([]CopyID, 0, len(c.wanted))
	for id := range c.wanted {
		out = append(out, id)
	}
	sortCopyIDs(out)
	return out
}

// snapshotPixels 取快照像素：先查镜像；端口存在时按需读上一帧快照并缓存。
func (c *GfxCaptureState) snapshotPixels(id CopyID) *PixelSurface {
	if mirror, ok := c.pixels[id]; ok {
		return mirror
	}
	if c.source == nil {
		return nil
	}
	surface := c.source.ReadSnapshot(id)
	if surface == nil {
		return nil
	}
	c.pixels[id] = surface
	return surface
}

// screenFrameFor 是主窗口整屏快照（`COPY2 ID=:/W0/`）的**同 tick** 回退：
// 上一帧呈现面。
//
// 沿层复制链找到根；根是主组拷贝时，命令时刻还没有像素可用（复制要到帧末
// 才执行），整帧软回放又太慢（会吃掉同一帧开始的淡入/淡出）。上一帧屏幕是
// 玩家此刻看到的画面，缩略图语义足够。
func (c *GfxCaptureState) screenFrameFor(id CopyID, state *GfxState) *PixelSurface {
	current := id
	for depth := 0; depth < 8; depth++ {
		copyOp := findExecutableCopy(state, current)
		if copyOp == nil {
			return nil
		}
		switch copyOp.Source.Kind {
		case CopySourceScreen:
			// 屏幕源是类型化的 `:/W0/`：上一帧呈现面即可（抓帧回退）。
			if c.lastScreen == nil {
				return nil
			}
			return NewPixelSurface(c.lastScreen.Width, c.lastScreen.Height, c.lastScreen.RGBA)
		case CopySourceLayer:
			if copyOp.SourceTexture.Kind != TextureKindSnapshot {
				return nil
			}
			current = copyOp.SourceTexture.CopyID
		default:
			return nil
		}
	}
	return nil
}

// findExecutableCopy 找某 ID 的最新可执行复制项（参考实现是 `.rev().find(...)`）。
func findExecutableCopy(state *GfxState, id CopyID) *CopyOp {
	if state == nil {
		return nil
	}
	copies := state.Copies()
	for i := len(copies) - 1; i >= 0; i-- {
		if copies[i].ID == id && copies[i].Status.Executable {
			return &copies[i]
		}
	}
	return nil
}

// ChainSnapshot 从已有的源快照/资产按 COPY 区域裁剪出目标快照，
// 避免整帧软回放。
//
// 存档链 `SLTEMP2 = COPY2(SLTEMP)` 的源快照在打开存档界面时已冻结，
// 这里只做一次裁剪；组/后缓冲源（SourceTexture == None）或带文本的拷贝
// 返回 nil，交给 ReplaySnapshot 兜底。
func (c *GfxCaptureState) ChainSnapshot(id CopyID, state *GfxState) *PixelSurface {
	const maxDepth = 8
	var chain []*CopyOp
	current := id
	var base *PixelSurface
	for depth := 0; depth < maxDepth; depth++ {
		copyOp := findExecutableCopy(state, current)
		if copyOp == nil {
			return nil
		}
		// 文本是渲染期覆盖层，裁剪不会带上；交给整帧回放保证内容完整。
		if len(copyOp.Texts) > 0 {
			return nil
		}
		if copyOp.SourceTexture.Kind == TextureKindNone {
			return nil
		}
		chain = append(chain, copyOp)
		ref := copyOp.SourceTexture
		switch ref.Kind {
		case TextureKindSnapshot:
			// 顺序与参考实现一致：先查已物化像素（上一帧注册表/软镜像），
			// 再试同 tick 的主窗口整屏截图（上一帧呈现面），两者都没有才继续
			// 沿链向上溯源。
			if pixels := c.snapshotPixels(ref.CopyID); pixels != nil {
				base = pixels
			} else {
				base = c.screenFrameFor(ref.CopyID, state)
			}
			if base != nil {
				return c.cropChain(id, chain, base)
			}
			current = ref.CopyID
		case TextureKindAsset, TextureKindMovie:
			// 影片帧与资产同型：走同一像素端口。
			base = c.resolveAsset(ref)
		case TextureKindSolidBlack1x1:
			base = &PixelSurface{Width: 1, Height: 1, RGBA: []byte{0, 0, 0, 255}}
		default:
			return nil
		}
		if base != nil {
			return c.cropChain(id, chain, base)
		}
	}
	return nil
}

// resolveAsset 用注入端口解析资产/影片帧像素。
func (c *GfxCaptureState) resolveAsset(ref TextureRef) *PixelSurface {
	if c.resolve == nil {
		return nil
	}
	if pixels, ok := c.resolve(ref); ok {
		return pixels
	}
	return nil
}

// cropChain 按复制链从内到外逐级裁剪（参考实现是 `chain.into_iter().rev()`）。
//
// 链的建立顺序是「目标 → 源」，所以裁剪顺序必须反过来：最内层（最靠近基面）
// 的复制先裁，外层再在已裁好的面上裁。
func (c *GfxCaptureState) cropChain(id CopyID, chain []*CopyOp, base *PixelSurface) *PixelSurface {
	for i := len(chain) - 1; i >= 0; i-- {
		copyOp := chain[i]
		x0, y0, x1, y1 := copyOp.Region.Resolve(base.Width, base.Height)
		cx0 := clampToRange(x0, 0, int64(base.Width))
		cy0 := clampToRange(y0, 0, int64(base.Height))
		cx1 := clampToRange(x1, -1, int64(base.Width)-1)
		cy1 := clampToRange(y1, -1, int64(base.Height)-1)
		width := cx1 - cx0 + 1
		height := cy1 - cy0 + 1
		if width <= 0 || height <= 0 || uint32(width) > base.Width || uint32(height) > base.Height {
			return nil
		}
		base = CropSurface(base, uint32(cx0), uint32(cy0), uint32(width), uint32(height))
	}
	c.pixels[id] = base
	return base
}

func clampToRange(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// CropSurface 从源表面取闭区间矩形，输出落点恒为 (0,0)。
func CropSurface(src *PixelSurface, x, y, width, height uint32) *PixelSurface {
	if src == nil {
		return nil
	}
	if x == 0 && y == 0 && width == src.Width && height == src.Height {
		return NewPixelSurface(width, height, src.RGBA)
	}
	stride := int(src.Width) * 4
	row := int(width) * 4
	out := make([]byte, 0, row*int(height))
	for rowIndex := 0; rowIndex < int(height); rowIndex++ {
		start := (int(y)+rowIndex)*stride + int(x)*4
		if start+row > len(src.RGBA) || start < 0 {
			return nil
		}
		out = append(out, src.RGBA[start:start+row]...)
	}
	return &PixelSurface{Width: width, Height: height, RGBA: out}
}

// ReplaySnapshot 命令时刻按 `state.Frame()` 软回放一次，取尚未渲染的快照。
//
// 官方 `COPY2` 在命令处理器里立即写层表面，因此同 tick 的
// `COPY2→SAVE[ID]` 能读到像素；主渲染器的快照要到帧末才存在，这里用参考
// 实现回放到命令时刻，低频（仅缺镜像的 SAVE）。
//
// Go 侧没有「可寻址的离屏快照表」，所以回放结果只能是**整屏**表面；
// 这里如实返回整屏并计数，调用方按 intended size 再缩放到缩略图尺寸。
// 需要精确快照的后端应注入更细粒度的 Replay 端口。
func (c *GfxCaptureState) ReplaySnapshot(id CopyID, state *GfxState) *PixelSurface {
	if c.replay != nil {
		if surface := c.replay(state, id); surface != nil {
			c.pixels[id] = surface
			c.SnapshotReplays++
			return surface
		}
		return nil
	}
	if c.composer == nil || state == nil {
		return nil
	}
	frame := state.Frame()
	if frame.Width <= 0 || frame.Height <= 0 {
		return nil
	}
	dst := make([]byte, frame.Width*frame.Height*4)
	if !c.composer.Compose(&frame, dst) {
		return nil
	}
	// Compose 输出是协议口径 BGRA；抓帧器内部一律 RGBA8。
	surface := &PixelSurface{
		Width:  uint32(frame.Width),
		Height: uint32(frame.Height),
		RGBA:   make([]byte, len(dst)),
	}
	for i := 0; i+3 < len(dst); i += 4 {
		surface.RGBA[i] = dst[i+2]
		surface.RGBA[i+1] = dst[i+1]
		surface.RGBA[i+2] = dst[i]
		surface.RGBA[i+3] = dst[i+3]
	}
	c.pixels[id] = surface
	c.SnapshotReplays++
	return surface
}

// Capture 抓取一个图层的像素（对应参考 LayerCapture::capture）。
//
// 解析顺序按语义优先级（参考实现的结论，不能调换）：
//  1. 已物化的冻结镜像/注册表（命令时刻像素）；
//  2. 沿复制链从上游冻结快照裁剪（`SLTEMP2 ← SLTEMP ← :/W0/`）；
//  3. 主组拷贝的上一帧呈现面（同 tick 兜底）；
//  4. 整帧软回放。
//
// 旧顺序把 3 放在最前：玩家在存档界面停留后，上一帧呈现面已经是存档 UI
// 本身，缩略图因此存成 UI 截图（实测事故）。冻结快照可用时必须优先。
func (c *GfxCaptureState) Capture(state *GfxState, id []byte) (*CapturedImage, bool) {
	if state == nil {
		return nil, false
	}
	parsed := NormalizePath(id, nil, false)
	layer, ok := state.Layer(parsed.Path)
	if !ok {
		return nil, false
	}
	texture := layer.Texture
	// 快照/资产都是「图层表面」的来源；其余纹理形态（离屏组/空层）没有
	// 可直接序列化的像素面 ⇒ 报 false 让 VM 按 Unimplemented 处理。
	if texture.Kind == TextureKindNone || texture.Kind == TextureKindOffscreen {
		return nil, false
	}
	// 表面**尺寸**：图层自己经 `CGACT[SIZE]` 定过尺寸就用它；否则沿复制链
	// 找上游层的尺寸（`es_SaveLoad` 的缩略图链：`SLTEMP` 被 `CGACT[SIZE2]`
	// 定成 100×75 → `SLTEMP2` 只是 `COPY2` 的落点）。
	size := intendedCaptureSize(state, layer)

	var surface *PixelSurface
	switch texture.Kind {
	case TextureKindSnapshot:
		surface = c.snapshotPixels(texture.CopyID)
		if surface == nil {
			surface = c.ChainSnapshot(texture.CopyID, state)
		}
		if surface == nil {
			surface = c.screenFrameFor(texture.CopyID, state)
		}
		if surface == nil {
			surface = c.ReplaySnapshot(texture.CopyID, state)
		}
		if surface == nil {
			c.wanted[texture.CopyID] = true
			c.MissingPixels++
		}
	case TextureKindAsset, TextureKindMovie:
		surface = c.resolveAsset(texture)
	case TextureKindSolidBlack1x1:
		// `CG[FILE=""]` 的占位面：如果 SAVE 落到它，说明该层没有拿到真正的
		// 拷贝（常见于 COPY2 源缺失）。显式返回 1×1 黑，不静默存成「空图」。
		surface = &PixelSurface{Width: 1, Height: 1, RGBA: []byte{0, 0, 0, 255}}
	}
	if surface == nil {
		return nil, false
	}
	if size != nil && size.Width > 1 && size.Height > 1 &&
		(size.Width != surface.Width || size.Height != surface.Height) {
		// 官方 `CGACT[SIZE2]` 是真实 StretchRect（表面尺寸随之改变）；本内核
		// 的渲染器把缩放留到绘制时，这里在抓帧点补一次双线性重采样。
		surface = ScaleSurfaceBilinear(surface, size.Width, size.Height)
	}
	img := CapturedImage{Width: surface.Width, Height: surface.Height, RGBA: surface.RGBA}
	return &img, true
}

// Restore 把图像写进合成资产叠层并把图层纹理指过去（对应 LayerCapture::restore）。
//
// 返回 ok=false 表示图像不合法（长度与尺寸不符/空图），与参考实现一致：
// 这是**数据错**而不是宿主能力缺口，调用方应报可恢复诊断。
func (c *GfxCaptureState) Restore(state *GfxState, id []byte, img CapturedImage) (bool, diag.Diag) {
	if c.overlay == nil {
		return false, diag.WithDetail(diag.Recoverable(diag.CodeGfxAsset, diag.BoundaryDomain),
			"LOAD[ID] 没有合成资产叠层可写入")
	}
	if len(img.RGBA) != img.LenBytes() || img.LenBytes() == 0 {
		return false, diag.Diag{}
	}
	pngBytes, err := encodePNGBytes(img)
	if err != nil {
		return false, diag.WithDetail(diag.Recoverable(diag.CodeGfxAsset, diag.BoundaryDomain),
			"LOAD[ID] 缩略图 PNG 编码失败: %v", err)
	}
	key := syntheticThumbKey(pngBytes)
	if d := c.overlay.Insert(key, pngBytes); d.Code != "" {
		return false, diag.WithDetail(diag.Recoverable(diag.CodeGfxAsset, diag.BoundaryDomain),
			"LOAD[ID] 缩略图写入合成资产叠层失败: %s", d.Error())
	}
	parsed := NormalizePath(id, nil, false)
	if state == nil {
		return false, diag.Diag{}
	}
	layer, ok := state.Layer(parsed.Path)
	if !ok {
		return false, diag.Diag{}
	}
	state.discardLayerText(layer)
	layer.Texture = TextureAssetRef(key)
	layer.surface, layer.scaleBase, layer.maskTransform = nil, TextureRef{}, 0
	layer.DisplayRect = nil
	layer.Kind.Size = &SizeU32{Width: img.Width, Height: img.Height}
	layer.Fill = nil
	layer.TextureStatus = LayerExecutableStatus()
	layer.RefreshStatus()
	state.visualRev++ // Reapplying a previously loaded key can still replace a layer.
	state.SetAssetSize(key, int(img.Width), int(img.Height))
	return true, diag.Diag{}
}

// encodePNGBytes 把 RGBA8 表面编码成 PNG（标准库，无额外依赖）。
func encodePNGBytes(img CapturedImage) ([]byte, error) {
	if img.Width == 0 || img.Height == 0 {
		return nil, fmt.Errorf("空图像")
	}
	rgba := image.NRGBA{Pix: img.RGBA, Stride: int(img.Width) * 4,
		Rect: image.Rect(0, 0, int(img.Width), int(img.Height))}
	var buf bytes.Buffer
	if err := png.Encode(&buf, &rgba); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ScaleSurfaceBilinear 把表面缩放到目标尺寸（双线性）。
//
// 官方 `CGACT[SIZE2]` 是真实 StretchRect；本内核的渲染器把缩放留到绘制时，
// 因此抓帧点必须补一次重采样，否则缩略图尺寸与官方存档里的 w/h 对不上。
func ScaleSurfaceBilinear(src *PixelSurface, width, height uint32) *PixelSurface {
	if src == nil || width == 0 || height == 0 {
		return nil
	}
	if src.Width == width && src.Height == height {
		return NewPixelSurface(width, height, src.RGBA)
	}
	srcImage := image.NewRGBA(image.Rect(0, 0, int(src.Width), int(src.Height)))
	copy(srcImage.Pix, src.RGBA)
	dst := image.NewRGBA(image.Rect(0, 0, int(width), int(height)))
	xdraw.BiLinear.Scale(dst, dst.Bounds(), srcImage, srcImage.Bounds(), xdraw.Src, nil)
	return &PixelSurface{Width: width, Height: height, RGBA: dst.Pix}
}

// syntheticThumbKey 是内容哈希键：同名资产必然同字节，渲染器缓存无需失效。
func syntheticThumbKey(pngBytes []byte) []byte {
	digest := sha256.Sum256(pngBytes)
	key := make([]byte, 0, len("__synth/thumb-.png")+16)
	key = append(key, "__synth/thumb-"...)
	key = append(key, hex.EncodeToString(digest[:8])...)
	key = append(key, ".png"...)
	return key
}

// intendedCaptureSize 返回抓帧表面尺寸：图层自身定过尺寸就用它，否则沿复制
// 链找上游层。
//
// 证据：官方 `CGACT[SIZE/SIZE2]` 是真实 StretchRect，层表面尺寸随之改变；
// `COPY2` 复制的是源**表面**（尺寸随源），`CG` 的 `SX/SY` 只对图层集有效。
// 语料链 `SLTEMP`（`SIZE2` 100×75）→ `SLTEMP2`（`COPY2` 落点）⇒ 缩略图
// 表面 = 100×75。
func intendedCaptureSize(state *GfxState, layer *Layer) *SizeU32 {
	usable := func(size *SizeU32) *SizeU32 {
		// 1×1 是 `FILE=""` 的占位尺寸，不代表用户声明的表面尺寸。
		if size != nil && (size.Width > 1 || size.Height > 1) {
			return size
		}
		return nil
	}
	if size := usable(layer.ImageSize()); size != nil {
		return size
	}
	texture := layer.Texture
	for depth := 0; depth < 8; depth++ {
		if texture.Kind != TextureKindSnapshot {
			break
		}
		// 与参考实现一致：这里**不**过滤可执行状态（`state.copies().rev().find`），
		// 尺寸沿链回溯属于静态结构，不关心该复制是否已执行。
		copyOp := findCopyByID(state, texture.CopyID)
		if copyOp == nil || copyOp.Source.Kind != CopySourceLayer {
			break
		}
		sourceLayer, ok := state.Layer(copyOp.Source.ID)
		if !ok {
			break
		}
		if size := usable(sourceLayer.ImageSize()); size != nil {
			return size
		}
		texture = sourceLayer.Texture
	}
	return nil
}

// findCopyByID 找某 ID 的复制项（不要求可执行）。
func findCopyByID(state *GfxState, id CopyID) *CopyOp {
	if state == nil {
		return nil
	}
	copies := state.Copies()
	for i := len(copies) - 1; i >= 0; i-- {
		if copies[i].ID == id {
			return &copies[i]
		}
	}
	return nil
}

// SharedCapture 是可在多 goroutine 间共享的捕获器包装
// （内核可能在泵线程抓、宿主在渲染线程给）。
type SharedCapture struct {
	mu sync.Mutex
	// inner 是宿主实现；nil = 不支持捕获（SAVE 缩略图块会被跳过并挂号）。
	inner GfxCapture
	// state 是内核侧抓帧器（nil = 未装配，只用 inner）。
	state *GfxCaptureState
}

// NewSharedCapture 建共享捕获器（宿主实现）。
func NewSharedCapture(inner GfxCapture) *SharedCapture { return &SharedCapture{inner: inner} }

// Set 换绑宿主实现。
func (s *SharedCapture) Set(inner GfxCapture) {
	s.mu.Lock()
	s.inner = inner
	s.mu.Unlock()
}

// SetState 换绑内核侧抓帧器。
func (s *SharedCapture) SetState(state *GfxCaptureState) {
	s.mu.Lock()
	s.state = state
	s.mu.Unlock()
}

// State 返回内核侧抓帧器（可能为 nil）。
func (s *SharedCapture) State() *GfxCaptureState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Capture 抓取指定图层的 RGBA8 像素与尺寸（既有接口形态）。
func (s *SharedCapture) Capture(id []byte) ([]byte, int, int, bool) {
	s.mu.Lock()
	inner := s.inner
	s.mu.Unlock()
	if inner == nil {
		return nil, 0, 0, false
	}
	return inner.Capture(id)
}

// SetSource 注入按需快照读回端口。
func (s *SharedCapture) SetSource(source SnapshotSource) {
	if state := s.State(); state != nil {
		state.SetSource(source)
	}
}

// SetEager 设置 eager 镜像。
func (s *SharedCapture) SetEager(eager bool) {
	if state := s.State(); state != nil {
		state.SetEager(eager)
	}
}

// SetLastScreen 记录上一帧呈现面。
func (s *SharedCapture) SetLastScreen(screen *PixelSurface) {
	if state := s.State(); state != nil {
		state.SetLastScreen(screen)
	}
}

// Observe 转发到内核侧抓帧器（未装配时返回 nil）。
func (s *SharedCapture) Observe(frame *GfxFrame) []CopyID {
	if state := s.State(); state != nil {
		return state.Observe(frame)
	}
	return nil
}

// InsertMirror 转发到内核侧抓帧器。
func (s *SharedCapture) InsertMirror(id CopyID, width, height uint32, rgba []byte) {
	if state := s.State(); state != nil {
		state.InsertMirror(id, width, height, rgba)
	}
}

// BuildImageBlock 用捕获结果组装官方图像块载荷。
//
// layout 为 nil 表示该容器版本没有取证过的图像布局 —— 此时**必须跳过**
// 缩略图块并挂号，不能猜一个布局写出去（官方会读不了这个块）。
func BuildImageBlock(img []byte, width, height int, layout *ImageLayout) ([]byte, bool) {
	if layout == nil || len(img) == 0 {
		return nil, false
	}
	return imageBlockEncode(width, height, img, *layout), true
}
