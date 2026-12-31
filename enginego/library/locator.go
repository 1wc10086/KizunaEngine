package library

import (
	"io"
	"iter"
	"os"
	"path/filepath"
	"sort"
	"strings"

	kaguyaformat "kizuna/enginego/brand/kaguya/format"
	minoriProbe "kizuna/enginego/brand/minori/probe"
	softpalformat "kizuna/enginego/brand/softpal/format"
	uk2game "kizuna/enginego/brand/uk2/game"
	"kizuna/enginego/core"
	"kizuna/enginego/core/strutil"
)

// MaxDepth 6：光盘镜像解包后是 <mount>/iso/program files/BISHOP/TB，
// 数据文件在第 5 层；旧的 4 层会让整个《特別病棟》扫描不到。
const MaxDepth = 6

const defaultConfiguration = "bsxx.cfg"

var scriptCandidates = []string{"bsxx.dat", "bsx.dat", "bss.dat"}

var archiveSuffixes = []string{".bsa", ".snn"}

// dataAnchors 是逐字 FileExists 匹配的表；data.xp3 的后缀/大小写变体由
// isKrkrDirectory 统一处理，所以只把字面量放进 primaryAnchors（EqualFold 匹配）。
var dataAnchors = []string{"cg.dat", "bsxx.dat", "bsx.dat", "bss.dat", "SCNFILE.PFT", "scnfile.pft", "MAINCON.SCS", "maincon.scs", "SCENE.PFT", "scene.pft", "scene00.bdt", "emecfg.ecf", "X0WIN.DAT", "X0WIN.LST", "x0win.dat", "x0win.lst", "srp.pac", "SRP.PAC"}

var primaryAnchors = []string{"SCENE.PFT", "SCNFILE.PFT", "MAINCON.SCS", "cg.dat", "bsxx.dat", "bsx.dat", "bss.dat", "scene00.bdt", "emecfg.ecf", "X0WIN.DAT", "x0win.dat", "data.xp3", "srp.pac", "SRP.PAC"}

var configurationPatterns = []string{"*.cfg", "*.cfg.txt"}

// DetectDataDirectory 是数据目录判定的规范入口：包含 data.xp3（大小写不敏感）
// 或任意 *.xp3、startup.tjs、start.tjs、first.ks、scenario/*.ks 的目录都算数据根。
//
// FindDataDirectory 是同一规则在 capi/brand 里的既有名字，保留以免改动调用点。
func DetectDataDirectory(root string) (string, bool) {
	if directory, ok := minoriProbe.DataDir(root); ok {
		return directory, true
	}
	if directory, ok := softpalformat.FindGameRoot(root); ok {
		return directory, true
	}
	fallback := ""
	hasFallback := false
	for directory := range descend(root) {
		if kaguyaformat.LooksLikeGame(directory) {
			return directory, true
		}
		if _, ok := uk2game.ConfigPath(directory); ok {
			return directory, true
		}
		if onscripterScript(directory) != "" {
			return directory, true
		}
		if dxlibGameDir(directory) || hasPrimaryAnchor(directory) {
			return preferKiriKiriDataArchive(directory), true
		}
		if !hasFallback && isFallbackDataDirectory(directory) {
			fallback = directory
			hasFallback = true
		}
	}
	if hasFallback {
		return preferKiriKiriDataArchive(fallback), true
	}
	return "", false
}

func FindDataDirectory(root string) (string, bool) {
	return DetectDataDirectory(root)
}

// preferKiriKiriDataArchive 在 KiriKiri 候选目录内优先挑真正持有 data.xp3 的
// 那一层：父目录里散落的 patch.xp3/voice.xp3 只是补丁，把父目录当数据根会
// 让引擎在错误的位置查找 Config.tjs 与剧本。非 KiriKiri 目录原样返回，
// 避免 .xp3 抢走其它引擎已命中的锚点。
func preferKiriKiriDataArchive(directory string) string {
	// matchKind 不会再调回 FindDataDirectory，这里不存在递归。
	if matchKind(directory) != KindKrkr || hasKiriKiriDataArchive(directory) {
		return directory
	}
	for candidate := range descend(directory) {
		if hasKiriKiriDataArchive(candidate) {
			return candidate
		}
	}
	return directory
}

func FindCompanionDataDirectories(directory string, primary string) []string {
	primaryStems := pftStems(primary)
	result := []string{}
	for candidate := range descend(directory) {
		if candidate == primary {
			continue
		}
		if hasNewArchivePair(candidate, primaryStems) {
			result = append(result, candidate)
		}
	}
	sort.Strings(result)
	return result
}

func FindScript(root string) string {
	for directory := range descend(root) {
		for _, candidate := range scriptCandidates {
			if name, ok := topName(directory, candidate); ok {
				return filepath.Join(directory, name)
			}
		}
	}
	return filepath.Join(root, scriptCandidates[0])
}

func FindConfiguration(root string) string {
	for directory := range descend(root) {
		for _, pattern := range configurationPatterns {
			if match, ok := matchPattern(directory, pattern); ok {
				return match
			}
		}
	}
	return filepath.Join(root, defaultConfiguration)
}

func FindFile(root string, name string) (string, bool) {
	for directory := range descend(root) {
		if actual, ok := topName(directory, name); ok {
			return filepath.Join(directory, actual), true
		}
	}
	return "", false
}

func FindCover(root string) string {
	for directory := range descend(root) {
		if cover := coverInDirectory(directory); cover != "" {
			return cover
		}
	}
	return ""
}

func coverInDirectory(directory string) string {
	for _, candidate := range [...]string{"cover.png", "cover.jpg", "thumb.png", "thumb.jpg", "startup.bmp", "package.png", "menu.kg"} {
		if name, ok := topName(directory, candidate); ok {
			return filepath.Join(directory, name)
		}
	}
	return ""
}

func isDataDirectory(directory string) bool {
	if _, ok := avg32Layout(directory); ok {
		return true
	}
	return realLiveGameDir(directory) || isSiglusDataDirectory(directory) || isFallbackDataDirectory(directory)
}

func isFallbackDataDirectory(directory string) bool {
	if _, ok := minoriProbe.DataDir(directory); ok {
		return true
	}
	if dxlibGameDir(directory) {
		return true
	}
	if marbleGameDir(directory) {
		return true
	}
	for _, anchor := range dataAnchors {
		if core.FileExists(filepath.Join(directory, anchor)) {
			return true
		}
	}
	if isYurisDataDirectory(directory) {
		return true
	}
	// Over-Dose 没有散装脚本锚点；用 script.arc + system.arc 成对判断，
	// 比把通用 .arc 后缀塞进 archiveSuffixes 更不容易误伤别的引擎。
	if isOverdoseDirectory(directory) {
		return true
	}
	if isKrkrDirectory(directory) {
		return true
	}
	names, err := topNames(directory)
	if err != nil {
		return false
	}
	for _, name := range names {
		if strutil.HasAnySuffixFold(name, archiveSuffixes) {
			return true
		}
	}
	return hasLegacyArchivePair(directory)
}

func hasPrimaryAnchor(directory string) bool {
	if fvpScriptFile(directory) != "" {
		return true
	}
	if dxlibGameDir(directory) || marbleGameDir(directory) {
		return true
	}
	if isSiglusDataDirectory(directory) {
		return true
	}
	// RealLive 与 AVG32 共用 Gameexe.ini/SEEN.TXT；RealLive 的探针只认
	// 0x1d0 场景头，放在 AVG32 的 PACL/TPC32 判定之前不会互相误伤。
	if realLiveGameDir(directory) {
		return true
	}
	if _, ok := avg32Layout(directory); ok {
		return true
	}
	// YU-RIS 的锚点是 ysc.ybn 或带 YPF\0 魔数的封包；先判，避免 pac/*.ypf
	// 的通用后缀被别的规则先接走。命中时返回**工程根**（封包在 pac/ 下）。
	if isYurisDataDirectory(directory) {
		return true
	}
	// Over-Dose 必须在 primary 阶段就命中，否则父目录里其它归档的探测顺序
	// 可能先把数据目录判成 fallback。
	if isOverdoseDirectory(directory) {
		return true
	}
	names, err := topNames(directory)
	if err != nil {
		return false
	}
	for _, name := range names {
		if strutil.HasAnySuffixFold(name, archiveSuffixes) {
			return true
		}
		if hasKrkrScriptName(name) {
			return true
		}
		for _, anchor := range primaryAnchors {
			if strings.EqualFold(name, anchor) {
				return true
			}
		}
	}
	// 裸的 patch.xp3/voice.xp3 只算 fallback（isDataDirectory），否则父目录里
	// 一个零散的 xp3 会排到真正的 Bishop 子目录前面。
	return hasScenarioScript(directory)
}

// hasKiriKiriDataArchive 只认 data.xp3：它是 KiriKiri 最后挂载的归档。
// patch.xp3 / voice.xp3 这类补丁归档证明不了“这里有一部游戏”。
// isYurisDataDirectory 判定 YU-RIS 的数据根。
//
// 两种发行形态：
//   - 封包版：根目录或 pac/ 下有以 "YPF\0" 开头的 .ypf（官方发行都把包放
//     pac/，但开发/移植工程也可能直接铺在根下）；
//   - 散盘版：ysbin/ysc.ybn 直接可见（或 data/ysbin/ysc.ybn 的开发布局）。
//
// 只读每个候选文件的 4 字节魔数，不解析索引：游戏库里可能有 3GB 的图像包，
// 扫描阶段不能为了识别去解包。ysc.ybn 是 YU-RIS 的权威锚点，单看 .ypf
// 后缀会把别家的同名容器误判，所以封包分支必须验魔数。
func isYurisDataDirectory(directory string) bool {
	if hasYscYBNAt(directory) {
		return true
	}
	for _, dir := range []string{directory, childDir(directory, "pac")} {
		if dir != "" && hasYpfMagicIn(dir) {
			return true
		}
	}
	return false
}

// hasYscYBNAt 检查 <dir>/ysbin/ysc.ybn 与开发布局 <dir>/data/ysbin/ysc.ybn。
// 目录名大小写不敏感（解包工具常把 YSBIN 写成大写）。
func hasYscYBNAt(directory string) bool {
	data := childDir(directory, "data")
	bases := []string{childDir(directory, "ysbin"), childDir(data, "ysbin")}
	for _, base := range bases {
		if base == "" {
			continue
		}
		if hasFile(base, "ysc.ybn") {
			return true
		}
	}
	return false
}

// hasYpfMagicIn 报告目录里是否有以 "YPF\0" 开头的 .ypf（扫描内缓存结论：
// 同一目录在一轮扫描里被 primary/fallback/matchKind 反复问到，魔数开文件
// 只该发生一次）。
func hasYpfMagicIn(directory string) bool {
	return ypfMagicDir(directory)
}

func hasYpfMagicUncached(directory string) bool {
	names, err := topNames(directory)
	if err != nil {
		return false
	}
	for _, name := range names {
		if !core.HasFoldSuffix(name, ".ypf") {
			continue
		}
		head := make([]byte, 4)
		f, err := os.Open(filepath.Join(directory, name))
		if err != nil {
			continue
		}
		_, err = io.ReadFull(f, head)
		_ = f.Close()
		if err != nil {
			continue
		}
		if head[0] == 'Y' && head[1] == 'P' && head[2] == 'F' && head[3] == 0 {
			return true
		}
	}
	return false
}

func hasKiriKiriDataArchive(directory string) bool {
	return hasFile(directory, "data.xp3")
}

// isKrkrDirectory 识别 KiriKiri 的数据目录：任意 *.xp3，或 startup.tjs / start.tjs /
// first.ks / scenario/*.ks 这类散装脚本。规则与 enginekr 的 krkr::detect 对齐，
// 避免库扫描显示的 brand 与真正打开时的识别结果不同。
func isKrkrDirectory(directory string) bool {
	if hasXP3(directory) {
		return true
	}
	return hasKrkrScriptAnchor(directory)
}

func hasXP3(directory string) bool {
	names, err := topNames(directory)
	if err != nil {
		return false
	}
	for _, name := range names {
		if core.HasFoldSuffix(name, ".xp3") {
			return true
		}
	}
	return false
}

// hasKrkrScriptAnchor 只认散装脚本锚点（startup.tjs / start.tjs / first.ks / scenario/*.ks），
// 不含 xp3：primary 阶段的锚点必须能证明“这里有一部游戏”，而孤立的补丁
// 归档证明不了。
func hasKrkrScriptAnchor(directory string) bool {
	names, err := topNames(directory)
	if err != nil {
		return false
	}
	for _, name := range names {
		if hasKrkrScriptName(name) {
			return true
		}
	}
	return hasScenarioScript(directory)
}

func hasKrkrScriptName(name string) bool {
	// TVP opens unpacked projects through startup.tjs. Accept this same anchor
	// in the library so the native engine can receive a valid project root.
	return strings.EqualFold(name, "startup.tjs") ||
		strings.EqualFold(name, "start.tjs") ||
		strings.EqualFold(name, "first.ks")
}

// hasScenarioScript 检查 scenario/ 子目录里是否有 .ks。目录名按大小写不敏感
// 匹配：解包出来的移植版常见 "Scenario" 这一层大小写差异。
func hasScenarioScript(directory string) bool {
	scenario := childDir(directory, "scenario")
	if scenario == "" {
		return false
	}
	names, err := topNames(scenario)
	if err != nil {
		return false
	}
	for _, name := range names {
		if core.HasFoldSuffix(name, ".ks") {
			return true
		}
	}
	return false
}

func pftStems(directory string) map[string]struct{} {
	stems := map[string]struct{}{}
	names, err := topNames(directory)
	if err != nil {
		return stems
	}
	for _, name := range names {
		if core.HasFoldSuffix(name, ".pft") {
			stems[strings.ToLower(trimExt(name))] = struct{}{}
		}
	}
	return stems
}

func hasNewArchivePair(directory string, primaryStems map[string]struct{}) bool {
	names, err := topNames(directory)
	if err != nil {
		return false
	}
	var dskStems map[string]struct{}
	var pft []string
	for _, name := range names {
		switch core.LowerExt(name) {
		case ".dsk":
			if dskStems == nil {
				dskStems = map[string]struct{}{}
			}
			dskStems[strings.ToLower(trimExt(name))] = struct{}{}
		case ".pft":
			pft = append(pft, strings.ToLower(trimExt(name)))
		}
	}
	if dskStems == nil {
		return false
	}
	for _, stem := range pft {
		if _, ok := dskStems[stem]; !ok {
			continue
		}
		if _, primary := primaryStems[stem]; !primary {
			return true
		}
	}
	return false
}

func hasLegacyArchivePair(directory string) bool {
	names, err := topNames(directory)
	if err != nil {
		return false
	}
	var pftStems map[string]struct{}
	var dskStems []string
	for _, name := range names {
		if core.HasFoldSuffix(name, ".dsk") {
			dskStems = append(dskStems, strings.ToLower(trimExt(name)))
		} else if core.HasFoldSuffix(name, ".pft") {
			if pftStems == nil {
				pftStems = map[string]struct{}{}
			}
			pftStems[strings.ToLower(trimExt(name))] = struct{}{}
		}
	}
	if pftStems == nil {
		return false
	}
	for _, stem := range dskStems {
		if _, ok := pftStems[stem]; ok {
			return true
		}
	}
	return false
}

func matchPattern(directory string, pattern string) (string, bool) {
	matches, err := filepath.Glob(filepath.Join(directory, pattern))
	if err != nil {
		return "", false
	}
	files := make([]string, 0, len(matches))
	for _, match := range matches {
		if core.FileExists(match) {
			files = append(files, match)
		}
	}
	if len(files) == 0 {
		return "", false
	}
	sort.SliceStable(files, func(i, j int) bool {
		return strings.ToLower(files[i]) < strings.ToLower(files[j])
	})
	return files[0], true
}

// isOverdoseDirectory 用“script.arc + system.arc 同目录”判断 Over-Dose。
// 单看 .arc 后缀会把别的引擎的通用归档误伤；这两件同时存在才是数据目录。
func isOverdoseDirectory(directory string) bool {
	// 走清单缓存的折叠匹配（与 matchKind 的 hasFile 口径一致），不用两次 Stat。
	return hasFile(directory, "script.arc") && hasFile(directory, "system.arc")
}

// Yield each directory before reading its children. Anchor and cover lookups
// can stop at the first match without listing every asset folder.
func descend(root string) iter.Seq[string] {
	return descendExcept(root, "")
}

// descendPruneDirs 是遍历时永不进入的目录名（只影响"子目录是否继续向下"，
// 父目录本身照常 yield）。存档/缓存/影片/手册目录下没有数据根锚点，而一棵
// 误指到共享存储根的扫描树里它们恰恰最大；剪掉后整条 descend 链只需在
// 真实游戏目录上花时间。名字按大小写折叠比较。
var descendPruneDirs = map[string]bool{
	"save": true, "saves": true, "cache": true, ".git": true,
	"__pycache__": true, "movie": true, "movies": true,
	"thumb": true, "thumbs": true, "manual": true,
}

// maxDescendDirs 单次遍历访问的目录上限：深度 6 的无界 BFS 在指向共享存储
// 大根时会枚举数万目录；上限让一次识别最坏情况有界，正常游戏目录远在
// 千级以内不受影响。
const maxDescendDirs = 8192

func descendExcept(root, excluded string) iter.Seq[string] {
	return func(yield func(string) bool) {
		if !core.DirExists(root) {
			return
		}
		type node struct {
			path  string
			depth int
		}
		queue := []node{{root, 0}}
		visited := 0
		for len(queue) != 0 {
			cur := queue[0]
			queue[0] = node{}
			queue = queue[1:]
			if cur.path == excluded {
				continue
			}
			visited++
			if visited > maxDescendDirs {
				return
			}
			if !yield(cur.path) {
				return
			}
			if cur.depth >= MaxDepth {
				continue
			}
			// 子目录经扫描清单缓存取（同一目录被多条链走时只 ReadDir 一次）。
			l, err := listing(cur.path)
			if err != nil {
				continue
			}
			for _, name := range l.dirs {
				if descendPruneDirs[strings.ToLower(name)] {
					continue
				}
				queue = append(queue, node{filepath.Join(cur.path, name), cur.depth + 1})
			}
		}
	}
}

func isSiglusDataDirectory(directory string) bool {
	return siglusGameDir(directory)
}
