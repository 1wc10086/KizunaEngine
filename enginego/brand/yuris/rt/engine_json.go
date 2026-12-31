package rt

import (
	"sort"
	"strconv"
	"strings"
)

// 最小 JSON 模型（对应参考 yu-engine/src/json.rs 的 Value/parse/to_pretty/
// to_compact）。
//
// 为什么运行核自己需要一份：`codecs.json` 是补丁编码的唯一显式声明入口，
// 解析结果直接决定整包文本怎么解；用 `encoding/json` 有两个问题 ——
//  1. 数值会走 float64，而这里的消费方（厚配置里的版本/开关）要的是精确
//     整数，浮点往返会让 `495` 变成 `495.0000000001` 这类脏值；
//  2. 键序不稳定（map 迭代），诊断/日志里的对象必须逐字节可复现。
//
// 与 diag 的 Json 是**不同口径**：diag 那份只覆盖诊断自有 schema（无浮点、
// 字节串语义），这份是通用值模型（支持浮点与任意嵌套）。两者不合并，因为
// 合并要么让 diag 丢掉「字节串逐字节往返」的严格性，要么让本文件承担
// 不需要的字节串规则。
//
// 对象用有序键表（不是 map）：`to_pretty`/`to_compact` 的键序必须稳定，
// 排序只在解析完成后做一次。这里直接以字典序建表（等价 Rust BTreeMap）。

// JSONKind 是值种类。
type JSONKind int

const (
	JSONNull JSONKind = iota
	JSONBool
	JSONNumber
	JSONString
	JSONArray
	JSONObject
)

// String 是种类名（诊断用）。
func (k JSONKind) String() string {
	switch k {
	case JSONBool:
		return "bool"
	case JSONNumber:
		return "number"
	case JSONString:
		return "string"
	case JSONArray:
		return "array"
	case JSONObject:
		return "object"
	default:
		return "null"
	}
}

// JSONValue 是一个 JSON 值。
type JSONValue struct {
	Kind JSONKind
	Bool bool
	// Num 是数值（整数与浮点共用 f64；输出时整数值回写为整数形态）。
	Num float64
	Str string
	Arr []JSONValue
	// ObjKeys 是对象键（字典序）；Obj 是键 → 值。
	//
	// 单独存键表是为了让 AsObject 能按稳定顺序遍历；Rust 版是 BTreeMap，
	// Go 的 map 没有序，所以键表就是「有序」这一事实的载体。
	ObjKeys []string
	Obj     map[string]JSONValue
}

// JSONNullValue 返回 null。
func JSONNullValue() JSONValue { return JSONValue{Kind: JSONNull} }

// JSONBoolValue 构造布尔值。
func JSONBoolValue(v bool) JSONValue { return JSONValue{Kind: JSONBool, Bool: v} }

// JSONNumberValue 构造数值。
func JSONNumberValue(v float64) JSONValue { return JSONValue{Kind: JSONNumber, Num: v} }

// JSONStringValue 构造字符串。
func JSONStringValue(v string) JSONValue { return JSONValue{Kind: JSONString, Str: v} }

// JSONArrayValue 构造数组。
func JSONArrayValue(items []JSONValue) JSONValue {
	return JSONValue{Kind: JSONArray, Arr: items}
}

// JSONObjectValue 构造对象（键表按字典序建立，保证输出稳定）。
func JSONObjectValue(entries map[string]JSONValue) JSONValue {
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return JSONValue{Kind: JSONObject, ObjKeys: keys, Obj: entries}
}

// Get 按键取值。
func (v JSONValue) Get(key string) (JSONValue, bool) {
	if v.Kind != JSONObject {
		return JSONValue{}, false
	}
	out, ok := v.Obj[key]
	return out, ok
}

// AsStr 取字符串。
func (v JSONValue) AsStr() (string, bool) {
	return v.StringValue()
}

// StringValue 是 AsStr 的别名（部分调用点按值返回更自然）。
func (v JSONValue) StringValue() (string, bool) {
	if v.Kind != JSONString {
		return "", false
	}
	return v.Str, true
}

// AsBool 取布尔值。
func (v JSONValue) AsBool() (bool, bool) {
	if v.Kind != JSONBool {
		return false, false
	}
	return v.Bool, true
}

// AsNumber 取数值。
func (v JSONValue) AsNumber() (float64, bool) {
	if v.Kind != JSONNumber {
		return 0, false
	}
	return v.Num, true
}

// AsUint64 取非负整数值（参考 `as_u64` 口径：非有限/负数/非整数返回 false）。
func (v JSONValue) AsUint64() (uint64, bool) {
	return v.UintValue()
}

// UintValue 是 AsUint64 的别名。
//
// 参考 `serde_json::as_u64` 只接受非负**整数**；旧实现直接截断小数，
// 坐标写错成 `1.5` 会被静默当成 1。这里保持整数口径（对合法导出无差异）。
func (v JSONValue) UintValue() (uint64, bool) {
	n, ok := v.AsNumber()
	if !ok || n < 0 || n != n || n != float64(uint64(n)) { // NaN / 负数 / 小数
		return 0, false
	}
	return uint64(n), true
}

// AsArray 取数组。
func (v JSONValue) AsArray() ([]JSONValue, bool) {
	if v.Kind != JSONArray {
		return nil, false
	}
	return v.Arr, true
}

// AsObject 取对象（返回键 → 值；键序需用 ObjKeys/Keys 取）。
func (v JSONValue) AsObject() (map[string]JSONValue, bool) {
	if v.Kind != JSONObject {
		return nil, false
	}
	return v.Obj, true
}

// Keys 返回对象键（字典序）。
func (v JSONValue) Keys() []string {
	if v.Kind != JSONObject {
		return nil
	}
	return v.ObjKeys
}

// IsNull 报告是否 null。
func (v JSONValue) IsNull() bool { return v.Kind == JSONNull }

// ParseJSONValue 解析一个 JSON 值（严格：拒绝尾随数据）。
func ParseJSONValue(text string) (JSONValue, error) {
	parser := jsonParser{src: text}
	parser.skipWS()
	value, err := parser.value()
	if err != nil {
		return JSONValue{}, err
	}
	parser.skipWS()
	if parser.at != len(parser.src) {
		return JSONValue{}, jsonErr("json: " + strconv.Itoa(len(parser.src)-parser.at) + " trailing bytes")
	}
	return value, nil
}

// parseJSONValue 是 ParseJSONValue 的内部别名（patch.go 的读码表路径用）。
func parseJSONValue(text string) (JSONValue, error) { return ParseJSONValue(text) }

// enter 在容器入口处递增嵌套计数；超限显式报错（避免深递归打穿栈）。
func (p *jsonParser) enter() (struct{}, error) {
	if p.depth >= jsonMaxDepth {
		return struct{}{}, jsonErr("json: 嵌套超过 " + strconv.Itoa(jsonMaxDepth) +
			" 层 at offset " + strconv.Itoa(p.at))
	}
	p.depth++
	return struct{}{}, nil
}

// leave 在容器出口处递减嵌套计数。
func (p *jsonParser) leave() { p.depth-- }

// jsonErr 构造 error（避免在本文件引入 errors/fmt 依赖）。
type jsonErr string

func (e jsonErr) Error() string { return string(e) }

type jsonParser struct {
	src string
	at  int
	// depth 是当前容器嵌套深度。translate.json 可达 128 MiB，若没有上限，
	// 恶意/损坏文件可以把递归栈打穿（每个 value→array/object 调用都占用
	// 一帧）。上限对齐 encoding/json 的默认容忍范围之外一个保守值。
	depth int
}

// jsonMaxDepth 是嵌套上限（与 encoding/json 的 10000 相比保守；本仓库
// 读的配置/清单最大嵌套是 4 层）。
const jsonMaxDepth = 128

func (p *jsonParser) skipWS() {
	for p.at < len(p.src) {
		switch p.src[p.at] {
		case ' ', '\t', '\r', '\n':
			p.at++
		default:
			return
		}
	}
}

func (p *jsonParser) peek() (byte, bool) {
	if p.at >= len(p.src) {
		return 0, false
	}
	return p.src[p.at], true
}

func (p *jsonParser) expect(b byte) error {
	c, ok := p.peek()
	if !ok || c != b {
		return jsonErr("json: expected `" + string(b) + "` at offset " + strconv.Itoa(p.at))
	}
	p.at++
	return nil
}

func (p *jsonParser) value() (JSONValue, error) {
	c, ok := p.peek()
	if !ok {
		return JSONValue{}, jsonErr("json: unexpected end at offset " + strconv.Itoa(p.at))
	}
	switch {
	case c == '{':
		if _, err := p.enter(); err != nil {
			return JSONValue{}, err
		}
		defer p.leave()
		return p.object()
	case c == '[':
		if _, err := p.enter(); err != nil {
			return JSONValue{}, err
		}
		defer p.leave()
		return p.array()
	case c == '"':
		s, err := p.string()
		if err != nil {
			return JSONValue{}, err
		}
		return JSONStringValue(s), nil
	case c == 't':
		return p.literal("true", JSONBoolValue(true))
	case c == 'f':
		return p.literal("false", JSONBoolValue(false))
	case c == 'n':
		return p.literal("null", JSONNullValue())
	case c == '-' || (c >= '0' && c <= '9'):
		return p.number()
	}
	return JSONValue{}, jsonErr("json: unexpected byte at offset " + strconv.Itoa(p.at))
}

func (p *jsonParser) literal(word string, value JSONValue) (JSONValue, error) {
	if p.at+len(word) > len(p.src) || p.src[p.at:p.at+len(word)] != word {
		return JSONValue{}, jsonErr("json: bad literal at offset " + strconv.Itoa(p.at))
	}
	p.at += len(word)
	return value, nil
}

func (p *jsonParser) object() (JSONValue, error) {
	if err := p.expect('{'); err != nil {
		return JSONValue{}, err
	}
	entries := map[string]JSONValue{}
	p.skipWS()
	if c, ok := p.peek(); ok && c == '}' {
		p.at++
		return JSONObjectValue(entries), nil
	}
	for {
		p.skipWS()
		key, err := p.string()
		if err != nil {
			return JSONValue{}, err
		}
		p.skipWS()
		if err := p.expect(':'); err != nil {
			return JSONValue{}, err
		}
		p.skipWS()
		value, err := p.value()
		if err != nil {
			return JSONValue{}, err
		}
		entries[key] = value
		p.skipWS()
		c, ok := p.peek()
		if !ok {
			return JSONValue{}, jsonErr("json: unterminated object at offset " + strconv.Itoa(p.at))
		}
		if c == ',' {
			p.at++
			continue
		}
		if c == '}' {
			p.at++
			return JSONObjectValue(entries), nil
		}
		return JSONValue{}, jsonErr("json: expected , or } at offset " + strconv.Itoa(p.at))
	}
}

func (p *jsonParser) array() (JSONValue, error) {
	if err := p.expect('['); err != nil {
		return JSONValue{}, err
	}
	items := []JSONValue{}
	p.skipWS()
	if c, ok := p.peek(); ok && c == ']' {
		p.at++
		return JSONArrayValue(items), nil
	}
	for {
		p.skipWS()
		value, err := p.value()
		if err != nil {
			return JSONValue{}, err
		}
		items = append(items, value)
		p.skipWS()
		c, ok := p.peek()
		if !ok {
			return JSONValue{}, jsonErr("json: unterminated array at offset " + strconv.Itoa(p.at))
		}
		if c == ',' {
			p.at++
			continue
		}
		if c == ']' {
			p.at++
			return JSONArrayValue(items), nil
		}
		return JSONValue{}, jsonErr("json: expected , or ] at offset " + strconv.Itoa(p.at))
	}
}

func (p *jsonParser) string() (string, error) {
	if err := p.expect('"'); err != nil {
		return "", err
	}
	var b strings.Builder
	for p.at < len(p.src) {
		c := p.src[p.at]
		switch {
		case c == '"':
			p.at++
			return b.String(), nil
		case c == '\\':
			p.at++
			e, ok := p.peek()
			if !ok {
				return "", jsonErr("json: unterminated escape")
			}
			p.at++
			switch e {
			case '"':
				b.WriteByte('"')
			case '\\':
				b.WriteByte('\\')
			case '/':
				b.WriteByte('/')
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'u':
				r, err := p.hex4()
				if err != nil {
					return "", err
				}
				// 代理对：高代理后紧跟 \u 低代理时合成一个码点。
				if r >= 0xD800 && r <= 0xDBFF && p.at+1 < len(p.src) &&
					p.src[p.at] == '\\' && p.src[p.at+1] == 'u' {
					p.at += 2
					low, err := p.hex4Direct()
					if err == nil && low >= 0xDC00 && low <= 0xDFFF {
						combined := 0x10000 + (int(r)-0xD800)<<10 + (int(low) - 0xDC00)
						b.WriteRune(rune(combined))
						continue
					}
					// 低代理非法：高代理本身按替换符写入（宽容处理，不让整份
					// 配置因一个坏码点失效）。
					b.WriteRune('\uFFFD')
					continue
				}
				if r >= 0xD800 && r <= 0xDFFF {
					b.WriteRune('\uFFFD')
					continue
				}
				b.WriteRune(rune(r))
			default:
				return "", jsonErr("json: bad escape at offset " + strconv.Itoa(p.at-1))
			}
		case c < 0x20:
			return "", jsonErr("json: raw control byte in string at offset " + strconv.Itoa(p.at))
		default:
			// UTF-8 按原字节推进；非法 UTF-8 由上游 strings.ToValidUTF8 处理。
			b.WriteByte(c)
			p.at++
		}
	}
	return "", jsonErr("json: unterminated string")
}

// hex4 读 `\uXXXX` 的 4 位十六进制（p.at 指向第一个 hex 字符）。
func (p *jsonParser) hex4() (uint16, error) {
	if p.at+4 > len(p.src) {
		return 0, jsonErr("json: truncated \\u escape")
	}
	text := p.src[p.at : p.at+4]
	v, err := strconv.ParseUint(text, 16, 16)
	if err != nil {
		return 0, jsonErr("json: bad \\u escape")
	}
	p.at += 4
	return uint16(v), nil
}

// hex4Direct 在已跳过的 `\u` 之后读 4 位十六进制。
func (p *jsonParser) hex4Direct() (uint16, error) { return p.hex4() }

func (p *jsonParser) number() (JSONValue, error) {
	start := p.at
	if c, ok := p.peek(); ok && c == '-' {
		p.at++
	}
	for p.at < len(p.src) && p.src[p.at] >= '0' && p.src[p.at] <= '9' {
		p.at++
	}
	if c, ok := p.peek(); ok && c == '.' {
		p.at++
		for p.at < len(p.src) && p.src[p.at] >= '0' && p.src[p.at] <= '9' {
			p.at++
		}
	}
	if c, ok := p.peek(); ok && (c == 'e' || c == 'E') {
		p.at++
		if c2, ok2 := p.peek(); ok2 && (c2 == '+' || c2 == '-') {
			p.at++
		}
		for p.at < len(p.src) && p.src[p.at] >= '0' && p.src[p.at] <= '9' {
			p.at++
		}
	}
	text := p.src[start:p.at]
	v, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return JSONValue{}, jsonErr("json: bad number `" + text + "`")
	}
	return JSONNumberValue(v), nil
}

// ToPretty 是稳定缩进输出（双空格缩进，末尾换行；对应 Rust to_pretty）。
func (v JSONValue) ToPretty() string {
	var b strings.Builder
	v.writeIndented(&b, 0)
	b.WriteByte('\n')
	return b.String()
}

// ToCompact 是单行输出（JSONL 口径，不含行尾换行；对应 Rust to_compact）。
func (v JSONValue) ToCompact() string {
	var b strings.Builder
	v.writeFlat(&b)
	return b.String()
}

func (v JSONValue) writeFlat(out *strings.Builder) {
	switch v.Kind {
	case JSONNull:
		out.WriteString("null")
	case JSONBool:
		if v.Bool {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case JSONNumber:
		out.WriteString(formatJSONNumber(v.Num))
	case JSONString:
		writeJSONString(out, v.Str)
	case JSONArray:
		out.WriteByte('[')
		for i, item := range v.Arr {
			if i > 0 {
				out.WriteByte(',')
			}
			item.writeFlat(out)
		}
		out.WriteByte(']')
	case JSONObject:
		out.WriteByte('{')
		for i, key := range v.ObjKeys {
			if i > 0 {
				out.WriteByte(',')
			}
			writeJSONString(out, key)
			out.WriteByte(':')
			v.Obj[key].writeFlat(out)
		}
		out.WriteByte('}')
	}
}

func (v JSONValue) writeIndented(out *strings.Builder, indent int) {
	switch v.Kind {
	case JSONNull:
		out.WriteString("null")
	case JSONBool:
		if v.Bool {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case JSONNumber:
		out.WriteString(formatJSONNumber(v.Num))
	case JSONString:
		writeJSONString(out, v.Str)
	case JSONArray:
		if len(v.Arr) == 0 {
			out.WriteString("[]")
			return
		}
		out.WriteString("[\n")
		for i, item := range v.Arr {
			pushJSONIndent(out, indent+1)
			item.writeIndented(out, indent+1)
			if i+1 < len(v.Arr) {
				out.WriteByte(',')
			}
			out.WriteByte('\n')
		}
		pushJSONIndent(out, indent)
		out.WriteByte(']')
	case JSONObject:
		if len(v.ObjKeys) == 0 {
			out.WriteString("{}")
			return
		}
		out.WriteString("{\n")
		for i, key := range v.ObjKeys {
			pushJSONIndent(out, indent+1)
			writeJSONString(out, key)
			out.WriteString(": ")
			v.Obj[key].writeIndented(out, indent+1)
			if i+1 < len(v.ObjKeys) {
				out.WriteByte(',')
			}
			out.WriteByte('\n')
		}
		pushJSONIndent(out, indent)
		out.WriteByte('}')
	}
}

func pushJSONIndent(out *strings.Builder, indent int) {
	for i := 0; i < indent; i++ {
		out.WriteString("  ")
	}
}

// formatJSONNumber 复刻 Rust 的数值输出口径：整数值（且绝对值 < 9e15）按
// 整数写，其余按 Go 的最短表示。
//
// 为什么不用 `%g`：`%g` 在 1e6 量级会切到科学记数法，而脚本配置里的数值
// 都应是普通整数形态；Rust 的 `{}` 对 f64 也是「无指数除非必要」。
func formatJSONNumber(v float64) string {
	if v == float64(int64(v)) && v > -9e15 && v < 9e15 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// writeJSONString 是 JSON 字符串转义（与 project.go 的 jsonEscape 同口径）。
func writeJSONString(out *strings.Builder, text string) {
	out.WriteByte('"')
	for _, r := range text {
		switch r {
		case '"':
			out.WriteString("\\\"")
		case '\\':
			out.WriteString("\\\\")
		case '\n':
			out.WriteString("\\n")
		case '\r':
			out.WriteString("\\r")
		case '\t':
			out.WriteString("\\t")
		default:
			if r < 0x20 {
				out.WriteString("\\u00")
				const digits = "0123456789abcdef"
				out.WriteByte(digits[(r>>4)&0xF])
				out.WriteByte(digits[r&0xF])
			} else {
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('"')
}

// utf8Valid 报告字节是否构成完整合法 UTF-8。
func utf8Valid(data []byte) bool {
	for i := 0; i < len(data); {
		b := data[i]
		if b < 0x80 {
			i++
			continue
		}
		var width int
		var min, max byte = 0x80, 0xBF
		switch {
		case b&0xE0 == 0xC0:
			width = 2
			if b < 0xC2 {
				return false // overlong
			}
		case b&0xF0 == 0xE0:
			width = 3
		case b&0xF8 == 0xF0:
			width = 4
			if b > 0xF4 {
				return false
			}
		default:
			return false
		}
		if i+width > len(data) {
			return false
		}
		for k := 1; k < width; k++ {
			if data[i+k] < min || data[i+k] > max {
				return false
			}
		}
		i += width
	}
	return true
}
