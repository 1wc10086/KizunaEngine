package rt

import (
	"image"
	"image/draw"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// YMV 图层影片帧的 CPU 物化（YMV[FILE]/YMV[FRAME] 的像素路径）。
//
// 官方 `YMV[FILE]` 在命令内把整份影片读进内存并**解混淆全部平面**（0x459094），
// 之后 `YMV[FRAME]` 只在这份缓冲上切段、把该帧两段 JPEG 解进同一个图层表面
// （0x45934c；alpha 标志 == 1 时灰度段作 alpha，0x4593f4/0x459964）。本文件按
// 这个形状实现：
//
//   - 容器**按资产缓存**（键 = YMV[FILE] 原字节），解析并解混淆全部平面只做一次；
//   - 每资产只保留**最近一帧**的 RGBA 表面（影片一次只显示一帧；306 帧全留会
//     让 400×300 影片占到上百 MB，与普通资产抢内存）；
//   - 帧号已在 gfx 侧钳位（applyYMV 的 clampFrame），这里对越界仍显式拒绝。
//
// 严格区分两条影片路径：YMV 是没有内嵌音轨的 Go 图层表面，与普通纹理一起
// 合成和上传。全屏 MOVIE 的容器音视频由宿主设备解码。
//
// 解码失败一律留可恢复诊断，不返回「黑帧」占位：那会把「资产损坏」伪装成
// 「画面就是黑的」，是最坏的一种静默。

// 影片解码诊断码（沿用 gfx. 前缀；与 gfx_diag.go 的码表同域）。
const (
	// gfxCodeMovieAsset 是影片资产缺失/非 YSMV/容器损坏。
	gfxCodeMovieAsset = "gfx.movie.asset"
	// gfxCodeMovieFrame 是帧号越界或该帧段区间不可读。
	gfxCodeMovieFrame = "gfx.movie.frame"
	// gfxCodeMovieDecode 是帧平面解码失败或尺寸为 0。
	gfxCodeMovieDecode = "gfx.movie.decode"
)

// ymvFrameEntry 是某资产最近一次解码成功的帧。
type ymvFrameEntry struct {
	frame uint32
	// surf 是已合成的 RGBA8 表面。解码结果只读复用：绘制期不改写源表面，
	// 图像加工（CGACT）自己 clone 后才写，所以同一帧重复解析返回同一指针
	// 是安全的（也是「播放期每帧只解一次」的实现方式）。
	surf *rsSurface
}

// ymvContainerSlot 是一个资产的常驻容器状态。
type ymvContainerSlot struct {
	// path 是命中的候选路径（诊断用；扩展名可能是补出来的）。
	path []byte
	// ymv 非 nil 表示容器已解析且全部平面已解混淆。
	ymv *format.DecryptedYmv
}

// ymvMovieDecoder 是 YMV 帧的按资产缓存。
//
// 生命周期与 GfxState 相同（会话内常驻）：容器解析结果、最近帧表面与一次性
// 诊断去重都在这里。
type ymvMovieDecoder struct {
	loader func(path []byte) ([]byte, bool)
	state  *GfxState

	containers map[string]*ymvContainerSlot
	// containerOrder 是容器缓存的 FIFO（换片时淘汰最旧的整份字节）。
	containerOrder []string
	containerBytes int

	frames map[string]*ymvFrameEntry
	// frameOrder 是帧表面的 FIFO（只保留少量资产最近使用的帧）。
	frameOrder []string
	frameBytes int

	// reported 是 (资产, 失败种类) 的一次性诊断去重。
	//
	// 为什么必须去重：影片坏掉/缺失时每个渲染帧都会再取一次纹理，若每帧
	// pushDiag，日志会被同一条消息刷屏（60fps 下每秒 60 条）。gfx 的帧诊断
	// 只在**本帧**内按 (code, cmd, detail) 合并，跨帧不去重，所以要在缓存层
	// 挡住。条目按资产数增长，上限 ymvMaxReported 防长跑无界。
	reported map[string]bool
}

const (
	// ymvMaxContainers 是常驻容器的上限。官方一次只挂一部影片；给 3 份是
	// 「换片瞬间新旧并存」的余量，再多就是浪费（单容器可达数 MB）。
	ymvMaxContainers = 3
	// ymvMaxFrameEntries 是最近帧表面的上限（每张都是整幅 RGBA）。
	ymvMaxFrameEntries = 6
	// Keep newer frames and their decoder cache independent of old clips.
	// One current film/frame can be larger than the budget; don't repeatedly
	// decode it just to satisfy a retained-cache limit.
	ymvContainerBudget = 48 << 20
	ymvFrameBudget     = 24 << 20
	// ymvMaxReported 是一次性诊断去重键的上限（防长跑无界增长）。
	ymvMaxReported = 512
)

func newYmvMovieDecoder(loader func(path []byte) ([]byte, bool), state *GfxState) *ymvMovieDecoder {
	return &ymvMovieDecoder{
		loader:     loader,
		state:      state,
		containers: map[string]*ymvContainerSlot{},
		frames:     map[string]*ymvFrameEntry{},
		reported:   map[string]bool{},
	}
}

// ymvSurface 解析 `TextureRef{Kind: Movie}` 的像素表面。
//
// frame 是 gfx 钳位后的帧号；正常播放路径不会越界，这里仍显式校验，
// 让「gfx 钳位失效」表现为诊断而不是画错帧。
func (g *GfxState) ymvSurface(loader func(path []byte) ([]byte, bool), asset []byte, frame uint32) *rsSurface {
	if len(asset) == 0 {
		return nil
	}
	if g.ymvDecode == nil {
		g.ymvDecode = newYmvMovieDecoder(loader, g)
	}
	// 会话在构造时提供 loader；测试可能换一个数据源，loader 变了就重建缓存
	// 的前置条件不成立（同一个 GfxState 未必同源）。这里只在 nil 时补装，
	// 不比较函数值（函数不可比较），语义是「首个调用者的 loader 生效」。
	return g.ymvDecode.surface(asset, frame)
}

// movieSurface 是合成器侧的取用入口（供 resolveTexture / samplerSurface）。
func (c *FrameComposer) movieSurface(tex TextureRef) *rsSurface {
	if len(tex.Asset) == 0 || c.state == nil {
		return nil
	}
	return c.state.ymvSurface(c.loader, tex.Asset, tex.Frame)
}

// surface 先查最近帧缓存，再解码。
func (d *ymvMovieDecoder) surface(asset []byte, frame uint32) *rsSurface {
	key := string(asset)
	if e := d.frames[key]; e != nil && e.frame == frame {
		return e.surf
	}
	slot := d.container(asset)
	if slot == nil || slot.ymv == nil {
		return nil
	}
	ymv := slot.ymv
	info := ymv.Info()
	if frame >= info.Frames {
		d.reportOnce(key, "frame", diag.WithDetail(diag.Recoverable(gfxCodeMovieFrame, diag.BoundaryDomain),
			"影片 `%s` 帧号 %d 越界(共 %d 帧;gfx 侧应已钳位)", displayKey(asset), frame, info.Frames))
		return nil
	}
	planes, ok := ymv.FramePlanes(frame)
	if !ok || len(planes.Color) == 0 {
		d.reportOnce(key, "frame", diag.WithDetail(diag.Recoverable(gfxCodeMovieFrame, diag.BoundaryDomain),
			"影片 `%s` 第 %d 帧段区间不可读", displayKey(asset), frame))
		return nil
	}
	surf, soft := decodeYmvFrame(planes.Color, planes.Alpha, frame)
	if surf == nil {
		if soft.Code == "" {
			soft = diag.WithDetail(diag.Recoverable(gfxCodeMovieDecode, diag.BoundaryDomain),
				"影片 `%s` 第 %d 帧解码失败", displayKey(asset), frame)
		}
		d.reportOnce(key, "decode", soft)
		return nil
	}
	if soft.Code != "" {
		// 颜色面可用、alpha 平面异常：留痕后照常出图（官方同样按「无 alpha」
		// 继续画，而不是整帧丢弃）。
		d.reportOnce(key, "alpha", soft)
	}
	d.putFrame(key, frame, surf)
	return surf
}

// putFrame 写入最近帧并做 FIFO 淘汰。
func (d *ymvMovieDecoder) putFrame(key string, frame uint32, surf *rsSurface) {
	if e := d.frames[key]; e != nil {
		d.frameBytes -= len(e.surf.pix)
		for i, old := range d.frameOrder {
			if old == key {
				copy(d.frameOrder[i:], d.frameOrder[i+1:])
				d.frameOrder = d.frameOrder[:len(d.frameOrder)-1]
				break
			}
		}
	}
	d.frameOrder = append(d.frameOrder, key)
	d.frameBytes += len(surf.pix)
	d.frames[key] = &ymvFrameEntry{frame: frame, surf: surf}
	for len(d.frameOrder) > 1 && (len(d.frames) > ymvMaxFrameEntries || d.frameBytes > ymvFrameBudget) {
		old := d.frameOrder[0]
		d.frameOrder[0] = ""
		d.frameOrder = d.frameOrder[1:]
		d.frameBytes -= len(d.frames[old].surf.pix)
		delete(d.frames, old)
	}
}

// container 取（并按需解析）资产的常驻容器。
//
// 候选序与 VM 侧 resolveMovieMeta **同口径**：`原字节` → `原字节 + ".ymv"`
// （语料两种写法都有：es_Sprite 显式带 `.ymv`，framework 的 `\SP.ANMV(sample2)`
// 由框架补）。
//
// 与 VM 的一处有意差别：VM 用**精确键**查找，命中非 YSMV 就停；本文件的
// loader 是会话的资产读取器（会按 yscfg 探测 `.png/.bmp/...`），于是同一基名
// 可能先命中一张海报 PNG。这里对「命中但不是 YSMV」**继续试下一个候选**，
// 全部失败才按第一个命中的文件报损坏 —— 否则会出现「VM 量到元数据、渲染端
// 却报资产损坏」的假分歧。
func (d *ymvMovieDecoder) container(asset []byte) *ymvContainerSlot {
	key := string(asset)
	if slot, ok := d.containers[key]; ok {
		return slot
	}
	candidates := [][]byte{
		append([]byte(nil), asset...),
		append(append([]byte(nil), asset...), ".ymv"...),
	}
	slot := &ymvContainerSlot{}
	var firstHit []byte
	var firstHitDiag diag.Diag
	for _, path := range candidates {
		bytes, ok := d.loader(path)
		if !ok {
			continue
		}
		if firstHit == nil {
			firstHit = append([]byte(nil), path...)
		}
		ymv, dg := format.ParseDecryptedYmv(bytes, string(path))
		if dg.Code == "" {
			slot.path, slot.ymv = append([]byte(nil), path...), ymv
			break
		}
		if firstHitDiag.Code == "" {
			firstHitDiag = dg
		}
	}
	switch {
	case slot.ymv != nil:
		// 已解析成功。
	case firstHit != nil:
		slot.path = firstHit
		d.reportOnce(key, "broken", diag.WithDetail(diag.Recoverable(gfxCodeMovieAsset, diag.BoundaryDomain),
			"`%s`:%s", displayKey(firstHit), firstHitDiag.Detail))
	default:
		d.reportOnce(key, "missing", diag.WithDetail(diag.Recoverable(gfxCodeMovieAsset, diag.BoundaryDomain),
			"影片资产缺失: %s", displayKey(asset)))
	}
	// 容器缓存做 FIFO 淘汰（坏/缺失槽位同样占位，避免反复读包）。
	d.containerOrder = append(d.containerOrder, key)
	d.containers[key] = slot
	if slot.ymv != nil {
		d.containerBytes += slot.ymv.ResidentBytes()
	}
	for len(d.containerOrder) > 1 && (len(d.containers) > ymvMaxContainers || d.containerBytes > ymvContainerBudget) {
		old := d.containerOrder[0]
		d.containerOrder[0] = ""
		d.containerOrder = d.containerOrder[1:]
		if clip := d.containers[old].ymv; clip != nil {
			d.containerBytes -= clip.ResidentBytes()
		}
		delete(d.containers, old)
	}
	return slot
}

// reportOnce 只在第一次上报某类失败（同资产同类失败跨帧不重复刷日志）。
func (d *ymvMovieDecoder) reportOnce(assetKey, kind string, dg diag.Diag) {
	if dg.Code == "" || d.state == nil {
		return
	}
	sig := assetKey + "\x00" + kind
	if d.reported[sig] {
		return
	}
	if len(d.reported) >= ymvMaxReported {
		// 上限到了不再新增键：宁可漏掉后面的重复消息，也不无界增长。
		d.state.pushDiag("YMV", dg)
		return
	}
	d.reported[sig] = true
	d.state.pushDiag("YMV", dg)
}

// decodeYmvFrame 解一帧的两段平面并合成 RGBA8。
//
// 返回 (surface, soft)：surface == nil 是硬失败（颜色面不可用）；soft 非空但
// surface 非空表示降级（alpha 平面尺寸/内容异常，按不透明继续）。
//
// 颜色平面按 JPEG/PNG/BMP 通用解码（官方样例是基线 JPEG；通用解码器不改变
// 合法数据的语义）。alpha 平面按**灰度**处理（官方 0x4593f4/0x459964 取灰度段
// 的亮度），尺寸与颜色平面不一致时不猜缩放，按不透明处理并留诊断。
func decodeYmvFrame(colorJPEG, alphaJPEG []byte, frame uint32) (*rsSurface, diag.Diag) {
	src, err := decodeImageBytes(colorJPEG)
	if err != nil {
		return nil, diag.WithDetail(diag.Recoverable(gfxCodeMovieDecode, diag.BoundaryDomain),
			"第 %d 帧颜色平面解码失败: %v", frame, err)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, diag.WithDetail(diag.Recoverable(gfxCodeMovieDecode, diag.BoundaryDomain),
			"第 %d 帧颜色平面尺寸为 0", frame)
	}
	// The mask changes alpha only; the JPEG color plane stays straight RGBA.
	rgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	drawNRGBA(rgba, src, b.Min)
	var soft diag.Diag
	if len(alphaJPEG) > 0 {
		luma, aw, ah, ok := decodeYmvAlpha(alphaJPEG)
		switch {
		case !ok:
			soft = diag.WithDetail(diag.Recoverable(gfxCodeMovieDecode, diag.BoundaryDomain),
				"第 %d 帧 alpha 平面解码失败;按不透明处理", frame)
		case aw != w || ah != h:
			soft = diag.WithDetail(diag.Recoverable(gfxCodeMovieDecode, diag.BoundaryDomain),
				"第 %d 帧 alpha 平面 %dx%d 与颜色平面 %dx%d 不一致;按不透明处理", frame, aw, ah, w, h)
		default:
			for i := 0; i < w*h; i++ {
				rgba.Pix[i*4+3] = luma[i]
			}
		}
	}
	return &rsSurface{w: w, h: h, pix: rgba.Pix, opaque: rgba.Opaque()}, soft
}

// decodeYmvAlpha 把 alpha 段解码成灰度亮度数组（长度 w*h）。
//
// 用标准库的灰度转换（BT.601 亮度），与参考实现的 `to_luma8` 同口径。
func decodeYmvAlpha(alphaJPEG []byte) (pix []byte, w, h int, ok bool) {
	img, err := decodeImageBytes(alphaJPEG)
	if err != nil {
		return nil, 0, 0, false
	}
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, 0, false
	}
	gray := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(gray, gray.Bounds(), img, b.Min, draw.Src)
	return gray.Pix, w, h, true
}
