package format

import (
	"strconv"

	"kizuna/enginego/brand/yuris/diag"
)

// YDG（YU-RIS Dynamic Graphic）容器与内置 QOI 瓦片解码。
//
// 逐条对照参考 yu-format/src/ydg.rs。0.500 商业分支（<v500-relirium>）的
// UI/CG 主力格式：`cgsys/**` 全是 `.ydg`。缺这一层时 `CG[FILE=...]` 的
// 探测链找不到任何图，整屏按钮/提示缺失。
//
// 布局（官方 0.500 实测，构建 0,500,0,0）：
//
//	+0x00 char[4] "YDG\0"
//	+0x04 char[8] "YU-RIS\0\0"
//	+0x0C u32     版本/调度值（样本恒 100）
//	+0x10 u32     头长（样本恒 0x30；帧表从 +0x34 起，不在头长处）
//	+0x14 u32     文件字节数
//	+0x18 u32     保留（0）
//	+0x1C u32     保留（0）
//	+0x20 u16     画布宽
//	+0x22 u16     画布高（= 各帧高之和）
//	+0x24 u32     保留（0）
//	+0x28 u32     保留（0）
//	+0x2C u32     保留（0）
//	+0x30 u32     帧数（官方上限 16）
//	+0x34 帧表[帧数]，每项 16 字节：
//	  +0x00 u32 帧数据偏移（相对文件头）
//	  +0x04 u32 帧数据字节数
//	  +0x08 u8  编码码：0 = QOI；2 = WebP（样本外，走宿主解码）
//	  +0x09 u8  保留
//	  +0x0A u16 帧高
//
// 帧在画布上**纵向堆叠**（偏移累加帧高）；这里的“帧”是按行切分的**瓦片**，
// 不是动画帧（实测 1920×1080 标题背景 = 4×1920×270）。解码方要把所有瓦片
// 拼回整图，不能只取第 0 片。
//
// 本文件只做容器解析与 QOI 解码（纯字节进、结构出，不碰 IO）；WebP 瓦片由
// 持有数据源的 rt 侧用标准解码器解码后拼图（与 `.webp` 资产同一路径）。

// YdgMagic 是 12 字节文件魔数前缀。
var YdgMagic = [12]byte{'Y', 'D', 'G', 0, 'Y', 'U', '-', 'R', 'I', 'S', 0, 0}

const (
	// YdgFrameTable 是帧表起点（帧数之后）。
	YdgFrameTable = 0x34
	// YdgFrameEntryBytes 是单个帧表项的字节数。
	YdgFrameEntryBytes = 16
	// YdgMaxFrames 是官方帧数上限（`uVar8 < 0x11`）。
	YdgMaxFrames = 16
	// YdgMaxDimension 是官方画布宽/高上限（`0x2000 < w/h` 拒绝）。
	YdgMaxDimension = 0x2000
)

// YdgCodec 是帧编码码。未取证的码按原值保留（0/2 之外的值不等于“未知格式”
// 的合法语义，只用于诊断与显式失败）。
type YdgCodec uint8

const (
	// YdgCodecQoi 是码 0：QOI（Quiet OK Image）。
	YdgCodecQoi YdgCodec = 0
	// YdgCodecWebP 是码 2：WebP（官方走 libwebp；宿主解码整帧）。
	YdgCodecWebP YdgCodec = 2
)

// YdgCodecFromByte 解析帧表里的编码码；0/2 之外的码原样保留。
func YdgCodecFromByte(code uint8) YdgCodec { return YdgCodec(code) }

// YdgFrame 是一个瓦片（借用原文件字节）。
type YdgFrame struct {
	Codec  YdgCodec
	Height uint16
	// Offset/Length 是帧表声明的原始偏移与长度（诊断用）。
	Offset uint32
	Length uint32
	// Bytes 是已按 offset/length 切片的帧数据。
	Bytes []byte
}

// Ydg 是已解析的 YDG 容器。
type Ydg struct {
	Width uint16
	// Height 是画布总高（= Σ 帧高）。
	Height uint16
	Frames []YdgFrame
}

// IsYdg 报告字节是否为 YDG（按 12 字节前缀判断，不做扩展名猜测）。
func IsYdg(bytes []byte) bool {
	if len(bytes) < YdgFrameTable {
		return false
	}
	for i := range YdgMagic {
		if bytes[i] != YdgMagic[i] {
			return false
		}
	}
	return true
}

// ParseYdg 解析头部与帧表（不检查编码是否支持）。
//
// 所有长度/偏移一律按无符号求（uint64），不先转 int：32 位目标上
// `u32 → int` 会变负，`end > len` 之类的闸门就会失真（参考实现的 usize
// checked_add 语义恒为无符号）。
func ParseYdg(bytes []byte, origin string) (*Ydg, diag.Diag) {
	if !IsYdg(bytes) {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeMagic, diag.BoundaryFormat),
			"YDG 魔数不匹配")
	}
	u16At := func(off int) (uint16, diag.Diag) {
		if off < 0 || off+2 > len(bytes) {
			return 0, Truncated(origin, off+2, len(bytes), "YDG 头")
		}
		return U16At(bytes, off), diag.Diag{}
	}
	u32At := func(off int) (uint32, diag.Diag) {
		if off < 0 || off+4 > len(bytes) {
			return 0, Truncated(origin, off+4, len(bytes), "YDG 头")
		}
		return U32At(bytes, off), diag.Diag{}
	}
	width, d := u16At(0x20)
	if d.Code != "" {
		return nil, d
	}
	height, d := u16At(0x22)
	if d.Code != "" {
		return nil, d
	}
	if width == 0 || height == 0 || width > YdgMaxDimension || height > YdgMaxDimension {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat),
			"YDG 画布非法: %dx%d", width, height)
	}
	fileSize, d := u32At(0x14)
	if d.Code != "" {
		return nil, d
	}
	if uint64(fileSize) > uint64(len(bytes)) {
		return nil, Count(origin, 0, "YDG 头声明 "+strconv.FormatUint(uint64(fileSize), 10)+
			" 字节，实际 "+strconv.FormatUint(uint64(len(bytes)), 10))
	}
	count, d := u32At(0x30)
	if d.Code != "" {
		return nil, d
	}
	if count == 0 || count > YdgMaxFrames {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat),
			"YDG 帧数非法: %d", count)
	}
	frames := make([]YdgFrame, 0, int(count))
	var totalHeight uint64
	for i := 0; i < int(count); i++ {
		base := YdgFrameTable + i*YdgFrameEntryBytes
		offset, d := u32At(base)
		if d.Code != "" {
			return nil, d
		}
		length, d := u32At(base + 4)
		if d.Code != "" {
			return nil, d
		}
		if base+8 >= len(bytes) {
			return nil, Truncated(origin, base+9, len(bytes), "YDG 帧表")
		}
		codec := YdgCodecFromByte(bytes[base+8])
		frameHeight, d := u16At(base + 0x0A)
		if d.Code != "" {
			return nil, d
		}
		if frameHeight == 0 {
			return nil, diag.WithDetail(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat),
				"YDG 帧 %d 高度为 0", i)
		}
		end := uint64(offset) + uint64(length)
		if end < uint64(offset) {
			return nil, diag.WithDetail(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat),
				"YDG 帧 %d 长度溢出", i)
		}
		if end > uint64(len(bytes)) {
			return nil, diag.WithDetail(diag.Fatal(diag.CodeCount, diag.BoundaryFormat),
				"YDG 帧 %d 越过文件尾: %#x+%#x > %d", i, offset, length, len(bytes))
		}
		totalHeight += uint64(frameHeight)
		frames = append(frames, YdgFrame{
			Codec:  codec,
			Height: frameHeight,
			Offset: offset,
			Length: length,
			Bytes:  bytes[int(offset):int(end)],
		})
	}
	if totalHeight != uint64(height) {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCount, diag.BoundaryFormat),
			"YDG 画布高 %d != 帧高之和 %d", height, totalHeight)
	}
	return &Ydg{Width: width, Height: height, Frames: frames}, diag.Diag{}
}

const (
	// QoiMagic 是 4 字节魔数 "qoif"。
	QoiMagic = "qoif"
	// QoiHeaderBytes 是 QOI 文件头字节数（魔数 4 + 宽 4 + 高 4 + 通道 1 + 色彩空间 1）。
	QoiHeaderBytes = 14
	// QoiMaxDimension 是 QOI 尺寸上限（参考 decode_qoi 的 0x2000）。
	QoiMaxDimension = 0x2000
	// qoiMaxPixels 是参考 decode_qoi 的像素数硬上限（64M）。
	qoiMaxPixels = 64 * 1024 * 1024
)

// QoiImage 是 QOI 解码结果（RGBA8，首行在上）。
type QoiImage struct {
	Width  uint32
	Height uint32
	Rgba   []byte
}

// IsQoi 报告字节是否以 QOI 魔数开头。
func IsQoi(bytes []byte) bool {
	return len(bytes) >= 4 && bytes[0] == 'q' && bytes[1] == 'o' && bytes[2] == 'i' && bytes[3] == 'f'
}

// QoiSize 只读 QOI 头里的宽高（不解码像素）。
//
// 判据与 DecodeQoi 一致：宽高为 0 或超过 0x2000 视为不可用；
// 头不足 QoiHeaderBytes 返回 false。0.500 的独立 `.qoi`（扩展码 8）
// 与 YDG 瓦片共用这套上限。
func QoiSize(bytes []byte) (uint32, uint32, bool) {
	if len(bytes) < QoiHeaderBytes || !IsQoi(bytes) {
		return 0, 0, false
	}
	w := uint32(bytes[4])<<24 | uint32(bytes[5])<<16 | uint32(bytes[6])<<8 | uint32(bytes[7])
	h := uint32(bytes[8])<<24 | uint32(bytes[9])<<16 | uint32(bytes[10])<<8 | uint32(bytes[11])
	if w == 0 || h == 0 || w > QoiMaxDimension || h > QoiMaxDimension {
		return 0, 0, false
	}
	return w, h, true
}

// qoiIndex 计算颜色索引槽位（QOI 规范的哈希）。
func qoiIndex(px [4]byte) int {
	return (int(px[0])*3 + int(px[1])*5 + int(px[2])*7 + int(px[3])*11) % 64
}

// DecodeQoi 解码一帧 QOI。
//
// expectW/expectH 是 YDG 帧表声明的（画布宽、帧高）；QOI 自带头必须逐项一致
// （官方 FUN_00449a08 把帧高写入工作项，解码器按帧高推进目标行）。
// 输出按 QOI 规范给 RGBA（与 Texture 契约一致）；官方 FUN_0044c670 输出
// B,G,R,A，像素值同源，只是通道序按本内核契约重排。
func DecodeQoi(bytes []byte, expectW, expectH uint16, origin string) (QoiImage, diag.Diag) {
	var out QoiImage
	if len(bytes) < 22 || !IsQoi(bytes) {
		return out, diag.WithDetail(diag.Fatal(diag.CodeMagic, diag.BoundaryFormat),
			"QOI 头魔数不匹配")
	}
	width := uint32(bytes[4])<<24 | uint32(bytes[5])<<16 | uint32(bytes[6])<<8 | uint32(bytes[7])
	height := uint32(bytes[8])<<24 | uint32(bytes[9])<<16 | uint32(bytes[10])<<8 | uint32(bytes[11])
	channels := bytes[12]
	colorspace := bytes[13]
	if width == 0 || height == 0 || width > QoiMaxDimension || height > QoiMaxDimension {
		return out, diag.WithDetail(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat),
			"QOI 尺寸非法: %dx%d", width, height)
	}
	if channels != 3 && channels != 4 {
		return out, diag.WithDetail(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat),
			"QOI channels 非法: %d", channels)
	}
	if colorspace > 1 {
		return out, diag.WithDetail(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat),
			"QOI colorspace 非法: %d", colorspace)
	}
	if uint32(expectW) != width || uint32(expectH) != height {
		return out, diag.WithDetail(diag.Fatal(diag.CodeCount, diag.BoundaryFormat),
			"QOI 尺寸 %dx%d 与 YDG 帧表 %dx%d 不一致", width, height, expectW, expectH)
	}
	// 官方 FUN_0044c670 的防溢出判据是 `height < 400000000 / width`（宽高
	// 分开比，不是 w*h）；早期实现误写成 `w*h > 400000000 / w`，会把
	// 1920×270 这类宽瓦片整片拒掉。
	pixels := uint64(width) * uint64(height)
	if uint64(height) > 400_000_000/uint64(width) || pixels > qoiMaxPixels {
		return out, diag.WithDetail(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat),
			"QOI 像素数超限: %dx%d", width, height)
	}

	rgba := make([]byte, 0, pixels*4)
	var index [64][4]byte
	px := [4]byte{0, 0, 0, 255}
	p := QoiHeaderBytes
	var produced uint64
	for produced < pixels {
		if p >= len(bytes) {
			return out, Truncated(origin, p+1, len(bytes), "QOI 数据在像素完成前截断")
		}
		op := bytes[p]
		p++
		switch {
		case op <= 0x3f:
			px = index[op]
		case op <= 0x7f:
			// 差分是 -2..+1 的有符号值：直接按 byte 加减会在 Go 里对无符号
			// 下溢（`byte(0) - 2` 编译期报 constant overflow）。参考用
			// wrapping_add，这里按 int 求和再回绕成 byte，语义等价。
			px[0] = byte(int(px[0]) + int((op>>4)&3) - 2)
			px[1] = byte(int(px[1]) + int((op>>2)&3) - 2)
			px[2] = byte(int(px[2]) + int(op&3) - 2)
		case op <= 0xbf:
			if p >= len(bytes) {
				return out, Truncated(origin, p+1, len(bytes), "QOI LUMA 缺第二字节")
			}
			b2 := bytes[p]
			p++
			// LUMA 增量同样有符号（dg ∈ -32..31，第二字节分量 ∈ -8..7），
			// 按 int 求和后回绕（等价于参考的 wrapping_add）。
			dg := int(op&0x3f) - 32
			px[0] = byte(int(px[0]) + dg + (int(b2>>4) - 8))
			px[1] = byte(int(px[1]) + dg)
			px[2] = byte(int(px[2]) + dg + (int(b2&0x0f) - 8))
		case op <= 0xfd:
			run := int(op&0x3f) + 1
			add := uint64(run)
			if remaining := pixels - produced; add > remaining {
				// 参考按 run.min(剩余) 写出，但 produced 仍 += run；这里把
				// produced 也钳到实际写出量，保证返回值恒为 pixels*4 字节
				// （否则畸形 RUN 会产出短缓冲，上层按步长切片会越界）。
				add = remaining
			}
			for i := uint64(0); i < add; i++ {
				rgba = append(rgba, px[0], px[1], px[2], px[3])
			}
			produced += add
			index[qoiIndex(px)] = px
			continue
		case op == 0xfe:
			if p+3 > len(bytes) {
				return out, Truncated(origin, p+3, len(bytes), "QOI RGB 载荷截断")
			}
			px[0], px[1], px[2] = bytes[p], bytes[p+1], bytes[p+2]
			p += 3
		default: // 0xff
			if p+4 > len(bytes) {
				return out, Truncated(origin, p+4, len(bytes), "QOI RGBA 载荷截断")
			}
			px = [4]byte{bytes[p], bytes[p+1], bytes[p+2], bytes[p+3]}
			p += 4
		}
		rgba = append(rgba, px[0], px[1], px[2], px[3])
		produced++
		index[qoiIndex(px)] = px
	}
	return QoiImage{Width: width, Height: height, Rgba: rgba}, diag.Diag{}
}
