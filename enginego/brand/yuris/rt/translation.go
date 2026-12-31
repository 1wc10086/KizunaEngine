package rt

import (
	"kizuna/enginego/brand/yuris/format"
)

// 运行时翻译表（对应参考 yu-rt/src/translation.rs）。
//
// 表由宿主从 `translate.json` 装载、按目标 codec 编码后交给 VM；本文件只
// 负责坐标匹配与命中统计，不做 JSON/编码。三个入口：
//
//   - `WORD`：`(script_id, pc)` → 整段译文；
//   - 外置剧本 `TEXT[FILE]`：归一化 `file + line` → 行内若干单元（宏/行内文本）；
//   - `GOSUB` 字符串参数：`(script_id, pc, arg)` → 角色名/选项等；
//   - 脚本文本常量（`0x4D`）：`(script_id, pc, window, segment)` → 段译文。
//
// 译文必须与构建 codec 一致（CP932 工程用 CP932 + 隧道，GBK/Big5 工程直接
// 编码），这样脚本层 `STRLEN`/`_strmid`/`TEXT[FILE]` 的字节步进不变。

// TranslationUnitKind 是外置剧本行的单元类别（与 format 层一致）。
type TranslationUnitKind = format.ScenarioUnitKind

// TranslationUnitMacro / TranslationUnitText 是类别别名。
const (
	TranslationUnitMacro = format.ScenarioUnitMacro
	TranslationUnitText  = format.ScenarioUnitText
)

// ScenarioUnit 是一行里的一条可替换单元。
type ScenarioUnit struct {
	// Seq 是行内出现序号（0 起；与导出 `seq` 一致）。
	Seq  uint32
	Kind TranslationUnitKind
	// Name 是宏名（大写）；行内文本为空。
	Name []byte
	// Bytes 是已按目标 codec 编码的译文。
	Bytes []byte
}

// CallArg 是 `GOSUB` 字符串参数的替换项。
type CallArg struct {
	// Arg 是参数求值顺序（0 起；标签窗口不算）。
	Arg   uint32
	Bytes []byte
}

// LiteralSegment 是脚本文本常量（`0x4D` 记录）的替换项。
type LiteralSegment = format.LiteralSegment

// LiteralWindow 是某条命令某窗口的全部文本常量段。
type LiteralWindow struct {
	Window   uint16
	Segments []LiteralSegment
}

// TranslationStats 是命中/失败统计（宿主启动日志与 nativeStatus 用）。
//
// 字段与参考 `TranslationStats` 逐项一致。
type TranslationStats struct {
	WordHits              uint64
	WordMisses            uint64
	ScenarioLineHits      uint64
	ScenarioLineMisses    uint64
	ScenarioUnits         uint64
	ScenarioRewriteErrors uint64
	CallHits              uint64
	CallMisses            uint64
	LiteralHits           uint64
	LiteralMisses         uint64
}

// TranslationTable 是运行时翻译表。
//
// 值语义：所有查询返回克隆（调用方随后还要可变地记账），与参考实现一致。
// 本类型不是并发安全的 —— VM 在单线程命令泵里串行使用。
type TranslationTable struct {
	words map[translationCoord2][]byte
	// scenarios 是 (归一文件, 行号) → 单元表。
	scenarios map[translationScenarioKey][]ScenarioUnit
	// scenarioFiles 是有译文的文件集：没有条目的文件不逐行计 miss
	// （70k 行剧本的噪声）。
	scenarioFiles map[string]bool
	calls         map[translationCoord2][]CallArg
	// literals 是 (script_id, pc, window) → 该窗口的文本常量段。
	literals map[translationLiteralKey][]LiteralSegment
	// literalSites 是有文本常量的 (script_id, pc) 站点（绝大多数命令没有，
	// 先查这里）。
	literalSites map[translationCoord2]bool
	stats        TranslationStats
}

type translationCoord2 struct {
	scriptID, pc uint32
}

type translationLiteralKey struct {
	scriptID, pc uint32
	window       uint16
}

type translationScenarioKey struct {
	file string
	line uint32
}

// NewTranslationTable 建空表。
func NewTranslationTable() *TranslationTable {
	return &TranslationTable{
		words:         map[translationCoord2][]byte{},
		scenarios:     map[translationScenarioKey][]ScenarioUnit{},
		scenarioFiles: map[string]bool{},
		calls:         map[translationCoord2][]CallArg{},
		literals:      map[translationLiteralKey][]LiteralSegment{},
		literalSites:  map[translationCoord2]bool{},
	}
}

// IsEmpty 报告三层是否都没有条目。
func (t *TranslationTable) IsEmpty() bool {
	if t == nil {
		return true
	}
	return len(t.words) == 0 && len(t.scenarios) == 0 && len(t.calls) == 0 && len(t.literals) == 0
}

// WordCount / ScenarioCount / CallCount / LiteralCount 是条目数。
func (t *TranslationTable) WordCount() int {
	if t == nil {
		return 0
	}
	return len(t.words)
}

func (t *TranslationTable) ScenarioCount() int {
	if t == nil {
		return 0
	}
	return len(t.scenarios)
}

func (t *TranslationTable) CallCount() int {
	if t == nil {
		return 0
	}
	return len(t.calls)
}

func (t *TranslationTable) LiteralCount() int {
	if t == nil {
		return 0
	}
	return len(t.literals)
}

// ensure 惰性建各索引表（零值 `TranslationTable{}` 可直接使用）。
func (t *TranslationTable) ensure() {
	if t.words == nil {
		t.words = map[translationCoord2][]byte{}
	}
	if t.scenarios == nil {
		t.scenarios = map[translationScenarioKey][]ScenarioUnit{}
	}
	if t.scenarioFiles == nil {
		t.scenarioFiles = map[string]bool{}
	}
	if t.calls == nil {
		t.calls = map[translationCoord2][]CallArg{}
	}
	if t.literals == nil {
		t.literals = map[translationLiteralKey][]LiteralSegment{}
	}
	if t.literalSites == nil {
		t.literalSites = map[translationCoord2]bool{}
	}
}

// InsertWord 插入 `(script_id, pc)` 的整段译文（空串忽略）。
func (t *TranslationTable) InsertWord(scriptID, pc uint32, bytes []byte) {
	if t == nil || len(bytes) == 0 {
		return
	}
	t.ensure()
	t.words[translationCoord2{scriptID, pc}] = bytes
}

// InsertScenario 插入一条剧本行译文（归一键由 NormalizeScenarioPath 决定）。
func (t *TranslationTable) InsertScenario(file string, line uint32, units []ScenarioUnit) {
	if t == nil || len(units) == 0 {
		return
	}
	t.ensure()
	key := translationScenarioKey{file: NormalizeScenarioPath(file), line: line}
	t.scenarioFiles[key.file] = true
	clone := make([]ScenarioUnit, len(units))
	copy(clone, units)
	t.scenarios[key] = clone
}

// InsertCall 插入一条 `GOSUB` 参数译文（同一 arg 覆盖）。
func (t *TranslationTable) InsertCall(scriptID, pc, arg uint32, bytes []byte) {
	if t == nil || len(bytes) == 0 {
		return
	}
	t.ensure()
	coordinate := translationCoord2{scriptID, pc}
	entries := t.calls[coordinate]
	for i := range entries {
		if entries[i].Arg == arg {
			entries[i].Bytes = bytes
			return
		}
	}
	entries = append(entries, CallArg{Arg: arg, Bytes: bytes})
	for i := len(entries) - 1; i > 0 && entries[i-1].Arg > entries[i].Arg; i-- {
		entries[i-1], entries[i] = entries[i], entries[i-1]
	}
	t.calls[coordinate] = entries
}

// InsertLiteral 插入一条文本常量段译文。
func (t *TranslationTable) InsertLiteral(scriptID, pc uint32, window uint16, segment uint32, bytes []byte) {
	if t == nil || len(bytes) == 0 {
		return
	}
	t.ensure()
	t.literalSites[translationCoord2{scriptID, pc}] = true
	key := translationLiteralKey{scriptID, pc, window}
	entries := t.literals[key]
	for i := range entries {
		if entries[i].Segment == segment {
			entries[i].Bytes = bytes
			return
		}
	}
	entries = append(entries, LiteralSegment{Segment: segment, Bytes: bytes})
	for i := len(entries) - 1; i > 0 && entries[i-1].Segment > entries[i].Segment; i-- {
		entries[i-1], entries[i] = entries[i], entries[i-1]
	}
	t.literals[key] = entries
}

// LiteralsFor 返回某条命令所有窗口的文本常量（供 fillCmd 在借用脚本前取走）。
func (t *TranslationTable) LiteralsFor(scriptID, pc uint32) []LiteralWindow {
	if t == nil || !t.literalSites[translationCoord2{scriptID, pc}] {
		return nil
	}
	out := make([]LiteralWindow, 0, 4)
	for key, entries := range t.literals {
		if key.scriptID != scriptID || key.pc != pc || len(entries) == 0 {
			continue
		}
		clone := make([]LiteralSegment, len(entries))
		copy(clone, entries)
		out = append(out, LiteralWindow{Window: key.window, Segments: clone})
	}
	// 按窗口号排序：调用方按窗口下标直接匹配，顺序不影响正确性，但稳定
	// 顺序让诊断可复现。
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j-1].Window > out[j].Window; j-- {
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out
}

// LookupLiterals 是窗口文本常量命中查询（不记账；是否命中由调用方在重写后
// 通过 NoteLiteralRewrite 汇总）。
func (t *TranslationTable) LookupLiterals(scriptID, pc uint32, window uint16) []LiteralSegment {
	if t == nil {
		return nil
	}
	entries := t.literals[translationLiteralKey{scriptID, pc, window}]
	if len(entries) == 0 {
		return nil
	}
	clone := make([]LiteralSegment, len(entries))
	copy(clone, entries)
	return clone
}

// HasLiteralSite 报告该 (script_id, pc) 是否有任何窗口常量译文（零分配快查）。
func (t *TranslationTable) HasLiteralSite(scriptID, pc uint32) bool {
	if t == nil {
		return false
	}
	return t.literalSites[translationCoord2{scriptID, pc}]
}

// NoteLiteralRewrite 记一次窗口常量重写结果。
func (t *TranslationTable) NoteLiteralRewrite(applied, missing int) {
	if t == nil {
		return
	}
	t.stats.LiteralHits += uint64(applied)
	t.stats.LiteralMisses += uint64(missing)
}

// LookupWord 是 `WORD` 命中查询（命中/未命中都计数）。
func (t *TranslationTable) LookupWord(scriptID, pc uint32) ([]byte, bool) {
	if t == nil {
		return nil, false
	}
	bytes, ok := t.words[translationCoord2{scriptID, pc}]
	if !ok {
		t.stats.WordMisses++
		return nil, false
	}
	t.stats.WordHits++
	clone := make([]byte, len(bytes))
	copy(clone, bytes)
	return clone, true
}

// LookupScenario 是剧本行命中查询（行号 1 起；file 在内部归一）。
func (t *TranslationTable) LookupScenario(file string, line uint32) ([]ScenarioUnit, bool) {
	if t == nil {
		return nil, false
	}
	key := translationScenarioKey{file: NormalizeScenarioPath(file), line: line}
	if !t.scenarioFiles[key.file] {
		return nil, false
	}
	units, ok := t.scenarios[key]
	if !ok {
		t.stats.ScenarioLineMisses++
		return nil, false
	}
	clone := make([]ScenarioUnit, len(units))
	copy(clone, units)
	t.stats.ScenarioLineHits++
	t.stats.ScenarioUnits += uint64(len(units))
	return clone, true
}

// LookupCall 是 `GOSUB` 调用点命中查询（不记账）。
func (t *TranslationTable) LookupCall(scriptID, pc uint32) []CallArg {
	if t == nil {
		return nil
	}
	entries := t.calls[translationCoord2{scriptID, pc}]
	if len(entries) == 0 {
		return nil
	}
	clone := make([]CallArg, len(entries))
	copy(clone, entries)
	return clone
}

// NoteRewriteError 记一次剧本行重写失败。
func (t *TranslationTable) NoteRewriteError() {
	if t == nil {
		return
	}
	t.stats.ScenarioRewriteErrors++
}

// Stats 是当前统计快照。
func (t *TranslationTable) Stats() TranslationStats {
	if t == nil {
		return TranslationStats{}
	}
	return t.stats
}

// TranslateCallArg 对 `GOSUB` 参数做一次替换：只处理字符串值；该调用点有
// 表但参数序号未命中时计一次 miss。
func (t *TranslationTable) TranslateCallArg(scriptID, pc, arg uint32, value Value) Value {
	if t == nil {
		return value
	}
	entries := t.calls[translationCoord2{scriptID, pc}]
	if len(entries) == 0 {
		return value
	}
	var found *CallArg
	for i := range entries {
		if entries[i].Arg == arg {
			found = &entries[i]
			break
		}
	}
	if found == nil {
		t.stats.CallMisses++
		return value
	}
	if value.Kind != ValueStr {
		t.stats.CallMisses++
		return value
	}
	t.stats.CallHits++
	clone := make([]byte, len(found.Bytes))
	copy(clone, found.Bytes)
	return StrValue(clone)
}

// NormalizeScenarioPath 是外置剧本键的归一化路径（小写 ASCII、`\` → `/`、
// 去掉前导 `./`/`/`）。
//
// 导出侧用工程相对路径（正斜杠，如 `scenario/foo.txt`）；运行期
// `TEXT[FILE]` 传入的是游戏内路径（反斜杠，`normalizeScenario555Path` 已做
// ASCII 小写化）。两边都过这个函数后才能对齐。
func NormalizeScenarioPath(path string) string {
	// 先转小写再替换分隔符：`strings.ToLower` 只影响 ASCII 可打印字符，
	// 但补丁路径理论上可能含非 ASCII（对 CP932/GBK 工程不会出现，运行期
	// 路径来自脚本字节解码）；这里按参考的「只折叠 ASCII」语义逐字节做。
	raw := []byte(path)
	for i, b := range raw {
		if b == '\\' {
			raw[i] = '/'
		} else if b >= 'A' && b <= 'Z' {
			raw[i] = b - 'A' + 'a'
		}
	}
	out := string(raw)
	for len(out) >= 2 && out[0] == '.' && out[1] == '/' {
		out = out[2:]
	}
	for len(out) > 0 && out[0] == '/' {
		out = out[1:]
	}
	return out
}
