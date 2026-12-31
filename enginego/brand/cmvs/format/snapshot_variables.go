// 对应 Rust: crates/cmvs-core/src/format/snapshot/variables.rs
//
// 实现范围：LocalVariables（记录 0x280..=0x283 的四个局部库）：
// decode/from_records、from_state、capture、访问器、set_bit0、encode_records、
// apply_to_state。
//
// 边界：这里只含快照持久化的局部库；更高层/持久变量、表达式寄存器、对象与
// 设备状态属于别的域。State 由 SnapshotState 接口表达（见 snapshot.go）。
package format

import "fmt"

const (
	localIntegers = 2048
	localFloats   = 1024
	localBitBytes = 256
	localStrings  = 64
)

// LocalVariables 对应 Rust LocalVariables：整数 2048、浮点 1024（原始位）、
// 位 256 字节、字符串 64 个。
type LocalVariables struct {
	integers []int32
	floats   []uint32
	bits     []byte
	strings  [][]byte
}

// DecodeLocalVariables 对应 Rust LocalVariables::decode。
func DecodeLocalVariables(bytes []byte) (*LocalVariables, error) {
	records, err := ParseSnapshotRecords(bytes)
	if err != nil {
		return nil, err
	}
	return localVariablesFromRecords(bytes, records)
}

// localVariablesFromRecords 对应 Rust from_records（pub(super)）。
func localVariablesFromRecords(bytes []byte, records []SnapshotRecord) (*LocalVariables, error) {
	ints, err := uniqueBody(bytes, records, 0x280)
	if err != nil {
		return nil, err
	}
	floats, err := uniqueBody(bytes, records, 0x281)
	if err != nil {
		return nil, err
	}
	bits, err := uniqueBody(bytes, records, 0x282)
	if err != nil {
		return nil, err
	}
	rawStrings, err := uniqueBody(bytes, records, 0x283)
	if err != nil {
		return nil, err
	}
	if len(ints) != localIntegers*4 || len(floats) != localFloats*4 || len(bits) != localBitBytes {
		return nil, fmt.Errorf("snapshot local bank length differs from verified layout")
	}
	if len(rawStrings) > localStrings*1024 {
		return nil, fmt.Errorf("snapshot string bank exceeds 64 bounded strings")
	}
	strings := make([][]byte, 0, localStrings)
	tail := rawStrings
	for i := 0; i < localStrings; i++ {
		end := -1
		for j, b := range tail {
			if b == 0 {
				end = j
				break
			}
		}
		if end < 0 || end >= 1024 {
			return nil, fmt.Errorf("snapshot string is missing its bounded terminator")
		}
		strings = append(strings, append([]byte(nil), tail[:end]...))
		tail = tail[end+1:]
	}
	if len(tail) != 0 {
		return nil, fmt.Errorf("bytes remain after 64 snapshot strings")
	}
	out := &LocalVariables{
		integers: make([]int32, localIntegers),
		floats:   make([]uint32, localFloats),
		bits:     append([]byte(nil), bits...),
		strings:  strings,
	}
	for i := 0; i < localIntegers; i++ {
		out.integers[i] = int32(wordLE(ints[i*4:]))
	}
	for i := 0; i < localFloats; i++ {
		out.floats[i] = wordLE(floats[i*4:])
	}
	return out, nil
}

// FromLocalState 对应 Rust from_state：只复制已知局部值，缺任何一项都报错。
// 不隐式补零，也不处理 bit 0 存档策略。
func FromLocalState(state SnapshotState) (*LocalVariables, error) {
	out := &LocalVariables{
		integers: make([]int32, 0, localIntegers),
		floats:   make([]uint32, 0, localFloats),
		bits:     make([]byte, localBitBytes),
		strings:  make([][]byte, 0, localStrings),
	}
	for i := 0; i < localIntegers; i++ {
		value, ok := state.Integer(uint32(i))
		if !ok {
			return nil, fmt.Errorf("snapshot capture reads unknown local integer")
		}
		out.integers = append(out.integers, value)
	}
	for i := 0; i < localFloats; i++ {
		value, ok := state.FloatBits(uint32(i))
		if !ok {
			return nil, fmt.Errorf("snapshot capture reads unknown local float")
		}
		out.floats = append(out.floats, value)
	}
	for i := 0; i < localBitBytes*8; i++ {
		value, ok := state.Bit(uint32(i))
		if !ok {
			return nil, fmt.Errorf("snapshot capture reads unknown local bit")
		}
		if value {
			out.bits[i/8] |= 1 << (i % 8)
		}
	}
	for i := 0; i < localStrings; i++ {
		value, ok := state.String(uint32(i))
		if !ok {
			return nil, fmt.Errorf("snapshot capture reads unknown local string")
		}
		out.strings = append(out.strings, append([]byte(nil), value...))
	}
	return out, nil
}

// CaptureLocalVariables 对应 Rust capture：未写过的变量按零/空串编码，
// 匹配原版零初始化的库（.data: 0x140109ef0、0x14012df00、0x14012ff00、0x14010df00）。
func CaptureLocalVariables(state SnapshotState) *LocalVariables {
	out := &LocalVariables{
		integers: make([]int32, localIntegers),
		floats:   make([]uint32, localFloats),
		bits:     make([]byte, localBitBytes),
		strings:  make([][]byte, localStrings),
	}
	for i := 0; i < localBitBytes*8; i++ {
		value, _ := state.Bit(uint32(i))
		if value {
			out.bits[i/8] |= 1 << (i % 8)
		}
	}
	for i := 0; i < localIntegers; i++ {
		out.integers[i], _ = state.Integer(uint32(i))
	}
	for i := 0; i < localFloats; i++ {
		out.floats[i], _ = state.FloatBits(uint32(i))
	}
	for i := 0; i < localStrings; i++ {
		value, _ := state.String(uint32(i))
		out.strings[i] = append([]byte(nil), value...)
	}
	return out
}

// Integers 返回局部整数库（i32）。
func (v *LocalVariables) Integers() []int32 { return v.integers }

// FloatBits 返回浮点原始位：保留 NaN、无穷与负零。
func (v *LocalVariables) FloatBits() []uint32 { return v.floats }

// PackedBits 返回打包的位库（每字节 8 位，LSB 在前）。
func (v *LocalVariables) PackedBits() []byte { return v.bits }

// Strings 返回 64 个字符串（SJIS 原始字节）。
func (v *LocalVariables) Strings() [][]byte { return v.strings }

// SetBit0 在捕获副本里置局部 bit 0（标记已载入快照）。
// 快照写入器对捕获副本调用 0x140085ce0(0, 1)。
func (v *LocalVariables) SetBit0() {
	if len(v.bits) > 0 {
		v.bits[0] |= 1
	}
}

// EncodeRecords 只编码这四个记录，不是完整快照/CSV2。
func (v *LocalVariables) EncodeRecords() []byte {
	ints := make([]byte, 0, len(v.integers)*4)
	for _, value := range v.integers {
		u := uint32(value)
		ints = append(ints, byte(u), byte(u>>8), byte(u>>16), byte(u>>24))
	}
	floats := make([]byte, 0, len(v.floats)*4)
	for _, value := range v.floats {
		floats = append(floats, byte(value), byte(value>>8), byte(value>>16), byte(value>>24))
	}
	var strings []byte
	for _, s := range v.strings {
		strings = append(strings, s...)
		strings = append(strings, 0)
	}
	var out []byte
	for _, record := range []struct {
		tag   uint16
		bytes []byte
	}{
		{0x280, ints},
		{0x281, floats},
		{0x282, v.bits},
		{0x283, strings},
	} {
		out = append(out, byte(record.tag), byte(record.tag>>8))
		n := uint32(len(record.bytes))
		out = append(out, byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
		out = append(out, record.bytes...)
	}
	return out
}

// ApplyToState 对应 Rust apply_to_state：只安装局部库。
//
// 注意：Rust 先在 state.clone() 上写入成功后才整体提交，保证原子；Go 的
// SnapshotState 接口没有克隆操作（vm.State 的深拷贝在 vm 侧），故这里直接
// 逐项写入。需要原子性的调用方应在 vm 层先自行备份/回滚。
func (v *LocalVariables) ApplyToState(state SnapshotState) error {
	for i, value := range v.integers {
		if err := state.SetInteger(uint32(i), value); err != nil {
			return err
		}
	}
	for i, value := range v.floats {
		if err := state.FillFloats(uint32(i), 1, value); err != nil {
			return err
		}
	}
	for i := 0; i < localBitBytes*8; i++ {
		if err := state.SetBit(uint32(i), v.bits[i/8]&(1<<(i%8)) != 0); err != nil {
			return err
		}
	}
	for i, value := range v.strings {
		if err := state.SetString(uint32(i), value); err != nil {
			return err
		}
	}
	return nil
}
