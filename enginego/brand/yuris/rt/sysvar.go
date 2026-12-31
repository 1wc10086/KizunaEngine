package rt

import (
	"math"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
)

// 系统变量（@_ / $_ 系列）。
//
// 名字表来自内嵌 ABI（sysvar_abi.go），id 空间与官方编译器一致；这与
// "零硬编码"不矛盾：id↔语义是引擎 ABI，不是某个游戏的常量。
//
// 分派口径与参考实现一致：**先按 id < sys_count 判定"这是系统变量"**，
// 再按名字选分支。早期移植只看"Space==At 且名字能查到"，会漏掉 `$_TEXT`
// 这类字符串空间系统变量，也会把 id 越界的普通变量误当系统变量。
//
// 各分支都标注了出处（手册页 / 语料用法 / 引擎 REA），没有出处的落到
// `undoc`（Unimplemented，不猜值）。

// SysVarGetter 是系统变量取值函数。
type SysVarGetter func(v *Vm, st *ExecState, indices []int64) (Value, diag.Diag)

// sysVarTable 是名字 → getter 的表（名字来自官方 ABI）。
var sysVarTable = map[string]SysVarGetter{
	"_SCREEN_COLOR": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return IntValue(int64(v.screenColor)), diag.Diag{}
	},
	"_DXMODE":          func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(int64(v.dxMode)), diag.Diag{} },
	"_DEBUGMODE":       func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return boolInt(v.debugMode), diag.Diag{} },
	"_MEDIA_READONLY":  func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return boolInt(v.mediaReadonly), diag.Diag{} },
	"_OS_SOUND":        func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return boolInt(v.osSound), diag.Diag{} },
	"_WINDOW_INIT_POS": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(v.windowInitPos), diag.Diag{} },
	"_SAVE_PATH_TYPE":  func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(v.savePathType), diag.Diag{} },
	"_TEXT_NUM":        func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(v.textTotal), diag.Diag{} },
	// 手册 basic/svariable.html：$_TEXT = 現在表示されているテキストの内容。
	// 缓冲由 WORD/_ 追加、$_TEXT 写入替换；读回的是同一份待显示字节。
	"_TEXT": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return StrValue(append([]byte(nil), v.text.PendingText()...)), diag.Diag{}
	},
	// 手册：$_TEXT_FLAG = 半角全角/改行/改页/クリック待ち情報（与控制字节一一对应）。
	"_TEXT_FLAG": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return StrValue(append([]byte(nil), v.text.FlagsView()...)), diag.Diag{}
	},
	// 手册：@_PAI = π 的值（引擎常量，不是游戏数据）。
	"_PAI": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return FloatValue(math.Pi), diag.Diag{}
	},
	// 手册：@_SYSTEM_VERSION = YU-RIS 版本 ×1000（yscfg version 字段）。
	"_SYSTEM_VERSION": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return IntValue(int64(v.tables.Boot.Config.Version) * 1000), diag.Diag{}
	},
	// 手册：@_SCREEN_SIZE_X/Y = 当前画面分辨率（yscfg width/height）。
	"_SCREEN_SIZE_X": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return IntValue(int64(v.screen[0])), diag.Diag{}
	},
	"_SCREEN_SIZE_Y": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return IntValue(int64(v.screen[1])), diag.Diag{}
	},
	// 手册：@_ARGC / @_ARGV(n) = 命令行个数 / 第 n 个（宿主注入）。
	"_ARGC": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return IntValue(int64(len(v.argv))), diag.Diag{}
	},
	"_ARGV": func(v *Vm, _ *ExecState, indices []int64) (Value, diag.Diag) {
		n := int64(0)
		if len(indices) > 0 {
			n = indices[0]
		}
		if n < 0 || n >= int64(len(v.argv)) {
			return StrValue(nil), diag.Diag{}
		}
		return StrValue(append([]byte(nil), v.argv[n]...)), diag.Diag{}
	},
	// 手册：○@_MENUCODE = 最後に選択されたメニュー項目の CODE 値。
	"_MENUCODE": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(v.menuCode), diag.Diag{} },
	// 手册：○@_WINDOW_EXEC_MAX/CLOSE = 最大化/閉じるボタン押下状態（0/1）。
	// MIN 手册无页但引擎 getter 同族（REA 0.495 case 117..120，有符号字节读取）。
	"_WINDOW_EXEC_MAX": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(v.windowExec[0]), diag.Diag{} },
	"_WINDOW_EXEC_MIN": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(v.windowExec[1]), diag.Diag{} },
	"_WINDOW_EXEC_CLOSE": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return IntValue(v.windowExec[2]), diag.Diag{}
	},
	"_WINDOW_EXEC_CAPTION": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return IntValue(v.windowExec[3]), diag.Diag{}
	},
	// 手册无页；引擎 int getter case 49（0x4279de）= MOV EBP,0x3E7 ⇒ 恒 999。
	// 999 与 _INT/_VARTYPE 的分派门限 0x3E8 相邻，是"无返回值"哨兵，照抄。
	"_RET": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(999), diag.Diag{} },
	// 手册：@_TIME(行,列)。行 0 = 当前（本地时间 + 逻辑流逝），1 = 启动时刻；
	// 列 0年 1月 2日 3曜日 4时 5分 6秒 7毫秒。时钟由宿主注入（A3 确定性）。
	"_TIME": func(v *Vm, _ *ExecState, indices []int64) (Value, diag.Diag) {
		if len(indices) != 2 {
			return Value{}, diag.WithDetail(diag.Fatal(diag.CodeSysvarUnimpl, diag.BoundaryScript),
				"_TIME 需要两个下标(行=0当前/1启动,列=0..7)")
		}
		return v.timeField(indices[0], indices[1])
	},
	// 手册：@_OS_TIME(1) = YU-RIS 启动以来的毫秒；(0) = 操作系统启动以来。
	// 宿主未提供系统 uptime，0 沿用注入时钟；1 按 32 位差值计算。
	"_OS_TIME": func(v *Vm, _ *ExecState, indices []int64) (Value, diag.Diag) {
		idx := int64(0)
		if len(indices) > 0 {
			idx = indices[0]
		}
		switch idx {
		case 0:
			return IntValue(int64(v.NowMS())), diag.Diag{}
		case 1:
			return IntValue(int64(v.NowMS() - v.startMS)), diag.Diag{}
		default:
			return Value{}, diag.WithDetail(diag.Fatal(diag.CodeSysvarUnimpl, diag.BoundaryScript),
				"_OS_TIME 下标 %d 超出手册范围(0..1)", idx)
		}
	},
	// 路径类：手册 basic/svariable.html（$_PROJECT_PATH 手册无页但同族）。
	"_SAVE_PATH": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return StrValue(v.paths.SavePath), diag.Diag{}
	},
	"_SYSTEM_PATH": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return StrValue(v.paths.SystemPath), diag.Diag{}
	},
	"_PROJECT_PATH": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return StrValue(v.paths.ProjectPath), diag.Diag{}
	},
	"_APPDATA_PATH": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return StrValue(v.paths.AppDataPath), diag.Diag{}
	},
	"_PERSONAL_PATH": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return StrValue(v.paths.PersonalPath), diag.Diag{}
	},
	// 手册：@_KEY_ANY 是"任意键"计数器（引擎下标 0 的专用计数器）。
	"_KEY_ANY": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return IntValue(v.input.AnyCounter()), diag.Diag{}
	},
	// _KEYLAST/_MOUSELAST：最近一次按下的按钮码（引擎 0x801908/0x80190c）。
	"_KEYLAST": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return IntValue(v.input.KeyLast()), diag.Diag{}
	},
	"_MOUSELAST": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		return IntValue(v.input.MouseLast()), diag.Diag{}
	},
	// 手册：@_MOUSE_X/Y = 光标坐标；_MOUSE_X0 ≡ _MOUSE_X（REA case 0x85/0x86 同槽）。
	// 槽 1..3 无窗口 ⇒ 0（headless 只有注入光标，与官方单窗口一致）。
	"_MOUSE_X": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		x, _ := v.input.Cursor()
		return IntValue(x), diag.Diag{}
	},
	"_MOUSE_Y": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		_, y := v.input.Cursor()
		return IntValue(y), diag.Diag{}
	},
	"_MOUSE_X0": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		x, _ := v.input.Cursor()
		return IntValue(x), diag.Diag{}
	},
	"_MOUSE_Y0": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) {
		_, y := v.input.Cursor()
		return IntValue(y), diag.Diag{}
	},
	"_MOUSE_X1": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(0), diag.Diag{} },
	"_MOUSE_X2": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(0), diag.Diag{} },
	"_MOUSE_X3": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(0), diag.Diag{} },
	"_MOUSE_Y1": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(0), diag.Diag{} },
	"_MOUSE_Y2": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(0), diag.Diag{} },
	"_MOUSE_Y3": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return IntValue(0), diag.Diag{} },
	// 手册 `basic/svariable.html` 未列这三个；旁线未给语义 ⇒ 不实现
	// （参考 sysvar.rs:147-149 同判）。保留显式分支，让诊断点名这三个名字，
	// 而不是落到「手册无对应页」的通用未取证分支。
	"_SYSTEM_FRAME":     func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return undocSysVar("_SYSTEM_FRAME") },
	"_SYSTEM_TASKFRAME": func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return undocSysVar("_SYSTEM_TASKFRAME") },
	"_SYSTEM_TIME":      func(v *Vm, _ *ExecState, _ []int64) (Value, diag.Diag) { return undocSysVar("_SYSTEM_TIME") },
	// 手册：@_INP(n)，n = 按钮码（@_INP(@_CODE_Z) ≡ @_KEY_Z）；n<=0 → 0。
	"_INP": func(v *Vm, _ *ExecState, indices []int64) (Value, diag.Diag) {
		n := int64(0)
		if len(indices) > 0 {
			n = indices[0]
		}
		return IntValue(v.input.Inp(n)), diag.Diag{}
	},
}

func boolInt(b bool) Value {
	if b {
		return IntValue(1)
	}
	return IntValue(0)
}

// undocSysVar 是「工程 ycd 声明了该变量，但手册无页且语义未取证」的稳定
// 诊断（与参考 sysvar.rs:606-614 的 `undoc` 同型：Unimplemented + 点名）。
func undocSysVar(name string) (Value, diag.Diag) {
	return Value{}, diag.WithDetail(diag.Unimplemented(diag.CodeSysvarUnimpl, diag.BoundaryScript),
		"%s:工程 ycd 声明了该变量,但官方手册无对应页且语义未取证 ⇒ 不实现(DIV-RT-007)", name)
}

// timeField 返回 _TIME(行,列) 的一个字段。
//
// 宿主注入本地时间时按"无时区公历基准 + 逻辑流逝毫秒"计算（跨日/跨月/跨年
// 自然进位）；未注入时退回以注入毫秒为 1970-01-01 UTC 的确定性时钟。
func (v *Vm) timeField(row, col int64) (Value, diag.Diag) {
	if col < 0 || col > 7 {
		return Value{}, diag.WithDetail(diag.Fatal(diag.CodeSysvarUnimpl, diag.BoundaryScript),
			"_TIME 列 %d 超出手册范围(0..7)", col)
	}
	var baseMS int64
	elapsed := int64(0)
	if v.localTime != nil {
		days := daysFromCivil(v.localTime.Year, v.localTime.Month, v.localTime.Day)
		baseMS = (days*86400+v.localTime.Hour*3600+v.localTime.Minute*60+v.localTime.Second)*1000 + v.localTime.Milli
		if row == 0 {
			// 逻辑流逝用 u32 环绕差，与参考实现同口径。
			elapsed = int64(v.NowMS() - v.startMS)
		}
	} else {
		if row == 0 {
			baseMS = int64(v.NowMS())
		} else {
			baseMS = int64(v.startMS)
		}
	}
	return timeFieldMS(baseMS+elapsed, col)
}

// timeFieldMS 把绝对毫秒（公历基准）映射成 _TIME 列。
func timeFieldMS(ms int64, col int64) (Value, diag.Diag) {
	secs := floorDiv(ms, 1000)
	millis := ms - secs*1000
	if millis < 0 {
		millis += 1000
		secs--
	}
	days := floorDiv(secs, 86400)
	rem := secs - days*86400
	if rem < 0 {
		rem += 86400
	}
	y, m, d, wd := civilFromDays(days)
	var value int64
	switch col {
	case 0:
		value = y
	case 1:
		value = m
	case 2:
		value = d
	case 3:
		value = wd
	case 4:
		value = rem / 3600
	case 5:
		value = (rem % 3600) / 60
	case 6:
		value = rem % 60
	default:
		value = millis
	}
	return IntValue(value), diag.Diag{}
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// civilFromDays 是 Howard Hinnant 的 civil_from_days（公历；固定 UTC）。
// 曜日取 0=日..6=土（手册只写"曜日"，未给基准）。
func civilFromDays(z int64) (int64, int64, int64, int64) {
	z += 719468
	era := floorDiv(z, 146097)
	doe := z - era*146097
	yoe := (doe - doe/1460 + doe/36524 - doe/146096) / 365
	y := yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	d := doy - (153*mp+2)/5 + 1
	m := mp + 3
	if mp >= 10 {
		m = mp - 9
	}
	if m <= 2 {
		y++
	}
	wd := (z - 719468 + 4) % 7
	if wd < 0 {
		wd += 7
	}
	return y, m, d, wd
}

// daysFromCivil 是 civil_from_days 的逆变换。
func daysFromCivil(y, m, d int64) int64 {
	if m <= 2 {
		y--
	}
	era := floorDiv(y, 400)
	yoe := y - era*400
	mp := m + 9
	if m > 2 {
		mp = m - 3
	}
	doy := (153*mp+2)/5 + d - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146097 + doe - 719468
}

// sysVarName 按 id 取系统变量名。
func (v *Vm) sysVarName(id uint16) string {
	return v.sysvars.NameOf(id)
}

// isSysVarID 报告 id 是否落在系统变量区（引擎 §3.10：id < sys_count）。
func (v *Vm) isSysVarID(id uint16) bool { return id < v.sysCount }

// readSysVar 读取系统变量（命中返回 handled=true）。
//
// 判据不是"名字能查到"，而是 id < sys_count —— 否则 id 恰好撞上系统变量区
// 的普通变量会被误判（反之 `$_TEXT` 这类字符串空间系统变量会漏判）。
func (v *Vm) readSysVar(varr VarRef, indices []int64) (Value, bool, diag.Diag) {
	if !v.isSysVarID(varr.ID) {
		return Value{}, false, diag.Diag{}
	}
	name := v.sysVarName(varr.ID)
	if name == "" {
		// id 在系统变量区内但表没给名字 = ABI 表不完整，报 Fatal（与参考一致）。
		return Value{}, true, diag.WithDetail(diag.Fatal(diag.CodeSysvarUnimpl, diag.BoundaryScript),
			"系统变量 id %d 超出系统变量 ABI 表范围", varr.ID)
	}
	st := v.execSlot
	if v.isCommercial5xx() {
		switch name {
		case "_INT", "_STR":
			val, d := v.readCommercialSlot(name, indices)
			return val, true, d
		case "_DROPFILE_NUM":
			return IntValue(int64(len(v.dropFiles))), true, diag.Diag{}
		case "_DROPFILE":
			if len(indices) != 0 && indices[0] >= 0 && indices[0] < int64(len(v.dropFiles)) {
				return StrValue([]byte(v.dropFiles[indices[0]])), true, diag.Diag{}
			}
			if len(indices) == 0 && len(v.dropFiles) != 0 {
				return StrValue([]byte(v.dropFiles[0])), true, diag.Diag{}
			}
			return StrValue(nil), true, diag.Diag{}
		}
	}
	if getter, ok := sysVarTable[name]; ok {
		val, d := getter(v, st, indices)
		return val, true, d
	}
	switch {
	// 参数编号跨三种类型独立，FLG 仍回答该编号是否至少传过一项。
	case name == "_PINT" || name == "_PFLT" || name == "_PSTR" || name == "_PFLG" ||
		name == "_RINT" || name == "_RFLT" || name == "_RSTR" || name == "_RFLG":
		return v.readCallParameter(st, name, indices)

	// ---- 循环计数器 ---------------------------------------------------
	// 手册 control/loop.html：@_LC = ループカウンタ（1..N）。引擎 LOOP 帧
	// +0x10 = 已执行轮数（置 1，LOOPEND 每轮 +1）。
	case name == "_LC":
		if st == nil || len(st.Loops) == 0 {
			return IntValue(0), true, diag.Diag{}
		}
		return IntValue(st.Loops[len(st.Loops)-1].Counter), true, diag.Diag{}

	// ---- 任务局部寄存器 -----------------------------------------------
	// 写入侧 = TASK[TINT..]；读取侧 _TINT(n)/_TFLT(n)/_TSTR(n)（n 1 基）。
	// 两版手册都无 _TINT 页，语义来自官方 ERIS 生产者/消费者对 + 任务记录。
	case name == "_TINT" || name == "_TFLT" || name == "_TSTR":
		n, d := paramIndex(indices)
		if d.Code != "" {
			return Value{}, true, d
		}
		if st == nil {
			switch name {
			case "_TINT":
				return IntValue(0), true, diag.Diag{}
			case "_TFLT":
				return FloatValue(0), true, diag.Diag{}
			default:
				return StrValue(nil), true, diag.Diag{}
			}
		}
		switch name {
		case "_TINT":
			return IntValue(st.TaskInts[n]), true, diag.Diag{}
		case "_TFLT":
			return FloatValue(st.TaskFloats[n]), true, diag.Diag{}
		default:
			return StrValue(append([]byte(nil), st.TaskStrs[n]...)), true, diag.Diag{}
		}

	// ---- 系统字符构造 --------------------------------------------------
	// $_CHR(n)：把数值当**单字节**取回（CP932 原始字节，不做码位→CP932 编码）。
	// 语料用它拼控制字符（$_CHR(0xEF)+$_CHR(0xF3)），必须逐字节相等。
	case name == "_CHR":
		if len(indices) != 1 {
			return Value{}, true, diag.WithDetail(diag.Unimplemented(diag.CodeSysvarUnimpl, diag.BoundaryScript),
				"_CHR 需要 1 个下标(字节值);手册无页")
		}
		return StrValue([]byte{byte(indices[0])}), true, diag.Diag{}

	// ---- 手柄 ----------------------------------------------------------
	// 引擎手柄码 = 384 + n*36 + …（REA case 0x114/0x118）。无手柄宿主 ⇒ 恒 0。
	case strings.HasPrefix(name, "_PADNUM_") || strings.HasPrefix(name, "_PAD_"):
		isNum := strings.HasPrefix(name, "_PADNUM_")
		base := strings.TrimPrefix(name, "_PADNUM_")
		if !isNum {
			base = strings.TrimPrefix(name, "_PAD_")
		}
		code, ok := padCodeOf(base, indices)
		if !ok {
			// `_PAD_NUMBER`（id 143，无下标）是手柄总数，宿主未注入 ⇒ 0。
			if base == "NUMBER" {
				return IntValue(0), true, diag.Diag{}
			}
			return Value{}, true, diag.WithDetail(diag.Fatal(diag.CodeSysvarUnimpl, diag.BoundaryScript),
				"%s:下标形态不符(手柄需要 [n] 或 [n,m])", name)
		}
		return IntValue(v.input.PadCounter(code, isNum)), true, diag.Diag{}

	// ---- 输入计数 ------------------------------------------------------
	// 手册：@_KEYNUM_～ / @_MOUSENUM_～ = 押された回数（累计）。
	// 按钮码在启动期由 `InputBinding` 按 id 解析一次（参考 sysvar.rs:275-281）：
	// 不再每次 `format!("KEY_…")` 再走按钮名 → ABI 表线性扫描。
	case strings.HasPrefix(name, "_KEYNUM_"):
		if code, ok := v.inputBinding().CountCodeOfID(varr.ID); ok {
			return IntValue(v.input.CountCode(int64(code))), true, diag.Diag{}
		}
		button := "KEY_" + strings.TrimPrefix(name, "_KEYNUM_")
		return IntValue(v.input.Count(button)), true, diag.Diag{}
	case strings.HasPrefix(name, "_MOUSENUM_"):
		if code, ok := v.inputBinding().CountCodeOfID(varr.ID); ok {
			return IntValue(v.input.CountCode(int64(code))), true, diag.Diag{}
		}
		button := "MOUSE_" + strings.TrimPrefix(name, "_MOUSENUM_")
		return IntValue(v.input.Count(button)), true, diag.Diag{}
	// 手册：@_KEY_X / @_MOUSE_X = 带符号帧计数器（0/0→-1、0/1→1、1/0→-1、1/1→+1）。
	// 标量按钮先按 id 直查（参考 sysvar.rs:388-396）；坐标槽/`_KEY_ANY`/手柄族
	// 不在该表里，落到下面的名字分支。
	case strings.HasPrefix(name, "_KEY_"):
		if len(indices) == 0 {
			if code, ok := v.inputBinding().KeyCodeOfID(varr.ID); ok {
				return IntValue(v.input.CounterCode(int64(code))), true, diag.Diag{}
			}
		}
		button := "KEY_" + strings.TrimPrefix(name, "_KEY_")
		return IntValue(v.input.Counter(button)), true, diag.Diag{}
	case strings.HasPrefix(name, "_MOUSE_"):
		if len(indices) == 0 {
			if code, ok := v.inputBinding().KeyCodeOfID(varr.ID); ok {
				return IntValue(v.input.CounterCode(int64(code))), true, diag.Diag{}
			}
		}
		button := "MOUSE_" + strings.TrimPrefix(name, "_MOUSE_")
		return IntValue(v.input.Counter(button)), true, diag.Diag{}
	// 手册：@_CODE_〜 = 各键的按钮码（○ 可赋值 = 键位重映射）。
	case strings.HasPrefix(name, "_CODE_"):
		base := strings.TrimPrefix(name, "_CODE_")
		if code, ok := padCodeOf(base, indices); ok {
			return IntValue(code), true, diag.Diag{}
		}
		if def, ok := v.inputBinding().CodeOfID(varr.ID); ok {
			return IntValue(v.input.CodeValue(varr.ID, int64(def))), true, diag.Diag{}
		}
		if def, ok := ButtonCode(base); ok {
			return IntValue(v.input.CodeValue(varr.ID, def)), true, diag.Diag{}
		}
		return Value{}, true, diag.WithDetail(diag.Fatal(diag.CodeSysvarUnimpl, diag.BoundaryScript),
			"%s:引擎按钮码表无此名", name)
	}
	return Value{}, true, diag.WithDetail(diag.Unimplemented(diag.CodeSysvarUnimpl, diag.BoundaryScript),
		"%s:工程 ycd 声明了该变量,但手册无对应页 ⇒ 不实现", name)
}

// paramIndex 解析 _PINT/_PFLT/_PSTR/_PFLG/_RINT/… 的 1 基参数序号。
func paramIndex(indices []int64) (int, diag.Diag) {
	n := int64(1)
	if len(indices) > 0 {
		n = indices[0]
	}
	if n < 1 || n > 16 {
		return 0, diag.WithDetail(diag.Fatal(diag.CodeSysvarUnimpl, diag.BoundaryScript),
			"参数编号 %d 超出 1..16(手册口径)", n)
	}
	return int(n - 1), diag.Diag{}
}

// padCodeOf 把 `_PAD_<方向|BUTTON>` / `_CODE_PAD_<方向|BUTTON>` + 下标映射成引擎手柄码。
func padCodeOf(base string, indices []int64) (int64, bool) {
	// `_CODE_PAD_*` 的 base 带 `PAD_` 前缀；`_PAD_*` 的 base 不带。
	base = strings.TrimPrefix(base, "PAD_")
	dir := int64(-1)
	switch base {
	case "UP":
		dir = 0
	case "DOWN":
		dir = 1
	case "LEFT":
		dir = 2
	case "RIGHT":
		dir = 3
	}
	if dir >= 0 {
		if len(indices) == 1 {
			return padDirCode(dir, indices[0]), true
		}
		return 0, false
	}
	if base == "BUTTON" && len(indices) == 2 {
		return padButtonCode(indices[0], indices[1]), true
	}
	return 0, false
}

// writeSysVar 写系统变量。
//
// 可写族全部按手册 ○ 标注（输入/文本/窗口状态）落地；其余系统变量**语义
// 未取证** ⇒ Unimplemented（可恢复，不杀任务），与参考实现 DIV-RT-007 一致。
func (v *Vm) writeSysVar(varr VarRef, indices []int64, value Value) (bool, diag.Diag) {
	if !v.isSysVarID(varr.ID) {
		return false, diag.Diag{}
	}
	name := v.sysVarName(varr.ID)
	if name == "" {
		return true, diag.WithDetail(diag.Fatal(diag.CodeSysvarUnimpl, diag.BoundaryScript),
			"系统变量 id %d 超出系统变量 ABI 表范围", varr.ID)
	}
	n, _ := value.AsInt() // silent-ok: 非整数按 0（官方同族）
	switch {
	// @_INP(n)：按引擎按钮码写同一张 VK 计数表（手册 ○ 数组版）。
	// REA 0x495 → 0x447014：n<=0 忽略；按物理按下状态钳制（与 _KEY_* 同族）。
	case name == "_INP":
		code := int64(0)
		if len(indices) > 0 {
			code = indices[0]
		}
		v.input.SetCounterCode(code, n)
		return true, diag.Diag{}
	// _KEYLAST / _MOUSELAST：直接覆盖最近按下码（无钳制）。语料写 0 取消 skip。
	case name == "_KEYLAST":
		v.input.SetLast(true, n)
		return true, diag.Diag{}
	case name == "_MOUSELAST":
		v.input.SetLast(false, n)
		return true, diag.Diag{}
	// _MENUCODE：状态覆盖（手册 ○）。
	case name == "_MENUCODE":
		v.menuCode = n
		return true, diag.Diag{}
	// _WINDOW_EXEC_MAX/MIN/CLOSE/CAPTION：有符号字节存储（写 300 读回 44）。
	case name == "_WINDOW_EXEC_MAX":
		v.windowExec[0] = int64(int8(n))
		return true, diag.Diag{}
	case name == "_WINDOW_EXEC_MIN":
		v.windowExec[1] = int64(int8(n))
		return true, diag.Diag{}
	case name == "_WINDOW_EXEC_CLOSE":
		v.windowExec[2] = int64(int8(n))
		return true, diag.Diag{}
	case name == "_WINDOW_EXEC_CAPTION":
		v.windowExec[3] = int64(int8(n))
		return true, diag.Diag{}
	// $_TEXT：替换当前显示文本（只拷字节，不重建逐字符标志）。
	case name == "_TEXT":
		v.text.Bytes = append([]byte(nil), value.CastToStr().Str...)
		return true, diag.Diag{}
	// $_TEXT_FLAG：替换控制字节流（不重建文本、不重算逐字符标志）。
	case name == "_TEXT_FLAG":
		v.text.Flags = append([]byte(nil), value.CastToStr().Str...)
		return true, diag.Diag{}
	// _CODE_*：覆盖引擎缺省按钮码（键位重映射）。
	case strings.HasPrefix(name, "_CODE_"):
		v.input.SetCode(varr.ID, n)
		return true, diag.Diag{}
	// _PAD_* / _PADNUM_*：设定手柄码计数器/累计次数（手册 ○）。
	case strings.HasPrefix(name, "_PADNUM_") || strings.HasPrefix(name, "_PAD_"):
		isNum := strings.HasPrefix(name, "_PADNUM_")
		base := strings.TrimPrefix(name, "_PADNUM_")
		if !isNum {
			base = strings.TrimPrefix(name, "_PAD_")
		}
		code, ok := padCodeOf(base, indices)
		if !ok {
			return true, diag.WithDetail(diag.Fatal(diag.CodeSysvarWrite, diag.BoundaryScript),
				"%s:写入下标形态不符", name)
		}
		v.input.SetPadCounter(code, n, isNum)
		return true, diag.Diag{}
	}
	// 按钮族（_KEY_*/_MOUSE_*，排除坐标槽与 LAST）：按物理状态钳制写计数器。
	if rest, ok := buttonFamilyRest(name); ok {
		button := "KEY_" + rest
		if strings.HasPrefix(name, "_MOUSE_") {
			button = "MOUSE_" + rest
		}
		v.input.SetCounter(button, n)
		return true, diag.Diag{}
	}
	return true, diag.WithDetail(diag.Unimplemented(diag.CodeSysvarWrite, diag.BoundaryScript),
		"写入系统变量 %s(手动 ○ 可赋值,但写入语义未取证);本次写入被忽略", name)
}

// buttonFamilyRest 返回 _KEY_<X> / _MOUSE_<X> 的按钮族后缀；坐标槽与 LAST
// 不算按钮族（REA FUN_00427350 case 0x85..0x8e 是窗口槽坐标）。
func buttonFamilyRest(name string) (string, bool) {
	rest := ""
	switch {
	case strings.HasPrefix(name, "_KEY_"):
		rest = strings.TrimPrefix(name, "_KEY_")
	case strings.HasPrefix(name, "_MOUSE_"):
		rest = strings.TrimPrefix(name, "_MOUSE_")
	default:
		return "", false
	}
	if rest == "LAST" || rest == "X" || rest == "Y" {
		return "", false
	}
	// X0..3 / Y0..3 = 窗口槽坐标族。
	if len(rest) >= 2 {
		base := rest[:len(rest)-1]
		last := rest[len(rest)-1]
		if (base == "X" || base == "Y") && last >= '0' && last <= '3' {
			return "", false
		}
	}
	if len(rest) == 0 || (rest[0] >= '0' && rest[0] <= '9') {
		return "", false
	}
	return rest, true
}

func (v *Vm) readSysVarScalar(varr VarRef) (*int64, bool, diag.Diag) {
	val, handled, d := v.readSysVar(varr, nil)
	if !handled || d.Code != "" {
		return nil, handled, d
	}
	if val.Kind != ValueInt {
		return nil, true, diag.Diag{}
	}
	n := val.Int
	return &n, true, diag.Diag{}
}
