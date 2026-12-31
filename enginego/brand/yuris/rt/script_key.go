package rt

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/vfs"
)

// 脚本 XOR 密钥解析（YSTB），对应参考 yu-engine/src/keys.rs。
//
// 引擎的密钥 = `CRC32(字符串)` 按**大端**落进内存（`yu-format::key`：
// 默认 `CRC32("Yu-ris") = 0xD36FAC96` → 字节 `D3 6F AC 96`）；商业作品可以
// 换掉这个字符串（实测 0.481 商业包 = `CRC32("ClockupDl")`）。所以密钥是
// **每作可变的输入**，不是协议常量。
//
// 取钥路线（照开源实现，不发明新算法）：
//
//	| 来源          | 方法                                                       |
//	| RxYuris       | V5：argsDataSize == 0 → key = 0；否则读 0x20+instIndex+8 处 u32  |
//	| Script-Editor | 逐 12 字节参数窗口取首 dword 当候选，按 size/offset 合理性投票 |
//	| 本仓补充      | 没有开源工具用这条：exe 可打印串的 CRC32 逐个过结构自检       |
//
// 两条静态路线依赖同一事实：**参数窗口的明文里有已知 0 字段**（首窗口
// offset = 0，或窗口首 dword = 0），因此密文直接暴露密钥。候选再用结构自检
// 确认（`Σ argc × 12 == s2`、`opcode < 命令数`，与 ystb 的 decrypt 同判据）。

const (
	// maxSampleBytes 是参与取钥的最大脚本大小（超过的不取，避免读整个 Graphics）。
	maxSampleBytes = 4 << 20
	// maxSamples 是参与投票的样本数上限（Script-Editor 用 8；我们按大小取前 4）。
	maxSamples = 4
	// maxWindowSize 是脚本-编辑器投票的窗口接受上限（其 _guess_v5_key 原文常量）。
	maxWindowSize = 4096
	// maxExeBytes 是 exe 扫描的读取上限。
	maxExeBytes = 64 << 20
	// maxTextRun 是 exe 中可打印串截断长度。
	maxTextRun = 48
	// maxExeRuns 是单个 exe 参与扫描的可打印串条数上限（防御超大 exe）。
	maxExeRuns = 500_000
)

// KeySourceKind 是密钥来源种类（诊断留痕）。
type KeySourceKind int

const (
	// KeyExplicit 是显式指定（`--script-key`）。
	KeyExplicit KeySourceKind = iota
	// KeyRxYurisHeader 是 RxYuris 路线：参数索引区首窗口 offset 字段
	// （明文 0 ⇒ 密文即密钥）。
	KeyRxYurisHeader
	// KeyEditorVote 是 Script-Editor 路线：参数窗口众数投票。
	KeyEditorVote
	// KeyDefault 是协议默认值（CRC32("Yu-ris")）。
	KeyDefault
	// KeyExeScan 是 exe 字面量的 CRC32（工具未用此路线）。
	KeyExeScan
	// KeyV2Probe 是 V2（200 < version < 300）结构自举：候选键逐个过完整 V2 走查。
	//
	// V2 的 RETURNCODE opcode 随 ysc 表变化，因此校验必须带命令表
	// （format.DecryptSegmentsWithTable）。
	KeyV2Probe
)

// String 是稳定短名（日志/JSON 用）。
func (k KeySourceKind) String() string {
	switch k {
	case KeyExplicit:
		return "explicit"
	case KeyRxYurisHeader:
		return "rx-yuris-header"
	case KeyEditorVote:
		return "editor-vote"
	case KeyExeScan:
		return "exe-scan"
	case KeyV2Probe:
		return "v2-probe"
	default:
		return "default"
	}
}

// ScriptKeySource 是旧名（保留给既有调用点，语义等同 KeySourceKind）。
type ScriptKeySource = KeySourceKind

// KeySource 是密钥来源（含 ExeScan 的路径/文本、V2Probe 的候选标签）。
type KeySource struct {
	Kind KeySourceKind
	// Path 是 KeyExeScan 命中的 exe 路径。
	Path string
	// Text 是 KeyExeScan 命中的明文字符串（诊断用；可能就是密钥串本身）。
	Text string
	// Label 是 KeyV2Probe 的候选来源标签（zero/legacy-07b4024a/header-0x2c/
	// first-line）。
	Label string
}

// Describe 返回单行描述（日志/报告用）。
//
// 形态与参考实现逐字一致：`rx-yuris:header`、`script-editor:vote`、
// `exe-scan:<文件名>:<文本>`、`v2-probe:<label>`。宿主日志按这些串做 grep，
// 改名会让排障文档失效。
func (s KeySource) Describe() string {
	switch s.Kind {
	case KeyExplicit:
		return "explicit"
	case KeyRxYurisHeader:
		return "rx-yuris:header"
	case KeyEditorVote:
		return "script-editor:vote"
	case KeyExeScan:
		return "exe-scan:" + filepath.Base(s.Path) + ":" + s.Text
	case KeyV2Probe:
		return "v2-probe:" + s.Label
	default:
		return "default"
	}
}

// String 是 Describe 的别名（fmt 接口用）。
func (s KeySource) String() string { return s.Describe() }

// ScriptKey 是已解析的脚本密钥。
type ScriptKey struct {
	Bytes  [4]byte
	Source KeySource
}

// ParseScriptKeyHex 把宿主取值解析成 4 字节密钥。
//
// 接受 8 位十六进制，允许空白/下划线/冒号分隔与 `0x` 前缀
// （`D36FAC96` / `D3 6F AC 96` / `0xD3_6F_AC_96` 等价）。
//
// 全平台唯一一份：CLI `--script-key` 与 Android `run-config.json` 的
// `script_key` 键以前各写一段一模一样的清洗+校验；现在只有这里，
// 两边的可接受写法与错误文案不会再漂移。
func ParseScriptKeyHex(value string) ([4]byte, error) {
	cleaned := make([]byte, 0, len(value))
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '_' || c == ':' {
			continue
		}
		cleaned = append(cleaned, c)
	}
	hex := string(cleaned)
	if strings.HasPrefix(hex, "0x") || strings.HasPrefix(hex, "0X") {
		hex = hex[2:]
	}
	if len(hex) != 8 {
		return [4]byte{}, fmt.Errorf("script_key 需要 8 位十六进制(4 字节),收到 `%s`", value)
	}
	for i := 0; i < 8; i++ {
		if !isHexDigit(hex[i]) {
			return [4]byte{}, fmt.Errorf("script_key 需要 8 位十六进制(4 字节),收到 `%s`", value)
		}
	}
	var key [4]byte
	for i := 0; i < 4; i++ {
		hi := hexVal(hex[i*2])
		lo := hexVal(hex[i*2+1])
		key[i] = hi<<4 | lo
	}
	return key, nil
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func hexVal(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}

// Hex 返回 `D3 6F AC 96` 形式的十六进制（日志用）。
func (k ScriptKey) Hex() string { return hexKey(k.Bytes) }

// HexKey 是密钥字节的 `D3 6F AC 96` 形式（诊断用）。
func HexKey(bytes [4]byte) string { return hexKey(bytes) }

func hexKey(bytes [4]byte) string {
	const digits = "0123456789ABCDEF"
	var buf [11]byte
	for i := 0; i < 4; i++ {
		if i > 0 {
			buf[i*3-1] = ' '
		}
		buf[i*3] = digits[bytes[i]>>4]
		buf[i*3+1] = digits[bytes[i]&0xF]
	}
	return string(buf[:])
}

// keySample 是一个参与取钥的脚本样本。
type keySample struct {
	data    []byte
	version uint32
}

// ystbHeader 是取钥需要的 YSTB 头字段（明文，未解密）。
type ystbHeader struct {
	instIndex int
	argsIndex int
	argsData  uint32
}

func readKeyHeader(data []byte) (ystbHeader, bool) {
	if len(data) < 0x20 || !bytesHavePrefix(data, "YSTB") {
		return ystbHeader{}, false
	}
	return ystbHeader{
		instIndex: int(leU32(data[0x0C:0x10])),
		argsIndex: int(leU32(data[0x10:0x14])),
		argsData:  leU32(data[0x14:0x18]),
	}, true
}

func bytesHavePrefix(data []byte, prefix string) bool {
	if len(data) < len(prefix) {
		return false
	}
	return string(data[:len(prefix)]) == prefix
}

// ResolveScriptKey 解析本工程的脚本密钥（旧入口，保留给会话层）。
//
// commandCount 是 ysc 表的命令条数（用于校验 opcode 是否越界）；0 表示不校验。
// exeDir 用于兜底的 exe 扫描（可为空）。
func ResolveScriptKey(src vfs.DataSource, explicit []byte, commandCount int, exeDir string) ([4]byte, ScriptKeySource, error) {
	if len(explicit) == 4 {
		var k [4]byte
		copy(k[:], explicit)
		return k, KeyExplicit, nil
	}
	samples := loadKeySamplesFromSource(src)
	if len(samples) == 0 {
		// 没有脚本可验：保持默认值（缺表/缺脚本会在 boot 阶段显式报错）。
		return format.DefaultKey, KeyDefault, nil
	}
	// V2 版本带必须走「结构自举 + 唯一性」路线：V5 的 Σargc×12 判据对 V2
	// 不成立（指令头是 6 字节内联，不是 4 字节），用 V5 自检会把正确密钥判失败。
	v2 := 0
	for _, s := range samples {
		if format.IsV2(s.version) {
			v2++
		}
	}
	if v2 > 0 {
		if v2 != len(samples) {
			return format.DefaultKey, KeyDefault, fmt.Errorf(
				"脚本样本混合 V2/V5 版本(%d/%d),无法用同一密钥族裁决", v2, len(samples))
		}
		key, d := resolveV2Key(src, samples)
		if d.Code != "" {
			return format.DefaultKey, KeyDefault, errors.New(d.Error())
		}
		return key.Bytes, key.Source.Kind, nil
	}
	if k, ok := rxYurisKey(samples); ok && validateScriptKey(k, samples, commandCount) {
		return k, KeyRxYurisHeader, nil
	}
	if k, ok := editorVoteKey(samples); ok && validateScriptKey(k, samples, commandCount) {
		return k, KeyEditorVote, nil
	}
	if validateScriptKey(format.DefaultKey, samples, commandCount) {
		return format.DefaultKey, KeyDefault, nil
	}
	if exeDir != "" {
		if k, ok := scanExeKeys(exeDir, samples, commandCount); ok {
			return k, KeyExeScan, nil
		}
	}
	return format.DefaultKey, KeyDefault,
		fmt.Errorf("无法解析脚本密钥:首窗口自举、窗口投票、默认值、exe 扫描都未通过结构自检;" +
			"换钥作品可用 --script-key 显式指定(8 位十六进制)")
}

// ResolveProjectScriptKey 是本工程的取钥入口（对应参考的
// `Project::resolve_script_key`）。
//
// 顺序：显式 → V2 结构自举（版本 200<v<300）或 V5 的 RxYuris 首窗口 →
// Script-Editor 投票 → 默认值 → exe 兜底。每个候选都过结构自检；
// 全部失败显式报错（不静默用错钥启动）。
func (p *Project) ResolveProjectScriptKey(explicit *[4]byte) (*ScriptKey, diag.Diag) {
	if explicit != nil {
		return &ScriptKey{Bytes: *explicit, Source: KeySource{Kind: KeyExplicit}}, diag.Diag{}
	}
	src, d := p.OpenSource()
	if d.Code != "" {
		return nil, d
	}
	// 取钥样本是 mmap 里的切片，必须在函数全部使用完再释放映射；defer 在
	// 所有 return 路径之后执行，正好覆盖这一点。
	defer CloseSource(src)
	samples := loadKeySamplesFromSource(src)
	commandCount, _ := yscCommandInfo(src)
	if len(samples) == 0 {
		return &ScriptKey{Bytes: format.DefaultKey, Source: KeySource{Kind: KeyDefault}}, diag.Diag{}
	}

	v2 := 0
	for _, s := range samples {
		if format.IsV2(s.version) {
			v2++
		}
	}
	if v2 > 0 {
		if v2 != len(samples) {
			return nil, diag.WithDetail(diag.Recoverable(diag.CodeTableIncomplete, diag.BoundaryTable),
				"脚本样本混合 V2/V5 版本(%d/%d),无法用同一密钥族裁决", v2, len(samples))
		}
		key, d := resolveV2Key(src, samples)
		if d.Code != "" {
			return nil, d
		}
		return key, diag.Diag{}
	}

	if k, ok := rxYurisKey(samples); ok && validateScriptKey(k, samples, commandCount) {
		return &ScriptKey{Bytes: k, Source: KeySource{Kind: KeyRxYurisHeader}}, diag.Diag{}
	}
	if k, ok := editorVoteKey(samples); ok && validateScriptKey(k, samples, commandCount) {
		return &ScriptKey{Bytes: k, Source: KeySource{Kind: KeyEditorVote}}, diag.Diag{}
	}
	if validateScriptKey(format.DefaultKey, samples, commandCount) {
		return &ScriptKey{Bytes: format.DefaultKey, Source: KeySource{Kind: KeyDefault}}, diag.Diag{}
	}
	if key, ok := p.scanProjectExeKeys(samples, commandCount); ok {
		return &ScriptKey{Bytes: key.Bytes, Source: key.Source}, diag.Diag{}
	}
	return nil, diag.WithDetail(diag.Recoverable(diag.CodeTableIncomplete, diag.BoundaryTable),
		"无法解析脚本密钥:首窗口自举、窗口投票、默认值、exe 扫描都未通过结构自检;"+
			"换钥作品可用 --script-key 显式指定(8 位十六进制)")
}

// loadKeySamplesFromSource 从 ysbin/ 取前几个不超过上限的脚本文件。
//
// **按大小降序选样本**（不是文件名序）：大脚本窗口多，投票更稳，
// Script-Editor 也按大小挑代表。按名字排会优先拿到 `yst00000.ybn` 这类
// 短小的入口脚本，窗口少 ⇒ 投票噪声大。
func loadKeySamplesFromSource(src vfs.DataSource) []keySample {
	if src == nil {
		return nil
	}
	dir, d := vfs.NewLookupKey([]byte("ysbin"), CODEC)
	if d.Code != "" {
		return nil
	}
	entries, d := src.List(dir)
	if d.Code != "" {
		return nil
	}
	type sized struct {
		name string
		size int64
	}
	var candidates []sized
	for _, e := range entries {
		if !isScriptName(e.Name) {
			continue
		}
		if e.Size <= 0 || e.Size > maxSampleBytes {
			continue
		}
		candidates = append(candidates, sized{name: e.Name, size: e.Size})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].size != candidates[j].size {
			return candidates[i].size > candidates[j].size
		}
		// 同大小按名字稳定排序，保证不同文件系统上取到的样本集合一致。
		return candidates[i].name < candidates[j].name
	})
	if len(candidates) > maxSamples {
		candidates = candidates[:maxSamples]
	}
	out := make([]keySample, 0, len(candidates))
	for _, c := range candidates {
		raw := append([]byte("ysbin/"), []byte(c.name)...)
		key, kd := vfs.NewLookupKey(raw, CODEC)
		if kd.Code != "" {
			continue
		}
		data, od := src.Open(key)
		if od.Code != "" {
			continue
		}
		// 深拷贝：YpfSource 的 Open 返回的是 mmap 视图，数据源关闭后就
		// 失效了。样本要在整轮取钥（含 exe 扫描）期间存活，必须自有字节。
		copied := append([]byte(nil), data...)
		version := uint32(0)
		if len(copied) >= 8 && bytesHavePrefix(copied, "YSTB") {
			version = leU32(copied[4:8])
		}
		out = append(out, keySample{data: copied, version: version})
	}
	return out
}

// isScriptName 报告 `ystNNNNN.ybn`（排除 `yst_list.ybn` 等元数据表）。
//
// 长度必须是 12（yst + 5 位数字 + .ybn），数字段必须全是数字：`yst_list.ybn`
// 长度就不对，`ystABC.ybn` 数字段不是数字，都会被排除。
func isScriptName(name string) bool {
	if len(name) != 12 || !strings.HasPrefix(name, "yst") || !strings.HasSuffix(name, ".ybn") {
		return false
	}
	for i := 3; i < 8; i++ {
		if name[i] < '0' || name[i] > '9' {
			return false
		}
	}
	return true
}

// yscCommandInfo 返回命令表条数与命令表本身。
func yscCommandInfo(src vfs.DataSource) (int, *format.CommandTable) {
	if src == nil {
		return 0, nil
	}
	key, d := vfs.NewLookupKey([]byte("ysbin/ysc.ybn"), CODEC)
	if d.Code != "" {
		return 0, nil
	}
	data, d := src.Open(key)
	if d.Code != "" || len(data) < 12 || !bytesHavePrefix(data, "YSCM") {
		return 0, nil
	}
	count := int(leU32(data[8:12]))
	table, td := format.ParseCommandTable(data, "ysbin/ysc.ybn")
	if td.Code != "" {
		return count, nil
	}
	return count, &table
}

// validateScriptKey 是 V5 密钥的结构自检:用该密钥解密指令区后,
// 每个 opcode 都在命令表内,且 Σ argc × 12 == 参数索引区长度。
func validateScriptKey(key [4]byte, samples []keySample, commandCount int) bool {
	if len(samples) == 0 {
		return false
	}
	for _, s := range samples {
		header, ok := readKeyHeader(s.data)
		if !ok {
			return false
		}
		count := int(leU32(s.data[8:12]))
		if count == 0 || header.instIndex < count*4 || len(s.data) < 0x20+count*4 {
			return false
		}
		sum := 0
		for i := 0; i < count; i++ {
			opcode := s.data[0x20+i*4] ^ key[0]
			argc := int(s.data[0x20+i*4+1] ^ key[1])
			if commandCount > 0 && int(opcode) >= commandCount {
				return false
			}
			sum += argc
		}
		if sum*12 != header.argsIndex {
			return false
		}
	}
	return true
}

// rxYurisKey 是 RxYuris `YSTB_Coder::GetXorKey`（V5 分支）：
// `argsDataSize == 0` → 0；否则读 `0x20 + instIndexSize + 0x8` 的 u32。
func rxYurisKey(samples []keySample) ([4]byte, bool) {
	for _, s := range samples {
		header, ok := readKeyHeader(s.data)
		if !ok {
			continue
		}
		if header.argsData == 0 {
			return [4]byte{}, true
		}
		at := 0x20 + header.instIndex + 8
		if at+4 <= len(s.data) {
			var k [4]byte
			copy(k[:], s.data[at:at+4])
			return k, true
		}
	}
	return [4]byte{}, false
}

// editorVoteKey 是 Script-Editor `_guess_v5_key`：逐窗口把首 dword 当密钥候选，
// 用 `size`/`offset` 的合理性筛选，取众数。
func editorVoteKey(samples []keySample) ([4]byte, bool) {
	votes := map[[4]byte]int{}
	for _, s := range samples {
		header, ok := readKeyHeader(s.data)
		if !ok {
			continue
		}
		argsStart := 0x20 + header.instIndex
		if header.argsIndex == 0 || header.argsIndex%12 != 0 ||
			argsStart+header.argsIndex > len(s.data) {
			continue
		}
		end := argsStart + header.argsIndex
		for at := argsStart; at+12 <= end; at += 12 {
			var key [4]byte
			copy(key[:], s.data[at:at+4])
			kw := leU32(key[:])
			size := leU32(s.data[at+4:at+8]) ^ kw
			offset := leU32(s.data[at+8:at+12]) ^ kw
			if size > 0 && size <= maxWindowSize && offset <= header.argsData &&
				size <= header.argsData-offset {
				votes[key]++
			}
		}
	}
	var best [4]byte
	bestCount := 0
	for k, n := range votes {
		// 计数相同取字典序较小者：map 迭代序随机，不加这一层会让同分场景
		// 在不同运行里拿到不同密钥。
		if n > bestCount || (n == bestCount && bestCount > 0 && lessKey(k, best)) {
			best, bestCount = k, n
		}
	}
	return best, bestCount > 0
}

func lessKey(a, b [4]byte) bool {
	for i := 0; i < 4; i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// leU32 读小端 u32（调用方必须已保证切片长度 ≥ 4）。
//
// 与 format.U32At 同语义；放在这里是因为取钥路径要按偏移反复切片，
// 用定长切片签名能把「读越界」暴露成 panic 而不是静默读短。
func leU32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

// v2Candidate 是 V2 自举的一个候选键 + 来源。
type v2Candidate struct {
	bytes  [4]byte
	source KeySource
}

// resolveV2Key 是 V2（200 < version < 300）密钥结构自举。
//
// 候选（全部过**完整 V2 走查**，不是只看首窗口）：全零、默认 `D3 6F AC 96`、
// 旧键 `07 B4 02 4A`、样本 `+0x2C` 的 u32（RxYuris 路线）、首条指令行号
// 启发式（line ^ 1..=3，行号通常从 1 起）。
//
// **多个候选同时通过 = 不唯一 = 失败**（不猜密钥）。
func resolveV2Key(src vfs.DataSource, samples []keySample) (*ScriptKey, diag.Diag) {
	_, table := yscCommandInfo(src)
	if table == nil {
		return nil, keyFailure("V2 取钥需要 `ysbin/ysc.ybn` 命令表(按名识别 RETURNCODE);表缺失或解析失败")
	}
	var candidates []v2Candidate
	push := func(bytes [4]byte, source KeySource) {
		for _, c := range candidates {
			if c.bytes == bytes {
				return
			}
		}
		candidates = append(candidates, v2Candidate{bytes: bytes, source: source})
	}
	push([4]byte{}, KeySource{Kind: KeyV2Probe, Label: "zero"})
	push(format.DefaultKey, KeySource{Kind: KeyDefault})
	push([4]byte{0x07, 0xB4, 0x02, 0x4A}, KeySource{Kind: KeyV2Probe, Label: "legacy-07b4024a"})
	if len(samples) > 0 {
		data := samples[0].data
		if len(data) >= 0x30 {
			push([4]byte{data[0x2C], data[0x2D], data[0x2E], data[0x2F]},
				KeySource{Kind: KeyV2Probe, Label: "header-0x2c"})
		}
		// 首条指令头 +0x20：op, argc, line(u32 @ +0x22)。
		if len(data) >= 0x26 {
			lineCipher := leU32(data[0x22:0x26])
			for line := uint32(1); line <= 3; line++ {
				var k [4]byte
				v := lineCipher ^ line
				// 行号以 **LE 字节序**参与异或：instruction 头的 line 字段本身
				// 就是 LE u32，故 `(lineCipher ^ line).to_le_bytes()` 等价于
				// 解出的四个字节。
				k[0], k[1], k[2], k[3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
				push(k, KeySource{Kind: KeyV2Probe, Label: "first-line"})
			}
		}
	}

	var passed []v2Candidate
	for _, c := range candidates {
		allOK := true
		for _, s := range samples {
			if _, d := format.DecryptSegmentsWithTable(s.data, &c.bytes, table, "key-probe"); d.Code != "" {
				allOK = false
				break
			}
		}
		if allOK {
			passed = append(passed, c)
		}
	}
	switch len(passed) {
	case 1:
		return &ScriptKey{Bytes: passed[0].bytes, Source: passed[0].source}, diag.Diag{}
	case 0:
		return nil, keyFailure(fmt.Sprintf(
			"V2 密钥自举失败:%d 个候选全部未通过结构走查(%s)",
			len(candidates), describeCandidates(candidates)))
	default:
		return nil, keyFailure(fmt.Sprintf(
			"V2 密钥不唯一:%d 个候选同时通过结构走查(%s),拒绝猜测",
			len(passed), describeCandidates(passed)))
	}
}

// keyFailure 把取钥失败包装成表边界诊断（与会话层的 boot 失败口径一致）。
func keyFailure(detail string) diag.Diag {
	return diag.WithDetail(diag.Recoverable(diag.CodeTableIncomplete, diag.BoundaryTable), "%s", detail)
}

// describeCandidates 是候选诊断串（hex=来源）。
func describeCandidates(candidates []v2Candidate) string {
	parts := make([]string, 0, len(candidates))
	for _, c := range candidates {
		parts = append(parts, hexKey(c.bytes)+"="+c.source.Describe())
	}
	return strings.Join(parts, ", ")
}

// scanExeKeys 兜底:扫描 exe 里的可打印串,用 CRC32(串) 的大端字节当密钥试。
//
// **本仓库补充,不是工具路线**:YurisKeyFinder 走运行期内存扫描，
// RxYuris / Script-Editor 走数据自举。这里利用「密钥串在 exe 里是明文」
// 这一事实(实测 0.481 商业包的 `ClockupDl`)，把可打印串的 CRC32 逐个过
// 结构自检；只在前面所有路线失败时才执行。
func scanExeKeys(dir string, samples []keySample, commandCount int) ([4]byte, bool) {
	if dir == "" {
		return format.DefaultKey, false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return format.DefaultKey, false
	}
	var exes []string
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
			continue
		}
		exes = append(exes, filepath.Join(dir, e.Name()))
	}
	sort.Strings(exes)
	for _, exe := range exes {
		if k, ok := scanOneExe(exe, samples, commandCount); ok {
			return k.Bytes, true
		}
	}
	return format.DefaultKey, false
}

// scanProjectExeKeys 扫描工程根与数据根两处的 exe（参考实现的口径）。
func (p *Project) scanProjectExeKeys(samples []keySample, commandCount int) (*ScriptKey, bool) {
	seen := map[string]bool{}
	var exes []string
	for _, dir := range []string{p.root, p.dataRoot} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			if seen[path] {
				continue
			}
			seen[path] = true
			exes = append(exes, path)
		}
	}
	sort.Strings(exes)
	for _, exe := range exes {
		if key, ok := scanOneExe(exe, samples, commandCount); ok {
			return key, true
		}
	}
	return nil, false
}

// scanOneExe 扫描单个 exe：先试完整可打印串，再试前缀。
func scanOneExe(path string, samples []keySample, commandCount int) (*ScriptKey, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	data := raw
	if len(data) > maxExeBytes {
		data = data[:maxExeBytes]
	}
	runs := asciiRunsLimited(data, maxTextRun, maxExeRuns)
	tried := map[[4]byte]bool{}
	for _, run := range runs {
		for length := len(run); length >= 1; length-- {
			text := run[:length]
			key := crc32BE(text)
			if tried[key] {
				continue
			}
			tried[key] = true
			if validateScriptKey(key, samples, commandCount) {
				return &ScriptKey{
					Bytes: key,
					Source: KeySource{
						Kind: KeyExeScan,
						Path: path,
						Text: string(text),
					},
				}, true
			}
		}
	}
	return nil, false
}

// crc32BE 返回 CRC-32 值的**大端字节**(引擎把 CRC 值按大端落进内存)。
func crc32BE(data []byte) [4]byte {
	crc := format.CRC32(data)
	return [4]byte{byte(crc >> 24), byte(crc >> 16), byte(crc >> 8), byte(crc)}
}

// asciiRunsLimited 提取可打印 ASCII 连续串（截断到 maxText，最多 maxRuns 条）。
//
// 与 Rust `ascii_runs` 同构：**截断**而不是跳过超长串 —— 密钥串通常短，
// 超长串的前缀仍可能是它；直接丢弃会漏掉挺长的 PDB 路径里藏着的标识。
func asciiRunsLimited(data []byte, maxText, maxRuns int) [][]byte {
	var out [][]byte
	start := -1
	for i := 0; i < len(data); i++ {
		if data[i] >= 0x20 && data[i] <= 0x7E {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			end := i
			if end-start > maxText {
				end = start + maxText
			}
			out = append(out, data[start:end])
			if len(out) >= maxRuns {
				return out
			}
			start = -1
		}
	}
	if start >= 0 && len(out) < maxRuns {
		end := len(data)
		if end-start > maxText {
			end = start + maxText
		}
		out = append(out, data[start:end])
	}
	return out
}
