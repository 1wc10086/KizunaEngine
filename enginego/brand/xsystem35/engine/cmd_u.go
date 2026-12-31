// U 系列命令：cmdu.c 的忠实移植。
//
// 对应上游 src/cmdu.c，实现 UC/UD/UR/US/UG 与 UP 系列：
//   - UC 按 mode 清空调用栈或丢弃 label/page 调用帧；
//   - UD 重初始化剧本装载器（mode 0）或做一次远返回（mode 1）；
//   - UR 把当前调用栈的统计写进连续 6 个变量；
//   - US/UG 把一段变量压栈/出栈（函数局部变量的保存与恢复）；
//   - UP/UP0/UP1/UP3 启动子进程或外部程序。
//
// 与上游的差别：
//   - TRACE 只是调试构建日志，省略；
//   - UP 系列在 Android 宿主上无法 fork 任意程序（上游本身也只是
//     TRACE_UNIMPLEMENTED），因此完整读取参数后用 logInfo 记录，剧本游标的
//     前进量与上游完全一致；
//   - UR 在 C 里用指针算术写 var[1..5]；Go 没有指针算术，改用 getCaliArray
//     得到的 VarRef 逐步递增下标（与 cmd_i.go 的 commandIG 相同的处理），
//     上游越界写是未定义行为，这里停在第一个无效位置。
package engine

// commandUC 对应 cmdu.c 的 commandUC：删除 label/剧本调用的栈帧。
//
// mode 与 num 都必须先读出来：mode 0/3 不用 num，但上游仍然消费它，
// 少读一个表达式会让剧本游标错位。
func (e *Engine) commandUC() {
	mode := int(e.slGetc())
	num := e.getCaliValue()

	switch mode {
	case 0:
		e.slClearStack(true)
	case 1:
		e.slDropLabelCalls(num)
	case 2:
		e.slDropPageCalls(num)
	case 3:
		e.slClearStack(false)
	}
}

// commandUD 对应 cmdu.c 的 commandUD：0=重初始化剧本，1=远返回。
func (e *Engine) commandUD() {
	mode := e.getCaliValue()

	switch mode {
	case 0:
		// 上游 sl_init 忽略 sl_jmpFar 的失败（总是返回 true），这里同样忽略。
		_ = e.slReinit()
	case 1:
		e.slRetFar()
	default:
		e.logWarning("UnKnown UD command %d", mode)
	}
}

// commandUR 对应 cmdu.c 的 commandUR：读取栈属性并写进 6 个连续变量。
//
// 顺序与 struct stack_info 的字段一致：top_attr、page_calls、label_calls、
// var_pushes、label_calls_after_page_call、var_pushes_after_call。
func (e *Engine) commandUR() {
	var ref VarRef
	e.getCaliArray(&ref)
	v := e.vResolveRef(&ref)

	var info StackInfo
	e.slGetStackInfo(&info)
	values := [6]int{
		info.TopAttr,
		info.PageCalls,
		info.LabelCalls,
		info.VarPushes,
		info.LabelCallsAfterPageCall,
		info.VarPushesAfterCall,
	}
	for _, val := range values {
		if v == nil {
			break
		}
		*v = VMVar(val)
		// 模拟 C 的 var++：同一页内下标加一，再重新解析。
		ref.Index++
		v = e.vResolveRef(&ref)
	}
}

// commandUS 对应 cmdu.c 的 commandUS：把变量当前值压栈（变量 PUSH）。
func (e *Engine) commandUS() {
	var ref VarRef
	e.getCaliArray(&ref)
	cnt := e.getCaliValue()

	e.slPushVar(&ref, cnt)
}

// commandUG 对应 cmdu.c 的 commandUG：从栈上恢复变量（变量 POP）。
func (e *Engine) commandUG() {
	var ref VarRef
	e.getCaliArray(&ref)
	cnt := e.getCaliValue()

	e.slPopVar(&ref, cnt)
}

// commandUP0 对应 cmdu.c 的 commandUP0：启动子进程（编号 + 模式）。
func (e *Engine) commandUP0() {
	no := e.getCaliValue()
	mode := e.getCaliValue()

	e.logInfo("UP0 %d,%d: subprocess launch is not supported on this host", no, mode)
}

// commandUP1 对应 cmdu.c 的 commandUP1：按字符串启动子进程。
func (e *Engine) commandUP1() {
	str := e.slGetString(':')
	mode := e.getCaliValue()

	e.logInfo("UP1 %s,%d: subprocess launch is not supported on this host", str, mode)
}

// commandUP3 对应 cmdu.c 的 commandUP3（UP2/UP3 共用）：启动外部程序后退出。
func (e *Engine) commandUP3() {
	str1 := e.slGetString(':')
	str2 := e.slGetString(':')

	e.logInfo("UP3 %s,%s: external program launch is not supported on this host", str1, str2)
}

// commandUP 对应 cmdu.c 的 commandUP（新版 UP，命令码 0x2b）：
// type 字节 + 两个 NUL 结尾的字符串（工作目录、文件名）。
func (e *Engine) commandUP() {
	typ := int(e.slGetc())
	workDir := e.slGetString(0)
	fileName := e.slGetString(0)

	e.logInfo("UP(new) %d, %s, %s: external program launch is not supported on this host",
		typ, workDir, fileName)
}
