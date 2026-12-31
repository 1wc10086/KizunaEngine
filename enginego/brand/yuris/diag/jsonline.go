package diag

import (
	"fmt"
	"strings"
)

// Diag 的 JSONL 逐字节往返（参考实现 yu-log/src/lib.rs 的 to_json_line /
// from_json_line）。
//
// 为什么必须是往返而非"能写就行"：诊断会落盘成 .jsonl 供事后对拍与回放，
// 读回来时必须得到**同一份结构**（码、边界、位置、因果链）。用 map 序列化
// 会让键序随机；用自由文本会让字段无法解析。因此这里固定键序 + 严格解析，
// 并以 round-trip 测试作为契约。
//
// 键集（顺序固定）：
//
//	code, severity, boundary, where{kind,...}, detail, causes[]
//
// `where` 按 kind 展开：script{file,label,pc,cmd} / data{path,offset} /
// table{name} / none{}。data.path 走字节串编码（CP932 原名）。
// 混合日志流里另有 `sub` 前置键（to_json_line_with_sub）。

// ToJSONLine 输出单行确定性 JSON。
func (d Diag) ToJSONLine() string {
	var b strings.Builder
	b.WriteByte('{')
	d.writeJsonFields(&b)
	b.WriteByte('}')
	return b.String()
}

// ToJSONLineWithSub 输出带 `sub` 首键的单行 JSON（同一流的其它行是普通日志）。
func (d Diag) ToJSONLineWithSub(sub string) string {
	var b strings.Builder
	b.WriteString(`{"sub":`)
	writeJsonString(&b, sub)
	b.WriteByte(',')
	d.writeJsonFields(&b)
	b.WriteByte('}')
	return b.String()
}

func (d Diag) writeJsonFields(b *strings.Builder) {
	b.WriteString(`"code":`)
	writeJsonString(b, d.Code)
	b.WriteString(`,"severity":`)
	writeJsonString(b, d.Severity.String())
	b.WriteString(`,"boundary":`)
	writeJsonString(b, d.Boundary.String())
	b.WriteString(`,"where":`)
	loc := d.LocOf()
	switch loc.Kind {
	case LocScript:
		b.WriteString(`{"kind":"script","file":`)
		writeJsonString(b, loc.ScriptFile)
		b.WriteString(`,"label":`)
		if loc.ScriptLabel != "" {
			writeJsonString(b, loc.ScriptLabel)
		} else {
			b.WriteString("null")
		}
		fmt.Fprintf(b, `,"pc":%d,"cmd":`, loc.ScriptPC)
		if loc.ScriptCmd != "" {
			writeJsonString(b, loc.ScriptCmd)
		} else {
			b.WriteString("null")
		}
		b.WriteByte('}')
	case LocData:
		b.WriteString(`{"kind":"data","path":`)
		writeJsonBytes(b, []byte(loc.DataPath))
		fmt.Fprintf(b, `,"offset":%d}`, loc.DataOffset)
	case LocTable:
		b.WriteString(`{"kind":"table","name":`)
		writeJsonString(b, loc.TableName)
		b.WriteByte('}')
	default:
		b.WriteString(`{"kind":"none"}`)
	}
	b.WriteString(`,"detail":`)
	writeJsonString(b, d.Detail)
	b.WriteString(`,"causes":[`)
	for i, cause := range d.Causes {
		if i > 0 {
			b.WriteByte(',')
		}
		cause.writeJson(b)
	}
	b.WriteByte(']')
}

func (d Diag) writeJson(b *strings.Builder) {
	b.WriteByte('{')
	d.writeJsonFields(b)
	b.WriteByte('}')
}

// ParseJSONLine 解析 ToJSONLine 的产物；未知键忽略（向后兼容）。
func ParseJSONLine(line string) (Diag, error) {
	value, err := ParseJson(line)
	if err != nil {
		return Diag{}, err
	}
	return diagFromJson(value)
}

func diagFromJson(value Json) (Diag, error) {
	if value.Kind != JsonObj {
		return Diag{}, fmt.Errorf("expected object, got %s", value.Kind)
	}
	getStr := func(key string) (string, error) {
		v, ok := value.Get(key)
		if !ok {
			return "", fmt.Errorf("missing field `%s`", key)
		}
		s, ok := v.AsStr()
		if !ok {
			return "", fmt.Errorf("field `%s` is not a string", key)
		}
		return s, nil
	}
	code, err := getStr("code")
	if err != nil {
		return Diag{}, err
	}
	sevText, err := getStr("severity")
	if err != nil {
		return Diag{}, err
	}
	severity, ok := parseSeverity(sevText)
	if !ok {
		return Diag{}, fmt.Errorf("unknown severity `%s`", sevText)
	}
	bndText, err := getStr("boundary")
	if err != nil {
		return Diag{}, err
	}
	boundary, ok := parseBoundary(bndText)
	if !ok {
		return Diag{}, fmt.Errorf("unknown boundary `%s`", bndText)
	}
	where, ok := value.Get("where")
	if !ok {
		return Diag{}, fmt.Errorf("missing field `where`")
	}
	loc, err := parseLocJson(where)
	if err != nil {
		return Diag{}, err
	}
	detail, err := getStr("detail")
	if err != nil {
		return Diag{}, err
	}
	causesVal, ok := value.Get("causes")
	if !ok {
		return Diag{}, fmt.Errorf("missing field `causes`")
	}
	items, ok := causesVal.AsArr()
	if !ok {
		return Diag{}, fmt.Errorf("field `causes` is not an array")
	}
	causes := make([]Diag, 0, len(items))
	for _, item := range items {
		cause, err := diagFromJson(item)
		if err != nil {
			return Diag{}, err
		}
		causes = append(causes, cause)
	}
	return Diag{
		Code:     code,
		Severity: severity,
		Boundary: boundary,
		Loc:      locPtr(loc),
		Detail:   detail,
		Causes:   causes,
	}, nil
}

func parseSeverity(s string) (Severity, bool) {
	switch s {
	case "Fatal":
		return SeverityFatal, true
	case "Recoverable":
		return SeverityRecoverable, true
	case "Unimplemented":
		return SeverityUnimplemented, true
	case "Info":
		return SeverityInfo, true
	case "Verbose":
		return SeverityVerbose, true
	}
	return 0, false
}

func parseBoundary(s string) (Boundary, bool) {
	switch s {
	case "Data":
		return BoundaryData, true
	case "Format":
		return BoundaryFormat, true
	case "Table":
		return BoundaryTable, true
	case "Script":
		return BoundaryScript, true
	case "Domain":
		return BoundaryDomain, true
	case "Platform":
		return BoundaryPlatform, true
	}
	return 0, false
}

func parseLocJson(value Json) (Loc, error) {
	if value.Kind != JsonObj {
		return Loc{}, fmt.Errorf("`where` is not an object")
	}
	kindVal, ok := value.Get("kind")
	if !ok {
		return Loc{}, fmt.Errorf("missing field `where.kind`")
	}
	kind, _ := kindVal.AsStr()
	switch kind {
	case "script":
		fileVal, ok := value.Get("file")
		if !ok {
			return Loc{}, fmt.Errorf("missing field `where.file`")
		}
		file, _ := fileVal.AsStr()
		label := ""
		if lv, ok := value.Get("label"); ok && lv.Kind == JsonStr {
			label, _ = lv.AsStr()
		}
		pcVal, ok := value.Get("pc")
		if !ok {
			return Loc{}, fmt.Errorf("missing field `where.pc`")
		}
		pc, ok := pcVal.AsInt()
		if !ok || pc < 0 {
			return Loc{}, fmt.Errorf("bad `where.pc`")
		}
		cmd := ""
		if cv, ok := value.Get("cmd"); ok && cv.Kind == JsonStr {
			cmd, _ = cv.AsStr()
		}
		return Loc{Kind: LocScript, ScriptFile: file, ScriptLabel: label, ScriptPC: int(pc), ScriptCmd: cmd}, nil
	case "data":
		pathVal, ok := value.Get("path")
		if !ok {
			return Loc{}, fmt.Errorf("missing field `where.path`")
		}
		pathStr, ok := pathVal.AsStr()
		if !ok {
			return Loc{}, fmt.Errorf("`where.path` is not a string")
		}
		path, err := bytesFromString(pathStr)
		if err != nil {
			return Loc{}, err
		}
		offVal, ok := value.Get("offset")
		if !ok {
			return Loc{}, fmt.Errorf("missing field `where.offset`")
		}
		offset, ok := offVal.AsInt()
		if !ok || offset < 0 {
			return Loc{}, fmt.Errorf("bad `where.offset`")
		}
		return Loc{Kind: LocData, DataPath: string(path), DataOffset: int(offset)}, nil
	case "table":
		nameVal, ok := value.Get("name")
		if !ok {
			return Loc{}, fmt.Errorf("missing field `where.name`")
		}
		name, _ := nameVal.AsStr()
		return Loc{Kind: LocTable, TableName: name}, nil
	case "none":
		return Loc{Kind: LocNone}, nil
	}
	return Loc{}, fmt.Errorf("unknown location kind `%s`", kind)
}
