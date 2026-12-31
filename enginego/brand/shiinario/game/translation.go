package game

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"kizuna/enginego/core/textcodec"
)

const (
	// TextTable / NameTable / StringTable 是翻译表文件名。
	TextTable   = "text.tsv"
	NameTable   = "names.tsv"
	StringTable = "strings.tsv"
	// TranslationFolder 是游戏目录下放置翻译表的子目录。
	TranslationFolder = "translation"
)

// TextRow 是 text.tsv 的一行：某个剧本文件的某个消息行。
//
// File/Line 来自 id 字段最后的 ':' 分割（"PRO01_01.TXT:36"）；Original 可能是原文，
// 也可能是 sha256:<16 位十六进制> 指纹；Extra 保留第 5 列及之后的附加列（译注、
// 译者等），解析时不做业务解释。
type TextRow struct {
	File        string
	Line        int
	Speaker     string
	Original    string
	Translation string
	Extra       []string
}

// StringRow 是 names.tsv / strings.tsv 的一行。
type StringRow struct {
	Original    string
	Translation string
	Extra       []string
}

// TranslationPair 是 TranslatedStrings/TranslatedNames 返回的视图对。
type TranslationPair struct {
	Original    string
	Translation string
}

// TranslationTables 是一个游戏的三张翻译表。
//
// byFile 与原生 TranslationTables::m_byFile 一样是首次 Apply 时建立的索引：
// 键是剧本文件名 FoldCase、行号，值是行的指针；只收录“翻译非空白”的行。
// 因为 Lines 是导出字段，若在首次 Apply 之后修改它，索引不会自动更新——这与原生
// 行为一致；OpenShiina Tools 的写回路径会重新构造表格/重载。
type TranslationTables struct {
	Lines   []TextRow
	Names   []StringRow
	Strings []StringRow

	once   *sync.Once
	byFile map[string]map[int]*TextRow
}

// NewTranslationTables 返回可直接用于 Apply 的空表（内部惰性索引已初始化）。
func NewTranslationTables() TranslationTables {
	return TranslationTables{once: new(sync.Once)}
}

// ReadTranslationFolder 读取 folder 下的三张表（缺失的表按空表处理）。
func ReadTranslationFolder(folder string) TranslationTables {
	return ReadTranslation(func(name string) ([]byte, bool) {
		raw, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			return nil, false
		}
		return raw, true
	})
}

// TranslationExists 报告 folder 里是否有 text.tsv（对应 C# TranslationTables.Exist）。
func TranslationExists(folder string) bool {
	info, err := os.Stat(filepath.Join(folder, TextTable))
	return err == nil && !info.IsDir()
}

// ReadTranslation 用调用方提供的读取器读取三张表；读取器对不存在的表返回 false。
//
// 解析细节（与 native/src/game/TranslationTables.cpp 对齐）：
//   - 编码由 BOM 决定（UTF-32 LE / UTF-16 LE / UTF-16 BE / UTF-8），否则按 UTF-8 宽容解码；
//   - 第一行是表头，永远跳过；
//   - 字段至少补齐到 4 列（text）或 2 列（names/strings），多余列保留在 Extra；
//   - text.tsv 的 id 用最后一个 ':' 切分，冒号前为空或行号不是完整十进制整数则丢弃该行；
//   - names/strings 跳过空原文和以 '#' 开头的注释行。
func ReadTranslation(file func(name string) ([]byte, bool)) TranslationTables {
	tables := NewTranslationTables()
	if file == nil {
		return tables
	}
	if raw, ok := file(TextTable); ok && raw != nil {
		for _, row := range TSVRead(TSVDecode(raw), 4) {
			colon := strings.LastIndexByte(row[0], ':')
			if colon <= 0 {
				continue
			}
			line, ok := parseTextRowLine(row[0][colon+1:])
			if !ok {
				continue
			}
			tables.Lines = append(tables.Lines, TextRow{
				File:        row[0][:colon],
				Line:        line,
				Speaker:     row[1],
				Original:    row[2],
				Translation: row[3],
				Extra:       append([]string(nil), row[4:]...),
			})
		}
	}
	readStringRows := func(raw []byte, into *[]StringRow) {
		for _, row := range TSVRead(TSVDecode(raw), 2) {
			if row[0] == "" || row[0][0] == '#' {
				continue
			}
			*into = append(*into, StringRow{
				Original:    row[0],
				Translation: row[1],
				Extra:       append([]string(nil), row[2:]...),
			})
		}
	}
	if raw, ok := file(NameTable); ok && raw != nil {
		readStringRows(raw, &tables.Names)
	}
	if raw, ok := file(StringTable); ok && raw != nil {
		readStringRows(raw, &tables.Strings)
	}
	return tables
}

// parseTextRowLine 对应原生的行号解析：Trim 空格/制表/CR/LF，去掉可选的 '+'，
// 然后用 strconv.Atoi（要求整串都是合法十进制，溢出视为无效）。
func parseTextRowLine(text string) (int, bool) {
	number := strings.Trim(text, " \t\r\n")
	if number == "" {
		return 0, false
	}
	if number[0] == '+' {
		number = number[1:]
	}
	if number == "" {
		return 0, false
	}
	value, err := strconv.Atoi(number)
	if err != nil {
		return 0, false
	}
	return value, true
}

// Apply 把 fileName 对应的 Shift-JIS（或带 BOM 的 UTF-8）剧本换成翻译后的剧本。
//
// 行为与原生一致：
//   - 只处理 text.tsv 里有“非空白翻译”的行；
//   - 行号按 1 起算，且只替换“消息行”（首个非空白字符不是 ';'、'$'、'【' 的行）；
//   - 替换前必须校验表里的 Original 与游戏行（经 TSV Clean 后）一致；Original 也
//     可以是 sha256 指纹；
//   - 输出是 UTF-8 且带 BOM（EF BB BF），保留原行尾（CRLF/LF 混排也原样保留）；
//   - 一行都没替换成功时返回 false。
//
// 返回的 bool 就是原生的 optional 是否有值。
func (t *TranslationTables) Apply(fileName string, scenario []byte) ([]byte, bool) {
	if t == nil {
		return nil, false
	}
	t.prepare()
	rows := t.byFile[FoldCase(fileName)]
	if len(rows) == 0 {
		return nil, false
	}
	lines := scenarioLines(scenario)
	var out strings.Builder
	out.Grow(len(scenario) + 4)
	out.WriteString("\xEF\xBB\xBF")
	done := 0
	for i, line := range lines {
		text := line.Text
		if row := rows[i+1]; row != nil && line.Message && matchesOriginal(row.Original, TSVClean(line.Text)) {
			text = TSVClean(row.Translation)
			done++
		}
		out.WriteString(text)
		out.WriteString(line.Ending)
	}
	if done == 0 {
		return nil, false
	}
	return []byte(out.String()), true
}

func (t *TranslationTables) prepare() {
	if t.once == nil {
		t.once = new(sync.Once)
	}
	t.once.Do(func() {
		t.byFile = make(map[string]map[int]*TextRow)
		for i := range t.Lines {
			row := &t.Lines[i]
			if !hasText(row.Translation) {
				continue
			}
			file := FoldCase(row.File)
			at := t.byFile[file]
			if at == nil {
				at = make(map[int]*TextRow)
				t.byFile[file] = at
			}
			// 原生 std::map::emplace：同一 (文件,行号) 重复时保留先出现的行。
			if _, exists := at[row.Line]; !exists {
				at[row.Line] = row
			}
		}
	})
}

// TranslatedStrings 返回带翻译的 names 和 strings（names 在前），原文/译文都经 TSV Clean。
func (t *TranslationTables) TranslatedStrings() []TranslationPair {
	if t == nil {
		return nil
	}
	list := make([]TranslationPair, 0, len(t.Names)+len(t.Strings))
	appendTranslated := func(rows []StringRow) {
		for _, s := range rows {
			if s.Original != "" && hasText(s.Translation) {
				list = append(list, TranslationPair{Original: TSVClean(s.Original), Translation: TSVClean(s.Translation)})
			}
		}
	}
	appendTranslated(t.Names)
	appendTranslated(t.Strings)
	return list
}

// TranslatedNames 只返回带翻译的 names。
func (t *TranslationTables) TranslatedNames() []TranslationPair {
	if t == nil {
		return nil
	}
	list := make([]TranslationPair, 0, len(t.Names))
	for _, s := range t.Names {
		if s.Original != "" && hasText(s.Translation) {
			list = append(list, TranslationPair{Original: TSVClean(s.Original), Translation: TSVClean(s.Translation)})
		}
	}
	return list
}

// TranslationStore 对应 ScnVm 的翻译表缓存与 ReloadTranslation：
// Tables() 第一次调用时读取并缓存；Reload() 丢弃缓存，下一次 Tables() 重新读取。
//
// 原生 ReloadTranslation 还会清掉已缓存的 .txt 剧本与字符串/播放数据；那些属于
// session 层，本包只负责翻译表这一份缓存，调用方应在 Reload 后一并失效自己的剧本缓存。
type TranslationStore struct {
	mu     sync.Mutex
	file   func(name string) ([]byte, bool)
	read   bool
	tables *TranslationTables
}

// NewTranslationStore 用给定读取器创建缓存；读取器通常读 translation/ 目录。
func NewTranslationStore(file func(name string) ([]byte, bool)) *TranslationStore {
	return &TranslationStore{file: file}
}

// Tables 返回缓存的表；三张表都为空时返回 nil（与原生 m_translationTables 一致）。
func (s *TranslationStore) Tables() *TranslationTables {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.read {
		s.read = true
		tables := ReadTranslation(s.file)
		if len(tables.Lines)+len(tables.Names)+len(tables.Strings) > 0 {
			s.tables = &tables
		}
	}
	return s.tables
}

// Reload 使下一次 Tables() 重新读取（对应 ScnVm::ReloadTranslation 对表缓存的清理）。
func (s *TranslationStore) Reload() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.read = false
	s.tables = nil
}

// TSVClean 对应 Tsv::Clean：字段内的换行/制表折叠为空格。
//
// 特别地 CRLF 折叠成一个空格（不是两个）；单独的 '\r' 或 '\n' 也各折叠成一个空格。
// 这一步在比较原文、输出译文和 TranslatedStrings 时都必须一致，否则 fingerprint
// 与人工编辑过的表格会对不上。
func TSVClean(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(text); i++ {
		if text[i] == '\r' && i+1 < len(text) && text[i+1] == '\n' {
			out.WriteByte(' ')
			i++
			continue
		}
		if text[i] == '\t' || text[i] == '\r' || text[i] == '\n' {
			out.WriteByte(' ')
			continue
		}
		out.WriteByte(text[i])
	}
	return out.String()
}

// TSVDecode 把表文件解码成 UTF-8，BOM 规则见 decodeBOMText。
func TSVDecode(file []byte) string {
	return decodeBOMText(file)
}

// TSVRead 按原生 Tsv::Read 的规则解析 TSV 文本，返回除表头外的行。
//
// 关键兼容点：
//   - 第一行无论内容都当表头跳过；
//   - 字段以双引号开头、且闭引号后紧跟字段分隔/行尾时，按电子表格的引用规则读取，
//     内部的 "" 表示一个引号；否则按普通字段（连同引号）读到下一个分隔符；
//   - 空行不产生行；只有一列且为空的行也跳过；
//   - 返回行至少 fields 列（不足补空串），但不会截断第 fields 列之后的多余列。
func TSVRead(text string, fields int) [][]string {
	rows := make([][]string, 0)
	row := make([]string, 0, max(1, fields))
	header := true
	endRow := func() {
		if header {
			header = false
		} else if len(row) > 1 || (len(row) > 0 && row[0] != "") {
			for len(row) < fields {
				row = append(row, "")
			}
			// 复制一份，避免后续 row = row[:0] 复用底层数组污染已返回的行。
			rows = append(rows, append([]string(nil), row...))
		}
		row = row[:0]
	}
	for i := 0; i <= len(text); {
		field := ""
		end := -1
		if i < len(text) && text[i] == '"' {
			j := i + 1
			var quoted strings.Builder
			for j < len(text) {
				if text[j] == '"' {
					if j+1 < len(text) && text[j+1] == '"' {
						quoted.WriteByte('"')
						j += 2
						continue
					}
					break
				}
				quoted.WriteByte(text[j])
				j++
			}
			if j < len(text) && (j+1 == len(text) || text[j+1] == '\t' || text[j+1] == '\r' || text[j+1] == '\n') {
				field = quoted.String()
				end = j + 1
			}
		}
		if end < 0 {
			end = i
			for end < len(text) && text[end] != '\t' && text[end] != '\r' && text[end] != '\n' {
				end++
			}
			field = text[i:end]
		}
		row = append(row, field)
		if end >= len(text) {
			endRow()
			break
		}
		if text[end] == '\t' {
			i = end + 1
			continue
		}
		i = end + 1
		if text[end] == '\r' && i < len(text) && text[i] == '\n' {
			i++
		}
		endRow()
		if i == len(text) {
			break
		}
	}
	return rows
}

// matchesOriginal 对应 Fingerprint.Matches：field 是游戏原文，或 "sha256:" +
// SHA-256(原文 UTF-8) 的前 16 位十六进制（大小写不敏感）。
func matchesOriginal(field, original string) bool {
	if !strings.HasPrefix(field, "sha256:") {
		return field == original
	}
	digest := sha256.Sum256([]byte(original))
	encoded := hex.EncodeToString(digest[:8])
	return len(field) == len("sha256:")+16 && strings.EqualFold(field[len("sha256:"):], encoded)
}

// scenarioLine 是剧本的一行：正文（不含行尾）、行尾、以及是否消息行。
type scenarioLine struct {
	Text    string
	Ending  string
	Message bool
}

// scenarioLines 对应 ScenarioText.Lines：Shift-JIS/CP932，或带 UTF-8 BOM 的 UTF-8。
//
// 消息行判定是翻译能否生效的关键：首字符（跳过 Unicode 空白）不是 ';'、'$'、'【'
// 才算消息。';' 是注释/'$' 是命令/'【' 是角色名标签，这些行即使 text.tsv 有相同
// 行号也不能替换。
func scenarioLines(data []byte) []scenarioLine {
	var text string
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		text = textcodec.DecodeLooseUtf8(data[3:])
	} else {
		text = decodeCP932(data)
	}
	var lines []scenarioLine
	for start := 0; start < len(text); {
		end := strings.IndexByte(text[start:], '\n')
		if end < 0 {
			end = len(text)
		} else {
			end += start + 1
		}
		textEnd := end
		for textEnd > start && (text[textEnd-1] == '\r' || text[textEnd-1] == '\n') {
			textEnd--
		}
		line := text[start:textEnd]
		first := firstNonSpace(line)
		message := first != 0 && first != ';' && first != '$' && first != '【'
		lines = append(lines, scenarioLine{Text: line, Ending: text[textEnd:end], Message: message})
		start = end
	}
	return lines
}

// isWhiteSpace 是 C# char.IsWhiteSpace / 原生 IsWhiteSpace 的字符集。
// 不能简单用 unicode.IsSpace：U+00A0、U+180E 等在该集合里的取舍与原版不同。
func isWhiteSpace(c rune) bool {
	return (c >= 0x09 && c <= 0x0D) || c == 0x20 || c == 0x85 || c == 0xA0 ||
		c == 0x1680 || (c >= 0x2000 && c <= 0x200A) ||
		c == 0x2028 || c == 0x2029 || c == 0x202F || c == 0x205F || c == 0x3000
}

// hasText 对应 HasText：字符串里至少有一个非空白字符。
func hasText(utf8Text string) bool {
	for _, c := range utf8Text {
		if !isWhiteSpace(c) {
			return true
		}
	}
	return false
}

// firstNonSpace 返回首个非空白字符；全是空白时返回 0（与原生 char32_t(0) 一致）。
func firstNonSpace(utf8Text string) rune {
	for _, c := range utf8Text {
		if !isWhiteSpace(c) {
			return c
		}
	}
	return 0
}
