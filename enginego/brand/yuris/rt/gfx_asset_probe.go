package rt

// 资产像素尺寸探测（CGINFO[SX/SY] 的数据源）。
//
// 为什么必须由运行核提供：图形状态机只存图层「矩形」（官方 +0x78/+0x7c），
// 图像层的矩形来自 `CG[FILE=…]` 装载成功后的纹理尺寸。内核不读文件（A2），
// 于是 `CGINFO[SX/SY]` 只能返回 0 + 一条诊断。而 ERIS 的按钮系统把
// `@BT.SX/SY` 直接从这条查询取，尺寸为 0 ⇒ 命中矩形退化成点 ⇒
// **所有按钮都点不动**（参考实现 DIV-GFX-024 记录的就是这个症状）。
//
// 参考做法（yu-rt::resolve_asset_size）：VM 按 yscfg 的扩展名序探测
// 候选路径，**只读文件头**解析宽高（PNG/BMP/GIF 在前 26 字节内，JPEG 走
// 段链到 SOF），结果按「基名」缓存（含 None，避免每条命令重复探测）。
// 本文件是它的逐条移植。

import (
	"bytes"
	"encoding/binary"
	"image"
	"io"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// assetSizeCacheKey 是缓存键：CG[FILE] 的**原始字节**（未加扩展名）。
type assetSizeCache = map[string]*SizeU32

// probeCandidatePaths 构造探测候选（与参考同序）。
//
// 参考 probe（yu-rt handlers/media_info.rs `resolve_asset_size`）的候选序是：
//
//  1. 已带扩展名的名字：先按原样一条；
//  2. 无扩展名：按工程 yscfg 的 image_ext_order 逐码补扩展名（码表按
//     **精确 500** 换代，见 ProbeOrderForVersion）；
//  3. 无扩展名时在尾部再补一次 `.webp`（通用扩展能力，不进码表）。
//
// .psb/.jxl/.avif 拼得出扩展名但本内核不解其字节：头部探测会失败，
// 于是回退整读再失败 —— 与参考「解不出尺寸 = None」同结论，不特判跳过，
// 避免码表与探测链两处各维护一份「哪些格式可解」。
func (v *Vm) probeCandidatePaths(key []byte) [][]byte {
	codes := v.tables.Boot.Config.ImageExtOrder
	hasExt := hasFileExtension(key)
	order := ProbeOrderForVersion(codes, v.tables.Boot.Yscm.Version)
	order = AppendWebpFallback(order, hasExt)
	out := make([][]byte, 0, len(order)+1)
	if hasExt {
		// 参考对已带扩展名的 key 也继续补码表候选（webp 追加被 has_ext
		// 拦住，但码表项照样试）。这里同样先原样、再码表序。
		out = append(out, key)
	}
	for _, f := range order {
		ext, ok := f.Extension()
		if !ok {
			continue
		}
		candidate := make([]byte, 0, len(key)+len(ext))
		candidate = append(candidate, key...)
		candidate = append(candidate, ext...)
		out = append(out, candidate)
	}
	return out
}

// resolveAssetSize 探测资产像素尺寸（结果缓存，缺失也缓存）。
//
// 返回值 ok=false 表示探测失败。调用方（CGINFO）据此回填 0×0 —— 官方对
// 「装载失败」的图层矩形就是 0，不是错误，所以这里**不**报诊断。
func (v *Vm) resolveAssetSize(key []byte) (uint32, uint32, bool) {
	if len(key) == 0 {
		return 0, 0, false
	}
	ck := string(key)
	if hit, ok := v.assetSizeCache[ck]; ok {
		if hit == nil {
			return 0, 0, false
		}
		return hit.Width, hit.Height, true
	}
	v.assetSizeCache[ck] = nil // 先占位：探测失败也缓存，避免热路径重复 IO
	var found *SizeU32
	for _, path := range v.probeCandidatePaths(key) {
		head, ok := v.openAssetPrefix(path, imageHeaderProbeBytes)
		if !ok {
			continue
		}
		w, h, ok := pixelSizeFromHeader(head)
		if !ok {
			// 前缀算不出尺寸（JPEG 段链过长/头部异常）：回退整读，行为与
			// 旧实现逐字节一致，只在能省的时候省（参考同策）。
			full, ok := v.openAssetBytes(path)
			if !ok {
				continue
			}
			w, h, ok = pixelSizeFromHeader(full)
			if !ok {
				continue
			}
		}
		size := SizeU32{Width: w, Height: h}
		found = &size
		break
	}
	if found != nil {
		v.assetSizeCache[ck] = found
		return found.Width, found.Height, true
	}
	return 0, 0, false
}

// imageHeaderProbeBytes 是头部探测窗口。PNG/BMP/GIF 的尺寸都在前 26 字节；
// JPEG 需要至少走到 SOF 段（实际文件里通常在前几百字节），窗口取 64KB
// 以覆盖绝大多数 SOF 位置，同时避免把 3MB 的立绘整读进来。
const imageHeaderProbeBytes = 64 << 10

// pixelSizeFromHeader 从图像字节（可只含头部）解析像素宽高。
//
// 分支顺序与参考实现逐条对齐（yu-rt/src/image.rs:16-59）：
//
//	YCG → YDG → PNG → WebP → BMP → GIF → JPEG
//
// YCG 必须排在最前：4.7x/4.8x 商业包把 `.png` 条目存成 YCG 容器（扩展名仍是
// `.png`，字节以 `YCG\0` 开头，见 yu-format/src/ycg.rs:1-13）。放后面会被
// 「已带扩展名」的候选路径先喂给标准库解码器而解不出尺寸。
//
// YDG 紧随其后：0.500 商业分支 `cgsys/**` 全是 `.ydg`，画布宽高在
// `+0x20/+0x22`（u16 LE），官方 FUN_00449a08 同址读取。缺这一支
// `CGINFO[SX/SY]` 对整代 UI 归零，按钮命中区退化成点。
//
// WebP 在 PNG 之后、BMP 之前（参考 image.rs 同序）：RIFF 容器三种载荷
// VP8 / VP8L / VP8X 都覆盖；`.webp` 是 v555 主线资产格式。
//
// 只覆盖上述格式；解不出返回 ok=false（调用方回退整读后重试一次）。
func pixelSizeFromHeader(data []byte) (uint32, uint32, bool) {
	if len(data) < 8 {
		return 0, 0, false
	}
	switch {
	case bytes.HasPrefix(data, format.YcgMagicBytes[:]):
		// YCG 头：+0x00 `YCG\0`、+0x04 width(u32 LE)、+0x08 height(u32 LE)。
		// 官方 0.479 FUN_004254e4 的 `cmp …,0x2000`：超过上限的头在
		// `CG[FILE]` 阶段就被拒，这里回填一个「看似可用」的尺寸会让图层矩形
		// 与命中区失真（image.rs:17-29）。
		if len(data) < 12 {
			return 0, 0, false
		}
		const ycgMaxDimension = 0x2000
		w := binary.LittleEndian.Uint32(data[4:8])
		h := binary.LittleEndian.Uint32(data[8:12])
		if w == 0 || h == 0 || w > ycgMaxDimension || h > ycgMaxDimension {
			return 0, 0, false
		}
		return w, h, true
	case len(data) >= 0x24 && bytes.HasPrefix(data[:12], format.YdgMagic[:]):
		// YDG 头：+0x20 画布宽(u16 LE)、+0x22 画布高(u16 LE)。上限 0x2000
		// 与 ParseYdg/官方读取路径同口径；尺寸不合法时不得回填「看似可用」的
		// 值（否则命中区与之失真）。
		//
		// 这里只按 12 字节魔数判（参考 image.rs 同款 `starts_with`），
		// 不能用 format.IsYdg：后者还要求 ≥0x34 帧表，而尺寸探测只需要头部，
		// 前缀 IO 可能只读到 64KB 以内但 0x24 之后的帧表尚未读全。
		w := uint32(binary.LittleEndian.Uint16(data[0x20:0x22]))
		h := uint32(binary.LittleEndian.Uint16(data[0x22:0x24]))
		if w == 0 || h == 0 || w > format.YdgMaxDimension || h > format.YdgMaxDimension {
			return 0, 0, false
		}
		return w, h, true
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		// IHDR 必须是第一个 chunk：+8 长度、+12 类型、+16 宽、+20 高。
		if len(data) < 24 || string(data[12:16]) != "IHDR" {
			return 0, 0, false
		}
		return binary.BigEndian.Uint32(data[16:20]), binary.BigEndian.Uint32(data[20:24]), true
	case len(data) >= 30 && bytes.HasPrefix(data, []byte("RIFF")):
		return webpSizeFromHeader(data)
	case bytes.HasPrefix(data, []byte("BM")):
		if len(data) < 26 {
			return 0, 0, false
		}
		// BITMAPINFOHEADER: +18 宽（i32，负数表示自上而下）、+22 高（i32）。
		w := int32(binary.LittleEndian.Uint32(data[18:22]))
		h := int32(binary.LittleEndian.Uint32(data[22:26]))
		if w < 0 {
			w = -w
		}
		if h < 0 {
			h = -h
		}
		if w == 0 || h == 0 {
			return 0, 0, false
		}
		return uint32(w), uint32(h), true
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		if len(data) < 10 {
			return 0, 0, false
		}
		return uint32(binary.LittleEndian.Uint16(data[6:8])), uint32(binary.LittleEndian.Uint16(data[8:10])), true
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8}):
		return jpegSize(data)
	case len(data) >= format.QoiHeaderBytes && format.IsQoi(data):
		// 独立 `.qoi`（0.500 扩展码 8）：宽高是 BE u32，判据与 DecodeQoi 一致。
		return format.QoiSize(data)
	}
	// 未命中上述格式才走标准库解码器兜底。YCG 已在上面的分支识别，不会走到这里；
	// 保留它是为了兼容 yscfg 探测序之外的公开格式（BMP/GIF/JPEG 之外的标准库格式）。
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		return uint32(cfg.Width), uint32(cfg.Height), true
	}
	return 0, 0, false
}

// webpSizeFromHeader 从 RIFF 容器头解析 WebP 画布尺寸。
//
// 三种载荷（参考 yu-rt/src/image.rs `webp_size`）：
//   - `VP8 `（有损）：payload 内帧标签 3 字节 + 起始码 `9D 01 2A` + w/h(u14)；
//   - `VP8L`（无损）：签名 `0x2F` + 14 位 `w-1` / 14 位 `h-1`；
//   - `VP8X`（扩展/动画）：画布 `w-1`/`h-1` 24 位 LE。
//
// 上限用 WebP 规范的 16383，**不复用** YCG/YDG 的 0x2000：8192 以上的
// 合法 WebP 会退化成「尺寸未知」。截断/非法一律 false，不猜。
func webpSizeFromHeader(data []byte) (uint32, uint32, bool) {
	if len(data) < 30 || !bytes.HasPrefix(data, []byte("RIFF")) ||
		string(data[8:12]) != "WEBP" {
		return 0, 0, false
	}
	chunk := string(data[12:16])
	var w, h uint32
	switch chunk {
	case "VP8 ":
		if data[23] != 0x9d || data[24] != 0x01 || data[25] != 0x2a {
			return 0, 0, false
		}
		w = uint32(binary.LittleEndian.Uint16(data[26:28]) & 0x3fff)
		h = uint32(binary.LittleEndian.Uint16(data[28:30]) & 0x3fff)
	case "VP8L":
		if data[20] != 0x2f {
			return 0, 0, false
		}
		bits := binary.LittleEndian.Uint32(data[21:25])
		w = (bits & 0x3fff) + 1
		h = ((bits >> 14) & 0x3fff) + 1
	case "VP8X":
		// VP8X 画布是 3 字节 LE：+24 w-1、+27 h-1；需要 30 字节。
		w = 1 + uint32(data[24]) + uint32(data[25])<<8 + uint32(data[26])<<16
		h = 1 + uint32(data[27]) + uint32(data[28])<<8 + uint32(data[29])<<16
	default:
		return 0, 0, false
	}
	// WebP 规范上限 16383（VP8/VP8L 的 14 位、VP8X 的 24 位）。
	const maxWebpDimension = 0x3fff
	if w == 0 || h == 0 || w > maxWebpDimension || h > maxWebpDimension {
		return 0, 0, false
	}
	return w, h, true
}

// jpegSize 走段链找到 SOFn（0xC0..0xCF，排除 C4/C8/CC）。
func jpegSize(data []byte) (uint32, uint32, bool) {
	r := bytes.NewReader(data)
	// 跳过 SOI。
	if _, err := r.Seek(2, io.SeekStart); err != nil {
		return 0, 0, false
	}
	for {
		var marker [2]byte
		if _, err := io.ReadFull(r, marker[:]); err != nil {
			return 0, 0, false
		}
		if marker[0] != 0xFF {
			return 0, 0, false
		}
		code := marker[1]
		// 无长度的独立标记（TEM/RSTn/SOI/EOI）。
		if code == 0x01 || (code >= 0xD0 && code <= 0xD8) {
			continue
		}
		if code == 0xD9 {
			return 0, 0, false
		}
		var lenBuf [2]byte
		if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
			return 0, 0, false
		}
		segLen := int(binary.BigEndian.Uint16(lenBuf[:]))
		if segLen < 2 {
			return 0, 0, false
		}
		if code >= 0xC0 && code <= 0xCF && code != 0xC4 && code != 0xC8 && code != 0xCC {
			// SOF: +2 精度、+3 高(u16)、+5 宽(u16)。
			var sof [5]byte
			if _, err := io.ReadFull(r, sof[:]); err != nil {
				return 0, 0, false
			}
			h := binary.BigEndian.Uint16(sof[1:3])
			w := binary.BigEndian.Uint16(sof[3:5])
			if w == 0 || h == 0 {
				return 0, 0, false
			}
			return uint32(w), uint32(h), true
		}
		if _, err := r.Seek(int64(segLen-2), io.SeekCurrent); err != nil {
			return 0, 0, false
		}
	}
}

// noteAssetSize 把探测结果注入图形状态机（CGINFO 的图层矩形来源）。
func (v *Vm) noteAssetSize(key []byte, w, h uint32) {
	if v.gfxHost == nil || len(key) == 0 {
		return
	}
	if n, ok := v.gfxHost.(interface {
		SetAssetSize(key []byte, width, height int)
	}); ok {
		n.SetAssetSize(key, int(w), int(h))
	}
}

// cginfoSlotNames 返回工程 ysc 里 CGINFO 的参数名序（槽序）。
//
// 这是**唯一**的槽号来源：槽序随引擎版本漂移，绝不能写死。表未装载
// （纯内核环境）时退回官方 0.495 声明序 cginfoParamNames（仅兜底）。
func (v *Vm) cginfoSlotNames() []string {
	if i := v.tables.Boot.Yscm.IndexOf("CGINFO"); i >= 0 {
		if decl := v.tables.Boot.Yscm.Command(i); decl != nil {
			names := make([]string, len(decl.Params))
			for k, p := range decl.Params {
				names[k] = p.Name
			}
			return names
		}
	}
	return cginfoParamNames
}

// queryAssetSizeFallback 是 CGINFO[SX/SY] 的回填入口：宿主报「尺寸未注入」
// 时由 VM 解析图像头、注入宿主、并重试一次查询。
func (v *Vm) queryAssetSizeFallback(id []byte, flags []string) (Value, diag.Diag, bool) {
	if len(id) == 0 || v.gfxHost == nil {
		return Value{}, diag.Diag{}, false
	}
	// 槽号一律按**工程 ysc 的参数名**解析，不能硬编码 0/1：不同引擎版本
	// （v494 ↔ 0.495）的 CGINFO 参数槽位会漂移，写死序号会取错键，
	// `CGINFO[SX/SY]` 回填静默失效。参考 handlers.rs:5008-5013 正是逐名
	// `params.iter().position(|p| p == want)`；本函数用同一张表
	// （fillCmd 也用它填 cmd.ParamNames）。
	names := v.cginfoSlotNames()
	mfileSlot := indexOfName(names, "MFILE")
	idSlot := indexOfName(names, "ID")
	// `IDNO`（0.4xx+ 的图层号后缀）缺失时退回 `NO`（0.2xx 同名语义），
	// 即参考的 `slot_of("IDNO").or_else(|| slot_of("NO"))`。
	idnoSlot := indexOfName(names, "IDNO")
	if idnoSlot < 0 {
		idnoSlot = indexOfName(names, "NO")
	}
	if mfileSlot < 0 || idSlot < 0 {
		// 与参考的 `if let (Some(mfile_slot), Some(id_slot)) = …` 一致：
		// 表里没有这两个参数名时**放弃整条回退**，既不猜 0 也不另报诊断
		// （保留宿主原本那条「尺寸未知」诊断，避免脚本里的 LET 被改写）。
		return Value{}, diag.Diag{}, false
	}
	// 参考拿到槽号后会用 `(id_slot, mfile_slot)` 组一条 ask 去问宿主
	// （handlers.rs:5014-5019）；本内核的 GraphicsHost 只按**字段名**查询
	// （QueryCGInfo(id, flags)，见 gfx_info.go:20 的「字段按名字解析」契约），
	// 没有「按槽位提问」的入口。因此槽号解析的产出就是上面那道守卫：
	// 表里没有 MFILE/ID ⇒ 整条回退不生效（与参考 `if let (Some(..), Some(..))`
	// 缺失时放弃回填同结论），而不是拿 0/1 去猜。
	//
	// 向宿主取 MFILE（图层的源文件名）；取不到说明该层没有资产来源。
	mfile, d := v.gfxHost.QueryCGInfo(id, []string{"MFILE"})
	if d.Code != "" || mfile.Kind != ValueStr || len(mfile.Str) == 0 {
		return Value{}, diag.Diag{}, false
	}
	w, h, ok := v.resolveAssetSize(mfile.Str)
	if !ok {
		// 资产不存在 ⇒ 官方图层矩形就是 0（不报错、不刷诊断）。
		v.noteAssetSize(mfile.Str, 0, 0)
		return IntValue(0), diag.Diag{}, true
	}
	v.noteAssetSize(mfile.Str, w, h)
	val, d2 := v.gfxHost.QueryCGInfo(id, flags)
	if d2.Code != "" {
		return IntValue(0), d2, true
	}
	return val, diag.Diag{}, true
}
