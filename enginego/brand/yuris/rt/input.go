package rt

import (
	"embed"
	"math/bits"
	"sort"
	"strconv"
	"strings"
)

// 输入状态机（对应参考实现 yu-rt::input）。
//
// 语义来自手册 basic/input.html：按键计数器是**带符号帧计数**，不是 bool。
// 按下时 1→2→3…，松开的瞬间 -1，此后每帧继续 -1，直到再次按下。
// 脚本用 `@_KEY_A == 1` 判断"本帧按下"、`> 0` 判断"按住"。
//
// 时钟与输入都由宿主注入（A3 确定性）：本层不读真实设备，只消费
// 宿主推入的按键集合与光标位置。

//go:embed data/button-code-abi.tsv
var buttonCodeFS embed.FS

// InputFrame 是一帧的输入快照。
type InputFrame struct {
	Pressed map[string]bool
	CursorX int64
	CursorY int64
}

// NewInputFrame 建空快照。
func NewInputFrame() InputFrame { return InputFrame{Pressed: map[string]bool{}} }

// inputCounter 是一个按钮的计数器。
type inputCounter struct {
	value int64
	down  bool
}

func (c *inputCounter) step(down bool) {
	switch {
	case !c.down && !down:
		c.value--
	case !c.down && down:
		c.value = 1
	case c.down && !down:
		c.value = -1
	default:
		c.value++
	}
	c.down = down
}

// InputSettings 是 INPUT / MOUSE 命令控制的输入源开关与光标设置。
type InputSettings struct {
	Keyboard bool
	Pad      bool
	Mouse    bool
	// MouseMode 0..2（MOUSE[MODE]）。
	MouseMode int64
	// MouseTimeMS 是 MOUSE[TIME]：自动隐藏毫秒。
	MouseTimeMS int64
	// MoveReactive / ClickReactive / WheelReactive 是 MOUSE[MOVE/CLICK/WHEEL]
	// 的「自动隐藏后哪些鼠标输入会重新显示光标」标志。
	MoveReactive  bool
	ClickReactive bool
	WheelReactive bool
	// Cursor 光标形状编号（MOUSE[CURSOR] 0..13）。
	Cursor int64
	// CursorHotspot 是 MOUSE[HX]/[HY] 自定义光标热点。
	CursorHotspot [2]int64
	// CursorID 自定义光标资产。
	CursorID []byte
	// CursorWarp 是 MOUSE[X/Y] 的光标 warp 请求（宿主消费；nil = 无请求）。
	CursorWarp *[2]*int64
}

// DefaultInputSettings 返回手册默认（三个输入源都开 + 引擎窗口初态）。
func DefaultInputSettings() InputSettings {
	return InputSettings{
		Keyboard: true, Pad: true, Mouse: true,
		// 引擎在窗口创建时显示系统光标；ERIS 启动即 MOUSE[MODE=1 …]。
		MouseMode: 2, MouseTimeMS: 2500,
		MoveReactive: true, ClickReactive: true, WheelReactive: true,
	}
}

// InputState 是输入运行状态。
type InputState struct {
	counters map[int64]*inputCounter
	counts   map[int64]int64
	prev     InputFrame
	current  InputFrame

	settings InputSettings
	// pressed 是宿主本帧推入的按下集合（名字，不含前缀）。
	pressed map[string]bool
	cursor  [2]int64
	// codeOverrides 是脚本对 _CODE_* 的改写（键位重映射）。
	codeOverrides map[uint16]int64
	keyLast       int64
	mouseLast     int64
	anyID         int64
	// padCounters / padCounts 是手柄码的计数器与累计次数（无宿主注入恒 0）。
	padCounters map[int64]*inputCounter
	padCounts   map[int64]int64
	// swallowClick 是「INPUT[MOUSE] 重新启用吞掉本次点击」锁存：下一次
	// 鼠标左键按下沿被吞掉（引擎 DAT_00801860=1）。
	swallowClick bool
	// timeline 是逐帧输入时间线（nil = live 注入，见 AdvanceFrame）。
	timeline *InputTimeline
	// timelineFrame 是最近一次被时间线推进的逻辑帧号。
	timelineFrame uint64
	// timelineStarted 区分"尚未推进过"与"推进过第 0 帧"。
	timelineStarted bool
	// counterCodes 是计数器表的码升序缓存（只增不减，长度变化时重建）。
	counterCodes []int64
}

// NewInputState 建输入状态。
func NewInputState() *InputState {
	s := &InputState{
		counters:      map[int64]*inputCounter{},
		counts:        map[int64]int64{},
		prev:          NewInputFrame(),
		current:       NewInputFrame(),
		settings:      DefaultInputSettings(),
		pressed:       map[string]bool{},
		codeOverrides: map[uint16]int64{},
		padCounters:   map[int64]*inputCounter{},
		padCounts:     map[int64]int64{},
	}
	// 码 0 = _KEY_ANY；1..7 = 鼠标；其余来自 ABI 表（按码去重）。
	s.counters[0] = &inputCounter{}
	for code := int64(1); code <= 7; code++ {
		s.counters[code] = &inputCounter{}
	}
	for _, code := range buttonCodes() {
		if _, ok := s.counters[int64(code)]; !ok {
			s.counters[int64(code)] = &inputCounter{}
		}
	}
	return s
}

// buttonABI 是按钮名 → 引擎码（Windows VK / 鼠标基码）。
var buttonABIMap = parseButtonCodes()

func parseButtonCodes() map[string]int64 {
	out := map[string]int64{}
	data, err := buttonCodeFS.ReadFile("data/button-code-abi.tsv")
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 2 {
			continue
		}
		code, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		if err != nil {
			continue
		}
		out[strings.TrimSpace(parts[0])] = code
	}
	return out
}

func buttonCodes() []int64 {
	out := make([]int64, 0, len(buttonABIMap))
	for _, code := range buttonABIMap {
		out = append(out, code)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ButtonCode 返回逻辑按钮名对应的引擎码。
// 接受 "KEY_A"、"MOUSE_L"、"ENTER" 三种写法；手柄名（`PAD_UP0` /
// `PAD_BUTTON0_1`）按纯算术段解析（参考 yu-rt::input 的 code_of_button_name）。
func ButtonCode(name string) (int64, bool) {
	base := name
	switch {
	case strings.HasPrefix(name, "KEY_"):
		base = strings.TrimPrefix(name, "KEY_")
	case strings.HasPrefix(name, "MOUSE_"):
		// MOUSE_L1/L2/L3/M1… 是基名的连号变体（ycd 415..434），基名同码。
		base = trimTrailingDigits(name)
	case strings.HasPrefix(name, "PAD_"):
		// 手柄段不在 ABI 数据表里（纯算术，REA case 0x114/0x118/0x21f/0x223）。
		return padNameCode(strings.TrimPrefix(name, "PAD_"))
	}
	code, ok := buttonABIMap[base]
	return code, ok
}

// padNameCode 解析 `PAD_UP0` / `PAD_BUTTON0_1` 形态的手柄按钮名。
//
// 参考 pad_code_of_name:方向名后跟手柄号（`UP0`/`DOWN1`/`LEFT2`/`RIGHT3`），
// 按钮是 `BUTTON<n>_<m>`。与 `_PAD_UP(n)` 系统变量共用同一段几何
// （384 + n*36 + …），宿主注入的名字与脚本读的码必须是同一个。
// 形态不符返回 ok=false（不猜）。
func padNameCode(rest string) (int64, bool) {
	// 方向:kind 后面全是数字。
	switch {
	case strings.HasPrefix(rest, "UP"):
		if n, ok := parsePadIndex(strings.TrimPrefix(rest, "UP")); ok {
			return padDirCode(0, n), true
		}
		return 0, false
	case strings.HasPrefix(rest, "DOWN"):
		if n, ok := parsePadIndex(strings.TrimPrefix(rest, "DOWN")); ok {
			return padDirCode(1, n), true
		}
		return 0, false
	case strings.HasPrefix(rest, "LEFT"):
		if n, ok := parsePadIndex(strings.TrimPrefix(rest, "LEFT")); ok {
			return padDirCode(2, n), true
		}
		return 0, false
	case strings.HasPrefix(rest, "RIGHT"):
		if n, ok := parsePadIndex(strings.TrimPrefix(rest, "RIGHT")); ok {
			return padDirCode(3, n), true
		}
		return 0, false
	case strings.HasPrefix(rest, "BUTTON"):
		body := strings.TrimPrefix(rest, "BUTTON")
		padText, buttonText, found := strings.Cut(body, "_")
		if !found {
			return 0, false
		}
		n, ok := parsePadIndex(padText)
		if !ok {
			return 0, false
		}
		m, ok := parsePadIndex(buttonText)
		if !ok {
			return 0, false
		}
		return padButtonCode(n, m), true
	}
	return 0, false
}

// parsePadIndex 解析手柄下标（必须是非空数字；接受任意非负十进制）。
func parsePadIndex(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	var n int64
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		if n > 1<<20 {
			return 0, false
		}
		n = n*10 + int64(s[i]-'0')
	}
	return n, true
}

// trimTrailingDigits 去掉尾部数字（`MOUSE_L1` → `MOUSE_L`）。
func trimTrailingDigits(s string) string {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	if i == 0 {
		return s
	}
	return s[:i]
}

// Press 记下宿主本帧按下的按钮（名字可为 KEY_A/MOUSE_L/ENTER）。
func (s *InputState) Press(name string, down bool) {
	if down {
		s.pressed[name] = true
	} else {
		delete(s.pressed, name)
	}
}

// SetPressed reports if a real hold changed. Repeated up/cancel messages
// must not advance another engine frame, and duplicate downs are not edges.
func (s *InputState) SetPressed(name string, down bool) bool {
	if s.pressed[name] == down {
		return false
	}
	s.Press(name, down)
	return true
}

func (s *InputState) IsPressed(name string) bool { return s.pressed[name] }

// ClearPressed 释放当前宿主输入（例如读档后）。
func (s *InputState) ClearPressed() { clear(s.pressed) }

// SetCursor 设置光标位置（引擎像素）。
func (s *InputState) SetCursor(x, y int64) {
	s.cursor = [2]int64{x, y}
	s.current.CursorX = x
	s.current.CursorY = y
}

// Cursor 返回光标位置。
func (s *InputState) Cursor() (int64, int64) { return s.cursor[0], s.cursor[1] }

// ApplyInput 处理 INPUT[KEY/PAD/MOUSE]（-1 表示未给出）。
//
// MOUSE 从禁用→启用时置一次「吞掉本次点击」锁存（官方 DAT_00801860=1：
// 重新启用后第一帧左键按下沿不计入，避免把重新启用当成一次点击）。
func (s *InputState) ApplyInput(key, pad, mouse int64) {
	if key >= 0 {
		s.settings.Keyboard = key != 0
	}
	if pad >= 0 {
		s.settings.Pad = pad != 0
	}
	if mouse >= 0 {
		wasOff := !s.settings.Mouse
		s.settings.Mouse = mouse != 0
		if wasOff && s.settings.Mouse {
			s.swallowClick = true
		}
	}
}

// Settings 返回输入设置（宿主用于光标显示）。
func (s *InputState) Settings() InputSettings { return s.settings }

// ApplyMouse 处理 MOUSE 命令的全部字段（None 语义 = nil 指针表示未给出）。
//
// 数值范围按手册 clamp（MODE 0..2，CURSOR 0..13）；X/Y 会记录一次 warp 请求
// 并就地更新当前光标（宿主消费 TakeCursorWarp）。
func (s *InputState) ApplyMouse(mode, timeMS *int64, moveReactive, clickReactive, wheelReactive *bool,
	cursor, x, y, hx, hy *int64, id []byte) {
	if mode != nil {
		s.settings.MouseMode = clampInt64(*mode, 0, 2)
	}
	if timeMS != nil {
		if *timeMS < 0 {
			s.settings.MouseTimeMS = 0
		} else {
			s.settings.MouseTimeMS = *timeMS
		}
	}
	if moveReactive != nil {
		s.settings.MoveReactive = *moveReactive
	}
	if clickReactive != nil {
		s.settings.ClickReactive = *clickReactive
	}
	if wheelReactive != nil {
		s.settings.WheelReactive = *wheelReactive
	}
	if cursor != nil {
		s.settings.Cursor = clampInt64(*cursor, 0, 13)
	}
	if hx != nil {
		s.settings.CursorHotspot[0] = *hx
	}
	if hy != nil {
		s.settings.CursorHotspot[1] = *hy
	}
	if id != nil {
		s.settings.CursorID = append([]byte(nil), id...)
	}
	if x != nil || y != nil {
		warp := [2]*int64{x, y}
		s.settings.CursorWarp = &warp
		if x != nil {
			s.cursor[0] = *x
			s.current.CursorX = *x
		}
		if y != nil {
			s.cursor[1] = *y
			s.current.CursorY = *y
		}
	}
}

// TakeCursorWarp 取走 MOUSE[X/Y] 的 warp 请求（宿主消费）。
func (s *InputState) TakeCursorWarp() *[2]*int64 {
	w := s.settings.CursorWarp
	s.settings.CursorWarp = nil
	return w
}

// Advance 推进一帧：按当前按下集合更新所有计数器。
//
// 引擎 FUN_0041a4b8：INPUT 关闭某个源时**整段跳过**该源的计数器更新
// （状态冻结，而不是当成松开）。
func (s *InputState) Advance() { s.stepCounters(s.swallowedHold()) }

// SetTimeline 安装逐帧输入时间线（nil = 清除，回到 live 注入）。
//
// 时间线是回放/对拍的确定性入口：同一份时间线重放必须得到同样的计数器
// 轨迹（参考 yu-rt/src/input.rs 的 InputTimeline）。安装后 input 不再读
// 宿主推入的 pressed 集合，而是按逻辑帧号取快照。
func (s *InputState) SetTimeline(tl *InputTimeline) {
	s.timeline = tl
	s.timelineFrame = 0
	s.timelineStarted = false
}

// Timeline 返回当前安装的时间线；nil = live 注入。
func (s *InputState) Timeline() *InputTimeline { return s.timeline }

// AdvanceFrame 按逻辑帧推进一帧；返回 false 表示"该帧已采样过，未推进"。
//
// 为什么需要"同帧不推进"：宿主一个 tick 里可能跑多条额外逻辑帧（`Run` 的
// 自旋），而时间线按逻辑帧号定义。参考实现 vm.rs 的 beginInputFrame 用
// `sched.Frame()+1` 采样一次，同一帧号重复调用没有新快照可用，重复推进只会
// 把计数器多走一格 —— 那会让"按住第 N 帧"的脚本判断整体偏移。
//
// 未安装时间线时退化为 Advance（live 行为逐字节不变）。
func (s *InputState) AdvanceFrame(frame uint64) bool {
	if s.timeline == nil {
		s.Advance()
		return true
	}
	if s.timelineStarted && frame == s.timelineFrame {
		return false
	}
	s.timelineFrame = frame
	s.timelineStarted = true
	state, exact := s.timeline.At(frame)
	if !exact {
		// 没有该帧的显式设定：沿用 ≤frame 的最近一次**按住**集合，但**不带**
		// 脉冲。参考 `effective` 整帧克隆会把上一帧的 pulses 一起沿下来，而
		// pulses 的定义就是"只在该帧生效"（滚轮一格、单帧点击）；两者冲突时
		// 以 pulses 的定义为准，否则滚轮会被后续所有帧继续当成按住。
		state, _ = s.timeline.Effective(frame)
	}
	// 时间线的按下集合覆盖宿主推入的实时集合：回放时两者不能混用，
	// 否则同一次按键会被算两次（一次来自 pressed，一次来自时间线）。
	prevPressed := s.pressed
	s.pressed = map[string]bool{}
	if state != nil {
		for name := range state.Pressed {
			s.pressed[name] = true
		}
		// 只有显式设定的那一帧才并入 pulses；沿用的快照不带脉冲。
		if exact {
			for name := range state.Pulses {
				s.pressed[name] = true
			}
		}
		s.SetCursor(state.Cursor[0], state.Cursor[1])
	}
	s.stepCounters(s.swallowedHold())
	s.pressed = prevPressed
	return true
}

// swallowedHold 报告"重新启用的吞点击锁存是否仍然有效"。
//
// 上一帧左键已经按住时，本次按下沿不算"重新启用后的第一次点击"，锁存自然
// 失效；这个判定只看计数器当前物理态，不影响任何其它源。
func (s *InputState) swallowedHold() bool {
	if !s.swallowClick {
		return false
	}
	if c, ok := s.counters[1]; ok && c.down {
		return false
	}
	return true
}

// downSetLowBits 是 DownSet 固定位图覆盖的码区间（`0..1024`）。参考
// `DownSet` 用 `[u64;16]` 位图 + 小数表，正好 1024 位；引擎按钮码的
// 键盘段(8..255)/鼠标段(1..7)全落在低位，手柄段(>=384)也在 1024 内。
const downSetLowBits = 1024

// DownSet 是本帧按下按钮码的紧凑集合（**无堆分配**，除 >=1024 的少量外码）。
//
// 参考 `input.rs` 的 `DownSet{bits:[u64;16], high:SmallVec}`：常规路径只
// 置位/查一个 u64 位；Go 旧实现每帧建一个 map，热路径每逻辑帧一次分配。
type DownSet struct {
	bits [downSetLowBits / 64]uint64
	high []int64
}

// Insert 记录一个按钮码。
func (d *DownSet) Insert(code int64) {
	if code >= 0 && code < downSetLowBits {
		d.bits[code>>6] |= 1 << uint(code&63)
		return
	}
	for _, c := range d.high {
		if c == code {
			return
		}
	}
	d.high = append(d.high, code)
}

// Contains 报告按钮码是否在集合里。
func (d *DownSet) Contains(code int64) bool {
	if code >= 0 && code < downSetLowBits {
		return d.bits[code>>6]&(1<<uint(code&63)) != 0
	}
	for _, c := range d.high {
		if c == code {
			return true
		}
	}
	return false
}

// AnyKeyboard 报告低位段里是否任一**键盘源**码被按下（`_KEY_ANY` 的数据源）。
//
// 与参考 `advance` 的 any_down 同口径：只算 `source_of_code == Keyboard`、
// 码 != 0 且本帧按下。低位段按码升序，与 map 的无序遍历无关。
func (d *DownSet) AnyKeyboard() bool {
	for idx, word := range d.bits {
		for word != 0 {
			code := int64(idx*64 + bits.TrailingZeros64(word))
			word &= word - 1 // clear lowest set bit
			if code != 0 && sourceOfCode(code) == inputSourceKeyboard {
				return true
			}
		}
	}
	return false
}

// forEachPadCode 对集合里落在手柄码段（>= padBase）的已按下码回调一次。
//
// 两个来源都按 `>= padBase` 过滤：低位位图从 padBase 所在字开始扫，外码
// 表逐个判 —— 负码（Insert 允许任何 int64）与外码都不会误当手柄码。
func (d *DownSet) forEachPadCode(fn func(code int64)) {
	firstWord := int(padBase) / 64
	for idx := firstWord; idx < len(d.bits); idx++ {
		word := d.bits[idx]
		for word != 0 {
			code := int64(idx*64 + bits.TrailingZeros64(word))
			word &= word - 1 // clear lowest set bit
			if code >= padBase {
				fn(code)
			}
		}
	}
	for _, code := range d.high {
		if code >= padBase {
			fn(code)
		}
	}
}

// collectDownSet 把宿主 pressed 名集合解析成按钮码 DownSet（无前缀语义）。
//
// 值接收/值返回：常规路径（全部码 <1024）只在栈上置位，零堆分配；只有
// >=1024 的外码才触发 high 的 append。
func collectDownSet(pressed map[string]bool) DownSet {
	var d DownSet
	for name := range pressed {
		if code, ok := ButtonCode(name); ok {
			d.Insert(code)
		}
	}
	return d
}

// stepCounters 是 Advance/AdvanceFrame 共用的计数器推进入口。
//
// 遍历顺序按**按钮码升序**：参考实现用 BTreeMap，同一帧里两个不同源的键
// 同时起身时 `_KEYLAST/_MOUSELAST` 只记最后出现的那一个；Go 的 map 顺序随机，
// 不排序会让同一次输入在不同运行间给出不同的 last 值。
func (s *InputState) stepCounters(swallow bool) {
	downSet := collectDownSet(s.pressed)
	anyDown := downSet.AnyKeyboard()
	for _, code := range s.counterOrder() {
		counter := s.counters[code]
		pressed := downSet.Contains(code)
		if code == 0 {
			pressed = anyDown
		}
		// 源被关闭 ⇒ 该源计数器冻结（不 step）。
		if !s.sourceEnabled(code) {
			continue
		}
		if swallow && code == 1 && pressed && !counter.down {
			// 吞掉这次左键按下：保持松开状态（不计入按下沿）。
			pressed = false
		}
		wasDown := counter.down
		counter.step(pressed)
		if pressed && !wasDown {
			s.counts[code]++
			// 参考 advance() 的 source 分支:键盘源（含 _KEY_ANY 的码 0）写
			// `_KEYLAST`,鼠标仅 L/R/M(1/2/4) 写 `_MOUSELAST`,手柄钮两者都不写。
			// 码 0 的写入与同一帧键盘键的写入按码序覆盖（0 先、键后）,所以
			// 逐字照抄不会改变可观察值。早期实现的 default 分支把鼠标 U/D
			// 与手柄码也写进 keyLast,与官方不一致。
			switch sourceOfCode(code) {
			case inputSourceKeyboard:
				s.keyLast = code
			case inputSourceMouse:
				if code == 1 || code == 2 || code == 4 {
					s.mouseLast = code
				}
			}
		}
	}
	// 吞点击锁存只消费一次：无论本帧是否真的吞到，都要清掉。
	if swallow {
		s.swallowClick = false
	}
	// 手柄钮与主计数表分开存（历史实现），但推进语义与参考的单表循环一致：
	// 同样按本帧按下集合 step、同样受 INPUT[PAD] 门控、同样累计次数；
	// 手柄码**不**参与 `_KEYLAST/_MOUSELAST`（参考 advance 的 source 分支）。
	// 无注入时 downSet 里没有手柄码 ⇒ 每帧按"从未按下"负增长（参考一致）。
	s.stepPadCounters(&downSet)
	s.prev = s.current
	next := NewInputFrame()
	next.Pressed = s.pressed
	next.CursorX = s.cursor[0]
	next.CursorY = s.cursor[1]
	s.current = next
}

// counterOrder 返回计数器表的码升序视图（缓存，避免每帧排序与分配）。
//
// 只在表长度变化时重建：`SetCounterCode` 可能新增码，但实际调用点一次性
// 建立全部 ABI 码，长度稳定后这里就是纯读取。
func (s *InputState) counterOrder() []int64 {
	if len(s.counterCodes) == len(s.counters) {
		return s.counterCodes
	}
	out := make([]int64, 0, len(s.counters))
	for code := range s.counters {
		out = append(out, code)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	s.counterCodes = out
	return out
}

// sourceEnabled 报告某按钮码所属输入源是否启用。
func (s *InputState) sourceEnabled(code int64) bool {
	switch sourceOfCode(code) {
	case inputSourcePad:
		return s.settings.Pad
	case inputSourceMouse:
		return s.settings.Mouse
	default:
		return s.settings.Keyboard
	}
}

// inputSource 是输入源分类。
type inputSource int

const (
	inputSourceKeyboard inputSource = iota
	inputSourceMouse
	inputSourcePad
)

// padBase / padStride / padButtonOffset 是手柄段几何（REA：384 + n*36，方向
// 占 0..3，按钮区从 +4 起）。
const (
	padBase         int64 = 384
	padStride       int64 = 36
	padButtonOffset int64 = 4
)

// padDirCode 是 `_PAD_<方向>(n)` / `_CODE_PAD_<方向>(n)` 的按钮码（0=UP..3=RIGHT）。
func padDirCode(dir, pad int64) int64 { return padBase + pad*padStride + dir }

// padButtonCode 是 `_PAD_BUTTON(n,m)` 的按钮码（m 取 0..31 环绕）。
func padButtonCode(pad, button int64) int64 {
	m := ((button % 32) + 32) % 32
	return padBase + pad*padStride + padButtonOffset + m
}

// sourceOfCode 按引擎计数器表分类（鼠标 1..7、手柄 >= 384、其余键盘）。
func sourceOfCode(code int64) inputSource {
	switch {
	case code == 0:
		return inputSourceKeyboard
	case code >= 1 && code <= 7:
		return inputSourceMouse
	case code >= padBase:
		return inputSourcePad
	default:
		return inputSourceKeyboard
	}
}

// stepPadCounters advances the separately stored pad counters.
//
// The reference keeps pad codes in the same counter map, so a pad button
// injected by a host (timeline name `PAD_UP0` / `PAD_BUTTON0_1`) participates
// in the normal four-state step and the counts map. Go stores them apart for
// historical reasons; this method reproduces the same observable semantics
// (step, count on a rising edge, INPUT[PAD] gating, no KEYLAST/MOUSELAST).
func (s *InputState) stepPadCounters(downSet *DownSet) {
	// 本帧按下集合里的手柄码也可能从未建过计数器（宿主第一次注入
	// `PAD_BUTTON0_1`）；参考实现用 entry().or_default() 惰性建。
	downSet.forEachPadCode(func(code int64) {
		if _, ok := s.padCounters[code]; !ok {
			s.padCounters[code] = &inputCounter{}
		}
	})
	for code, counter := range s.padCounters {
		// INPUT[PAD] 关闭 ⇒ 该源状态冻结（不是当成松开）。
		if !s.settings.Pad {
			continue
		}
		pressed := downSet.Contains(code)
		wasDown := counter.down
		counter.step(pressed)
		if pressed && !wasDown {
			s.padCounts[code]++
		}
	}
}

// PadCounter 返回手柄码的计数器/累计次数（无注入恒 0）。
func (s *InputState) PadCounter(code int64, isNum bool) int64 {
	if isNum {
		return s.padCounts[code]
	}
	if c, ok := s.padCounters[code]; ok {
		return c.value
	}
	return 0
}

// SetPadCounter 写手柄码计数器/累计次数（按物理状态钳制，无注入即钳到松开）。
func (s *InputState) SetPadCounter(code, value int64, isNum bool) {
	if code < padBase {
		return
	}
	if isNum {
		s.padCounts[code] = value
		return
	}
	c, ok := s.padCounters[code]
	if !ok {
		c = &inputCounter{}
		s.padCounters[code] = c
	}
	if c.down {
		if value > 0 {
			c.value = value
		} else {
			c.value = 0
		}
	} else if value >= 0 {
		c.value = 0
	} else {
		c.value = value
	}
}

// Counter 返回按钮计数器（名字可带前缀）。
func (s *InputState) Counter(name string) int64 {
	code, ok := ButtonCode(name)
	if !ok {
		return 0
	}
	return s.CounterCode(code)
}

// CounterCode 返回码计数器。
//
// 手柄码在参考实现里与键盘/鼠标共用同一张表（`_INP(n)` 按码直读该表），
// Go 侧分开存储，所以这里必须按码段分流，否则宿主注入 `PAD_UP0` 后
// `_INP(@_CODE_PAD_UP(0))` 会读回 0（参考实现读到 1）。
func (s *InputState) CounterCode(code int64) int64 {
	if sourceOfCode(code) == inputSourcePad {
		if c, ok := s.padCounters[code]; ok {
			return c.value
		}
		return 0
	}
	if c, ok := s.counters[code]; ok {
		return c.value
	}
	return 0
}

// Count 返回累计按下次数。
func (s *InputState) Count(name string) int64 {
	code, ok := ButtonCode(name)
	if !ok {
		return 0
	}
	return s.counts[code]
}

// CountCode 返回码累计次数。
//
// 与 CounterCode 同因：参考实现手柄码与键盘/鼠标共用 counts 表，Go 侧分开
// 存储，读侧必须按码段分流。
func (s *InputState) CountCode(code int64) int64 {
	if sourceOfCode(code) == inputSourcePad {
		return s.padCounts[code]
	}
	return s.counts[code]
}

// AnyCounter 返回任意键计数器。
func (s *InputState) AnyCounter() int64 { return s.CounterCode(0) }

// Inp 返回 _INP(index)：index 是按钮码，负数/越界返回 0。
func (s *InputState) Inp(index int64) int64 {
	if index < 0 {
		return 0
	}
	return s.CounterCode(index)
}

// SetCounter 覆盖计数器（脚本写输入变量时按物理状态钳制）。
func (s *InputState) SetCounter(name string, value int64) {
	if code, ok := ButtonCode(name); ok {
		s.SetCounterCode(code, value)
	}
}

// SetCounterCode 覆盖码计数器。code == 0（_KEY_ANY）不写（官方 set_counter_code
// 对 0 直接返回）。
func (s *InputState) SetCounterCode(code, value int64) {
	if code < 0 || code > 0xFFFF {
		return
	}
	if code == 0 {
		return
	}
	// 手柄码走独立的表（见 PadCounter）；参考实现是同一张表，因此 `_INP` 写
	// 一个手柄码后 `_PAD_*` 读回同一个值 —— 这里显式分流。
	if sourceOfCode(code) == inputSourcePad {
		s.SetPadCounter(code, value, false)
		return
	}
	c, ok := s.counters[code]
	if !ok {
		c = &inputCounter{}
		s.counters[code] = c
		// 新增码使码序缓存失效（长度比较会重建）。
		s.counterCodes = nil
	}
	if c.down {
		if value > 0 {
			c.value = value
		} else {
			c.value = 0
		}
	} else if value >= 0 {
		c.value = 0
	} else {
		c.value = value
	}
}

// SetLast 覆盖 _KEYLAST/_MOUSELAST。
func (s *InputState) SetLast(key bool, code int64) {
	if key {
		s.keyLast = code
	} else {
		s.mouseLast = code
	}
}

// KeyLast / MouseLast 是 _KEYLAST / _MOUSELAST。
func (s *InputState) KeyLast() int64   { return s.keyLast }
func (s *InputState) MouseLast() int64 { return s.mouseLast }

// SetCode 写 _CODE_* 覆盖。
func (s *InputState) SetCode(id uint16, value int64) { s.codeOverrides[id] = value }

// CodeValue 读 _CODE_*（优先覆盖）。
func (s *InputState) CodeValue(id uint16, def int64) int64 {
	if v, ok := s.codeOverrides[id]; ok {
		return v
	}
	return def
}

// TextClickRequested 报告点击按钮出现按下沿。
//
// code<=0 与哨兵 0x3ff 都忽略（官方 text_click_requested：`*code > 0 && *code != 0x3ff`）。
func (s *InputState) TextClickRequested(buttons [4]int64) bool {
	for _, code := range buttons {
		if code <= 0 || code == 0x3ff {
			continue
		}
		if c, ok := s.counters[code]; ok && c.value == 1 {
			return true
		}
	}
	return false
}

// TextSkipRequested 报告跳过按钮处于按住。
func (s *InputState) TextSkipRequested(buttons [4]int64) bool {
	for _, code := range buttons {
		if code <= 0 || code == 0x3ff {
			continue
		}
		if c, ok := s.counters[code]; ok && c.value > 0 {
			return true
		}
	}
	return false
}

// ClickRequested 报告左键/回车在本帧按下（宿主点击推进的通用判据）。
func (s *InputState) ClickRequested() bool {
	for _, code := range []int64{1, 13} {
		if c, ok := s.counters[code]; ok && c.value == 1 {
			return true
		}
	}
	return false
}

// Wheel 记滚轮（作为鼠标 U/D 计数）。
func (s *InputState) Wheel(delta int64) {
	name := "MOUSE_D"
	if delta < 0 {
		name = "MOUSE_U"
	}
	s.Press(name, true)
}

func clampInt64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// VKName 把宿主键码转成引擎按钮名。
//
// 协议层 KeyReceiver 只传 Windows VK（uint32）：宿主的 Enter/Escape/方向键
// 已在 Dart 侧转成 tap/wheel，只有设置页等会送原始 VK，因此这里不收
// Flutter LogicalKeyboardKey 的 64 位 keyId。
func VKName(code uint32) string {
	switch code {
	case 13: // Enter
		return "ENTER"
	case 27: // Escape
		return "ESC"
	case 32: // Space
		return "SPACE"
	case 17: // Ctrl
		return "CTRL"
	case 16: // Shift
		return "SHIFT"
	case 37:
		return "LEFT"
	case 38:
		return "UP"
	case 39:
		return "RIGHT"
	case 40:
		return "DOWN"
	case 8:
		return "BS"
	case 9:
		return "TAB"
	}
	if code >= 65 && code <= 90 {
		return "KEY_" + string(rune(code))
	}
	if code >= 48 && code <= 57 {
		return "KEY_" + string(rune(code))
	}
	return ""
}
