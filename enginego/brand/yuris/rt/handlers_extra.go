package rt

import (
	"math"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// 运行核处理器补全（对应参考实现 vm/handlers.rs 的 VARACT/SAVE/LOAD/
// DIALOG/TEXTINFO/LABELINFO/MATH3D/INPUT/MOUSE 分支）。
//
// 参数名一律来自工程 ysc 表（A5）：槽号会随版本新增参数整体位移，
// 名字跨版本稳定，所以这里只按名字解析，绝不写死槽号。

// --- 参数定位辅助 ---

// namedWindow 按参数名取窗口（未给出返回 nil）。
// 窗口与参数的对应关系是窗口记录的 Kind 槽号（不是窗口顺序）。
func (v *Vm) namedWindow(cmd *Cmd, name string) *CmdWindow {
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		if int(w.Rec.Kind) < len(cmd.ParamNames) && cmd.ParamNames[w.Rec.Kind] == name {
			return w
		}
	}
	return nil
}

// namedPresent 报告参数是否出现（存在性判定不看值，官方口径）。
func (v *Vm) namedPresent(cmd *Cmd, name string) bool {
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		if int(w.Rec.Kind) < len(cmd.ParamNames) && cmd.ParamNames[w.Rec.Kind] == name {
			return true
		}
	}
	return false
}

// evalNamed 求值一个具名参数。
func (v *Vm) evalNamed(st *ExecState, cmd *Cmd, name string) (Value, bool, diag.Diag) {
	w := v.namedWindow(cmd, name)
	if w == nil {
		return Value{}, false, diag.Diag{}
	}
	val, d := v.evalWindow(st, w)
	if d.Code != "" {
		return Value{}, true, d
	}
	return val, true, diag.Diag{}
}

// lvalueNamed 求值一个具名左值参数。
func (v *Vm) lvalueNamed(st *ExecState, cmd *Cmd, name string) (*LValue, bool, diag.Diag) {
	w := v.namedWindow(cmd, name)
	if w == nil {
		return nil, false, diag.Diag{}
	}
	lv, d := v.evalLvalueWindow(st, w)
	if d.Code != "" {
		return nil, true, d
	}
	lv.Var = v.canonicalVar(lv.Var)
	return &lv, true, diag.Diag{}
}

// --- VARACT ---

// varactPlan 是 VARACT 的站点级参数计划（fillCmd 已存 ParamNames，
// 这里按名字取槽；未命中 = 未给出）。
type varactPlan struct {
	typeSlot     int
	initSlot     int
	dimsizeSlot  int
	dimsizeCode  byte
	pushSlot     int
	popSlot      int
	copySlot     int
	cutSlot      int
	posSlot      int
	lengthSlot   int
	upperSlot    int
	upper2Slot   int
	lowerSlot    int
	lower2Slot   int
	hantozenSlot int
	zentohanSlot int
	gSlots       []varactG
}

type varactG struct {
	slot   int
	family int // 0 INT 1 FLT 2 STR
	bit    byte
}

// varactPlanFor 返回该命令的 VARACT 计划（按 Cmd 缓存，只建一次）。
func varactPlanFor(cmd *Cmd) varactPlan {
	if cmd.varactReady {
		return cmd.varact
	}
	cmd.varact = buildVaractPlan(cmd)
	cmd.varactReady = true
	return cmd.varact
}

func buildVaractPlan(cmd *Cmd) varactPlan {
	slotOf := func(name string) int { return indexOfName(cmd.ParamNames, name) }
	p := varactPlan{
		typeSlot: slotOf("TYPE"), initSlot: slotOf("INIT"),
		dimsizeSlot: slotOf("DIMSIZE"), pushSlot: slotOf("PUSH"), popSlot: slotOf("POP"),
		copySlot: slotOf("COPY"), cutSlot: slotOf("CUT"), posSlot: slotOf("POS"),
		lengthSlot: slotOf("LENGTH"), upperSlot: slotOf("UPPER"), upper2Slot: slotOf("UPPER2"),
		lowerSlot: slotOf("LOWER"), lower2Slot: slotOf("LOWER2"),
		hantozenSlot: slotOf("HANTOZEN"), zentohanSlot: slotOf("ZENTOHAN"),
	}
	if w := v_dimsizeWindow(cmd, p.dimsizeSlot); w != nil {
		p.dimsizeCode = byte(w.Rec.Slot >> 8)
	}
	for i, name := range cmd.ParamNames {
		family, base := -1, ""
		switch {
		case strings.HasPrefix(name, "G_INT"):
			family, base = 0, "G_INT"
		case strings.HasPrefix(name, "G_FLT"):
			family, base = 1, "G_FLT"
		case strings.HasPrefix(name, "G_STR"):
			family, base = 2, "G_STR"
		default:
			continue
		}
		idx := familyIndex(name, base)
		if idx < 0 || idx > 3 {
			continue
		}
		p.gSlots = append(p.gSlots, varactG{slot: i, family: family, bit: byte(idx)})
	}
	return p
}

func v_dimsizeWindow(cmd *Cmd, slot int) *CmdWindow {
	for i := range cmd.Windows {
		if int(cmd.Windows[i].Rec.Kind) == slot && cmd.Windows[i].Rec.Length > 0 {
			return &cmd.Windows[i]
		}
	}
	return nil
}

func indexOfName(names []string, want string) int {
	for i, n := range names {
		if n == want {
			return i
		}
	}
	return -1
}

func familyIndex(name, prefix string) int {
	rest := strings.TrimPrefix(name, prefix)
	if rest == "" {
		return 0
	}
	n := 0
	for i := 0; i < len(rest); i++ {
		if rest[i] < '0' || rest[i] > '9' {
			return -1
		}
		n = n*10 + int(rest[i]-'0')
	}
	return n
}

// opVaract 实现 VARACT（手册 variable/varact.html + 引擎 0x454d3d 恢复体）。
func (v *Vm) opVaract(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	plan := varactPlanFor(cmd)
	// 参数槽用**定长栈数组**而不是 map：VARACT 的槽号来自 ysc 声明表，
	// 0..63 覆盖全部语料；map 版本每条命令都要一次 make + 哈希，而启动期
	// 有 19.5 万条 VARACT（占总命令 21.6%），那是纯粹的 GC 燃料。
	var flags [64]int64
	var flagsSet [64]bool
	// setL/letL 只在本次调用内有效，用值而非指针：取地址会逃逸到堆。
	var setL, letL LValue
	var hasSet, hasLet bool
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		slot := int(w.Rec.Kind)
		switch {
		case slot == 0:
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lv.Var = v.canonicalVar(lv.Var)
			setL, hasSet = lv, true
		case slot == 1:
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lv.Var = v.canonicalVar(lv.Var)
			letL, hasLet = lv, true
		default:
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			if n, ok := val.AsInt(); ok && slot >= 0 && slot < len(flags) {
				flags[slot], flagsSet[slot] = n, true
			}
		}
	}
	present := func(slot int) bool { return slot >= 0 && slot < len(flagsSet) && flagsSet[slot] }
	num := func(slot int) int64 {
		if slot < 0 || slot >= len(flags) {
			return 0
		}
		return flags[slot]
	}
	// VARACT 目标为系统变量（LET=@_X）：写入语义未取证 ⇒ 挂号并继续
	// （官方处理体允许 SET=系统变量，但 LET=系统变量无落地语义）。
	if hasLet && v.isSysVarID(letL.Var.ID) {
		return StepContinue, diag.WithDetail(diag.Unimplemented(diag.CodeSysvarWrite, diag.BoundaryScript),
			"VARACT 目标为系统变量 %s(写入语义未取证);本次写入被忽略", letL.Var.Display())
	}

	// INIT + G_*：按变量镜像恢复全局变量（引擎 0x454d3d）。
	// INIT 不在场 → 整条指令什么都不做（判据是在场，与值无关）。
	anyG := false
	for _, g := range plan.gSlots {
		if present(g.slot) {
			anyG = true
			break
		}
	}
	if present(plan.initSlot) || anyG {
		if !present(plan.initSlot) {
			return StepContinue, diag.Diag{}
		}
		masks := [3]byte{}
		for _, g := range plan.gSlots {
			if present(g.slot) {
				masks[g.family] |= 1 << g.bit
			}
		}
		return StepContinue, v.restoreGlobals(&masks)
	}

	if !hasSet {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdSlot, diag.BoundaryScript), "VARACT 缺 SET")
	}

	// TYPE：按目标类型转换（LET 可缺省，缺省写回 SET）。
	if present(plan.typeSlot) {
		target := letL
		if !hasLet {
			target = setL
		}
		ty, dims, ok := v.varShape(target.Var)
		if !ok {
			return StepYield, diag.WithDetail(diag.Unimplemented(diag.CodeVarUndeclared, diag.BoundaryScript),
				"VARACT 目标未声明 %s", target.Var.Display())
		}
		_ = dims
		src, d := v.ReadLValue(setL)
		if d.Code != "" {
			return StepYield, d
		}
		var converted Value
		switch ty {
		case ElemInt:
			converted, d = src.CastToInt()
		case ElemFloat:
			f, _ := src.AsFloat()
			converted = FloatValue(f)
		default:
			converted = src.CastToStr()
		}
		if d.Code != "" {
			return StepYield, d
		}
		return StepContinue, v.WriteLValue(target, converted)
	}

	// DIMSIZE：一维数组改长（支持相对/乘除算子，码 = 窗口 slot 高字节）。
	if present(plan.dimsizeSlot) {
		operand := num(plan.dimsizeSlot)
		ty, dims, ok := v.varShape(setL.Var)
		if !ok {
			return StepYield, diag.WithDetail(diag.Unimplemented(diag.CodeVarUndeclared, diag.BoundaryScript),
				"DIMSIZE 目标未声明 %s", setL.Var.Display())
		}
		if len(dims) != 1 {
			return StepYield, diag.WithDetail(diag.Fatal(diag.CodeVarShape, diag.BoundaryScript),
				"DIMSIZE 只支持一维数组，目标 %d 维", len(dims))
		}
		old := int64(dims[0])
		var newLen int64
		switch plan.dimsizeCode {
		case 0:
			newLen = operand
		case 1:
			newLen = old + operand
		case 2:
			newLen = old - operand
		case 3:
			newLen = old * operand
		case 4:
			if operand == 0 {
				return StepYield, diag.WithDetail(diag.Fatal(diag.CodeExprDivZero, diag.BoundaryScript), "DIMSIZE /= 0")
			}
			newLen = old / operand
		default:
			return StepYield, diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
				"DIMSIZE 复合码 %d 未实现", plan.dimsizeCode)
		}
		if newLen < 0 {
			newLen = 0
		}
		_ = ty
		return StepContinue, v.store.Resize1D(setL.Var, int(newLen))
	}

	// PUSH/POP：一维数组插入/删除。
	if present(plan.pushSlot) || present(plan.popSlot) {
		push := present(plan.pushSlot)
		pos := num(map[bool]int{true: plan.pushSlot, false: plan.popSlot}[push])
		if pos < 0 {
			pos = 0
		}
		return StepContinue, v.store.Shift1D(setL.Var, int(pos), push)
	}

	// 字符串加工（LET 可缺省，缺省写回 SET）。
	target := letL
	if !hasLet {
		target = setL
	}
	src, d := v.ReadLValue(setL)
	if d.Code != "" {
		return StepYield, d
	}
	if src.Kind != ValueStr {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
			"VARACT 字符串加工需要字符串源变量")
	}
	bytes := src.Str
	var out []byte
	codec := v.scriptTextCodec(st.ScriptID)
	switch {
	case present(plan.copySlot) || present(plan.cutSlot):
		pos := int(min(max(num(plan.posSlot), 1), int64(len(bytes))+1))
		length := int(min(max(num(plan.lengthSlot), 0), int64(len(bytes))))
		if present(plan.copySlot) {
			out = copyChars(bytes, pos, length, codec)
		} else {
			out = cutChars(bytes, pos, length, codec)
		}
	case present(plan.upperSlot):
		out = asciiCase(bytes, true, codec)
	case present(plan.upper2Slot):
		out = fullwidthCase(bytes, true, codec)
	case present(plan.lowerSlot):
		out = asciiCase(bytes, false, codec)
	case present(plan.lower2Slot):
		out = fullwidthCase(bytes, false, codec)
	case present(plan.hantozenSlot):
		out = HantozenWith(bytes, codec)
	case present(plan.zentohanSlot):
		out = ZentohanWith(bytes, codec)
	default:
		return StepYield, diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
			"VARACT 无已识别的操作项")
	}
	return StepContinue, v.WriteLValueOwned(target, StrValue(out))
}

// restoreGlobals 按掩码恢复全局变量（kind=1 且组号位被置位的记录；
// 组号 ≥5 无否决项，照常恢复）。
//
// 系统变量镜像（id < sys_count）**不参与**（它们是运行核按语义计算的槽，
// 不是可恢复的普通变量）。启动期已投影好 (var, ty, dims, init, group, family)，
// 这里不逐次 clone ysv 记录/解码字符串初值；掩码 + store.generation 记忆化
// 让紧循环里的重复恢复安全跳过。
func (v *Vm) restoreGlobals(masks *[3]byte) diag.Diag {
	key := int(masks[0]) | int(masks[1])<<4 | int(masks[2])<<8
	gen := v.store.Generation()
	if v.lastGlobalRestore != nil {
		if last, ok := v.lastGlobalRestore[key]; ok && last == gen {
			return diag.Diag{}
		}
	}
	for i := range v.globalRestore {
		g := &v.globalRestore[i]
		// 掩码位 = 组号 - 1；组号 0 或 >4 没有否决项。
		if g.Group >= 1 && g.Group <= 4 {
			if masks[g.Family]&(1<<(g.Group-1)) == 0 {
				continue
			}
		}
		// 整槽重建（类型/维数不变时复用存储，可观察状态与重建一致）。
		v.store.ResetDeclared(g.Var, g.Ty, g.Dims, g.Init)
	}
	if v.lastGlobalRestore != nil {
		v.lastGlobalRestore[key] = v.store.Generation()
	}
	return diag.Diag{}
}

// varShape 返回变量的（类型, 维数）。
func (v *Vm) varShape(r VarRef) (ElemType, []int, bool) {
	slot := v.store.Slot(r)
	if slot == nil {
		return ElemInt, nil, false
	}
	return slot.Ty, slot.Dims, true
}

// copyChars / cutChars 按 codec 的字符边界复制/删除（1 基 pos）。
func copyChars(data []byte, pos, length int, codec format.Codec) []byte {
	start := charOffset(data, pos, codec)
	end := charOffsetFrom(data, start, length, codec)
	return append([]byte(nil), data[start:end]...)
}

func cutChars(data []byte, pos, length int, codec format.Codec) []byte {
	start := charOffset(data, pos, codec)
	end := charOffsetFrom(data, start, length, codec)
	out := make([]byte, 0, len(data)-(end-start))
	out = append(out, data[:start]...)
	return append(out, data[end:]...)
}

// charOffset 返回第 count（1 基）个字符的**起始字节偏移**。
//
// 1 基与 0 基差一位：第 1 个字符的起点是 0，所以要前进的是 count-1 个字符
// 而不是 count 个。此前的写法按 count 前进，导致 COPY/CUT 的起点整体后移
// 一个字符 —— 实测后果是 `es._strright` 取后缀少首字符（`_bt3`→`bt3`），
// 脚本的 `IF $_RSTR(1)=="_bt3"` 恒假，按钮链一路走 else 分支并弹出
// 「ON画像が存在していない」错误框（双子の恋は見抜けない启动即卡死）。
// 对照参考实现 `copy_chars`: `start = pos.saturating_sub(1)`。
func charOffset(data []byte, count int, codec format.Codec) int {
	if count <= 1 {
		return 0
	}
	return charOffsetFrom(data, 0, count-1, codec)
}

func charOffsetFrom(data []byte, from, count int, codec format.Codec) int {
	i := from
	// Legacy code pages still advance by their lead table. UTF-8 needs the
	// whole sequence: taking just two bytes would corrupt the atlas key.
	for n := 0; n < count && i < len(data); n++ {
		i += codec.CharLenAt(data, i)
	}
	return i
}

// asciiCase changes ASCII only, never the trail of a legacy multibyte unit.
func asciiCase(data []byte, upper bool, codec format.Codec) []byte {
	return scriptCase(data, upper, false, codec)
}

// UPPER2/LOWER2 include the CP932 full-width Latin range in addition to ASCII.
func fullwidthCase(data []byte, upper bool, codec format.Codec) []byte {
	return scriptCase(data, upper, true, codec)
}

func scriptCase(data []byte, upper, full bool, codec format.Codec) []byte {
	out := append([]byte(nil), data...)
	for i := 0; i < len(out); {
		width := codec.CharLenAt(out, i)
		if width == 1 {
			if upper && out[i] >= 'a' && out[i] <= 'z' {
				out[i] -= 'a' - 'A'
			} else if !upper && out[i] >= 'A' && out[i] <= 'Z' {
				out[i] += 'a' - 'A'
			}
		} else if full && codec == format.CodecCp932 && out[i] == 0x82 {
			switch trail := out[i+1]; {
			case upper && trail >= 0x81 && trail <= 0x9a:
				out[i+1] = trail - 0x21
			case !upper && trail >= 0x60 && trail <= 0x79:
				out[i+1] = trail + 0x21
			}
		}
		i += width
	}
	return out
}

// --- DIALOG ---

// opDialog 实现 DIALOG（手册 other/dialog.html + 引擎 0x43fc74）。
//
// 按钮组按**存在性**优先级：YESNOCANCEL > YESNO > OKCANCEL > OK（缺省）；
// INPUT 模式走自绘对话框、按钮固定 OK。LET 必须是数值变量、LETSTR 必须是
// 字符串变量（引擎错误 0x18b14），回答时写回**原始按钮号**。
func (v *Vm) opDialog(st *ExecState, task *TaskNode, cmd *Cmd) (StepOutcome, diag.Diag) {
	req := DialogRequest{Task: task.ID}
	// 请求自己的文本 codec：CAPTION/STR/DEFSTR 是脚本字节，宿主呈现时必须
	// 按发起时的域 codec 解码（补丁工程可能不是 CP932）。零值即 CP932。
	req.Codec = v.scriptTextCodec(st.ScriptID)
	var letTarget, letstrTarget *LValue
	// 按钮组按**存在性**优先级选择（参考 `op_dialog`：先收集三个旗标，再按
	// YESNOCANCEL > YESNO > OKCANCEL > OK 解析）。顺序无关：同一命令里
	// YESNOCANCEL 写在 YESNO 之后也仍然是三键组。
	var okcancel, yesno, yesnocancel bool
	input := false
	var caption, text, defstr []byte
	var defaultButton int64
	var icon DialogIcon
	var inputLimit uint32
	// 官方处理体不读取的声明参数：不猜语义、不求值，只记名字。
	var ignored []string
	var eventArgs []ArgValue

	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		pname := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		switch pname {
		case "CAPTION", "STR", "DEFSTR":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			if val.Kind != ValueStr {
				return StepYield, diag.WithDetail(diag.Unimplemented(diag.CodeVarType, diag.BoundaryScript),
					"DIALOG[%s] 的表达式不是字符串(类型强制未取证)", pname)
			}
			eventArgs = append(eventArgs, ArgValue{Slot: int(w.Rec.Kind), Value: StrValue(append([]byte(nil), val.Str...))})
			switch pname {
			case "CAPTION":
				caption = append([]byte(nil), val.Str...)
			case "STR":
				text = append([]byte(nil), val.Str...)
			default:
				defstr = append([]byte(nil), val.Str...)
			}
		case "LET", "LETSTR":
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lv.Var = v.canonicalVar(lv.Var)
			if v.isSysVarID(lv.Var.ID) {
				return StepYield, diag.WithDetail(diag.Unimplemented(diag.CodeSysvarWrite, diag.BoundaryScript),
					"DIALOG[%s] 目标为系统变量 %s(写入语义未取证)", pname, lv.Var.Display())
			}
			if pname == "LET" {
				letTarget = &lv
			} else {
				letstrTarget = &lv
			}
		case "OK":
			// 存在性判定不看参数值（官方从不读取该槽），MB_OK 是缺省。
		case "OKCANCEL":
			okcancel = true
			if val, d := v.evalWindow(st, w); d.Code == "" {
				eventArgs = append(eventArgs, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		case "YESNO":
			yesno = true
			if val, d := v.evalWindow(st, w); d.Code == "" {
				eventArgs = append(eventArgs, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		case "YESNOCANCEL":
			yesnocancel = true
			if val, d := v.evalWindow(st, w); d.Code == "" {
				eventArgs = append(eventArgs, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		case "INPUT":
			input = true
			if val, d := v.evalWindow(st, w); d.Code == "" {
				eventArgs = append(eventArgs, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		case "INPUTLIMIT":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			n, _ := val.AsInt()
			if n < 0 {
				n = 0
			}
			if n > 0xFFFFFFFF {
				n = 0xFFFFFFFF
			}
			inputLimit = uint32(n)
			eventArgs = append(eventArgs, ArgValue{Slot: int(w.Rec.Kind), Value: val})
		case "DEFBUTTON":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			n, _ := val.AsInt()
			// REA：1..4 → MB_DEFBUTTON1..4；其它 → 0。
			if n >= 1 && n <= 4 {
				defaultButton = n
			}
			eventArgs = append(eventArgs, ArgValue{Slot: int(w.Rec.Kind), Value: val})
		case "ICON":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			n, _ := val.AsInt()
			icon = DialogIconFromSlot(n)
			eventArgs = append(eventArgs, ArgValue{Slot: int(w.Rec.Kind), Value: val})
		default:
			// STR2..8 / A* / E* / CHECK* / FILEOPEN / FILEEXT / FOLDER /
			// CHECKBOX / SLIDER / NOWAIT：官方处理体对这些槽零读取，也不求值。
			if pname == "" {
				ignored = append(ignored, "@"+itoaInt(int(w.Rec.Kind)))
			} else {
				ignored = append(ignored, pname)
			}
		}
	}
	// 按钮组按存在性优先级：INPUT 模式走自绘框、按钮固定 OK；
	// 否则 YESNOCANCEL > YESNO > OKCANCEL > OK（缺省）。OK 槽从未被读取。
	buttons := DialogOK
	switch {
	case input:
		buttons = DialogOK
	case yesnocancel:
		buttons = DialogYesNoCancel
	case yesno:
		buttons = DialogYesNo
	case okcancel:
		buttons = DialogOKCancel
	}
	req.Caption = caption
	req.Text = text
	req.DefaultInput = defstr
	req.Buttons = buttons
	req.DefaultButton = byte(defaultButton)
	req.Icon = icon
	req.Input = input
	req.InputLimit = inputLimit
	req.IgnoredParams = ignored
	// 事件是事实通知；权威状态在 v.dialogs（不可重放）。被忽略的扩展参数
	// 不求值，因此不进 eventArgs。
	v.emit(&VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: "DIALOG", Domain: DomainSystem, Args: eventArgs})
	// 回答时才写回 ⇒ 现在就把目标变量校验掉（LET 只接受数值、LETSTR 只接受
	// 字符串；引擎错误 0x18b14）。
	for _, target := range []*LValue{letTarget, letstrTarget} {
		if target == nil {
			continue
		}
		if v.store.Slot(target.Var) == nil {
			return StepYield, diag.WithDetail(diag.Unimplemented(diag.CodeVarUndeclared, diag.BoundaryScript),
				"DIALOG 写回目标未声明 %s", target.Var.Display())
		}
	}
	if letTarget != nil {
		if slot := v.store.Slot(letTarget.Var); slot != nil && slot.Ty == ElemStr {
			return StepYield, diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
				"DIALOG[LET] 目标必须是数值变量(引擎错误 0x18b14)")
		}
	}
	if letstrTarget != nil {
		if slot := v.store.Slot(letstrTarget.Var); slot != nil && slot.Ty != ElemStr {
			return StepYield, diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
				"DIALOG[LETSTR] 目标必须是字符串变量(引擎错误 0x18b14)")
		}
	}
	req.LetTarget = letTarget
	req.LetStrTarget = letstrTarget
	v.PushDialog(req)
	return StepYield, diag.Diag{}
}

// --- TEXTINFO ---

// opTextinfo 实现 TEXTINFO（按参数在场查询，命中第一个即写回）。
//
// 5xx 商业族的 TEXTINFO 是空处理体：官方参数表 argc=0，处理体 0x452d54 只
// 装载参数后 return 0，因此任何调用都是 no-op，不存在「缺 LET」错误。按
// 工程 ysc 版本门控（`v.isCommercial5xx`），556/600 与 0.481 保持旧版查询。
func (v *Vm) opTextinfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if v.isCommercial5xx() {
		return StepContinue, diag.Diag{}
	}
	target, ok, d := v.lvalueNamed(st, cmd, "LET")
	if d.Code != "" {
		return StepYield, d
	}
	if !ok || target == nil {
		return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
			"TEXTINFO 缺 LET 目标")
	}
	for _, name := range []string{"OUTPUTMODE", "CX", "CY", "CLICK", "AUTORETURN", "AUTOPAGE", "AUTOCLICK"} {
		if !v.namedPresent(cmd, name) {
			continue
		}
		var value int64
		switch name {
		case "OUTPUTMODE":
			value = int64(v.text.OutputMode())
		case "CX":
			value, _ = v.text.Cursor()
		case "CY":
			_, value = v.text.Cursor()
		case "CLICK":
			if v.text.ClickWaiting() {
				value = 1
			}
		case "AUTORETURN":
			value = v.text.AutoReturn
		case "AUTOPAGE":
			value = v.text.AutoPage
		default:
			value = v.text.AutoClick
		}
		return StepContinue, v.WriteLValue(*target, IntValue(value))
	}
	return StepContinue, diag.Diag{}
}

// --- SAVE / LOAD / SAVEEND ---

// SetSaveHost 注入存档宿主（session 实现）。
func (v *Vm) SetSaveHost(host SaveHost) { v.saveHost = host }

// SetGraphicsHost 注入图形查询宿主(session 用 GfxState 实现)。
// 缺省时 INFO 类命令返回全 0(见 queryGraphics),不会 panic。
func (v *Vm) SetGraphicsHost(host GraphicsHost) { v.gfxHost = host }

// SetGfxCapture 注入图层像素捕获（SAVE[ID] 图层快照用）。
func (v *Vm) SetGfxCapture(fn func(id []byte) ([]byte, bool)) { v.gfxCapture = fn }

// SetLayerCapture returns the layer extent together with straight RGBA pixels
// so SAVE[ID] can serialize a thumbnail without guessing from the viewport.
func (v *Vm) SetLayerCapture(fn func(id []byte) (CapturedImage, bool)) { v.layerCapture = fn }

// gfxCaptureLayer 捕获图层像素（未注入时返回 false）。
func (v *Vm) gfxCaptureLayer(id []byte) ([]byte, bool) {
	if v.gfxCapture == nil {
		return nil, false
	}
	return v.gfxCapture(id)
}

// saveDnoBounds derives the addressing mode from the source, not the engine
// version: MEM slots start at zero and old file layouts can expose more slots.
func (v *Vm) saveDnoBounds(memory bool) (int64, int64) {
	lo, hi := int64(1), int64(1024)
	if memory {
		return 0, hi
	}
	if host, ok := v.saveHost.(interface{ DnoLimit() uint32 }); ok {
		hi = int64(host.DnoLimit())
	}
	return lo, hi
}

// saveMemorySlot validates the host-width integer before narrowing it. Pack is
// a SAVE-only operation; reading that number as a slot must not fall back to FILE.
func saveMemorySlot(slot int64, reading bool) (uint32, diag.Diag) {
	if slot < 0 || slot > 0xffffffff || (reading && slot == 99999) {
		return 0, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
			"无效的内存存档槽 MEM=%d（99999 仅用于 SAVE 打包）", slot)
	}
	return uint32(slot), diag.Diag{}
}

func saveMemoryUnavailable() diag.Diag {
	return diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryDomain),
		"存档宿主未提供 MEM 存档能力")
}

// opSave 实现 SAVE（手册 file/save.html；引擎 0x44c45c）。
//
// 参数序（官方 ycd）：FILE(0)/DNO(1)/SET(2)/ID(3)/IDNO(4)/G_INT(5)..G_STR4(16)。
// 取证要点：
//   - SET=@x/SET=@x() = 变量引用；**预约即快照**（SAVE[DNO] 时刻序列化当前值）；
//   - G_<族><组>=1 按**首个在场旗标**（官方级联序 G_INT→…→G_STR4）定组，
//     枚举全局变量表逐变量子块化（块类型 2）；
//   - ID= 图层快照 = 官方图像块（块类型 1），尺寸/像素由图形宿主回放取得；
//   - 先预约、后刷盘（FILE 缺 .sd 补上、含 .sd 超 32 字节报错）。
func (v *Vm) opSave(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	names := cmd.ParamNames
	var file *[]byte
	var memory *uint32
	dno := int64(0)
	hasDNO := false
	var setL *LValue
	var setValue Value
	var groupSlot *[2]int // [family, group]
	layerID := false
	var layerIDBytes []byte
	var layerIDNO *int64
	var args []ArgValue

	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(names, int(w.Rec.Kind))
		switch name {
		case "SET":
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lv.Var = v.canonicalVar(lv.Var)
			val, rd := v.ReadLValue(lv)
			if rd.Code != "" {
				return StepYield, rd
			}
			ref := lv.Var
			args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val, Ref: &ref})
			setL = &lv
			setValue = val
		case "MEM":
			slot, d := v.evalWindowInt(st, w)
			if d.Code != "" {
				return StepContinue, d
			}
			n, d := saveMemorySlot(slot, false)
			if d.Code != "" {
				return StepContinue, d
			}
			memory = &n
			args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: IntValue(slot)})
		case "FILE":
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if val.Kind == ValueStr {
					dec := append([]byte(nil), val.Str...)
					file = &dec
				}
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		case "DNO":
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if n, ok := val.AsInt(); ok {
					dno, hasDNO = n, true
				}
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		case "ID":
			layerID = true
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if val.Kind == ValueStr {
					layerIDBytes = append([]byte(nil), val.Str...)
				}
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		case "IDNO":
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if n, ok := val.AsInt(); ok {
					nn := n
					layerIDNO = &nn
				}
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		default:
			if family, group, ok := groupOfName(name); ok {
				// 组旗标按官方级联序取**首个在场**（与值无关）。
				if groupSlot == nil {
					if val, d := v.evalWindow(st, w); d.Code == "" {
						groupSlot = &[2]int{int(family), int(group)}
						args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
					}
				}
			} else if val, d := v.evalWindow(st, w); d.Code == "" {
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		}
	}
	// 域事件 "SAVE" 先于实际动作（宿主存档域可据此同步状态）。
	v.emit(&VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: "SAVE", Domain: DomainSave, Args: args})
	memoryHost, ok := AsSaveMemoryHost(v.saveHost)
	if memory != nil {
		if !ok {
			return StepContinue, saveMemoryUnavailable()
		}
		if *memory == 99999 {
			return StepContinue, memoryHost.PackMem()
		}
	}
	// DNO may be combined with FILE or MEM: stage the block before flushing.
	if hasDNO {
		// Block zero has no address in the supported YSSD writers, even
		// though a commercial LOAD[MEM] query may accept zero as input.
		_, hi := v.saveDnoBounds(memory != nil)
		if dno < 1 || dno > hi {
			return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
				"SAVE DNO=%d 越界(1..=%d)", dno, hi)
		}
		u := uint32(dno)
		switch {
		case layerID:
			// `SAVE[ID IDNO]` = 图层快照（块类型 1）。IDNO 在场时先把层名拼成
			// `ID.N`，与 CG 的 `ID[.IDNO]` 同构。
			composed := composeLayerID(layerIDBytes, idnoOf(layerIDNO))
			if v.layerCapture != nil {
				if img, ok := v.layerCapture(composed); ok {
					if derr := v.saveHost.ReserveImageBlock(u, img); derr.Code != "" {
						return StepYield, derr
					}
					break
				}
			}
			img, ok := v.gfxCaptureLayer(composed)
			if !ok {
				v.emitDiag(diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
					"SAVE[ID] 图层快照:图形宿主未提供图层像素"))
				break
			}
			// 新契约优先（带尺寸）；无尺寸接口时退回旧形态。
			if w, h := v.ScreenWidth(), v.ScreenHeight(); w != 0 && h != 0 {
				if ci, ok := CapturedImageOf(w, h, img); ok {
					if derr := v.saveHost.ReserveImageBlock(u, ci); derr.Code != "" {
						return StepYield, derr
					}
					break
				}
			}
			if derr := v.saveHost.ReserveImage(u, img); derr.Code != "" {
				return StepYield, derr
			}
		case groupSlot != nil:
			ty := ElemInt
			switch groupSlot[0] {
			case 1:
				ty = ElemFloat
			case 2:
				ty = ElemStr
			}
			if derr := v.saveHost.ReserveGroup(u, ty, byte(groupSlot[1]), v.GlobalsOfGroup(ty, byte(groupSlot[1]))); derr.Code != "" {
				return StepYield, derr
			}
		case setL != nil:
			// 普通变量 = 整组槽位快照；系统变量（@_RINT(1) 等）没有 VarSlot，
			// 但 SET 窗口已在命令时刻按引用求值 ⇒ 官方把该值写成标量块。
			snap, ok := v.snapshotAt(*setL, setValue)
			if !ok {
				// 系统变量目标：按值的动态类型成标量块。
				if v.isSysVarID(setL.Var.ID) {
					ty := ElemInt
					switch setValue.Kind {
					case ValueFloat:
						ty = ElemFloat
					case ValueStr:
						ty = ElemStr
					}
					snap = VarSnapshot{Ty: ty, Data: []Value{setValue}}
					ok = true
				}
			}
			if !ok {
				return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeVarUndeclared, diag.BoundaryScript),
					"SAVE[SET] 目标未声明 %s(不猜块内容)", setL.Var.Display())
			}
			if derr := v.saveHost.Reserve(u, setL.Var, snap); derr.Code != "" {
				return StepYield, derr
			}
		case !layerID:
			// 只有 ID 的块（缩略图）合法；它的未实现在上面已挂号，不再误报。
			return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
				"SAVE 缺 SET/G_*(无内容可预约)")
		}
	}
	// MEM is an alternative destination, not a backup copy to FILE.
	if memory != nil {
		return StepContinue, memoryHost.SaveMem(*memory)
	}
	// 刷盘（FILE 在场；官方先写头/偏移表再流出预约块）。
	if file != nil {
		name := EnsureSdExt(string(*file))
		if len(name) > 32 {
			return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
				"SAVE[FILE] 名字含 .sd 超 32 字节(手册 file/save.html): %s", string(*file))
		}
		if derr := v.saveHost.Flush(name); derr.Code != "" {
			return StepYield, derr
		}
	}
	return StepContinue, diag.Diag{}
}

// snapshotAt 按 SAVE 的 SET 目标生成块快照。
//   - 无下标 = 整组；完整下标 = 该元素标量块；部分下标（子数组）语义未取证 → false。
func (v *Vm) snapshotAt(lv LValue, value Value) (VarSnapshot, bool) {
	slot := v.store.Slot(lv.Var)
	if slot == nil {
		return VarSnapshot{}, false
	}
	if len(lv.Indices) == 0 {
		snap, ok := BuildSnapshotFromSlot(slot, nil, Value{}, false)
		return snap, ok
	}
	if len(lv.Indices) != len(slot.Dims) {
		return VarSnapshot{}, false
	}
	return VarSnapshot{Ty: slot.Ty, Dims: nil, Data: []Value{value}}, true
}

// opLoad 实现 LOAD（手册 file/load.html；引擎 0x44708c）。
//
// 偏移表寻址 = `0xC + DNO*4`；块类型 2 逐子块**按块内 var_id 直接恢复**
// （不读 LET/G_* 在场位）；块类型 0 写 LET 目标整组；ID= 图层恢复。
// 类型/维数不符官方报错（手册：「サイズが違う場合は、エラー」）。
func (v *Vm) opLoad(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	names := cmd.ParamNames
	var file []byte
	var memory *uint32
	dno := int64(0)
	hasDNO := false
	var target *LValue
	layerID := false
	var layerIDBytes []byte
	var layerIDNO *int64
	var args []ArgValue

	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(names, int(w.Rec.Kind))
		switch name {
		case "LET":
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lv.Var = v.canonicalVar(lv.Var)
			ref := lv.Var
			if val, rd := v.ReadLValue(lv); rd.Code == "" {
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val, Ref: &ref})
			}
			target = &lv
		case "MEM":
			slot, d := v.evalWindowInt(st, w)
			if d.Code != "" {
				return StepContinue, d
			}
			n, d := saveMemorySlot(slot, true)
			if d.Code != "" {
				return StepContinue, d
			}
			memory = &n
			args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: IntValue(slot)})
		case "FILE":
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if val.Kind == ValueStr {
					file = append([]byte(nil), val.Str...)
				}
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		case "DNO":
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if n, ok := val.AsInt(); ok {
					dno, hasDNO = n, true
				}
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		case "ID":
			layerID = true
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if val.Kind == ValueStr {
					layerIDBytes = append([]byte(nil), val.Str...)
				}
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		case "IDNO":
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if n, ok := val.AsInt(); ok {
					nn := n
					layerIDNO = &nn
				}
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		default:
			if val, d := v.evalWindow(st, w); d.Code == "" {
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		}
	}
	v.emit(&VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: "LOAD", Domain: DomainSave, Args: args})
	memoryHost, hasMemoryHost := AsSaveMemoryHost(v.saveHost)
	if memory != nil && !hasMemoryHost {
		return StepContinue, saveMemoryUnavailable()
	}
	if (file == nil && memory == nil) || !hasDNO {
		if layerID {
			return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
				"LOAD[ID] 缺 FILE/MEM、DNO 或 ID")
		}
		if file == nil && memory == nil {
			return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript), "LOAD 缺 FILE")
		}
		return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript), "LOAD 缺 DNO")
	}
	lo, hi := v.saveDnoBounds(memory != nil)
	if dno < lo || dno > hi {
		return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
			"LOAD DNO=%d 越界(%d..=%d)", dno, lo, hi)
	}
	if layerID {
		// `LOAD[DNO=n ID=图层 IDNO=n]` = 图像块（btype 1）：块内像素装回图层表面。
		composed := composeLayerID(layerIDBytes, idnoOf(layerIDNO))
		if len(composed) == 0 {
			return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
				"LOAD[ID] 缺有效的图层 ID")
		}
		var img CapturedImage
		var d diag.Diag
		if memory != nil {
			img, d = memoryHost.LoadImageMem(*memory, uint32(dno))
		} else {
			img, d = v.saveHost.LoadImage(EnsureSdExt(string(file)), uint32(dno))
		}
		if d.Code != "" {
			v.emitDiag(d)
			return StepContinue, diag.Diag{}
		}
		if v.layerRestorer != nil {
			applied, rd := v.layerRestorer(composed, img)
			if rd.Code != "" {
				v.emitDiag(rd)
			} else if !applied {
				v.emitDiag(diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
					"LOAD[ID] 图层恢复:图形宿主未接受图层像素"))
			}
		} else {
			// 图形宿主没有图层像素回写接口（gfx 只提供捕获，不提供恢复）。
			v.emitDiag(diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
				"LOAD[ID] 图层恢复:图形宿主未提供图层像素回写(SetLayerRestorer);ID=%q", string(composed)))
		}
		return StepContinue, diag.Diag{}
	}
	// Only the file branch of a command table with MEM treats DNO=1024 as
	// a 500-slot pack. The SDK table and the MEM branch load a normal block.
	if memory == nil && dno == 1024 &&
		(CommandTableHasMEM(&v.tables.Boot.Yscm, "SAVE") || CommandTableHasMEM(&v.tables.Boot.Yscm, "LOAD")) {
		if !hasMemoryHost {
			return StepContinue, saveMemoryUnavailable()
		}
		if d := memoryHost.LoadMemPack(EnsureSdExt(string(file))); d.Code != "" {
			v.emitDiag(d)
		}
		return StepContinue, diag.Diag{}
	}
	var block LoadedBlock
	var d diag.Diag
	if memory != nil {
		block, d = memoryHost.LoadBlockMem(*memory, uint32(dno))
	} else {
		block, d = v.saveHost.LoadBlock(EnsureSdExt(string(file)), uint32(dno))
	}
	if d.Code != "" {
		// 宿主诊断（文件缺失/容器损坏）原样入流；命令继续（语料用 IF[FILEINFO
		// EXIST] 包裹，缺失属正常路径）。
		v.emitDiag(d)
		return StepContinue, diag.Diag{}
	}
	for _, item := range block.Vars {
		if !item.Found {
			continue
		}
		// 块类型 2：块自带 var_id，恢复**整个变量**；块类型 0：写 LET 目标
		// —— 目标可带下标（`LOAD[LET=@x[i][j]]` 只写该元素）。
		var varRef VarRef
		var indices []int64
		if item.Var != nil {
			varRef = v.canonicalVar(*item.Var)
		} else if target != nil {
			varRef = v.canonicalVar(target.Var)
			indices = target.Indices
		} else {
			// 官方：无处可写即读后丢弃（0x44760c 路径）。
			continue
		}
		if err := v.restoreSnapshotAt(varRef, indices, item.Snapshot); err.Code != "" {
			v.emitDiag(err)
		}
	}
	return StepContinue, diag.Diag{}
}

// restoreSnapshotAt 把一份快照写回变量槽（类型/维数校验）。
//
// indices 非空 = `LOAD[LET=@x[i][j]]`：官方只写该**元素**，块必须是标量同型；
// 空 = 块类型 0 写整组 / 块类型 2 按 var_id 写整组。
func (v *Vm) restoreSnapshotAt(varRef VarRef, indices []int64, snap VarSnapshot) diag.Diag {
	_, dims, ok := v.varShape(varRef)
	if !ok {
		return diag.WithDetail(diag.Recoverable(diag.CodeVarUndeclared, diag.BoundaryScript),
			"LOAD 目标未声明 %s(手册:读档前脚本须先声明同型变量)", varRef.Display())
	}
	if len(indices) > 0 {
		if len(indices) != len(dims) {
			return diag.WithDetail(diag.Recoverable(diag.CodeVarShape, diag.BoundaryScript),
				"LOAD 目标 %s 给了 %d 个下标,变量 %d 维(部分下标恢复未取证)",
				varRef.Display(), len(indices), len(dims))
		}
		slot := v.store.Slot(varRef)
		if slot == nil || slot.Ty != snap.Ty || len(snap.Dims) != 0 || len(snap.Data) != 1 {
			return diag.WithDetail(diag.Recoverable(diag.CodeVarShape, diag.BoundaryScript),
				"LOAD 元素块类型/形状不符(手册 load.html)")
		}
		return v.store.Write(varRef, indices, snap.Data[0])
	}
	slot := v.store.Slot(varRef)
	if slot != nil {
		ty := slot.Ty
		dimsMatch := len(dims) == len(snap.Dims)
		for i := range dims {
			if i < len(snap.Dims) && dims[i] != int(snap.Dims[i]) {
				dimsMatch = false
			}
		}
		if ty != snap.Ty || !dimsMatch {
			return diag.WithDetail(diag.Recoverable(diag.CodeVarShape, diag.BoundaryScript),
				"LOAD 类型/维数不符:目标 %s = %s%v,块 = %s%v(手册 load.html)",
				varRef.Display(), ty.String(), dims, snap.Ty.String(), snap.Dims)
		}
		return v.store.RestoreElements(varRef, snap.Data)
	}
	// 目标未声明：脚本 LOAD 路径要求先声明（严格口径），不能凭空建组。
	return diag.WithDetail(diag.Recoverable(diag.CodeVarUndeclared, diag.BoundaryScript),
		"LOAD 目标未声明 %s(手册:读档前脚本须先声明同型变量)", varRef.Display())
}

// opSaveend 实现 SAVEEND（手册 file/saveend.html；官方体 0x44e1a0）。
//
// 清预约（flush 不清、只有 SAVEEND 清）；宿主同步 SaveEnd 丢弃未刷盘块。
func (v *Vm) opSaveend(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	args := v.evalArgWindows(st, cmd)
	ev := VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: "SAVEEND", Domain: DomainSave, Args: args}
	v.emit(&ev)
	v.FeedSaveHost(&ev)
	if v.saveHost != nil {
		v.saveHost.SaveEnd()
	}
	return StepContinue, diag.Diag{}
}

// groupOfName 把 G_* 参数名解析成（类型, 组号）。
func groupOfName(name string) (ElemType, byte, bool) {
	for family, prefix := range map[int]string{0: "G_INT", 1: "G_FLT", 2: "G_STR"} {
		if strings.HasPrefix(name, prefix) {
			idx := familyIndex(name, prefix)
			if idx < 0 || idx > 3 {
				continue
			}
			ty := ElemInt
			switch family {
			case 1:
				ty = ElemFloat
			case 2:
				ty = ElemStr
			}
			return ty, byte(idx + 1), true
		}
	}
	return ElemInt, 0, false
}

// idnoOf 解引用可选 IDNO（缺省 = 0）。
func idnoOf(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// composeLayerID 拼图层 ID 与 IDNO（`ID.N`，与 CG 同构）。
func composeLayerID(id []byte, idno int64) []byte {
	if idno <= 0 {
		return append([]byte(nil), id...)
	}
	out := append([]byte(nil), id...)
	out = append(out, '.')
	out = append(out, []byte(itoaInt(int(idno)))...)
	return out
}

func itoaInt(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	neg := v < 0
	if neg {
		v = -v
	}
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// --- LABELINFO / MATH3D ---

// opLabelinfo 实现 LABELINFO（手册 other/labelinfo.html）。
//
// 槽位固定：0 = 标签名（`#`）、1 = LET（保留下标）、2 = EXIST。只有 EXIST
// 非零才写 1/0；EXIST 缺席或为 0 时官方不写任何变量。
func (v *Vm) opLabelinfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	var target *LValue
	var name []byte
	exist := false
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		switch int(w.Rec.Kind) {
		case 0:
			if val, d := v.evalWindow(st, w); d.Code == "" && val.Kind == ValueStr {
				name = append([]byte(nil), val.Str...)
			}
		case 1:
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lv.Var = v.canonicalVar(lv.Var)
			target = &lv
		case 2:
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			n, _ := val.AsInt()
			exist = n != 0
		}
	}
	if !exist || name == nil || target == nil {
		return StepContinue, diag.Diag{}
	}
	found := v.tables.Boot.Labels.GetBytes(name) != nil
	if d := v.WriteLValueOwned(*target, IntValue(boolToInt(found))); d.Code != "" {
		return StepYield, d
	}
	return StepContinue, diag.Diag{}
}

// opMath3d 实现 MATH3D：ERIS 专用 3D→屏幕投影（官方 0x448900）。
//
// 输入 INT(1..7) 与 FLT(3..30)，输出写回 FLT(31..34)：
//   - I1 图层号、I2 背景层号、I4 父层号、I5/I6 视口宽高、I7 TIP；
//   - F3..F5 相机 XYZ、F6..F8 背景 XYZ、F9/F10 背景中心、F11/F12 背景 CL、
//     F13/F14 本层 XY、F15 本层 Z、F16/F17 缩放 BX/BY、F18/F19 本层中心、
//     F20/F21 MX/MY（百分比）、F22..F26 父层、F27 @DEFZ、F28 相机附加 X；
//   - 输出 F31/F32 屏幕 XY、F33/F34 缩放 X/Y。
//
// 缩放是 es_SPExec 判「屏幕外」的唯一来源；未实现时恒 0，全部精灵层会被判为
// 屏幕外（EVID-J3-03）。公式逐项转写自反编译（DIV-GFX-046 附录）。
func (v *Vm) opMath3d(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if len(cmd.Windows) < 2 {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdWindows, diag.BoundaryScript),
			"MATH3D 需要 INT+FLT 两个数组窗口,得到 %d", len(cmd.Windows))
	}
	var intVar, fltVar *VarRef
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		lv, d := v.evalLvalueWindow(st, w)
		if d.Code != "" {
			return StepYield, d
		}
		ref := v.canonicalVar(lv.Var)
		switch name {
		case "INT":
			r := ref
			intVar = &r
		case "FLT":
			r := ref
			fltVar = &r
		}
	}
	if intVar == nil || fltVar == nil {
		return StepYield, diag.WithDetail(diag.Fatal(diag.CodeCmdSlot, diag.BoundaryScript),
			"MATH3D 缺 INT/FLT 数组参数")
	}
	// 越界读取按官方 FUN_00449b98 语义取 0（数组元素不存在 = 0.0）。
	rdI := func(i int64) int64 {
		val, d := v.store.Read(*intVar, []int64{i})
		if d.Code != "" {
			return 0
		}
		if n, ok := val.AsInt(); ok {
			return n
		}
		f, _ := val.AsFloat()
		return int64(f)
	}
	rdF := func(i int64) float64 {
		val, d := v.store.Read(*fltVar, []int64{i})
		if d.Code != "" {
			return 0
		}
		f, _ := val.AsFloat()
		return f
	}
	x, y, zx, zy := math3dProject(rdI(1), rdI(2), rdI(4), float64(rdI(5)), float64(rdI(6)), rdI(7), rdF)
	// 输出类型按 FLT 数组的槽类型：INT 目标取整、FLT 目标保留原值。
	outTy := ElemFloat
	if slot := v.store.Slot(*fltVar); slot != nil {
		outTy = slot.Ty
	}
	for _, pair := range [][2]float64{{31, x}, {32, y}, {33, zx}, {34, zy}} {
		idx := int64(pair[0])
		var stored Value
		if outTy == ElemInt {
			stored = IntValue(int64(math.Round(pair[1])))
		} else {
			stored = FloatValue(pair[1])
		}
		// 官方仅在输出元素存在时写；越界静默（同 FUN_00448900 尾部）。
		_ = v.store.WriteOwned(*fltVar, []int64{idx}, stored)
	}
	return StepContinue, diag.Diag{}
}

// math3dProject 是 MATH3D 的投影核心（纯函数，便于单测）。
//
// 直接转写官方 FUN_00448900 的 TIP==0/!=0 两个分支；官方用 x87 double 计算。
func math3dProject(lno, lbg, parent int64, wsx, wsy float64, tip int64, f func(int64) float64) (float64, float64, float64, float64) {
	camX := f(3) + f(28)
	camY := f(4) + f(29)
	camZ := f(5) + f(30)
	defZ := f(27)
	mx := f(20) / 100.0
	my := f(21) / 100.0
	if tip != 0 {
		// 官方 else 分支：TIP 非 0 时不做透视，只保留图层内偏移/缩放。
		x := f(13) - f(18)*f(16)/100.0
		y := f(14) - f(19)*f(17)/100.0
		return x, y, f(16), f(17)
	}
	// 背景与父层的透视比例（官方 fVar15/fVar16 = pow(2.0, (…)/100)）。
	zBG := math.Exp2((camZ + defZ - f(8)) / 100.0)
	zLayer := math.Exp2((camZ + defZ - f(15)) / 100.0)
	x := ((f(6) - f(9)) - camX*mx) * zBG
	x += f(11)*mx + wsx*0.5
	y := f(12)*my + wsy*0.5
	y += ((f(7) - f(10)) - camY*my) * zBG
	if lno != lbg {
		bx := f(9)*zBG + x
		by := y + f(10)*zBG
		if parent == 0 {
			x = bx + (f(13)*mx-f(18))*zLayer
			y = by + (f(14)*my-f(19))*zLayer
		} else {
			// 父层存在时比例改用父层 Z（官方在同一局部变量上覆写 fVar16）。
			zLayer = math.Exp2((camZ + defZ - f(24)) / 100.0)
			x = bx + (((f(13)+f(22))*mx-f(18))-f(25))*zLayer
			y = by + (((f(14)+f(23))*my-f(19))-f(26))*zLayer
		}
	}
	x += f(18) * (100.0 - f(16)) * zLayer / 100.0
	y += f(19) * (100.0 - f(17)) * zLayer / 100.0
	return x, y, f(16) * zLayer, f(17) * zLayer
}

// --- INPUT / MOUSE（域命令拦截） ---

// applySoundCommand 处理 SOUND（节点表语义，见 sound_state.go）。
func (v *Vm) applySoundCommand(args []ArgValue, names []string) {
	var cmd soundCommand
	for i := range args {
		value := args[i].Value
		switch argNameOf(names, args[i].Slot) {
		case "ID":
			cmd.id = value.Str
		case "FILE":
			cmd.filePresent = true
			cmd.file = value.Str
		// 每个数值参数都要同时记下**在场位**：官方按「参数槽是否存在」分支，
		// 而不是按「值是否非零」。旧实现只写非零值再靠 legacySoundCommand
		// 用"非零即在场"折算，导致 `SOUND[PLAY=0]`（停播）、`PAUSE=0`（恢复）、
		// `E=0`（关闭节点）、`LOOP=0`（无限循环）全部被当成"没给参数"而丢弃
		// —— 表现为「BGM 停不掉 / 暂停后恢复不了 / 关不掉的 SE 一直响」。
		// 参考实现: crates/yu-sound/src/state.rs 的 apply_sound 逐项
		// `if let Some(play) = cmd.play`。
		case "PLAY":
			if n, ok := value.AsInt(); ok {
				cmd.play, cmd.playPresent = n, true
			}
		case "PAUSE":
			if n, ok := value.AsInt(); ok {
				cmd.pause, cmd.pausePresent = n, true
			}
		case "FADE":
			if n, ok := value.AsInt(); ok {
				cmd.fade, cmd.fadePresent = n, true
			}
		case "START":
			// START（播放起点 ms）：设备端由宿主处理，状态机只记账。
			if n, ok := value.AsInt(); ok {
				cmd.start, cmd.startPresent = n, true
			}
		case "E":
			// E=0 关闭节点（不参与混音），E!=0 启用；官方缺省为启用。
			if n, ok := value.AsInt(); ok {
				cmd.enabled, cmd.ePresent = n, true
			}
		case "RESTART":
			// RESTART=1 让引擎在 END 边界从头重播（手册 sound/sound.html）。
			// 旧实现这里是空分支，值被静默丢弃，于是 SOUNDINFO[RESTART]
			// 永远读 0、循环 BGM 的第二遍不重启。
			if n, ok := value.AsInt(); ok {
				cmd.restart, cmd.restartPresent = n, true
			}
		case "END":
			if n, ok := value.AsInt(); ok {
				cmd.end, cmd.endPresent = n, true
			}
		case "LOOP":
			if n, ok := value.AsInt(); ok {
				cmd.loop, cmd.loopPresent = n, true
			}
		case "VOLUME":
			if f, ok := value.AsFloat(); ok {
				cmd.volume, cmd.hasVolume = f, true
			} else if n, ok := value.AsInt(); ok {
				cmd.volume, cmd.hasVolume = float64(n), true
			}
		case "PAN":
			// PAN=0 是合法值（左满），不能当作"未给"。
			if n, ok := value.AsInt(); ok {
				cmd.pan, cmd.panPresent = n, true
			}
		case "PITCH":
			if n, ok := value.AsInt(); ok {
				cmd.pitch, cmd.pitchPresent = n, true
			}
		}
	}
	v.sound.ApplySound(cmd)
	for _, ev := range v.sound.TakeEvents() {
		v.audioEvents = append(v.audioEvents, ev)
	}
}

// opSoundinfo 实现 SOUNDINFO（按参数在场查询，写入 LET）。
// opSoundinfo 实现 SOUNDINFO 的固定顺序查询(REA `0x44f4bc`)。
//
// 官方口径:前 7 项(EXIST/E/PLAY/PAUSE/VOLUME/PAN/PITCH)命中即短路;
// 其余字段按 QUERY_FIELDS_IN_ORDER 连续写,后者覆盖前者。
// 脚本常一次性问多个字段,顺序错会拿到别的字段的值 —— 这是硬契约不是优化。
func (v *Vm) opSoundinfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	target, ok, d := v.lvalueNamed(st, cmd, "LET")
	if d.Code != "" {
		return StepYield, d
	}
	id, hasID, d := v.evalNamed(st, cmd, "ID")
	if d.Code != "" {
		return StepYield, d
	}
	if !ok || target == nil {
		return StepContinue, diag.Diag{}
	}

	// 收集查询位集:参数出现即为查询项(与给什么值无关)。
	var mask uint32
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		if q, isQuery := soundQueryName(name); isQuery {
			mask |= 1 << uint(q)
		}
	}

	value := IntValue(0)
	stopped := false
	for _, q := range soundQueryInOrder {
		if mask&(1<<uint(q)) == 0 {
			continue
		}
		if hasID {
			value = v.sound.queryField(id.Str, q, func(path []byte) ([]byte, bool) { return v.openAssetBytes(path) })
		}
		if soundQueryShortCircuit(q) {
			stopped = true
			break
		}
	}
	_ = stopped

	if d := v.WriteLValue(*target, value); d.Code != "" {
		return StepYield, d
	}
	return StepContinue, diag.Diag{}
}

// applyInputCommand 处理 INPUT[KEY/PAD/MOUSE]（-1 = 未给出）。
func (v *Vm) applyInputCommand(args []ArgValue, names []string) {
	key, pad, mouse := int64(-1), int64(-1), int64(-1)
	for i := range args {
		name := argNameOf(names, args[i].Slot)
		n, ok := args[i].Value.AsInt()
		if !ok {
			continue
		}
		switch name {
		case "KEY":
			key = n
		case "PAD":
			pad = n
		case "MOUSE":
			mouse = n
		}
	}
	v.input.ApplyInput(key, pad, mouse)
}

// applyMouseCommand 实现 MOUSE[MODE/TIME/MOVE/CLICK/WHEEL/X/Y/CURSOR/HX/HY/ID]
// （引擎 0x44aaa0）。
//
// 引擎**不**用 MOVE/CLICK/WHEEL 屏蔽计数器（它们只参与"自动隐藏后光标是否
// 重新显示"的判定），所以按钮判定仍读 `_MOUSE_*` 计数器。X/Y 写当前光标并
// 记录一次 warp 请求（宿主消费）。
func (v *Vm) applyMouseCommand(st *ExecState, cmd *Cmd, args []ArgValue, names []string) {
	// 收集已出现字段（按名，各字段可为 nil = 未给）。
	var modeArg, timeArg, cursorArg, xArg, yArg, hxArg, hyArg *int64
	var moveArg, clickArg, wheelArg *bool
	var id []byte
	got := func(name string) (Value, bool) {
		for i := range args {
			if argNameOf(names, args[i].Slot) == name {
				return args[i].Value, true
			}
		}
		return Value{}, false
	}
	if val, ok := got("MODE"); ok {
		if n, isInt := val.AsInt(); isInt {
			modeArg = &n
		}
	}
	if val, ok := got("TIME"); ok {
		if n, isInt := val.AsInt(); isInt {
			timeArg = &n
		}
	}
	if val, ok := got("MOVE"); ok {
		b := truthyFloat(val)
		moveArg = &b
	}
	if val, ok := got("CLICK"); ok {
		b := truthyFloat(val)
		clickArg = &b
	}
	if val, ok := got("WHEEL"); ok {
		b := truthyFloat(val)
		wheelArg = &b
	}
	if val, ok := got("CURSOR"); ok {
		if n, isInt := val.AsInt(); isInt {
			cursorArg = &n
		}
	}
	if val, ok := got("X"); ok {
		if n, isInt := val.AsInt(); isInt {
			xArg = &n
		}
	}
	if val, ok := got("Y"); ok {
		if n, isInt := val.AsInt(); isInt {
			yArg = &n
		}
	}
	if val, ok := got("HX"); ok {
		if n, isInt := val.AsInt(); isInt {
			hxArg = &n
		}
	}
	if val, ok := got("HY"); ok {
		if n, isInt := val.AsInt(); isInt {
			hyArg = &n
		}
	}
	if val, ok := got("ID"); ok && val.Kind == ValueStr {
		id = append([]byte(nil), val.Str...)
	}
	v.input.ApplyMouse(modeArg, timeArg, moveArg, clickArg, wheelArg, cursorArg, xArg, yArg, hxArg, hyArg, id)
}

func argNameOf(names []string, slot int) string {
	if slot >= 0 && slot < len(names) {
		return names[slot]
	}
	return ""
}
