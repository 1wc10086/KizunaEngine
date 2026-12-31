package rt

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/vfs"
)

// 游戏身份：真实游戏名 / 窗口图标 / 版本变量（对应参考 yu-engine/src/identity.rs）。
//
// 这些值是**宿主层变量**，不是 VM 语义；放在运行核是为了让桌面窗口、serve
// 页面、Android 宿主拿到同一份事实，而不是各自猜一遍。
//
// 全部来自工程自身的数据或官方产物，不写死：
//
//	| 变量        | 来源                                              |
//	| 游戏名      | `ysbin/yscfg.ybn`（YSCF）标题字段，CP932           |
//	| YU-RIS 版本 | `ysbin/ysc.ybn`（YSCM）容器头版本，495 ⇒ `0.495`   |
//	| 窗口图标    | 工程根 `*.exe` 的 RT_GROUP_ICON / RT_ICON 资源      |
//
// 图标解码只覆盖 DIB（BI_RGB，32/24/8bpp）。PNG 压缩图标（Vista 起常见于
// 256×256 项）不解码，遇到就按尺寸降序回退到 DIB 项；都没有时不伪造图标。

// KernelName 是内核名（窗口标题/状态 JSON 用）。
const KernelName = "yuris-kernel"

// KernelVersion 是内核版本（与 capi 的版本串同源）。
//
// 参考实现用 cargo 包版本；Go 侧没有编译期包版本，这里显式给出与
// `capi` 一致的串，避免两个面各说一套。
const KernelVersion = "1.0.0"

// SupportedEngineVersion 报告版本是否在「可用」范围内。
//
// 判据是**十进制版本带** 450..=495（官方 BETA 4 主线），不是 yscfg 里的
// 引擎常量（0xC0/0x138/0x1E0/0x1E1 是容器版本，另一套编码，别混用）。
// BETA 2/3 适配中，商业 5xx（如 v555）适配中，都不算支持。
//
// 宿主只拿这个判据着色，不自己比较版本号。
func SupportedEngineVersion(version uint32) bool {
	return version >= 450 && version <= 495
}

// SupportedContainerVersion 报告 yscfg 原始版本常量是否在已取证区间内。
//
// 这是旧口径（SupportedEngineVersion 以前按它判定）。保留独立名字，因为
// 「引擎显示版本」与「存档容器常量」是两套编码：把 0x1E0 当 480 来判支持范围
// 会让 495 工程被判成「不支持」。
func SupportedContainerVersion(raw uint32) bool {
	switch raw {
	case 0x00C0, // 0.450–0.466
		0x0138, // 0.470–0.479(0.13)
		0x01E0, // 0.479(0.14)–0.495
		0x01E1: // 0.481 商业构建
		return true
	}
	return false
}

// EngineSeries 是引擎系列。
type EngineSeries int

const (
	SeriesUnknown    EngineSeries = iota
	SeriesBeta2                   // 0.255(0.55)
	SeriesBeta3                   // 0.276 / 0.292(0.92)
	SeriesBeta4                   // 0.450–0.495(主线)
	SeriesCommercial              // 5xx(v500/v555)
)

func (s EngineSeries) String() string {
	switch s {
	case SeriesBeta2:
		return "BETA2"
	case SeriesBeta3:
		return "BETA3"
	case SeriesBeta4:
		return "BETA4"
	case SeriesCommercial:
		return "5xx"
	default:
		return "unknown"
	}
}

// IconImage 是已解码的窗口图标（RGBA8，逐行从上到下）。
type IconImage struct {
	Width  uint32
	Height uint32
	// RGBA 是 width*height*4 字节。
	RGBA []byte
}

// Identity 是游戏身份（宿主可读变量）。
type Identity struct {
	// ProjectName 是工程根目录名（游戏名缺失时的回退）。
	ProjectName string
	// GameTitle 是工程 `yscfg.ybn` 标题 = 游戏真名；nil = 缺失/空串。
	GameTitle *string
	// EngineVersion 是 YU-RIS 引擎版本（`ysc.ybn` 头版本；495 ⇒ 0.495）。
	EngineVersion uint32
	// KernelVersion 是内核版本。
	KernelVersion string
	// Icon 是从官方 exe 资源抽出的窗口图标；nil = 缺失。
	Icon *IconImage
}

// IdentityFromBoot 是启动期构造（引擎装配层调用一次）。
//
// titleBytes 是 `yscfg.ybn` 的标题原始字节；withIcon = false 时跳过 exe 扫描
// （headless/用例不需要图标，省一次文件读取）。
func IdentityFromBoot(project *Project, titleBytes []byte, engineVersion uint32, withIcon bool) Identity {
	projectName := ""
	if project != nil {
		projectName = filepath.Base(project.Root())
	}
	var icon *IconImage
	if withIcon && project != nil {
		icon = LoadIcon(project.Root())
	}
	return Identity{
		ProjectName:   projectName,
		GameTitle:     decodeTitle(titleBytes),
		EngineVersion: engineVersion,
		KernelVersion: KernelVersion,
		Icon:          icon,
	}
}

// DisplayTitle 返回展示用游戏名：`yscfg` 标题优先，否则工程目录名。
func (i Identity) DisplayTitle() string {
	if i.GameTitle != nil && *i.GameTitle != "" {
		return *i.GameTitle
	}
	return i.ProjectName
}

// EngineVersionText 把引擎版本写成 `0.495` 形式（`495 → "0.495"`、
// `1234 → "1.234"`）。
func (i Identity) EngineVersionText() string {
	return itoaInt64(int64(i.EngineVersion/1000)) + "." + threeDigitsPadded(i.EngineVersion%1000)
}

// threeDigitsPadded 把 0..999 补足三位（`5 → "005"`），保证 `0.005` 这类
// 少见的版本串形态稳定。
func threeDigitsPadded(v uint32) string {
	out := itoaInt64(int64(v))
	for len(out) < 3 {
		out = "0" + out
	}
	return out
}

// EngineSupported 报告引擎版本是否在「可用」范围内（宿主角标着色用）。
func (i Identity) EngineSupported() bool { return SupportedEngineVersion(i.EngineVersion) }

// WindowTitle 是窗口标题：游戏真名 · YU-RIS 版本 · 内核版本。
func (i Identity) WindowTitle() string {
	return i.DisplayTitle() + " · YU-RIS " + i.EngineVersionText() +
		" · " + KernelName + " " + i.KernelVersion
}

// Summary 是单行摘要（日志用）。
func (i Identity) Summary() string {
	icon := "none"
	if i.Icon != nil {
		icon = itoaInt64(int64(i.Icon.Width)) + "x" + itoaInt64(int64(i.Icon.Height))
	}
	return "game=\"" + i.DisplayTitle() + "\" yuris=" + i.EngineVersionText() +
		" kernel=" + KernelName + " " + i.KernelVersion + " icon=" + icon
}

// ToJSON 输出 `/api/status` 的 identity 对象（最小 JSON）。
func (i Identity) ToJSON() string {
	game := "null"
	if i.GameTitle != nil {
		game = "\"" + jsonEscape(*i.GameTitle) + "\""
	}
	icon := "null"
	if i.Icon != nil {
		icon = "\"" + itoaInt64(int64(i.Icon.Width)) + "x" + itoaInt64(int64(i.Icon.Height)) + "\""
	}
	return "{\"game\":" + game +
		",\"project\":\"" + jsonEscape(i.ProjectName) + "\"" +
		",\"engine_version\":" + itoaInt64(int64(i.EngineVersion)) +
		",\"engine_version_text\":\"" + i.EngineVersionText() + "\"" +
		",\"kernel\":\"" + KernelName + "\"" +
		",\"kernel_version\":\"" + jsonEscape(i.KernelVersion) + "\"" +
		",\"icon\":" + icon + "}"
}

// decodeTitle 是 CP932 标题解码；去掉首尾 NUL/空白，空串视为缺失。
//
// trim 两端而不仅是尾部：部分工程在标题前留了换行/空格作为排版对齐，
// 官方窗口标题显示的是去掉这些之后的文本。
func decodeTitle(raw []byte) *string {
	if len(raw) == 0 {
		return nil
	}
	text, d := format.CodecCp932.DecodeStrict(raw, "ysbin/yscfg.ybn")
	if d.Code != "" {
		return nil
	}
	trimmed := strings.TrimFunc(text, func(r rune) bool {
		return r == 0 || isUnicodeWhitespace(r)
	})
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// isUnicodeWhitespace 复刻 Rust `char::is_whitespace` 的分类（Go 的
// unicode.IsSpace 覆盖面与之不同，尤其是 U+FEFF 不算空白、U+0085 算）。
func isUnicodeWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x85, 0xA0, 0x1680,
		0x2000, 0x2001, 0x2002, 0x2003, 0x2004, 0x2005, 0x2006, 0x2007,
		0x2008, 0x2009, 0x200A, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000:
		return true
	}
	return false
}

// maxIconExeBytes 是单个 exe 的读取上限（防御异常文件；正常游戏 exe 远小于此）。
const maxIconExeBytes = 64 << 20

// LoadIcon 从工程根的 exe 资源里取窗口图标。
//
// 多个 exe 时按文件大小降序尝试（游戏本体通常远大于 `エンジン設定.exe`
// 这类附带工具）；第一个能解出图标的胜出。
func LoadIcon(root string) *IconImage {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	type candidate struct {
		size int64
		path string
	}
	var exes []candidate
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		exes = append(exes, candidate{size: info.Size(), path: filepath.Join(root, e.Name())})
	}
	// 大小降序；同大小时按路径升序（确定性，不依赖目录枚举顺序）。
	sort.Slice(exes, func(i, j int) bool {
		if exes[i].size != exes[j].size {
			return exes[i].size > exes[j].size
		}
		return exes[i].path < exes[j].path
	})
	for _, exe := range exes {
		if exe.size == 0 || exe.size > maxIconExeBytes {
			continue
		}
		raw, err := os.ReadFile(exe.path)
		if err != nil {
			continue
		}
		if icon := iconFromPE(raw); icon != nil {
			return icon
		}
	}
	return nil
}

// --- PE 只读视图 ---

// peView 是 PE 只读视图（节表 + 资源目录 RVA）。
type peView struct {
	data        []byte
	sections    []peSection
	resourceRVA uint32
}

type peSection struct {
	address   uint32 // VirtualAddress
	span      uint32 // max(VirtualSize, SizeOfRawData)
	rawOffset uint32 // PointerToRawData
	rawSize   uint32 // SizeOfRawData
}

// parsePE 解析 PE 头；任何结构不闭合都返回 ok=false（不抛错，图标是可选能力）。
func parsePE(data []byte) (*peView, bool) {
	if len(data) < 0x40 || data[0] != 'M' || data[1] != 'Z' {
		return nil, false
	}
	peOff, ok := readU32(data, 0x3C)
	if !ok {
		return nil, false
	}
	pe := int(peOff)
	if pe+24 > len(data) || !bytes.Equal(data[pe:pe+4], []byte{'P', 'E', 0, 0}) {
		return nil, false
	}
	sectionCount, ok := readU16(data, pe+6)
	if !ok {
		return nil, false
	}
	optionalSize, ok := readU16(data, pe+20)
	if !ok {
		return nil, false
	}
	optional := pe + 24
	if optional+int(optionalSize) > len(data) {
		return nil, false
	}
	magic, ok := readU16(data, optional)
	if !ok {
		return nil, false
	}
	var dataDirs int
	switch magic {
	case 0x10B:
		dataDirs = optional + 96
	case 0x20B:
		dataDirs = optional + 112
	default:
		return nil, false
	}
	if dataDirs+24 > len(data) {
		return nil, false
	}
	resourceRVA, ok := readU32(data, dataDirs+16)
	if !ok {
		return nil, false
	}
	out := &peView{data: data, resourceRVA: resourceRVA}
	out.sections = make([]peSection, 0, sectionCount)
	table := optional + int(optionalSize)
	for index := 0; index < int(sectionCount); index++ {
		at := table + index*40
		if at+40 > len(data) {
			return nil, false
		}
		virtualSize, _ := readU32(data, at+8)
		virtualAddress, _ := readU32(data, at+12)
		rawSize, _ := readU32(data, at+16)
		rawPointer, _ := readU32(data, at+20)
		span := virtualSize
		if rawSize > span {
			span = rawSize
		}
		out.sections = append(out.sections, peSection{
			address: virtualAddress, span: span, rawOffset: rawPointer, rawSize: rawSize,
		})
	}
	return out, true
}

// rvaToOffset 把 RVA 映射到文件偏移（节内偏移超过原始数据长度则不算命中）。
func (p *peView) rvaToOffset(rva uint32) (int, bool) {
	for _, s := range p.sections {
		if rva < s.address {
			continue
		}
		if uint64(rva) >= uint64(s.address)+uint64(s.span) {
			continue
		}
		delta := rva - s.address
		if delta >= s.rawSize {
			return 0, false
		}
		return int(uint64(s.rawOffset) + uint64(delta)), true
	}
	return 0, false
}

// dirEntry 是资源目录条目：(名称/ID, 偏移)；偏移高位置 1 表示子目录。
type dirEntry struct {
	id     uint32
	offset uint32
}

// readDirEntries 读一个资源目录的条目表。
func readDirEntries(data []byte, base, offset int) ([]dirEntry, bool) {
	at := base + offset
	if at < 0 || at+16 > len(data) {
		return nil, false
	}
	named, ok := readU16(data, at+12)
	if !ok {
		return nil, false
	}
	ids, ok := readU16(data, at+14)
	if !ok {
		return nil, false
	}
	// named+ids 在恶意文件里可能相加溢出，按 int 计算足够（最多 131070 条）。
	count := int(named) + int(ids)
	out := make([]dirEntry, 0, count)
	for index := 0; index < count; index++ {
		entry := at + 16 + index*8
		if entry+8 > len(data) {
			return nil, false
		}
		id, _ := readU32(data, entry)
		off, _ := readU32(data, entry+4)
		out = append(out, dirEntry{id: id, offset: off})
	}
	return out, true
}

// subDirOffset 解析「偏移高位置 1 = 子目录」。
func subDirOffset(offset uint32) (int, bool) {
	if offset&0x8000_0000 == 0 {
		return 0, false
	}
	return int(offset & 0x7FFF_FFFF), true
}

// resourceLeaf 是某个资源类型下的一个叶子（ID → 字节）。
type resourceLeaf struct {
	id    uint32
	bytes []byte
}

// resourceLeaves 收集某资源类型下所有 `ID → 字节`。
//
// 资源目录三层结构：类型 → 名称/ID → 语言。同一 ID 可能有多语言副本，
// 参考实现按语言表顺序取第一个能读出的，这里保持一致。
func resourceLeaves(pe *peView, base int, wantType uint32) []resourceLeaf {
	var out []resourceLeaf
	types, ok := readDirEntries(pe.data, base, 0)
	if !ok {
		return out
	}
	for _, t := range types {
		if t.id != wantType {
			continue
		}
		typeDir, ok := subDirOffset(t.offset)
		if !ok {
			continue
		}
		names, ok := readDirEntries(pe.data, base, typeDir)
		if !ok {
			continue
		}
		for _, name := range names {
			nameDir, ok := subDirOffset(name.offset)
			if !ok {
				continue
			}
			languages, ok := readDirEntries(pe.data, base, nameDir)
			if !ok {
				continue
			}
			for _, lang := range languages {
				if data, ok := tableResourceData(pe, base, int(lang.offset)); ok {
					out = append(out, resourceLeaf{id: name.id, bytes: data})
					break
				}
			}
		}
	}
	return out
}

// tableResourceData 读资源数据表项（RVA + 大小 → 文件字节）。
func tableResourceData(pe *peView, base, offset int) ([]byte, bool) {
	at := base + offset
	if at < 0 || at+16 > len(pe.data) {
		return nil, false
	}
	rva, ok := readU32(pe.data, at)
	if !ok {
		return nil, false
	}
	size, ok := readU32(pe.data, at+4)
	if !ok {
		return nil, false
	}
	start, ok := pe.rvaToOffset(rva)
	if !ok {
		return nil, false
	}
	end := uint64(start) + uint64(size)
	if end > uint64(len(pe.data)) {
		return nil, false
	}
	return pe.data[start:end], true
}

// iconGroupEntry 是 GRPICONDIR 的一项：(宽, bpp, RT_ICON id)；宽 0 表示 256。
type iconGroupEntry struct {
	width uint32
	bpp   uint16
	id    uint16
}

// parseIconGroup 解析 GRPICONDIR。
func parseIconGroup(data []byte) []iconGroupEntry {
	count, ok := readU16(data, 4)
	if !ok {
		return nil
	}
	out := make([]iconGroupEntry, 0, count)
	for index := 0; index < int(count); index++ {
		at := 6 + index*14
		if at+14 > len(data) {
			break
		}
		width := uint32(data[at])
		if data[at] == 0 {
			width = 256
		}
		bpp, ok := readU16(data, at+6)
		if !ok {
			break
		}
		id, ok := readU16(data, at+12)
		if !ok {
			break
		}
		out = append(out, iconGroupEntry{width: width, bpp: bpp, id: id})
	}
	return out
}

// iconRank 是候选图标的优先序键（小者优先）。
//
// 任务栏/标题栏按 32px 取图，所以 16..=64 这一档里离 32 最近的排最前；
// 只有大图（128/256）的作品退化为取最大尺寸（缩放后仍比缺省图标好）。
// 同尺寸取更大 bpp（Reverse(bpp) 语义：bpp 大者优先）。
func iconRank(e iconGroupEntry) (group uint8, distance uint32, negBPP int32) {
	if e.width >= 16 && e.width <= 64 {
		d := int64(e.width) - 32
		if d < 0 {
			d = -d
		}
		return 0, uint32(d), -int32(e.bpp)
	}
	// 大图档：`u32::MAX - width` 等价于「宽度越大越靠前」。
	return 1, ^e.width, -int32(e.bpp)
}

// iconFromPE 从一份 PE 字节里抽图标；按尺寸优先序，第一个可解码的胜出。
func iconFromPE(data []byte) *IconImage {
	pe, ok := parsePE(data)
	if !ok || pe.resourceRVA == 0 {
		return nil
	}
	base, ok := pe.rvaToOffset(pe.resourceRVA)
	if !ok {
		return nil
	}
	groups := resourceLeaves(pe, base, 14) // RT_GROUP_ICON
	if len(groups) == 0 {
		return nil
	}
	icons := resourceLeaves(pe, base, 3) // RT_ICON
	if len(icons) == 0 {
		return nil
	}
	var candidates []iconGroupEntry
	for _, group := range groups {
		candidates = append(candidates, parseIconGroup(group.bytes)...)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		gi, di, bi := iconRank(candidates[i])
		gj, dj, bj := iconRank(candidates[j])
		if gi != gj {
			return gi < gj
		}
		if di != dj {
			return di < dj
		}
		return bi < bj
	})
	for _, candidate := range candidates {
		for _, icon := range icons {
			if icon.id != uint32(candidate.id) {
				continue
			}
			if decoded := decodeDibIcon(icon.bytes); decoded != nil {
				return decoded
			}
			break // 同 ID 只对应一个数据项
		}
	}
	return nil
}

// PNGSignature 是 PNG 压缩图标的前 8 字节（本解码器不支持，遇到即跳过）。
var PNGSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}

// decodeDibIcon 解码 DIB 形式的 `RT_ICON`（BITMAPINFOHEADER + XOR 位图 + AND 掩码）。
//
// 只接受 BI_RGB 的 32/24/8bpp；PNG 压缩项与其它位深返回 nil，由调用方
// 回退到下一尺寸。
func decodeDibIcon(data []byte) *IconImage {
	if bytes.HasPrefix(data, PNGSignature) {
		return nil
	}
	headerSize, ok := readU32(data, 0)
	if !ok {
		return nil
	}
	widthRaw, ok := readI32(data, 4)
	if !ok {
		return nil
	}
	heightRaw, ok := readI32(data, 8)
	if !ok {
		return nil
	}
	bpp, ok := readU16(data, 14)
	if !ok {
		return nil
	}
	compression, ok := readU32(data, 16)
	if !ok {
		return nil
	}
	if headerSize < 40 || compression != 0 || widthRaw <= 0 || heightRaw == 0 {
		return nil
	}
	width := int(widthRaw)
	// 高度绝对值 = XOR 位图 + AND 掩码两半之和，所以必须是偶数。
	fullHeight := int(heightRaw)
	if fullHeight < 0 {
		fullHeight = -fullHeight
	}
	if fullHeight%2 != 0 {
		return nil
	}
	height := fullHeight / 2
	if width == 0 || height == 0 || width > 512 || height > 512 {
		return nil
	}
	if bpp != 8 && bpp != 24 && bpp != 32 {
		return nil
	}
	topDown := heightRaw < 0

	pixelOffset := int(headerSize)
	var palette [][4]uint8
	if bpp == 8 {
		used, ok := readU32(data, 32)
		if !ok {
			return nil
		}
		count := int(used)
		if count == 0 {
			count = 256
		}
		if count > 256 {
			count = 256
		}
		end := pixelOffset + count*4
		if end > len(data) {
			return nil
		}
		palette = make([][4]uint8, 0, count)
		for index := 0; index < count; index++ {
			at := pixelOffset + index*4
			// DIB 调色板是 BGRA（存储序），输出按 RGBA 排列。
			palette = append(palette, [4]uint8{data[at+2], data[at+1], data[at], 255})
		}
		pixelOffset = end
	}

	stride := ((width*int(bpp) + 31) / 32) * 4
	pixelEnd := pixelOffset + stride*height
	if pixelEnd > len(data) || pixelEnd < pixelOffset {
		return nil
	}

	rgba := make([]byte, width*height*4)
	anyAlpha := false
	for y := 0; y < height; y++ {
		sourceY := y
		if !topDown {
			sourceY = height - 1 - y
		}
		row := pixelOffset + sourceY*stride
		for x := 0; x < width; x++ {
			var r, g, b, a uint8
			switch bpp {
			case 32:
				at := row + x*4
				r, g, b, a = data[at+2], data[at+1], data[at], data[at+3]
			case 24:
				at := row + x*3
				r, g, b, a = data[at+2], data[at+1], data[at], 255
			default:
				at := row + x
				if at >= len(data) {
					return nil
				}
				entry := palette[int(data[at])]
				r, g, b, a = entry[0], entry[1], entry[2], entry[3]
			}
			if a != 0 {
				anyAlpha = true
			}
			at := (y*width + x) * 4
			rgba[at] = r
			rgba[at+1] = g
			rgba[at+2] = b
			rgba[at+3] = a
		}
	}
	// 旧式 32bpp 图标 alpha 恒 0，透明度由 AND 掩码表达。
	if bpp == 32 && !anyAlpha {
		for i := 3; i < len(rgba); i += 4 {
			rgba[i] = 255
		}
	}

	needsMask := bpp != 32 || !anyAlpha
	if needsMask {
		maskOffset := pixelEnd
		maskStride := ((width + 31) / 32) * 4
		maskEnd := maskOffset + maskStride*height
		if maskEnd <= len(data) && maskEnd >= maskOffset {
			for y := 0; y < height; y++ {
				sourceY := y
				if !topDown {
					sourceY = height - 1 - y
				}
				row := maskOffset + sourceY*maskStride
				for x := 0; x < width; x++ {
					// AND 掩码置 1 = 该像素透明。
					if data[row+x/8]&(0x80>>(uint(x)%8)) != 0 {
						rgba[(y*width+x)*4+3] = 0
					}
				}
			}
		}
	}
	return &IconImage{Width: uint32(width), Height: uint32(height), RGBA: rgba}
}

func readU16(data []byte, at int) (uint16, bool) {
	if at < 0 || at+2 > len(data) {
		return 0, false
	}
	return uint16(data[at]) | uint16(data[at+1])<<8, true
}

func readU32(data []byte, at int) (uint32, bool) {
	if at < 0 || at+4 > len(data) {
		return 0, false
	}
	return uint32(data[at]) | uint32(data[at+1])<<8 | uint32(data[at+2])<<16 | uint32(data[at+3])<<24, true
}

func readI32(data []byte, at int) (int32, bool) {
	v, ok := readU32(data, at)
	return int32(v), ok
}

// --- 版本 → 系列/容器版本 ---

// VersionIdentity 是 yscfg 版本值的容器化投影（决定存档写盘档案）。
//
// 与 Identity 分开：Identity 回答「宿主展示什么」，VersionIdentity 回答
// 「存档按哪套布局写」。两者用的是**两套编码**（十进制版本 vs 引擎常量）。
type VersionIdentity struct {
	// Raw 是 yscfg 头里的原始版本值（引擎常量，如 0x1E0）。
	Raw uint32
	// Version 是脚本可读的版本串（如 "494"）。
	Version string
	Series  EngineSeries
	// ContainerVersion 是存档容器版本常量（决定写盘档案）。
	ContainerVersion uint32
}

// IdentifyVersion 把 yscfg 的原始版本值映射成系列 + 存档容器版本。
func IdentifyVersion(raw uint32, versionText string) VersionIdentity {
	id := VersionIdentity{Raw: raw, Version: versionText}
	switch raw {
	case 0x00C0:
		id.Series, id.ContainerVersion = SeriesBeta4, 0x00C0
	case 0x0138:
		id.Series, id.ContainerVersion = SeriesBeta4, 0x0138
	case 0x01E0, 0x01E1:
		id.Series, id.ContainerVersion = SeriesBeta4, raw
	default:
		// 未取证的容器常量：仍给一个系列猜测（按版本串前缀），容器版本保留原值，
		// 由调用方按「无证据则不写该块」处理。
		id.Series = versionSeriesFromText(versionText)
		id.ContainerVersion = raw
	}
	return id
}

// versionSeriesFromText 按版本串前缀猜系列（用于未取证的容器常量）。
func versionSeriesFromText(versionText string) EngineSeries {
	v := strings.TrimSpace(versionText)
	switch {
	case strings.HasPrefix(v, "25"), strings.HasPrefix(v, "55"):
		return SeriesBeta2
	case strings.HasPrefix(v, "27"), strings.HasPrefix(v, "29"), strings.HasPrefix(v, "92"):
		return SeriesBeta3
	case strings.HasPrefix(v, "45"), strings.HasPrefix(v, "46"), strings.HasPrefix(v, "47"),
		strings.HasPrefix(v, "48"), strings.HasPrefix(v, "49"):
		return SeriesBeta4
	case strings.HasPrefix(v, "50"):
		return SeriesCommercial
	}
	return SeriesUnknown
}

// DetectCodecFromProject 探测工程的文本编码（供补丁路线选择）。
//
// 优先级与参考一致：显式 codecs.json → sjis_ext.bin 存在（隧道）→ 字节自检。
// 自检只在 CP932 与 GBK 之间裁决（Big5 需要显式指定：前导区间重叠无法可靠区分）。
func DetectCodecFromProject(src vfs.DataSource, explicit string) format.Codec {
	switch strings.ToLower(strings.TrimSpace(explicit)) {
	case "gbk", "gb2312", "cp936":
		return format.CodecGbk
	case "big5", "cp950":
		return format.CodecBig5
	case "original", "cp932", "":
		// 继续走自动探测。
	case "tunnel", "sjis_ext":
		return format.CodecCp932 // 隧道仍是 CP932 + 查表，codec 不变。
	}
	if src == nil {
		return format.CodecCp932
	}
	key, d := vfs.NewLookupKey([]byte("ysbin/ysc.ybn"), CODEC)
	if d.Code != "" {
		return format.CodecCp932
	}
	head, d := src.OpenPrefix(key, 4096)
	if d.Code != "" || len(head) == 0 {
		return format.CodecCp932
	}
	return format.DetectCodec([][]byte{head}).Codec
}
