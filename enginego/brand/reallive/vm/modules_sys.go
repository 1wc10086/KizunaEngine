package vm

import (
	"math"
	"time"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/sysenv"
	"kizuna/enginego/brand/reallive/vm/text"
)

// System functions (modules 0:4 and 1:4): timers, frame counters, waits,
// arithmetic helpers, date and time, the call stack, skip and auto mode,
// player settings, window settings, names and system commands.

// dispatchSysEventLoop executes modtype 0 module 4.
func dispatchSysEventLoop(m *Machine, command *format.Command) (Next, error) {
	switch command.Op.Opcode {
	// SetInterrupt(scenario, entrypoint) / ClearInterrupt()
	case 120, 122:
		scene, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		entrypoint, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Interrupt = &[2]int32{scene, entrypoint}
	case 121:
		m.Interrupt = nil
	case 123:
		scene, entry, active := int32(-1), int32(-1), int32(0)
		if interrupt := m.Interrupt; interrupt != nil {
			scene, entry, active = interrupt[0], interrupt[1], 1
		}
		return NextAdvance, writeTargets(m, command, 0, []int32{scene, entry, active})
	case 130:
		m.Store = objBool(m.InInterrupt)
	case 131, 132:
		m.InterruptSuspended = command.Op.Opcode == 131
	// rtlButton / rtlCancel / rtlSystem
	case 300, 301, 302, 304, 305, 306:
		if err := m.ReturnFromFarcall(); err != nil {
			return NextAdvance, err
		}
		m.Sys.InMenu = false
		return NextJumped, nil
	// yield: return from an interrupt handler.
	case 303:
		if m.InInterrupt {
			if err := m.ReturnFromFarcall(); err != nil {
				return NextAdvance, err
			}
			m.InInterrupt = false
			return NextJumped, nil
		}
		m.YieldFrame = true
	// MsgBox(title, message[, ALERT_OKCANCEL])
	case 400, 401, 402, 403:
		title, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		message := ""
		if len(command.Params) > 1 {
			if command.Params[1].Value.IsString() {
				message, err = m.StrParam(command, 1)
			} else {
				var number int32
				number, err = m.IntParam(command, 1)
				message = itoa(number, -1)
			}
			if err != nil {
				return NextAdvance, err
			}
		}
		switch command.Op.Opcode {
		case 402, 403:
			buttons := []UIDialogButton{{Text: "はい", Result: 1}, {Text: "いいえ", Result: 0}}
			if command.Op.Opcode == 403 {
				buttons = append(buttons, UIDialogButton{Text: "キャンセル", Result: -1})
			}
			m.PushLongOp(UIDialogNewMessageBoxWithButtons(title, message, buttons))
		default:
			cancel := command.Op.Opcode == 401 && command.Op.Overload == 1
			m.PushLongOp(UIDialogNewMessageBox(title, message, cancel))
		}
	// ShowBackground: hide the text windows until a click.
	case 1000:
		showBackground(m)
	case 1100:
		m.Sys.Syscom.SkipMode = true
	case 1101:
		m.Sys.Syscom.SkipMode = false
	case 1102:
		if m.Sys.Syscom.SkipMode {
			m.Store = 1
		} else {
			m.Store = 0
		}
	// CCOM_MESSAGEWINDOW_ON / _OFF([window | first, last])
	case 1200, 1201:
		off := command.Op.Opcode == 1201
		for _, index := range windowRange(m, command) {
			m.Sys.Text.DisplayOff[index] = off
		}
	case 1202, 1203:
		m.Sys.Gfx.CcomHideButtons = command.Op.Opcode == 1203
	// CCOM_OBJECT_ON / _OFF(buffer | first, last)
	case 1204, 1205:
		first, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		last, err := m.IntParamOr(command, 1, first)
		if err != nil {
			return NextAdvance, err
		}
		for index := first; index <= last; index++ {
			if command.Op.Opcode == 1205 {
				m.Sys.Gfx.CcomHiddenObjects[index] = struct{}{}
			} else {
				delete(m.Sys.Gfx.CcomHiddenObjects, index)
			}
		}
	// CCOM_LOCAL_FLAG_EXCOPY(var): copies the variable's value at the last
	// savepoint into it (what a load would restore).
	case 2000, 2004:
		for index := 0; index < len(command.Params); index++ {
			target, err := m.IntTargetParam(command, index)
			if err != nil {
				return NextAdvance, err
			}
			if !target.Store {
				if value, ok := m.Memory.SavepointInt(target.Mem); ok {
					if err := m.SetTarget(target, value); err != nil {
						return NextAdvance, err
					}
				}
			}
		}
	// CHECK_JUST_AFTER_LOAD
	case 3001:
		if m.JustLoaded {
			m.Store = 1
		} else {
			m.Store = 0
		}
		m.JustLoaded = false
	default:
		return dispatchSysEventMax(m, command)
	}
	return NextAdvance, nil
}

// windowRange are the text windows named by (window), (first, last) or
// nothing (all).
func windowRange(m *Machine, command *format.Command) []int {
	count := len(m.Sys.Text.States)
	if count == 0 {
		return nil
	}
	switch len(command.Params) {
	case 0:
		out := make([]int, count)
		for i := range out {
			out[i] = i
		}
		return out
	case 1:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return nil
		}
		index := int(clamp(window, 0, int32(count-1)))
		return []int{index}
	default:
		first, err := m.IntParam(command, 0)
		if err != nil {
			return nil
		}
		last, err := m.IntParam(command, 1)
		if err != nil {
			return nil
		}
		first = clamp(first, 0, int32(count-1))
		last = clamp(last, 0, int32(count-1))
		if last < first {
			first, last = last, first
		}
		var out []int
		for i := first; i <= last; i++ {
			out = append(out, int(i))
		}
		return out
	}
}

// writeTargets writes values to consecutive writable parameters.
func writeTargets(m *Machine, command *format.Command, from int, values []int32) error {
	for offset, value := range values {
		if from+offset >= len(command.Params) {
			break
		}
		target, err := m.IntTargetParam(command, from+offset)
		if err != nil {
			return err
		}
		if err := m.SetTarget(target, value); err != nil {
			return err
		}
	}
	return nil
}

func windowAttrValues(attr sysenv.WindowAttr) [5]int32 {
	return [5]int32{attr.R, attr.G, attr.B, attr.Alpha, attr.Filter}
}

func setAttrComponent(attr *sysenv.WindowAttr, component int, value int32) {
	switch component {
	case 0:
		attr.R = value
	case 1:
		attr.G = value
	case 2:
		attr.B = value
	case 3:
		attr.Alpha = value
	default:
		attr.Filter = value
	}
}

// frameLayer selects the main (0) or extended (1) frame counter set.
func frameLayer(opcode uint16) int {
	if opcode >= 520 && opcode <= 534 || opcode >= 620 && opcode <= 634 {
		return 1
	}
	return 0
}

// trig converts integer degrees to the RealLive fixed-point sine scale.
func trig(value, divisor int32, f func(float64) float64) int32 {
	result := f(float64(value)*math.Pi/180) * 32640
	if divisor != 0 {
		result /= float64(divisor)
	}
	return int32(result)
}

// interpolate shapes an animation: linear, accelerating or decelerating.
func interpolate(start, current, end, amount, mode int32) int32 {
	if end == start {
		return amount
	}
	p := float64(current-start) / float64(end-start)
	var shaped float64
	switch mode {
	case 1:
		shaped = math.Pow(2, p) - 1
	case 2:
		shaped = math.Log2(p + 1)
	case 3:
		shaped = p * p
	case 4:
		shaped = 1 - (1-p)*(1-p)
	default:
		shaped = p
	}
	return int32(shaped * float64(amount))
}

// nowParts is year, month, day, weekday, hour, minute, second, millisecond.
func nowParts() [8]int32 {
	now := time.Now()
	return [8]int32{
		int32(now.Year()), int32(now.Month()), int32(now.Day()), int32(now.Weekday()),
		int32(now.Hour()), int32(now.Minute()), int32(now.Second()), int32(now.Nanosecond() / 1_000_000),
	}
}

// dispatchSys executes module 1:4.
func dispatchSys(m *Machine, command *format.Command) (Next, error) {
	op := command.Op
	now := m.Sys.Now()
	switch op.Opcode {
	// title(text)
	case 0:
		title, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Title = title
	// GET_TITLE(str)
	case 2:
		target, err := m.StrTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if err := m.WriteString(target, m.Sys.Title); err != nil {
			return NextAdvance, err
		}
	// wait / waitC
	case 100, 101:
		ms, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		wait := ForMS(m, ms)
		if op.Opcode == 101 {
			wait.Cancellable()
		}
		m.PushLongOp(wait)
	// ResetTimer / ResetExTimer
	case 110, 120:
		counter, err := m.IntParamOr(command, 0, 0)
		if err != nil {
			return NextAdvance, err
		}
		layer := 0
		if op.Opcode == 120 {
			layer = 1
		}
		m.Sys.Timers.Set(layer, counter, now, 0)
	// time / timeC / timeEx / timeExC (and the undocumented *C2)
	case 111, 112, 113, 121, 122, 123:
		layer := 0
		if op.Opcode >= 120 {
			layer = 1
		}
		limit, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		counter, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		if m.Sys.Timers.Read(layer, counter, now) < limit {
			wait := WaitForEvent(WaitEvent{Kind: WaitTimer, Layer: layer, Counter: counter, Time: limit})
			if op.Opcode%10 == 2 || op.Opcode%10 == 3 {
				wait.Cancellable()
			}
			m.PushLongOp(wait)
		} else if op.Opcode%10 == 2 || op.Opcode%10 == 3 {
			m.Store = 0
		}
	// Timer / ExTimer
	case 114, 124:
		counter, err := m.IntParamOr(command, 0, 0)
		if err != nil {
			return NextAdvance, err
		}
		layer := 0
		if op.Opcode == 124 {
			layer = 1
		}
		m.Store = m.Sys.Timers.Read(layer, counter, now)
	// CmpTimer / CmpExTimer
	case 115, 125:
		limit, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		counter, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		layer := 0
		if op.Opcode == 125 {
			layer = 1
		}
		if m.Sys.Timers.Read(layer, counter, now) > limit {
			m.Store = 1
		} else {
			m.Store = 0
		}
	// SetTimer / SetExTimer
	case 116, 126:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		counter, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		layer := 0
		if op.Opcode == 126 {
			layer = 1
		}
		m.Sys.Timers.Set(layer, counter, now, value)
	// KEYWAIT: until a click or key.
	case 106:
		m.PushLongOp(WaitForEvent(WaitEvent{Kind: WaitNone}).Cancellable())
	// CLEAR_KEYTABLE([code...]): forget presses (of those keys).
	case 150:
		codes, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if len(codes) == 0 {
			m.Sys.Input.KeysPressed = make(map[int32]bool)
		} else {
			for _, code := range codes {
				delete(m.Sys.Input.KeysPressed, code)
			}
		}
	// GET_KEYTABLE_DATA / GET_KEYTABLE_REAL(buffer, code...)
	case 151, 152:
		codes, err := m.IntParamsFrom(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		values := make([]int32, len(codes))
		for i, code := range codes {
			set := m.Sys.Input.KeysHeld
			if op.Opcode == 151 {
				set = m.Sys.Input.KeysPressed
			}
			if set[code] {
				values[i] = 1
			}
		}
		if err := writeTargets(m, command, 0, values); err != nil {
			return NextAdvance, err
		}
	// FlushClick
	case 130:
		m.Sys.Input.FlushClicks()
	// GetClick(x, y) / WaitClick(time, x, y)
	case 131:
		x, err := m.IntTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		y, err := m.IntTargetParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		m.PushLongOp(WaitForEvent(WaitEvent{Kind: WaitNone}).Recording(x, y))
	case 132:
		ms, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		x, err := m.IntTargetParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		y, err := m.IntTargetParam(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		m.PushLongOp(ForMS(m, ms).Recording(x, y))
	// GetCursorPos(x, y, button1, button2) / GetCursorPos(x, y)
	case 133, 138, 202:
		values := []int32{m.Sys.Input.Mouse[0], m.Sys.Input.Mouse[1]}
		if op.Opcode == 133 {
			values = append(values, m.Sys.Input.ButtonState[:]...)
		}
		if err := writeTargets(m, command, 0, values); err != nil {
			return NextAdvance, err
		}
	// SET_WAIP_WINDOWCLOSE_ON / _OFF, SET_GRPCOM_WINDOWCLOSE_ON / _OFF
	case 210:
		m.Sys.WipeClosesWindows = true
	case 211:
		m.Sys.WipeClosesWindows = false
	case 215:
		m.Sys.GrpClosesWindows = true
	case 216:
		m.Sys.GrpClosesWindows = false
	// CLEAR_MSGBK / SET_MSGBK_ON / SET_MSGBK_OFF
	case 300:
		m.Sys.Text.Backlog = nil
	case 301:
		m.Sys.Text.BacklogEnabled = true
	case 302:
		m.Sys.Text.BacklogEnabled = false
	// SET_READJUMPCANCEL_ON / _OFF
	case 335:
		m.Sys.ReadJumpCancel = true
	case 336:
		m.Sys.ReadJumpCancel = false
	// SET_CTRLKEY_ENABLE / SET_CTRLKEY_DISENABLE
	case 358:
		m.Sys.CtrlKeySkip = true
	case 359:
		m.Sys.CtrlKeySkip = false
	// SET_P_CURSORNO(id)
	case 366:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.KeyCursor = value
	// SET_WINDOW_DISP_ON / _OFF([window])
	case 480, 481:
		off := op.Opcode == 481
		for _, index := range windowRange(m, command) {
			m.Sys.Text.DisplayOff[index] = off
		}
	// KeyMouseOn / KeyMouseOff
	case 200:
		m.Sys.Input.KeyMouse = true
	case 201:
		m.Sys.Input.KeyMouse = false
	// SetCursorPos(x, y)
	case 203:
		x, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		y, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Input.Mouse = [2]int32{x, y}
		m.Sys.WarpCursor = &[2]int32{x, y}
	case 204:
		m.Sys.CursorVisible = true
	case 205:
		m.Sys.CursorVisible = false
	case 206:
		m.Store = m.Sys.MouseCursor
	case 207:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.MouseCursor = value
	// CallStackClear
	case 320:
		top := m.Stack[len(m.Stack)-1]
		m.Stack = []*Frame{top}
		top.Kind = FrameRoot
	// CallStackNop([count])
	case 321:
		count, err := m.IntParamOr(command, 0, 1)
		if err != nil {
			return NextAdvance, err
		}
		for i := int32(0); i < max(count, 0); i++ {
			top := m.Stack[len(m.Stack)-1]
			duplicate := &Frame{Scenario: top.Scenario, IP: top.IP + 1, Kind: FrameGosub, Vars: NewFrameMemory()}
			m.Stack = append(m.Stack[:len(m.Stack)-1], duplicate, top)
		}
	// CallStackPop([count]): returns count levels.
	case 322:
		count, err := m.IntParamOr(command, 0, 1)
		if err != nil {
			return NextAdvance, err
		}
		keep := len(m.Stack) - int(max(count, 0))
		if keep < 1 {
			keep = 1
		}
		m.Stack = m.Stack[:keep]
		return NextJumped, nil
	case 323:
		m.Store = int32(len(m.Stack))
	// CallStackTrunc(length)
	case 324:
		length, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if int(max(length, 1)) < len(m.Stack) {
			m.Stack = m.Stack[:max(length, 1)]
			return NextJumped, nil
		}
	// EnableSkipMode / DisableSkipMode
	case 330:
		m.Sys.Syscom.SkipModeAllowed = true
	case 331:
		m.Sys.Syscom.SkipModeAllowed = false
	// LocalSkipMode / SetLocalSkipMode / ClearLocalSkipMode
	case 332:
		if m.Sys.Syscom.SkipMode {
			m.Store = 1
		} else {
			m.Store = 0
		}
	case 333:
		m.Sys.Syscom.SkipMode = true
	case 334:
		m.Sys.Syscom.SkipMode = false
	// CtrlKeySkip / On / Off / CtrlPressed / ShiftPressed
	case 350:
		if m.Sys.CtrlKeySkip {
			m.Store = 1
		} else {
			m.Store = 0
		}
	case 351:
		m.Sys.CtrlKeySkip = true
	case 352:
		m.Sys.CtrlKeySkip = false
	case 353:
		if m.Sys.Input.Ctrl {
			m.Store = 1
		} else {
			m.Store = 0
		}
	case 354:
		if m.Sys.Input.Shift {
			m.Store = 1
		} else {
			m.Store = 0
		}
	// PauseCursor(index)
	case 364:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.KeyCursor = value
	// GetWindowPos(window, origin, x, y) / GetDefaultWindowPos
	case 400, 403:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		config, ok := m.Sys.Text.Window(window)
		if !ok {
			return NextAdvance, &vmError{"vm: no text window"}
		}
		pos := config.Pos
		if op.Opcode == 403 {
			pos = config.DefaultPos
		}
		if err := writeTargets(m, command, 1, []int32{pos.Origin, pos.X, pos.Y}); err != nil {
			return NextAdvance, err
		}
	// TONECURVE_*: recolour parts of the screen with a tone curve. The
	// curves themselves are applied by the presentation layer, so the VM
	// only records which table each target uses (Sys.Remembered).
	case 700, 701, 702, 703, 704, 705, 706, 707, 708, 709, 710, 711, 712, 713:
		if err := sysExtraToneCurve(m, command); err != nil {
			return NextAdvance, err
		}
	// SetWindowPos(window, origin, x, y) / SetDefaultWindowPos
	case 401, 404:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		origin, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		x, err := m.IntParam(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		y, err := m.IntParam(command, 3)
		if err != nil {
			return NextAdvance, err
		}
		if config, ok := m.Sys.Text.WindowMut(window); ok {
			pos := text.WindowPos{Origin: origin, X: x, Y: y}
			if op.Opcode == 401 {
				config.Pos = pos
			} else {
				config.DefaultPos = pos
			}
		}
	// WindowResetPos(window) / DefaultWindowResetPos
	case 402, 405:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if config, ok := m.Sys.Text.WindowMut(window); ok {
			if op.Opcode == 402 {
				config.Pos = config.DefaultPos
			} else {
				fresh := text.WindowConfigFromGameexe(m.Gameexe, config.Index)
				config.DefaultPos = fresh.DefaultPos
			}
		}
	// GetWakuAll / SetWakuAll
	case 410:
		m.Store = m.Sys.Settings.WakuAll
	case 411:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Settings.WakuAll = value
	// GetWaku(window) / SetWaku(window, index)
	case 412:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if config, ok := m.Sys.Text.Window(window); ok {
			m.Store = config.WakuPattern(m.Sys.Settings.WakuAll)
		} else {
			m.Store = 0
		}
	case 413:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		index, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		if config, ok := m.Sys.Text.WindowMut(window); ok {
			config.WakuNo = index
		}
	// GetWakuMod / SetWakuMod 0 / 1
	case 414:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if config, ok := m.Sys.Text.Window(window); ok {
			m.Store = config.WakuMod
		} else {
			m.Store = 0
		}
	case 415, 416:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if config, ok := m.Sys.Text.WindowMut(window); ok {
			config.WakuMod = 0
			if op.Opcode == 416 {
				config.WakuMod = 1
			}
		}
	// GetWindowAttr2 / SetWindowAttr2: the global attributes.
	case 420:
		values := windowAttrValues(m.Sys.Settings.WindowAttr)
		if err := writeTargets(m, command, 0, values[:]); err != nil {
			return NextAdvance, err
		}
	case 421:
		values, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if attr, ok := sysenv.WindowAttrFromSlice(values); ok {
			m.Sys.Settings.WindowAttr = attr
		}
	// GetWindowModAttr(window, r, g, b, a, f) / SetWindowModAttr
	case 422:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		attr := text.DefaultWindowAttr()
		if config, ok := m.Sys.Text.Window(window); ok {
			attr = config.Attr
		}
		values := [5]int32{attr.R, attr.G, attr.B, attr.Alpha, attr.Filter}
		if err := writeTargets(m, command, 1, values[:]); err != nil {
			return NextAdvance, err
		}
	case 423:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		values, err := m.IntParamsFrom(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		if config, ok := m.Sys.Text.WindowMut(window); ok {
			if attr, ok := text.WindowAttrFromSlice(values); ok {
				config.Attr = attr
			}
		}
	// GetWindowAttrMod(window) / SetWindowAttrMod 0/1/2
	case 424:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if config, ok := m.Sys.Text.Window(window); ok {
			m.Store = config.AttrMod
		} else {
			m.Store = 0
		}
	case 425, 426, 427:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if config, ok := m.Sys.Text.WindowMut(window); ok {
			config.AttrMod = int32(op.Opcode - 425)
		}
	// Undocumented get/enable/disable flag triples.
	case 430, 431, 432, 433, 434, 435, 436, 437, 438, 439,
		440, 441, 442, 443, 444, 445, 446, 447, 448, 449,
		450, 451, 452, 453, 454, 455, 456, 457:
		base := 430 + (op.Opcode-430)/5*5
		slot := int((op.Opcode - 430) / 5)
		for len(m.Sys.MiscFlags) <= slot {
			m.Sys.MiscFlags = append(m.Sys.MiscFlags, 0)
		}
		switch op.Opcode - base {
		case 0:
			m.Store = m.Sys.MiscFlags[slot]
		case 1:
			m.Sys.MiscFlags[slot] = 1
		case 2:
			m.Sys.MiscFlags[slot] = 0
		}
	// EnableWindowAnm / DisableWindowAnm([window])
	case 460, 461:
		for _, index := range windowRange(m, command) {
			if config, ok := m.Sys.Text.WindowMut(int32(index)); ok {
				config.AnmEnabled = op.Opcode == 460
			}
		}
	// Get/Set Open/Close AnmMod/AnmTime
	case 462, 463, 464, 465, 466, 467, 468, 469:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		setter := op.Opcode%2 == 1
		value := int32(0)
		if setter {
			if value, err = m.IntParam(command, 1); err != nil {
				return NextAdvance, err
			}
		}
		config, ok := m.Sys.Text.WindowMut(window)
		if !ok {
			return NextAdvance, &vmError{"vm: no text window"}
		}
		var field *int32
		switch op.Opcode {
		case 462, 463:
			field = &config.OpenAnmMod
		case 464, 465:
			field = &config.OpenAnmTime
		case 466, 467:
			field = &config.CloseAnmMod
		default:
			field = &config.CloseAnmTime
		}
		if setter {
			*field = value
		} else {
			m.Store = *field
		}
	// InitFrame* / InitExFrame*
	case 500, 501, 502, 503, 504, 520, 521, 522, 523, 524:
		counter, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		from, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		to, err := m.IntParam(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		duration, err := m.IntParam(command, 3)
		if err != nil {
			return NextAdvance, err
		}
		kind := sysenv.FrameKindFromOpcode(op.Opcode)
		m.Sys.Frames.Set(frameLayer(op.Opcode), counter, sysenv.NewFrameCounter(kind, from, to, duration, now))
	// ReadFrame / FrameActive / AnyFrameActive (and Ex)
	case 510, 530:
		counter, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Store = m.Sys.Frames.Read(frameLayer(op.Opcode), counter, now)
	case 511, 531:
		counter, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if m.Sys.Frames.Active(frameLayer(op.Opcode), counter, now) {
			m.Store = 1
		} else {
			m.Store = 0
		}
	case 512, 532:
		if m.Sys.Frames.AnyActive(frameLayer(op.Opcode), now) {
			m.Store = 1
		} else {
			m.Store = 0
		}
	// ClearFrame(counter[, value]) / ClearAllFrames([value])
	case 513, 533:
		counter, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		value, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		if frame := m.Sys.Frames.GetMut(frameLayer(op.Opcode), counter); frame != nil {
			frame.Stop(value)
		}
	case 514, 534:
		value, err := m.IntParamOr(command, 0, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Frames.ClearAll(frameLayer(op.Opcode), value)
	// InitFrames*({counter, from, to, time}...)
	case 600, 601, 602, 603, 604, 620, 621, 622, 623, 624:
		kind := sysenv.FrameKindFromOpcode(op.Opcode)
		for index := 0; index < len(command.Params); index++ {
			pieces, err := m.ComplexParam(command, index)
			if err != nil {
				return NextAdvance, err
			}
			values := make([]int32, 0, len(pieces))
			for i := range pieces {
				value, err := m.EvalInt(&pieces[i])
				if err != nil {
					return NextAdvance, err
				}
				values = append(values, value)
			}
			if len(values) >= 4 {
				m.Sys.Frames.Set(frameLayer(op.Opcode), values[0], sysenv.NewFrameCounter(kind, values[1], values[2], values[3], now))
			}
		}
	// ReadFrames({counter, var}...)
	case 610, 630:
		layer := frameLayer(op.Opcode)
		any := false
		for index := 0; index < len(command.Params); index++ {
			pieces, err := m.ComplexParam(command, index)
			if err != nil {
				return NextAdvance, err
			}
			if len(pieces) < 2 {
				continue
			}
			counter, err := m.EvalInt(&pieces[0])
			if err != nil {
				return NextAdvance, err
			}
			value := m.Sys.Frames.Read(layer, counter, now)
			any = any || m.Sys.Frames.Active(layer, counter, now)
			target, err := m.IntTarget(&pieces[1])
			if err != nil {
				return NextAdvance, err
			}
			if err := m.SetTarget(target, value); err != nil {
				return NextAdvance, err
			}
		}
		if any {
			m.Store = 1
		} else {
			m.Store = 0
		}
	// IndexSeries (800) / TIMETABLELEN (801) / TIMETABLE2 (810) /
	// TIMETABLELEN2 (811): piecewise animations. 801 and 811 read the
	// segments as durations instead of end times.
	case 800, 801:
		lengths := op.Opcode == 801
		value, err := sysExtraIndexSeries(m, command, lengths)
		if err != nil {
			return NextAdvance, err
		}
		m.Store = value
	case 810, 811:
		lengths := op.Opcode == 811
		value, err := sysExtraTimetable2(m, command, lengths)
		if err != nil {
			return NextAdvance, err
		}
		m.Store = value
	// rnd([min], max)
	case 1000:
		values, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		switch len(values) {
		case 0:
			m.Store = 0
		case 1:
			m.Store = m.Sys.Random(0, values[0])
		default:
			m.Store = m.Sys.Random(values[0], values[1])
		}
	// pcnt(n, d)
	case 1001:
		n, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		d, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		if d == 0 {
			m.Store = 0
		} else {
			m.Store = int32(math.Round(float64(n) / float64(d) * 100))
		}
	case 1002:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if value < 0 {
			value = -value
		}
		m.Store = value
	// power(base[, exponent])
	case 1003:
		base, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		exponent, err := m.IntParamOr(command, 1, 2)
		if err != nil {
			return NextAdvance, err
		}
		result := int32(1)
		if exponent < 0 {
			result = 0
		} else {
			for i := int32(0); i < exponent; i++ {
				result *= base
			}
		}
		m.Store = result
	// sin / cos (value[, divisor]) and the undocumented variants
	case 1004, 1010, 1012, 1013:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		divisor, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		f := math.Cos
		if op.Opcode == 1004 || op.Opcode == 1012 {
			f = math.Sin
		}
		m.Store = trig(value, divisor, f)
	// modulus(x1, y1, x2, y2) / angle(...)
	case 1005, 1006:
		values, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		arg := func(i int) float64 {
			if i < len(values) {
				return float64(values[i])
			}
			return 0
		}
		dx, dy := arg(2)-arg(0), arg(3)-arg(1)
		if op.Opcode == 1005 {
			m.Store = int32(math.Sqrt(dx*dx + dy*dy))
		} else {
			// 0 degrees points up, increasing clockwise.
			degrees := math.Atan2(dx, -dy) * 180 / math.Pi
			m.Store = int32(math.Mod(degrees+360, 360))
		}
	case 1007:
		a, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		b, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		m.Store = min(a, b)
	case 1008:
		a, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		b, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		m.Store = max(a, b)
	// constrain(min, value, max)
	case 1009:
		low, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		value, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		high, err := m.IntParam(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		if high < low {
			high = low
		}
		m.Store = min(max(value, low), high)
	case 1011:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		switch {
		case value > 0:
			m.Store = 1
		case value < 0:
			m.Store = -1
		default:
			m.Store = 0
		}
	// GetYear .. GetMs
	case 1100, 1101, 1102, 1103, 1104, 1105, 1106, 1107:
		m.Store = nowParts()[op.Opcode-1100]
	// GetDate / GetTime / GetDateTime
	case 1110:
		parts := nowParts()
		if err := writeTargets(m, command, 0, parts[:4]); err != nil {
			return NextAdvance, err
		}
	case 1111:
		parts := nowParts()
		if err := writeTargets(m, command, 0, parts[4:]); err != nil {
			return NextAdvance, err
		}
	case 1112:
		parts := nowParts()
		if err := writeTargets(m, command, 0, parts[:]); err != nil {
			return NextAdvance, err
		}
	case 1120:
		m.Store = m.SceneNumber()
	// DefaultGrp / SetDefaultGrp / DefaultBgr / SetDefaultBgr
	case 1130, 1132:
		target, err := m.StrTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		value := m.Sys.DefaultGrp
		if op.Opcode == 1132 {
			value = m.Sys.DefaultBgr
		}
		if err := m.WriteString(target, value); err != nil {
			return NextAdvance, err
		}
	case 1131:
		value, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.DefaultGrp = value
	case 1133:
		value, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.DefaultBgr = value
	// end()
	case 1200:
		m.Sys.QuitRequested = true
		m.Halt()
		return NextJumped, nil
	// MenuReturn / MenuReturn2 / ReturnMenu
	case 1201, 1202, 1203:
		if err := returnToMenu(m, op.Opcode != 1203); err != nil {
			return NextAdvance, err
		}
		return NextJumped, nil
	// ReturnPrevSelect / ReturnPrevSelect2
	case 1204, 1205:
		// SELPOINT serialized the selection's savepoint; restoring it
		// re-runs the selection, so the instruction pointer jumped.
		jumped, err := sysExtraReturnToPreviousSelection(m)
		if err != nil {
			return NextAdvance, err
		}
		if jumped {
			return NextJumped, nil
		}
	// ContextMenu
	case 1210:
		openContextMenu(m)
	// CALL_SYSTEMMENU_MOVIESUPPORT / CALL_SYSTEMMENU_MMXSUPPORT: the
	// original's hardware-support dialogs; nothing to configure here.
	case 1218, 1260:
	// OPEN_FULLSCREEN_SETTING_WINDOW
	case 1219:
		m.Sys.UI.Request(sysenv.NewSettingsDialogRequest(sysenv.SyscomDisplayMode))
	// SET_SELPOINTMOD_ON / _OFF, SELPOINT, SET_SELPOINT_CLEAR
	case 1221:
		m.SelpointAuto = true
	case 1222:
		m.SelpointAuto = false
	case 1230:
		sysExtraRememberSelection(m)
	case 1231:
		m.PreviousSelection = nil
	// EnableSyscom([n]) / HideSyscom([n]) / DisableSyscom(n)
	case 1211, 1212:
		state := int32(0)
		if op.Opcode == 1211 {
			state = 1
		}
		if len(command.Params) > 0 {
			index, err := m.IntParam(command, 0)
			if err != nil {
				return NextAdvance, err
			}
			m.Sys.Syscom.SetState(index, state)
		} else {
			m.Sys.Syscom.MenuEnabled = state == 1
		}
	case 1213:
		index, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Syscom.SetState(index, 2)
	case 1214:
		index, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Store = m.Sys.Syscom.State(index)
	// InvokeSyscom(n[, value]) / ReadSyscom(n)
	case 1215:
		index, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		var value *int32
		if len(command.Params) > 1 {
			number, err := m.IntParam(command, 1)
			if err != nil {
				return NextAdvance, err
			}
			value = &number
		}
		jumped, err := invokeSyscom(m, index, value)
		if err != nil {
			return NextAdvance, err
		}
		if jumped {
			return NextJumped, nil
		}
	case 1216:
		index, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Store = readSyscom(m, index)
	// GetName / SetName / GetLocalName / SetLocalName
	case 1300, 1310:
		index, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		target, err := m.StrTargetParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		if err := m.WriteString(target, m.Memory.Name(op.Opcode == 1310, int(max(index, 0)))); err != nil {
			return NextAdvance, err
		}
	case 1301, 1311:
		index, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		name, err := m.StrParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		m.Memory.SetName(op.Opcode == 1311, int(max(index, 0)), name)
	// nwSingle / nwMulti (+Local): start the native name entry operation.
	case 1302, 1303, 1312, 1313:
		if err := sysExtraNameEntry(m, command, op.Opcode >= 1310); err != nil {
			return NextAdvance, err
		}
	// Saved games: the session owns the slot menus.
	case 1409, 1410, 1411, 1412, 1413, 1414, 1421:
		return querySaveSlot(m, command)
	// CG mode: cgGetTotal / cgGetViewed / cgGetViewedPcnt / cgGetFlag /
	// cgStatus, answered from Sys.CgTable.
	case 1500, 1501, 1502, 1503, 1504:
		return sysExtraCgQuery(m, command)
	// CGTABLE_ON / CGTABLE_OFF
	case 1520:
		m.Sys.CgTableEnabled = true
	case 1521:
		m.Sys.CgTableEnabled = false
	// ENABLE_SYSTEMMENU_ANIME / DISENABLE_SYSTEMMENU_ANIME
	case 2402:
		m.Sys.SystemMenuAnimation = true
	case 2502:
		m.Sys.SystemMenuAnimation = false
	// Text input boxes: CreateInput, CloseInput, CloseAllInputs, FocusInput,
	// SetInput, GetInput (the host draws them; textInput models them).
	case 1700, 1701, 1702, 1703, 1704, 1705, 1706, 1707, 1708, 1709, 1710, 1711:
		return textInput(m, command)
	// Miscellaneous flags: getters 2000..2009, setters 2050..2059
	case 2000, 2001, 2002, 2003, 2004, 2005, 2006, 2007, 2008, 2009,
		2050, 2051, 2052, 2053, 2054, 2055, 2056, 2057, 2058, 2059:
		setter := op.Opcode >= 2050
		which := op.Opcode % 50
		value := int32(0)
		if setter {
			var err error
			if value, err = m.IntParam(command, 0); err != nil {
				return NextAdvance, err
			}
		}
		settings := &m.Sys.Settings
		flag := (*bool)(nil)
		switch which {
		case 0:
			flag = &settings.CursorMono
		case 1:
			flag = &settings.SkipAnimations
		case 2:
			flag = &settings.LowPriority
		case 3:
			flag = &settings.ConfirmSaveLoad
		case 4:
			flag = &settings.ReduceDistortion
		}
		switch {
		case flag != nil && setter:
			*flag = value != 0
		case flag != nil:
			if *flag {
				m.Store = 1
			} else {
				m.Store = 0
			}
		case setter && which == 9:
			settings.SoundQuality = value
		case !setter && which == 9:
			m.Store = settings.SoundQuality
		case setter:
			for len(m.Sys.MiscFlags) <= int(which) {
				m.Sys.MiscFlags = append(m.Sys.MiscFlags, 0)
			}
			m.Sys.MiscFlags[which] = value
		default:
			if int(which) < len(m.Sys.MiscFlags) {
				m.Store = m.Sys.MiscFlags[which]
			}
		}
	// Setting setters (22xx), getters (23xx) and defaults (26xx).
	// Slot commands act synchronously. A successful load replaces the call
	// stack, so the instruction at the restored savepoint must run next.
	case 3000, 3001, 3002, 3003, 3100, 3101, 3102, 3103:
		m.PushLongOp(UIDialogNewSlotMenu(m, UIDialogSlotMenuKind(op.Opcode%100)))
	case 3006, 3007, 3106, 3107, 3008, 3009, 3108, 3109:
		slot, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if op.Opcode%100 < 8 {
			return NextAdvance, m.UIDialogSaveSlot(slot)
		}
		if err := m.UIDialogLoadSlot(slot); err != nil {
			return NextAdvance, err
		}
		return NextJumped, nil
	case 3127:
		return NextAdvance, m.UIDialogSaveSlot(UIDialogQuickSlot(m))
	case 3131:
		selection := m.PreviousSelection
		if err := m.UIDialogLoadSlot(UIDialogQuickSlot(m)); err != nil {
			return NextAdvance, err
		}
		m.PreviousSelection = selection
		return NextJumped, nil
	// SAVEPOINT_CLEAR / Savepoint / Enable/DisableAutoSavepoints
	case 3503, 3500:
		m.MarkSavepoint()
	case 3501:
		m.MarkSavepoints = true
	case 3502:
		m.MarkSavepoints = false
	default:
		if next, handled, err := dispatchSysMax(m, command); handled {
			return next, err
		}
		if op.Opcode >= 2221 && op.Opcode <= 2276 ||
			op.Opcode >= 2321 && op.Opcode <= 2376 ||
			op.Opcode >= 2600 && op.Opcode <= 2621 {
			return settingsOp(m, command)
		}
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

// readSyscom is `ReadSyscom(n)`: the setting associated with a system
// command.
func readSyscom(m *Machine, index int32) int32 {
	s := &m.Sys.Settings
	flag := func(value bool) int32 {
		if value {
			return 1
		}
		return 0
	}
	switch index {
	case sysenv.SyscomMessageSpeed:
		return s.MessageSpeed
	case sysenv.SyscomDisplayMode:
		return s.ScreenMode
	case sysenv.SyscomVoiceSettings:
		return s.KoeMode
	case sysenv.SyscomBgmFade:
		return flag(s.BgmKoeFade)
	case sysenv.SyscomWindowDecorationStyle:
		return s.WakuAll
	case sysenv.SyscomShowWeather:
		return flag(s.ShowWeather)
	case sysenv.SyscomShowObject1:
		return flag(s.ShowObject[0])
	case sysenv.SyscomShowObject2:
		return flag(s.ShowObject[1])
	case sysenv.SyscomClassifyText:
		return flag(s.ClassifyText)
	case sysenv.SyscomGeneric1:
		return s.Generic[0]
	case sysenv.SyscomGeneric2:
		return s.Generic[1]
	case sysenv.SyscomSetSkipMode:
		return flag(m.Sys.Syscom.SkipMode)
	case sysenv.SyscomAutoMode:
		return flag(s.AutoMode)
	default:
		return 0
	}
}

// settingsOp groups the 22xx/23xx/26xx setting families: Set* (22xx),
// getters (23xx) and Def* (26xx), following the reference's settings_op.
func settingsOp(m *Machine, command *format.Command) (Next, error) {
	opcode := int32(command.Op.Opcode)
	kind := int32(2)
	which := opcode
	switch {
	case opcode >= 2221 && opcode <= 2299:
		kind, which = 0, opcode-2200
	case opcode >= 2321 && opcode <= 2399:
		kind, which = 1, opcode-2300
	}
	// Defaults use their own numbering.
	if kind == 2 {
		switch opcode {
		case 2600:
			which = 23
		case 2601:
			which = 24
		case 2602:
			which = 26
		case 2603:
			which = 27
		case 2604:
			which = 50
		case 2605:
			which = 51
		case 2606:
			which = 52
		case 2610, 2611, 2612, 2613, 2614:
			which = 60 + (opcode - 2610)
		case 2615, 2616, 2617:
			which = 65 + (opcode - 2615)
		case 2620:
			which = 21
		case 2621:
			which = 22
		default:
			return m.Unimplemented(command)
		}
	}
	value := int32(0)
	if kind == 0 {
		switch {
		// Window attribute tuples take several values.
		case which >= 65 && which <= 67:
			value = 0
		case which == 74:
			param, err := m.IntParam(command, 1)
			if err != nil {
				return NextAdvance, err
			}
			value = param
		default:
			param, err := m.IntParam(command, 0)
			if err != nil {
				return NextAdvance, err
			}
			value = param
		}
	}
	source := &m.Sys.Settings
	if kind == 2 {
		source = &m.Sys.Defaults
	}
	flag := func(value bool) int32 {
		if value {
			return 1
		}
		return 0
	}
	current := int32(0)
	hasCurrent := true
	switch {
	case which == 21:
		current = source.Generic[0]
	case which == 22:
		current = source.Generic[1]
	case which == 23:
		current = source.MessageSpeed
	case which == 24:
		current = flag(source.MessageNoWait)
	case which == 25:
		current = source.KoeMode
	case which == 26:
		current = source.BgmKoeFadeVol
	case which == 27:
		current = flag(source.BgmKoeFade)
	case which >= 30 && which <= 33:
		current = source.Volume[which-30]
	case which >= 40 && which <= 43:
		current = flag(source.Enabled[which-40])
	case which == 50:
		current = flag(source.AutoMode)
	case which == 51:
		current = source.AutoCharTime
	case which == 52:
		current = source.AutoBaseTime
	case which == 55:
		current = source.FontQuality
	case which == 56:
		current = source.FontWeight
	case which == 57:
		current = source.FontShadow
	case which >= 60 && which <= 64:
		current = windowAttrValues(source.WindowAttr)[which-60]
	case which == 70:
		current = flag(source.ShowObject[0])
	case which == 71:
		current = flag(source.ShowObject[1])
	case which == 72:
		current = flag(source.ShowWeather)
	case which == 73:
		current = flag(source.ClassifyText)
	case which == 75:
		current = source.ScreenMode
	default:
		hasCurrent = false
	}
	// Getters and defaults.
	if kind == 1 || kind == 2 {
		switch {
		case which >= 65 && which <= 67:
			values := windowAttrValues(source.WindowAttr)
			count := [3]int32{3, 4, 5}[which-65]
			if err := writeTargets(m, command, 0, values[:count]); err != nil {
				return NextAdvance, err
			}
		case which == 74:
			character, err := m.IntParam(command, 0)
			if err != nil {
				return NextAdvance, err
			}
			m.Store = 1
			if use, ok := m.Sys.Settings.UseKoe[character]; ok && !use {
				m.Store = 0
			}
		default:
			if !hasCurrent {
				return m.Unimplemented(command)
			}
			m.Store = current
		}
		return NextAdvance, nil
	}
	// Setters.
	s := &m.Sys.Settings
	switch {
	case which == 21:
		s.Generic[0] = value
	case which == 22:
		s.Generic[1] = value
	case which == 23:
		s.MessageSpeed = value
	case which == 24:
		s.MessageNoWait = value != 0
	case which == 25:
		s.KoeMode = value
	case which == 26:
		s.BgmKoeFadeVol = value
	case which == 27:
		s.BgmKoeFade = value != 0
	case which >= 30 && which <= 33:
		s.Volume[which-30] = clamp(value, 0, 255)
	case which >= 40 && which <= 43:
		s.Enabled[which-40] = value != 0
	case which == 50:
		s.AutoMode = value != 0
	case which == 51:
		s.AutoCharTime = value
	case which == 52:
		s.AutoBaseTime = value
	case which == 55:
		s.FontQuality = value
	case which == 56:
		s.FontWeight = value
	case which == 57:
		s.FontShadow = value
	case which >= 60 && which <= 64:
		setAttrComponent(&s.WindowAttr, int(which-60), value)
	case which >= 65 && which <= 67:
		count := [3]int32{3, 4, 5}[which-65]
		values, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		for component, componentValue := range values {
			if int32(component) >= count {
				break
			}
			setAttrComponent(&s.WindowAttr, component, componentValue)
		}
	case which == 70:
		s.ShowObject[0] = value != 0
	case which == 71:
		s.ShowObject[1] = value != 0
	case which == 72:
		s.ShowWeather = value != 0
	case which == 73:
		s.ClassifyText = value != 0
	case which == 74:
		character, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		s.UseKoe[character] = value != 0
	case which == 75:
		s.ScreenMode = value
	default:
		return m.Unimplemented(command)
	}
	if which >= 30 && which <= 33 || which >= 40 && which <= 43 {
		m.Sys.VolumesChanged = true
	}
	return NextAdvance, nil
}
