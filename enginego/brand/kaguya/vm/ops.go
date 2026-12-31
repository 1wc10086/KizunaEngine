package vm

import (
	"encoding/binary"

	"golang.org/x/text/encoding/japanese"
)

// instr 是解码后的一条指令，字段都是 Code 的视图，不复制。
type instr struct {
	off  int
	op   uint16
	body []byte
}

type opHandler func(*VM, instr) Suspend

func le16(b []byte) uint16 { return binary.LittleEndian.Uint16(b) }
func le32(b []byte) uint32 { return binary.LittleEndian.Uint32(b) }
func lei32(b []byte) int32 { return int32(binary.LittleEndian.Uint32(b)) }

// need 检查 body 长度；失败时已经写入 Fault 状态。
func need(m *VM, in instr, n int) bool {
	if len(in.body) < n {
		m.faultf("opcode %d @%d: body %d 字节，至少需要 %d", in.op, in.off, len(in.body), n)
		return false
	}
	return true
}

// opHandlers 是 opcode 1..28 的分发表。0 和 29 以上为 nil → Fault。
var opHandlers = [...]opHandler{
	1:  opAssign,
	2:  opFlagSet,
	3:  opFlagClear,
	4:  opEnd,
	5:  opWait,
	6:  opLayer,
	7:  opText,
	8:  opMenu,
	9:  opSound,
	10: opBgm,
	11: opJump,
	12: opFileJump,
	13: opCompare,
	14: opIfTrue,
	15: opIfFalse,
	16: opCallFile,
	17: opReturnFile,
	18: opCallLocal,
	19: opReturnLocal,
	20: opProgram,
	21: opTitle,
	22: opScene,
	23: opDateWindow,
	24: opDateReset,
	25: opSave,
	26: opFollow,
	27: opVoice,
	28: opNop,
}

// opAssign 是 opcode 1：变量运算。
//
// body 12 字节：u8 flags @0, u8 op @1, u16 dst @2, u32 src08 @4, u32 src0c @8。
// dst 永远是变量下标；src08/src0c 由 flags 决定是立即数还是变量引用。
//
// flags（反汇编 @0x4d1055/0x4d1088/0x4d109d）：
//   - 0x02：src08 是变量下标（经 sub_4c73a0 取值），优先于 0x08；
//   - 0x08：src08 取常数 0（xorl %edi,%edi @0x4d108c），src08 字段被忽略；
//   - 0x20：src0c 是变量下标；
//   - 0x10：handler 从不测试，含义 UNKNOWN（对 op1 无影响）。
//
// op 的跳转表在 0x4d119c（12 项），0..11 = 赋值/加/减/乘/除/取模/与/或/
// 异或/取反/左移/算术右移；op>11 时原版弹错误框并把 VM 状态置 2。
// 注意 op 9（取反）只用 src0c，op 10/11 用 src0c 的低字节作移位量。
func opAssign(m *VM, in instr) Suspend {
	if !need(m, in, 12) {
		return Fault
	}
	b := in.body
	flags := b[0]
	dst := int32(le16(b[2:]))

	var a int32
	switch {
	case flags&0x02 != 0:
		a = m.vars.Get(int32(le32(b[4:])))
	case flags&0x08 != 0:
		a = 0
	default:
		a = int32(le32(b[4:]))
	}
	c := m.vars.Resolve(le32(b[8:]), flags&0x20 != 0)

	var r int32
	switch b[1] {
	case 0:
		r = c
	case 1:
		r = a + c
	case 2:
		r = a - c
	case 3:
		r = a * c
	case 4, 5:
		if c == 0 {
			// 原版是 x86 idiv，除数为 0 会 #DE 崩溃；VM 里改成 Fault。
			return m.faultf("opcode 1 @%d: 除以 0", in.off)
		}
		if b[1] == 4 {
			r = a / c
		} else {
			r = a % c
		}
	case 6:
		r = a & c
	case 7:
		r = a | c
	case 8:
		r = a ^ c
	case 9:
		r = ^c
	case 10:
		r = a << (uint32(c) & 31)
	case 11:
		r = a >> (uint32(c) & 31)
	default:
		return m.faultf("opcode 1 @%d: 未知运算 %d", in.off, b[1])
	}
	m.vars.Set(dst, r)
	return Continue
}

// opFlagSet/opFlagClear 是 opcode 2/3，ママトモ 未使用。
//
// 结构没有样本可依：保守支持两种常见布局，按长度区分——
// flags u8 + index u16 + mask u32（置位/清位），或 flags u8 + index u16
// （置 1/清 0）。若都不满足则 Fault。
func opFlagSet(m *VM, in instr) Suspend   { return flagUpdate(m, in, true) }
func opFlagClear(m *VM, in instr) Suspend { return flagUpdate(m, in, false) }

func flagUpdate(m *VM, in instr, set bool) Suspend {
	b := in.body
	if len(b) >= 7 {
		idx := int32(le16(b[1:]))
		mask := lei32(b[3:])
		v := m.vars.Get(idx)
		if set {
			v |= mask
		} else {
			v &^= mask
		}
		m.vars.Set(idx, v)
		return Continue
	}
	if len(b) >= 3 {
		idx := int32(le16(b[1:]))
		if set {
			m.vars.Set(idx, 1)
		} else {
			m.vars.Set(idx, 0)
		}
		return Continue
	}
	return m.faultf("opcode %d @%d: body 过短", in.op, in.off)
}

// opEnd 是 opcode 4：脚本结束。
func opEnd(m *VM, in instr) Suspend { return End }

// opWait is opcode 5: u8 flags + u16 value (+ u16 extra when flags&0x10).
//
// Verified @0x4d11d0. flags selects the wait type, in priority order
// (@0x4d1311..@0x4d144d): 0x40 -> 1; else 0x80 -> 3; else 0x20 -> 4; else
// 0x10 -> 5 and the u16 at body[3] is an extra argument (@0x4d1431); else 2.
// value (body[1], @0x4d146b) is a variable index when flags&0x02, otherwise
// an immediate. WaitCmd cannot carry the extra field without changing the
// Host contract; it is documented in SEMANTICS.md.
func opWait(m *VM, in instr) Suspend {
	if !need(m, in, 3) {
		return Fault
	}
	return m.host.Wait(WaitCmd{Flags: in.body[0], Value: le16(in.body[1:])})
}

// opLayer is opcode 6: i32 patternEntry, i32 auxEntry, u8 flags, payload.
//
// Verified @0x4d2800: 0x4d2948 pushes body[0..3], 0x4d295b pushes body[4..7],
// 0x4d298e reads body[8] as flags. Payload is a union interpreted by the
// presentation layer according to flags.
func opLayer(m *VM, in instr) Suspend {
	// 早期图层记录在模式号后直接带过渡数据，尚无 AuxEntry。
	if m.script != nil && m.script.CompactLayers && len(in.body) >= 5 {
		return m.host.Layer(LayerCmd{PatternEntry: lei32(in.body), AuxEntry: -1, Flags: in.body[4], Payload: in.body[5:]})
	}
	if !need(m, in, 9) {
		return Fault
	}
	b := in.body
	return m.host.Layer(LayerCmd{
		PatternEntry: lei32(b[0:]),
		AuxEntry:     lei32(b[4:]),
		Flags:        b[8],
		Payload:      b[9:],
	})
}

// readTextCmd 解析 LINK 各版本的 TextCmd（opcode 7 的 body，opcode 8 的后半）。
func readTextCmd(b []byte) TextCmd {
	var cmd TextCmd
	cmd.Command = lei32(b[0:])
	cmd.PatternEntry = lei32(b[4:])
	cmd.MessageResource = lei32(b[8:])
	for i := range cmd.ResourceSlots {
		// The 32-byte record has four resource slots. Never consume the
		// trailing sequence as a resource or substitute resource ID zero.
		cmd.ResourceSlots[i] = -1
		if 12+4*i < len(b)-4 {
			cmd.ResourceSlots[i] = lei32(b[12+4*i:])
		}
	}
	// Command and resource IDs are stable. The sequence number follows
	// zero, one or two edition-specific words, including on menu records.
	if len(b) >= 44 {
		cmd.Reserved = lei32(b[36:])
	}
	cmd.MessageSequence = lei32(b[len(b)-4:])
	return cmd
}

// DecodeText and DecodeMenu also serve native resume points, which name an
// instruction in the script rather than serializing the pending VM command.
func DecodeText(body []byte) (TextCmd, bool) {
	if len(body) != 16 && len(body) != 20 && len(body) != 28 && len(body) != 32 && len(body) != 40 && len(body) != 44 && len(body) != 48 {
		return TextCmd{}, false
	}
	return readTextCmd(body), true
}

func DecodeMenu(body []byte) (MenuCmd, bool) {
	if len(body) < 2 || len(body) < 2+4*int(body[1])+16 {
		return MenuCmd{}, false
	}
	count := int(body[1])
	cmd := MenuCmd{Mode: int8(body[0]), Count: body[1], Choice: make([]int32, count)}
	for i := range cmd.Choice {
		cmd.Choice[i] = lei32(body[2+4*i:])
	}
	var ok bool
	cmd.TextCmd, ok = DecodeText(body[2+4*count:])
	return cmd, ok
}

// opText is opcode 7: TextCmd.
//
// Verified @0x4d1e50: Command (body[0]) is stored to global params+0x60
// (@0x4d1fef), PatternEntry (body[4]) goes to 0x4cb030 (@0x4d202d),
// MessageResource (body[8]) goes to 0x4d59e0 (@0x4d205a) and the
// ResourceSlots at body[12..] are consumed one by one by 0x4d6640/0x4d62a0
// (@0x4d2146/@0x4d2323). Reserved (36) and MessageSequence (40) are UNKNOWN
// at handler level.
func opText(m *VM, in instr) Suspend {
	cmd, ok := DecodeText(in.body)
	if !ok {
		return m.faultf("opcode 7 @%d: incomplete TextCmd", in.off)
	}
	return m.host.Text(cmd)
}

// opMenu is opcode 8: i8 mode, u8 count, i32[count] choice, TextCmd.
//
// Verified @0x4ceda0: count = body[1] (@0x4ceec9); the TextCmd starts at
// body[2+4*count] and its Command/PatternEntry/MessageResource/Slots are
// consumed at 0x6/0xa/0xe/0x12 + 4*count (@0x4ceecd..@0x4cf276).
// The handler itself never writes variable space: the chosen index is
// written by the menu flow and later observed through opcode 13's lhs
// write-back. Choose() reproduces that with MenuResultVar.
func opMenu(m *VM, in instr) Suspend {
	cmd, ok := DecodeMenu(in.body)
	if !ok {
		return m.faultf("opcode 8 @%d: incomplete MenuCmd", in.off)
	}

	s := m.host.Menu(cmd)
	if s == WaitMenu {
		m.pendingMenu = cmd
		m.menuPending = true
	}
	return s
}

// opSound is opcode 9: i8 flags + u32 id (5 bytes).
//
// Verified @0x4d1520: 0x4d164a movsbl 0x4(%eax) -> flags (signed byte),
// 0x4d1653 movl 0x5(%eax) -> id. Host.Sound receives flags as extra so the
// audio layer can interpret the channel/type.
func opSound(m *VM, in instr) Suspend {
	if !need(m, in, 5) {
		return Fault
	}
	m.host.Sound(int32(le32(in.body[1:])), int32(in.body[0]))
	return Continue
}

// opBgm 是 opcode 10：i32 track（-1 表示停止）。
func opBgm(m *VM, in instr) Suspend {
	if !need(m, in, 4) {
		return Fault
	}
	m.host.Bgm(lei32(in.body))
	return Continue
}

// opJump 是 opcode 11：u32 目标（.scr 文件内绝对偏移）。
func opJump(m *VM, in instr) Suspend {
	if !need(m, in, 4) {
		return Fault
	}
	target, ok := m.codeTarget(in, le32(in.body))
	if !ok {
		return Fault
	}
	m.pc = target
	return Continue
}

// opFileJump is opcode 12: u8 flags + u32 file, optional u32 entry.
//
// Verified on Start.exe @0x4cdd90:
//   - file (body[1]): flags&0x02 -> var[file] (@0x4cdec2); else flags&0x04 ->
//     immediate (@0x4cdeec); otherwise an error path (@0x4ce137).
//   - flags&0x80 pushes the current file/PC onto a return vector and copies
//     the global +0x24 to +0x28 (@0x4cdf07/@0x4cdf29). The Go VM does not
//     model that vector: the cross-file call stack covers opcode 16/17.
//   - entry (body[5]) is only read when flags&0x10 (@0x4cdf46):
//     flags&0x20 -> immediate (@0x4cdf76); else flags&0x40 -> var[entry]
//     (@0x4cdfcb); otherwise entry = file value (@0x4cdfd4).
func opFileJump(m *VM, in instr) Suspend {
	if !need(m, in, 5) {
		return Fault
	}
	b := in.body
	flags := b[0]
	var file int32
	switch {
	case flags&0x02 != 0:
		file = m.vars.Get(int32(le32(b[1:])))
	case flags&0x04 != 0:
		file = int32(le32(b[1:]))
	default:
		return m.faultf("opcode 12 @%d: flags 0x%02x 没有文件操作数", in.off, flags)
	}
	entry := -1
	if flags&0x10 != 0 {
		if len(b) < 9 {
			return m.faultf("opcode 12 @%d: flags 0x%02x 需要入口字段", in.off, flags)
		}
		raw := int(le32(b[5:]))
		switch {
		case flags&0x20 != 0:
			entry = raw
		case flags&0x40 != 0:
			entry = int(m.vars.Get(int32(raw)))
		default:
			entry = int(file)
		}
	}
	return m.enterFile(file, entry, true)
}

// opCompare is opcode 13: u8 flags, u8 mode, u16 lhs, u32 rhs, u32 extra.
//
// The comparison is between rhs (left) and extra (right); lhs is only the
// destination variable that receives the 0/1 result (sub_4c8220 @0x4cd846).
// Evidence: @0x4cd7c9 cmpl %ecx,-0x10(%ebp) with ecx=extra, then sete/setne/
// setl/setle/setg/setge or the "both nonzero"/"either nonzero" tests for
// mode 6/7 (jump table 0x4cd8a8).
//
// flags: 0x02 -> rhs is a variable index, 0x20 -> extra is a variable index
// (@0x4cd74f / @0x4cd782). mode > 7 raises an error box and sets VM state 2.
func opCompare(m *VM, in instr) Suspend {
	if !need(m, in, 12) {
		return Fault
	}
	b := in.body
	lhs := int32(le16(b[2:]))
	rhs := m.vars.Resolve(le32(b[4:]), b[0]&0x02 != 0)
	extra := m.vars.Resolve(le32(b[8:]), b[0]&0x20 != 0)

	var r bool
	switch b[1] {
	case 0:
		r = rhs == extra
	case 1:
		r = rhs != extra
	case 2:
		r = rhs < extra
	case 3:
		r = rhs <= extra
	case 4:
		r = rhs > extra
	case 5:
		r = rhs >= extra
	case 6:
		r = rhs != 0 && extra != 0
	case 7:
		r = rhs != 0 || extra != 0
	default:
		return m.faultf("opcode 13 @%d: 未知比较方式 %d", in.off, b[1])
	}
	m.vars.Set(lhs, bool32(r))
	return Continue
}

func bool32(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

// opIfTrue/opIfFalse 是 opcode 14/15：u8 flags, u16 value, u32 target。
//
// flags&2 → value 是变量下标（实测全部为 2）。条件为真时跳 target，
// 否则顺序执行；opcode 15 的条件取反。
func opIfTrue(m *VM, in instr) Suspend  { return branch(m, in, true) }
func opIfFalse(m *VM, in instr) Suspend { return branch(m, in, false) }

func branch(m *VM, in instr, whenTrue bool) Suspend {
	if !need(m, in, 7) {
		return Fault
	}
	b := in.body
	var v int32
	if b[0]&2 != 0 {
		v = m.vars.Get(int32(le16(b[1:])))
	} else {
		v = int32(le16(b[1:]))
	}
	cond := v != 0
	if cond == whenTrue {
		target, ok := m.codeTarget(in, le32(b[3:]))
		if !ok {
			return Fault
		}
		m.pc = target
	}
	return Continue
}

// opCallFile 是 opcode 16：跨文件调用（ママトモ 未使用）。
//
// 结构保守地沿用 opcode 12：u8 flags + u32 file [+ u32 入口 PC]。
func opCallFile(m *VM, in instr) Suspend {
	if !need(m, in, 5) {
		return Fault
	}
	b := in.body
	file := int32(le32(b[1:]))
	if b[0]&2 != 0 && b[0]&(4|0x40) == 0 {
		file = m.vars.Get(file)
	}
	entry := -1
	if len(b) >= 9 {
		entry = int(le32(b[5:]))
	}
	m.cstack = append(m.cstack, CStackFrame{FileID: m.fileID, ReturnPC: m.pc})
	if s := m.enterFile(file, entry, true); s != Continue {
		m.cstack = m.cstack[:len(m.cstack)-1]
		return s
	}
	return Continue
}

// opReturnFile 是 opcode 17：从跨文件调用返回。
func opReturnFile(m *VM, in instr) Suspend {
	if len(m.cstack) == 0 {
		return m.faultf("opcode 17 @%d: 跨文件调用栈为空", in.off)
	}
	f := m.cstack[len(m.cstack)-1]
	m.cstack = m.cstack[:len(m.cstack)-1]
	return m.enterFile(f.FileID, f.ReturnPC, false)
}

// opCallLocal 是 opcode 18：同文件调用，u32 目标（文件内绝对偏移）。
func opCallLocal(m *VM, in instr) Suspend {
	if !need(m, in, 4) {
		return Fault
	}
	target, ok := m.codeTarget(in, le32(in.body))
	if !ok {
		return Fault
	}
	m.retvec = append(m.retvec, m.pc)
	m.pc = target
	return Continue
}

// opReturnLocal 是 opcode 19：从同文件调用返回。
func opReturnLocal(m *VM, in instr) Suspend {
	if len(m.retvec) == 0 {
		return m.faultf("opcode 19 @%d: 返回栈为空", in.off)
	}
	m.pc = m.retvec[len(m.retvec)-1]
	m.retvec = m.retvec[:len(m.retvec)-1]
	return Continue
}

// opProgram is opcode 20: u8 flags + u16 sub.
//
// Verified @0x4cfb30: flags&0x02 -> sub = var[u16] (@0x4cfc82); else
// flags&0x01 -> sub = u16 immediate (@0x4cfca6); otherwise an error path.
// sub is checked against 0x17 and dispatched through a 23-entry jump table
// at 0x4d0834.
//
// The original prog_result is not a fixed variable: subcommands look the
// variable up by name (e.g. string 0x5ae1bc), so the exact slot is a
// run-time property. Host.Program returns the value and the VM keeps it in
// progResult.
func opProgram(m *VM, in instr) Suspend {
	if !need(m, in, 3) {
		return Fault
	}
	b := in.body
	var sub int32
	switch {
	case b[0]&0x02 != 0:
		sub = m.vars.Get(int32(le16(b[1:])))
	case b[0]&0x01 != 0:
		sub = int32(le16(b[1:]))
	default:
		return m.faultf("opcode 20 @%d: flags 0x%02x 没有子命令", in.off, b[0])
	}
	if sub < 0 || sub > 0x17 {
		return m.faultf("opcode 20 @%d: 子命令 %d 超出 0..23", in.off, sub)
	}
	m.progResult = m.host.Program(sub)
	if host, ok := m.host.(ProgramWaitHost); ok {
		return host.ProgramWait(sub)
	}
	return Continue
}

// opTitle 是 opcode 21：u8 flags + Shift-JIS 标题文本。
//
// 文本不是 message 索引，必须内嵌解码；字节样本（83 51 81 5b …）是标准的
// Shift-JIS。
func opTitle(m *VM, in instr) Suspend {
	if !need(m, in, 1) {
		return Fault
	}
	raw := in.body[1:]
	text, err := japanese.ShiftJIS.NewDecoder().String(string(raw))
	if err != nil {
		text = string(raw)
	}
	m.host.Title(text)
	return Continue
}

// opScene 是 opcode 22：u16 scene 下标。
func opScene(m *VM, in instr) Suspend {
	if !need(m, in, 2) {
		return Fault
	}
	return m.host.Scene(int32(le16(in.body)))
}

// opDateWindow 是 opcode 23（ママトモ 未使用）。
//
// Host 接口没有日期窗口的操作（只有 DateReset），按约定不能改 Host，
// 所以这里只做保守解码：什么都不做，PC 正常前进。
func opDateWindow(m *VM, in instr) Suspend { return Continue }

// opDateReset 是 opcode 24：无 body。
func opDateReset(m *VM, in instr) Suspend {
	m.host.DateReset()
	return Continue
}

// opSave 是 opcode 25：i32 槽位。
func opSave(m *VM, in instr) Suspend {
	if !need(m, in, 4) {
		return Fault
	}
	return m.host.Save(lei32(in.body))
}

// opFollow is opcode 26: u8 flags + u32 target.
//
// Verified @0x4ce3e0: flags&0x02 -> target = var[dword] (@0x4ce511); else
// flags&0x04 -> immediate (@0x4ce557). The original treats target as a
// global follow-entry id: it looks the entry up, writes the script id and
// state into name-resolved variables (strings 0x5b391c/0x5b392c/0x5b3910)
// and calls 0x4d3c90 to jump; a missing entry shows an error box
// (@0x4ce704, string 0x5b5f38). Go only records the target: the entry table
// belongs to the session layer.
func opFollow(m *VM, in instr) Suspend {
	if !need(m, in, 5) {
		return Fault
	}
	raw := le32(in.body[1:])
	if in.body[0]&2 != 0 {
		m.followTarget = uint32(m.vars.Get(int32(raw)))
	} else {
		m.followTarget = raw
	}
	// Native slot variables retain the caller and its file-relative return
	// address. game_end == 3 identifies a running follow event.
	m.vars.Set(8, m.fileID)
	m.vars.Set(9, int32(m.pc+m.base))
	m.vars.Set(7, 3)
	return m.enterFile(int32(m.followTarget), -1, false)
}

// opVoice 是 opcode 27（ママトモ 未使用）：按 opcode 9 的结构保守处理，
// u8 flags + u32 id，交给 Host.Sound 的 extra 参数区分语音。
func opVoice(m *VM, in instr) Suspend {
	// Early LINK scripts end a sound sequence with just the zero flag.
	// There is no file ID at this boundary: the next bytes are a new opcode.
	if len(in.body) == 1 && in.body[0] == 0 {
		return Continue
	}
	if !need(m, in, 5) {
		return Fault
	}
	m.host.Sound(int32(le32(in.body[1:])), int32(in.body[0]))
	return Continue
}

// opNop 是 opcode 28。
func opNop(m *VM, in instr) Suspend { return Continue }

// codeTarget 把字节码里的 u32 目标换算成 Code 下标。
//
// 目标是「整个 .scr 文件」内的绝对偏移，不是 Code 内偏移：185 个脚本里
// opcode 11/14/15/18 的全部目标减去 CodeBase 后都落在指令边界上，不减则
// 超过一半落在指令中间。[SAVE] 表也是同一套偏移。
func (m *VM) codeTarget(in instr, raw uint32) (int, bool) {
	if m.script != nil {
		if t, ok := m.script.CodeOffset(raw); ok {
			return t, true
		}
	} else if int(raw) <= len(m.code) {
		return int(raw), true
	}
	m.faultf("opcode %d @%d: 目标 %d 无法换算（base %d, code %d）", in.op, in.off, raw, m.base, len(m.code))
	return 0, false
}

// isBoundary 判断 off 是否是合法指令边界（含代码末尾）。
func (m *VM) isBoundary(off int) bool {
	if off == len(m.code) {
		return true
	}
	for p := 0; p+4 <= len(m.code); {
		if p == off {
			return true
		}
		ln := int(le16(m.code[p+2:]))
		if ln < 4 || p+ln > len(m.code) {
			return false
		}
		p += ln
	}
	return false
}

// resolveEntry 解析跨文件入口字段。
//
// 先按文件偏移（其它内嵌 PC 的编码方式）换算；不成立再按 Code 内偏移试；
// 都不成立则从 0 开始。入口字段只有一个样本（初期設定 opcode 12 的 4），
// 两种解释都不落在指令边界上，因此保留这个保守回退而不是 Fault。
func (m *VM) resolveEntry(raw int) int {
	if raw < 0 {
		return 0
	}
	if m.script != nil {
		if t, ok := m.script.CodeOffset(uint32(raw)); ok && m.isBoundary(t) {
			return t
		}
	}
	if raw <= len(m.code) && m.isBoundary(raw) {
		return raw
	}
	return 0
}

// enterFile 切换脚本。entry 是 Code 内偏移（-1 表示沿用/从 0 开始）；
// rawEntry 为真时 entry 是字节码里的原始字段，先经 resolveEntry 解析。
func (m *VM) enterFile(fileID int32, entry int, rawEntry bool) Suspend {
	same := fileID == m.fileID
	if !same {
		if m.Loader == nil {
			return m.faultf("跳到文件 %d 需要 Loader", fileID)
		}
		s, err := m.Loader(fileID)
		if err != nil {
			return m.faultf("加载文件 %d: %v", fileID, err)
		}
		if s == nil {
			return m.faultf("加载文件 %d: nil script", fileID)
		}
		m.script = s
		m.code = s.Code
		m.base = s.CodeBase()
		m.fileID = fileID
		m.pc = 0
	}
	if entry >= 0 {
		if rawEntry {
			entry = m.resolveEntry(entry)
		}
		if entry > len(m.code) {
			return m.faultf("文件 %d 入口 PC %d 超出 code %d", fileID, entry, len(m.code))
		}
		m.pc = entry
	}
	// 上一个文件的 End/Fault 不能带进新文件：Run 开头会直接返回旧状态。
	m.suspend = Continue
	return Continue
}
