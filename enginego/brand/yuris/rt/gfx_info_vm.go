package rt

import (
	"kizuna/enginego/brand/yuris/diag"
)

// INFO 类命令的运行核接线（CGINFO / WINDOWINFO）。
//
// 语义实现在 gfx_info.go（GfxState 查询）；这里只做「脚本命令 → 宿主查询 →
// 写回 LET」的搬运。放在独立文件里是为了不把 VM 依赖混进图形状态机。

// opCginfo 实现 CGINFO 命令（内核语义：读图层状态写回 LET）。
func (v *Vm) opCginfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	id, flags := v.infoArgs(st, cmd)
	target, ok, d := v.lvalueNamed(st, cmd, "LET")
	if d.Code != "" {
		return StepYield, d
	}
	if !ok || target == nil {
		return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript), "CGINFO 缺 LET")
	}
	// COLOR/ONMOUSE* 的显式坐标来自 SET/SET2（同一命令的两个数值窗口）。
	if st2, ok := v.queryGraphics().(interface {
		SetCginfoCoords(set, set2 *int64)
	}); ok {
		set, set2 := v.cginfoCoords(st, cmd)
		st2.SetCginfoCoords(set, set2)
	}
	val, qd := v.queryGraphics().QueryCGInfo(id, flags)
	// SX/SY（以及依赖尺寸的 COLOR/ONMOUSE*）在宿主报「尺寸未注入」时，
	// 由 VM 解析图像头回填后重试一次。ERIS 的按钮热区就靠这条查询取尺寸：
	// 不补这条链路则所有 `@BT.SX/SY` 恒 0，按钮命中退化成点（全点不动）。
	if qd.Code != "" {
		if fv, fd, ok := v.queryAssetSizeFallback(id, flags); ok {
			val, qd = fv, fd
		}
	}
	if qd.Code != "" {
		v.emitDiag(qd)
	}
	if d := v.WriteLValue(*target, val); d.Code != "" {
		return StepYield, d
	}
	return StepContinue, diag.Diag{}
}

// cginfoCoords 取 CGINFO 的 SET/SET2（像素查询的显式坐标）。
func (v *Vm) cginfoCoords(st *ExecState, cmd *Cmd) (*int64, *int64) {
	var set, set2 *int64
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		switch argNameOf(cmd.ParamNames, int(w.Rec.Kind)) {
		case "SET":
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if n, ok := val.AsInt(); ok {
					set = &n
				}
			}
		case "SET2":
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if n, ok := val.AsInt(); ok {
					set2 = &n
				}
			}
		}
	}
	return set, set2
}

// opWindowinfo 实现 WINDOWINFO 命令。
func (v *Vm) opWindowinfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	no, _, flags := v.windowInfoArgs(st, cmd)
	target, ok, d := v.lvalueNamed(st, cmd, "LET")
	if d.Code != "" {
		return StepYield, d
	}
	if !ok || target == nil {
		return StepContinue, diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript), "WINDOWINFO 缺 LET")
	}
	var val Value
	var qd diag.Diag
	if wh, ok := v.queryGraphics().(interface {
		QueryWindowInfoFor(no int64, flags []string) (Value, diag.Diag)
	}); ok {
		val, qd = wh.QueryWindowInfoFor(no, flags)
	} else {
		val, qd = v.queryGraphics().QueryWindowInfo(flags)
	}
	if qd.Code != "" {
		v.emitDiag(qd)
	}
	if d := v.WriteLValue(*target, val); d.Code != "" {
		return StepYield, d
	}
	return StepContinue, diag.Diag{}
}

// windowInfoArgs 取 WINDOWINFO 的 NO 与查询字段名（按参数名解析）。
func (v *Vm) windowInfoArgs(st *ExecState, cmd *Cmd) (int64, []byte, []string) {
	var no int64
	var flags []string
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		switch name {
		case "NO":
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if n, ok := val.AsInt(); ok {
					no = n
				}
			}
		case "LET":
			// 目标,不是查询项
		default:
			flags = append(flags, name)
		}
	}
	return no, nil, flags
}

// infoArgs 取 INFO 类命令的 ID 与查询字段名（按参数名解析）。
//
// `IDNO`（0.2xx 表里叫 `NO`）是图层号的十进制后缀，与 CG 同构拼成 `ID.N`
// （点分隔，DIV-GFX-027）。`LET` 是写回目标，不是查询字段。
func (v *Vm) infoArgs(st *ExecState, cmd *Cmd) ([]byte, []string) {
	var id []byte
	var idno *int64
	var flags []string
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		switch name {
		case "ID", "":
			if val, d := v.evalWindow(st, w); d.Code == "" && len(id) == 0 {
				id = append([]byte(nil), val.CastToStr().Str...)
			}
		case "IDNO", "NO":
			// `NO` 只在旧表里作图层号后缀；新版 `CGINFO[NO]` 不存在，因此
			// 这里按 IDNO 同义处理不会误伤（CGINFO 的 NO 查询项不在官方表）。
			if val, d := v.evalWindow(st, w); d.Code == "" {
				if n, ok := val.AsInt(); ok {
					nn := n
					idno = &nn
				}
			}
		case "LET":
			// 目标,不是查询项
		default:
			flags = append(flags, name)
		}
	}
	if len(id) > 0 && idno != nil {
		id = composeIDNo(id, *idno)
	}
	return id, flags
}

// composeIDNo 拼 `ID.N`（与 CG 的 IDNO 同一形式，点分隔）。
func composeIDNo(id []byte, idno int64) []byte {
	out := append([]byte(nil), id...)
	out = append(out, '.')
	return append(out, []byte(itoaInt(int(idno)))...)
}

// queryGraphics 取图形宿主;未注入时返回一个"全部 0"的空实现,
// 使 INFO 命令在纯内核环境(无会话)下不 panic。
func (v *Vm) queryGraphics() GraphicsHost {
	if v.gfxHost != nil {
		return v.gfxHost
	}
	return emptyGraphics{}
}

// emptyGraphics 是 GraphicsHost 的空实现（无会话环境）。
type emptyGraphics struct{}

func (emptyGraphics) QueryCGInfo([]byte, []string) (Value, diag.Diag) {
	return IntValue(0), diag.Diag{}
}

func (emptyGraphics) QueryWindowInfo([]string) (Value, diag.Diag) {
	return IntValue(0), diag.Diag{}
}
