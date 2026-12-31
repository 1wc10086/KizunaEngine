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
)

// 文本编码统一入口（对应参考 yu-engine/src/patch.rs）。
//
// 补丁路线由**用户显式选择**，不靠产物特判保证正确性：
//
//   - PatchOriginal：原版 CP932；
//   - PatchGBK：全局 GBK（官方 `_chs` 换首字节表同构）；
//   - PatchBig5：全局 Big5 / CP950（繁中旧作与部分汉化补丁）；
//   - PatchTunnel：CP932 + `sjis_ext.bin` 隧道表。
//
// 另有与编码正交的**补丁字体**路线（PatchFont）：部分汉化补丁把中文写成
// 合法 CP932 的「载体字」，再随包提供重映射字体（`hook.ini` 的
// `[FONT] FONTFILENAME`；FONTCHANGER 同型）。字体不是换编码，必须把全部
// FONT 请求替换成该字体才成立，因此由引擎在启动时强制注入。
//
// PatchAuto 是便利值：只在宿主没给类型时按产物识别（codecs.json → 隧道 →
// YURIS_TOOLS 签名），识别结果在 evidence 里标注来源，不参与正确性保证。
//
// 各宿主（桌面/serve/Android）共用这套类型 + PatchSelection，只负责把
// 用户选择/codecs.json 传进来。

// PatchKind 是文本编码路线（用户可选；跨平台统一）。
type PatchKind int

const (
	// PatchAuto 是便捷识别：仅在宿主未指定时使用，结果不作为正确性保证。
	PatchAuto PatchKind = iota
	// PatchOriginal 是原版 CP932。
	PatchOriginal
	// PatchGBK 是全局 GBK（官方 `_chs` 同构）。
	PatchGBK
	// PatchBig5 是全局 Big5 / CP950（繁中；港台旧作与部分汉化补丁）。
	//
	// 与 GBK 同构：换掉整包文本的编码，路径/文件名仍按 CP932（官方引擎的
	// 资源命名从未随汉化改变）。**不参与 Auto 识别** —— cp950 与 cp936 前导
	// 区间重叠，只能由用户/宿主显式指定。
	PatchBig5
	// PatchTunnel 是 CP932 + SJIS 隧道表（`sjis_ext.bin`）。
	PatchTunnel
	PatchCP949
	PatchCP1252
	PatchUTF8
)

// AsStr 返回稳定名字（trace/日志口径）。
func (k PatchKind) AsStr() string {
	switch k {
	case PatchOriginal:
		return "original"
	case PatchGBK:
		return "gbk"
	case PatchBig5:
		return "big5"
	case PatchTunnel:
		return "tunnel"
	case PatchCP949:
		return "cp949"
	case PatchCP1252:
		return "cp1252"
	case PatchUTF8:
		return "utf8"
	default:
		return "auto"
	}
}

// String 是 AsStr 的别名（fmt 接口用）。
func (k PatchKind) String() string { return k.AsStr() }

// ParsePatchKind 解析宿主/CLI 值。
//
// `auto|original|gbk|big5|tunnel`；`cp932`/`off`/`none`/`sjis`/`shift_jis` 等同
// original。全平台唯一一份（CLI `--patch`、serve、Android `run-config.json`
// 的 `patch` 键共用）。
func ParsePatchKind(value string) (PatchKind, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "auto":
		return PatchAuto, true
	case "original", "off", "none", "cp932", "sjis", "shift_jis":
		return PatchOriginal, true
	case "":
		// 空串 = 未给 `--patch`（CLI 默认），按原版处理。参考实现的 `parse`
		// 把空串当未知，但 Go 侧 CLI 没有「必须给值」的入口，故在此收敛为
		// original —— 语义等价于「不选补丁」，且不会让默认启动失败。
		return PatchOriginal, true
	case "gbk", "cp936", "gb2312":
		return PatchGBK, true
	case "big5", "cp950", "big-5":
		return PatchBig5, true
	case "cp949", "uhc", "euc-kr", "euckr", "windows-949":
		return PatchCP949, true
	case "cp1252", "windows-1252", "windows1252":
		return PatchCP1252, true
	case "utf8", "utf-8":
		return PatchUTF8, true
	case "tunnel", "sjis_ext":
		return PatchTunnel, true
	}
	return PatchAuto, false
}

// ParsePatchKindError 是 ParsePatchKind 的 error 形态（宿主输入入口用）。
func ParsePatchKindError(value string) (PatchKind, error) {
	kind, ok := ParsePatchKind(value)
	if !ok {
		return PatchAuto, diagErrorf("未知补丁类型 `%s`;可用:auto | original | gbk | big5 | cp949 | cp1252 | utf8 | tunnel",
			strings.TrimSpace(value))
	}
	return kind, nil
}

// diagErrorf 把诊断转成 error（取补丁路线是宿主输入路径，签名给 error 更自然）。
func diagErrorf(format string, args ...any) error {
	d := diag.WithDetail(diag.Recoverable(diag.CodeCodecName, diag.BoundaryFormat), format, args...)
	return errorString(d.Error())
}

// PatchSource 是补丁配置的来源（日志/诊断用，便于判断「为什么是这个编码」）。
type PatchSource int

const (
	// PatchSourceCLI 是宿主/CLI 显式指定。
	PatchSourceCLI PatchSource = iota
	// PatchSourceManifest 是游戏根 `codecs.json`。
	PatchSourceManifest
	// PatchSourceHeuristic 是产物签名启发式（PatchAuto 命中）。
	PatchSourceHeuristic
	// PatchSourceDefault 是没有任何补丁产物，按原版。
	PatchSourceDefault
)

// AsStr 返回稳定名字。
func (s PatchSource) AsStr() string {
	switch s {
	case PatchSourceCLI:
		return "cli"
	case PatchSourceManifest:
		return "manifest"
	case PatchSourceHeuristic:
		return "heuristic"
	default:
		return "default"
	}
}

// String 是 AsStr 的别名（fmt 接口用）。
func (s PatchSource) String() string { return s.AsStr() }

// PatchFont 是补丁自带的重映射字体（`hook.ini` + FONTCHANGER 同型）。
//
// 这类补丁的正文是**合法 CP932 的载体字**（例如 `髮` 承载 `咚`），只有随包的
// ttf 把载体码位映射到目标字形时才读得通。引擎必须像 FONTCHANGER 一样**替换
// 全部字体**，只设默认字体会让脚本显式点名字体/按 `FONT NO` 选字体的文本
// 继续用错字形。
type PatchFont struct {
	// Path 是已解析的字体文件绝对/相对工程根路径（存在性已在检测时确认）。
	Path string
	// DeclaredName 是 `hook.ini` 的 `[FONT] FONTNAME`（仅诊断；真实 family
	// 由字体字节解析）。
	DeclaredName string
	// HasDeclaredName 区分「未声明」与「声明为空串」（后者不可能，但保留
	// 契约不受空串污染）。
	HasDeclaredName bool
	// Source 是检测证据（进 profile.evidence）。
	Source string
}

// PatchFontMaxBytes 是字体单文件上限（与 CLI `--font` 同口径）。
const PatchFontMaxBytes = 64 << 20

// PatchFontMAXBytes 是 PatchFontMaxBytes 的导出别名（对应参考 `PatchFont::MAX_BYTES`）。
const PatchFontMAXBytes = PatchFontMaxBytes

// Load 读取字体字节（空文件/超大文件显式报错，不静默降级）。
func (f PatchFont) Load() ([]byte, diag.Diag) {
	return readPatchDisk(f.Path, PatchFontMaxBytes, false)
}

func readPatchDisk(path string, limit int64, allowEmpty bool) ([]byte, diag.Diag) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, diag.WithDetail(diag.Recoverable(diag.CodeSaveIO, diag.BoundaryPlatform),
			"读补丁文件 %s 失败: %v", path, err)
	}
	if !info.Mode().IsRegular() || info.Size() > limit || !allowEmpty && info.Size() == 0 {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryPlatform),
			"补丁文件 %s 不是有效文件或大小超限（上限 %d 字节）", path, limit)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, diag.WithDetail(diag.Recoverable(diag.CodeSaveIO, diag.BoundaryPlatform),
			"读补丁文件 %s 失败: %v", path, err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, diag.WithDetail(diag.Recoverable(diag.CodeSaveIO, diag.BoundaryPlatform),
			"读补丁文件 %s 失败: %v", path, err)
	}
	if int64(len(data)) > limit || !allowEmpty && len(data) == 0 {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryPlatform),
			"补丁文件 %s 在读取时大小无效", path)
	}
	return data, diag.Diag{}
}

// PatchProfile 是最终生效的补丁配置（所有宿主共用）。
type PatchProfile struct {
	// Kind 是实际生效的路线（不会是 PatchAuto）。
	Kind PatchKind
	// Execution 是执行层全局 codec（官方汉化版 = 全局 GBK）。
	Execution format.Codec
	// TextDefault 是显示层 codec（全局；官方 CHS 同构）。
	TextDefault format.Codec
	// Name 是路径/文件名 codec。
	Name format.Codec
	// Tunnel 是隧道表（Kind == PatchTunnel 时非空）。
	Tunnel *format.TunnelTable
	// Font 是补丁自带的重映射字体（FONTCHANGER 同型；与编码路线正交）。
	Font *PatchFont
	// Source 是决策来源。
	Source PatchSource
	// Evidence 是识别证据（供日志/诊断）。
	Evidence []string
}

// DefaultPatchProfile 是原版配置（全 CP932，无隧道/字体）。
func DefaultPatchProfile() PatchProfile {
	return PatchProfile{
		Kind:        PatchOriginal,
		Execution:   format.CodecCp932,
		TextDefault: format.CodecCp932,
		Name:        format.CodecCp932,
		Source:      PatchSourceDefault,
	}
}

// Codecs 返回三域 codec 配置（script/text/name 分开）。
func (p PatchProfile) Codecs() format.CodecConfig {
	return format.CodecConfig{Script: p.Execution, Text: p.TextDefault, Name: p.Name}
}

// Display 返回显示层配置：全局 codec + 隧道（与官方 CHS 同构，不逐文件区分）。
//
// 这一步是 tunnel 路线真正「生效」的地方：调用方拿 DisplayConfig 建文本边界，
// 否则隧道表只存在于 profile 里、显示层仍按纯 CP932 解，补丁文本会整段乱码。
func (p PatchProfile) Display() format.DisplayConfig {
	return format.DisplayConfig{Default: p.TextDefault, Tunnel: p.Tunnel}
}

// Summary 是单行摘要（日志/诊断）。
func (p PatchProfile) Summary() string {
	tunnel := "false"
	if p.Tunnel != nil && !p.Tunnel.IsEmpty() {
		tunnel = "true"
	}
	font := "-"
	if p.Font != nil {
		font = p.Font.Path
	}
	return "kind=" + p.Kind.AsStr() +
		" source=" + p.Source.AsStr() +
		" execution=" + p.Execution.String() +
		" text=" + p.TextDefault.String() +
		" name=" + p.Name.String() +
		" tunnel=" + tunnel +
		" font=" + font
}

// PatchSelection 是启动时的补丁选择（跨平台统一入口；宿主只负责传用户选择）。
type PatchSelection struct {
	Kind PatchKind
}

// NewPatchSelection 构造选择。
func NewPatchSelection(kind PatchKind) PatchSelection { return PatchSelection{Kind: kind} }

// ParsePatchSelection 解析宿主/CLI 值（`auto|original|gbk|big5|tunnel`）。
func ParsePatchSelection(value string) (PatchSelection, error) {
	kind, err := ParsePatchKindError(value)
	if err != nil {
		return PatchSelection{Kind: PatchAuto}, err
	}
	return PatchSelection{Kind: kind}, nil
}

// Profile 解析为最终 profile。
//
//   - 显式 `original`/`gbk`/`big5`/`tunnel`：直接采用，不读产物签名；
//   - `auto`：`codecs.json` 优先，其次隧道，其次 YURIS_TOOLS 签名；
//   - 什么都没有：`original` + PatchSourceDefault。
//
// 所有路线都附带补丁字体检测（编码与字体正交；`hook.ini` 存在才命中）。
func (s PatchSelection) Profile(project *Project) (PatchProfile, diag.Diag) {
	if project == nil && s.Kind == PatchAuto {
		return DefaultPatchProfile(), diag.Diag{}
	}
	root := ""
	if project != nil {
		root = project.Root()
	}
	return s.profile(root, projectPatchReader(project))
}

// MountedProfile reads the same overlay as boot, without reopening archives.
func (s PatchSelection) MountedProfile(root string, src vfs.DataSource) (PatchProfile, diag.Diag) {
	return s.profile(root, func(name string, limit int) ([]byte, bool, diag.Diag) {
		return readPatchFile(src, name, limit)
	})
}

func (s PatchSelection) profile(root string, read patchReader) (PatchProfile, diag.Diag) {
	if s.Kind == PatchAuto {
		return detectPatch(root, read)
	}
	profile := DefaultPatchProfile()
	profile.Kind, profile.Source = s.Kind, PatchSourceCLI
	profile.Evidence = []string{"explicit: " + s.Kind.AsStr()}
	if s.Kind == PatchTunnel {
		tunnel, d := readTunnel(read, "")
		if d.Code != "" {
			return PatchProfile{}, d
		}
		if tunnel == nil {
			return PatchProfile{}, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryFormat),
				"补丁类型 tunnel 需要游戏根的 sjis_ext.bin(未找到)")
		}
		profile.Tunnel = tunnel
	} else {
		profile.Execution = PatchCodecOfRoute(s.Kind)
		profile.TextDefault = profile.Execution
	}
	return withDetectedPatchFont(profile, root)
}

// DetectPatch 是 PatchAuto 的启发式识别（便利，不作为正确性保证）。
//
// 顺序：`codecs.json` → `sjis_ext.bin` → YURIS_TOOLS 产物签名 → 原版。
// 编码路线之外始终附带补丁字体检测（与编码正交）。
func DetectPatch(project *Project) (PatchProfile, diag.Diag) {
	if project == nil {
		return DefaultPatchProfile(), diag.Diag{}
	}
	return detectPatch(project.Root(), projectPatchReader(project))
}

// DetectMountedPatch uses the same overlay order as the scripts. Reopening a
// project for each manifest/tunnel read would repeat indexing and mmap shared
// archives while the session already owns a mounted source.
func DetectMountedPatch(root string, src vfs.DataSource) (PatchProfile, diag.Diag) {
	return NewPatchSelection(PatchAuto).MountedProfile(root, src)
}

type patchReader func(name string, limit int) ([]byte, bool, diag.Diag)

func detectPatch(root string, read patchReader) (PatchProfile, diag.Diag) {
	profile, d := detectRoute(root, read)
	if d.Code != "" {
		return PatchProfile{}, d
	}
	return withDetectedPatchFont(profile, root)
}

func withDetectedPatchFont(profile PatchProfile, root string) (PatchProfile, diag.Diag) {
	font, d := DetectPatchFontIn(root)
	if d.Code != "" {
		return PatchProfile{}, d
	}
	if font != nil {
		profile.Evidence = append(profile.Evidence, font.Source)
		profile.Font = font
	}
	return profile, diag.Diag{}
}

func detectRoute(root string, read patchReader) (PatchProfile, diag.Diag) {
	if profile, ok, d := readManifest(read); d.Code != "" {
		return PatchProfile{}, d
	} else if ok {
		return profile, diag.Diag{}
	}

	if tunnel, d := readTunnel(read, ""); d.Code != "" {
		return PatchProfile{}, d
	} else if tunnel != nil {
		profile := DefaultPatchProfile()
		profile.Kind = PatchTunnel
		profile.Tunnel = tunnel
		profile.Source = PatchSourceHeuristic
		profile.Evidence = []string{"heuristic: sjis_ext.bin"}
		return profile, diag.Diag{}
	}

	if hasYurisToolsSignature(root) {
		profile := DefaultPatchProfile()
		profile.Kind = PatchGBK
		profile.Execution, profile.TextDefault = format.CodecGbk, format.CodecGbk
		profile.Name = format.CodecCp932
		profile.Source = PatchSourceHeuristic
		profile.Evidence = []string{
			"heuristic: YURIS_TOOLS signature (MyDll PDB/import); " +
				"prefer explicit --patch gbk for correctness",
		}
		return profile, diag.Diag{}
	}

	return DefaultPatchProfile(), diag.Diag{}
}

// DescribePatch 是只读工具：打印识别结果。
func DescribePatch(project *Project) (string, diag.Diag) {
	profile, d := DetectPatch(project)
	if d.Code != "" {
		return "", d
	}
	return profile.Summary() + " evidence=" + strings.Join(profile.Evidence, ", "), diag.Diag{}
}

// hookFont 是 `hook.ini` 的字体声明（只取与补丁字体有关的两个键）。
type hookFont struct {
	// Name 是 `[FONT] FONTNAME`（诊断用；真实 family 以字体字节为准）。
	Name    string
	HasName bool
	// File 是 `[FONT] FONTFILENAME`（相对 `hook.ini` 所在目录或游戏根）。
	File    string
	HasFile bool
}

// hookINIMaxBytes 是 `hook.ini` 上限（补丁配置是纯文本）。
const hookINIMaxBytes = 256 << 10

// DetectPatchFont 检测补丁自带的重映射字体。
//
// 触发条件 = 游戏根（或开发布局的 `data/`）存在 `hook.ini`，且
// `[FONT] FONTFILENAME` 非空。字体文件按以下顺序查找：
// `hook.ini` 同目录 → 同目录 `fonts/` → 游戏根 → 游戏根 `fonts/`。
//
// 声明了字体却找不到时**显式报错**（不静默降级成「普通字体渲染」，否则
// 用户只会看到「一部分乱码」而不知道补丁字体没装上）。
func DetectPatchFont(project *Project) (*PatchFont, diag.Diag) {
	if project == nil {
		return nil, diag.Diag{}
	}
	return DetectPatchFontIn(project.Root())
}

// DetectPatchFontIn 与 DetectPatchFont 相同，但直接收游戏根路径。
func DetectPatchFontIn(root string) (*PatchFont, diag.Diag) {
	if root == "" {
		return nil, diag.Diag{}
	}
	hook := findHookIni(root)
	if hook == "" || !insidePatchRoot(root, hook) {
		return nil, diag.Diag{}
	}
	data, d := readPatchDisk(hook, hookINIMaxBytes, true)
	if d.Code != "" {
		return nil, d
	}
	parsed := parseHookFont(data)
	if !parsed.HasFile || strings.TrimSpace(parsed.File) == "" {
		// hook.ini 只做窗口改名/文本替换时没有字体声明：正常，不是字体补丁。
		return nil, diag.Diag{}
	}
	file := strings.TrimSpace(parsed.File)
	// 补丁作者常按 Windows 习惯写 `fonts\foo.ttf`；统一成 `/` 再 join。
	relative := strings.ReplaceAll(file, "\\", "/")
	if strings.HasPrefix(relative, "/") || strings.Contains(relative, ":") {
		return nil, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryPlatform),
			"补丁字体必须位于游戏目录: %q", file)
	}
	hookDir := filepath.Dir(hook)
	// `hook.ini` 没有父目录时（相对路径 "hook.ini"），按游戏根处理。
	if hookDir == "" || hookDir == "." {
		hookDir = root
	}
	var candidates []string
	seen := map[string]bool{}
	for _, base := range []string{
		hookDir,
		filepath.Join(hookDir, "fonts"),
		root,
		filepath.Join(root, "fonts"),
	} {
		candidate := filepath.Join(base, relative)
		if seen[candidate] {
			continue
		}
		seen[candidate] = true
		candidates = append(candidates, candidate)
	}
	var path string
	for _, candidate := range candidates {
		if insidePatchRoot(root, candidate) && fileExists(candidate) {
			path = candidate
			break
		}
	}
	if path == "" {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryPlatform),
			"补丁 %s 声明了字体 `%s`,但找不到文件(已查找: %s);请把字体与 hook.ini 一起放进游戏根",
			hook, file, strings.Join(candidates, ", "))
	}
	meta, err := os.Stat(path)
	if err != nil {
		return nil, diag.WithDetail(diag.Recoverable(diag.CodeSaveIO, diag.BoundaryPlatform),
			"读补丁字体 %s 失败: %v", path, err)
	}
	if meta.Size() == 0 {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryPlatform),
			"补丁字体 %s 是空文件", path)
	}
	if meta.Size() > PatchFontMaxBytes {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryPlatform),
			"补丁字体 %s 超过 %dMiB", path, PatchFontMaxBytes/(1024*1024))
	}
	source := "hook.ini: FONTFILENAME=" + file
	if parsed.HasName {
		source += " FONTNAME=" + parsed.Name
	}
	return &PatchFont{
		Path:            path,
		DeclaredName:    parsed.Name,
		HasDeclaredName: parsed.HasName,
		Source:          source,
	}, diag.Diag{}
}

// insidePatchRoot checks the resolved file rather than just cleaning the
// declared name. A game-provided hook must not read a font through a link to
// a different directory on the host.
func insidePatchRoot(root, file string) bool {
	r, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	f, err := filepath.EvalSymlinks(file)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(r, f)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// findHookIni 在 root 与开发布局 root/data 下找 `hook.ini`（文件名大小写不敏感）。
//
// 返回空串表示没有。
func findHookIni(root string) string {
	for _, dir := range []string{root, filepath.Join(root, "data")} {
		direct := filepath.Join(dir, "hook.ini")
		if fileExists(direct) {
			return direct
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var hits []string
		for _, e := range entries {
			if e.IsDir() || !strings.EqualFold(e.Name(), "hook.ini") {
				continue
			}
			hits = append(hits, filepath.Join(dir, e.Name()))
		}
		if len(hits) == 0 {
			continue
		}
		// 大小写不敏感命中多个同名文件（Windows 不可能，其它平台可以造出来）：
		// 排序取第一个，保证同一目录在任意文件系统上结果一致。
		sort.Strings(hits)
		return hits[0]
	}
	return ""
}

// parseHookFont 解析 `hook.ini`，只保留 `[FONT]` 段的 `FONTNAME` / `FONTFILENAME`。
//
// 键与段名大小写不敏感；`#`/`;` 行注释；容忍 UTF-8 BOM 与 CRLF。
func parseHookFont(data []byte) hookFont {
	var out hookFont
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		data = data[3:]
	}
	// 用 string 而不是 UTF-8 校验：补丁 ini 可能带 CP932 注释，lossy 化不能
	// 让整份配置失效（键值本身是 ASCII）。
	text := strings.ToValidUTF8(string(data), "\uFFFD")
	section := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		if section != "font" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(strings.TrimSpace(value))
		if len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') ||
			(value[0] == '\'' && value[len(value)-1] == '\'')) {
			value = strings.TrimSpace(value[1 : len(value)-1])
		}
		if value == "" {
			continue
		}
		switch key {
		case "fontname":
			out.Name, out.HasName = value, true
		case "fontfilename":
			out.File, out.HasFile = value, true
		}
	}
	return out
}

// readManifest 从 `codecs.json` 读取显式 profile。
//
// 只认 `default{script,text,name}` 与可选 `tunnel{path}`；逐文件/逐载荷配置
// 已删除（与官方 CHS 同构：整包一个编码）。
func readManifest(read patchReader) (PatchProfile, bool, diag.Diag) {
	data, ok, d := read("codecs.json", 256<<10)
	if d.Code != "" || !ok {
		return PatchProfile{}, false, d
	}
	text := strings.ToValidUTF8(string(data), "\uFFFD")
	if !utf8Valid(data) {
		return PatchProfile{}, false, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryFormat),
			"codecs.json 不是 UTF-8")
	}
	value, err := parseJSONValue(text)
	if err != nil {
		return PatchProfile{}, false, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryFormat),
			"codecs.json 解析失败: %v", err)
	}
	object, ok := value.AsObject()
	if !ok {
		return PatchProfile{}, false, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryFormat),
			"codecs.json 顶层必须是对象")
	}

	profile := DefaultPatchProfile()
	profile.Kind = PatchGBK
	profile.Source = PatchSourceManifest
	profile.Evidence = []string{"manifest: codecs.json"}
	if def, ok := object["default"]; ok {
		cfg, d := parseCodecObject(def)
		if d.Code != "" {
			return PatchProfile{}, false, d
		}
		switch cfg.Script {
		case format.CodecBig5:
			profile.Kind = PatchBig5
		case format.CodecCp949:
			profile.Kind = PatchCP949
		case format.CodecCp1252:
			profile.Kind = PatchCP1252
		case format.CodecUTF8:
			profile.Kind = PatchUTF8
		}
		profile.Execution, profile.TextDefault, profile.Name = cfg.Script, cfg.Text, cfg.Name
	}
	// 三域全是 CP932 = 原版声明。
	if profile.Execution == format.CodecCp932 && profile.TextDefault == format.CodecCp932 &&
		profile.Name == format.CodecCp932 {
		if _, hasTunnel := object["tunnel"]; !hasTunnel {
			profile.Kind = PatchOriginal
		}
	}
	if tunnelValue, ok := object["tunnel"]; ok {
		obj, ok := tunnelValue.AsObject()
		if !ok {
			return PatchProfile{}, false, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryFormat),
				"codecs.json `tunnel` 必须是对象")
		}
		pathValue, ok := obj["path"]
		if !ok {
			return PatchProfile{}, false, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryFormat),
				"codecs.json tunnel.path 缺失")
		}
		path, ok := pathValue.AsStr()
		if !ok {
			return PatchProfile{}, false, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryFormat),
				"codecs.json tunnel.path 不是字符串")
		}
		table, d := readTunnel(read, path)
		if d.Code != "" {
			return PatchProfile{}, false, d
		}
		if table == nil {
			return PatchProfile{}, false, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryFormat),
				"tunnel 表不存在: %s", path)
		}
		profile.Tunnel = table
		profile.Kind = PatchTunnel
		profile.Execution, profile.TextDefault = format.CodecCp932, format.CodecCp932
	}
	return profile, true, diag.Diag{}
}

// parseCodecObject 解析 codec 配置项（三域名字都是字符串）。
func parseCodecObject(value JSONValue) (format.CodecConfig, diag.Diag) {
	object, ok := value.AsObject()
	if !ok {
		return format.CodecConfig{}, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryFormat),
			"codec 配置项必须是对象")
	}
	cfg := format.DefaultCodecConfig()
	// 键序稳定（BTreeMap 语义由 JSONValue 保证），错误文案因此可复现。
	for _, key := range sortedObjectKeys(object) {
		field := object[key]
		name, ok := field.AsStr()
		if !ok {
			return format.CodecConfig{}, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryFormat),
				"codec 字段 `%s` 必须是字符串", key)
		}
		codec, d := format.CodecFromName(strings.TrimSpace(name))
		if d.Code != "" {
			return format.CodecConfig{}, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryFormat),
				"codec 字段 `%s` 非法: %s", key, d.Error())
		}
		switch key {
		case "script":
			cfg.Script = codec
		case "text":
			cfg.Text = codec
		case "name":
			cfg.Name = codec
		}
	}
	return cfg, diag.Diag{}
}

// sortedObjectKeys 返回对象键的字典序（deterministic 诊断文案）。
func sortedObjectKeys(object map[string]JSONValue) []string {
	keys := make([]string, 0, len(object))
	for k := range object {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// hasYurisToolsSignature 是 `YURIS_TOOLS` 的字体验证 DLL 签名：PDB 路径或导入名。
func hasYurisToolsSignature(root string) bool {
	if root == "" {
		return false
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	needles := [][]byte{[]byte(`yuris_tools\ChangeFont`), []byte("MyDll.pdb")}
	for _, e := range entries {
		if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".dll" && ext != ".exe" {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
			continue
		}
		data, d := readPatchDisk(filepath.Join(root, e.Name()), 16<<20, true)
		if d.Code != "" {
			continue
		}
		for _, needle := range needles {
			if bytes.Contains(data, needle) {
				return true
			}
		}
	}
	return false
}

// readTunnel 读隧道表（默认 `sjis_ext.bin`；path 非空时按 path）。
//
// 返回 nil 表示文件不存在（不是错误）；存在但解析失败才是诊断。
func readTunnel(read patchReader, path string) (*format.TunnelTable, diag.Diag) {
	name := path
	if name == "" {
		name = "sjis_ext.bin"
	}
	data, ok, d := read(name, 1<<20)
	if d.Code != "" || !ok {
		return nil, d
	}
	table, td := format.ParseTunnelTable(data)
	if td.Code != "" {
		return nil, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryFormat),
			"解析 %s 失败: %s", name, td.Error())
	}
	if table.IsEmpty() {
		// 空表 = 没有隧道语义（补丁作者做了空表占位）。按「不存在」处理，
		// 否则 tunnel 路线会在显示层挂上一张查不到任何码点的表。
		return nil, diag.Diag{}
	}
	return table, diag.Diag{}
}

// readPatchFile uses only relative VFS names, including a manifest's tunnel
// path. Read at most limit+1 bytes from loose files to detect an oversized file.
func readPatchFile(src vfs.DataSource, name string, limit int) ([]byte, bool, diag.Diag) {
	if src == nil {
		return nil, false, diag.Diag{}
	}
	if name == "" || filepath.IsAbs(name) || strings.HasPrefix(name, "\\") || strings.Contains(name, ":") {
		return nil, false, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryData),
			"补丁路径必须相对于工程: %q", name)
	}
	key, d := vfs.NewLookupKey([]byte(name), CODEC)
	if d.Code != "" {
		return nil, false, d
	}
	data, d := src.OpenPrefix(key, limit+1)
	if d.IsMissing() {
		return nil, false, diag.Diag{}
	}
	if d.Code != "" {
		return nil, false, d
	}
	if len(data) > limit {
		return nil, false, diag.WithDetail(diag.Recoverable(diag.CodeCodecInvalid, diag.BoundaryData),
			"补丁文件 %q 超过 %d 字节", name, limit)
	}
	return data, true, diag.Diag{}
}

func projectPatchReader(project *Project) patchReader {
	return func(name string, limit int) ([]byte, bool, diag.Diag) {
		if project == nil {
			return nil, false, diag.Diag{}
		}
		if src, d := project.OpenSource(); d.Code == "" {
			defer CloseSource(src)
			data, ok, d := readPatchFile(src, name, limit)
			if ok || d.Code != "" {
				// A YPF read can refer directly to the mapping we are closing.
				return append([]byte(nil), data...), ok, d
			}
		}
		aux, d := project.OpenAux()
		if d.Code != "" {
			return nil, false, d
		}
		defer CloseSource(aux)
		return readPatchFile(aux, name, limit)
	}
}

// PatchCodecOfRoute 返回路线使用的编码（供旧调用点按态度取 codec）。
func PatchCodecOfRoute(kind PatchKind) format.Codec {
	switch kind {
	case PatchGBK:
		return format.CodecGbk
	case PatchBig5:
		return format.CodecBig5
	case PatchCP949:
		return format.CodecCp949
	case PatchCP1252:
		return format.CodecCp1252
	case PatchUTF8:
		return format.CodecUTF8
	default:
		// original / tunnel 都是 CP932（tunnel 用查表追加码点）。
		return format.CodecCp932
	}
}
