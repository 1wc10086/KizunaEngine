// 精灵子系统（移动/事件/消息/选择/菜单/等待/地震）：sprite_move.c、
// sprite_event.c、sprite_tevent.c、sprite_msg.c、sprite_sel.c、
// sprite_xmenu.c、sprite_keywait.c、sprite_quake.c、screen_quake.c 以及
// sprite_switch.c / sprite_get.c / sprite_put.c 的移植。
//
// 与 mod_sact_sprite.go 的边界：那边的文件定义 sactSprite、sactSpriteSystem、
// 绘制/更新/动画；本文件只加“操作”部分，所有方法仍挂在 *Engine 上。
//
// 输入模型：上游在阻塞等待里由 SDL 事件泵同步调用 ags.eventcb。本移植的
// keyWait 返回“本次等到的键位”，所以每个等待循环都用 sactSpriteSyncInput
// 把输入状态的差量还原成按下/抬起事件，再派发给 sactSpriteEventCallback。
//
// 消息文字：上游把字形栅格进 ARGB 画布再贴到主画布；本移植把文字条目记在
// 精灵的画布列表里，由 sactSpriteMsgUpdate 转成 AGS 的 TextRun（宿主用平台
// 字体绘制）。布局坐标、换行、对齐、逐字速度等待仍按上游计算。
package engine

import (
	"bytes"
	"math"
	"strings"

	"kizuna/enginego/brand/xsystem35/gfx"
)

// 键码补充：wait.go 已经定义了大部分 enum keycode，这里只补 SACT 用到的 Z 键。
const sactSpriteKeyZ = 0x5a

// sactSpriteMarkInfo 对应 sprite_msg.c 的 struct markinfo。
type sactSpriteMarkInfo struct {
	Sp       *sactSprite
	CG       *sactCGInfo
	Interval int
}

// sactSpriteMT 是 MT19937（mt19937-1.c）的移植。
//
// SACT 的抖动/地震用 genrand() 取 [0,1) 实数。若换成 math/rand，随机序列
// 会改变，抖动看起来就不一样；这里保留上游算法与默认种子 4357。
type sactSpriteMT struct {
	mt     [624]uint32
	mti    int
	seeded bool
}

// sactSpriteMTSeed 对应 sgenrand。
func (m *sactSpriteMT) seed(seed uint32) {
	m.mt[0] = seed
	for i := 1; i < 624; i++ {
		m.mt[i] = 69069 * m.mt[i-1]
	}
	m.mti = 624
	m.seeded = true
}

// sactSpriteMTNext 对应 genrand 的整数版（返回 32 位随机数）。
func (m *sactSpriteMT) next() uint32 {
	if !m.seeded {
		m.seed(4357) // 上游未调用 sgenrand 时的默认种子
	}
	if m.mti >= 624 {
		const matrixA = 0x9908b0df
		mag01 := [2]uint32{0, matrixA}
		var kk int
		for kk = 0; kk < 624-397; kk++ {
			y := (m.mt[kk] & 0x80000000) | (m.mt[kk+1] & 0x7fffffff)
			m.mt[kk] = m.mt[kk+397] ^ (y >> 1) ^ mag01[y&1]
		}
		for ; kk < 623; kk++ {
			y := (m.mt[kk] & 0x80000000) | (m.mt[kk+1] & 0x7fffffff)
			m.mt[kk] = m.mt[kk+(397-624)] ^ (y >> 1) ^ mag01[y&1]
		}
		y := (m.mt[623] & 0x80000000) | (m.mt[0] & 0x7fffffff)
		m.mt[623] = m.mt[396] ^ (y >> 1) ^ mag01[y&1]
		m.mti = 0
	}
	y := m.mt[m.mti]
	m.mti++
	y ^= y >> 11
	y ^= (y << 7) & 0x9d2c5680
	y ^= (y << 15) & 0xefc60000
	y ^= y >> 18
	return y
}

// float 对应 genrand 的实数版：[0,1) 均匀分布。
func (m *sactSpriteMT) float() float64 {
	return float64(m.next()) * 2.3283064370807974e-10
}

// ---- sprite_tevent.c ----

// sactSpriteAddTEventlistener 对应 spev_add_teventlistener。
func (e *Engine) sactSpriteAddTEventlistener(sp *sactSprite) {
	st := e.sactSpriteSystem()
	st.TEventListeners = sactSpriteListAppend(st.TEventListeners, sp)
}

// sactSpriteRemoveTEventlistener 对应 spev_remove_teventlistener。
func (e *Engine) sactSpriteRemoveTEventlistener(sp *sactSprite) {
	st := e.sactSpriteSystem()
	st.TEventListeners = sactSpriteListRemove(st.TEventListeners, sp)
}

// sactSpriteMain 对应 spev_main：定时器事件主循环。
//
// 上游由主循环每帧调用；移动和动画都靠它推进。在等待循环里要周期性调用
// （对应上游 sys_keywait 里的 nact->callback()）。
func (e *Engine) sactSpriteMain() {
	st := e.sactSpriteSystem()
	st.MoveCurTime = int(e.nowMS)

	update := 0
	for _, sp := range st.TEventListeners {
		if sp == nil || sp.TEventCB == sactSpriteTEventCBNone {
			continue
		}
		// 非显示状态的精灵不响应定时事件。
		if !sp.Show {
			continue
		}
		switch sp.TEventCB {
		case sactSpriteTEventCBAnime:
			update += e.sactSpriteAnimeTick(sp)
		case sactSpriteTEventCBMove:
			update += e.sactSpriteMoveTick(sp)
		}
	}
	if update > 0 {
		e.sactSpriteUpdateClipped()
	}

	// 定时器回调里不能删自己：先登记，循环结束后统一删除。
	for _, sp := range st.TEventRemoveList {
		if sp == nil {
			continue
		}
		st.TEventListeners = sactSpriteListRemove(st.TEventListeners, sp)
	}
	st.TEventRemoveList = nil
}

// ---- sprite_move.c ----

// sactSpriteMoveDrain 对应 move_drain：移动结束的收尾。
func (e *Engine) sactSpriteMoveDrain(sp *sactSprite) {
	// 旧位置重绘
	e.sactSpriteUpdateMe(sp)
	// 最终位置
	sp.CurX, sp.CurY = sp.Move.ToX, sp.Move.ToY
	sp.LocX, sp.LocY = sp.CurX, sp.CurY
	// 新位置重绘
	e.sactSpriteUpdateMe(sp)

	// 下一轮 tevent 循环把它从监听表移除。
	st := e.sactSpriteSystem()
	st.TEventRemoveList = sactSpriteListAppend(st.TEventRemoveList, sp)

	sp.Move.Moving = false
	if sp.Move.Speed > 0 {
		sp.Move.Time = 0
	}
}

// sactSpriteMoveTick 对应 move_cb：线性插值移动。
func (e *Engine) sactSpriteMoveTick(sp *sactSprite) int {
	st := e.sactSpriteSystem()
	now := st.MoveCurTime
	if now >= sp.Move.EndTime {
		e.sactSpriteMoveDrain(sp)
		return 1
	}
	t := now - sp.Move.StartTime
	// 上游直接除 move.time；只要还在移动，setup 保证 time > 0。
	newx := sp.LocX + t*(sp.Move.ToX-sp.LocX)/sp.Move.Time
	newy := sp.LocY + t*(sp.Move.ToY-sp.LocY)/sp.Move.Time
	if newx != sp.CurX || newy != sp.CurY {
		e.sactSpriteUpdateMe(sp)
		sp.CurX, sp.CurY = newx, newy
		e.sactSpriteUpdateMe(sp)
		return 1
	}
	return 0
}

// sactSpriteMoveSetup 对应 spev_move_setup：开始一个精灵的移动。
func (e *Engine) sactSpriteMoveSetup(sp *sactSprite) {
	st := e.sactSpriteSystem()

	// 隐藏的精灵直接跳到终点，不播放动画。
	if !sp.Show {
		sp.CurX, sp.CurY = sp.Move.ToX, sp.Move.ToY
		sp.LocX, sp.LocY = sp.CurX, sp.CurY
		return
	}

	sp.Move.StartTime = st.MoveStartTime
	sp.Move.Moving = true

	// 按速度移动时，由距离换算时间。
	if sp.Move.Speed > 0 {
		dx := sp.Move.ToX - sp.LocX
		dy := sp.Move.ToY - sp.LocY
		d := int(math.Sqrt(float64(dx*dx + dy*dy))) // 上游 sqrtf
		sp.Move.Time = d * 100 / sp.Move.Speed
	}
	sp.Move.EndTime = sp.Move.StartTime + sp.Move.Time

	e.sactSpriteAddTEventlistener(sp)
	sp.TEventCB = sactSpriteTEventCBMove
}

// sactSpriteMoveWaitEnd 对应 spev_move_waitend：移动并等待结束。
func (e *Engine) sactSpriteMoveWaitEnd(sp *sactSprite, dx, dy, speed int) {
	st := e.sactSpriteSystem()

	sp.LocX, sp.LocY = sp.CurX, sp.CurY
	sp.Move.ToX, sp.Move.ToY = dx, dy
	sp.Move.Speed = speed
	sp.Move.Time = 0

	st.MoveList = sactSpriteListAppend(st.MoveList, sp)
	st.MoveStartTime = int(e.nowMS)
	for _, m := range st.MoveList {
		e.sactSpriteMoveSetup(m)
	}
	st.MoveList = nil

	for sp.Move.Moving {
		e.sactSpriteMain()
		e.sleep(16) // 对应上游 sys_wait_vsync
	}
}

// sactSpriteWait4MovingSp 对应 spev_wait4moving_sp：等待所有显示中的移动精灵。
func (e *Engine) sactSpriteWait4MovingSp() {
	st := e.sactSpriteSystem()
	for _, sp := range st.UpdateList {
		if sp == nil || !sp.Show {
			continue
		}
		for sp.Move.Moving {
			e.sactSpriteMain()
			e.sleep(16)
		}
	}
}

// ---- 输入事件还原 ----

// sactSpriteSyncInput 把输入状态的差量转成上游 SDL 事件序列。
//
// 顺序近似 SDL 事件泵：鼠标移动 → 鼠标按键 → 键盘 → 滚轮。SDL 的精确顺序
// 依赖设备，但 SACT 的回调只关心事件类型与当前坐标，顺序不影响结果。
func (e *Engine) sactSpriteSyncInput(in *sactSpriteInput) []sactSpriteEvent {
	if !in.Inited {
		in.Inited = true
		in.LastMouseX, in.LastMouseY = e.mouseX, e.mouseY
		in.LastButtons = e.mouseButton
		in.LastKeys = e.rawKey
		in.LastWheelFwd, in.LastWheelBack = e.wheelFwd, e.wheelBack
		return nil
	}

	var evs []sactSpriteEvent
	if e.mouseX != in.LastMouseX || e.mouseY != in.LastMouseY {
		evs = append(evs, sactSpriteEvent{Type: sactSpriteEvMouseMotion, MouseX: e.mouseX, MouseY: e.mouseY})
		in.LastMouseX, in.LastMouseY = e.mouseX, e.mouseY
	}

	// SDL 的鼠标键位掩码：bit0=左，bit1=中，bit2=右。
	buttons := []struct{ mask, code int }{
		{1, sactSpriteBtnLeft},
		{2, sactSpriteBtnMid},
		{4, sactSpriteBtnRight},
	}
	for _, b := range buttons {
		was := in.LastButtons&b.mask != 0
		is := e.mouseButton&b.mask != 0
		if is == was {
			continue
		}
		typ := sactSpriteEvButtonRelease
		if is {
			typ = sactSpriteEvButtonPress
		}
		evs = append(evs, sactSpriteEvent{Type: typ, Code: b.code, MouseX: e.mouseX, MouseY: e.mouseY})
	}
	in.LastButtons = e.mouseButton

	for k := 0; k < numKeycodes; k++ {
		if e.rawKey[k] == in.LastKeys[k] {
			continue
		}
		typ := sactSpriteEvKeyRelease
		if e.rawKey[k] {
			typ = sactSpriteEvKeyPress
		}
		evs = append(evs, sactSpriteEvent{Type: typ, Code: k})
		in.LastKeys[k] = e.rawKey[k]
	}

	if e.wheelFwd != in.LastWheelFwd || e.wheelBack != in.LastWheelBack {
		code := (e.wheelFwd - in.LastWheelFwd) - (e.wheelBack - in.LastWheelBack)
		if code != 0 {
			evs = append(evs, sactSpriteEvent{Type: sactSpriteEvMouseWheel, Code: code})
		}
		in.LastWheelFwd, in.LastWheelBack = e.wheelFwd, e.wheelBack
	}
	return evs
}

// sactSpritePulseEvents 把 keyWait 返回的一次性输入位展开成“按下+抬起”。
//
// 触摸/点击在输入层是 inputPulse（按下即松开），而 SACT 的回调按 SDL 的
// 按下/抬起两条事件处理。真实按住不放的键已经有差量事件，这里跳过，
// 避免重复。
func sactSpritePulseEvents(e *Engine, key int) []sactSpriteEvent {
	mapping := []struct{ bit, code int }{
		{sys35KeyUP, keyUp},
		{sys35KeyDOWN, keyDown},
		{sys35KeyLEFT, keyLeft},
		{sys35KeyRIGHT, keyRight},
		{sys35KeyRET, keyReturn},
		{sys35KeySPC, keySpace},
		{sys35KeyESC, keyEscape},
		{sys35KeyTAB, keyTab},
	}
	var evs []sactSpriteEvent
	for _, m := range mapping {
		if key&m.bit == 0 {
			continue
		}
		if e.rawKey[m.code] {
			continue
		}
		evs = append(evs,
			sactSpriteEvent{Type: sactSpriteEvKeyPress, Code: m.code},
			sactSpriteEvent{Type: sactSpriteEvKeyRelease, Code: m.code})
	}
	return evs
}

// sactSpritePointerPulseEvents 把一次性输入位在精灵/选择等待里还原成鼠标按钮。
//
// 宿主把触摸点击表示成 inputPulse（RET/SPC 位），而 SACT 的 GET/PUT/SWITCH
// 精灵与选择窗口只响应鼠标按钮事件；这里补一对按下/抬起，坐标取当前指针位置。
// 消息等待不补：它用键位事件就能结束，且返回值要保留上游的键码语义。
func (e *Engine) sactSpritePointerPulseEvents(key int) []sactSpriteEvent {
	if key&(sys35KeyRET|sys35KeySPC) == 0 {
		return nil
	}
	code := sactSpriteBtnLeft
	if key&sys35KeyRET == 0 {
		code = sactSpriteBtnRight
	}
	x, y := e.mouseX, e.mouseY
	return []sactSpriteEvent{
		{Type: sactSpriteEvButtonPress, Code: code, MouseX: x, MouseY: y},
		{Type: sactSpriteEvButtonRelease, Code: code, MouseX: x, MouseY: y},
	}
}

// sactSpriteDispatchInput 派发一轮输入：状态差量 + 一次性键位。
func (e *Engine) sactSpriteDispatchInput(in *sactSpriteInput, key int) {
	evs := e.sactSpriteSyncInput(in)
	evs = append(evs, sactSpritePulseEvents(e, key)...)
	// 精灵交互与选择窗口需要鼠标按钮语义（触摸点击在输入层只有一次性键位）。
	if sact.waitType == sactKeywaitSprite || sact.waitType == sactKeywaitSelect {
		evs = append(evs, e.sactSpritePointerPulseEvents(key)...)
	}
	for i := range evs {
		e.sactSpriteEventCallback(&evs[i])
	}
	// 一次性输入位已经展开成按下/抬起，清掉防止下一轮重复。
	e.inputPulse = 0
}

// sactSpritePumpEvents 是 SACT 主体 sactKeyWaitPump 的入口：keyWait 返回后
// 把这一轮输入派发给事件回调（对应上游 sys_keywait 里的 SDL 事件泵）。
func (e *Engine) sactSpritePumpEvents(key int) {
	st := e.sactSpriteSystem()
	e.sactSpriteDispatchInput(&st.input, key)
}

// ---- sprite_event.c ----

// sactSpriteAddEventlistener 对应 spev_add_eventlistener。
// 调用方先设置 sp.EventCB。
func (e *Engine) sactSpriteAddEventlistener(sp *sactSprite) {
	st := e.sactSpriteSystem()
	st.EventListeners = sactSpriteListAppend(st.EventListeners, sp)
}

// sactSpriteRemoveEventlistener 对应 spev_remove_eventlistener。
func (e *Engine) sactSpriteRemoveEventlistener(sp *sactSprite) {
	st := e.sactSpriteSystem()
	st.EventListeners = sactSpriteListRemove(st.EventListeners, sp)
}

// sactSpriteEventCallback 对应 spev_callback：输入事件的第一站。
func (e *Engine) sactSpriteEventCallback(ev *sactSpriteEvent) {

	if sact.waitType != sactKeywaitBacklog {
		// Ctrl 按住 = 跳过未读（waitskiplv=2），松开恢复。
		if ev.Type == sactSpriteEvKeyPress && ev.Code == keyCtrl {
			sact.waitSkipLv = 2
			sact.waitKey = ev.Code
			return
		}
		if ev.Type == sactSpriteEvKeyRelease && ev.Code == keyCtrl {
			sact.waitSkipLv = 0
			sact.waitKey = ev.Code
			return
		}
	}

	switch sact.waitType {
	case sactKeywaitMessage, sactKeywaitSimple:
		e.sactSpriteWaitkeySimple(ev)
	case sactKeywaitSprite:
		e.sactSpriteWaitkeySprite(ev)
	case sactKeywaitSelect:
		e.sactSpriteWaitkeySelection(ev)
	case sactKeywaitBacklog:
		e.sactSpriteWaitkeyBacklog(ev)
	}
}

// sactSpriteExpShow 对应 cb_focused_swsp / cb_defocused_swsp：
// 显示或隐藏精灵的说明精灵，返回发生变化的个数。
func (e *Engine) sactSpriteExpShow(sp *sactSprite, show bool) int {
	update := 0
	for _, ex := range sp.ExpSp {
		if ex == nil {
			continue
		}
		old := ex.Show
		ex.Show = show
		if old != ex.Show {
			update++
			e.sactSpriteUpdateMe(ex)
		}
	}
	return update
}

// sactSpriteZhideOn 对应 cb_defocused_zkey：Z 键按下时隐藏登记的精灵。
func (e *Engine) sactSpriteZhideOn() int {
	update := 0
	for _, sp := range e.sactSpriteSystem().SpZhide {
		if sp == nil {
			continue
		}
		old := sp.Show
		sp.Show = false
		if old != sp.Show {
			update++
			e.sactSpriteUpdateMe(sp)
			sp.ShowSave = old
		}
	}
	return update
}

// sactSpriteZhideOff 对应 cb_focused_zkey：Z 键松开时恢复。
func (e *Engine) sactSpriteZhideOff() int {
	update := 0
	for _, sp := range e.sactSpriteSystem().SpZhide {
		if sp == nil {
			continue
		}
		old := sp.Show
		sp.Show = sp.ShowSave
		if old != sp.Show {
			update++
			e.sactSpriteUpdateMe(sp)
		}
	}
	return update
}

// sactSpriteFocused 对应 cb_focused：获得焦点时切到 cg2。
func (e *Engine) sactSpriteFocused(sp *sactSprite) int {
	st := e.sactSpriteSystem()
	update := 0

	// 拖动中只响应 PUT/SWPUT；非拖动时 PUT 不响应。
	if st.DraggedSp != nil {
		if sp.Type != sactSpriteTypePut && sp.Type != sactSpriteTypeSwput {
			return 0
		}
	} else if sp.Type == sactSpriteTypePut {
		return 0
	}

	if !sp.Focused {
		if sp.CG2 != nil {
			if sp.CurCG != sp.CG2 {
				e.sactSpriteUpdateMe(sp)
			}
			sp.CurCG = sp.CG2
			update++
		}
		sp.Focused = true
		e.sactSpritePlaySound(sp.NumSound1)
	}
	return update
}

// sactSpriteDefocused 对应 cb_defocused：失去焦点时回到 cg1。
func (e *Engine) sactSpriteDefocused(sp *sactSprite) int {
	update := 0
	if sp.Focused {
		if sp.CurCG != sp.CG1 {
			e.sactSpriteUpdateMe(sp)
		}
		sp.CurCG = sp.CG1
		update++
		sp.Focused = false
	}
	return update
}

// sactSpriteWaitkeySimple 对应 cb_waitkey_simple：普通/消息按键等待。
func (e *Engine) sactSpriteWaitkeySimple(ev *sactSpriteEvent) {
	update := 0

	switch ev.Type {
	case sactSpriteEvKeyPress:
		if ev.Code == sactSpriteKeyZ {
			cur := int(e.nowMS)
			if !sact.zhiding {
				update += e.sactSpriteZhideOn()
				sact.zhiding = true
				sact.zDoOff = true
				sact.zOffTime = cur
			} else {
				sact.zDoOff = false
			}
		}

	case sactSpriteEvMouseWheel:
		// 滚轮进入 backlog 显示，只在消息等待时。
		if sact.waitType != sactKeywaitMessage {
			break
		}
		if e.sactSpriteBacklogStart() {
			sact.waitType = sactKeywaitBacklog
		}

	case sactSpriteEvButtonRelease:
		if sact.zhiding {
			update += e.sactSpriteZhideOff()
			sact.zhiding = false
		}
		fallthrough

	case sactSpriteEvKeyRelease:
		switch ev.Code {
		case sactSpriteKeyZ:
			cur := int(e.nowMS)
			// 按住 500ms 以上（或 Z 隐藏已经关闭）才恢复。
			if 500 < cur-sact.zOffTime || !sact.zDoOff {
				update += e.sactSpriteZhideOff()
				sact.zhiding = false
			}
		case keyPageUp, keyPageDown:
			if sact.waitType != sactKeywaitMessage {
				break
			}
			if e.sactSpriteBacklogStart() {
				sact.waitType = sactKeywaitBacklog
			}
		default:
			sact.waitKey = ev.Code
		}
	}

	if update != 0 {
		e.sactSpriteUpdateClipped()
	}
}

// sactSpriteWaitkeySprite 对应 cb_waitkey_sprite：精灵交互等待。
func (e *Engine) sactSpriteWaitkeySprite(ev *sactSpriteEvent) {
	st := e.sactSpriteSystem()
	var focusedSp, defocusedSp *sactSprite
	update := 0

	// 按键事件不参与精灵交互。
	switch ev.Type {
	case sactSpriteEvKeyRelease, sactSpriteEvKeyPress:
		return
	}

	if st.DraggedSp != nil {
		// 拖动中的精灵最优先。
		update = e.sactSpriteEventCB(st.DraggedSp, ev)
	} else if ev.Type == sactSpriteEvButtonRelease && ev.Code == sactSpriteBtnRight {
		// 非拖动时右键取消。
		sact.waitKey = 0
		return
	}

	// 找获得焦点和失去焦点的精灵。列表顺序就是堆叠顺序，第一个命中的在上层。
	for _, sp := range st.EventListeners {
		if sp == nil || !sp.Show {
			continue
		}
		// 固定状态的 CG 不变化。
		if sp.FreezedState != 0 {
			continue
		}
		if sp == st.DraggedSp {
			continue
		}
		if focusedSp == nil && e.sactSpriteIsInSprite(sp, ev.MouseX, ev.MouseY) {
			update += e.sactSpriteFocused(sp)
			focusedSp = sp
		} else {
			ret := e.sactSpriteDefocused(sp)
			if ret > 0 {
				defocusedSp = sp
			}
			update += ret
		}
	}

	// 焦点精灵只收非移动事件（按钮）。
	if focusedSp != nil && ev.Type != sactSpriteEvMouseMotion {
		update += e.sactSpriteEventCB(focusedSp, ev)
	}

	// 范围外点击音。
	if focusedSp == nil && ev.Type != sactSpriteEvMouseMotion && st.NumSoundOB != 0 {
		e.sactSpritePlaySound(st.NumSoundOB)
	}

	// 非拖动时的说明精灵显示/隐藏。
	if st.DraggedSp == nil && ev.Type == sactSpriteEvMouseMotion {
		if defocusedSp != nil {
			update += e.sactSpriteExpShow(defocusedSp, false)
		}
		if focusedSp != nil {
			update += e.sactSpriteExpShow(focusedSp, true)
		}
	}

	if update != 0 {
		e.sactSpriteUpdateClipped()
	}
}

// sactSpriteEventCB 按回调种类分派精灵事件。
func (e *Engine) sactSpriteEventCB(sp *sactSprite, ev *sactSpriteEvent) int {
	switch sp.EventCB {
	case sactSpriteEventCBSwitch:
		return e.sactSpriteSwitchEvent(sp, ev)
	case sactSpriteEventCBGet:
		return e.sactSpriteGetEvent(sp, ev)
	case sactSpriteEventCBPut:
		return e.sactSpritePutEvent(sp, ev)
	}
	return 0
}

// ---- sprite_switch.c ----

// sactSpriteSwitchSetup 对应 sp_sw_setup。
func (e *Engine) sactSpriteSwitchSetup(sp *sactSprite) {
	sp.EventCB = sactSpriteEventCBSwitch
	e.sactSpriteAddEventlistener(sp)
	sp.RemoveCB = sactSpriteRemoveCBEvent
}

// sactSpriteSwitchEvent 对应 eventCB_switch。
func (e *Engine) sactSpriteSwitchEvent(sp *sactSprite, ev *sactSpriteEvent) int {
	update := 0

	switch ev.Type {
	case sactSpriteEvButtonPress:
		if ev.Code != sactSpriteBtnLeft {
			return 0
		}
		if sp.CG3 != nil {
			sp.CurCG = sp.CG3
			update++
		}
		sp.Pressed = true

	case sactSpriteEvButtonRelease:
		if ev.Code != sactSpriteBtnLeft {
			return 0
		}
		// 能收到 release 说明焦点还在，curcg 回到 cg2。
		if sp.CG2 != nil {
			sp.CurCG = sp.CG2
			update++
		}
		// 按下与抬起在同一个精灵上才算选中。
		if sp.Pressed {
			sact.spResultSw = sp.No
			sact.waitKey = sp.No
			e.sactSpritePlaySound(sp.NumSound2)
		}
		sp.Pressed = false
	}

	if update != 0 {
		e.sactSpriteUpdateMe(sp)
	}
	return update
}

// ---- sprite_get.c ----

// sactSpriteGetSetup 对应 sp_get_setup。
func (e *Engine) sactSpriteGetSetup(sp *sactSprite) {
	sp.EventCB = sactSpriteEventCBGet
	e.sactSpriteAddEventlistener(sp)
	sp.RemoveCB = sactSpriteRemoveCBEvent
}

// sactSpriteGetEvent 对应 eventCB_GET：拖动取出。
func (e *Engine) sactSpriteGetEvent(sp *sactSprite, ev *sactSpriteEvent) int {
	st := e.sactSpriteSystem()
	update := 0

	switch ev.Type {
	case sactSpriteEvButtonPress:
		if ev.Code != sactSpriteBtnLeft {
			break
		}
		sp.Get.Dragging = true
		sp.Get.DragStartX = ev.MouseX
		sp.Get.DragStartY = ev.MouseY

		if sp.CG3 != nil {
			sp.CurCG = sp.CG3
			update++
			e.sactSpriteUpdateMe(sp)
		}

		// 拖动中的精灵显示在最上层。
		st.DraggedSp = sp
		st.Dropped = false

		// 拖动开始后说明精灵消失。
		update += e.sactSpriteExpShow(sp, false)
		e.sactSpritePlaySound(sp.NumSound2)

	case sactSpriteEvButtonRelease:
		// 任意按钮都结束拖动。
		if !sp.Get.Dragging {
			break
		}
		st.Dropped = true

	case sactSpriteEvMouseMotion:
		newx := sp.LocX + (ev.MouseX - sp.Get.DragStartX)
		newy := sp.LocY + (ev.MouseY - sp.Get.DragStartY)
		if newx != sp.CurX || newy != sp.CurY {
			e.sactSpriteUpdateMe(sp)
			sp.CurX, sp.CurY = newx, newy
			update++
			e.sactSpriteUpdateMe(sp)
		}
	}
	return update
}

// ---- sprite_put.c ----

// sactSpritePutSetup 对应 sp_put_setup。
func (e *Engine) sactSpritePutSetup(sp *sactSprite) {
	sp.EventCB = sactSpriteEventCBPut
	e.sactSpriteAddEventlistener(sp)
	sp.RemoveCB = sactSpriteRemoveCBEvent
}

// sactSpritePutEvent 对应 eventCB_PUT：放置目标。
func (e *Engine) sactSpritePutEvent(sp *sactSprite, ev *sactSpriteEvent) int {
	st := e.sactSpriteSystem()
	update := 0

	switch ev.Type {
	case sactSpriteEvButtonPress:
		if ev.Code != sactSpriteBtnLeft {
			return 0
		}
		if sp.CG3 != nil {
			sp.CurCG = sp.CG3
			update++
		}
		sp.Pressed = true

	case sactSpriteEvButtonRelease:
		if st.DraggedSp == nil && sp.Type == sactSpriteTypePut {
			return 0
		}
		if st.Dropped {
			// 拖动中的精灵放到了这里。
			sact.spResultSw = sp.No
			sact.waitKey = sp.No
			e.sactSpritePlaySound(sp.NumSound3)
		} else {
			// SWPUT 的决定处理。
			if sp.CG2 != nil {
				sp.CurCG = sp.CG2
				update++
			}
			if sp.Pressed {
				sact.spResultSw = sp.No
				sact.waitKey = sp.No
				e.sactSpritePlaySound(sp.NumSound2)
			}
			sp.Pressed = false
		}
	}

	if update != 0 {
		e.sactSpriteUpdateMe(sp)
	}
	return update
}

// ---- 键等待 ----

// sactSpriteKeywait 对应 sp_keywait：等待精灵/按键交互。
//
// vOK: 0=右键取消，1=结束；vRND: 开关精灵号；vD01: 取出精灵号；
// vD02: 放置精灵号；vD03: 超时=1。timeout 单位 1/100 秒，<0 表示无限。
func (e *Engine) sactSpriteKeywait(vOK, vRND, vD01, vD02, vD03 *VMVar, timeout int) {
	st := e.sactSpriteSystem()

	// 先全屏重绘，保证 depth map 与显示一致。
	e.sactSpriteUpdateAll(true)
	for _, sp := range st.UpdateList {
		e.sactSpriteDrawDMap(sp)
	}

	sact.waitType = sactKeywaitSprite
	sact.waitKey = -1
	sact.spResultSw, sact.spResultGet, sact.spResultPut = 0, 0, 0
	st.DraggedSp = nil

	in := &sactSpriteInput{}

	// 先按当前鼠标位置发一次移动事件，更新 switch 精灵的状态。
	e.sactSpriteEventCallback(&sactSpriteEvent{
		Type:   sactSpriteEvMouseMotion,
		MouseX: e.mouseX,
		MouseY: e.mouseY,
	})

	endtime := math.MaxInt32
	if timeout >= 0 {
		endtime = int(e.nowMS) + timeout*10
	}

	for !e.sactSpriteWaitCond(endtime) && !e.IsQuit {
		key := e.keyWait(25, keywaitCancelable)
		e.sactSpriteDispatchInput(in, key)
		// 上游 sys_keywait 内部会调用 nact->callback()（定时器事件），
		// 动画/移动精灵在等待期间也要推进。
		e.sactSpriteMain()
	}

	switch {
	case sact.waitKey == 0:
		// 右键取消。
		e.sactSpriteSetVar(vOK, 0)
		e.sactSpriteSetVar(vD03, 0)
	case sact.waitKey == -1:
		// 超时。
		e.sactSpriteSetVar(vOK, 1)
		e.sactSpriteSetVar(vD03, 1)
	default:
		e.sactSpriteSetVar(vOK, 1)
		e.sactSpriteSetVar(vD03, 0)
	}
	e.sactSpriteSetVar(vRND, sact.spResultSw)
	e.sactSpriteSetVar(vD01, sact.spResultGet)
	e.sactSpriteSetVar(vD02, sact.spResultPut)

	sact.waitType = sactKeywaitNone
}

// sactSpriteWaitCond 对应 sprite_keywait.c 的 waitcond：
// 处理拖动落下，并判断等待是否结束。
func (e *Engine) sactSpriteWaitCond(endtime int) bool {
	st := e.sactSpriteSystem()
	curtime := int(e.nowMS)
	if curtime >= endtime {
		return true
	}

	if st.Dropped {
		if st.DraggedSp == nil {
			// 拖动精灵已经被释放（例如脚本强行删除）：直接清掉标志。
			st.Dropped = false
		} else {
			sp := st.DraggedSp
			sp.Get.Dragging = false
			if sact.waitKey != -1 {
				// 放到了某个 PUT 精灵上：淡出拖动精灵并记录结果。
				e.sactSpriteHideSprite(sp)
				sact.spResultGet = sp.No
				sact.spResultPut = sact.waitKey
				e.sactSpriteFree(sp.No)
				st.DraggedSp = nil
				st.Dropped = false
				return true
			}
			// 放到空白处。
			if sp.Type == sactSpriteTypeGeta {
				// GETA：慢慢回到原位。
				e.sactSpriteMoveWaitEnd(sp, sp.LocX, sp.LocY, 150)
			} else {
				// 其它类型：停在当前位置。
				sp.LocX, sp.LocY = sp.CurX, sp.CurY
			}
			e.sactSpritePlaySound(sp.NumSound3)
			st.DraggedSp = nil
			st.Dropped = false
		}
	}

	// 其它按键也结束等待。
	return sact.waitKey != -1
}

// sactSpriteHideSprite 对应 hidesprite：逐级降低混合率后隐藏。
func (e *Engine) sactSpriteHideSprite(sp *sactSprite) {
	for i := 255; i >= 0; i -= 32 {
		sp.BlendRate = i
		e.sactSpriteUpdateMe(sp)
		e.sactSpriteUpdateClipped()
		e.keyWait(10, keywaitNoncancelable)
	}
	e.sactSpriteUpdateMe(sp)
	sp.Show = false
	e.sactSpriteUpdateClipped()
}

// ---- sprite_msg.c ----

// sactSpriteIsMessageSprite 对应 is_messagesprite。
func (e *Engine) sactSpriteIsMessageSprite(no int) bool {
	if no >= sactSpriteMax-1 || no <= 0 {
		return false
	}
	sp := e.sactSpriteSystem().Sp[no]
	return sp != nil && sp.Type == sactSpriteTypeMsg
}

// sactSpriteReplaceStr 对应 replacestr：按登记顺序反复替换 sact.strReplace。
//
// 上游用两个固定大小的缓冲来回倒；这里用字符串重建，最后按同样的大小
// 截断。空模式串会跳过：上游 strstr("") 永远命中且游标不前进，会死循环。
func (e *Engine) sactSpriteReplaceStr(msg string) string {
	if sact.strReplace == nil {
		return msg
	}
	const replaceBufSize = sactSpriteMsgBufMax + 100
	src := msg
	for node := sact.strReplace; node != nil; node = node.next {
		ex := node.data
		if ex.src == "" {
			continue
		}
		var out strings.Builder
		out.Grow(len(src))
		start := src
		for {
			next := strings.Index(start, ex.src)
			if next < 0 {
				break
			}
			out.WriteString(start[:next])
			out.WriteString(ex.dst)
			start = start[next+len(ex.src):]
		}
		out.WriteString(start)
		src = out.String()
		if len(src) >= replaceBufSize {
			src = src[:replaceBufSize]
		}
	}
	return src
}

// sactSpriteUpdateMark 对应 update_mark：临时显示某一帧 CG。
func (e *Engine) sactSpriteUpdateMark(sp *sactSprite, cg *sactCGInfo) {
	show := sp.Show
	curcg := sp.CurCG
	sp.Show = true
	sp.CurCG = cg
	e.sactSpriteUpdateMe(sp)
	e.sactSpriteUpdateClipped()
	sp.Show = show
	sp.CurCG = curcg
}

// sactSpriteSetupMark 对应 setupmark：收集两个精灵的动画帧，最多 6 个。
//
// 上游读的是 union 里的 u.anime.interval；非动画精灵在 C 里会读到别的成员的
// 字节。这里只取 Anime.Interval（0 表示没有动画间隔），语义更明确。
func (e *Engine) sactSpriteSetupMark(no1, no2 int, minfo *[6]sactSpriteMarkInfo) int {
	if no1 == 0 || no2 == 0 {
		return 0
	}
	sp1 := e.sactSpriteSystem().Sp[no1]
	sp2 := e.sactSpriteSystem().Sp[no2]
	if sp1 == nil || sp2 == nil {
		return 0
	}
	i := 0
	add := func(sp *sactSprite, cg *sactCGInfo) {
		if i >= len(minfo) {
			return
		}
		minfo[i] = sactSpriteMarkInfo{Sp: sp, CG: cg, Interval: sp.Anime.Interval}
		i++
	}
	if sp1.CG1 != nil {
		add(sp1, sp1.CG1)
	}
	if sp1.CG2 != nil {
		add(sp1, sp1.CG2)
	}
	if sp1.CG3 != nil {
		add(sp1, sp1.CG3)
	}
	if sp2.CG1 != nil {
		add(sp2, sp2.CG1)
	}
	if sp2.CG2 != nil {
		add(sp2, sp2.CG2)
	}
	if sp2.CG3 != nil {
		add(sp2, sp2.CG3)
	}
	return i
}

// sactSpriteMsgAdd 对应 smsg_add：把消息追加到缓冲。
func (e *Engine) sactSpriteMsgAdd(msg string) {
	if msg == "" {
		return
	}
	st := e.sactSpriteSystem()
	room := sactSpriteMsgBufMax - 1 - len(st.MsgBuf)
	if room < 0 {
		e.logWarning("sact: message buffer shortage (%d)", room)
		return
	}
	if len(msg) > room {
		msg = msg[:room]
	}
	st.MsgBuf = append(st.MsgBuf, msg...)
}

// sactSpriteMsgNewline 对应 smsg_newline：换行 + 换行宽度写进消息流。
func (e *Engine) sactSpriteMsgNewline(no, size int) {
	if !e.sactSpriteIsMessageSprite(no) {
		return
	}
	e.sactSpriteMsgAdd(string([]byte{'\n', byte(size)}))
}

// sactSpriteGetChar 对应 get_char：从消息流取出一个“字符”。
//
// 返回剩余消息、正文与（可能为空的）ルビ。普通字符按 SJIS 边界前进：
// 调用前整个消息已转成 SJIS（见 sactSpriteMsgOut）。
func (e *Engine) sactSpriteGetChar(msg []byte, bufMax int) (rest []byte, mbuf, rbuf string) {
	if len(msg) == 0 {
		return nil, "", ""
	}
	if msg[0] == '\n' {
		size := byte(0)
		if len(msg) > 1 {
			size = msg[1]
		}
		// 上游返回 msg+2；短消息会越过结尾。Go 里夹到长度，语义上等于读到 NUL。
		rest := msg[min(2, len(msg)):]
		return rest, string([]byte{'\n', size}), ""
	}
	if len(msg) >= 4 && string(msg[:4]) == "|RB|" {
		msg = msg[4:]
		var mb, rb []byte
		for i := 0; len(msg) > 0 && msg[0] != '|' && i < bufMax; i++ {
			mb = append(mb, msg[0])
			msg = msg[1:]
		}
		if len(msg) > 0 {
			msg = msg[1:]
		}
		for i := 0; len(msg) > 0 && msg[0] != '|' && i < bufMax; i++ {
			rb = append(rb, msg[0])
			msg = msg[1:]
		}
		if len(msg) > 0 {
			msg = msg[1:]
		}
		return msg, string(mb), string(rb)
	}
	n := 1
	if gfx.CheckSjis1Byte(msg[0]) && len(msg) > 1 {
		n = 2
	}
	return msg[n:], string(msg[:n]), ""
}

// sactSpriteMsgOut 对应 smsg_out：输出（带ルビ的）消息。
func (e *Engine) sactSpriteMsgOut(no, size, cr, cg, cb, font, speed, lineSpace, align,
	rsize, rfont, rlineSpace int, vlength *VMVar) {
	st := e.sactSpriteSystem()
	if len(st.MsgBuf) == 0 {
		return
	}
	if !e.sactSpriteIsMessageSprite(no) {
		return
	}
	// 跳过中把送字速度提到最大。
	if sact.waitSkipLv > 1 || e.msgSkipIsSkipping() {
		speed = 0
	}

	sp := st.Sp[no]
	upY := sp.Msg.DspCurY

	// 上游全程按 SJIS 字节处理；VM 编码可能是 UTF-8，先统一成 SJIS，
	// 这样 strlen/2、换行宽度、对齐宽度都与上游一致。
	msg := e.toSJIS(e.sactSpriteReplaceStr(string(st.MsgBuf)))
	e.sactSpriteSetAlign(msg, sp, size, align)

	hasBatched := false
	flushBatched := speed > 0
	length := 0

	for len(msg) > 0 {
		wcnt := int(e.nowMS)

		rest, mbuf, rbuf := e.sactSpriteGetChar([]byte(msg), 19)
		msg = string(rest)

		if len(mbuf) > 0 && mbuf[0] == '\n' {
			sp.Msg.DspCurX = 0
			nlSize := 0
			if len(mbuf) > 1 {
				nlSize = int(mbuf[1])
			}
			sp.Msg.DspCurY += nlSize + lineSpace + rsize + rlineSpace
			e.sactSpriteSetAlign(msg, sp, size, align)
			e.sactSpriteLogNewline()
			continue
		}

		if rbuf != "" {
			// ルビは本文の上に、幅の差の半分だけ右へ寄せる。
			mlen := len(mbuf) * size / 2
			rlen := len(rbuf) * rsize / 2
			adjx := max(0, (mlen-rlen)/2)
			e.AGS.FontType = rfont
			e.sactSpriteMsgDrawText(sp, sp.Msg.DspCurX+adjx, sp.Msg.DspCurY, rbuf, cr, cg, cb, rsize)
		}

		e.AGS.FontType = font
		cw := e.sactSpriteMsgDrawText(sp, sp.Msg.DspCurX, sp.Msg.DspCurY+rsize+rlineSpace, mbuf, cr, cg, cb, size)
		hasBatched = true
		e.sactSpriteAppendToLog(mbuf)

		if speed > 0 {
			e.sactSpriteUpdateMePart(sp, sp.Msg.DspCurX, sp.Msg.DspCurY, cw, size+rsize+rlineSpace)
			e.sactSpriteUpdateClipped()
			hasBatched = false
			// 逐字等待；按键则取消等待（上游把速度置 0）。
			delta := int(e.nowMS) - wcnt
			if delta < speed {
				if e.keyWait(speed-delta, keywaitNoncancelable) != 0 {
					speed = 0
				}
				// 对应上游 sys_keywait 里的定时器回调。
				e.sactSpriteMain()
			}
		}

		sp.Msg.DspCurX += cw
	}

	e.sactSpriteLogNewline()
	st.MsgBuf = st.MsgBuf[:0]

	// 无等待输出的批次统一登记更新区域。
	if hasBatched {
		w := sp.Width
		h := min(sp.Height-upY, sp.Msg.DspCurY-upY+size+rsize+rlineSpace)
		e.sactSpriteUpdateMePart(sp, 0, upY, w, h)
		if flushBatched {
			e.sactSpriteUpdateClipped()
			e.AGS.UpdateFull() // 对应 gfx_updateScreen
		}
	}

	// 上游的 len 从未累加，保持写 0。
	if vlength != nil {
		e.sactSpriteSetVar(vlength, length)
	}
}

// sactSpriteMsgDrawText 把一段文字画到消息精灵的画布坐标：
// 追加一个文字条目，真正写入 AGS 由 sactSpriteMsgUpdate 完成。
// 返回上游 dt_drawtext_col 的宽度（这里用 AGS.DrawString 的 advance 近似）。
func (e *Engine) sactSpriteMsgDrawText(sp *sactSprite, x, y int, text string, r, g, b, size int) int {
	if text == "" {
		return 0
	}
	w, _ := gfx.MeasureText(gfx.FontSpec{Type: e.AGS.FontType, Weight: e.AGS.FontWeight, Size: size}, text)
	sp.Msg.Items = append(sp.Msg.Items, sactSpriteMsgItem{
		Text:  text,
		X:     x,
		Y:     y,
		Size:  size,
		Color: r<<16 | g<<8 | b,
		Font:  e.AGS.FontType,
	})
	return w
}

// sactSpriteMsgUpdate 对应 smsg_update：把消息画布贴到主画布。
//
// 本移植的文字层是 画布的字形记录：按 Emitted 只追加新条目；Dirty 时先清掉
// 精灵矩形内的旧文字再整体重发（隐藏后重新显示、清空、被背景覆盖）。
func (e *Engine) sactSpriteMsgUpdate(sp *sactSprite) {
	if e.AGS == nil {
		return
	}
	rect := gfx.Rect{X: sp.CurX, Y: sp.CurY, W: sp.Width, H: sp.Height}
	if !sp.Show {
		if sp.Msg.Emitted > 0 {
			e.AGS.ClearTextRect(rect)
			sp.Msg.Emitted = 0
			sp.Msg.Dirty = true
		}
		return
	}
	if sp.Msg.Dirty {
		e.AGS.ClearTextRect(rect)
		sp.Msg.Emitted = 0
		sp.Msg.Dirty = false
	}
	for ; sp.Msg.Emitted < len(sp.Msg.Items); sp.Msg.Emitted++ {
		it := &sp.Msg.Items[sp.Msg.Emitted]
		e.sactSpriteMsgEmit(sp, it)
	}
}

// sactSpriteMsgEmit 输出单个消息条目；超出精灵矩形的部分裁剪掉。
//
// 条目里的文字已经是 SJIS（sactSpriteMsgOut 在入口统一转换），这里不能再转。
func (e *Engine) sactSpriteMsgEmit(sp *sactSprite, it *sactSpriteMsgItem) {
	if it.Y < 0 || it.Y >= sp.Height || it.X >= sp.Width {
		return
	}
	sjis := e.sactSpriteClipText(it.Text, sp.Width-it.X, it.Size)
	if sjis == "" {
		return
	}
	col := gfx.Color{R: uint8(it.Color >> 16), G: uint8(it.Color >> 8), B: uint8(it.Color)}
	e.AGS.DrawStringRGB(e.AGS.DIB, sp.CurX+it.X, sp.CurY+it.Y, e.fromSJIS(sjis), col, it.Size, e.AGS.FontWeight)
}

// sactSpriteClipText 按 SJIS 字符边界把一行文字裁到 maxWidth。
func (e *Engine) sactSpriteClipText(text string, maxWidth, size int) string {
	if maxWidth <= 0 {
		return ""
	}
	width, i := 0, 0
	for i < len(text) {
		n := 1
		if gfx.CheckSjis1Byte(text[i]) && i+1 < len(text) {
			n = 2
		}
		adv := size
		if n == 1 {
			adv = size / 2
		}
		if width+adv > maxWidth {
			break
		}
		width += adv
		i += n
	}
	return text[:i]
}

// sactSpriteMsgClear 对应 smsg_clear。
func (e *Engine) sactSpriteMsgClear(no int) {
	if !e.sactSpriteIsMessageSprite(no) {
		return
	}
	st := e.sactSpriteSystem()
	sp := st.Sp[no]
	sp.Msg.DspCurX = 0
	sp.Msg.DspCurY = 0
	st.MsgBuf = st.MsgBuf[:0]
	st.MsgBuf2 = st.MsgBuf2[:0]

	// 清空画布。
	sp.Msg.Items = nil
	sp.Msg.Emitted = 0
	sp.Msg.Dirty = true
	e.AGS.ClearTextRect(gfx.Rect{X: sp.CurX, Y: sp.CurY, W: sp.Width, H: sp.Height})

	e.sactSpriteUpdateMe(sp)

	if sact.logging {
		sact.log = sactSlistAppend(sact.log, "\n")
	}
}

// sactSpriteMsgIsEmpty 对应 smsg_is_empty：缓冲为空返回 true。
func (e *Engine) sactSpriteMsgIsEmpty() bool {
	return len(e.sactSpriteSystem().MsgBuf) == 0
}

// sactSpriteMsgPeek 对应 smsg_peek：把消息缓冲按行读进字符串变量。
func (e *Engine) sactSpriteMsgPeek(nTopStringNum int) int {
	st := e.sactSpriteSystem()
	p := st.MsgBuf
	i := 0
	for len(p) > 0 {
		q := bytes.IndexByte(p, '\n')
		line := p
		if q >= 0 {
			line = p[:q]
		}
		e.svarSet(nTopStringNum+i, string(line))
		if q >= 0 {
			// 跳过 '\n' 和后面的换行宽度字节；末尾的 '\n' 没有宽度字节，
			// 夹到缓冲区长度（上游读到 NUL 就结束）。
			p = p[min(q+2, len(p)):]
			i++
		} else {
			i++
			break
		}
	}
	return i
}

// sactSpriteMsgKeywait 对应 smsg_keywait：消息按键等待 + 标记动画。
func (e *Engine) sactSpriteMsgKeywait(no1, no2, msglen int) int {
	var minfo [6]sactSpriteMarkInfo

	// 跳过中不等待。
	if sact.waitSkipLv > 0 || e.msgSkipIsSkipping() {
		e.getInputInfo()
		return 0
	}

	maxstep := e.sactSpriteSetupMark(no1, no2, &minfo)

	sact.waitType = sactKeywaitMessage
	sact.waitKey = -1
	in := &sactSpriteInput{}

	i := 0
	for sact.waitKey == -1 && !e.IsQuit {
		start := int(e.nowMS)
		interval := 25

		// 标记动画：Z 键隐藏或 backlog 显示时不更新。
		if maxstep > 0 && !sact.zhiding && sact.waitType != sactKeywaitBacklog {
			j := i % maxstep
			interval = minfo[j].Interval
			e.sactSpriteUpdateMark(minfo[j].Sp, minfo[j].CG)
			i++
		}

		elapsed := int(e.nowMS) - start
		if elapsed < interval {
			key := e.keyWait(interval-elapsed, keywaitNoncancelable)
			e.sactSpriteDispatchInput(in, key)
		}
		// 对应上游 sys_keywait 里的 nact->callback()。
		e.sactSpriteMain()
	}

	sact.waitType = sactKeywaitNone
	return sact.waitKey
}

// sactSpriteAppendToLog 对应 append_to_log。
func (e *Engine) sactSpriteAppendToLog(msg string) {
	st := e.sactSpriteSystem()
	if !sact.logging {
		return
	}
	room := sactSpriteMsgBufMax - 1 - len(st.MsgBuf2)
	if room <= 0 {
		return
	}
	if len(msg) > room {
		msg = msg[:room]
	}
	st.MsgBuf2 = append(st.MsgBuf2, msg...)
}

// sactSpriteLogNewline 对应 sactlog_newline：把一行转成 UTF-8 写进日志。
func (e *Engine) sactSpriteLogNewline() {
	st := e.sactSpriteSystem()
	if !sact.logging {
		return
	}
	if len(st.MsgBuf2) == 0 {
		return
	}
	sact.log = sactSlistAppend(sact.log, e.toUTF8(string(st.MsgBuf2)))
	st.MsgBuf2 = st.MsgBuf2[:0]
}

// sactSpriteGetLineLen 对应 get_linelen：一行（到换行为止）的字符宽度数。
func (e *Engine) sactSpriteGetLineLen(msg string) int {
	c := 0
	for len(msg) > 0 {
		if msg[0] == '\n' {
			break
		}
		if len(msg) >= 4 && msg[:4] == "|RB|" {
			msg = msg[4:]
			for len(msg) > 0 && msg[0] != '|' {
				msg = msg[1:]
				c++
			}
			if len(msg) > 0 {
				msg = msg[1:]
			}
			for len(msg) > 0 && msg[0] != '|' {
				msg = msg[1:]
			}
			if len(msg) > 0 {
				msg = msg[1:]
			}
		} else {
			n := 1
			if gfx.CheckSjis1Byte(msg[0]) && len(msg) > 1 {
				n = 2
			}
			msg = msg[n:]
			c++
		}
	}
	return c
}

// sactSpriteSetAlign 对应 set_align：仅在行首时按对齐方式调整 X。
func (e *Engine) sactSpriteSetAlign(msg string, sp *sactSprite, size, align int) {
	if sp.Msg.DspCurX != 0 {
		return
	}
	mlen := e.sactSpriteGetLineLen(msg) * size / 2
	adjx := 0
	switch align {
	case 1: // 居中
		adjx = (sp.Width - mlen) / 2
	case 2: // 右对齐
		adjx = sp.Width - mlen
	}
	sp.Msg.DspCurX = max(0, adjx)
}

// ---- sprite_sel.c ----

// sactSpriteSelInit 对应 ssel_init。
//
// 上游在这里登记鼠标移动/抬起回调；本移植的选择循环直接调用
// sactSpriteSelPointerMove/Release（事件种类在 sactSpriteEventCallback 里分发），
// 所以只保留默认字体设置。
func (e *Engine) sactSpriteSelInit() {
	e.sactSpriteSystem().Sel.FontType = gfx.FontGothic
}

// sactSpriteSelReset 对应 ssel_reset。
func (e *Engine) sactSpriteSelReset() {
	e.sactSpriteSelClear()
}

// sactSpriteSelClear 对应 ssel_clear：清空登记的选择肢。
func (e *Engine) sactSpriteSelClear() {
	sel := &e.sactSpriteSystem().Sel
	for i := 0; i < sactSpriteSelElementMax; i++ {
		sel.Elem[i] = ""
		sel.ElemSet[i] = false
	}
}

// sactSpriteSelAdd 对应 ssel_add：把字符串变量登记到第 wI 个选择肢。
func (e *Engine) sactSpriteSelAdd(nString, wI int) {
	if wI >= sactSpriteSelElementMax-1 || wI <= 0 {
		return
	}
	sel := &e.sactSpriteSystem().Sel
	sel.Elem[wI] = e.svarGet(nString)
	sel.ElemSet[wI] = true
}

// sactSpriteSelIsInSprite 对应 sp_is_insprite2：带内边距的矩形命中判定。
func (e *Engine) sactSpriteSelIsInSprite(sp *sactSprite, x, y, margin int) bool {
	if sp == nil || sp.CurCG == nil || sp.CurCG.sf == nil {
		return false
	}
	sf := sp.CurCG.sf
	rx := sp.CurX + margin
	ry := sp.CurY + margin
	rw := sf.Width - 2*margin
	rh := sf.Height - 2*margin
	return x >= rx && x < rx+rw && y >= ry && y < ry+rh
}

// sactSpriteSelPointerMove 对应 cb_select_move：鼠标移动时更新高亮元素。
func (e *Engine) sactSpriteSelPointerMove(ev *sactSpriteEvent) {
	st := e.sactSpriteSystem()
	sel := &st.Sel
	sp := st.Sp[sel.SpNo]
	if sp == nil {
		return
	}
	x, y := ev.MouseX, ev.MouseY
	newstate := e.sactSpriteSelIsInSprite(sp, x, y, sel.FrameDot)
	lineH := sel.FontSize + sel.LineSpace
	newindex := 0
	if lineH != 0 {
		newindex = (y - (sp.CurY + sel.FrameDot)) / lineH
	}

	if newstate == sel.OldState {
		if !newstate || newindex == sel.OldIndex {
			return
		}
	}

	if newstate {
		sel.SelectedItemCur = newindex + 1
	} else {
		sel.SelectedItemCur = 0
	}
	sel.OldState = newstate
	sel.OldIndex = newindex

	e.sactSpriteUpdateMe(sp)
	e.sactSpriteUpdateClipped()
}

// sactSpriteSelPointerRelease 对应 cb_select_release：点击决定/取消。
func (e *Engine) sactSpriteSelPointerRelease(ev *sactSpriteEvent) {
	st := e.sactSpriteSystem()
	sel := &st.Sel
	sp := st.Sp[sel.SpNo]
	if sp == nil {
		return
	}
	x, y := ev.MouseX, ev.MouseY
	switch ev.Code {
	case sactSpriteBtnLeft:
		if !e.sactSpriteSelIsInSprite(sp, x, y, sel.FrameDot) {
			return
		}
		lineH := sel.FontSize + sel.LineSpace
		iy := 0
		if lineH != 0 {
			iy = (y - (sp.CurY + sel.FrameDot)) / lineH
		}
		// 上游不查 iy 上界；Go 不能越界，按“空元素”处理。
		if iy+1 < 0 || iy+1 >= sactSpriteSelElementMax || !sel.ElemSet[iy+1] {
			return
		}
		sel.SelectedItem = iy + 1
	case sactSpriteBtnRight:
		sel.SelectedItem = 0
	}
}

// sactSpriteSelUpdate 对应 update_selwindow：重画选择窗口。
func (e *Engine) sactSpriteSelUpdate(sp *sactSprite) {
	st := e.sactSpriteSystem()
	sel := &st.Sel
	selno := sel.SelectedItemCur

	// 先清掉旧文字，再画背景 CG。
	e.AGS.ClearTextRect(gfx.Rect{X: sp.CurX, Y: sp.CurY, W: sp.Width, H: sp.Height})
	e.sactSpriteDraw(sp)

	// 高亮框。
	if selno != 0 && selno < sactSpriteSelElementMax && sel.ElemSet[selno] {
		w := sp.Width - 2*sel.FrameDot
		h := sel.FontSize + sel.LineSpace
		x := sp.CurX + sel.FrameDot
		y := sp.CurY + sel.FrameDot + (selno-1)*h
		e.AGS.FillRectangle(x, y, w, h, 0)
		white := sactSpriteCheckColor(e, 255, 255, 255)
		e.AGS.DrawRectangle(x, y, w, h, white)
	}

	// 选择肢文字。
	for i := 1; i < sactSpriteSelElementMax; i++ {
		if !sel.ElemSet[i] {
			continue
		}
		x := sp.CurX + sel.FrameDot
		y := sp.CurY + sel.FrameDot + (i-1)*(sel.FontSize+sel.LineSpace)
		e.AGS.DrawStringRGB(e.AGS.DIB, x, y, sel.Elem[i], gfx.Color{R: 255, G: 255, B: 255}, sel.FontSize, gfx.FontWeightBold)
	}
}

// sactSpriteCheckColor 把 RGB 转成当前画布颜色（8bpp 查最近调色板）。
func sactSpriteCheckColor(e *Engine, r, g, b uint8) uint32 {
	if e.AGS.DIB != nil && e.AGS.DIB.Depth == 8 {
		return e.sactSpriteNearestPalette(r, g, b)
	}
	return uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}

// sactSpriteSelSetupWindow 对应 setup_selwindow。
func (e *Engine) sactSpriteSelSetupWindow() {
	st := e.sactSpriteSystem()
	sel := &st.Sel
	sp := st.Sp[sel.SpNo]
	if sp == nil {
		return
	}

	sel.SelectedItemCur = 0

	// 有默认选择肢时把内部鼠标位置移过去（上游会 warp 真光标）。
	if sel.MoveCursor != 0 && sp.CurCG != nil && sp.CurCG.sf != nil {
		x := sp.CurX + sel.FrameDot + 2
		y := sp.CurY + sel.FrameDot + 2 + (sel.FontSize+sel.LineSpace)*(sel.MoveCursor-1)
		e.mouseX, e.mouseY = x, y
		sel.SelectedItem = sel.MoveCursor - 1
		sel.OldState = true
		sel.OldIndex = sel.SelectedItem - 1
	}

	sp.UpdateCB = sactSpriteUpdateCBSel

	// 上游靠事件泵的第一次 update 画出窗口；这里主动画一次，保证选择肢
	// 文字在等待输入前就可见。
	e.sactSpriteUpdateMe(sp)
	e.sactSpriteUpdateClipped()
}

// sactSpriteSelRemoveWindow 对应 remove_selwindow。
func (e *Engine) sactSpriteSelRemoveWindow() {
	st := e.sactSpriteSystem()
	sp := st.Sp[st.Sel.SpNo]
	if sp == nil {
		return
	}
	sp.UpdateCB = sactSpriteUpdateCBDraw
	// 选择窗口的文字是独立的持久层，换回普通绘制前先清掉。
	if e.AGS != nil {
		e.AGS.ClearTextRect(gfx.Rect{X: sp.CurX, Y: sp.CurY, W: sp.Width, H: sp.Height})
	}
	e.sactSpriteUpdateMe(sp)
	e.sactSpriteUpdateClipped()
}

// sactSpriteSelSelect 对应 ssel_select：打开选择窗口并等待。
//
// 与上游一致：返回 1 基的选择号，右键取消返回 0。选择窗口的像素由本文件的
// sactSpriteSelUpdate 画到主画布；宿主不需要额外的选择层。
func (e *Engine) sactSpriteSelSelect(no, choiceSize, menuOutSpc, choiceLineSpace, autoMoveCursor, align int) int {
	st := e.sactSpriteSystem()
	sel := &st.Sel

	if no >= sactSpriteMax-1 || no <= 0 {
		return 0
	}
	sp := st.Sp[no]
	if sp == nil {
		return 0
	}
	// 只支持普通精灵。
	if sp.Type != sactSpriteTypeNormal {
		return 0
	}

	sel.SpNo = no
	sel.FontSize = choiceSize
	sel.FrameDot = menuOutSpc
	sel.LineSpace = choiceLineSpace
	sel.MoveCursor = autoMoveCursor
	sel.Align = align

	saveflag := sp.Show
	sp.Show = true
	e.sactSpriteSelSetupWindow()

	ret := e.sactSpriteSelMain()

	sp.Show = saveflag
	e.sactSpriteSelRemoveWindow()
	return ret
}

// sactSpriteSelMain 对应 sel_main：选择事件循环。
func (e *Engine) sactSpriteSelMain() int {
	st := e.sactSpriteSystem()
	sel := &st.Sel

	sact.waitType = sactKeywaitSelect
	sact.waitKey = -1
	sel.SelectedItem = -1

	in := &sactSpriteInput{}
	for sel.SelectedItem == -1 {
		key := e.keyWait(25, keywaitCancelable)
		e.sactSpriteDispatchInput(in, key)
		e.sactSpriteMain()
		if e.IsQuit {
			sel.SelectedItem = 0
		}
	}

	sact.waitType = sactKeywaitNone
	return sel.SelectedItem
}

// sactSpriteWaitkeySelection 对应 cb_waitkey_selection。
func (e *Engine) sactSpriteWaitkeySelection(ev *sactSpriteEvent) {
	switch ev.Type {
	case sactSpriteEvButtonRelease:
		e.sactSpriteSelPointerRelease(ev)
	case sactSpriteEvMouseMotion:
		e.sactSpriteSelPointerMove(ev)
	}
}

// ---- sprite_xmenu.c ----

// sactSpriteXmenuClear 对应 spxm_clear。
func (e *Engine) sactSpriteXmenuClear() {
	xm := &e.sactSpriteSystem().XM
	xm.Title = ""
	xm.HasTitle = false
	for i := 0; i < sactSpriteSelElementMax; i++ {
		xm.Item[i] = ""
		xm.ItemSet[i] = false
		xm.Ret[i] = 0
	}
}

// sactSpriteXmenuRegister 对应 spxm_register。
func (e *Engine) sactSpriteXmenuRegister(reginum, menuid int) {
	st := e.sactSpriteSystem()
	xm := &st.XM
	// 上游只查 > SEL_ELEMENT_MAX；等于上限会越界，Go 不能越界，按非法处理。
	if reginum < 0 || reginum >= sactSpriteSelElementMax {
		return
	}
	xm.Ret[reginum] = menuid
	xm.Item[reginum] = string(st.MsgBuf)
	xm.ItemSet[reginum] = true
	st.MsgBuf = st.MsgBuf[:0]
}

// sactSpriteXmenuGetNum 对应 spxm_getnum。
func (e *Engine) sactSpriteXmenuGetNum(reginum int) int {
	xm := &e.sactSpriteSystem().XM
	if reginum < 0 || reginum >= sactSpriteSelElementMax {
		return 0
	}
	return xm.Ret[reginum]
}

// sactSpriteXmenuGetText 对应 spxm_gettext。
func (e *Engine) sactSpriteXmenuGetText(reginum, strno int) {
	xm := &e.sactSpriteSystem().XM
	if reginum < 0 || reginum >= sactSpriteSelElementMax {
		return
	}
	e.svarSet(strno, xm.Item[reginum])
}

// sactSpriteXmenuTitleReg 对应 spxm_titlereg。
func (e *Engine) sactSpriteXmenuTitleReg() {
	st := e.sactSpriteSystem()
	st.XM.Title = string(st.MsgBuf)
	st.XM.HasTitle = true
	st.MsgBuf = st.MsgBuf[:0]
}

// sactSpriteXmenuTitleGet 对应 spxm_titleget。
func (e *Engine) sactSpriteXmenuTitleGet(strno int) {
	e.svarSet(strno, e.sactSpriteSystem().XM.Title)
}

// ---- backlog 与按键等待辅助 ----

// sactSpriteBacklogStart 对应 sblog_start：开始显示回溯日志。
func (e *Engine) sactSpriteBacklogStart() bool { return e.sblogStart() }

// sactSpriteBacklogEnd 对应 sblog_end：退出回溯日志。
func (e *Engine) sactSpriteBacklogEnd() { e.sblogEnd() }

// sactSpriteWaitkeyBacklog 对应 cb_waitkey_backlog。
func (e *Engine) sactSpriteWaitkeyBacklog(ev *sactSpriteEvent) {
	switch ev.Type {
	case sactSpriteEvKeyRelease:
		switch ev.Code {
		case keyEscape:
			e.sactSpriteBacklogEnd()
			sact.waitType = sactKeywaitMessage
		case keyPageUp:
			e.sblogPageUp()
		case keyPageDown:
			e.sblogPageDown()
		case keyUp:
			e.sblogPageNext()
		case keyDown:
			e.sblogPagePre()
		}

	case sactSpriteEvButtonRelease:
		if ev.Code == sactSpriteBtnRight {
			e.sactSpriteBacklogEnd()
			sact.waitType = sactKeywaitMessage
		}

	case sactSpriteEvMouseWheel:
		if ev.Code > 0 {
			e.sblogPageNext()
		} else {
			e.sblogPagePre()
		}
	}
}

// ---- sprite_quake.c ----

// sactSpriteQuake 对应 sp_quake_sprite：让登记过的精灵抖动。
//
// typ: 0=所有精灵同相，1=各自独立；振幅 unit 是像素，count 单位 1/100 秒。
func (e *Engine) sactSpriteQuake(typ, ampX, ampY, count, cancel int) {
	st := e.sactSpriteSystem()
	edtime := count*10 + int(e.nowMS)
	i := 0
	for curtime := int(e.nowMS); curtime < edtime; curtime = int(e.nowMS) {
		if typ == 0 {
			// 同一相位：每帧只取一次随机数。
			adjx := int(st.rng.float() * float64(ampX) / 2)
			adjy := int(st.rng.float() * float64(ampY) / 2)
			adjx *= (-1)*(i%2) + ((i + 1) % 2)
			adjy *= (-1)*((i+1)%2) + (i % 2)
			for _, sp := range st.SpQuake {
				if sp == nil {
					continue
				}
				e.sactSpriteUpdateMe(sp)
				sp.CurX = sp.LocX + adjx
				sp.CurY = sp.LocY + adjy
				e.sactSpriteUpdateMe(sp)
			}
		} else {
			// 各自独立：每个精灵取一次随机数。上游在判空之前就算随机数，
			// 为了随机序列一致保留这个顺序。
			for _, sp := range st.SpQuake {
				adjx := int(st.rng.float() * float64(ampX) / 2)
				adjy := int(st.rng.float() * float64(ampY) / 2)
				if sp == nil {
					continue
				}
				adjx *= (-1)*(i%2) + ((i + 1) % 2)
				adjy *= (-1)*((i+1)%2) + (i % 2)
				e.sactSpriteUpdateMe(sp)
				sp.CurX = sp.LocX + adjx
				sp.CurY = sp.LocY + adjy
				e.sactSpriteUpdateMe(sp)
			}
		}
		e.sactSpriteUpdateClipped()
		i++

		flags := keywaitNoncancelable
		if cancel != 0 {
			flags = keywaitCancelable
		}
		key := e.keyWait(10, flags)
		e.sactSpriteMain()
		if cancel != 0 && key != 0 {
			break
		}
	}

	// 回到原位。
	for _, sp := range st.SpQuake {
		if sp == nil {
			continue
		}
		sp.CurX, sp.CurY = sp.LocX, sp.LocY
		e.sactSpriteUpdateMe(sp)
	}
	e.sactSpriteUpdateClipped()
}

// ---- screen_quake.c ----

// sactSpriteQuake0 对应 quake0：上下左右抖动。
// static i 在 sactSpriteSystem.quakeIndex 里跨调用保留。
func (e *Engine) sactSpriteQuake0(ampx, ampy int) (adjx, adjy int) {
	st := e.sactSpriteSystem()
	adjx = int(st.rng.float() * float64(ampx) / 2)
	adjy = int(st.rng.float() * float64(ampy) / 2)
	adjx *= (-1)*(st.quakeIndex%2) + ((st.quakeIndex + 1) % 2)
	adjy *= (-1)*((st.quakeIndex+1)%2) + (st.quakeIndex % 2)
	st.quakeIndex++
	return adjx, adjy
}

// sactSpriteQuake1 对应 quake1：旋转抖动。用 float32 保持上游 float 精度。
func (e *Engine) sactSpriteQuake1(curstep float64, diam, round int) (adjx, adjy int) {
	R := float32(1-float32(curstep)) * float32(diam) / 2
	th := float32(curstep) * 2 * float32(math.Pi) * float32(round)
	adjx = int(R * float32(math.Cos(float64(th))))
	adjy = int(R * float32(math.Sin(float64(th))))
	return adjx, adjy
}

// sactSpriteQuakeScreen 对应 sp_quake_screen：摇整个画面。
func (e *Engine) sactSpriteQuakeScreen(typ, p1, p2, time, cancel int) {
	if typ > 1 {
		return
	}
	if e.AGS == nil || e.AGS.DIB == nil {
		return
	}
	w, h := e.AGS.DIB.Width, e.AGS.DIB.Height

	sttime := int(e.nowMS)
	edtime := time*10 + sttime
	for curtime := int(e.nowMS); curtime < edtime; curtime = int(e.nowMS) {
		var adjx, adjy int
		progress := float64(curtime-sttime) / float64(edtime-sttime)
		if typ == 0 {
			adjx, adjy = e.sactSpriteQuake0(p1, p2)
		} else {
			adjx, adjy = e.sactSpriteQuake1(progress, p1, p2)
		}
		e.AGS.SetViewArea(adjx, adjy, w, h)
		e.AGS.UpdateFull()

		flags := keywaitNoncancelable
		if cancel != 0 {
			flags = keywaitCancelable
		}
		key := e.keyWait(10, flags)
		if cancel != 0 && key != 0 {
			break
		}
	}

	e.AGS.SetViewArea(0, 0, w, h)
	e.AGS.UpdateFull()
}
