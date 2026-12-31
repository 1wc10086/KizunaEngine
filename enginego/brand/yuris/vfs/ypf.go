package vfs

import (
	"bytes"
	"sort"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// .ypf 封包数据源。
//
// 两代条目布局，由**固定候选 + 结构校验**裁决（版本号不参与）：
//
//   - Meta22（官方 YSPac 0.495）：u64 dataOffset + Murmur2 名字/负载；
//   - Meta18（v473 商业包）：u32 dataOffset + CRC32 名字 + Adler32 负载。
//
// 名字长度表同时枚举 V000 / V004 / V010 / V500；名字 XOR key 先试提示值，
// 再试 0xFF/0xC9/0xBF，索引闭合后允许全量 256 key 兜底。只有"索引恰好闭合
// + 全量名字哈希命中 + 偏移/长度在数据区"的候选才会被接受。
//
//	+0x00  "YPF\0"
//	+0x04  u32 version            (诊断字段，不参与布局判定)
//	+0x08  u32 entryCount
//	+0x0C  u32 dataStart          (v>=300 绝对 dataStart；v<300 索引块大小)
//	+0x10  u8[16] reserved        (官方产出全 0，原样保留)
//	+0x20  index[entryCount]
//
// Meta22 条目（步长 = nameLen + 27）：
//
//	+0x00  u32 nameHash      MurmurHash2(名字字节, seed=0)
//	+0x04  u8  lenEnc        nameLen = T[(0xFF - lenEnc) & 0xFF]
//	+0x05  u8  name[nameLen] 逐字节取反；以 `\` 分隔、小写
//	+...   u8  fileType      0=ybn 2=png 3=jpg 6=ogg 9=psb
//	+...   u8  isCompressed  0 = 原样存储，1 = zlib/Snappy 流
//	+...   u32 usize / u32 csize
//	+...   u64 dataOffset
//	+...   u32 payloadHash   MurmurHash2(存储字节, seed=0)

const (
	// YpfVerifiedMaxVersion 是**已实测验证过的最高版本**（仅信息，不是闸门）。
	//
	// 证据：官方索引装载器 0.495 `yu-ris.exe` 逐字节无版本分支 —— 索引起点
	// 恒 0x20、步长恒 nameLen+0x1B、长度码表恒 T[0xFF-lenEnc]、名字逐字节取反，
	// version 只被读入而从不参与分支。因此这里不做 `version == N` 硬编码。
	YpfVerifiedMaxVersion = 495
	YpfHeaderLen          = 0x20
	YpfIndexStart         = 0x20
	YpfEntryMetaLen       = 22
	YpfLegacyMetaLen      = 18
	YpfMaxEntryCount      = 99999
	YpfMaxIndexBytes      = 256 * 1024 * 1024
	// YpfEntryStepExtra 是 Meta22 的步长增量（nameLen + 27）。
	YpfEntryStepExtra = 27
	// YpfLegacyEntryStepExtra 是 Meta18 的步长增量（nameLen + 23）。
	YpfLegacyEntryStepExtra = 23
)

// YpfNameLenTable 返回长度解码表。
//
// 参考实现里该表**与版本无关**（官方初始化函数恒等表 + 12 对交换，函数内无
// 版本分支）；version 参数只为调用方兼容保留。
func YpfNameLenTable(version uint32) *[256]byte {
	_ = version
	return &nameLenTable00
}

// YpfMetaLen 返回名字之后的固定字段长度：恒 22（Meta22）。
// version 参数同样只为兼容保留。
func YpfMetaLen(version uint32) int {
	_ = version
	return YpfEntryMetaLen
}

// YpfNameLenFromCode 由索引里的长度码求名字字节数：T[(0xFF - lenEnc) & 0xFF]。
func YpfNameLenFromCode(lenEnc byte, version uint32) byte {
	return YpfNameLenTable(version)[(0xFF-int(lenEnc))&0xFF]
}

// YpfNameLenCode 由名字字节数求索引里的长度码（写入器/测试用，与
// YpfNameLenFromCode 互逆）。
func YpfNameLenCode(nameLen byte, version uint32) byte {
	return 0xFF - YpfNameLenTable(version)[nameLen]
}

// YpfMagic 是封包魔数。单点定义：解析、内嵌探测、测试都引用它，
// 散落的字面量一旦有一处写错只会表现为"个别样本莫名其妙 bad_magic"。
//
// Go 的数组不能是 const（Rust 里 `[u8; 4]` 可以），这里用 var 包住；
// 只读使用，不要在包内改它。
var YpfMagic = [4]byte{'Y', 'P', 'F', 0x00}

// 长度解码表 T 的固定交换（默认版本）。
var nameLenSwaps00 = [][2]byte{
	{3, 0x48}, {6, 0x35}, {9, 0x0B}, {0x0C, 0x10}, {0x0D, 0x13}, {0x11, 0x19},
	{0x15, 0x1B}, {0x1C, 0x1E}, {0x20, 0x23}, {0x26, 0x29}, {0x2C, 0x2F}, {0x2E, 0x32},
}

var nameLenSwaps04 = [][2]byte{
	{0x0C, 0x10}, {0x11, 0x19}, {0x1C, 0x1E}, {0x09, 0x0B}, {0x0D, 0x13},
	{0x15, 0x1B}, {0x20, 0x23}, {0x26, 0x29}, {0x2C, 0x2F}, {0x2E, 0x32},
}

var nameLenSwaps10 = [][2]byte{
	{0x09, 0x0B}, {0x0D, 0x13}, {0x15, 0x1B}, {0x20, 0x23}, {0x26, 0x29},
	{0x2C, 0x2F}, {0x2E, 0x32},
}

var nameLenSwaps500 = [][2]byte{
	{3, 0x0A}, {6, 0x35}, {9, 0x0B}, {0x0C, 0x10}, {0x0D, 0x13}, {0x11, 0x18},
	{0x15, 0x1B}, {0x1C, 0x1E}, {0x20, 0x23}, {0x26, 0x29}, {0x2C, 0x2F}, {0x2E, 0x14},
}

func buildTable(swaps [][2]byte) [256]byte {
	var t [256]byte
	for i := range t {
		t[i] = byte(i)
	}
	for _, s := range swaps {
		t[s[0]], t[s[1]] = t[s[1]], t[s[0]]
	}
	return t
}

var (
	nameLenTable00  = buildTable(nameLenSwaps00)
	nameLenTable04  = buildTable(nameLenSwaps04)
	nameLenTable10  = buildTable(nameLenSwaps10)
	nameLenTable500 = buildTable(nameLenSwaps500)
)

// LenMap 是名字长度解码表。
type LenMap int

const (
	LenMapV000 LenMap = iota
	LenMapV004
	LenMapV010
	LenMapV500
)

func (l LenMap) table() *[256]byte {
	switch l {
	case LenMapV004:
		return &nameLenTable04
	case LenMapV010:
		return &nameLenTable10
	case LenMapV500:
		return &nameLenTable500
	default:
		return &nameLenTable00
	}
}

func (l LenMap) String() string {
	switch l {
	case LenMapV004:
		return "V004"
	case LenMapV010:
		return "V010"
	case LenMapV500:
		return "V500"
	default:
		return "V000"
	}
}

// HashAlg 是索引里使用的哈希算法。
type HashAlg int

const (
	HashCrc32 HashAlg = iota
	HashAdler32
	HashMurmur2
	// HashXxh32 是 v500 商业包的负载校验（xxh32(存储字节, seed 0)）。
	//
	// 证据：参考 ypf.rs `xxh32` 注释 —— v500 的 `pac/bn.ypf`（Meta22/V500）
	// `nameHash` 仍是 murmur2(name,0)，但 `payloadHash` 是 xxh32；索引字段
	// 本身没有算法标记，所以不在候选 profile 里，只在存储值一次性裁决时
	// 命中才接受（见 verifyPayloadHash）。
	HashXxh32
)

func (h HashAlg) String() string {
	switch h {
	case HashCrc32:
		return "crc32"
	case HashAdler32:
		return "adler32"
	case HashXxh32:
		return "xxh32"
	default:
		return "murmur2"
	}
}

func (h HashAlg) hash(data []byte) uint32 {
	switch h {
	case HashCrc32:
		return format.CRC32(data)
	case HashAdler32:
		return adler32(data)
	case HashXxh32:
		return xxh32(data, 0)
	default:
		return murmur2(data, 0)
	}
}

func (h HashAlg) hashXor(data []byte, key byte) uint32 {
	switch h {
	case HashCrc32:
		return crc32Xor(data, key)
	case HashAdler32:
		return adler32Xor(data, key)
	case HashXxh32:
		return xxh32Xor(data, key, 0)
	default:
		return murmur2Xor(data, key, 0)
	}
}

// IndexSizeMode 是 +0x0C 的解释。
type IndexSizeMode int

const (
	// IndexAbsoluteDataStart：值 = 索引结束处的绝对文件偏移（v>=300）。
	IndexAbsoluteDataStart IndexSizeMode = iota
	// IndexRelativeSize：值 = 索引块字节数（v<300）。
	IndexRelativeSize
)

func (m IndexSizeMode) String() string {
	if m == IndexRelativeSize {
		return "relative"
	}
	return "absolute"
}

// EntryWidth 是条目定宽。
type EntryWidth int

const (
	EntryMeta18 EntryWidth = iota
	EntryMeta22
)

// YpfProfile 是一个可由结构校验裁决的 YPF 索引 profile。
//
// **版本号不参与**；接受与否由 selectLayout 的索引闭合 + 全量名字哈希 +
// 偏移/长度校验决定，不做 `version == N` 硬编码。
type YpfProfile struct {
	IndexSize IndexSizeMode
	Width     EntryWidth
	NameHash  HashAlg
	DataHash  HashAlg
	NameKey   byte
	LenMap    LenMap
}

func (p YpfProfile) metaLen() int {
	if p.Width == EntryMeta18 {
		return YpfLegacyMetaLen
	}
	return YpfEntryMetaLen
}

func (p YpfProfile) offsetU64() bool { return p.Width == EntryMeta22 }

// describe 是候选失败列表里的单行描述；必须带 key/table，否则
// unknown_dialect 的 "tried: …" 会看不出到底试过哪些组合。
func (p YpfProfile) describe() string {
	return "index=" + p.IndexSize.String() + " meta=" + itoa(p.metaLen()) +
		" name=" + p.NameHash.String() + " data=" + p.DataHash.String() +
		" key=" + hexByte(p.NameKey) + " table=" + p.LenMap.String()
}

func candidateProfiles() []YpfProfile {
	modes := []IndexSizeMode{IndexAbsoluteDataStart, IndexRelativeSize}
	families := []struct {
		width    EntryWidth
		nameHash HashAlg
		dataHash HashAlg
	}{
		{EntryMeta22, HashMurmur2, HashMurmur2},
		{EntryMeta18, HashCrc32, HashAdler32},
		{EntryMeta18, HashAdler32, HashAdler32},
	}
	maps := []LenMap{LenMapV000, LenMapV004, LenMapV010, LenMapV500}
	var out []YpfProfile
	for _, m := range modes {
		for _, f := range families {
			for _, lm := range maps {
				out = append(out, YpfProfile{IndexSize: m, Width: f.width, NameHash: f.nameHash, DataHash: f.dataHash, NameKey: 0xFF, LenMap: lm})
			}
		}
	}
	return out
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func hexByte(b byte) string {
	const digits = "0123456789abcdef"
	return "0x" + string([]byte{digits[b>>4], digits[b&0x0F]})
}

// indexLenFor 把 +0x0C 换算成索引块字节数；两种解释都必须在文件内。
//
// **全程用 uint64 运算再转 int**：arm32 上 `int` 只有 32 位，`int(dirOrIndex)`
// 对 0xFFFFFFFF 会变成 -1，负长度会绕过 `length == 0` 与上限检查，随后
// `header + (-1) <= fileLen` 也成立 ⇒ 越界读。真实发行版封包可达数 GB
// （update1.ypf 3,756,679,611 字节），偏移必须按无符号口径比较。
func indexLenFor(mode IndexSizeMode, dirOrIndex uint32, fileLen int64) (int, bool) {
	var length uint64
	switch mode {
	case IndexAbsoluteDataStart:
		if dirOrIndex < YpfHeaderLen {
			return 0, false
		}
		length = uint64(dirOrIndex) - YpfHeaderLen
	default:
		length = uint64(dirOrIndex)
	}
	if length == 0 || length > uint64(YpfMaxIndexBytes) {
		return 0, false
	}
	if fileLen <= 0 {
		return 0, false
	}
	// dataStart（绝对解释）或 索引块（相对解释）都必须完整落在文件内。
	if uint64(YpfHeaderLen)+length > uint64(fileLen) {
		return 0, false
	}
	return int(length), true
}

// YpfDialectKind 是索引方言的种类。
type YpfDialectKind int

const (
	// DialectHashedLen 是 0.495 布局：u64 dataOffset + Murmur2 名字/负载。
	DialectHashedLen YpfDialectKind = iota
	// DialectCrc32U32 是 v473 布局：u32 dataOffset + CRC32 名字 + Adler32 负载。
	DialectCrc32U32
	// DialectOther 是其它由结构校验接受的 profile（如 v500 长度表）。
	DialectOther
	// DialectNulXor 是旧参考实现的 NUL 结尾 XOR 名字方言。本机无真样本
	// （DIV-002）；本版本**不会产出**该变体（结构不匹配一律报错）。
	DialectNulXor
)

// YpfDialect 是判定出的索引方言。`IndexStart` 与 `NameKey` 是
// is_verified 的判据（引擎布局恒 0x20 + 0xFF），两个字段缺一不可。
type YpfDialect struct {
	Kind       YpfDialectKind
	IndexStart int
	NameKey    byte
}

// String 是 as_str 的等价物（hashed-len / crc32-u32 / other / nul-xor）。
func (d YpfDialect) String() string {
	switch d.Kind {
	case DialectHashedLen:
		return "hashed-len"
	case DialectCrc32U32:
		return "crc32-u32"
	case DialectNulXor:
		return "nul-xor"
	default:
		return "other"
	}
}

// AsStr 是 String 的显式别名（对应参考的 `as_str`）：调用方按字段名查找时
// 不必依赖 Go 的 fmt.Stringer 约定。
func (d YpfDialect) AsStr() string { return d.String() }

// IsVerified 报告是否为真包实证过的布局：索引起点必须 0x20、名字 key 必须
// 0xFF。其它组合一律 false（调用方须告警）。对应参考的 is_verified。
func (d YpfDialect) IsVerified() bool {
	if d.Kind == DialectNulXor {
		return false
	}
	return d.IndexStart == YpfIndexStart && d.NameKey == 0xFF
}

// dialectFor 由 profile 与判定出的 name key 反推方言。
func dialectFor(profile YpfProfile, nameKey byte) YpfDialect {
	switch {
	case profile.Width == EntryMeta22 && profile.NameHash == HashMurmur2:
		return YpfDialect{Kind: DialectHashedLen, IndexStart: YpfIndexStart, NameKey: nameKey}
	case profile.Width == EntryMeta18 && profile.NameHash == HashCrc32:
		return YpfDialect{Kind: DialectCrc32U32, IndexStart: YpfIndexStart, NameKey: nameKey}
	default:
		return YpfDialect{Kind: DialectOther, IndexStart: YpfIndexStart, NameKey: nameKey}
	}
}

// YpfHeader 是文件头。
type YpfHeader struct {
	Version    uint32
	EntryCount uint32
	DataStart  uint32
	Reserved   [16]byte
	FileLen    int64
}

// YpfEntryInfo 是一条索引条目（解码后）。
type YpfEntryInfo struct {
	Name             []byte
	Normalized       LookupKey
	NameHash         uint32
	NameHashOK       bool
	NameHashAlg      HashAlg
	FileType         byte
	Compressed       bool
	UncompressedSize uint32
	CompressedSize   uint32
	DataOffset       int64
	// Unknown0 是 Meta22 时 dataOffset 的高 32 位（Meta18 恒 0）。
	Unknown0    uint32
	PayloadHash uint32
	DataHashAlg HashAlg
}

// YpfTypeCount 是各 fileType 的条目数（按类型升序）。
type YpfTypeCount struct {
	Type  byte
	Count int
}

// YpfParseStats 是解析质量统计。
type YpfParseStats struct {
	DeclaredEntries uint32
	ParsedEntries   int
	IndexStart      int
	IndexBytes      int
	ConsumedBytes   int
	Closed          bool
	NameHashMatches int
	NameKey         byte
	Profile         YpfProfile
	// MetaLen 是 profile.metaLen() 的副本（兼容只读 meta 长度的调用方）。
	MetaLen int
	// TypeCounts 是各 fileType 的条目数（升序）。
	TypeCounts []YpfTypeCount
	// Warnings 与 YpfSource.Warnings() 是同一批诊断，随 Stats 一起返回便于
	// 一次取全解析结果（参考实现把 warnings 放在数据源上；Go 侧两面都暴露）。
	Warnings          []diag.Diag
	CompressedEntries int
}

// YpfSource 是 .ypf 数据源。
type YpfSource struct {
	path    string
	codec   format.Codec
	baseOff int64
	header  YpfHeader
	dialect YpfDialect
	profile YpfProfile
	stats   YpfParseStats
	entries []YpfEntryInfo
	lookup  map[string]int
	// lookupCI 是 ASCII 大小写不敏感回退表（值 <0 = 同小写名有多条，拒绝猜）。
	//
	// 证据：官方 Windows 引擎的文件名比较不区分大小写；0.290 `<merichri>`
	// 的脚本请求 `cgsys/logo/logo_R`，而 `cgsys.ypf` 里只有 `logo_r.png`，
	// 官方按大小写不敏感命中。参考 ypf.rs `lookup_ci`：同小写名出现多条时
	// 置 None，查找拒绝猜（仍可用精确名命中）。
	lookupCI map[string]int
	tree     *DirTree
	// mm 是封包的文件映射(mmap)或降级整读;发行版封包常有数 GB
	// (实测图像包 3.02GB),整读会直接 OOM。nil 表示"用 data"的纯内存源。
	mm       *memMap
	data     []byte
	warnings []diag.Diag
}

// Close 释放文件映射。会话在关闭游戏时必须调用 —— mmap 的生命周期不随 GC
// 结束,且 Android 上未 munmap 的大映射会一直占用地址空间。
func (y *YpfSource) Close() error {
	if y.mm != nil {
		err := y.mm.close()
		y.mm = nil
		return err
	}
	y.data = nil
	return nil
}

// size 返回封包总字节数(mmap 或纯内存源)。
func (y *YpfSource) size() int64 {
	if y.mm != nil {
		return y.mm.len()
	}
	return int64(len(y.data))
}

// sliceAt 返回 [offset, offset+length) 的封包字节视图。
//
// 优先走 mmap:只把触及的页换入内存。纯内存源(测试夹具)直接切底层数组。
func (y *YpfSource) sliceAt(offset, length int64) ([]byte, diag.Diag) {
	if offset < 0 || length < 0 {
		return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadEntry, diag.BoundaryData),
			y.path, offsetInt(offset), "negative range")
	}
	if y.mm != nil {
		out, err := y.mm.slice(offset, length)
		if err != nil {
			return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadEntry, diag.BoundaryData),
				y.path, offsetInt(offset), "range outside mapped pack")
		}
		return out, diag.Diag{}
	}
	// 越界检查用差值比较，避免 offset+length 在 int64 上溢出。
	if offset > int64(len(y.data)) || length > int64(len(y.data))-offset {
		return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadEntry, diag.BoundaryData),
			y.path, offsetInt(offset), "range outside pack")
	}
	return y.data[offset : offset+length], diag.Diag{}
}

// OpenYpfSource 打开并解析一个封包。
//
// 用 mmap 而不是 ReadFile:发行版封包可达数 GB(实测图像包 3.02GB、音频包 657MB),
// 整读在手机上必然 OOM —— 这是"游戏无法识别"的一个真实成因(检测要遍历 pac/
// 里的所有包)。mmap 后只有真正访问的页才占物理内存。
func OpenYpfSource(path string, codec format.Codec) (*YpfSource, diag.Diag) {
	mm, err := openMemMap(path)
	if err != nil {
		return nil, ioDiag(path, err)
	}
	view, err := mm.slice(0, mm.len())
	if err != nil {
		_ = mm.close()
		return nil, ioDiag(path, err)
	}
	src, d := parseYpf(view, path, codec)
	if d.Code != "" {
		_ = mm.close()
		return nil, d
	}
	// 解析只读取索引;映射本体留在源上供后续随机读。
	src.mm = mm
	src.data = nil
	return src, diag.Diag{}
}

func parseYpf(data []byte, path string, codec format.Codec) (*YpfSource, diag.Diag) {
	if len(data) < 4 {
		return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadHeader, diag.BoundaryData), path, 0,
			"cannot read 4-byte magic")
	}
	base := int64(0)
	if !bytes.Equal(data[0:4], YpfMagic[:]) {
		if data[0] == 'M' && data[1] == 'Z' {
			// GARbro 相容路径：EXE 内嵌 YPF = `YSER` 头 + `+0x04 header_size`
			// 之后紧跟 `YPF\0`。只接受两层魔数都成立的候选。
			off, ok := findEmbeddedYpf(data)
			if !ok {
				return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadMagic, diag.BoundaryData), path, 0,
					"MZ executable has no YSER/header_size/YPF embedded pack")
			}
			base = off
		} else {
			return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadMagic, diag.BoundaryData), path, 0,
				"expected YPF(NUL) or MZ/YSER-embedded pack, found % x", data[0:4])
		}
	}
	if int64(len(data))-base < YpfHeaderLen {
		return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadHeader, diag.BoundaryData), path, int(base),
			"cannot read %d-byte header", YpfHeaderLen)
	}
	head := data[base:]
	if !bytes.Equal(head[:4], YpfMagic[:]) {
		return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadMagic, diag.BoundaryData), path, int(base),
			"expected YPF(NUL)")
	}
	fileLen := int64(len(data)) - base
	version := format.U32At(head, 4)
	entryCount := format.U32At(head, 8)
	dirOrIndex := format.U32At(head, 12)
	var reserved [16]byte
	copy(reserved[:], head[0x10:0x20])
	if entryCount == 0 {
		return nil, diag.AtData(diag.Unimplemented(diag.CodeVfsYpfUnsupported, diag.BoundaryData), path, 8,
			"entryCount=0: empty-pack semantics are unobserved; refusing to guess")
	}
	// 用无符号比较：arm32 上 `int(0x80000000)` 会变成负数，从而绕过上限。
	if entryCount > YpfMaxEntryCount {
		return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadHeader, diag.BoundaryData), path, 8,
			"entryCount %d exceeds engine cap %d", entryCount, YpfMaxEntryCount)
	}
	profiles := candidateProfiles()
	maxIndexLen := 0
	for _, p := range profiles {
		if n, ok := indexLenFor(p.IndexSize, dirOrIndex, fileLen); ok && n > maxIndexLen {
			maxIndexLen = n
		}
	}
	if maxIndexLen == 0 {
		return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadHeader, diag.BoundaryData), path, 12,
			"+0x0c=%#x fits neither an absolute dataStart nor a relative index size within fileLen %#x",
			dirOrIndex, fileLen)
	}
	blockEnd := int64(YpfHeaderLen) + int64(maxIndexLen)
	if blockEnd > int64(len(head)) {
		blockEnd = int64(len(head))
	}
	block := head[YpfHeaderLen:blockEnd]

	out, d := selectLayout(block, profiles, entryCount, dirOrIndex, fileLen, codec, path)
	if d.Code != "" {
		return nil, d
	}
	s := &YpfSource{
		path:    path,
		codec:   codec,
		baseOff: base,
		header: YpfHeader{
			Version: version, EntryCount: entryCount,
			DataStart: uint32(YpfHeaderLen + out.indexLen),
			Reserved:  reserved,
			FileLen:   fileLen,
		},
		dialect:  out.dialect,
		profile:  out.profile,
		entries:  out.entries,
		stats:    out.stats,
		warnings: out.warnings,
		data:     data,
		lookup:   map[string]int{},
		lookupCI: map[string]int{},
		tree:     NewDirTree(),
	}
	for idx := range s.entries {
		info := &s.entries[idx]
		// 一次查表同时判重与登记，省掉 contains 的二次查找；审计表不参与
		// 输出迭代，映射顺序不影响任何结果。
		if _, dup := s.lookup[keyOf(info.Normalized)]; dup {
			// 引擎的重复名处理（名称互换/后到者禁用）证据不足；静默
			// first-wins 会让查找结果偏离引擎，故直接 Fatal。
			return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfDuplicateName, diag.BoundaryData),
				string(info.Normalized.AsBytes()), 0,
				"duplicate normalized entry name (entry %d); engine duplicate-name semantics are not verified", idx)
		}
		if d := s.tree.InsertFile(info.Normalized, int64(info.UncompressedSize)); d.Code != "" {
			return nil, d
		}
		s.lookup[keyOf(info.Normalized)] = idx
	}
	// 大小写不敏感回退：同小写名出现多条时标记为 -1，查找拒绝猜。
	for idx := range s.entries {
		key := asciiLowerKey(s.entries[idx].Normalized.AsBytes())
		if _, dup := s.lookupCI[key]; dup {
			s.lookupCI[key] = -1
			continue
		}
		s.lookupCI[key] = idx
	}
	return s, diag.Diag{}
}

// asciiLowerKey 只折叠 ASCII A–Z，其余字节原样（与参考
// `as_bytes().to_ascii_lowercase()` 逐字节一致；多字节尾字节不折叠）。
func asciiLowerKey(raw []byte) string {
	// 复用字符串键：绝大多数名字已全小写，快速路径零分配。
	needs := false
	for _, b := range raw {
		if b >= 'A' && b <= 'Z' {
			needs = true
			break
		}
	}
	if !needs {
		return string(raw)
	}
	out := make([]byte, len(raw))
	for i, b := range raw {
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		out[i] = b
	}
	return string(out)
}

// entryIndex 精确名优先；未命中时按 ASCII 大小写不敏感回退（官方 Windows 语义）。
//
// 同小写名有多个条目时回退表为 -1，此路径拒绝猜（返回未命中），但精确名
// 仍可命中 —— 与参考 `entry_index` 一致。
func (y *YpfSource) entryIndex(path LookupKey) (int, bool) {
	if idx, ok := y.lookup[keyOf(path)]; ok {
		return idx, true
	}
	if idx, ok := y.lookupCI[asciiLowerKey(path.AsBytes())]; ok && idx >= 0 {
		return idx, true
	}
	return 0, false
}

// verifyPayloadHash 校验存储负载的索引校验值，算法由 profile 决定：
// 0.495 = MurmurHash2，v479 之前 = Adler32（REA/真包实证）。
//
// v500 商业包的 nameHash 仍是 murmur2，payloadHash 是 xxh32；索引字段本身
// 没有算法标记，profile 只能给出 nameHash 族，所以这里用存储值做一次性
// 裁决：xxh32 命中才接受，不猜。
//
// 不匹配时显式 Unimplemented，不猜"多段续读"。WZ 包的索引哈希可能按反变换
// 后的前 8 字节计算，只在标记命中时接受。
func (y *YpfSource) verifyPayloadHash(entry *YpfEntryInfo, stored []byte) diag.Diag {
	actual := entry.DataHashAlg.hash(stored)
	if actual == entry.PayloadHash {
		return diag.Diag{}
	}
	xxh := xxh32(stored, 0)
	if entry.DataHashAlg != HashXxh32 && xxh == entry.PayloadHash {
		return diag.Diag{}
	}
	if unscrambled, ok := wzUnscramble(stored); ok {
		if entry.DataHashAlg.hash(unscrambled) == entry.PayloadHash {
			return diag.Diag{}
		}
		if entry.DataHashAlg != HashXxh32 && xxh32(unscrambled, 0) == entry.PayloadHash {
			return diag.Diag{}
		}
	}
	return diag.AtData(diag.Unimplemented(diag.CodeVfsYpfChecksum, diag.BoundaryData),
		string(entry.Name), offsetInt(entry.DataOffset),
		"stored payload %s %#010x / xxh32 %#010x != index %#010x; engine multi-segment fallback is unimplemented",
		entry.DataHashAlg.String(), actual, xxh, entry.PayloadHash)
}

func (y *YpfSource) Open(path LookupKey) ([]byte, diag.Diag) {
	idx, ok := y.entryIndex(path)
	if !ok {
		return nil, missing(path, y.SourceName())
	}
	entry := &y.entries[idx]
	raw, d := y.readStored(entry, path)
	if d.Code != "" {
		return nil, d
	}
	// 先校验再解码：长度闭合只能证明"zlib 解出了预期的字节数"，不能证明
	// 这串字节就是索引登记的那一条。
	if d := y.verifyPayloadHash(entry, raw); d.Code != "" {
		return nil, d
	}
	if entry.Compressed {
		return ypfDecompress(raw, entry.UncompressedSize, path)
	}
	if entry.CompressedSize != entry.UncompressedSize {
		return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadEntry, diag.BoundaryData), path.Display(), offsetInt(entry.DataOffset),
			"stored entry has compressedSize %d != uncompressedSize %d",
			entry.CompressedSize, entry.UncompressedSize)
	}
	return raw, diag.Diag{}
}

// readStored 读取条目在封包内的存储字节（尚未解压）。
func (y *YpfSource) readStored(entry *YpfEntryInfo, path LookupKey) ([]byte, diag.Diag) {
	off := y.baseOff + entry.DataOffset
	if off < 0 {
		return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadEntry, diag.BoundaryData), path.Display(), offsetInt(off),
			"payload offset outside file")
	}
	return y.sliceAt(off, int64(entry.CompressedSize))
}

func (y *YpfSource) OpenPrefix(path LookupKey, max int) ([]byte, diag.Diag) {
	idx, ok := y.entryIndex(path)
	if !ok {
		return nil, missing(path, y.SourceName())
	}
	entry := &y.entries[idx]
	if entry.Compressed || int64(max) >= int64(entry.CompressedSize) {
		// 压缩条目必须从头部完整解码；前缀覆盖整条负载本来就等于整读。
		// 两条路径都走 Open，所以保留完整的 payload 校验语义，不会"假装校验过"。
		data, d := y.Open(path)
		if d.Code != "" {
			return nil, d
		}
		if len(data) > max {
			data = data[:max]
		}
		return data, diag.Diag{}
	}
	if entry.CompressedSize != entry.UncompressedSize {
		return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadEntry, diag.BoundaryData), path.Display(), offsetInt(entry.DataOffset),
			"stored entry has compressedSize %d != uncompressedSize %d",
			entry.CompressedSize, entry.UncompressedSize)
	}
	off := y.baseOff + entry.DataOffset
	end := off + int64(max)
	if limit := y.size(); end > limit {
		end = limit
	}
	if off < 0 || off > end {
		return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadEntry, diag.BoundaryData), path.Display(), offsetInt(off),
			"payload offset outside file")
	}
	return y.sliceAt(off, end-off)
}

// Exists 报告条目是否存在（精确名优先，大小写不敏感回退唯一命中才算）。
func (y *YpfSource) Exists(path LookupKey) bool { _, ok := y.entryIndex(path); return ok }

func (y *YpfSource) List(path LookupKey) ([]Entry, diag.Diag) {
	return y.tree.List(path, y.SourceName())
}

func (y *YpfSource) SourceName() string { return "ypf" }

// Header 返回文件头。
func (y *YpfSource) Header() YpfHeader { return y.header }

// BaseOffset 返回封包在文件内的起点（独立 .ypf = 0；EXE 内嵌 = YPF 魔数偏移）。
func (y *YpfSource) BaseOffset() int64 { return y.baseOff }

// Dialect 返回判定出的索引方言。
func (y *YpfSource) Dialect() YpfDialect { return y.dialect }

// Profile 返回实际选中的布局 profile（结构校验后的真值；版本号只是候选来源）。
func (y *YpfSource) Profile() YpfProfile { return y.profile }

// Stats 返回解析统计。
func (y *YpfSource) Stats() YpfParseStats { return y.stats }

// Entries 返回条目。
func (y *YpfSource) Entries() []YpfEntryInfo { return y.entries }

// Warnings 返回解析期警告（名字哈希不符、name key 非 0xFF 等）。
// 不影响读取，但可审计。
func (y *YpfSource) Warnings() []diag.Diag { return y.warnings }

// Codec 返回该源的编解码器。
func (y *YpfSource) Codec() format.Codec { return y.codec }

// Path 返回封包路径。
func (y *YpfSource) Path() string { return y.path }

// --- 哈希 ---

func murmur2(data []byte, seed uint32) uint32 { return murmur2Xor(data, 0, seed) }

func murmur2Xor(data []byte, key byte, seed uint32) uint32 {
	const m = 0x5bd1e995
	const r = 24
	h := seed ^ uint32(len(data))
	i := 0
	for i+4 <= len(data) {
		k := uint32(data[i]^key) | uint32(data[i+1]^key)<<8 | uint32(data[i+2]^key)<<16 | uint32(data[i+3]^key)<<24
		k *= m
		k ^= k >> r
		k *= m
		h *= m
		h ^= k
		i += 4
	}
	rem := len(data) - i
	switch rem {
	case 3:
		h ^= uint32(data[i+2]^key) << 16
		h ^= uint32(data[i+1]^key) << 8
		h ^= uint32(data[i] ^ key)
		h *= m
	case 2:
		h ^= uint32(data[i+1]^key) << 8
		h ^= uint32(data[i] ^ key)
		h *= m
	case 1:
		h ^= uint32(data[i] ^ key)
		h *= m
	}
	h ^= h >> 13
	h *= m
	h ^= h >> 15
	return h
}

var crc32Table = buildCrc32Table()

func buildCrc32Table() [256]uint32 {
	var t [256]uint32
	for i := 0; i < 256; i++ {
		crc := uint32(i)
		for bit := 0; bit < 8; bit++ {
			if crc&1 != 0 {
				crc = (crc >> 1) ^ 0xEDB88320
			} else {
				crc >>= 1
			}
		}
		t[i] = crc
	}
	return t
}

func crc32Xor(data []byte, key byte) uint32 {
	crc := ^uint32(0)
	for _, b := range data {
		crc = crc32Table[(crc^uint32(b^key))&0xFF] ^ (crc >> 8)
	}
	return ^crc
}

// xxh32 是 xxHash32（seed 由调用方给出）。
//
// 证据：参考 ypf.rs `xxh32` —— v500 商业包 `payloadHash` = xxh32(存储字节, 0)，
// 抽验 5/5 相等；标准向量 xxh32("")=0x02CC5D05、xxh32("a")=0x550D7456、
// xxh32("abc")=0x32D153FF。
func xxh32(data []byte, seed uint32) uint32 { return xxh32Xor(data, 0, seed) }

// xxh32Xor 是逐字节 XOR key 后的 xxh32（零分配；与先 XOR 再哈希等价）。
func xxh32Xor(data []byte, key byte, seed uint32) uint32 {
	const (
		p1 uint32 = 0x9E3779B1
		p2 uint32 = 0x85EBCA77
		p3 uint32 = 0xC2B2AE3D
		p4 uint32 = 0x27D4EB2F
		p5 uint32 = 0x165667B1
	)
	read := func(at int) uint32 {
		return uint32(data[at]^key) | uint32(data[at+1]^key)<<8 |
			uint32(data[at+2]^key)<<16 | uint32(data[at+3]^key)<<24
	}
	length := uint32(len(data))
	at := 0
	var h uint32
	if len(data) >= 16 {
		v1 := seed + p1 + p2
		v2 := seed + p2
		v3 := seed
		v4 := seed - p1
		for at <= len(data)-16 {
			v1 = rotl32(v1+read(at)*p2, 13) * p1
			at += 4
			v2 = rotl32(v2+read(at)*p2, 13) * p1
			at += 4
			v3 = rotl32(v3+read(at)*p2, 13) * p1
			at += 4
			v4 = rotl32(v4+read(at)*p2, 13) * p1
			at += 4
		}
		h = rotl32(v1, 1) + rotl32(v2, 7) + rotl32(v3, 12) + rotl32(v4, 18)
	} else {
		h = seed + p5
	}
	h += length
	for at+4 <= len(data) {
		h = rotl32(h+read(at)*p3, 17) * p4
		at += 4
	}
	for at < len(data) {
		h = rotl32(h+uint32(data[at]^key)*p5, 11) * p1
		at++
	}
	h ^= h >> 15
	h *= p2
	h ^= h >> 13
	h *= p3
	h ^= h >> 16
	return h
}

func rotl32(v uint32, n uint) uint32 { return v<<n | v>>(32-n) }

// adler32 是 zlib 的 Adler-32。
func adler32(data []byte) uint32 { return adler32Xor(data, 0) }
func adler32Xor(data []byte, key byte) uint32 {
	// zlib 的 Adler-32 必须按 5552 字节分块取模。旧实现只在 a>=1<<24 时
	// 才取模，b（a 的前缀和）会在 payload 超过 ~5.8KB 时溢出 uint32，
	// 结果与官方索引校验值不符 —— 表现为 v<479 的封包打开时报
	// vfs.ypf.checksum。5552 是保证 255*n*(n+1)/2 + (n+1)*(BASE-1)
	// 不溢出 u32 的最大块长（与 zlib 源码一致）。
	const (
		mod   = 65521
		chunk = 5552
	)
	a, b := uint32(1), uint32(0)
	for len(data) > 0 {
		n := len(data)
		if n > chunk {
			n = chunk
		}
		for _, x := range data[:n] {
			a += uint32(x ^ key)
			b += a
		}
		a %= mod
		b %= mod
		data = data[n:]
	}
	return b<<16 | a
}

// --- 布局选择 ---

type rawEntry struct {
	nameEnc          []byte
	name             []byte
	nameHash         uint32
	nameHashOK       bool
	fileType         byte
	compressed       bool
	uncompressedSize uint32
	compressedSize   uint32
	dataOffset       int64
	unknown0         uint32
	payloadHash      uint32
}

type candidate struct {
	profile           YpfProfile
	indexLen          int
	entries           []rawEntry
	consumed          int
	closed            bool
	nameHashMatches   int
	nameKey           byte
	typeCounts        []YpfTypeCount
	compressedEntries int
	// 结构自洽但出现 isCompressed > 1：语义未知（记录首条的下标与值）。
	badCompression    bool
	badCompressionAt  int
	badCompressionVal byte
	// 明确的拒绝原因与失败偏移（相对索引块起点，供自动定位）。
	rejectReason string
	rejectAt     int
}

func (c *candidate) usable() bool {
	return c.closed && c.rejectReason == "" && !c.badCompression
}

// full 表示完整通过：索引闭合 + 每条名字哈希命中。
func (c *candidate) full() bool {
	return c.usable() && c.nameHashMatches == len(c.entries)
}

func (c *candidate) rejectDetail() string {
	if c.rejectReason != "" {
		return c.rejectReason + " (at " + hexUint(uint64(c.rejectAt)) + ")"
	}
	return "index closed but candidate is not usable"
}

func allZero(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}

// offsetInt 把 int64 偏移转成 diag.AtData 需要的 int，超出范围时饱和。
//
// 发行版包可达 3.7 GB，arm32 的 int 只有 32 位；直接 int(offset) 会变成
// 负数，诊断里出现的偏移就跟实际位置无关了。这里饱和到平台 int 边界，
// 至少保证"明显超大"这一事实可读。
func offsetInt(offset int64) int {
	const limit = int64(^uint(0) >> 1)
	if offset > limit {
		return int(limit)
	}
	if offset < -limit-1 {
		return int(-limit - 1)
	}
	return int(offset)
}

func hexUint(v uint64) string {
	if v == 0 {
		return "0x0"
	}
	const digits = "0123456789abcdef"
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = digits[v&0x0F]
		v >>= 4
	}
	return string([]byte{'0', 'x'}) + string(buf[i:])
}

func summarizeFailures(failures []string) string {
	if len(failures) == 0 {
		return "no candidate index length fit"
	}
	out := ""
	for i, f := range failures {
		if i >= 4 {
			out += " | … " + itoa(len(failures)-4) + " more"
			break
		}
		if i > 0 {
			out += " | "
		}
		out += f
	}
	return out
}

// layoutOutcome 是选中的布局、条目、统计与警告。
type layoutOutcome struct {
	dialect  YpfDialect
	profile  YpfProfile
	indexLen int
	entries  []YpfEntryInfo
	stats    YpfParseStats
	warnings []diag.Diag
}

// selectLayout 在有限候选 profile 中按结构裁决：索引闭合 + 全量名字哈希 +
// 偏移/长度边界。
//
// 关键点：**不得静默产出空结果**。布局无法唯一裁决时，若名字哈希已有命中，
// 是明确的数据错误（bad_entry / unsupported）；零命中则整体布局不对
// （unknown_dialect）。静默返回空条目会让上层把"解析失败"误当成"包是空的"。
func selectLayout(block []byte, profiles []YpfProfile, entryCount uint32, dirOrIndex uint32, fileLen int64, codec format.Codec, path string) (layoutOutcome, diag.Diag) {
	var best *candidate
	var failures []string

	for _, profile := range profiles {
		indexLen, ok := indexLenFor(profile.IndexSize, dirOrIndex, fileLen)
		if !ok {
			failures = append(failures, profile.describe()+": index size does not fit")
			continue
		}
		if indexLen > len(block) {
			failures = append(failures, profile.describe()+": index block "+itoa(indexLen)+" > read "+itoa(len(block)))
			continue
		}
		minStep := profile.metaLen() + 5
		if indexLen/minStep < int(entryCount) {
			failures = append(failures, profile.describe()+": "+itoa(int(entryCount))+
				" entries cannot fit in "+itoa(indexLen)+" bytes")
			continue
		}
		dataStart := uint32(YpfHeaderLen + indexLen)
		cand := parseIndex(block[:indexLen], entryCount, dataStart, fileLen, profile)
		if cand.full() {
			best = &cand
			break
		}
		failures = append(failures, profile.describe()+": "+cand.rejectDetail())
		better := best == nil ||
			cand.nameHashMatches > best.nameHashMatches ||
			(cand.nameHashMatches == best.nameHashMatches && cand.usable() && !best.usable())
		if better {
			best = &cand
		}
	}

	if best == nil {
		return layoutOutcome{}, diag.AtData(diag.Unimplemented(diag.CodeVfsYpfUnknownDialect, diag.BoundaryData),
			path, YpfIndexStart, "no YPF profile validated; tried: %s", summarizeFailures(failures))
	}
	if !best.full() {
		at := best.rejectAt
		if best.rejectReason == "" {
			at = best.consumed
		}
		// 只有名字哈希已经命中（布局判定无疑）时，坏压缩字节才是数据错误；
		// 零命中说明整个候选布局不对，统一按未知方言报告。
		if best.nameHashMatches > 0 {
			if best.badCompression {
				return layoutOutcome{}, diag.AtData(diag.Unimplemented(diag.CodeVfsYpfUnsupported, diag.BoundaryData),
					path, YpfIndexStart+at,
					"entry %d isCompressed byte %s is not 0 (stored) or 1 (zlib); semantics unknown, refusing to guess",
					best.badCompressionAt, hexByte(best.badCompressionVal))
			}
			return layoutOutcome{}, diag.AtData(diag.Fatal(diag.CodeVfsYpfBadEntry, diag.BoundaryData),
				path, YpfIndexStart+at, "%s: %s", best.profile.describe(), best.rejectDetail())
		}
		return layoutOutcome{}, diag.AtData(diag.Unimplemented(diag.CodeVfsYpfUnknownDialect, diag.BoundaryData),
			path, YpfIndexStart+at,
			"no YPF profile validated (best candidate matched %d/%d name hashes): %s; tried: %s",
			best.nameHashMatches, len(best.entries), best.rejectDetail(), summarizeFailures(failures))
	}

	profile := best.profile
	entryLen := len(best.entries)
	nameKey := best.nameKey
	mismatches := 0
	for i := range best.entries {
		if !best.entries[i].nameHashOK {
			mismatches++
		}
	}

	entries := make([]YpfEntryInfo, 0, entryLen)
	for i := range best.entries {
		raw := &best.entries[i]
		normalized, d := NewLookupKey(raw.name, codec)
		if d.Code != "" {
			return layoutOutcome{}, d
		}
		entries = append(entries, YpfEntryInfo{
			Name: raw.name, Normalized: normalized,
			NameHash: raw.nameHash, NameHashOK: raw.nameHashOK, NameHashAlg: profile.NameHash,
			FileType: raw.fileType, Compressed: raw.compressed,
			UncompressedSize: raw.uncompressedSize, CompressedSize: raw.compressedSize,
			DataOffset: raw.dataOffset, Unknown0: raw.unknown0,
			PayloadHash: raw.payloadHash, DataHashAlg: profile.DataHash,
		})
	}

	var warnings []diag.Diag
	if mismatches > 0 {
		warnings = append(warnings, diag.AtData(diag.Recoverable(diag.CodeVfsYpfHashMismatch, diag.BoundaryData),
			path, YpfIndexStart,
			"%d/%d entries have name %s mismatch under key %s; official hash lookup would miss them",
			mismatches, entryLen, profile.NameHash.String(), hexByte(nameKey)))
	}
	if nameKey != 0xFF {
		warnings = append(warnings, diag.AtData(diag.Unimplemented(diag.CodeVfsYpfUnsupported, diag.BoundaryData),
			path, YpfIndexStart,
			"name key %s differs from the engine's 0xFF; layout is not verified", hexByte(nameKey)))
	}

	stats := YpfParseStats{
		DeclaredEntries: entryCount, ParsedEntries: entryLen,
		IndexStart: YpfIndexStart, IndexBytes: best.indexLen, ConsumedBytes: best.consumed,
		Closed: best.closed, NameHashMatches: best.nameHashMatches, NameKey: nameKey,
		Profile: profile, MetaLen: profile.metaLen(),
		TypeCounts: best.typeCounts, Warnings: warnings,
		CompressedEntries: best.compressedEntries,
	}
	return layoutOutcome{
		dialect: dialectFor(profile, nameKey), profile: profile,
		indexLen: best.indexLen, entries: entries, stats: stats, warnings: warnings,
	}, diag.Diag{}
}

func parseIndex(block []byte, entryCount uint32, dataStart uint32, fileLen int64, profile YpfProfile) candidate {
	table := profile.LenMap.table()
	meta := profile.metaLen()
	stepExtra := meta + 5
	skip := YpfIndexStart - YpfHeaderLen
	pos := skip
	capacity := int(entryCount)
	if blockLen := len(block)/stepExtra + 1; blockLen < capacity {
		capacity = blockLen
	}
	cand := candidate{
		profile: profile, indexLen: len(block),
		entries: make([]rawEntry, 0, capacity), nameKey: profile.NameKey,
	}
	reject := func(at int, reason string) {
		if cand.rejectReason == "" {
			cand.rejectReason = reason
			cand.rejectAt = at
		}
	}
	typeCounts := map[byte]int{}
	for i := 0; i < int(entryCount); i++ {
		if pos+5 > len(block) {
			reject(pos, "truncated at entry "+itoa(i)+" (offset "+hexUint(uint64(pos))+")")
			break
		}
		nameHash := format.U32At(block, pos)
		lenEnc := block[pos+4]
		nameLen := int(table[(0xFF-int(lenEnc))&0xFF])
		nameStart := pos + 5
		nameEnd := nameStart + nameLen
		if nameEnd < nameStart {
			reject(nameStart, "entry "+itoa(i)+" name length overflow")
			break
		}
		metaEnd := nameEnd + meta
		if metaEnd < nameEnd || metaEnd > len(block) {
			reject(nameEnd, "entry "+itoa(i)+" truncated: nameLen "+itoa(nameLen)+
				", need "+hexUint(uint64(metaEnd))+", block "+hexUint(uint64(len(block))))
			break
		}
		nameEnc := append([]byte(nil), block[nameStart:nameEnd]...)
		fileType := block[nameEnd]
		compression := block[nameEnd+1]
		uncompressedSize := format.U32At(block, nameEnd+2)
		compressedSize := format.U32At(block, nameEnd+6)
		var dataOffset int64
		var unknown0 uint32
		var payloadHash uint32
		if profile.offsetU64() {
			// 0.495：dataOffset 8 字节；高 4 字节旧称 unknown0。
			low := format.U32At(block, nameEnd+10)
			high := format.U32At(block, nameEnd+14)
			payloadHash = format.U32At(block, nameEnd+18)
			dataOffset = int64(uint64(high)<<32 | uint64(low))
			unknown0 = high
		} else {
			// v<479：dataOffset 4 字节 + 4 字节负载校验（Adler32/CRC32）。
			dataOffset = int64(format.U32At(block, nameEnd+10))
			payloadHash = format.U32At(block, nameEnd+14)
		}
		pos = metaEnd

		if len(nameEnc) == 0 {
			reject(nameStart, "entry "+itoa(i)+" has an empty name")
			break
		}
		typeCounts[fileType]++

		if compression == 1 {
			cand.compressedEntries++
		}
		cand.entries = append(cand.entries, rawEntry{
			nameEnc: nameEnc, nameHash: nameHash, fileType: fileType,
			compressed: compression == 1, uncompressedSize: uncompressedSize,
			compressedSize: compressedSize, dataOffset: dataOffset, unknown0: unknown0,
			payloadHash: payloadHash,
		})

		if compression > 1 {
			if !cand.badCompression {
				cand.badCompression = true
				cand.badCompressionAt = i
				cand.badCompressionVal = compression
			}
			continue
		}
		if compression == 0 && compressedSize != uncompressedSize {
			reject(nameEnd, "entry "+itoa(i)+": stored sizes differ ("+
				itoa(int(compressedSize))+" != "+itoa(int(uncompressedSize))+")")
			break
		}
		if compressedSize > 0 {
			end := dataOffset + int64(compressedSize)
			if dataOffset < int64(dataStart) || end < dataOffset || end > fileLen {
				reject(nameEnd, "entry "+itoa(i)+": payload "+hexUint(uint64(dataOffset))+"+"+
					itoa(int(compressedSize))+" outside data area")
				break
			}
		}
		if compressedSize == 0 && dataOffset != 0 && dataOffset < int64(dataStart) {
			reject(nameEnd, "entry "+itoa(i)+": empty payload offset "+hexUint(uint64(dataOffset)))
			break
		}
	}
	// 0.290 商业重打包样本（cgsys.ypf）的索引块末尾有 2 字节 0 对齐填充：
	// 条目数已走满，余下 <=7 字节全 0，不构成伪条目。其它 delta 仍拒绝。
	zeroPadded := false
	if cand.rejectReason == "" && pos != len(block) {
		tail := block[pos:]
		if len(cand.entries) == int(entryCount) && len(tail) > 0 && len(tail) <= 7 && allZero(tail) {
			zeroPadded = true
		} else {
			reject(pos, "index walk ended at "+hexUint(uint64(pos))+", expected "+
				hexUint(uint64(len(block)))+" (delta "+itoa(len(block)-pos)+")")
		}
	}

	// 名字解码与哈希校验：即便字段被拒，已解析条目的哈希命中仍是"布局判对了"
	// 的硬证据，所以无条件执行。只有索引完整闭合时才全量暴力 key（避免
	// 12 个候选 × 256 key 的无谓开销）。
	exhaustive := cand.rejectReason == "" && len(cand.entries) == int(entryCount)
	if len(cand.entries) > 0 {
		cand.nameKey = detectNameKey(cand.entries, profile.NameHash, profile.NameKey, exhaustive)
		for i := range cand.entries {
			e := &cand.entries[i]
			e.nameHashOK = profile.NameHash.hashXor(e.nameEnc, cand.nameKey) == e.nameHash
			if e.nameHashOK {
				cand.nameHashMatches++
			}
			name := make([]byte, len(e.nameEnc))
			for j, b := range e.nameEnc {
				name[j] = b ^ cand.nameKey
			}
			e.name = name
		}
	}
	cand.consumed = pos - skip
	if pos < skip {
		cand.consumed = 0
	}
	cand.closed = (pos == len(block) || zeroPadded) && cand.rejectReason == ""
	keys := make([]byte, 0, len(typeCounts))
	for k := range typeCounts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool { return keys[a] < keys[b] })
	cand.typeCounts = make([]YpfTypeCount, 0, len(keys))
	for _, k := range keys {
		cand.typeCounts = append(cand.typeCounts, YpfTypeCount{Type: k, Count: typeCounts[k]})
	}
	return cand
}

func detectNameKey(entries []rawEntry, alg HashAlg, hint byte, exhaustive bool) byte {
	var candidates []byte
	for _, key := range []byte{hint, 0xFF, 0xC9, 0xBF} {
		dup := false
		for _, c := range candidates {
			if c == key {
				dup = true
				break
			}
		}
		if !dup {
			candidates = append(candidates, key)
		}
	}
	if len(entries) > 0 && len(entries[0].nameEnc) >= 4 {
		enc := entries[0].nameEnc
		candidates = append(candidates, enc[len(enc)-4]^'.')
	}
	if exhaustive {
		for k := 0; k <= 255; k++ {
			candidates = append(candidates, byte(k))
		}
	}
	bestKey := hint
	bestScore := -1
	seen := [256]bool{}
	for _, key := range candidates {
		if seen[key] {
			continue
		}
		seen[key] = true
		score := 0
		for i := range entries {
			if alg.hashXor(entries[i].nameEnc, key) == entries[i].nameHash {
				score++
			}
		}
		// 平局优先提示 key，其次较小 key：必须与参考逐字一致，否则同一包在
		// 不同实现的"判定 key"会分叉，进而产出不同名字。
		if score > bestScore || (score == bestScore && bestKey != hint && (key == hint || key < bestKey)) {
			bestScore = score
			bestKey = key
		}
		if score == len(entries) {
			// 满分不可能被后来者超过；提前退出。
			return key
		}
	}
	return bestKey
}

// ypfDecompress 解压 compressed=1 的负载（zlib → Snappy → WZ 反变换）。
//
// 两代并存：0.495 与 v473 样本是 zlib；v555 工具说明 compressed=1 也可为
// Snappy。两者都必须满足索引 usize；仍失败且命中 WZ 标记（首 dword 低字节
// 0x5A）时，再试 WZ 反变换后的 zlib/Snappy。
func ypfDecompress(raw []byte, expected uint32, path LookupKey) ([]byte, diag.Diag) {
	zlibErr := ""
	if out, errText := ypfZlib(raw, expected); errText == "" {
		return out, diag.Diag{}
	} else {
		zlibErr = errText
	}
	snappyErr := ""
	if out, err := format.SnappyDecompress(raw, expected); err == nil {
		return out, diag.Diag{}
	} else {
		snappyErr = err.Error()
	}
	wzNote := ""
	if unscrambled, ok := wzUnscramble(raw); ok {
		if out, errText := ypfZlib(unscrambled, expected); errText == "" {
			return out, diag.Diag{}
		}
		if out, err := format.SnappyDecompress(unscrambled, expected); err == nil {
			return out, diag.Diag{}
		}
		wzNote = "; wz 反变换后 zlib/snappy 仍不闭合"
	}
	return nil, diag.AtData(diag.Fatal(diag.CodeVfsYpfDecompress, diag.BoundaryData), path.Display(), 0,
		"zlib: %s; snappy: %s%s", zlibErr, snappyErr, wzNote)
}

// ypfZlib 解 zlib 并校验长度闭合；返回空 errText 表示成功。
//
// 长度必须与索引 usize 相等：zlib 流自身能正常 EOF 只说明数据没坏，
// 不能说明解出来的就是索引声明的那条负载。解压走**有界**入口
// （`ZlibDecompressBounded`：最多产出 usize+1 字节），畸形流不会先整段
// 解进内存再比较 —— 与参考 `zlib_payload` 的 `take(expected + 1)` 同义。
func ypfZlib(raw []byte, expected uint32) ([]byte, string) {
	out, err := format.ZlibDecompressBounded(raw, expected)
	if err != nil {
		return nil, err.Error()
	}
	return out, ""
}

// wzUnscramble 是 WZ 载荷前 8 字节反变换（标 Likely；无真包样本）。
//
// 标记：首 dword 低字节 == 0x5A；变换：d0 ^= 0x0040FB22，d1 ^= len。
// 正常 zlib 首字节 0x78 经该变换正好变成 0x5A，与参考实现吻合。
func wzUnscramble(raw []byte) ([]byte, bool) {
	if len(raw) < 8 {
		return nil, false
	}
	d0 := format.U32At(raw, 0)
	if d0&0xFF != 0x5A {
		return nil, false
	}
	out := append([]byte(nil), raw...)
	putLe32(out[0:4], d0^0x0040FB22)
	d1 := format.U32At(raw, 4) ^ uint32(len(raw))
	putLe32(out[4:8], d1)
	return out, true
}

func putLe32(dst []byte, v uint32) {
	dst[0] = byte(v)
	dst[1] = byte(v >> 8)
	dst[2] = byte(v >> 16)
	dst[3] = byte(v >> 24)
}

// findEmbeddedYpf 在 MZ 文件里找 YSER 头后的内嵌 YPF（协议：YSER 后 +0x04 是
// header_size，YSER + header_size 处紧跟 YPF\0）。
func findEmbeddedYpf(data []byte) (int64, bool) {
	for i := 0; i+8 <= len(data); i++ {
		if string(data[i:i+4]) != "YSER" {
			continue
		}
		hs, ok := embeddedHeaderSize(data, i)
		if !ok {
			continue
		}
		candidate := int64(i) + hs
		if candidate >= 0 && candidate+4 <= int64(len(data)) && bytes.Equal(data[candidate:candidate+4], YpfMagic[:]) {
			return candidate, true
		}
	}
	return 0, false
}

// embeddedHeaderSize 校验 buf[at] 起的 `YSER` + u32 header_size 头，返回
// 之后 `YPF\0` 应落在的相对偏移。
//
// at 必须已由调用方确认指向 `YSER` 首字节。header_size 语义与参考
// find_embedded_ypf 一致：>0 且 < 0x0100_0000；越界值不当作候选。
func embeddedHeaderSize(buf []byte, at int) (int64, bool) {
	if at < 0 || at+8 > len(buf) {
		return 0, false
	}
	hs := int64(format.U32At(buf, at+4))
	if hs <= 0 || hs >= 0x01000000 {
		return 0, false
	}
	return hs, true
}
