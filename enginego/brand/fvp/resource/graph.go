package resource

import "fmt"

// GraphBuffLoadKind 照 graph_buff.rs GraphBuffLoadKind，决定快照恢复走哪条解码路径。
type GraphBuffLoadKind uint8

const (
	GraphLoadUnknown    GraphBuffLoadKind = iota // Unknown=0
	GraphLoadTexture                             // Texture=1，普通 24/32 位 NVSG
	GraphLoadMask                                // Mask=2，8 位掩码
	GraphLoadGaijiGlyph                          // GaijiGlyph=3，1 位外字
	GraphLoadRawRGBA                             // RawRGBA=4，内存 RGBA (文本/视频面)
)

// GraphBuff 是单个图槽 (graph_buff.rs GraphBuff 的逻辑子集)。
// Generation 是单调递增的脏计数：任何像素变更 (替换图、套色调、CopyRect、Unload) 都 +1，
// session 的 GPU 缓存以 (槽 id, Generation) 判断是否重传；Dirty 是同义的 bool 镜像。
// R/G/B 是色调存值 (100=中性)：SetColorTone 按 Rust 钳到 [0,200] 后存入，负值会被钳掉，
// 故字段 int16 只是容纳脚本原值时的不溢出，并不保留负数语义。
// DisplayW/H 对应 Rust display_width/height：普通 NVSG 图等于 Width/Height，
// 仅文本面等逻辑尺寸 != 像素尺寸时不同，0 表示回落 Width/Height (get_display_width 语义)。
type GraphBuff struct {
	Image                                 *Image
	Path                                  string
	OffsetX, OffsetY, U, V, Width, Height uint16
	Typ                                   uint16 // TextureType 原始值，普通图片为 TextureUnknown
	Tile                                  int16
	R, G, B                               int16
	Generation                            uint64
	Dirty                                 bool
	DisplayW, DisplayH                    uint16
	Ready                                 bool
	LoadKind                              GraphBuffLoadKind
	sharedImage                           bool
	overlaid                              bool
}

// NewGraphBuff 返回空槽 (R/G/B=0，未加载)。
func NewGraphBuff() *GraphBuff { return &GraphBuff{} }

// MarkDirty 递增 Generation 并置 Dirty (Rust mark_dirty)。
func (g *GraphBuff) MarkDirty() {
	if g == nil {
		return
	}
	g.Generation++
	g.Dirty = true
}

// ClearDirty 只清 Dirty 镜像，不动 Generation (已上 GPU 后由 session 调用)。
func (g *GraphBuff) ClearDirty() {
	if g != nil {
		g.Dirty = false
	}
}

// DisplayWidth 即 Rust get_display_width：DisplayW 非零用之，否则 Width。
func (g *GraphBuff) DisplayWidth() int {
	if g == nil {
		return 0
	}
	if g.DisplayW != 0 {
		return int(g.DisplayW)
	}
	return int(g.Width)
}

// DisplayHeight 同 DisplayWidth 的高度版。
func (g *GraphBuff) DisplayHeight() int {
	if g == nil {
		return 0
	}
	if g.DisplayH != 0 {
		return int(g.DisplayH)
	}
	return int(g.Height)
}

// ImageSize 返回当前像素尺寸 (无图时回落到 Width/Height 头字段)。
func (g *GraphBuff) ImageSize() (int, int) {
	if g == nil {
		return 0, 0
	}
	if g.Image != nil {
		return g.Image.Width, g.Image.Height
	}
	return int(g.Width), int(g.Height)
}

// LoadFromVFS 从 VFS 读 path 并解码：NVSG 时把头部的 w/h/offset/u/v/typ 填入对应字段
// (照 load_texture 的尺寸语义，Multi32Bit 单图拒绝，因它不是 is_picture)；
// 普通 PNG/JPEG/GIF/BMP/TGA 则用图片自身尺寸，Typ=TextureUnknown。解码失败不改动现槽。
func (g *GraphBuff) LoadFromVFS(vfs *VFS, path string) error {
	loaded, err := vfs.loadGraph(path)
	if err != nil {
		return err
	}
	generation := g.Generation
	*g = loaded
	g.Path = path
	g.Generation = generation
	g.MarkDirty()
	return nil
}

// LoadFromBytes 同 LoadFromVFS 但字节已在手 (照 graph_buff.rs load_texture(file_name, buff))。
func (g *GraphBuff) LoadFromBytes(path string, data []byte) error {
	if g == nil {
		return fmt.Errorf("resource: nil GraphBuff for %q", path)
	}
	var img *Image
	var meta GraphBuff
	if IsNVSGData(data) {
		nt, err := parseNVSG(path, data)
		if err != nil {
			return err
		}
		if nt.Typ == TextureMulti32Bit {
			return fmt.Errorf("resource: %q: Multi32Bit is not a single graph texture", path)
		}
		f0, err := nt.GetTexture(0)
		if err != nil {
			return err
		}
		img = f0
		meta.Width, meta.Height = nt.Width, nt.Height
		meta.OffsetX, meta.OffsetY = nt.OffsetX, nt.OffsetY
		meta.U, meta.V = nt.U, nt.V
		meta.Typ = uint16(nt.Typ)
		switch nt.Typ {
		case TextureSingle8Bit:
			meta.LoadKind = GraphLoadMask
		case TextureSingle1Bit:
			meta.LoadKind = GraphLoadGaijiGlyph
		default:
			meta.LoadKind = GraphLoadTexture
		}
	} else {
		im, err := DecodeImage(path, data)
		if err != nil {
			return err
		}
		img = im
		if im.Width > 0xFFFF || im.Height > 0xFFFF {
			return fmt.Errorf("resource: %q: image %dx%d exceeds u16 header range", path, im.Width, im.Height)
		}
		meta.Width, meta.Height = uint16(im.Width), uint16(im.Height)
		meta.Typ = uint16(TextureUnknown)
		meta.LoadKind = GraphLoadTexture
	}
	g.Image = img
	g.sharedImage, g.overlaid = false, false
	g.Path = path
	g.Width, g.Height = meta.Width, meta.Height
	g.OffsetX, g.OffsetY = meta.OffsetX, meta.OffsetY
	g.U, g.V = meta.U, meta.V
	g.Typ = meta.Typ
	g.LoadKind = meta.LoadKind
	g.DisplayW, g.DisplayH = meta.Width, meta.Height
	g.Tile = 0
	g.R, g.G, g.B = 100, 100, 100
	g.Ready = true
	g.MarkDirty()
	return nil
}

// LoadFromImage 把已解码图片装入槽 (RawRGBA，文本面/视频面用；Display 尺寸默认等于像素尺寸)。
func (g *GraphBuff) LoadFromImage(img *Image) {
	// 像素缓冲必须与尺寸一致：Rust 的 RawRgba 载入先校验长度，否则后续
	// CopyRect/套色调会按 Width*Height 越界切片。坏图按未装载处理。
	if img == nil || img.Width <= 0 || img.Height <= 0 || len(img.RGBA) < img.Width*img.Height*4 {
		g.Unload()
		return
	}
	g.Image = img
	g.sharedImage, g.overlaid = false, false
	g.Path = ""
	g.Width, g.Height = clampU16(img.Width), clampU16(img.Height)
	g.DisplayW, g.DisplayH = g.Width, g.Height
	g.OffsetX, g.OffsetY, g.U, g.V = 0, 0, 0, 0
	g.Typ = uint16(TextureUnknown)
	g.LoadKind = GraphLoadRawRGBA
	g.R, g.G, g.B = 100, 100, 100
	g.Ready = true
	g.MarkDirty()
}

// SetDisplaySize 设置逻辑显示尺寸 (像素尺寸不变)，供文本面等不等比情形。
func (g *GraphBuff) SetDisplaySize(w, h int) {
	g.DisplayW, g.DisplayH = clampU16(w), clampU16(h)
}

// Unload 清槽：图/路径/头字段全归零并 bump Generation (照 Rust unload；
// R/G/B 按 Rust 保留不重置)。
func (g *GraphBuff) Unload() {
	if g == nil {
		return
	}
	g.Image = nil
	g.sharedImage, g.overlaid = false, false
	g.Ready = false
	g.Path = ""
	g.OffsetX, g.OffsetY, g.Width, g.Height = 0, 0, 0, 0
	g.DisplayW, g.DisplayH = 0, 0
	g.U, g.V = 0, 0
	g.Typ = 0
	g.LoadKind = GraphLoadUnknown
	g.MarkDirty()
}

func clampU16(v int) uint16 {
	if v < 0 {
		return 0
	}
	if v > 0xFFFF {
		return 0xFFFF
	}
	return uint16(v)
}

// SetColorTone 照 graph_buff.rs set_color_tone：未就绪直接返回 (不存值)；
// (100,100,100) 只存值不改像素、不 bump；否则钳到 [0,200]，逐像素套用并存钳后值、bump。
// 像素公式在 Rust 预乘图上是 darken: C*adj/100，brighten: min(A, C+A*(adj-100)/255) 且再钳到 A；
// 本包 Image 是直通图，把上限 A 换成 255 并去掉钳 A (等价的直通版本)，累积作用于当前像素
// (重复调用会叠加，与 Rust 相同——快照恢复靠重解码后只播一次)。
func (g *GraphBuff) SetColorTone(r, gg, b int32) {
	if g == nil || !g.Ready || g.Image == nil {
		return
	}
	// 掩码/外字不是 RGBA 纹理：Rust 在 as_mut_rgba8() 失败时直接返回，
	// 连色调存值都不写（graph_buff.rs set_color_tone）。
	if g.LoadKind == GraphLoadMask || g.LoadKind == GraphLoadGaijiGlyph {
		return
	}
	if r == 100 && gg == 100 && b == 100 {
		g.R, g.G, g.B = 100, 100, 100
		return
	}
	adjR, adjG, adjB := clampTone(r), clampTone(gg), clampTone(b)
	g.ownPixels()
	applyToneStraight(g.Image, adjR, adjG, adjB)
	g.R, g.G, g.B = int16(adjR), int16(adjG), int16(adjB)
	g.MarkDirty()
}

// Cached decodes are immutable. A color transform or Parts blit takes a
// private copy once, so loading the same asset into two slots remains isolated.
func (g *GraphBuff) ownPixels() {
	if g.sharedImage {
		img := *g.Image
		img.RGBA = append([]byte(nil), img.RGBA...)
		g.Image, g.sharedImage = &img, false
	}
}

func clampTone(v int32) int32 {
	if v < 0 {
		return 0
	}
	if v > 200 {
		return 200
	}
	return v
}

// applyToneStraight 对直通 RGBA 逐通道套色调 (adj 已钳 [0,200])。
func applyToneStraight(img *Image, rAdj, gAdj, bAdj int32) {
	if img == nil {
		return
	}
	// Rust 在预乘图上算 darken: C*adj/100、brighten: min(A, C+A*(adj-100)/255)，
	// 再把通道钳到 A。换算回直通通道 (C = 预乘值/A) 后：
	//   darken  仍是 C*adj/100；
	//   brighten 是 min(1, C + (adj-100)/255)，与 A 无关，即 0..255 下加 (adj-100)。
	// 所以这里不能照抄字面上的 (255-C)*(adj-100)/100，那既不是预乘版本也不是它的直通等价。
	applyOne := func(c uint8, adj int32) uint8 {
		if adj == 100 {
			return c
		}
		ci := int32(c)
		if adj < 100 {
			v := ci * adj / 100
			if v > 255 {
				v = 255
			}
			return uint8(v)
		}
		v := ci + (adj - 100)
		if v > 255 {
			v = 255
		}
		return uint8(v)
	}
	for i := 0; i+3 < len(img.RGBA); i += 4 {
		img.RGBA[i+0] = applyOne(img.RGBA[i+0], rAdj)
		img.RGBA[i+1] = applyOne(img.RGBA[i+1], gAdj)
		img.RGBA[i+2] = applyOne(img.RGBA[i+2], bAdj)
	}
}

// CopyRect 把 src 的 (srcX,srcY,srcW,srcH) 覆盖式 (非混合) 拷进 dst 的 (dstX,dstY)，
// 源/目标双侧裁剪，dstX/dstY 可负 (Parts 叠加路径，照 copy_rect_clipped)。
// 任一图为空则无操作；拷入后 dst.MarkDirty。
func (g *GraphBuff) CopyRect(dst *GraphBuff, srcX, srcY, srcW, srcH, dstX, dstY int) {
	copyRectClipped(g, dst, srcX, srcY, srcW, srcH, dstX, dstY)
}

// CopyRect 是 CopyRect 的包级函数形式，参数顺序同 Rust copy_rect_clipped(src, ..., dest, ...)。
func CopyRect(src, dst *GraphBuff, srcX, srcY, srcW, srcH, dstX, dstY int) {
	copyRectClipped(src, dst, srcX, srcY, srcW, srcH, dstX, dstY)
}

func copyRectClipped(src, dst *GraphBuff, srcX, srcY, srcW, srcH, dstX, dstY int) {
	if src == nil || dst == nil || src.Image == nil || dst.Image == nil || srcW <= 0 || srcH <= 0 {
		return
	}
	sw, sh := src.Image.Width, src.Image.Height
	dw, dh := dst.Image.Width, dst.Image.Height
	// 目标矩形与 dst bounds 求交，再反推源起点 (copy_rect_clipped 的 cx0/sx0 算法)。
	cx0 := maxInt(dstX, 0)
	cy0 := maxInt(dstY, 0)
	cx1 := minInt(dstX+srcW, dw)
	cy1 := minInt(dstY+srcH, dh)
	if cx1 <= cx0 || cy1 <= cy0 {
		return
	}
	sx0 := srcX + (cx0 - dstX)
	sy0 := srcY + (cy0 - dstY)
	copyW, copyH := cx1-cx0, cy1-cy0
	// 源侧再裁一次 (Rust 假定源矩形合法，这里额外保护)。
	if sx0 < 0 {
		cx0 += -sx0
		copyW -= -sx0
		sx0 = 0
	}
	if sy0 < 0 {
		cy0 += -sy0
		copyH -= -sy0
		sy0 = 0
	}
	if sx0+copyW > sw {
		copyW = sw - sx0
	}
	if sy0+copyH > sh {
		copyH = sh - sy0
	}
	if copyW <= 0 || copyH <= 0 {
		return
	}
	dst.ownPixels()
	dst.overlaid = true
	for y := 0; y < copyH; y++ {
		so := ((sy0+y)*sw + sx0) * 4
		do := ((cy0+y)*dw + cx0) * 4
		copy(dst.Image.RGBA[do:do+copyW*4], src.Image.RGBA[so:so+copyW*4])
	}
	dst.MarkDirty()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// GraphSnapshot 是单槽快照 (graph_buff.rs GraphBuffSnapshotV1 的路径版子集)：
// 只存路径+头部矩形+色调，恢复时经 VFS 重解码再放一次色调 (Rust apply_snapshot_v1 的路径分支)；
// 内存图 (RawRGBA/Parts 叠加) 的内嵌像素不在此列，session 如需请另行处理，本包不保存。
type GraphSnapshot struct {
	Path             string
	U, V, W, H       uint16
	OffsetX, OffsetY uint16
	R, G, B          int16
	// 以下字段照 GraphBuffSnapshotV1：路径图恢复时按 Kind 重载再重放色调；
	// 内存图 (文本面/视频面/合成覆盖，无路径) 的像素只能随快照整体带走。
	TextureReady       bool
	DisplayW, DisplayH uint16
	LoadKind           GraphBuffLoadKind
	RGBA               []byte
}

// CloneHeader 返回当前槽的 GraphSnapshot。
// 像素只在没有 Path 时随快照带走：路径图照原引擎从资源重建并重放色调，
// 这样存档不随图库膨胀 (Rust capture_snapshot_with_id 的
// `path.is_empty() || cpu_overlaid` 条件；Go 侧未区分 cpu_overlaid，
// 部件叠加面通常本就无路径，先按无路径近似)。
func (g *GraphBuff) CloneHeader() GraphSnapshot {
	if g == nil {
		return GraphSnapshot{}
	}
	snap := GraphSnapshot{
		Path: g.Path, U: g.U, V: g.V, W: g.Width, H: g.Height,
		OffsetX: g.OffsetX, OffsetY: g.OffsetY, R: g.R, G: g.G, B: g.B,
		TextureReady: g.Ready, DisplayW: clampU16(g.DisplayWidth()), DisplayH: clampU16(g.DisplayHeight()),
		LoadKind: g.LoadKind,
	}
	if (g.Path == "" || g.overlaid) && g.Image != nil {
		snap.RGBA = append([]byte(nil), g.Image.RGBA...)
	}
	return snap
}

// CaptureSnapshot 是 CloneHeader 的别名 (快照命名统一)。
func (g *GraphBuff) CaptureSnapshot() GraphSnapshot { return g.CloneHeader() }

// ApplySnapshot 照 apply_snapshot_v1：先整体 unload，再恢复色调存值；
// 有 Path 且无内嵌像素时从 VFS 重载并重放一次色调 (原引擎 sub_429190 语义)；
// 有内嵌像素时按 RawRGBA 装回并恢复头字段/显示尺寸/装载类别。
// 重载失败时槽被清空并返回错误给 session 记录 (图内容丢失，调用方需知晓)。
func (g *GraphBuff) ApplySnapshot(snap GraphSnapshot, vfs *VFS) error {
	g.Unload()
	g.R, g.G, g.B = snap.R, snap.G, snap.B

	if snap.Path != "" && snap.RGBA == nil {
		if err := g.LoadFromVFS(vfs, snap.Path); err != nil {
			g.Unload()
			g.R, g.G, g.B = snap.R, snap.G, snap.B
			return err
		}
		// 路径分支不覆盖文件头尺寸 (Rust 信任文件)；重载后 R/G/B 是 100，需重放色调。
		g.SetColorTone(int32(snap.R), int32(snap.G), int32(snap.B))
		return nil
	}

	if snap.RGBA != nil {
		img := &Image{Width: int(snap.W), Height: int(snap.H), RGBA: append([]byte(nil), snap.RGBA...)}
		g.LoadFromImage(img)
		g.overlaid = snap.Path != ""
		g.DisplayW, g.DisplayH = snap.DisplayW, snap.DisplayH
		g.OffsetX, g.OffsetY = snap.OffsetX, snap.OffsetY
		g.U, g.V = snap.U, snap.V
		g.Path = snap.Path
		g.Ready = snap.TextureReady
		g.LoadKind = snap.LoadKind
		g.MarkDirty()
	}
	return nil
}

// GraphSlots 是图槽数组 (非 psx 的 Graphs = [GraphBuff; 4096]，由 session 传 count)。
type GraphSlots struct {
	Slots []*GraphBuff
}

// NewGraphSlots 建 count 个空槽；count<=0 时按 Rust 默认 4096。
func NewGraphSlots(count int) *GraphSlots {
	if count <= 0 {
		count = 4096
	}
	s := &GraphSlots{Slots: make([]*GraphBuff, count)}
	slots := make([]GraphBuff, count)
	for i := range slots {
		s.Slots[i] = &slots[i]
	}
	return s
}

// Len 返回槽数。
func (s *GraphSlots) Len() int {
	if s == nil {
		return 0
	}
	return len(s.Slots)
}

// Get 返回 id 的槽，越界 nil。槽在建时即分配，故结果总可直接 LoadFromVFS 等原地使用。
func (s *GraphSlots) Get(id int) *GraphBuff {
	if s == nil || id < 0 || id >= len(s.Slots) {
		return nil
	}
	if s.Slots[id] == nil {
		s.Slots[id] = NewGraphBuff()
	}
	return s.Slots[id]
}

// Clear 把所有槽 Unload (保留分配)。
func (s *GraphSlots) Clear() {
	if s == nil {
		return
	}
	for _, g := range s.Slots {
		if g != nil {
			g.Unload()
		}
	}
}

// CaptureSnapshot 返回与槽下标对齐的快照数组 (空槽为零值)。
func (s *GraphSlots) CaptureSnapshot() []GraphSnapshot {
	if s == nil {
		return nil
	}
	out := make([]GraphSnapshot, len(s.Slots))
	for i, g := range s.Slots {
		out[i] = g.CloneHeader()
	}
	return out
}

// ApplySnapshot 按下标逐槽恢复：单槽失败仅清空该槽并继续，最终返回第一个错误 (供 session 记录)。
func (s *GraphSlots) ApplySnapshot(snaps []GraphSnapshot, vfs *VFS) error {
	if s == nil {
		return nil
	}
	s.Clear()
	var firstErr error
	for i, snap := range snaps {
		if i >= len(s.Slots) {
			break
		}
		if err := s.Slots[i].ApplySnapshot(snap, vfs); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
