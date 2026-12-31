package rt

import (
	"bytes"
	"container/list"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"time"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"kizuna/enginego/brand/yuris/format"
)

// Check both dimensions and area before the decoder can allocate pixels.
func decodeImageBytes(data []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if !validLayerSurfaceSize(int64(cfg.Width), int64(cfg.Height)) {
		return nil, errorString("image exceeds the YU-RIS surface allocation limit")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// 解码资产缓存的上界。
//
// 资产图是静态字节，解码一次常驻是清单路径的性能前提（同一张背景/立绘会
// 反复出现几百帧）；但长时间游戏会换几十张 CG，未设界的 map 随游戏时长
// 线性增长。约束必须按**字节**而不是条目数：一张 1280×720 RGBA 解码后约
// 3.7MB，几十张就把内存吃光。
//
//	maxAssetCacheBytes 是像素字节预算（64MiB）；
//	maxAssetCacheEntries 是条目数硬闸（防止大量小图绕过字节预算）；
//	maxAssetMissEntries 是**负缓存**（缺失/损坏资产）条目上界。
const (
	maxAssetCacheBytes   = 64 << 20
	maxAssetCacheEntries = 256
	maxAssetMissEntries  = 4096
)

type errorString string

func (e errorString) Error() string { return string(e) }

// FrameComposer 是帧合成器。
type FrameComposer struct {
	state *GfxState
	// loader 是资产读取（session 提供；返回 nil = 资产不存在）。
	loader func(path []byte) ([]byte, bool)
	// cache 是解码后的**直.alpha（straight/NRGBA）**像素缓存（键 = 资产原始
	// 路径，值 = LRU 元素）。
	//
	// 关键：image.RGBA 的 Pix 是**预乘**语义（PNG 解码器写回的就是预乘值），
	// 直接当直.alpha 用会让半透明像素在混合时整体变暗。这里统一解码成 NRGBA
	// （直.alpha），解码/混合/采样/像素运算全链路口径一致。
	//
	// 上界 maxAssetCacheBytes/Entries：资产图解码一次常驻（同一张背景/立绘
	// 会反复出现几百帧），但长跑游戏会换几十张 CG，未设界的 map 会线性增长。
	// 超界时按 LRU 淘汰（资产图是静态的，代价只是重新解码）。
	cache map[string]*list.Element
	// cacheLRU 是解码缓存的 LRU 表（Front = 最近使用）；值的 pixels 是缓存
	// 实际持有的像素字节，键与 cache 一致。
	cacheLRU *list.List
	// cacheBytes 是当前缓存持有的像素字节数（用于 64MiB 预算）。
	cacheBytes int
	// snapCache 是**快照纹理**的栅格结果（COPY2 ID=:/W0/ 产生的整屏面）。
	//
	// 为什么必须在 Go 侧栅格化：宿主协议只拿到图层清单 + 纹理引用，Flutter
	// 不知道 YU-RIS 的 COPY/快照语义。标题界面正是先 COPY2 把主窗口拍成
	// CGS100 快照、再 CGEND 掉源层——不解析快照的话整屏是黑的（玩家看到
	// 的“一直加载”）。快照内容在 COPY 时刻冻结，跨帧不变，可以按 CopyID
	// 长期缓存；每帧只把不再存活的 id 剪掉。
	snapCache map[CopyID]*image.NRGBA
	// snapVisiting 防快照自引用/环（A 拍 B、B 再拍 A）导致无限递归。
	snapVisiting map[CopyID]bool
	// ---- Pass 执行器的持久缓存（见 frame_render.go）----
	// 负缓存：同一 VFS 会话里的缺失/损坏资产不会自行恢复。
	assetMiss map[string]struct{}

	// copiedSurfaces 是跨帧仍被图层引用的复制结果（按钮切片在后续帧继续显示，
	// 但复制命令只在源图变化时才重发；按 CopyID 保留到不再被引用）。
	copiedSurfaces map[CopyID]*rsSurface
	// snapSurf 是命令时刻屏幕快照的栅格结果（内容冻结，可按快照指针缓存）。
	snapSurf map[*ScreenSnapshot]*rsSurface
	// snapBusy 防快照自引用递归。
	snapBusy map[*ScreenSnapshot]bool
	// screenScratch 是屏幕表面的跨帧复用缓冲（见 frame_render.go 的屏幕 pass）。
	// 1280×720 一帧 3.7MB，若逐帧分配，60fps 下会用 GC 把渲染线程拖垮。
	screenScratch *rsSurface
	// Blits run serially, so scaled layers can share these bounded row indices.
	drawCols, maskCols []int
	// Retain live group buffers and redraw only when their inputs change.
	// The per-surface revision follows the pixels, including after a resize.
	groupScratch map[string]*rsSurface
	// lastFrameOrder 是最近一次合成帧的图像探测序（像素采样沿用同一口径）。
	lastFrameOrder []ImageFormat
	// opCache 仅缓存以不可变表面为基面的单输入加工，按活跃目标层保留最近结果。
	opCache map[string]imageCacheEntry
	// groupStamp 记录组离屏内容上一次的输入指纹（键 = 组 ID）。指纹相同且
	// 尺寸未变 ⇒ 组内容逐像素相同，可跳过清屏+重画（DIV-GFX-066「表面常驻」
	// 的 CPU 等价物）。指纹为 0 = 本帧不可复用。
	groupStamp map[string]uint64
	// reuse 是渲染侧复用计数器（诊断；见 TakeRenderReuseStats）。
	reuse RenderReuseStats
	// solidSurf 是 1×1 实色面的缓存（键 = RGBA）。见 frame_render 的
	// TextureKindSolidBlack1x1 分支：这些面内容不可变，可安全共享。
	solidSurf map[[4]uint8]*rsSurface
	// lastLayers 是最近一次合成时的图层快照索引（键 = 规范化路径）。
	//
	// 供 SAVE[ID] 的图层捕获按"层自身矩形"取像素：那里需要层的 ImageSize
	// 与纹理引用，而 GfxFrame 只在合成时拿得到（参考实现从 GfxState 直接读）。
	lastLayers map[string]*Layer
	// lastRev 和 lastWidth/lastHeight 标记上一次对宿主写出的位图。
	lastRev               uint64
	lastWidth, lastHeight int
	haveLast              bool
	// bakePhase 是可选的分段计时回调（诊断；nil = 零开销）。
	bakePhase func(phase string, elapsed time.Duration)
}

// NewFrameComposer 建合成器。
func NewFrameComposer(state *GfxState, loader func(path []byte) ([]byte, bool)) *FrameComposer {
	return &FrameComposer{
		state: state, loader: loader, cache: map[string]*list.Element{},
		cacheLRU:       list.New(),
		lastFrameOrder: state.config.ImageProbeOrder,
		snapCache:      map[CopyID]*image.NRGBA{}, snapVisiting: map[CopyID]bool{},
		copiedSurfaces: map[CopyID]*rsSurface{},
		assetMiss:      map[string]struct{}{},
		snapSurf:       map[*ScreenSnapshot]*rsSurface{}, snapBusy: map[*ScreenSnapshot]bool{},
		opCache:      make(map[string]imageCacheEntry),
		groupScratch: map[string]*rsSurface{},
		groupStamp:   map[string]uint64{},
		lastLayers:   map[string]*Layer{},
	}
}

// RenderReuseStats 是渲染侧「表面复用」计数器（诊断用；无像素语义）。
//
// 计数器在帧边界（renderFrame/PrepareDrawList）后由宿主用 TakeRenderReuseStats
// 取走并清零；计数只反映**省下的工作**，不改变输出。
type RenderReuseStats struct {
	// GroupHits/GroupMisses：组离屏内容因输入指纹未变而跳过重画的次数 /
	// 需要重画的次数。
	GroupHits, GroupMisses uint64
	// ImageHits/ImageMisses：单输入图像加工命中/未命中 opCache。
	ImageHits, ImageMisses uint64
	// CopyHits：COPY/COPY2 命中命令时刻冻结快照（未重新裁切）。
	CopyHits uint64
	// SnapshotHits：命令时刻屏幕快照命中已栅格化表面。
	SnapshotHits uint64
	// MergeInPlace：MERGE/MERGE2/XOR/AND/mask_alpha 在**独占**目标表面上
	// 原地写入（省下整幅克隆）。只计数省下的工作，不改变像素。
	MergeInPlace uint64
	// MergeClones：同一族因目标被别名/共享/scratch 而退回整幅克隆的次数。
	MergeClones uint64
	// MergeBytesSaved：MergeInPlace 省下的像素字节数（诊断用）。
	MergeBytesSaved uint64
}

// TakeRenderReuseStats 返回本窗口的复用计数并清零（调用方持有会话锁）。
func (c *FrameComposer) TakeRenderReuseStats() RenderReuseStats {
	s := c.reuse
	c.reuse = RenderReuseStats{}
	return s
}

// ResetRenderReuseStats 清零计数器（不返回）。
func (c *FrameComposer) ResetRenderReuseStats() { c.reuse = RenderReuseStats{} }

// decodeAsset normalizes straight alpha once. The RGBA surface and NRGBA
// view in each cache entry share the same immutable pixel allocation.
func (c *FrameComposer) decodeAsset(key string, data []byte) (*image.NRGBA, bool) {
	if entry := c.cachedAsset(key); entry != nil {
		return entry.img, true
	}
	var img *image.NRGBA
	switch {
	case format.IsYdg(data):
		var ok bool
		img, ok = decodeYdgAsset(data)
		if !ok {
			c.cacheMissSigned(key)
			return nil, false
		}
	case format.IsYcg(data):
		if len(data) < format.YcgHeaderBytes || !validLayerSurfaceSize(
			int64(format.U32At(data, 4)), int64(format.U32At(data, 8))) {
			c.cacheMissSigned(key)
			return nil, false
		}
		ycg, d := format.DecodeYcg(data, "asset")
		if d.Code != "" {
			c.cacheMissSigned(key)
			return nil, false
		}
		w, h := int(ycg.Width), int(ycg.Height)
		img = &image.NRGBA{Pix: ycg.Rgba, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	case format.IsQoi(data):
		// 0.500 扩展码 8 的独立 `.qoi`（无 YDG 容器）复用同一 QOI 解码器。
		// QOI 头只有 u32 宽高，帧表不参与，所以期望值直接取头内尺寸。
		w, h, ok := format.QoiSize(data)
		if !ok || !validLayerSurfaceSize(int64(w), int64(h)) {
			c.cacheMissSigned(key)
			return nil, false
		}
		q, d := format.DecodeQoi(data, uint16(w), uint16(h), "asset")
		if d.Code != "" {
			c.cacheMissSigned(key)
			return nil, false
		}
		img = &image.NRGBA{Pix: q.Rgba, Stride: int(w) * 4,
			Rect: image.Rect(0, 0, int(w), int(h))}
	default:
		// YU-RIS writes 32-bit BI_RGB BMPs whose spare byte is a real alpha
		// channel (or all zero, meaning the legacy opaque variant). The generic
		// decoder drops that channel, so the special reader owns this shape.
		if bmp, handled := format.DecodeBMP32(data); handled {
			if bmp == nil {
				// A recognized but invalid bitmap must not fall through to a
				// different reading of the same bytes.
				c.cacheMissSigned(key)
				return nil, false
			}
			img = bmp
			break
		}
		src, err := decodeImageBytes(data)
		if err != nil {
			c.cacheMissSigned(key)
			return nil, false
		}
		b := src.Bounds()
		if native, ok := src.(*image.NRGBA); ok && b.Min == (image.Point{}) && native.Stride == b.Dx()*4 {
			img = native
		} else {
			img = image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
			drawNRGBA(img, src, b.Min)
		}
	}
	c.storeAsset(key, img)
	return img, true
}

// decodeYdgAsset 解码 YDG 容器并把纵向瓦片拼回整图（直.alpha NRGBA）。
//
// 语义逐条对照参考 yu-render/core/src/texture.rs（is_ydg 分支）：
//   - 画布固定 `width × total_height`，瓦片按帧表顺序**纵向**累加 y 偏移；
//     这里的“帧”是按行切分的瓦片，不是动画帧。
//   - codec 0 = QOI 走 format.DecodeQoi（期望尺寸 = 帧表声明）；
//     codec 2 = WebP 走宿主解码器（与 `.webp` 资产同一路径）；
//     其它码显式失败（参考是 Err，不猜）。
//   - 每片解码后的宽/高必须与帧表一致；越过画布底边的部分裁掉
//     （参考 copy_h = min(piece.height, height - y)）。
//
// 返回的 NRGBA 直接持有新分配的整图缓冲，Stride = 4*width。
func decodeYdgAsset(data []byte) (*image.NRGBA, bool) {
	ydg, d := format.ParseYdg(data, "asset")
	if d.Code != "" {
		return nil, false
	}
	width, height := int(ydg.Width), int(ydg.Height)
	if !validLayerSurfaceSize(int64(width), int64(height)) {
		return nil, false
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	y := 0
	for index := range ydg.Frames {
		frame := &ydg.Frames[index]
		var piece *image.NRGBA
		switch frame.Codec {
		case format.YdgCodecQoi:
			q, d := format.DecodeQoi(frame.Bytes, ydg.Width, frame.Height, "asset")
			if d.Code != "" {
				return nil, false
			}
			piece = &image.NRGBA{Pix: q.Rgba, Stride: int(q.Width) * 4,
				Rect: image.Rect(0, 0, int(q.Width), int(q.Height))}
		case format.YdgCodecWebP:
			src, err := decodeImageBytes(frame.Bytes)
			if err != nil {
				return nil, false
			}
			b := src.Bounds()
			piece = image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
			drawNRGBA(piece, src, b.Min)
		default:
			// 参考 `YdgCodec::Other(code)` → Err("YDG 帧编码 N 未接入解码器")。
			return nil, false
		}
		pw, ph := piece.Bounds().Dx(), piece.Bounds().Dy()
		if pw != width || ph != int(frame.Height) {
			// 参考逐项比对 piece.width/height 与帧表；不一致即报错，
			// 不缩放到画布（缩放会把格式错误伪装成可显示结果）。
			return nil, false
		}
		copyH := ph
		if remain := height - y; copyH > remain {
			copyH = remain
		}
		if copyH <= 0 {
			y += ph
			continue
		}
		// 逐行整段拷贝：两侧都是 4 字节/像素的密排缓冲，宽度已校验相等。
		dst := img.Pix[y*img.Stride : (y+copyH)*img.Stride]
		src := piece.Pix[:copyH*piece.Stride]
		copy(dst, src)
		y += ph
	}
	return img, true
}

// Releasing a cache entry does not invalidate textures already referenced by
// a live layer, a COPY snapshot, or a pending texture upload.
type assetCacheEntry struct {
	key     string
	img     *image.NRGBA
	surface *rsSurface
	bytes   int
}

func (c *FrameComposer) cachedAsset(key string) *assetCacheEntry {
	if el := c.cache[key]; el != nil {
		c.cacheLRU.MoveToFront(el)
		return el.Value.(*assetCacheEntry)
	}
	return nil
}

func (c *FrameComposer) assetImage(key string) (*image.NRGBA, bool) {
	if entry := c.cachedAsset(key); entry != nil {
		return entry.img, true
	}
	return nil, false
}

func (c *FrameComposer) storeAsset(key string, img *image.NRGBA) {
	n := len(img.Pix)
	if n > maxAssetCacheBytes {
		return
	}
	for c.cacheBytes+n > maxAssetCacheBytes || len(c.cache) >= maxAssetCacheEntries {
		c.evictOldest()
	}
	s := &rsSurface{w: img.Bounds().Dx(), h: img.Bounds().Dy(), pix: img.Pix, opaque: img.Opaque()}
	// Decoded assets are immutable; every layer and snapshot may alias them
	// without a copy.
	s.markFrozen()
	c.cache[key] = c.cacheLRU.PushFront(&assetCacheEntry{key: key, img: img, surface: s, bytes: n})
	c.cacheBytes += n
}

func (c *FrameComposer) evictOldest() {
	el := c.cacheLRU.Back()
	if el == nil {
		return
	}
	c.cacheLRU.Remove(el)
	e := el.Value.(*assetCacheEntry)
	delete(c.cache, e.key)
	c.cacheBytes -= e.bytes
	if c.cacheBytes < 0 {
		c.cacheBytes = 0
	}
}

// cacheMissSigned 记录负缓存并设条目上界。
func (c *FrameComposer) cacheMissSigned(key string) {
	if c.assetMiss == nil {
		c.assetMiss = map[string]struct{}{}
	}
	if len(c.assetMiss) >= maxAssetMissEntries {
		clear(c.assetMiss)
	}
	c.assetMiss[key] = struct{}{}
}

// drawNRGBA 把任意 image.Image 逐像素写成直.alpha（NRGBA）。
//
// 不用 image/draw.Draw：它对 *image.RGBA 目标走预乘快路径，对 NRGBA 目标虽
// 然正确但每条像素都要走通用 At()/Set() 接口。这里按具体源类型走直.alpha
// 转换，避免 NRGBA↔RGBA 往返中的精度损失（At() 返回的 color.RGBA 是预乘值，
// 直接写进 NRGBA 会二次预乘）。
func drawNRGBA(dst *image.NRGBA, src image.Image, sp image.Point) {
	b := src.Bounds()
	for y := 0; y < dst.Bounds().Dy(); y++ {
		for x := 0; x < dst.Bounds().Dx(); x++ {
			sx, sy := sp.X+x, sp.Y+y
			if sx < b.Min.X || sx >= b.Max.X || sy < b.Min.Y || sy >= b.Max.Y {
				continue
			}
			i := dst.PixOffset(x, y)
			switch s := src.(type) {
			case *image.NRGBA:
				si := s.PixOffset(sx, sy)
				copy(dst.Pix[i:i+4], s.Pix[si:si+4])
			case *image.RGBA:
				si := s.PixOffset(sx, sy)
				r, g, bl, a := s.Pix[si], s.Pix[si+1], s.Pix[si+2], s.Pix[si+3]
				if a == 0 {
					dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = 0, 0, 0, 0
				} else if a == 255 {
					dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = r, g, bl, 255
				} else {
					// 预乘 → 直.alpha：v = premul * 255 / a（四舍五入）。
					dst.Pix[i] = byte((uint32(r)*255 + uint32(a)/2) / uint32(a))
					dst.Pix[i+1] = byte((uint32(g)*255 + uint32(a)/2) / uint32(a))
					dst.Pix[i+2] = byte((uint32(bl)*255 + uint32(a)/2) / uint32(a))
					dst.Pix[i+3] = a
				}
			case *image.Gray:
				si := s.PixOffset(sx, sy)
				v := s.Pix[si]
				dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = v, v, v, 255
			case *image.YCbCr:
				// JPEG：标准库解码成 YCbCr；走 color 模型转 NRGBA（与
				// image/draw 的 NRGBA 目标同口径，无 sRGB 线性化）。
				r, g, bl, a := src.At(sx, sy).RGBA()
				dst.Pix[i] = byte(r >> 8)
				dst.Pix[i+1] = byte(g >> 8)
				dst.Pix[i+2] = byte(bl >> 8)
				dst.Pix[i+3] = byte(a >> 8)
			default:
				r, g, bl, a := src.At(sx, sy).RGBA()
				if a == 0 {
					dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = 0, 0, 0, 0
				} else {
					// RGBA supplies 16-bit premultiplied channels. Divide at
					// that precision, including alpha values below one byte.
					dst.Pix[i] = byte((r*255 + a/2) / a)
					dst.Pix[i+1] = byte((g*255 + a/2) / a)
					dst.Pix[i+2] = byte((bl*255 + a/2) / a)
					dst.Pix[i+3] = byte(a >> 8)
				}
			}
		}
	}
}

// Compose 把图层帧合成到 dst（BGRA，帧宽高对齐）。返回是否成功。
// Compose 把图层帧合成到 dst（BGRA，帧宽高对齐）。返回是否成功。
//
// 旧实现直接遍历 frame.Layers，忽略 Passes：COPY/图像加工/组离屏/转场
// 全部丢失，表现为进游戏后一直黑屏。现在交给 frame_render.go 的 Pass
// 执行器，语义与参考 soft 后端一致。
func (c *FrameComposer) Compose(frame *GfxFrame, dst []byte) bool {
	return c.renderFrame(frame, dst)
}

// ComposeDirty 只在确知像素和画布宽高都不变时跳过写入；rev=0 不参与判重。
// 返回 (是否写了 dst, 是否成功)。dirty=false 时宿主必须保留上次的位图。
func (c *FrameComposer) ComposeDirty(frame *GfxFrame, dst []byte, rev uint64) (bool, bool) {
	return c.composeDirty(frame, dst, rev, false)
}

// ComposeForced 用于宿主切回位图、或更换会话绘制的覆盖层。
func (c *FrameComposer) ComposeForced(frame *GfxFrame, dst []byte, rev uint64) (bool, bool) {
	return c.composeDirty(frame, dst, rev, true)
}

func (c *FrameComposer) composeDirty(frame *GfxFrame, dst []byte, rev uint64, force bool) (bool, bool) {
	w, h := frame.Width, frame.Height
	if w <= 0 || h <= 0 || len(dst)/4/w < h {
		return false, false
	}
	// 交换宽高时总字节数可能不变，仍然需要重绘。
	if !force && rev != 0 && c.haveLast && c.lastRev == rev && c.lastWidth == w && c.lastHeight == h {
		return false, true
	}
	ok := c.renderFrame(frame, dst)
	if ok {
		c.lastRev = rev
		c.lastWidth, c.lastHeight = w, h
		c.haveLast = true
	}
	return ok, ok
}

// snapshotImage 把一张命令时刻的屏幕快照栅格成整屏 RGBA。
//
// 快照里保存的是**当时完整的图层状态**（layerSnapshot 的深拷贝），所以即使
// 源图层随后被 CGEND 删除，也能按快照内容重建画面。快照内的快照纹理递归
// 解析（深度由 snapVisiting 截断），这是 YU-RIS 标题/存档界面常见的
// "先拍主窗口，再拿快照当背景"用法。
func (c *FrameComposer) snapshotImage(frame *GfxFrame, id CopyID) (*image.NRGBA, bool) {
	if img, ok := c.snapCache[id]; ok {
		return img, true
	}
	snap := frame.ScreenSnapshots[id]
	if snap == nil {
		return nil, false
	}
	// 自引用/环：返回失败而不是递归到栈溢出。快照内容本身已经冻结，
	// 有限深度的环只可能来自畸形脚本。
	if c.snapVisiting[id] {
		return nil, false
	}
	c.snapVisiting[id] = true
	defer delete(c.snapVisiting, id)

	w, h := frame.Width, frame.Height
	if w <= 0 || h <= 0 {
		return nil, false
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	// 快照底色 = 采集时的清屏色，按**直.alpha RGBA** 顺序写入（旧实现误用
	// BGR 逆序填 image.RGBA，使快照贴回后整体偏红/偏蓝）。
	bg := frame.Clear
	// 清屏透明时快照贴回不应留下底色（保持全透明）；其余情况按直通写入，
	// 非不透明清屏色由后续混合公式决定结果（画布是直.alpha）。
	if bg[3] != 0 {
		for i := 0; i+3 < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = bg[0], bg[1], bg[2], bg[3]
		}
	}
	for _, lp := range snap.Layers {
		if lp == nil {
			continue
		}
		// 值拷贝：snap 是冻结状态，渲染过程不得回写共享图层。
		layer := *lp
		if !layer.Visible {
			continue
		}
		if layer.Fill != nil {
			c.fillLayer(img, &layer, layer.Fill)
			continue
		}
		switch layer.Texture.Kind {
		case TextureKindAsset:
			if len(layer.Texture.Asset) == 0 {
				continue
			}
			// 优先借用缓存的直.alpha 像素（视图，不复制）；未命中时
			// 解码并落缓存。
			if src, ok := c.assetImage(string(layer.Texture.Asset)); ok {
				c.blitLayer(img, src, &layer)
				continue
			}
			data, ok := c.loader(layer.Texture.Asset)
			if !ok {
				continue
			}
			src, ok := c.decodeAsset(string(layer.Texture.Asset), data)
			if !ok {
				continue
			}
			c.blitLayer(img, src, &layer)
		case TextureKindSnapshot:
			if sub, ok := c.snapshotImage(frame, layer.Texture.CopyID); ok {
				c.blitLayer(img, sub, &layer)
			}
		}
	}
	c.snapCache[id] = img
	return img, true
}

// layerDrawSize 返回图层绘制尺寸（像素）。
//
// 优先 ImageSize（引擎 +0x78/+0x7c 的绘制目标尺寸）；缺省用纹理自然尺寸。
func layerDrawSize(layer *Layer, naturalW, naturalH int) (int, int) {
	dw, dh := naturalW, naturalH
	if s := layer.ImageSize(); s != nil {
		if s.Width > 0 {
			dw = int(s.Width)
		}
		if s.Height > 0 {
			dh = int(s.Height)
		}
	}
	if dw <= 0 {
		dw = 1
	}
	if dh <= 0 {
		dh = 1
	}
	return dw, dh
}

// fillLayer 把图层实色表面（Fill）铺到画布（缩放 + alpha + 混合模式）。
func (c *FrameComposer) fillLayer(dst *image.NRGBA, layer *Layer, fill *[4]uint8) {
	dw, dh := layerDrawSize(layer, 1, 1)
	ox := int(roundHalf(layer.Transform.X))
	oy := int(roundHalf(layer.Transform.Y))
	canvasW := dst.Bounds().Dx()
	canvasH := dst.Bounds().Dy()
	alpha := int32(layer.Alpha)
	if alpha > 256 {
		alpha = 256
	}
	if alpha < 0 {
		alpha = 0
	}
	if fill[3] == 0 || alpha == 0 {
		return
	}
	// 源像素保持**直通** alpha（= fill.a）；层 alpha 由 blendPixel 的
	// layerAlpha 参数统一折入，不能先乘进 src 再乘一次（旧实现会二次衰减）。
	src := []byte{fill[0], fill[1], fill[2], fill[3]}
	for y := 0; y < dh; y++ {
		cy := oy + y
		if cy < 0 || cy >= canvasH {
			continue
		}
		outRow := cy*dst.Stride + ox*4
		for x := 0; x < dw; x++ {
			cx := ox + x
			if cx < 0 || cx >= canvasW {
				continue
			}
			di := outRow + (cx-ox)*4
			if di+3 >= len(dst.Pix) {
				continue
			}
			blendPixel(dst.Pix, di, src, 0, alpha, layer.Blend)
		}
	}
}

// blitLayer 把一个图层叠到画布（缩放 + alpha + 混合模式）。
func (c *FrameComposer) blitLayer(dst *image.NRGBA, src *image.NRGBA, layer *Layer) {
	dw, dh := layerDrawSize(layer, src.Bounds().Dx(), src.Bounds().Dy())
	ox := int(roundHalf(layer.Transform.X))
	oy := int(roundHalf(layer.Transform.Y))
	canvasW := dst.Bounds().Dx()
	canvasH := dst.Bounds().Dy()
	alpha := int32(layer.Alpha)
	if alpha > 256 {
		alpha = 256
	}
	if alpha < 0 {
		alpha = 0
	}
	mode := layer.Blend
	for y := 0; y < dh; y++ {
		cy := oy + y
		if cy < 0 || cy >= canvasH {
			continue
		}
		sy := y * src.Bounds().Dy() / dh
		outRow := cy*dst.Stride + ox*4
		srcRow := (src.Bounds().Min.Y + sy) * src.Stride
		for x := 0; x < dw; x++ {
			cx := ox + x
			if cx < 0 || cx >= canvasW {
				continue
			}
			sx := x * src.Bounds().Dx() / dw
			si := srcRow + (src.Bounds().Min.X+sx)*4
			di := outRow + (cx-ox)*4
			if di+3 >= len(dst.Pix) || si+3 >= len(src.Pix) {
				continue
			}
			blendPixel(dst.Pix, di, src.Pix, si, alpha, mode)
		}
	}
}

// blendPixel 按官方 D3D9 固定管线混合一个像素（直.alpha 输入/输出）。
//
// 公式逐条取自参考 crates/yu-render/soft/src/render.rs:2636-2772
// （`blend_pixel_with_stage`，官方 0.495 FUN_00414ba4 的 D3D 状态表）：
//   - 片元 alpha a = 纹理 alpha × 层 A（这里 layerAlpha 已折进 src[si+3]）；
//   - alpha 通道源项是 a²（未启用 SEPARATEALPHABLENDENABLE ⇒ 复用 RGB 因子）；
//   - stage0/stage1 归约：MODE 0/1 → T；MODE 2/5/6/9 → T·A；
//     MODE 3/7 → T·A + (1 − C.a)；MODE 4/8/10..18 官方无 case ⇒ 通常路径；
//   - 混合在 f64 域求和后一次性四舍五入写回（分项取整会差 1 LSB）。
//
// 引擎 A 0..256；dst 为不透明画布（背景已填充），最终 alpha 强制 255。
func blendPixel(dst []byte, di int, src []byte, si int, layerAlpha int32, mode BlendMode) {
	if layerAlpha <= 0 {
		return
	}
	a8 := int32(src[si+3]) * layerAlpha / 256
	if a8 <= 0 {
		return
	}
	r, g, b, a := blendPixelRGBA(int32(dst[di]), int32(dst[di+1]), int32(dst[di+2]), int32(dst[di+3]),
		int32(src[si]), int32(src[si+1]), int32(src[si+2]), a8, layerAlpha, mode)
	dst[di], dst[di+1], dst[di+2], dst[di+3] = r, g, b, a
}

// blendPixelRGBA 是官方 D3D9 固定管线混合的**唯一**公式实现，供 Compose
// 位图路径（blendPixel）与 Pass 执行器（blendRGB）共用。
//
// 逐条取自参考 crates/yu-render/soft/src/render.rs:2636-2772
// （`blend_pixel_with_stage`；官方 0.495 FUN_00414ba4 的 D3D 状态表）：
//   - a = 片元 alpha（纹理 alpha × 层 A），layer = 层 A/255；
//   - alpha 通道源项是 a²（未启用 SEPARATEALPHABLENDENABLE ⇒ 复用 RGB 因子）；
//   - stage0/stage1 归约：MODE 0/1 → T；MODE 5 → T·layer·a；MODE 3/7 →
//     T·layer·a + (1 − a)；MODE 2/6/9 → T·layer。
//   - 先在 f64 域求和，再一次性四舍五入写回（分项取整会差 1 LSB）。
//
// 返回直.alpha RGBA 四字节。
func blendPixelRGBA(dr, dg, db, da, sr, sg, sb, a8, layerAlpha int32, mode BlendMode) (byte, byte, byte, byte) {
	return blendPixelWithStage(dr, dg, db, da, sr, sg, sb, a8, layerAlpha, mode, false)
}

// Screen transitions use shader RGB, which bypasses fixed-function color
// modulation; the destination blend equation is otherwise the same.
func blendPixelWithStage(dr, dg, db, da, sr, sg, sb, a8, layerAlpha int32, mode BlendMode, shader bool) (byte, byte, byte, byte) {
	q := func(v float64) byte {
		i := int32(v + 0.5)
		if i < 0 {
			i = 0
		}
		if i > 255 {
			i = 255
		}
		return byte(i)
	}
	a := float64(a8) / 255.0
	layer := float64(layerAlpha) / 255.0
	inv := 1.0 - a
	fsr := float64(sr) / 255.0
	fsg := float64(sg) / 255.0
	fsb := float64(sb) / 255.0
	fdr := float64(dr)
	fdg := float64(dg)
	fdb := float64(db)
	fda := float64(da)
	// stage0/stage1 归约后的源色（0..255），先量化对齐 GPU shader 的 round。
	var s0, s1, s2 float64
	if shader {
		s0, s1, s2 = fsr, fsg, fsb
	} else {
		switch mode.EngineEffective() {
		case BlendNormal, BlendAdd:
			s0, s1, s2 = fsr, fsg, fsb
		case BlendScreen:
			// Stage 1 mixes the source with black using the current alpha.
			// Omitting it screens even the transparent rectangle of a flare.
			s0, s1, s2 = fsr*layer*a, fsg*layer*a, fsb*layer*a
		case BlendMultiply, BlendDarken:
			s0 = fsr*layer*a + inv
			s1 = fsg*layer*a + inv
			s2 = fsb*layer*a + inv
		default:
			s0, s1, s2 = fsr*layer, fsg*layer, fsb*layer
		}
	}
	s0 = float64(q(s0 * 255.0))
	s1 = float64(q(s1 * 255.0))
	s2 = float64(q(s2 * 255.0))
	var or_, og, ob, oa byte
	switch mode.EngineEffective() {
	case BlendNormal:
		or_ = q(s0*a + fdr*inv)
		og = q(s1*a + fdg*inv)
		ob = q(s2*a + fdb*inv)
		oa = q(a*a*255.0 + fda*inv)
	case BlendAdd:
		or_ = q(s0*a + fdr)
		og = q(s1*a + fdg)
		ob = q(s2*a + fdb)
		oa = q(a*a*255.0 + fda)
	case BlendSubtract:
		or_ = q(fdr - s0*a)
		og = q(fdg - s1*a)
		ob = q(fdb - s2*a)
		oa = q(fda - a*a*255.0)
	case BlendMultiply:
		or_ = q(fdr * s0 / 255.0)
		og = q(fdg * s1 / 255.0)
		ob = q(fdb * s2 / 255.0)
		oa = q(fda * a)
	case BlendScreen:
		or_ = q(s0 + fdr - s0*fdr/255.0)
		og = q(s1 + fdg - s1*fdg/255.0)
		ob = q(s2 + fdb - s2*fdb/255.0)
		oa = q(a*(1.0-fda/255.0)*255.0 + fda)
	case BlendLighten:
		or_ = q(float64(maxI32(int32(s0), int32(fdr))))
		og = q(float64(maxI32(int32(s1), int32(fdg))))
		ob = q(float64(maxI32(int32(s2), int32(fdb))))
		oa = q(float64(maxI32(int32(a*255.0), int32(fda))))
	case BlendDarken:
		or_ = q(float64(minI32(int32(s0), int32(fdr))))
		og = q(float64(minI32(int32(s1), int32(fdg))))
		ob = q(float64(minI32(int32(s2), int32(fdb))))
		oa = q(float64(minI32(int32(a*255.0), int32(fda))))
	case BlendDifference:
		// 官方无实现（EngineEffective 归一到 Normal），不会走到；保留手册口径。
		or_ = q(float64(absI32(int32(s0) - int32(fdr))))
		og = q(float64(absI32(int32(s1) - int32(fdg))))
		ob = q(float64(absI32(int32(s2) - int32(fdb))))
		oa = q(float64(absI32(int32(a*255.0) - int32(fda))))
	case BlendExclusion:
		or_ = q(s0 + fdr - 2.0*s0*fdr/255.0)
		og = q(s1 + fdg - 2.0*s1*fdg/255.0)
		ob = q(s2 + fdb - 2.0*s2*fdb/255.0)
		oa = q(a*255.0*(1.0-fda/255.0) + fda*(1.0-a))
	default:
		or_ = q(s0*a + fdr*inv)
		og = q(s1*a + fdg*inv)
		ob = q(s2*a + fdb*inv)
		oa = q(a*a*255.0 + fda*inv)
	}
	return or_, og, ob, oa
}

func clamp255(v int32) int32 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

func absI32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func maxI32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func minI32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

func clearRGBA(img *image.RGBA) {
	for i := range img.Pix {
		img.Pix[i] = 0
	}
}
