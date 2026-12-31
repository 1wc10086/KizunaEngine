package engine

import "kizuna/enginego/core"

// ActionKind 是 Minori 引擎内部归一化后的输入动作。
//
// Kizuna 的 PlaybackInput 是跨品牌协议（指针、滚轮、虚拟键码），Minori 的
// 菜单和脚本只理解这一套动作；转换集中在一处，session 和菜单不各写一份。
type ActionKind uint8

const (
	ActionNone ActionKind = iota
	ActionAdvance
	ActionClick
	ActionMouseRelease
	ActionRightClick
	ActionMiddleRelease
	ActionMouseMove
	ActionMouseLeft
	ActionMouseWheel
	ActionUp
	ActionDown
	ActionLeft
	ActionRight
	ActionPageUp
	ActionPageDown
	ActionHome
	ActionEnd
	ActionCancel
	ActionToggleMessagePanel
	ActionCtrlHeld
	ActionQuickSave
	ActionQuickLoad
)

// Action 是一条输入动作。
type Action struct {
	Kind ActionKind
	// X/Y 是引擎坐标；Wheel 时 DX/DY 是滚轮步数。
	X, Y   float32
	DX, DY float32
	// ClickCount 是原程序的双击计数（1/2）。
	ClickCount uint8
	// Held 只用于 ActionCtrlHeld：true 表示按下，false 表示松开。
	Held bool
}

// keyReleaseBit 是宿主协议里“按键松开”的高位，与 RealLive 等品牌一致。
const keyReleaseBit = 0x10000

// ActionsFromPlayback 把一次宿主输入展开成若干 Minori 动作。
//
// 一次 tap（PointerOp=3）在原程序里是 press 后 release 两个事件：菜单在
// release 提交，所以必须返回两条而不是只返回 Click。
func ActionsFromPlayback(input core.PlaybackInput) []Action {
	switch input.Kind {
	case core.PlaybackPointer:
		switch input.PointerOp {
		case 0, 6: // move / drag
			return []Action{{Kind: ActionMouseMove, X: float32(input.X), Y: float32(input.Y)}}
		case 1:
			return []Action{{Kind: ActionClick, X: float32(input.X), Y: float32(input.Y), ClickCount: 1}}
		case 2:
			return []Action{{Kind: ActionMouseRelease, X: float32(input.X), Y: float32(input.Y)}}
		case 3:
			return []Action{
				{Kind: ActionClick, X: float32(input.X), Y: float32(input.Y), ClickCount: 1},
				{Kind: ActionMouseRelease, X: float32(input.X), Y: float32(input.Y)},
			}
		case 4:
			return []Action{{Kind: ActionRightClick, X: float32(input.X), Y: float32(input.Y)}}
		case 5:
			return []Action{{Kind: ActionCancel}}
		case 7:
			// 系统取消：丢掉按下的状态，不向脚本提交决定。
			return nil
		}
	case core.PlaybackWheel:
		return []Action{{Kind: ActionMouseWheel, DY: float32(input.Wheel)}}
	case core.PlaybackKey:
		released := input.Key&keyReleaseBit != 0
		code := input.Key &^ keyReleaseBit
		if action, ok := keyAction(code, released); ok {
			return []Action{action}
		}
	case core.PlaybackAdvance:
		return []Action{{Kind: ActionAdvance}}
	case core.PlaybackReleaseAll:
		// 宿主失焦时松开 Ctrl，避免快进状态卡住。
		return []Action{{Kind: ActionCtrlHeld, Held: false}}
	}
	return nil
}

func keyAction(code uint32, released bool) (Action, bool) {
	switch code {
	case 0x0D: // Enter
		return Action{Kind: ActionAdvance}, true
	case 0x20: // Space
		return Action{Kind: ActionToggleMessagePanel}, true
	case 0x1B: // Escape
		return Action{Kind: ActionCancel}, true
	case 0x25:
		return Action{Kind: ActionLeft}, true
	case 0x26:
		return Action{Kind: ActionUp}, true
	case 0x27:
		return Action{Kind: ActionRight}, true
	case 0x28:
		return Action{Kind: ActionDown}, true
	case 0x21:
		return Action{Kind: ActionPageUp}, true
	case 0x22:
		return Action{Kind: ActionPageDown}, true
	case 0x24:
		return Action{Kind: ActionHome}, true
	case 0x23:
		return Action{Kind: ActionEnd}, true
	case 0x11: // Ctrl
		return Action{Kind: ActionCtrlHeld, Held: !released}, true
	case 0x74: // F5
		return Action{Kind: ActionQuickSave}, !released
	case 0x78: // F9
		return Action{Kind: ActionQuickLoad}, !released
	}
	return Action{}, false
}
