package library

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	avg32resource "kizuna/enginego/brand/avg32/resource"
	cmvsformat "kizuna/enginego/brand/cmvs/format"
	dxlibresource "kizuna/enginego/brand/dxlib/resource"
	kaguyaformat "kizuna/enginego/brand/kaguya/format"
	marbleresource "kizuna/enginego/brand/marble/resource"
	minoriProbe "kizuna/enginego/brand/minori/probe"
	onslayout "kizuna/enginego/brand/onscripter/layout"
	realliveformat "kizuna/enginego/brand/reallive/format"
	siglusresource "kizuna/enginego/brand/siglus/resource"
	softpalformat "kizuna/enginego/brand/softpal/format"
	systemnnnlayout "kizuna/enginego/brand/systemnnn/layout"
	uk2game "kizuna/enginego/brand/uk2/game"
	xsysald "kizuna/enginego/brand/xsystem35/ald"
	"kizuna/enginego/core"
	"kizuna/enginego/disc"
)

const minimumWeight = 1024 * 1024

// shiinaRioEngineIniPrefix 是 CP932 编码的 "[椎名里緒"，OpenShiina 的 EngineIni
// 用它识别老版本 ShiinaRio 的配置文件（RIO.INI 之外，按 exe 名命名的 .INI）。
var shiinaRioEngineIniPrefix = []byte{0x5b, 0x92, 0xc5, 0x96, 0xbc, 0x97, 0xa2, 0x8f, 0x8f}

type EngineKind int

const (
	KindModern EngineKind = iota
	KindLegacy
	KindGothic
	KindTj2
	KindBdt
	KindEmon
	KindOverdose
	KindBlackPackage
	KindTmrHiro
	KindKrkr
	// KindYuris 是 YU-RIS 引擎。它和 KiriKiri 一样，剧本在封包里
	// （ysbin/ysc.ybn），散盘目录里通常只剩启动器与 pac/*.ypf。
	KindYuris
	KindMarble
	KindDxLib
	// KindSiglus 是 SiglusEngine（VisualArt's）。剧本在 Scene.pck 里，
	// 配置是 Gameexe.dat；两者的组合是排他锚点。
	KindSiglus
	// KindShiinaRio 是 ShiinaRio（椎名里緒）引擎。和 KiriKiri/YU-RIS 一样，
	// 资源与剧本都在 .WAR 封包里，散盘里往往只剩 RIO.INI 与几个 .SCN。
	KindShiinaRio
	// KindAvg32 是 VisualArt's 的 AVG32(Kanon/AIR/ONE 世代的旧引擎)。
	// GAMEEXE.INI 是它的排他锚点,剧本是 SEEN.TXT(散放或封在 PACL 里),
	// 与 SiglusEngine 的 Scene.pck + Gameexe.dat 是两套完全不同的格式。
	KindAvg32
	// KindUk2 是 AyPio 的 UK2(SOSAR SYSTEM)。UK2.CFG 是排他锚点,
	// 剧本是 MES(DLB 封包里或散放),数据段来自作品自带的 UK2.EXE。
	KindUk2
	// KindRealLive 是 VisualArt's 的 RealLive(CLANNAD/Little Busters 世代)。
	// 与 AVG32 一样读 Gameexe.ini + SEEN.TXT,但 SEEN.TXT 是 10000 项剧本表,
	// 每项的场景头以 0x1d0(或 AVG2000 的 0x1cc)开头,而不是 PACL/TPC32。
	KindRealLive
	// KindFVP 是 F&C 的 FVP 引擎(rfvp 复刻的原引擎)。剧本是 *.hcb/*.bch
	// 字节码(补丁脚本 .bch 优先),资源在同级 *.bin 封包里(包名即其首层
	// 目录名),另有散放文件与根目录 config.toml 选脚本/编码。.hcb 是其它
	// 引擎不用的后缀,单独出现即足够排他,故放在通用后缀判定之前。
	KindFVP
	// KindCMVS 是 Purple SOFTWARE 的 CMVS/CVNS 引擎（Amatsutsumi/Akiiro Renka 等）。
	// 锚点是 data/pack/ 下的 start.ps3|ps2|pss 或 script.cpz，剧本在 .cpz 档案内，
	// 散盘上经常只剩封包，所以识别走 format.FindGameDir 而不看散脚本后缀。
	KindCMVS
	KindCVNS
	// KindSoftpal is SoftPAL (Sena/恋×シンアイ彼女 family): a data.pac
	// archive plus SYSTEM.INI holds the Sv20 script and all tables. The
	// script is never loose, so detection anchors on the archive pair.
	KindSoftpal
	// KindSystemNNN 是 SystemNNN（tinyan）引擎。spt/sys.spt 是控制脚本，
	// 图像在 dwq/*.gtb + *.gpk，配置在 init/*.xtx。这个锚点只属于该引擎，
	// 因此可以最早判定，不会被盘上顺带的 .bdt/.xp3 改判。
	KindSystemNNN
	// KindXSystem35 是 Alice Soft 的 System3.x/4.x（xsystem35 复刻的原引擎）。
	// xsystem35.gr / *S[A-Z].ALD 是它独有的锚点。
	KindXSystem35
	// KindMinori 是 Minori 的 PAZ 引擎（eden*、夏空のペルセウス、すぴぱら等）。
	// 根目录的 scr.paz 加上至少两个核心 PAZ（bg/sys/voice…）是排他锚点；
	// 剧本与素材都在封包里，散盘上通常看不到脚本文件。
	KindMinori
	KindONScripter
	KindKaguya
)

func (k EngineKind) BrandID() string {
	switch k {
	case KindLegacy:
		return "bishop-legacy"
	case KindGothic:
		return "bishop-gothic"
	case KindTj2:
		return "bishop-tj2"
	case KindBdt:
		return "bishop-bdt"
	case KindEmon:
		return "emon"
	case KindOverdose:
		return "overdose"
	case KindBlackPackage:
		return "blackpackage"
	case KindTmrHiro:
		return "tmrhiro"
	case KindKrkr:
		return "krkr"
	case KindYuris:
		return "yuris"
	case KindMarble:
		return "marble"
	case KindDxLib:
		return "dxlib"
	case KindShiinaRio:
		return "shiinario"
	case KindSiglus:
		return "siglus"
	case KindAvg32:
		return "avg32"
	case KindUk2:
		return "uk2"
	case KindRealLive:
		return "reallive"
	case KindFVP:
		return "fvp"
	case KindCMVS:
		return "cmvs"
	case KindCVNS:
		return "cvns"
	case KindSoftpal:
		return "softpal"
	case KindSystemNNN:
		return "systemnnn"
	case KindXSystem35:
		return "xsystem35"
	case KindMinori:
		return "minori"
	case KindONScripter:
		return "onscripter"
	case KindKaguya:
		return "kaguya"
	default:
		return "bishop"
	}
}

func (k EngineKind) BrandName() string {
	switch k {
	case KindLegacy:
		return "Bishop Legacy"
	case KindGothic:
		return "Bishop Gothic"
	case KindTj2:
		return "Bishop Tj2"
	case KindBdt:
		return "Bishop Bdt"
	case KindEmon:
		return "EmonEngine"
	case KindOverdose:
		return "Over-Dose Moon"
	case KindBlackPackage:
		return "BLACKPACKAGE (FFA SYSTEM)"
	case KindTmrHiro:
		return "TMR-Hiro ADV System"
	case KindKrkr:
		return "KiriKiri"
	case KindYuris:
		return "YU-RIS"
	case KindMarble:
		return "Marble Engine"
	case KindDxLib:
		return "DxLib / Lune ADV"
	case KindShiinaRio:
		return "ShiinaRio"
	case KindSiglus:
		return "SiglusEngine"
	case KindAvg32:
		return "AVG32"
	case KindUk2:
		return "UK2"
	case KindRealLive:
		return "RealLive"
	case KindFVP:
		return "FVP"
	case KindCMVS:
		return "CMVS"
	case KindCVNS:
		return "CVNS"
	case KindSoftpal:
		return "SoftPAL"
	case KindSystemNNN:
		return "SystemNNN"
	case KindXSystem35:
		return "System35"
	case KindMinori:
		return "Minori"
	case KindONScripter:
		return "ONScripter"
	case KindKaguya:
		return "Kaguya"
	default:
		return "Bishop"
	}
}

type GameEntry struct {
	BrandID       string
	BrandName     string
	Name          string
	Directory     string
	DataDirectory string
	CoverPath     string
	ExtraDirs     []string
	ScriptPath    string
	HasScript     bool
	Weight        int64
	Kind          EngineKind
}

// scanWorkers 是 Scan 的并行识别上限：四路并发在 Android FUSE 上能把
// 串行 Stat/ReadDir 的等待叠起来用，超过四路后收益递减且会和系统调度抢核。
const scanWorkers = 4

func Scan(root string) []GameEntry {
	if root == "" || !core.DirExists(root) {
		return nil
	}
	children, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	// 整轮扫描共用一份目录清单缓存（见 scan_cache.go）：begin 清一次，全部
	// 并行子任务共享，end 后保留到下一次 begin 再清。
	beginScanScope()
	defer endScanScope()

	if kaguyaformat.LooksLikeGame(root) {
		return []GameEntry{describeKaguya(root, root)}
	}

	// A selected ONScripter game may have its script beside the launcher or
	// under SETUP. Keep the selected game's name in either case.
	if entry, ok := describeONScripterInstallation(root); ok {
		return []GameEntry{entry}
	}

	// A selected FVP data root owns its asset and backup subdirectories.
	if fvpScriptFile(root) != "" {
		if entry, ok := describeDirectory(root); ok {
			return []GameEntry{entry}
		}
	}

	// 直接选择 AVG32 游戏目录时，DAT、PDT、BGM 都是该游戏的资源目录。
	// 从顶层配置确认后可以跳过把每个资源目录当作独立游戏的扫描。
	names := make([]string, 0, len(children))
	for _, child := range children {
		if !child.IsDir() {
			names = append(names, child.Name())
		}
	}
	if layout, ok := avg32resource.ProbeLayout(root, names); ok && !isSiglusDataDirectory(root) {
		return []GameEntry{describeAvg32(root, layout)}
	}

	// 并行识别每个顶层子项：工作在 FUSE 延迟上等待串行执行是扫描慢的主因，
	// 而每个子项的 Describe 互不干扰（缓存以目录为键、读写都加锁）。
	// 结果按 children 原始下标收集（describeDisc 的重复探测在 describeChild
	// 内收敛为一次），最后仍按名字排序，输出与串行版完全一致。
	results := make([]*GameEntry, len(children))
	workers := min(scanWorkers, len(children))
	if workers > 1 {
		jobs := make(chan int, len(children))
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					if entry, ok := describeScanChild(root, children[i]); ok {
						results[i] = &entry
					}
				}
			}()
		}
		for i := range children {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
	} else {
		for i, child := range children {
			if entry, ok := describeScanChild(root, child); ok {
				results[i] = &entry
			}
		}
	}
	found := make([]GameEntry, 0, len(results))
	for _, entry := range results {
		if entry != nil {
			found = append(found, *entry)
		}
	}
	// 根目录本身可能就是一部游戏（设置里直接选了游戏目录）：只有在上面的
	// 子目录扫描一无所获时才回退，避免把整个游戏库误判成一部作品。
	if len(found) == 0 {
		if entry, ok := Describe(root); ok {
			found = append(found, entry)
		} else if disc.IsContainer(root) {
			if entry, ok := describeDisc(root); ok {
				found = append(found, entry)
			}
		}
	}
	sort.Slice(found, func(i, j int) bool {
		return found[i].Name < found[j].Name
	})
	return found
}

// describeScanChild 识别根下单个顶层子项（Scan 的并行工作单元）。
// 目录只走 Describe 一条路：Describe 失败时内部已做过一次镜像回退，
// 旧实现随后又在 Scan 层重复 IsContainer+describeDisc（整盘解析两遍）。
func describeScanChild(root string, child os.DirEntry) (GameEntry, bool) {
	path := filepath.Join(root, child.Name())
	if child.IsDir() {
		return Describe(path)
	}
	// 用户把游戏根直接指向光盘镜像文件时，镜像本身就是一个“游戏目录”。
	if disc.IsContainer(path) {
		return describeDisc(path)
	}
	return GameEntry{}, false
}

func Describe(directory string) (GameEntry, bool) {
	freshScopeForStandalone()
	if !core.DirExists(directory) {
		if disc.IsContainer(directory) {
			return describeDisc(directory)
		}
		return GameEntry{}, false
	}
	if entry, ok := describeDirectory(directory); ok {
		return entry, true
	}
	if disc.IsContainer(directory) {
		// 目录里同时存在已解包目录与镜像时，优先用已解包内容：用户可以随时
		// 删掉镜像而不影响游戏库。只有没有可用数据目录时才回退到镜像。
		return describeDisc(directory)
	}
	return GameEntry{}, false
}

func describeDirectory(directory string) (GameEntry, bool) {
	name := baseName(directory)
	if name == "" {
		return GameEntry{}, false
	}
	if data, ok := kaguyaformat.FindGameDir(directory); ok {
		return describeKaguya(directory, data), true
	}
	// SystemNNN：spt/sys.spt 是排他锚点，先于所有通用后缀判定。
	// 检测只做深度受限的目录探测，命中即停，不会遍历大型资源目录。
	if data, ok := systemnnnlayout.FindDataRoot(directory); ok {
		return describeSystemNNN(directory, data), true
	}
	// System35：xsystem35.gr / *S[A-Z].ALD 是 Alice Soft 独有的锚点。
	// 和 CMVS 一样，发行版可能只有封包而没有散装脚本，必须在通用脚本搜索之前探测。
	if data, ok := xsysald.FindGameDir(directory); ok {
		return describeXSystem35(directory, data), true
	}
	if script := fvpScriptFile(directory); script != "" {
		return describeFVP(directory, directory, script), true
	}
	// SoftPAL installs keep everything in data.pac under the game root, so
	// the generic script search below would miss them; probe the archive
	// anchor first (one nesting level allowed).
	if data, ok := softpalformat.FindGameRoot(directory); ok {
		return describeSoftpal(directory, data), true
	}
	// Minori 的 PAZ 发行版根目录直接放 scr.paz 与核心资源包；剧本在
	// scr.paz 内，通用 FindDataDirectory 找不到散装脚本，必须先探测。
	if data, ok := minoriProbe.DataDir(directory); ok {
		return describeMinori(directory, data), true
	}
	if entry, ok := describeONScripterInstallation(directory); ok {
		return entry, true
	}
	// Siglus installer layouts have explicit script and configuration
	// anchors. Test these shallow paths before walking the tree for WAR
	// archives, which can otherwise enumerate thousands of media files.
	data, siglusScene := "", ""
	for _, candidate := range [...]string{directory, filepath.Join(directory, "setupdata", "gamedata")} {
		if core.FileExists(filepath.Join(candidate, "Scene.pck")) {
			if scene, config := siglusresource.GameFiles(candidate); scene != "" && config != "" {
				data, siglusScene = candidate, scene
				break
			}
		}
	}
	kind := KindSiglus
	if data == "" {
		// AVG32 的 DAT 下可能有数万条语音。先确认常见的安装位置，
		// 避免在 ShiinaRio 探测或封面搜索时打开那些目录。
		for _, candidate := range [...]string{directory, filepath.Join(directory, "setupdata", "gamedata")} {
			if layout, ok := avg32Layout(candidate); ok && !isSiglusDataDirectory(candidate) {
				return describeAvg32(directory, layout), true
			}
		}
		// DOS 发行包可能把 UK2 资源放在一级子目录，而根目录只有系统文件。
		if candidate, ok := uk2game.FindGameDir(directory); ok {
			return describeUk2(directory, candidate), true
		}
		// CMVS/CVNS 的发行包只有 data/pack/*.cpz 与散放 start 脚本两个锚点，
		// 通用 FindDataDirectory 会因为找不到散装脚本而漏检，所以在这里先行识别。
		if layout, ok := cmvsformat.FindGameDir(directory); ok {
			return describeCMVS(directory, layout), true
		}
		// ShiinaRio's WAR/INI anchor also supports historical installations
		// where FindDataDirectory has no script file to match.
		var ok bool
		data, ok = findShiinaRioDataDirectory(directory)
		if !ok {
			data, ok = FindDataDirectory(directory)
		}
		if !ok {
			core.Logf("library: '%s' has no script, archive or cg.dat", name)
			return GameEntry{}, false
		}
		if layout, ok := avg32Layout(data); ok && !isSiglusDataDirectory(data) {
			return describeAvg32(directory, layout), true
		}
		kind = matchKind(data)
	}
	if kind == KindONScripter {
		return describeONScripter(directory, onscripterScript(data)), true
	}
	if kind == KindFVP {
		return describeFVP(directory, data, fvpScriptFile(data)), true
	}
	if kind == KindSoftpal {
		return describeSoftpal(directory, data), true
	}
	var weight int64
	if kind != KindSiglus {
		weight = Measure(data)
	}
	if kind == KindMarble || kind == KindDxLib {
		var archiveWeight int64
		if kind == KindMarble {
			archiveWeight = marbleWeight(data)
		} else {
			archiveWeight = dxlibWeight(data)
		}
		weight = max(archiveWeight, minimumWeight+1)
	}
	// KiriKiri 的资源几乎全在 xp3 里：用归档体积作权重才反映真实体量，只有
	// 启动器的目录量出来接近 0，会被下面的门槛当成空目录。散装 first.ks 的
	// 移植版没有 xp3，仍按目录大小算。
	if kind == KindKrkr {
		if archiveWeight := xp3Weight(data); archiveWeight > 0 {
			// 存在 xp3 就说明是完整安装：权重必须高于门槛，否则归档被裁剪过的
			// 作品会在游戏库里被当成空目录隐藏。
			weight = max(archiveWeight, minimumWeight+1)
		}
	}
	// YU-RIS 同理：发行版把图像/音频/剧本全部放进 pac/*.ypf，根目录只剩
	// 几 MB 的 exe 与 cfg。按封包体积计权重，否则裁剪过的安装会被门槛隐藏。
	if kind == KindYuris {
		if packWeight := ypfWeight(data); packWeight > 0 {
			weight = max(packWeight, minimumWeight+1)
		}
	}
	// ShiinaRio 的资源与剧本都在 .WAR 里，散盘目录可能只剩 RIO.INI/.SCN；
	// 按 WAR 归档体积计权重，否则只有启动文件的安装会被门槛隐藏。
	if kind == KindShiinaRio {
		if archiveWeight := warWeight(data); archiveWeight > 0 {
			weight = max(archiveWeight, minimumWeight+1)
		}
	}
	// UK2 是老作品：整个安装可能只有几 MB，必须用锚点放行而不是目录体积。
	if kind == KindUk2 || kind == KindCMVS || kind == KindCVNS || kind == KindSoftpal || kind == KindKaguya {
		weight = max(weight, minimumWeight+1)
	}
	// Siglus 的剧本与大部分数据在 Scene.pck 里：用包体积计权重。
	if kind == KindSiglus {
		if siglusScene == "" {
			siglusScene, _ = siglusresource.GameFiles(data)
		}
		if info, err := os.Stat(siglusScene); err == nil {
			weight = max(info.Size(), minimumWeight+1)
		}
	}
	// Over-Dose 的数据目录只有若干 .arc + yui.exe，脚本锚点在归档内，
	// FindScript 找不到散装脚本；它和 Emon 一样按 kind 直接放行。
	if weight < minimumWeight && kind != KindEmon && kind != KindOverdose && kind != KindBlackPackage && kind != KindKrkr && kind != KindTmrHiro && kind != KindYuris && kind != KindMarble && kind != KindShiinaRio && kind != KindSiglus && kind != KindUk2 && kind != KindRealLive && kind != KindCMVS && kind != KindCVNS && kind != KindSoftpal && kind != KindSystemNNN && kind != KindXSystem35 && kind != KindMinori && !core.FileExists(FindScript(data)) {
		return GameEntry{}, false
	}
	if data != directory {
		core.Logf("library: '%s' data directory resolved to '%s'", name, data)
	}
	// 多光盘安装/已解包的旧作会把资源分散在多个目录：主目录之外还有
	// Graphics2.Snn、Voice.Snn、scene.dat 等。全部作为 extraDirs 交给资源
	// 索引，主目录仍然拥有最高优先级。
	extras := CompanionDataDirs(directory, data)
	if kind == KindTj2 {
		for _, extra := range FindCompanionDataDirectories(directory, data) {
			extras = appendUnique(extras, extra)
		}
	}
	entry := GameEntry{
		BrandID:       kind.BrandID(),
		BrandName:     kind.BrandName(),
		Name:          name,
		Directory:     directory,
		DataDirectory: data,
		CoverPath:     FindCover(data),
		ExtraDirs:     extras,
		Kind:          kind,
		Weight:        weight,
	}
	if kind == KindSiglus {
		entry.ScriptPath = siglusScene
	} else {
		entry.ScriptPath = scriptPath(kind, data)
	}
	entry.HasScript = kind == KindSoftpal || kind == KindTmrHiro || kind == KindLegacy || kind == KindGothic || kind == KindTj2 || kind == KindBdt || kind == KindEmon || kind == KindOverdose || kind == KindBlackPackage || kind == KindKrkr || kind == KindYuris || kind == KindMarble || kind == KindDxLib || kind == KindShiinaRio || kind == KindUk2 || kind == KindRealLive || kind == KindCMVS || kind == KindCVNS || kind == KindXSystem35 || kind == KindMinori || core.FileExists(entry.ScriptPath)
	return entry, true
}

func onscripterScript(directory string) string {
	names, err := topNames(directory)
	if err != nil {
		return ""
	}
	if script := onslayout.EntryName(names); script != "" {
		return filepath.Join(directory, script)
	}
	return ""
}

func describeONScripterInstallation(directory string) (GameEntry, bool) {
	if script := onscripterScript(directory); script != "" {
		return describeONScripter(directory, script), true
	}
	if setup := childDir(directory, "setup"); setup != "" {
		if script := onscripterScript(setup); script != "" {
			return describeONScripter(directory, script), true
		}
	}
	return GameEntry{}, false
}

func describeONScripter(directory, script string) GameEntry {
	data := filepath.Dir(script)
	cover := coverInDirectory(data)
	if data != directory && cover == "" {
		cover = coverInDirectory(directory)
	}
	return GameEntry{
		BrandID:       KindONScripter.BrandID(),
		BrandName:     KindONScripter.BrandName(),
		Name:          baseName(directory),
		Directory:     directory,
		DataDirectory: data,
		ScriptPath:    script,
		HasScript:     true,
		CoverPath:     cover,
		Kind:          KindONScripter,
	}
}

// describeMinori 构造 Minori 作品条目。
//
// 剧本与素材都在 PAZ 内，扫描阶段读不到散装脚本；ScriptPath 用 scr.paz
// 占位，HasScript 恒真。权重按目录体积算，核心资源包通常远大于门槛。
func describeKaguya(directory, data string) GameEntry {
	return GameEntry{
		BrandID:       KindKaguya.BrandID(),
		BrandName:     KindKaguya.BrandName(),
		Name:          baseName(directory),
		Directory:     directory,
		DataDirectory: data,
		CoverPath:     coverInDirectory(data),
		ScriptPath:    scriptPath(KindKaguya, data),
		HasScript:     true,
		Weight:        max(Measure(data), minimumWeight+1),
		Kind:          KindKaguya,
	}
}

func describeMinori(directory, data string) GameEntry {
	name := baseName(directory)
	if name == "" {
		name = "minori"
	}
	return GameEntry{
		BrandID:       KindMinori.BrandID(),
		BrandName:     KindMinori.BrandName(),
		Name:          name,
		Directory:     directory,
		DataDirectory: data,
		CoverPath:     FindCover(data),
		ExtraDirs:     CompanionDataDirs(directory, data),
		ScriptPath:    filepath.Join(data, "scr.paz"),
		HasScript:     true,
		Weight:        max(Measure(data), minimumWeight+1),
		Kind:          KindMinori,
	}
}

// describeCMVS 构造 CMVS/CVNS 作品条目：数据根是 format 识别出的游戏根目录，
// 权重按整目录体积（cpz 封包占大头），HasScript 恒真（锚点已证明有 start 脚本或 script.cpz）。
func describeCMVS(directory string, layout cmvsformat.GameLayout) GameEntry {
	kind := KindCMVS
	if layout.Family == 1 {
		kind = KindCVNS
	}
	script := layout.StartScript
	if script == "" {
		script = layout.ScriptArchive
	}
	data := layout.Root
	if data == "" {
		data = directory
	}
	return GameEntry{
		BrandID:       kind.BrandID(),
		BrandName:     kind.BrandName(),
		Name:          baseName(directory),
		Directory:     directory,
		DataDirectory: data,
		CoverPath:     FindCover(data),
		Kind:          kind,
		ScriptPath:    script,
		HasScript:     true,
		Weight:        max(Measure(data), minimumWeight+1),
	}
}

// describeXSystem35 构造 System35 作品条目。
//
// data 是含 xsystem35.gr / *S[A-Z].ALD 的数据根；权重按目录体积（ALD 通常很大）。
// HasScript 恒真：锚点已经证明有剧本归档，界面不必再 Stat 一个可能不存在的
// 散装脚本。
func describeXSystem35(directory, data string) GameEntry {
	return GameEntry{
		BrandID:       KindXSystem35.BrandID(),
		BrandName:     KindXSystem35.BrandName(),
		Name:          baseName(directory),
		Directory:     directory,
		DataDirectory: data,
		CoverPath:     FindCover(data),
		Kind:          KindXSystem35,
		ScriptPath:    xsysald.ScriptAnchor(data),
		HasScript:     true,
		Weight:        max(Measure(data), minimumWeight+1),
	}
}

func describeFVP(directory, data, script string) GameEntry {
	return GameEntry{
		BrandID:       KindFVP.BrandID(),
		BrandName:     KindFVP.BrandName(),
		Name:          baseName(directory),
		Directory:     directory,
		DataDirectory: data,
		CoverPath:     coverInDirectory(data),
		Kind:          KindFVP,
		ScriptPath:    script,
		HasScript:     true,
		Weight:        Measure(data),
	}
}

// describeSoftpal builds a SoftPAL entry. The script lives inside data.pac
// (Script.src), so ScriptPath stays empty and HasScript is true: the library
// must not try to stat a loose file that does not exist.
func describeSoftpal(directory, data string) GameEntry {
	return GameEntry{
		BrandID:       KindSoftpal.BrandID(),
		BrandName:     KindSoftpal.BrandName(),
		Name:          baseName(directory),
		Directory:     directory,
		DataDirectory: data,
		CoverPath:     FindCover(data),
		Kind:          KindSoftpal,
		HasScript:     true,
		Weight:        max(Measure(data), minimumWeight+1),
	}
}

// describeSystemNNN 构造 SystemNNN 作品条目。
//
// data 是含 spt/sys.spt 的数据根；Control 脚本在 spt 里，图像归档
// （dwq/*.gtb + *.gpk）通常也在同一根下，所以整目录体积就是权重。
// HasScript 恒真：锚点已经证明控制脚本存在，界面不必再去 Stat 一个
// 可能大小写不同的路径。
func describeSystemNNN(directory, data string) GameEntry {
	return GameEntry{
		BrandID:       KindSystemNNN.BrandID(),
		BrandName:     KindSystemNNN.BrandName(),
		Name:          baseName(directory),
		Directory:     directory,
		DataDirectory: data,
		CoverPath:     FindCover(data),
		Kind:          KindSystemNNN,
		ScriptPath:    systemnnnlayout.EntryScript(data),
		HasScript:     true,
		Weight:        max(Measure(data), minimumWeight+1),
	}
}

// describeUk2 构造 UK2 作品条目。UK2.CFG 所在目录就是资源根，
// 目录体积不作门槛（老作品可能很小），封面只在安装根与数据根查找。
func describeUk2(directory, data string) GameEntry {
	entry := GameEntry{
		BrandID:       KindUk2.BrandID(),
		BrandName:     KindUk2.BrandName(),
		Name:          baseName(directory),
		Directory:     directory,
		DataDirectory: data,
		CoverPath:     FindCover(directory),
		Kind:          KindUk2,
		Weight:        max(Measure(data), minimumWeight+1),
		HasScript:     true,
	}
	if entry.CoverPath == "" && data != directory {
		entry.CoverPath = FindCover(data)
	}
	entry.ScriptPath = uk2StartScript(data)
	return entry
}

// uk2StartScript 读 UK2.CFG 的 START=；读不到时退回 start.mes。
// 不引入 config 包是为了让 library 的依赖保持轻薄。
func uk2StartScript(data string) string {
	fallback := filepath.Join(data, "start.mes")
	cfg, ok := uk2game.ConfigPath(data)
	if !ok {
		return fallback
	}
	bytes, err := os.ReadFile(cfg)
	if err != nil {
		return fallback
	}
	for _, raw := range strings.Split(string(bytes), "\n") {
		line := raw
		if hash := strings.IndexByte(line, '#'); hash >= 0 {
			line = line[:hash]
		}
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && strings.EqualFold(strings.TrimSpace(key), "START") {
			name := strings.TrimSpace(value)
			// 虚拟扩展名 .mes1 -> .mes；资源可能仍在 DLB 里，路径仅用于显示。
			if strings.HasSuffix(strings.ToLower(name), "1") {
				name = name[:len(name)-1]
			}
			if entries, err := os.ReadDir(data); err == nil {
				for _, entry := range entries {
					if !entry.IsDir() && strings.EqualFold(entry.Name(), name) {
						return filepath.Join(data, entry.Name())
					}
				}
			}
			return filepath.Join(data, name)
		}
	}
	return fallback
}

func avg32Layout(directory string) (avg32resource.Layout, bool) {
	files, err := topNames(directory)
	if err != nil {
		return avg32resource.Layout{}, false
	}
	return avg32resource.ProbeLayout(directory, files)
}

// realLiveGameDir 判断目录是否是一部 RealLive 作品。RealLive 与 AVG32 都读
// Gameexe.ini/SEEN.TXT，真正的区分点是 SEEN.TXT 里的场景头（RealLive 是
// 0x1d0/0x1cc 的 10000 项表，AVG32 是 PACL/TPC32），由品牌包的探针判断。
func realLiveGameDir(directory string) bool {
	_, ok := realliveformat.FindGameDir(directory)
	return ok
}

// realLiveSeenPath 返回 RealLive 的剧本归档路径（界面显示与“有剧本”标记用）。
func realLiveSeenPath(directory string) (string, bool) {
	return realliveformat.FindSeenArchive(directory)
}

func describeAvg32(directory string, layout avg32resource.Layout) GameEntry {
	// AVG32 的资源由 DIRC 配置定位。额外数据根和全树体积统计都不参与打开，
	// 封面仅从用户选择的目录、安装根和剧本所在层查找。
	cover := ""
	for _, candidate := range [...]string{directory, layout.Root, filepath.Dir(layout.ScriptPath)} {
		if cover = coverInDirectory(candidate); cover != "" {
			break
		}
	}
	return GameEntry{
		BrandID:       KindAvg32.BrandID(),
		BrandName:     KindAvg32.BrandName(),
		Name:          baseName(directory),
		Directory:     directory,
		DataDirectory: layout.Root,
		ScriptPath:    layout.ScriptPath,
		CoverPath:     cover,
		Kind:          KindAvg32,
		Weight:        max(layout.ScriptSize, minimumWeight+1),
		HasScript:     true,
	}
}

// CompanionDataDirs 找出同一游戏目录下其它含脚本/归档的子目录。
// 排除主目录本身、主目录的后代，以及 save/movie 这类明显不是资源根的位置；
// 返回顺序固定，避免同一份资源索引在两次扫描里优先级漂移。
func CompanionDataDirs(root, primary string) []string {
	primary = filepath.Clean(primary)
	separator := string(filepath.Separator)
	var candidates []string
	// The primary subtree is already part of the engine's resource root.
	// Prune it before opening any directories under it.
	for candidate := range descendExcept(filepath.Clean(root), primary) {
		if strings.HasPrefix(primary, candidate+separator) {
			continue
		}
		switch strings.ToLower(filepath.Base(candidate)) {
		case "save", "movie", "thumb", "manual":
			continue
		}
		if !hasResourceAnchor(candidate) {
			continue
		}
		candidates = append(candidates, candidate)
	}
	sort.Slice(candidates, func(i, j int) bool {
		return len(candidates[i]) < len(candidates[j])
	})
	// 剪掉被更上层 extra 包含的目录：KD/Disc2 与 KD/Disc2/backup 同时命中时，
	// 只保留上层，避免同一个 .Snn 打开两份。
	var extras []string
	for _, candidate := range candidates {
		nested := false
		for _, accepted := range extras {
			if strings.HasPrefix(candidate, accepted+separator) {
				nested = true
				break
			}
		}
		if !nested {
			extras = append(extras, candidate)
		}
	}
	sort.Strings(extras)
	return extras
}

// HasPlayableData 判断目录里是否已经有一套“能直接打开”的游戏数据。
// opOpen 用它决定是否需要解包光盘镜像：只有脚本真的存在（或非 Modern 引擎
// 的锚点存在）才跳过解包，避免残留的半成品解包目录把镜像挡掉。
func HasPlayableData(root string) bool {
	if _, ok := kaguyaformat.FindGameDir(root); ok {
		return true
	}
	// Minori 的剧本在 scr.paz 里，没有散装脚本可查。
	if _, ok := minoriProbe.DataDir(root); ok {
		return true
	}
	// System35 的发行版可能只有 ALD 归档而没有散装脚本，用它的锚点先判。
	if _, ok := xsysald.FindGameDir(root); ok {
		return true
	}
	// SystemNNN 的数据根由 spt/sys.spt 证明；这一判定与作品大小无关，
	// 避免只含封包的安装被体积门槛当成空目录。
	if _, ok := systemnnnlayout.FindDataRoot(root); ok {
		return true
	}
	// ShiinaRio 的散盘没有常规脚本锚点，用 .WAR + 引擎 .INI 判定；
	// 镜像路径（root 不是目录）不会被 descend 命中，仍走解包流程。
	if data, ok := findShiinaRioDataDirectory(root); ok {
		return warWeight(data) > 0
	}
	data, ok := FindDataDirectory(root)
	if !ok {
		return false
	}
	if onscripterScript(data) != "" {
		return true
	}
	if Measure(data) <= 0 {
		return false
	}
	if core.FileExists(FindScript(data)) {
		return true
	}
	return matchKind(data) != KindModern
}

func hasResourceAnchor(directory string) bool {
	if isDataDirectory(directory) {
		return true
	}
	names, err := topNames(directory)
	if err != nil {
		return false
	}
	for _, name := range names {
		switch core.LowerExt(name) {
		case ".bsa", ".snn", ".dsk", ".pft", ".pk", ".zbm", ".xp3", ".ypf", ".war", ".paz":
			return true
		}
	}
	return false
}

func appendUnique(list []string, value string) []string {
	for _, item := range list {
		if strings.EqualFold(item, value) {
			return list
		}
	}
	return append(list, value)
}

// describeDisc 在不落盘的情况下读取 ISO 目录，判断这是哪部作品。
// Directory 仍然保留镜像/镜像目录本身：真正打开时 opOpen 会调用 disc.Prepare
// 解包到缓存，宿主不需要知道缓存路径。
func describeDisc(root string) (GameEntry, bool) {
	files, ok, err := disc.List(root)
	if err != nil {
		core.Logf("library: disc '%s' list failed: %v", baseName(root), err)
		return GameEntry{}, false
	}
	if !ok || len(files) == 0 {
		return GameEntry{}, false
	}
	directories := make(map[string][]string)
	for _, file := range files {
		normalized := strings.ReplaceAll(file.Path, "\\", "/")
		index := strings.LastIndex(normalized, "/")
		directory := ""
		name := normalized
		if index >= 0 {
			directory = normalized[:index]
			name = normalized[index+1:]
		}
		directories[directory] = append(directories[directory], strings.ToLower(name))
	}
	bestDir := ""
	bestScore := -1
	bestSize := int64(0)
	for directory, names := range directories {
		score := 0
		hasScript := false
		if marbleArchivePair(names) {
			score, hasScript = 200, true
		} else if shiinaRioListing(names) {
			// ShiinaRio 盘：.WAR 归档 + RIO.INI（或带 .SCN/.EXE 旁证的老式 .INI）。
			// 归档里就是全部资源与剧本，目录本身可以没有任何散装脚本。
			score, hasScript = 200, true
		}
		if onslayout.EntryName(names) != "" {
			score += 200
			hasScript = true
		}
		// Siglus：Scene.pck（剧本包）+ Gameexe.dat（配置）同目录是排他锚点，
		// 与真实目录的 isSiglusDataDirectory 一致。单独的 Scene.pck 给脚本锚点
		// 分（100），单独的 Gameexe.dat 只作旁证（40），不单独充当脚本。
		hasScenePck, hasGameexeDat := false, false
		for _, name := range names {
			switch name {
			case "scene.pck":
				hasScenePck = true
			case "gameexe.dat":
				hasGameexeDat = true
			}
		}
		switch {
		case hasScenePck && hasGameexeDat:
			score += 200
			hasScript = true
		case hasScenePck:
			score += 100
			hasScript = true
		case hasGameexeDat:
			score += 40
		}
		for _, name := range names {
			switch name {
			case "bss.dat", "bsx.dat", "bsxx.dat", "scnfile.pft", "scene.pft", "maincon.scs", "emecfg.ecf":
				score += 100
				hasScript = true
			// Over-Dose Moon：script.arc 是剧本，graphic.arc 是资源，yui.exe 是启动器。
			// 只认 script.arc 会误伤别的 .arc 引擎，所以再加 graphic.arc 或 yui.exe 作旁证。
			case "script.arc", "graphic.arc", "yui.exe":
				score += 100
				hasScript = true
			// 满淫电车这类光盘版剧本在 inst/ 子目录：scene00.bdt/system.bdt 是 BDT 剧本锚点，
			// mden.exe 是该作的启动器；三者给出高分与脚本锚点，否则只含这三个文件的
			// 镜像（后文还有 cg/*.zbm、pcm/**/*.vqf 等散装资源）会被整盘拒绝。
			case "scene00.bdt", "system.bdt", "mden.exe":
				score += 100
				hasScript = true
			// KiriKiri 光盘版：data.xp3 是本体归档（脚本都在里面），patch.xp3 /
			// voice.xp3 只是补丁与语音，不能单独充当脚本锚点。
			case "data.xp3":
				score += 100
				hasScript = true
			// TMR-Hiro：srp.pac 是剧本归档；资源归档只是旁证，
			// 单凭 mus.pac 会把别的手工工具盘误判成一部作品。
			case "srp.pac":
				score += 100
				hasScript = true
			// YU-RIS 光盘/安装盘：ysc.ybn 是命令表（权威脚本锚点）；
			// data.ypf/base.ypf/Scripts.ypf 是封包，作为同目录旁证。
			case "ysc.ybn", "data.ypf", "base.ypf", "scripts.ypf":
				score += 100
				hasScript = true
			// SystemNNN：spt/sys.spt 是控制脚本。镜像里归档与脚本可能分层，
			// 只要目录清单里出现它就足以证明是一套完整安装。
			case "sys.spt":
				score += 200
				hasScript = true
			// System35（Alice Soft）：System39.ain / xsystem35.gr 是配置与
			// 模块清单，S*.ALD 是剧本/资源归档。.ALD 后缀只属于它。
			case "xsystem35.gr":
				score += 200
				hasScript = true
			// atktbl.bdt / indexwww.dat 不是剧本入口，只是同一批 BDT 資源的旁证；
			// 单个旁证不算脚本锚点，避免普通工具盘被误判。
			case "atktbl.bdt", "indexwww.dat":
				score += 40
			case "cg.dat":
				score += 40
			case "mus.pac", "se.pac", "vic.pac", "agrd.pac", "bgr.pac", "cgrd.pac":
				// TMR-Hiro 的数据归档：与 srp.pac 同目录才算完整安装。
				score += 20
			}
			if xsysald.IsScenarioVolume(name) {
				score += 200
				hasScript = true
			}
			switch strings.ToLower(filepath.Ext(name)) {
			case ".bsa", ".snn", ".pft", ".dsk", ".pk", ".arc", ".ypf":
				score += 10
			case ".xp3":
				// 其它 xp3（patch/voice）让目录成为 KiriKiri 候选；脚本锚点只有
				// data.xp3，单凭补丁归档不足以判定镜像里有一部作品。
				score += 10
			case ".bdt":
				// 老的光盘只按名称比对会漏掉 scene00.bdt 这类小写变体：
				// .bdt 后缀本身也是 BDT 剧本的旁证。
				score += 10
			case ".hcb", ".bch":
				// FVP 字节码脚本(补丁 .bch 同格式):后缀即排他锚点。镜像里
				// .bin 是资源分包(按首层目录名),只作旁证不进入本分支——
				// 单独的 .bin 无法证明镜像里有一部作品。
				score += 100
				hasScript = true
			case ".ald":
				// System35 的 ALD 归档：后缀只属于 Alice Soft。
				score += 100
				hasScript = true
			}
		}
		if !hasScript && score == 0 {
			continue
		}
		if score > bestScore || (score == bestScore && (bestDir == "" || len(directory) < len(bestDir))) {
			bestDir = directory
			bestScore = score
		}
	}
	if bestDir == "" && bestScore < 0 {
		return GameEntry{}, false
	}
	// 用虚拟数据目录里的文件名判断引擎类型，规则与真实目录一致。
	kind := KindModern
	names := directories[bestDir]
	if minoriProbe.Names(names) {
		kind = KindMinori
	} else if onslayout.EntryName(names) != "" {
		kind = KindONScripter
	} else if marbleArchivePair(names) {
		kind = KindMarble
	} else if shiinaRioListing(names) {
		kind = KindShiinaRio
	}
	for _, name := range names {
		if kind != KindModern {
			break
		}
		switch name {
		case "scnfile.pft":
			kind = KindLegacy
		case "scene.pft":
			kind = KindTj2
		case "maincon.scs":
			kind = KindGothic
		case "emecfg.ecf":
			kind = KindEmon
		case "script.arc", "graphic.arc", "yui.exe":
			kind = KindOverdose
		case "data.xp3":
			kind = KindKrkr
		case "srp.pac":
			kind = KindTmrHiro
		case "scene.pck", "gameexe.dat":
			kind = KindSiglus
		case "uk2.cfg":
			kind = KindUk2
		case "ysc.ybn", "data.ypf", "base.ypf", "scripts.ypf":
			kind = KindYuris
		case "sys.spt":
			kind = KindSystemNNN
		case "xsystem35.gr":
			kind = KindXSystem35
		}
	}
	// FVP:.hcb/.bch 后缀是排他锚点,优先级高于盘上附带的 .bdt。
	if kind == KindModern {
		for _, name := range names {
			if strings.HasSuffix(name, ".hcb") || strings.HasSuffix(name, ".bch") {
				kind = KindFVP
				break
			}
		}
	}
	// System35 光盘可能只有 S*.ALD，没有 .ain/.gr；.ALD 后缀只属于 Alice Soft。
	if kind == KindModern {
		for _, name := range names {
			if xsysald.IsScenarioVolume(name) {
				kind = KindXSystem35
				break
			}
		}
	}
	// KiriKiri、YU-RIS、Marble、ShiinaRio 和 Siglus 已有专用锚点；不被盘上
	// 附带的 .bdt 改判。
	if kind != KindKrkr && kind != KindYuris && kind != KindMarble && kind != KindShiinaRio && kind != KindSiglus && kind != KindRealLive && kind != KindFVP && kind != KindSystemNNN && kind != KindXSystem35 && kind != KindMinori {
		for _, name := range names {
			if strings.HasSuffix(name, ".bdt") {
				kind = KindBdt
				break
			}
		}
	}
	// 只有 patch.xp3 / voice.xp3、没有 data.xp3 的镜像同样是 KiriKiri（例如
	// 只压了补丁盘），但优先级低于上面按锚点判定的结果。
	if kind == KindModern {
		for _, name := range names {
			if core.HasFoldSuffix(name, ".xp3") {
				kind = KindKrkr
				break
			}
		}
	}
	name := baseName(root)
	if name == "" {
		name = "disc"
	}
	extension := strings.ToLower(filepath.Ext(name))
	switch extension {
	case ".iso", ".bin", ".img", ".mdf", ".nrg", ".cue", ".ccd", ".mds":
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	for _, file := range files {
		bestSize += file.Size
	}
	entry := GameEntry{
		BrandID:       kind.BrandID(),
		BrandName:     kind.BrandName(),
		Name:          name,
		Directory:     root,
		DataDirectory: root,
		ExtraDirs:     nil,
		Kind:          kind,
		Weight:        bestSize,
	}
	entry.ScriptPath = root
	// KiriKiri 的入口在 data.xp3 内部，扫描阶段读不到；用 KAG 约定的
	// start.ks 与目录扫描保持一致。ShiinaRio 的启动脚本由 RIO.INI 的 Scn=
	// 指定（默认 autoexec.scn），镜像里同样读不到内容，用默认名占位。
	switch kind {
	case KindONScripter:
		entry.ScriptPath = onslayout.EntryName(names)
	case KindKrkr:
		entry.ScriptPath = "start.ks"
	case KindMarble:
		entry.ScriptPath = "mg_data.mbl"
	case KindShiinaRio:
		entry.ScriptPath = "autoexec.scn"
	case KindSiglus:
		// 剧本在 Scene.pck 内部，镜像阶段读不到；用包名占位，与散目录扫描一致。
		entry.ScriptPath = "Scene.pck"
	case KindUk2:
		entry.ScriptPath = "start.mes"
	case KindRealLive:
		// 剧本在 SEEN.TXT 的 10000 项表里，镜像阶段读不到；用归档名占位。
		entry.ScriptPath = "SEEN.TXT"
	case KindSystemNNN:
		// 镜像阶段只知道 spt/sys.spt 存在，路径用于显示与有剧本标记。
		entry.ScriptPath = "spt/sys.spt"
	case KindXSystem35:
		// 剧本在 ALD 内，镜像阶段读不到；给约定的资源清单名。
		entry.ScriptPath = "System39.ain"
	case KindMinori:
		// 剧本在 scr.paz 内，镜像阶段读不到；用包名占位。
		entry.ScriptPath = "scr.paz"
	case KindFVP:
		// 镜像阶段只看文件名:优先 .bch(补丁),其次 .hcb;真实大小写在打开时找回。
		entry.ScriptPath = "script.hcb"
		for _, candidate := range []string{".bch", ".hcb"} {
			found := false
			for _, name := range directories[bestDir] {
				if strings.HasSuffix(name, candidate) {
					entry.ScriptPath = name
					found = true
					break
				}
			}
			if found {
				break
			}
		}
	}
	entry.HasScript = true
	return entry, true
}

func marbleArchivePair(names []string) bool {
	data, gra := false, false
	for _, name := range names {
		switch name {
		case "mg_data.mbl":
			data = true
		case "mg_gra.mbl":
			gra = true
		}
	}
	return data && gra
}

func matchKind(data string) EngineKind {
	if kaguyaformat.LooksLikeGame(data) {
		return KindKaguya
	}
	// Minori 的 PAZ 组合（scr.paz + 核心资源包）是排他锚点，先于通用后缀。
	if _, ok := minoriProbe.DataDir(data); ok {
		return KindMinori
	}
	// SystemNNN 的 spt/sys.spt 是排他锚点：先判，避免目录里顺带的
	// .bdt/.xp3 把作品改判成别的引擎。
	if systemnnnlayout.IsDataRoot(data) {
		return KindSystemNNN
	}
	// System35 的 .gr 和剧本卷 是 Alice Soft 独有锚点，先判。
	if _, ok := xsysald.FindGameDir(data); ok {
		return KindXSystem35
	}
	if fvpScriptFile(data) != "" {
		return KindFVP
	}
	if softpalformat.IsGameRoot(data) {
		return KindSoftpal
	}
	if layout, ok := cmvsformat.FindGameDir(data); ok {
		if layout.Family == 1 {
			return KindCVNS
		}
		return KindCMVS
	}
	// Siglus：Scene.pck + Gameexe.dat 的组合是排他标记，放在最前面判断，
	// 避免同名资源（如 Data/ 目录）被其它引擎的锚点抢走。
	if isSiglusDataDirectory(data) {
		return KindSiglus
	}
	// RealLive 与 AVG32 共用 Gameexe.ini/SEEN.TXT：先按场景头 0x1d0 判 RealLive，
	// AVG32 的 PACL/TPC32 判定随后不会误伤。
	if realLiveGameDir(data) {
		return KindRealLive
	}
	if _, ok := avg32Layout(data); ok {
		return KindAvg32
	}
	// UK2.CFG 是 UK2 的排他锚点；放在 AVG32 之后是因为两者不会共存。
	if _, ok := uk2game.ConfigPath(data); ok {
		return KindUk2
	}
	if dxlibGameDir(data) {
		return KindDxLib
	}
	if marbleGameDir(data) {
		return KindMarble
	}
	// YU-RIS：ysc.ybn（命令表）或 YPF\0 封包是决定性锚点。放在最前面：
	// 它的发行版目录里可能顺带出现其它引擎的通用后缀，而 ysc.ybn 只属于
	// YU-RIS，先判不会误伤。
	if isYurisDataDirectory(data) {
		return KindYuris
	}
	// TMR-Hiro：srp.pac 是剧本归档，mus/se/vic 至少一个资源归档才认。
	// 它的归档没有魔数，只能靠这组文件名；放在最前面是因为 srp.pac 不会
	// 与其它引擎的锚点撞名，先判不会误伤。
	if hasTmrHiroAnchors(data) {
		return KindTmrHiro
	}
	// Over-Dose：script.arc/graphic.arc 同目录，yui.exe 是启动器。
	// 归档后缀是通用的 .arc，不能只靠后缀判断；script.arc 与 graphic.arc
	// 并存、或 yui.exe 存在才认。
	if hasFile(data, "yui.exe") || (hasFile(data, "script.arc") && hasFile(data, "graphic.arc")) {
		return KindOverdose
	}
	// ShiinaRio：.WAR 归档 + 引擎 .INI（RIO.INI，或首行为 "[椎名里緒 v2.xx]" /
	// "[Rio Shiina v2.xx]" 的老式 .INI）是排他性组合，先于通用的 .bdt/.xp3/
	// .arc 后缀判断，避免盘上顺带的后缀把作品改判成别的引擎。剧本 .SCN 通常
	// 就在 WAR 归档内，所以不能只靠 .scn 后缀识别。
	if isShiinaRioDataDirectory(data) {
		return KindShiinaRio
	}
	if onscripterScript(data) != "" {
		return KindONScripter
	}
	if hasFile(data, "SCNFILE.PFT") {
		return KindLegacy
	}
	// data.xp3 是 KiriKiri 本体归档，命中就不该再被旁证的 .bdt 改判
	// （enginekr 的 krkr::detect 同样把 data.xp3 当作决定性标记）。
	if hasKiriKiriDataArchive(data) {
		return KindKrkr
	}
	if hasExtension(data, ".bdt") {
		return KindBdt
	}
	if hasFile(data, "SCENE.PFT") {
		return KindTj2
	}
	if hasFile(data, "MAINCON.SCS") {
		return KindGothic
	}
	if hasFile(data, "emecfg.ecf") {
		return KindEmon
	}
	if hasFile(data, "X0WIN.DAT") || hasFile(data, "X0WIN.LST") || hasFile(data, "x0win.dat") || hasFile(data, "x0win.lst") {
		return KindBlackPackage
	}
	// Bishop 现代作没有专门的后缀锚点，默认落到 Modern；显式返回一次，免得
	// 目录里顺带的 .xp3 把整部作品抢成 KiriKiri。
	if hasFile(data, "bsxx.dat") || hasFile(data, "bsx.dat") || hasFile(data, "bss.dat") || hasFile(data, "cg.dat") {
		return KindModern
	}
	// KiriKiri 放在最后：xp3 后缀和 general .ks 太通用，只有前面所有 Bishop/
	// Emon 锚点都没命中时才认，避免把别的引擎的移植目录抢过来。
	if isKrkrDirectory(data) {
		return KindKrkr
	}
	return KindModern
}

func scriptPath(kind EngineKind, data string) string {
	switch kind {
	case KindKaguya:
		if path := filepath.Join(data, "scr.arc"); core.FileExists(path) {
			return path
		}
		if path := kaguyaformat.ClassicScriptPath(data); path != "" {
			return path
		}
		if path := kaguyaformat.LegacyScriptPath(data); path != "" {
			return path
		}
		return filepath.Join(data, "params.dat")
	case KindONScripter:
		return onscripterScript(data)
	case KindLegacy:
		return filepath.Join(data, "SCNFILE.PFT")
	case KindTj2:
		return filepath.Join(data, "SCENE.PFT")
	case KindGothic:
		return filepath.Join(data, "MAINCON.SCS")
	case KindBdt:
		return filepath.Join(data, "scene00.bdt")
	case KindEmon:
		return filepath.Join(data, "ASMainScript.txt")
	case KindOverdose:
		// 剧本在 script.arc 里；这里的路径只用于“有剧本”标记与界面显示。
		return filepath.Join(data, "script.arc")
	case KindBlackPackage:
		// 剧本在 X0WIN.DAT 里，LST 是索引；路径同样只用于界面显示。
		return filepath.Join(data, "X0WIN.LST")
	case KindTmrHiro:
		// 剧本在 srp.pac 里，这里同样只用于界面显示。
		return filepath.Join(data, "srp.pac")
	case KindKrkr:
		// 真正的入口在 data.xp3 内部，扫描阶段读不到；这里给 KAG 约定的入口名，
		// 和 krkr::detect 返回的 storage name 一致（相对数据根，'/' 分隔）。
		// 路径不存在也没关系：只用于“有剧本”标记与界面显示。
		return "start.ks"
	case KindMarble:
		return marbleresource.ScriptArchive(data)
	case KindDxLib:
		return dxlibresource.ScriptArchive(data)
	case KindSiglus:
		// 剧本与数据入口在 Scene.pck 内部；扫描阶段不解包，返回包名。
		scene, _ := siglusresource.GameFiles(data)
		return scene
	case KindAvg32:
		layout, _ := avg32Layout(data)
		return layout.ScriptPath
	case KindUk2:
		return uk2StartScript(data)
	case KindRealLive:
		// 剧本在 SEEN.TXT 的 10000 项表里；扫描阶段不解包，返回归档路径。
		if seen, ok := realLiveSeenPath(data); ok {
			return seen
		}
		return "SEEN.TXT"
	case KindFVP:
		return fvpScriptFile(data)
	case KindCMVS, KindCVNS:
		if layout, ok := cmvsformat.FindGameDir(data); ok {
			if layout.StartScript != "" {
				return layout.StartScript
			}
			if layout.ScriptArchive != "" {
				return layout.ScriptArchive
			}
		}
		return filepath.Join(data, "pack", "script.cpz")
	case KindYuris:
		// 剧本入口是封包内的 ysbin/ysc.ybn；扫描阶段不解包，返回约定名。
		// 与 yuris 品牌自己挂载后的查找键保持一致（'/' 分隔）。
		return "ysbin/ysc.ybn"
	case KindShiinaRio:
		// 启动脚本由引擎 .INI 的 Scn= 指定，默认 autoexec.scn；散盘版可能
		// 直接有该文件，封包版读不到内容，路径只用于“有剧本”标记与界面显示。
		return shiinaRioStartScript(data)
	case KindSystemNNN:
		// 控制脚本 spt/sys.spt；实际文件名可能大写，交给 layout 解析。
		return systemnnnlayout.EntryScript(data)
	case KindXSystem35:
		// 剧本在 ALD 归档里；这里只用于界面显示与“有剧本”标记。
		return xsysald.ScriptAnchor(data)
	case KindMinori:
		// 剧本在 scr.paz 内；扫描阶段不解包，返回包名占位。
		return filepath.Join(data, "scr.paz")
	default:
		return FindScript(data)
	}
}

// hasTmrHiroAnchors 判断目录是不是 TMR-Hiro 安装：srp.pac + 至少一个资源归档。
// 发行版把数据放在 <root>/________ 这类随机名子目录里，调用方通常已经在
// 数据根上调用，所以这里只看当前目录。
func hasTmrHiroAnchors(directory string) bool {
	rules := []string{"srp.pac", "mus.pac", "se.pac", "vic.pac", "agrd.pac", "bgr.pac", "cgrd.pac"}
	seen := make(map[string]bool, len(rules))
	names, err := topNames(directory)
	if err != nil {
		return false
	}
	for _, name := range names {
		seen[strings.ToLower(name)] = true
	}
	if !seen["srp.pac"] {
		return false
	}
	for _, name := range rules[1:] {
		if seen[name] {
			return true
		}
	}
	return false
}

// FindShiinaRioDataDirectory resolves a library/installer folder to its ShiinaRio
// data root so the session opens the same WAR/INI pair that discovery matched.
func FindShiinaRioDataDirectory(root string) (string, bool) {
	return findShiinaRioDataDirectory(root)
}

// findShiinaRioDataDirectory 在 root 及其子目录里寻找 ShiinaRio 数据根。
// 判定依据取自 OpenShiina 的 GameSetup/GameData：游戏目录必须有 .WAR 归档，
// 且存在 RIO.INI 或首行为引擎标记的老式 .INI（版本与启动脚本 Scn= 都写在里面）。
func findShiinaRioDataDirectory(root string) (string, bool) {
	for directory := range descend(root) {
		if isShiinaRioDataDirectory(directory) {
			return directory, true
		}
	}
	return "", false
}

func isShiinaRioDataDirectory(directory string) bool {
	if !hasWarArchive(directory) {
		return false
	}
	return shiinaRioEngineIniPath(directory) != ""
}

// hasWarArchive 报告目录顶层是否有 .WAR 归档。OpenShiina 的 GameData 用
// .WAR 作为“这是一个游戏目录”的入口，单凭 RIO.INI 或散装 .SCN 不足以认定。
func hasWarArchive(directory string) bool {
	names, err := topNames(directory)
	if err != nil {
		return false
	}
	for _, name := range names {
		if core.HasFoldSuffix(name, ".war") {
			return true
		}
	}
	return false
}

// shiinaRioEngineIniPath 返回 ShiinaRio 的引擎配置：优先 RIO.INI；否则按
// OpenShiina EngineIni 的规则，找首节为 "[椎名里緒 vX.XX]" 或
// "[Rio Shiina vX.XX]" 的 .INI。多个候选按文件名排序取第一个，保证扫描稳定。
func shiinaRioEngineIniPath(directory string) string {
	names, err := topNames(directory)
	if err != nil {
		return ""
	}
	for _, name := range names {
		if strings.EqualFold(name, "RIO.INI") {
			return filepath.Join(directory, name)
		}
	}
	var candidates []string
	for _, name := range names {
		if core.LowerExt(name) != ".ini" {
			continue
		}
		path := filepath.Join(directory, name)
		if isShiinaRioEngineIni(path) {
			candidates = append(candidates, path)
		}
	}
	if len(candidates) == 0 {
		return ""
	}
	sort.Slice(candidates, func(i, j int) bool {
		return strings.ToLower(candidates[i]) < strings.ToLower(candidates[j])
	})
	return candidates[0]
}

// isShiinaRioEngineIni 只检查第一个有效配置行：OpenShiina 的 EngineIni 跳过
// 空行与 ';' 注释，用 "[椎名里緒"（CP932）或 "[Rio Shiina"（大小写不敏感）
// 判断老式 .INI 是否是 ShiinaRio 的引擎配置（例如 Ao no Juuai 的 aoj.INI）。
func isShiinaRioEngineIni(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	if len(data) > 4096 {
		data = data[:4096]
	}
	for _, raw := range bytes.Split(data, []byte("\n")) {
		line := bytes.TrimSpace(raw)
		if len(line) == 0 || line[0] == ';' {
			continue
		}
		if bytes.HasPrefix(line, shiinaRioEngineIniPrefix) {
			return true
		}
		return strings.HasPrefix(strings.ToLower(string(line)), "[rio shiina")
	}
	return false
}

// shiinaRioStartScript 读取 RIO.INI（或老式 .INI）里的 Scn= 启动脚本，
// 没有时按 OpenShiina 的默认值 autoexec.scn；散盘若直接有 .SCN，返回真实
// 路径，封包内的情况只用于界面显示。
func shiinaRioStartScript(directory string) string {
	if ini := shiinaRioEngineIniPath(directory); ini != "" {
		if text, err := os.ReadFile(ini); err == nil {
			for _, raw := range bytes.Split(text, []byte("\n")) {
				line := string(bytes.TrimSpace(raw))
				if len(line) < 4 || !strings.EqualFold(line[:4], "Scn=") {
					continue
				}
				if value := strings.TrimSpace(line[len("Scn="):]); value != "" {
					return value
				}
				break
			}
		}
	}
	names, err := topNames(directory)
	if err == nil {
		var scripts []string
		for _, name := range names {
			if strings.EqualFold(name, "autoexec.scn") {
				return filepath.Join(directory, name)
			}
			if core.HasFoldSuffix(name, ".scn") {
				scripts = append(scripts, name)
			}
		}
		sort.Slice(scripts, func(i, j int) bool {
			return strings.ToLower(scripts[i]) < strings.ToLower(scripts[j])
		})
		if len(scripts) > 0 {
			return filepath.Join(directory, scripts[0])
		}
	}
	return "autoexec.scn"
}

// shiinaRioListing 只根据光盘目录里的文件名判断 ShiinaRio，无法读 .INI 内容。
// OpenShiina 用 .WAR 作为“游戏目录”的入口；RIO.INI 是权威配置，老式盘
// 则把配置命名为与 exe 同名，所以 .WAR 之外要求 RIO.INI，或 .SCN/.EXE 旁证。
func shiinaRioListing(names []string) bool {
	war, rio, scn, ini, exe := false, false, false, false, false
	for _, name := range names {
		switch core.LowerExt(name) {
		case ".war":
			war = true
		case ".scn":
			scn = true
		case ".ini":
			ini = true
		case ".exe":
			exe = true
		}
		if strings.EqualFold(name, "rio.ini") {
			rio = true
		}
	}
	if !war {
		return false
	}
	return rio || scn || (ini && exe)
}

// warWeight 返回目录里 .WAR 归档的总大小。ShiinaRio 的资源与剧本都在归档里，
// 用归档体积而不是目录体积计权重，避免只有 RIO.INI/.SCN 的散盘被门槛隐藏。
func warWeight(directory string) int64 {
	names, err := topNames(directory)
	if err != nil {
		return 0
	}
	var total int64
	for _, name := range names {
		if !core.HasFoldSuffix(name, ".war") {
			continue
		}
		info, err := os.Stat(filepath.Join(directory, name))
		if err != nil {
			continue
		}
		total += info.Size()
	}
	return total
}

func hasFile(directory string, name string) bool {
	names, err := topNames(directory)
	if err != nil {
		return false
	}
	for _, candidate := range names {
		if strings.EqualFold(candidate, name) {
			return true
		}
	}
	return false
}

func hasExtension(directory string, extension string) bool {
	names, err := topNames(directory)
	if err != nil {
		return false
	}
	want := strings.ToLower(extension)
	for _, name := range names {
		if core.LowerExt(name) == want {
			return true
		}
	}
	return false
}

// xp3Weight 返回目录里 xp3 的总大小。KiriKiri 的游戏数据几乎全在归档里，
// 用归档体积而不是目录体积，能让只有 data.xp3 的目录过 minimumWeight 门槛。
func xp3Weight(directory string) int64 {
	names, err := topNames(directory)
	if err != nil {
		return 0
	}
	var total int64
	for _, name := range names {
		if !core.HasFoldSuffix(name, ".xp3") {
			continue
		}
		info, err := os.Stat(filepath.Join(directory, name))
		if err != nil {
			continue
		}
		total += info.Size()
	}
	return total
}

// ypfWeight 返回目录（含 pac/ 子目录）里 YPF 封包的总大小。YU-RIS 的
// 发行版资源全在封包内，根目录体积不能代表安装是否完整。
func ypfWeight(directory string) int64 {
	var total int64
	for _, dir := range []string{directory, childDir(directory, "pac")} {
		if dir == "" {
			continue
		}
		names, err := topNames(dir)
		if err != nil {
			continue
		}
		for _, name := range names {
			if !core.HasFoldSuffix(name, ".ypf") {
				continue
			}
			info, err := os.Stat(filepath.Join(dir, name))
			if err != nil {
				continue
			}
			total += info.Size()
		}
	}
	return total
}

func dxlibWeight(directory string) int64 {
	// 只为过 1MB 门槛算体积：从顶层清单里认包名（KindOfPack 与
	// dxlibresource.Open 的归档分类同一套规则）逐个 Stat，不再 Open 全部
	// MED/DXA 索引——扫描阶段为几 MB 而解析几十 MB 的包头纯属浪费。
	names, err := topNames(directory)
	if err != nil {
		return 0
	}
	var total int64
	for _, name := range names {
		switch dxlibresource.KindOfPack(name) {
		case dxlibresource.Scripts, dxlibresource.Graphics, dxlibresource.Music, dxlibresource.Sound, dxlibresource.Voice:
			if info, err := os.Stat(filepath.Join(directory, name)); err == nil {
				total += info.Size()
			}
		}
	}
	return total
}

func marbleWeight(directory string) int64 {
	return Measure(directory)
}

func Measure(directory string) int64 {
	var total int64
	entries, err := os.ReadDir(directory)
	if err != nil {
		return total
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		total += info.Size()
	}
	return total
}

func baseName(path string) string {
	trimmed := strings.TrimRight(path, "/\\")
	if trimmed == "" {
		return ""
	}
	index := strings.LastIndexAny(trimmed, "/\\")
	return trimmed[index+1:]
}

func trimExt(name string) string {
	return strings.TrimSuffix(name, filepath.Ext(name))
}
