// 本文件对应 Rust format/system_save.rs（CSS1 系统存档，CMVS 的 system.dat）。
//
// 实现范围：
//   - Css1Layout 头解析（Rust Css1Layout::parse）
//   - 1024 字节环形窗 LZSS 解压（Rust system_save::decompress，CSS0 也复用）
//   - Css1Save 解码与状态应用（Rust Css1Save::decode / applied）
//   - FileSystemSave 读取源（Rust SavePath / SystemSaveSource）
//   - SystemSaveHost 的读档处理（Rust handle_read / handle_css0_read，不含 Call）
//
// 注意事项：
//   - format 不能 import vm（vm/machine.go 反过来 import format），因此 Rust 的
//     vm::evaluate::State / dispatch::Call 在这里用结构化接口对接；call.complete(0x4000)
//     与“成功后整体替换 state”由 session 层完成。
//   - 编码方向（write.rs）在 system_save_write.go；CSS0 在 system_save_css0.go；
//     用户目录存储策略（profile.rs）在 system_save_profile.go。
//   - 常量、字段偏移、校验顺序与错误条件逐条照抄 Rust 源文件。
package format

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"math/bits"
	"os"
	"path/filepath"
	"strings"
)

const (
	// PayloadOffset 对应 Rust PAYLOAD_OFFSET：CSS1 头长度，压缩载荷从这里开始。
	PayloadOffset = 360
	// stringOffset 对应 Rust STRING_OFFSET：解压载荷中 64 个有界字符串的起点。
	stringOffset = 44800

	// systemSaveMaxPayload 对应 cmvs-core lib.rs:111 的 MAX_PAYLOAD = 64 MiB。
	// 注：lzss.go 里的 maxPayload 是 512 MiB 的研究上限，与本模块的原始常量不同。
	systemSaveMaxPayload = 64 * 1024 * 1024
)

// css1Key 对应 Rust system_save.rs:19 的 KEY。
var css1Key = []byte("YUKO_KAWAI_PURPLE_SYSTEM_SAVE_CHECK")

// cssU16At / cssU32At 对应 Rust 的 u16_at / u32_at：只在已验证过的头上取值。
func cssU16At(b []byte, at int) uint16 { return uint16(b[at]) | uint16(b[at+1])<<8 }
func cssU32At(b []byte, at int) uint32 {
	return uint32(b[at]) | uint32(b[at+1])<<8 | uint32(b[at+2])<<16 | uint32(b[at+3])<<24
}

// Css1Layout 对应 Rust Css1Layout（system_save.rs:30-35），字段顺序相同。
type Css1Layout struct {
	GameID      uint32 // 头偏移 68
	DecodedSize int    // 解压后载荷长度
	PackedSize  int    // 压缩载荷长度
	ListCounts  [2]int // [偏移 88 的列表 0, 偏移 84 的列表 1]
}

// ParseCss1Layout 对应 Rust Css1Layout::parse（system_save.rs:38-69）。
// header 至少 360 字节；fileSize 是盘上整文件长度，必须等于 360+packed+2。
func ParseCss1Layout(header []byte, fileSize uint64) (Css1Layout, error) {
	if len(header) < PayloadOffset {
		return Css1Layout{}, errors.New("truncated CSS1 metadata")
	}
	if string(header[:4]) != "CSS1" || cssU32At(header, 4) != 104 || cssU16At(header, 76) != 1 {
		return Css1Layout{}, errors.New("unsupported CSS1 header or encoding mode")
	}
	end := uint64(cssU32At(header, 100))
	packed := uint64(cssU32At(header, 96))
	decoded := uint64(cssU32At(header, 92))
	counts := [2]uint32{cssU32At(header, 88), cssU32At(header, 84)}
	if fileSize > systemSaveMaxPayload ||
		decoded > systemSaveMaxPayload ||
		end != uint64(PayloadOffset)+packed ||
		fileSize != end+2 {
		return Css1Layout{}, errors.New("CSS1 lengths exceed bounds or disagree")
	}
	if counts[0] > 4096 || counts[1] > 4096 ||
		decoded < uint64(stringOffset)+64+uint64(counts[0])+uint64(counts[1]) {
		return Css1Layout{}, errors.New("CSS1 decoded layout or list counts exceed bounds")
	}
	return Css1Layout{
		GameID:      cssU32At(header, 68),
		DecodedSize: int(decoded),
		PackedSize:  int(packed),
		ListCounts:  [2]int{int(counts[0]), int(counts[1])},
	}, nil
}

// cssDecompress 对应 Rust system_save.rs:72-115 的 decompress：
// 1024 字节环形窗、初始写位置 976、10 位偏移 / 6 位长度、低位优先的标志字节。
// 错误信息沿用 Rust 原文（即使调用方是 CSS0，消息也写作 CSS1）。
func cssDecompress(input []byte, expected int) ([]byte, error) {
	var ring [1024]byte
	pos, cursor := 976, 0
	var flags uint16
	out := make([]byte, 0, expected)
	for cursor < len(input) {
		flags >>= 1
		if flags&256 == 0 {
			flags = uint16(input[cursor]) | 0xff00
			cursor++
		}
		if flags&1 != 0 {
			if cursor >= len(input) {
				return nil, errors.New("truncated CSS1 LZSS literal")
			}
			value := input[cursor]
			cursor++
			if len(out) == expected {
				return nil, errors.New("CSS1 LZSS output exceeds declared size")
			}
			out = append(out, value)
			ring[pos] = value
			pos = (pos + 1) & 1023
		} else {
			if cursor+2 > len(input) {
				return nil, errors.New("truncated CSS1 LZSS reference")
			}
			pair0, pair1 := input[cursor], input[cursor+1]
			cursor += 2
			offset := int(pair0) | (int(pair1&192) << 2)
			count := int(pair1&63) + 2
			if len(out)+count > expected {
				return nil, errors.New("CSS1 LZSS output exceeds declared size")
			}
			// 与 Rust 一样边解边写环：重叠引用依赖环内刚写入的字节。
			for j := 0; j < count; j++ {
				value := ring[(offset+j)&1023]
				out = append(out, value)
				ring[pos] = value
				pos = (pos + 1) & 1023
			}
		}
	}
	if len(out) != expected {
		return nil, errors.New("CSS1 LZSS decoded length mismatch")
	}
	return out, nil
}

// ---------- State 接口 ----------

// SaveStateRead 对应 Rust vm::evaluate::State 的读取面；*vm.State 直接满足。
type SaveStateRead interface {
	Bit(index uint32) (bool, bool)
	Integer(index uint32) (int32, bool)
	FloatBits(index uint32) (uint32, bool)
	String(index uint32) ([]byte, bool)
}

// SaveStateWriter 对应 Rust vm::evaluate::State 的写入面；*vm.State 直接满足。
type SaveStateWriter interface {
	SetBit(index uint32, value bool) error
	SetInteger(index uint32, value int32) error
	SetFloatBits(index uint32, bits uint32) error
	SetString(index uint32, bytes []byte) error
	FillFloats(start uint32, count uint32, bits uint32) error
	FillStrings(start uint32, count uint32, bytes []byte) error
}

// SaveState 是读写两面的并集：应用系统存档时既要写也要能回滚旧值。
type SaveState interface {
	SaveStateRead
	SaveStateWriter
}

// ---------- saveJournal ----------

// saveJournal 记录应用存档过程中的旧值，出错时尽力回滚。
//
// 为什么不是 Rust 的 candidate = state.clone()：Go 的 vm.State 没有导出克隆接口，
// format 也不能 import vm。正常路径（存档布局与 State 上限匹配）不会出错；
// 一旦越界，已知旧值能完整恢复，未知旧值无法通过导出接口“删除”，只能保留新值。
type saveUndo struct {
	kind      uint8 // 0 bit, 1 integer, 2 float, 3 string
	index     uint32
	known     bool
	bit       bool
	integer   int32
	floatBits uint32
	str       []byte
}

type saveJournal struct {
	state   SaveState
	entries []saveUndo
}

func newSaveJournal(state SaveState) *saveJournal { return &saveJournal{state: state} }

func (j *saveJournal) setBit(index uint32, value bool) error {
	old, known := j.state.Bit(index)
	if err := j.state.SetBit(index, value); err != nil {
		return err
	}
	j.entries = append(j.entries, saveUndo{kind: 0, index: index, known: known, bit: old})
	return nil
}

func (j *saveJournal) setInteger(index uint32, value int32) error {
	old, known := j.state.Integer(index)
	if err := j.state.SetInteger(index, value); err != nil {
		return err
	}
	j.entries = append(j.entries, saveUndo{kind: 1, index: index, known: known, integer: old})
	return nil
}

func (j *saveJournal) setFloatBits(index uint32, value uint32) error {
	old, known := j.state.FloatBits(index)
	if err := j.state.SetFloatBits(index, value); err != nil {
		return err
	}
	j.entries = append(j.entries, saveUndo{kind: 2, index: index, known: known, floatBits: old})
	return nil
}

func (j *saveJournal) setString(index uint32, value []byte) error {
	old, known := j.state.String(index)
	if err := j.state.SetString(index, value); err != nil {
		return err
	}
	j.entries = append(j.entries, saveUndo{kind: 3, index: index, known: known, str: old})
	return nil
}

func (j *saveJournal) fillFloats(start, count, value uint32) error {
	olds := make([]saveUndo, 0, count)
	for k := uint32(0); k < count; k++ {
		old, known := j.state.FloatBits(start + k)
		olds = append(olds, saveUndo{kind: 2, index: start + k, known: known, floatBits: old})
	}
	if err := j.state.FillFloats(start, count, value); err != nil {
		return err
	}
	j.entries = append(j.entries, olds...)
	return nil
}

func (j *saveJournal) fillStrings(start, count uint32, value []byte) error {
	olds := make([]saveUndo, 0, count)
	for k := uint32(0); k < count; k++ {
		old, known := j.state.String(start + k)
		olds = append(olds, saveUndo{kind: 3, index: start + k, known: known, str: old})
	}
	if err := j.state.FillStrings(start, count, value); err != nil {
		return err
	}
	j.entries = append(j.entries, olds...)
	return nil
}

func (j *saveJournal) rollback() {
	for i := len(j.entries) - 1; i >= 0; i-- {
		e := j.entries[i]
		if !e.known {
			continue // 旧值未知：State 没有“删除变量”的导出接口，保留已写入值。
		}
		switch e.kind {
		case 0:
			_ = j.state.SetBit(e.index, e.bit)
		case 1:
			_ = j.state.SetInteger(e.index, e.integer)
		case 2:
			_ = j.state.SetFloatBits(e.index, e.floatBits)
		case 3:
			_ = j.state.SetString(e.index, e.str)
		}
	}
	j.entries = j.entries[:0]
}

// ---------- Css1Save ----------

// Css1Save 对应 Rust Css1Save（system_save.rs:117-126）。字段保持私有，
// 通过 Layout/Payload/Strings/Lists 访问（与 Rust 的访问器一致）。
type Css1Save struct {
	layout  Css1Layout
	payload []byte
	strings [][]byte
	// lists 对应头里的两组对象名列表（+12016/+12024），是不透明的字节名，不写文件系统。
	lists [2][][]byte
	// marker 对应头偏移 8..68 的不透明注释；从源文件保留，绝不按文本解释。
	marker [60]byte
}

func (s *Css1Save) Layout() Css1Layout { return s.layout }
func (s *Css1Save) Payload() []byte    { return s.payload }
func (s *Css1Save) Strings() [][]byte  { return s.strings }
func (s *Css1Save) Lists() [2][][]byte { return s.lists }

// DecodeCss1Save 对应 Rust Css1Save::decode（system_save.rs:141-195）。
func DecodeCss1Save(raw []byte) (*Css1Save, error) {
	layout, err := ParseCss1Layout(raw, uint64(len(raw)))
	if err != nil {
		return nil, err
	}
	end := PayloadOffset + layout.PackedSize
	packed := raw[PayloadOffset:end]
	var sum uint16
	for _, b := range packed {
		sum += uint16(b)
	}
	if sum != cssU16At(raw, end) {
		return nil, errors.New("CSS1 payload checksum mismatch")
	}
	// 头偏移：78=byte_add, 80=key_add, 82=rotation_word。
	shift := uint((cssU16At(raw, 82) >> ((cssU16At(raw, 78) >> 1) & 7)) & 3)
	shift += 2
	plain := make([]byte, len(packed))
	for i, b := range packed {
		v := bits.RotateLeft8(b, -int(shift)) // Rust b.rotate_right(shift)
		v -= raw[78]
		v ^= raw[80] + css1Key[i%len(css1Key)]
		v -= 64
		plain[i] = v
	}
	payload, err := cssDecompress(plain, layout.DecodedSize)
	if err != nil {
		return nil, err
	}
	cursor := stringOffset
	readString := func(bounded bool) ([]byte, error) {
		remaining := payload[cursor:]
		n := bytes.IndexByte(remaining, 0)
		if n < 0 {
			return nil, errors.New("unterminated CSS1 string")
		}
		if bounded && n >= 1024 {
			return nil, errors.New("CSS1 string exceeds destination capacity")
		}
		value := append([]byte(nil), remaining[:n]...)
		cursor += n + 1
		return value, nil
	}
	strs := make([][]byte, 64)
	for i := range strs {
		if strs[i], err = readString(true); err != nil {
			return nil, err
		}
	}
	var lists [2][][]byte
	for li, count := range layout.ListCounts {
		for k := 0; k < count; k++ {
			value, err := readString(false)
			if err != nil {
				return nil, err
			}
			lists[li] = append(lists[li], value)
		}
	}
	if cursor != len(payload) {
		return nil, errors.New("uninterpreted trailing CSS1 payload")
	}
	save := &Css1Save{layout: layout, payload: payload, strings: strs, lists: lists}
	copy(save.marker[:], raw[8:68])
	return save, nil
}

// Applied 对应 Rust Css1Save::applied（system_save.rs:198-240）：
// 游戏标识必须已知且一致；位区 2048 起 260096 位、整数 2048..4096、
// 浮点 1024..2048、字符串 64..128 依次覆盖。
func (s *Css1Save) Applied(state SaveState, expectedGameID *uint32) error {
	if s.layout.GameID != 0 && (expectedGameID == nil || *expectedGameID != s.layout.GameID) {
		return errors.New("CSS1 game identifier differs or is unknown")
	}
	j := newSaveJournal(state)
	for i, b := range s.payload[:32512] {
		for bit := 0; bit < 8; bit++ {
			if err := j.setBit(2048+uint32(i*8+bit), b&(1<<bit) != 0); err != nil {
				j.rollback()
				return err
			}
		}
	}
	for i := 0; i < 2048; i++ {
		value := int32(cssU32At(s.payload, 32512+4*i))
		if err := j.setInteger(2048+uint32(i), value); err != nil {
			j.rollback()
			return err
		}
	}
	for i := 0; i < 1024; i++ {
		value := cssU32At(s.payload, 40704+4*i)
		if err := j.fillFloats(1024+uint32(i), 1, value); err != nil {
			j.rollback()
			return err
		}
	}
	for i, str := range s.strings {
		if err := j.fillStrings(64+uint32(i), 1, str); err != nil {
			j.rollback()
			return err
		}
	}
	return nil
}

// ---------- 读取源 ----------

// SystemSaveSource 对应 Rust SystemSaveSource：ok=false 表示文件不存在（Rust None）。
type SystemSaveSource interface {
	Read() (raw []byte, ok bool, err error)
}

// FileSystemSave 对应 Rust FileSystemSave + SavePath：
// 普通文件路径，或“游戏模板”路径（root 下的相对名，CVNS 才用）。
type FileSystemSave struct {
	Path         string // SavePath::File 的路径
	templateRoot string // 非空表示 SavePath::GameTemplate
	templateName []byte
	css0         bool // CVNS save000.dat 是 CSS0：整文件读入
}

// NewFileSystemSave 对应 Rust FileSystemSave::with_fs。
func NewFileSystemSave(path string) *FileSystemSave {
	return &FileSystemSave{Path: path}
}

// NewFileSystemSaveCSS0 对应 Rust FileSystemSave::css0_with_fs。
func NewFileSystemSaveCSS0(path string) *FileSystemSave {
	return &FileSystemSave{Path: path, css0: true}
}

// NewFileSystemSaveForProfile 对应 Rust FileSystemSave::for_profile_with_fs。
func NewFileSystemSaveForProfile(family int, path string) *FileSystemSave {
	if family == SaveFamilyCVNS {
		return NewFileSystemSaveCSS0(path)
	}
	return NewFileSystemSave(path)
}

// SystemSaveFileName 对应 Rust EngineProfile::system_save_file_name。
func SystemSaveFileName(family int) string {
	if family == SaveFamilyCVNS {
		return "save000.dat"
	}
	return "system.dat"
}

// GameTemplateSave 对应 Rust FileSystemSave::game_template：
// CMVS 直接读 root/save/system.dat；CVNS 走 root 下的相对名（可被 set_template_directory 改目录）。
func GameTemplateSave(family int, root string) *FileSystemSave {
	filename := SystemSaveFileName(family)
	if family != SaveFamilyCVNS {
		return NewFileSystemSave(filepath.Join(root, "save", filename))
	}
	return &FileSystemSave{
		templateRoot: root,
		templateName: []byte("save/" + filename),
		css0:         true,
	}
}

// SetTemplateDirectory 对应 Rust FileSystemSave::set_template_directory：
// 目录为空或已以 / 或 \ 结尾时不补分隔符。
func (f *FileSystemSave) SetTemplateDirectory(directory []byte, filename string) {
	if f.templateRoot == "" {
		return
	}
	name := append([]byte(nil), directory...)
	if len(name) > 0 && !bytes.HasSuffix(name, []byte("/")) && !bytes.HasSuffix(name, []byte("\\")) {
		name = append(name, '/')
	}
	name = append(name, filename...)
	f.templateName = name
}

// resolveUnderRoot 是 Rust host::filesystem::resolve_under_with_fs 的最小实现：
// 只接受相对路径，拒绝 ".." 逃逸。不做大小写/编码探测（session 层有更完整的实现）。
func resolveUnderRoot(root string, name []byte) (string, bool) {
	rel := filepath.FromSlash(string(name))
	if rel == "" || filepath.IsAbs(rel) {
		return "", false
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.Join(root, clean), true
}

// Read 对应 Rust FileSystemSave::read。文件不存在返回 ok=false；
// CSS1 先验头与文件长度，再读完整文件；CSS0 整文件读并限制在 64 MiB 内。
func (f *FileSystemSave) Read() ([]byte, bool, error) {
	path := f.Path
	if f.templateRoot != "" {
		resolved, ok := resolveUnderRoot(f.templateRoot, f.templateName)
		if !ok {
			return nil, false, nil
		}
		path = resolved
	}
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	defer file.Close()
	if f.css0 {
		raw, err := io.ReadAll(io.LimitReader(file, systemSaveMaxPayload+1))
		if err != nil {
			return nil, false, err
		}
		if len(raw) > systemSaveMaxPayload {
			return nil, false, errors.New("CSS0 file exceeds research limit")
		}
		return raw, true, nil
	}
	header := make([]byte, PayloadOffset)
	if _, err := io.ReadFull(file, header); err != nil {
		return nil, false, err
	}
	info, err := file.Stat()
	if err != nil {
		return nil, false, err
	}
	if _, err := ParseCss1Layout(header, uint64(info.Size())); err != nil {
		return nil, false, err
	}
	rest, err := io.ReadAll(io.LimitReader(file, systemSaveMaxPayload+1-PayloadOffset))
	if err != nil {
		return nil, false, err
	}
	raw := append(header, rest...)
	if uint64(len(raw)) != uint64(info.Size()) {
		return nil, false, errors.New("CSS1 file changed length while reading")
	}
	return raw, true, nil
}

// ---------- SystemSaveHost ----------

// SystemSaveEvent 对应 Rust SystemSaveEvent。
type SystemSaveEvent int

const (
	SystemSaveMissing SystemSaveEvent = iota
	SystemSaveApplied
)

// SystemSaveHost 对应 Rust SystemSaveHost（system_save.rs:371-378）。
// Lists 中 nil 表示 Rust 的 None：零条目的列表不覆盖旧列表。
type SystemSaveHost struct {
	Loaded     *Css1Save
	CSS0Starts *PersistentStarts
	Lists      [2][][]byte
}

// NewSystemSaveHost 对应 Rust SystemSaveHost::for_profile：CVNS 预置默认 CSS0 起点。
func NewSystemSaveHost(family int) *SystemSaveHost {
	h := &SystemSaveHost{}
	if family == SaveFamilyCVNS {
		starts := DefaultPersistentStarts()
		h.CSS0Starts = &starts
	}
	return h
}

// SetCSS0 对应 Rust SystemSaveHost::set_css0。
func (h *SystemSaveHost) SetCSS0(starts PersistentStarts) { h.CSS0Starts = &starts }

// HandleCSS0Read 对应 Rust handle_css0_read（0x21c0）：解码并应用 CSS0，
// 成功后记住 starts 与非空列表。返回 Missing 时调用方仍须 complete(0x4000)；
// 与 Rust 的差别是不直接操作 Call。
func (h *SystemSaveHost) HandleCSS0Read(source SystemSaveSource, state SaveState, starts PersistentStarts) (SystemSaveEvent, error) {
	raw, ok, err := source.Read()
	if err != nil {
		return SystemSaveMissing, err
	}
	if !ok {
		return SystemSaveMissing, nil
	}
	save, err := DecodeCss0Save(raw, starts)
	if err != nil {
		return SystemSaveMissing, err
	}
	if err := save.Applied(state); err != nil {
		return SystemSaveMissing, err
	}
	h.CSS0Starts = &starts
	for i := range h.Lists {
		if newList := save.Lists()[i]; len(newList) > 0 {
			h.Lists[i] = newList
		}
	}
	return SystemSaveApplied, nil
}

// HandleRead 对应 Rust handle_read：解码并应用 CSS1。返回 Missing 时调用方仍须
// complete(0x4000)；complete 与 state 整体替换由 session 层按 Rust 顺序完成。
func (h *SystemSaveHost) HandleRead(source SystemSaveSource, state SaveState, gameID *uint32) (SystemSaveEvent, error) {
	raw, ok, err := source.Read()
	if err != nil {
		return SystemSaveMissing, err
	}
	if !ok {
		return SystemSaveMissing, nil
	}
	save, err := DecodeCss1Save(raw)
	if err != nil {
		return SystemSaveMissing, err
	}
	if err := save.Applied(state, gameID); err != nil {
		return SystemSaveMissing, err
	}
	for i := range h.Lists {
		if newList := save.Lists()[i]; len(newList) > 0 {
			h.Lists[i] = newList
		}
	}
	h.Loaded = save
	return SystemSaveApplied, nil
}
