// SPDX-License-Identifier: MPL-2.0

package session

// 表单共享状态与通用属性存储（对应 Rust 的 runtime/globals.rs 中各表单的
// 状态子集 + forms/prop_access.rs）。
//
// 为什么集中在这里：DispatchForm 的各表单实现（screen/syscom/...）都要读写
// 同一份"脚本可见状态"，但每个表单只拥有自己那一块。把字段都放在 formState
// 里、由各自的表单文件实现操作逻辑，可以避免多个文件同时改 hostBridge 结构体
// 定义。extra 是为极少数表单私有状态（如 PCMCH 通道表）留的逃生舱，正规状态
// 应优先用下面的具名字段。

import (
	"math"
	"os"
	"time"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/vm"
)

// syscom 待处理流程（对应 Rust SyscomPendingProcKind 的脚本可见子集）。
// 设置后由 processSyscomPending 在 pump 时消费，脚本在等待期间不继续执行。
const (
	syscomNone = iota
	syscomEndGame
	syscomReturnToMenu
	syscomRestartScene
)

// promptKind 是模态对话框的种类（SYSTEM.MESSAGEBOX_* / SYSCOM 确认 / EDITBOX 输入）。
const (
	promptNone = iota
	promptOK
	promptMenu
	promptOKCancel
	promptYesNo
	promptYesNoCancel
	promptName // EDITBOX 等待输入：Flutter 的 NameDialog 提交文本
)

type promptButton struct {
	Label string
	Value int64
}

// promptState 是当前挂起的模态对话框。Serial 非 0 时走 PromptButtonReceiver
// 的显式回执路径；为 0 时走 SubmitYesNo/SubmitName。
type promptState struct {
	kind       int
	title      string
	text       string
	edit       string
	buttons    []promptButton
	serial     uint32
	result     int64
	hasResult  bool
	returns    bool          // 脚本命令是否需要返回值（等待解除时压栈）
	editTarget *editBoxState // promptName 时写回的目标（可为空）
}

type intEventState struct {
	defValue      int32
	value         int32
	curTime       int32
	endTime       int32
	delayTime     int32
	startValue    int32
	curValue      int32
	endValue      int32
	loopType      int32 // -1 无, 0 oneshot, 1 loop, 2 turn
	speedType     int32 // -1 无, 0 linear, 1 speed_up, 2 speed_down
	realFlag      int32 // 0 游戏时间, 1 真实时间
	finishedFrame bool
	// externClock 标记不属于 Rust !time_stop_flag 块的等待事件（PCMCH/
	// PCMEVENT 的墙钟等待）：TIME_STOP 时仍按 real 推进，避免挂起 host 等待。
	externClock bool
}

func newIntEvent(def int32) *intEventState {
	ev := &intEventState{defValue: def}
	ev.reinit()
	return ev
}

func (e *intEventState) reinit() {
	e.finishedFrame = false
	e.value = e.defValue
	e.curTime = 0
	e.endTime = 0
	e.delayTime = 0
	e.startValue = e.defValue
	e.curValue = e.defValue
	e.endValue = e.defValue
	e.loopType = -1
	e.speedType = -1
	e.realFlag = 0
}

func (e *intEventState) setValue(v int32) { e.value = v }

func (e *intEventState) totalValue() int32 { return e.curValue }

func (e *intEventState) setEvent(value, totalTime, delayTime, speedType, realFlag int32) {
	e.finishedFrame = false
	e.curTime = 0
	e.endTime = totalTime
	e.delayTime = delayTime
	e.startValue = e.value
	e.curValue = e.value
	e.endValue = value
	e.loopType = 0
	e.speedType = speedType
	e.realFlag = realFlag
	// 原引擎在 SET 时就把存储值改为目标值（get_value 立刻可见），动画值另外算。
	e.value = value
}

func (e *intEventState) loopEvent(startValue, endValue, loopTime, delayTime, speedType, realFlag int32) {
	e.finishedFrame = false
	e.curTime = 0
	e.endTime = loopTime
	e.delayTime = delayTime
	e.startValue = startValue
	e.curValue = startValue
	e.endValue = endValue
	e.loopType = 1
	e.speedType = speedType
	e.realFlag = realFlag
}

func (e *intEventState) turnEvent(startValue, endValue, loopTime, delayTime, speedType, realFlag int32) {
	e.finishedFrame = false
	e.curTime = 0
	e.endTime = loopTime
	e.delayTime = delayTime
	e.startValue = startValue
	e.curValue = startValue
	e.endValue = endValue
	e.loopType = 2
	e.speedType = speedType
	e.realFlag = realFlag
}

func (e *intEventState) endEvent() {
	e.finishedFrame = e.finishedFrame || e.checkEvent()
	e.loopType = -1
	e.curValue = e.value
}

func (e *intEventState) checkEvent() bool { return e.loopType != -1 }

func (e *intEventState) updateTime(gameDelta, realDelta int32) {
	if e.loopType == -1 {
		return
	}
	if e.realFlag == 0 {
		e.curTime += gameDelta
	} else {
		e.curTime += realDelta
	}
}

func (e *intEventState) frame() {
	e.curValue = e.value
	if e.loopType == -1 {
		return
	}
	endTime := e.endTime
	curTime := e.curTime - e.delayTime
	if e.loopType == 0 && curTime-endTime >= 0 {
		e.endEvent()
		return
	}
	if curTime <= 0 {
		e.curValue = e.startValue
		return
	}
	if endTime <= 0 {
		e.curValue = e.endValue
		return
	}
	if e.loopType == 1 {
		curTime %= endTime
	}
	if e.loopType == 2 {
		curTime %= endTime * 2
		if curTime-endTime > 0 {
			curTime = endTime - (curTime - endTime)
		}
	}
	switch e.speedType {
	case 0:
		e.curValue = int32(float64(e.endValue-e.startValue)*float64(curTime)/float64(endTime) + float64(e.startValue))
	case 1:
		ct, et := float64(curTime), float64(endTime)
		e.curValue = int32(float64(e.endValue-e.startValue)*ct*ct/et/et + float64(e.startValue))
	case 2:
		ct, et := float64(curTime-endTime), float64(endTime)
		e.curValue = int32(-float64(e.endValue-e.startValue)*ct*ct/et/et + float64(e.endValue))
	}
}

// runIntEventOp 执行 INTEVENT 的 SET/LOOP/TURN/END 子操作（mask/screen/object 共用）。
// 返回的 wait 非 nil 表示子操作是 WAIT/WAIT_KEY，调用方应进入事件等待。
func runIntEventOp(ev *intEventState, op int32, params []vm.Value) (waitKey bool, isWait bool, ok bool) {
	i := func(n int) int32 { return int32(intArg(params, n)) }
	switch op {
	case vm.ELM_INTEVENT_SET:
		ev.setEvent(i(0), i(1), i(2), i(3), 0)
	case vm.ELM_INTEVENT_SET_REAL:
		ev.setEvent(i(0), i(1), i(2), i(3), 1)
	case vm.ELM_INTEVENT_LOOP:
		ev.loopEvent(i(0), i(1), i(2), i(3), i(4), 0)
	case vm.ELM_INTEVENT_LOOP_REAL:
		ev.loopEvent(i(0), i(1), i(2), i(3), i(4), 1)
	case vm.ELM_INTEVENT_TURN:
		ev.turnEvent(i(0), i(1), i(2), i(3), i(4), 0)
	case vm.ELM_INTEVENT_TURN_REAL:
		ev.turnEvent(i(0), i(1), i(2), i(3), i(4), 1)
	case vm.ELM_INTEVENT_END:
		ev.endEvent()
	case vm.ELM_INTEVENT_WAIT:
		return false, true, true
	case vm.ELM_INTEVENT_WAIT_KEY:
		return true, true, true
	case vm.ELM_INTEVENT_CHECK:
		return false, false, true // 值由调用方按需要读取 ev.checkEvent()
	default:
		return false, false, false
	}
	return false, false, true
}

type maskState struct {
	name         string
	hasName      bool
	xEv, yEv     *intEventState
	extra        map[int32]int32
	scriptEvents map[int32]*intEventState
}

func newMaskState() *maskState {
	return &maskState{
		xEv: newIntEvent(0), yEv: newIntEvent(0),
		extra: make(map[int32]int32, 4), scriptEvents: make(map[int32]*intEventState, 4),
	}
}

func (m *maskState) reinit() {
	m.name, m.hasName = "", false
	m.xEv.reinit()
	m.yEv.reinit()
	clear(m.extra)
	clear(m.scriptEvents)
}

// effectState 对应 SCREEN 的 ScreenEffectState：一组 IntEvent + 标量。
// events 按"规范化属性 op"（见 screen.go 的映射）建键。
type effectState struct {
	events     map[int32]*intEventState
	beginOrder int32
	beginLayer int32
	endOrder   int32
	endLayer   int32
	wipeCopy   int32
	wipeErase  int32
}

func newEffectState() *effectState {
	// Rust ScreenEffectState::default：范围 (0,MinInt32)..(0,MaxInt32)。
	return &effectState{
		events:     make(map[int32]*intEventState, 8),
		beginLayer: math.MinInt32, endLayer: math.MaxInt32,
	}
}

type quakeState struct {
	quakeType  int32
	vec        int32
	power      int32
	curTime    int32
	totalTime  int32
	ending     bool
	endCur     int32
	endTotal   int32
	cnt        int32
	endCnt     int32
	centerX    int32
	beginOrder int32
	beginLayer int32
	endOrder   int32
	endLayer   int32
	centerY    int32
}

type editBoxState struct {
	created    bool
	visible    bool
	text       string
	cursor     int // 字节位置（Go 字符串按字节走，写入时对齐到 rune 边界）
	anchor     int
	hasAnchor  bool
	mojiSize   int32
	x, y, w    int32
	h          int32
	maxLen     int64
	color      int32
	actionFlag int32
	password   bool
	focused    bool
}

type msgbkVoice struct {
	no, chara int64
}

type msgbkEntry struct {
	saveID backlogSaveID
	saveAvailable bool
	originalName string
	debugMessage string
	kind    int // 0 空, 1 图, 2 消息, 3 KOE, 4 姓名
	file    string
	x, y    int32
	msg     string
	name    string
	voices  []msgbkVoice
	nextVoice int
	koeNo   int64
	charaNo int64
	scnNo   int32
	lineNo  int32
}

type msgbkState struct {
	history   []msgbkEntry
	cntMax    int
	cnt       int
	startPos  int
	insertPos int
	lastPos   int
	newMsg    bool
}

func newMsgbkState() *msgbkState {
	st := &msgbkState{history: make([]msgbkEntry, 256), cntMax: 256, newMsg: true}
	for i := range st.history {
		st.history[i].scnNo, st.history[i].lineNo = -1, -1
	}
	return st
}

func (s *msgbkState) clear() {
	for i := range s.history {
		s.history[i] = msgbkEntry{scnNo: -1, lineNo: -1}
	}
	s.cnt, s.startPos, s.insertPos, s.lastPos = 0, 0, 0, 0
	s.newMsg = true
}

// frameActionReg 是一个 FRAME_ACTION 注册项（对应 ObjectFrameActionState 的全局形态）。
type frameActionReg struct {
	scnName     string
	cmdName     string
	counter     counter
	endTime     int64
	realTime    bool
	endFlag     bool
	args        []vm.Value
	objectChain []int32 // 非空表示对象级（FRAME_ACTION_CH），执行时作为 CurrentObjectChain
	formChain   []int32 // 形如 [FORM, ARRAY, idx]，供 finish 回调定位
}

type eventWaitState struct {
	ev      *intEventState
	keySkip bool
	returns bool
}

type formState struct {
	intProps map[uint32]map[int32]int64
	strProps map[uint32]map[int32]string
	intLists map[uint32][]int32
	strLists map[uint32][]string

	events        []*intEventState
	intEventRoots map[uint32]*intEventState
	intEventLists map[uint32][]*intEventState
	eventWait     *eventWaitState
	groupWait     *groupWaitState // OBJBTNGROUP.SEL 选择等待（groupwait.go）
	lastEventTick time.Time

	// MWND 窗口按钮启停（SYSCOM.SET_MWND_BTN_*）：按模板按钮下标记，
	// 无参调用切换全禁用标志；触摸禁用单独记（舞台命中按指针类型分流，
	// 当前 capi 指针无设备类型，只落存储——Rust 桌面版同样只认 touch 位）。
	mwndBtnDisabled     map[int32]bool
	mwndBtnDisableAll   bool
	mwndBtnTouchDisable bool

	// 输入状态（runtime/input.rs 的单份状态；脚本 NEXT 操作清边沿 stock）。
	mouseX, mouseY   int32
	mousePosValid    bool
	wheelDelta       int64
	wheelFrame       uint64
	vkDown           [256]bool
	vkDownStock      [256]bool
	vkUpStock        [256]bool
	vkDownUpStock    [256]uint8
	vkFlickStock     [256]bool
	vkFlickAngle     [256]float64
	vkFlickPixel     [256]float64
	vkFlickStartSet  [256]bool
	vkFlickStartX    [256]int32
	vkFlickStartY    [256]int32
	joyDown          [32]bool
	joyDownStock     [32]bool
	joyUpStock       [32]bool
	joyDownUpStock   [32]uint8
	joySwapAB        bool
	joySwapXY        bool
	joypadModeActive bool
	keyDisable       map[uint8]bool
	// 输入帧戳：事件在两次 pump 之间到达时盖戳为下一帧号；BeginInputFrame
	// 递增帧号并清除盖戳过期的边沿，使 ON_DOWN 只对一帧脚本可见（见 inputstate.go）。
	inputFrame     uint64
	vkDownStamp    [256]uint64
	vkUpStamp      [256]uint64
	vkDownUpStamp  [256]uint64
	vkFlickStamp   [256]uint64
	joyDownStamp   [32]uint64
	joyUpStamp     [32]uint64
	joyDownUpStamp [32]uint64

	// 表格类表单状态（CGTABLE/BGMTABLE/DATABASE/G00BUF）。
	cgFlags         []int32
	cgTableOff      bool
	cgTable         *format.CgTable
	cgTableLoaded   bool
	bgmFlags        []bool
	bgmAllFlag      bool
	bgmListened     map[string]bool
	databases       []*format.DBSDatabase
	databasesOff    bool
	databasesLoaded bool
	g00bufs         []string

	editboxes  []*editBoxState
	masks      []*maskState
	msgbk      *msgbkState
	effects    []*effectState
	quakes     []*quakeState
	shakeNo    int64
	shakeStart time.Time
	// shakeCurTime/CurX/CurY 是抖动步进状态（Rust ScreenShakeState）。
	shakeCurTime int32
	shakeCurX    int32
	shakeCurY    int32

	systemActive   bool
	systemDebug    bool
	systemLanguage string
	dummyChecks    map[string]bool

	frameActions     map[uint32]*frameActionReg
	frameActionLists map[uint32][]*frameActionReg
	// OBJECT.FRAME_ACTION(_CH) 注册（见 frameaction.go objectFrameActionHook）。
	objectFrameActions map[objectFrameActionKey]*frameActionReg

	excallReady       bool
	excallFreePending bool

	syscomPending  int
	pendingScene   string
	pendingSceneZ  int32
	syscomMenuOpen bool
	systemExtraStr string

	prompt promptState

	curMwndNo       int64
	curMwndStage    int
	curMwndElm      []int32
	curSelMwndNo    int64
	curSelMwndStage int
	lastMwndNo      int64
	lastSelMwndNo   int64

	fogName string
	fogXEv  *intEventState
	fogYEv  *intEventState

	// MWND 文本状态（见 mwnd_text.go/textruns.go）：按 (stage,idx) 键存正文/名字/
	// 逐字揭示进度；全局 s.text 是当前窗的镜像（Flutter 兜底框用）。
	mwndTexts map[int64]*mwndTextState
	// backlog 是会话级回想条目（speaker+text，cap 500 丢最旧，见 fallback_menu.go）。
	backlog             []backlogUnit
	backlogPending      backlogUnit
	backlogActive       bool
	verticalWriting     bool
	mwndRenderMojiIdx   int32
	mwndRenderShadowIdx int32
	mwndRenderFuchiIdx  int32
	defaultMwndNo       int32
	colorTable          []uint32
	selbtnTemplates     []selbtnTemplate
	buttonActionTempl   []buttonActionTemplate
	buttonSeTemplates   []buttonSeTemplate
	msgBtnColorNos      [][3]int32
	mwndTemplateDefs    []mwndTemplateDefault

	capturePending bool
	// 捕获管线状态（见 capture.go）。
	captureThumb      *capturedImage
	captureThumbPrior int32
	captureBuffer     *capturedImage
	captureSizeW      int32
	captureSizeH      int32
	captureForTweet   bool
	tweetImage        *capturedImage

	extra map[string]any
}

func newFormState() *formState {
	language, ok := os.LookupEnv("SIGLUS_LANGUAGE")
	if !ok {
		language = "JP"
	}
	st := &formState{
		intProps:            make(map[uint32]map[int32]int64, 8),
		strProps:            make(map[uint32]map[int32]string, 8),
		intLists:            make(map[uint32][]int32, 8),
		strLists:            make(map[uint32][]string, 8),
		intEventRoots:       make(map[uint32]*intEventState, 4),
		intEventLists:       make(map[uint32][]*intEventState, 4),
		keyDisable:          make(map[uint8]bool, 8),
		bgmListened:         make(map[string]bool, 8),
		dummyChecks:         make(map[string]bool, 4),
		frameActions:        make(map[uint32]*frameActionReg, 4),
		frameActionLists:    make(map[uint32][]*frameActionReg, 4),
		mwndTexts:           make(map[int64]*mwndTextState, 4),
		mwndRenderShadowIdx: 1, mwndRenderFuchiIdx: 1,
		systemActive:   true,
		systemLanguage: language,
		shakeNo:        -1,
		msgbk:          newMsgbkState(),
		curMwndNo:      -1,
		curSelMwndNo:   -1,
		lastMwndNo:     -1,
		lastSelMwndNo:  -1,
		extra:          make(map[string]any, 4),
	}
	st.fogXEv = newIntEvent(0)
	st.fogYEv = newIntEvent(0)
	return st
}

// formExtra 按键取出表单私有状态（指针型），不存在则用 init 建立并存入。
func formExtra[T any](h *hostBridge, key string, init func() T) T {
	if v, ok := h.forms.extra[key]; ok {
		if t, ok := v.(T); ok {
			return t
		}
	}
	t := init()
	h.forms.extra[key] = t
	return t
}

func (h *hostBridge) trackEvent(ev *intEventState) {
	for _, e := range h.forms.events {
		if e == ev {
			return
		}
	}
	h.forms.events = append(h.forms.events, ev)
}

func (h *hostBridge) newTrackedEvent(def int32) *intEventState {
	ev := newIntEvent(def)
	h.trackEvent(ev)
	return ev
}

// tickFormEvents 推进全部 IntEvent 并检查事件等待是否结束。
// 游戏时间在 TIME_STOP 时冻结、skip 时与 counter 一致地加速（Rust tick_frame 的等价行为）。
func (h *hostBridge) tickFormEvents(now time.Time) {
	st := h.forms
	if st.lastEventTick.IsZero() {
		st.lastEventTick = now
	} else if real := now.Sub(st.lastEventTick).Milliseconds(); real > 0 {
		st.lastEventTick = st.lastEventTick.Add(time.Duration(real) * time.Millisecond)
		game := real
		if h.scriptSkipping() {
			game *= 32
		}
		gi, ri := int32(min(game, 1<<31-1)), int32(min(real, 1<<31-1))
		for _, ev := range st.events {
			egi, eri := gi, ri
			if h.timeStop && !ev.externClock {
				// Rust globals.tick_frame 把 int_event/screen/object/mask/fog 放在
				// !time_stop_flag 块内：game 与 real 都不推进（含 real_flag 事件）。
				// lastEventTick 已前进，解冻后不会补跳；externClock 等待留在块外。
				egi, eri = 0, 0
			}
			ev.updateTime(egi, eri)
			ev.frame()
		}
	}
	h.tickQuakes(now)
	h.tickShake(now)
	h.tickObjectEvents()
	if h.waitKind == waitEvent && st.eventWait != nil {
		if ev := st.eventWait.ev; ev == nil || !ev.checkEvent() {
			h.endEventWait(0)
		}
	}
}

func (h *hostBridge) startEventWait(ev *intEventState, keySkip, returns bool) {
	h.forms.eventWait = &eventWaitState{ev: ev, keySkip: keySkip, returns: returns}
	h.waitKind = waitEvent
	h.blockGen++
	h.RequestProcBoundary(vm.ProcTimeWait)
}

func (h *hostBridge) endEventWait(result int64) {
	if h.forms.eventWait != nil && h.forms.eventWait.returns {
		h.StackPush(vm.IntValue(result))
	}
	h.forms.eventWait = nil
	h.waitKind = waitNone
	h.blockGen++
}

// --- 通用属性存储（prop_access.rs 的等价实现） -------------------------------

func chainKey32(parts []int32) int32 {
	h := uint32(0x811C9DC5)
	for _, p := range parts {
		h ^= uint32(p)
		h *= 0x01000193
	}
	return int32(h)
}

func (h *hostBridge) pushDefault(retForm int64) {
	if retForm == int64(vm.FM_STR) {
		h.StackPush(vm.StrValue(""))
	} else {
		h.StackPush(vm.IntValue(0))
	}
}

// pushStoredOrDefault 的顺序与 Rust 一致：ret 为 STR 时先读字符串表；
// 非 STR 时若字符串属性存在同样先返回字符串（这是上游语义，勿"优化"掉）。
func (h *hostBridge) pushStoredOrDefault(formID uint32, key int32, retForm int64) {
	if retForm == int64(vm.FM_STR) {
		h.StackPush(vm.StrValue(h.forms.strProps[formID][key]))
		return
	}
	if m := h.forms.strProps[formID]; m != nil {
		if s, ok := m[key]; ok {
			h.StackPush(vm.StrValue(s))
			return
		}
	}
	h.StackPush(vm.IntValue(h.forms.intProps[formID][key]))
}

// storeOrPushProp：赋值形态（AlID==1）存第一个参数并推 0；否则推已存值。
func (h *hostBridge) storeOrPushProp(formID uint32, key int32, meta vm.CallMeta, args []vm.Value) {
	if meta.AlID == 1 && len(args) > 0 {
		v := args[0].Unwrap()
		if s, ok := v.AsStr(); ok {
			m := h.forms.strProps[formID]
			if m == nil {
				m = make(map[int32]string, 4)
				h.forms.strProps[formID] = m
			}
			m[key] = s
		} else if n, ok := v.AsI64(); ok {
			m := h.forms.intProps[formID]
			if m == nil {
				m = make(map[int32]int64, 4)
				h.forms.intProps[formID] = m
			}
			m[key] = n
		}
		h.StackPush(vm.IntValue(0))
		return
	}
	h.pushStoredOrDefault(formID, key, meta.RetForm)
}

func (h *hostBridge) intListFor(formID uint32) []int32 {
	if l, ok := h.forms.intLists[formID]; ok {
		return l
	}
	l := make([]int32, 0)
	h.forms.intLists[formID] = l
	return l
}

func (h *hostBridge) strListFor(formID uint32) []string {
	if l, ok := h.forms.strLists[formID]; ok {
		return l
	}
	l := make([]string, 0)
	h.forms.strLists[formID] = l
	return l
}
