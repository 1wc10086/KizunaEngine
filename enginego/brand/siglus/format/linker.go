package format

// Scene linker 工具函数（siglus_scene_linker 的运行时无关部分移植）：
// pack 头字段表、LinkOptions、源文件加密（encrypt_source 的 MD5 tile-mask）、
// 源归档组装、#property/#command 声明解析，以及整包链接 LinkScenePack。
// 只供离线构建工具使用，session 运行时不引用。

import (
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
)

// PackHeaderFields 与 SceneHeaderFields 是两种头部的 i32 字段数（Rust 同名常量）。
const (
	PackHeaderFields   = 23
	PackHeaderSize     = PackHeaderFields * 4
	SceneHeaderFields  = 33
	SceneHeaderSize    = SceneHeaderFields * 4
)

// SceneHeaderFieldNames 是 SCN 头 33 字段顺序（S_tnm_scn_header，132 字节）。
var SceneHeaderFieldNames = [SceneHeaderFields]string{
	"header_size", "scn_ofs", "scn_size", "str_index_list_ofs", "str_index_cnt",
	"str_list_ofs", "str_cnt", "label_list_ofs", "label_cnt", "z_label_list_ofs",
	"z_label_cnt", "cmd_label_list_ofs", "cmd_label_cnt", "scn_prop_list_ofs",
	"scn_prop_cnt", "scn_prop_name_index_list_ofs", "scn_prop_name_index_cnt",
	"scn_prop_name_list_ofs", "scn_prop_name_cnt", "scn_cmd_list_ofs", "scn_cmd_cnt",
	"scn_cmd_name_index_list_ofs", "scn_cmd_name_index_cnt", "scn_cmd_name_list_ofs",
	"scn_cmd_name_cnt", "call_prop_name_index_list_ofs", "call_prop_name_index_cnt",
	"call_prop_name_list_ofs", "call_prop_name_cnt", "namae_list_ofs", "namae_cnt",
	"read_flag_list_ofs", "read_flag_cnt",
}

// PackHeaderFieldNames 是 Scene.pck 包头 23 字段顺序（S_tnm_pack_scn_header，92 字节）。
var PackHeaderFieldNames = [PackHeaderFields]string{
	"header_size", "inc_prop_list_ofs", "inc_prop_cnt", "inc_prop_name_index_list_ofs",
	"inc_prop_name_index_cnt", "inc_prop_name_list_ofs", "inc_prop_name_cnt",
	"inc_cmd_list_ofs", "inc_cmd_cnt", "inc_cmd_name_index_list_ofs",
	"inc_cmd_name_index_cnt", "inc_cmd_name_list_ofs", "inc_cmd_name_cnt",
	"scn_name_index_list_ofs", "scn_name_index_cnt", "scn_name_list_ofs", "scn_name_cnt",
	"scn_data_index_list_ofs", "scn_data_index_cnt", "scn_data_list_ofs", "scn_data_cnt",
	"scn_data_exe_angou_mod", "original_source_header_size",
}

// IncProperty / IncCommand / IncDefinitions 是 #property/#command 声明表。
type IncProperty struct {
	Name string
	Form int32
	Size int32
}

type IncCommand struct {
	Name string
}

type IncDefinitions struct {
	Properties []IncProperty
	Commands   []IncCommand
}

// SceneInput / SourceInput 是链接器输入：已编译场景对象、原始源文件。
type SceneInput struct {
	Name string
	Data []byte
}

type SourceInput struct {
	// Name 是嵌入加密对象里的相对源名（Windows 路径风格），Data 是原始字节。
	Name string
	Data []byte
}

// SourceEncryptionParameters 是缺失的 tnm_source_angou.h 常量组（Rust 同名字段）。
type SourceEncryptionParameters struct {
	EasyKey        []byte
	EasyIndex      int
	MaskKey        []byte
	MaskIndex      int
	GarbageKey     []byte
	GarbageIndex   int
	FinalKey       []byte
	FinalIndex     int
	NameKey        []byte
	NameIndex      int
	MaskWidthMD5Index  int
	MaskWidthModulus   int
	MaskWidthAdd       int
	MaskHeightMD5Index int
	MaskHeightModulus  int
	MaskHeightAdd      int
	MaskMD5Index       int
	MapWidthMD5Index   int
	MapWidthModulus    int
	MapWidthAdd        int
	GarbageMD5Index    int
	TileRepeatX        int32
	TileRepeatY        int32
	TileLimit          byte
}

// LinkOptions 是链接参数（Rust LinkOptions）：Compress=false 是原始编译器的
// easy-link 形态；ExeKey 为 nil 或全零表示不加密 exe 层（开发模式，Rust 同语义）。
type LinkOptions struct {
	Compress             bool
	FixedSceneKey        []byte
	ExeKey               *[16]byte
	OriginalSources      []SourceInput
	SourceEncryption     *SourceEncryptionParameters
}

func validateSourceParameters(p *SourceEncryptionParameters) error {
	for name, key := range map[string][]byte{
		"easy_key": p.EasyKey, "mask_key": p.MaskKey, "garbage_key": p.GarbageKey,
		"final_key": p.FinalKey, "name_key": p.NameKey,
	} {
		if len(key) == 0 {
			return fmt.Errorf("linker: source-encryption %s cannot be empty", name)
		}
	}
	indices := map[string]int{
		"mask_width_md5_index": p.MaskWidthMD5Index, "mask_height_md5_index": p.MaskHeightMD5Index,
		"mask_md5_index": p.MaskMD5Index, "map_width_md5_index": p.MapWidthMD5Index,
		"garbage_md5_index": p.GarbageMD5Index,
	}
	for name, idx := range indices {
		if idx < 0 || idx >= 16 {
			return fmt.Errorf("linker: source-encryption %s must be below 16", name)
		}
	}
	values := map[string]int{
		"mask_width_modulus": p.MaskWidthModulus, "mask_height_modulus": p.MaskHeightModulus,
		"mask_width_add": p.MaskWidthAdd, "mask_height_add": p.MaskHeightAdd, "map_width_add": p.MapWidthAdd,
	}
	for name, v := range values {
		if v == 0 {
			return fmt.Errorf("linker: source-encryption %s cannot be zero", name)
		}
	}
	return nil
}

// xorFrom 从 start 偏移起循环异或（Rust xor_from）。
func xorFrom(data, key []byte, start int) {
	if len(key) == 0 {
		return
	}
	for i := range data {
		data[i] ^= key[(start+i)%len(key)]
	}
}

func utf16LEBytes(s string) []byte {
	out := make([]byte, 0, len(s)*2)
	for _, u := range utf16.Encode([]rune(s)) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

func putI32(dst *[]byte, v int32) {
	*dst = binary.LittleEndian.AppendUint32(*dst, uint32(v))
}

func putIndex(dst *[]byte, off, size int32) {
	putI32(dst, off)
	putI32(dst, size)
}

// tileCopy 按 MD5 派生 mask 的瓦片选择把 src 拷进 dst（Rust tile_copy）：
// map 按 dword 遍历，mask 字节 >= TileLimit 的格子在正/反两遍中互补出现，
// 两遍叠起来得到完整明文被打散成两张"图"的拼合形态。
func tileCopy(dst, src []byte, mapW, mapH int, mask []byte, maskW, maskH int, p *SourceEncryptionParameters, reverse bool) {
	startX := repeatStart(p.TileRepeatX, maskW)
	startY := repeatStart(p.TileRepeatY, maskH)
	for y := 0; y < mapH; y++ {
		maskY := (startY + y) % maskH
		for x := 0; x < mapW; x++ {
			maskX := (startX + x) % maskW
			selected := mask[maskY*maskW+maskX] >= p.TileLimit
			if selected != reverse {
				off := (y*mapW + x) * 4
				copy(dst[off:off+4], src[off:off+4])
			}
		}
	}
}

func repeatStart(repeat int32, size int) int {
	if repeat <= 0 {
		v := -repeat
		if v < 0 {
			v = ^v // MinInt32 的补码取负会溢出；实际 repeat 不会到此值
		}
		return int(uint32(v)) % size
	}
	return (size - int(repeat)%size) % size
}

// EncryptSource 实现 C_tnms_source_angou::encryption（Rust encrypt_source）：
// LZSS 打包 → easy XOR → MD5 分瓦片掩码打散 + 垃圾填充 → final XOR。
func EncryptSource(source []byte, name string, p *SourceEncryptionParameters) ([]byte, error) {
	if p == nil {
		return nil, fmt.Errorf("linker: source-encryption parameters required")
	}
	if err := validateSourceParameters(p); err != nil {
		return nil, err
	}
	var packed []byte
	if len(source) > 0 {
		packed = LZSSPack(source)
	}
	xorFrom(packed, p.EasyKey, p.EasyIndex)
	digest := md5.Sum(packed)

	nameData := utf16LEBytes(name)
	xorFrom(nameData, p.NameKey, p.NameIndex)

	maskW := int(digest[p.MaskWidthMD5Index])%p.MaskWidthModulus + p.MaskWidthAdd
	maskH := int(digest[p.MaskHeightMD5Index])%p.MaskHeightModulus + p.MaskHeightAdd
	if maskW <= 0 || maskH <= 0 {
		return nil, fmt.Errorf("linker: source-encryption mask size out of bounds")
	}
	mask := make([]byte, maskW*maskH)
	for i := range mask {
		mask[i] = p.MaskKey[(p.MaskIndex+i)%len(p.MaskKey)] ^ digest[(p.MaskMD5Index+i)%16]
	}

	mapW := int(digest[p.MapWidthMD5Index])%p.MapWidthModulus + p.MapWidthAdd
	if mapW <= 0 {
		return nil, fmt.Errorf("linker: source-encryption map width out of bounds")
	}
	byteHalf := (len(packed) + 1) / 2
	dwordHalf := (byteHalf + 3) / 4
	mapH := (dwordHalf + mapW - 1) / mapW
	mapSize := mapW * mapH * 4
	origPacked := len(packed)
	packed = append(packed, make([]byte, 2*mapSize-origPacked)...)
	for i := origPacked; i < len(packed); i++ {
		garbageIdx := p.GarbageIndex + i - origPacked
		md5Idx := p.GarbageMD5Index + i - origPacked
		packed[i] = p.GarbageKey[garbageIdx%len(p.GarbageKey)] ^ digest[md5Idx%16]
	}

	out := make([]byte, 0, 24+4+len(nameData)+2*mapSize)
	putI32(&out, 1)
	putI32(&out, int32(origPacked))
	out = append(out, digest[:]...)
	putI32(&out, int32(len(nameData)))
	out = append(out, nameData...)
	mapsStart := len(out)
	out = append(out, make([]byte, 2*mapSize)...)
	dst1 := out[mapsStart : mapsStart+mapSize]
	dst2 := out[mapsStart+mapSize:]
	tileCopy(dst1, packed[:mapSize], mapW, mapH, mask, maskW, maskH, p, false)
	tileCopy(dst1, packed[byteHalf:byteHalf+mapSize], mapW, mapH, mask, maskW, maskH, p, true)
	tileCopy(dst2, packed[:mapSize], mapW, mapH, mask, maskW, maskH, p, true)
	tileCopy(dst2, packed[byteHalf:byteHalf+mapSize], mapW, mapH, mask, maskW, maskH, p, false)
	xorFrom(out, p.FinalKey, p.FinalIndex)
	return out, nil
}

// SourceArchive 是 build_source_archive 的结果：尺寸头对象 + 各源对象拼接。
type SourceArchive struct {
	HeaderSize   int32
	ObjectSizes  []uint32
	Data         []byte
}

// BuildSourceArchive 按 main_proc_link.cpp 组 [加密尺寸表][加密源对象...]。
func BuildSourceArchive(sources []SourceInput, p *SourceEncryptionParameters) (*SourceArchive, error) {
	if p == nil {
		return nil, fmt.Errorf("linker: source-encryption parameters required")
	}
	if err := validateSourceParameters(p); err != nil {
		return nil, err
	}
	objects := make([][]byte, 0, len(sources))
	sizes := make([]uint32, 0, len(sources))
	for _, s := range sources {
		obj, err := EncryptSource(s.Data, s.Name, p)
		if err != nil {
			return nil, fmt.Errorf("linker: encrypt original source %s: %w", s.Name, err)
		}
		sizes = append(sizes, uint32(len(obj)))
		objects = append(objects, obj)
	}
	sizeBytes := make([]byte, 0, len(sizes)*4)
	for _, sz := range sizes {
		sizeBytes = binary.LittleEndian.AppendUint32(sizeBytes, sz)
	}
	sizeObj, err := EncryptSource(sizeBytes, "__DummyName__", p)
	if err != nil {
		return nil, err
	}
	data := make([]byte, 0, len(sizeObj))
	data = append(data, sizeObj...)
	for _, o := range objects {
		data = append(data, o...)
	}
	return &SourceArchive{HeaderSize: int32(len(sizeObj)), ObjectSizes: sizes, Data: data}, nil
}

// --- #property / #command 声明解析 ------------------------------------------

func validateIncDefinitions(d *IncDefinitions) error {
	seen := make(map[string]bool)
	for _, p := range d.Properties {
		if seen[p.Name] {
			return fmt.Errorf("linker: duplicate definition name: %s", p.Name)
		}
		seen[p.Name] = true
	}
	for _, c := range d.Commands {
		if seen[c.Name] {
			return fmt.Errorf("linker: duplicate definition name: %s", c.Name)
		}
		seen[c.Name] = true
	}
	return nil
}

// ParseIncDeclarations 解析 inc 文件的 #property/#command 声明（Rust
// parse_inc_declarations）：先剥注释并转小写，引号内内容原样保留；
// forms 是表单名 → 形态码的映射（如 "int"→10）。
func ParseIncDeclarations(text string, forms map[string]int32) (*IncDefinitions, error) {
	clean, err := stripIncCommentsAndLower(text)
	if err != nil {
		return nil, err
	}
	defs := &IncDefinitions{}
	type declAt struct {
		at   int
		kind string
	}
	var positions []declAt
	for _, needle := range []string{"#property", "#command"} {
		for start := 0; ; {
			idx := strings.Index(clean[start:], needle)
			if idx < 0 {
				break
			}
			at := start + idx
			positions = append(positions, declAt{at, needle})
			start = at + len(needle)
		}
	}
	// 按位置排序（插入排序即可，声明数很少）。
	for i := 1; i < len(positions); i++ {
		for j := i; j > 0 && positions[j].at < positions[j-1].at; j-- {
			positions[j], positions[j-1] = positions[j-1], positions[j]
		}
	}
	for idx, pos := range positions {
		start := pos.at + len(pos.kind)
		end := len(clean)
		if idx+1 < len(positions) {
			end = positions[idx+1].at
		}
		decl := strings.TrimSpace(clean[start:end])
		if pos.kind == "#property" {
			prop, err := parseIncProperty(decl, forms)
			if err != nil {
				return nil, err
			}
			defs.Properties = append(defs.Properties, prop)
		} else {
			name := decl
			if cut := strings.IndexAny(name, " \t\r\n(:"); cut >= 0 {
				name = name[:cut]
			}
			if name == "" {
				return nil, fmt.Errorf("linker: #command is missing a name")
			}
			defs.Commands = append(defs.Commands, IncCommand{Name: name})
		}
	}
	if err := validateIncDefinitions(defs); err != nil {
		return nil, err
	}
	return defs, nil
}

func parseIncProperty(decl string, forms map[string]int32) (IncProperty, error) {
	nameEnd := strings.IndexAny(decl, " \t\r\n:")
	if nameEnd < 0 {
		nameEnd = len(decl)
	}
	name := strings.TrimSpace(decl[:nameEnd])
	if name == "" {
		return IncProperty{}, fmt.Errorf("linker: #property is missing a name")
	}
	form := int32(10)
	var size int32
	if colon := strings.IndexByte(decl, ':'); colon >= 0 {
		rest := strings.TrimLeft(decl[colon+1:], " \t\r\n")
		end := 0
		for end < len(rest) {
			c := rest[end]
			if c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
				end++
				continue
			}
			break
		}
		formName := rest[:end]
		fv, ok := forms[formName]
		if !ok {
			return IncProperty{}, fmt.Errorf("linker: unknown property form %s", formName)
		}
		form = fv
		if open := strings.IndexByte(rest, '['); open >= 0 {
			closeIdx := strings.IndexByte(rest[open+1:], ']')
			if closeIdx < 0 {
				return IncProperty{}, fmt.Errorf("linker: unterminated property array size")
			}
			n, err := strconv.ParseInt(strings.TrimSpace(rest[open+1:open+1+closeIdx]), 10, 32)
			if err != nil {
				return IncProperty{}, fmt.Errorf("linker: bad property array size: %w", err)
			}
			size = int32(n)
			if form != 11 && form != 21 {
				return IncProperty{}, fmt.Errorf("linker: only intlist and strlist properties may specify array size")
			}
		}
	}
	if form == 0 {
		return IncProperty{}, fmt.Errorf("linker: void property is invalid")
	}
	return IncProperty{Name: name, Form: form, Size: size}, nil
}

// stripIncCommentsAndLower 剥 ;、//、/* */ 注释并把代码部分转小写；
// 引号内原样保留，未闭合引号/块注释报错（Rust strip_comments_and_lower 同语义）。
func stripIncCommentsAndLower(text string) (string, error) {
	runes := []rune(text)
	var out []rune
	out = make([]rune, 0, len(runes))
	var quote rune
	lineComment, blockComment := false, false
	for i := 0; i < len(runes); {
		ch := runes[i]
		var next rune
		hasNext := i+1 < len(runes)
		if hasNext {
			next = runes[i+1]
		}
		switch {
		case ch == '\n':
			lineComment = false
			out = append(out, ch)
			i++
		case lineComment:
			i++
		case blockComment:
			if ch == '*' && hasNext && next == '/' {
				blockComment = false
				i += 2
			} else {
				i++
			}
		case quote != 0:
			out = append(out, ch)
			if ch == '\\' && hasNext {
				out = append(out, next)
				i += 2
			} else {
				if ch == quote {
					quote = 0
				}
				i++
			}
		case ch == '\'' || ch == '"':
			quote = ch
			out = append(out, ch)
			i++
		case ch == ';' || (ch == '/' && hasNext && next == '/'):
			lineComment = true
			if ch == '/' {
				i += 2
			} else {
				i++
			}
		case ch == '/' && hasNext && next == '*':
			blockComment = true
			i += 2
		default:
			for _, lo := range lowerRunes(ch) {
				out = append(out, lo)
			}
			i++
		}
	}
	if quote != 0 {
		return "", fmt.Errorf("linker: unterminated quote in inc definitions")
	}
	if blockComment {
		return "", fmt.Errorf("linker: unterminated block comment in inc definitions")
	}
	return string(out), nil
}

// asciiLower 复用 dbs.go 的既有实现（只折 A-Z）。

func lowerRunes(ch rune) []rune {
	if ch >= 'A' && ch <= 'Z' {
		return []rune{ch - 'A' + 'a'}
	}
	// 其余字符用 Unicode 小写折叠近似 Rust 的 to_lowercase（声明名实际是 ASCII）。
	s := strings.ToLower(string(ch))
	return []rune(s)
}

// --- 整包链接（Rust link 的运行时无关部分）----------------------------------

type sceneCmdLabel struct {
	id     int32
	offset int32
}

func parseLinkerScene(data []byte) ([]sceneCmdLabel, error) {
	if len(data) < SceneHeaderSize {
		return nil, fmt.Errorf("linker: compiled scene is shorter than its 132-byte header")
	}
	field := func(i int) int32 {
		return int32(binary.LittleEndian.Uint32(data[i*4 : i*4+4]))
	}
	if field(0) != SceneHeaderSize {
		return nil, fmt.Errorf("linker: scene header_size is %d, expected %d", field(0), SceneHeaderSize)
	}
	listOfs, cnt := field(11), field(12) // cmd_label_list_ofs/cnt（索引 11/12 对齐名字表）
	if listOfs < 0 || cnt < 0 {
		return nil, fmt.Errorf("linker: negative command label table field")
	}
	if int64(listOfs)+int64(cnt)*8 > int64(len(data)) {
		return nil, fmt.Errorf("linker: command label table is out of bounds")
	}
	labels := make([]sceneCmdLabel, 0, cnt)
	for i := 0; i < int(cnt); i++ {
		base := int(listOfs) + i*8
		labels = append(labels, sceneCmdLabel{
			id:     int32(binary.LittleEndian.Uint32(data[base : base+4])),
			offset: int32(binary.LittleEndian.Uint32(data[base+4 : base+8])),
		})
	}
	return labels, nil
}

func appendLinkerIndices(out *[]byte, stringsList []string) error {
	var strOff int32
	for _, s := range stringsList {
		units := int32(len(utf16.Encode([]rune(s))))
		putIndex(out, strOff, units)
		strOff += units
	}
	return nil
}

func appendLinkerStrings(out *[]byte, stringsList []string) {
	for _, s := range stringsList {
		*out = append(*out, utf16LEBytes(s)...)
	}
}

// LinkScenePack 把已编译场景 + inc 声明链接成 Scene.pck 字节（Rust link 同布局）。
// 只供离线工具调用；解析期错误（未解析命令、重复定义等）照 Rust bail。
func LinkScenePack(scenes []SceneInput, defs *IncDefinitions, opts *LinkOptions) ([]byte, error) {
	if len(scenes) == 0 {
		return nil, fmt.Errorf("linker: at least one compiled scene is required")
	}
	if opts == nil {
		opts = &LinkOptions{}
	}
	if defs == nil {
		defs = &IncDefinitions{}
	}
	if opts.Compress {
		if len(opts.FixedSceneKey) == 0 {
			return nil, fmt.Errorf("linker: fixed scene XOR key cannot be empty in compressed mode")
		}
		if opts.SourceEncryption == nil {
			return nil, fmt.Errorf("linker: compressed Scene.pck requires source-encryption parameters")
		}
	} else if opts.SourceEncryption != nil || len(opts.OriginalSources) > 0 {
		return nil, fmt.Errorf("linker: original sources are only valid in compressed mode")
	}
	if err := validateIncDefinitions(defs); err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(scenes))
	parsed := make([][]sceneCmdLabel, len(scenes))
	sceneNames := make([]string, len(scenes))
	for i, s := range scenes {
		normalized := asciiLower(s.Name) // Rust to_ascii_lowercase：只折 A-Z，场景名里的非 ASCII 原样
		if normalized == "" {
			return nil, fmt.Errorf("linker: scene name cannot be empty")
		}
		if seen[normalized] {
			return nil, fmt.Errorf("linker: duplicate scene name: %s", normalized)
		}
		seen[normalized] = true
		sceneNames[i] = normalized
		labels, err := parseLinkerScene(s.Data)
		if err != nil {
			return nil, fmt.Errorf("linker: scene %s: %w", normalized, err)
		}
		parsed[i] = labels
	}
	resolved := make([]*sceneCmdLabel, len(defs.Commands))
	for si, labels := range parsed {
		for _, label := range labels {
			if label.id < 0 {
				return nil, fmt.Errorf("linker: scene %s contains negative command id %d", scenes[si].Name, label.id)
			}
			if int(label.id) >= len(defs.Commands) {
				continue // 场景局部命令标签按 Rust 语义忽略
			}
			if resolved[label.id] != nil {
				return nil, fmt.Errorf("linker: command %s is defined more than once", defs.Commands[label.id].Name)
			}
			l := sceneCmdLabel{id: int32(si), offset: label.offset}
			resolved[label.id] = &l
		}
	}
	for i, cmd := range defs.Commands {
		if resolved[i] == nil {
			return nil, fmt.Errorf("linker: command %s is declared but unresolved", cmd.Name)
		}
	}
	propNames := make([]string, len(defs.Properties))
	for i, p := range defs.Properties {
		propNames[i] = p.Name
	}
	cmdNames := make([]string, len(defs.Commands))
	for i, c := range defs.Commands {
		cmdNames[i] = c.Name
	}

	// 全零 exe key 是开发模式（Rust 同语义）：按无 key 处理并清 mod 标志。
	var exeKey []byte
	if opts.ExeKey != nil {
		nonzero := false
		for _, b := range opts.ExeKey {
			if b != 0 {
				nonzero = true
				break
			}
		}
		if nonzero {
			exeKey = opts.ExeKey[:]
		}
	}
	chunks := make([][]byte, len(scenes))
	for i, s := range scenes {
		var chunk []byte
		if opts.Compress {
			chunk = LZSSPack(s.Data)
			XORCycleInPlace(chunk, opts.FixedSceneKey)
		} else {
			chunk = append([]byte(nil), s.Data...)
		}
		if exeKey != nil {
			XORCycleInPlace(chunk, exeKey)
		}
		chunks[i] = chunk
	}

	out := make([]byte, PackHeaderSize)
	var header [PackHeaderFields]int32
	header[0] = PackHeaderSize
	offset := func() int32 { return int32(len(out)) }

	header[1] = offset()
	header[2] = int32(len(defs.Properties))
	for _, p := range defs.Properties {
		putI32(&out, p.Form)
		putI32(&out, p.Size)
	}
	header[3] = offset()
	header[4] = int32(len(propNames))
	_ = appendLinkerIndices(&out, propNames)
	header[5] = offset()
	header[6] = int32(len(propNames))
	appendLinkerStrings(&out, propNames)

	header[7] = offset()
	header[8] = int32(len(defs.Commands))
	for _, r := range resolved {
		putI32(&out, r.id)
		putI32(&out, r.offset)
	}
	header[9] = offset()
	header[10] = int32(len(cmdNames))
	_ = appendLinkerIndices(&out, cmdNames)
	header[11] = offset()
	header[12] = int32(len(cmdNames))
	appendLinkerStrings(&out, cmdNames)

	header[13] = offset()
	header[14] = int32(len(sceneNames))
	_ = appendLinkerIndices(&out, sceneNames)
	header[15] = offset()
	header[16] = int32(len(sceneNames))
	appendLinkerStrings(&out, sceneNames)

	header[17] = offset()
	header[18] = int32(len(chunks))
	var chunkOff int32
	for _, chunk := range chunks {
		putIndex(&out, chunkOff, int32(len(chunk)))
		chunkOff += int32(len(chunk))
	}
	header[19] = offset()
	header[20] = int32(len(chunks))
	if exeKey != nil {
		header[21] = 1
	}
	var archive *SourceArchive
	if opts.Compress {
		a, err := BuildSourceArchive(opts.OriginalSources, opts.SourceEncryption)
		if err != nil {
			return nil, err
		}
		archive = a
		header[22] = a.HeaderSize
	}
	for _, chunk := range chunks {
		out = append(out, chunk...)
	}
	if archive != nil {
		out = append(out, archive.Data...)
	}
	for i, f := range header {
		binary.LittleEndian.PutUint32(out[i*4:i*4+4], uint32(f))
	}
	return out, nil
}
