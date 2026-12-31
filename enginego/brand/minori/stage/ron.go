package stage

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// 本文件实现一个只覆盖 serde RON 子集的小解析器与三个旧存档解码器。
//
// 兼容性理由：Rust 参考宿主（Tyranor-Next-Minori）用 serde 把
// host_NamedLayers / host_ActiveChars / host_WalkScroll 序列化成 RON 文本
// 写进 system 变量；Go 移植改用 encoding/json。为了能读旧 Rust 宿主的存档，
// scene.go 的恢复路径先按 JSON 解析，失败后再交给这里的 RON 解码器。
// 解析器只接受这些结构实际会用到的语法（结构体、map、list、Option、字符串、
// 数字、布尔），其余语法一律返回错误，绝不 panic。

// parseRON 把 RON 文本解析成 map[string]any / []any / string / int64 /
// float64 / bool / nil。map 的键统一转成字符串（整数键用十进制）。
func parseRON(src string) (any, error) {
	p := &ronParser{src: src}
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.pos != len(p.src) {
		return nil, p.errorf("值之后还有多余内容")
	}
	return v, nil
}

type ronParser struct {
	src string
	pos int
}

func (p *ronParser) errorf(format string, args ...any) error {
	return &ronError{offset: p.pos, msg: fmt.Sprintf(format, args...)}
}

type ronError struct {
	offset int
	msg    string
}

func (e *ronError) Error() string {
	return "ron: 偏移 " + strconv.Itoa(e.offset) + ": " + e.msg
}

// skipSpace 跳过空白、行注释、块注释（可嵌套）与 #![enable(...)] 属性。
func (p *ronParser) skipSpace() {
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			p.pos++
		case c == '/' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '/':
			for p.pos < len(p.src) && p.src[p.pos] != '\n' {
				p.pos++
			}
		case c == '/' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '*':
			p.pos += 2
			depth := 1
			for p.pos < len(p.src) && depth > 0 {
				switch {
				case strings.HasPrefix(p.src[p.pos:], "/*"):
					depth++
					p.pos += 2
				case strings.HasPrefix(p.src[p.pos:], "*/"):
					depth--
					p.pos += 2
				default:
					p.pos++
				}
			}
		case c == '#' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '!':
			// RON 文档头部的扩展属性，例如 #![enable(implicit_some)]。
			p.pos += 2
			for p.pos < len(p.src) && p.src[p.pos] != '[' {
				p.pos++
			}
			if p.pos < len(p.src) {
				depth := 0
				for p.pos < len(p.src) {
					switch p.src[p.pos] {
					case '[':
						depth++
					case ']':
						depth--
					}
					p.pos++
					if depth == 0 {
						break
					}
				}
			}
		default:
			return
		}
	}
}

func (p *ronParser) value() (any, error) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return nil, p.errorf("意外的结尾")
	}
	c := p.src[p.pos]
	switch c {
	case '(':
		return p.paren()
	case '{':
		return p.mapValue()
	case '[':
		return p.listValue()
	case '"':
		return p.quoted()
	case '\'':
		return p.charLit()
	}
	if c == 'r' && p.rawStringAhead() {
		return p.rawString()
	}
	if c == '+' || c == '-' || c == '.' || (c >= '0' && c <= '9') {
		return p.number()
	}
	if isRONIdentStart(c) {
		return p.identValue()
	}
	return nil, p.errorf("无法识别的字符 %q", c)
}

// paren 解析 (...)：
//   - 带字段名（ident:value）时是结构体，返回 map[string]any；
//   - 否则是 tuple / tuple struct，返回 []any（无字段名可退化为列表）；
//   - 空 () 返回 nil。
func (p *ronParser) paren() (any, error) {
	p.pos++ // '('
	p.skipSpace()
	if p.pos < len(p.src) && p.src[p.pos] == ')' {
		p.pos++
		return nil, nil
	}
	if p.structAhead() {
		fields := map[string]any{}
		for {
			p.skipSpace()
			name := p.ident()
			if name == "" {
				return nil, p.errorf("结构体字段名缺失")
			}
			p.skipSpace()
			if p.pos >= len(p.src) || p.src[p.pos] != ':' {
				return nil, p.errorf("字段 %s 后缺少冒号", name)
			}
			p.pos++
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			fields[name] = v
			p.skipSpace()
			if p.pos < len(p.src) && p.src[p.pos] == ',' {
				p.pos++
				p.skipSpace()
				if p.pos < len(p.src) && p.src[p.pos] == ')' {
					p.pos++
					break
				}
				continue
			}
			if p.pos < len(p.src) && p.src[p.pos] == ')' {
				p.pos++
				break
			}
			return nil, p.errorf("结构体缺少逗号或右括号")
		}
		return fields, nil
	}
	items := []any{}
	for {
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		items = append(items, v)
		p.skipSpace()
		if p.pos < len(p.src) && p.src[p.pos] == ',' {
			p.pos++
			p.skipSpace()
			if p.pos < len(p.src) && p.src[p.pos] == ')' {
				p.pos++
				break
			}
			continue
		}
		if p.pos < len(p.src) && p.src[p.pos] == ')' {
			p.pos++
			break
		}
		return nil, p.errorf("tuple 缺少逗号或右括号")
	}
	return items, nil
}

// structAhead 预读 ident: 判断括号内容是否是结构体。
func (p *ronParser) structAhead() bool {
	save := p.pos
	defer func() { p.pos = save }()
	p.skipSpace()
	if p.pos >= len(p.src) || !isRONIdentStart(p.src[p.pos]) {
		return false
	}
	p.ident()
	p.skipSpace()
	return p.pos < len(p.src) && p.src[p.pos] == ':'
}

func (p *ronParser) mapValue() (any, error) {
	p.pos++ // '{'
	p.skipSpace()
	m := map[string]any{}
	if p.pos < len(p.src) && p.src[p.pos] == '}' {
		p.pos++
		return m, nil
	}
	for {
		key, err := p.value()
		if err != nil {
			return nil, err
		}
		p.skipSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return nil, p.errorf("map 键后缺少冒号")
		}
		p.pos++
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		k, err := ronKeyString(key)
		if err != nil {
			return nil, err
		}
		m[k] = v
		p.skipSpace()
		if p.pos < len(p.src) && p.src[p.pos] == ',' {
			p.pos++
			p.skipSpace()
			if p.pos < len(p.src) && p.src[p.pos] == '}' {
				p.pos++
				break
			}
			continue
		}
		if p.pos < len(p.src) && p.src[p.pos] == '}' {
			p.pos++
			break
		}
		return nil, p.errorf("map 缺少逗号或右括号")
	}
	return m, nil
}

func (p *ronParser) listValue() (any, error) {
	p.pos++ // '['
	p.skipSpace()
	items := []any{}
	if p.pos < len(p.src) && p.src[p.pos] == ']' {
		p.pos++
		return items, nil
	}
	for {
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		items = append(items, v)
		p.skipSpace()
		if p.pos < len(p.src) && p.src[p.pos] == ',' {
			p.pos++
			p.skipSpace()
			if p.pos < len(p.src) && p.src[p.pos] == ']' {
				p.pos++
				break
			}
			continue
		}
		if p.pos < len(p.src) && p.src[p.pos] == ']' {
			p.pos++
			break
		}
		return nil, p.errorf("list 缺少逗号或右括号")
	}
	return items, nil
}

func (p *ronParser) quoted() (any, error) {
	p.pos++ // '"'
	var b strings.Builder
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == '"' {
			p.pos++
			return b.String(), nil
		}
		if c == '\\' {
			p.pos++
			if err := p.escape(&b); err != nil {
				return nil, err
			}
			continue
		}
		b.WriteByte(c)
		p.pos++
	}
	return nil, p.errorf("字符串未闭合")
}

func (p *ronParser) escape(b *strings.Builder) error {
	if p.pos >= len(p.src) {
		return p.errorf("转义序列未完成")
	}
	c := p.src[p.pos]
	p.pos++
	switch c {
	case 'n':
		b.WriteByte('\n')
	case 'r':
		b.WriteByte('\r')
	case 't':
		b.WriteByte('\t')
	case '0':
		b.WriteByte(0)
	case '\\':
		b.WriteByte('\\')
	case '"':
		b.WriteByte('"')
	case '\'':
		b.WriteByte('\'')
	case '/':
		b.WriteByte('/')
	case 'b':
		b.WriteByte('\b')
	case 'f':
		b.WriteByte('\f')
	case 'x':
		v, ok := p.hexDigits(2)
		if !ok {
			return p.errorf("\\x 转义需要两位十六进制")
		}
		b.WriteByte(byte(v))
	case 'u':
		var v int64
		var ok bool
		if p.pos < len(p.src) && p.src[p.pos] == '{' {
			p.pos++
			start := p.pos
			for p.pos < len(p.src) && p.src[p.pos] != '}' {
				p.pos++
			}
			if p.pos >= len(p.src) {
				return p.errorf("\\u{...} 转义未闭合")
			}
			v, ok = parseHexInt(p.src[start:p.pos])
			p.pos++ // '}'
		} else {
			v, ok = p.hexDigits(4)
		}
		if !ok || !utf8.ValidRune(rune(v)) {
			return p.errorf("非法的 \\u 转义")
		}
		b.WriteRune(rune(v))
	default:
		return p.errorf("未知转义 \\%c", c)
	}
	return nil
}

func (p *ronParser) hexDigits(n int) (int64, bool) {
	if p.pos+n > len(p.src) {
		return 0, false
	}
	v, ok := parseHexInt(p.src[p.pos : p.pos+n])
	if !ok {
		return 0, false
	}
	p.pos += n
	return v, true
}

func parseHexInt(s string) (int64, bool) {
	v, err := strconv.ParseInt(s, 16, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func (p *ronParser) charLit() (any, error) {
	p.pos++ // '\''
	var b strings.Builder
	if p.pos >= len(p.src) {
		return nil, p.errorf("字符字面量未闭合")
	}
	if p.src[p.pos] == '\\' {
		p.pos++
		if err := p.escape(&b); err != nil {
			return nil, err
		}
	} else {
		r, size := utf8.DecodeRuneInString(p.src[p.pos:])
		if r == utf8.RuneError && size == 1 {
			return nil, p.errorf("非法的 UTF-8 字符")
		}
		b.WriteRune(r)
		p.pos += size
	}
	if p.pos >= len(p.src) || p.src[p.pos] != '\'' {
		return nil, p.errorf("字符字面量未闭合")
	}
	p.pos++
	return b.String(), nil
}

func (p *ronParser) rawStringAhead() bool {
	i := p.pos + 1
	for i < len(p.src) && p.src[i] == '#' {
		i++
	}
	return i < len(p.src) && p.src[i] == '"'
}

func (p *ronParser) rawString() (any, error) {
	p.pos++ // 'r'
	hashes := 0
	for p.pos < len(p.src) && p.src[p.pos] == '#' {
		hashes++
		p.pos++
	}
	if p.pos >= len(p.src) || p.src[p.pos] != '"' {
		return nil, p.errorf("raw string 缺少引号")
	}
	p.pos++
	start := p.pos
	terminator := `"` + strings.Repeat("#", hashes)
	for p.pos < len(p.src) {
		if strings.HasPrefix(p.src[p.pos:], terminator) {
			out := p.src[start:p.pos]
			p.pos += len(terminator)
			return out, nil
		}
		p.pos++
	}
	return nil, p.errorf("raw string 未闭合")
}

func (p *ronParser) identValue() (any, error) {
	name := p.ident()
	p.skipSpace()
	switch name {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "None":
		return nil, nil
	case "Some":
		if p.pos >= len(p.src) || p.src[p.pos] != '(' {
			return nil, p.errorf("Some 缺少括号")
		}
		inner, err := p.paren()
		if err != nil {
			return nil, err
		}
		// Some(x) 在 parser 里是单元素 tuple；直接取出 x。
		if list, ok := inner.([]any); ok {
			switch len(list) {
			case 0:
				return nil, nil
			case 1:
				return list[0], nil
			default:
				return nil, p.errorf("Some 只能包含一个值")
			}
		}
		return inner, nil
	}
	if p.pos < len(p.src) && p.src[p.pos] == '(' {
		// 命名的 struct / tuple struct / newtype：名称不影响取值。
		return p.paren()
	}
	// 单位枚举变体等：保留成字符串。
	return name, nil
}

func (p *ronParser) ident() string {
	start := p.pos
	if p.pos >= len(p.src) || !isRONIdentStart(p.src[p.pos]) {
		return ""
	}
	p.pos++
	for p.pos < len(p.src) && isRONIdentPart(p.src[p.pos]) {
		p.pos++
	}
	return p.src[start:p.pos]
}

func isRONIdentStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isRONIdentPart(c byte) bool {
	return isRONIdentStart(c) || c >= '0' && c <= '9'
}

func (p *ronParser) number() (any, error) {
	start := p.pos
	if p.pos < len(p.src) && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
		p.pos++
	}
	if p.pos >= len(p.src) {
		return nil, p.errorf("数字未完成")
	}
	// 进制前缀：0x / 0o / 0b。
	if p.src[p.pos] == '0' && p.pos+1 < len(p.src) {
		base := 0
		switch p.src[p.pos+1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			p.pos += 2
			digits := p.digits(base)
			if digits == "" {
				return nil, p.errorf("进制字面量缺少数字")
			}
			v, err := strconv.ParseInt(digits, base, 64)
			if err != nil {
				return nil, p.errorf("整数越界")
			}
			if p.src[start] == '-' {
				v = -v
			}
			return v, nil
		}
	}
	p.digits(10)
	isFloat := false
	if p.pos < len(p.src) && p.src[p.pos] == '.' {
		isFloat = true
		p.pos++
		p.digits(10)
	}
	if p.pos < len(p.src) && (p.src[p.pos] == 'e' || p.src[p.pos] == 'E') {
		isFloat = true
		p.pos++
		if p.pos < len(p.src) && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
			p.pos++
		}
		if p.digits(10) == "" {
			return nil, p.errorf("指数缺少数字")
		}
	}
	raw := strings.ReplaceAll(p.src[start:p.pos], "_", "")
	// 类型后缀（255u8、1.5f32 等）对值没有影响。
	if p.pos < len(p.src) && isRONIdentStart(p.src[p.pos]) {
		suffix := p.ident()
		switch suffix {
		case "f32", "f64":
			isFloat = true
		case "i8", "i16", "i32", "i64", "i128", "isize",
			"u8", "u16", "u32", "u64", "u128", "usize":
		default:
			return nil, p.errorf("未知的数字后缀 %s", suffix)
		}
	}
	if isFloat {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, p.errorf("非法的浮点数")
		}
		if math.IsInf(v, 0) || math.IsNaN(v) {
			return nil, p.errorf("非法的浮点数")
		}
		return v, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil, p.errorf("整数越界")
	}
	return v, nil
}

// digits 读取给定进制下允许的数字与下划线，返回去掉下划线的数字串。
func (p *ronParser) digits(base int) string {
	var b strings.Builder
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == '_' {
			p.pos++
			continue
		}
		ok := false
		switch base {
		case 2:
			ok = c == '0' || c == '1'
		case 8:
			ok = c >= '0' && c <= '7'
		case 16:
			ok = c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
		default:
			ok = c >= '0' && c <= '9'
		}
		if !ok {
			break
		}
		b.WriteByte(c)
		p.pos++
	}
	return b.String()
}

// ronKeyString 把 map 键转成字符串：字符串原样，整数用十进制，布尔用 true/false。
func ronKeyString(key any) (string, error) {
	switch v := key.(type) {
	case string:
		return v, nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case bool:
		return strconv.FormatBool(v), nil
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64), nil
	default:
		return "", &ronError{msg: "不支持的 map 键类型"}
	}
}

// ---------------------------------------------------------------- 类型解码

// ronStringField 取字符串字段；缺失或类型不符返回 false。
func ronStringField(m map[string]any, name string) (string, bool) {
	v, ok := m[name]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func ronI64Field(m map[string]any, name string) (int64, bool) {
	v, ok := m[name]
	if !ok {
		return 0, false
	}
	return ronI64(v)
}

func ronI64(v any) (int64, bool) {
	n, ok := v.(int64)
	return n, ok
}

func ronI32(v any) (int32, bool) {
	n, ok := v.(int64)
	if !ok || n < math.MinInt32 || n > math.MaxInt32 {
		return 0, false
	}
	return int32(n), true
}

func ronI32Field(m map[string]any, name string) (int32, bool) {
	v, ok := m[name]
	if !ok {
		return 0, false
	}
	return ronI32(v)
}

func ronU8(v any) (uint8, bool) {
	n, ok := v.(int64)
	if !ok || n < 0 || n > 255 {
		return 0, false
	}
	return uint8(n), true
}

func ronU64(v any) (uint64, bool) {
	n, ok := v.(int64)
	if !ok || n < 0 {
		return 0, false
	}
	return uint64(n), true
}

func ronBoolField(m map[string]any, name string) (bool, bool) {
	v, ok := m[name]
	if !ok {
		return false, false
	}
	b, ok := v.(bool)
	return b, ok
}

func ronF64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func ronF64Field(m map[string]any, name string) (float64, bool) {
	v, ok := m[name]
	if !ok {
		return 0, false
	}
	return ronF64(v)
}

// ronOptionString 解码 Option<String>：None/缺失 → nil。
func ronOptionString(v any) (*string, bool) {
	if v == nil {
		return nil, true
	}
	s, ok := v.(string)
	if !ok {
		return nil, false
	}
	// 值本身是 Some("...") 时 parser 已经解开，这里只需复制。
	out := s
	return &out, true
}

func ronOptionStringField(m map[string]any, name string) (*string, bool) {
	v, ok := m[name]
	if !ok {
		// serde 对 Option 字段在缺失时自动给 None。
		return nil, true
	}
	return ronOptionString(v)
}

// ronI32SliceField 解码 Vec<i32>；缺失时返回空表。
func ronI32SliceField(m map[string]any, name string) ([]int32, bool) {
	v, ok := m[name]
	if !ok {
		return nil, true
	}
	if v == nil {
		return nil, true
	}
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]int32, 0, len(list))
	for _, item := range list {
		n, ok := ronI32(item)
		if !ok {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

// decodeSceneStandRON 复刻 serde 对 SceneStand 的处理：
// alpha 缺省 255、visible 缺省 true，movie/seq 是 Option。
func decodeSceneStandRON(v any) (SceneStand, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return SceneStand{}, false
	}
	stand := SceneStand{Alpha: 255, Visible: true}
	if stand.Resource, ok = ronStringField(m, "resource"); !ok {
		return SceneStand{}, false
	}
	if stand.X, ok = ronI32Field(m, "x"); !ok {
		return SceneStand{}, false
	}
	if stand.YOff, ok = ronI32Field(m, "y_off"); !ok {
		return SceneStand{}, false
	}
	if stand.Z, ok = ronI64Field(m, "z"); !ok {
		return SceneStand{}, false
	}
	if value, present := m["alpha"]; present {
		if stand.Alpha, ok = ronU8(value); !ok {
			return SceneStand{}, false
		}
	}
	if value, present := m["visible"]; present {
		b, ok := value.(bool)
		if !ok {
			return SceneStand{}, false
		}
		stand.Visible = b
	}
	if stand.Movie, ok = ronOptionStringField(m, "movie"); !ok {
		return SceneStand{}, false
	}
	if value, present := m["seq"]; present && value != nil {
		seq, ok := decodeFrameSeqRON(value)
		if !ok {
			return SceneStand{}, false
		}
		stand.Seq = &seq
	}
	return stand, true
}

// decodeFrameSeqRON 复刻 serde 对 FrameSeq 的处理：所有字段必填。
func decodeFrameSeqRON(v any) (FrameSeq, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return FrameSeq{}, false
	}
	var seq FrameSeq
	if seq.Prefix, ok = ronStringField(m, "prefix"); !ok {
		return FrameSeq{}, false
	}
	if seq.Ext, ok = ronStringField(m, "ext"); !ok {
		return FrameSeq{}, false
	}
	if seq.Count, ok = ronI64Field(m, "count"); !ok {
		return FrameSeq{}, false
	}
	if seq.FPS, ok = ronI64Field(m, "fps"); !ok {
		return FrameSeq{}, false
	}
	if seq.Playing, ok = ronBoolField(m, "playing"); !ok {
		return FrameSeq{}, false
	}
	if seq.Frame, ok = ronI64Field(m, "frame"); !ok {
		return FrameSeq{}, false
	}
	if seq.ElapsedMS, ok = ronF64Field(m, "elapsed_ms"); !ok {
		return FrameSeq{}, false
	}
	return seq, true
}

// DecodeNamedLayersRON 解析旧 Rust 宿主的 RON 存档值。
// JSON 值仍由 DecodeNamedLayers 处理；本函数只在 JSON 失败后使用。
func DecodeNamedLayersRON(value string) (NamedLayers, bool) {
	root, err := parseRON(value)
	if err != nil {
		return NamedLayers{}, false
	}
	m, ok := root.(map[string]any)
	if !ok {
		return NamedLayers{}, false
	}
	out := NamedLayers{Pending: map[string]SceneStand{}}
	if v, present := m["pending"]; present && v != nil {
		pending, ok := v.(map[string]any)
		if !ok {
			return NamedLayers{}, false
		}
		for name, raw := range pending {
			stand, ok := decodeSceneStandRON(raw)
			if !ok {
				return NamedLayers{}, false
			}
			out.Pending[name] = stand
		}
	}
	if v, present := m["visible"]; present && v != nil {
		list, ok := v.([]any)
		if !ok {
			return NamedLayers{}, false
		}
		out.Visible = make([]SceneStand, 0, len(list))
		for _, raw := range list {
			stand, ok := decodeSceneStandRON(raw)
			if !ok {
				return NamedLayers{}, false
			}
			out.Visible = append(out.Visible, stand)
		}
	}
	return out, true
}

// DecodeActiveCharsRON 解析旧 Rust 宿主的 RON 存档值：
// BTreeMap<i64, SceneStand>，map 键是整数。
func DecodeActiveCharsRON(value string) (map[int64]SceneStand, bool) {
	root, err := parseRON(value)
	if err != nil {
		return nil, false
	}
	m, ok := root.(map[string]any)
	if !ok {
		return nil, false
	}
	out := make(map[int64]SceneStand, len(m))
	for key, raw := range m {
		id, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			return nil, false
		}
		stand, ok := decodeSceneStandRON(raw)
		if !ok {
			return nil, false
		}
		out[id] = stand
	}
	return out, true
}

// DecodeWalkScrollRON 解析旧 Rust 宿主的 RON 存档值，并套用与
// RestoreWalkScroll 相同的自洽检查（period/ratio 为正、speed 与 elapsed
// 范围、near/far 与 elapsed 成比例）。
func DecodeWalkScrollRON(value string) (WalkScroll, bool) {
	root, err := parseRON(value)
	if err != nil {
		return WalkScroll{}, false
	}
	m, ok := root.(map[string]any)
	if !ok {
		return WalkScroll{}, false
	}
	var w WalkScroll
	if w.Near, ok = ronI64Field(m, "near"); !ok {
		return WalkScroll{}, false
	}
	if w.Far, ok = ronI64Field(m, "far"); !ok {
		return WalkScroll{}, false
	}
	if w.Speed, ok = ronI64Field(m, "speed"); !ok {
		return WalkScroll{}, false
	}
	if w.Period, ok = ronI64Field(m, "period"); !ok {
		return WalkScroll{}, false
	}
	if w.Ratio, ok = ronI64Field(m, "ratio"); !ok {
		return WalkScroll{}, false
	}
	if w.STMode, ok = ronBoolField(m, "st_mode"); !ok {
		return WalkScroll{}, false
	}
	if w.BgFar, ok = ronOptionStringField(m, "bg_far"); !ok {
		return WalkScroll{}, false
	}
	if w.BgNear, ok = ronOptionStringField(m, "bg_near"); !ok {
		return WalkScroll{}, false
	}
	if w.Overlay, ok = ronOptionStringField(m, "overlay"); !ok {
		return WalkScroll{}, false
	}
	if w.CharPrefix, ok = ronOptionStringField(m, "char_prefix"); !ok {
		return WalkScroll{}, false
	}
	if w.SwayTable, ok = ronI32SliceField(m, "sway_table"); !ok {
		return WalkScroll{}, false
	}
	if v, present := m["moves"]; present {
		if w.Moves, ok = ronU64(v); !ok {
			return WalkScroll{}, false
		}
	}
	if w.Elapsed, ok = ronI64Field(m, "elapsed"); !ok {
		return WalkScroll{}, false
	}
	if !walkScrollRONRestorable(&w) {
		return WalkScroll{}, false
	}
	w.Clock = MsClock{}
	return w, true
}

// walkScrollRONRestorable 与 RestoreWalkScroll 的检查保持一致。
func walkScrollRONRestorable(w *WalkScroll) bool {
	if w.Period <= 0 || w.Ratio <= 0 || w.Speed < -32768 || w.Speed > 32768 {
		return false
	}
	if w.Elapsed < 0 || w.Elapsed > maxI64/65536 {
		return false
	}
	elapsed := uint64(w.Elapsed)
	if unsignedAbs64(w.Near) > elapsed*32768 {
		return false
	}
	if unsignedAbs64(w.Far) > elapsed*32768/uint64(w.Ratio) {
		return false
	}
	return true
}
