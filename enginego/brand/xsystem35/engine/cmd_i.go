// I 系列命令：cmdi.c 的忠实移植。
//
// 对应上游 src/cmdi.c，实现 IK/IM/IC/IZ/IX/IY/IG/IE。输入等待沿用 wait.go
// 的协程握手模型（keyWait/keyReleaseWait/sleep 阻塞 VM 协程、把 Step 交给宿主），
// 因此命令代码可以和上游一样顺序书写，不需要拆成状态机。
//
// 各部分归属：
//   - sys_getInputInfo/sys_getMouseInfo/sys_getKeyInfo/sys_getJoyInfo 由 wait.go 提供；
//   - 鼠标光标形状/位置/加载属于图形层，走 e.AGS（ags_setCursorType 等）；
//   - msgskip 的开关与标志位走 e.msgSkip*（msgskip.c 的移植）。
//
// TRACE() 只是上游调试构建的日志，不影响命令语义，本移植省略。
package engine

import (
	"math"

	"kizuna/enginego/brand/xsystem35/ald"
)

// IK 命令的自动重复状态（cmdi.c 的 static repeating / ik_key）。
var (
	ikRepeating int
	ikKey       int
)

// 自动重复时的第二次等待时长（毫秒），对应 REPEAT_RATE_FAST/SLOW。
const (
	ikRepeatRateFast = 60
	ikRepeatRateSlow = 600
)

// commandIK 对应 cmdi.c 的 commandIK：按键输入相关命令。
//
// IK0/IK1 的流程完全相同，只有自动重复时的等待时长不同：IK0 用慢速，
// IK1 用快速。上游把同一段代码写了两遍，这里合并成一个分支，行为不变。
func (e *Engine) commandIK() {
	num := int(e.slGetc())

	switch num {
	case 0, 1:
		e.SysVar[0] = 0
		key := e.getInputInfo()
		if ikKey != key {
			ikRepeating = 0
		}
		key = e.keyWait(math.MaxInt32, keywaitCancelable|keywaitSkippable)
		if e.msgSkipIsSkipping() {
			// 与上游 break 一致：sysVar[0] 保持 0，不更新 ik_key。
			break
		}

		if ikRepeating == 1 {
			rate := ikRepeatRateSlow
			if num == 1 {
				rate = ikRepeatRateFast
			}
			e.keyWait(rate, keywaitNoncancelable)
		}
		ikRepeating++
		e.keyReleaseWait(key, true)
		e.SysVar[0] = VMVar(key)
		ikKey = key
	case 2:
		// 鼠标按键状态。上游传 NULL 坐标 + DIB 坐标系。
		var x, y int
		e.SysVar[0] = VMVar(e.getMouseInfo(&x, &y, true))
	case 3:
		e.SysVar[0] = VMVar(e.getKeyInfo())
	case 4:
		e.SysVar[0] = VMVar(e.getJoyInfo())
	case 5:
		e.SysVar[0] = 0
	case 6:
		e.SysVar[0] = VMVar(e.getInputInfo())
	default:
		e.logWarning("commandIK(): Unknown Command %d", num)
	}
}

// commandIM 对应 cmdi.c 的 commandIM：取得鼠标坐标并写进两个变量。
func (e *Engine) commandIM() {
	xVar := e.getCaliVariable()
	yVar := e.getCaliVariable()

	var x, y int
	e.SysVar[0] = VMVar(e.getMouseInfo(&x, &y, false))
	// 上游直接解引用；越界表达式在 Go 里解析成 nil，跳过写入而不是崩溃。
	if xVar != nil {
		*xVar = VMVar(x)
	}
	if yVar != nil {
		*yVar = VMVar(y)
	}
}

// commandIC 对应 cmdi.c 的 commandIC：切换鼠标光标形状，并回传旧形状。
func (e *Engine) commandIC() {
	cursorNum := e.getCaliValue()
	oldCursor := e.getCaliVariable()

	if oldCursor != nil {
		*oldCursor = VMVar(e.cursorType)
	}
	e.cursorType = cursorNum

	e.AGS.SetCursorType(cursorNum)
}

// commandIZ 对应 cmdi.c 的 commandIZ：移动鼠标光标（带平滑动画参数）。
func (e *Engine) commandIZ() {
	x := e.getCaliValue()
	y := e.getCaliValue()

	// is_dibgeo=true：坐标是 DIB 坐标系；for_selection=false：不是选择肢内部移动。
	e.setCursorLocation(x, y, true)
}

// commandIX 对应 cmdi.c 的 commandIX：读取“是否正在跳过消息”。
func (e *Engine) commandIX() {
	v := e.getCaliVariable()
	if v != nil {
		*v = boolVar(e.msgSkipIsSkipping())
	}
}

// commandIY 对应 cmdi.c 的 commandIY：控制消息跳过。
func (e *Engine) commandIY() {
	p1 := e.getCaliValue()

	switch p1 {
	case 0:
		e.msgSkipActivate(false)
	case 1:
		e.msgSkipActivate(true)
	case 2:
		e.msgSkipSetFlags(msgskipStopOnMenu, msgskipStopOnMenu)
	case 3:
		e.msgSkipSetFlags(0, msgskipStopOnMenu)
	}
}

// commandIG 对应 cmdi.c 的 commandIG：把一段按键状态写进连续的变量。
//
// 上游用 `var++` 按指针连续写；Go 没有指针算术，这里像 cmd_d.go 的 DF 一样
// 递增解析后的 VarRef.Index，每一步重新解析，写出的变量序列与上游相同。
func (e *Engine) commandIG() {
	var ref VarRef
	v := e.getVar(e.slGetc(), &ref)
	if e.slGetc() != opEnd {
		e.fatal("Invalid variable expression")
	}
	code := e.getCaliValue()
	cnt := e.getCaliValue()
	// rsv：上游读取但完全未使用，仍必须消费，保持剧本游标位置。
	_ = e.getCaliValue()

	for i := 0; i < cnt; i++ {
		if v == nil {
			// 上游此处是越界指针写（未定义行为）；Go 里停在第一个无效位置。
			break
		}
		pressed := 0
		// RawKeyInfo[code+i]：越界在 C 里也是未定义行为，这里按“未按下”处理。
		if idx := code + i; idx >= 0 && idx < len(e.rawKey) && e.rawKey[idx] {
			pressed = 1
		}
		*v = VMVar(pressed)

		ref.Index++
		v = e.vResolveRef(&ref)
	}
}

// commandIE 对应 cmdi.c 的 commandIE：加载鼠标光标图形。
func (e *Engine) commandIE() {
	slot := e.getCaliValue()
	link := e.getCaliValue()
	if e.AGS.NoImageCursor || e.DRI == nil {
		return
	}
	resource, err := e.DRI.Get(ald.DRIFileRSC, link-1)
	if err != nil || resource == nil {
		e.logWarning("IE: cursor resource %d is unavailable", link)
		return
	}
	defer resource.Release()
	if !e.AGS.LoadCursor(slot, resource.Bytes) {
		e.logWarning("IE: unsupported cursor %d in slot %d", link, slot)
	}
}
