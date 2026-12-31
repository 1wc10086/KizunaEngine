// 本文件对应 Rust format/system_save/css0.rs（CVNS 系统存档 save000.dat）。
//
// 实现范围：
//   - PersistentStarts（默认值、Checked、from_start 的扫描逻辑）
//   - Css0Parameters::draw（两次 CRT 随机抽取）
//   - Css0Save 解码 / 状态应用 / 编码（decode / applied / encode_state）
//
// 注意事项：
//   - 与 CSS1 共用 1024 环形窗 LZSS：解压在 system_save.go 的 cssDecompress，
//     压缩在 system_save_write.go 的 saveLZSSEncodeCSS。
//   - from_start 依赖 vm 的字节码解码与命令映射；format 不能 import vm，
//     故把指令投影为 StartScanInstruction，由 session 层适配后调用。
//   - 位/整数/字符串的持久范围是变量库的尾部：bit 从 starts.bit>>3（字节）起，
//     应用时却从 starts.bit>>3<<3（字节对齐）起，整数从 starts.Integer 起，
//     字符串从 starts.String 起。
package format

import (
	"bytes"
	"encoding/binary"
	"errors"
)

const (
	// CSS0Header 对应 Rust CSS0_HEADER：CSS0 头长度。
	CSS0Header = 600
	// css0BitBytes 对应 Rust BIT_BYTES：位变量库的字节数（0x8000 = 262144 位）。
	css0BitBytes = 0x8000
	// css0Integers 对应 Rust INTEGERS。
	css0Integers = 4096
	// css0Strings 对应 Rust STRINGS。
	css0Strings = 256
)

// css0Key 对应 Rust css0.rs:8 的 KEY。
var css0Key = []byte("PURPLE YUKO KAWAI ARC CHECK")

// PersistentStarts 对应 Rust PersistentStarts（css0.rs:18-22）：
// CVNS CSS0 中持久位/整数/字符串变量范围的起始下标。
type PersistentStarts struct {
	Bit     uint32
	Integer uint32
	String  uint32
}

// DefaultPersistentStarts 对应 Rust PersistentStarts::default：
// 位 0x1000、整数 0x400、字符串 0x20，直到脚本命令改写。
func DefaultPersistentStarts() PersistentStarts {
	return PersistentStarts{Bit: 0x1000, Integer: 0x400, String: 0x20}
}

// Checked 对应 Rust PersistentStarts::checked（css0.rs:99-107）。
func (s PersistentStarts) Checked() (PersistentStarts, error) {
	if s.Bit>>3 > css0BitBytes || s.Integer > css0Integers || s.String > css0Strings {
		return PersistentStarts{}, errors.New("CSS0 persistent start beyond its variable bank")
	}
	return s, nil
}

// ---------- from_start 扫描 ----------

// StartScanTerm 是 Rust bytecode::Term 中 from_start 关心的投影：
// 只区分 Scalar 的 tag 与 raw（字面量 tag=0x100）。
type StartScanTerm struct {
	Tag uint16
	Raw uint32
}

// StartScanInstruction 是 Rust bytecode::Instruction 的投影。
// IsBoundary 对应 Jump/ConditionalJump/CompareJump/LongJump/ScriptReturn。
type StartScanInstruction struct {
	PC           int
	IsExpression bool
	ExprKind     uint16
	Terms        []StartScanTerm
	IsSimple     bool
	Opcode       uint16
	IsSystem     bool
	Command      uint16
	IsBoundary   bool
}

// PersistentStartsFromScan 对应 Rust PersistentStarts::from_start（css0.rs:36-97）：
// 只认 entry_pc 之后、遇到跳转/返回或 SYSTEM_SAVE_READ 之前的字面量
// `0x50b..=0x50d` 压栈（表达式 0x200 的单 Scalar 0x100，经 Simple 0x430 压栈）。
func PersistentStartsFromScan(instructions []StartScanInstruction, entryPC int, runtime func(uint16) uint16) (PersistentStarts, error) {
	if runtime == nil {
		runtime = func(command uint16) uint16 { return command }
	}
	starts := DefaultPersistentStarts()
	var value *uint32
	var pushed *uint32
	for _, ins := range instructions {
		if ins.PC < entryPC {
			continue
		}
		switch {
		case ins.IsExpression:
			if ins.ExprKind == 0x200 {
				value = nil
				if len(ins.Terms) == 1 && ins.Terms[0].Tag == 0x100 {
					raw := ins.Terms[0].Raw
					value = &raw
				}
			} else {
				value, pushed = nil, nil
			}
		case ins.IsSimple && ins.Opcode == 0x430:
			pushed = value
			value = nil
		case ins.IsSystem:
			switch runtime(ins.Command) {
			case 0x50b: // PERSISTENT_BIT_START
				if pushed == nil {
					return PersistentStarts{}, errors.New("dynamic CVNS persistent bit start")
				}
				starts.Bit = *pushed
				pushed = nil
			case 0x50c: // PERSISTENT_INT_START
				if pushed == nil {
					return PersistentStarts{}, errors.New("dynamic CVNS persistent integer start")
				}
				starts.Integer = *pushed
				pushed = nil
			case 0x50d: // PERSISTENT_STR_START
				if pushed == nil {
					return PersistentStarts{}, errors.New("dynamic CVNS persistent string start")
				}
				starts.String = *pushed
				pushed = nil
			case 0x5c0: // SYSTEM_SAVE_READ：读档前即停止扫描
				return starts.Checked()
			default:
				pushed = nil
			}
		case ins.IsBoundary:
			return starts.Checked()
		default:
			value, pushed = nil, nil
		}
	}
	return starts.Checked()
}

// ---------- Css0Parameters ----------

// Css0Parameters 对应 Rust Css0Parameters（css0.rs:116-120）：
// CSS0 的混淆参数，来自 CRT 随机数。
type Css0Parameters struct {
	KeyAdd  uint8
	ByteAdd uint8
}

// DrawCss0Parameters 对应 Rust Css0Parameters::draw：
// 对应 cvns-20090203 0x420460：[546]=rand() 低 8 位，[548]=(rand()&0x7f)+128。
func DrawCss0Parameters(random *CrtRandom) Css0Parameters {
	keyAdd := uint8(random.NextValue())
	byteAdd := uint8(random.NextValue()&127) + 128
	return Css0Parameters{KeyAdd: keyAdd, ByteAdd: byteAdd}
}

// ---------- Css0Save ----------

// Css0Save 对应 Rust Css0Save（css0.rs:132-141）。
type Css0Save struct {
	starts   PersistentStarts
	bits     []byte // starts.bit>>3 起到位库末尾的字节
	integers []int32
	strings  [][]byte
	lists    [2][][]byte
}

// Lists 对应 Rust Css0Save::lists。
func (s *Css0Save) Lists() [2][][]byte { return s.lists }

// Starts 返回解码时使用的持久范围起点（Rust 未公开访问器，供 session 接线用）。
func (s *Css0Save) Starts() PersistentStarts { return s.starts }

// DecodeCss0Save 对应 Rust Css0Save::decode（css0.rs:149-230）。
// 头字段偏移：4=头长, 540=压缩末尾, 544=编码模式(u16), 552/556=两组列表数,
// 560=压缩长度, 580=解压长度。
func DecodeCss0Save(raw []byte, starts PersistentStarts) (*Css0Save, error) {
	starts, err := starts.Checked()
	if err != nil {
		return nil, err
	}
	if len(raw) < CSS0Header+2 || len(raw) > systemSaveMaxPayload {
		return nil, errors.New("CSS0 file is truncated or exceeds research bounds")
	}
	if string(raw[:4]) != "CSS0" || cssU32At(raw, 4) != CSS0Header || cssU16At(raw, 544) != 1 {
		return nil, errors.New("unsupported CSS0 header or encoding mode")
	}
	end := uint64(cssU32At(raw, 540))
	packedLen := uint64(cssU32At(raw, 560))
	decoded := uint64(cssU32At(raw, 580))
	counts := [2]int{int(cssU32At(raw, 552)), int(cssU32At(raw, 556))}
	if end != uint64(CSS0Header)+packedLen || uint64(len(raw)) != end+2 || decoded > systemSaveMaxPayload {
		return nil, errors.New("CSS0 lengths disagree with the file")
	}
	if counts[0] > 4096 || counts[1] > 4096 {
		return nil, errors.New("CSS0 name list exceeds research bounds")
	}
	packed := raw[CSS0Header:end]
	var sum uint16
	for _, b := range packed {
		sum += uint16(b)
	}
	if sum != cssU16At(raw, int(end)) {
		return nil, errors.New("CSS0 payload checksum mismatch")
	}
	plain := make([]byte, len(packed))
	for i, b := range packed {
		// Rust: (raw[546] + KEY[i]) ^ (b - raw[548]) - 64，全部 u8 回绕。
		v := css0Key[i%len(css0Key)] + raw[546]
		v ^= b - raw[548]
		v -= 64
		plain[i] = v
	}
	payload, err := cssDecompress(plain, int(decoded))
	if err != nil {
		return nil, err
	}
	bitBytes := int(css0BitBytes - (starts.Bit >> 3))
	integerBytes := 4 * int(css0Integers-starts.Integer)
	fixed := bitBytes + integerBytes
	if len(payload) < fixed {
		return nil, errors.New("CSS0 payload shorter than its variable ranges")
	}
	bits := payload[:bitBytes]
	integers := make([]int32, integerBytes/4)
	for i := range integers {
		integers[i] = int32(binary.LittleEndian.Uint32(payload[bitBytes+4*i:]))
	}
	cursor := fixed
	readString := func(bounded bool) ([]byte, error) {
		remaining := payload[cursor:]
		n := bytes.IndexByte(remaining, 0)
		if n < 0 {
			return nil, errors.New("unterminated CSS0 string")
		}
		if bounded && n >= 1024 {
			return nil, errors.New("CSS0 string exceeds its 1024-byte slot")
		}
		value := append([]byte(nil), remaining[:n]...)
		cursor += n + 1
		return value, nil
	}
	strs := make([][]byte, 0, css0Strings-starts.String)
	for index := starts.String; index < css0Strings; index++ {
		value, err := readString(true)
		if err != nil {
			return nil, err
		}
		strs = append(strs, value)
	}
	var lists [2][][]byte
	for li, count := range counts {
		for k := 0; k < count; k++ {
			value, err := readString(false)
			if err != nil {
				return nil, err
			}
			lists[li] = append(lists[li], value)
		}
	}
	if cursor != len(payload) {
		return nil, errors.New("uninterpreted trailing CSS0 payload")
	}
	return &Css0Save{starts: starts, bits: bits, integers: integers, strings: strs, lists: lists}, nil
}

// Applied 对应 Rust Css0Save::applied（css0.rs:233-254）：
// 位从 starts.bit>>3<<3 起覆盖（含首个不完整字节），整数/字符串从各自起点起覆盖。
func (s *Css0Save) Applied(state SaveState) error {
	j := newSaveJournal(state)
	firstBit := s.starts.Bit >> 3 << 3
	for i, b := range s.bits {
		for bit := 0; bit < 8; bit++ {
			if err := j.setBit(firstBit+uint32(i*8+bit), b&(1<<bit) != 0); err != nil {
				j.rollback()
				return err
			}
		}
	}
	for i, value := range s.integers {
		if err := j.setInteger(s.starts.Integer+uint32(i), value); err != nil {
			j.rollback()
			return err
		}
	}
	for i, str := range s.strings {
		if err := j.setString(s.starts.String+uint32(i), str); err != nil {
			j.rollback()
			return err
		}
	}
	return nil
}

// EncodeCss0State 对应 Rust Css0Save::encode_state（css0.rs:258-335，
// 原写入器 cvns-20090203 0x420460）：把持久变量库尾部与两组名字列表编码成
// 完整的 save000.dat。
func EncodeCss0State(state SaveStateRead, starts PersistentStarts, title []byte, parameters Css0Parameters, lists [2][][]byte) ([]byte, error) {
	starts, err := starts.Checked()
	if err != nil {
		return nil, err
	}
	if bytes.IndexByte(title, 0) >= 0 || len(title) >= 256 {
		return nil, errors.New("CSS0 title contains NUL or exceeds capacity")
	}
	if len(lists[0]) > 4096 || len(lists[1]) > 4096 {
		return nil, errors.New("CSS0 output list exceeds research bounds")
	}
	payload := make([]byte, 0, 64*1024)
	firstBit := starts.Bit >> 3 << 3
	for base := firstBit; base < css0BitBytes*8; base += 8 {
		var b byte
		for bit := uint32(0); bit < 8; bit++ {
			set, ok := state.Bit(base + bit)
			if !ok {
				return nil, errors.New("unknown persistent CSS0 bit")
			}
			if set {
				b |= 1 << bit
			}
		}
		payload = append(payload, b)
	}
	for index := starts.Integer; index < css0Integers; index++ {
		value, ok := state.Integer(index)
		if !ok {
			return nil, errors.New("unknown persistent CSS0 integer")
		}
		var word [4]byte
		binary.LittleEndian.PutUint32(word[:], uint32(value))
		payload = append(payload, word[:]...)
	}
	for index := starts.String; index < css0Strings; index++ {
		value, ok := state.String(index)
		if !ok {
			return nil, errors.New("unknown persistent CSS0 string")
		}
		if err := addSaveString(&payload, value, true); err != nil {
			return nil, err
		}
	}
	for _, list := range lists {
		for _, name := range list {
			if err := addSaveString(&payload, name, false); err != nil {
				return nil, err
			}
		}
	}
	if len(payload) > systemSaveMaxPayload {
		return nil, errors.New("CSS0 payload exceeds research bounds")
	}
	packed := saveLZSSEncodeCSS(payload)
	end := CSS0Header + len(packed)
	if end+2 > systemSaveMaxPayload {
		return nil, errors.New("CSS0 file exceeds research bounds")
	}
	raw := make([]byte, CSS0Header)
	copy(raw[:4], "CSS0")
	copy(raw[16:], title)
	binary.LittleEndian.PutUint32(raw[4:], CSS0Header)
	binary.LittleEndian.PutUint32(raw[540:], uint32(end))
	binary.LittleEndian.PutUint32(raw[552:], uint32(len(lists[0])))
	binary.LittleEndian.PutUint32(raw[556:], uint32(len(lists[1])))
	binary.LittleEndian.PutUint32(raw[560:], uint32(len(packed)))
	binary.LittleEndian.PutUint32(raw[580:], uint32(len(payload)))
	binary.LittleEndian.PutUint16(raw[544:], 1)
	binary.LittleEndian.PutUint16(raw[546:], uint16(parameters.KeyAdd))
	binary.LittleEndian.PutUint16(raw[548:], uint16(parameters.ByteAdd))
	var sum uint16
	for i, b := range packed {
		coded := (b + 64) ^ (parameters.KeyAdd + css0Key[i%len(css0Key)])
		coded += parameters.ByteAdd
		sum += uint16(coded)
		raw = append(raw, coded)
	}
	var tail [2]byte
	binary.LittleEndian.PutUint16(tail[:], sum)
	raw = append(raw, tail[:]...)
	return raw, nil
}
