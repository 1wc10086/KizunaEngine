// SPDX-License-Identifier: MPL-2.0

package session

// 输入状态与 KEY/MOUSE/INPUT/KEYLIST/JOYPAD 表单（对应 Rust runtime/input.rs
// 与 forms/{key,mouse,input,keylist,joypad}.rs）。
//
// Rust 维护两份输入（runtime 与 script_input 每帧同步），Go 只维护一份：
// Dart 的每次按键/指针 RPC 都先于同 tick 的 pump 到达，所以"本帧边沿"在
// pump 的 RunScriptProc 开始时（BeginInputFrame）标记过期，下一 tick 的
// TickFrame 清除。脚本侧 INPUT.NEXT/MOUSE.NEXT/KEYLIST.NEXT 立即清边沿，
// 与原引擎一致；这样脚本在一个帧内多次 CHECK 同一个边沿得到相同结果。

import (
	"math"
	"time"

	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

const (
	vkLButton = 0x01
	vkRButton = 0x02
	vkMButton = 0x04
)

const (
	exkeyDecide = 256
	exkeyCancel = 257
	keyOpDir    = -9999
)

var _ core.KeyReceiver = (*Session)(nil)
var _ core.WheelReceiver = (*Session)(nil)

func (h *hostBridge) vkSetDown(vk uint8) {
	f := h.forms
	if !f.vkDown[vk] {
		f.vkDown[vk] = true
		f.vkDownStock[vk] = true
		f.vkDownStamp[vk] = f.inputFrame + 1
	}
	if f.vkDownUpStock[vk] == 0 {
		f.vkDownUpStock[vk] = 1
	}
	if f.vkDownStock[vk] && f.vkUpStock[vk] {
		f.vkDownUpStock[vk] = 2
		f.vkDownUpStamp[vk] = f.inputFrame + 1
	}
	f.joypadModeActive = false
}

func (h *hostBridge) vkSetUp(vk uint8) {
	f := h.forms
	if f.vkDown[vk] {
		f.vkDown[vk] = false
		f.vkUpStock[vk] = true
		f.vkUpStamp[vk] = f.inputFrame + 1
		if f.vkDownUpStock[vk] == 1 {
			f.vkDownUpStock[vk] = 2
			f.vkDownUpStamp[vk] = f.inputFrame + 1
		}
	}
}

func (h *hostBridge) vkFlickStart(vk uint8) {
	if vk != vkLButton && vk != vkRButton && vk != vkMButton {
		return
	}
	h.forms.vkFlickStock[vk] = false
	h.forms.vkFlickStartSet[vk] = true
	h.forms.vkFlickStartX[vk] = h.forms.mouseX
	h.forms.vkFlickStartY[vk] = h.forms.mouseY
}

func (h *hostBridge) vkFlickEnd(vk uint8) {
	if vk != vkLButton && vk != vkRButton && vk != vkMButton {
		return
	}
	if !h.forms.vkFlickStartSet[vk] {
		return
	}
	h.forms.vkFlickStartSet[vk] = false
	dx := float64(h.forms.mouseX - h.forms.vkFlickStartX[vk])
	dy := float64(h.forms.mouseY - h.forms.vkFlickStartY[vk])
	dist := math.Hypot(dx, dy)
	if dist < 30 {
		return
	}
	h.forms.vkFlickAngle[vk] = math.Atan2(dx, dy)
	h.forms.vkFlickPixel[vk] = dist
	h.forms.vkFlickStock[vk] = true
	h.forms.vkFlickStamp[vk] = h.forms.inputFrame + 1
}

func (h *hostBridge) clearKeyStocks() {
	f := h.forms
	for i := range 256 {
		f.vkDownStock[i] = false
		f.vkUpStock[i] = false
		f.vkDownUpStock[i] = 0
		f.vkFlickStock[i] = false
		f.vkDownStamp[i], f.vkUpStamp[i], f.vkDownUpStamp[i], f.vkFlickStamp[i] = 0, 0, 0, 0
	}
	for i := range 32 {
		f.joyDownStock[i] = false
		f.joyUpStock[i] = false
		f.joyDownUpStock[i] = 0
		f.joyDownStamp[i], f.joyUpStamp[i], f.joyDownUpStamp[i] = 0, 0, 0
	}
	f.wheelDelta = 0
}

// beginInputFrame 递增输入帧号并清除过期边沿（盖戳 < 当前帧）。
// down_up 的中间态 1 跨帧保留（与 Rust clear_stocks 一致：只清已完成的 2）。
func (h *hostBridge) beginInputFrame() {
	f := h.forms
	f.inputFrame++
	cur := f.inputFrame
	for i := range 256 {
		if f.vkDownStamp[i] != 0 && f.vkDownStamp[i] < cur {
			f.vkDownStock[i] = false
			f.vkDownStamp[i] = 0
		}
		if f.vkUpStamp[i] != 0 && f.vkUpStamp[i] < cur {
			f.vkUpStock[i] = false
			f.vkUpStamp[i] = 0
		}
		if f.vkDownUpStock[i] == 2 && f.vkDownUpStamp[i] != 0 && f.vkDownUpStamp[i] < cur {
			f.vkDownUpStock[i] = 0
			f.vkDownUpStamp[i] = 0
		}
		if f.vkFlickStamp[i] != 0 && f.vkFlickStamp[i] < cur {
			f.vkFlickStock[i] = false
			f.vkFlickStamp[i] = 0
		}
	}
	for i := range 32 {
		if f.joyDownStamp[i] != 0 && f.joyDownStamp[i] < cur {
			f.joyDownStock[i] = false
			f.joyDownStamp[i] = 0
		}
		if f.joyUpStamp[i] != 0 && f.joyUpStamp[i] < cur {
			f.joyUpStock[i] = false
			f.joyUpStamp[i] = 0
		}
		if f.joyDownUpStock[i] == 2 && f.joyDownUpStamp[i] != 0 && f.joyDownUpStamp[i] < cur {
			f.joyDownUpStock[i] = 0
			f.joyDownUpStamp[i] = 0
		}
	}
	if f.wheelFrame < cur {
		f.wheelDelta = 0
	}
}

func (h *hostBridge) clearKeyboardStocks() {
	for i := range 256 {
		if i == vkLButton || i == vkRButton || i == vkMButton {
			continue
		}
		h.forms.vkDownStock[i] = false
		h.forms.vkUpStock[i] = false
		if h.forms.vkDownUpStock[i] == 2 {
			h.forms.vkDownUpStock[i] = 0
		}
		h.forms.vkFlickStock[i] = false
	}
}

func (h *hostBridge) clearMouseStocks() {
	for _, vk := range []uint8{vkLButton, vkRButton, vkMButton} {
		h.forms.vkDownStock[vk] = false
		h.forms.vkUpStock[vk] = false
		if h.forms.vkDownUpStock[vk] == 2 {
			h.forms.vkDownUpStock[vk] = 0
		}
		h.forms.vkFlickStock[vk] = false
	}
	h.forms.wheelDelta = 0
}

func (h *hostBridge) clearAllInput() {
	h.clearKeyStocks()
	clear(h.forms.vkDown[:])
	clear(h.forms.joyDown[:])
	h.forms.joypadModeActive = false
}

func (h *hostBridge) clearKeyboardAll() {
	for i := range 256 {
		if i == vkLButton || i == vkRButton || i == vkMButton {
			continue
		}
		h.forms.vkDown[i] = false
		h.forms.vkDownStock[i] = false
		h.forms.vkUpStock[i] = false
		h.forms.vkDownUpStock[i] = 0
		h.forms.vkFlickStock[i] = false
	}
}

func (h *hostBridge) consumeButtonDecide() {
	h.forms.vkDownStock[vkLButton] = false
	h.forms.vkUpStock[vkLButton] = false
	h.forms.vkDownUpStock[vkLButton] = 0
	h.keyDownSeen = false
}

func (h *hostBridge) useCurrentInput() {
	for i := range 256 {
		h.forms.vkDownStock[i] = false
		h.forms.vkUpStock[i] = false
		h.forms.vkDownUpStock[i] = 0
		h.forms.vkFlickStock[i] = false
	}
	for i := range 32 {
		h.forms.joyDownStock[i] = false
		h.forms.joyUpStock[i] = false
		h.forms.joyDownUpStock[i] = 0
	}
	h.forms.wheelDelta = 0
}

// vm.Host 的 SyncScriptInputFromRuntime/InputNextFrame 在单份状态模型下为 no-op
// （见 host.go）；BeginInputFrame 调用 beginInputFrame()。

func (h *hostBridge) keyEnabled(vk uint8) bool {
	// 鼠标键不走键盘禁用表（Rust key.rs 的原注释：标题脚本在快捷键被遮罩时仍查 mouse.left.*）。
	if vk == vkLButton || vk == vkRButton || vkMButton == vk {
		return true
	}
	return !h.forms.keyDisable[vk]
}

func (h *hostBridge) keyQuery(vkCode, op int64) int64 {
	if vkCode == exkeyDecide {
		return h.keyQueryEx(true, op)
	}
	if vkCode == exkeyCancel {
		return h.keyQueryEx(false, op)
	}
	if vkCode < 0 || vkCode > 255 {
		return 0
	}
	vk := uint8(vkCode)
	if !h.keyEnabled(vk) {
		if op == int64(vm.ELM_KEY_IS_UP) {
			return 1
		}
		return 0
	}
	f := h.forms
	switch op {
	case keyOpDir:
		var m int64
		if h.keyEnabled(0x25) && f.vkDown[0x25] {
			m |= 1
		}
		if h.keyEnabled(0x27) && f.vkDown[0x27] {
			m |= 2
		}
		if h.keyEnabled(0x26) && f.vkDown[0x26] {
			m |= 4
		}
		if h.keyEnabled(0x28) && f.vkDown[0x28] {
			m |= 8
		}
		return m
	case int64(vm.ELM_KEY_ON_DOWN):
		return boolInt64(f.vkDownStock[vk])
	case int64(vm.ELM_KEY_ON_UP):
		return boolInt64(f.vkUpStock[vk])
	case int64(vm.ELM_KEY_ON_DOWN_UP):
		return boolInt64(f.vkDownUpStock[vk] == 2)
	case int64(vm.ELM_KEY_IS_DOWN):
		return boolInt64(f.vkDown[vk])
	case int64(vm.ELM_KEY_IS_UP):
		return boolInt64(!f.vkDown[vk])
	case int64(vm.ELM_KEY_ON_FLICK):
		return boolInt64(f.vkFlickStock[vk])
	case int64(vm.ELM_KEY_GET_FLICK_PIXEL):
		return int64(f.vkFlickPixel[vk])
	case int64(vm.ELM_KEY_GET_FLICK_ANGLE):
		deg := 180 - f.vkFlickAngle[vk]*180/math.Pi
		return int64(deg * 10)
	case int64(vm.ELM_KEY_GET_FLICK_MM):
		return int64(f.vkFlickPixel[vk] * 25.4 / 96)
	}
	return 0
}

func (h *hostBridge) keyQueryEx(decide bool, op int64) int64 {
	keys := [3]uint8{vkRButton, 0x1B, 0x5A}
	if decide {
		keys = [3]uint8{vkLButton, 0x0D, 0x58}
	}
	anyEnabled := func(pred func(uint8) bool) bool {
		for _, k := range keys {
			if h.keyEnabled(k) && pred(k) {
				return true
			}
		}
		return false
	}
	f := h.forms
	switch op {
	case int64(vm.ELM_KEY_ON_DOWN):
		return boolInt64(anyEnabled(func(k uint8) bool { return f.vkDownStock[k] }))
	case int64(vm.ELM_KEY_ON_UP):
		return boolInt64(anyEnabled(func(k uint8) bool { return f.vkUpStock[k] }))
	case int64(vm.ELM_KEY_ON_DOWN_UP):
		return boolInt64(anyEnabled(func(k uint8) bool { return f.vkDownUpStock[k] == 2 }))
	case int64(vm.ELM_KEY_IS_DOWN):
		return boolInt64(anyEnabled(func(k uint8) bool { return f.vkDown[k] }))
	case int64(vm.ELM_KEY_IS_UP):
		for _, k := range keys {
			if h.keyEnabled(k) && f.vkDown[k] {
				return 0
			}
		}
		return 1
	}
	return 0
}

func boolInt64(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// --- 表单分派 ----------------------------------------------------------------

// keyCommand 处理 GLOBAL.KEY（链 [24, ELM_ARRAY, vk, op] 或 [24, vk, op]）与
// KEYLIST 的数组形态（Rust 中两者共用 form 24，数组形态归 keylist）。
func (h *hostBridge) keyCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if len(chain) < 3 {
		return false
	}
	// KEYLIST 子操作（无数组下标时）：WAIT/WAIT_FORCE/CLEAR/NEXT。
	if chain[1] != vm.ElmArray && len(chain) == 2 {
		return false
	}
	var vk, op int64
	if chain[1] == vm.ElmArray {
		if len(chain) < 4 {
			h.StackPush(vm.ElementValue(append([]int32(nil), chain...)))
			return true
		}
		vk, op = int64(chain[2]), int64(chain[3])
		// KEYLIST 数组形态的尾随操作也可能是子操作码（keylist.rs 以 chain[3] 为 key_op，
		// 与 KEY 的 op 同值域）；统一走 keyQuery，两者语义一致。
		_ = op
	} else {
		vk, op = int64(chain[1]), int64(chain[2])
	}
	h.StackPush(vm.IntValue(h.keyQuery(vk, op)))
	return true
}

func (h *hostBridge) keylistCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if len(chain) < 2 {
		return false
	}
	switch op := chain[1]; op {
	case vm.ElmArray: // ElmArray 本身就是 -1（testcase 别名与 canonical 同值）
		if len(chain) == 3 {
			h.StackPush(vm.ElementValue(append([]int32(nil), chain...)))
			return true
		}
		if len(chain) < 4 {
			return false
		}
		h.StackPush(vm.IntValue(h.keyQuery(int64(chain[2]), int64(chain[3]))))
		return true
	case vm.ELM_KEYLIST_WAIT:
		h.waitInputKey(false)
		return true
	case vm.ELM_KEYLIST_WAIT_FORCE:
		h.waitInputKey(true)
		return true
	case vm.ELM_KEYLIST_CLEAR:
		h.clearKeyboardAll()
		return true
	case vm.ELM_KEYLIST_NEXT:
		h.clearKeyboardStocks()
		return true
	}
	return false
}

// waitInputKey 进入"等任意键"等待（KEYLIST.WAIT）。force 时无视 skip 禁用标志。
func (h *hostBridge) waitInputKey(force bool) {
	h.waitKind = waitKey
	h.waitKeyForce = force
	h.blockGen++
	h.RequestProcBoundary(vm.ProcTimeWait)
}

func (h *hostBridge) mouseCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if len(chain) < 2 {
		return false
	}
	f := h.forms
	switch chain[1] {
	case vm.ELM_MOUSE_CLEAR:
		h.useCurrentInput()
	case vm.ELM_MOUSE_NEXT:
		h.clearMouseStocks()
	case vm.ELM_MOUSE_POS_X, vm.ELM_MOUSE_GET_POS_X:
		h.StackPush(vm.IntValue(int64(f.mouseX)))
	case vm.ELM_MOUSE_POS_Y, vm.ELM_MOUSE_GET_POS_Y:
		h.StackPush(vm.IntValue(int64(f.mouseY)))
	case vm.ELM_MOUSE_GET_POS:
		assigned := 0
		for _, a := range args {
			if elm, ok := a.AsElement(); ok {
				if assigned == 0 {
					h.assignToChain(elm, vm.IntValue(int64(f.mouseX)))
					assigned++
				} else if assigned == 1 {
					h.assignToChain(elm, vm.IntValue(int64(f.mouseY)))
					break
				}
			}
		}
	case vm.ELM_MOUSE_SET_POS:
		// An omitted (or non-integer) coordinate retains that axis.
		for i, coord := range [...]*int32{&f.mouseX, &f.mouseY} {
			if i < len(args) {
				if value, ok := args[i].AsI64(); ok {
					*coord = int32(value)
				}
			}
		}
		f.mousePosValid = true
		f.joypadModeActive = false
	case vm.ELM_MOUSE_WHEEL:
		d := f.wheelDelta
		f.wheelDelta, f.wheelFrame = 0, 0
		h.StackPush(vm.IntValue(d))
	case vm.ELM_MOUSE_LEFT:
		if len(chain) == 2 {
			h.StackPush(vm.ElementValue(append([]int32(nil), chain...)))
		} else {
			h.StackPush(vm.IntValue(h.keyQuery(vkLButton, int64(chain[2]))))
		}
	case vm.ELM_MOUSE_RIGHT:
		if len(chain) == 2 {
			h.StackPush(vm.ElementValue(append([]int32(nil), chain...)))
		} else {
			h.StackPush(vm.IntValue(h.keyQuery(vkRButton, int64(chain[2]))))
		}
	default:
		return false
	}
	return true
}

func (h *hostBridge) inputCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if len(chain) < 2 {
		return false
	}
	switch chain[1] {
	case vm.ELM_INPUT_CLEAR:
		h.clearAllInput()
	case vm.ELM_INPUT_NEXT:
		// A menu loop may call NEXT between a touch down and its release.
		// Only completed pairs expire; clearing an armed pair loses the tap.
		h.clearKeyboardStocks()
		h.clearMouseStocks()
		clear(h.forms.joyDownStock[:])
		clear(h.forms.joyUpStock[:])
		for i, state := range h.forms.joyDownUpStock {
			if state == 2 {
				h.forms.joyDownUpStock[i] = 0
			}
		}
	case vm.ELM_INPUT_DECIDE:
		if len(chain) == 2 {
			h.StackPush(vm.ElementValue(append([]int32(nil), chain...)))
		} else {
			h.StackPush(vm.IntValue(h.keyQuery(exkeyDecide, int64(chain[2]))))
		}
	case vm.ELM_INPUT_CANCEL:
		if len(chain) == 2 {
			h.StackPush(vm.ElementValue(append([]int32(nil), chain...)))
		} else {
			h.StackPush(vm.IntValue(h.keyQuery(exkeyCancel, int64(chain[2]))))
		}
	default:
		return false
	}
	return true
}

func (h *hostBridge) joypadCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if len(chain) < 4 || chain[1] != 0 || chain[2] != vm.ElmArray {
		return false
	}
	if len(chain) == 4 {
		h.StackPush(vm.ElementValue(append([]int32(nil), chain...)))
		return true
	}
	keyNo := chain[3]
	if keyNo < 0 || keyNo >= 32 {
		h.StackPush(vm.IntValue(0))
		return true
	}
	idx := int(keyNo)
	f := h.forms
	// cfg 的 AB/XY 交换（config.sav 原生配置）与会话内标志并取（Rust joypad.rs 同序）。
	swapAB := f.joySwapAB || (h.s != nil && h.s.nativeConfig.JoypadSwapAB)
	swapXY := f.joySwapXY || (h.s != nil && h.s.nativeConfig.JoypadSwapXY)
	if swapAB {
		if idx == 0 {
			idx = 1
		} else if idx == 1 {
			idx = 0
		}
	}
	if swapXY {
		if idx == 2 {
			idx = 3
		} else if idx == 3 {
			idx = 2
		}
	}
	var v bool
	switch chain[4] {
	case vm.ELM_KEY_ON_DOWN:
		v = f.joyDownStock[idx]
	case vm.ELM_KEY_ON_UP:
		v = f.joyUpStock[idx]
	case vm.ELM_KEY_ON_DOWN_UP:
		v = f.joyDownUpStock[idx] == 2
	case vm.ELM_KEY_IS_DOWN:
		v = f.joyDown[idx]
	case vm.ELM_KEY_IS_UP:
		v = !f.joyDown[idx]
	default:
		return false
	}
	h.StackPush(vm.IntValue(boolInt64(v)))
	return true
}

// assignToChain 把值写回元素链指向的属性。优先走 VM 的 execAssign
// （与脚本赋值同语义，用户变量/舞台对象都能落字）；VM 不可用或失败时
// 回退旧的 session 影子列表布局（[form, ARRAY, idx] 与 [form, key]），
// 保证极端链形下也不丢值。
func (h *hostBridge) assignToChain(chain []int32, value vm.Value) {
	if len(chain) == 0 {
		return
	}
	if h.s != nil && h.s.vm != nil {
		if err := h.s.vm.AssignToChain(chain, value); err == nil {
			return
		} else {
			core.Logf("siglus: assign to chain %v via VM failed (%v), falling back to session lists", chain, err)
		}
	}
	formID := uint32(max(0, chain[0]))
	if len(chain) >= 3 && chain[1] == vm.ElmArray {
		idx := int(chain[2])
		if idx < 0 {
			return
		}
		if s, ok := value.AsStr(); ok {
			l := h.forms.strLists[formID]
			for len(l) <= idx {
				l = append(l, "")
			}
			l[idx] = s
			h.forms.strLists[formID] = l
		} else if n, ok := value.AsI64(); ok {
			l := h.forms.intLists[formID]
			for len(l) <= idx {
				l = append(l, 0)
			}
			l[idx] = int32(n)
			h.forms.intLists[formID] = l
		}
		return
	}
	if len(chain) >= 2 {
		key := chain[1]
		if len(chain) > 2 {
			key = chainKey32(chain[1:])
		}
		h.storeOrPushProp(formID, key, vm.CallMeta{AlID: 1}, []vm.Value{value})
		// storeOrPushProp 会压栈 0，GET_POS 是命令形态需清掉。
		h.StackClear()
	}
}

// --- 平台事件入口 --------------------------------------------------------------

// recordPointer 记录指针坐标与鼠标键边沿（在既有 pressAdvance 语义之外）。
func (h *hostBridge) recordPointer(op uint32, x, y int32) {
	if h.s != nil {
		if rt := h.s.activeButtonStage(); rt != nil {
			rt.ClearButtonFocus()
		}
	}
	f := h.forms
	if !f.mousePosValid || x != f.mouseX || y != f.mouseY {
		h.lastMouseMove = time.Now()
	}
	f.mouseX, f.mouseY, f.mousePosValid = x, y, true
	switch op {
	case 1: // press
		h.vkSetDown(vkLButton)
		h.vkFlickStart(vkLButton)
	case 2: // release
		h.vkFlickEnd(vkLButton)
		h.vkSetUp(vkLButton)
	case 3: // tap
		h.vkSetDown(vkLButton)
		h.vkFlickStart(vkLButton)
		h.vkFlickEnd(vkLButton)
		h.vkSetUp(vkLButton)
	case 4: // right-click
		h.vkSetDown(vkRButton)
		h.vkFlickStart(vkRButton)
		h.vkFlickEnd(vkRButton)
		h.vkSetUp(vkRButton)
	}
}

// handleKeyNavigation 处理选择/标题/分组等待中的键盘导航与取消。
// 返回 true 表示按键已被导航消费（调用方不应再当推进键）。
func (h *hostBridge) handleKeyNavigation(vk uint8) bool {
	if h.forms.backlogActive {
		switch vk {
		case 0x1b, 0x5a, 0x08, 0x0d, 0x20:
			h.clearHostMenuWait()
		case 0x21:
			h.scrollBacklog(-h.backlogView.pageSize())
		case 0x22:
			h.scrollBacklog(h.backlogView.pageSize())
		case 0x25, 0x26:
			h.scrollBacklog(-1)
		case 0x27, 0x28:
			h.scrollBacklog(1)
		}
		return true
	}
	// SELBTN 选项优先于舞台按钮导航与通用推进：上下/Enter/Esc 直接驱动
	// 选择光标与决定，其余按键在选项已就绪时也被吞掉（Rust _ => true）。
	if h.selbtnActive() {
		return h.selbtnKey(vk)
	}
	isDecide := vk == 0x0D || vk == 0x58 || vk == 0x20
	isCancel := vk == 0x1B || vk == 0x5A
	// Esc/取消：释放通用键等待、可取消的选择、回退菜单。
	if isCancel {
		if h.hostMenuWait != nil {
			h.clearHostMenuWait()
			h.scriptNeedsPump = true
			return true
		}
		if h.waitKind == waitKey {
			h.endWaitKey(-1)
			return true
		}
		if h.waitKind == waitSelection && h.choiceCanCancel {
			h.choose(-1)
			return true
		}
	}
	// 舞台接收方向键与 Enter，普通选择和标题菜单保留各自的焦点。
	var dx, dy int32
	switch vk {
	case 0x25: // 左
		dx = -1
	case 0x27: // 右
		dx = 1
	case 0x26: // 上
		dy = -1
	case 0x28: // 下
		dy = 1
	}
	if st := h.s.activeButtonStage(); st != nil && !h.pointerDown && h.waitKind != waitSelection {
		if vk == 0x0D {
			if point, ok := st.FocusedButtonPoint(); ok {
				// 合成与真实鼠标相同的边沿，让 KEY 查询、组结果与按钮回调使用同一条路径。
				for _, op := range [...]uint32{0, 1, 2} {
					h.recordPointer(op, int32(point.X), int32(point.Y))
					h.pointer(op)
				}
				return true
			}
		} else if dx != 0 || dy != 0 {
			if point, ok := st.MoveButtonFocus(dx, dy); ok {
				h.forms.mouseX, h.forms.mouseY, h.forms.mousePosValid = int32(point.X), int32(point.Y), true
				h.pointer(0)
				return true
			}
		}
	}
	if dx != 0 || dy != 0 {
		if h.waitKind == waitSelection && len(h.choicesList) > 0 {
			h.moveChoiceFocus(int(dx + dy))
			return true
		}
		if h.titleMenuActive() {
			items := h.s.TitleMenuItemsLocked()
			h.moveTitleFocus(items, int(dx+dy))
			return true
		}
		return false
	}
	if isDecide {
		if h.waitKind == waitSelection && len(h.choicesList) > 0 {
			h.activateFocusedChoice()
			return true
		}
		if h.titleMenuActive() {
			items := h.s.TitleMenuItemsLocked()
			if h.focusIndex >= 0 && h.focusIndex < len(items) && items[h.focusIndex].Enabled {
				key := items[h.focusIndex].Key
				// SelectTitleItem 自带锁：经内部版本分派避免重入死锁。
				h.selectTitleItemLocked(key)
				return true
			}
			return true
		}
	}
	return false
}

// moveChoiceFocus 移动选择焦点（环绕、跳过 Disabled 项）。
func (h *hostBridge) moveChoiceFocus(delta int) {
	n := len(h.choicesList)
	if n == 0 {
		return
	}
	if delta == 0 {
		delta = 1
	}
	for step := 0; step < n; step++ {
		h.focusIndex = ((h.focusIndex+delta)%n + n) % n
		if !h.choicesList[h.focusIndex].Disabled {
			return
		}
	}
}

// activateFocusedChoice 以当前焦点项决定（焦点落在 Disabled 上时顺延找首个可用项）。
func (h *hostBridge) activateFocusedChoice() {
	n := len(h.choicesList)
	if n == 0 {
		return
	}
	for step := 0; step < n; step++ {
		idx := (h.focusIndex + step) % n
		if !h.choicesList[idx].Disabled {
			h.focusIndex = idx
			h.choose(h.choicesList[idx].Value)
			return
		}
	}
}

func (h *hostBridge) moveTitleFocus(items []core.TitleMenuItem, delta int) {
	if len(items) == 0 {
		return
	}
	if delta == 0 {
		delta = 1
	}
	for step := 0; step < len(items); step++ {
		h.focusIndex = ((h.focusIndex+delta)%len(items) + len(items)) % len(items)
		if items[h.focusIndex].Enabled {
			return
		}
	}
}

// PressKey 实现 core.KeyReceiver：Dart 传 Windows VK 码。
// 语义与 ShiinaRio 一致：down → 跑一帧 → up（up 边沿在下一帧可见）。
func (s *Session) PressKey(code uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil || code > 255 {
		return s.step, nil
	}
	// SCRIPT 的键盘门控：Ctrl 禁用、逐键禁用表、R 键忽略（SET_KEY_DISABLE /
	// SET_CTRL_SKIP_DISABLE / IGNORE_R_ON）。被门控的键直接吞掉不入账。
	st := &s.host.script
	if st.keyDisable[code] || (code == 0x11 && st.ctrlDisable) || (code == 0x52 && st.ignoreRFlag) {
		return s.step, nil
	}
	s.host.vkSetDown(uint8(code))
	s.host.keyDownSeen = true
	nav := s.host.handleKeyNavigation(uint8(code))
	if !nav && s.host.waitKind == waitKey {
		// 通用键等待遇到决定/取消键走既有推进路径（见 playback 的合并口径）。
		if code == 0x0D || code == 0x58 || code == 0x20 || code == 0x1B || code == 0x5A {
			s.host.pressAdvance()
		}
	}
	step := s.pump()
	s.host.vkSetUp(uint8(code))
	return step, nil
}

// Wheel 实现 core.WheelReceiver。
func (s *Session) Wheel(delta int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil {
		return core.StepFaulted, errNotOpen
	}
	s.host.recordWheel(delta)
	return s.pump(), nil
}

func (h *hostBridge) recordWheel(delta int32) {
	if h.forms.backlogActive {
		h.scrollBacklog(int(delta))
		return
	}
	h.forms.wheelDelta += int64(delta)
	h.forms.wheelFrame = h.forms.inputFrame + 1
	h.forms.joypadModeActive = false
	h.scriptNeedsPump = true
}
