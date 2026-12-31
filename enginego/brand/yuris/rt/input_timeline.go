package rt

// 逐帧输入时间线与「系统变量 id → 按钮码」绑定（对应参考 yu-rt/src/input.rs）。
//
// 本文件只移植两个**纯数据**结构，不改 InputState 的行为:
//   - InputTimeline(:329)：帧号 → 该帧按下集合的时间线，缺省帧 = 未按任何键。
//     确定性对拍的关键:同一份时间线重放必须得到同样的计数器轨迹。
//   - InputBinding(:37)：从系统变量 ABI 表构建的 id ↔ 按钮名 ↔ 引擎码映射。
//     参考实现由 `SysVarTable` 驱动（名字前缀解析），Go 侧没有同构的
//     「id → 声明」读取面可直接传引用，因此用访问器注入，避免对
//     vm/sysvar_abi.go 的反向依赖。
//
// 语义严格照参考行号，注释里标注了对照位置。

import (
	"sort"
	"strings"
)

// ButtonName 是一个物理键/鼠标键/手柄钮的逻辑名（与 ycd 系统变量名同构，
// 不含前缀 `_`），例 `KEY_A`、`MOUSE_L`、`PAD_BUTTON`。参考 :30-33。
type ButtonName = string

// TimelineFrame 是一帧的输入状态（**按下集合**，不是计数器）。参考 :286-321。
//
// 命名避开 Go 侧已有的 `InputFrame`（input.go:23）：那是 InputState 的
// 「prev/current 快照」（只有 Pressed/CursorX/CursorY），与时间线的帧状态
// 同名会冲突且语义不同。字段对齐参考的 `pressed`/`pulses`/`cursor`。
//
// pulses 是只在该帧生效的按下（滚轮一格、单帧点击）。参考 :289-290 说明它
// 不进 `InputTimeline::effective` 的「按住保持」，以免滚轮脉冲被后续帧沿用。
type TimelineFrame struct {
	// Pressed 是本帧处于「按住」的按钮集合。
	Pressed map[string]bool
	// Pulses 是只在本帧生效的脉冲按钮集合（下帧自动抬起）。
	Pulses map[string]bool
	// Cursor 是光标逻辑坐标（鼠标域 `@_MOUSE_X/Y`）。
	Cursor [2]int64
}

// NewTimelineFrame 建空帧（无按下、光标原点）。参考 :299-305 的 `new`。
func NewTimelineFrame() *TimelineFrame {
	return &TimelineFrame{
		Pressed: map[string]bool{},
		Pulses:  map[string]bool{},
	}
}

// WithCursor 设置光标坐标（builder 风格，返回自身）。参考 :307-310。
func (f *TimelineFrame) WithCursor(x, y int64) *TimelineFrame {
	f.Cursor = [2]int64{x, y}
	return f
}

// WithPulse 加一个单帧脉冲按钮（builder 风格）。参考 :312-316。
func (f *TimelineFrame) WithPulse(button string) *TimelineFrame {
	if f.Pulses == nil {
		f.Pulses = map[string]bool{}
	}
	f.Pulses[button] = true
	return f
}

// IsPressed 报告某按钮在本帧是否算按下（pressed ∪ pulses）。参考 :318-320。
func (f *TimelineFrame) IsPressed(button string) bool {
	if f == nil {
		return false
	}
	return f.Pressed[button] || f.Pulses[button]
}

// clone 深拷贝按下集合。参考用 `Rc<InputFrame>` 共享（:330）回避复制;
// Go 没有 Rc 语义等价物（int 字段 + map，引用计数要手写才有意义），
// 直接值拷贝更简单且让调用方无法通过别名改到已设定的帧。
func (f *TimelineFrame) clone() *TimelineFrame {
	if f == nil {
		return NewTimelineFrame()
	}
	out := &TimelineFrame{Cursor: f.Cursor}
	if len(f.Pressed) > 0 {
		out.Pressed = make(map[string]bool, len(f.Pressed))
		for k, v := range f.Pressed {
			out.Pressed[k] = v
		}
	} else {
		out.Pressed = map[string]bool{}
	}
	if len(f.Pulses) > 0 {
		out.Pulses = make(map[string]bool, len(f.Pulses))
		for k, v := range f.Pulses {
			out.Pulses[k] = v
		}
	} else {
		out.Pulses = map[string]bool{}
	}
	return out
}

// InputTimeline 是逐帧输入时间线（帧号 → 该帧按下的按钮集合）。参考 :323-331。
//
// 缺省帧 = 未按任何键（手册:未按下时计数器每帧 `-1`）。用 map 而非切片:
// 帧号可以任意稀疏（对拍脚本通常只标「有变化」的帧），切片会被迫按最大帧号
// 分配。参考的 BTreeMap 也是稀疏语义。
type InputTimeline struct {
	frames map[uint64]*TimelineFrame
}

// NewInputTimeline 建空时间线。参考 :334-336。
func NewInputTimeline() *InputTimeline {
	return &InputTimeline{frames: map[uint64]*TimelineFrame{}}
}

// Set 设定某帧的按下集合；同帧重复设定 → 后者覆盖（确定性）。参考 :338-341。
func (t *InputTimeline) Set(frame uint64, frameState *TimelineFrame) {
	if t.frames == nil {
		t.frames = map[uint64]*TimelineFrame{}
	}
	// 存拷贝:调用方之后改动原 frame 不应影响已设定的时间线。
	t.frames[frame] = frameState.clone()
}

// At 取该帧显式设定的状态；未设定返回 false。参考 :343-345。
func (t *InputTimeline) At(frame uint64) (*TimelineFrame, bool) {
	f, ok := t.frames[frame]
	if !ok {
		return nil, false
	}
	return f, true
}

// Effective 返回「该帧生效」的状态: 取 `frame` 及之前**最近一次**显式设定
// （参考 :355 的 `range(..=frame).next_back()`），即「上一次显式设定后保持」。
// 若该帧之前无任何显式帧 → 空帧并返回 false（与旧 effective 语义一致）。
// 参考 :347-351。
//
// 关于 pulses 的边界: 参考 :350 就是整帧克隆，所以 pulses 也会被后续帧沿用
// —— 这与 :289-290 的注释表面冲突。但 advance(:642) 同时消费 pressed 与
// pulses，而真实语料里脉冲帧的**下一帧一定另有一次显式设定**（宿主每帧推入），
// 因此实际不会跨帧泄漏。这里逐字照参考，不做「修正」。
func (t *InputTimeline) Effective(frame uint64) (*TimelineFrame, bool) {
	f, ok := t.effectiveRef(frame)
	if !ok {
		return NewTimelineFrame(), false
	}
	return f.clone(), true
}

// effectiveRef 是 Effective 的借用版（热路径不复制按下集合）。参考 :353-356。
func (t *InputTimeline) effectiveRef(frame uint64) (*TimelineFrame, bool) {
	var best uint64
	var found bool
	for f := range t.frames {
		if f <= frame && (!found || f >= best) {
			best = f
			found = true
		}
	}
	if !found {
		return nil, false
	}
	return t.frames[best], true
}

// Len / IsEmpty 报告显式设定的帧数。参考 :363-369。
func (t *InputTimeline) Len() int      { return len(t.frames) }
func (t *InputTimeline) IsEmpty() bool { return len(t.frames) == 0 }

// --- InputBinding -------------------------------------------------------
//
// 参考 :35-62 的字段与 :73-119 的构造语义。
//
// 为什么用访问器注入而不是直接读 sysvar_abi.go:
//   参考的 `from_sysvars(&SysVarTable)` 依赖「id → 声明」的线性表（`decls[i]`），
//   而 Go 侧 `sysvar_abi.go` 提供的是 `DeclOf(id)` + `Len()`。让本文件直接依赖
//   `*SysVarTable` 会把「输入时间线」和「系统变量装载」绑死（vm 启动顺序耦合）。
//   因此这里只要求调用方给一个 `Lookup(id) → (name, dims, ok)` 访问器，
//   由它把 id 翻译成名字与数组长度; 本文件只做参考 :79-117 的前缀解析。
//   主代理接线时可传 `func(id) { d, ok := tbl.DeclOf(id); return ... }`。
//
// 注意命名冲突: `SysVarDecl` 在 sysvar_abi.go 已存在（含 ValueType 字段）。
// 本文件的访问器复用**包内既有**的 `SysVarDecl`，不新造同义类型 —— 这样
// 闭包转换只是 `func(id uint16) (string, []uint32, bool)`，调用方零成本。

// SysVarLookup 是调用方注入的「id → (名字, 维度)」访问器。
// 返回 ok=false 表示该 id 越界/无声明。
type SysVarLookup func(id uint16) (name string, dims []uint32, ok bool)

// InputBinding 是系统变量 id 绑定表: 名字 → id（全部来自工程 ycd）。
// 参考 :36-62。
type InputBinding struct {
	// keyIDs 按钮 → 带符号计数器变量 id（`_KEY_*`/`_MOUSE_*` 按钮族）。
	keyIDs map[string]uint16
	// countIDs 按钮 → 累计次数变量 id（`_KEYNUM_*`/`_MOUSENUM_*`）。
	countIDs map[string]uint16
	// inpID 数组版 `_INP` 的 id; hasInp 区分「未声明」与 id=0。
	inpID  uint16
	hasInp bool
	// keylastID / mouselastID 累计数值变量 `_KEYLAST` / `_MOUSELAST`。
	keylastID    uint16
	hasKeylast   bool
	mouselastID  uint16
	hasMouselast bool
	// anyID 任意键 `_KEY_ANY`。
	anyID  uint16
	hasAny bool
	// inpLen `_INP` 数组长度（工程声明;0 = 未声明）。
	inpLen int64
	// codeIDs `_CODE_<X>`（键盘/鼠标段）系统变量 id → 引擎按钮码。
	// 手柄段算术码（`_CODE_PAD_*`）不预绑定，按需计算（参考 :92-96、:210-211）。
	codeIDs map[uint16]int
	// keyCodeByID 系统变量 id → 引擎按钮码（`_KEY_*`/`_MOUSE_*` 计数器）。
	// 参考用定长 Vec<Option<u16>>（:59）; id 可达 65535，Go 侧用稀疏 map。
	keyCodeByID map[uint16]int
	// countCodeByID 系统变量 id → 引擎按钮码（`_KEYNUM_*`/`_MOUSENUM_*`）。
	countCodeByID map[uint16]int
}

// emptyInputBinding 是包级空绑定（nil receiver 安全查询用）。
var emptyInputBinding = newInputBinding()

// newInputBinding 建空绑定（所有 map 就绪，查询一律未命中）。
func newInputBinding() *InputBinding {
	return &InputBinding{
		keyIDs:        map[string]uint16{},
		countIDs:      map[string]uint16{},
		codeIDs:       map[uint16]int{},
		keyCodeByID:   map[uint16]int{},
		countCodeByID: map[uint16]int{},
	}
}

// InputBindingFromSysVars 从系统变量表构造绑定。参考 :73-119。
//
// ids 是要枚举的系统变量 id 序列（升序最佳，但本函数不要求有序 ——
// 解析结果与遍历顺序无关，除「同帧重复设定」类冲突外）。lookup 为 nil
// 或 ids 为空 → 空绑定（等价于「无 ycd」）。
//
// 参考的 `for (id, decl) in sysvars.decls.iter().enumerate()` 就是「id 连续
// 枚举」，这里的 `ids` 参数是同一件事的显式化（Go 侧表的 id 即 Decls 下标）。
func InputBindingFromSysVars(lookup SysVarLookup, ids []uint16) *InputBinding {
	b := newInputBinding()
	if lookup == nil {
		return b
	}
	for _, id := range ids {
		name, dims, ok := lookup(id)
		if !ok {
			continue
		}
		switch name {
		case "_INP":
			b.inpID = id
			b.hasInp = true
			if len(dims) > 0 {
				b.inpLen = int64(dims[0])
			}
		case "_KEYLAST":
			b.keylastID, b.hasKeylast = id, true
		case "_MOUSELAST":
			b.mouselastID, b.hasMouselast = id, true
		case "_KEY_ANY":
			b.anyID, b.hasAny = id, true
		default:
			if rest, cut := strings.CutPrefix(name, "_CODE_"); cut {
				// `_CODE_<X>`: 键盘/鼠标段查 ABI 表; PAD 段是纯算术,
				// 查不到 ⇒ 不占绑定（参考 :92-96）。
				if code, ok := buttonCodeOfBase(rest); ok {
					b.codeIDs[id] = code
				}
			} else if rest, cut := strings.CutPrefix(name, "_KEYNUM_"); cut {
				b.countIDs["KEY_"+rest] = id
				if code, ok := buttonCodeOfBase(rest); ok {
					b.countCodeByID[id] = code
				}
			} else if rest, cut := strings.CutPrefix(name, "_MOUSENUM_"); cut {
				button := "MOUSE_" + rest
				b.countIDs[button] = id
				if code, ok := ButtonCode(button); ok {
					b.countCodeByID[id] = int(code)
				}
			} else if rest, cut := strings.CutPrefix(name, "_KEY_"); cut {
				b.keyIDs["KEY_"+rest] = id
				if code, ok := buttonCodeOfBase(rest); ok {
					b.keyCodeByID[id] = code
				}
			} else if rest, cut := strings.CutPrefix(name, "_MOUSE_"); cut {
				// `_MOUSE_X/Y` 等坐标不是按钮; 只收按钮族（参考 :107-113）。
				if isMouseButton(rest) {
					button := "MOUSE_" + rest
					b.keyIDs[button] = id
					if code, ok := ButtonCode(button); ok {
						b.keyCodeByID[id] = int(code)
					}
				}
			}
		}
	}
	return b
}

// InputBindingFromTable 是 InputBindingFromSysVars 的便捷封装: 直接用包内
// 的 `*SysVarTable`（Decls 下标 = id）。主代理接线时用这个最省事。
func InputBindingFromTable(tbl *SysVarTable) *InputBinding {
	if tbl == nil {
		return newInputBinding()
	}
	ids := make([]uint16, 0, len(tbl.Decls))
	for i := range tbl.Decls {
		ids = append(ids, uint16(i))
	}
	return InputBindingFromSysVars(func(id uint16) (string, []uint32, bool) {
		d, ok := tbl.DeclOf(id)
		return d.Name, d.Dims, ok
	}, ids)
}

// isMouseButton 判定 `_MOUSE_<rest>` 的 rest 是否按钮族。
// 参考 :181-189: 去掉可选 `NUM_` 前缀后 = 首字母 L/R/M/U/D + 其余全数字
// （即基名与 1..3 号变体）。
func isMouseButton(rest string) bool {
	base := strings.TrimPrefix(rest, "NUM_")
	if base == "" {
		return false
	}
	switch base[0] {
	case 'L', 'R', 'M', 'U', 'D':
	default:
		return false
	}
	for i := 1; i < len(base); i++ {
		if base[i] < '0' || base[i] > '9' {
			return false
		}
	}
	return true
}

// buttonCodeOfBase 查 ABI 表的按钮基名（无 `KEY_`/`MOUSE_` 前缀）。
// 参考 :227-252 的 `button_code`: 先精确命中，未中则回退「去掉尾部数字」
// （`MOUSE_L1` → `MOUSE_L`）。这里传入的 base 来自 `_KEY_<X>`/`_KEYNUM_<X>`/
// `_CODE_<X>`，本身不含 `KEY_` 前缀，所以数字回退主要服务 `PAD_BUTTON1`
// 之类形态 —— 与参考对同形输入的处理一致。
func buttonCodeOfBase(base string) (int, bool) {
	if code, ok := ButtonCode(base); ok {
		return int(code), true
	}
	trimmed := strings.TrimRight(base, "0123456789")
	if len(trimmed) != len(base) {
		if code, ok := ButtonCode(trimmed); ok {
			return int(code), true
		}
	}
	return 0, false
}

// KeyID 返回按钮的计数器变量 id。参考 :121-123。
func (b *InputBinding) KeyID(button string) (uint16, bool) {
	id, ok := b.keyIDs[button]
	return id, ok
}

// ButtonOfID 反向查: 系统变量 id → 按钮名（用于写入输入系统变量）。
// 参考 :125-131。参考的 BTreeMap 迭代序 = 按钮名升序，命中第一个（同 id
// 多名时取字典序最小）; Go map 无序，故先排序键再扫，保证跨进程确定
// （对拍可复现，也避免同 id 多名字时结果抖动）。
func (b *InputBinding) ButtonOfID(id uint16) (string, bool) {
	names := make([]string, 0, len(b.keyIDs))
	for name := range b.keyIDs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if b.keyIDs[name] == id {
			return name, true
		}
	}
	return "", false
}

// CountID 返回按钮的累计次数变量 id。参考 :133-135。
func (b *InputBinding) CountID(button string) (uint16, bool) {
	id, ok := b.countIDs[button]
	return id, ok
}

// InpID / InpLen / KeylastID / MouselastID / AnyID 是特殊槽读取。
// 参考 :137-155。Go 用 (值, bool) 表达 Option，bool=false 即 None。
func (b *InputBinding) InpID() (uint16, bool)       { return b.inpID, b.hasInp }
func (b *InputBinding) InpLen() int64               { return b.inpLen }
func (b *InputBinding) KeylastID() (uint16, bool)   { return b.keylastID, b.hasKeylast }
func (b *InputBinding) MouselastID() (uint16, bool) { return b.mouselastID, b.hasMouselast }
func (b *InputBinding) AnyID() (uint16, bool)       { return b.anyID, b.hasAny }

// CodeOfID 是 `_CODE_<X>`（键盘/鼠标段）id → 引擎按钮码。参考 :157-160。
func (b *InputBinding) CodeOfID(id uint16) (int, bool) {
	c, ok := b.codeIDs[id]
	return c, ok
}

// KeyCodeOfID 是 `_KEY_*`/`_MOUSE_*` id → 引擎按钮码（启动期解析一次）。
// 参考 :162-165。
func (b *InputBinding) KeyCodeOfID(id uint16) (int, bool) {
	c, ok := b.keyCodeByID[id]
	return c, ok
}

// CountCodeOfID 是 `_KEYNUM_*`/`_MOUSENUM_*` id → 引擎按钮码。参考 :167-173。
func (b *InputBinding) CountCodeOfID(id uint16) (int, bool) {
	c, ok := b.countCodeByID[id]
	return c, ok
}

// Buttons 返回全部按钮名（**按名升序**，确定顺序），供宿主枚举。
// 参考 :175-178（BTreeMap.keys() 即升序）。返回拷贝，避免外部改内部表。
func (b *InputBinding) Buttons() []string {
	out := make([]string, 0, len(b.keyIDs))
	for name := range b.keyIDs {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// --- 与 input.go 的关系（接线说明，不在本文件改动） -----------------------
//
// 参考的 advance(:634) 签名是 `advance(&mut self, frame: u64, timeline: &InputTimeline)`，
// 逐帧按 `timeline.effective_shared(frame)`（:638）取当时输入，再合并
// `pressed` 与 `pulses` 成 downSet（:642-646）。Go 侧现有 `InputState.Advance()`
// （input.go:308）无参数，靠 `Press`/`ClearPressed` 每帧推入，并把 prev/current
// 两帧快照存在 InputState 上（input.go:90-91、:367-372）。
//
// 若要对齐参考语义（同一份时间线可重放、帧号驱动而非推入式），主代理可在
// **不改本文件**的前提下于 input.go 内:
//  1. 给 InputState 增加 `frame uint64` 与可选 `timeline *InputTimeline` 字段;
//  2. 把 Advance 改为优先读 `timeline.Effective(frame)` 的 Pressed/Pulses，
//     合并成 downSet 后复用现有 step 循环（保留 Press/ClearPressed 作为
//     「无 timeline 时的推入式」兼容路径，现有 vm.go:661 调用不受影响）;
//  3. InputState.prev/current 的类型可从既有 InputFrame 迁到 *TimelineFrame
//     （两者字段不同，迁移需一并处理 SetCursor/ApplyMouse 的写入点）。
// 这属于 input.go 的接口变更，任务约束要求不动它，故仅在此说明。
