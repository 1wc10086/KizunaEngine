package format

// 5xx 独立剧本 DSL 的词法器（字节级，codec-aware）。
//
// 555 商业作的剧情正文是 `scenario/*.txt` 文本 DSL（`#标签`、`\命令(args)`、
// `//` 注释），由包内 `es_scenario_*.yst` 解释。`PRODUCT[COM=22]` 是官方
// 词法器：把一行切成 token，文本写入字符串数组、类型码写入整数数组、
// token 数写入 `LET`。
//
// 证据（参考 `crates/yu-rt/src/other/scenario.rs`，官方处理体 0x45a9dc /
// `FUN_0045a874`）：
//
//   - 输出数组由 `PRODUCT` 的 `PINT2`/`PINT3` 指定，**不是** `LET`；`PINT`
//     是行缓冲/位置指针。本包只做词法，不碰变量。
//   - 每行至少一个 token：行尾 CR（类型码 0，文本 `"\r"`）。`//` 注释行只有
//     这一个 token。
//   - 符号专用码：`\`=0x33、`(`=0x34、`)`=0x35、`,`=0x36、`@`=0x37、
//     `$`=0x38、`#`=0x39。`#=` 仍是一个 0x39 token，文本只有 `"#"`，前进
//     2 字节；后面的词才是标签名。
//   - 运算符（`0x879ca0` 表）：`++`=0x0b、`+=`=0x0c、`-=`=0x0d、`*=`=0x0e、
//     `/=`=0x0f。
//   - 字符串 `"..."` = 0x1f，遇 `"` 或 CR 结束。
//   - 单个未归类标点 = 0x10，文本 = 该字节。
//   - `;` 跳过（不产生 token）。
//   - 标识符/数字 = 0x20。证据不是 COM=22 的内部状态码，而是消费方
//     `es_scenario_parser.yst` 按 `== 32` 判标识符、`== 57` 判 `#`。
//   - 空行 = **0 个 token**；有 CR 的行才产出 EOL token。
//   - 块注释 `/* ... */` 跨行：状态由调用方在行间保存（`ScenarioLexState`）。
//
// 与 ASCII 语法相邻的正文是双字节 codec（CP932/GBK/Big5）字节：扫描一律按
// `Codec.IsLead` 整对跳，**不校验尾字节**，否则尾字节恰好等于引号、斜杠或
// `*` 时会把正文误判成语法。UTF-8 是参考实现之外的扩展，按完整字符步进。

// ScenarioEOLCode 是行尾 token 的类型码。
//
// 官方 `FUN_0045a9dc` 在 CR / `//` / 行尾写出的 INT 元素是 `(low=0, high=0)`，
// 文本固定为 `"\r"`，因此类型码是 **0**，不是文本字节 0x0d。
const ScenarioEOLCode int64 = 0

// ScenarioToken 是一个 DSL token。
type ScenarioToken struct {
	// Code 是 token 类型码（见模块文档）。
	Code int64
	// Text 是 token 原始字节（不含外围引号）。
	Text []byte
}

// ScenarioLexState 是跨行词法状态（`/* ... */` 块注释）。
//
// 值语义可复制：调用方按行调用 `TokenizeScenarioLineStateful` 时持有同一个
// 实例，块注释未闭合则由下一行继续。
type ScenarioLexState struct {
	BlockComment bool
}

// TokenizeScenarioLine 是从新行开始的词法包装（块注释状态从零起）。
//
// 只用于单行/测试；逐行解释剧本时用 `TokenizeScenarioLineStateful`。
func TokenizeScenarioLine(line []byte, codec Codec) []ScenarioToken {
	var state ScenarioLexState
	return TokenizeScenarioLineStateful(line, codec, &state)
}

// TokenizeScenarioLineStateful 把一行 DSL 切成 token；`state` 跨行保存块注释。
//
// `line` 可带行尾 CR/LF；行尾 / 注释 token 由官方规则生成（见
// `ScenarioEOLCode`）。空行 = 0 个 token。
func TokenizeScenarioLineStateful(line []byte, codec Codec, state *ScenarioLexState) []ScenarioToken {
	if state == nil {
		state = &ScenarioLexState{}
	}
	out := make([]ScenarioToken, 0, 8)
	i := 0
	n := len(line)
	for i < n {
		// 块注释：不产生普通 token；行内 CR 仍写 EOL，`*/` 后回到正常词法。
		if state.BlockComment {
			for i < n {
				if line[i] == '\r' {
					out = append(out, ScenarioToken{Code: ScenarioEOLCode, Text: []byte{0x0d}})
					i++
					continue
				}
				if line[i] == '*' && i+1 < n && line[i+1] == '/' {
					state.BlockComment = false
					i += 2
					break
				}
				i += scenarioUnitLen(codec, line, i)
			}
			if state.BlockComment {
				break
			}
			continue
		}
		b := line[i]
		switch {
		case b == ' ' || b == '\t' || b == '\n':
			i++
		case b == ';':
			// 官方直接跳过，不产生 token。
			i++
		case b == '\r':
			out = append(out, ScenarioToken{Code: ScenarioEOLCode, Text: []byte{0x0d}})
			i++
		case b == '/' && i+1 < n && line[i+1] == '/':
			// 注释：只保留行尾 CR token，不输出 `//` 文本。
			out = append(out, ScenarioToken{Code: ScenarioEOLCode, Text: []byte{0x0d}})
			i = n
		case b == '#' || b == '\\' || b == '(' || b == ')' || b == ',' || b == '@' || b == '$':
			code := scenarioSymbolCode(b)
			// `#=` 是**一个** token（码仍归 `#`），后面的词才是标签名。
			// 切成 `#` + `=` 会让官方把 `=` 注册成标签名，多个剧本文件的
			// `#=<file>_rp0` 互相重复。
			if b == '#' && i+1 < n && line[i+1] == '=' {
				out = append(out, ScenarioToken{Code: code, Text: []byte{'#'}})
				i += 2
				continue
			}
			out = append(out, ScenarioToken{Code: code, Text: []byte{b}})
			i++
		case b == '"':
			start := i + 1
			j := start
			for j < n && line[j] != '"' && line[j] != '\r' {
				j += scenarioUnitLen(codec, line, j)
			}
			out = append(out, ScenarioToken{Code: 0x1f, Text: append([]byte(nil), line[start:min(j, n)]...)})
			i = j + 1
			if i > n {
				i = n
			}
		case b == '/' && i+1 < n && line[i+1] == '*':
			state.BlockComment = true
			i += 2
		case b == '-' && i+1 < n && line[i+1] == '=':
			out = append(out, ScenarioToken{Code: 0x0d, Text: []byte("-=")})
			i += 2
		case b == '+' || b == '*' || b == '/':
			// 运算符表 `0x879ca0`：`++` `+=` `*=` `/=` → 0x0b..0x0f；
			// 单个运算符走未归类分支 0x10。
			var code int64 = -1
			var text []byte
			if i+1 < n {
				switch {
				case b == '+' && line[i+1] == '+':
					code, text = 0x0b, []byte("++")
				case b == '+' && line[i+1] == '=':
					code, text = 0x0c, []byte("+=")
				case b == '*' && line[i+1] == '=':
					code, text = 0x0e, []byte("*=")
				case b == '/' && line[i+1] == '=':
					code, text = 0x0f, []byte("/=")
				}
			}
			if code < 0 {
				out = append(out, ScenarioToken{Code: 0x10, Text: []byte{b}})
				i++
			} else {
				out = append(out, ScenarioToken{Code: code, Text: text})
				i += 2
			}
		default:
			// 词/数字（0x20）：官方字符集 = 字母/数字/`_`/`.`/`/`/前导字节，
			// 首字符额外允许 `-`；词内 `-` 结束词（`a-b` 切成 `a` + `-b`）。
			j := scenarioScanWord(line, i, codec)
			if j > i {
				out = append(out, ScenarioToken{Code: 0x20, Text: append([]byte(nil), line[i:min(j, n)]...)})
				i = min(j, n)
			} else {
				out = append(out, ScenarioToken{Code: 0x10, Text: []byte{b}})
				i++
			}
		}
	}
	return out
}

// scenarioSymbolCode 是七个小写符号的专用码表（官方 `0x45a9dc`）。
func scenarioSymbolCode(b byte) int64 {
	switch b {
	case '\\':
		return 0x33
	case '(':
		return 0x34
	case ')':
		return 0x35
	case ',':
		return 0x36
	case '@':
		return 0x37
	case '$':
		return 0x38
	default: // '#'
		return 0x39
	}
}

// scenarioUnitLen 按 codec 前导表跳两字节；UTF-8 按完整字符宽度。
//
// 官方 `FUN_0045a874` 的扫描按 `DAT_0059b0c0` 前导表跳 2 字节，**不验证**
// 尾字节/Unicode 映射；严格解码会把不透明尾字节误认成引号、分隔符或注释
// 结束。遍历必须前进：截断的前导也按 1。
func scenarioUnitLen(codec Codec, bytes []byte, i int) int {
	if codec == CodecUTF8 {
		if _, width := codec.NextChar(bytes, i); width > 0 {
			return width
		}
		return 1
	}
	if i >= 0 && i < len(bytes) && codec.IsLead(bytes[i]) {
		return 2
	}
	return 1
}

// scenarioScanWord 扫描词/数字（官方状态 0x5b–0x60），返回词尾下标。
func scenarioScanWord(line []byte, start int, codec Codec) int {
	n := len(line)
	j := start
	if j < n && line[j] == '-' {
		j++
	}
	for j < n {
		c := line[j]
		if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' ||
			c == '_' || c == '.' || c == '/' || (c >= 0x80 && codec.IsLead(c))) {
			break
		}
		j += scenarioUnitLen(codec, line, j)
	}
	return j
}
