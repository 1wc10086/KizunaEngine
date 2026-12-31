package format

// eden 存档容器：`;\n!` 前缀 + 签名 + 注释 + 4 字节 route + zlib 压缩正文。
// 正文是纯文本段落（variables / backlog），原版用 CP932，端口的“port”
// 存档改用 UTF-8。

import (
	"bytes"
	"compress/zlib"
	"io"
	"strings"
	"unicode/utf8"
)

var (
	saveZlibMagic      = []byte{0x78, 0x9C}
	saveContainerMagic = []byte(";\n!\xAA")
	saveSignature      = []byte("eden 1.00")
	savePortSignature  = []byte("eden port 1.00")
)

// BacklogFieldOrder 是 backlog 条目写回时的字段顺序。
var BacklogFieldOrder = []string{
	"LC", "L0", "L1", "L2", "L3", "CS1", "CS2", "CS3", "CF1", "CF2", "CF3",
	"CP1", "CP2", "CT1", "CT2", "CT3", "CT4", "CT5", "CT6", "CT7", "Frm", "FrP",
	"CO0", "CO1", "CO2", "Cs0", "Cs1", "Cs2", "bgH", "bgS", "bgV", "stH", "stS",
	"stV", "CB1", "CB1v", "CE1", "CE2", "Ce1", "Ce2", "Ce3", "Ce4", "Ce5",
	"Ct1", "Ct2", "Ct3",
}

// SaveErrorKind 区分存档错误类别。
type SaveErrorKind uint8

const (
	SaveBadContainer SaveErrorKind = iota
	SaveZlibError
	SaveSectionError
)

// SaveError 是存档解析错误；Kind 决定 Detail 的含义。
type SaveError struct {
	Kind   SaveErrorKind
	Detail string
}

func (e *SaveError) Error() string {
	switch e.Kind {
	case SaveBadContainer:
		return "容器异常: " + e.Detail
	case SaveZlibError:
		return "zlib 解压失败"
	default:
		return "段落缺失: " + e.Detail
	}
}

func badContainer(detail string) error { return &SaveError{Kind: SaveBadContainer, Detail: detail} }

// KeyValue 是有序的字符串对，对应 Rust 的 (String, String)。
type KeyValue struct {
	Key   string
	Value string
}

// SaveData 是存档正文：变量表与 backlog。
type SaveData struct {
	Variables []KeyValue        `json:"variables"`
	Backlog   []BacklogEntryRaw `json:"backlog"`
}

// BacklogEntryRaw 是一条 backlog 记录，字段保持文件内顺序。
type BacklogEntryRaw struct {
	Fields []KeyValue `json:"fields"`
}

// Get 返回指定字段；第二个返回值对应 Option。
func (e *BacklogEntryRaw) Get(key string) (string, bool) {
	for _, field := range e.Fields {
		if field.Key == key {
			return field.Value, true
		}
	}
	return "", false
}

// ReadSav 解出存档正文。
func ReadSav(data []byte) (*SaveData, error) {
	if !bytes.HasPrefix(data, []byte(";\n!")) {
		return nil, badContainer("缺 ;\\n! 前缀")
	}
	z := bytes.Index(data, saveZlibMagic)
	if z < 0 {
		return nil, badContainer("未找到 zlib 流")
	}
	raw, err := inflateAll(data[z:])
	if err != nil {
		return nil, &SaveError{Kind: SaveZlibError}
	}
	if isPortSave(data) {
		if !utf8.Valid(raw) {
			return nil, badContainer("端口存档体不是 UTF-8")
		}
		return ParseBody(string(raw))
	}
	return ParseBody(CP932ToString(raw))
}

// inflateAll 解压一段 zlib 流；多余尾字节被忽略（与 flate2 一致）。
func inflateAll(data []byte) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(zr)
}

// ParseBody 解析正文文本；没有 variables 段落时报错。
func ParseBody(text string) (*SaveData, error) {
	data := &SaveData{Variables: []KeyValue{}, Backlog: []BacklogEntryRaw{}}
	section := 0
	var cur []KeyValue
	for _, line := range rustLines(text) {
		switch line {
		case "<begin variables>":
			section = 1
		case "<end variables>":
			section = 0
		case "<<begin backlog>>":
			section = 2
		case "<<end backlog>>":
			if len(cur) > 0 {
				data.Backlog = append(data.Backlog, BacklogEntryRaw{Fields: cur})
				cur = nil
			}
			section = 0
		case "ZZ":
			data.Backlog = append(data.Backlog, BacklogEntryRaw{Fields: cur})
			cur = nil
		default:
			if section == 1 {
				if rest, ok := strings.CutPrefix(line, "!"); ok {
					if i := strings.IndexByte(rest, '\t'); i >= 0 {
						data.Variables = append(data.Variables, KeyValue{Key: rest[:i], Value: rest[i+1:]})
					}
				}
			} else if section == 2 {
				if i := strings.IndexByte(line, '\t'); i >= 0 {
					cur = append(cur, KeyValue{Key: line[:i], Value: line[i+1:]})
				} else if line != "" {
					cur = append(cur, KeyValue{Key: line})
				}
			}
		}
	}
	if len(data.Variables) == 0 {
		return nil, &SaveError{Kind: SaveSectionError, Detail: "<begin variables>"}
	}
	return data, nil
}

// rustLines 复刻 Rust str::lines：按 '\n' 切分，去掉行尾 '\r'，
// 末尾换行不产生空行。
func rustLines(text string) []string {
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return lines
}

// SaveHeader 是注释与 route 字节。
type SaveHeader struct {
	Comment string  `json:"comment"`
	Route   [4]byte `json:"route"`
}

// SaveFile 是完整存档：头 + 正文。
type SaveFile struct {
	Header SaveHeader `json:"header"`
	Body   SaveData   `json:"body"`
}

// ReadSaveFile 解析完整存档容器（含注释与 route）。
func ReadSaveFile(data []byte) (*SaveFile, error) {
	afterMagic, ok := bytes.CutPrefix(data, saveContainerMagic)
	if !ok {
		return nil, badContainer("缺 ;\\n!\\xAA 前缀")
	}
	var rest []byte
	var utf8Body bool
	if r, ok := bytes.CutPrefix(afterMagic, savePortSignature); ok {
		rest, utf8Body = r, true
	} else if r, ok := bytes.CutPrefix(afterMagic, saveSignature); ok {
		rest = r
	} else {
		return nil, badContainer("缺已知存档签名")
	}
	rest, ok = bytes.CutPrefix(rest, []byte{0})
	if !ok {
		return nil, badContainer("缺签名后 NUL")
	}
	cend := bytes.IndexByte(rest, 0)
	if cend < 0 {
		return nil, badContainer("注释未终止")
	}
	var comment string
	if utf8Body {
		if !utf8.Valid(rest[:cend]) {
			return nil, badContainer("端口存档注释不是 UTF-8")
		}
		comment = string(rest[:cend])
	} else {
		comment = CP932ToString(rest[:cend])
	}
	rest = rest[cend+1:]
	if len(rest) < 4 {
		return nil, badContainer("缺 route 4 字节")
	}
	header := SaveHeader{Comment: comment, Route: [4]byte{rest[0], rest[1], rest[2], rest[3]}}
	body, err := ReadSav(data)
	if err != nil {
		return nil, err
	}
	return &SaveFile{Header: header, Body: *body}, nil
}

// DecompressedBody 只解压正文；端口存档按 UTF-8，其余按 CP932 有损解码。
func DecompressedBody(data []byte) (string, error) {
	z := bytes.Index(data, saveZlibMagic)
	if z < 0 {
		return "", badContainer("未找到 zlib 流")
	}
	raw, err := inflateAll(data[z:])
	if err != nil {
		return "", &SaveError{Kind: SaveZlibError}
	}
	if isPortSave(data) {
		if !utf8.Valid(raw) {
			return "", badContainer("端口存档体不是 UTF-8")
		}
		return string(raw), nil
	}
	return CP932ToString(raw), nil
}

// WriteSav 按原版容器写存档（CP932 注释与正文）。
func WriteSav(file *SaveFile) []byte {
	body := StringToCP932(WriteBody(&file.Body))
	return writeSaveContainer(file, saveSignature, StringToCP932(file.Header.Comment), body)
}

// WritePortSav 按端口容器写存档（UTF-8 注释与正文）。
func WritePortSav(file *SaveFile) []byte {
	return writeSaveContainer(file, savePortSignature, []byte(file.Header.Comment), []byte(WriteBody(&file.Body)))
}

// writeSaveContainer 拼出容器头并 zlib 压缩正文。
func writeSaveContainer(file *SaveFile, signature, comment, body []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(body)/2 + 64)
	out.Write(saveContainerMagic)
	out.Write(signature)
	out.WriteByte(0)
	out.Write(comment)
	out.WriteByte(0)
	out.Write(file.Header.Route[:])
	zw := zlib.NewWriter(&out)
	// 内存缓冲区的写入不会失败；zlib 的 Close 同样只会因底层写失败而报错。
	_, _ = zw.Write(body)
	_ = zw.Close()
	return out.Bytes()
}

// isPortSave 判断是否是端口存档格式。
func isPortSave(data []byte) bool {
	rest, ok := bytes.CutPrefix(data, saveContainerMagic)
	return ok && bytes.HasPrefix(rest, savePortSignature)
}

// WriteBody 把正文写成文本段落。
func WriteBody(data *SaveData) string {
	var s strings.Builder
	s.WriteString("<begin variables>\n")
	for _, pair := range data.Variables {
		s.WriteByte('!')
		s.WriteString(pair.Key)
		s.WriteByte('\t')
		s.WriteString(pair.Value)
		s.WriteByte('\n')
	}
	s.WriteString("<end variables>\n")
	s.WriteString("<<begin backlog>>\n")
	for _, entry := range data.Backlog {
		for _, key := range BacklogFieldOrder {
			value, _ := entry.Get(key)
			s.WriteString(key)
			s.WriteByte('\t')
			s.WriteString(value)
			s.WriteByte('\n')
		}
		s.WriteString("ZZ\n")
	}
	s.WriteString("<<end backlog>>\n")
	return s.String()
}

// 编译期确认 SaveError 是 error。
var _ error = (*SaveError)(nil)
