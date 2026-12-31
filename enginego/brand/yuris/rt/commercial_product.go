package rt

import (
	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// PRODUCT is a commercial command family: the operation and argument slots
// come from the project's YSCM, not from hard-coded command numbers.
func (v *Vm) opCommercialProduct(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	var target LValue
	var hasTarget, hasOperation bool
	var operation int64
	var pstr, pstr2 []byte
	var pint [3]int64
	var haveInt [3]bool
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		if name == "LET" {
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepContinue, d
			}
			target, hasTarget = lv, true
			continue
		}
		val, d := v.evalWindow(st, w)
		if d.Code != "" {
			v.noteCommercialRead(d)
			continue
		}
		switch name {
		case "COM":
			operation, hasOperation = val.AsInt()
		case "PINT", "PINT2", "PINT3":
			n := 0
			if len(name) == 5 {
				n = int(name[4] - '1')
			}
			pint[n], haveInt[n] = val.AsInt()
		case "PSTR", "PSTR2":
			if val.Kind != ValueStr {
				v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeVarType, diag.BoundaryScript),
					"PRODUCT[%s] 需要字符串", name))
				continue
			}
			if name == "PSTR" {
				pstr = val.Str
			} else {
				pstr2 = val.Str
			}
		}
	}
	if !hasOperation {
		return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript), "PRODUCT 缺 COM")
	}
	write := func(n int64) (StepOutcome, diag.Diag) {
		if hasTarget {
			return StepContinue, v.WriteLValue(target, IntValue(n))
		}
		return StepContinue, diag.Diag{}
	}
	switch operation {
	case 1, 3:
		if !hasTarget || len(target.Indices) == 0 {
			return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
				"PRODUCT[COM=%d] 需要 LET 数组元素", operation)
		}
		slot := v.store.Slot(target.Var)
		if slot == nil || slot.Ty == ElemStr {
			return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeVarType, diag.BoundaryScript),
				"PRODUCT[COM=%d] 的 LET 不是数值数组元素", operation)
		}
		if operation == 1 {
			return write(502)
		}
		return write(0)
	case 12:
		if d := v.copyCommercialSave(pstr, pstr2); d.Code != "" {
			return StepContinue, d
		}
	case 21, 24:
		v.setDropFiles(pstr)
	case 22:
		return write(v.writeScenarioTokens(pstr, pint))
	case 23:
		count := v.lastScenarioLines
		if haveInt[0] && haveInt[1] {
			if n, ok := v.writeScenarioLengths(pint[0], pint[1]); ok {
				count = n
			}
		}
		return write(int64(count))
	case 29:
		return write(0)
	case 34:
		// Match the host snapshot, not a live clock or filesystem syscall in
		// the VM. An unavailable or out-of-range capacity has value zero.
		free := v.diskFreeBytes
		if free > uint64(1<<63-1) {
			free = 0
		}
		return write(int64(free))
	case 51, 52, 80, 81, 100, 110:
		v.reportProductOnce(operation, diag.Info(diag.CodeCmdAlignedStub, diag.BoundaryScript),
			"调试日志、渲染后端和窗口生命周期由宿主管理")
	case 120:
		v.reportProductOnce(operation, diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
			"不执行游戏指定的外部程序")
	case 26, 33, 36, 37, 38, 10201, 10205, 21000, 21031, 0x2776, 0x2777, 0x2778, 0x2779:
		v.reportProductOnce(operation, diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
			"参考内核尚未实现此文件、对话框或注册表分支；不猜测 LET 结果")
	case 90, 1001, 20011, 20012, 20013, 20014:
		// Verified empty handlers have no diagnostic and do not write LET.
	default:
		v.reportProductOnce(operation, diag.Info(diag.CodeCmdAlignedStub, diag.BoundaryScript),
			"未知分支按参考实现不执行、不改 LET")
	}
	return StepContinue, diag.Diag{}
}

func (v *Vm) reportProductOnce(operation int64, d diag.Diag, detail string) {
	if v.productReported == nil {
		v.productReported = make(map[int64]struct{})
	}
	if _, seen := v.productReported[operation]; seen || len(v.productReported) >= 64 {
		return
	}
	v.productReported[operation] = struct{}{}
	v.emitDiag(diag.WithDetail(d, "PRODUCT[COM=%d] %s", operation, detail))
}

func (v *Vm) copyCommercialSave(from, to []byte) diag.Diag {
	if len(from) == 0 || len(to) == 0 {
		return diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript), "PRODUCT[COM=12] 需要源与目标")
	}
	table := &v.tables.Boot.Yscm
	decl := table.Command(table.IndexOf("FILEACT"))
	if decl == nil {
		return diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript), "PRODUCT[COM=12] 工程命令表无 FILEACT")
	}
	var args [3]ArgValue
	var found [3]bool
	for i, p := range decl.Params {
		var index int
		var value Value
		switch p.Name {
		case "FILE":
			index, value = 0, StrValue(from)
		case "FILE2":
			index, value = 1, StrValue(to)
		case "COPY":
			index, value = 2, IntValue(1)
		default:
			continue
		}
		found[index] = true
		args[index] = ArgValue{Slot: i, Value: value}
	}
	if !found[0] || !found[1] || !found[2] {
		return diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript), "PRODUCT[COM=12] 缺少 FILEACT 复制参数")
	}
	// Reuse the same save host and root confinement as a script FILEACT.
	ev := VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: v.currentScript(),
		Name: "FILEACT", Domain: DomainFile, Args: args[:]}
	v.emit(&ev)
	v.FeedSaveHost(&ev)
	return diag.Diag{}
}

func (v *Vm) scenarioArray(id int64, ty ElemType) (VarRef, *VarSlot) {
	if id < 0 || id > 0xffff {
		return VarRef{}, nil
	}
	ref := VarRef{ID: uint16(id), Space: SpaceAt}
	if ty == ElemStr {
		ref.Space = SpaceDollar
	}
	slot := v.store.Slot(ref)
	if slot == nil || slot.Ty != ty || len(slot.Dims) != 1 {
		return ref, nil
	}
	return ref, slot
}

func (v *Vm) writeScenarioLengths(intID, strID int64) (int, bool) {
	_, text := v.scenarioArray(strID, ElemStr)
	ref, lengths := v.scenarioArray(intID, ElemInt)
	if text == nil || lengths == nil {
		return 0, false
	}
	for i := range min(len(text.Data), len(lengths.Data)) {
		data := text.Data[i].Str
		n := len(data)
		for j, c := range data {
			if c == 0 {
				n = j
				break
			}
		}
		if n == 0 {
			return i, true
		}
		if d := v.store.Write(ref, []int64{int64(i)}, IntValue(int64(n))); d.Code != "" {
			v.noteCommercialRead(d)
			return i, true
		}
	}
	return min(len(text.Data), len(lengths.Data)), true
}

// writeScenarioTokens locates the paired output arrays before publishing the
// token count, preserving the lexer state across adjacent lines.
func (v *Vm) writeScenarioTokens(line []byte, args [3]int64) int64 {
	tokens := format.TokenizeScenarioLineStateful(line, v.codec, &v.scenarioLexer)
	strRef, intRef, ok := v.scenarioTokenArrays(args)
	if !ok {
		if !v.scenarioMissingArrays {
			v.scenarioMissingArrays = true
			v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeVarShape, diag.BoundaryScript),
				"PRODUCT[COM=22] 未定位到剧本 token 的 STR/INT 数组"))
		}
		return int64(len(tokens))
	}
	stringsSlot := v.store.Slot(strRef)
	codesSlot := v.store.Slot(intRef)
	if len(tokens) > min(len(stringsSlot.Data), len(codesSlot.Data)) {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeVarShape, diag.BoundaryScript),
			"PRODUCT[COM=22] 的 %d 个 token 超出输出数组容量", len(tokens)))
	}
	for i, token := range tokens {
		index := []int64{int64(i)}
		if i < len(stringsSlot.Data) {
			if d := v.store.WriteOwned(strRef, index, StrValue(token.Text)); d.Code != "" {
				v.noteCommercialRead(d)
				break
			}
		}
		if i < len(codesSlot.Data) {
			if d := v.store.Write(intRef, index, IntValue(token.Code)); d.Code != "" {
				v.noteCommercialRead(d)
				break
			}
		}
	}
	return int64(len(tokens))
}

func (v *Vm) scenarioTokenArrays(args [3]int64) (VarRef, VarRef, bool) {
	type pair struct{ str, num VarRef }
	ensure := func(id int64, ty ElemType, require1024 bool) (VarRef, bool) {
		ref, slot := v.scenarioArray(id, ty)
		if slot != nil {
			return ref, !require1024 || slot.Dims[0] == 1024
		}
		if id < 0 || id > 0xffff || v.store.IsDeclared(ref) || v.isSysVarID(ref.ID) {
			return ref, false
		}
		// The runtime may enter before these variables' source scripts. Their
		// compile-time shapes are still available in YSVR.
		for _, rec := range v.tables.Boot.Vars.Records {
			if rec.VarID == ref.ID && rec.ValueType == byte(ty) && len(rec.Dims) == 1 &&
				rec.Dims[0] != 0 && rec.Dims[0] <= 1<<20 && (!require1024 || rec.Dims[0] == 1024) {
				v.store.DeclareIfAbsent(ref, ty, []int{int(rec.Dims[0])}, ty.DefaultValue())
				return ref, true
			}
		}
		return ref, false
	}
	// Use the explicit argument slots when they identify the arrays. Only
	// fall back to the layouts documented for older commercial binaries.
	if str, ok := ensure(args[1], ElemStr, false); ok {
		if num, ok := ensure(args[2], ElemInt, false); ok {
			return str, num, true
		}
	}
	if args[0] >= 0 && args[0] <= 0xffff {
		for _, id := range []int64{args[0], args[0] - 4} {
			if str, ok := ensure(id, ElemStr, true); ok {
				for _, delta := range []int64{1, 4, 5} {
					if num, ok := ensure(id+delta, ElemInt, true); ok {
						return str, num, true
					}
				}
			}
		}
	}
	// Last resort: accept a unique adjacent STR[1024], INT[1024] pair.
	// An ambiguous project must not have some other array overwritten.
	var match pair
	found := false
	records := v.tables.Boot.Vars.Records
	for i := 1; i < len(records); i++ {
		a, b := &records[i-1], &records[i]
		if a.ValueType != byte(ElemStr) || b.ValueType != byte(ElemInt) ||
			len(a.Dims) != 1 || a.Dims[0] != 1024 || len(b.Dims) != 1 || b.Dims[0] != 1024 ||
			v.isSysVarID(a.VarID) || v.isSysVarID(b.VarID) {
			continue
		}
		p := pair{VarRef{Space: SpaceDollar, ID: a.VarID}, VarRef{Space: SpaceAt, ID: b.VarID}}
		if found && match != p {
			return VarRef{}, VarRef{}, false
		}
		match, found = p, true
	}
	if found {
		str, strOK := ensure(int64(match.str.ID), ElemStr, true)
		num, numOK := ensure(int64(match.num.ID), ElemInt, true)
		return str, num, strOK && numOK
	}
	return VarRef{}, VarRef{}, false
}
