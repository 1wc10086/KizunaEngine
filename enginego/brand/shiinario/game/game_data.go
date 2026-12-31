package game

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrNotFound 表示脚本路径在已打开的归档里没有对应文件。
	ErrNotFound = errors.New("shiinario: file not found")
	// ErrNoArchive 表示游戏目录里没有任何 .WAR 能用指定方案打开。
	ErrNoArchive = errors.New("shiinario: no archive could be opened")
)

// arcLineRE 对应 GameData.cpp 的 `(?:^|\n)Arc=([^\n]+)`（icase）。
// 它要求 Arc= 位于行首或换行之后，且只取到下一个 '\n'；值随后再 Trim。
var arcLineRE = regexp.MustCompile(`(?i)(?:^|\n)Arc=([^\n]+)`)

// candidate 是“某个归档里的某个条目”。只存归档下标，不存接口值：
// 后面的挂载集合用整数比较，避免依赖 Archive 的动态类型可比较性。
type candidate struct {
	archive int
	entry   ArchiveEntry
}

// GameData 是一个已安装游戏的归档集合。
//
// 字段与 native GameData 一一对应：
//   - byStem/stems：按“词干（去扩展名、去目录、折叠大小写）”索引条目；
//   - shared：出现在多个归档里的同名词干，其归档在挂载变化时可能改变胜出者；
//   - mounted：挂载顺序，Pick 优先取挂载更早的归档；
//   - listings：LooseFile 用的大小写不敏感目录列表缓存。
//
// 并发模型：脚本线程可能 00DD/00DF 改挂载，同时预读线程在查文件，因此 mounted
// 和 exe/listings 懒缓存都用 mutex 保护；归档索引本身在 Open 之后只读。
type GameData struct {
	folder     string
	schemeName string
	// extraRoots 是多碟游戏额外的资源目录（主目录之后按参数顺序）。归档查找会遍历
	// 全部根；LooseFile 也按“主目录→额外目录”的顺序解析。EngineIni 仍只看主目录。
	extraRoots []string
	evb        *evbOverlay

	archives []Archive
	byStem   map[string][]candidate
	stems    []string
	shared   map[int]bool

	mu      sync.Mutex
	mounted []int
	// 懒缓存：exe 副本只搜索一次；listings 按目录缓存（nil 表示目录不存在/不可读）。
	exeSearched bool
	exeFound    bool
	exeCopy     []byte
	listings    map[string]*folderListing
	// closed 让 Close 幂等；第二次调用直接返回 nil。
	closed bool
}

// OpenGameData 是 OpenGameDataWithExtras 的单根快捷方式（只扫描游戏目录本身）。
func OpenGameData(folder, scheme string, opener ArchiveOpener) (*GameData, error) {
	return OpenGameDataWithExtras(folder, nil, scheme, opener)
}

// OpenGameDataWithExtras 扫描主目录与额外的多碟资源目录（extraDirs），
// 用 scheme 逐个尝试打开所有 .WAR，并建立统一的词干索引。
//
// 打开顺序是确定性的：
//  1. 主目录的 .WAR，按文件名折叠序稳定排序；
//  2. 依次每个 extraDir，内部同样按折叠序稳定排序；
//  3. 完全相同的根（经 filepath.Clean 后）只扫描一次，避免重复归档。
//
// 与原生 GameData::Open 一致：单个归档打开失败会被跳过；全部失败返回 ErrNoArchive；
// 打开成功后读取主目录引擎 INI 的 Arc= 行并预先挂载该归档（引擎在第一段脚本运行前
// 就会这样做，因此它里面的文件必须排在前面）。额外目录只提供归档内容，不参与
// EngineIni 的主配置判定；LooseFile 会先查主目录，再依次查额外目录。
func OpenGameDataWithExtras(folder string, extraDirs []string, scheme string, opener ArchiveOpener) (*GameData, error) {
	if opener == nil {
		return nil, errors.New("shiinario: nil archive opener")
	}
	roots := rootsForGame(folder, extraDirs)
	data := &GameData{
		folder:     folder,
		schemeName: scheme,
		extraRoots: append([]string(nil), extraDirs...),
		byStem:     make(map[string][]candidate),
		shared:     make(map[int]bool),
		listings:   make(map[string]*folderListing),
	}
	for _, root := range roots {
		wars := warFileNames(root)
		stableSortFold(wars)
		for _, name := range wars {
			archive, err := opener.OpenArchive(combinePath(root, name), scheme)
			if err != nil || archive == nil {
				continue
			}
			index := len(data.archives)
			for _, entry := range archive.Entries() {
				stem := FoldCase(dataStem(entry.Name()))
				list := data.byStem[stem]
				if len(list) == 0 {
					data.stems = append(data.stems, stem)
				}
				data.byStem[stem] = append(list, candidate{archive: index, entry: entry})
			}
			data.archives = append(data.archives, archive)
		}
	}
	for _, list := range data.byStem {
		if len(list) > 1 {
			for _, c := range list {
				data.shared[c.archive] = true
			}
		}
	}
	if len(data.archives) == 0 {
		return nil, fmt.Errorf("%w: no archive in %s (or its extra roots) could be opened with the %s scheme", ErrNoArchive, folder, scheme)
	}
	// 引擎在脚本运行前挂载 RIO.INI 的 Arc= 指定的归档（只认主目录的配置）。
	if ini, ok := EngineIni(folder); ok {
		if raw, err := os.ReadFile(ini); err == nil {
			text := decodeCP932(raw)
			if match := arcLineRE.FindStringSubmatch(text); match != nil {
				data.Mount(trimWhitespace(match[1]), true)
			}
		}
	}
	return data, nil
}

// rootsForGame 返回去重后的扫描根：主目录在前，extraDirs 按原顺序紧随其后。
// 空字符串根会被跳过；Clean 后再比较，避免 "./x" 与 "x" 被扫两遍。
func rootsForGame(folder string, extraDirs []string) []string {
	roots := make([]string, 0, 1+len(extraDirs))
	seen := make(map[string]bool)
	add := func(root string) {
		if root == "" {
			return
		}
		key := filepath.Clean(root)
		if seen[key] {
			return
		}
		seen[key] = true
		roots = append(roots, root)
	}
	add(folder)
	for _, extra := range extraDirs {
		add(extra)
	}
	return roots
}

// warFileNames 返回目录里扩展名为 .war（大小写不敏感）的直接文件名。
func warFileNames(folder string) []string {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if EqualFold(dataExtension(entry.Name()), ".war") {
			names = append(names, entry.Name())
		}
	}
	return names
}

// Folder 是游戏目录。
func (d *GameData) Folder() string { return d.folder }

// SchemeName 是打开归档时使用的方案名（也是 GameSetup.Game 的来源）。
func (d *GameData) SchemeName() string { return d.schemeName }

// Close 关闭所有实现了 ArchiveCloser 的底层归档，释放 WAR 句柄/mmap；可重复调用。
//
// 调用前应确保不再有 Read/Size/ExecutableCopy 等读取操作在并发进行（session 应在
// teardown 时先停掉预读/脚本线程再 Close）。没有 Close 方法的归档会被跳过；多个
// 归档的关闭错误用 errors.Join 合并返回。
func (d *GameData) Close() error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	archives := d.archives
	d.mu.Unlock()

	var errs []error
	if d.evb != nil {
		if err := d.evb.file.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	for _, archive := range archives {
		if closer, ok := archive.(ArchiveCloser); ok {
			if err := closer.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// FindArchive 返回游戏目录里按折叠名排序后的第一个 .WAR 的完整路径。
// 目录不存在或没有 .WAR 时返回 false。它用于“只知道这是 ShiinaRio 游戏、还没定方案”的场景。
func FindArchive(folder string) (string, bool) {
	if !isDirectory(folder) {
		return "", false
	}
	wars := warFileNames(folder)
	if len(wars) == 0 {
		return "", false
	}
	stableSortFold(wars)
	return combinePath(folder, wars[0]), true
}

// FindArchives 返回 folder 里按文件大小升序排列的 .WAR 完整路径，最多 limit 个
//（limit <= 0 表示不设上限）。排序与 DetectSchemes 一致（小归档先试）；调用方
// 用它做有界的“任意一个可用归档”检查，例如品牌检测只看最小的八个，避免首个按
// 名排序的 .WAR 恰好是个改名文件时误判。
func FindArchives(folder string, limit int) []string {
	paths := warPathsBySize(folder)
	if limit > 0 && len(paths) > limit {
		paths = paths[:limit]
	}
	return paths
}

// EngineIni 返回游戏目录里的“引擎设置 INI”。
//
// 优先级与原生一致：
//  1. 先按 Windows 路径解析 RIO.INI（大小写不敏感）；
//  2. 否则扫描目录里的 .ini，首个非空、非 ';' 注释行必须是引擎标题：
//     "[椎名里緒 ..."（日文版）或 "[rio shiina"（如 CC Hospital 的 CCH.ini，
//     只比较前 11 字节并仅折叠 ASCII，以保持原版判定）；
//  3. 若同名的 .exe 存在（词干折叠后相同），该 .ini 排在同名 exe 的其它 INI 之前；
//     其余按折叠名排序。这样“游戏名.ini”优先于无关配置。
func EngineIni(folder string) (string, bool) {
	if rio, ok := ResolvePath(folder, "RIO.INI"); ok {
		return rio, true
	}
	if !isDirectory(folder) {
		return "", false
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return "", false
	}
	var exes []string
	var inis []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		switch {
		case EqualFold(dataExtension(name), ".exe"):
			exes = append(exes, FoldCase(dataStem(name)))
		case EqualFold(dataExtension(name), ".ini"):
			if isEngineIni(combinePath(folder, name)) {
				inis = append(inis, name)
			}
		}
	}
	if len(inis) == 0 {
		return "", false
	}
	stableSortFold(inis)
	// 第二轮稳定排序把“与 exe 同词干”的 INI 提前；稳定排序保留第一轮的折叠序。
	sort.SliceStable(inis, func(i, j int) bool {
		return iniRank(inis[i], exes) < iniRank(inis[j], exes)
	})
	return combinePath(folder, inis[0]), true
}

func iniRank(name string, exes []string) int {
	stem := FoldCase(dataStem(name))
	for _, exe := range exes {
		if stem == exe {
			return 0
		}
	}
	return 1
}

// isEngineIni 判断一个文件的首个有效行是否是引擎标题。
//
// 原生 IsEngineIni 的细节：
//   - 文件按 CP932 解码（配置文件通常是 Shift-JIS/CP932）；
//   - 跳过空行与以 ';' 开头的行；
//   - 只看第一行有效内容，不做第二节判断；
//   - 日文标题匹配 "[椎名里緒" 前缀；英文标题把前 11 字节逐字节 tolower 后
//     与 "[rio shiina" 完全相等（只影响 ASCII，不改变 UTF-8 多字节序列）。
func isEngineIni(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	text := decodeCP932(raw)
	for start := 0; start < len(text); {
		end := strings.IndexByte(text[start:], '\n')
		if end < 0 {
			end = len(text)
		} else {
			end += start
		}
		line := trimWhitespace(text[start:end])
		if line != "" && line[0] != ';' {
			first11 := line
			if len(first11) > 11 {
				first11 = first11[:11]
			}
			first11 = lowerASCII(first11)
			return strings.HasPrefix(line, "[椎名里緒") || first11 == "[rio shiina"
		}
		if end >= len(text) {
			break
		}
		start = end + 1
	}
	return false
}

func lowerASCII(text string) string {
	out := []byte(text)
	for i, c := range out {
		if c >= 'A' && c <= 'Z' {
			out[i] = c + ('a' - 'A')
		}
	}
	return string(out)
}

// Mount 模拟脚本的 00DD（挂载）/ 00DF（卸载）：按归档文件名（大小写不敏感）找到归档。
//
// 返回值表示该归档是否“共享词干”（即同名词干出现在多个归档），调用方据此判断
// 之前缓存的脚本文件是否可能来自别的归档。状态没有变化时返回 false。
func (d *GameData) Mount(archive string, mounted bool) bool {
	name := dataFileName(trimWhitespace(archive))
	index := -1
	for i, a := range d.archives {
		if EqualFold(dataFileName(a.FileName()), name) {
			index = i
			break
		}
	}
	if index < 0 {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	at := -1
	for i, mountedIndex := range d.mounted {
		if mountedIndex == index {
			at = i
			break
		}
	}
	if (at >= 0) == mounted {
		return false
	}
	if mounted {
		d.mounted = append(d.mounted, index)
	} else {
		d.mounted = append(d.mounted[:at], d.mounted[at+1:]...)
	}
	return d.shared[index]
}

// Read 按脚本写给引擎的路径读取归档内容。
//
// extensions 是“扩展名兜底”：脚本可能写 bgm16.ogg，而归档里是 BGM16.OGV。
// 查找顺序（精确复刻 GameData::Find）：
//  1. 只按词干命中；若该词干只有一个条目，直接返回它；
//  2. 若脚本路径带扩展名，先在同词干里找扩展名完全一致的；
//  3. 再找 extensions 中任一扩展名一致的；
//  4. 最后任取同词干条目。
// 每一步内部都优先挂载中的归档（挂载顺序越早越优先）。
func (d *GameData) Read(path string, extensions ...string) ([]byte, error) {
	found, ok := d.find(path, extensions)
	if !ok {
		return nil, ErrNotFound
	}
	data, err := found.entryArchive(d).ReadEntry(found.entry)
	if err != nil {
		return nil, fmt.Errorf("shiinario: read %q (%s): %w", path, found.entry.Name(), err)
	}
	return data, nil
}

// Size 返回 Read 会命中的条目的解压后大小（来自索引，不实际解压）。
func (d *GameData) Size(path string, extensions ...string) (int64, bool) {
	found, ok := d.find(path, extensions)
	if !ok {
		return 0, false
	}
	return found.entry.UnpackedSize(), true
}

// SizeInArchive 在指定归档（按文件名，大小写不敏感）里找词干相同的条目并返回大小。
// ext 为空时只要有词干就命中；否则还要求扩展名一致。用于 00DD 之后的归档内查询。
func (d *GameData) SizeInArchive(archive, path string) (int64, bool) {
	if trimWhitespace(path) == "" {
		return 0, false
	}
	found := d.byStem[FoldCase(dataStem(path))]
	if len(found) == 0 {
		return 0, false
	}
	ext := dataExtension(trimWhitespace(path))
	archiveName := trimWhitespace(archive)
	for _, c := range found {
		if !EqualFold(dataFileName(d.archives[c.archive].FileName()), archiveName) {
			continue
		}
		if ext == "" || EqualFold(dataExtension(c.entry.Name()), ext) {
			return c.entry.UnpackedSize(), true
		}
	}
	return 0, false
}

// Names 返回所有归档里扩展名等于 extension 的文件名，按首次遇到顺序，并集去重。
// 去重键是完整文件名的折叠值（与原生 Names 相同），不是词干。
func (d *GameData) Names(extension string) []string {
	var names []string
	seen := make(map[string]bool)
	for _, stem := range d.stems {
		for _, c := range d.byStem[stem] {
			name := c.entry.Name()
			if !EqualFold(dataExtension(name), extension) {
				continue
			}
			key := FoldCase(name)
			if seen[key] {
				continue
			}
			seen[key] = true
			names = append(names, name)
		}
	}
	return names
}

// ExecutableCopy 找游戏藏在归档里的 exe 副本（改过名的启动器）。
//
// 候选过滤与排序（忠实于原生实现）：
//   - 解压大小必须在 64 KiB..16 MiB；
//   - 若调用方给出 exeSize（游戏目录里真实 exe 的大小），候选还须在它的 0.5x..2x 内，
//     并按 |候选大小 - exeSize| 升序；
//   - 否则按所在归档的条目数升序（更小的归档更快试）；
//   - 最多试 64 个；开头必须是 "MZ"，0x3C 处的 PE 偏移合法且指向 "PE\0\0"。
//
// 结果只搜索一次并缓存。返回值可能是缓存切片，调用方不要修改。
func (d *GameData) ExecutableCopy(exeSize *int64) ([]byte, bool) {
	d.mu.Lock()
	if d.exeSearched {
		copy := d.exeCopy
		found := d.exeFound
		d.mu.Unlock()
		return copy, found
	}
	d.exeSearched = true
	candidates := make([]candidate, 0, 64)
	for _, stem := range d.stems {
		for _, c := range d.byStem[stem] {
			size := c.entry.UnpackedSize()
			if size < 0x10000 || size > 0x1000000 {
				continue
			}
			if exeSize != nil {
				if size < *exeSize/2 || size > *exeSize*2 {
					continue
				}
			}
			candidates = append(candidates, c)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return exeCandidateKey(d, candidates[i], exeSize) < exeCandidateKey(d, candidates[j], exeSize)
	})
	if len(candidates) > 64 {
		candidates = candidates[:64]
	}
	for _, c := range candidates {
		data, err := d.archives[c.archive].ReadEntry(c.entry)
		if err != nil {
			continue
		}
		if len(data) > 0x40 && data[0] == 'M' && data[1] == 'Z' {
			pe := int(littleEndianU32(data[0x3C:]))
			if pe > 0 && pe <= len(data)-4 && string(data[pe:pe+4]) == "PE\x00\x00" {
				d.exeCopy = data
				d.exeFound = true
				d.mu.Unlock()
				return data, true
			}
		}
	}
	d.mu.Unlock()
	return nil, false
}

func exeCandidateKey(d *GameData, c candidate, exeSize *int64) int64 {
	size := c.entry.UnpackedSize()
	if exeSize != nil {
		if size >= *exeSize {
			return size - *exeSize
		}
		return *exeSize - size
	}
	return int64(len(d.archives[c.archive].Entries()))
}

// LooseFile 返回游戏目录里的散装文件（RIO.INI、电影等）。
//
// 普通文件先按“主目录 → 额外目录（extraDirs 顺序）”走 ResolveListed 的大小写不敏感
// 目录列表；RIO.INI 是例外，只查主目录：额外目录是多碟资源，不能覆盖引擎配置。
// 若主目录没有 RIO.INI，则回退到主目录的 EngineIni（可能是旧版游戏里名字不叫
// RIO.INI 的引擎配置）。
func (d *GameData) LooseFile(path string) (string, bool) {
	if EqualFold(path, "RIO.INI") {
		if listed, ok := d.resolveListedFrom(d.folder, path); ok {
			return listed, true
		}
		return EngineIni(d.folder)
	}
	if listed, ok := d.resolveListedFrom(d.folder, path); ok {
		return listed, true
	}
	for _, root := range d.extraRoots {
		if listed, ok := d.resolveListedFrom(root, path); ok {
			return listed, true
		}
	}
	return "", false
}

// resolveListedFrom 是 LooseFile 的目录列表解析：目录只在第一次访问时枚举，之后复用
// 折叠名索引。与 ResolvePath 的差别是它不做逐段精确探测，完全依赖大小写不敏感列表。
func (d *GameData) resolveListedFrom(root, path string) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	current := root
	parts := pathParts(path)
	for i, part := range parts {
		if part == "." || part == ".." || strings.IndexByte(part, ':') >= 0 {
			return "", false
		}
		listing, known := d.listings[current]
		if !known {
			listing = listFolder(current)
			d.listings[current] = listing
		}
		if listing == nil {
			return "", false
		}
		var names map[string]string
		if i == len(parts)-1 {
			names = listing.files
		} else {
			names = listing.folders
		}
		next, ok := names[FoldCase(part)]
		if !ok {
			return "", false
		}
		current = next
	}
	if len(parts) == 0 {
		return "", false
	}
	return current, true
}

type folderListing struct {
	files   map[string]string
	folders map[string]string
}

func listFolder(folder string) *folderListing {
	if !isDirectory(folder) {
		return nil
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil
	}
	listing := &folderListing{files: make(map[string]string), folders: make(map[string]string)}
	for _, entry := range entries {
		key := FoldCase(entry.Name())
		path := combinePath(folder, entry.Name())
		if entry.IsDir() {
			// map emplace 语义：折叠后重名时保留先到的。
			if _, exists := listing.folders[key]; !exists {
				listing.folders[key] = path
			}
		} else {
			if _, exists := listing.files[key]; !exists {
				listing.files[key] = path
			}
		}
	}
	return listing
}

// find 实现 Read/Size 共用的候选选择。
func (d *GameData) find(path string, extensions []string) (candidate, bool) {
	if trimWhitespace(path) == "" {
		return candidate{}, false
	}
	list := d.byStem[FoldCase(dataStem(path))]
	if len(list) == 0 {
		return candidate{}, false
	}
	if len(list) == 1 {
		return list[0], true
	}
	ext := dataExtension(trimWhitespace(path))
	if c, ok := d.pick(list, func(c candidate) bool {
		return EqualFold(dataExtension(c.entry.Name()), ext)
	}); ok {
		return c, true
	}
	if len(extensions) > 0 {
		if c, ok := d.pick(list, func(c candidate) bool {
			for _, e := range extensions {
				if EqualFold(dataExtension(c.entry.Name()), e) {
					return true
				}
			}
			return false
		}); ok {
			return c, true
		}
	}
	return d.pick(list, func(candidate) bool { return true })
}

// pick 在候选里按挂载顺序选最优：挂载中的归档按挂载顺序（越早越优先），
// 未挂载的排在所有挂载归档之后。同一优先级保留列表中先出现的（严格小于才替换）。
func (d *GameData) pick(list []candidate, match func(candidate) bool) (candidate, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	best := candidate{}
	bestOrder := int(^uint(0) >> 1) // max int
	found := false
	for _, c := range list {
		if !match(c) {
			continue
		}
		order := maxInt
		for at, mountedIndex := range d.mounted {
			if mountedIndex == c.archive {
				order = at
				break
			}
		}
		if order == maxInt {
			order = maxInt - 1
		}
		if !found || order < bestOrder {
			best = c
			bestOrder = order
			found = true
		}
	}
	return best, found
}

// entryArchive 只是为了让 Read 的调用链读起来清晰；不涉及加锁。
func (c candidate) entryArchive(d *GameData) Archive { return d.archives[c.archive] }

const maxInt = int(^uint(0) >> 1)
