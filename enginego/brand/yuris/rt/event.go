package rt

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
)

// 事件流（golden 对拍的可比对物）。
//
// 事件是**确定性数据**：不含墙钟、不含指针、不含 map 迭代序。
// 字段只记**可观测值**：命令名（来自游戏 ysc 表）、参数求值结果、跳转目标、
// 变量的新值。不记内部猜测。

// EventKind 是事件种类。
type EventKind int

const (
	EventFrameStart EventKind = iota
	EventFrameEnd
	EventCommand
	EventJump
	EventTaskSpawn
	EventTaskFinish
	EventWait
	EventText
	EventReturnCode
	EventFps
	EventDomainCall
	EventEnd
	EventDiag
	// EventSystemCall 是引擎设置/系统文本调用（参考 `VmEvent::SystemCall`）。
	//
	// 与 DomainCall 的区别：它不是"把语义交给宿主"，而是引擎自身已经执行完
	// 的系统动作事实（TEXT 的文本缓冲已被 5xx 处理体改写等）。宿主只读事实，
	// 不承担语义。**追加在末尾**：已有事件的数值不变，旧事件流不受影响。
	EventSystemCall
)

// JumpKind 是控制流跳转种类。
type JumpKind int

const (
	JumpGo JumpKind = iota
	JumpGosub
	JumpReturn
	JumpIfFalse
	JumpElse
	JumpLoopBack
	JumpLoopBreak
	JumpLoopContinue
	JumpIfBreak
	JumpIfContinue
	JumpTaskStart
)

// Domain 是域分类（命令语义不属于运行核时的事件归属）。
type Domain int

const (
	DomainGraphics Domain = iota
	DomainSound
	DomainInput
	DomainFile
	DomainSave
	DomainMenu
	DomainWindow
	DomainMovie
	DomainFlash
	DomainEmote
	DomainSystem
	DomainOther
)

// ArgValue 是一条命令的参数求值结果。
type ArgValue struct {
	Slot   int
	Value  Value
	Ref    *VarRef
	Offset *Value // 复合赋值算子的偏移（1 = +=，2 = -=，已取负）
}

// VmEvent 是事件流中的一条记录。
type VmEvent struct {
	Kind     EventKind
	Frame    uint64
	TaskID   string
	ScriptID uint32
	PC       uint32
	ToPC     uint32
	ToScript uint32
	Jump     JumpKind
	// Command
	Name string
	Args []ArgValue
	// Task
	Enabled bool
	Main    bool
	// Wait
	Frames *uint32
	TimeMS *uint32
	// Text / ReturnCode
	LayerID []byte
	Bytes   []byte
	Line    uint32
	// Fps
	FPS  uint32
	Skip bool
	// DomainCall
	Domain Domain
	// End
	Restart bool
	// Diag
	Diag diag.Diag
}

// HandlerKind 是处理器类别（启动期按工程 ysc 名字解析成 opcode 下标表；
// 每条命令一次数组取下标，替代逐名字符串比较）。
type HandlerKind int

const (
	// HandlerGosub 等控制流。
	HandlerGosub HandlerKind = iota
	HandlerReturn
	HandlerGo
	HandlerIf
	HandlerElse
	HandlerIfblend
	HandlerIfend
	HandlerIfbreak
	HandlerIfcontinue
	HandlerLoop
	HandlerLoopend
	HandlerLoopbreak
	HandlerLoopcontinue
	HandlerWait
	HandlerFps
	HandlerEnd
	HandlerLet
	HandlerDeclare
	HandlerVarinfo
	HandlerVaract
	HandlerMath
	HandlerTask
	HandlerTaskend
	HandlerTaskinfo
	HandlerSysteminfo
	HandlerFileinfo
	HandlerMath3d
	HandlerCginfo
	HandlerFontinfo
	HandlerWindowinfo
	HandlerMovie
	HandlerMovieend
	HandlerMovieinfo
	HandlerYmvinfo
	HandlerYmv
	// HandlerFileact 就地删除/复制（存档宿主在命令时刻执行）。
	HandlerFileact
	HandlerText
	HandlerTextOut
	HandlerWord
	HandlerReturnCode
	HandlerLabelinfo
	HandlerTextinfo
	HandlerDialog
	HandlerClipact
	HandlerClipinfo
	HandlerErrorTable
	HandlerReginfo
	HandlerCommercialProduct
	// HandlerNoopEval 是官方处理体只做参数求值、不产生副作用（PLUG/ERRORINFO）。
	HandlerNoopEval
	// HandlerCsv / HandlerCsvinfo 是 CSV 族（按命令表结构区分两代）。
	HandlerCsv
	HandlerCsvinfo
	// HandlerDomain 是手册有页的域命令 → DomainCall 事件。
	HandlerDomain
	// HandlerNoop 是官方分发表里映射到 xor eax,eax; ret 的真正 no-op。
	HandlerNoop
	// HandlerScriptError 是官方默认槽（报脚本执行错误 + 让出）。
	HandlerScriptError
	// HandlerUnknown 无处理器（手册无页且非域，且不在官方默认槽清单内）。
	HandlerUnknown
)

// 0.495 分发表中**未被覆盖**的槽（落到默认处理体 0x459e90：报脚本执行错误）。
var defaultSlotCommands0495 = []string{
	"F_FLT", "F_INT", "F_STR", "F_VAR",
	"G_FLT", "G_FLT2", "G_FLT3", "G_FLT4",
	"G_INT", "G_INT2", "G_INT3", "G_INT4",
	"G_STR", "G_STR2", "G_STR3", "G_STR4", "G_VAR",
	"MACRO", "S_VAR", "_IFDEF", "_IFNDEF", "_IFEND", ");",
	"SYSTEMMODE", "COMPILEMODE", "RELEASEMODE", "PROJECTFOLDER",
}

// 0.495 分发表中映射到 0x4634d8（xor eax,eax; ret）的真正 no-op。
var noopCommands0495 = []string{
	"DEBUGLIST", "LABEL", "PREP", "RETURNBREAK", "S_INT", "S_FLT", "S_STR",
	"SAVEINFO", "VAR",
}

// v555 分发表中**未被覆盖**的槽（默认体 0x45c63c 型）：官方报
// 「スクリプト実行エラー」并返回 -1。名单来自
// docs/formats/v555-command-handlers-all.tsv（6 个 555 构建全量反编译，
// 121 槽在此集合上一致）。与 0.495 清单的差别只有 ");"：555 表没有该槽。
var defaultSlotCommands0555 = []string{
	"F_FLT", "F_INT", "F_STR", "F_VAR",
	"G_FLT", "G_FLT2", "G_FLT3", "G_FLT4",
	"G_INT", "G_INT2", "G_INT3", "G_INT4",
	"G_STR", "G_STR2", "G_STR3", "G_STR4", "G_VAR",
	"MACRO", "S_VAR", "_IFDEF", "_IFNDEF", "_IFEND",
	"SYSTEMMODE", "COMPILEMODE", "RELEASEMODE", "PROJECTFOLDER",
}

// v555 分发表中映射到共享空操作体（0x423168 型，xor eax,eax; ret）的命令。
//
// 与 0.495 的差异：ALIAS 在 555 是空操作；LABEL/SAVEINFO/VAR 在 555 是
// 真实处理体（但仅 guard 后 return 0），因此不在这张表里，见
// guardNoopCommands0555。
var noopCommands0555 = []string{
	"ALIAS", "DEBUGLIST", "PREP", "RETURNBREAK", "S_INT", "S_FLT", "S_STR",
}

// v555 分发表里是**真实地址**、但语义等价于 no-op 的三条。
//
// 2026-11-21 反编译：LABEL 0x4437e8（12B，xor eax,eax; ret）；
// SAVEINFO 0x44dc44 / VAR 0x4532b8（29B，FUN_004254cd 守卫后 return 0，
// 正常路径无副作用）。它们与 0.495 一样没有脚本可见效果，只是入口地址
// 不同 ⇒ 统一按无操作执行，不报脚本执行错误。
var guardNoopCommands0555 = []string{"LABEL", "SAVEINFO", "VAR"}

// RequiredCommands 是运行核语义依赖的命令名（缺任一 ⇒ 拒绝启动）。
//
// 这不是"内置命令表"：它只列出**本 crate 实现了语义**的名字，名字本身仍
// 必须由工程 ysc.ybn 提供；表里没有 = 该工程版本不兼容，直接拒启。
var RequiredCommands = []string{
	"GOSUB", "RETURN", "GO", "IF", "ELSE", "IFBLEND", "IFEND", "LOOP", "LOOPEND",
	"WAIT", "LET", "INT", "FLT", "STR", "END",
}

// RequiredCommandsOK 报告必需命令是否都能在工程表里解析。
func RequiredCommandsOK(yscm *YscmTable) diag.Diag {
	for _, name := range RequiredCommands {
		if yscm.IndexOf(name) < 0 {
			return diag.WithDetail(diag.AtTable(diag.Fatal(diag.CodeTableIncomplete, diag.BoundaryTable), "ysc.ybn"),
				"ysc.ybn 缺少运行核必需命令 `%s`（工程命令表不完整）", name)
		}
	}
	return diag.Diag{}
}

// BuildHandlerTable 按工程 ysc 名字构建 opcode → 处理器类别表。
//
// 表 = 数据解析结果，不是内置命令表：命令名与序号始终来自工程 ysc.ybn。
// 官方槽位判定先于域分类（SYSTEMMODE 虽以 SYSTEM 开头，但分发表未覆盖它）。
//
// 版本隔离按**分发表族**，不按引擎展示版本：
//   - 5xx 商业族（500..=555）用 v555 清单（ALIAS 是空操作；LABEL/SAVEINFO/VAR
//     是 guard+return 0；默认槽不含 ");"）；
//   - 0.495 及更早用 0.495 清单；
//   - 556/600 没有样本，不得继承 555 清单，按 legacy 处理；
//   - 0.500 的 MOVIE2*/REGINFO 是 29B 空桩（NoopEval），覆盖在同族清单之上。
func BuildHandlerTable(yscm *YscmTable) []HandlerKind {
	commercial := isCommercial5xx(yscm.Version)
	exact500 := yscm.Version == 500
	defaultSlots, noopSlots := defaultSlotCommands0495, noopCommands0495
	if commercial {
		defaultSlots, noopSlots = defaultSlotCommands0555, noopCommands0555
	}
	out := make([]HandlerKind, len(yscm.Commands))
	for i := range yscm.Commands {
		name := yscm.Commands[i].Name
		kind := HandlerUnknown
		switch {
		case exact500 && (name == "MOVIE2" || name == "MOVIE2END" || name == "MOVIE2INFO" || name == "REGINFO"):
			// These 0.500 handlers evaluate parameters without playing media or
			// writing a LET result. Later 5xx binaries do not share this stub.
			kind = HandlerNoopEval
		case commercial && name == "PRODUCT":
			kind = HandlerCommercialProduct
		case contains(defaultSlots, name) && !(commercial && name == ");"):
			kind = HandlerScriptError
		case contains(noopSlots, name) || commercial && contains(guardNoopCommands0555, name):
			kind = HandlerNoop
		default:
			switch name {
			case "GOSUB":
				kind = HandlerGosub
			case "RETURN":
				kind = HandlerReturn
			case "GO":
				kind = HandlerGo
			case "IF":
				kind = HandlerIf
			case "ELSE":
				kind = HandlerElse
			case "IFBLEND":
				kind = HandlerIfblend
			case "IFEND":
				kind = HandlerIfend
			case "IFBREAK":
				kind = HandlerIfbreak
			case "IFCONTINUE":
				kind = HandlerIfcontinue
			case "LOOP":
				kind = HandlerLoop
			case "LOOPEND":
				kind = HandlerLoopend
			case "LOOPBREAK":
				kind = HandlerLoopbreak
			case "LOOPCONTINUE":
				kind = HandlerLoopcontinue
			case "WAIT":
				kind = HandlerWait
			case "FPS":
				kind = HandlerFps
			case "END":
				kind = HandlerEnd
			case "LET":
				kind = HandlerLet
			case "INT", "FLT", "STR":
				kind = HandlerDeclare
			case "VARINFO":
				kind = HandlerVarinfo
			case "VARACT":
				kind = HandlerVaract
			case "MATH":
				kind = HandlerMath
			case "TASK":
				kind = HandlerTask
			case "TASKEND":
				kind = HandlerTaskend
			case "TASKINFO":
				kind = HandlerTaskinfo
			case "SYSTEMINFO":
				kind = HandlerSysteminfo
			case "FILEINFO":
				kind = HandlerFileinfo
			case "MATH3D":
				kind = HandlerMath3d
			case "CGINFO":
				kind = HandlerCginfo
			case "FONTINFO":
				kind = HandlerFontinfo
			case "WINDOWINFO":
				kind = HandlerWindowinfo
			case "TEXT":
				kind = HandlerText
			case "_":
				kind = HandlerTextOut
			case "WORD":
				kind = HandlerWord
			case "RETURNCODE":
				kind = HandlerReturnCode
			case "TEXTINFO":
				kind = HandlerTextinfo
			case "LABELINFO":
				kind = HandlerLabelinfo
			case "DIALOG":
				kind = HandlerDialog
			case "TRAY":
				// TRAY 是托盘图标（手册 other/tray.html；REA 0x453a4c），参考
				// 分发表归 Domain::System（宿主窗口/托盘策略），不是菜单域。
				kind = HandlerDomain
			case "CLIPACT":
				kind = HandlerClipact
			case "CLIPINFO":
				kind = HandlerClipinfo
			case "PLUG", "ERRORINFO":
				kind = HandlerNoopEval
			case "CSV":
				// 按命令表结构区分两代引擎，不按版本号：参数表有 LINE ⇒ 真实解析器。
				hasLine := false
				if c := yscm.Command(i); c != nil {
					for _, p := range c.Params {
						if p.Name == "LINE" {
							hasLine = true
						}
					}
				}
				if commercial || hasLine || i != 7 {
					kind = HandlerCsv
				} else {
					kind = HandlerNoopEval
				}
			case "CSVINFO":
				kind = HandlerCsvinfo
			case "ERROR":
				kind = HandlerErrorTable
			case "REGINFO":
				kind = HandlerReginfo
			case "YMVINFO":
				kind = HandlerYmvinfo
			case "YMV":
				kind = HandlerYmv
			case "YMVEND":
				kind = HandlerDomain
			case "FILEACT":
				kind = HandlerFileact
			case "MOVIE":
				kind = HandlerMovie
			case "MOVIEEND":
				kind = HandlerMovieend
			case "MOVIEINFO":
				kind = HandlerMovieinfo
			default:
				if domain, ok := domainOf(name); ok && domain != DomainOther {
					kind = HandlerDomain
				}
			}
		}
		out[i] = kind
	}
	return out
}

func contains(list []string, name string) bool {
	for _, s := range list {
		if s == name {
			return true
		}
	}
	return false
}

// domainOf 把命令名归域（零硬编码：名字来自工程 ysc 表，这里只做分类）。
//
// 顺序照参考实现：前缀匹配先于精确名（`CG*`/`SOUND*` 等族），`FILE*` 族
// 覆盖 FILEINFO/FILEACT/FILENO…，其它走精确表。
func domainOf(name string) (Domain, bool) {
	switch {
	case hasPrefix(name, "CG"):
		return DomainGraphics, true
	case hasPrefix(name, "SOUND") || name == "CDDA" || name == "MIDI" ||
		name == "MIDIEND" || name == "MIDIINFO":
		return DomainSound, true
	case name == "SAVE" || name == "LOAD" || hasPrefix(name, "SAVEINFO") || name == "SAVEEND":
		return DomainSave, true
	case hasPrefix(name, "FILE"):
		return DomainFile, true
	case hasPrefix(name, "MENU"):
		return DomainMenu, true
	case hasPrefix(name, "WINDOW"):
		return DomainWindow, true
	case hasPrefix(name, "MOVIE"):
		return DomainMovie, true
	case hasPrefix(name, "FLASH"):
		return DomainFlash, true
	case hasPrefix(name, "EMOTE"):
		return DomainEmote, true
	case hasPrefix(name, "SYSTEM") || name == "INPUT" || name == "MOUSE":
		return DomainSystem, true
	case hasPrefix(name, "FONT"):
		return DomainGraphics, true
	}
	// 精确名补集（不属于前缀族的图形/输入命令）。
	switch name {
	case "CLEAR", "COPY", "CAPTION", "BUTTON", "COLOR", "CODEC", "CURSOR",
		"DATA", "DEFBUTTON", "DEFSTR":
		return DomainGraphics, true
	case "CLICK", "CLICKBUTTON", "CLICKBUTTON2", "CLICKBUTTON3", "CLICKBUTTON4",
		"CLICKPAGE", "CLICKRETURN", "AUTOCLICK", "AUTOPAGE", "AUTORETURN", "KEY", "WHEEL":
		return DomainInput, true
	case "DIALOG", "ERROR", "ERRORINFO", "DEBUGLIST":
		return DomainMenu, true
	// TRAY 是托盘图标（手册 other/tray.html；REA 0x453a4c）——参考分发表把它
	// 归 Domain::System（宿主窗口/托盘策略），不是菜单域。
	case "TRAY":
		return DomainSystem, true
	case "MATH", "MATH3D", "VARINFO", "TASKINFO", "SCRIPTPOS", "PRODUCT",
		"COMPILEMODE", "RELEASEMODE", "SYSTEMMODE", "PROJECTFOLDER":
		return DomainSystem, true
	}
	return DomainOther, false
}

func hasPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

// paramIndexBytes 从参数名取 PINTn/PFLTn/PSTRn 的 n（无数字 = 1）。
//
// 与 Rust `param_index_bytes` 同口径：只看**名字尾部连续数字**。
// 编译器把参数编号编进名字而不是槽位，所以这里是唯一可靠来源。
func paramIndexBytes(name string) int {
	end := len(name)
	for end > 0 && name[end-1] >= '0' && name[end-1] <= '9' {
		end--
	}
	if end == len(name) {
		return 1
	}
	n := 0
	for i := end; i < len(name); i++ {
		n = n*10 + int(name[i]-'0')
		if n > 1<<20 {
			return 1
		}
	}
	if n == 0 {
		return 1
	}
	return n
}

// BuildParamPlans 构建 (opcode, 参数槽) → (1 基编号, 目标类型)。
//
// “参数槽”是 12 字节窗口的 `kind`（Rust `w.rec.kind`），不是 PINTn 的 n。
// 计划表按 kind 下标存放：`plan[kind] = (n, type)`，其中 n 从参数名尾部
// 数字解析（PSTR1 → 1）。GOSUB/RETURN 用 n 去读写 _PINT(n)/_PFLT(n)/_PSTR(n)。
func BuildParamPlans(yscm *YscmTable) [][]ParamPlan {
	out := make([][]ParamPlan, len(yscm.Commands))
	for i := range yscm.Commands {
		decl := &yscm.Commands[i]
		plan := make([]ParamPlan, 0, len(decl.Params))
		for _, p := range decl.Params {
			ty := ParamOther
			switch {
			case strings.HasPrefix(p.Name, "PFLT"), strings.HasPrefix(p.Name, "RFLT"):
				ty = ParamOther // 浮点也在 coerceParamName 里按名字处理
			case strings.HasPrefix(p.Name, "PSTR"), strings.HasPrefix(p.Name, "RSTR"):
				ty = ParamString
			case strings.HasPrefix(p.Name, "PINT"), strings.HasPrefix(p.Name, "RINT"):
				ty = ParamNumeric
			}
			plan = append(plan, ParamPlan{Number: paramIndexBytes(p.Name), Type: ty})
		}
		out[i] = plan
	}
	return out
}

// --- 事件流的确定性 JSON 序列化（golden 用） ---
//
// 字段顺序固定、数值格式固定、字节串按 \u00XX 转义，保证同一事件流逐字节
// 可复现（A3），便于 golden diff 与跨平台比对。对应参考 yu-rt::json。

// EventKindName 返回事件种类名（进 JSON 的 kind 字段）。
func EventKindName(k EventKind) string {
	switch k {
	case EventFrameStart:
		return "frame_start"
	case EventFrameEnd:
		return "frame_end"
	case EventCommand:
		return "command"
	case EventJump:
		return "jump"
	case EventTaskSpawn:
		return "task_spawn"
	case EventTaskFinish:
		return "task_finish"
	case EventWait:
		return "wait"
	case EventText:
		return "text"
	case EventReturnCode:
		return "returncode"
	case EventFps:
		return "fps"
	case EventDomainCall:
		return "domain"
	case EventEnd:
		return "end"
	case EventDiag:
		return "diag"
	case EventSystemCall:
		return "system_call"
	}
	return "unknown"
}

// JumpKindName 返回跳转种类名。
func JumpKindName(k JumpKind) string {
	switch k {
	case JumpGo:
		return "go"
	case JumpGosub:
		return "gosub"
	case JumpReturn:
		return "return"
	case JumpIfFalse:
		return "if_false"
	case JumpElse:
		return "else"
	case JumpLoopBack:
		return "loop_back"
	case JumpLoopBreak:
		return "loop_break"
	case JumpLoopContinue:
		return "loop_continue"
	case JumpIfBreak:
		return "if_break"
	case JumpIfContinue:
		return "if_continue"
	case JumpTaskStart:
		return "task_start"
	}
	return "unknown"
}

// DomainName 返回域分类名。
func DomainName(d Domain) string {
	switch d {
	case DomainGraphics:
		return "graphics"
	case DomainSound:
		return "sound"
	case DomainInput:
		return "input"
	case DomainFile:
		return "file"
	case DomainSave:
		return "save"
	case DomainMenu:
		return "menu"
	case DomainWindow:
		return "window"
	case DomainMovie:
		return "movie"
	case DomainFlash:
		return "flash"
	case DomainEmote:
		return "emote"
	case DomainSystem:
		return "system"
	case DomainOther:
		return "other"
	}
	return "other"
}

// valueJSON 序列化一个参数值（与 gfx_json 的 engineValueJSON 同形态）。
func valueJSON(out *strings.Builder, v Value) {
	switch v.Kind {
	case ValueInt:
		out.WriteString(`{"t":"int","v":`)
		out.WriteString(strconv.FormatInt(v.Int, 10))
		out.WriteByte('}')
	case ValueFloat:
		out.WriteString(`{"t":"flt","v":`)
		out.WriteString(fmtF64(v.Float))
		out.WriteByte('}')
	default:
		out.WriteString(`{"t":"str","v":`)
		escBytes(out, v.Str)
		out.WriteByte('}')
	}
}

func argsJSON(out *strings.Builder, args []ArgValue) {
	out.WriteByte('[')
	for i := range args {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString(`{"slot":`)
		out.WriteString(strconv.Itoa(args[i].Slot))
		out.WriteString(`,"value":`)
		valueJSON(out, args[i].Value)
		out.WriteByte('}')
	}
	out.WriteByte(']')
}

// EventLine 把一条事件序列化成单行 JSON（字段顺序稳定）。
func EventLine(ev *VmEvent) string {
	var o strings.Builder
	o.WriteString(`{"frame":`)
	o.WriteString(strconv.FormatUint(ev.Frame, 10))
	o.WriteString(`,"sub":"vm","kind":`)
	escStr(&o, EventKindName(ev.Kind))
	switch ev.Kind {
	case EventFrameStart, EventFrameEnd:
	case EventCommand:
		o.WriteString(`,"script":`)
		o.WriteString(strconv.FormatUint(uint64(ev.ScriptID), 10))
		o.WriteString(`,"pc":`)
		o.WriteString(strconv.FormatUint(uint64(ev.PC), 10))
		o.WriteString(`,"name":`)
		escStr(&o, ev.Name)
		o.WriteString(`,"args":`)
		argsJSON(&o, ev.Args)
	case EventJump:
		o.WriteString(`,"script":`)
		o.WriteString(strconv.FormatUint(uint64(ev.ScriptID), 10))
		o.WriteString(`,"pc":`)
		o.WriteString(strconv.FormatUint(uint64(ev.PC), 10))
		o.WriteString(`,"to_script":`)
		o.WriteString(strconv.FormatUint(uint64(ev.ToScript), 10))
		o.WriteString(`,"to_pc":`)
		o.WriteString(strconv.FormatUint(uint64(ev.ToPC), 10))
		o.WriteString(`,"jump":`)
		escStr(&o, JumpKindName(ev.Jump))
	case EventTaskSpawn:
		o.WriteString(`,"id":`)
		escStr(&o, ev.TaskID)
		o.WriteString(`,"script":`)
		o.WriteString(strconv.FormatUint(uint64(ev.ScriptID), 10))
		o.WriteString(`,"pc":`)
		o.WriteString(strconv.FormatUint(uint64(ev.PC), 10))
		o.WriteString(`,"enabled":`)
		o.WriteString(boolJSON(ev.Enabled))
		o.WriteString(`,"main":`)
		o.WriteString(boolJSON(ev.Main))
	case EventTaskFinish:
		o.WriteString(`,"id":`)
		escStr(&o, ev.TaskID)
	case EventWait:
		o.WriteString(`,"task":`)
		escStr(&o, ev.TaskID)
		o.WriteString(`,"frames":`)
		if ev.Frames != nil {
			o.WriteString(strconv.FormatUint(uint64(*ev.Frames), 10))
		} else {
			o.WriteString("null")
		}
		o.WriteString(`,"time_ms":`)
		if ev.TimeMS != nil {
			o.WriteString(strconv.FormatUint(uint64(*ev.TimeMS), 10))
		} else {
			o.WriteString("null")
		}
	case EventText:
		o.WriteString(`,"id":`)
		escBytes(&o, ev.LayerID)
		o.WriteString(`,"bytes":`)
		escBytes(&o, ev.Bytes)
	case EventReturnCode:
		o.WriteString(`,"line":`)
		o.WriteString(strconv.FormatUint(uint64(ev.Line), 10))
	case EventFps:
		o.WriteString(`,"fps":`)
		o.WriteString(strconv.FormatUint(uint64(ev.FPS), 10))
		o.WriteString(`,"skip":`)
		o.WriteString(boolJSON(ev.Skip))
	case EventDomainCall:
		o.WriteString(`,"domain":`)
		escStr(&o, DomainName(ev.Domain))
		o.WriteString(`,"name":`)
		escStr(&o, ev.Name)
		o.WriteString(`,"args":`)
		argsJSON(&o, ev.Args)
		o.WriteString(`,"script":`)
		o.WriteString(strconv.FormatUint(uint64(ev.ScriptID), 10))
		o.WriteString(`,"pc":`)
		o.WriteString(strconv.FormatUint(uint64(ev.PC), 10))
	case EventSystemCall:
		// 参考 yu-rt::json 的 SystemCall 载荷只有 name + args（无域、无位置）：
		// 它是引擎已执行完的**事实**，位置由前一条 Command 事件给出。
		o.WriteString(`,"name":`)
		escStr(&o, ev.Name)
		o.WriteString(`,"args":`)
		argsJSON(&o, ev.Args)
	case EventEnd:
		o.WriteString(`,"restart":`)
		o.WriteString(boolJSON(ev.Restart))
	case EventDiag:
		o.WriteString(`,"code":`)
		escStr(&o, ev.Diag.Code)
		o.WriteString(`,"detail":`)
		escStr(&o, ev.Diag.Detail)
	}
	o.WriteByte('}')
	return o.String()
}

func boolJSON(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// EventsJSONL 把事件流序列化成文本（每行一条，末尾换行）。
func EventsJSONL(events []VmEvent) string {
	var o strings.Builder
	for i := range events {
		o.WriteString(EventLine(&events[i]))
		o.WriteByte('\n')
	}
	return o.String()
}

// emitSystemCall 发一条 SystemCall 事实（引擎已执行完的系统动作）。
//
// 只在事件录制开启时入队（与其它事件同口径）；生产路径的宿主不消费它。
// 参考实现用它表达「TEXT 文本缓冲已更新」这类内核侧动作，参数通常是空的。
func (v *Vm) emitSystemCall(name string, args []ArgValue) {
	v.emit(&VmEvent{Kind: EventSystemCall, Frame: v.frame, Name: name, Args: args})
}
