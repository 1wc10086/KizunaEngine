package rt

import (
	"kizuna/enginego/brand/yuris/diag"
)

// FONT / FONTINFO：文字样式写入与读回（对应 yu-gfx style_slots + query_fontinfo）。
//
// 引擎有 8 套样式槽：`FONT[BNO=n]` 切换当前槽，其余参数写当前槽。文本状态
// 只保存 `+0x20..+0x34` 子集（SX/SY/COLOR/COLOR2/ANTIALIASING/GRADATION/
// BOLD/DRAWMODE/BNO），保证 WORD/_ 追加时能按官方快照。
//
// 槽序来自工程 ysc（`BNO NO NAME ANTIALIASING COLOR COLOR2 GRADATION
// ROTATION DRAWMODE SX SY BOLD`）；`NO/NAME/ROTATION` 归字体对象。

// gfxText 取图形宿主的文本样式状态。
//
// 会话把 *GfxState 注入为 GraphicsHost；这里用类型断言拿 TextState，
// 而不是给 GraphicsHost 接口加方法：测试/无头宿主可以只实现查询面，
// 不该被迫实现整套文本绘制状态。
func (v *Vm) gfxText() *GfxTextState {
	if v.gfxHost == nil {
		return nil
	}
	if h, ok := v.gfxHost.(interface{ TextState() *GfxTextState }); ok {
		return h.TextState()
	}
	return nil
}

// applyFontArgs 把 FONT 参数写成文本状态子集 + 图形样式槽。
//
// `FONT[SX+=…]`/`[COLOR-=…]`：官方参数算子对当前状态做 `current + v`
// （`-=` 的值已在 composeWindowArg 取负）。
func (v *Vm) applyFontArgs(cmd *Cmd, args []ArgValue) {
	names := cmd.ParamNames
	for i := range args {
		a := args[i]
		name := argNameOf(names, a.Slot)
		if name == "" {
			continue
		}
		var ival int64
		if n, ok := a.Value.AsInt(); ok {
			ival = n
		}
		// BNO 是**样式槽选择器**（不是字体身份），先切槽。
		if name == "BNO" {
			if v.gfxText() != nil {
				v.gfxText().Slots.Select(int(ival))
			}
			v.text.ApplyFontParam("BNO", clampInt(ival, 0, 7))
			continue
		}
		// 相对赋值：对当前状态取 current + v。
		if a.Offset != nil {
			if cur, ok := v.text.FontParam(name); ok {
				if d, isInt := a.Offset.AsInt(); isInt {
					ival = cur + d
				}
			}
		}
		slots := v.gfxText()
		if slots != nil {
			v.applyFontToSlot(slots, name, a)
		}
		// 文本状态子集（逐字符快照来源）。`SIZE` 是 0.2xx 的 SX/SY 旧名：
		// ApplyFontParam 不认 SIZE，这里映射成两维。
		// COLOR 按官方 clamp 后再喂（text_layer.go 的 ApplyFontParam 只做位掩码，
		// 负值会变成 0xFFFFFF；这里先钳到 0..0xFFFFFF）。
		switch name {
		case "SIZE":
			v.text.ApplyFontParam("SX", ival)
			v.text.ApplyFontParam("SY", ival)
		case "COLOR":
			v.text.ApplyFontParam("COLOR", int64(clampColor(ival)))
		case "COLOR2":
			// 负值是"未给 COLOR2"哨兵：文本状态里用 0 表示纯色（与 gfx nil 等价）。
			if ival < 0 {
				v.text.ApplyFontParam("COLOR2", 0)
			} else {
				v.text.ApplyFontParam("COLOR2", int64(clampColor(ival)))
			}
		default:
			v.text.ApplyFontParam(name, ival)
		}
	}
}

// applyFontToSlot 把 FONT 参数写进图形样式槽（gfx 侧呈现用）。
func (v *Vm) applyFontToSlot(gfx *GfxTextState, name string, a ArgValue) {
	style := gfx.Slots.Active()
	switch name {
	case "NAME":
		if a.Value.Kind == ValueStr {
			style.Name = append([]byte(nil), a.Value.Str...)
			// 名字槽一旦出现就覆盖全局字体索引 ⇒ 同时清 FontNo。
			style.FontNo = nil
		}
	case "NO":
		if n, ok := a.Value.AsInt(); ok {
			x := n
			style.FontNo = &x
		}
	case "COLOR":
		if n, ok := a.Value.AsInt(); ok {
			style.Color = clampColor(n)
		}
	case "COLOR2":
		if n, ok := a.Value.AsInt(); ok {
			// COLOR2 负值是「未给 COLOR2」的哨兵（纯色、不做渐变），必须在
			// clamp 之前判定（否则 -1 会落成纯黑，描边/影子被画成蓝→黑渐变）。
			if n < 0 {
				style.Color2 = nil
			} else {
				c := clampColor(n)
				style.Color2 = &c
			}
		}
	case "SX":
		if n, ok := a.Value.AsInt(); ok {
			style.SizeX = clampInt(n, 0, 0x100)
		}
	case "SY":
		if n, ok := a.Value.AsInt(); ok {
			style.SizeY = clampInt(n, 0, 0x100)
		}
	case "SIZE":
		// 0.2xx 的 FONT[SIZE=n] = 0.4xx+ 的 SX/SY（方形字号，两维同写）。
		if n, ok := a.Value.AsInt(); ok {
			c := clampInt(n, 0, 0x100)
			style.SizeX = c
			style.SizeY = c
		}
	case "BOLD":
		if n, ok := a.Value.AsInt(); ok {
			style.Bold = n != 0
		}
	case "ANTIALIASING", "AA":
		if n, ok := a.Value.AsInt(); ok {
			style.Antialias = n != 0
		}
	case "DRAWMODE":
		if n, ok := a.Value.AsInt(); ok {
			style.DrawMode = clampInt(n, 0, 1)
		}
	case "GRADATION":
		if n, ok := a.Value.AsInt(); ok {
			style.Gradation = clampInt(n, 0, 8)
		}
	case "ROTATION":
		if n, ok := a.Value.AsInt(); ok {
			style.Rotation = clampInt(n, 0, 8)
		}
	case "SPACING", "LINESPACING":
		if n, ok := a.Value.AsInt(); ok {
			x := n
			style.LineSpacing = &x
		}
	}
}

// clampColor 是引擎 FONT 的 COLOR clamp（REA 0x444620..0x44464a：负值 → 0、
// 超过 0xFFFFFF → 0xFFFFFF；**不是位掩码**，与旧实现 `&0xFFFFFF` 不同）。
func clampColor(n int64) uint32 {
	if n < 0 {
		return 0
	}
	if n > 0xFFFFFF {
		return 0xFFFFFF
	}
	return uint32(n)
}

func clampInt(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// opFont 是 FONT 命令的独立入口（域分派也会走 applyFontArgs；保留此函数供
// 直接分派与测试）。文本状态同步在 applyFontArgs 内完成。
func (v *Vm) opFont(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	args := v.evalArgWindows(st, cmd)
	v.applyFontArgs(cmd, args)
	v.emit(&VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: "FONT", Domain: DomainGraphics, Args: args})
	return StepContinue, diag.Diag{}
}

// opFontinfo 实现 FONTINFO（手册 font/fontinfo.html；yu-gfx query_fontinfo）。
//
// 查询判据是**参数是否出现**；出现多个时按单旗标（`single_flag` 取第一个）。
// LET 目标写回对应字段；NAME 用 NO 选字体清单项（1 基，越界 = 空串）。
func (v *Vm) opFontinfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	names := cmd.ParamNames
	var target *LValue
	flags := map[string]bool{}
	var no *int64
	var args []ArgValue
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(names, int(w.Rec.Kind))
		val, d := v.evalWindow(st, w)
		if d.Code != "" {
			return StepYield, d
		}
		args = append(args, ArgValue{Slot: int(w.Rec.Kind), Value: val})
		switch name {
		case "LET":
			lv, ld := v.evalLvalueWindow(st, w)
			if ld.Code != "" {
				return StepYield, ld
			}
			lv.Var = v.canonicalVar(lv.Var)
			target = &lv
		case "NO":
			if n, ok := val.AsInt(); ok {
				nn := n
				no = &nn
			}
		default:
			if truthyFloat(val) {
				flags[name] = true
			}
		}
	}
	v.emit(&VmEvent{Kind: EventDomainCall, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC,
		Name: "FONTINFO", Domain: DomainGraphics, Args: args})
	if target == nil {
		return StepContinue, diag.Diag{}
	}
	// 单旗标：按查询字段序取第一个出现的。
	order := []string{"COLOR", "COLOR2", "SX", "SY", "SIZE", "BOLD", "ANTIALIASING",
		"DRAWMODE", "GRADATION", "ROTATION", "NAME", "NUM", "LANG", "PITCH"}
	flag := ""
	for _, f := range order {
		if flags[f] {
			flag = f
			break
		}
	}
	if flag == "" {
		return StepContinue, diag.WithDetail(diag.Unimplemented(diag.CodeCmdUnimplemented, diag.BoundaryScript),
			"FONTINFO 未给出查询字段")
	}
	if flag == "NUM" || flag == "NAME" || flag == "LANG" {
		v.loadFontCatalog()
	}
	style := DefaultTextStyle()
	if gfx := v.gfxText(); gfx != nil {
		style = *gfx.Slots.Active()
	} else {
		// 无图形域宿主：用文本状态的 Font 子集合成样式。
		style.Color = v.text.Font.Color
		style.SizeX = int64(v.text.Font.SX)
		style.SizeY = int64(v.text.Font.SY)
		if v.text.Font.Color2 != 0 {
			c := v.text.Font.Color2
			style.Color2 = &c
		}
		style.Bold = v.text.Font.Bold != 0
		style.Antialias = v.text.Font.Antialias != 0
		style.DrawMode = int64(v.text.Font.DrawMode)
		style.Gradation = int64(v.text.Font.Gradation)
	}
	var out Value
	switch flag {
	case "COLOR":
		out = IntValue(int64(style.Color))
	case "COLOR2":
		// 内部 nil（纯色）对应官方字段值 **-1**（原样返回，脚本据此还原）。
		if style.Color2 == nil {
			out = IntValue(-1)
		} else {
			out = IntValue(int64(*style.Color2))
		}
	case "SX":
		out = IntValue(style.SizeX)
	case "SY":
		out = IntValue(style.SizeY)
	case "SIZE":
		// 0.2xx 的 SIZE = SX/SY 旧名（单值方形字号），读回 size_y。
		out = IntValue(style.SizeY)
	case "BOLD":
		out = boolInt(style.Bold)
	case "ANTIALIASING":
		out = boolInt(style.Antialias)
	case "DRAWMODE":
		out = IntValue(style.DrawMode)
	case "GRADATION":
		out = IntValue(style.Gradation)
	case "ROTATION":
		out = IntValue(style.Rotation)
	case "NAME":
		// NO 选中清单项（1 基）；越界 = 空串（枚举失败即空，不报错）。
		//
		// 未给 NO 时不能直接返回空：官方在「脚本没设字体名」或「设的是引擎
		// 默认 family」时回答**实际渲染用的宿主默认字体名**（REA 与参考
		// state.rs:2719-2737 的 font_default_name 回落）。直接返回空串会让
		// 游戏字体设置页的"当前字体"显示为空白，且脚本据此判空时会走错分支
		// （例如"未设置就套用默认"的自动纠正逻辑永远不触发）。
		var fam []byte
		if no != nil && *no >= 1 {
			idx := int(*no) - 1
			if idx < len(v.fontFamilies) {
				fam = v.fontFamilies[idx]
			}
		} else if style.Name != nil && len(style.Name) > 0 &&
			!fontFamilyEqualToAny(style.Name, v.fontEngineFamilies) {
			// 脚本显式设了非引擎默认的 family：回答它本身。
			fam = style.Name
		} else if v.fontDefaultName != nil {
			// 未设置 / 设的是引擎默认 family：回答宿主默认字体名。
			fam = v.fontDefaultName
		} else if style.Name != nil {
			fam = style.Name
		}
		out = StrValue(append([]byte(nil), fam...))
	case "NUM":
		out = IntValue(int64(len(v.fontFamilies)))
	case "LANG", "PITCH":
		out = IntValue(0)
	}
	if d := v.WriteLValueOwned(*target, out); d.Code != "" {
		return StepYield, d
	}
	return StepContinue, diag.Diag{}
}

// fontFamilyEqualToAny 报告 name 是否（大小写不敏感地）等于清单里任一项。
//
// 用逐字节比较而非 strings.EqualFold：字体名可能含 CP932 双字节字符，
// 逐字节折小写会改坏尾字节落在 ASCII 大写区的汉字（VARACT 已踩过同类事故）。
func fontFamilyEqualToAny(name []byte, list [][]byte) bool {
	for _, f := range list {
		if len(f) != len(name) {
			continue
		}
		same := true
		for i := range name {
			a, b := name[i], f[i]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				same = false
				break
			}
		}
		if same {
			return true
		}
	}
	return false
}
