package vm

import (
	"encoding/binary"
	"fmt"

	"kizuna/enginego/brand/kaguya/format"
)

// Suspend 是 VM 停止执行的原因。
type Suspend int

const (
	// Continue：指令已执行完，可以继续；Run 的 budget 用尽时也返回它。
	Continue Suspend = iota
	// Yield：本 tick 到此为止，下一 tick 继续。
	Yield
	// WaitInput：等待玩家推进（文字显示完）。
	WaitInput
	// WaitMenu：等待玩家选择（Choose）。
	WaitMenu
	// End：脚本执行到 end 指令或代码末尾。
	End
	// Fault：坏指令/坏操作数/缺少跨文件加载器。
	Fault
)

func (s Suspend) String() string {
	switch s {
	case Continue:
		return "Continue"
	case Yield:
		return "Yield"
	case WaitInput:
		return "WaitInput"
	case WaitMenu:
		return "WaitMenu"
	case End:
		return "End"
	case Fault:
		return "Fault"
	}
	return fmt.Sprintf("Suspend(%d)", int(s))
}

// CStackFrame 是跨文件调用栈的一帧：返回到哪个文件、哪个 PC。
//
// 原版 CScript/CStack 的析构函数分别只有 0xcc/0xc 大小，说明栈本身很小，
// 这里用切片按需增长即可。
type CStackFrame struct {
	FileID   int32
	ReturnPC int
}

// menuResultVarDefault 是菜单结果写入的变量下标。
//
// 证据：所有 opcode 8 后面紧跟着 opcode 13（lhs=0x59）再 opcode 15（测试
// 0x59）。反汇编确认 opcode 8 的 handler 本身不写变量空间（见
// SEMANTICS.md），结果由菜单流程写入；opcode 13 再把比较结果写回 lhs，
// 所以菜单结果必然先落在这个寄存器变量里。不同作品可能不同，故做成
// 可配置字段。
const menuResultVarDefault = 0

// VM 是 [SCR-Ver5.x] 字节码解释器。
//
// 字段全部私有，外部只通过方法访问；Loader 与 MenuResultVar 是给 session
// 层适配用的可配置项（Host 接口不属于本包，不能往里加方法）。
type VM struct {
	script *format.Script
	host   Host
	code   []byte
	pc     int // Code 内偏移
	base   int // Code 在 .scr 文件内的起始偏移（PC 目标按文件偏移编码）
	fileID int32

	cstack []CStackFrame
	retvec []int

	vars    *Variables
	suspend Suspend
	fault   string

	progResult   int32
	followTarget uint32

	pendingMenu MenuCmd
	menuPending bool
	choiceValue int32

	// Loader 把 .scr 的 file id 解析成脚本。opcode 12/16/17 需要跨文件。
	// 为 nil 时跨文件跳转报 Fault；同一文件内的跳转不受影响。
	Loader func(fileID int32) (*format.Script, error)
	// MenuResultVar 是 opcode 8 选择结果写入的变量下标，默认 0x59。
	MenuResultVar uint16
}

// New 创建 VM。script 为 nil 时 VM 立即处于 End 状态（Run 会返回 End），
// 方便 session 在还没加载脚本时调用。
func New(script *format.Script, host Host) *VM {
	m := &VM{host: host, vars: NewVariables(), MenuResultVar: menuResultVarDefault}
	if script != nil {
		m.script = script
		m.code = script.Code
		m.base = script.CodeBase()
	}
	return m
}

// Variables 返回变量空间（存档层需要整块读写）。
func (m *VM) Variables() *Variables { return m.vars }

// Suspend 返回最近一次停止原因。
func (m *VM) Suspend() Suspend { return m.suspend }

// PC 返回当前字节码偏移。
func (m *VM) PC() int { return m.pc }

// FileID 返回当前脚本的文件 id。
func (m *VM) FileID() int32 { return m.fileID }

// SetFileID 由加载器在初次进入脚本时设置（默认 0）。
func (m *VM) SetFileID(id int32) { m.fileID = id }

// ProgResult 是 opcode 20 子命令的返回值（原版 prog_result）。
func (m *VM) ProgResult() int32 { return m.progResult }

// FollowTarget 是 opcode 26 最近一次解码出的目标 id。
func (m *VM) FollowTarget() uint32 { return m.followTarget }

// ChoiceValue 是最近一次菜单选择的选项 id（Choice[index]）。
func (m *VM) ChoiceValue() int32 { return m.choiceValue }

// CallDepth 是跨文件调用栈深度。
func (m *VM) CallDepth() int { return len(m.cstack) }

// FaultMessage 返回最近一次 Fault 的描述。
func (m *VM) FaultMessage() string { return m.fault }

func (m *VM) faultf(format string, args ...any) Suspend {
	m.fault = fmt.Sprintf(format, args...)
	m.suspend = Fault
	return Fault
}

// Run 执行至多 budget 条指令。
//
// 返回 Continue 表示 budget 用尽但 VM 还能继续；Yield/WaitInput/WaitMenu
// 表示主动挂起；End/Fault 是终态。已经处于 End/Fault 时直接返回旧状态，
// 重复调用不会重新执行。
func (m *VM) Run(budget int) Suspend {
	if m.suspend == End || m.suspend == Fault {
		return m.suspend
	}
	// 菜单没选之前不能继续往后跑，否则会跳过分支。
	if m.menuPending {
		return WaitMenu
	}
	m.suspend = Continue
	for budget > 0 {
		if m.pc < 0 || m.pc > len(m.code) {
			return m.faultf("pc %d 越界（code %d 字节）", m.pc, len(m.code))
		}
		if m.pc == len(m.code) {
			m.suspend = End
			return End
		}
		if m.pc+4 > len(m.code) {
			return m.faultf("pc %d 处不足一条指令头", m.pc)
		}
		op := binary.LittleEndian.Uint16(m.code[m.pc:])
		ln := binary.LittleEndian.Uint16(m.code[m.pc+2:])
		if ln < 4 || m.pc+int(ln) > len(m.code) {
			return m.faultf("opcode %d @%d: instrLen %d 非法（剩余 %d）", op, m.pc, ln, len(m.code)-m.pc)
		}
		in := instr{off: m.pc, op: op, body: m.code[m.pc+4 : m.pc+int(ln)]}
		// 先前进再执行：会挂起的指令（text/menu/wait/save）恢复时自然从下一条继续；
		// 跳转指令直接覆盖 pc。
		m.pc += int(ln)
		var h opHandler
		if int(op) < len(opHandlers) {
			h = opHandlers[op]
		}
		if h == nil {
			return m.faultf("未定义的 opcode %d @%d", op, in.off)
		}
		if s := h(m, in); s != Continue {
			m.suspend = s
			return s
		}
		budget--
	}
	return Continue
}

// Choose 把菜单选择交回 VM。
//
// index 是选项在菜单里的位置（0 起），不是 message.dat 的选项 id。
// 证据：菜单后的 opcode 13 用 0 比较 0x59，而选项 id 从 0 一直递增到全局，
// 用 id 的话第二个菜单之后永远不可能等于 0。
func (m *VM) Choose(index int) Suspend {
	if !m.menuPending {
		return m.faultf("Choose(%d)：当前没有等待中的菜单", index)
	}
	if index < 0 || index >= len(m.pendingMenu.Choice) {
		return m.faultf("Choose(%d)：超出 %d 个选项", index, len(m.pendingMenu.Choice))
	}
	m.choiceValue = m.pendingMenu.Choice[index]
	m.vars.Set(int32(m.MenuResultVar), int32(index))
	m.menuPending = false
	m.suspend = Continue
	return Continue
}
