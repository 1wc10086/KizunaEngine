package rt

import (
	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/vfs"
)

func isCommercial5xx(version uint32) bool { return version >= 500 && version <= 555 }

func (v *Vm) isCommercial5xx() bool { return isCommercial5xx(v.tables.Boot.Yscm.Version) }

// CommercialSaveImageLayout 给出该版本应注入存档宿主的图像块布局
// （参考 `SemanticProfile::save_image`）。
//
// 只有**精确 0.555** 取证了 A=1680/+0x88；0.500 官方存档（195 块）没有
// DNO=3 缩略图块，按 1680 落盘会与官方产物不同形 ⇒ 0.500/554 返回 nil，
// 让存档宿主继续按容器版本档案（`ContainerProfile`）。556/600 无样本，也
// 返回 nil。调用方（引擎装配/会话）在拿到非 nil 时调用
// `SaveState.SetImageLayoutOverride`；rt 不在装配期持有存档状态机，故提供
// 这个纯函数作为单一判据，避免第二份版本比较。
func CommercialSaveImageLayout(version uint32) *ImageLayout {
	if version != 555 {
		return nil
	}
	l := LayoutV555
	return &l
}

// prepareCommercialDeclarations follows the 5xx loader: a jump can target a
// label beyond an ordinary INT/STR or one of the S_* declarations. Seed the
// slots before execution, keeping existing values from other scripts or saves.
func (v *Vm) prepareCommercialDeclarations(scriptID uint32, script *ScriptFile) {
	if !v.isCommercial5xx() || v.store == nil {
		return
	}
	var st ExecState
	st.ScriptID = scriptID
	for pc, group := range script.Groups {
		decl := v.tables.Boot.Yscm.Command(int(group.Opcode))
		if decl == nil {
			continue
		}
		var ty ElemType
		switch decl.Name {
		case "INT", "S_INT":
			ty = ElemInt
		case "FLT", "S_FLT":
			ty = ElemFloat
		case "STR", "S_STR":
			ty = ElemStr
		default:
			continue
		}
		cmd, d := v.fillCmd(scriptID, uint32(pc))
		if d.Code != "" {
			v.noteCommercialRead(d)
			continue
		}
		if cmd == nil || len(cmd.Windows) == 0 {
			continue
		}
		st.PC = uint32(pc)
		lv, d := v.evalLvalueWindow(&st, &cmd.Windows[0])
		if d.Code != "" {
			v.noteCommercialRead(d)
			continue
		}
		lv.Var = v.canonicalVar(lv.Var)
		if v.store.IsDeclared(lv.Var) {
			continue
		}
		dims := make([]int, len(lv.Indices))
		const maxVariableDimension = 1 << 26
		for i, n := range lv.Indices {
			dims[i] = int(min(max(n, 0), maxVariableDimension))
		}
		init := ty.DefaultValue()
		if len(cmd.Windows) > 1 && len(cmd.Windows[1].Payload) != 0 {
			if val, d := v.evalWindow(&st, &cmd.Windows[1]); d.Code == "" {
				init = val
			} else {
				v.noteCommercialRead(d)
			}
		}
		v.store.Declare(lv.Var, ty, dims, init)
	}
}

// The legacy ABI gives these two accessors no usable behavior; only the 5xx
// runtime interprets their first index as a variable slot. A failed lookup in
// the valid shape is a zero/empty result, not the failure of the whole task.
func (v *Vm) readCommercialSlot(name string, indices []int64) (Value, diag.Diag) {
	want := ElemInt
	space := SpaceAt
	if name == "_STR" {
		want, space = ElemStr, SpaceDollar
	}
	zero := want.DefaultValue()
	if len(indices) > 2 {
		return zero, diag.WithDetail(diag.Unimplemented(diag.CodeSysvarUnimpl, diag.BoundaryScript),
			"%s 需要槽号和可选的元素下标，收到 %d 个下标", name, len(indices))
	}
	if len(indices) == 0 || indices[0] < 0 || indices[0] > 0xffff {
		return zero, diag.Diag{}
	}
	ref := VarRef{Space: space, ID: uint16(indices[0])}
	var index int64
	if len(indices) == 2 {
		index = indices[1]
	}
	elements := []int64{index}
	if want == ElemStr && v.isSysVarID(ref.ID) && ref.ID < 1000 {
		// Only these string-valued getters are addressable. Exclude _STR
		// itself so a malformed macro cannot recurse through the accessor.
		switch v.sysVarName(ref.ID) {
		case "_ARGV", "_DROPFILE", "_PSTR", "_RSTR", "_TSTR", "_CHR",
			"_SYSTEM_PATH", "_SAVE_PATH", "_APPDATA_PATH", "_PERSONAL_PATH", "_PROJECT_PATH", "_TEXT", "_TEXT_FLAG":
			val, _, d := v.readSysVar(ref, elements)
			if d.Code == "" && val.Kind == ValueStr {
				return val, diag.Diag{}
			}
			v.noteCommercialRead(d)
		}
		return zero, diag.Diag{}
	}
	if v.store == nil {
		return zero, diag.Diag{}
	}
	slot := v.store.Slot(ref)
	if slot == nil {
		return zero, diag.Diag{}
	}
	if slot.IsScalar() {
		if index != 0 {
			return zero, diag.Diag{}
		}
		elements = nil
	}
	val, d := v.store.Read(ref, elements)
	if d.Code != "" {
		v.noteCommercialRead(d)
		return zero, diag.Diag{}
	}
	if want == ElemInt && val.Kind != ValueStr {
		return val.integerOperand(), diag.Diag{}
	}
	if want == ElemStr && val.Kind == ValueStr {
		return val, diag.Diag{}
	}
	return zero, diag.Diag{}
}

func (v *Vm) noteCommercialRead(d diag.Diag) {
	if d.Code != "" {
		if d.Severity == diag.SeverityFatal {
			d.Severity = diag.SeverityRecoverable
		}
		v.emitDiag(d)
	}
}

// applySystemScreen updates the VM-visible screen before the next command
// reads _SCREEN_SIZE_X/Y. The reference also leaves backbuffer changes to the
// host (DIV-RT-079). Reuse the domain arguments rather than evaluate twice.
func (v *Vm) applySystemScreen(args []ArgValue, names []string) {
	if !v.isCommercial5xx() {
		return
	}
	var sx, sy int64
	for _, a := range args {
		n, _ := a.Value.AsInt()
		switch argNameOf(names, a.Slot) {
		case "SX":
			sx = n
		case "SY":
			sy = n
		}
	}
	if sx <= 0 || sy <= 0 || sx > 1<<32-1 || sy > 1<<32-1 {
		return
	}
	width, height := uint32(sx), uint32(sy)
	if v.screen[0] == width && v.screen[1] == height {
		return
	}
	v.screen = [2]uint32{width, height}
	v.emitDiag(diag.WithDetail(
		diag.New("rt.system.trace", diag.SeverityVerbose, diag.BoundaryScript),
		"SYSTEM[SX=%d SY=%d]:引擎屏幕尺寸已更新(后缓冲重建归宿主)", width, height))
}

// setDropFiles preserves the archive and overlay enumeration order: a
// scenario's file number is serialized into saves, so sorting changes it.
func (v *Vm) setDropFiles(prefix []byte) {
	v.dropFiles = nil
	if len(prefix) == 0 || v.src == nil {
		return
	}
	key, d := vfs.NewLookupKey(prefix, v.NameCodec())
	if d.Code != "" {
		return
	}
	entries, d := v.src.List(key)
	if d.Code != "" {
		return
	}
	const maxDropFiles = 0x2000
	v.dropFiles = make([]string, 0, min(len(entries), maxDropFiles))
	for _, e := range entries {
		if e.Kind == vfs.EntryFile {
			v.dropFiles = append(v.dropFiles, e.Name)
			if len(v.dropFiles) == maxDropFiles {
				break
			}
		}
	}
}
