package diag

import (
	"fmt"
	"strconv"
	"strings"
)

// hexEscape 输出 \uXXXX(小写)。抽成函数避免在两个写入路径各拼一次格式串
// —— JSON 转义的大小写必须一致,否则字节串往返虽成立但 golden 对拍会分歧。
func hexEscape(v uint32) string {
	const digits = "0123456789abcdef"
	var buf [6]byte
	buf[0] = '\\'
	buf[1] = 'u'
	for i := 0; i < 4; i++ {
		buf[5-i] = digits[(v>>(4*uint(i)))&0xF]
	}
	return string(buf[:])
}

// 最小确定性 JSON（仅覆盖 diag 自有 schema）。
//
// 为什么不用 encoding/json：
//  1. **字节串往返**：数据位置里的路径是 CP932 原始字节，不是 UTF-8。
//     标准库会把非法 UTF-8 替换成 U+FFFD，路径就再也回不来。这里把每个字节
//     写成可打印 ASCII 或 `\u00XX`，做到逐字节往返（A2/A3 契约的一部分）。
//  2. **确定性**：键序固定、无 HTML 转义、数字只走整数；同一 Diag 序列化
//     结果必须逐字节相同（golden 对拍的前提）。
//
// 与参考实现 yu-log/src/json.rs 同形：严格解析（拒绝尾随数据、重复键、
// 孤立代理、前导零），不支持浮点。

// Json 是最小 JSON 值模型。字段用切片而非 map，保证键序稳定且允许读取时
// 按名查找（重复键在解析期就报错，所以无需 map 的去重语义）。
type Json struct {
	Kind JsonKind
	Bool bool
	Int  int64
	Str  string
	// Bytes 标记该字符串是否按“字节串”规则写出（每字节 \u00XX）。
	Bytes bool
	Arr   []Json
	Obj   []JsonField
}

type JsonKind int

const (
	JsonNull JsonKind = iota
	JsonBool
	JsonInt
	JsonStr
	JsonArr
	JsonObj
)

type JsonField struct {
	Key   string
	Value Json
}

// String 用于错误信息：写出值形态名而不是结构体内容（避免把整个因果链打出来）。
func (k JsonKind) String() string {
	switch k {
	case JsonNull:
		return "null"
	case JsonBool:
		return "bool"
	case JsonInt:
		return "int"
	case JsonStr:
		return "string"
	case JsonArr:
		return "array"
	default:
		return "object"
	}
}

// Get 按键取值。解析层已拒绝重复键，因此首个匹配即唯一。
func (v Json) Get(key string) (Json, bool) {
	for _, f := range v.Obj {
		if f.Key == key {
			return f.Value, true
		}
	}
	return Json{}, false
}

func (v Json) AsStr() (string, bool) {
	if v.Kind != JsonStr {
		return "", false
	}
	return v.Str, true
}

func (v Json) AsInt() (int64, bool) {
	if v.Kind != JsonInt {
		return 0, false
	}
	return v.Int, true
}

func (v Json) AsArr() ([]Json, bool) {
	if v.Kind != JsonArr {
		return nil, false
	}
	return v.Arr, true
}

// --- 写 ---

// jsonAppender 是写 JSON 转义所需的最小接口(*strings.Builder 与 *byteSliceWriter 都满足)。
//
// 用自定义接口而不是 io.Writer:io.Writer 的 Write 返回 (int, error),而这里
// 不需要错误路径(内存写入不会失败),多余的返回值只会让每个调用点多两行噪音。
type jsonAppender interface {
	WriteByte(b byte) error
	WriteRune(r rune) (int, error)
	WriteString(s string) (int, error)
}

func writeJsonString(out jsonAppender, s string) {
	out.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				out.WriteString(hexEscape(uint32(r)))
			} else {
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('"')
}

// writeJsonBytes 把任意字节写成 JSON 字符串（每字节一个 \u00XX 或可打印 ASCII）。
func writeJsonBytes(out *strings.Builder, bytes []byte) {
	out.WriteByte('"')
	for _, b := range bytes {
		switch {
		case b == '"':
			out.WriteString(`\"`)
		case b == '\\':
			out.WriteString(`\\`)
		case b >= 0x20 && b <= 0x7e:
			out.WriteByte(b)
		default:
			out.WriteString(hexEscape(uint32(b)))
		}
	}
	out.WriteByte('"')
}

// bytesFromString 还原 writeJsonBytes 产物。任何 >U+00FF 的码点都是损坏数据。
func bytesFromString(s string) ([]byte, error) {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xFF {
			return nil, fmt.Errorf("byte-string contains char U+%04X", r)
		}
		out = append(out, byte(r))
	}
	return out, nil
}

func (v Json) writeTo(out *strings.Builder) {
	switch v.Kind {
	case JsonNull:
		out.WriteString("null")
	case JsonBool:
		if v.Bool {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case JsonInt:
		out.WriteString(strconv.FormatInt(v.Int, 10))
	case JsonStr:
		if v.Bytes {
			writeJsonBytes(out, []byte(v.Str))
		} else {
			writeJsonString(out, v.Str)
		}
	case JsonArr:
		out.WriteByte('[')
		for i, e := range v.Arr {
			if i > 0 {
				out.WriteByte(',')
			}
			e.writeTo(out)
		}
		out.WriteByte(']')
	case JsonObj:
		out.WriteByte('{')
		for i, f := range v.Obj {
			if i > 0 {
				out.WriteByte(',')
			}
			writeJsonString(out, f.Key)
			out.WriteByte(':')
			f.Value.writeTo(out)
		}
		out.WriteByte('}')
	}
}

// --- 读 ---

type jsonParser struct {
	src string
	pos int
}

// ParseJson 严格解析单个 JSON 值，拒绝尾随数据。
func ParseJson(input string) (Json, error) {
	p := &jsonParser{src: input}
	v, err := p.value()
	if err != nil {
		return Json{}, err
	}
	p.ws()
	if p.pos != len(p.src) {
		return Json{}, fmt.Errorf("trailing data at byte %d", p.pos)
	}
	return v, nil
}

func (p *jsonParser) ws() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *jsonParser) value() (Json, error) {
	p.ws()
	if p.pos >= len(p.src) {
		return Json{}, fmt.Errorf("unexpected end of input")
	}
	switch c := p.src[p.pos]; {
	case c == '{':
		return p.object()
	case c == '[':
		return p.array()
	case c == '"':
		s, err := p.str()
		if err != nil {
			return Json{}, err
		}
		return Json{Kind: JsonStr, Str: s}, nil
	case c == 't':
		if err := p.literal("true"); err != nil {
			return Json{}, err
		}
		return Json{Kind: JsonBool, Bool: true}, nil
	case c == 'f':
		if err := p.literal("false"); err != nil {
			return Json{}, err
		}
		return Json{Kind: JsonBool}, nil
	case c == 'n':
		if err := p.literal("null"); err != nil {
			return Json{}, err
		}
		return Json{Kind: JsonNull}, nil
	case c == '-' || (c >= '0' && c <= '9'):
		return p.number()
	default:
		return Json{}, fmt.Errorf("unexpected character %q at byte %d", c, p.pos)
	}
}

func (p *jsonParser) literal(word string) error {
	if p.pos+len(word) > len(p.src) || p.src[p.pos:p.pos+len(word)] != word {
		return fmt.Errorf("invalid literal at byte %d", p.pos)
	}
	p.pos += len(word)
	return nil
}

func (p *jsonParser) object() (Json, error) {
	p.pos++ // '{'
	out := Json{Kind: JsonObj}
	p.ws()
	if p.pos < len(p.src) && p.src[p.pos] == '}' {
		p.pos++
		return out, nil
	}
	seen := map[string]bool{}
	for {
		p.ws()
		key, err := p.str()
		if err != nil {
			return Json{}, err
		}
		if seen[key] {
			return Json{}, fmt.Errorf("duplicate key `%s`", key)
		}
		seen[key] = true
		p.ws()
		if p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return Json{}, fmt.Errorf("expected ':' at byte %d", p.pos)
		}
		p.pos++
		val, err := p.value()
		if err != nil {
			return Json{}, err
		}
		out.Obj = append(out.Obj, JsonField{Key: key, Value: val})
		p.ws()
		if p.pos >= len(p.src) {
			return Json{}, fmt.Errorf("unterminated object")
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
		case '}':
			p.pos++
			return out, nil
		default:
			return Json{}, fmt.Errorf("expected ',' or '}' at byte %d", p.pos)
		}
	}
}

func (p *jsonParser) array() (Json, error) {
	p.pos++ // '['
	out := Json{Kind: JsonArr}
	p.ws()
	if p.pos < len(p.src) && p.src[p.pos] == ']' {
		p.pos++
		return out, nil
	}
	for {
		val, err := p.value()
		if err != nil {
			return Json{}, err
		}
		out.Arr = append(out.Arr, val)
		p.ws()
		if p.pos >= len(p.src) {
			return Json{}, fmt.Errorf("unterminated array")
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
		case ']':
			p.pos++
			return out, nil
		default:
			return Json{}, fmt.Errorf("expected ',' or ']' at byte %d", p.pos)
		}
	}
}

func (p *jsonParser) number() (Json, error) {
	start := p.pos
	if p.pos < len(p.src) && p.src[p.pos] == '-' {
		p.pos++
	}
	if p.pos >= len(p.src) {
		return Json{}, fmt.Errorf("bad number at byte %d", start)
	}
	// 前导零（"01"）在严格 JSON 里非法：它会让反序列化结果依赖解析器宽容度。
	if p.src[p.pos] == '0' {
		p.pos++
		if p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			return Json{}, fmt.Errorf("leading zero at byte %d", start)
		}
	} else if p.src[p.pos] >= '1' && p.src[p.pos] <= '9' {
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
		}
	} else {
		return Json{}, fmt.Errorf("bad number at byte %d", start)
	}
	// 不支持小数与指数：diag schema 只有整数。出现即显式拒绝而不是截断。
	if p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == '.' || c == 'e' || c == 'E' {
			return Json{}, fmt.Errorf("float not supported at byte %d", p.pos)
		}
	}
	n, err := strconv.ParseInt(p.src[start:p.pos], 10, 64)
	if err != nil {
		return Json{}, fmt.Errorf("bad number at byte %d", start)
	}
	return Json{Kind: JsonInt, Int: n}, nil
}

func (p *jsonParser) str() (string, error) {
	if p.pos >= len(p.src) || p.src[p.pos] != '"' {
		return "", fmt.Errorf("expected string at byte %d", p.pos)
	}
	p.pos++
	var b strings.Builder
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case c == '"':
			p.pos++
			return b.String(), nil
		case c == '\\':
			p.pos++
			if p.pos >= len(p.src) {
				return "", fmt.Errorf("unterminated escape")
			}
			switch e := p.src[p.pos]; e {
			case '"', '\\', '/':
				b.WriteByte(e)
				p.pos++
			case 'b':
				b.WriteByte('\b')
				p.pos++
			case 'f':
				b.WriteByte('\f')
				p.pos++
			case 'n':
				b.WriteByte('\n')
				p.pos++
			case 'r':
				b.WriteByte('\r')
				p.pos++
			case 't':
				b.WriteByte('\t')
				p.pos++
			case 'u':
				r, err := p.unicodeEscape()
				if err != nil {
					return "", err
				}
				b.WriteRune(r)
			default:
				return "", fmt.Errorf("bad escape %q", e)
			}
		case c < 0x20:
			return "", fmt.Errorf("raw control char at byte %d", p.pos)
		default:
			b.WriteByte(c)
			p.pos++
		}
	}
	return "", fmt.Errorf("unterminated string")
}

func (p *jsonParser) unicodeEscape() (rune, error) {
	if p.pos+4 >= len(p.src) {
		return 0, fmt.Errorf("truncated \\u escape")
	}
	hex := p.src[p.pos+1 : p.pos+5]
	code, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return 0, fmt.Errorf("bad \\u escape")
	}
	p.pos += 5
	// 代理对：JSON 允许多字节码点，但字节串语义要求单字节范围。
	// 这里先解出码点，由 bytesFromString 在上层拒绝越界值。
	if code >= 0xD800 && code <= 0xDBFF && p.pos+6 <= len(p.src) &&
		p.src[p.pos] == '\\' && p.src[p.pos+1] == 'u' {
		low, err := strconv.ParseUint(p.src[p.pos+2:p.pos+6], 16, 32)
		if err == nil && low >= 0xDC00 && low <= 0xDFFF {
			p.pos += 6
			return rune(0x10000 + (code-0xD800)<<10 + (low - 0xDC00)), nil
		}
	}
	if code >= 0xD800 && code <= 0xDFFF {
		// 孤立代理：严格拒绝，避免写出一个无法编码的字符串。
		return 0, fmt.Errorf("lone surrogate U+%04X", code)
	}
	return rune(code), nil
}
