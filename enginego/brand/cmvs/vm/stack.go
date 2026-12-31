package vm

import (
	"encoding/binary"
	"errors"
)

// StringRefKind：高 2 位标签，低 30 位偏移（对齐 Rust StringRef::decode）。
type StringRefKind int

const (
	StringRefText StringRefKind = iota
	StringRefScriptData
	StringRefStringBank
	StringRefFrame
)

// 别名：裸名与带前缀名指向同一值，session 两边写法都可用。
const (
	Text           = StringRefText
	ScriptData     = StringRefScriptData
	StringBank     = StringRefStringBank
	Frame          = StringRefFrame
	TextKind       = StringRefText
	ScriptDataKind = StringRefScriptData
	StringBankKind = StringRefStringBank
	FrameKind      = StringRefFrame
)

type StringRef struct {
	Kind   StringRefKind
	Offset uint32
}

func DecodeStringRef(raw uint32) StringRef {
	offset := raw & 0x3fff_ffff
	switch raw >> 30 {
	case 0:
		return StringRef{Kind: StringRefText, Offset: offset}
	case 1:
		return StringRef{Kind: StringRefScriptData, Offset: offset}
	case 2:
		return StringRef{Kind: StringRefStringBank, Offset: offset}
	default:
		return StringRef{Kind: StringRefFrame, Offset: offset}
	}
}

// SystemResult 语义（对齐 Rust vm.rs）：返回词的位含义。
// bit15 yields(0x8000) / bit14 advances_pc(0x4000) / bit13 increments_repeat(0x2000)，
// 低 8 位是 advances 时要弹的参数栈字节数。

func ResultYields(result uint16) bool { return result&0x8000 != 0 }

func ResultAdvancesPC(result uint16) bool { return result&0x4000 != 0 }

func ResultIncrementsRepeat(result uint16) bool { return result&0x2000 != 0 }

// 同名无 Result 前缀别名。
func ResultYieldsFn(result uint16) bool { return ResultYields(result) }

func CleanupBytes(result uint16) int {
	if ResultAdvancesPC(result) {
		return int(uint8(result))
	}
	return 0
}

// frame_offset：原版对 (int)raw 做有符号加减，故 bit31 置位的 raw 会到 base 另一侧。不要当无符号。
func frameOffset(base int, raw uint32, belowBase bool) (int, bool) {
	b := int64(base)
	r := int64(int32(raw))
	var off int64
	if belowBase {
		off = b - r
	} else {
		off = b + r
	}
	if off < 0 {
		return 0, false
	}
	return int(off), true
}

// StackByte：Known=false 表示该字节只被 Reserve 占位、从未写入（Rust Option<u8>=None）。
// 读未写字节必须报错，不能暴露零/旧缓冲内容。
type StackByte struct {
	V     byte
	Known bool
}

type StackWord [4]StackByte

// ParameterStack：字节寻址参数栈，上限 limit 字节（机器用 65536）。
type ParameterStack struct {
	bytes []StackByte
	limit int
}

func NewParameterStack(limit int) *ParameterStack {
	if limit < 0 {
		limit = 0
	}
	return &ParameterStack{limit: limit}
}

func (s *ParameterStack) LenBytes() int { return len(s.bytes) }

func (s *ParameterStack) Limit() int { return s.limit }

func (s *ParameterStack) PushU32(value uint32) error { return s.Reserve(value, 4) }

// Reserve：在当前栈顶写 value 的低 count 字节并前进 count。
// 坑(0x0440/0x0442)：count<4 时尾字节仍是未知（Known=false），原版留旧缓冲内容，本模型不暴露。
func (s *ParameterStack) Reserve(value uint32, count int) error {
	if count < 0 || s.limit-len(s.bytes) < count {
		return errors.New("parameter stack limit")
	}
	var le [4]byte
	binary.LittleEndian.PutUint32(le[:], value)
	for i := 0; i < count; i++ {
		var b StackByte
		if i < 4 {
			b = StackByte{V: le[i], Known: true}
		}
		s.bytes = append(s.bytes, b)
	}
	return nil
}

func (s *ParameterStack) wordAt(start int) (uint32, error) {
	var w [4]byte
	for i := 0; i < 4; i++ {
		b := s.bytes[start+i]
		if !b.Known {
			return 0, errors.New("read of stack bytes reserved but never written")
		}
		w[i] = b.V
	}
	return binary.LittleEndian.Uint32(w[:]), nil
}

// PeekU32：distance=4 读栈顶最近词，8 读前一个（与 Rust Call::argument 一致）。
func (s *ParameterStack) PeekU32(distance int) (uint32, error) {
	if distance < 4 {
		return 0, errors.New("invalid stack distance")
	}
	start := len(s.bytes) - distance
	if start < 0 {
		return 0, errors.New("parameter stack underflow")
	}
	return s.wordAt(start)
}

func (s *ParameterStack) live(offset int) error {
	if offset < 0 || offset+4 > len(s.bytes) {
		return errors.New("stack access outside live bytes")
	}
	return nil
}

func (s *ParameterStack) ReadU32At(offset int) (uint32, error) {
	if err := s.live(offset); err != nil {
		return 0, err
	}
	return s.wordAt(offset)
}

// WriteU32At：就地覆写活区词（含未知字节），返回旧词供事务回滚（Rust StackWord）。
func (s *ParameterStack) WriteU32At(offset int, value uint32) (StackWord, error) {
	var old StackWord
	if err := s.live(offset); err != nil {
		return old, err
	}
	copy(old[:], s.bytes[offset:offset+4])
	var le [4]byte
	binary.LittleEndian.PutUint32(le[:], value)
	for i := 0; i < 4; i++ {
		s.bytes[offset+i] = StackByte{V: le[i], Known: true}
	}
	return old, nil
}

// RestoreAt：WriteU32At 的回滚，未知字节恢复为未知。
func (s *ParameterStack) RestoreAt(offset int, old StackWord) {
	if offset < 0 || offset+4 > len(s.bytes) {
		return
	}
	copy(s.bytes[offset:offset+4], old[:])
}

func (s *ParameterStack) Discard(count int) error {
	if count < 0 || count > len(s.bytes) {
		return errors.New("parameter stack underflow")
	}
	s.bytes = s.bytes[:len(s.bytes)-count]
	return nil
}

func (s *ParameterStack) ApplyCleanup(result uint16) error {
	return s.Discard(CleanupBytes(result))
}

func (s *ParameterStack) Clone() *ParameterStack {
	nb := make([]StackByte, len(s.bytes))
	copy(nb, s.bytes)
	return &ParameterStack{bytes: nb, limit: s.limit}
}
