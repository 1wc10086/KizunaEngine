package format

// 外置剧本行的可替换单元扫描/重写（对应参考 yu-format/src/scenario.rs 的
// `scan_units` / `rewrite_line`）。
//
// 555 商业作的剧情正文是「ASCII 语法 + 双字节正文」的 DSL；运行时翻译必须
// 在**字节层**定位正文 span，不能用 UTF-8 字符串下标，否则 GBK/Big5 的尾
// 字节落在 ASCII 语法区间时会把正文误当命令。本文件与 `scenario.go` 的
// 词法器同口径：双字节前导整对跳过，不校验尾字节。

// ScenarioUnitKind 是一条可替换单元的类别。
type ScenarioUnitKind int

const (
	// ScenarioUnitMacro 是 `\LC("…")` / `\LE("…")` / `\LT("…")` 等台词宏。
	ScenarioUnitMacro ScenarioUnitKind = iota
	// ScenarioUnitText 是裸文本行，或命令链之后的行内文本。
	ScenarioUnitText
)

// String 是稳定名字（导出侧 `kind` 字段与 translate.json 一致）。
func (k ScenarioUnitKind) String() string {
	if k == ScenarioUnitMacro {
		return "macro"
	}
	return "text"
}

// ScenarioUnitSpan 是行内一个可替换单元。
type ScenarioUnitSpan struct {
	// Seq 是同一条行内的出现序号（从 0 开始）。
	Seq uint32
	Kind ScenarioUnitKind
	// Name 是宏名（大写；Text 类为前导命令名，裸文本为空）。
	Name []byte
	// TextStart/TextEnd 是正文起始/结束字节（不含引号/命令）。
	TextStart, TextEnd int
	// Quote 是宏的引号定界符；Text 类为 0。
	Quote byte
}

// ScenarioReplacement 是一条替换请求（seq + 类别 + 宏名 + 已编码译文）。
type ScenarioReplacement struct {
	Seq   uint32
	Kind  ScenarioUnitKind
	Name  []byte
	Bytes []byte
}

// ScenarioRewriteErrorKind 是行重写失败类别。
type ScenarioRewriteErrorKind int

const (
	// ScenarioRewriteMissingSpan 表示找不到对应 seq/类别/宏名的 span。
	ScenarioRewriteMissingSpan ScenarioRewriteErrorKind = iota
	// ScenarioRewriteLineBreak 表示译文含换行（一行一条的 DSL 不允许）。
	ScenarioRewriteLineBreak
	// ScenarioRewriteSyntax 表示行内文本译文会改变 DSL 结构。
	ScenarioRewriteSyntax
)

// ScenarioRewriteError 是行重写失败原因（调用方保留原行并计数）。
type ScenarioRewriteError struct {
	Kind ScenarioRewriteErrorKind
	Seq  uint32
}

func (e *ScenarioRewriteError) Error() string {
	switch e.Kind {
	case ScenarioRewriteLineBreak:
		return "第 " + u32String(e.Seq) + " 个译文中含换行"
	case ScenarioRewriteSyntax:
		return "第 " + u32String(e.Seq) + " 个行内文本译文会引入注释/场景标记/命令前缀"
	default:
		return "第 " + u32String(e.Seq) + " 个替换单元在行内找不到对应 span"
	}
}

func u32String(v uint32) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// scenarioStep 按 codec 推进一个字符（语法扫描与译文转义共用）。
//
// 与参考 `yu-format/src/scenario.rs::step` 及本包 `scenario.go` 的
// `scenarioUnitLen` 同口径：ASCII 一律 1；其余按**前导表**整对前进，不校验
// 尾字节。剧本 DSL 的引号/反斜杠识别必须这样，才能让 GBK/Big5 的尾字节
// （乃至 CP932 隧道码的低位尾字节 0x22/0x5C）不被误当语法。
func scenarioStep(codec Codec, bytes []byte, at int) int {
	if at >= len(bytes) || at < 0 {
		return 1
	}
	if bytes[at] < 0x80 {
		return 1
	}
	w := codec.CharLenAt(bytes, at)
	if w < 1 {
		w = 1
	}
	return w
}

func asciiSpace(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	}
	return false
}

// skipScenarioSpace 跳过 ASCII 空白（与参考 `skip_ascii_space` 同口径）。
func skipScenarioSpace(bytes []byte, at int) int {
	for at < len(bytes) && asciiSpace(bytes[at]) {
		at++
	}
	return at
}

// scenarioQuoted 解析 `"…"` / `` `…` `` / `'…'`，返回 (inner_start, inner_end, after)。
func scenarioQuoted(codec Codec, bytes []byte, at int) (int, int, int, bool) {
	if at < 0 || at >= len(bytes) {
		return 0, 0, 0, false
	}
	quote := bytes[at]
	if quote != '"' && quote != '`' && quote != '\'' {
		return 0, 0, 0, false
	}
	i := at + 1
	for i < len(bytes) {
		if bytes[i] == '\\' && i+1 < len(bytes) && bytes[i] < 0x80 {
			i += 2
			continue
		}
		if bytes[i] == quote {
			return at + 1, i, i + 1, true
		}
		i += scenarioStep(codec, bytes, i)
	}
	return 0, 0, 0, false
}

type scenarioMacroCall struct {
	Name       []byte
	End        int
	FirstStart int
	FirstEnd   int
	Quote      byte
	HasQuote   bool
}

func scenarioMacroNameByte(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b == '_' || b == '.'
}

// scenarioMacroCall 从 `\` 起解析一个宏调用（允许无括号）。
func scenarioMacroCallParse(codec Codec, bytes []byte, at int) (scenarioMacroCall, bool) {
	var call scenarioMacroCall
	if at < 0 || at >= len(bytes) || bytes[at] != '\\' {
		return call, false
	}
	i := at + 1
	nameStart := i
	for i < len(bytes) && scenarioMacroNameByte(bytes[i]) {
		i++
	}
	if i == nameStart {
		return call, false
	}
	call.Name = bytes[nameStart:i]
	afterName := i
	i = skipScenarioSpace(bytes, i)
	if i >= len(bytes) || bytes[i] != '(' {
		call.End = afterName
		return call, true
	}
	open := i
	depth := 0
	argStart := skipScenarioSpace(bytes, open+1)
	for i < len(bytes) {
		b := bytes[i]
		if b == '"' || b == '`' || b == '\'' {
			start, end, after, ok := scenarioQuoted(codec, bytes, i)
			if !ok {
				call.End = len(bytes)
				return call, true
			}
			if !call.HasQuote && i == argStart {
				call.FirstStart, call.FirstEnd = start, end
				call.Quote = b
				call.HasQuote = true
			}
			i = after
			continue
		}
		switch b {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				call.End = i + 1
				return call, true
			}
		}
		i += scenarioStep(codec, bytes, i)
	}
	call.End = len(bytes)
	return call, true
}

// scenarioDialogueMacro 判定 BGM/台词宏：1~3 个字母且首字母是 L。
func scenarioDialogueMacro(name []byte) bool {
	if len(name) < 1 || len(name) > 3 {
		return false
	}
	for _, b := range name {
		if !(b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z') {
			return false
		}
	}
	first := name[0]
	return first == 'L' || first == 'l'
}

func scenarioUpperName(name []byte) []byte {
	out := make([]byte, len(name))
	for i, b := range name {
		if b >= 'a' && b <= 'z' {
			b -= 'a' - 'A'
		}
		out[i] = b
	}
	return out
}

// ScanScenarioUnits 扫描一行，返回可替换 span（按出现顺序，Seq 0 起）。
//
// `state` 跨行维护块注释；调用方每个文件从零值 `ScenarioLexState` 开始。
func ScanScenarioUnits(codec Codec, line []byte, state *ScenarioLexState) []ScenarioUnitSpan {
	if state == nil {
		state = &ScenarioLexState{}
	}
	var units []ScenarioUnitSpan
	i := 0
	commandEnd := 0
	sawCommand := false
	contentStart := -1
	commentAt := -1
	hasContent := false
	for i < len(line) {
		if state.BlockComment {
			if line[i] == '*' && i+1 < len(line) && line[i+1] == '/' {
				state.BlockComment = false
				i += 2
			} else {
				i += scenarioStep(codec, line, i)
			}
			continue
		}
		if line[i] == '/' && i+1 < len(line) && line[i+1] == '*' {
			if hasContent && commentAt < 0 {
				commentAt = i
			}
			state.BlockComment = true
			i += 2
			continue
		}
		if line[i] == '/' && i+1 < len(line) && line[i+1] == '/' {
			if hasContent && commentAt < 0 {
				commentAt = i
			}
			break
		}
		if !hasContent && !asciiSpace(line[i]) {
			contentStart = i
			hasContent = true
		}
		if line[i] == '\\' {
			if call, ok := scenarioMacroCallParse(codec, line, i); ok {
				sawCommand = true
				commandEnd = call.End
				if scenarioDialogueMacro(call.Name) && call.HasQuote {
					units = append(units, ScenarioUnitSpan{
						Seq: uint32(len(units)), Kind: ScenarioUnitMacro,
						Name: scenarioUpperName(call.Name),
						TextStart: call.FirstStart, TextEnd: call.FirstEnd,
						Quote: call.Quote,
					})
				}
				if call.End > i+1 {
					i = call.End
				} else {
					i++
				}
				continue
			}
		}
		i += scenarioStep(codec, line, i)
	}
	if len(units) != 0 {
		return units
	}
	if !hasContent {
		return units
	}
	if line[contentStart] == '#' {
		return units
	}
	textStart := contentStart
	if sawCommand {
		at := commandEnd
		for {
			next := skipScenarioSpace(line, at)
			if next < len(line) && line[next] == '\\' {
				if call, ok := scenarioMacroCallParse(codec, line, next); ok {
					at = call.End
					continue
				}
			}
			at = next
			break
		}
		textStart = skipScenarioSpace(line, at)
	}
	if textStart >= len(line) {
		return units
	}
	end := len(line)
	if commentAt >= 0 {
		end = commentAt
	}
	if end <= textStart {
		return units
	}
	for end > textStart && asciiSpace(line[end-1]) {
		end--
	}
	if end > textStart {
		units = append(units, ScenarioUnitSpan{
			Seq: 0, Kind: ScenarioUnitText,
			TextStart: textStart, TextEnd: end,
		})
	}
	return units
}

// RewriteScenarioLine 按 replacements 重写一行；任一替换找不到 span 就整行失败。
func RewriteScenarioLine(codec Codec, line []byte, state *ScenarioLexState, replacements []ScenarioReplacement) ([]byte, *ScenarioRewriteError) {
	units := ScanScenarioUnits(codec, line, state)
	type edit struct {
		start, end int
		bytes      []byte
	}
	edits := make([]edit, 0, len(replacements))
	for _, replacement := range replacements {
		if len(replacement.Bytes) == 0 {
			continue
		}
		for _, b := range replacement.Bytes {
			if b == '\r' || b == '\n' {
				return nil, &ScenarioRewriteError{Kind: ScenarioRewriteLineBreak, Seq: replacement.Seq}
			}
		}
		var unit *ScenarioUnitSpan
		for u := range units {
			candidate := &units[u]
			if candidate.Seq != replacement.Seq || candidate.Kind != replacement.Kind {
				continue
			}
			if candidate.Kind == ScenarioUnitText ||
				string(candidate.Name) == string(scenarioUpperName(replacement.Name)) {
				unit = candidate
				break
			}
		}
		if unit == nil {
			return nil, &ScenarioRewriteError{Kind: ScenarioRewriteMissingSpan, Seq: replacement.Seq}
		}
		if unit.Kind == ScenarioUnitText {
			trimmed := replacement.Bytes
			for len(trimmed) > 0 && asciiSpace(trimmed[0]) {
				trimmed = trimmed[1:]
			}
			comment := false
			for k := 0; k+1 < len(replacement.Bytes); k++ {
				pair := string(replacement.Bytes[k : k+2])
				if pair == "//" || pair == "/*" {
					comment = true
					break
				}
			}
			if comment || (len(trimmed) > 0 && (trimmed[0] == '#' || trimmed[0] == '\\')) {
				return nil, &ScenarioRewriteError{Kind: ScenarioRewriteSyntax, Seq: replacement.Seq}
			}
		}
		bytes := replacement.Bytes
		if unit.Quote != 0 {
			escaped := make([]byte, 0, len(bytes)+4)
			at := 0
			for at < len(bytes) {
				width := scenarioStep(codec, bytes, at)
				if width > len(bytes)-at {
					width = len(bytes) - at
				}
				if width == 1 && (bytes[at] == unit.Quote || bytes[at] == '\\') {
					escaped = append(escaped, '\\')
				}
				escaped = append(escaped, bytes[at:at+width]...)
				at += width
			}
			bytes = escaped
		}
		edits = append(edits, edit{start: unit.TextStart, end: unit.TextEnd, bytes: bytes})
	}
	// 按起始位置排序（span 天然有序，请求顺序可能与行内顺序不同）。
	for i := 1; i < len(edits); i++ {
		for j := i; j > 0 && edits[j-1].start > edits[j].start; j-- {
			edits[j-1], edits[j] = edits[j], edits[j-1]
		}
	}
	out := make([]byte, 0, len(line))
	cursor := 0
	for _, e := range edits {
		if e.start < cursor || e.end > len(line) || e.start < 0 || e.end < e.start {
			continue
		}
		out = append(out, line[cursor:e.start]...)
		out = append(out, e.bytes...)
		cursor = e.end
	}
	out = append(out, line[cursor:]...)
	return out, nil
}
