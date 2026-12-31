package script

import "fmt"

// MaxStack 是每线程栈容量，对应 Rust MAX_STACK_SIZE = 0x100。
const MaxStack = 0x100

// maxInt 是顶层帧 ReturnAddr 的哨兵（Rust usize::MAX 的 Go 对照）。
const maxInt = int(^uint(0) >> 1)

// Syscaller 是 VM 侧的系统调用入口，对应 Rust VmSyscall。
// 与 Rust 的 Result 返回不同：Go 接口不返回 error，失败转 Nil 由实现方负责
// （Rust do_syscall 出错时记日志并令 ReturnValue=Nil，见 context.rs syscall）。
type Syscaller interface {
	DoSyscall(name string, args []Value) Value
}

// ThreadState 是线程状态位，对应 Rust ThreadState bitflags，数值逐一对齐。
type ThreadState uint32

const (
	// ThreadNone 无状态（未启动/已退出）。
	ThreadNone ThreadState = 0
	// ThreadRunning 运行中。
	ThreadRunning ThreadState = 1
	// ThreadWait 等待计时中。
	ThreadWait ThreadState = 2
	// ThreadSleep 睡眠中（已废弃请求，计时器仍推进）。
	ThreadSleep ThreadState = 4
	// ThreadText 文本显示等待中。
	ThreadText ThreadState = 8
	// ThreadDissolveWait 溶解等待中。
	ThreadDissolveWait ThreadState = 16
)

// threadStateKnownMask 是已知状态位掩码，ApplySnapshot 时按 Rust
// from_bits_truncate 截掉未知位。
const threadStateKnownMask ThreadState = ThreadRunning | ThreadWait | ThreadSleep | ThreadText | ThreadDissolveWait

// Has 判断状态是否包含 flag。
func (s ThreadState) Has(flag ThreadState) bool { return s&flag == flag }

// With 返回置上 flag 的新状态。
func (s ThreadState) With(flag ThreadState) ThreadState { return s | flag }

// Without 返回清掉 flag 的新状态。
func (s ThreadState) Without(flag ThreadState) ThreadState { return s &^ flag }

// Context 是单个脚本线程的执行上下文（协程，非 OS 线程）。
// 栈布局与 Rust 一致：参数与 SavedFrame 在帧基址之下，locals 在帧基址之上。
//
//	| arg(n)          | <- ...
//	| arg(0)          | <- 帧基址-args-1 区域
//	| SavedFrame      | <- 帧基址-1（offset -1 取得）
//	| local(0)        | <- StackBase
type Context struct {
	ID          uint32
	Cursor      int
	StackPos    int
	StackBase   int
	StartAddr   uint32
	ReturnValue Value
	State       ThreadState
	WaitMS      uint64
	SleepMS     uint64
	ShouldExit  bool
	ShouldBreak bool

	stack   []Value
	globals *GlobalStore
}

// NewContext 照 Rust Context::new：栈预填 MaxStack 个 Nil，push 一个返回地址
// 为哨兵的初始 SavedFrame，然后 StackBase=StackPos（帧后），StackPos=0。
func NewContext(startAddr uint32, id uint32, globals *GlobalStore) *Context {
	ctx := &Context{
		ID:          id,
		Cursor:      int(startAddr),
		StartAddr:   startAddr,
		ReturnValue: NilValue(),
		State:       ThreadNone,
		stack:       make([]Value, MaxStack),
		globals:     globals,
	}
	frame := &SavedFrame{StackBase: 0, StackPos: 0, ReturnAddr: maxInt, Args: 0}
	_ = ctx.push(Value{Kind: KindSavedFrame, Frame: frame})
	ctx.StackBase = ctx.StackPos
	ctx.StackPos = 0
	return ctx
}

// ContextSnapshot 是 Context 的存档形态，对照 Rust ContextSnapshotV1。
type ContextSnapshot struct {
	ID          uint32
	Stack       []Value
	Cursor      int
	StackPos    int
	StackBase   int
	StartAddr   uint32
	ReturnValue Value
	State       ThreadState
	WaitMS      uint64
	SleepMS     uint64
	ShouldExit  bool
	ShouldBreak bool
}

// Snapshot 抓取上下文快照（栈逐格 Clone，表指针共享约定同 Value.Clone）。
func (c *Context) Snapshot() ContextSnapshot {
	stack := make([]Value, len(c.stack))
	for i, v := range c.stack {
		stack[i] = v.Clone()
	}
	return ContextSnapshot{
		ID:          c.ID,
		Stack:       stack,
		Cursor:      c.Cursor,
		StackPos:    c.StackPos,
		StackBase:   c.StackBase,
		StartAddr:   c.StartAddr,
		ReturnValue: c.ReturnValue.Clone(),
		State:       c.State,
		WaitMS:      c.WaitMS,
		SleepMS:     c.SleepMS,
		ShouldExit:  c.ShouldExit,
		ShouldBreak: c.ShouldBreak,
	}
}

// ApplySnapshot 恢复快照；栈补齐/截断到 MaxStack（对照 Rust apply_snapshot_v1）。
func (c *Context) ApplySnapshot(snap ContextSnapshot) {
	if c == nil {
		return
	}
	c.ID = snap.ID
	c.Cursor = snap.Cursor
	c.StackPos = snap.StackPos
	c.StackBase = snap.StackBase
	c.StartAddr = snap.StartAddr
	c.ReturnValue = snap.ReturnValue.Clone()
	c.State = snap.State & threadStateKnownMask
	c.WaitMS = snap.WaitMS
	c.SleepMS = snap.SleepMS
	c.ShouldExit = snap.ShouldExit
	c.ShouldBreak = snap.ShouldBreak

	stack := make([]Value, MaxStack)
	for i := 0; i < len(snap.Stack) && i < MaxStack; i++ {
		stack[i] = snap.Stack[i].Clone()
	}
	c.stack = stack
}

// GetLocal 读帧相对偏移处的槽：物理下标 = StackBase + offset（无 +1 调整，
// 与 Rust get_local 注释掉的 `off += 1` 一致）。offset=-1 取本帧 SavedFrame，
// offset=-2 取第 0 个参数，offset>=0 取 locals。越界返回 error。
func (c *Context) GetLocal(offset int8) (Value, error) {
	slot, err := c.localSlot(offset)
	if err != nil {
		return NilValue(), err
	}
	return slot.Clone(), nil
}

// SetLocal 写帧相对偏移处的槽，语义同 GetLocal。
func (c *Context) SetLocal(offset int8, v Value) error {
	slot, err := c.localSlot(offset)
	if err != nil {
		return err
	}
	*slot = v.Clone()
	return nil
}

// localSlot 计算并校验帧相对偏移对应的栈槽指针。校验与 Rust get_local_mut 一致：
// off<0 或 off>MaxStack 或 off>=len(stack) 皆错（off==MaxStack 时卡在最后一档）。
func (c *Context) localSlot(offset int8) (*Value, error) {
	if c == nil {
		return nil, fmt.Errorf("script: nil context")
	}
	off := c.StackBase + int(offset)
	if off < 0 {
		return nil, fmt.Errorf("script: stack pointer is negative: offset %d", off)
	}
	if off > MaxStack {
		return nil, fmt.Errorf("script: stack pointer out of bounds: offset %d", off)
	}
	if off >= len(c.stack) {
		return nil, fmt.Errorf("script: stack pointer out of bounds: offset %d", off)
	}
	return &c.stack[off], nil
}

// globalOffset 返回当前栈顶的物理下标（StackBase+StackPos）。
func (c *Context) globalOffset() (int, error) {
	pos := c.StackBase + c.StackPos
	if pos < 0 {
		return 0, fmt.Errorf("script: stack pointer out of bounds: %d", pos)
	}
	return pos, nil
}

// push 写入栈顶并递增 StackPos；物理位置越界时按 Rust 返回 error（且不递增）。
func (c *Context) push(v Value) error {
	pos, err := c.globalOffset()
	if err == nil {
		if pos >= len(c.stack) {
			return fmt.Errorf("script: push: stack is unable to grow to the position %d at cursor %#x", pos, c.Cursor)
		}
		c.stack[pos] = v.Clone()
	}
	c.StackPos++
	return nil
}

// pop 弹出栈顶并清空该槽为 Nil；StackPos 为 0 时报错（Rust 的 “no top of the stack”）。
func (c *Context) pop() (Value, error) {
	if c == nil || c.StackPos == 0 {
		return NilValue(), fmt.Errorf("script: pop: no top of the stack")
	}
	pos, err := c.globalOffset()
	if err != nil {
		return NilValue(), err
	}
	pos--
	if pos < 0 || pos >= len(c.stack) {
		return NilValue(), fmt.Errorf("script: pop: stack pointer out of bounds: %#x", c.Cursor)
	}
	result := c.stack[pos]
	c.stack[pos] = NilValue()
	c.StackPos--
	return result, nil
}

// topValue 取栈顶（经 get_local(StackPos)；StackPos 超过 127 时 int8 截断与 Rust 的
// `cur_stack_pos as i8` 一致）。
func (c *Context) topValue() (Value, error) {
	if c.StackPos == 0 {
		return NilValue(), fmt.Errorf("script: pop: no top of the stack")
	}
	return c.GetLocal(int8(c.StackPos))
}

// Dispatch 执行 Cursor 处的一条指令，opcode 数值 0x00..0x27 对照 context.rs
// 的 dispatch_opcode 分派表逐个实现。
func (c *Context) Dispatch(sys Syscaller, p *Parser) error {
	if c == nil {
		return fmt.Errorf("script: nil context")
	}
	if p == nil {
		return fmt.Errorf("script: nil parser")
	}
	opcode, err := p.readU8(c.Cursor)
	if err != nil {
		return fmt.Errorf("script: thread %d pc %#x: %w", c.ID, c.Cursor, err)
	}

	switch opcode {
	case 0x00: // nop
		c.Cursor++
	case 0x01: // init_stack
		return c.doInitStack(p)
	case 0x02: // call
		return c.doCall(p)
	case 0x03: // syscall
		return c.doSyscall(sys, p)
	case 0x04: // ret
		c.Cursor++
		c.ReturnValue = NilValue()
		return c.applyReturn()
	case 0x05: // retv
		c.Cursor++
		v, err := c.pop()
		if err != nil {
			return err
		}
		c.ReturnValue = v
		return c.applyReturn()
	case 0x06: // jmp（无代码区检查，照 Rust）
		c.Cursor++
		addr, err := p.readU32(c.Cursor)
		if err != nil {
			return err
		}
		c.Cursor += 4
		c.Cursor = int(addr)
	case 0x07: // jz：弹出顶值，非 Nil 则不跳（Int(0) 也是真）
		c.Cursor++
		addr, err := p.readU32(c.Cursor)
		if err != nil {
			return err
		}
		c.Cursor += 4
		top, err := c.pop()
		if err != nil {
			return err
		}
		if !top.CanBeTrue() {
			c.Cursor = int(addr)
		}
	case 0x08: // push_nil
		c.Cursor++
		if err := c.push(NilValue()); err != nil {
			return err
		}
	case 0x09: // push_true
		c.Cursor++
		if err := c.push(TrueValue()); err != nil {
			return err
		}
	case 0x0A: // push_i32
		c.Cursor++
		v, err := p.readI32(c.Cursor)
		if err != nil {
			return err
		}
		c.Cursor += 4
		if err := c.push(IntValue(v)); err != nil {
			return err
		}
	case 0x0B: // push_i16
		c.Cursor++
		v, err := p.readI16(c.Cursor)
		if err != nil {
			return err
		}
		c.Cursor += 2
		if err := c.push(IntValue(int32(v))); err != nil {
			return err
		}
	case 0x0C: // push_i8
		c.Cursor++
		v, err := p.readI8(c.Cursor)
		if err != nil {
			return err
		}
		c.Cursor++
		if err := c.push(IntValue(int32(v))); err != nil {
			return err
		}
	case 0x0D: // push_f32
		c.Cursor++
		v, err := p.readF32(c.Cursor)
		if err != nil {
			return err
		}
		c.Cursor += 4
		if err := c.push(FloatValue(v)); err != nil {
			return err
		}
	case 0x0E: // push_string：ConstString 且保留 payload 地址（syscall 靠它判型）
		c.Cursor++
		length, err := p.readU8(c.Cursor)
		if err != nil {
			return err
		}
		c.Cursor++
		addr := uint32(c.Cursor)
		s, err := p.ReadCString(c.Cursor, int(length))
		if err != nil {
			return err
		}
		c.Cursor += int(length)
		if err := c.push(ConstStringValue(s, addr)); err != nil {
			return err
		}
	case 0x0F: // push_global；不存在/未初始化压 Nil
		c.Cursor++
		key, err := p.readU16(c.Cursor)
		if err != nil {
			return err
		}
		c.Cursor += 2
		value := NilValue()
		if slot := c.globals.Slot(key); slot != nil {
			value = *slot
		}
		if err := c.push(value); err != nil {
			return err
		}
	case 0x10: // push_stack
		c.Cursor++
		offset, err := p.readI8(c.Cursor)
		if err != nil {
			return err
		}
		c.Cursor++
		local, err := c.GetLocal(offset)
		if err != nil {
			return err
		}
		if err := c.push(local); err != nil {
			return err
		}
	case 0x11: // push_global_table：键非 Int 或无此项时压 Nil，不报错
		c.Cursor++
		key, err := p.readU16(c.Cursor)
		if err != nil {
			return err
		}
		c.Cursor += 2
		top, err := c.pop()
		if err != nil {
			return err
		}
		out := NilValue()
		if slot := c.globals.Slot(key); slot != nil && slot.IsTable() && slot.Table != nil {
			if k, ok := top.AsInt(); ok {
				if found, ok := slot.Table.Get(uint32(k)); ok {
					out = found
				}
			}
		}
		if err := c.push(out); err != nil {
			return err
		}
	case 0x12: // push_local_table：同上，表取自 local[idx]
		c.Cursor++
		idx, err := p.readI8(c.Cursor)
		if err != nil {
			return err
		}
		c.Cursor++
		top, err := c.pop()
		if err != nil {
			return err
		}
		local, err := c.localSlot(idx)
		if err != nil {
			return err
		}
		out := NilValue()
		if local.IsTable() && local.Table != nil {
			if k, ok := top.AsInt(); ok {
				if found, ok := local.Table.Get(uint32(k)); ok {
					out = found
				}
			}
		}
		if err := c.push(out); err != nil {
			return err
		}
	case 0x13: // push_top
		c.Cursor++
		top, err := c.topValue()
		if err != nil {
			return err
		}
		if err := c.push(top); err != nil {
			return err
		}
	case 0x14: // push_return：压 ReturnValue 并清空它
		c.Cursor++
		if err := c.push(c.ReturnValue); err != nil {
			return err
		}
		c.ReturnValue = NilValue()
	case 0x15: // pop_global
		c.Cursor++
		key, err := p.readU16(c.Cursor)
		if err != nil {
			return err
		}
		c.Cursor += 2
		v, err := c.pop()
		if err != nil {
			return err
		}
		c.globals.Set(key, v)
	case 0x16: // pop_stack / local_copy：弹栈顶写 local[idx]
		c.Cursor++
		idx, err := p.readI8(c.Cursor)
		if err != nil {
			return err
		}
		c.Cursor++
		v, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.SetLocal(idx, v); err != nil {
			return err
		}
	case 0x17: // pop_global_table（细节见 doPopGlobalTable）
		return c.doPopGlobalTable(p)
	case 0x18: // pop_local_table（细节见 doPopLocalTable）
		return c.doPopLocalTable(p)
	case 0x19: // neg
		c.Cursor++
		top, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(top.Neg()); err != nil {
			return err
		}
	case 0x1A: // add
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(VMAdd(a, b)); err != nil {
			return err
		}
	case 0x1B: // sub
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(VMSub(a, b)); err != nil {
			return err
		}
	case 0x1C: // mul
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(VMMul(a, b)); err != nil {
			return err
		}
	case 0x1D: // div
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(VMDiv(a, b)); err != nil {
			return err
		}
	case 0x1E: // mod
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(VMMod(a, b)); err != nil {
			return err
		}
	case 0x1F: // bit_test：bit 非 Int 或不在 [0,32) 或位未置 → Nil；否则 True
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		isSet := false
		if ai, aOK := a.AsInt(); aOK {
			if bi, bOK := b.AsInt(); bOK && bi >= 0 && bi < 32 {
				isSet = (uint32(ai) & (uint32(1) << uint32(bi))) != 0
			}
		}
		if err := c.push(boolValue(isSet)); err != nil {
			return err
		}
	case 0x20: // and
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(AndValue(a, b)); err != nil {
			return err
		}
	case 0x21: // or
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(OrValue(a, b)); err != nil {
			return err
		}
	case 0x22: // sete
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(EqualValue(a, b)); err != nil {
			return err
		}
	case 0x23: // setne
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(NotEqualValue(a, b)); err != nil {
			return err
		}
	case 0x24: // setg
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(GreaterValue(a, b)); err != nil {
			return err
		}
	case 0x25: // setge（Rust 名曰 SetLE，行为是 >=，照反名坑保留数值语义）
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(GreaterEqualValue(a, b)); err != nil {
			return err
		}
	case 0x26: // setl
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(LessValue(a, b)); err != nil {
			return err
		}
	case 0x27: // setle（Rust 名曰 SetGE，行为是 <=）
		c.Cursor++
		b, err := c.pop()
		if err != nil {
			return err
		}
		a, err := c.pop()
		if err != nil {
			return err
		}
		if err := c.push(LessEqualValue(a, b)); err != nil {
			return err
		}
	default:
		return fmt.Errorf("script: unknown opcode %#02x at %#08x, thread %d", opcode, c.Cursor, c.ID)
	}
	return nil
}

// doInitStack 实现 0x01：把 args 写入本帧（offset -1 的 SavedFrame.Args），
// 再压入 locals 个 Nil 作局部槽。
func (c *Context) doInitStack(p *Parser) error {
	c.Cursor++
	argsCount, err := p.readI8(c.Cursor)
	if err != nil {
		return err
	}
	c.Cursor++
	if argsCount < 0 {
		return fmt.Errorf("script: init_stack: args count is negative: %d", argsCount)
	}
	localsCount, err := p.readI8(c.Cursor)
	if err != nil {
		return err
	}
	c.Cursor++
	if localsCount < 0 {
		return fmt.Errorf("script: init_stack: locals count is negative: %d", localsCount)
	}
	frameSlot, err := c.localSlot(-1)
	if err != nil {
		return err
	}
	if frameSlot.Kind != KindSavedFrame || frameSlot.Frame == nil {
		return fmt.Errorf("script: init_stack: invalid stack frame at cursor %#x", c.Cursor)
	}
	frameSlot.Frame.Args = int(argsCount)
	for i := 0; i < int(localsCount); i++ {
		if err := c.push(NilValue()); err != nil {
			return err
		}
	}
	return nil
}

// doCall 实现 0x02：在当前栈顶压 SavedFrame（args 先记 0，由 init_stack 回填），
// 帧基址后移过帧本身，PC 跳到目标（必须在代码区，Rust bail）。
func (c *Context) doCall(p *Parser) error {
	c.Cursor++
	addr, err := p.readU32(c.Cursor)
	if err != nil {
		return err
	}
	c.Cursor += 4
	if !p.IsCodeArea(addr) {
		return fmt.Errorf("script: call: address %#x is not in the code area", addr)
	}
	frame := &SavedFrame{
		StackBase:  c.StackBase,
		StackPos:   c.StackPos,
		ReturnAddr: c.Cursor,
		Args:       0,
	}
	if err := c.push(Value{Kind: KindSavedFrame, Frame: frame}); err != nil {
		return err
	}
	c.StackBase += c.StackPos
	c.StackPos = 0
	c.Cursor = int(addr)
	return nil
}

// doSyscall 实现 0x03：按描述 Args 弹栈、reverse 成声明顺序后调用 Syscaller，
// 结果写入 ReturnValue；未知 id 报错（Rust bail）。Syscaller 不返 error，
// 故此处无 Rust 的“出错转 Nil”分支（由实现方把错误吞成 Nil）。
func (c *Context) doSyscall(sys Syscaller, p *Parser) error {
	c.Cursor++
	id, err := p.readU16(c.Cursor)
	if err != nil {
		return err
	}
	c.Cursor += 2
	desc, ok := p.Syscall(id)
	if !ok {
		return fmt.Errorf("script: syscall not found: %d", id)
	}
	args := make([]Value, 0, int(desc.Args))
	for i := 0; i < int(desc.Args); i++ {
		v, err := c.pop()
		if err != nil {
			return err
		}
		args = append(args, v)
	}
	for i, j := 0, len(args)-1; i < j; i, j = i+1, j-1 {
		args[i], args[j] = args[j], args[i]
	}
	result := NilValue()
	if sys != nil {
		result = sys.DoSyscall(desc.Name, args)
	}
	c.ReturnValue = result
	return nil
}

// applyReturn 是 ret/retv 的公共尾部：按本帧 SavedFrame 还原基址/栈位/PC，
// 哨兵返回地址表示线程退出，否则弹出 frame.args 个参数槽。
func (c *Context) applyReturn() error {
	frameVal, err := c.GetLocal(-1)
	if err != nil {
		return err
	}
	if frameVal.Kind != KindSavedFrame || frameVal.Frame == nil {
		return fmt.Errorf("script: ret: invalid stack frame at cursor %#x", c.Cursor)
	}
	f := frameVal.Frame
	c.StackPos = f.StackPos
	c.StackBase = f.StackBase
	c.Cursor = f.ReturnAddr
	if f.ReturnAddr == maxInt {
		c.ShouldExit = true
		return nil
	}
	for i := 0; i < f.Args; i++ {
		if _, err := c.pop(); err != nil {
			return err
		}
	}
	return nil
}

// doPopGlobalTable 实现 0x17：栈序 value 在上、mkey 在下；mkey 非 Int 时把全局槽
// 清为 Nil；是 Int 时目标非表先建表，再 insert(uint32(mkey), value)。
func (c *Context) doPopGlobalTable(p *Parser) error {
	c.Cursor++
	key, err := p.readU16(c.Cursor)
	if err != nil {
		return err
	}
	c.Cursor += 2
	value, err := c.pop()
	if err != nil {
		return err
	}
	mkey, err := c.pop()
	if err != nil {
		return err
	}
	mkeyInt, ok := mkey.AsInt()
	if !ok {
		c.globals.Set(key, NilValue())
		return nil
	}
	c.globals.setTableEntry(key, uint32(mkeyInt), value)
	return nil
}

// doPopLocalTable 实现 0x18：与全局版对称，目标是 local[idx]；键非 Int 时
// 把 local[idx] 清为 Nil。
func (c *Context) doPopLocalTable(p *Parser) error {
	c.Cursor++
	idx, err := p.readI8(c.Cursor)
	if err != nil {
		return err
	}
	c.Cursor++
	value, err := c.pop()
	if err != nil {
		return err
	}
	keyVal, err := c.pop()
	if err != nil {
		return err
	}
	k, ok := keyVal.AsInt()
	if !ok {
		return c.SetLocal(idx, NilValue())
	}
	localSlot, err := c.localSlot(idx)
	if err != nil {
		return err
	}
	if localSlot.Kind != KindTable || localSlot.Table == nil {
		*localSlot = TableValue(NewTable())
	}
	localSlot.Table.Insert(uint32(k), value)
	return nil
}
