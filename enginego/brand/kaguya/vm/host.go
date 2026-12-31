package vm

// Host 是 VM 请求宿主执行副作用的唯一通道。
//
// 为什么把「画图/放音/存盘」全部外置：VM 只负责字节码语义（变量、跳转、
// 调用栈），画面与声音属于 Kizuna 的呈现层。这样 VM 可以在没有 GPU、
// 没有音频设备的单元测试里完整跑剧情分支。
//
// 每个处理方法返回 Suspend 告诉 VM 下一步：
//   - Continue：立即继续执行；
//   - Yield：本 tick 到此为止（例如等待、逐字显示）；
//   - WaitInput/WaitMenu：等到宿主 Advance/Choose。
type Host interface {
	// Text 是 opcode 7。Command 索引 message.dat 的 Commands 表。
	Text(cmd TextCmd) Suspend
	// Menu 是 opcode 8，Choices 是 message.dat Choices 的下标。
	Menu(cmd MenuCmd) Suspend
	// Layer 是 opcode 6（Pattern 图层更新）。
	Layer(cmd LayerCmd) Suspend
	// Sound 是 opcode 9（SE/语音槽），Bgm 是 opcode 10。
	Sound(id int32, extra int32)
	Bgm(track int32)
	// Program 是 opcode 20 的子命令；返回值写入 prog_result。
	Program(sub int32) int32
	// Save 是 opcode 25；实际槽位入口来自 .scr 的 [SAVE] 表。
	Save(slot int32) Suspend
	// Scene 是 opcode 22，DateReset 是 opcode 24。
	Scene(index int32) Suspend
	DateReset()
	// Title 是 opcode 21 的内嵌标题文本（不是 message 索引）。
	Title(text string)
	// Wait 是 opcode 5；返回 false 表示本 tick 继续，true 表示挂起。
	Wait(cmd WaitCmd) Suspend
}

// ProgramWaitHost lets an interactive program suspend at the next instruction.
type ProgramWaitHost interface {
	ProgramWait(sub int32) Suspend
}

// TextCmd 是 opcode 7 的 body（v5.3 实测 44 字节）。
type TextCmd struct {
	Command         int32
	PatternEntry    int32
	MessageResource int32
	ResourceSlots   [6]int32
	Reserved        int32
	MessageSequence int32
}

// MenuCmd 是 opcode 8 的 body：选项列表 + 与 TextCmd 共用的显示字段。
type MenuCmd struct {
	Mode   int8
	Count  uint8
	Choice []int32
	TextCmd
}

// LayerCmd 是 opcode 6 的 body。Payload 保留 flags 之后的原始字节，
// 由呈现层按 flags 解释（原版是同一个结构体的 union）。
type LayerCmd struct {
	PatternEntry int32
	AuxEntry     int32
	Flags        uint8
	Payload      []byte
}

// WaitCmd 是 opcode 5 的 body。
type WaitCmd struct {
	Flags uint8
	Value uint16
}
