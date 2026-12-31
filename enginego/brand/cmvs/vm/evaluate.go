// 对应 Rust vm/evaluate.rs：带显式未知值与事务回滚的整数/浮点表达式求值。
//
// 边界：本文件只负责 State（变量 bank、system 槽、result/condition、journal）
// 与表达式栈机；指令推进/跳转在 machine.go，字节码结构在 bytecode.go，参数栈
// 在 stack.go。变量用 map 表示“未知即不存在”，与 Rust WordBank/BitBank 的
// known 位语义一致；未写入的变量读出错，而不是默认 0。
package vm

import (
	"encoding/binary"
	"errors"
	"maps"
	"math"
)

// 浮点变量上限 2048（flt_14012df00..0x14012ff00）。
const floatLimit uint32 = 2048

const FloatLimit = floatLimit

func evalErr(pc int, opcode uint16, reason string) *DecodeError {
	return &DecodeError{Pc: pc, Opcode: int(opcode), HasOpcode: true, Reason: reason}
}

// Truncate：cvttss2si 截断；NaN/越界（含恰好 2147483648.0）得 i32::MIN。
func Truncate(v float32) int32 {
	if math.IsNaN(float64(v)) || v < -2147483648.0 || v >= 2147483648.0 {
		return -2147483648
	}
	return int32(v)
}

func TruncateFloatToInt32(v float32) int32 { return Truncate(v) }

// BinaryValue：整数二元算子（对齐 evaluate::binary_value）。移位量按 Rust wrapping_* 掩 31。
func BinaryValue(pc int, opcode uint16, left int32, right int32) (int32, error) {
	switch opcode {
	case 0x160:
		return left * right, nil
	case 0x161:
		if right == 0 || (left == -2147483648 && right == -1) {
			return 0, evalErr(pc, opcode, "invalid signed division")
		}
		return left / right, nil
	case 0x162:
		if right == 0 || (left == -2147483648 && right == -1) {
			return 0, evalErr(pc, opcode, "invalid signed remainder")
		}
		return left % right, nil
	case 0x163:
		return left + right, nil
	case 0x164:
		return left - right, nil
	case 0x165:
		return left & right, nil
	case 0x166:
		return left | right, nil
	case 0x167:
		return left ^ right, nil
	case 0x168:
		return left << (uint32(right) & 31), nil
	case 0x169:
		return left >> (uint32(right) & 31), nil
	case 0x16a:
		return boolToI32(left > right), nil
	case 0x16b:
		return boolToI32(left >= right), nil
	case 0x16c:
		return boolToI32(left < right), nil
	case 0x16d:
		return boolToI32(left <= right), nil
	case 0x16e:
		return boolToI32(left != 0 && right != 0), nil
	case 0x16f:
		return boolToI32(left != 0 || right != 0), nil
	case 0x171:
		return boolToI32(left == right), nil
	case 0x172:
		return boolToI32(left != right), nil
	}
	return 0, evalErr(pc, opcode, "unsupported integer operator")
}

func boolToI32(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

func floatBinary(pc int, opcode uint16, left float32, right float32) (float32, error) {
	if (opcode >= 0x16a && opcode <= 0x16f || opcode == 0x171 || opcode == 0x172) &&
		(math.IsNaN(float64(left)) || math.IsNaN(float64(right))) {
		return 0, evalErr(pc, opcode, "NaN comparison semantics not verified")
	}
	flag := func(b bool) float32 { return float32(boolToI32(b)) }
	switch opcode {
	case 0x160:
		return left * right, nil
	case 0x161:
		return left / right, nil
	case 0x163:
		return left + right, nil
	case 0x164:
		return left - right, nil
	case 0x162, 0x165, 0x166, 0x167, 0x168, 0x169:
		v, err := BinaryValue(pc, opcode, Truncate(left), Truncate(right))
		if err != nil {
			return 0, err
		}
		return float32(v), nil
	case 0x16a:
		return flag(left > right), nil
	case 0x16b:
		return flag(left >= right), nil
	case 0x16c:
		return flag(left < right), nil
	case 0x16d:
		return flag(left <= right), nil
	case 0x16e:
		return flag(left != 0 && right != 0), nil
	case 0x16f:
		return flag(left != 0 || right != 0), nil
	case 0x171:
		return flag(left == right), nil
	case 0x172:
		return flag(left != right), nil
	}
	return 0, evalErr(pc, opcode, "unsupported float operator")
}

// ---------- Journal（事务回滚） ----------

type undoKind int

const (
	undoInt undoKind = iota
	undoBit
	undoString
	undoBuffer
	undoFloat
	undoSystemInt
	undoSystemFloat
	undoStack
	undoData
)

type undoEntry struct {
	kind   undoKind
	index  uint32 // 变量下标；系统槽的物理槽位
	offset int    // Stack/Data 字节偏移
	iVal   int32
	iKnown bool
	bVal   bool
	sVal   []byte // nil=原来未知；非 nil（含空）=原来已知
	uVal   uint32
	uKnown bool
	buf    []byte
	word   StackWord
	data   [4]byte
}

type tailSnapshot struct {
	int4096        int32
	int4096Known   bool
	result         uint32
	resultKnown    bool
	condition      bool
	conditionKnown bool
}

type journal struct {
	entries   []undoEntry
	savedTail *tailSnapshot
}

func (j *journal) saveTailOnce(s *State) {
	if j.savedTail != nil {
		return
	}
	v4096, k4096 := s.Integer(4096)
	j.savedTail = &tailSnapshot{
		int4096: v4096, int4096Known: k4096,
		result: s.Result, resultKnown: s.ResultKnown,
		condition: s.Condition, conditionKnown: s.ConditionKnown,
	}
}

func cloneKnownBytes(b []byte) []byte {
	if b == nil {
		return nil
	}
	out := make([]byte, len(b))
	copy(out, b)
	return out
}

// ---------- State ----------

// State keeps variables unknown until a script or the native loader initializes them.
// Result/Condition/字符串槽/系统整数槽(0..6)/系统浮点槽(7..10) 按 Rust evaluate::State 语义。
type State struct {
	integers map[uint32]int32
	bits     map[uint32]bool
	// Native profiles zero-fill the first 262,144 bits. Keep that range
	// implicit so startup, save-state cloning and reset only copy overrides.
	zeroBitPrefix uint32
	floats        map[uint32]uint32
	strings       map[uint32][]byte

	systemIntegers       [7]uint32
	systemIntegersKnown  [7]bool
	systemFloatBits      [4]uint32
	systemFloatBitsKnown [4]bool

	IntegerLimit    uint32
	BitLimit        uint32
	StringSlotCount uint32

	StringBuffer   []byte
	Result         uint32
	ResultKnown    bool
	Condition      bool
	ConditionKnown bool
}

func NewState() *State { return NewStateWithLimits(8192, 262144) }

func NewStateWithLimits(integerLimit uint32, bitLimit uint32) *State {
	return &State{
		integers:        make(map[uint32]int32),
		bits:            make(map[uint32]bool),
		floats:          make(map[uint32]uint32),
		strings:         make(map[uint32][]byte),
		IntegerLimit:    integerLimit,
		BitLimit:        bitLimit,
		StringSlotCount: 128, // CMVS 128；CVNS 256 由 SetStringSlots 设
	}
}

// Clone 隔离变量表供存档事务使用。字符串切片只通过复制读取，写入时整项替换。
func (s *State) Clone() *State {
	out := *s
	out.integers = maps.Clone(s.integers)
	out.bits = maps.Clone(s.bits)
	out.floats = maps.Clone(s.floats)
	out.strings = maps.Clone(s.strings)
	out.StringBuffer = append([]byte(nil), s.StringBuffer...)
	return &out
}

func (s *State) ensureMaps() {
	if s.integers == nil {
		s.integers = make(map[uint32]int32)
		s.bits = make(map[uint32]bool)
		s.floats = make(map[uint32]uint32)
		s.strings = make(map[uint32][]byte)
	}
}

func (s *State) integerLimit() uint32 {
	if s.IntegerLimit == 0 {
		return 8192
	}
	return s.IntegerLimit
}

func (s *State) bitLimit() uint32 {
	if s.BitLimit == 0 {
		return 262144
	}
	return s.BitLimit
}

func (s *State) StringSlots() uint32 {
	if s.StringSlotCount == 0 {
		return 128
	}
	return s.StringSlotCount
}

func (s *State) SetStringSlots(n uint32) { s.StringSlotCount = n }

func (s *State) Integer(index uint32) (int32, bool) {
	v, ok := s.integers[index]
	return v, ok
}

func (s *State) GetInteger(index uint32) (int32, bool) { return s.Integer(index) }

func (s *State) SetInteger(index uint32, value int32) error {
	if index >= s.integerLimit() {
		return errors.New("integer variable outside research limit")
	}
	s.ensureMaps()
	s.integers[index] = value
	return nil
}

func (s *State) Bit(index uint32) (bool, bool) {
	v, ok := s.bits[index]
	return v, ok || index < s.zeroBitPrefix
}

func (s *State) GetBit(index uint32) (bool, bool) { return s.Bit(index) }

func (s *State) SetBit(index uint32, value bool) error {
	if index >= s.bitLimit() {
		return errors.New("bit variable outside research limit")
	}
	s.ensureMaps()
	s.writeBit(index, value)
	return nil
}

func (s *State) writeBit(index uint32, value bool) {
	if !value && index < s.zeroBitPrefix {
		delete(s.bits, index)
		return
	}
	s.bits[index] = value
}

func (s *State) FloatBits(index uint32) (uint32, bool) {
	v, ok := s.floats[index]
	return v, ok
}

func (s *State) GetFloatBits(index uint32) (uint32, bool) { return s.FloatBits(index) }

func (s *State) SetFloatBits(index uint32, bits uint32) error {
	if index >= floatLimit {
		return errors.New("float variable outside research limit")
	}
	s.ensureMaps()
	s.floats[index] = bits
	return nil
}

func (s *State) String(index uint32) ([]byte, bool) {
	v, ok := s.strings[index]
	if !ok {
		return nil, false
	}
	out := make([]byte, len(v))
	copy(out, v)
	return out, true
}

func (s *State) GetString(index uint32) ([]byte, bool) { return s.String(index) }

func (s *State) SetString(index uint32, bytes []byte) error {
	return s.FillStrings(index, 1, bytes)
}

func (s *State) GetSystemInteger(index uint32) (uint32, bool) {
	if index >= 7 {
		return 0, false
	}
	return s.systemIntegers[index], s.systemIntegersKnown[index]
}

func (s *State) SystemInteger(index uint32) (uint32, bool) { return s.GetSystemInteger(index) }

func (s *State) SetSystemInteger(index uint32, value uint32) error {
	if index >= 7 {
		return errors.New("integer system result slot must be 0..6")
	}
	s.systemIntegers[index] = value
	s.systemIntegersKnown[index] = true
	return nil
}

func (s *State) ForgetSystemInteger(index uint32) error {
	if index >= 7 {
		return errors.New("integer system result slot must be 0..6")
	}
	s.systemIntegersKnown[index] = false
	return nil
}

func (s *State) GetSystemFloatBits(index uint32) (uint32, bool) {
	if index < 7 || index > 10 {
		return 0, false
	}
	p := index - 7
	return s.systemFloatBits[p], s.systemFloatBitsKnown[p]
}

func (s *State) SystemFloatBits(index uint32) (uint32, bool) { return s.GetSystemFloatBits(index) }

func (s *State) SetSystemFloatBits(index uint32, bits uint32) error {
	if index < 7 || index > 10 {
		return errors.New("float system result slot must be 7..10")
	}
	p := index - 7
	s.systemFloatBits[p] = bits
	s.systemFloatBitsKnown[p] = true
	return nil
}

func rangeCheck(start uint32, count uint32, limit uint32) error {
	// Rust 用 checked_add 区分两种失败：u32 溢出报 "variable range overflow"，
	// 未溢出但越过 bank 上限才报 "variable range outside research limit"。
	end := uint64(start) + uint64(count)
	if end > 0xffff_ffff {
		return errors.New("variable range overflow")
	}
	if end > uint64(limit) {
		return errors.New("variable range outside research limit")
	}
	return nil
}

func (s *State) FillIntegers(start uint32, count uint32, value int32) error {
	if err := rangeCheck(start, count, s.integerLimit()); err != nil {
		return err
	}
	s.ensureMaps()
	for i := uint32(0); i < count; i++ {
		s.integers[start+i] = value
	}
	return nil
}

func (s *State) FillBits(start uint32, count uint32, value bool) error {
	if err := rangeCheck(start, count, s.bitLimit()); err != nil {
		return err
	}
	s.ensureMaps()
	end := start + count
	if !value && start <= s.zeroBitPrefix {
		s.zeroBitPrefix = max(s.zeroBitPrefix, end)
		for index := range s.bits {
			if index >= start && index < end {
				delete(s.bits, index)
			}
		}
		return nil
	}
	for index := start; index < end; index++ {
		s.writeBit(index, value)
	}
	return nil
}

func (s *State) FillFloats(start uint32, count uint32, bits uint32) error {
	if err := rangeCheck(start, count, floatLimit); err != nil {
		return err
	}
	s.ensureMaps()
	for i := uint32(0); i < count; i++ {
		s.floats[start+i] = bits
	}
	return nil
}

func (s *State) FillStrings(start uint32, count uint32, bytes []byte) error {
	if len(bytes) >= 1024 {
		return errors.New("invalid bounded string slot value")
	}
	for _, b := range bytes {
		if b == 0 {
			return errors.New("invalid bounded string slot value")
		}
	}
	if err := rangeCheck(start, count, s.StringSlots()); err != nil {
		return err
	}
	s.ensureMaps()
	for i := uint32(0); i < count; i++ {
		cp := make([]byte, len(bytes))
		copy(cp, bytes)
		s.strings[start+i] = cp
	}
	return nil
}

func (s *State) KnownIntegerCount() int { return len(s.integers) }
func (s *State) KnownBitCount() int {
	count := int(s.zeroBitPrefix)
	for index := range s.bits {
		if index >= s.zeroBitPrefix {
			count++
		}
	}
	return count
}
func (s *State) KnownFloatCount() int { return len(s.floats) }

func (s *State) Integers() map[uint32]int32 {
	out := make(map[uint32]int32, len(s.integers))
	for k, v := range s.integers {
		out[k] = v
	}
	return out
}

func (s *State) Bits() map[uint32]bool {
	out := make(map[uint32]bool, s.KnownBitCount())
	for index := uint32(0); index < s.zeroBitPrefix; index++ {
		out[index] = false
	}
	for k, v := range s.bits {
		out[k] = v
	}
	return out
}

func (s *State) Floats() map[uint32]uint32 {
	out := make(map[uint32]uint32, len(s.floats))
	for k, v := range s.floats {
		out[k] = v
	}
	return out
}

// --- journaled 写（表达式事务内用） ---

func (s *State) setIntegerJournaled(index uint32, value int32, j *journal) error {
	if index >= s.integerLimit() {
		return errors.New("integer variable outside research limit")
	}
	s.ensureMaps()
	if index == 4096 { // 尾字段域：只快照不入 entries，避免双域回滚
		j.saveTailOnce(s)
		s.integers[4096] = value
		return nil
	}
	old, known := s.integers[index]
	j.entries = append(j.entries, undoEntry{kind: undoInt, index: index, iVal: old, iKnown: known})
	s.integers[index] = value
	return nil
}

func (s *State) setBitJournaled(index uint32, value bool, j *journal) error {
	if index >= s.bitLimit() {
		return errors.New("bit variable outside research limit")
	}
	s.ensureMaps()
	old, known := s.bits[index]
	j.entries = append(j.entries, undoEntry{kind: undoBit, index: index, bVal: old, iKnown: known})
	s.writeBit(index, value)
	return nil
}

func (s *State) setFloatJournaled(index uint32, bits uint32, j *journal) error {
	if index >= floatLimit {
		return errors.New("float variable outside research limit")
	}
	s.ensureMaps()
	old, known := s.floats[index]
	j.entries = append(j.entries, undoEntry{kind: undoFloat, index: index, uVal: old, uKnown: known})
	s.floats[index] = bits
	return nil
}

func (s *State) setStringJournaled(index uint32, bytes []byte, j *journal) error {
	if err := rangeCheck(index, 1, s.StringSlots()); err != nil {
		return err
	}
	if len(bytes) >= 1024 {
		return errors.New("invalid bounded string slot value")
	}
	for _, b := range bytes {
		if b == 0 {
			return errors.New("invalid bounded string slot value")
		}
	}
	s.ensureMaps()
	old, known := s.strings[index]
	var oldCopy []byte
	if known {
		oldCopy = cloneKnownBytes(old)
		if oldCopy == nil {
			oldCopy = []byte{}
		}
	}
	j.entries = append(j.entries, undoEntry{kind: undoString, index: index, sVal: oldCopy})
	cp := make([]byte, len(bytes))
	copy(cp, bytes)
	s.strings[index] = cp
	return nil
}

func (s *State) setResultJournaled(value uint32, j *journal) {
	j.saveTailOnce(s)
	s.Result = value
	s.ResultKnown = true
}

func (s *State) setStringBufferJournaled(buf []byte, j *journal) {
	j.entries = append(j.entries, undoEntry{kind: undoBuffer, buf: s.StringBuffer})
	s.StringBuffer = buf
}

func (s *State) rollback(j *journal, stack *ParameterStack, data []byte) {
	s.ensureMaps()
	for i := len(j.entries) - 1; i >= 0; i-- {
		e := j.entries[i]
		switch e.kind {
		case undoInt:
			if e.iKnown {
				s.integers[e.index] = e.iVal
			} else {
				delete(s.integers, e.index)
			}
		case undoBit:
			if e.iKnown {
				s.bits[e.index] = e.bVal
			} else {
				delete(s.bits, e.index)
			}
		case undoString:
			if e.sVal == nil {
				delete(s.strings, e.index)
			} else {
				s.strings[e.index] = e.sVal
			}
		case undoBuffer:
			s.StringBuffer = e.buf
		case undoFloat:
			if e.uKnown {
				s.floats[e.index] = e.uVal
			} else {
				delete(s.floats, e.index)
			}
		case undoSystemInt:
			s.systemIntegers[e.index] = e.uVal
			s.systemIntegersKnown[e.index] = e.uKnown
		case undoSystemFloat:
			s.systemFloatBits[e.index] = e.uVal
			s.systemFloatBitsKnown[e.index] = e.uKnown
		case undoStack:
			if stack != nil {
				stack.RestoreAt(e.offset, e.word)
			}
		case undoData:
			if data != nil && e.offset >= 0 && e.offset+4 <= len(data) {
				copy(data[e.offset:e.offset+4], e.data[:])
			}
		}
	}
	j.entries = j.entries[:0]
	if tail := j.savedTail; tail != nil {
		j.savedTail = nil
		if 4096 < s.integerLimit() {
			if tail.int4096Known {
				s.integers[4096] = tail.int4096
			} else {
				delete(s.integers, 4096)
			}
		}
		s.Result = tail.result
		s.ResultKnown = tail.resultKnown
		s.Condition = tail.condition
		s.ConditionKnown = tail.conditionKnown
	}
}

// ---------- Env ----------

type evalEnv struct {
	labels    []uint32
	stack     *ParameterStack
	hasFrame  bool
	frameBase int
	data      []byte
}

func (env *evalEnv) dataOffset(raw uint32, pc int, tag uint16) (int, error) {
	if env.data == nil {
		return 0, evalErr(pc, tag, "script data operand needs a machine image")
	}
	off := int64(int32(raw))
	if off < 0 {
		return 0, evalErr(pc, tag, "negative script data offset")
	}
	if off+4 > int64(len(env.data)) {
		return 0, evalErr(pc, tag, "script data word outside data segment")
	}
	return int(off), nil
}

func (env *evalEnv) loadData(offset int) int32 {
	return int32(binary.LittleEndian.Uint32(env.data[offset:]))
}

func (env *evalEnv) storeData(offset int, value int32, j *journal) {
	var old [4]byte
	copy(old[:], env.data[offset:])
	j.entries = append(j.entries, undoEntry{kind: undoData, offset: offset, data: old})
	binary.LittleEndian.PutUint32(env.data[offset:], uint32(value))
}

// 0x103/0x129 是 base-raw（参数侧），其余 frame 标签是 base+raw（局部侧）。
func (env *evalEnv) offset(tag uint16, raw uint32, pc int) (int, error) {
	if !env.hasFrame || env.stack == nil {
		return 0, evalErr(pc, tag, "frame operand needs the machine stack")
	}
	off, ok := frameOffset(env.frameBase, raw, tag == 0x103 || tag == 0x129)
	if !ok {
		return 0, evalErr(pc, tag, "frame operand outside the stack")
	}
	return off, nil
}

func (env *evalEnv) load(offset int, pc int, op uint16) (uint32, error) {
	v, err := env.stack.ReadU32At(offset)
	if err != nil {
		return 0, evalErr(pc, op, err.Error())
	}
	return v, nil
}

func (env *evalEnv) store(offset int, value uint32, j *journal, pc int, op uint16) error {
	old, err := env.stack.WriteU32At(offset, value)
	if err != nil {
		return evalErr(pc, op, err.Error())
	}
	j.entries = append(j.entries, undoEntry{kind: undoStack, offset: offset, word: old})
	return nil
}

// ---------- 整数求值 ----------

type cellKind int

const (
	cellValue cellKind = iota
	cellLiteral
	cellInteger
	cellBit
	cellFrame
	cellData
)

type cell struct {
	kind  cellKind
	val   int32
	index uint32
	off   int
}

func (s *State) readCell(c cell, env *evalEnv, pc int, op uint16) (int32, error) {
	switch c.kind {
	case cellValue, cellLiteral:
		return c.val, nil
	case cellFrame:
		u, err := env.load(c.off, pc, op)
		if err != nil {
			return 0, err
		}
		return int32(u), nil
	case cellData:
		return env.loadData(c.off), nil
	case cellInteger:
		v, ok := s.Integer(c.index)
		if !ok {
			return 0, evalErr(pc, op, "read of unknown integer variable")
		}
		return v, nil
	case cellBit:
		v, ok := s.Bit(c.index)
		if !ok {
			return 0, evalErr(pc, op, "read of unknown bit variable")
		}
		return boolToI32(v), nil
	}
	return 0, evalErr(pc, op, "operand storage/type is not implemented")
}

func (s *State) writeCell(c cell, value int32, env *evalEnv, pc int, op uint16, j *journal) error {
	var err error
	switch c.kind {
	case cellData:
		env.storeData(c.off, value, j)
		return nil
	case cellFrame:
		return env.store(c.off, uint32(value), j, pc, op)
	case cellInteger:
		err = s.setIntegerJournaled(c.index, value, j)
	case cellBit:
		err = s.setBitJournaled(c.index, value != 0, j)
	case cellLiteral: // 原生整数写无字面量分支：丢弃写，但表达式仍返回赋值值
		return nil
	case cellValue:
		err = errors.New("assignment requires a writable variable")
	}
	if err != nil {
		return evalErr(pc, op, err.Error())
	}
	return nil
}

func (s *State) finishIntegerEval(expr *Expression, value int32, j *journal) (int32, error) {
	// 原版整数求值器把结果写全局 int[4096]，并更新 result/condition。
	if 4096 >= s.integerLimit() {
		return 0, evalErr(expr.Pc, expr.Kind, "integer variable outside research limit")
	}
	j.saveTailOnce(s)
	s.ensureMaps()
	s.integers[4096] = value
	s.Result = uint32(value)
	s.ResultKnown = true
	s.Condition = value != 0
	s.ConditionKnown = true
	return value, nil
}

// EvaluateInteger：无 labels/frame/data 的独立求值（失败回滚）。
func (s *State) EvaluateInteger(expr *Expression) (int32, error) {
	return s.EvaluateIntegerWithLabels(expr, nil)
}

func (s *State) EvaluateIntegerWithLabels(expr *Expression, labels []uint32) (int32, error) {
	j := &journal{}
	env := &evalEnv{labels: labels}
	v, err := s.evaluateIntDepth(expr, 0, env, j)
	if err != nil {
		s.rollback(j, nil, nil)
		return 0, err
	}
	return v, nil
}

func (s *State) evaluateIntDepth(expr *Expression, depth int, env *evalEnv, j *journal) (int32, error) {
	if depth >= 64 {
		return 0, evalErr(expr.Pc, expr.Kind, "expression evaluation depth limit")
	}
	if expr.Kind != 0x200 {
		return 0, evalErr(expr.Pc, expr.Kind, "not an integer expression")
	}
	if len(expr.Terms) == 0 {
		return s.finishIntegerEval(expr, 0, j)
	}
	// 单条目快路径（对齐 Rust evaluate 顶部的 match expr.terms.as_slice()）：
	// 直接读到值就收尾，不经过操作数栈。
	if len(expr.Terms) == 1 {
		term := &expr.Terms[0]
		switch term.Kind {
		case TermScalar:
			switch term.Tag {
			case 0x100:
				return s.finishIntegerEval(expr, int32(term.Raw), j)
			case 0x103, 0x108, 0x10a:
				off, err := env.offset(term.Tag, term.Raw, term.Pc)
				if err != nil {
					return 0, err
				}
				value, err := s.readCell(cell{kind: cellFrame, off: off}, env, expr.Pc, expr.Kind)
				if err != nil {
					return 0, err
				}
				return s.finishIntegerEval(expr, value, j)
			case 0x104, 0x106:
				off, err := env.dataOffset(term.Raw, term.Pc, term.Tag)
				if err != nil {
					return 0, err
				}
				value, err := s.readCell(cell{kind: cellData, off: off}, env, expr.Pc, expr.Kind)
				if err != nil {
					return 0, err
				}
				return s.finishIntegerEval(expr, value, j)
			}
		case TermNested:
			// [Nested 0x101/0x102] 且子式是单字面量：先 finish 子式，再按变量读。
			if (term.Tag == 0x101 || term.Tag == 0x102) && depth+1 < 64 &&
				term.Expr.Kind == 0x200 && len(term.Expr.Terms) == 1 &&
				term.Expr.Terms[0].Kind == TermScalar && term.Expr.Terms[0].Tag == 0x100 {
				idx := int32(term.Expr.Terms[0].Raw)
				if _, err := s.finishIntegerEval(term.Expr, idx, j); err != nil {
					return 0, err
				}
				var c cell
				switch {
				case term.Tag == 0x101 && idx >= 0 && uint32(idx) < s.integerLimit():
					c = cell{kind: cellInteger, index: uint32(idx)}
				case term.Tag == 0x102 && idx >= 0 && uint32(idx) < s.bitLimit():
					c = cell{kind: cellBit, index: uint32(idx)}
				default:
					return 0, evalErr(term.Pc, term.Tag, "variable index outside research limit")
				}
				value, err := s.readCell(c, env, expr.Pc, expr.Kind)
				if err != nil {
					return 0, err
				}
				return s.finishIntegerEval(expr, value, j)
			}
		}
	}
	var local [16]cell
	stack := local[:0]
	push := func(c cell) { stack = append(stack, c) }
	for ti := range expr.Terms {
		term := &expr.Terms[ti]
		switch term.Kind {
		case TermScalar:
			switch term.Tag {
			case 0x100:
				push(cell{kind: cellLiteral, val: int32(term.Raw)})
			case 0x10e:
				if int(term.Raw) >= len(env.labels) {
					return 0, evalErr(term.Pc, 0x10e, "label operand index out of bounds")
				}
				push(cell{kind: cellValue, val: int32(env.labels[term.Raw])})
			case 0x10f:
				v, err := s.systemIntCell(term)
				if err != nil {
					return 0, err
				}
				push(cell{kind: cellValue, val: v})
			case 0x103, 0x108, 0x10a:
				off, err := env.offset(term.Tag, term.Raw, term.Pc)
				if err != nil {
					return 0, err
				}
				push(cell{kind: cellFrame, off: off})
			case 0x104, 0x106:
				off, err := env.dataOffset(term.Raw, term.Pc, term.Tag)
				if err != nil {
					return 0, err
				}
				push(cell{kind: cellData, off: off})
			default:
				return 0, evalErr(term.Pc, term.Tag, "operand storage/type is not implemented")
			}
		case TermIndexed:
			c, err := s.indexedCell(term, depth, env, j)
			if err != nil {
				return 0, err
			}
			push(c)
		case TermNested:
			if term.Tag != 0x200 && term.Tag != 0x101 && term.Tag != 0x102 {
				return 0, evalErr(term.Pc, term.Tag, "operand storage/type is not implemented")
			}
			var value int32
			// 单字面量子表达式走快路径：仍先 finish 更新尾字段，再造变量 cell（与 Rust 一致）。
			if depth+1 < 64 && term.Expr.Kind == 0x200 && len(term.Expr.Terms) == 1 &&
				term.Expr.Terms[0].Kind == TermScalar && term.Expr.Terms[0].Tag == 0x100 {
				v, err := s.finishIntegerEval(term.Expr, int32(term.Expr.Terms[0].Raw), j)
				if err != nil {
					return 0, err
				}
				value = v
			} else {
				v, err := s.evaluateIntDepth(term.Expr, depth+1, env, j)
				if err != nil {
					return 0, err
				}
				value = v
			}
			switch term.Tag {
			case 0x200:
				push(cell{kind: cellValue, val: value})
			case 0x101:
				if value < 0 || uint32(value) >= s.integerLimit() {
					return 0, evalErr(term.Pc, term.Tag, "variable index outside research limit")
				}
				push(cell{kind: cellInteger, index: uint32(value)})
			case 0x102:
				if value < 0 || uint32(value) >= s.bitLimit() {
					return 0, evalErr(term.Pc, term.Tag, "variable index outside research limit")
				}
				push(cell{kind: cellBit, index: uint32(value)})
			}
		case TermOperator:
			op := term.Opcode
			if op == 0x173 || op == 0x174 {
				if len(stack) == 0 {
					return 0, evalErr(term.Pc, op, "expression stack underflow")
				}
				c := stack[len(stack)-1]
				old, err := s.readCell(c, env, term.Pc, op)
				if err != nil {
					return 0, err
				}
				var value int32
				if op == 0x173 {
					value = old + 1
				} else {
					value = old - 1
				}
				if err := s.writeCell(c, value, env, term.Pc, op, j); err != nil {
					return 0, err
				}
				stack[len(stack)-1] = cell{kind: cellValue, val: value}
				continue
			}
			if len(stack) < 2 {
				return 0, evalErr(term.Pc, op, "expression stack underflow")
			}
			rightCell := stack[len(stack)-1]
			leftCell := stack[len(stack)-2]
			var value int32
			if op == 0x170 {
				right, err := s.readCell(rightCell, env, term.Pc, op)
				if err != nil {
					return 0, err
				}
				if err := s.writeCell(leftCell, right, env, term.Pc, op, j); err != nil {
					return 0, err
				}
				value = right
			} else {
				// 描述符惰性读：先左后右（顺序影响自引用表达式的读值）。
				left, err := s.readCell(leftCell, env, term.Pc, op)
				if err != nil {
					return 0, err
				}
				right, err := s.readCell(rightCell, env, term.Pc, op)
				if err != nil {
					return 0, err
				}
				binary := compoundToBinary(op)
				v, err := BinaryValue(term.Pc, binary, left, right)
				if err != nil {
					return 0, err
				}
				value = v
				if op >= 0x175 && op <= 0x17e {
					if err := s.writeCell(leftCell, value, env, term.Pc, op, j); err != nil {
						return 0, err
					}
				}
			}
			stack = stack[:len(stack)-1]
			stack[len(stack)-1] = cell{kind: cellValue, val: value}
		}
	}
	if len(stack) != 1 {
		return 0, evalErr(expr.Pc, expr.Kind, "expression does not produce exactly one value")
	}
	value, err := s.readCell(stack[0], env, expr.Pc, expr.Kind)
	if err != nil {
		return 0, err
	}
	return s.finishIntegerEval(expr, value, j)
}

func compoundToBinary(op uint16) uint16 {
	switch op {
	case 0x175:
		return 0x163
	case 0x176:
		return 0x164
	case 0x177:
		return 0x160
	case 0x178:
		return 0x161
	case 0x179:
		return 0x165
	case 0x17a:
		return 0x166
	case 0x17b:
		return 0x162
	case 0x17c:
		return 0x167
	case 0x17d:
		return 0x168
	case 0x17e:
		return 0x169
	}
	return op
}

func (s *State) systemIntCell(term *Term) (int32, error) {
	switch {
	case term.Raw <= 6:
		v, ok := s.GetSystemInteger(term.Raw)
		if !ok {
			return 0, evalErr(term.Pc, 0x10f, "unknown integer system result")
		}
		return int32(v), nil
	case term.Raw >= 7 && term.Raw <= 10:
		return 0, evalErr(term.Pc, 0x10f, "floating system result conversion not implemented")
	default:
		return 0, nil // 原版 0..10 之外读出系统槽返回 0
	}
}

func (s *State) indexedCell(term *Term, depth int, env *evalEnv, j *journal) (cell, error) {
	switch term.Tag {
	case 0x105, 0x107, 0x109, 0x10b, 0x110, 0x111, 0x112, 0x113:
	default:
		return cell{}, evalErr(term.Pc, term.Tag, "operand storage/type is not implemented")
	}
	twoD := term.Tag == 0x111 || term.Tag == 0x113
	var raw uint32
	if twoD {
		if len(term.Indices) != 2 {
			return cell{}, evalErr(term.Pc, term.Tag, "2D array operand needs two indices")
		}
		idx0, err := s.evaluateIntDepth(term.Indices[0], depth+1, env, j)
		if err != nil {
			return cell{}, err
		}
		idx1, err := s.evaluateIntDepth(term.Indices[1], depth+1, env, j)
		if err != nil {
			return cell{}, err
		}
		raw = term.Base + uint32(idx0)*uint32(term.Stride) + uint32(idx1)*4
	} else {
		if len(term.Indices) != 1 {
			return cell{}, evalErr(term.Pc, term.Tag, "array operand needs one index")
		}
		idx, err := s.evaluateIntDepth(term.Indices[0], depth+1, env, j)
		if err != nil {
			return cell{}, err
		}
		raw = term.Base + uint32(idx)*uint32(term.Stride)
	}
	// 解析为等价标量标签并走同一 frame_offset/data_offset 规则。
	var isFrame bool
	var resolved uint16
	switch term.Tag {
	case 0x105:
		resolved = 0x104
	case 0x110:
		resolved = 0x106
	case 0x107, 0x111:
		resolved = 0x107
	case 0x109:
		isFrame, resolved = true, 0x108
	case 0x112:
		isFrame, resolved = true, 0x10a
	default: // 0x10b / 0x113
		isFrame, resolved = true, 0x10b
	}
	if isFrame {
		off, err := env.offset(resolved, raw, term.Pc)
		if err != nil {
			return cell{}, err
		}
		return cell{kind: cellFrame, off: off}, nil
	}
	off, err := env.dataOffset(raw, term.Pc, resolved)
	if err != nil {
		return cell{}, err
	}
	return cell{kind: cellData, off: off}, nil
}

// ---------- 浮点求值 ----------

type floatCellKind int

const (
	fcellValue floatCellKind = iota
	fcellInteger
	fcellBit
	fcellFloat
	fcellSystem
	fcellFrameInt
	fcellFrameFloat
)

type floatCell struct {
	kind  floatCellKind
	val   float32
	index uint32
	off   int
}

func (s *State) readFloatCell(c floatCell, env *evalEnv, pc int, op uint16) (float32, error) {
	switch c.kind {
	case fcellValue:
		return c.val, nil
	case fcellInteger:
		v, ok := s.Integer(c.index)
		if !ok {
			return 0, evalErr(pc, op, "read of unknown integer variable")
		}
		return float32(v), nil
	case fcellBit:
		v, ok := s.Bit(c.index)
		if !ok {
			return 0, evalErr(pc, op, "read of unknown bit variable")
		}
		return float32(boolToI32(v)), nil
	case fcellFloat:
		bits, ok := s.FloatBits(c.index)
		if !ok {
			return 0, evalErr(pc, op, "read of unknown float variable")
		}
		return math.Float32frombits(bits), nil
	case fcellFrameInt:
		u, err := env.load(c.off, pc, op)
		if err != nil {
			return 0, err
		}
		return float32(int32(u)), nil
	case fcellFrameFloat:
		u, err := env.load(c.off, pc, op)
		if err != nil {
			return 0, err
		}
		return math.Float32frombits(u), nil
	case fcellSystem:
		switch {
		case c.index <= 6:
			v, ok := s.GetSystemInteger(c.index)
			if !ok {
				return 0, evalErr(pc, op, "unknown integer system result")
			}
			return float32(int32(v)), nil
		case c.index >= 7 && c.index <= 10:
			bits, ok := s.GetSystemFloatBits(c.index)
			if !ok {
				return 0, evalErr(pc, op, "unknown float system result")
			}
			return math.Float32frombits(bits), nil
		default:
			return 0, nil
		}
	}
	return 0, evalErr(pc, op, "float operand storage/type is not implemented")
}

func (s *State) writeFloatCell(c floatCell, value float32, env *evalEnv, pc int, op uint16, j *journal) error {
	var err error
	switch c.kind {
	case fcellInteger:
		err = s.setIntegerJournaled(c.index, Truncate(value), j)
	case fcellBit:
		err = s.setBitJournaled(c.index, Truncate(value) != 0, j)
	case fcellFloat:
		err = s.setFloatJournaled(c.index, math.Float32bits(value), j)
	case fcellSystem:
		switch {
		case c.index <= 6:
			j.entries = append(j.entries, undoEntry{kind: undoSystemInt, index: c.index, uVal: s.systemIntegers[c.index], uKnown: s.systemIntegersKnown[c.index]})
			s.systemIntegers[c.index] = uint32(Truncate(value))
			s.systemIntegersKnown[c.index] = true
		case c.index >= 7 && c.index <= 10:
			p := c.index - 7
			j.entries = append(j.entries, undoEntry{kind: undoSystemFloat, index: p, uVal: s.systemFloatBits[p], uKnown: s.systemFloatBitsKnown[p]})
			s.systemFloatBits[p] = math.Float32bits(value)
			s.systemFloatBitsKnown[p] = true
		}
		return nil
	case fcellFrameInt:
		return env.store(c.off, uint32(Truncate(value)), j, pc, op)
	case fcellFrameFloat:
		return env.store(c.off, math.Float32bits(value), j, pc, op)
	case fcellValue:
		err = errors.New("assignment requires a writable variable")
	}
	if err != nil {
		return evalErr(pc, op, err.Error())
	}
	return nil
}

// EvaluateFloat：无 labels 的独立浮点求值（与 EvaluateInteger 对称的便捷入口）。
func (s *State) EvaluateFloat(expr *Expression) (float32, error) {
	return s.EvaluateFloatWithLabels(expr, nil)
}

// EvaluateFloatWithLabels：独立浮点求值（失败回滚）。
func (s *State) EvaluateFloatWithLabels(expr *Expression, labels []uint32) (float32, error) {
	j := &journal{}
	env := &evalEnv{labels: labels}
	v, err := s.evaluateFloatIn(expr, env, j)
	if err != nil {
		s.rollback(j, nil, nil)
		return 0, err
	}
	return v, nil
}

func (s *State) evaluateFloatIn(expr *Expression, env *evalEnv, j *journal) (float32, error) {
	if expr.Kind != 0x202 {
		return 0, evalErr(expr.Pc, expr.Kind, "not a float expression")
	}
	// 与整数路径相同：16 项栈内数组，溢出后 append 自然迁到堆（Rust float_stack）。
	var local [16]floatCell
	stack := local[:0]
	push := func(c floatCell) { stack = append(stack, c) }
	for ti := range expr.Terms {
		term := &expr.Terms[ti]
		switch term.Kind {
		case TermScalar:
			switch term.Tag {
			case 0x100:
				push(floatCell{kind: fcellValue, val: float32(int32(term.Raw))})
			case 0x12a:
				push(floatCell{kind: fcellValue, val: math.Float32frombits(term.Raw)})
			case 0x10f:
				push(floatCell{kind: fcellSystem, index: term.Raw})
			case 0x103, 0x108, 0x129, 0x12c:
				off, err := env.offset(term.Tag, term.Raw, term.Pc)
				if err != nil {
					return 0, err
				}
				if term.Tag == 0x103 || term.Tag == 0x108 {
					push(floatCell{kind: fcellFrameInt, off: off})
				} else {
					push(floatCell{kind: fcellFrameFloat, off: off})
				}
			default:
				return 0, evalErr(term.Pc, term.Tag, "float operand storage/type is not implemented")
			}
		case TermNested:
			if term.Tag != 0x200 && term.Tag != 0x101 && term.Tag != 0x102 && term.Tag != 0x12b {
				return 0, evalErr(term.Pc, term.Tag, "float operand storage/type is not implemented")
			}
			// 坑：Rust 浮点嵌套整数子式固定以 depth=1 求值（非 depth+1），照抄。
			value, err := s.evaluateIntDepth(term.Expr, 1, env, j)
			if err != nil {
				return 0, err
			}
			idx := uint32(value)
			switch term.Tag {
			case 0x200:
				push(floatCell{kind: fcellValue, val: float32(value)})
			case 0x101:
				if value < 0 || idx >= s.integerLimit() {
					return 0, evalErr(term.Pc, term.Tag, "variable index outside research limit")
				}
				push(floatCell{kind: fcellInteger, index: idx})
			case 0x102:
				if value < 0 || idx >= s.bitLimit() {
					return 0, evalErr(term.Pc, term.Tag, "variable index outside research limit")
				}
				push(floatCell{kind: fcellBit, index: idx})
			case 0x12b:
				if value < 0 || idx >= floatLimit {
					return 0, evalErr(term.Pc, term.Tag, "variable index outside research limit")
				}
				push(floatCell{kind: fcellFloat, index: idx})
			}
		case TermOperator:
			op := term.Opcode
			if op == 0x173 || op == 0x174 {
				if len(stack) == 0 {
					return 0, evalErr(term.Pc, op, "expression stack underflow")
				}
				c := stack[len(stack)-1]
				old, err := s.readFloatCell(c, env, term.Pc, op)
				if err != nil {
					return 0, err
				}
				var value float32
				if op == 0x173 {
					value = old + 1.0
				} else {
					value = old - 1.0
				}
				if err := s.writeFloatCell(c, value, env, term.Pc, op, j); err != nil {
					return 0, err
				}
				stack[len(stack)-1] = floatCell{kind: fcellValue, val: value}
				continue
			}
			if len(stack) < 2 {
				return 0, evalErr(term.Pc, op, "expression stack underflow")
			}
			rightCell := stack[len(stack)-1]
			leftCell := stack[len(stack)-2]
			var value float32
			if op == 0x170 {
				right, err := s.readFloatCell(rightCell, env, term.Pc, op)
				if err != nil {
					return 0, err
				}
				if err := s.writeFloatCell(leftCell, right, env, term.Pc, op, j); err != nil {
					return 0, err
				}
				value = right
			} else if op >= 0x175 && op <= 0x17e {
				// 浮点复合赋值先读右操作数（与整数路径的左先读不同，照抄）。
				right, err := s.readFloatCell(rightCell, env, term.Pc, op)
				if err != nil {
					return 0, err
				}
				left, err := s.readFloatCell(leftCell, env, term.Pc, op)
				if err != nil {
					return 0, err
				}
				v, err := floatBinary(term.Pc, compoundToBinary(op), left, right)
				if err != nil {
					return 0, err
				}
				value = v
				if err := s.writeFloatCell(leftCell, value, env, term.Pc, op, j); err != nil {
					return 0, err
				}
			} else {
				left, err := s.readFloatCell(leftCell, env, term.Pc, op)
				if err != nil {
					return 0, err
				}
				right, err := s.readFloatCell(rightCell, env, term.Pc, op)
				if err != nil {
					return 0, err
				}
				v, err := floatBinary(term.Pc, op, left, right)
				if err != nil {
					return 0, err
				}
				value = v
			}
			stack = stack[:len(stack)-1]
			stack[len(stack)-1] = floatCell{kind: fcellValue, val: value}
		case TermIndexed:
			return 0, evalErr(term.Pc, term.Tag, "float operand storage/type is not implemented")
		}
	}
	if len(stack) != 1 {
		return 0, evalErr(expr.Pc, expr.Kind, "expression does not produce exactly one value")
	}
	value, err := s.readFloatCell(stack[0], env, expr.Pc, expr.Kind)
	if err != nil {
		return 0, err
	}
	j.saveTailOnce(s)
	s.Result = math.Float32bits(value)
	s.ResultKnown = true
	s.Condition = value != 0
	s.ConditionKnown = true
	return value, nil
}
