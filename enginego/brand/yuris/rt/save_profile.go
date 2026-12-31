package rt

// 存档的**按容器版本写盘档案**（对应参考 yu-save/src/profile.rs + image_block.rs）。
//
// 为什么必须按版本区分：官方各代装载器读存档的字段偏移不同（图像描述符长度、
// w/h 偏移、GOSUB 计数宽度、btype0 var_id 取值）。用错版本的布局，官方读档时
// 脚本名会整体错位（报「2\script\...」），或者干脆读不出缩略图。这类错误在
// "我们的内核自己存自己读"时看不出来 —— 只有与官方交叉读档才暴露。
//
// 版本来源优先级（与参考一致）：官方 exe 常量 → 盘上 .sd 学习 → 目标文件自身
// → 压缩层默认。本表只回答"拿到版本后怎么写"。

// Btype0VarID 是块类型 0 的 var_id 取值策略。
type Btype0VarID int

const (
	// Btype0Zero 写 0（0.479 官方产物：所有 btype 0 块的 var_id 均为 0）。
	Btype0Zero Btype0VarID = iota
	// Btype0Actual 写实际变量 id（0.495/0.481/0.474 系列）。
	Btype0Actual
)

// ImageLayout 是图像块（btype 1）描述符布局。
type ImageLayout struct {
	// DescriptorLen 是 `A` 段字节数（块首第一个 u32）。
	DescriptorLen int
	// WHOffset 是 w/h 在 A 内的偏移（u32 LE；宽在 +off，高在 +off+4）。
	WHOffset int
}

// 已取证布局。A 段长度本身就是版本指纹：1520/1536/1600/1680/0x2B0 各自唯一。
var (
	Layout0466 = ImageLayout{DescriptorLen: 1520, WHOffset: 0x68}
	Layout0479 = ImageLayout{DescriptorLen: 1536, WHOffset: 0x70}
	Layout0495 = ImageLayout{DescriptorLen: 1600, WHOffset: 0x78}
	// Layout0292 是 0.263–0.292 代旧式描述符：A=0x2B0、w/h 在 +0x258。
	Layout0292 = ImageLayout{DescriptorLen: 0x2B0, WHOffset: 0x258}
	// LayoutV555 是 v555 商业分支（容器 0x1E0）：A=1680、w/h 在 +0x88。
	LayoutV555 = ImageLayout{DescriptorLen: 1680, WHOffset: 0x88}
)

// IsV555 报告是否为 v555 布局（A=1680/+0x88）。
//
// v555 与 0.495 共用容器版本，但常量区/w-h 镜像/缩略图压缩层都不同；用布局
// 身份判定，避免散落的 `DescriptorLen == 1680`。
func (l ImageLayout) IsV555() bool {
	return l.DescriptorLen == LayoutV555.DescriptorLen && l.WHOffset == LayoutV555.WHOffset
}

// IsLegacy 报告是否为旧代描述符（0.263–0.292；A=0x2B0/+0x258）。
func (l ImageLayout) IsLegacy() bool {
	return l.DescriptorLen == Layout0292.DescriptorLen && l.WHOffset == Layout0292.WHOffset
}

// SaveProfile 是一个已取证容器版本的完整写盘策略。
type SaveProfile struct {
	// ImageLayout 为 nil 表示该版本已知但图像块布局未取证：写盘时必须跳过
	// 缩略图块并挂号，**不能猜一个布局写出去**（猜错 = 官方读不了这个块）。
	ImageLayout *ImageLayout
	Btype0      Btype0VarID
	// ScriptPos 是 TASKINFO[SCRIPTPOS] 的线上格式，与容器版本同源：
	// 0.450–0.479(0.13) 装载器把 GOSUB 计数读成 u16（+尾部 u8），
	// 0.480 起读 u8（无尾部）。
	ScriptPos ScriptPosWire
}

// ProfileFor 按容器版本返回写盘档案（导出供会话层使用）；nil = 完全没有该
// 版本的证据。
//
// 加新版本 = 在这里加一行 + 在 save_profile_test.go 加断言。
func ProfileFor(version uint32) *SaveProfile {
	switch version {
	case 0x00C0:
		// 0.450–0.466 全系（21 个 SDK 包逐一分析）：官方 LOAD 版本常量 0xC0，
		// 硬校验 A=0x5F0，w/h 从描述符 +0x68 取。块类型 0 的 var_id 无官方
		// 存档样本（LOAD 不消费该字段），按实际 id 写。
		l := Layout0466
		return &SaveProfile{ImageLayout: &l, Btype0: Btype0Actual, ScriptPos: WireGosubU16}
	case 0x0107:
		// 0.263 旧式记录容器（头 +0x0C=0）。图像块布局取最近的 0.292 SDK
		// 引擎证据（A=0x2B0、w/h@+0x258；REA FUN_00430400），0.290 商业存档
		// 的 w/h 同偏移。块类型 0 的 var_id 写 0（官方三份系统存档实测）。
		l := Layout0292
		return &SaveProfile{ImageLayout: &l, Btype0: Btype0Zero, ScriptPos: WireGosubU16}
	case 0x0138:
		// 0.470–0.479(0.13)：A=0x600，w/h 在 +0x70；官方存档 btype0 var_id=0。
		l := Layout0479
		return &SaveProfile{ImageLayout: &l, Btype0: Btype0Zero, ScriptPos: WireGosubU16}
	case 0x01E0:
		// 0.479(0.14)–0.495 全系：A=0x640，w/h 在 +0x78。
		l := Layout0495
		return &SaveProfile{ImageLayout: &l, Btype0: Btype0Actual, ScriptPos: WireGosubU8}
	case 0x01E1:
		// 0.481 商业构建（非 SDK）写 0x1E1；布局与 0x1E0 同。
		l := Layout0495
		return &SaveProfile{ImageLayout: &l, Btype0: Btype0Actual, ScriptPos: WireGosubU8}
	case 0x01E6:
		// 商业 0.49x 的变体（光翼戦姫样本）；布局同 0x1E0 族。
		l := Layout0495
		return &SaveProfile{ImageLayout: &l, Btype0: Btype0Actual, ScriptPos: WireGosubU8}
	case 0x01DA, 0x01EF:
		// 这两项**不是官方容器版本**，是旧内核把工程 yscfg 版本误当容器版本
		// 写出的历史产物（DIV-RT-058）。保留只为读旧档/覆写兼容；官方 LOAD
		// 会在版本检查处拒收它们，新盘不要主动选。
		l := Layout0495
		return &SaveProfile{ImageLayout: &l, Btype0: Btype0Actual, ScriptPos: WireGosubU8}
	}
	return nil
}

// LayoutForContainerVersion 是由容器版本取图像块布局的便捷查询。
//
// 唯一版本表是 ProfileFor（图像布局与 btype0 var_id、SCRIPTPOS 同表维护）；
// 本函数避免两处各写一份 match。返回 nil = 该版本没有取证的布局，调用方必须
// 显式跳过图像块而不是猜一个写出去。
func LayoutForContainerVersion(version uint32) *ImageLayout {
	if p := ProfileFor(version); p != nil {
		return p.ImageLayout
	}
	return nil
}

// ScriptPosWireForContainerVersion 是由容器版本取 SCRIPTPOS 线格式。
// 未取证版本按参考实现的默认（WireGosubU8）。
func ScriptPosWireForContainerVersion(version uint32) ScriptPosWire {
	if p := ProfileFor(version); p != nil {
		return p.ScriptPos
	}
	return WireGosubU8
}

// descriptorConst 是图像描述符 0x80..0x90 的官方常量（两个样本实测相同：
// `00 01 00 01 00000000 00010000 00000100`）。
//
// 照抄而不是留零：官方按这段识别块类型，全零的描述符会被当成损坏块。
var descriptorConst = [16]byte{
	0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00,
}

// descriptorConstV555 是 v555 `A=1680` 描述符 `0x80..0x88` 常量
// （官方 `<v555-kuro>` 5 份存档一致）。
var descriptorConstV555 = [8]byte{0x80, 0x00, 0x00, 0x00, 0x80, 0x80, 0x80, 0x00}

// whMirrorV555 是 v555 描述符 w/h 的镜像偏移（官方同时写 `+0x88` 与 `+0xf0`）。
const whMirrorV555 = 0xF0

// imageBlockEncode 组装图像块 raw 载荷（`[lenA][lenB][A][B]`，B 段按官方
// 像素序落 BGRA）。
//
// R/B 互换是自逆的：磁盘 B 段是官方 BGRA8，内部表示是 RGBA8，编解码各走一次。
func imageBlockEncode(width, height int, rgba []byte, layout ImageLayout) []byte {
	descriptor := make([]byte, layout.DescriptorLen)
	// v555 的常量区是 8 字节（0x80..0x88），w/h 紧接在 0x88..0x90；0.495
	// 的常量区是 16 字节（0x80..0x90），w/h 在 +0x78，互不重叠。旧代
	// 0.263–0.292 的 0x80..0x90 在官方样本里为 0，不写常量。
	if layout.IsV555() {
		if len(descriptor) >= 0x88 {
			copy(descriptor[0x80:0x88], descriptorConstV555[:])
		}
	} else if !layout.IsLegacy() && len(descriptor) >= 0x90 {
		copy(descriptor[0x80:0x90], descriptorConst[:])
	}
	if layout.WHOffset >= 0 && layout.WHOffset+8 <= len(descriptor) {
		putLE32(descriptor[layout.WHOffset:], uint32(width))
		putLE32(descriptor[layout.WHOffset+4:], uint32(height))
	}
	if layout.IsV555() && whMirrorV555+8 <= len(descriptor) {
		putLE32(descriptor[whMirrorV555:], uint32(width))
		putLE32(descriptor[whMirrorV555+4:], uint32(height))
	}
	out := make([]byte, 0, 8+len(descriptor)+len(rgba))
	out = appendLE32(out, uint32(len(descriptor)))
	out = appendLE32(out, uint32(len(rgba)))
	out = append(out, descriptor...)
	// 逐像素 R/B 互换（只处理完整 4 字节组，尾巴原样）。
	for i := 0; i+4 <= len(rgba); i += 4 {
		out = append(out, rgba[i+2], rgba[i+1], rgba[i], rgba[i+3])
	}
	if rest := len(rgba) % 4; rest != 0 {
		out = append(out, rgba[len(rgba)-rest:]...)
	}
	return out
}

// whOffsets 返回给定 A 段长度时优先检查的 w/h 偏移。
//
// `A` 长度本身就是版本指纹：0x2B0/0x7E0(旧代)、1520/1536/1600/1680 各自
// 唯一。未知长度仍试全部已知偏移（读旧内核产物/异常样本时可诊断），但
// 调用方必须自证 `w*h*4 == lenB` 才接受。
func whOffsets(aLen int) []int {
	switch aLen {
	case Layout0292.DescriptorLen, 0x7E0:
		// 旧代（0.263–0.292）：A=0x2B0；0.290 商业样本 A=0x7E0，w/h 同偏移。
		return []int{Layout0292.WHOffset}
	case Layout0466.DescriptorLen:
		return []int{Layout0466.WHOffset}
	case Layout0479.DescriptorLen:
		return []int{Layout0479.WHOffset}
	case Layout0495.DescriptorLen:
		return []int{Layout0495.WHOffset}
	case LayoutV555.DescriptorLen:
		return []int{LayoutV555.WHOffset}
	default:
		return []int{
			Layout0292.WHOffset, Layout0466.WHOffset, Layout0479.WHOffset,
			Layout0495.WHOffset, LayoutV555.WHOffset,
		}
	}
}

// detectImageLayout 从图像块载荷反推描述符布局（A 长度 + w/h 偏移）。
//
// 判据只有结构自证：`A` 长度 + 某候选偏移处的 `w*h*4 == B`。用于「同目录
// 已有官方存档 → 写盘沿用官方布局」，不按引擎版本猜。
func detectImageLayout(raw []byte) (ImageLayout, bool) {
	if len(raw) < 8 {
		return ImageLayout{}, false
	}
	aLen := int(leU32(raw[0:4]))
	bLen := int(leU32(raw[4:8]))
	if aLen <= 0 || bLen <= 0 {
		return ImageLayout{}, false
	}
	aEnd := 8 + aLen
	bEnd := aEnd + bLen
	if aEnd < 8 || bEnd < aEnd || bEnd > len(raw) {
		return ImageLayout{}, false
	}
	a := raw[8:aEnd]
	for _, off := range []int{
		Layout0292.WHOffset, Layout0466.WHOffset, Layout0479.WHOffset,
		Layout0495.WHOffset, LayoutV555.WHOffset,
	} {
		if off < 0 || len(a) < off+8 {
			continue
		}
		w := leU32(a[off : off+4])
		h := leU32(a[off+4 : off+8])
		if w == 0 || h == 0 {
			continue
		}
		if uint64(w)*uint64(h)*4 == uint64(bLen) {
			return ImageLayout{DescriptorLen: aLen, WHOffset: off}, true
		}
	}
	return ImageLayout{}, false
}

func putLE32(dst []byte, v uint32) {
	if len(dst) < 4 {
		return
	}
	dst[0] = byte(v)
	dst[1] = byte(v >> 8)
	dst[2] = byte(v >> 16)
	dst[3] = byte(v >> 24)
}

// CapturedImage 是一张捕获到的图层画面（内部表示恒为 RGBA8）。
type CapturedImage struct {
	Width  uint32
	Height uint32
	RGBA   []byte
}

// LenBytes 是 width*height*4（图像块 B 段的应有长度）。
func (img CapturedImage) LenBytes() int {
	return int(img.Width) * int(img.Height) * 4
}

// DecodeImageBlock 解析官方图像块载荷（`[lenA][lenB][A][B]`）。
//
// A 段长度本身就是版本指纹（1520/1536/1600），所以按它选 w/h 偏移；未知长度
// 仍试全部已知偏移，但只有 `w*h*4 == lenB` 才接受 —— 这个自证条件是防止把
// 损坏块读成一张错尺寸的图的唯一防线。
func DecodeImageBlock(raw []byte) (CapturedImage, bool) {
	if len(raw) < 8 {
		return CapturedImage{}, false
	}
	aLen := int(leU32(raw[0:4]))
	bLen := int(leU32(raw[4:8]))
	if aLen < 0 || bLen < 0 {
		return CapturedImage{}, false
	}
	aEnd := 8 + aLen
	bEnd := aEnd + bLen
	if aEnd < 8 || bEnd < aEnd || bEnd > len(raw) {
		return CapturedImage{}, false
	}
	a := raw[8:aEnd]
	b := raw[aEnd:bEnd]
	for _, off := range whOffsets(aLen) {
		if off < 0 || len(a) < off+8 {
			continue
		}
		w := leU32(a[off : off+4])
		h := leU32(a[off+4 : off+8])
		if w == 0 || h == 0 {
			continue
		}
		// 乘法按 uint64 判界：w*h*4 在 32 位目标上会溢出成负数/小值。
		if uint64(w)*uint64(h)*4 != uint64(bLen) {
			continue
		}
		return CapturedImage{Width: w, Height: h, RGBA: swapRB(b)}, true
	}
	return CapturedImage{}, false
}

// DecodeImageBlockDetail 同 DecodeImageBlock，但失败时给出人读原因（诊断用）。
//
// 为什么保留两个入口：`DecodeImageBlock` 的 bool 形态给"能不能读"的调用点；
// 存档 LOAD 需要把具体不符（A/B 段长 vs 实有字节）写进诊断，否则用户只看到
// "图像块解析失败"。
func DecodeImageBlockDetail(raw []byte) (CapturedImage, string) {
	if len(raw) < 8 {
		return CapturedImage{}, "图像块长度不足 8(段长表缺失)"
	}
	aLen := int(leU32(raw[0:4]))
	bLen := int(leU32(raw[4:8]))
	aEnd := 8 + aLen
	bEnd := aEnd + bLen
	if aEnd < 8 || bEnd < aEnd || bEnd > len(raw) {
		return CapturedImage{},
			"图像块截断:A/B 段长表要求 " + fmtInt(bEnd) + " 字节,实有 " + fmtInt(len(raw))
	}
	if img, ok := DecodeImageBlock(raw); ok {
		return img, ""
	}
	return CapturedImage{},
		"图像块尺寸不可判:A=" + fmtInt(aLen) + " B=" + fmtInt(bLen) + "(w*h*4 与 B 段长度不符)"
}

// swapRB 把官方 BGRA8 转回内部 RGBA8（自逆）。
func swapRB(raw []byte) []byte {
	out := make([]byte, len(raw))
	copy(out, raw)
	for i := 0; i+4 <= len(out); i += 4 {
		out[i], out[i+2] = out[i+2], out[i]
	}
	return out
}

// fmtInt 是十进制整数（诊断文案用）。本文件不 import fmt（除诊断文案外没有
// 格式化需求），自己实现避免与 itoaInt（handlers_extra.go）的可见性耦合。
func fmtInt(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
