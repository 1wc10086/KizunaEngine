// input.rs 全套。FVP 键码域（照 input.rs 头注释与 input_manager.rs 的 KeyCode 枚举）：
// Shift=0 Ctrl=1 LeftClick=2(虚拟) RightClick=3(虚拟) MouseLeft=4 MouseRight=5
// Esc=6 Enter=7 Space=8 Up=9 Down=10 Left=11 Right=12 F1=13..F12=24 Tab=25。
// 边沿状态（Down/Up/Repeat/Wheel）是位掩码（1<<键码 的并集），由 session 在
// Pointer/PressKey/Wheel 时经 Note* 写入 World 镜像，帧末 NoteFrameEnd 清除。
package syscall

import (
	"kizuna/enginego/brand/fvp/script"
)

// 键码常量（逐条照 input_manager.rs 的 KeyCode 枚举；位图口径 bit=1<<键码）。
const (
	KeyShift      int32 = 0
	KeyCtrl       int32 = 1
	KeyLeftClick  int32 = 2
	KeyRightClick int32 = 3
	KeyMouseLeft  int32 = 4
	KeyMouseRight int32 = 5
	KeyEsc        int32 = 6
	KeyEnter      int32 = 7
	KeySpace      int32 = 8
	KeyUp         int32 = 9
	KeyDown       int32 = 10
	KeyLeft       int32 = 11
	KeyRight      int32 = 12
	KeyF1         int32 = 13
	KeyF2         int32 = 14
	KeyF3         int32 = 15
	KeyF4         int32 = 16
	KeyF5         int32 = 17
	KeyF6         int32 = 18
	KeyF7         int32 = 19
	KeyF8         int32 = 20
	KeyF9         int32 = 21
	KeyF10        int32 = 22
	KeyF11        int32 = 23
	KeyF12        int32 = 24
	KeyTab        int32 = 25
)

// keyMask 键码 → 位。FVP 键码最大 25，落在 int32 正区间（Rust 用 u32，值域一致）。
func keyMask(code int32) int32 {
	if code < 0 || code >= 31 {
		return 0
	}
	return 1 << uint(code)
}

// syncVirtualMask 由按住集合重算虚拟左/右键位（Rust apply_virtual_click_state：
// MouseLeft 或 Enter 置 LeftClick(2)，MouseRight 置 RightClick(3)）。
func (w *World) syncVirtualMask() {
	if w.pressedCodes[KeyMouseLeft] || w.pressedCodes[KeyEnter] {
		w.StateMask |= keyMask(KeyLeftClick)
	} else {
		w.StateMask &^= keyMask(KeyLeftClick)
	}
	if w.pressedCodes[KeyMouseRight] {
		w.StateMask |= keyMask(KeyRightClick)
	} else {
		w.StateMask &^= keyMask(KeyRightClick)
	}
}

// NoteMouseMove session 投递鼠标位时同步镜像（Pointer 无按下边沿时仅移动）。
func (w *World) NoteMouseMove(x, y int32) {
	w.MouseX, w.MouseY = x, y
	if w.Input != nil {
		w.Input.SetMouse(x, y)
	}
}

// Mouse click events use virtual left/right codes. Each game chooses whether
// to queue them on press or release, independently of the sampled key bits.
func (w *World) NotePress(code int32) {
	if w.pressedCodes == nil {
		w.pressedCodes = make(map[int32]bool)
	}
	before := w.StateMask
	held := w.pressedCodes[code]
	bit := keyMask(code)
	if !held {
		w.DownKey |= bit
	}
	w.pressedCodes[code] = true
	w.StateMask |= bit
	w.syncVirtualMask()
	w.DownKey |= (w.StateMask &^ before) & (keyMask(KeyLeftClick) | keyMask(KeyRightClick))

	switch code {
	case KeyMouseLeft, KeyMouseRight:
		if w.ClickSim {
			w.queueClick(code)
		}
	default:
		w.RepeatKey |= bit
		if !held && code >= KeyLeftClick {
			w.queueInput(inputEvent{Code: code})
		}
	}
}

func (w *World) NoteRelease(code int32) {
	before := w.StateMask
	bit := keyMask(code)
	w.UpKey |= before & bit
	delete(w.pressedCodes, code)
	w.StateMask &^= bit
	w.syncVirtualMask()
	w.UpKey |= (before &^ w.StateMask) & (keyMask(KeyLeftClick) | keyMask(KeyRightClick))
	if !w.ClickSim && (code == KeyMouseLeft || code == KeyMouseRight) {
		w.queueClick(code)
	}
}

// CancelMouse releases the button state after a platform gesture cancellation.
// An interrupted gesture should not enqueue a completed click.
func (w *World) CancelMouse() {
	clickOnPress := w.ClickSim
	w.ClickSim = true
	w.NoteRelease(KeyMouseLeft)
	w.NoteRelease(KeyMouseRight)
	w.ClickSim = clickOnPress
}

func (w *World) queueClick(code int32) {
	event := inputEvent{Code: KeyLeftClick, X: w.MouseX, Y: w.MouseY}
	if code == KeyMouseRight {
		event.Code = KeyRightClick
	}
	w.queueInput(event)
}

func (w *World) queueInput(event inputEvent) {
	// rfvp's 64-slot ring reserves one slot to distinguish full from empty.
	if len(w.eventQueue) < 63 {
		w.eventQueue = append(w.eventQueue, event)
	}
}

// NoteFrameEnd 帧末清边沿：Down/Up/Repeat/Wheel 与 ControlPulse（下一帧重新置位）。
// 保持按下集合与状态位（长按状态跨帧有效）。session 在每帧 Run 末尾调用。
// ClickSim 是 InputSetClick 存的 click 模式（Rust set_click 持久到下次赋值），不在帧末清。
func (w *World) NoteFrameEnd() {
	w.DownKey = 0
	w.UpKey = 0
	w.RepeatKey = 0
	w.WheelAccum = 0
	w.ControlPulse = false
}

// InputFlash() —— Rust input_flash 调 set_flash()（input_manager.rs:185-205）：原子清
// 状态/边沿/repeat/事件队列（滚轮与 ControlMask/Pulse 标志保留）。镜像层同源清空，
// 否则 World 里的旧边沿会在下一帧被脚本重新读到。
func InputFlash(w *World, _ []script.Value) script.Value {
	if w.Input != nil {
		w.Input.Flash()
	}
	w.DownKey, w.UpKey, w.RepeatKey, w.StateMask = 0, 0, 0, 0
	w.pressedCodes = nil
	w.eventQueue = nil
	return script.NilValue()
}

// InputGetCursIn() → True/Nil。
func InputGetCursIn(w *World, _ []script.Value) script.Value {
	return trueOrNil(w.CursorIn)
}

// InputGetCursX/Y() → Int（镜像与 InputState 同步，优先镜像）。
func InputGetCursX(w *World, _ []script.Value) script.Value {
	return script.IntValue(w.MouseX)
}

func InputGetCursY(w *World, _ []script.Value) script.Value {
	return script.IntValue(w.MouseY)
}

// InputGetDown() → 本帧按下位掩码 Int（无则 0）。Rust 返回 input_down（1<<键码 的并集，
// input_manager.rs get_input_down:225-227），不是单个键码；资源层 DownBits 即该快照，
// 镜像位并入以兼容尚未 BeginFrame 的直接调用。
func InputGetDown(w *World, _ []script.Value) script.Value {
	mask := w.DownKey
	if w.Input != nil {
		mask |= int32(w.Input.DownBits)
	}
	return script.IntValue(mask)
}

// InputGetUp() → 本帧抬起位掩码 Int（同上，资源层 UpBits）。
func InputGetUp(w *World, _ []script.Value) script.Value {
	mask := w.UpKey
	if w.Input != nil {
		mask |= int32(w.Input.UpBits)
	}
	return script.IntValue(mask)
}

// InputGetRepeat() → 本帧重复按下位掩码 Int（每帧在 BeginFrame 处更新，照 Rust 注释）。
func InputGetRepeat(w *World, _ []script.Value) script.Value {
	mask := w.RepeatKey
	if w.Input != nil {
		mask |= int32(w.Input.RepeatBits)
	}
	return script.IntValue(mask)
}

// InputGetState() → 按键状态位掩码 Int（bit=1<<键码）。资源层 StateBits 已在 BeginFrame
// 补齐虚拟 LeftClick/RightClick 位（input_manager.rs:564-590）；镜像位并入后再按
// ControlMask 剔除 Ctrl 位（550-553,575-577），两条来源都保持同一语义。
func InputGetState(w *World, _ []script.Value) script.Value {
	mask := w.StateMask
	if w.Input != nil {
		mask |= int32(w.Input.StateBits)
	}
	if w.ControlMasked {
		mask &^= keyMask(KeyCtrl)
	}
	return script.IntValue(mask)
}

// InputGetWheel() → 本帧滚轮累积 Int（帧末清零）。
func InputGetWheel(w *World, _ []script.Value) script.Value {
	return script.IntValue(w.WheelAccum)
}

// InputGetEvent() → 队列首事件 Table{0:键码, 1:x, 2:y}，无事件返回 Nil。
// Table 用导出字段字面量构造（Entries/Count），不依赖 NewTable 的返回形态。
func InputGetEvent(w *World, _ []script.Value) script.Value {
	if len(w.eventQueue) == 0 {
		return script.NilValue()
	}
	ev := w.eventQueue[0]
	w.eventQueue = w.eventQueue[1:]
	if w.Input != nil {
		_, _ = w.Input.PopEvent() // 顺带排空资源队列（其事件由 Press/Release 产生，与镜像粗同步）
	}
	table := script.NewTable()
	table.Insert(0, script.IntValue(ev.Code))
	table.Insert(1, script.IntValue(ev.X))
	table.Insert(2, script.IntValue(ev.Y))
	return script.TableValue(table)
}

// InputSetClick(clicked)：仅 Int 0/1 生效（IDA 口径），只存 click 模式供 Press/Release
// 决定事件入队时机（input.rs:76-84；input_manager.rs set_click:268-271），不合成按键。
func InputSetClick(w *World, args []script.Value) script.Value {
	v, ok := argInt(args, 0)
	if !ok || (v != 0 && v != 1) {
		return script.NilValue()
	}
	w.ClickSim = v == 1
	if w.Input != nil {
		w.Input.ClickMode = v
	}
	return script.NilValue()
}

// ControlPulse() —— AVG 跳过模式脉冲：文本更新先观察到它（本帧有效），motion 更新后消费。
// 镜像与资源 InputState 同时置位，session 据此向文本/motion 传负 elapsed（anzu_scene.rs:47-70）。
func ControlPulse(w *World, _ []script.Value) script.Value {
	w.ControlPulse = true
	if w.Input != nil {
		w.Input.SetControlPulse()
	}
	return script.NilValue()
}

// ControlMask(mask) —— masked = 参数类型非 Nil（Nil 启用 Ctrl、非 Nil 屏蔽 Ctrl/Shift，照 Rust）。
// 资源 InputState 在 BeginFrame 按此剔除 Ctrl 位（input_manager.rs:550-553,575-577），镜像同步。
func ControlMask(w *World, args []script.Value) script.Value {
	w.ControlMasked = argNonNil(args, 0)
	if w.Input != nil {
		w.Input.ControlMasked = w.ControlMasked
	}
	return script.NilValue()
}
