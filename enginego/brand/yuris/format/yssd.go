package format

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
)

// save/*.sd（魔数 YSSD）存档容器解码 + 写路径（字节级对齐官方）。
//
// 证据：
//   - 官方产物自证：save/ 下 .sd 由官方 exe 写出；parse→rebuild 逐字节一致。
//   - 头 = magic + 版本 + 块数 + 偏移表容量 0x400 + 偏移表 0x400 × u32
//     （表项 [i] = 块号 i+1 的绝对偏移，0 = 空）；
//     块 = dno u32 + 类型 u8 + 严格维数 u8 + 变量 id u16 + 压缩长 u32 +
//     未压长 u32 + 压缩载荷。
//   - 压缩层：0.495 SDK 语料 = zlib level 1（78 01 头）；商业包 = Google Snappy。
//     读侧按实际流分流（先 zlib 后 Snappy），写侧按 BlockCodec 选。
//
// 容器版本是格式修订号，与引擎版本号没有换算关系 —— 读取**不校验版本**，
// 只做结构自检（魔数/偏移表容量/DNO 连续/边界/压缩流闭合）。

// YssdMagicBytes 是魔数的字节形态（对应 Rust `MAGIC: [u8; 4]`）。
var YssdMagicBytes = [4]byte{'Y', 'S', 'S', 'D'}

// SaveFileName 返回官方存档文件名（save%05d.sd）。
func SaveFileName(dno uint32) string {
	return "save" + pad5(dno) + ".sd"
}

func pad5(v uint32) string {
	s := itoa(int(v))
	for len(s) < 5 {
		s = "0" + s
	}
	return s
}

const (
	// YssdMagic 是魔数（字符串形态，便于与 ReadHeader 的 name 对照）。
	YssdMagic = "YSSD"
	// DefaultOffsetTableLen 是默认偏移表容量（官方产物恒 0x400）。
	DefaultOffsetTableLen uint32 = 0x400
	// DefaultTableEnd 是默认「头 + 偏移表」字节数。
	DefaultTableEnd = 0x10 + DefaultOffsetTableLen*4
	// MemPackDNO 是 `SAVE[MEM=99999]` 的 500 槽内存包块号。
	//
	// **不是保留号，也不是嵌套 YSSD 容器**（DIV-RT-056/075/078）：
	//   - 0.495 SDK / 0.479 的命令表没有 MEM 参数，1024 在它们眼里就是
	//     普通块（`LOAD[FILE DNO=1024]` 走通用单块读取）；
	//   - 0.481/0.494/0.500/0.555 的 SAVE 处理体对普通 `SAVE[DNO=1024]`
	//     与其它 DNO 同路，只有 `SAVE[MEM=99999]` 把 500 槽包直接写进
	//     块缓冲的 DNO=1024 项。
	//
	// 包形态见 [EncodeMemPack] / [DecodeMemPack]。
	MemPackDNO uint32 = 1024
	// MemPackSlots 是内存包的固定槽数（0..=499）。
	MemPackSlots = 500
	// MaxMemPackSlotBytes 是单个内存槽解压后的上限（64 MiB）。
	//
	// 证据：参考 `crates/yu-save/src/state.rs` 的 `MAX_MEM_SLOT_BYTES =
	// 64 * 1024 * 1024`，`load_mem_pack` 在解压前对 `raw_len` 做上界检查并
	// 报容器错误。内存槽来自不可信存档，缺这道闸时一个伪造的 `raw_len`
	// 会让槽表一次性分配/解压到 GB 级（Android 上的直接 OOM）。
	MaxMemPackSlotBytes uint32 = 64 * 1024 * 1024
)

// YssdLayout 是存档容器的结构裁决（**不看版本号**）。
//
//   - [YssdLayoutModern]：头 `+0x0C` = 偏移表容量（官方 0x400），随后是
//     容量 × u32 偏移表，块体带 clen/ulen + 压缩层；
//   - [YssdLayoutLegacy]：头 `+0x0C` = 0，`+0x08` = 记录数，记录从 `+0x10`
//     起：`id u32 + btype u8 + strict u8 + var u16 + 自描述载荷`，载荷
//     **不压缩**。0.263 官方 `save/{gsd,kidoku,seld}.sd` 三份文件自证。
type YssdLayout int

const (
	// YssdLayoutModern 是带偏移表的现代块表。
	YssdLayoutModern YssdLayout = iota
	// YssdLayoutLegacy 是 0.263 的旧式记录容器（无偏移表、不压缩）。
	YssdLayoutLegacy
)

// String 是布局的规范名（诊断/测试）。
func (l YssdLayout) String() string {
	if l == YssdLayoutLegacy {
		return "legacy"
	}
	return "modern"
}

// YssdEntry 是一个 YSSD 块。
//
// Compressed 是现代布局的压缩载荷；Raw 是旧式布局的**未压缩**载荷
// （两者恰有一个非 nil）。
type YssdEntry struct {
	Dno        uint32
	Btype      byte
	Strict     byte
	VarID      uint16
	Ulen       uint32
	Compressed []byte
	// Raw 是旧式记录容器的未压缩载荷（现代布局为 nil）。
	Raw []byte
}

// Decompress 解压载荷。两代压缩层并存：先 zlib 后 Snappy。
//
// 通用路径只认两种整块压缩流；旧式记录本就未压缩，直接返回 Raw。
// DNO=1024 的 500 槽内存包**不在这里**按 DNO 分流（调用方走
// [DecodeMemPack]，与参考实现的 `load_mem_pack` 同口径）。
func (e *YssdEntry) Decompress(origin string) ([]byte, diag.Diag) {
	if e.Raw != nil {
		return append([]byte(nil), e.Raw...), diag.Diag{}
	}
	return decompressPayload(e.Compressed, e.Ulen, origin, e.Dno)
}

// YssdSave 是已解析的存档容器。
type YssdSave struct {
	Version uint32
	// Layout 是结构裁决出的布局（现代块表 / 0.263 旧式记录）。
	Layout  YssdLayout
	Entries []YssdEntry
	index   []int // 现代布局：DNO → Entries 下标；-1 = 空槽
	// legacyIndex 是旧式布局的 DNO → Entries 下标。
	//
	// 为什么不用同一个扁平切片：旧式记录的 id 不受 `1..=1024` 限制
	// （0.263 的存档界面用 1301..1307 / 2010），伪造的超大 id 会让
	// `make([]int, id)` 直接 OOM。map 没有这个问题。
	legacyIndex map[uint32]int
}

// ParseYssd 从字节解析（头 + 偏移表 + 全部块）。
func ParseYssd(buf []byte, origin string) (YssdSave, diag.Diag) {
	var out YssdSave
	header, d := ReadHeader(buf, origin, [4]byte{'Y', 'S', 'S', 'D'})
	if d.Code != "" {
		return out, d
	}
	out.Version = header.Version
	// 先用 uint32 做上界判断再转 int：32 位目标上 int(0xFFFF_FFFF) 是 -1，
	// 若先转再判会让"超大容量"绕过上界检查，随后 make([]int, -1) 直接 panic。
	capacityU32 := header.Word0C
	if capacityU32 == 0 {
		// 结构裁决：没有偏移表 ⇒ 旧式记录容器（0.263 官方三份系统存档
		// gsd/kidoku/seld 逐条解析恰好到文件尾）。
		return parseYssdLegacy(header, buf, origin)
	}
	out.Layout = YssdLayoutModern
	// u16::MAX+1 = 65536 是合法上界：DNO 是 1 基，槽号 1..=65536，最高的
	// DNO=65536 恰好用满 u16 槽位的全部取值。只有 >65536 才无处寻址。
	if capacityU32 > 0x10000 {
		return out, diag.AtData(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat), origin, 0x0C,
			"YSSD 偏移表容量 %#x 超出 16 位块号槽上限", capacityU32)
	}
	capacity := int(capacityU32)
	tableEnd := 0x10 + capacity*4
	if tableEnd < 0x10 {
		return out, diag.AtData(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat), origin, 0x0C,
			"YSSD 偏移表容量导致表长溢出")
	}
	if len(buf) < tableEnd {
		return out, Truncated(origin, tableEnd, len(buf), "YSSD 头+偏移表")
	}
	out.index = make([]int, capacity)
	for i := range out.index {
		out.index[i] = -1
	}
	// 块区按文件顺序连续落盘；块数来自头部 +0x08。
	// **不遍历整张偏移表**：写盘器只回填真实 DNO 的槽位，未使用槽位可能
	// 保留未初始化垃圾。引擎按 DNO 查表，从不读未使用槽。
	//
	// 块数按 **uint64** 计数：u32 直接转 int 在 32 位目标上是负数，循环会被
	// 整体跳过，于是"4 亿块 + 全零尾巴"的空文件会被当成合法的空存档接受。
	// 参考实现按 usize 计数，第一个块就越界失败。
	blockCount := uint64(header.Word08)
	at := tableEnd
	for i := uint64(0); i < blockCount; i++ {
		headEnd, d := CheckedAt(at, 0x10, origin)
		if d.Code != "" {
			return out, d
		}
		if headEnd > len(buf) {
			return out, Truncated(origin, headEnd, len(buf), "YSSD 块头")
		}
		dno := U32At(buf, at)
		// 容量上界已保证 ≤ 65536，所以 dno 落在 1..=capacity 时 int(dno) 必然
		// 在 int 正值范围内（32 位目标也一样）。先用 uint64 判界，避免
		// int(dno) 对 ≥2^31 的值溢出成负数后再靠巧合判对。
		if dno == 0 || uint64(dno) > uint64(capacity) {
			return out, diag.AtData(diag.Fatal(diag.CodeCount, diag.BoundaryFormat), origin, at,
				"YSSD 块 %d 的 DNO=%d 不在 1..=%d", i, dno, capacity)
		}
		slot := int(dno) - 1
		if out.index[slot] >= 0 {
			return out, diag.AtData(diag.Fatal(diag.CodeCount, diag.BoundaryFormat), origin, at,
				"YSSD 块 %d: DNO=%d 重复", i, dno)
		}
		// 真实 DNO 的表项必须回指本块（官方容器两处一致）。表项按无符号口径
		// 比：u32 → int 在 32 位目标上成负数，会与被比较的实际偏移"恰好不等"，
		// 报出误导性的"块号与偏移表不符"。
		tableOff := U32At(buf, 0x10+slot*4)
		if uint64(tableOff) != uint64(at) {
			return out, diag.AtData(diag.Fatal(diag.CodeCount, diag.BoundaryFormat), origin, 0x10+slot*4,
				"YSSD 块号与偏移表不符: DNO=%d 表项=%#x, 实际块偏移=%#x", dno, tableOff, at)
		}
		payloadAt := at + 0x10
		clen := U32At(buf, at+8)
		// 压缩长是 u32，必须无符号判界（spanEndU32 内部按 uint64 求和）。
		end, d := spanEndU32(payloadAt, clen, len(buf), origin, "YSSD 块载荷")
		if d.Code != "" {
			return out, d
		}
		out.index[slot] = len(out.Entries)
		out.Entries = append(out.Entries, YssdEntry{
			Dno:        dno,
			Btype:      buf[at+4],
			Strict:     buf[at+5],
			VarID:      U16At(buf, at+6),
			Ulen:       U32At(buf, at+12),
			Compressed: append([]byte(nil), buf[payloadAt:end]...),
		})
		at = end
	}
	if !IsZeroTail(buf, at) {
		return out, diag.AtData(diag.Fatal(diag.CodeCount, diag.BoundaryFormat), origin, at,
			"YSSD 块区之后仍有 %d 字节非零尾随（块数 %d）", len(buf)-at, blockCount)
	}
	return out, diag.Diag{}
}

// IsMemPackSlot 报告该 DNO 是否是 `SAVE[MEM=99999]` 的 500 槽内存包槽。
//
// **不是保留号**：带 MEM 能力的构建里普通 `SAVE[DNO=1024]` 与其它 DNO
// 同路；只是 `MEM=99999` 的包也写在同一块号（DIV-RT-078）。调用方是否
// 走内存包解释由「命令表是否带 MEM」门控，不能只看 DNO。
func (s *YssdSave) IsMemPackSlot(dno uint32) bool { return dno == MemPackDNO }

// parseYssdLegacy 解析旧式记录容器（`+0x0C == 0`）。
//
// 布局（0.263 官方 `gsd/kidoku/seld.sd` 三份产物自证）：
// `magic + 版本 0x107 + 记录数 + 0`，随后逐条
// `id u32 + btype u8 + strict u8 + var u16 + 未压缩载荷`。
// `btype 0` 的载荷与 [YssdValue] 同构（自描述长度），因此记录无需
// `clen/ulen`；解析按值头长度推进，必须恰好走到文件尾。
func parseYssdLegacy(header Header, buf []byte, origin string) (YssdSave, diag.Diag) {
	var out YssdSave
	out.Version = header.Version
	out.Layout = YssdLayoutLegacy
	out.legacyIndex = map[uint32]int{}
	count := uint64(header.Word08)
	var prevDNO uint32
	at := 0x10
	for i := uint64(0); i < count; i++ {
		headEnd, d := CheckedAt(at, 8, origin)
		if d.Code != "" {
			return out, d
		}
		if headEnd > len(buf) {
			return out, Truncated(origin, headEnd, len(buf), "YSSD 旧式记录头")
		}
		dno := U32At(buf, at)
		// 官方记录按 id 升序（gsd = 1,2,3,4,11,12,13）；0/倒序说明布局
		// 判断错了，不能当成"空槽"放行。
		if dno == 0 || dno <= prevDNO {
			return out, diag.AtData(diag.Fatal(diag.CodeCount, diag.BoundaryFormat), origin, at,
				"YSSD 旧式记录 %d: id=%d 非升序(前一条 %d)", i, dno, prevDNO)
		}
		// 每条记录至少 8 字节（id+btype+strict+var），所以 id ≤ 文件长是
		// 结构自证上界。
		if uint64(dno) > uint64(len(buf)) {
			return out, diag.AtData(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat), origin, at,
				"YSSD 旧式记录 %d: id=%d 超过文件长 %d", i, dno, len(buf))
		}
		prevDNO = dno
		btype := buf[at+4]
		strict := buf[at+5]
		varID := U16At(buf, at+6)
		payloadAt := at + 8
		// btype 0 = YssdValue(自描述长度)；btype 1 = 图像块
		// `[u32 A][u32 B][A][B]`（0.263 旧式记录不压缩）。其它类型未
		// 取证 ⇒ 显式拒绝，不猜偏移（会静默读错后续记录）。
		var rawEnd int
		switch btype {
		case 0:
			var d diag.Diag
			rawEnd, d = legacyValueEnd(buf, payloadAt, origin, dno)
			if d.Code != "" {
				return out, d
			}
		case 1:
			var d diag.Diag
			rawEnd, d = legacyImageEnd(buf, payloadAt, origin, dno)
			if d.Code != "" {
				return out, d
			}
		default:
			return out, diag.AtData(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat), origin, payloadAt,
				"YSSD 旧式记录 DNO=%d: btype=%d 载荷长度规则未取证", dno, btype)
		}
		raw := append([]byte(nil), buf[payloadAt:rawEnd]...)
		// 结构自检：值载荷必须闭合（type/dims/dlen 与元素数一致）。
		if btype == 0 {
			if _, d := ParseYssdValue(raw, origin, dno); d.Code != "" {
				return out, d
			}
		}
		// 旧式记录表没有偏移表：index 用 map（id 不受 1..=1024 限制）。
		out.legacyIndex[dno] = len(out.Entries)
		out.Entries = append(out.Entries, YssdEntry{
			Dno:    dno,
			Btype:  btype,
			Strict: strict,
			VarID:  varID,
			Ulen:   uint32(len(raw)),
			Raw:    raw,
		})
		at = rawEnd
	}
	// 旧式产物记录区连续到文件尾；允许零填充（防御性，目前语料无尾随）。
	if !IsZeroTail(buf, at) {
		return out, diag.AtData(diag.Fatal(diag.CodeCount, diag.BoundaryFormat), origin, at,
			"YSSD 旧式记录区之后仍有 %d 字节非零尾随(记录数 %d)", len(buf)-at, count)
	}
	return out, diag.Diag{}
}

// legacyValueEnd 计算旧式记录里 `YssdValue` 载荷的结束偏移（只读头，不解数据）。
func legacyValueEnd(buf []byte, at int, origin string, dno uint32) (int, diag.Diag) {
	if at+8 > len(buf) {
		return 0, Truncated(origin, at+8, len(buf), "YSSD 旧式值头")
	}
	ty := U32At(buf, at)
	if ty < 1 || ty > 3 {
		return 0, diag.AtData(diag.Fatal(diag.CodeCount, diag.BoundaryFormat), origin, at,
			"YSSD 旧式记录 DNO=%d: 值类型 %d 不在 1..=3", ty, dno)
	}
	dimRaw := U32At(buf, at+4)
	if dimRaw > 8 {
		return 0, diag.AtData(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat), origin, at+4,
			"YSSD 旧式记录 DNO=%d: 维数 %d > 8", dimRaw, dno)
	}
	dim := int(dimRaw)
	head := at + 8 + dim*4 + 4
	if head > len(buf) {
		return 0, Truncated(origin, head, len(buf), "YSSD 旧式值边界")
	}
	dlen := U32At(buf, at+8+dim*4)
	end, ok := u32Within(head, dlen, len(buf))
	if !ok {
		return 0, truncated64(origin, uint64(head)+uint64(dlen), len(buf), "YSSD 旧式值载荷")
	}
	return end, diag.Diag{}
}

// legacyImageEnd 计算旧式图像记录（`btype 1`）载荷的结束偏移：
// `[u32 A][u32 B][A 段][B 段]`。A 是描述符长度，B 是像素段长度
// （`w*h*4`）；两者都是自描述长度，旧式记录因此不需要 clen/ulen。
func legacyImageEnd(buf []byte, at int, origin string, dno uint32) (int, diag.Diag) {
	if at+8 > len(buf) {
		return 0, Truncated(origin, at+8, len(buf), "YSSD 旧式图像头")
	}
	aLen := U32At(buf, at)
	bLen := U32At(buf, at+4)
	if aLen == 0 || aLen > 0x10000 {
		return 0, diag.AtData(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat), origin, at,
			"YSSD 旧式记录 DNO=%d: 图像 A 段长度 %d 不在 1..=0x10000", dno, aLen)
	}
	if bLen == 0 {
		return 0, diag.AtData(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat), origin, at+4,
			"YSSD 旧式记录 DNO=%d: 图像 B 段长度为 0", dno)
	}
	base := uint64(at) + 8
	end := base + uint64(aLen) + uint64(bLen)
	if end > uint64(len(buf)) {
		return 0, truncated64(origin, end, len(buf), "YSSD 旧式图像载荷")
	}
	return int(end), diag.Diag{}
}

// Entry 按 DNO 取块（DNO 0 或不存在 = nil）。
func (s *YssdSave) Entry(dno uint32) *YssdEntry {
	if dno == 0 {
		return nil
	}
	if s.Layout == YssdLayoutLegacy {
		idx, ok := s.legacyIndex[dno]
		if !ok || idx < 0 || idx >= len(s.Entries) {
			return nil
		}
		return &s.Entries[idx]
	}
	// 先在 uint32 口径判界，再转 int：32 位目标上 int(dno) 对 ≥2^31 的值
	// 是负数，`slot < 0` 虽也能得到 nil，但那是靠"溢出恰好为负"的巧合；
	// 用 uint64 比较后，dno ≤ len(index) ≤ 65536，slot 一定非负。
	if uint64(dno) > uint64(len(s.index)) {
		return nil
	}
	slot := int(dno) - 1
	if s.index[slot] < 0 {
		return nil
	}
	return &s.Entries[s.index[slot]]
}

// ZlibDecompress 是 zlib（RFC1950）解压，校验未压长闭合。
func ZlibDecompress(src []byte, expectedLen uint32, origin string, dno uint32) ([]byte, diag.Diag) {
	out, err := zlibDecompressRaw(src)
	if err != nil {
		return nil, codecDiag(origin, dno, "zlib 解压失败: "+err.Error())
	}
	if uint64(len(out)) != uint64(expectedLen) {
		return nil, codecDiag(origin, dno, fmt.Sprintf("zlib 解压长不符:头称 %d,实际 %d",
			expectedLen, len(out)))
	}
	return out, diag.Diag{}
}

func zlibDecompressRaw(src []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

// ZlibCompressLevel1 是 compress2(level=1) 等价压缩（0.495 官方写盘形态）。
func ZlibCompressLevel1(raw []byte) []byte { return zlibCompressAt(raw, 1) }

// ZlibCompressLevel9 是 v555 缩略图块专用的 zlib level 9（`78 da`）。
//
// 证据：官方 `<v555-kuro>/save00001.sd` DNO=3 的压缩流按 level 8/9 重压
// **逐字节一致**；同文件的变量块仍可是 Snappy ⇒ 图像块有独立压缩路径。
func ZlibCompressLevel9(raw []byte) []byte { return zlibCompressAt(raw, 9) }

func zlibCompressAt(raw []byte, level int) []byte {
	var buf bytes.Buffer
	w, _ := zlib.NewWriterLevel(&buf, level)
	_, _ = w.Write(raw)
	_ = w.Close()
	return buf.Bytes()
}

// ---------------------------------------------------- SAVE[MEM=99999] 内存包

// MemPackSlot 是内存包的一条槽（`u32 raw_len | u32 comp_len | zlib`）。
//
// 空槽 = RawLen 0 / CompLen 0 且不写数据（仍占 8 字节）。
type MemPackSlot struct {
	// Raw 是未压缩槽字节（空槽为 nil）；未压缩长从 len(Raw) 得。
	Raw []byte
}

// MemPack 是 `SAVE[MEM=99999]` 的 500 槽打包结果。
//
// 线形态（DIV-RT-056/075）：**完整 YSSD 块体**的 12 字节块头
// `btype=0 | strict=1 | var=0 | u32 packed_total | u32 unpacked_total`
// + 500 条槽记录。它直接作为 DNO=1024 的块体写出，**载荷里没有第二份
// 12 字节头**。
type MemPack struct {
	// Slots 是 0..=499 号内存槽（空槽 Raw 为 nil）。
	Slots []MemPackSlot
}

// NewMemPack 按 500 槽容量建包。
func NewMemPack() *MemPack { return &MemPack{Slots: make([]MemPackSlot, MemPackSlots)} }

// SetSlot 写入一号槽的未压缩字节（nil/空 = 空槽）。
func (p *MemPack) SetSlot(slot uint32, raw []byte) {
	if slot >= MemPackSlots {
		return
	}
	p.ensureSlots()
	if len(raw) == 0 {
		p.Slots[slot].Raw = nil
		return
	}
	p.Slots[slot].Raw = append([]byte(nil), raw...)
}

// ensureSlots 补齐零值 MemPack 的槽数组（避免越界写入 panic）。
func (p *MemPack) ensureSlots() {
	if len(p.Slots) < MemPackSlots {
		grown := make([]MemPackSlot, MemPackSlots)
		copy(grown, p.Slots)
		p.Slots = grown
	}
}

// Slot 取一号槽的未压缩字节（空槽 nil）。
func (p *MemPack) Slot(slot uint32) []byte {
	if slot >= MemPackSlots || p.Slots[slot].Raw == nil {
		return nil
	}
	return p.Slots[slot].Raw
}

// EncodeMemPack 产出**完整 YSSD 块体**（12 字节头 + 500 条槽记录）。
//
// 槽压缩层固定 zlib level 1（`78 01`），与容器变量块的 zlib/Snappy 层
// 相互独立（参考实现 `DAT_00872164 == 0` 分支，555/0.481/0.500 官方样本
// 均 `78 01`）。
func EncodeMemPack(p *MemPack) []byte {
	body := make([]byte, 0, MemPackSlots*8)
	var packedTotal uint64
	var unpackedTotal uint64
	for slot := uint32(0); slot < MemPackSlots; slot++ {
		raw := p.Slot(slot)
		var compressed []byte
		if len(raw) > 0 {
			compressed = ZlibCompressLevel1(raw)
		}
		packedTotal += 8 + uint64(len(compressed))
		unpackedTotal += 8 + uint64(len(raw))
		body = appendLE32(body, uint32(len(raw)))
		body = appendLE32(body, uint32(len(compressed)))
		body = append(body, compressed...)
	}
	out := make([]byte, 0, 12+len(body))
	out = append(out, 0, 1)
	out = appendLE16(out, 0)
	out = appendLE32(out, uint32(packedTotal))
	out = appendLE32(out, uint32(unpackedTotal))
	return append(out, body...)
}

// DecodeMemPack 解析 DNO=1024 块的**块体**（12 字节头 + 500 条槽记录）。
//
// 与参考 `load_mem_pack` 同口径：
//   - 块头必须是 `0/1/0`；`ulen` 必须等于 Σ(8 + raw_len)；
//   - 槽区消耗必须恰好等于载荷长（且 `clen` 与槽头推算一致）；
//   - 空槽 `raw_len == 0` 时 `comp_len` 必须 0；
//   - 槽用 zlib 解压并按 `raw_len` 闭合。
//
// 返回的 [MemPack] 只含非空槽（空槽 Raw 为 nil）。
func DecodeMemPack(entry *YssdEntry, origin string) (*MemPack, diag.Diag) {
	if entry.Btype != 0 || entry.Strict != 1 || entry.VarID != 0 {
		return nil, diag.AtData(diag.Fatal(diag.CodeYssdCodec, diag.BoundaryFormat), origin, 0,
			"DNO=1024 块头非 0/1/0: btype=%d strict=%d var=%d",
			entry.Btype, entry.Strict, entry.VarID)
	}
	payload := entry.Compressed
	p := NewMemPack()
	var packedTotal uint64
	var unpackedTotal uint64
	off := 0
	for slot := uint32(0); slot < MemPackSlots; slot++ {
		if off+8 > len(payload) {
			return nil, diag.AtData(diag.Fatal(diag.CodeYssdCodec, diag.BoundaryFormat), origin, off,
				"DNO=1024 槽 %d 头越界(off=%d)", slot, off)
		}
		rawLen := U32At(payload, off)
		compLen := U32At(payload, off+4)
		off += 8
		packedTotal += 8 + uint64(compLen)
		unpackedTotal += 8 + uint64(rawLen)
		if rawLen == 0 {
			if compLen != 0 {
				return nil, diag.AtData(diag.Fatal(diag.CodeYssdCodec, diag.BoundaryFormat), origin, off-8,
					"DNO=1024 槽 %d raw_len=0 但 comp_len=%d", slot, compLen)
			}
			continue
		}
		// 逐槽上界先于解压：参考 `load_mem_pack` 在 `zlib_decompress` 之前
		// 用 `raw_len > MAX_MEM_SLOT_BYTES` 拒绝，避免不可信存档驱动 GB 级分配。
		if rawLen > MaxMemPackSlotBytes {
			return nil, diag.AtData(diag.Fatal(diag.CodeYssdCodec, diag.BoundaryFormat), origin, off-8,
				"DNO=1024 槽 %d raw_len=%d 超过上限 %d", slot, rawLen, MaxMemPackSlotBytes)
		}
		end, ok := u32Within(off, compLen, len(payload))
		if !ok {
			return nil, diag.AtData(diag.Fatal(diag.CodeYssdCodec, diag.BoundaryFormat), origin, off,
				"DNO=1024 槽 %d 压缩数据越界(off=%d, len=%d)", slot, off, compLen)
		}
		// 槽流是有界解压：raw_len 已是上界，zlib 流再多产出 1 字节即失败，
		// 不先整段解进内存再比较（参考同一语义，ZlibDecompressBounded）。
		raw, err := ZlibDecompressBounded(payload[off:end], rawLen)
		if err != nil {
			return nil, diag.AtData(diag.Fatal(diag.CodeYssdCodec, diag.BoundaryFormat), origin, off,
				"DNO=1024 槽 %d: %v", slot, err)
		}
		p.Slots[slot].Raw = raw
		off = end
	}
	if off != len(payload) || packedTotal != uint64(len(payload)) {
		return nil, diag.AtData(diag.Fatal(diag.CodeYssdCodec, diag.BoundaryFormat), origin, off,
			"DNO=1024 槽区长度不符: 消耗 %d/%d", off, len(payload))
	}
	// 无符号口径比较：packedTotal 是 uint64，直接与 u32 头比会在 >4GB 时截断。
	if uint64(entry.Ulen) != unpackedTotal {
		return nil, diag.AtData(diag.Fatal(diag.CodeYssdCodec, diag.BoundaryFormat), origin, 0,
			"DNO=1024 块头 ulen=%d 与槽头推算 %d 不符", entry.Ulen, unpackedTotal)
	}
	return p, diag.Diag{}
}

func codecDiag(origin string, dno uint32, detail string) diag.Diag {
	return diag.AtData(diag.Fatal(diag.CodeYssdCodec, diag.BoundaryFormat), origin, 0,
		"DNO=%d: %s", dno, detail)
}

// BlockCodec 是块载荷压缩层。
type BlockCodec int

const (
	BlockCodecZlib BlockCodec = iota
	BlockCodecSnappy
)

func (c BlockCodec) String() string {
	if c == BlockCodecSnappy {
		return "snappy"
	}
	return "zlib"
}

// ParseBlockCodec 是宿主值 → 压缩层（全平台唯一一份解析）。
//
// 大小写不敏感 + 两侧空白容忍：CLI 旗标、Android run-config.json、以后 wasm
// 的配置键都走这里，同一份输入在不同宿主不该得到不同结论。
// 调用方若需要错误文案，用 ParseBlockCodecErr；本函数保留 bool 形态给既有
// 调用点（它们只需要"是否合法"）。
func ParseBlockCodec(value string) (BlockCodec, bool) {
	codec, err := ParseBlockCodecErr(value)
	return codec, err == nil
}

// ParseBlockCodecErr 同 ParseBlockCodec，但返回 Rust `BlockCodec::parse`
// 的错误文案（列出全部合法取值）。
//
// 注意文案里的 `other` 是 **trim 后、折叠大小写后**的值：报错要显示真正
// 被比较的形态，否则用户看到 ` Snappy ` 会以为大小写敏感。
func ParseBlockCodecErr(value string) (BlockCodec, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "zlib":
		return BlockCodecZlib, nil
	case "snappy":
		return BlockCodecSnappy, nil
	default:
		return BlockCodecZlib, fmt.Errorf("save_codec 只接受 zlib|snappy,收到 `%s`",
			strings.ToLower(strings.TrimSpace(value)))
	}
}

// IsMemPackSlot 报告 DNO 是否是内存包槽（1024）。
//
// 同 [YssdSave.IsMemPackSlot]：只是**指出该块可能承载** `SAVE[MEM=99999]`
// 的 500 槽包；是否按包解释由调用方的 MEM 能力门控决定（0.495/0.479 的
// 1024 是普通块）。DNO=1024 的载荷不是普通单层压缩流，不能拿去学压缩层。
func IsMemPackSlot(dno uint32) bool { return dno == MemPackDNO }

// IsNestedContainerSlot 是旧名（**语义已勘误**）：保留符号给既有调用点，
// 等价于 [IsMemPackSlot]。旧 DIV-RT-056 的"嵌套容器/第二段"定性已被
// DIV-RT-075 更正为 500 槽固定表。
func IsNestedContainerSlot(dno uint32) bool { return dno == MemPackDNO }

// DefaultContainerVersion 是无盘上存档、也探测不到官方 exe 常量时的写盘
// 容器版本默认值（容器版本是写盘器常量，与 yscfg/引擎版本无关）。
func (c BlockCodec) DefaultContainerVersion() uint32 {
	if c == BlockCodecSnappy {
		return 0x1E1
	}
	return 0x1E0
}

func (c BlockCodec) compress(raw []byte) []byte {
	if c == BlockCodecSnappy {
		return SnappyCompress(raw)
	}
	return ZlibCompressLevel1(raw)
}

// DetectBlockCodec 从一条已解析块判定压缩层（对应 Rust `BlockCodec::detect`）。
//
// 只用于"同目录存档用哪一层"的学习，不参与解码决策（解码始终先试 zlib
// 再试 snappy）。btype > 1 与嵌套容器槽返回 false：它们的载荷不是单层
// 压缩流，拿去做 RFC1950 头校验会把 zlib 存档误判成 Snappy。
func DetectBlockCodec(entry *YssdEntry) (BlockCodec, bool) {
	return BlockCodecZlib.Detect(entry)
}

// Detect 从一条已解析块判定压缩层（只用于学习同目录存档用哪一层）。
func (c BlockCodec) Detect(entry *YssdEntry) (BlockCodec, bool) {
	if entry.Raw != nil || entry.Dno == MemPackDNO || entry.Btype > 1 {
		return BlockCodecZlib, false
	}
	if looksLikeZlib(entry.Compressed) {
		return BlockCodecZlib, true
	}
	return BlockCodecSnappy, true
}

// LooksLikeZlib 是 RFC1950 头校验：CMF 低 4 位 = 8（deflate），
// 且 (CMF<<8 | FLG) % 31 == 0。
func looksLikeZlib(src []byte) bool {
	if len(src) < 2 {
		return false
	}
	cmf, flg := src[0], src[1]
	return cmf&0x0F == 8 && (uint32(cmf)*256+uint32(flg))%31 == 0
}

// EncodeBlockBody 是块体（dno u32 之后）的默认压缩编码。
func EncodeBlockBody(btype, strict byte, varID uint16, rawPayload []byte) []byte {
	return encodeBlockBodyWith(BlockCodecZlib, btype, strict, varID, rawPayload)
}

// EncodeBlockBodyWith 同 EncodeBlockBody，压缩层由调用方指定。
func EncodeBlockBodyWith(codec BlockCodec, btype, strict byte, varID uint16, rawPayload []byte) []byte {
	return encodeBlockBodyWith(codec, btype, strict, varID, rawPayload)
}

// EncodeBlockBodyZlib9 是 v555 缩略图块专用（压缩层固定 zlib level 9）。
func EncodeBlockBodyZlib9(btype, strict byte, varID uint16, rawPayload []byte) []byte {
	compressed := ZlibCompressLevel9(rawPayload)
	out := make([]byte, 0, 12+len(compressed))
	out = append(out, btype, strict)
	out = appendLE16(out, varID)
	out = appendLE32(out, uint32(len(compressed)))
	out = appendLE32(out, uint32(len(rawPayload)))
	out = append(out, compressed...)
	return out
}

func encodeBlockBodyWith(codec BlockCodec, btype, strict byte, varID uint16, rawPayload []byte) []byte {
	compressed := codec.compress(rawPayload)
	out := make([]byte, 0, 12+len(compressed))
	out = append(out, btype, strict)
	out = appendLE16(out, varID)
	out = appendLE32(out, uint32(len(compressed)))
	out = appendLE32(out, uint32(len(rawPayload)))
	out = append(out, compressed...)
	return out
}

func appendLE16(dst []byte, v uint16) []byte {
	return append(dst, byte(v), byte(v>>8))
}

// YssdWriter 是存档容器写出器（SAVE[FILE] 刷盘形态）。
//
// 登记用切片而非 map：Rust `YssdWriter` 的 `block_count` 报告的是**登记次数**
// （含同 DNO 重复登记），而 build 时同 DNO 后登记者覆盖。若直接用 map，
// block_count 会变成"互异 DNO 数"，与参考实现对拍时会差 —— 而调用方
// 用它判断"这一帧写了几块"（重复登记是 SAVE 连续触发的正常形态）。
type YssdWriter struct {
	blocks  []yssdBlock
	version uint32
}

type yssdBlock struct {
	dno  uint32
	body []byte
}

// NewYssdWriter 指定写出的容器版本（调用方从源文件/同目录存档学习，不猜）。
func NewYssdWriter(version uint32) *YssdWriter {
	return &YssdWriter{version: version}
}

// MaxDNO 是官方 SAVE/LOAD 手册值域上限（1..=1024）。
//
// 与 DefaultOffsetTableLen（0x400）无关：偏移表容量是容器布局，DNO 值域是
// 脚本契约。写盘器用这张表填偏移表，所以 MaxDNO 不得超过
// DefaultOffsetTableLen —— 当前两者恰好相等（1024 = 0x400）。
const MaxDNO uint32 = 1024

// SetBlock 登记一块（DNO 1..=1024；同 DNO 后登记者覆盖）。
//
// 只登记不校验 DNO 值域：Rust 那边越界只是 debug_assert（release 构建里
// 不生效）。Go 侧若 panic 会让"脚本给了非法 DNO"变成进程崩溃，
// 而官方行为是写出一份引擎读不回的存档 —— 那是数据问题，不是崩点。
func (w *YssdWriter) SetBlock(dno uint32, body []byte) {
	w.blocks = append(w.blocks, yssdBlock{dno: dno, body: body})
}

// BlockCount 是已登记块数（含同 DNO 的重复登记，与 Rust 一致）。
func (w *YssdWriter) BlockCount() int { return len(w.blocks) }

// Build 产出完整 .sd 字节（块按 DNO 升序；同 DNO 后登记者覆盖）。
func (w *YssdWriter) Build() []byte {
	// 同 DNO 覆盖：保留每个 DNO 的最后一次登记，再按 DNO 升序落盘
	// （官方产物实测：extra 11,12,21,22,31,41；gsd 1..4；save30001 1..8 均升序）。
	latest := make(map[uint32][]byte, len(w.blocks))
	for _, blk := range w.blocks {
		latest[blk.dno] = blk.body
	}
	dnos := make([]uint32, 0, len(latest))
	for dno := range latest {
		dnos = append(dnos, dno)
	}
	// 升序排序（插入排序足够：块数通常 < 100）。
	for i := 1; i < len(dnos); i++ {
		for j := i; j > 0 && dnos[j] < dnos[j-1]; j-- {
			dnos[j], dnos[j-1] = dnos[j-1], dnos[j]
		}
	}
	out := make([]byte, 0, int(DefaultTableEnd)+len(dnos)*64)
	out = append(out, []byte(YssdMagic)...)
	out = appendLE32(out, w.version)
	out = appendLE32(out, uint32(len(dnos)))
	out = appendLE32(out, DefaultOffsetTableLen)
	tableAt := len(out)
	out = append(out, make([]byte, DefaultOffsetTableLen*4)...)
	for _, dno := range dnos {
		off := uint32(len(out))
		out = appendLE32(out, dno)
		out = append(out, latest[dno]...)
		// 这里**刻意不做 DNO 值域兜底**：参考实现的 SetBlock 只有 debug_assert，
		// Build 里 `(dno as usize - 1)*4` 对 DNO=0 会下溢、对 >1024 会写到偏移表
		// 之外，两种构建下都 panic。本层保持一致（不悄悄丢块、不写半截表），
		// 调用方负责只登记合法 DNO（手册 file/save.html 值域 1..=1024）。
		cell := tableAt + (int(dno)-1)*4
		putLE32(out[cell:cell+4], off)
	}
	return out
}

// YssdLegacyWriter 是旧式记录容器写出器（0.263 布局；与现代块表不同）。
//
// 记录 = `id u32 + btype u8 + strict u8 + var u16 + 未压缩载荷`，按 id
// 升序；头 = `magic + 版本 + 记录数 + 0`。没有偏移表，id 也不受现代
// `1..=1024` 手册值域限制（0.263 官方的存档界面用 1301..1307 / 2010
// 作为槽位元数据块号）。
//
// 保留 btype/strict/var 与未压缩载荷，因此对官方产物 parse→rebuild
// 逐字节一致（`yssd_legacy` 回归）。
type YssdLegacyWriter struct {
	version uint32
	blocks  map[uint32]legacyRecord
}

type legacyRecord struct {
	btype  byte
	strict byte
	varID  uint16
	raw    []byte
}

// NewYssdLegacyWriter 指定写出的容器版本（调用方从源文件/同目录存档学习）。
func NewYssdLegacyWriter(version uint32) *YssdLegacyWriter {
	return &YssdLegacyWriter{version: version, blocks: map[uint32]legacyRecord{}}
}

// SetBlock 登记一条记录；同 id 后登记者覆盖。
func (w *YssdLegacyWriter) SetBlock(dno uint32, btype, strict byte, varID uint16, raw []byte) {
	w.blocks[dno] = legacyRecord{btype: btype, strict: strict, varID: varID, raw: raw}
}

// BlockCount 是已登记记录数（互异 id 数）。
func (w *YssdLegacyWriter) BlockCount() int { return len(w.blocks) }

// Build 产出完整旧式 .sd 字节（记录按 id 升序）。
func (w *YssdLegacyWriter) Build() []byte {
	dnos := make([]uint32, 0, len(w.blocks))
	for dno := range w.blocks {
		dnos = append(dnos, dno)
	}
	for i := 1; i < len(dnos); i++ {
		for j := i; j > 0 && dnos[j] < dnos[j-1]; j-- {
			dnos[j], dnos[j-1] = dnos[j-1], dnos[j]
		}
	}
	out := make([]byte, 0, 0x10+len(dnos)*16)
	out = append(out, []byte(YssdMagic)...)
	out = appendLE32(out, w.version)
	out = appendLE32(out, uint32(len(dnos)))
	out = appendLE32(out, 0)
	for _, dno := range dnos {
		rec := w.blocks[dno]
		out = appendLE32(out, dno)
		out = append(out, rec.btype, rec.strict)
		out = appendLE16(out, rec.varID)
		out = append(out, rec.raw...)
	}
	return out
}

// --- 值载荷 ---

// YssdValueType 是值类型（容器内 ty u32）。
type YssdValueType int

const (
	YssdValueInt YssdValueType = iota + 1
	YssdValueFlt
	YssdValueStr
)

// Code 是容器内的 ty u32 取值（1=INT 2=FLT 3=STR）。
//
// 公开它是因为宿主侧（存档检查工具、诊断文案）要按容器值域比对，
// 而不是依赖枚举的内部次序 —— 内部次序一旦调整，序列化字节就会变。
func (t YssdValueType) Code() uint32 { return uint32(t) }

// code 是 Code 的内部简写（保持既有调用点不必改）。
func (t YssdValueType) code() uint32 { return t.Code() }

// YssdValue 是已解压的值载荷（块类型 0）。
//
// 布局：ty u32 + 维数 u32 + 边界 u32[维数] + 数据长 u32 + 数据。
// INT/FLT 每元素 8 字节；STR 每元素 `{u32 长度 + 字节}`。
type YssdValue struct {
	Ty   YssdValueType
	Dims []uint32
	Data []byte
}

// ElementCount 是元素总数（维数积；标量 = 1）。
//
// 乘法按 uint64 自然回绕，与参考实现的 `product::<u64>()`（release 构建下
// 同样回绕）一致：这里不额外做饱和，因为饱和值会被后续的
// "数据长恰好闭合"比较判为不符 —— 两者最终都落到同一条 fmt.count。
func (v *YssdValue) ElementCount() uint64 {
	if len(v.Dims) == 0 {
		return 1
	}
	var n uint64 = 1
	for _, d := range v.Dims {
		n *= uint64(d)
	}
	return n
}

// saturatedMul8 是 `n × 8` 的饱和版本（对应参考实现的 `saturating_mul(8)`）。
//
// 维数积可能极大；再乘 8 若回绕成小值，可能与恰好很小的 dlen 相等而放行
// 畸形载荷。饱和值（u64::MAX）一定不等于 dlen（dlen ≤ 4GB），因此稳定报
// "数据长与类型/维数闭合不符"（fmt.count）—— 与 Rust 同一条路径。
func saturatedMul8(n uint64) uint64 {
	if n > ^uint64(0)/8 {
		return ^uint64(0)
	}
	return n * 8
}

// ParseYssdValue 从已解压字节解析（结构闭合校验）。
func ParseYssdValue(raw []byte, origin string, dno uint32) (YssdValue, diag.Diag) {
	var out YssdValue
	if len(raw) < 8 {
		return out, Truncated(origin, 8, len(raw), "YSSD 值载荷头")
	}
	// ty 先按原始 u32 判值域：`YssdValueType(u32)` 转成有符号 int 后 0xFFFFFFFF
	// 变成 -1，`ty < 1` 的判定与 %d 文案都会显示 -1，而参考实现打印原始 u32 值。
	tyRaw := U32At(raw, 0)
	if tyRaw < 1 || tyRaw > 3 {
		return out, diag.AtData(diag.Fatal(diag.CodeCount, diag.BoundaryFormat), origin, 0,
			"DNO=%d: 值类型 %d 不在 1(INT)/2(FLT)/3(STR)", dno, tyRaw)
	}
	ty := YssdValueType(tyRaw)
	// 维数先按 u32 判上界再转 int：0xFFFF_FFFF 在 32 位目标上转成 -1，
	// `dim > 8` 会恒假，随后 make([]uint32, -1) 直接 panic。参考实现的
	// `dim > 8` 是 usize 比较，语义是"一律 fmt.limit"。
	dimRaw := U32At(raw, 4)
	if dimRaw > 8 {
		return out, diag.AtData(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat), origin, 4,
			"DNO=%d: 维数 %d > 8（引擎上限 900000 同族）", dno, dimRaw)
	}
	dim := int(dimRaw)
	dimsAt := 8
	dlenAt := dimsAt + dim*4
	if dlenAt+4 > len(raw) {
		return out, Truncated(origin, dlenAt+4, len(raw), "YSSD 值载荷边界")
	}
	out.Ty = ty
	out.Dims = make([]uint32, dim)
	for i := 0; i < dim; i++ {
		out.Dims[i] = U32At(raw, dimsAt+i*4)
	}
	dlenRaw := U32At(raw, dlenAt)
	dataAt := dlenAt + 4
	// 数据长按无符号判界：u32 → int 在 32 位目标上是负数，`dlen > 剩余` 恒假，
	// 随后 raw[dataAt:dataAt+dlen] 切片 panic。Rust 侧是 usize 比较后取切片。
	if uint64(dlenRaw) > uint64(len(raw)-dataAt) {
		return out, truncated64(origin, uint64(dataAt)+uint64(dlenRaw), len(raw), "YSSD 值载荷数据")
	}
	dlen := int(dlenRaw)
	out.Data = append([]byte(nil), raw[dataAt:dataAt+dlen]...)
	// 结构闭合：每类型的数据布局必须恰好装满。
	var elements uint64
	switch ty {
	case YssdValueInt, YssdValueFlt:
		// 参考实现用 `count.saturating_mul(8)`：维数积本身可能已回绕（8 维
		// u32 上限的乘积远超 u64），再乘 8 若也回绕成一个小值，就可能与
		// 真实 dlen 偶然相等而放行畸形载荷。饱和则一定不等于 dlen（dlen ≤ 4GB），
		// 稳定落到下面的 fmt.count。
		elements = saturatedMul8(out.ElementCount())
	case YssdValueStr:
		count := out.ElementCount()
		var cursor int
		for i := uint64(0); i < count; i++ {
			if cursor+4 > len(out.Data) {
				return out, Truncated(origin, dataAt+cursor+4, dataAt+len(out.Data), "STR 元素长度头")
			}
			lengthRaw := U32At(out.Data, cursor)
			cursor += 4
			// 元素长同样是 u32；负数会让 `length > 剩余` 恒假并把 cursor 往回
			// 挪，形成"看似能走完"的错位解析（甚至死循环）。按无符号判界。
			if uint64(lengthRaw) > uint64(len(out.Data)-cursor) {
				return out, truncated64(origin, uint64(dataAt+cursor)+uint64(lengthRaw),
					dataAt+len(out.Data), "DNO="+u32toa(dno)+"：STR 元素["+u64toa(i)+"]内容")
			}
			cursor += int(lengthRaw)
		}
		elements = uint64(cursor)
	}
	if uint64(dlen) != elements {
		return out, diag.AtData(diag.Fatal(diag.CodeCount, diag.BoundaryFormat), origin, dlenAt,
			"DNO=%d: 数据长 %d 与类型/维数闭合不符（应 %d）", dno, dlen, elements)
	}
	return out, diag.Diag{}
}

// Bytes 是序列化（ParseYssdValue 的逆）。
func (v *YssdValue) Bytes() []byte {
	out := make([]byte, 0, 12+len(v.Dims)*4+len(v.Data))
	out = appendLE32(out, v.Ty.code())
	out = appendLE32(out, uint32(len(v.Dims)))
	for _, d := range v.Dims {
		out = appendLE32(out, d)
	}
	out = appendLE32(out, uint32(len(v.Data)))
	out = append(out, v.Data...)
	return out
}

// YssdConfigPayload 是块类型 1 的配置块载荷。
//
// 布局：u32 段A长 + u32 段B长 + 段A + 段B。段内字段语义未逆向，
// 只保证结构往返。
type YssdConfigPayload struct {
	SectionA []byte
	SectionB []byte
}

// ParseYssdConfigPayload 解析配置块载荷。
func ParseYssdConfigPayload(raw []byte, origin string, dno uint32) (YssdConfigPayload, diag.Diag) {
	var out YssdConfigPayload
	if len(raw) < 8 {
		return out, Truncated(origin, 8, len(raw), "DNO="+u32toa(dno)+" 配置载荷头")
	}
	aLenRaw := U32At(raw, 0)
	bLenRaw := U32At(raw, 4)
	// 两段长都是 u32：按 uint64 求和判界。u32→int 在 32 位目标上是负数，
	// `aLen+bLen > 剩余` 会恒假，随后切片 panic；参考实现用
	// `saturating_add` 的 usize 比较，语义是"不闭合 ⇒ fmt.truncated"。
	total := uint64(aLenRaw) + uint64(bLenRaw)
	if total > uint64(len(raw)-8) {
		return out, truncated64(origin, 8+total, len(raw),
			"DNO="+u32toa(dno)+" 配置载荷段（头称 A="+u32toa(aLenRaw)+
				" B="+u32toa(bLenRaw)+"）")
	}
	aLen, bLen := int(aLenRaw), int(bLenRaw)
	out.SectionA = append([]byte(nil), raw[8:8+aLen]...)
	out.SectionB = append([]byte(nil), raw[8+aLen:8+aLen+bLen]...)
	return out, diag.Diag{}
}

// Bytes 是序列化。
func (p *YssdConfigPayload) Bytes() []byte {
	out := make([]byte, 0, 8+len(p.SectionA)+len(p.SectionB))
	out = appendLE32(out, uint32(len(p.SectionA)))
	out = appendLE32(out, uint32(len(p.SectionB)))
	out = append(out, p.SectionA...)
	out = append(out, p.SectionB...)
	return out
}

// YssdSubBlock 是块类型 2 的子块。
type YssdSubBlock struct {
	Pad        uint16
	VarID      uint16
	Ulen       uint32
	Compressed []byte
}

// Decompress 解压子块载荷。
func (s *YssdSubBlock) Decompress(origin string, dno uint32) ([]byte, diag.Diag) {
	return decompressPayload(s.Compressed, s.Ulen, origin, dno)
}

// decompressPayload 解压块载荷：两代压缩层并存 —— 0.495 SDK 语料 = zlib
// level 1；商业包（0.481，随包带 YSSnp.dll）= Google Snappy。
//
// 先 zlib 后 Snappy：zlib 是 SDK 形态、语料更多，先试它可以让常见的
// "zlib 存档"一次命中，不用为每个块付一次 Snappy 解析代价。两者都失败才
// 报 fmt.yssd.codec，且**两个错误都要进文案** —— 否则只看到"不是 zlib"
// 的运维会以为文件坏了，而实际是 snappy 解压时长度不符。
func decompressPayload(src []byte, expectedLen uint32, origin string, dno uint32) ([]byte, diag.Diag) {
	raw, zerr := ZlibDecompress(src, expectedLen, origin, dno)
	if zerr.Code == "" {
		return raw, diag.Diag{}
	}
	raw2, serr := SnappyDecompress(src, expectedLen)
	if serr == nil {
		return raw2, diag.Diag{}
	}
	return nil, codecDiag(origin, dno, fmt.Sprintf(
		"压缩层既不是 zlib 也不是 snappy(zlib: %s;snappy: %v)", zerr.Detail, serr))
}

// ParseMultiPayload 解析块类型 2 的外层裸载荷（子块首尾相接）。
func ParseMultiPayload(raw []byte, origin string, dno uint32) ([]YssdSubBlock, diag.Diag) {
	var subs []YssdSubBlock
	cursor := 0
	for cursor < len(raw) {
		if cursor+12 > len(raw) {
			return nil, Truncated(origin, cursor+12, len(raw),
				"DNO="+u32toa(dno)+" 多变量子块头")
		}
		pad := U16At(raw, cursor)
		varID := U16At(raw, cursor+2)
		clen := U32At(raw, cursor+4)
		ulen := U32At(raw, cursor+8)
		cursor += 12
		// 子块压缩长是 u32：无符号判界（u32→int 的负数会让检查恒假，
		// 随后 raw[cursor:cursor+clen] 切片 panic）。
		end, ok := u32Within(cursor, clen, len(raw))
		if !ok {
			// 文案与参考实现逐字一致（这里不带 DNO 前缀：Rust 该分支的 what
			// 就是 "YSSD 多变量子块载荷"，DNO 只在子块头截断时才带）。
			return nil, truncated64(origin, uint64(cursor)+uint64(clen), len(raw),
				"YSSD 多变量子块载荷")
		}
		subs = append(subs, YssdSubBlock{
			Pad: pad, VarID: varID, Ulen: ulen,
			Compressed: append([]byte(nil), raw[cursor:end]...),
		})
		cursor = end
	}
	return subs, diag.Diag{}
}

// YssdSubBlockRaw 是 EncodeMultiBody 的输入。
type YssdSubBlockRaw struct {
	VarID uint16
	Raw   []byte
}

// EncodeMultiBody 编码块类型 2 块体（默认 zlib）。
func EncodeMultiBody(subs []YssdSubBlockRaw) []byte {
	return EncodeMultiBodyWith(BlockCodecZlib, subs)
}

// EncodeMultiBodyWith 同 EncodeMultiBody，压缩层由调用方指定。
func EncodeMultiBodyWith(codec BlockCodec, subs []YssdSubBlockRaw) []byte {
	inner := make([]byte, 0, 64)
	var ulenTotal uint64
	for _, sub := range subs {
		compressed := codec.compress(sub.Raw)
		inner = appendLE16(inner, 0x0100)
		inner = appendLE16(inner, sub.VarID)
		inner = appendLE32(inner, uint32(len(compressed)))
		inner = appendLE32(inner, uint32(len(sub.Raw)))
		inner = append(inner, compressed...)
		ulenTotal += uint64(len(sub.Raw)) + 12
	}
	out := make([]byte, 0, 12+len(inner))
	out = append(out, 2, 1)
	out = appendLE16(out, 0)
	out = appendLE32(out, uint32(len(inner)))
	out = appendLE32(out, uint32(ulenTotal))
	out = append(out, inner...)
	return out
}
