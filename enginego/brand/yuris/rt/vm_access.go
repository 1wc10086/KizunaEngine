package rt

import "kizuna/enginego/brand/yuris/diag"

// VM 的左值读写入口：把变量域读写与系统变量读写收敛到一个地方。
//
// 变量域与系统变量的分界：读路径先查系统变量（命中即返回，不再查域），
// 写路径先查系统变量（命中即写回，不再查域）。两者都必须经过这里，
// 否则 SAVE/LOAD/DIALOG/TASKINFO 之类的引用型参数会绕过系统变量。

// ReadLValue 读左值（变量域 + 系统变量）。
func (v *Vm) ReadLValue(lv LValue) (Value, diag.Diag) {
	if val, handled, d := v.readSysVar(lv.Var, lv.Indices); handled {
		return val, d
	}
	return v.store.Read(lv.Var, lv.Indices)
}

// WriteLValue 写左值（变量域 + 系统变量）。
func (v *Vm) WriteLValue(lv LValue, value Value) diag.Diag {
	if handled, d := v.writeSysVar(lv.Var, lv.Indices, value); handled {
		return d
	}
	return v.store.Write(lv.Var, lv.Indices, value)
}

// ReadLValueBytes 读字符串左值（数值返回文本化表示，供 LETSTR）。
func (v *Vm) ReadLValueBytes(lv LValue) ([]byte, diag.Diag) {
	val, d := v.ReadLValue(lv)
	if d.Code != "" {
		return nil, d
	}
	if val.Kind == ValueStr {
		return val.Str, diag.Diag{}
	}
	return []byte(val.EventRepr()), diag.Diag{}
}

// WriteLValueOwned 写字符串左值（接管所有权，避免大字符串复制）。
func (v *Vm) WriteLValueOwned(lv LValue, value Value) diag.Diag {
	if handled, d := v.writeSysVar(lv.Var, lv.Indices, value); handled {
		return d
	}
	return v.store.WriteOwned(lv.Var, lv.Indices, value)
}

// WriteVarRef 写标量变量引用（无下标）。
func (v *Vm) WriteVarRef(r VarRef, value Value) diag.Diag {
	return v.WriteLValue(LValue{Var: r}, value)
}
