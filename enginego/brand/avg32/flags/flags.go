// Package flags 是 AVG32 的剧本变量（对应 Rust crates/avg32/src/flags.rs）。
//
// 2000 个整数值、2000 个位、100 条最长 63 字节的字符串,以及同场景/跨场景调用
// 共用的一个 (scene, position) gosub 栈。越界读写按原版语义:读为 0、写被忽略。
package flags

const (
	ValueCount  = 2000
	BitCount    = 2000
	StringCount = 100
	// StringBytes 是每条字符串字段的总字节数(含结尾 NUL):最多存 63 字节。
	StringBytes = 64
	MaxStack    = 256
)

// StackPair 是 gosub 栈里的一项:场景号与场景内代码位置。
type StackPair struct {
	Seen     int32
	Position int32
}

// Flags 是一份完整变量空间。
type Flags struct {
	values     []int32
	bits       []bool
	strings    [][]byte
	stack      []StackPair
	savedStack []StackPair
}

// New 建一份全零变量空间。
func New() *Flags {
	return &Flags{
		values:  make([]int32, ValueCount),
		bits:    make([]bool, BitCount),
		strings: make([][]byte, StringCount),
	}
}

// Value 读整数变量,越界为 0。
func (f *Flags) Value(index int32) int32 {
	if index < 0 || int(index) >= len(f.values) {
		return 0
	}
	return f.values[index]
}

// SetValue 写整数变量,越界忽略。
func (f *Flags) SetValue(index int32, value int32) {
	if index >= 0 && int(index) < len(f.values) {
		f.values[index] = value
	}
}

// Bit 读标志位,越界为 false。
func (f *Flags) Bit(index int32) bool {
	if index < 0 || int(index) >= len(f.bits) {
		return false
	}
	return f.bits[index]
}

// SetBit 写标志位,越界忽略。
func (f *Flags) SetBit(index int32, value bool) {
	if index >= 0 && int(index) < len(f.bits) {
		f.bits[index] = value
	}
}

// String 读字符串,越界为空。
func (f *Flags) String(index int32) []byte {
	if index < 0 || int(index) >= len(f.strings) {
		return nil
	}
	return f.strings[index]
}

// SetString 写字符串:最多 63 字节,遇 NUL 截断。
//
// 对应原版 `strncpy(str[i], s, 64); str[i][63] = 0`,所以 64 字节字段的最后
// 一个字节永远是 0,有效内容最多 63 字节。
func (f *Flags) SetString(index int32, value []byte) {
	if index < 0 || int(index) >= len(f.strings) {
		return
	}
	end := len(value)
	for i, b := range value {
		if b == 0 {
			end = i
			break
		}
	}
	if end > StringBytes-1 {
		end = StringBytes - 1
	}
	f.strings[index] = append([]byte(nil), value[:end]...)
}

// PushStack 压入一项(超过 256 项丢弃,与原版固定上限一致)。
func (f *Flags) PushStack(seen, position int32) {
	if len(f.stack) < MaxStack {
		f.stack = append(f.stack, StackPair{Seen: seen, Position: position})
	}
}

// PopStack 弹出一项。
func (f *Flags) PopStack() (StackPair, bool) {
	if len(f.stack) == 0 {
		return StackPair{}, false
	}
	item := f.stack[len(f.stack)-1]
	f.stack = f.stack[:len(f.stack)-1]
	return item, true
}

// ClearStack 清空栈。
func (f *Flags) ClearStack() { f.stack = nil }

// Stack 返回当前栈(只读)。
func (f *Flags) Stack() []StackPair { return f.stack }

// SaveStack 在每个存档点快照当前栈。
func (f *Flags) SaveStack() {
	f.savedStack = append([]StackPair(nil), f.stack...)
}

// SavedStack 返回快照栈。
func (f *Flags) SavedStack() []StackPair { return f.savedStack }

// RestoreSavedStack 只恢复快照,不动运行栈(脚本主动存档后回滚用)。
func (f *Flags) RestoreSavedStack(stack []StackPair) {
	f.savedStack = append([]StackPair(nil), stack...)
}

// RestoreStack 读档:运行栈与快照都换成存档里的内容。
func (f *Flags) RestoreStack(stack []StackPair) {
	f.stack = append([]StackPair(nil), stack...)
	f.savedStack = append([]StackPair(nil), stack...)
}
