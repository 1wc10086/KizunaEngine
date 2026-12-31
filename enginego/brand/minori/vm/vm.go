// Package vm 移植自 Tyranor Next · Minori 的 crates/vm：
// 脚本虚拟机、指令分派、等待状态与存档快照。
//
// 这里只保留纯逻辑：宿主通过 Host 接口接收消息、舞台与音频指令。文字折行在
// brand/minori/text，不在本包重复。
package vm

import (
	"log"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"kizuna/enginego/brand/minori/format"
)

// StepTag 是 Step 的判别标签。
type StepTag uint8

const (
	StepContinue StepTag = iota
	StepWait
	StepAwaitInput
	StepAwaitSelect
	StepWaitShake
	StepChain
	StepEnded
	StepJumped
)

// Step 是一次 Step() 的结果：Wait 带帧数，Chain 带下一个脚本名。
type Step struct {
	Tag    StepTag
	Frames uint32
	Next   string
}

// Is 报告标签是否匹配。
func (s Step) Is(t StepTag) bool { return s.Tag == t }

// RunStateTag 是 RunState 的判别标签。
type RunStateTag uint8

const (
	RunStateRunning RunStateTag = iota
	RunStateWaitFrames
	RunStateAwaitInput
	RunStateAwaitSelect
	RunStateAwaitAutoMessage
	RunStateWaitShake
	RunStateWaitScroll
	RunStateEnded
)

// RunState 是 VM 的等待状态。
type RunState struct {
	Tag       RunStateTag
	Frames    uint32
	Choices   []format.SelectChoice
	WaitVoice bool
}

// Is 报告标签是否匹配。
func (s RunState) Is(t RunStateTag) bool { return s.Tag == t }

// MessageView 是消息出现时保存的显示参数，供 backlog 重放。
type MessageView struct {
	FontColor  string
	FontSize   string
	RubySize   string
	PanelMode  string
	Bg         string
	BgX        string
	BgY        string
	PanelFade  string
	Bgm        string
	BgmVolume  string
	Se1        string
	Se2        string
	EffCount   string
	EffSpeed   string
	EffParam   string
	FrameParam string
	BgH        string
	BgS        string
	BgV        string
	StH        string
	StS        string
	StV        string
	TrParam    string
}

// messageViewFromRaw 从存档 backlog 的原始字段还原显示参数。
func messageViewFromRaw(e *format.BacklogEntryRaw) MessageView {
	g := func(k string) string {
		v, _ := e.Get(k)
		return v
	}
	return MessageView{
		FontColor:  g("CF1"),
		FontSize:   g("CF2"),
		RubySize:   g("CF3"),
		PanelMode:  g("CP1"),
		Bg:         g("CT2"),
		BgX:        g("CT3"),
		BgY:        g("CT4"),
		PanelFade:  g("CT5"),
		Bgm:        g("CB1"),
		BgmVolume:  g("CB1v"),
		Se1:        g("CE1"),
		Se2:        g("CE2"),
		EffCount:   g("Ce3"),
		EffSpeed:   g("Ce4"),
		EffParam:   g("Ce5"),
		FrameParam: g("FrP"),
		BgH:        g("bgH"),
		BgS:        g("bgS"),
		BgV:        g("bgV"),
		StH:        g("stH"),
		StS:        g("stS"),
		StV:        g("stV"),
		TrParam:    g("Ct3"),
	}
}

// captureMessageView 抓取当前系统变量的显示参数；缺省值来自 system defaults。
func captureMessageView(system map[string]string) MessageView {
	defaults := systemDefaults()
	g := func(k string) string {
		if v, ok := system[k]; ok {
			return v
		}
		if v, ok := defaults[k]; ok {
			return v
		}
		return ""
	}
	panelMode := "0"
	if v, ok := system["panel_Mode"]; ok {
		panelMode = v
	}
	return MessageView{
		FontColor:  g("font_Color"),
		FontSize:   g("font_FontSize"),
		RubySize:   g("font_RubySize"),
		PanelMode:  panelMode,
		Bg:         g("stage_BGFilename"),
		BgX:        g("stage_BGX"),
		BgY:        g("stage_BGY"),
		PanelFade:  "10",
		Bgm:        g("bgm_Filename"),
		BgmVolume:  g("bgm_Volume"),
		Se1:        g("se1_Filename"),
		Se2:        g("se2_Filename"),
		EffCount:   g("eff_Count"),
		EffSpeed:   g("eff_Speed"),
		EffParam:   g("eff_Param"),
		FrameParam: g("frameParam"),
		BgH:        g("bgH"),
		BgS:        g("bgS"),
		BgV:        g("bgV"),
		StH:        g("stH"),
		StS:        g("stS"),
		StV:        g("stV"),
		TrParam:    g("tr_Param"),
	}
}

// BacklogEntry 是一条已显示消息的历史记录。
type BacklogEntry struct {
	Script  string
	Line    uint32
	No      uint32
	Voice   string
	Speaker string
	Body    string
	View    MessageView
}

// ToRaw 按原版字段顺序写成存档记录。
func (b BacklogEntry) ToRaw() format.BacklogEntryRaw {
	f := func(k, v string) format.KeyValue { return format.KeyValue{Key: k, Value: v} }
	v := b.View
	return format.BacklogEntryRaw{Fields: []format.KeyValue{
		f("LC", "0"), f("L0", strconv.FormatUint(uint64(b.No), 10)), f("L1", b.Voice),
		f("L2", b.Speaker), f("L3", b.Body), f("CS1", b.Script),
		f("CS2", strconv.FormatUint(uint64(b.Line), 10)), f("CS3", strconv.FormatUint(uint64(b.No), 10)),
		f("CF1", v.FontColor), f("CF2", v.FontSize), f("CF3", v.RubySize),
		f("CP1", v.PanelMode), f("CP2", ""), f("CT1", ""),
		f("CT2", v.Bg), f("CT3", v.BgX), f("CT4", v.BgY), f("CT5", v.PanelFade),
		f("CT6", "0"), f("CT7", "0"), f("Frm", ""), f("FrP", v.FrameParam),
		f("CO0", ""), f("CO1", ""), f("CO2", ""), f("Cs0", ""),
		f("Cs1", ""), f("Cs2", ""), f("bgH", v.BgH), f("bgS", v.BgS),
		f("bgV", v.BgV), f("stH", v.StH), f("stS", v.StS), f("stV", v.StV),
		f("CB1", v.Bgm), f("CB1v", v.BgmVolume), f("CE1", v.Se1),
		f("CE2", v.Se2), f("Ce1", ""), f("Ce2", ""), f("Ce3", v.EffCount),
		f("Ce4", v.EffSpeed), f("Ce5", v.EffParam), f("Ct1", "0"), f("Ct2", ""),
		f("Ct3", v.TrParam),
	}}
}

// SaveState 是宿主侧完整的 VM 快照（与 format.SaveData 的变量表分开）。
type SaveState struct {
	Script    string
	Line      uint32
	MessageNo *uint32
	State     RunState
	Globals   map[string]string
	Locals    map[string]string
	Pragmas   map[string]struct{}
	System    map[string]string
	Backlog   []BacklogEntry
}

// SortedPragmas 返回按字典序排列的 pragma 名；BTreeSet 的顺序在 Go 里要显式排序。
func (s SaveState) SortedPragmas() []string {
	names := make([]string, 0, len(s.Pragmas))
	for name := range s.Pragmas {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// movieInterrupted 是影片指令写入的脚本变量：开播时为 0，被玩家跳过时为 1。
const movieInterrupted = "movieInterrupted"

// Vm 是 Minori 脚本虚拟机。H 是宿主实现，便于测试时取回具体类型。
type Vm[H Host] struct {
	host          H
	scriptName    string
	ir            format.ScriptIR
	labels        map[string]uint32
	pc            uint32
	globals       map[string]string
	locals        map[string]string
	pragmas       map[string]struct{}
	system        map[string]string
	backlog       []BacklogEntry
	state         RunState
	lastMessageNo *uint32
	autoDelay     *uint32
	autoTicks     uint32
}

// NewVm 建一个从脚本第 1 行开始的虚拟机。
func NewVm[H Host](host H, scriptName string, ir format.ScriptIR) *Vm[H] {
	return &Vm[H]{
		host:       host,
		scriptName: scriptName,
		ir:         ir,
		labels:     labelMap(&ir),
		pc:         1,
		globals:    map[string]string{},
		locals:     map[string]string{},
		pragmas:    map[string]struct{}{},
		system:     systemDefaults(),
		state:      RunState{Tag: RunStateRunning},
	}
}

// Host 返回宿主（只读）。
func (vm *Vm[H]) Host() H { return vm.host }

// HostMut 返回宿主指针，供宿主回写自身状态。
func (vm *Vm[H]) HostMut() *H { return &vm.host }

// ScriptName 返回当前脚本名。
func (vm *Vm[H]) ScriptName() string { return vm.scriptName }

// PC 返回当前行号（1 起）。
func (vm *Vm[H]) PC() uint32 { return vm.pc }

// CurrentMessageNo 返回最近一条消息的编号。
func (vm *Vm[H]) CurrentMessageNo() *uint32 { return cloneU32(vm.lastMessageNo) }

// State 返回当前等待状态。
func (vm *Vm[H]) State() RunState { return cloneRunState(vm.state) }

// Globals 返回全局变量表（只读约定）。
func (vm *Vm[H]) Globals() map[string]string { return vm.globals }

// SeedGlobals 把外部变量写进全局表，已存在的键被覆盖。
func (vm *Vm[H]) SeedGlobals(vars map[string]string) {
	for k, v := range vars {
		vm.globals[k] = v
	}
}

// Locals 返回局部变量表（只读约定）。
func (vm *Vm[H]) Locals() map[string]string { return vm.locals }

// SetLocal 供宿主回写局部变量（如取景框计时显示的 finderCounter）。
func (vm *Vm[H]) SetLocal(name, value string) { vm.locals[name] = value }

// SetSystem 供宿主回写存档变量（如取景框计时 frameParam）。
func (vm *Vm[H]) SetSystem(name, value string) { vm.system[name] = value }

// MarkMovieInterrupted 在玩家跳过影片时调用：脚本里的 movieInterrupted 变为 1。
func (vm *Vm[H]) MarkMovieInterrupted() { vm.locals[movieInterrupted] = "1" }

// PragmaEnabled 报告某个 pragma 是否已生效。
func (vm *Vm[H]) PragmaEnabled(name string) bool {
	_, ok := vm.pragmas[name]
	return ok
}

// Backlog 返回历史记录。
func (vm *Vm[H]) Backlog() []BacklogEntry { return vm.backlog }

// SystemSnapshot 返回存档变量表，并写入脚本身份键。
func (vm *Vm[H]) SystemSnapshot() map[string]string {
	m := cloneMap(vm.system)
	m["script_Filename"] = vm.scriptName
	m["script_Pointer"] = strconv.FormatUint(uint64(vm.pc), 10)
	if vm.lastMessageNo != nil {
		m["script_ID"] = strconv.FormatUint(uint64(*vm.lastMessageNo), 10)
	}
	return m
}

// RestoreSave 从 format.SaveData 恢复行号、消息号与 backlog。
func (vm *Vm[H]) RestoreSave(data *format.SaveData) {
	if data == nil {
		data = &format.SaveData{}
	}
	line := vm.pc
	for _, kv := range data.Variables {
		switch kv.Key {
		case "script_Pointer":
			line = parseU32Or(kv.Value, 1)
		case "script_ID":
			if no, ok := parseU32(kv.Value); ok {
				vm.lastMessageNo = &no
			} else {
				vm.lastMessageNo = nil
			}
		case "script_Filename":
			// 脚本名由宿主在加载时决定，不从存档覆盖。
		default:
			vm.system[kv.Key] = kv.Value
		}
	}
	vm.pc = clampPC(line, len(vm.ir.Nodes))
	backlog := make([]BacklogEntry, 0, len(data.Backlog))
	for i := range data.Backlog {
		e := &data.Backlog[i]
		script, ok := e.Get("CS1")
		if !ok {
			// 原程序用 ? 直接跳过没有脚本名的记录。
			continue
		}
		lineText, _ := e.Get("CS2")
		noText, _ := e.Get("L0")
		voice, _ := e.Get("L1")
		speaker, _ := e.Get("L2")
		body, _ := e.Get("L3")
		backlog = append(backlog, BacklogEntry{
			Script:  script,
			Line:    parseU32Or(lineText, 0),
			No:      parseU32Or(noText, 0),
			Voice:   voice,
			Speaker: speaker,
			Body:    body,
			View:    messageViewFromRaw(e),
		})
	}
	vm.backlog = backlog
	vm.state = RunState{Tag: RunStateRunning}
}

// SaveData 生成 format.SaveData；变量按 key 排序，保证输出稳定。
func (vm *Vm[H]) SaveData() format.SaveData {
	snap := vm.SystemSnapshot()
	keys := make([]string, 0, len(snap))
	for k := range snap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	variables := make([]format.KeyValue, 0, len(keys))
	for _, k := range keys {
		variables = append(variables, format.KeyValue{Key: k, Value: snap[k]})
	}
	backlog := make([]format.BacklogEntryRaw, 0, len(vm.backlog))
	for i := range vm.backlog {
		backlog = append(backlog, vm.backlog[i].ToRaw())
	}
	return format.SaveData{Variables: variables, Backlog: backlog}
}

// Save 生成完整快照。
func (vm *Vm[H]) Save() SaveState {
	return SaveState{
		Script:    vm.scriptName,
		Line:      vm.pc,
		MessageNo: cloneU32(vm.lastMessageNo),
		State:     cloneRunState(vm.state),
		Globals:   cloneMap(vm.globals),
		Locals:    cloneMap(vm.locals),
		Pragmas:   cloneSet(vm.pragmas),
		System:    cloneMap(vm.system),
		Backlog:   cloneBacklog(vm.backlog),
	}
}

// Restore 用另一份脚本与快照替换当前状态。
func (vm *Vm[H]) Restore(ir format.ScriptIR, scriptName string, s SaveState) {
	vm.ir = ir
	vm.labels = labelMap(&vm.ir)
	vm.scriptName = scriptName
	vm.pc = clampPC(s.Line, len(vm.ir.Nodes))
	// Rust 按值移动 SaveState；Go 里要克隆，避免调用方之后改动同一份数据，
	// 同时把 nil map 归一成空表，防止后续写入 panic。
	vm.globals = cloneMap(s.Globals)
	vm.locals = cloneMap(s.Locals)
	vm.pragmas = cloneSet(s.Pragmas)
	vm.system = cloneMap(s.System)
	vm.backlog = cloneBacklog(s.Backlog)
	vm.state = cloneRunState(s.State)
	vm.lastMessageNo = cloneU32(s.MessageNo)
}

// Step 执行到下一个停点。
func (vm *Vm[H]) Step() Step {
	switch vm.state.Tag {
	case RunStateRunning:
	case RunStateWaitFrames:
		return Step{Tag: StepWait, Frames: vm.state.Frames}
	case RunStateAwaitInput:
		return Step{Tag: StepAwaitInput}
	case RunStateAwaitSelect:
		return Step{Tag: StepAwaitSelect}
	case RunStateAwaitAutoMessage:
		return Step{Tag: StepAwaitInput}
	case RunStateWaitShake:
		return Step{Tag: StepWaitShake}
	case RunStateWaitScroll:
		return Step{Tag: StepAwaitInput}
	case RunStateEnded:
		return Step{Tag: StepEnded}
	}
	if vm.pc < 1 || int(vm.pc) > len(vm.ir.Nodes) {
		vm.state = RunState{Tag: RunStateEnded}
		return Step{Tag: StepEnded}
	}
	node := &vm.ir.Nodes[vm.pc-1]
	kind := node.Kind
	// 另一演出脚本版本的指令跳过不执行（ef first 0x4e3570）。
	if node.HasEdition() && node.Edition != vm.host.ScriptEdition() {
		kind = format.NodeKind{Tag: format.NodeKindNoOp, NoOp: &format.NoOp{Kind: format.NoOpKind{Tag: format.NoOpBlank}}}
	}
	step := vm.dispatch(kind)
	switch step.Tag {
	case StepContinue:
		vm.pc++
	case StepJumped:
		// 跳转已改好 pc，不能再自增。
	default:
		return step
	}
	if int(vm.pc) > len(vm.ir.Nodes) {
		vm.state = RunState{Tag: RunStateEnded}
		return Step{Tag: StepEnded}
	}
	if step.Tag == StepJumped {
		return Step{Tag: StepContinue}
	}
	return step
}

// Pump 结算等待帧数；等待结束时前进一行。
func (vm *Vm[H]) Pump(frames uint32) RunState {
	if vm.state.Tag == RunStateWaitFrames {
		n := saturatingSub(vm.state.Frames, frames)
		if n == 0 {
			vm.advancePC()
		} else {
			vm.state = RunState{Tag: RunStateWaitFrames, Frames: n}
		}
	}
	return vm.State()
}

// AdvanceInput 结束消息等待（含自动消息），前进一行。
func (vm *Vm[H]) AdvanceInput() {
	if vm.state.Tag == RunStateAwaitInput || vm.state.Tag == RunStateAwaitAutoMessage {
		vm.autoTicks = 0
		vm.advancePC()
	}
}

// AdvanceScroll 结束滚动等待。
func (vm *Vm[H]) AdvanceScroll() {
	if vm.state.Tag == RunStateWaitScroll {
		vm.advancePC()
	}
}

// AdvanceShake 结束震屏等待。
func (vm *Vm[H]) AdvanceShake() {
	if vm.state.Tag == RunStateWaitShake {
		vm.advancePC()
	}
}

// ChooseSelect 选择第 index 个选项；越界返回 false。
func (vm *Vm[H]) ChooseSelect(index int) bool {
	if vm.state.Tag != RunStateAwaitSelect || index < 0 || index >= len(vm.state.Choices) {
		return false
	}
	target := vm.state.Choices[index].Target
	if vm.jumpToLabel(target) {
		vm.state = RunState{Tag: RunStateRunning}
		return true
	}
	// 目标标签缺失时原程序继续执行下一行。
	vm.advancePC()
	return false
}

// SetAuto 设置自动播放的 tick 间隔；nil 关闭。
func (vm *Vm[H]) SetAuto(delayTicks *uint32) {
	// Playback-frame callers repeat the current mode on each refresh. Preserve
	// elapsed time unless the requested delay actually changes.
	if delayTicks == nil && vm.autoDelay == nil || delayTicks != nil && vm.autoDelay != nil && *delayTicks == *vm.autoDelay {
		return
	}
	if delayTicks == nil {
		vm.autoDelay = nil
	} else {
		v := *delayTicks
		vm.autoDelay = &v
	}
	vm.autoTicks = 0
}

// Tick 推进一个逻辑 tick，结算等待帧、自动播放与自动消息。
func (vm *Vm[H]) Tick() RunState {
	if vm.state.Tag == RunStateWaitFrames {
		vm.Pump(1)
	}
	if vm.state.Tag == RunStateAwaitInput && vm.autoDelay != nil && vm.host.MessageComplete() && !vm.host.VoicePlaying() {
		if vm.autoTicks < ^uint32(0) {
			vm.autoTicks++
		}
		if vm.autoTicks >= *vm.autoDelay {
			vm.AdvanceInput()
		}
	}
	if vm.state.Tag == RunStateAwaitAutoMessage {
		waitVoice := vm.state.WaitVoice
		if vm.host.MessageComplete() && (!waitVoice || !vm.host.VoicePlaying()) {
			vm.AdvanceInput()
		}
	}
	return vm.State()
}

// dispatch 按节点类别调用对应的指令处理器。
func (vm *Vm[H]) dispatch(k format.NodeKind) Step {
	switch k.Tag {
	case format.NodeKindNoOp, format.NodeKindLabel:
		return Step{Tag: StepContinue}
	case format.NodeKindMessage:
		return execText(vm)
	case format.NodeKindStage, format.NodeKindChar, format.NodeKindTransition,
		format.NodeKindVscroll, format.NodeKindHscroll, format.NodeKindScroll,
		format.NodeKindScrollXf, format.NodeKindEndScroll, format.NodeKindShakeScreen,
		format.NodeKindEffect, format.NodeKindEffect2, format.NodeKindScreen,
		format.NodeKindOverlay, format.NodeKindHsvFilter, format.NodeKindFrame,
		format.NodeKindCutin, format.NodeKindRotateFg:
		return execScene(vm)
	case format.NodeKindPlayBgm, format.NodeKindPlaySe, format.NodeKindPlayVoice, format.NodeKindMovie:
		return execAV(vm)
	case format.NodeKindSetGlobal, format.NodeKindSet, format.NodeKindPragma,
		format.NodeKindPanel, format.NodeKindWait, format.NodeKindRaw:
		return execSystem(vm)
	case format.NodeKindGoto, format.NodeKindIf, format.NodeKindSelect,
		format.NodeKindChain, format.NodeKindEnd:
		return execFlow(vm)
	}
	return Step{Tag: StepContinue}
}

// currentNodeKind 返回当前节点；越界脚本按结束处理，不 panic。
func (vm *Vm[H]) currentNodeKind() (format.NodeKind, bool) {
	if vm.pc < 1 || int(vm.pc) > len(vm.ir.Nodes) {
		return format.NodeKind{}, false
	}
	return vm.ir.Nodes[vm.pc-1].Kind, true
}

// jumpToLabel 跳到标签行；找不到时保留原 pc。
func (vm *Vm[H]) jumpToLabel(name string) bool {
	if line, ok := vm.labels[name]; ok {
		vm.pc = line
		return true
	}
	log.Printf("minori vm: label miss: %s（%s:%d）", name, vm.scriptName, vm.pc)
	return false
}

// resolveOperand 先查局部变量，再查全局变量，都不是就当作字面量。
func (vm *Vm[H]) resolveOperand(t string) string {
	if v, ok := vm.locals[t]; ok {
		return v
	}
	if v, ok := vm.globals[t]; ok {
		return v
	}
	return t
}

// evalIf 求值条件跳转。
func (vm *Vm[H]) evalIf(i *format.If) bool {
	l := vm.resolveOperand(i.Var)
	rRaw := i.Value.String()
	r := vm.resolveOperand(rRaw)
	li, ri := AtoiDef0(l), AtoiDef0(r)
	switch i.Op {
	case format.CmpEq:
		return li == ri || l == r
	case format.CmpNe:
		return li != ri
	case format.CmpLe:
		return li <= ri
	case format.CmpGe:
		return li >= ri
	case format.CmpLt:
		return li < ri
	case format.CmpGt:
		return li > ri
	}
	return false
}

// setVar 执行 set/setGlobal。
func (vm *Vm[H]) setVar(global bool, name string, value format.AssignValue) {
	var out string
	switch value.Tag {
	case format.AssignSimple:
		out = value.Simple.String()
	case format.AssignBinary:
		l := AtoiDef0(vm.resolveOperand(value.Lhs.String()))
		r := AtoiDef0(vm.resolveOperand(value.Rhs.String()))
		var n int64
		switch value.Op {
		case format.BinOpOr:
			n = l | r
		case format.BinOpAnd:
			n = l & r
		case format.BinOpAdd:
			n = l + r
		case format.BinOpSub:
			n = l - r
		case format.BinOpMul:
			n = l * r
		case format.BinOpDiv, format.BinOpMod:
			if r == 0 {
				log.Printf("minori vm: set 表达式除零: %s（%s:%d）", name, vm.scriptName, vm.pc)
				n = 0
			} else if value.Op == format.BinOpDiv {
				n = l / r
			} else {
				n = l % r
			}
		}
		out = strconv.FormatInt(n, 10)
	default:
		out = value.String()
	}
	if global {
		vm.globals[name] = out
	} else {
		vm.host.LocalVarSet(name, out)
		vm.locals[name] = out
	}
}

// advancePC 前进一行，并在越过脚本末尾时结束。
func (vm *Vm[H]) advancePC() {
	vm.pc++
	if int(vm.pc) > len(vm.ir.Nodes) {
		vm.state = RunState{Tag: RunStateEnded}
	} else {
		vm.state = RunState{Tag: RunStateRunning}
	}
}

// AtoiDef0 复刻原程序 atoi_def0：取开头由数字、'-'、'+' 组成的一段，
// 整段能解析成 i64 才算数，否则 0。例如 "12abc" 是 12，"12-3" 是 0。
func AtoiDef0(s string) int64 {
	s = strings.TrimLeftFunc(s, unicode.IsSpace)
	end := 0
	for end < len(s) {
		c := s[end]
		if (c >= '0' && c <= '9') || c == '-' || c == '+' {
			end++
			continue
		}
		break
	}
	v, err := strconv.ParseInt(s[:end], 10, 64)
	if err != nil {
		return 0
	}
	return v
}

// systemDefaults 是原程序的系统变量初值。
func systemDefaults() map[string]string {
	kv := []struct{ k, v string }{
		{"angBG", "0000000000000000"},
		{"angFG", "0000000000000000"},
		{"bgH", "0"},
		{"bgS", "0"},
		{"bgV", "0"},
		{"bgm_Volume", "100"},
		{"eff_Count", "-1"},
		{"eff_Param", "-1"},
		{"eff_Speed", "-1"},
		{"font_Color", "16777215"},
		{"font_FontSize", "22"},
		{"font_RubySize", "10"},
		{"frameParam", "-1"},
		{"rotBG_dest.x", "0"},
		{"rotBG_dest.y", "0"},
		{"rotBG_source.x", "0"},
		{"rotBG_source.y", "0"},
		{"rotFG_dest.x", "0"},
		{"rotFG_dest.y", "0"},
		{"rotFG_source.x", "0"},
		{"rotFG_source.y", "0"},
		{"stH", "0"},
		{"stS", "0"},
		{"stV", "0"},
	}
	m := make(map[string]string, len(kv))
	for _, e := range kv {
		m[e.k] = e.v
	}
	return m
}

// labelMap 把标签名映射到行号（1 起，与 pc 同一坐标）。
func labelMap(ir *format.ScriptIR) map[string]uint32 {
	m := map[string]uint32{}
	for i := range ir.Nodes {
		n := &ir.Nodes[i]
		if n.Kind.Tag == format.NodeKindLabel && n.Kind.Label != nil {
			m[n.Kind.Label.Name] = n.Line
		}
	}
	return m
}

// clampPC 复刻 Rust 的 clamp(1, len)，但空脚本时不 panic。
func clampPC(line uint32, n int) uint32 {
	if n <= 0 {
		return 1
	}
	if line < 1 {
		return 1
	}
	if line > uint32(n) {
		return uint32(n)
	}
	return line
}

func saturatingSub(a, b uint32) uint32 {
	if b >= a {
		return 0
	}
	return a - b
}

func parseU32(s string) (uint32, bool) {
	// Rust 的 u32::from_str 接受前导 '+'，strconv.ParseUint 不接受。
	if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	v, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(v), true
}

func parseU32Or(s string, def uint32) uint32 {
	if v, ok := parseU32(s); ok {
		return v
	}
	return def
}

func cloneU32(v *uint32) *uint32 {
	if v == nil {
		return nil
	}
	n := *v
	return &n
}

func cloneRunState(s RunState) RunState {
	if s.Choices != nil {
		s.Choices = append([]format.SelectChoice(nil), s.Choices...)
	}
	return s
}

func cloneMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneSet(m map[string]struct{}) map[string]struct{} {
	out := make(map[string]struct{}, len(m))
	for k := range m {
		out[k] = struct{}{}
	}
	return out
}

func cloneBacklog(b []BacklogEntry) []BacklogEntry {
	return append([]BacklogEntry(nil), b...)
}

// clearMap 原地清空，保留 map 身份（对应 Rust 的 clear）。
func clearMap[V any](m map[string]V) {
	for k := range m {
		delete(m, k)
	}
}
