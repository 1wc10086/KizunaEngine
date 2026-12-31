package rt

import "strings"

// 平台输入翻译(对应参考 yu-platform/input)。
//
// 边界:内核的输入状态机(`InputState` 的带符号帧计数器、INPUT/MOUSE 门控)
// 是平台无关的;本文件只回答"平台事件对应哪个引擎按钮"与"滚轮方向对应哪个
// 按钮名"。Flutter 侧把触摸/键盘的原始码交给这里,再由 InputState 计数。
//
// 键名一律以 **yu-rt 的按钮码 ABI 表**为准(见 data/button-code-abi.tsv);
// 表里没有的键显式返回空,不猜 —— 猜错会把一次按键变成另一个动作。

// PointerButton 是指针按键种类。
type PointerButton int

const (
	PointerLeft PointerButton = iota
	PointerMiddle
	PointerRight
	// PointerOther 是侧键/未知键:引擎 ABI 没有对应 `_MOUSE_*`,显式忽略。
	PointerOther
)

// PointerButtonFromIndex 把平台指针编号(0=左 1=中 2=右)翻成种类。
func PointerButtonFromIndex(index int) (PointerButton, bool) {
	switch index {
	case 0:
		return PointerLeft, true
	case 1:
		return PointerMiddle, true
	case 2:
		return PointerRight, true
	}
	return PointerOther, false
}

// Name 返回该按键的引擎按钮名;无对应返回空串。
func (b PointerButton) Name() string {
	switch b {
	case PointerLeft:
		return "MOUSE_L"
	case PointerMiddle:
		return "MOUSE_M"
	case PointerRight:
		return "MOUSE_R"
	}
	return ""
}

// MouseActivity 是会唤醒自动隐藏光标的鼠标输入类型。
type MouseActivity int

const (
	MouseMove MouseActivity = iota
	MouseClick
	MouseWheel
)

// MouseActivityReactive 报告 `MOUSE[MOVE/CLICK/WHEEL]` 是否允许该输入唤醒光标。
//
// 对应参考 yu-platform/input 的 mouse_activity_reactive：这三个开关只影响
// 「自动隐藏后是否重新显示光标」，不屏蔽计数器（引擎 FUN_0041a4b8 里它们
// 只出现在光标唤醒条件里）。
func MouseActivityReactive(settings InputSettings, activity MouseActivity) bool {
	switch activity {
	case MouseMove:
		return settings.MoveReactive
	case MouseClick:
		return settings.ClickReactive
	case MouseWheel:
		return settings.WheelReactive
	}
	return false
}

// CursorShape 是平台无关的光标形状（宿主映射到自己的 API）。
type CursorShape int

const (
	CursorDefault CursorShape = iota
	CursorText
	CursorWait
	CursorCrosshair
	CursorVerticalArrows
	CursorDiagonalDown
	CursorDiagonalUp
	CursorHorizontalArrows
	CursorFourWay
	CursorNotAllowed
	CursorHand
	CursorProgress
	CursorHelp
)

// CursorShapeFor 把 `MOUSE[CURSOR=0..13]` 映射成中性形状。
//
// 对应参考 yu-platform/input 的 cursor_shape 表（手册 system/mouse.html）。
// 越界回 Default：官方只接受 0..13（ApplyMouse 已 clamp，这里再兜一次，
// 因为宿主可能直接拿脚本变量原值来查）。
func CursorShapeFor(index int64) CursorShape {
	switch index {
	case 1:
		return CursorText
	case 2:
		return CursorWait
	case 3:
		return CursorCrosshair
	case 4:
		return CursorVerticalArrows
	case 5:
		return CursorDiagonalDown
	case 6:
		return CursorDiagonalUp
	case 7:
		return CursorHorizontalArrows
	case 8:
		return CursorVerticalArrows
	case 9:
		return CursorFourWay
	case 10:
		return CursorNotAllowed
	case 11:
		return CursorHand
	case 12:
		return CursorProgress
	case 13:
		return CursorHelp
	}
	return CursorDefault
}

// CursorClock 是光标自动隐藏所需的时间轴（毫秒，宿主单调时钟）。
type CursorClock struct {
	// NowMS 是当前时刻。
	NowMS uint64
	// LastKeyboardMS 是最近一次键盘输入时刻。
	LastKeyboardMS uint64
	// LastMouseMS 是最近一次鼠标输入时刻。
	LastMouseMS uint64
}

// CursorVisible 报告当前是否显示系统光标。
//
// MODE 0 常隐 / 2 常显；MODE 1 是"键盘输入后 TIME 毫秒隐藏，鼠标输入立即
// 重新显示"（手册 system/mouse.html 的「自動的に消える」）。参考实现的
// cursor_visible 与本函数逐分支同式。
//
// 为什么这条策略属于内核而不是 Flutter：TIME 的单位、MODE 的默认值、
// "键盘后才开始计时"都由 `MOUSE` 命令写入的工程值决定；宿主只该按布尔值
// 显示/隐藏，否则每个宿主会各写一套近似。
func CursorVisible(settings InputSettings, clock CursorClock) bool {
	switch settings.MouseMode {
	case 0:
		return false
	case 2:
		return true
	}
	if clock.LastKeyboardMS > clock.LastMouseMS {
		elapsed := uint64(0)
		if clock.NowMS > clock.LastKeyboardMS {
			elapsed = clock.NowMS - clock.LastKeyboardMS
		}
		timeout := settings.MouseTimeMS
		if timeout < 0 {
			timeout = 0
		}
		return elapsed < uint64(timeout)
	}
	return true
}

// CursorSettings 是宿主渲染光标所需的一切（形状 + 是否显示）。
//
// 自定义光标（MOUSE[CURSOR=0 + ID]）由单元（CursorID + CursorHotspot）另行
// 物化；这里只给形状与可见性，避免宿主把"形状编号"当成资产名。
func CursorSettings(settings InputSettings, clock CursorClock) (CursorShape, bool) {
	return CursorShapeFor(settings.Cursor), CursorVisible(settings, clock)
}

// WheelButton 把滚轮增量翻成引擎按钮名(`_MOUSE_U/_MOUSE_D`)。
// deltaY > 0(向上滚) = MOUSE_U,< 0 = MOUSE_D;等于 0 返回空。
func WheelButton(deltaY float64) string {
	if deltaY > 0 {
		return "MOUSE_U"
	}
	if deltaY < 0 {
		return "MOUSE_D"
	}
	return ""
}

// KeyButton 把平台的物理键码翻成引擎按钮名。
//
// 同时接受 winit `KeyCode` 的 debug 名(`KeyA`/`Digit1`/`Numpad1`/`Enter`)
// 与 Flutter 侧常见的 `KeyboardEvent.code`(两者命名一致)。差异只在大小写,
// 统一转成 ABI 表的大写形式。未知键返回空串——**必须查 ABI 表**：表外名字
// （例如 Flutter 送来 `KeyMuhenkan`）若被猜成某个相近键，一次按键就会变成
// 另一个脚本动作。
func KeyButton(physicalCode string) string {
	code := strings.TrimSpace(physicalCode)
	if code == "" {
		return ""
	}
	suffix, ok := keyButtonSuffix(code)
	if !ok {
		return ""
	}
	// ABI 表是"引擎认哪些键"的唯一事实来源（表里的基名不带 `KEY_` 前缀）。
	if _, known := buttonABIMap[suffix]; !known {
		return ""
	}
	// 与参考 `key_button` 同形：对外一律带 `KEY_` 前缀，InputState.Press 与
	// `_KEY_*` 系统变量用同一套名字（`KEY_A`、`KEY_NUM1`、`KEY_ENTER`）。
	return "KEY_" + suffix
}

// keyButtonSuffix 只做平台码 → ABI 基名的翻译（不含表检查）。
func keyButtonSuffix(code string) (string, bool) {
	if rest, ok := trimPrefix(code, "Key"); ok && len(rest) == 1 && isUpperASCII(rest[0]) {
		return rest, true
	}
	if rest, ok := trimPrefix(code, "Digit"); ok && len(rest) == 1 && rest[0] >= '0' && rest[0] <= '9' {
		return rest, true
	}
	if rest, ok := trimPrefix(code, "Numpad"); ok && rest != "" {
		return "NUM" + strings.ToUpper(rest), true
	}
	if n := namedKeyButton(code); n != "" {
		return n, true
	}
	// F1..F24:ABI 表里 F1..F19 有独立条目,更靠后的按 F<n> 原样大写查表。
	if len(code) >= 2 && (code[0] == 'F') && allDigits(code[1:]) {
		return strings.ToUpper(code), true
	}
	// 裸字母形态。
	if len(code) == 1 && code[0] >= 'A' && code[0] <= 'Z' {
		return code, true
	}
	return "", false
}

func trimPrefix(s, prefix string) (string, bool) {
	if strings.HasPrefix(s, prefix) {
		return s[len(prefix):], true
	}
	return s, false
}

func isUpperASCII(b byte) bool { return b >= 'A' && b <= 'Z' }

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// namedKeyButton 是有名字的修饰键/控制键映射。
// 名字来自 DOM `code` 与 winit `KeyCode` 的公共子集;左右键合并成一个引擎键
// (官方 ABI 只有一个 SHIFT/CTRL/ALT)。
func namedKeyButton(code string) string {
	switch code {
	case "Enter", "Return":
		return "ENTER"
	case "Space", "Spacebar":
		return "SPACE"
	case "Escape", "Esc":
		return "ESC"
	case "Tab":
		return "TAB"
	case "Backspace":
		return "BS"
	case "ShiftLeft", "ShiftRight":
		return "SHIFT"
	case "ControlLeft", "ControlRight":
		return "CTRL"
	case "AltLeft", "AltRight":
		return "ALT"
	case "ArrowUp":
		return "UP"
	case "ArrowDown":
		return "DOWN"
	case "ArrowLeft":
		return "LEFT"
	case "ArrowRight":
		return "RIGHT"
	case "PageUp":
		return "PAGEUP"
	case "PageDown":
		return "PAGEDOWN"
	case "Home":
		return "HOME"
	case "End":
		return "END"
	case "Insert":
		return "INSERT"
	case "Delete", "Del":
		return "DELETE"
	case "Pause":
		return "PAUSE"
	case "CapsLock":
		return "CAPSLOCK"
	case "NumLock":
		return "NUMLOCK"
	case "ScrollLock":
		return "SCROLLLOCK"
	case "PrintScreen":
		return "PRINTSCREEN"
	case "ContextMenu", "Apps":
		return "MENU"
	case "BrowserBack":
		return "BROWSER_BACK"
	case "BrowserForward":
		return "BROWSER_FORWARD"
	}
	return ""
}
