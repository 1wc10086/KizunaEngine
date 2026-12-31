package rt

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// 系统域命令处理器:CLIPACT / CLIPINFO / ERROR / REGINFO / VARINFO / YMV。
//
// 共同点:它们改变的是**内核侧状态**(剪贴板、逐命令启用表、注册表读取结果),
// 而不是画一帧。因此必须由内核自己处理,不能只发一个域事件让宿主猜。

// --- CLIPACT ---
//
// 官方处理体(`0x43e2ec..0x43e31a`):TEXT 与 SET 缺一即返回 0(什么都不做)。
// 两者齐备才把 SET 的字符串写进剪贴板。剪贴板是内核状态而非宿主的,因为
// 后续 CLIPINFO 要读回同一份数据,中间不该跨进程往返。
func (v *Vm) opClipact(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	var textPresent bool
	var set []byte
	var args []ArgValue

	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		switch name {
		case "TEXT":
			textPresent = true
			val, d := v.evalWindow(st, w)
			if d.Code == "" {
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		case "SET":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			if val.Kind != ValueStr {
				return StepContinue, diag.WithDetail(diag.Unimplemented(diag.CodeVarType, diag.BoundaryScript),
					"CLIPACT[SET] 的表达式不是字符串(类型强制未取证)")
			}
			set = append([]byte(nil), val.Str...)
			args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: StrValue(set)})
		default:
			// 官方处理体没有这个分支 —— 显式挂号而不是猜语义。
			return StepContinue, diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
				"CLIPACT 参数 %s 未在官方处理体中出现", name)
		}
	}
	if !textPresent || set == nil {
		return StepContinue, diag.Diag{}
	}
	v.SetClipboard(set)
	v.emitDomainEvent(DomainSystem, "CLIPACT", args)
	return StepContinue, diag.Diag{}
}

// --- CLIPINFO ---
//
// 官方(`0x43e410`):仅当 TEXT 存在时读剪贴板;结果写入 LET,**丢弃所有 < 0x20
// 的字节**(控制字符不进字符串)。TEXT 缺席 ⇒ 直接返回 0,不读不写。
func (v *Vm) opClipinfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	var textPresent bool
	var target *LValue
	var args []ArgValue

	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		switch name {
		case "TEXT":
			textPresent = true
			val, d := v.evalWindow(st, w)
			if d.Code == "" {
				args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
			}
		case "LET":
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			target = &lv
		default:
			return StepContinue, diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
				"CLIPINFO 参数 %s 未在官方处理体中出现", name)
		}
	}
	v.emitDomainEvent(DomainSystem, "CLIPINFO", args)
	if !textPresent {
		return StepContinue, diag.Diag{}
	}
	if target == nil {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript), "CLIPINFO[TEXT] 缺 LET 目标"))
		return StepContinue, diag.Diag{}
	}
	filtered := make([]byte, 0, len(v.clipboard))
	for _, b := range v.clipboard {
		if b >= 0x20 {
			filtered = append(filtered, b)
		}
	}
	if d := v.store.WriteOwned(v.canonicalVar(target.Var), target.Indices, StrValue(filtered)); d.Code != "" {
		return StepYield, d
	}
	return StepContinue, diag.Diag{}
}

// --- ERROR ---
//
// 官方(`0x46358c`)唯一可观测副作用:`COM_<命令名>` 参数按**命令序号**写进
// 逐命令启用表 `[0x689b00 + opcode]`(初始化时全置 1)。该表的消费者尚未定位,
// 所以本内核只保存、不据此改变分派。
func (v *Vm) opErrorTable(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		if !strings.HasPrefix(name, "COM_") {
			// NO / SET:官方处理体不读。仍要求值一次以执行副作用。
			if _, d := v.evalWindow(st, w); d.Code != "" {
				return StepYield, d
			}
			continue
		}
		rest := name[len("COM_"):]
		opcode := v.tables.Boot.Yscm.IndexOf(rest)
		if opcode < 0 {
			continue
		}
		val, d := v.evalWindow(st, w)
		if d.Code != "" {
			return StepYield, d
		}
		v.setCommandEnable(byte(opcode), byte(val.Int))
	}
	return StepContinue, diag.Diag{}
}

// setCommandEnable 写逐命令启用表。表不存在时惰性建立(128 槽,初值全 1)。
func (v *Vm) setCommandEnable(opcode byte, enable byte) {
	if v.commandEnable == nil {
		v.commandEnable = make([]byte, 128)
		for i := range v.commandEnable {
			v.commandEnable[i] = 1
		}
	}
	if int(opcode) < len(v.commandEnable) {
		v.commandEnable[opcode] = enable
	}
}

// commandEnabled 报告某命令是否被启用表允许。
func (v *Vm) commandEnabled(opcode byte) bool {
	if v.commandEnable == nil {
		return true
	}
	if int(opcode) >= len(v.commandEnable) {
		return true
	}
	return v.commandEnable[opcode] != 0
}

// --- REGINFO ---
//
// 官方(`0x44bd30`):KEY 的 `/` 折成 `\`,按 `HKEY_*` 前缀定根(七个);
// 前缀不匹配 ⇒ 直接返回 0(**不写 LET**)。成功时**只有字符串目标**写值,
// INT/FLT 目标保持原值。KEY 缺席也走失败分支写默认值。
var registryHives = [][2]string{
	{"HKEY_CLASSES_ROOT\\", "HKEY_CLASSES_ROOT"},
	{"HKEY_CURRENT_USER\\", "HKEY_CURRENT_USER"},
	{"HKEY_LOCAL_MACHINE\\", "HKEY_LOCAL_MACHINE"},
	{"HKEY_USERS\\", "HKEY_USERS"},
	{"HKEY_PERFORMANCE_DATA\\", "HKEY_PERFORMANCE_DATA"},
	{"HKEY_CURRENT_CONFIG\\", "HKEY_CURRENT_CONFIG"},
	{"HKEY_DYN_DATA\\", "HKEY_DYN_DATA"},
}

// SetRegistryHost installs the optional read-only desktop registry adapter.
func (v *Vm) SetRegistryHost(host RegistryHost) { v.registryHost = host }

func (v *Vm) opReginfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	var key, name []byte
	var target *LValue

	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		pname := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		switch pname {
		case "KEY", "NAME":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			if val.Kind == ValueStr {
				if pname == "KEY" {
					key = append([]byte(nil), val.Str...)
				} else {
					name = append([]byte(nil), val.Str...)
				}
			}
		case "LET":
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			target = &lv
		default:
			// 官方只读 KEY/NAME/LET;额外参数不消费也不报错(换版本多参数时
			// 报"未实现"会误判)。
		}
	}
	if target == nil {
		return StepContinue, diag.Diag{}
	}
	ty := ElemInt
	if slot := v.store.Slot(v.canonicalVar(target.Var)); slot != nil {
		ty = slot.Ty
	}
	writeDefault := func() {
		var zero Value
		switch ty {
		case ElemFloat:
			zero = FloatValue(0)
		case ElemStr:
			zero = StrValue(nil)
		default:
			zero = IntValue(0)
		}
		if d := v.store.WriteOwned(v.canonicalVar(target.Var), target.Indices, zero); d.Code != "" {
			return
		}
	}

	if len(key) == 0 {
		// KEY 缺席 ⇒ 官方 RegOpenKeyExA(0,0,...) 失败 ⇒ 默认值。
		writeDefault()
		return StepContinue, diag.Diag{}
	}
	for i := range key {
		if key[i] == '/' {
			key[i] = '\\'
		}
	}
	hive, prefixLen := "", 0
	upper := strings.ToUpper(string(key))
	for _, h := range registryHives {
		if strings.HasPrefix(upper, h[0]) {
			hive, prefixLen = h[1], len(h[0])
			break
		}
	}
	// 前缀不匹配:官方直接返回 0,不写 LET。
	if hive == "" {
		return StepContinue, diag.Diag{}
	}
	subkey := string(key[prefixLen:])
	if v.registryHost == nil {
		writeDefault()
		return StepContinue, diag.Diag{}
	}
	value, ok := v.registryHost.ReadValue(hive, subkey, name)
	if !ok {
		writeDefault()
		return StepContinue, diag.Diag{}
	}
	if ty != ElemStr {
		// 官方只对字符串目标写值(`0x44bf0a` 只判 type==3)。
		return StepContinue, diag.Diag{}
	}
	raw, isStr := value.(string)
	if !isStr {
		// DWORD 以 4 字节原始值写进同一缓冲,字符串目标按 C 串截断。
		if n, isInt := value.(int64); isInt {
			buf := []byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)}
			if nul := indexByte(buf, 0); nul >= 0 {
				buf = buf[:nul]
			}
			raw = string(buf)
		}
	}
	if d := v.store.WriteOwned(v.canonicalVar(target.Var), target.Indices, StrValue([]byte(raw))); d.Code != "" {
		return StepYield, d
	}
	return StepContinue, diag.Diag{}
}

func indexByte(b []byte, c byte) int {
	for i := range b {
		if b[i] == c {
			return i
		}
	}
	return -1
}

// --- VARINFO ---
//
// 查询项按**参数名**分派,绝不写死槽号:同一命令在 v494 与 0.495 之间整体移过位,
// 写死数字会让某一边静默落到错误分支。
//
// INT/FLT/STR and NO/NO2 are operands, not queries. Character-code
// queries are live only for their respective runtime/encoding routes.
func (v *Vm) opVarinfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	// set/target 用值 + has 标志（取地址会逃逸到堆）；flags 用定长数组
	// （VARINFO 的查询项来自 ysc 声明表，0..63 覆盖全部语料）。
	// 启动期有 15.5 万条 VARINFO，map/append 版本每条一次分配。
	var set, target LValue
	var hasSet, hasTarget bool
	var opSlot int = -1
	var flags [64]ArgValue
	var flagCount int
	inertStub := ""
	// The 0.481 UTF-8 localization looks up bitmap glyphs by packed UTF-8
	// bytes. The same parameter is unused in the original CP932 runtime. Gate
	// on the executing script's codec, like the reference (`script_text_codec`),
	// so a mixed table keeps CP932 scripts inert.
	utf8Active := v.scriptTextCodec(st.ScriptID) == format.CodecUTF8
	sjisActive := v.isCommercial5xx()

	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		slot := int(w.Rec.Kind)
		switch slot {
		case 0:
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			set, hasSet = lv, true
			continue
		case 1:
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			target, hasTarget = lv, true
			continue
		}
		val, d := v.evalWindow(st, w)
		if d.Code != "" {
			return StepYield, d
		}
		n, _ := val.AsInt()
		if flagCount < len(flags) {
			flags[flagCount] = ArgValue{Slot: slot, Value: val}
			flagCount++
		}
		name := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		sjisInert := name == "SJISCODE" && !sjisActive
		utf8Inert := name == "UTF8CODE" && !utf8Active
		isHelper := name == "INT" || name == "FLT" || name == "STR" || name == "NO" || name == "NO2" || sjisInert || utf8Inert
		if n != 0 && (sjisInert || utf8Inert) {
			inertStub = "VARINFO." + name
		}
		if opSlot < 0 && n != 0 && !isHelper {
			opSlot = int(w.Rec.Kind)
		}
	}

	if opSlot < 0 {
		if inertStub != "" {
			// 官方处理体对该槽零引用 ⇒ 按无操作对齐,只留一条 Info 痕迹。
			v.emitDiag(diag.WithDetail(diag.Info(diag.CodeCmdAlignedStub, diag.BoundaryScript),
				"%s: 官方处理体不读该槽,按无操作对齐(no-manual;REA)", inertStub))
			return StepContinue, diag.Diag{}
		}
		return StepContinue, diag.WithDetail(diag.Fatal(diag.CodeCmdSlot, diag.BoundaryScript),
			"VARINFO 无查询项(手册:至少给 TYPE/LENGTH/DIMNUM/DIMSIZE*)")
	}
	if !hasSet {
		return StepContinue, diag.WithDetail(diag.Fatal(diag.CodeCmdSlot, diag.BoundaryScript),
			"VARINFO 缺 SET(被查询变量)")
	}
	setVar := v.canonicalVar(set.Var)
	// 形状先查系统变量 ABI（与 Rust `var_shape` 一致），再落到脚本变量域。
	//
	// 为什么必须这样：`$55` 是系统字符串变量 `_PSTR`（不是未声明变量）。
	// 旧实现只看 store.Slot，VARINFO 对任何系统变量都报 undeclared；ERIS
	// 的角色名定义脚本（es_eris/script 73 pc222）因此判定「文字列変数番号
	// 不正」并弹出 8192 错误框，启动流程停在那里 —— 玩家看到的就是黑屏。
	var (
		shapeTy   ElemType
		shapeDims []int
		slot      *VarSlot
	)
	if setVar.ID < v.sysCount {
		decl, ok := v.sysvars.DeclOf(setVar.ID)
		if !ok {
			return StepContinue, diag.WithDetail(diag.Unimplemented(diag.CodeVarUndeclared, diag.BoundaryScript),
				"VARINFO 查询未声明变量 %s", setVar.Display())
		}
		switch decl.ValueType {
		case 2:
			shapeTy = ElemFloat
		case 3:
			shapeTy = ElemStr
		default:
			shapeTy = ElemInt
		}
		shapeDims = make([]int, len(decl.Dims))
		for i, d := range decl.Dims {
			shapeDims[i] = int(d)
		}
	} else {
		slot = v.store.Slot(setVar)
		if slot == nil {
			return StepContinue, diag.WithDetail(diag.Unimplemented(diag.CodeVarUndeclared, diag.BoundaryScript),
				"VARINFO 查询未声明变量 %s", setVar.Display())
		}
		shapeTy = slot.Ty
		shapeDims = slot.Dims
	}
	query := argNameOf(cmd.ParamNames, opSlot)

	result := Value{}
	switch {
	case query == "TYPE":
		switch shapeTy {
		case ElemInt:
			result = IntValue(1)
		case ElemFloat:
			result = IntValue(2)
		default:
			result = IntValue(3)
		}
	case query == "DIMNUM":
		result = IntValue(int64(len(shapeDims)))
	case strings.HasPrefix(query, "DIMSIZE"):
		suffix := strings.TrimPrefix(query, "DIMSIZE")
		k := 1
		if suffix != "" {
			n, err := strconv.Atoi(suffix)
			if err != nil {
				return StepContinue, diag.WithDetail(diag.Fatal(diag.CodeCmdSlot, diag.BoundaryScript),
					"VARINFO 参数名 `%s` 的维序号不可解析", query)
			}
			k = n
		}
		if k < 1 || k > len(shapeDims) {
			return StepContinue, diag.WithDetail(diag.Fatal(diag.CodeVarShape, diag.BoundaryScript),
				"VARINFO %s 超出维数 %d", query, len(shapeDims))
		}
		result = IntValue(int64(shapeDims[k-1]))
	case query == "LENGTH":
		idx := v.varinfoIndicesDims(&set, shapeDims)
		val, d := v.Read(setVar, idx)
		if d.Code != "" {
			return StepYield, d
		}
		if val.Kind != ValueStr {
			return StepContinue, diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
				"VARINFO LENGTH 需要字符串变量")
		}
		result = IntValue(int64(CharCountOf(val.Str, v.scriptTextCodec(st.ScriptID))))
	case query == "STRTYPE":
		// 首字符的字节宽度:单字节(半角)→ 1,前导字节(全角)→ 2。
		// 空串时官方首字节为 0 ⇒ 报错并返回 -1。
		idx := v.varinfoIndicesDims(&set, shapeDims)
		val, d := v.Read(setVar, idx)
		if d.Code != "" {
			return StepYield, d
		}
		if val.Kind != ValueStr {
			return StepContinue, diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
				"VARINFO STRTYPE 需要字符串变量")
		}
		if len(val.Str) == 0 {
			return StepContinue, diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
				"VARINFO STRTYPE: 字符串为空(官方处理体首字节为 0 时报错并返回 -1)")
		}
		if v.scriptTextCodec(st.ScriptID).IsLead(val.Str[0]) {
			result = IntValue(2)
		} else {
			result = IntValue(1)
		}
	case query == "UTF8CODE" && utf8Active:
		val, d := v.Read(setVar, v.varinfoIndicesDims(&set, shapeDims))
		if d.Code != "" {
			return StepContinue, d
		}
		if val.Kind != ValueStr {
			return StepContinue, diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
				"VARINFO UTF8CODE 需要字符串变量")
		}
		result = IntValue(utf8FirstCode(val.Str))
	case query == "SJISCODE" && sjisActive:
		val, d := v.Read(setVar, v.varinfoIndicesDims(&set, shapeDims))
		if d.Code != "" {
			return StepContinue, d
		}
		if val.Kind != ValueStr {
			return StepContinue, diag.WithDetail(diag.Fatal(diag.CodeVarType, diag.BoundaryScript),
				"VARINFO SJISCODE 需要字符串变量")
		}
		result = IntValue(sjisFirstCode(val.Str, v.scriptTextCodec(st.ScriptID)))
	case query == "STRFIRST" && v.isCommercial5xx():
		if slot == nil || shapeTy != ElemStr || len(shapeDims) != 1 {
			return StepContinue, diag.WithDetail(diag.Fatal(diag.CodeVarShape, diag.BoundaryScript),
				"VARINFO STRFIRST 需要字符串一维数组")
		}
		start, end := int64(0), int64(len(slot.Data)-1)
		for _, flag := range flags[:flagCount] {
			switch argNameOf(cmd.ParamNames, flag.Slot) {
			case "NO":
				start = max(flag.Value.Int, 0)
			case "NO2":
				end = min(max(flag.Value.Int, 0), end)
			}
		}
		best := int64(0)
		if start <= end {
			best = start
			for i := start + 1; i <= end; i++ {
				if lessASCIIInsensitive(slot.Data[i].Str, slot.Data[best].Str) {
					best = i
				}
			}
		}
		result = IntValue(best)
	case query == "SEARCH":
		// SEARCH 需要遍历实际数组单元；系统变量没有 store 槽，按未实现
		// 处理（ERIS 语料的 SEARCH 都作用在普通脚本数组上）。
		if slot == nil {
			return StepContinue, diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
				"VARINFO SEARCH 不支持系统变量 %s", setVar.Display())
		}
		need := v.arrayNeedle(&set, cmd.ParamNames, flags[:flagCount])
		if len(shapeDims) != 1 {
			return StepContinue, diag.WithDetail(diag.Fatal(diag.CodeVarShape, diag.BoundaryScript),
				"VARINFO SEARCH 只支持一维数组,目标 %d 维", len(shapeDims))
		}
		start := 0
		if noSlot := varinfoSlotOf(cmd.ParamNames, "NO"); noSlot >= 0 {
			for _, f := range flags[:flagCount] {
				if f.Slot == noSlot {
					start = int(f.Value.Int)
					break
				}
			}
		}
		if start < 0 {
			start = 0
		}
		found := int64(-1)
		if need != nil {
			capacity := ElementCount(shapeDims)
			if capacity < 1 {
				capacity = 1
			}
			for i := start; i < capacity && i < len(slot.Data); i++ {
				cell := slot.Data[i]
				if valueEqualsForSearch(cell, *need) {
					found = int64(i)
					break
				}
			}
		}
		result = IntValue(found)
	default:
		return StepContinue, diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
			"VARINFO 参数 `%s`(槽 %d)未实现(无手册页/无 REA 证据)", query, opSlot)
	}

	// FLT 目标要把整数结果转浮点:0.495 处理体逐分支核对,不把 FLT 重标成 INT。
	if result.Kind == ValueInt && hasTarget {
		if tslot := v.store.Slot(v.canonicalVar(target.Var)); tslot != nil && tslot.Ty == ElemFloat {
			result = FloatValue(float64(result.Int))
		}
	}
	if hasTarget {
		if d := v.WriteLValueOwned(target, result); d.Code != "" {
			return StepYield, d
		}
	}
	return StepContinue, diag.Diag{}
}

// utf8FirstCode preserves the UTF-8 byte representation used by font atlas
// tables. Invalid input contributes the first byte, not U+FFFD.
func utf8FirstCode(data []byte) int64 {
	if len(data) == 0 {
		return 0
	}
	_, width := format.CodecUTF8.NextChar(data, 0)
	code := int64(0)
	for _, b := range data[:max(width, 1)] {
		code = code<<8 | int64(b)
	}
	return code
}

func sjisFirstCode(data []byte, codec format.Codec) int64 {
	if len(data) == 0 {
		return 0
	}
	first := int64(data[0])
	if !codec.IsLead(data[0]) {
		return first
	}
	first <<= 8
	if len(data) >= 2 {
		first |= int64(data[1])
	}
	return first
}

func lessASCIIInsensitive(a, b []byte) bool {
	fold := func(c byte) byte {
		if c >= 'A' && c <= 'Z' {
			return c + ('a' - 'A')
		}
		return c
	}
	for i := range min(len(a), len(b)) {
		x, y := fold(a[i]), fold(b[i])
		if x != y {
			return x < y
		}
	}
	return len(a) < len(b)
}

// varinfoIndices 保留 SET 里写的下标(`$_PSTR(1)` 的 `(1)`);无下标才用 0 号元素。
func (v *Vm) varinfoIndices(set *LValue, slot *VarSlot) []int64 {
	return v.varinfoIndicesDims(set, slot.Dims)
}

// varinfoIndicesDims 与 varinfoIndices 相同，但维数来自形状（可能是系统
// 变量 ABI 的声明，不是 store 槽）。
func (v *Vm) varinfoIndicesDims(set *LValue, dims []int) []int64 {
	if len(set.Indices) > 0 {
		return set.Indices
	}
	return make([]int64, len(dims))
}

// arrayNeedle 取 SEARCH 的针值（手册例 5/6/7）。
//
// 针值参数名由**被搜索数组的声明类型**决定：STR 数组用 `STR=`、FLT 用 `FLT=`、
// INT 用 `INT=`（槽号随版本位移，只能按名取）。
func (v *Vm) arrayNeedle(set *LValue, names []string, flags []ArgValue) *Value {
	var want string
	if slot := v.store.Slot(v.canonicalVar(set.Var)); slot != nil {
		switch slot.Ty {
		case ElemStr:
			want = "STR"
		case ElemFloat:
			want = "FLT"
		default:
			want = "INT"
		}
	} else {
		return nil
	}
	slot := varinfoSlotOf(names, want)
	if slot < 0 {
		return nil
	}
	for i := range flags {
		if flags[i].Slot == slot {
			val := flags[i].Value
			return &val
		}
	}
	return nil
}

func varinfoSlotOf(names []string, want string) int {
	for i, n := range names {
		if n == want {
			return i
		}
	}
	return -1
}

func valueEqualsForSearch(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case ValueInt:
		return a.Int == b.Int
	case ValueFloat:
		return a.Float == b.Float
	case ValueStr:
		return string(a.Str) == string(b.Str)
	}
	return false
}

// --- YMV ---
//
// YMV 是引擎私有影片容器（帧序列 + XOR 解混淆）。内核只解析**容器头**（帧数/
// 宽高/fps/alpha），不解码帧像素 —— 解码与播放归宿主。这与「渲染交给宿主」
// 的总约定一致。

// opYmv 实现 YMV[ID, IDNO, FILE, FRAME]（引擎 0x458ee0）。
//
// 官方在命令内完成三件事：按 `ID[.IDNO]` 取层、FILE 存在时解析 YSMV 并把
// 影片结构挂到层、FRAME 存在时换帧。内核把容器解析留在 VM（它持数据源），
// 结果经图形域同步推给 gfx（SetMovieMeta + note_movie）；图层查找/帧钳位
// 归 gfx。**不写 LET**（YMV 不是查询命令）。
func (v *Vm) opYmv(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	args := v.evalArgWindows(st, cmd)
	params := cmd.ParamNames
	fileSlot := indexOfName(params, "FILE")
	if fileSlot >= 0 {
		var key []byte
		for i := range args {
			if args[i].Slot == fileSlot && args[i].Value.Kind == ValueStr && len(args[i].Value.Str) > 0 {
				key = append([]byte(nil), args[i].Value.Str...)
			}
		}
		if key != nil {
			if info, ok := v.resolveMovieMeta(key); ok {
				v.noteMovieMeta(key, info)
			} else {
				v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeMovieAsset, diag.BoundaryScript),
					"YMV 影片 `%s` 不可用(资产缺失或非 YSMV);图层保持原状", format.DecodeText(key)))
			}
		}
	}
	v.emit(&VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: cmd.Name, Domain: DomainMovie, Args: args})
	return StepContinue, diag.Diag{}
}

// noteMovieMeta 把影片元数据推给图形域（若宿主提供了接口）。
func (v *Vm) noteMovieMeta(key []byte, info MovieInfo) {
	host := v.gfxHost
	if host == nil {
		return
	}
	if nm, ok := host.(interface {
		NoteMovie(key []byte, info MovieInfo)
	}); ok {
		nm.NoteMovie(key, info)
	}
	if sm, ok := host.(interface {
		SetMovieMeta(key []byte, info MovieInfo)
	}); ok {
		sm.SetMovieMeta(key, info)
	}
}

// resolveMovieMeta 解析 YMV[FILE] 的影片元数据（只读容器头与三张表，不复制平面）。
//
// 候选序：原样 → 原字节 + ".ymv"（脚本两种写法都在语料里出现）。结果（含失败）
// 缓存，避免重复读 6 MB 包内文件。
func (v *Vm) resolveMovieMeta(key []byte) (MovieInfo, bool) {
	if v.movieInfo != nil && string(v.movieInfo.key) == string(key) && v.movieInfo.valid {
		return v.movieInfo.info, true
	}
	candidates := [][]byte{key}
	withExt := append(append([]byte(nil), key...), ".ymv"...)
	candidates = append(candidates, withExt)
	var found *MovieInfo
	for _, path := range candidates {
		raw, ok := v.openAssetBytes(path)
		if !ok {
			continue
		}
		ymv, d := format.ParseYmv(raw, "ymv")
		if d.Code != "" {
			// 找到文件但不是合法 YSMV：把解析诊断带出来（不再试扩展名）。
			v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeMovieAsset, diag.BoundaryScript),
				"`%s`:%s", format.DecodeText(path), d.Detail))
			break
		}
		ym := ymv.Info()
		info := MovieInfo{
			// 键必须是脚本给的 FILE 原字节（gfx 按该键查 movieMetas）。
			File:     append([]byte(nil), key...),
			Codec:    format.ProbeCodec(raw).OfficialCode(),
			Geometry: MovieGeometry{Width: int64(ym.Width), Height: int64(ym.Height), SARNum: 1, SARDen: 1},
			Frames:   ym.Frames,
			FPS:      float64(ym.Fps),
			HasAlpha: ym.HasAlpha,
		}
		found = &info
		break
	}
	if v.movieInfo == nil {
		v.movieInfo = &movieInfoCache{}
	}
	v.movieInfo.key = append([]byte(nil), key...)
	v.movieInfo.valid = found != nil
	if found != nil {
		v.movieInfo.info = *found
		return *found, true
	}
	return MovieInfo{}, false
}

// opYmvinfo 实现 YMVINFO（引擎 0x459b98）：按 `ID[.IDNO]` 取层的影片结构，
// NUM/SX/SY/FPS 写 LET；层或影片不存在时写 0（脚本用 `==0` 判「不是 YMV 层」）。
//
// 结果来自图形宿主（影片结构挂在层上）；无宿主时全 0。
func (v *Vm) opYmvinfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	args := v.evalArgWindows(st, cmd)
	params := cmd.ParamNames
	var target *LValue
	var flags []string
	var id []byte
	var idno *int64
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		pname := argNameOf(params, int(w.Rec.Kind))
		switch pname {
		case "LET":
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lv.Var = v.canonicalVar(lv.Var)
			target = &lv
		case "ID", "":
			if val, d := v.evalWindow(st, w); d.Code == "" && val.Kind == ValueStr {
				if id == nil {
					id = append([]byte(nil), val.Str...)
				}
			}
		case "IDNO", "NO":
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if n, ok := val.AsInt(); ok {
					nn := n
					idno = &nn
				}
			}
		default:
			flags = append(flags, pname)
		}
	}
	v.emit(&VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: cmd.Name, Domain: DomainMovie, Args: args})
	if target == nil {
		return StepContinue, diag.Diag{}
	}
	if len(id) > 0 && idno != nil {
		id = composeIDNo(id, *idno)
	}
	val := IntValue(0)
	if q, ok := v.gfxHost.(interface {
		QueryYMVInfo(id []byte, flags []string) (Value, diag.Diag)
	}); ok {
		if got, qd := q.QueryYMVInfo(id, flags); qd.Code == "" {
			val = got
		}
	}
	if d := v.WriteLValueOwned(*target, val); d.Code != "" {
		return StepYield, d
	}
	return StepContinue, diag.Diag{}
}

// movieInfoCache 是影片元信息的会话内缓存(同一资产不会变)。
type movieInfoCache struct {
	key   []byte
	info  MovieInfo
	valid bool
}
