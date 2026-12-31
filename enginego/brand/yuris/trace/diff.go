package trace

import (
	"encoding/json"
	"fmt"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
)

// 录制流的差异比较(对应参考 yu-trace/src/diff.rs)。
//
// 为什么需要两层比较:
//   - **逐物理行**:先比原始字节。空白、键序变化也算分歧 —— "先解析再重序列化"
//     会把这些悄悄抹平,而对拍的目的正是发现任何不一致;
//   - **逻辑对齐**:行号可能因无关记录插入而错位,此时按 (sub,kind,frame,ordinal)
//     对齐后再比,才能给出"语义上的第一处分歧"。

// DiffReport 是一处逐行分歧。
type DiffReport struct {
	Line     uint64
	Path     string // JSON Pointer("" = 整条记录)
	Expected string
	Actual   string
}

// ToDiag 转成稳定码诊断。
func (r DiffReport) ToDiag() diag.Diag {
	path := r.Path
	if path == "" {
		path = "/"
	}
	return diag.WithDetail(diag.Fatal(diag.CodeTraceReplay, diag.BoundaryFormat),
		"首处分歧在行 %d (%s): 期望 %s,实际 %s", r.Line, path, r.Expected, r.Actual)
}

// AlignedDiffReport 是逻辑对齐后的首分歧。
type AlignedDiffReport struct {
	Key          RecordKey
	ExpectedLine *uint64
	ActualLine   *uint64
	Path         string
	Expected     string
	Actual       string
	Context      []string
}

// RecordKey 是记录的逻辑定位(sub/kind/frame + 同帧内序号)。
type RecordKey struct {
	Sub     Sub
	Kind    Kind
	Frame   *uint64
	Ordinal uint64
}

func (k RecordKey) String() string {
	if k.Frame != nil {
		return fmt.Sprintf("%s/%s frame=%d ordinal=%d", k.Sub, k.Kind, *k.Frame, k.Ordinal)
	}
	return fmt.Sprintf("%s/%s frame=null ordinal=%d", k.Sub, k.Kind, k.Ordinal)
}

// DiffLines 逐物理行比较两段 JSONL 文本。返回首个分歧(无分歧返回 nil)。
//
// 空行跳过:JSONL 尾部换行会造成一个空行,那不是记录。
func DiffLines(expected, actual string) *DiffReport {
	exp := nonEmptyLines(expected)
	act := nonEmptyLines(actual)
	n := len(exp)
	if len(act) < n {
		n = len(act)
	}
	for i := 0; i < n; i++ {
		if exp[i] == act[i] {
			continue
		}
		line := uint64(i + 1)
		path := firstDiffPath(exp[i], act[i])
		if path == "" {
			return &DiffReport{Line: line, Expected: exp[i], Actual: act[i]}
		}
		return &DiffReport{
			Line: line, Path: path,
			Expected: jsonPointerGet(exp[i], path),
			Actual:   jsonPointerGet(act[i], path),
		}
	}
	if len(exp) != len(act) {
		line := uint64(n + 1)
		if len(exp) > len(act) {
			return &DiffReport{Line: line, Expected: exp[n], Actual: ""}
		}
		return &DiffReport{Line: line, Expected: "", Actual: act[n]}
	}
	return nil
}

func nonEmptyLines(text string) []string {
	raw := strings.Split(text, "\n")
	out := make([]string, 0, len(raw))
	for _, l := range raw {
		l = strings.TrimRight(l, "\r")
		if strings.TrimSpace(l) == "" {
			continue
		}
		out = append(out, l)
	}
	return out
}

// field 是一个顶层字段的键与原始值文本。
type field struct {
	Key   string
	Value string
}

// jsonFields 从一行 JSON 对象里提取顶层字段,保持出现顺序。
//
// 自己解析而不用 encoding/json:diff 要保留**原始值文本**(含数字写法、
// 字符串转义),解析再重序列化会把这些抹平;而且这里只关心顶层字段,
// 不需要完整对象模型。
func jsonFields(line string) []field {
	i := 0
	n := len(line)
	for i < n && line[i] != '{' {
		i++
	}
	if i >= n {
		return nil
	}
	i++
	var out []field
	for i < n {
		for i < n && (line[i] == ' ' || line[i] == 0x09 || line[i] == ',' || line[i] == '\n') {
			i++
		}
		if i >= n || line[i] == '}' {
			return out
		}
		if line[i] != '"' {
			return nil
		}
		key, next := scanJSONString(line, i)
		if next < 0 {
			return nil
		}
		i = next
		for i < n && (line[i] == ' ' || line[i] == 0x09) {
			i++
		}
		if i >= n || line[i] != ':' {
			return nil
		}
		i++
		value, next := scanJSONValue(line, i)
		if next < 0 {
			return nil
		}
		out = append(out, field{Key: key, Value: value})
		i = next
	}
	return out
}

// scanJSONString 从 at(指向 '"')解出字符串内容与结束下标;失败返回 -1。
func scanJSONString(s string, at int) (string, int) {
	if at >= len(s) || s[at] != '"' {
		return "", -1
	}
	var b strings.Builder
	i := at + 1
	for i < len(s) {
		switch s[i] {
		case '"':
			return b.String(), i + 1
		case '\\':
			if i+1 >= len(s) {
				return "", -1
			}
			b.WriteByte(s[i+1])
			i += 2
		default:
			b.WriteByte(s[i])
			i++
		}
	}
	return "", -1
}

// scanJSONValue 从 at 起截出一个 JSON 值的原始文本(括号配平,字符串感知)。
func scanJSONValue(s string, at int) (string, int) {
	n := len(s)
	i := at
	for i < n && (s[i] == ' ' || s[i] == 0x09) {
		i++
	}
	if i >= n {
		return "", -1
	}
	start := i
	depth := 0
	inStr := false
	for ; i < n; i++ {
		c := s[i]
		if inStr {
			if c == '\\' {
				i++
				continue
			}
			if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{', '[':
			depth++
		case '}':
			// 顶层对象的收尾括号不属于任何标量值。
			if depth == 0 {
				v := strings.TrimSpace(s[start:i])
				if v == "" {
					return "", -1
				}
				return v, i
			}
			depth--
			if depth == 0 {
				return s[start : i+1], i + 1
			}
		case ']':
			depth--
			if depth == 0 {
				return s[start : i+1], i + 1
			}
		case ',':
			if depth == 0 {
				return s[start:i], i
			}
		}
	}
	if depth != 0 || inStr {
		return "", -1
	}
	return s[start:], -1
}

// firstDiffPath 在两个 JSON 对象里定位首个不同字段(JSON Pointer,顶层 `/key`)。
// 解析失败返回 ""(调用方退回整行比较)。
func firstDiffPath(expected, actual string) string {
	exp := jsonFields(expected)
	act := jsonFields(actual)
	if exp == nil || act == nil {
		return ""
	}
	// 先按**出现顺序**逐位比:键序变化是分歧,且要定位到第一个错位字段。
	n := len(exp)
	if len(act) < n {
		n = len(act)
	}
	for i := 0; i < n; i++ {
		if exp[i].Key != act[i].Key || exp[i].Value != act[i].Value {
			return "/" + escapePointer(exp[i].Key)
		}
	}
	if len(exp) != len(act) {
		if len(exp) > len(act) {
			return "/" + escapePointer(exp[n].Key)
		}
		return "/" + escapePointer(act[n].Key)
	}
	return ""
}

func escapePointer(key string) string {
	key = strings.ReplaceAll(key, "~", "~0")
	return strings.ReplaceAll(key, "/", "~1")
}

func jsonPointerGet(line, path string) string {
	if path == "" || path == "/" {
		return line
	}
	want := strings.TrimPrefix(path, "/")
	want = strings.ReplaceAll(want, "~1", "/")
	want = strings.ReplaceAll(want, "~0", "~")
	for _, f := range jsonFields(line) {
		if f.Key == want {
			return f.Value
		}
	}
	return ""
}

// DiffAligned 做逻辑对齐比较:按 (sub,kind,frame) 分组并计入 ordinal。
//
// 适用场景:两份录制之间插入了无关记录导致行号整体错位时,仍能定位真正的
// 语义分歧点。返回首个分歧;完全一致返回 nil。
func DiffAligned(expected, actual []Record) *AlignedDiffReport {
	exp, keys := indexRecords(expected)
	act, extra := indexRecords(actual)
	for _, k := range keys {
		left := exp[k]
		right, ok := act[k]
		if !ok {
			return &AlignedDiffReport{Key: k.recordKey(), Expected: left.Summary(), Actual: "<缺失>"}
		}
		if a, b := left.Summary(), right.Summary(); a != b {
			return &AlignedDiffReport{Key: k.recordKey(), Path: firstDiffPath(a, b), Expected: a, Actual: b}
		}
	}
	for _, k := range extra {
		if _, ok := exp[k]; !ok {
			return &AlignedDiffReport{Key: k.recordKey(), Expected: "<缺失>", Actual: act[k].Summary()}
		}
	}
	return nil
}

// Frame pointers are only for reporting: map keys must compare frame numbers,
// not the addresses of otherwise equivalent values in separate recordings.
type alignedKey struct {
	sub      Sub
	kind     Kind
	frame    uint64
	hasFrame bool
	ordinal  uint64
}

func (k alignedKey) recordKey() RecordKey {
	key := RecordKey{Sub: k.sub, Kind: k.kind, Ordinal: k.ordinal}
	if k.hasFrame {
		key.Frame = &k.frame
	}
	return key
}

func indexRecords(records []Record) (map[alignedKey]Record, []alignedKey) {
	out := make(map[alignedKey]Record, len(records))
	keys := make([]alignedKey, 0, len(records))
	counts := make(map[alignedKey]uint64)
	for _, r := range records {
		group := alignedKey{sub: r.Sub, kind: r.Kind, frame: r.Frame, hasFrame: r.hasFrame()}
		k := group
		k.ordinal = counts[group]
		counts[group]++
		out[k] = r
		keys = append(keys, k)
	}
	return out, keys
}

// Summary compares the complete payload, excluding the physical sequence number.
func (r Record) Summary() string {
	data, _ := json.Marshal(r.Payload) // Payload contains no unsupported JSON values.
	return string(data)
}
