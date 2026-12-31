package format

import (
	"bytes"

	"kizuna/enginego/brand/yuris/diag"
)

// MOVIE 族的内容探测（MOVIEINFO[CODEC]）。
//
// 官方处理体 0x44ba2c（MOVIEINFO）的 CODEC 分支只读文件头 5 字节：
//
//	打不开文件                     → 0
//	前 4 字节 != 00 00 01 BA       → 0xFF
//	第 5 字节 & 0xF0 == 0x20       → 1     (MPEG-1 program stream)
//	第 5 字节 & 0xC0 == 0x40       → 2     (MPEG-2 program stream)
//	其余                           → 0xFF
//
// 本模块只做协议探测，不解码 —— 解码归宿主的平台媒体端口。

// MovieCodec 是影片内容探测结果。
type MovieCodec int

const (
	MovieMissing MovieCodec = iota
	MovieMpeg1
	MovieMpeg2
	MovieOther
)

// OfficialCode 是官方 MOVIEINFO[CODEC] 的整数值。
func (c MovieCodec) OfficialCode() int64 {
	switch c {
	case MovieMissing:
		return 0
	case MovieMpeg1:
		return 1
	case MovieMpeg2:
		return 2
	default:
		return 0xFF
	}
}

// FromOfficial 是 OfficialCode 的反查（测试/诊断用）。
//
// 0/1/2 之外的任何值都落 Other：官方只产出这四个码，其余整数不可能是
// 官方返回值，把它当 Other 而不是新增枚举值，避免枚举被"骗"出未证状态。
func FromOfficial(code int64) MovieCodec {
	switch code {
	case 0:
		return MovieMissing
	case 1:
		return MovieMpeg1
	case 2:
		return MovieMpeg2
	default:
		return MovieOther
	}
}

// ProbeBytes 是探测所需的最少字节数（官方读 4 + 1）。
//
// 名字直接沿用 Rust `PROBE_BYTES`：宿主读文件时按它只读前 5 字节，
// 不要整份读入 —— 影片文件动辄几十 MB，探测阶段读全文件是纯浪费。
const ProbeBytes = 5

// MovieProbeBytes 是 ProbeBytes 的旧名（保留给既有调用点）。
const MovieProbeBytes = ProbeBytes

// PackStartCode 是 MPEG program-stream pack start code。
var PackStartCode = [4]byte{0x00, 0x00, 0x01, 0xBA}

// ProbeCodec 探测头部字节（不足按 Other 处理）。
//
// 顺序固定：先判 pack start code，再判第 5 字节。MPEG-1 用 & 0xF0 == 0x20，
// MPEG-2 用 & 0xC0 == 0x40 —— 两者不冲突（MPEG-2 的 0x4X 也满足前者为假），
// 但顺序不能反：反了就会把 0x2X 的 MPEG-1 头误判成 MPEG-2。
func ProbeCodec(head []byte) MovieCodec {
	if len(head) < 4 || !bytes.Equal(head[:4], PackStartCode[:]) {
		return MovieOther
	}
	if len(head) < MovieProbeBytes {
		// 只有 pack start code、没有 pack header（第 5 字节缺失）：官方同样落 0xFF。
		return MovieOther
	}
	fifth := head[4]
	if fifth&0xF0 == 0x20 {
		return MovieMpeg1
	}
	if fifth&0xC0 == 0x40 {
		return MovieMpeg2
	}
	return MovieOther
}

// --- YMV ---

// YMV 影片容器（魔数 YSMV）帧序列 + 双平面（颜色/alpha）。
//
// 布局（0.495 官方解析器 0x459094）：
//
//	+0x00 char[4] "YSMV"
//	+0x04 u32     版本（样例恒 1；不校验）
//	+0x08 u32     帧数
//	+0x0C u32     alpha 标志（1 = 第二平面存在且为 alpha）
//	+0x10 u32     宽
//	+0x14 u32     高
//	+0x18 u32     fps
//	+0x1C u32     未用
//	+0x20 u32[帧数]  帧偏移（相对文件首）
//	+…    u32[帧数]  颜色段长度
//	+…    u32[帧数]  alpha 段长度
//	之后逐帧排布 [颜色段][alpha 段]
//
// 每段都是独立 XOR 混淆的基线 JPEG：第 i 字节异或 (i & 0x0f) + 0x10。

const (
	// YmvMagic 是容器魔数（官方解析器按 char[4] 比较）。
	YmvMagic = "YSMV"
	// YmvHeaderBytes 是头部字节数（到 +0x20 为止）。
	YmvHeaderBytes = 0x20
	// YmvXorBase 是 XOR 解混淆的基数：第 i 字节异或 (i & 0x0f) + YmvXorBase。
	YmvXorBase = 0x10
)

// YmvInfo 是影片元数据。
type YmvInfo struct {
	Version  uint32
	Frames   uint32
	Width    uint32
	Height   uint32
	Fps      uint32
	HasAlpha bool
}

// YmvFrame 是一帧的两个平面（仍是 XOR 混淆后的原始字节）。
type YmvFrame struct {
	Color []byte
	Alpha []byte // 无 alpha 时为 nil
}

// Ymv 是已解析的 YSMV 容器（持有原始字节）。
type Ymv struct {
	buf       []byte
	info      YmvInfo
	tables    int
	colorLens int
	alphaLens int
}

// ParseYmv 解析头部与三张表，并校验所有帧段都落在文件内。
func ParseYmv(buf []byte, origin string) (*Ymv, diag.Diag) {
	if len(buf) < YmvHeaderBytes {
		return nil, Truncated(origin, YmvHeaderBytes, len(buf), "YSMV 头")
	}
	if !bytes.Equal(buf[0:4], []byte(YmvMagic)) {
		return nil, diag.AtData(diag.Fatal(diag.CodeMagic, diag.BoundaryFormat), origin, 0,
			"魔数不符:期望 \"YSMV\",实际 %q", string(buf[0:4]))
	}
	version := U32At(buf, 4)
	frames := U32At(buf, 8)
	alphaFlag := U32At(buf, 0x0C)
	if frames == 0 {
		return nil, diag.AtData(diag.Fatal(diag.CodeCount, diag.BoundaryFormat), origin, 8,
			"帧数为 0（官方解析器会按 0 帧建结构，无法出图）")
	}
	framesN := uint64(frames)
	// 表区长度按 uint64 算：u32 帧数直接转 int 在 32 位目标上是负数，下面
	// "len(buf) < tablesEnd" 这道闸会失效，随后 colorLens/alphaLens 变负、
	// 逐帧循环越界读取 panic。
	//
	// 关于诊断码的选择：Rust 侧在 32 位目标上 `frames * 12` 的 checked_mul
	// 会失败报 fmt.limit，在 64 位目标上不会失败、改为在长度比较处报
	// fmt.truncated —— 参考实现本身随目标位宽分歧。Go 这边固定取
	// fmt.truncated（与 64 位一致），因为"帧数大 + 小文件"的事实就是文件被截断，
	// 报 limit 只会把排查引向"计数溢出"，而 32 位目标上的 limit 也只是位宽副产物。
	tableBytes := framesN * 12
	tablesEndU64 := uint64(YmvHeaderBytes) + tableBytes
	if tablesEndU64 > uint64(len(buf)) {
		return nil, Truncated(origin, int(tablesEndU64), len(buf), "YSMV 三张表")
	}
	y := &Ymv{
		buf:  buf,
		info: YmvInfo{Version: version, Frames: frames, Width: U32At(buf, 0x10), Height: U32At(buf, 0x14), Fps: U32At(buf, 0x18), HasAlpha: alphaFlag == 1},
		// 三张表都已证明落在 len(buf) 内（tablesEndU64 ≤ len），所以下面的
		// int 转换一定非负；len(buf) 本身就在 int 范围内。
		tables:    YmvHeaderBytes,
		colorLens: YmvHeaderBytes + int(framesN)*4,
		alphaLens: YmvHeaderBytes + int(framesN)*8,
	}
	for i := uint32(0); i < frames; i++ {
		// 解析期任何一帧的区间不闭合都是容器级错误（fmt.limit），
		// 不能等到渲染端逐帧查询时才发现表与文件长度不自洽。
		if _, _, _, d := y.bracketSpan(i, origin); d.Code != "" {
			return nil, d
		}
	}
	return y, diag.Diag{}
}

// Info 返回元数据。
func (y *Ymv) Info() YmvInfo { return y.info }

// Frames 返回帧数。
func (y *Ymv) Frames() uint32 { return y.info.Frames }

// span 返回第 index 帧的 (段起点, 颜色段长, alpha 段长)；越界/不可读 = ok=false。
//
// 语义与 Rust `Ymv::span` 的 Option 一致：下标越界或区间越出文件都返回
// "没有"，不产生 Diag —— 这是公开的逐帧查询接口，调用方（渲染端）对
// 越界帧的正常反应是跳过该帧，而不是让播放崩掉。容器级损坏（表/段与
// 文件长度不自洽）在 ParseYmv 就已拒绝，这里只是对任意下标的复核。
func (y *Ymv) span(index uint32) (start, colorLen, alphaLen int, ok bool) {
	if index >= y.info.Frames {
		return 0, 0, 0, false
	}
	i := int(index)
	startRaw := U32At(y.buf, y.tables+i*4)
	colorRaw := U32At(y.buf, y.colorLens+i*4)
	var alphaRaw uint32
	if y.info.HasAlpha {
		alphaRaw = U32At(y.buf, y.alphaLens+i*4)
	}
	// 三个 u32 必须按 **uint64** 求和：u32→int 在 32 位目标上是负数，
	// `start+color+alpha` 会回绕，`end > len(buf)` 恒假，随后
	// y.buf[start:start+colorLen] 切片 panic。Rust 的 span 用 usize 的
	// checked_add（32 位目标上 usize 是无符号 32 位），语义是"越界 ⇒ None"。
	startU := uint64(startRaw)
	endU := startU + uint64(colorRaw) + uint64(alphaRaw)
	// start 必须落在三张表之后：允许段起点落进表区就等于允许"帧数据"覆盖
	// 偏移表本身，解出的 JPEG 会静默错位。
	tableLimit := uint64(y.alphaLens + int(y.info.Frames)*4)
	if endU > uint64(len(y.buf)) || startU < tableLimit {
		return 0, 0, 0, false
	}
	// 到这里三者都已 ≤ len(buf)，转 int 一定非负。
	return int(startU), int(colorRaw), int(alphaRaw), true
}

// bracketSpan 是 span 的容器校验形态（解析期用：越界要作为 fmt.limit 上报）。
//
// 位置报在**三张表的终点**而不是表起点：越界是"表里的偏移/长度与文件长度
// 不自洽"，指向表尾能让排查直接落到第一段帧数据开始的地方；
// 细节里的文件长度也一并给出（Rust 同口径）。
func (y *Ymv) bracketSpan(index uint32, origin string) (int, int, int, diag.Diag) {
	start, colorLen, alphaLen, ok := y.span(index)
	if !ok {
		tablesEnd := y.tables + int(y.info.Frames)*12
		return 0, 0, 0, diag.AtData(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat), origin,
			tablesEnd, "第 %d 帧的段区间越界(偏移/长度表与文件长度 %d 不自洽)", index, len(y.buf))
	}
	return start, colorLen, alphaLen, diag.Diag{}
}

// FrameSpans 返回第 index 帧的 (段起点, 颜色段长, alpha 段长)。
//
// 对应 Rust `Ymv::frame_spans`（Option）。越界返回 ok=false。
func (y *Ymv) FrameSpans(index uint32) (start, colorLen, alphaLen int, ok bool) {
	return y.span(index)
}

// FramePlanesOption 返回第 index 帧的两个平面（原始混淆字节），越界 = nil。
//
// Rust `Ymv::frame_planes → Option<YmvFrame>` 的 Go 形态。既有
// FramePlanes 保留 Diag 签名（有调用方依赖"越界是错误"的语义），
// 需要 Option 语义的新调用点走这里。
func (y *Ymv) FramePlanesOption(index uint32) *YmvFrame {
	start, colorLen, alphaLen, ok := y.span(index)
	if !ok {
		return nil
	}
	frame := &YmvFrame{Color: y.buf[start : start+colorLen]}
	if alphaLen > 0 {
		frame.Alpha = y.buf[start+colorLen : start+colorLen+alphaLen]
	}
	return frame
}

// FrameJpegsOption 返回第 index 帧解混淆后的 JPEG 字节，越界 = nil。
//
// Rust `Ymv::frame_jpegs → Option<(Vec<u8>, Option<Vec<u8>>)>` 的 Go 形态。
// 每次调用都会复制并解混淆该帧两段（rain 800×600 ≈ 56 KB/帧），渲染端
// 应按帧缓存，不要每帧重建。
func (y *Ymv) FrameJpegsOption(index uint32) (color, alpha []byte) {
	frame := y.FramePlanesOption(index)
	if frame == nil {
		return nil, nil
	}
	color = DecryptPlane(frame.Color)
	if frame.Alpha != nil {
		alpha = DecryptPlane(frame.Alpha)
	}
	return color, alpha
}

// FramePlanes 返回第 index 帧的两个平面（原始混淆字节）。
//
// 保留 Diag 签名：越界是调用点的编程错误（下标来自别处），静默返回 nil
// 会让"播放到不存在的帧"看起来像黑屏。新代码优先用 FramePlanesOption。
func (y *Ymv) FramePlanes(index uint32) (*YmvFrame, diag.Diag) {
	_, _, _, d := y.bracketSpan(index, "")
	if d.Code != "" {
		return nil, d
	}
	return y.FramePlanesOption(index), diag.Diag{}
}

// FrameJpegs 返回第 index 帧解混淆后的 JPEG 字节（颜色，alpha）。
func (y *Ymv) FrameJpegs(index uint32) ([]byte, []byte, diag.Diag) {
	_, _, _, d := y.bracketSpan(index, "")
	if d.Code != "" {
		return nil, nil, d
	}
	color, alpha := y.FrameJpegsOption(index)
	return color, alpha, diag.Diag{}
}

// DecryptPlane 解混淆一段平面：第 i 字节异或 (i & 0x0f) + XOR_BASE。
//
// 每段独立从下标 0 起算（官方 0x4591d8..0x45923b 是两段各自的双重循环），
// 所以同一帧的颜色段与 alpha 段要用各自的偏移，不能一条循环走完。
func DecryptPlane(plane []byte) []byte {
	out := append([]byte(nil), plane...)
	DecryptInPlace(out)
	return out
}

// DecryptInPlace 就地解混淆（渲染端缓存已复制过的段时省一次分配）。
func DecryptInPlace(plane []byte) {
	for i := range plane {
		plane[i] ^= byte(i&0x0f) + YmvXorBase
	}
}

// DecryptedYmv 是常驻形态：整份字节持有、全部平面已解混淆。
type DecryptedYmv struct {
	buf   []byte
	info  YmvInfo
	spans [][3]int
}

// ParseDecryptedYmv 读入整份字节并解混淆所有平面（官方 0x459094 的等价形态）。
func ParseDecryptedYmv(bytes []byte, origin string) (*DecryptedYmv, diag.Diag) {
	borrowed, d := ParseYmv(bytes, origin)
	if d.Code != "" {
		return nil, d
	}
	buf := append([]byte(nil), bytes...)
	out := &DecryptedYmv{buf: buf, info: borrowed.info,
		spans: make([][3]int, 0, borrowed.info.Frames)}
	for i := uint32(0); i < borrowed.info.Frames; i++ {
		start, colorLen, alphaLen, ok := borrowed.span(i)
		if !ok {
			return nil, Limit(origin, 0, "第 "+u32toa(i)+" 帧段区间不可读")
		}
		DecryptInPlace(buf[start : start+colorLen])
		if alphaLen > 0 {
			DecryptInPlace(buf[start+colorLen : start+colorLen+alphaLen])
		}
		out.spans = append(out.spans, [3]int{start, colorLen, alphaLen})
	}
	return out, diag.Diag{}
}

// Info 返回元数据。
func (d *DecryptedYmv) Info() YmvInfo { return d.info }

// FramePlanes 返回第 index 帧已解混淆的两段（零拷贝）；越界 = nil,false。
func (d *DecryptedYmv) FramePlanes(index uint32) (*YmvFrame, bool) {
	if int(index) >= len(d.spans) {
		return nil, false
	}
	s := d.spans[index]
	frame := &YmvFrame{Color: d.buf[s[0] : s[0]+s[1]]}
	if s[2] > 0 {
		frame.Alpha = d.buf[s[0]+s[1] : s[0]+s[1]+s[2]]
	}
	return frame, true
}

// FrameSpans 返回第 index 帧的 (段起点, 颜色段长, alpha 段长)；越界 = false。
func (d *DecryptedYmv) FrameSpans(index uint32) (start, colorLen, alphaLen int, ok bool) {
	if int(index) >= len(d.spans) {
		return 0, 0, 0, false
	}
	s := d.spans[index]
	return s[0], s[1], s[2], true
}

// ResidentBytes 是常驻字节数（诊断/预算用）。
func (d *DecryptedYmv) ResidentBytes() int { return len(d.buf) }

// --- YCG ---

// YCG（YU-RIS CG 容器）解码。
//
// 4.7x/4.8x 商业包把 .png 条目存成 YCG：扩展名是 .png，字节不是 PNG。
//
// 布局（官方 0.479 引擎实测）：
//
//	+0x00 char[4] "YCG\0"
//	+0x04 u32     width
//	+0x08 u32     height
//	+0x0C u32     位深（实测恒 32；官方读取路径不校验也不使用）
//	+0x10 u32     method: 0 = 原样 BGRA, 1 = 两段 zlib
//	+0x14..+0x1C 读取路径未使用
//	+0x20 u32     raw1     方法 1: 第一段解压后字节数
//	+0x24 u32     packed1  方法 1: 第一段压缩字节数
//	+0x30 u32     raw2     方法 1: 第二段解压后字节数
//	+0x34 u32     packed2  方法 1: 第二段压缩字节数
//	+0x38 byte[]  方法 0: width*height*4 字节 BGRA；方法 1: 两段 zlib
//
// 像素序 BGRA8、首行在上；raw1 + raw2 = width*height*4。

const (
	YcgHeaderBytes  = 0x38
	YcgMaxDimension = 0x2000
	// YcgMagic 是 4 字节魔数（含结尾 NUL）。官方按 dword 比较 0x00474359。
	YcgMagic = "YCG\x00"
)

// YcgImage 是解出的 YCG 图像（RGBA8，首行在上）。
type YcgImage struct {
	Width  uint32
	Height uint32
	Rgba   []byte
}

// IsYcg 报告字节是否以 YCG 魔数开头。
func IsYcg(bytes []byte) bool {
	return len(bytes) >= 4 && bytes[0] == 'Y' && bytes[1] == 'C' && bytes[2] == 'G' && bytes[3] == 0
}

// YcgMagicBytes 是魔数的字节形态（供外部按 dword/前缀比较用）。
var YcgMagicBytes = [4]byte{'Y', 'C', 'G', 0}

// DecodeYcg 解码一个 YCG 容器。
func DecodeYcg(bytes []byte, origin string) (YcgImage, diag.Diag) {
	var out YcgImage
	if len(bytes) < YcgHeaderBytes {
		return out, Truncated(origin, YcgHeaderBytes, len(bytes), "YCG 头部")
	}
	if !IsYcg(bytes) {
		return out, diag.AtData(diag.Fatal(diag.CodeMagic, diag.BoundaryFormat), origin, 0,
			"YCG 魔数不符: %02x", bytes[0:4])
	}
	width := U32At(bytes, 0x04)
	height := U32At(bytes, 0x08)
	// 尺寸诊断带位置：YCG 的尺寸字段在 +0x04/+0x08，报在 0 会让人以为是
	// 魔数问题；官方读取路径也是从这两个偏移取值。
	if width == 0 || height == 0 {
		return out, diag.AtData(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat), origin, 0x04,
			"YCG 尺寸为 0: %dx%d", width, height)
	}
	if width > YcgMaxDimension || height > YcgMaxDimension {
		return out, diag.WithDetail(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat),
			"YCG 尺寸超过官方上限 %d: %dx%d", YcgMaxDimension, width, height)
	}
	expected := int(width) * int(height) * 4
	if expected < 0 {
		return out, diag.WithDetail(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat),
			"YCG 像素字节溢出: %dx%d", width, height)
	}
	method := U32At(bytes, 0x10)
	pixels := make([]byte, 0, expected)
	switch method {
	case 0:
		body := bytes[YcgHeaderBytes:]
		if len(body) < expected {
			return out, Truncated(origin, YcgHeaderBytes+expected, len(bytes), "YCG 原样像素")
		}
		pixels = append(pixels, body[:expected]...)
	case 1:
		// 四个长度字段都是 u32：一律按 uint64 比较/求和。u32→int 在 32 位目标
		// 上成负数会让 `raw1+raw2 != expected`、`end > len` 这些检查失真
		// （Rust 侧是 usize 的 checked_add，语义恒为无符号）。
		raw1 := uint64(U32At(bytes, 0x20))
		packed1 := uint64(U32At(bytes, 0x24))
		raw2 := uint64(U32At(bytes, 0x30))
		packed2 := uint64(U32At(bytes, 0x34))
		if raw1+raw2 != uint64(expected) {
			return out, diag.WithDetail(diag.Fatal(diag.CodeYcgCodec, diag.BoundaryFormat),
				"YCG 两段长度 raw1=%d+raw2=%d != 像素字节 %d", raw1, raw2, expected)
		}
		offset := uint64(YcgHeaderBytes)
		for _, seg := range [2][2]uint64{{packed1, raw1}, {packed2, raw2}} {
			packed, raw := seg[0], seg[1]
			end := offset + packed
			if end > uint64(len(bytes)) {
				return out, truncated64(origin, end, len(bytes), "YCG zlib 流")
			}
			// raw == 0 的段仍占 packed 字节（官方按长度跳过）；不能不前移。
			if raw == 0 {
				offset = end
				continue
			}
			decoded, err := zlibDecompressRaw(bytes[int(offset):int(end)])
			if err != nil {
				return out, diag.WithDetail(diag.Fatal(diag.CodeYcgCodec, diag.BoundaryFormat),
					"YCG zlib 解压失败: %v", err)
			}
			if uint64(len(decoded)) != raw {
				return out, diag.WithDetail(diag.Fatal(diag.CodeYcgCodec, diag.BoundaryFormat),
					"YCG 段长度不符: 头部 %d, 实际 %d", raw, len(decoded))
			}
			pixels = append(pixels, decoded...)
			offset = end
		}
	default:
		return out, diag.WithDetail(diag.Fatal(diag.CodeYcgUnsupported, diag.BoundaryFormat),
			"YCG method %d（官方只写 method 0/1 像素）", method)
	}
	if len(pixels) != expected {
		return out, diag.WithDetail(diag.Fatal(diag.CodeYcgCodec, diag.BoundaryFormat),
			"YCG 像素字节不符: 期望 %d, 实际 %d", expected, len(pixels))
	}
	// YCG 存 BGRA；渲染契约是 RGBA8。
	for i := 0; i+4 <= len(pixels); i += 4 {
		pixels[i], pixels[i+2] = pixels[i+2], pixels[i]
	}
	return YcgImage{Width: width, Height: height, Rgba: pixels}, diag.Diag{}
}
