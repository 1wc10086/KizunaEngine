// 输入与等待：input.c 的宿主适配，以及 VM 协程握手。
//
// 上游是阻塞式主循环：keywait/消息等待/选择循环都直接卡在 C 调用栈里，靠
// SDL 事件泵继续。Go 不能在大命令中间把调用栈还给宿主，所以这里让 VM 跑在
// 一条常驻 goroutine 上：
//
//	宿主 Run/Advance/Pointer/... -> reqCh -> VM 继续执行
//	VM 阻塞命令（keywait 等）   -> respCh -> 宿主拿到 Step
//
// 阻塞原语在内部发响应、再等下一个请求；命令代码因此可以保持上游的阻塞写法。
// 读档时向阻塞中的 VM 发 cancel，panic 会一路展开到 handleRequest 的 recover，
// 旧执行栈被丢弃后从存档位置重新开始。
package engine

import (
	"fmt"
	"math"

	"kizuna/enginego/core"
)

// 输入事件种类。
const (
	evPointer = iota
	evKey
	evWheel
	evAdvance
	evChoice
)

// inputEvent 是宿主一次调用的输入载荷。
type inputEvent struct {
	kind      int
	pointerOp uint32
	x, y      int32
	key       uint32
	keyDown   bool
	wheel     int32
	choice    int
}

// vmRequest 是宿主发给 VM 协程的一条请求。
type vmRequest struct {
	budget int
	event  *inputEvent
	cancel bool
	nowMS  int64
}

// vmResponse 是 VM 让出时交给宿主的快照。
type vmResponse struct {
	step core.Step
	err  error
}

// cancelVM 是“丢弃当前执行栈”的哨兵 panic，只在读档/重启时用。
type cancelVM struct{}

// 等待标志（input.h）。
const (
	keywaitNoncancelable  = 0
	keywaitCancelable     = 1
	keywaitSkippable      = 2
	keywaitCtrlCancelable = 4
)

// System35 的逻辑键位。
const (
	sys35KeyNull  = 0
	sys35KeyUP    = 1
	sys35KeyDOWN  = 2
	sys35KeyLEFT  = 4
	sys35KeyRIGHT = 8
	sys35KeyRET   = 16
	sys35KeySPC   = 32
	sys35KeyESC   = 64
	sys35KeyTAB   = 128
)

// numKeycodes 对应 input.h 的 NUM_KEYCODES。
const numKeycodes = 256

// 常用键码（input.h 的 enum keycode，数值沿用 Windows VK）。
const (
	keyMouseLeft   = 0x01
	keyMouseRight  = 0x02
	keyControl     = 0x03
	keyMouseMiddle = 0x04
	keyBackspace   = 0x08
	keyTab         = 0x09
	keyReturn      = 0x0d
	keyShift       = 0x10
	keyCtrl        = 0x11
	keyAlt         = 0x12
	keyEscape      = 0x1b
	keySpace       = 0x20
	keyPageUp      = 0x21
	keyPageDown    = 0x22
	keyEnd         = 0x23
	keyHome        = 0x24
	keyLeft        = 0x25
	keyUp          = 0x26
	keyRight       = 0x27
	keyDown        = 0x28
	keyF1          = 0x70
)

// hakIgnoreMask/hakReleasewaitMask 对应 input.c 的 static 掩码。
var (
	// 掩码按 32 位位运算使用：0xffffffff 在无类型常量赋给 int 时于 32 位平台
	// 溢出，显式声明为 uint32/int64 不合适（与 int 变量运算需同型），
	// 用 ^uint(0) 转换回 int 保证按 int 宽度取全 1。
	hakIgnoreMask      = -1 // 0xffffffff 在 32 位补码下的值
	hakReleasewaitMask = (0 << 0) | (0 << 1) | (0 << 2) | (0 << 3) |
		(1 << 4) | (0 << 5) | (0 << 6) | (0 << 7)
)

// startVM 启动 VM 协程（Open 时调用一次）。
func (e *Engine) startVM() {
	if e.vmStarted {
		return
	}
	e.reqCh = make(chan vmRequest)
	e.respCh = make(chan vmResponse)
	e.vmQuit = false
	e.vmStarted = true
	go e.vmLoop()
}

// vmLoop 是 VM 协程主体：一次处理一个宿主请求。
func (e *Engine) vmLoop() {
	for req := range e.reqCh {
		e.handleRequest(req)
		if e.vmQuit {
			return
		}
	}
}

// handleRequest 执行到预算耗尽或阻塞命令让出为止。
func (e *Engine) handleRequest(req vmRequest) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(cancelVM); ok {
				// 读档/重启：旧执行栈作废，回应一个空步让调用方继续。
				e.respond(core.StepContinue, nil)
				return
			}
			e.LastErr = panicError(r)
			logPanic(r)
			e.respond(core.StepFaulted, fmt.Errorf("%s", e.LastErr))
		}
	}()
	if req.cancel {
		// VM 已经停在请求边界（没有阻塞中的命令栈），取消只是一个空操作。
		e.respond(core.StepContinue, nil)
		return
	}
	e.cmdBudget = req.budget
	if e.cmdBudget <= 0 {
		e.cmdBudget = commandBudget
	}
	e.nowMS = maxInt64(e.nowMS, req.nowMS)
	if req.event != nil {
		e.applyEvent(req.event)
	}
	for e.cmdBudget > 0 && !e.IsQuit {
		e.CurrentPage = e.Page
		e.CurrentAddr = e.Index
		e.execCommand()
		e.cmdBudget--
		e.schedOnCommand()
		if e.sched.yieldRequested && !e.IsQuit {
			// schedYield 内部 sleep 会与宿主握手并换回一份新预算，
			// 返回后直接继续执行即可。
			e.schedYield()
		}
	}
	if e.IsQuit && e.Restart {
		if err := e.restartScript(); err != nil {
			e.fatal("xsystem35: restart: %v", err)
		}
	}
	step := core.StepContinue
	if e.IsQuit {
		step = core.StepFinished
	}
	e.respond(step, nil)
}

// respond 把快照交给宿主。只在宿主正等待时调用（一问一答）。
func (e *Engine) respond(step core.Step, err error) {
	if e.inputPulseRead {
		e.inputPulse = 0
		e.inputPulseRead = false
	}
	if e.mousePulseRead {
		e.inputPulse &^= e.mousePulse
		e.mousePulse = 0
		e.mousePulseRead = false
	}
	e.Step = step
	e.respCh <- vmResponse{step: step, err: err}
}

// submit 发送请求并等待 VM 让出。所有宿主入口都经过它。
func (e *Engine) submit(ev *inputEvent) (core.Step, error) {
	if !e.vmStarted {
		e.startVM()
	}
	e.reqCh <- vmRequest{budget: commandBudget, event: ev, nowMS: e.hostNowMS}
	resp := <-e.respCh
	return resp.step, resp.err
}

// applyEvent 把输入事件写进键/鼠标状态（event.c 的状态更新部分）。
func (e *Engine) applyEvent(ev *inputEvent) {
	if ev == nil {
		return
	}
	e.schedOnEvent(schedInputCheckHit)
	switch ev.kind {
	case evPointer:
		if ev.pointerOp != 7 {
			e.mouseX, e.mouseY = int(ev.x), int(ev.y)
		}
		switch ev.pointerOp {
		case 1:
			e.mouseButton |= 1
			e.rawKey[keyMouseLeft] = true
			// 手机轻触可能在剧本下一次轮询前结束。先保留按下沿，
			// 等鼠标或按键查询观察到后再清除，实体长按仍由 mouseButton 表示。
			e.mousePulse |= sys35KeyRET
			e.inputPulse |= sys35KeyRET
		case 2, 7:
			e.mouseButton &^= 1
			e.rawKey[keyMouseLeft] = false
			if ev.pointerOp == 7 {
				e.mousePulse &^= sys35KeyRET
				e.inputPulse &^= sys35KeyRET
			}
		case 3:
			e.mouseButton &^= 1
			e.rawKey[keyMouseLeft] = false
			e.mousePulse |= sys35KeyRET
			e.inputPulse |= sys35KeyRET
		case 4:
			e.mousePulse |= sys35KeySPC
			e.inputPulse |= sys35KeySPC
		}
	case evKey:
		vk := int(ev.key & 0xffff)
		down := ev.keyDown && ev.key&0x10000 == 0
		if vk >= 0 && vk < numKeycodes {
			e.rawKey[vk] = down
			if down {
				e.inputPulse |= e.keyBit(vk)
			}
		}
	case evWheel:
		if ev.wheel > 0 {
			e.wheelBack += int(ev.wheel)
		} else {
			e.wheelFwd += int(-ev.wheel)
		}
	case evChoice:
		e.pendingChoice = ev.choice
	case evAdvance:
		e.inputPulse |= sys35KeyRET
	}
}

// keyBit 把一个 VK 键码映射到 SYS35KEY 位（event_get_key 的同一映射）。
func (e *Engine) keyBit(vk int) int {
	switch vk {
	case keyUp:
		return sys35KeyUP
	case keyDown:
		return sys35KeyDOWN
	case keyLeft:
		return sys35KeyLEFT
	case keyRight:
		return sys35KeyRIGHT
	case keyReturn:
		return sys35KeyRET
	case keySpace:
		return sys35KeySPC
	case keyEscape:
		return sys35KeyESC
	case keyTab:
		return sys35KeyTAB
	}
	return 0
}

// getKeyInfo 对应 event_get_key：读取当前按键状态。
func (e *Engine) getKeyInfo() int {
	e.schedOnEvent(schedInputCheckMiss)
	rt := 0
	for vk := 0; vk < numKeycodes; vk++ {
		if !e.rawKey[vk] {
			continue
		}
		rt |= e.keyBit(vk)
	}
	return rt
}

// setCursorLocation 移动虚拟指针，后续输入查询能读到与脚本一致的位置。
func (e *Engine) setCursorLocation(x, y int, dibCoordinates bool) {
	if !e.AGS.CheckParamXY(&x, &y) {
		return
	}
	if dibCoordinates {
		x -= e.AGS.ViewArea.X
		y -= e.AGS.ViewArea.Y
	}
	if !e.AGS.MouseWarpEnabled {
		if !e.IsS380 {
			e.mouseX, e.mouseY = x, y
			e.sleep(e.AGS.GetCursorMoveTime())
		}
		return
	}
	x0, y0 := e.mouseX, e.mouseY
	dx, dy := x-x0, y-y0
	for i := 1; i < 8; i++ {
		e.mouseX = x0 + ((dx*i*i*i)>>9) - ((3*dx*i*i)>>6) + ((3*dx*i)>>3)
		e.mouseY = y0 + ((dy*i*i*i)>>9) - ((3*dy*i*i)>>6) + ((3*dy*i)>>3)
		e.sleep(e.AGS.GetCursorMoveTime() / 7)
	}
	e.mouseX, e.mouseY = x, y
}

// getMouseInfo 对应 event_get_mouse：返回鼠标键位对应的 SYS35KEY 位，
// 并把当前鼠标位置写回 p（p 是 DIB 坐标，需要加上 view area 原点）。
func (e *Engine) getMouseInfo(x, y *int, isDibGeo bool) int {
	e.schedOnEvent(schedInputCheckMiss)
	*x, *y = e.mouseX, e.mouseY
	if isDibGeo {
		*x += e.AGS.ViewArea.X
		*y += e.AGS.ViewArea.Y
	}
	// 点击须保留到剧本实际轮询。VM 让出后释放，下一帧可以观察到松开。
	e.mousePulseRead = e.mousePulse != 0
	return e.mouseButtonBits() | e.mousePulse
}

func (e *Engine) mouseButtonBits() int {
	bits := 0
	if e.mouseButton&1 != 0 {
		bits |= sys35KeyRET
	}
	if e.mouseButton&4 != 0 {
		bits |= sys35KeySPC
	}
	return bits
}

// getInputInfo 对应 sys_getInputInfo：鼠标 + 键盘 + 手柄（手柄映射为 0）。
func (e *Engine) getInputInfo() int {
	// IK6 轮询与持续按住的实体按键不同。触摸脉冲在本次执行片内可见，
	// 让出后清掉，剧本随后轮询松开时才不会一直读到已结束的点击。
	e.inputPulseRead = e.inputPulse != 0
	e.mousePulseRead = e.mousePulse != 0
	return e.mouseButtonBits() | e.getKeyInfo() | e.inputPulse
}

// getJoyInfo 对应 sys_getJoyInfo（Android 上没有手柄设备时恒 0）。
func (e *Engine) getJoyInfo() int { return 0 }

// getWheelInfo 对应 sys_getWheelInfo。
func (e *Engine) getWheelInfo(forward, back *VMVar) {
	*forward = VMVar(e.wheelFwd)
	*back = VMVar(e.wheelBack)
}

// clearWheelInfo 对应 sys_clearWheelInfo。
func (e *Engine) clearWheelInfo() { e.wheelFwd, e.wheelBack = 0, 0 }

// setHakKeyMode 对应 set_hak_keymode。
func setHakKeyMode(key, mode int) {
	flg := 1 << key
	if mode == 2 {
		hakIgnoreMask |= flg
	} else {
		hakIgnoreMask ^= flg
		if mode == 0 {
			hakReleasewaitMask &^= flg
		} else {
			hakReleasewaitMask |= flg
		}
	}
}

// waitFrame 在 scheduler 要求让出时使用：先把 StepContinue 交给宿主，
// 等下一次请求再继续。
func (e *Engine) waitFrame() {
	e.Step = core.StepContinue
	e.respond(core.StepContinue, nil)
	req := <-e.reqCh
	if req.cancel {
		panic(cancelVM{})
	}
	e.cmdBudget = req.budget
	e.nowMS = maxInt64(e.nowMS, req.nowMS)
	if req.event != nil {
		e.applyEvent(req.event)
	}
}

// blockWait 是阻塞原语的核心：
//   - 把当前 Step 交给宿主；
//   - 等下一个请求；
//   - 把输入写进状态后调用 ready 判断条件是否满足；
//   - 不满足就更新 Step/WaitMS 再让出。
//
// ready 可以修改 e.Step/e.waitMS 来表达下一轮要报告的状态。
func (e *Engine) blockWait(step core.Step, waitMS int, ready func() bool) {
	e.Step = step
	e.waitMS = waitMS
	for {
		e.respond(e.Step, nil)
		req := <-e.reqCh
		if req.cancel {
			panic(cancelVM{})
		}
		e.cmdBudget = req.budget
		e.nowMS = maxInt64(e.nowMS, req.nowMS)
		if req.event != nil {
			e.applyEvent(req.event)
		}
		if ready() {
			e.Step = core.StepContinue
			e.waitMS = 0
			return
		}
	}
}

// sleep 对应 sys_sleep：阻塞指定毫秒。宿主在此期间发来的事件不会取消它
// （与上游 sleep 一样），但会推进 VM 时钟。
func (e *Engine) sleep(msec int) {
	if msec <= 0 {
		return
	}
	deadline := e.nowMS + int64(msec)
	e.blockWait(core.StepWait, msec, func() bool {
		remaining := deadline - e.nowMS
		if remaining <= 0 {
			return true
		}
		e.waitMS = int(remaining)
		return false
	})
	// 对应 sys_sleep/sys_wait_vsync：一次实际让出后重新开始计数，
	// 否则触及上限后每条指令都会再次休眠。
	e.schedOnEvent(schedSleep)
}

// keyWait 对应 sys_keywait：最多等 msec 毫秒，返回 SYS35KEY 位组合。
// msec 用 math.MaxInt32 表示无限等待（上游 INT_MAX）。
func (e *Engine) keyWait(msec int, flags int) int {
	e.texthookKeywait()
	if flags&keywaitSkippable != 0 && e.msgSkipIsSkipping() {
		if e.MsgSkip.Flags&msgskipStopOnClick != 0 {
			key := e.getInputInfo()
			if key != 0 {
				e.msgSkipActivate(false)
			}
			return key
		}
		return 0
	}

	deadline := int64(math.MaxInt64)
	if msec != math.MaxInt32 {
		deadline = e.nowMS + int64(msec)
	}
	step := core.StepWait
	if msec == math.MaxInt32 {
		step = core.StepAwaitInput
	}
	e.waitMS = msec
	key := 0
	e.blockWait(step, msec, func() bool {
		e.tickBackgroundAnimation()
		e.schedOnEvent(schedSleep)
		key = e.getInputInfo()
		if flags&keywaitSkippable != 0 && e.msgSkipIsSkipping() {
			return true
		}
		if flags&keywaitCancelable != 0 && key != 0 {
			e.mousePulseRead = e.mousePulse != 0
			e.inputPulse = 0
			return true
		}
		if flags&keywaitCtrlCancelable != 0 && e.rawKey[keyCtrl] {
			return true
		}
		if e.nowMS >= deadline {
			key = 0
			return true
		}
		if deadline != math.MaxInt64 {
			e.waitMS = int(deadline - e.nowMS)
			e.Step = core.StepWait
		} else {
			e.Step = core.StepAwaitInput
		}
		return false
	})
	return key
}

// keyReleaseWait 对应 sys_key_releasewait：等按键松开。
//
// 在触摸宿主上“抬起”不是必达事件；为避免死等，最多轮询 1 秒。
func (e *Engine) keyReleaseWait(key int, ziMaskEnabled bool) {
	mask := -1 // 等价 0xffffffff 掩码，避免常量转 int 在 32 位平台溢出
	if ziMaskEnabled {
		mask = hakReleasewaitMask
	}
	for !e.IsQuit && key&mask != 0 {
		key = e.keyWait(50, keywaitNoncancelable)
	}
}

// hitAnyKey 对应 sys_hit_any_key。
func (e *Engine) hitAnyKey() {
	if e.msgSkipIsSkipping() {
		if e.MsgSkip.Flags&msgskipStopOnClick != 0 && e.getInputInfo() != 0 {
			e.msgSkipActivate(false)
		}
		e.sleep(30)
		return
	}

	e.msgHitAnyKey()

	if e.messageWaitCancelled {
		e.messageWaitCancelled = false
		// 消费掉取消消息等待的那次输入。
		key := 0
		for !e.IsQuit && key&hakIgnoreMask == 0 {
			key = e.keyWait(math.MaxInt32, keywaitCancelable)
		}
		for !e.IsQuit && key&hakReleasewaitMask != 0 {
			key = e.keyWait(100, keywaitCancelable)
		}
	}

	key := 0
	for !e.IsQuit && !e.msgSkipIsSkipping() && key&hakIgnoreMask == 0 {
		key = e.keyWait(100, keywaitCancelable|keywaitSkippable)
	}
	for !e.IsQuit && !e.msgSkipIsSkipping() && key&hakReleasewaitMask != 0 {
		// Android 的 tap 是“按下+抬起”的脉冲，没有按住状态可等；
		// 继续轮询只会给每句对白多 100ms 延迟。
		if e.mouseButton == 0 && e.getKeyInfo() == 0 {
			break
		}
		key = e.keyWait(100, keywaitCancelable|keywaitSkippable)
	}
}

// maybeStartVM 在 Open 之后启动协程；New 时还不需要。
func (e *Engine) maybeStartVM() {
	if !e.vmStarted {
		e.startVM()
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
