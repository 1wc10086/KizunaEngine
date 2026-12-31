package rt

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/vfs"
	"kizuna/enginego/core"
)

// 工程数据入口（对应参考 yu-engine/src/project.rs）。
//
// 引擎的封包发现（FUN_0045eda0 / FUN_0045e3b8，见 docs/formats/ypf.md §4）：
// 在工程目录下扫 `*.ypf`，子目录**只递归 `pac/`**；`update1..9.ypf` 登记为
// 增量层，其余 `.ypf` 是基础包。工程目录有两种形态：
//
//   - 开发工程：`<project>/data/`（SDK 布局；包在 `data/*.ypf` 与 `data/pac/*.ypf`）；
//   - 发行版：`<project>/`（包在 `<project>/*.ypf` 与 `<project>/pac/*.ypf`，
//     例如商业包的 `pac/bn.ypf`、`pac/cg.ypf` 这种按内容命名的多包）。
//
// 旧约定保留：`data.ypf` 只是「根目录只有一个基础包」的特例；`data/` 同时存在
// 时作为散盘叠层（覆写包内容）。`save/data` 不是入口，不识别。
//
// 扫描到的非 YPF 文件跳过并计数，不是错误：实测商业包 `pac/ed01..04.ypf`
// 就是 MPEG-PS 影片，只靠扩展名分不出来。

// CODEC 是语料编码（与全仓一致：资源名/包内路径恒按 CP932 解释）。
const CODEC format.Codec = format.CodecCp932

// YPFMagic 是 YPF 魔数（docs/formats/ypf.md §1）。
var YPFMagic = [4]byte{'Y', 'P', 'F', 0}

// contentMarkers 是散盘数据根的识别标记：任一子目录存在即视为数据目录。
//
// 用于区分「真散盘工程」与「只有几个包的空目录」，避免把发行版根目录
// （含 exe、存档、备份）整体当资产树索引。
var contentMarkers = []string{
	"ysbin",
	"cg",
	"cgsys",
	"se",
	"bgm",
	"voice",
	"voicefast",
	"config",
	"save",
	"pac",
}

// PackSet 是封包层（一个工程下扫描到的全部 YPF）。
type PackSet struct {
	// Base 是基础包（按路径字典序，确定性；后挂覆盖先挂）。
	//
	// **不做 data/base 提权**：参考实现只按文件名字典序排基础包，`data.ypf`
	// 不享有「必须先挂」的地位。引擎实测的挂载顺序就是扫描顺序 + 文件名序。
	Base []string
	// Updates 是增量层 `update1..9.ypf`（按序号升序）。
	Updates []string
	// Skipped 是扫描到但魔数不是 `YPF\0` 的文件（如伪装成 `.ypf` 的影片）。
	Skipped []string
}

// IsEmpty 报告是否一个包都没有（纯散盘工程）。
func (p PackSet) IsEmpty() bool { return len(p.Base) == 0 && len(p.Updates) == 0 }

// DataEntryKind 是数据入口形态。
type DataEntryKind int

const (
	// DataEntryPacked 是封包层（基础包 + 增量层）。
	DataEntryPacked DataEntryKind = iota
	// DataEntryLoose 是散盘目录（内容直接位于其下：`ysbin/`、`cg/` …）。
	DataEntryLoose
)

// DataEntry 是数据入口（主形态；散盘叠层另见 Project.Loose）。
type DataEntry struct {
	Kind  DataEntryKind
	Packs PackSet
	// Dir 仅在 Kind == DataEntryLoose 时有效。
	Dir string
}

// KindName 返回稳定形态名（"packed"/"loose"）。
func (e DataEntry) KindName() string {
	if e.Kind == DataEntryLoose {
		return "loose"
	}
	return "packed"
}

// Path 返回主入口路径：第一个基础包（没有则第一个增量包），散盘则是目录。
func (e DataEntry) Path() string {
	if e.Kind == DataEntryLoose {
		return e.Dir
	}
	if len(e.Packs.Base) > 0 {
		return e.Packs.Base[0]
	}
	if len(e.Packs.Updates) > 0 {
		return e.Packs.Updates[0]
	}
	return ""
}

// SourceOrder 是官方脚本源顺序（FUN_0045177d 的 DAT_0080288c 分支）。
//
// 模式 0（PE 初值/常规）= `[0,1,3,2]`：散盘在包之前；
// 模式 1（`YS_RES`/`YSER` 检查置位）= `[0,1,2,3]`：包在散盘之前。
type SourceOrder int

const (
	// SourceOrderLooseFirst 是官方 DAT_0080288c=0：散盘优先（默认）。
	SourceOrderLooseFirst SourceOrder = iota
	// SourceOrderPackFirst 是官方 DAT_0080288c=1：封包优先。
	SourceOrderPackFirst
)

// AsStr 返回稳定名字（trace/golden 口径）。
func (o SourceOrder) AsStr() string {
	if o == SourceOrderPackFirst {
		return "pack-first"
	}
	return "loose-first"
}

// String 是 AsStr 的别名（fmt 接口用）。
func (o SourceOrder) String() string { return o.AsStr() }

// Project 是已解析的工程根。
type Project struct {
	root    string
	auxRoot string
	// dataRoot 是数据根：散盘回退与包扫描的共同根（开发工程 = `<root>/data`，
	// 发行版 = `<root>`）。
	dataRoot string
	packs    PackSet
	// loose 是散盘叠层（存在时参与官方四源顺序；发行版根目录/开发工程 `data/`）。
	loose       string
	hasLoose    bool
	sourceOrder SourceOrder
	// overlay 是运行时合成资产叠层（挂载栈最高优先；`LOAD[ID]` 缩略图）。
	//
	// 内容哈希命名 ⇒ 重复写入幂等；所有 OpenSource()/Mount() 出来的数据源
	// 共享同一份，渲染器纹理解析与 VM 资产解析看到相同字节。
	overlay *vfs.SharedMem
}

// DatasetInfo 是 `/api/status` 用的数据入口摘要。
type DatasetInfo struct {
	Kind    string
	Path    string
	Bytes   int64
	Packs   int
	Updates int
	Skipped int
}

// Summary 是单行摘要（CLI / 宿主 / 服务端日志统一口径）。
func (d DatasetInfo) Summary() string {
	return d.Kind + ":" + d.Path +
		" (" + itoaInt64(d.Bytes) + " bytes, packs=" + itoaInt(d.Packs) +
		" updates=" + itoaInt(d.Updates) + " skipped=" + itoaInt(d.Skipped) + ")"
}

// ToJSON 输出 `/api/status` 的 dataset 对象（最小 JSON）。
func (d DatasetInfo) ToJSON() string {
	return "{\"kind\":\"" + jsonEscape(d.Kind) + "\",\"path\":\"" + jsonEscape(d.Path) +
		"\",\"bytes\":" + itoaInt64(d.Bytes) + ",\"packs\":" + itoaInt(d.Packs) +
		",\"updates\":" + itoaInt(d.Updates) + ",\"skipped\":" + itoaInt(d.Skipped) + "}"
}

// DiscoverProject 按官方挂载规则发现数据入口。
//
// dataOverride 非空时（`--data`）按覆盖路径的形态判定：文件 = 显式基础包
// （同目录增量层照常叠加），目录 = 数据根。nil 表示不覆盖。
func DiscoverProject(root string, dataOverride *string) (*Project, diag.Diag) {
	overlay := vfs.NewSharedMem(CODEC)

	if dataOverride != nil {
		data := *dataOverride
		if info, err := os.Stat(data); err == nil {
			if !info.IsDir() {
				dir := parentDir(data)
				return assembleProject(root, dir, false, data, &overlay)
			}
			return assembleProject(root, data, false, "", &overlay)
		}
		return nil, diag.WithDetail(diag.Fatal(diag.CodeVfsMissing, diag.BoundaryData),
			"--data 指向的路径不存在:%s", data)
	}

	if info, err := os.Stat(root); err == nil && !info.IsDir() {
		dir := parentDir(root)
		return assembleProject(dir, dir, false, root, &overlay)
	} else if err != nil || !info.IsDir() {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeVfsMissing, diag.BoundaryData),
			"工程根不存在:%s;期望 <project>/data.ypf、<project>/data/ 或 <project>/pac/*.ypf", root)
	}

	// 开发工程（SDK 布局）把数据放在 `<root>/data/`；发行版直接用 `<root>`。
	dataRoot := root
	if dev := core.FindChildDirectory(root, "data"); dev != "" {
		dataRoot = dev
	}
	return assembleProject(root, dataRoot, true, "", &overlay)
}

// assembleProject 扫描并装配一个数据根。
//
// 扫描范围 = 数据根 + 数据根 `/pac`；scanProjectRoot 为真时再并入工程根一层
// （引擎的发现规则是「根 + pac」，开发工程的包可能放在工程根）。
// 按魔数分流基础包/增量层/跳过。
func assembleProject(root, dataRoot string, scanProjectRoot bool, preferred string, overlay *vfs.SharedMem) (*Project, diag.Diag) {
	var packs PackSet
	type numbered struct {
		n    int
		path string
	}
	var updates []numbered
	seen := map[string]bool{}

	var roots []string
	roots = append(roots, dataRoot)
	if scanProjectRoot && root != dataRoot {
		roots = append(roots, root)
	}
	for _, dir := range scanDirs(roots) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var files []string
		for _, e := range entries {
			if e.IsDir() || !isYpfName(e.Name()) {
				continue
			}
			files = append(files, filepath.Join(dir, e.Name()))
		}
		// 文件名排序：与文件系统枚举顺序无关，保证挂载顺序可复现。
		sort.Strings(files)
		for _, path := range files {
			identity := canonicalPath(path)
			if seen[identity] {
				continue
			}
			seen[identity] = true
			if !hasYPFMagic(path) {
				packs.Skipped = append(packs.Skipped, path)
				continue
			}
			if n, ok := updateNumber(path); ok {
				updates = append(updates, numbered{n: n, path: path})
				continue
			}
			packs.Base = append(packs.Base, path)
		}
	}

	sort.Strings(packs.Base)
	if preferred != "" {
		// `--data <pack>` / 位置参数直接给包文件：显式覆盖 = 只挂这一个基础包，
		// 同目录的增量层照常叠加（与旧行为一致）。
		if !hasYPFMagic(preferred) {
			return nil, diag.WithDetail(diag.Fatal(diag.CodeVfsMissing, diag.BoundaryData),
				"指定的数据包不是 YPF（魔数不符）:%s", preferred)
		}
		packs.Base = []string{preferred}
	}
	sort.Slice(updates, func(i, j int) bool {
		if updates[i].n != updates[j].n {
			return updates[i].n < updates[j].n
		}
		// 同序号（理论上不可能，update1 只能有一个）按路径稳定排序。
		return updates[i].path < updates[j].path
	})
	packs.Updates = make([]string, 0, len(updates))
	for _, u := range updates {
		packs.Updates = append(packs.Updates, u.path)
	}

	hasLoose := looksLikeDataRoot(dataRoot)
	if packs.IsEmpty() && !hasLoose {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeVfsMissing, diag.BoundaryData),
			"找不到数据入口:%s 下没有 YPF 包,也没有散盘数据目录(ysbin/cg/config/save/pac 等)", dataRoot)
	}

	auxRoot := dataRoot
	if dirExists(root) {
		auxRoot = root
	}
	p := &Project{
		root:        root,
		auxRoot:     auxRoot,
		dataRoot:    dataRoot,
		packs:       packs,
		loose:       dataRoot,
		hasLoose:    hasLoose,
		sourceOrder: SourceOrderLooseFirst,
		overlay:     overlay,
	}
	return p, diag.Diag{}
}

// Root 返回工程根。
func (p *Project) Root() string { return p.root }

// AuxRoot 返回辅助源根（编译器表在工程根；工程根不存在时退回数据根）。
func (p *Project) AuxRoot() string { return p.auxRoot }

// DataRoot 返回数据根（散盘回退与包扫描的共同根）。
func (p *Project) DataRoot() string { return p.dataRoot }

// Packs 返回封包层（基础包 / 增量层 / 跳过的非 YPF）。
func (p *Project) Packs() PackSet { return p.packs }

// Loose 返回散盘叠层目录；不存在时 ok=false。
func (p *Project) Loose() (string, bool) {
	if !p.hasLoose {
		return "", false
	}
	return p.loose, true
}

// Entry 返回主入口形态摘要。
func (p *Project) Entry() DataEntry {
	if p.packs.IsEmpty() {
		dir := p.dataRoot
		if p.hasLoose {
			dir = p.loose
		}
		return DataEntry{Kind: DataEntryLoose, Dir: dir}
	}
	return DataEntry{Kind: DataEntryPacked, Packs: p.packs}
}

// UpdatePacks 返回引擎增量包：`update1.ypf`…`update9.ypf`，按序号递增
// （后挂覆盖先挂）。
//
// REA：目录扫描按 `.ypf` 后缀命中 `update1..9.ypf` 并按序号登记
// （FUN_0045eda0 / FUN_0045e3b8，side notes format-ypf.md），
// 随后在基础数据之后依序挂载；序号域就是 1..9，`update10.ypf` 不在内
// （它是基础包）。
func (p *Project) UpdatePacks() []string {
	return append([]string(nil), p.packs.Updates...)
}

// SourceOrder 返回当前官方脚本源顺序。
func (p *Project) SourceOrder() SourceOrder { return p.sourceOrder }

// SetSourceOrder 显式覆盖源顺序（CLI/测试；默认按官方模式 0）。
func (p *Project) SetSourceOrder(order SourceOrder) { p.sourceOrder = order }

// PushSources 把基础包、增量层、散盘按官方顺序压入挂载栈（Mount 后挂覆盖）：
//   - LooseFirst（模式 0）：pack → loose，散盘最终在上；
//   - PackFirst（模式 1）：loose → pack，包最终在上。
//
// 合成资产叠层始终置顶（`LOAD[ID]` 缩略图）。
func (p *Project) pushSources(mount *vfs.Mount) diag.Diag {
	switch p.sourceOrder {
	case SourceOrderPackFirst:
		if d := p.pushLoose(mount); d.Code != "" {
			return d
		}
		if d := p.pushPacks(mount); d.Code != "" {
			return d
		}
	default:
		if d := p.pushPacks(mount); d.Code != "" {
			return d
		}
		if d := p.pushLoose(mount); d.Code != "" {
			return d
		}
	}
	mount.Push(p.overlay)
	return diag.Diag{}
}

func (p *Project) pushPacks(mount *vfs.Mount) diag.Diag {
	for _, path := range p.packs.Base {
		src, d := openYPF(path)
		if d.Code != "" {
			return d
		}
		mount.Push(src)
	}
	for _, path := range p.packs.Updates {
		src, d := openYPF(path)
		if d.Code != "" {
			return d
		}
		mount.Push(src)
	}
	return diag.Diag{}
}

func (p *Project) pushLoose(mount *vfs.Mount) diag.Diag {
	if !p.hasLoose || !dirExists(p.loose) {
		return diag.Diag{}
	}
	src, d := vfs.OpenDirSource(p.loose, CODEC)
	if d.Code != "" {
		return diag.WithDetail(diag.Fatal(diag.CodeVfsIO, diag.BoundaryData),
			"打开 %s 失败: %s", p.loose, d.Error())
	}
	mount.Push(src)
	return diag.Diag{}
}

// OpenSource 打开主数据源（每次 boot 独立打开；文件句柄不复用）。
//
// **调用方必须在用完时 CloseSource**：这里每次都会新开 YPF 的 mmap，
// 不关会让发行版数 GB 的包一直占着地址空间（Android 上尤其致命）。
func (p *Project) OpenSource() (vfs.DataSource, diag.Diag) {
	mount := vfs.NewMount(CODEC)
	if d := p.pushSources(mount); d.Code != "" {
		return nil, d
	}
	return mount, diag.Diag{}
}

// CloseSource 释放数据源持有的映射（Mount / YpfSource 都实现 Close）。
//
// 探测类调用（codecs.json / sjis_ext.bin / 取钥样本）只读很少的字节，
// 但走的是同一条「打开整份封包」的路径 —— 不关就等于泄漏整包映射。
func CloseSource(src vfs.DataSource) {
	if closer, ok := src.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
}

// Overlay 返回运行时合成资产叠层（`LOAD[ID]` 缩略图写入点；所有数据源共享）。
func (p *Project) Overlay() *vfs.SharedMem { return p.overlay }

// OpenAux 打开辅助源：工程根（`system/YSCom/YSCom.ycd` 可能在这里；
// 缺失不是错误）。
func (p *Project) OpenAux() (vfs.DataSource, diag.Diag) {
	src, d := vfs.OpenDirSource(p.auxRoot, CODEC)
	if d.Code != "" {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeVfsIO, diag.BoundaryData),
			"打开 %s 失败: %s", p.auxRoot, d.Error())
	}
	return src, diag.Diag{}
}

// Mount 建纹理挂载栈：与 OpenSource 共用官方源顺序。
func (p *Project) Mount() (*vfs.Mount, diag.Diag) {
	mount := vfs.NewMount(CODEC)
	if d := p.pushSources(mount); d.Code != "" {
		return nil, d
	}
	return mount, diag.Diag{}
}

// Describe 生成 `/api/status` 的入口摘要。
func (p *Project) Describe() DatasetInfo {
	kind := "loose"
	if !p.packs.IsEmpty() {
		kind = "packed"
	}
	path := p.dataRoot
	if len(p.packs.Base) > 0 {
		path = p.packs.Base[0]
	} else if len(p.packs.Updates) > 0 {
		path = p.packs.Updates[0]
	}
	var bytesTotal int64
	for _, path := range append(append([]string(nil), p.packs.Base...), p.packs.Updates...) {
		if info, err := os.Stat(path); err == nil {
			bytesTotal += info.Size()
		}
	}
	return DatasetInfo{
		Kind:    kind,
		Path:    path,
		Bytes:   bytesTotal,
		Packs:   len(p.packs.Base),
		Updates: len(p.packs.Updates),
		Skipped: len(p.packs.Skipped),
	}
}

// parentDir 返回父目录（无父路径时返回 "."，与 Rust 一致）。
func parentDir(path string) string {
	dir := filepath.Dir(path)
	if dir == "" {
		return "."
	}
	return dir
}

// scanDirs 返回包扫描目录：每个给定根一层，外加其 `pac/` 子目录（去重）。
func scanDirs(roots []string) []string {
	dirs := make([]string, 0, len(roots)*2)
	for _, base := range roots {
		for _, candidate := range []string{base, core.FindChildDirectory(base, "pac")} {
			if candidate == "" {
				continue
			}
			dup := false
			for _, d := range dirs {
				if d == candidate {
					dup = true
					break
				}
			}
			if !dup {
				dirs = append(dirs, candidate)
			}
		}
	}
	return dirs
}

// isYpfName 报告扩展名是否为 `.ypf`（大小写不敏感，Windows 文件名本身不区分）。
func isYpfName(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".ypf")
}

// updateNumber 把 `update1..9.ypf` 映射成序号；其余（含 `update10.ypf`）是基础包。
//
// 引擎序号域只有 1..9（docs/formats/ypf.md §4）；比较不区分大小写。
func updateNumber(path string) (int, bool) {
	const prefix = "update"
	const suffix = ".ypf"
	name := strings.ToLower(filepath.Base(path))
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return 0, false
	}
	// 只取去掉前后缀后的那一段：`update1.ypf` → "1"；`update10.ypf` → "10"（两位，
	// 直接排除）。
	digits := name[len(prefix) : len(name)-len(suffix)]
	if len(digits) != 1 || digits[0] < '1' || digits[0] > '9' {
		return 0, false
	}
	return int(digits[0] - '0'), true
}

// hasYPFMagic 报告文件是否以 YPF 协议开头：`YPF\0`，或 MZ 可执行内嵌
// （`YSER` + header_size 之后紧跟 `YPF\0`）。
//
// 为什么必须验魔数而不是只看扩展名：商业包 `pac/ed01..04.ypf` 实际是
// MPEG-PS 影片，按扩展名当包挂载会在索引解析时整会话失败。
//
// 只对 `.ypf` 扩展名的候选调用（见 `isYpfName`），exe 不会被自动引入资源树。
// 内嵌扫描按 1 MiB 块进行（参考 `find_embedded_ypf` 的分块口径），不整读
// 大文件；旧实现整读最多 64 MiB，既多一次大分配又会漏掉 64 MiB 之后的包。
func hasYPFMagic(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() < 4 {
		return false
	}
	var head [4]byte
	// 用 ReadFull 而不是单次 Read：Read 允许短读，会把"只读到 4KiB"当成整份
	// 文件，MZ 内嵌包的 YSER 偏移就永远找不到。
	if _, err := io.ReadFull(f, head[:]); err != nil {
		return false
	}
	if head == YPFMagic {
		return true
	}
	if head[0] != 'M' || head[1] != 'Z' {
		return false
	}
	return findEmbeddedYPFFile(f, info.Size())
}

// embeddedScanChunk 是内嵌包扫描的读取块大小（与参考 1 MiB 一致）。
const embeddedScanChunk = 1 << 20

// findEmbeddedYPFFile 在已打开的文件里分块扫描 `YSER` 头，命中
// `YSER + header_size` 处的 `YPF\0` 才算成功。
//
// 块首的 8 字节余量让块边界上的 `YSER` 序号仍可读；候选魔数用 ReadAt 单独
// 读，因此 header_size 可以跨块。header_size 语义与参考一致：>0 且
// < 0x0100_0000。
func findEmbeddedYPFFile(f *os.File, fileLen int64) bool {
	buf := make([]byte, embeddedScanChunk+8)
	for pos := int64(0); pos < fileLen; pos += embeddedScanChunk {
		want := fileLen - pos
		if want > int64(len(buf)) {
			want = int64(len(buf))
		}
		if _, err := f.ReadAt(buf[:want], pos); err != nil {
			return false
		}
		chunk := buf[:want]
		for start := 0; start+4 <= len(chunk); {
			rel := bytes.Index(chunk[start:], []byte("YSER"))
			if rel < 0 {
				break
			}
			at := start + rel
			if at+8 <= len(chunk) {
				hs := int64(format.U32At(chunk, at+4))
				if hs > 0 && hs < 0x01000000 {
					candidate := pos + int64(at) + hs
					if candidate >= 0 && candidate+4 <= fileLen {
						var magic [4]byte
						if _, err := f.ReadAt(magic[:], candidate); err == nil && magic == YPFMagic {
							return true
						}
					}
				}
			}
			start = at + 1
		}
		if want < int64(len(buf)) {
			break
		}
	}
	return false
}

// looksLikeDataRoot 报告目录是否像散盘数据根（含任一内容标记子目录）。
func looksLikeDataRoot(dir string) bool {
	if !dirExists(dir) {
		return false
	}
	for _, marker := range contentMarkers {
		if core.FindChildDirectory(dir, marker) != "" {
			return true
		}
	}
	return false
}

// dirExists 报告路径是否存在且是目录。
func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// openYPF 打开一个封包数据源。
func openYPF(path string) (*vfs.YpfSource, diag.Diag) {
	src, d := vfs.OpenYpfSource(path, CODEC)
	if d.Code != "" {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeVfsIO, diag.BoundaryData),
			"打开 %s 失败: %s", path, d.Error())
	}
	return src, diag.Diag{}
}

// canonicalPath 返回用于去重的文件身份：优先真实路径，失败退回绝对路径。
//
// 同一包可能同时出现在「工程根」和「pac」两轮扫描里（开发工程的数据根与
// 工程根重叠），不按身份去重会重复挂载、把增量语义弄成「同包挂两次」。
func canonicalPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		if abs, err := filepath.Abs(resolved); err == nil {
			return abs
		}
		return resolved
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

// jsonEscape 是 JSON 字符串转义（与参考 project.rs 的 json_escape 同口径）。
//
// 不用 encoding/json：这里的调用方多是「拼一小段确定性 JSON」（status/日志），
// 键序与转义形态必须逐字节稳定，标准库的字段序/HTML 转义反而会引入分歧。
func jsonEscape(value string) string {
	var out strings.Builder
	out.Grow(len(value))
	for _, ch := range value {
		switch ch {
		case '"':
			out.WriteString("\\\"")
		case '\\':
			out.WriteString("\\\\")
		case '\n':
			out.WriteString("\\n")
		case '\r':
			out.WriteString("\\r")
		case '\t':
			out.WriteString("\\t")
		default:
			if ch < 0x20 {
				out.WriteString("\\u")
				const digits = "0123456789abcdef"
				out.WriteByte(digits[(ch>>12)&0xF])
				out.WriteByte(digits[(ch>>8)&0xF])
				out.WriteByte(digits[(ch>>4)&0xF])
				out.WriteByte(digits[ch&0xF])
			} else {
				out.WriteRune(ch)
			}
		}
	}
	return out.String()
}

// itoaInt64 是 int64 的十进制字符串。
//
// 与 handlers_extra.go 的 itoaInt(int) 并存：那边是 IDNO 拼接用的窄形态，
// 这里要给 DatasetInfo 的字节数（可达 GB 级，int32 目标上 int 会溢出）。
func itoaInt64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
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
