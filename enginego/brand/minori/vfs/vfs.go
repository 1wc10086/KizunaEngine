package vfs

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/gfx"
)

const (
	// imageCacheBudget 与 anICacheBudget 沿用参考实现的字节预算。
	imageCacheBudget = 128 * 1024 * 1024
	aniCacheBudget   = 64 * 1024 * 1024
	// defaultXorKey 是基础 PAZ 的文件级 XOR 字节。
	defaultXorKey = 0xAA
)

// slotName 是组名与 PAZ 槽位的对应关系。
type slotName struct {
	group string
	slot  int
}

// slotNames 与参考实现的 SLOT_NAMES 一致：
// scr 0、bg 1、st 3、sys 4、bgm 5、voice 6、se 7。
var slotNames = []slotName{
	{"scr", 0},
	{"bg", 1},
	{"st", 3},
	{"sys", 4},
	{"bgm", 5},
	{"voice", 6},
	{"se", 7},
}

// Options 打开 VFS 的参数。
type Options struct {
	// Root 是游戏目录，只读。
	Root string
	// OverrideDir 是覆盖层目录；空串表示 Root/override（存在才挂载）。
	// 显式给出但目录不存在时报错，对应 Rust 的 explicit override。
	OverrideDir string
	// CacheDir 是物化与临时缓存的目录，通常由调用方传 core.GameCacheDir。
	CacheDir string
	// Language 是 "auto"（默认）、"ja" 或 "zh-CN"。
	Language string
	// Profile 是启动配置名；空串或 "auto" 表示自动推导。
	Profile string
	// Strict 对应宿主的严格模式：覆盖层/汉化解码错误直接失败而不是回退。
	Strict bool
}

// archiveCacheEntry 区分“未打开”与“打开失败”：键存在但 archive 为 nil 表示失败。
type archiveCacheEntry struct {
	archive *format.PAZArchive
}

// scriptCacheEntry 缓存脚本解析结果，包括失败（ir 为 nil）。
type scriptCacheEntry struct {
	ir *format.ScriptIR
}

// Vfs 是 Minori 资源虚文件系统。
type Vfs struct {
	root       string
	profile    GameProfile
	override   *OverrideMount
	xorKey     byte
	hostStrict bool

	archivesMu sync.Mutex
	archives   map[string]archiveCacheEntry

	// patches 是引擎编号补丁包，按优先级从低到高。
	patches map[string][]*format.PAZArchive
	// translations 是汉化覆盖层，按优先级从低到高。
	translations map[string][]*format.PAZArchive

	backgroundPatch *BackgroundPatch
	speakerPatch    *SpeakerPatch
	// movieLayers 是影片覆盖层（编号补丁与汉化），按优先级从低到高。
	movieLayers []string

	chinese       bool
	nativeChinese bool
	localization  *LocalizationMount

	localizationMu    sync.Mutex
	localizationError string

	scriptsMu sync.Mutex
	scripts   map[string]scriptCacheEntry

	editionMu    sync.Mutex
	editionLines *bool

	images *ByteLru[*gfx.Image]
	anis   *ByteLru[*format.Ani]
}

// Open 用默认选项打开游戏目录。
func Open(root string) (*Vfs, error) {
	return OpenWithOptions(Options{Root: root})
}

// OpenWithOverride 以显式 override 目录打开。
func OpenWithOverride(root, overrideDir string) (*Vfs, error) {
	return OpenWithOptions(Options{Root: root, OverrideDir: overrideDir})
}

// isDir 报告路径是否是目录。
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// isFile 报告路径是否是普通文件。
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// patchPaths 返回 {group}1.paz..{group}9.paz 中存在的文件，按编号升序。
//
// 原版引擎打开 {group}.paz 后按编号依次叠加，同名条目由编号大的覆盖。
func patchPaths(root, group string) []string {
	paths := make([]string, 0, 9)
	for number := 1; number <= 9; number++ {
		path := filepath.Join(root, fmt.Sprintf("%s%d.paz", group, number))
		if isFile(path) {
			paths = append(paths, path)
		}
	}
	return paths
}

// translationPaths 返回汉化覆盖层，按优先级从低到高：
// {group}_cn.paz 或 cn{group}.paz，然后是 {group}1_cn.paz..{group}9_cn.paz。
func translationPaths(root, group string) []string {
	paths := make([]string, 0, 10)
	for _, name := range []string{group + "_cn.paz", "cn" + group + ".paz"} {
		path := filepath.Join(root, name)
		if isFile(path) {
			paths = append(paths, path)
			break
		}
	}
	for number := 1; number <= 9; number++ {
		path := filepath.Join(root, fmt.Sprintf("%s%d_cn.paz", group, number))
		if isFile(path) {
			paths = append(paths, path)
		}
	}
	return paths
}

// openLayers 打开一组覆盖封包。
//
// strict 为 false 时打不开的封包被跳过；为 true 时返回错误。
// 失败前已打开的归档会先关闭，避免 Go 里没有 Drop 造成的句柄泄漏。
func openLayers(paths []string, slot int, material bool, strict bool) ([]*format.PAZArchive, error) {
	layers := make([]*format.PAZArchive, 0, len(paths))
	for _, path := range paths {
		archive, err := format.OpenAuto(path, slot, material)
		if err != nil {
			if !strict {
				continue
			}
			for _, opened := range layers {
				opened.Close()
			}
			return nil, fmt.Errorf("覆盖封包 %s 打不开：%w", path, err)
		}
		layers = append(layers, archive)
	}
	return layers, nil
}

// detectNativeChinese 判断基础 scr.paz 是否本身就是简体中文脚本。
//
// 抽样最多 12 个脚本，要求 GB2312 双字节足够多、其它非 ASCII 字节
// （GBK 扩展字等）不超过 5%。只有样本足够时才下结论。
func detectNativeChinese(archive *format.PAZArchive, scripts []string) bool {
	const maxSamples = 12
	if archive == nil || len(scripts) == 0 {
		return false
	}
	step := len(scripts) / maxSamples
	if step < 1 {
		step = 1
	}
	pairs, other := 0, 0
	examined := 0
	for i := 0; i < len(scripts) && examined < maxSamples; i += step {
		examined++
		name := scripts[i]
		entry := archive.Find(name)
		if entry == nil {
			continue
		}
		data, err := archive.Read(entry.Name)
		if err != nil {
			continue
		}
		archive.DecodeResource(entry.Name, entry.Size, format.ResourceScript, data)
		p, o := format.GB2312PairStats(data)
		pairs += p
		other += o
	}
	return isNativeChineseSample(pairs, other)
}

// isNativeChineseSample 是原生中文的判定规则。
func isNativeChineseSample(pairs, other int) bool {
	return pairs >= 200 && other*20 <= pairs
}

// overlayDir 找原生中文版的附加内容目录（如 r18_cn）：
// 名字以 _cn 结尾、内含与根目录同名的 PAZ。
func overlayDir(root string) (string, bool) {
	items, err := os.ReadDir(root)
	if err != nil {
		return "", false
	}
	candidates := make([]string, 0, 2)
	for _, item := range items {
		if !item.IsDir() {
			continue
		}
		name := asciiLower(item.Name())
		if !strings.HasSuffix(name, "_cn") {
			continue
		}
		path := filepath.Join(root, item.Name())
		for _, slot := range slotNames {
			if isFile(filepath.Join(path, slot.group+".paz")) {
				candidates = append(candidates, path)
				break
			}
		}
	}
	sort.Strings(candidates)
	if len(candidates) == 0 {
		return "", false
	}
	return candidates[0], true
}

// OpenWithOptions 打开游戏目录并建立全部挂载。
func OpenWithOptions(options Options) (v *Vfs, err error) {
	root := options.Root
	if root == "" || !isDir(root) {
		return nil, fmt.Errorf("游戏目录不存在: %s", root)
	}
	language := options.Language
	if language == "" {
		language = "auto"
	}
	if language != "auto" && language != "ja" && language != "zh-CN" {
		return nil, fmt.Errorf("不支持的语言：%s", language)
	}
	requestedProfile := options.Profile
	if requestedProfile == "" {
		requestedProfile = "auto"
	}
	strict := options.Strict || language == "zh-CN"

	scriptArchive, err := format.OpenAuto(filepath.Join(root, "scr.paz"), 0, false)
	if err != nil {
		return nil, err
	}
	var opened []*format.PAZArchive
	var localization *LocalizationMount
	defer func() {
		if err == nil {
			return
		}
		for _, archive := range opened {
			archive.Close()
		}
		if localization != nil {
			localization.Close()
		}
	}()
	opened = append(opened, scriptArchive)

	scripts := make([]string, 0, len(scriptArchive.Entries))
	for i := range scriptArchive.Entries {
		if strings.HasSuffix(asciiLower(scriptArchive.Entries[i].Name), ".sc") {
			scripts = append(scripts, scriptArchive.Entries[i].Name)
		}
	}
	profile, err := InferProfile(scriptArchive.Prefix, requestedProfile, scripts)
	if err != nil {
		return nil, err
	}
	nativeChinese := detectNativeChinese(scriptArchive, scripts)

	patches := make(map[string][]*format.PAZArchive)
	for _, slot := range slotNames {
		layers, openErr := openLayers(patchPaths(root, slot.group), slot.slot, false, options.Strict)
		if openErr != nil {
			return nil, openErr
		}
		if len(layers) > 0 {
			patches[slot.group] = layers
			opened = append(opened, layers...)
		}
	}

	var scriptLayers []*format.PAZArchive
	if !nativeChinese && language != "ja" {
		rawLayers, openErr := openLayers(translationPaths(root, "scr"), 0, false, strict)
		if openErr != nil {
			return nil, openErr
		}
		opened = append(opened, rawLayers...)
		for _, archive := range rawLayers {
			belongs := false
			for _, script := range scripts {
				if archive.Find(script) != nil {
					belongs = true
					break
				}
			}
			var problem error
			if !belongs {
				problem = fmt.Errorf("汉化 PAZ 不包含当前游戏的脚本")
			} else {
				for i := range archive.Entries {
					entry := &archive.Entries[i]
					if !strings.HasSuffix(asciiLower(entry.Name), ".sc") {
						continue
					}
					data, readErr := archive.Read(entry.Name)
					if readErr != nil {
						problem = fmt.Errorf("汉化脚本解码失败：%s: %w", entry.Name, readErr)
						break
					}
					archive.DecodeResource(entry.Name, entry.Size, format.ResourceScript, data)
					if _, parseErr := (&format.ScriptIR{}).TryParseChineseBytes(data); parseErr != nil {
						problem = fmt.Errorf("汉化脚本解码失败：%s: %w", entry.Name, parseErr)
						break
					}
				}
			}
			if problem == nil {
				scriptLayers = append(scriptLayers, archive)
			} else if strict {
				return nil, problem
			} else {
				archive.Close()
			}
		}
	}
	pazChinese := len(scriptLayers) > 0

	if language != "ja" && !pazChinese && !nativeChinese {
		localization, err = DiscoverLocalization(root, scripts)
		if err != nil {
			return nil, err
		}
	}
	chinese := nativeChinese || pazChinese || localization != nil
	if language == "zh-CN" && !chinese {
		return nil, fmt.Errorf("未发现可验证的中文脚本数据（PAZ 或 MYS）")
	}

	translations := make(map[string][]*format.PAZArchive)
	var backgroundPatch *BackgroundPatch
	movieLayers := patchPaths(root, "mov")
	if pazChinese {
		translations["scr"] = scriptLayers
		for _, slot := range slotNames {
			if slot.group == "scr" {
				continue
			}
			paths := translationPaths(root, slot.group)
			if slot.group == "bg" && len(paths) > 0 {
				patch, patchErr := OpenBackgroundPatch(paths[0])
				if patchErr != nil {
					return nil, patchErr
				}
				if patch != nil {
					backgroundPatch = patch
					paths = paths[1:]
				}
			}
			layers, openErr := openLayers(paths, slot.slot, false, strict)
			if openErr != nil {
				return nil, openErr
			}
			if len(layers) > 0 {
				translations[slot.group] = layers
				opened = append(opened, layers...)
			}
		}
		for _, path := range translationPaths(root, "mov") {
			archive, openErr := format.OpenAuto(path, 9, true)
			if openErr != nil {
				if strict {
					return nil, openErr
				}
				continue
			}
			archive.Close()
			movieLayers = append(movieLayers, path)
		}
	}

	if nativeChinese {
		if dir, ok := overlayDir(root); ok {
			for _, slot := range slotNames {
				path := filepath.Join(dir, slot.group+".paz")
				if !isFile(path) {
					continue
				}
				archive, openErr := format.OpenAuto(path, slot.slot, false)
				if openErr != nil {
					continue
				}
				opened = append(opened, archive)
				translations[slot.group] = []*format.PAZArchive{archive}
			}
		}
	}

	explicitOverride := options.OverrideDir != ""
	overrideRoot := options.OverrideDir
	if overrideRoot == "" {
		overrideRoot = filepath.Join(root, "override")
	}
	var override *OverrideMount
	if isDir(overrideRoot) {
		override, err = OpenOverride(overrideRoot)
		if err != nil {
			return nil, err
		}
	} else if explicitOverride {
		return nil, fmt.Errorf("override 目录不存在: %s", overrideRoot)
	}

	var speakerPatch *SpeakerPatch
	if pazChinese {
		speakerPatch, err = OpenSpeakerPatch(filepath.Join(root, "name.acr"))
		if err != nil {
			return nil, err
		}
	}

	v = &Vfs{
		root:            root,
		profile:         profile,
		override:        override,
		xorKey:          defaultXorKey,
		hostStrict:      options.Strict,
		archives:        map[string]archiveCacheEntry{"scr": {archive: scriptArchive}},
		patches:         patches,
		translations:    translations,
		backgroundPatch: backgroundPatch,
		speakerPatch:    speakerPatch,
		movieLayers:     movieLayers,
		chinese:         chinese,
		nativeChinese:   nativeChinese,
		localization:    localization,
		scripts:         make(map[string]scriptCacheEntry),
		images:          NewByteLru[*gfx.Image](imageCacheBudget),
		anis:            NewByteLru[*format.Ani](aniCacheBudget),
	}
	return v, nil
}

// Root 返回游戏目录。
func (v *Vfs) Root() string { return v.root }

// Profile 返回推导出的启动配置。
func (v *Vfs) Profile() GameProfile { return v.profile }

// IsChinese 报告是否挂载了可用的中文数据。
func (v *Vfs) IsChinese() bool { return v.chinese }

// HasOverride 报告是否有 override 覆盖层。
func (v *Vfs) HasOverride() bool { return v.override != nil }

// HasScriptOverrides 报告脚本是否可能被中文数据或 override 改写。
func (v *Vfs) HasScriptOverrides() bool {
	return v.chinese || (v.override != nil && v.override.HasPrefix("scr/"))
}

// LocalizationError 返回最近一次汉化资源读取错误。
func (v *Vfs) LocalizationError() string {
	v.localizationMu.Lock()
	defer v.localizationMu.Unlock()
	return v.localizationError
}

// localizationFailure 记录汉化错误；严格模式下调用方会据此中止。
func (v *Vfs) localizationFailure(name string, err error) {
	if err == nil {
		return
	}
	message := fmt.Sprintf("汉化资源读取失败 %s：%v", name, err)
	v.localizationMu.Lock()
	v.localizationError = message
	v.localizationMu.Unlock()
}

// archive 返回某组的基础 PAZ；打开失败会被缓存为 nil，避免反复尝试。
func (v *Vfs) archive(group string) *format.PAZArchive {
	v.archivesMu.Lock()
	defer v.archivesMu.Unlock()
	if entry, ok := v.archives[group]; ok {
		return entry.archive
	}
	slot := -1
	for _, candidate := range slotNames {
		if candidate.group == group {
			slot = candidate.slot
			break
		}
	}
	if slot < 0 {
		return nil
	}
	archive, _ := format.OpenAuto(filepath.Join(v.root, group+".paz"), slot, false)
	if v.archives == nil {
		v.archives = make(map[string]archiveCacheEntry)
	}
	v.archives[group] = archiveCacheEntry{archive: archive}
	return archive
}

// EntryNames 合并基础封包、编号补丁包与汉化覆盖层的条目名。
//
// 不区分大小写去重，保持首次出现的顺序。
func (v *Vfs) EntryNames(group string) []string {
	seen := make(map[string]struct{})
	names := make([]string, 0, 64)
	add := func(entries []format.PAZEntry) {
		for i := range entries {
			key := asciiLower(entries[i].Name)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			names = append(names, entries[i].Name)
		}
	}
	if base := v.archive(group); base != nil {
		add(base.Entries)
	}
	for _, archive := range v.patches[group] {
		add(archive.Entries)
	}
	for _, archive := range v.translations[group] {
		add(archive.Entries)
	}
	return names
}

// ScriptNames 返回全部脚本条目名。
func (v *Vfs) ScriptNames() []string {
	names := v.EntryNames("scr")
	scripts := names[:0]
	for _, name := range names {
		if strings.HasSuffix(asciiLower(name), ".sc") {
			scripts = append(scripts, name)
		}
	}
	return scripts
}

// HasEditionLines 报告脚本里是否有 [e]/[j] 行首前缀。
//
// 结果缓存：设置页据此决定是否显示演出脚本选项。
func (v *Vfs) HasEditionLines() bool {
	v.editionMu.Lock()
	defer v.editionMu.Unlock()
	if v.editionLines != nil {
		return *v.editionLines
	}
	hit := false
	for _, name := range v.ScriptNames() {
		if data, ok := v.ReadEntry("scr", name); ok && BytesHaveEditionLines(data) {
			hit = true
			break
		}
	}
	v.editionLines = &hit
	return hit
}

// translationFor 返回最高优先级的、包含该条目的汉化封包。
func (v *Vfs) translationFor(group, name string) *format.PAZArchive {
	layers := v.translations[group]
	for i := len(layers) - 1; i >= 0; i-- {
		if layers[i].Find(name) != nil {
			return layers[i]
		}
	}
	return nil
}

// patchFor 返回最高优先级的、包含该条目的编号补丁包。
func (v *Vfs) patchFor(group, name string) *format.PAZArchive {
	layers := v.patches[group]
	for i := len(layers) - 1; i >= 0; i-- {
		if layers[i].Find(name) != nil {
			return layers[i]
		}
	}
	return nil
}

// readFrom 从归档读取并解码一个条目。
func readFrom(archive *format.PAZArchive, group, name string) ([]byte, bool) {
	entry := archive.Find(name)
	if entry == nil {
		return nil, false
	}
	entryName := entry.Name
	data, err := archive.Read(entryName)
	if err != nil {
		return nil, false
	}
	if kind, ok := format.ResourceKindFromName(entryName); ok {
		archive.DecodeResource(entryName, entry.Size, kind, data)
	}
	return data, true
}

// readUntranslated 不看汉化覆盖层：编号补丁包优先，否则取基础封包。
func (v *Vfs) readUntranslated(group, name string) ([]byte, bool) {
	if archive := v.patchFor(group, name); archive != nil {
		return readFrom(archive, group, name)
	}
	archive := v.archive(group)
	if archive == nil {
		return nil, false
	}
	return readFrom(archive, group, name)
}

// ReadEntry 读取一个条目：汉化覆盖层 > 编号补丁包 > 基础封包。
func (v *Vfs) ReadEntry(group, name string) ([]byte, bool) {
	if archive := v.translationFor(group, name); archive != nil {
		return readFrom(archive, group, name)
	}
	return v.readUntranslated(group, name)
}

// readOverride 读取 override 文件。
func (v *Vfs) readOverride(group, name string) ([]byte, bool) {
	if v.override == nil {
		return nil, false
	}
	return v.override.Read(group, name)
}

// overridePath 查找 override 文件路径。
func (v *Vfs) overridePath(group, name string) (string, bool) {
	if v.override == nil {
		return "", false
	}
	return v.override.Path(group, name)
}

// hasOverrideEntry 报告 override 里是否有该资源。
func (v *Vfs) hasOverrideEntry(group, name string) bool {
	return v.override != nil && v.override.Contains(group, name)
}

// readResource 先看 override，再走 PAZ 层级。
func (v *Vfs) readResource(group, name string) ([]byte, bool) {
	if data, ok := v.readOverride(group, name); ok {
		return data, true
	}
	return v.ReadEntry(group, name)
}

// ReadEntryDebug 是带 override 的公开读取入口。
func (v *Vfs) ReadEntryDebug(group, name string) ([]byte, bool) {
	return v.readResource(group, name)
}

// cachedScript 查脚本缓存；第二个返回值区分“未缓存”与“缓存了失败”。
func (v *Vfs) cachedScript(key string) (scriptCacheEntry, bool) {
	v.scriptsMu.Lock()
	defer v.scriptsMu.Unlock()
	entry, ok := v.scripts[key]
	return entry, ok
}

// storeScript 写入脚本缓存。
func (v *Vfs) storeScript(key string, ir *format.ScriptIR) {
	v.scriptsMu.Lock()
	defer v.scriptsMu.Unlock()
	if v.scripts == nil {
		v.scripts = make(map[string]scriptCacheEntry)
	}
	v.scripts[key] = scriptCacheEntry{ir: ir}
}

// Script 读取并展开 #include 的脚本。
func (v *Vfs) Script(name string) *format.ScriptIR {
	key, ok := CanonicalResourceName(name)
	if !ok {
		return nil
	}
	if hit, ok := v.cachedScript(key); ok {
		return hit.ir
	}
	ir := v.scriptRaw(key)
	if ir != nil {
		expanded, err := format.ExpandIncludes(key, *ir, func(target string) (format.ScriptIR, error) {
			next := v.scriptRaw(target)
			if next == nil {
				return format.ScriptIR{}, fmt.Errorf("Minori #include target missing or unreadable: %s", target)
			}
			return *next, nil
		})
		if err == nil {
			ir = &expanded
		} else {
			ir = nil
		}
	}
	v.storeScript(key, ir)
	return ir
}

// ScriptUncached 读脚本但不放进缓存，供一次性全量扫描用。
func (v *Vfs) ScriptUncached(name string) *format.ScriptIR {
	key, ok := CanonicalResourceName(name)
	if !ok {
		return nil
	}
	if hit, ok := v.cachedScript(key); ok && hit.ir != nil {
		return hit.ir
	}
	return v.scriptRaw(key)
}

// scriptRaw 按 override > MYS > PAZ 的顺序读取并解析脚本。
func (v *Vfs) scriptRaw(name string) *format.ScriptIR {
	key, ok := CanonicalResourceName(name)
	if !ok {
		return nil
	}
	if data, ok := v.readOverride("scr", key); ok {
		if !utf8.Valid(data) {
			return nil
		}
		text := strings.TrimPrefix(string(data), "\uFEFF")
		return format.ParseScript(text)
	}
	if v.localization != nil && v.localization.Contains(key) {
		data, found, err := v.localization.Read(key)
		if err != nil {
			v.localizationFailure(key, err)
			return nil
		}
		if !found {
			v.localizationFailure(key, fmt.Errorf("已匹配成员消失"))
			return nil
		}
		ir, err := (&format.ScriptIR{}).TryParseChineseBytes(data)
		if err != nil {
			v.localizationFailure(key, err)
			return nil
		}
		return ir
	}
	data, ok := v.ReadEntry("scr", key)
	if !ok {
		return nil
	}
	if v.nativeChinese {
		// [e]/[j] 版本前缀留在节点上，由 VM 按设置页的演出脚本选项筛选。
		return (&format.ScriptIR{}).ParseChineseBytes(data)
	}
	if v.translationFor("scr", key) != nil {
		ir := (&format.ScriptIR{}).ParseChineseBytes(data)
		RestorePanelLines(ir, func() *format.ScriptIR {
			original, ok := v.readUntranslated("scr", key)
			if !ok {
				return nil
			}
			return (&format.ScriptIR{}).ParseScriptBytes(original)
		})
		if v.speakerPatch != nil {
			v.speakerPatch.Apply(ir)
		}
		return ir
	}
	return (&format.ScriptIR{}).ParseScriptBytes(data)
}

// imageCost 是图片缓存的字节开销。
func imageCost(key string, img *gfx.Image) int {
	if img == nil {
		return len(key)
	}
	return len(img.RGBA) + len(key)
}

// aniCost 是 ANI 缓存的字节开销。
func aniCost(key string, ani *format.Ani) int {
	cost := len(key)
	if ani == nil {
		return cost
	}
	for i := range ani.Frames {
		cost += len(ani.Frames[i].RGBA)
	}
	return cost
}

// densityOf 复刻参考实现：逻辑尺寸至少按 1 计算。
func densityOf(img *gfx.Image) (float32, float32) {
	logicalW, logicalH := img.LogicalW, img.LogicalH
	if logicalW < 1 {
		logicalW = 1
	}
	if logicalH < 1 {
		logicalH = 1
	}
	return float32(img.W) / logicalW, float32(img.H) / logicalH
}

// Image 解码图片。
//
// 查找顺序：特殊占位图 → 缓存 → [mono]/[sepia] 滤镜 → override →
// FUYINPAK → PAZ（含 MYS 汉化）→ SQZ 首帧 → 绝对路径直读。
func (v *Vfs) Image(name string) *gfx.Image {
	if strings.EqualFold(name, "~host-panel") {
		return gfx.NewImageFromRGBA(1, 1, []byte{16, 20, 30, 220})
	}
	if strings.EqualFold(name, "~select-bg") {
		return gfx.NewImageFromRGBA(1, 1, []byte{20, 32, 56, 210})
	}
	if strings.EqualFold(name, "~select-hover") {
		return gfx.NewImageFromRGBA(1, 1, []byte{56, 108, 180, 235})
	}
	if strings.HasPrefix(name, "[nolipsync:") {
		rest := strings.TrimPrefix(name, "[nolipsync:")
		if index := strings.IndexByte(rest, ']'); index >= 0 {
			name = rest[index+1:]
		}
	}
	directPath := name
	directFile := isFile(name)
	var canonical string
	var canonicalOK bool
	if strings.HasPrefix(name, "~anif:") {
		canonical, canonicalOK = asciiLower(name), true
	} else if directFile && filepath.IsAbs(name) {
		canonicalOK = false
	} else {
		canonical, canonicalOK = CanonicalResourceName(name)
	}
	if !canonicalOK && !directFile {
		return nil
	}
	key := canonical
	if !canonicalOK {
		key = "~file:" + asciiLower(strings.ReplaceAll(directPath, "\\", "/"))
	}
	if hit, ok := v.images.Get(key); ok {
		return hit
	}
	if canonicalOK {
		var source string
		filter := 0
		if strings.HasPrefix(canonical, "[mono]") {
			source = canonical[len("[mono]"):]
			filter = 1
		} else if strings.HasPrefix(canonical, "[sepia]") {
			source = canonical[len("[sepia]"):]
			filter = 2
		}
		if filter != 0 {
			if base := v.Image(source); base != nil {
				image := CloneImage(base)
				for i := 0; i+4 <= len(image.RGBA); i += 4 {
					r := int(image.RGBA[i])
					g := int(image.RGBA[i+1])
					b := int(image.RGBA[i+2])
					if filter == 2 {
						image.RGBA[i] = byte(min((393*r+769*g+189*b)/1000, 255))
						image.RGBA[i+1] = byte(min((349*r+686*g+168*b)/1000, 255))
						image.RGBA[i+2] = byte(min((272*r+534*g+131*b)/1000, 255))
					} else {
						gray := byte((299*r + 587*g + 114*b) / 1000)
						image.RGBA[i], image.RGBA[i+1], image.RGBA[i+2] = gray, gray, gray
					}
				}
				v.images.Insert(key, image, imageCost(key, image))
				return image
			}
		}
	}
	var img *gfx.Image
	if canonicalOK {
		resourceKey := canonical
		for _, group := range []string{"bg", "st", "sys"} {
			if data, ok := v.readOverride(group, resourceKey); ok {
				if decoded, err := DecodePNG(data); err == nil {
					if baseData, ok := v.ReadEntry(group, resourceKey); ok {
						if base, err := DecodePNG(baseData); err == nil {
							decoded.LogicalW = base.LogicalW
							decoded.LogicalH = base.LogicalH
						}
					}
					img = decoded
				}
				break
			}
			if group == "bg" && v.backgroundPatch != nil && v.backgroundPatch.Contains(resourceKey) {
				var patchErr error
				if data, err := v.backgroundPatch.Read(resourceKey); err != nil {
					patchErr = err
				} else if image, err := Bitmap(data, nil); err != nil {
					patchErr = err
				} else {
					img = image
					break
				}
				if v.hostStrict {
					v.localizationFailure(resourceKey, patchErr)
					return nil
				}
			}
			if data, ok := v.ReadEntry(group, resourceKey); ok {
				if v.localization != nil && v.localization.Contains(resourceKey) {
					image, err := v.localizedImage(resourceKey, data)
					if err != nil {
						if v.hostStrict {
							v.localizationFailure(resourceKey, err)
							return nil
						}
						if decoded, decodeErr := DecodePNG(data); decodeErr == nil {
							img = decoded
						}
					} else {
						img = image
					}
				} else if decoded, err := DecodePNG(data); err == nil {
					img = decoded
				}
				break
			}
		}
		if img == nil {
			sqzKey := resourceKey
			if strings.HasSuffix(resourceKey, ".png") {
				sqzKey = resourceKey[:len(resourceKey)-len(".png")] + ".sqz"
			}
			if strings.HasSuffix(sqzKey, ".sqz") {
				for _, group := range []string{"st", "bg", "sys"} {
					data, ok := v.ReadEntry(group, sqzKey)
					if !ok {
						continue
					}
					clip, err := format.ParseSqz(data)
					if err != nil {
						continue
					}
					rgba, err := clip.DecodeFrame(0)
					if err != nil {
						continue
					}
					img = &gfx.Image{
						W:        int(clip.Width),
						H:        int(clip.Height),
						LogicalW: float32(clip.Width),
						LogicalH: float32(clip.Height),
						RGBA:     rgba,
					}
					break
				}
			}
		}
	}
	if img == nil && directFile {
		if data, err := os.ReadFile(name); err == nil {
			if decoded, decodeErr := DecodePNG(data); decodeErr == nil {
				img = decoded
			}
		}
	}
	if img != nil {
		v.images.Insert(key, img, imageCost(key, img))
	}
	return img
}

// localizedImage 解码 MYS 里的图像补丁。
//
// BMP 且 bfSize 为 0 时是相对原图的 XOR 差分；
// 其它 BMP 直接解码；非 BMP 按 PNG 处理。
func (v *Vfs) localizedImage(key string, original []byte) (*gfx.Image, error) {
	data, found, err := v.localization.Read(key)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("MYS 成员消失")
	}
	if len(data) >= 6 && data[0] == 'B' && data[1] == 'M' {
		var base *gfx.Image
		if data[2] == 0 && data[3] == 0 && data[4] == 0 && data[5] == 0 {
			base, err = DecodePNG(original)
			if err != nil {
				return nil, err
			}
		}
		return Bitmap(data, base)
	}
	return DecodePNG(data)
}

// Sqz 解析一个 SQZ 动画。
//
// 若同名 PNG 被 override 而 SQZ 没有被 override，说明覆盖层想替换静态图，
// 此时返回 nil 让静态 PNG 生效。
func (v *Vfs) Sqz(name string) *format.Sqz {
	key, ok := CanonicalResourceName(name)
	if !ok {
		return nil
	}
	var stem string
	switch {
	case strings.HasSuffix(key, ".png"):
		stem = key[:len(key)-len(".png")]
	case strings.HasSuffix(key, ".sqz"):
		stem = key[:len(key)-len(".sqz")]
	default:
		return nil
	}
	file := stem + ".sqz"
	for _, group := range []string{"st", "bg", "sys"} {
		if v.hasOverrideEntry(group, key) && !v.hasOverrideEntry(group, file) {
			return nil
		}
		if data, ok := v.readResource(group, file); ok {
			clip, err := format.ParseSqz(data)
			if err != nil {
				return nil
			}
			return clip
		}
	}
	return nil
}

// SqzImage 解码 SQZ 的一帧放入图片缓存并返回缓存键。
func (v *Vfs) SqzImage(name string, clip *format.Sqz, frame int) (string, bool) {
	if clip == nil {
		return "", false
	}
	key, ok := SqzFrameKey(name, frame)
	if !ok {
		return "", false
	}
	if !v.images.ContainsKey(key) {
		rgba, err := clip.DecodeFrame(frame)
		if err != nil {
			return "", false
		}
		image := &gfx.Image{
			W:        int(clip.Width),
			H:        int(clip.Height),
			LogicalW: float32(clip.Width),
			LogicalH: float32(clip.Height),
			RGBA:     rgba,
		}
		v.images.Insert(key, image, imageCost(key, image))
	}
	return key, true
}

// Ani 解析与 PNG 同名的 ANI 动画。
func (v *Vfs) Ani(pngName string) *format.Ani {
	key, ok := CanonicalResourceName(pngName)
	if !ok {
		return nil
	}
	aniKey := key
	if strings.HasSuffix(aniKey, ".png") {
		aniKey = aniKey[:len(aniKey)-len(".png")]
	}
	aniKey += ".ani"
	if hit, ok := v.anis.Get(aniKey); ok {
		return hit
	}
	if (v.backgroundPatch != nil && v.backgroundPatch.Contains(key)) ||
		(v.hasOverrideEntry("bg", key) && !v.hasOverrideEntry("bg", aniKey)) {
		return nil
	}
	var ani *format.Ani
	if data, ok := v.readResource("bg", aniKey); ok {
		ani, _ = format.ParseAni(data)
	} else if data, ok := v.readResource("st", aniKey); ok {
		ani, _ = format.ParseAni(data)
	}
	if ani != nil {
		v.anis.Insert(aniKey, ani, aniCost(aniKey, ani))
	}
	return ani
}

// StoreImage 按名字放入图片缓存（名字只做 ASCII 小写折叠）。
func (v *Vfs) StoreImage(name string, img *gfx.Image) {
	if img == nil {
		return
	}
	key := asciiLower(name)
	v.images.Insert(key, img, imageCost(key, img))
}

// InvalidateImage 删除一张图片的缓存（资源名与绝对路径两种键）。
func (v *Vfs) InvalidateImage(name string) {
	if key, ok := CanonicalResourceName(name); ok {
		v.images.Remove(key)
	}
	if filepath.IsAbs(name) {
		v.images.Remove("~file:" + asciiLower(strings.ReplaceAll(name, "\\", "/")))
	}
}

// AniFrameImage 把 ANI 的一帧放进图片缓存，返回缩放后的位置与尺寸。
func (v *Vfs) AniFrameImage(pngName string, ani *format.Ani, frame int) (key string, x, y, w, h float32, ok bool) {
	if ani == nil || frame < 0 || frame >= len(ani.Frames) {
		return "", 0, 0, 0, 0, false
	}
	f := ani.Frames[frame]
	base := v.Image(pngName)
	if base == nil {
		return "", 0, 0, 0, 0, false
	}
	densityX, densityY := densityOf(base)
	if densityX < 1e-6 {
		densityX = 1e-6
	}
	if densityY < 1e-6 {
		densityY = 1e-6
	}
	stem := pngName
	if strings.HasSuffix(stem, ".png") {
		stem = stem[:len(stem)-len(".png")]
	}
	key = fmt.Sprintf("~anif:%s#%d", asciiLower(stem), frame)
	if !v.images.ContainsKey(key) {
		image := &gfx.Image{
			W:        int(f.W),
			H:        int(f.H),
			LogicalW: float32(f.W) / densityX,
			LogicalH: float32(f.H) / densityY,
			Offsets: [4]int32{0, 0, 0, base.Offsets[3] + int32(math.Round(
				float64(base.LogicalH-(float32(f.Y)+float32(f.H))/densityY)))},
			RGBA: append([]byte(nil), f.RGBA...),
		}
		v.images.Insert(key, image, imageCost(key, image))
	}
	return key,
		float32(f.X) / densityX,
		float32(f.Y) / densityY,
		float32(f.W) / densityX,
		float32(f.H) / densityY,
		true
}

// GameExecutables 返回游戏目录里可读的 exe，按大小从大到小。
//
// 只读，用来查原程序数据段里的脚本表与布局表；超过 64 MiB 的文件跳过。
func (v *Vfs) GameExecutables() [][]byte {
	items, err := os.ReadDir(v.root)
	if err != nil {
		return nil
	}
	type candidate struct {
		size int64
		path string
	}
	found := make([]candidate, 0, 2)
	for _, item := range items {
		if item.IsDir() {
			continue
		}
		if !strings.EqualFold(filepath.Ext(item.Name()), ".exe") {
			continue
		}
		info, err := item.Info()
		if err != nil || info.Size() > 64<<20 {
			continue
		}
		found = append(found, candidate{size: info.Size(), path: filepath.Join(v.root, item.Name())})
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].size > found[j].size })
	result := make([][]byte, 0, len(found))
	for _, candidate := range found {
		if data, err := os.ReadFile(candidate.path); err == nil {
			result = append(result, data)
		}
	}
	return result
}

// GameFont 读取游戏自带字体。
//
// 原程序用 AddFontResourceEx 载入 plugin/*.font；这里只认 TrueType/OpenType
// 文件头，按文件名排序取第一个能读的。
func (v *Vfs) GameFont() ([]byte, string, bool) {
	return gamePluginFont(v.root)
}

// gamePluginFont 是 GameFont 的实现。
func gamePluginFont(root string) ([]byte, string, bool) {
	items, err := os.ReadDir(filepath.Join(root, "plugin"))
	if err != nil {
		return nil, "", false
	}
	paths := make([]string, 0, 4)
	for _, item := range items {
		if item.IsDir() || !strings.EqualFold(filepath.Ext(item.Name()), ".font") {
			continue
		}
		paths = append(paths, filepath.Join(root, "plugin", item.Name()))
	}
	sort.Strings(paths)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		sfnt := len(data) > 12 && (string(data[:4]) == "\x00\x01\x00\x00" ||
			string(data[:4]) == "OTTO" ||
			string(data[:4]) == "true" ||
			string(data[:4]) == "ttcf")
		if !sfnt {
			continue
		}
		name := filepath.Base(path)
		return data, "plugin/" + name, true
	}
	return nil, "", false
}

// OverrideFont 读取 override 里的字体。
func (v *Vfs) OverrideFont() ([]byte, string, bool) {
	if v.override == nil {
		return nil, "", false
	}
	for _, key := range []string{"fonts/default.ttf", "fonts/default.otf"} {
		path, ok := v.override.PathByKey(key)
		if !ok {
			continue
		}
		if data, err := os.ReadFile(path); err == nil {
			return data, key, true
		}
	}
	return nil, "", false
}

// Close 释放所有归档与 MYS 句柄。
//
// Go 没有 Rust 的 Drop；调用方在 VFS 不再使用时必须调用。
func (v *Vfs) Close() error {
	var first error
	record := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	v.archivesMu.Lock()
	for group, entry := range v.archives {
		if entry.archive != nil {
			record(entry.archive.Close())
		}
		delete(v.archives, group)
	}
	v.archivesMu.Unlock()
	for _, layers := range v.patches {
		for _, archive := range layers {
			record(archive.Close())
		}
	}
	v.patches = nil
	for _, layers := range v.translations {
		for _, archive := range layers {
			record(archive.Close())
		}
	}
	v.translations = nil
	if v.localization != nil {
		record(v.localization.Close())
		v.localization = nil
	}
	return first
}

// BytesHaveEditionLines 判断字节流行首是否有 [e] 或 [j]。
//
// 原程序只认这两个版本标记；窗口长度为 3，且要求位于行首。
func BytesHaveEditionLines(data []byte) bool {
	for i := 0; i+2 < len(data); i++ {
		if data[i] == '[' && data[i+2] == ']' &&
			(data[i+1] == 'e' || data[i+1] == 'j') &&
			(i == 0 || data[i-1] == '\n') {
			return true
		}
	}
	return false
}
