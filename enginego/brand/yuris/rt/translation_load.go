package rt

// `translate.json` 运行时装载（对应参考 yu-engine/src/translation.rs）。
//
// 编码策略（与参考 docs/translation-workflow.md §5 一致）：
//
//   - 目标 codec = 当前补丁的**显示 codec**（PatchProfile.TextDefault）；
//   - CP932 工程：译文优先直接编码；CP932 表示不了的字符分配到 SJIS 隧道码，
//     并扩展既有 `sjis_ext.bin` 表。隧道码是 CP932 前导 + 低位尾字节（官方
//     分配算法），脚本只按前导字节步进，`STRLEN`/`_strmid`/`TEXT[FILE]`
//     的语义不变；
//   - GBK/Big5/CP949/CP1252 工程：直接按该 codec 编码；任何不可编码字符在
//     装载期显式报错，不静默替换；
//   - UTF-8 工程（本地化发行版）：直接写 UTF-8 字节，不需要隧道表。
//
// 隧道分配会扫描脚本体窗口载荷、`ysv` 字符串初值与外置剧本，把源码中实际
// 出现过的双字节对全部保留，避免译文隧道码「劫持」未翻译原文。

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/vfs"
)

// TranslationReport 是装载统计（启动日志/宿主展示用）。
type TranslationReport struct {
	Words         int
	ScenarioLines int
	ScenarioUnits int
	Characters    int
	Choices       int
	Literals      int
	CallSites     int
	TunnelChars   int
	EncodedBytes  int
	Warnings      []string
}

// Summary 是单行摘要（诊断口径与参考一致）。
func (r TranslationReport) Summary() string {
	return fmt.Sprintf(
		"words=%d scenario_lines=%d scenario_units=%d characters=%d choices=%d literals=%d calls=%d tunnel=+%d bytes=%d warnings=%d",
		r.Words, r.ScenarioLines, r.ScenarioUnits, r.Characters, r.Choices, r.Literals,
		r.CallSites, r.TunnelChars, r.EncodedBytes, len(r.Warnings))
}

// LoadedTranslation 是装载结果：表、扩展后的显示配置、诊断统计。
type LoadedTranslation struct {
	// Table 是运行时翻译表（BootConfig.Translation）。
	Table *TranslationTable
	// Display 是扩展后的显示配置（CP932 工程可能带新增隧道码）。
	Display format.DisplayConfig
	// Report 是装载统计。
	Report TranslationReport
}

// TranslateJSONSchema 是支持的文件 schema。
const TranslateJSONSchema = "yuris-translate-1"

// TranslateFileMaxBytes 是 translate.json 的读取上限。
//
// 全量导出（角色 + 正文 + 剧本）在 70k 行规模下约 20–40 MiB；取 128 MiB 留
// 余量，同时给恶意/误放文件一个显式上限而不是整盘读爆内存。
const TranslateFileMaxBytes = 128 << 20

// TranslateFile 是 translate.json 的文件名（游戏根）。
const TranslateFile = "translate.json"

type translationPendingTarget struct {
	kind string // "word" | "scenario" | "call" | "literal"
	// word / call / literal
	scriptID uint32
	pc       uint32
	arg      uint32
	window   uint16
	segment  uint32
	// scenario
	file      string
	line      uint32
	seq       uint32
	unitKind  TranslationUnitKind
	unitName  []byte
}

func (t translationPendingTarget) identity() string {
	switch t.kind {
	case "word":
		return "w:" + strconv.FormatUint(uint64(t.scriptID), 10) + ":" + strconv.FormatUint(uint64(t.pc), 10)
	case "call":
		return "c:" + strconv.FormatUint(uint64(t.scriptID), 10) + ":" +
			strconv.FormatUint(uint64(t.pc), 10) + ":" + strconv.FormatUint(uint64(t.arg), 10)
	case "literal":
		return "l:" + strconv.FormatUint(uint64(t.scriptID), 10) + ":" +
			strconv.FormatUint(uint64(t.pc), 10) + ":" + strconv.FormatUint(uint64(t.window), 10) +
			":" + strconv.FormatUint(uint64(t.segment), 10)
	default:
		normalized := NormalizeScenarioPath(t.file)
		return "s:" + normalized + ":" + strconv.FormatUint(uint64(t.line), 10) +
			":" + strconv.FormatUint(uint64(t.seq), 10) +
			":" + t.unitKind.String() + ":" + asciiUpper(string(t.unitName))
	}
}

type translationPending struct {
	origin string
	target translationPendingTarget
	text   string
	// codec 是条目声明的源 codec（旧文件没有该字段 = nil）。
	codec *format.Codec
}

// LoadTranslation 读取 `translate.json`，按目标 codec 编码并建立运行时表。
//
// `key` 用于隧道分配时定位脚本（与 VM 同一把脚本密钥）。`aux` 可为 nil。
func LoadTranslation(
	path string,
	profile PatchProfile,
	source vfs.DataSource,
	aux vfs.DataSource,
	key [4]byte,
) (*LoadedTranslation, diag.Diag) {
	data, d := readTranslationFile(path)
	if d.Code != "" {
		return nil, d
	}
	document, err := ParseJSONValue(string(data))
	if err != nil {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryData),
			"翻译文件 %s JSON 解析失败: %v", path, err)
	}
	schema, ok := document.Get("schema")
	if name, isStr := schema.AsStr(); !ok || !isStr || name != TranslateJSONSchema {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryData),
			"翻译文件 %s 的 schema 不是 `%s`", path, TranslateJSONSchema)
	}

	// 执行 codec 与显示 codec 不一致时（例如执行 CP932、显示 GBK），
	// 字面量/GOSUB 参数的字节语义与译文编码不一致：参考实现里两者总是同一
	// codec，这里显式跳过这两类并给一次有界警告，避免把显示字节塞进执行层。
	legacyDivergence := profile.Execution != profile.TextDefault

	var report TranslationReport
	var pending []translationPending
	if d := readTranslationCharacters(document, &pending, &report); d.Code != "" {
		return nil, d
	}
	if d := readTranslationChoices(document, &pending, &report); d.Code != "" {
		return nil, d
	}
	if d := readTranslationLiterals(document, &pending); d.Code != "" {
		return nil, d
	}
	if d := readTranslationText(document, &pending, &report); d.Code != "" {
		return nil, d
	}
	if legacyDivergence {
		skipped := 0
		kept := pending[:0]
		for _, entry := range pending {
			switch entry.target.kind {
			case "call", "literal":
				skipped++
				continue
			}
			kept = append(kept, entry)
		}
		pending = kept
		if skipped > 0 {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"执行 codec(%s) 与显示 codec(%s) 不一致: 跳过 %d 条 call/literal 条目"+
					"(参考实现要求两者同码;separate-script-codec 作品请用同码补丁)",
				profile.Execution.String(), profile.TextDefault.String(), skipped))
		}
	}
	codec := profile.TextDefault

	// 多语 translate.json 可能含 base/cn/tw 三套同坐标条目：让与当前显示
	// codec 一致（或无 codec 字段）的条目排在最后，后写覆盖前写。
	sort.SliceStable(pending, func(i, j int) bool {
		a := entryMatchesCodec(pending[i], codec)
		b := entryMatchesCodec(pending[j], codec)
		return !a && b
	})
	// 先按坐标去重，只编码/分配隧道给最终生效的条目。否则被覆盖的旧 codec
	// 条目只要含目标 codec 表外字符，就会把整份翻译打挂（它根本不会生效），
	// 还会污染 sjis_ext。
	before := len(pending)
	seen := make(map[string]bool, len(pending))
	winners := make([]translationPending, 0, len(pending))
	for i := len(pending) - 1; i >= 0; i-- {
		id := pending[i].target.identity()
		if seen[id] {
			continue
		}
		seen[id] = true
		winners = append(winners, pending[i])
	}
	for i, j := 0, len(winners)-1; i < j; i, j = i+1, j-1 {
		winners[i], winners[j] = winners[j], winners[i]
	}
	pending = winners
	if len(pending) != before {
		report.Warnings = append(report.Warnings,
			fmt.Sprintf("translate.json 有 %d 条同坐标条目被覆盖,只编码最终生效项", before-len(pending)))
	}

	// UTF-8 覆盖全部 Unicode 码位，不需要隧道分配（也没有可分配空间）。
	var chars []rune
	charSeen := map[rune]bool{}
	if codec != format.CodecUTF8 {
		for _, entry := range pending {
			for _, ch := range entry.text {
				if codec.CanEncode(ch) || charSeen[ch] {
					continue
				}
				charSeen[ch] = true
				chars = append(chars, ch)
			}
		}
		sort.Slice(chars, func(i, j int) bool { return chars[i] < chars[j] })
	}
	tunnel := profile.Tunnel
	if len(chars) != 0 {
		if codec != format.CodecCp932 {
			var detail strings.Builder
			for _, entry := range pending {
				for _, ch := range entry.text {
					if codec.CanEncode(ch) {
						continue
					}
					fmt.Fprintf(&detail, "\n  %s: U+%04X (%q) 不能在 %s 中编码",
						entry.origin, ch, ch, codec.String())
				}
			}
			return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
				"翻译文本含 %d 个 %s 不可编码字符;请换 GBK/Big5/CP949/CP1252/UTF-8 补丁或改用 CP932+隧道路线%s",
				len(chars), codec.String(), detail.String())
		}
		used, d := collectSourcePairs(source, aux, key)
		if d.Code != "" {
			return nil, d
		}
		allocated, mapping, d := allocateTunnel(chars, tunnel, used)
		if d.Code != "" {
			return nil, d
		}
		table, td := buildTunnelTable(tunnel, allocated, mapping)
		if td.Code != "" {
			return nil, td
		}
		report.TunnelChars = len(allocated)
		tunnel = table
		// 分配结果必须都能从扩展表反查（否则编码阶段会再报错）。
		for ch, pair := range mapping {
			if got, ok := tunnel.CharFor(pair); !ok || got != ch {
				return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
					"隧道分配自检失败:U+%04X 未映射到 %02X%02X", ch, pair[0], pair[1])
			}
		}
	}

	table := NewTranslationTable()
	type scenarioEntry struct {
		file  string
		line  uint32
		units []ScenarioUnit
	}
	scenarioMap := map[string]*scenarioEntry{}
	var scenarioOrder []string
	for _, entry := range pending {
		encoded, d := encodeTranslationText(entry.text, codec, tunnel, entry.origin, &report)
		if d.Code != "" {
			return nil, d
		}
		report.EncodedBytes += len(encoded)
		target := entry.target
		switch target.kind {
		case "word":
			table.InsertWord(target.scriptID, target.pc, encoded)
			report.Words++
		case "call":
			table.InsertCall(target.scriptID, target.pc, target.arg, encoded)
		case "literal":
			table.InsertLiteral(target.scriptID, target.pc, target.window, target.segment, encoded)
			report.Literals++
		case "scenario":
			normalized := NormalizeScenarioPath(target.file)
			key := normalized + "\x00" + strconv.FormatUint(uint64(target.line), 10)
			mapEntry := scenarioMap[key]
			if mapEntry == nil {
				mapEntry = &scenarioEntry{file: normalized, line: target.line}
				scenarioMap[key] = mapEntry
				scenarioOrder = append(scenarioOrder, key)
			}
			mapEntry.units = append(mapEntry.units, ScenarioUnit{
				Seq: target.seq, Kind: target.unitKind, Name: target.unitName, Bytes: encoded,
			})
		}
	}
	for _, key := range scenarioOrder {
		entry := scenarioMap[key]
		units := entry.units
		sort.SliceStable(units, func(i, j int) bool { return units[i].Seq < units[j].Seq })
		// 同 seq 只保留先出现的（参考 dedup_by_key 语义）。用独立切片而不是
		// `units[:0]` 原地过滤，避免旧元素被覆盖影响后面的相等比较。
		deduped := make([]ScenarioUnit, 0, len(units))
		for i := range units {
			if i > 0 && units[i].Seq == units[i-1].Seq {
				continue
			}
			deduped = append(deduped, units[i])
		}
		if len(deduped) != len(units) {
			report.Warnings = append(report.Warnings,
				fmt.Sprintf("scenario %s line %d: 有重复 seq,保留先出现的 %d 条",
					entry.file, entry.line, len(deduped)))
		}
		table.InsertScenario(entry.file, entry.line, deduped)
		report.ScenarioLines++
		report.ScenarioUnits += len(deduped)
	}
	report.CallSites = table.CallCount()
	return &LoadedTranslation{
		Table:   table,
		Display: format.DisplayConfig{Default: codec, Tunnel: tunnel},
		Report:  report,
	}, diag.Diag{}
}

func entryMatchesCodec(entry translationPending, codec format.Codec) bool {
	return entry.codec == nil || *entry.codec == codec
}

// readTranslationFile 读 translate.json（存在性/大小/普通文件语义显式报错）。
func readTranslationFile(path string) ([]byte, diag.Diag) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeVfsMissing, diag.BoundaryData),
			"读翻译文件 %s 失败: %v", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryData),
			"翻译文件 %s 不是普通文件", path)
	}
	if info.Size() > TranslateFileMaxBytes {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryData),
			"翻译文件 %s 超过 %d MiB", path, TranslateFileMaxBytes/(1<<20))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeVfsMissing, diag.BoundaryData),
			"读翻译文件 %s 失败: %v", path, err)
	}
	return data, diag.Diag{}
}

func translationEntryCodec(item JSONValue) *format.Codec {
	name, ok := item.Get("codec")
	if !ok {
		return nil
	}
	text, ok := name.AsStr()
	if !ok {
		return nil
	}
	codec, d := format.CodecFromName(text)
	if d.Code != "" {
		return nil
	}
	return &codec
}

func translationU32(item JSONValue, field, origin string) (uint32, diag.Diag) {
	value, ok := item.Get(field)
	if !ok {
		return 0, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryData),
			"%s: 缺 %s", origin, field)
	}
	n, ok := value.AsUint64()
	if !ok || n > 0xFFFFFFFF {
		return 0, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryData),
			"%s: %s 超出 u32", origin, field)
	}
	return uint32(n), diag.Diag{}
}

func translationU16(item JSONValue, field, origin string) (uint16, diag.Diag) {
	n, d := translationU32(item, field, origin)
	if d.Code != "" {
		return 0, d
	}
	if n > 0xFFFF {
		return 0, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryData),
			"%s: %s 超出 u16", origin, field)
	}
	return uint16(n), diag.Diag{}
}

func translationItemKey(item JSONValue, fallback string) string {
	if key, ok := item.Get("key"); ok {
		if text, ok := key.AsStr(); ok && text != "" {
			return text
		}
	}
	return fallback
}

func translationTrimmedField(item JSONValue, field string) string {
	if value, ok := item.Get(field); ok {
		if text, ok := value.AsStr(); ok {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

// translationFieldString 取字符串字段的原始值（不 trim；缺字段/非字符串 = 空）。
//
// 参考对 `literals`/`text` 条目的 `translation` 只判「是否为空串」，写回的
// 是原值 —— 行内空白与引号必须保留。
func translationFieldString(item JSONValue, field string) string {
	if value, ok := item.Get(field); ok {
		if text, ok := value.AsStr(); ok {
			return text
		}
	}
	return ""
}

// asciiUpper 只折叠 ASCII 小写字母（与 format 层 `scenarioUpperName` 同口径）。
//
// 不能用 `strings.ToUpper`：它会把非 ASCII 字符也改掉，而宏名比较与导出侧
// 的 `to_ascii_uppercase` 都只处理 A–Z。
func asciiUpper(s string) string {
	raw := []byte(s)
	for i, b := range raw {
		if b >= 'a' && b <= 'z' {
			raw[i] = b - 'a' + 'A'
		}
	}
	return string(raw)
}

func readTranslationCharacters(document JSONValue, pending *[]translationPending, report *TranslationReport) diag.Diag {
	items, ok := translationArray(document, "characters")
	if !ok {
		return diag.Diag{}
	}
	for _, item := range items {
		key := translationItemKey(item, "<character>")
		scriptIDValue, hasScript := item.Get("script_id")
		scriptID, isNumber := scriptIDValue.AsUint64()
		if !hasScript || !isNumber {
			report.Warnings = append(report.Warnings,
				fmt.Sprintf("character %s: 缺 script_id(旧版导出),角色名替换已跳过", key))
			continue
		}
		pcValue, hasPC := item.Get("pc")
		pc, pcNumber := pcValue.AsUint64()
		if !hasPC || !pcNumber {
			report.Warnings = append(report.Warnings,
				fmt.Sprintf("character %s: 缺 pc(旧版导出),角色名替换已跳过", key))
			continue
		}
		display := translationTrimmedField(item, "display_translation")
		name := translationTrimmedField(item, "name_translation")
		if display == "" && name == "" {
			continue
		}
		if scriptID > 0xFFFFFFFF || pc > 0xFFFFFFFF {
			return diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryData),
				"character %s: script_id/pc 超出 u32", key)
		}
		codec := translationEntryCodec(item)
		if display != "" {
			*pending = append(*pending, translationPending{
				origin: "character " + key + " display",
				target: translationPendingTarget{kind: "call", scriptID: uint32(scriptID), pc: uint32(pc), arg: 0},
				text:   display,
				codec:  codec,
			})
		}
		if name != "" {
			*pending = append(*pending, translationPending{
				origin: "character " + key + " name",
				target: translationPendingTarget{kind: "call", scriptID: uint32(scriptID), pc: uint32(pc), arg: 1},
				text:   name,
				codec:  codec,
			})
		}
		report.Characters++
	}
	return diag.Diag{}
}

func readTranslationChoices(document JSONValue, pending *[]translationPending, report *TranslationReport) diag.Diag {
	items, ok := translationArray(document, "choices")
	if !ok {
		return diag.Diag{}
	}
	for _, item := range items {
		key := translationItemKey(item, "<choice>")
		text := translationTrimmedField(item, "translation")
		if text == "" {
			continue
		}
		origin := "choice " + key
		scriptID, d := translationU32(item, "script_id", origin)
		if d.Code != "" {
			return d
		}
		pc, d := translationU32(item, "pc", origin)
		if d.Code != "" {
			return d
		}
		arg, d := translationU32(item, "arg", origin)
		if d.Code != "" {
			return d
		}
		*pending = append(*pending, translationPending{
			origin: origin,
			target: translationPendingTarget{kind: "call", scriptID: scriptID, pc: pc, arg: arg},
			text:   text,
			codec:  translationEntryCodec(item),
		})
		report.Choices++
	}
	return diag.Diag{}
}

func readTranslationLiterals(document JSONValue, pending *[]translationPending) diag.Diag {
	items, ok := translationArray(document, "literals")
	if !ok {
		return diag.Diag{}
	}
	for _, item := range items {
		key := translationItemKey(item, "<literal>")
		// 参考对 literals/text 只判原始串是否为空（不 trim），保留行内空白。
		text := translationFieldString(item, "translation")
		if text == "" {
			continue
		}
		origin := key
		scriptID, d := translationU32(item, "script_id", origin)
		if d.Code != "" {
			return d
		}
		pc, d := translationU32(item, "pc", origin)
		if d.Code != "" {
			return d
		}
		window, d := translationU16(item, "window", origin)
		if d.Code != "" {
			return d
		}
		segment, d := translationU32(item, "segment", origin)
		if d.Code != "" {
			return d
		}
		*pending = append(*pending, translationPending{
			origin: origin,
			target: translationPendingTarget{
				kind: "literal", scriptID: scriptID, pc: pc, window: window, segment: segment,
			},
			text:  text,
			codec: translationEntryCodec(item),
		})
	}
	return diag.Diag{}
}

func readTranslationText(document JSONValue, pending *[]translationPending, report *TranslationReport) diag.Diag {
	items, ok := translationArray(document, "text")
	if !ok {
		return diag.Diag{}
	}
	for _, item := range items {
		key := translationItemKey(item, "<text>")
		text := translationFieldString(item, "translation")
		if text == "" {
			continue
		}
		// 参考对 text 条目不 trim 写回值（`translation` 原样编码）。
		origin := key
		source := ""
		if src, ok := item.Get("source"); ok {
			source, _ = src.AsStr()
		}
		switch source {
		case "word":
			scriptID, d := translationU32(item, "script_id", origin)
			if d.Code != "" {
				return d
			}
			pc, d := translationU32(item, "pc", origin)
			if d.Code != "" {
				return d
			}
			*pending = append(*pending, translationPending{
				origin: origin,
				target: translationPendingTarget{kind: "word", scriptID: scriptID, pc: pc},
				text:   text,
				codec:  translationEntryCodec(item),
			})
		case "scenario":
			fileValue, ok := item.Get("file")
			file, isStr := fileValue.AsStr()
			if !ok || !isStr {
				return diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryData),
					"scenario %s: 缺 file", origin)
			}
			line, d := translationU32(item, "line", origin)
			if d.Code != "" {
				return d
			}
			seq, d := translationU32(item, "seq", origin)
			if d.Code != "" {
				return d
			}
			kind := TranslationUnitText
			if kindValue, ok := item.Get("kind"); ok {
				if kindName, isStr := kindValue.AsStr(); isStr {
					switch kindName {
					case "macro":
						kind = TranslationUnitMacro
					case "text":
					default:
						report.Warnings = append(report.Warnings,
							fmt.Sprintf("scenario %s: 未知 kind `%s`,按 text 处理", origin, kindName))
					}
				}
			}
			macroName := ""
			if macroValue, ok := item.Get("macro"); ok {
				if s, isStr := macroValue.AsStr(); isStr {
					macroName = asciiUpper(strings.TrimSpace(s))
				}
			}
			*pending = append(*pending, translationPending{
				origin: origin,
				target: translationPendingTarget{
					kind: "scenario", file: file, line: line, seq: seq,
					unitKind: kind, unitName: []byte(macroName),
				},
				text:  text,
				codec: translationEntryCodec(item),
			})
		default:
			report.Warnings = append(report.Warnings,
				fmt.Sprintf("text %s: 未知 source `%s`,已跳过", key, source))
		}
	}
	return diag.Diag{}
}

// translationArray 取可选数组字段（不存在 = 合法；存在但类型错 = 忽略并
// 由条目循环外的调用方报——参考同样只用 `and_then(as_array)` 的宽容语义）。
func translationArray(document JSONValue, field string) ([]JSONValue, bool) {
	value, ok := document.Get(field)
	if !ok {
		return nil, false
	}
	items, ok := value.AsArray()
	if !ok {
		return nil, false
	}
	return items, true
}

// encodeTranslationText 把 UTF-8 译文编码成目标 codec 字节。
func encodeTranslationText(
	text string,
	codec format.Codec,
	tunnel *format.TunnelTable,
	origin string,
	report *TranslationReport,
) ([]byte, diag.Diag) {
	// UTF-8 没有 u16 码位表：`CanEncode` 对非 ASCII 恒真，但 `Encode` 的
	// UTF-8 分支直接写字节 —— 两者同一口径，这里显式走字节路径。
	if codec == format.CodecUTF8 {
		return []byte(text), diag.Diag{}
	}
	out := make([]byte, 0, len(text))
	for _, ch := range text {
		if unit, ok := codecEncodeChar(codec, ch); ok {
			if unit < 0x100 {
				out = append(out, byte(unit))
			} else {
				out = append(out, byte(unit&0xFF), byte(unit>>8))
			}
			continue
		}
		if pair, ok := tunnelEncodeChar(tunnel, ch); ok {
			out = append(out, pair[0], pair[1])
			continue
		}
		message := fmt.Sprintf("%s: U+%04X (%q) 不能在 %s 或隧道表中编码",
			origin, ch, ch, codec.String())
		report.Warnings = append(report.Warnings, message)
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat), "%s", message)
	}
	return out, diag.Diag{}
}
