// N 系列命令：cmdn.c 的忠实移植。
//
// 对应上游 src/cmdn.c，实现：
//   - 变量数组运算 NB/NC/NR/N+/N-/N*/N//N>/N</N=/N\/N&/N|/N^/N~；
//   - 位打包 NO；
//   - 64 位（double）变量 NDC/NDD/NDM/NDA/NDH/ND+/ND-/ND*/ND/；
//   - 数值输入 NI 与它的标题 NT；
//   - 数组比较 NP。
//
// 指针算术：上游用 vmvar_t * 自增连续读写变量。Go 没有指针算术，这里保存
// 起始 VarRef，每写一格把 Index 加一后重新解析（与 cmd_d.go 的 DF 相同）。
// 页尾之后上游是越界访问（未定义行为），这里解析失败即停止。
// 参数读取顺序与上游完全一致：需要可步进引用时用 e.getCaliArray（它与
// getCaliVariable 消费完全相同的剧本字节，只是把位置写进 VarRef），
// 单变量命令仍用 e.getCaliVariable。
//
// 共享状态：cmdNNiTitle 对应 input_modal.c 的 static ni_param.title
// （NT 设置、NI 使用）。
//
// 对话框：上游在 Android 上调用 Java 的 inputNumber()，桌面用 microui 模态框。
// 本移植没有独立窗口系统，NI 改为在消息窗里做阻塞式数值输入（见
// cmdNInputNumber）；输入结束后恢复消息窗像素、文字 run 与光标状态。
//
// NDM/NDA/NDH 在上游就只有 TRACE_UNIMPLEMENTED：本文件照旧读完两个参数并
// 记录日志，没有额外实现。
package engine

import (
	"math"
	"strconv"

	"kizuna/enginego/core"
)

// cmdNNiTitle 对应 input_modal.c 的 static INPUTNUM_PARAM ni_param.title。
// 初值是空串（上游为 NULL，NI 首次使用时替换成 ""）。
var cmdNNiTitle string

// commandNB 对应 cmdn.c 的 commandNB：把 var2 起的 count 个变量复制到 var1。
func (e *Engine) commandNB() {
	var dstRef, srcRef VarRef
	e.getCaliArray(&dstRef)
	e.getCaliArray(&srcRef)
	cnt := e.getCaliValue()

	dst := e.vResolveRef(&dstRef)
	src := e.vResolveRef(&srcRef)
	if dst == nil {
		e.logWarning("NB dst variable(var1) is NULL")
		return
	}
	if src == nil {
		e.logWarning("NB src variable(var2) is NULL")
		return
	}
	for ; cnt > 0; cnt-- {
		if dst == nil || src == nil {
			// 上游这里是指针越界（未定义行为）；到达页尾就停下。
			e.logWarning("NB: variable is NULL")
			break
		}
		*dst = *src
		dst = e.cmdNStep(&dstRef)
		src = e.cmdNStep(&srcRef)
	}
}

// commandNC 对应 cmdn.c 的 commandNC：把 var1 起的 count 个变量清零。
func (e *Engine) commandNC() {
	var ref VarRef
	e.getCaliArray(&ref)
	cnt := e.getCaliValue()

	v := e.vResolveRef(&ref)
	for ; cnt > 0; cnt-- {
		if v == nil {
			e.logWarning("NC: variable is NULL")
			break
		}
		*v = 0
		v = e.cmdNStep(&ref)
	}
}

// commandNR 对应 cmdn.c 的 commandNR：把 var2 设为 var1 的平方根。
func (e *Engine) commandNR() {
	num := e.getCaliValue()
	v := e.getCaliVariable()
	if v == nil {
		e.logWarning("NR: variable is NULL")
		return
	}
	// 上游是 (int)sqrtf(var1)。负数时 sqrtf 得 NaN，而 (int)NaN 是未定义行为；
	// 这里负数确定为 0，非负数与截断一致（var1 的实际范围不会暴露 float32 误差）。
	result := 0
	if num > 0 {
		result = int(math.Sqrt(float64(num)))
	}
	*v = VMVar(result)
}

// commandN_ADD 对应 cmdn.c 的 commandN_ADD：数组每格加上 num。
func (e *Engine) commandN_ADD() {
	var ref VarRef
	e.getCaliArray(&ref)
	num := e.getCaliValue()
	cnt := e.getCaliValue()

	v := e.vResolveRef(&ref)
	for ; cnt > 0; cnt-- {
		if v == nil {
			e.logWarning("N+: variable is NULL")
			break
		}
		// C: (uint16_t)(*var1 + num)：按 int 相加后取低 16 位。
		*v = VMVar(int(*v) + num)
		v = e.cmdNStep(&ref)
	}
}

// commandN_SUB 对应 cmdn.c 的 commandN_SUB：数组每格减去 num，低于 0 饱和。
func (e *Engine) commandN_SUB() {
	var ref VarRef
	e.getCaliArray(&ref)
	num := e.getCaliValue()
	cnt := e.getCaliValue()

	v := e.vResolveRef(&ref)
	for ; cnt > 0; cnt-- {
		if v == nil {
			e.logWarning("N-: variable is NULL")
			break
		}
		// C: max(0, *var1 - num)。*var1 提升为 int，结果不会回绕。
		r := int(*v) - num
		if r < 0 {
			r = 0
		}
		*v = VMVar(r)
		v = e.cmdNStep(&ref)
	}
}

// commandN_MUL 对应 cmdn.c 的 commandN_MUL：数组每格乘以 num。
func (e *Engine) commandN_MUL() {
	var ref VarRef
	e.getCaliArray(&ref)
	num := e.getCaliValue()
	cnt := e.getCaliValue()

	v := e.vResolveRef(&ref)
	for ; cnt > 0; cnt-- {
		if v == nil {
			e.logWarning("N*: variable is NULL")
			break
		}
		// C: (uint16_t)(*var1 * num)：int 相乘后取低 16 位。
		*v = VMVar(int(*v) * num)
		v = e.cmdNStep(&ref)
	}
}

// commandN_DIV 对应 cmdn.c 的 commandN_DIV：数组每格除以 num。
func (e *Engine) commandN_DIV() {
	var ref VarRef
	e.getCaliArray(&ref)
	num := e.getCaliValue()
	cnt := e.getCaliValue()

	v := e.vResolveRef(&ref)
	for ; cnt > 0; cnt-- {
		if v == nil {
			e.logWarning("N/: variable is NULL")
			break
		}
		if num == 0 {
			// 上游整数除零是 SIGFPE（进程崩溃）；移植里转成 VM 致命错误。
			e.fatal("N/: division by zero")
		}
		*v = VMVar(int(*v) / num)
		v = e.cmdNStep(&ref)
	}
}

// commandN_GT 对应 cmdn.c 的 commandN_GT：var1[i] > num ? 1 : 0 写入 var2[i]。
func (e *Engine) commandN_GT() {
	var ref1, ref2 VarRef
	e.getCaliArray(&ref1)
	num := e.getCaliValue()
	cnt := e.getCaliValue()
	e.getCaliArray(&ref2)

	v1 := e.vResolveRef(&ref1)
	v2 := e.vResolveRef(&ref2)
	for ; cnt > 0; cnt-- {
		if v1 == nil || v2 == nil {
			e.logWarning("N>: variable is NULL")
			break
		}
		if int(*v1) > num {
			*v2 = 1
		} else {
			*v2 = 0
		}
		v1 = e.cmdNStep(&ref1)
		v2 = e.cmdNStep(&ref2)
	}
}

// commandN_LT 对应 cmdn.c 的 commandN_LT：var1[i] < num ? 1 : 0 写入 var2[i]。
func (e *Engine) commandN_LT() {
	var ref1, ref2 VarRef
	e.getCaliArray(&ref1)
	num := e.getCaliValue()
	cnt := e.getCaliValue()
	e.getCaliArray(&ref2)

	v1 := e.vResolveRef(&ref1)
	v2 := e.vResolveRef(&ref2)
	for ; cnt > 0; cnt-- {
		if v1 == nil || v2 == nil {
			e.logWarning("N<: variable is NULL")
			break
		}
		if int(*v1) < num {
			*v2 = 1
		} else {
			*v2 = 0
		}
		v1 = e.cmdNStep(&ref1)
		v2 = e.cmdNStep(&ref2)
	}
}

// commandN_EQ 对应 cmdn.c 的 commandN_EQ：var1[i] == num ? 1 : 0 写入 var2[i]。
func (e *Engine) commandN_EQ() {
	var ref1, ref2 VarRef
	e.getCaliArray(&ref1)
	num := e.getCaliValue()
	cnt := e.getCaliValue()
	e.getCaliArray(&ref2)

	v1 := e.vResolveRef(&ref1)
	v2 := e.vResolveRef(&ref2)
	for ; cnt > 0; cnt-- {
		if v1 == nil || v2 == nil {
			e.logWarning("N=: variable is NULL")
			break
		}
		if int(*v1) == num {
			*v2 = 1
		} else {
			*v2 = 0
		}
		v1 = e.cmdNStep(&ref1)
		v2 = e.cmdNStep(&ref2)
	}
}

// commandN_NE 对应 cmdn.c 的 commandN_NE：数组每格在 0/1 间翻转。
func (e *Engine) commandN_NE() {
	var ref VarRef
	e.getCaliArray(&ref)
	cnt := e.getCaliValue()

	v := e.vResolveRef(&ref)
	for ; cnt > 0; cnt-- {
		if v == nil {
			e.logWarning("N\\: variable is NULL")
			break
		}
		*v ^= 1
		v = e.cmdNStep(&ref)
	}
}

// commandN_AND 对应 cmdn.c 的 commandN_AND：var2[i] &= var1[i]。
func (e *Engine) commandN_AND() {
	var ref1, ref2 VarRef
	e.getCaliArray(&ref1)
	cnt := e.getCaliValue()
	e.getCaliArray(&ref2)

	v1 := e.vResolveRef(&ref1)
	v2 := e.vResolveRef(&ref2)
	for ; cnt > 0; cnt-- {
		if v1 == nil || v2 == nil {
			e.logWarning("N&: variable is NULL")
			break
		}
		*v2 &= *v1
		v1 = e.cmdNStep(&ref1)
		v2 = e.cmdNStep(&ref2)
	}
}

// commandN_OR 对应 cmdn.c 的 commandN_OR：var2[i] |= var1[i]。
func (e *Engine) commandN_OR() {
	var ref1, ref2 VarRef
	e.getCaliArray(&ref1)
	cnt := e.getCaliValue()
	e.getCaliArray(&ref2)

	v1 := e.vResolveRef(&ref1)
	v2 := e.vResolveRef(&ref2)
	for ; cnt > 0; cnt-- {
		if v1 == nil || v2 == nil {
			e.logWarning("N|: variable is NULL")
			break
		}
		*v2 |= *v1
		v1 = e.cmdNStep(&ref1)
		v2 = e.cmdNStep(&ref2)
	}
}

// commandN_XOR 对应 cmdn.c 的 commandN_XOR：var2[i] ^= var1[i]。
func (e *Engine) commandN_XOR() {
	var ref1, ref2 VarRef
	e.getCaliArray(&ref1)
	cnt := e.getCaliValue()
	e.getCaliArray(&ref2)

	v1 := e.vResolveRef(&ref1)
	v2 := e.vResolveRef(&ref2)
	for ; cnt > 0; cnt-- {
		if v1 == nil || v2 == nil {
			e.logWarning("N^: variable is NULL")
			break
		}
		*v2 ^= *v1
		v1 = e.cmdNStep(&ref1)
		v2 = e.cmdNStep(&ref2)
	}
}

// commandN_NOT 对应 cmdn.c 的 commandN_NOT：数组每格按位取反。
func (e *Engine) commandN_NOT() {
	var ref VarRef
	e.getCaliArray(&ref)
	cnt := e.getCaliValue()

	v := e.vResolveRef(&ref)
	for ; cnt > 0; cnt-- {
		if v == nil {
			e.logWarning("N~: variable is NULL")
			break
		}
		*v ^= 0xffff
		v = e.cmdNStep(&ref)
	}
}

// commandNO 对应 cmdn.c 的 commandNO：变量序列与位序列互转。
//
// p1==0：把每个变量的最低位依次压进 16 位字（高位在前），每满 16 个变量
// 写出一字；p1==1：反向展开。上游对每个变量都取 *var & 1，所以非 0/1 的
// 变量只保留最低位。
func (e *Engine) commandNO() {
	p1 := int(e.slGetc())
	var dstRef, srcRef VarRef
	e.getCaliArray(&dstRef)
	e.getCaliArray(&srcRef)
	cnt := e.getCaliValue()

	dst := e.vResolveRef(&dstRef)
	src := e.vResolveRef(&srcRef)
	tmp := 0
	switch p1 {
	case 0:
		for i := 0; i < cnt; i++ {
			if src == nil || dst == nil {
				e.logWarning("NO: variable is NULL")
				break
			}
			tmp |= (int(*src) & 1) << uint(15-(i%16))
			src = e.cmdNStep(&srcRef)
			if i%16 == 15 && i < cnt-1 {
				*dst = VMVar(tmp)
				dst = e.cmdNStep(&dstRef)
				tmp = 0
			}
		}
		if dst != nil {
			*dst = VMVar(tmp)
		}
	case 1:
		for i := 0; i < cnt; i++ {
			if dst == nil {
				e.logWarning("NO: variable is NULL")
				break
			}
			if i%16 == 0 {
				if src == nil {
					e.logWarning("NO: variable is NULL")
					break
				}
				tmp = int(*src)
				src = e.cmdNStep(&srcRef)
			}
			if tmp&(1<<uint(15-(i%16))) != 0 {
				*dst = 1
			} else {
				*dst = 0
			}
			dst = e.cmdNStep(&dstRef)
		}
	default:
		e.logWarning("Unknown NO %d command", p1)
	}
}

// commandNDC 对应 cmdn.c 的 commandNDC：把 num 写进第 w64n 个 double 变量。
func (e *Engine) commandNDC() {
	w64n := e.getCaliValue()
	num := e.getCaliValue()

	if p := e.cmdNLong(w64n); p != nil {
		*p = float64(num)
	}
}

// commandNDD 对应 cmdn.c 的 commandNDD：把第 w64n 个 double 变量截断写进变量。
func (e *Engine) commandNDD() {
	v := e.getCaliVariable()
	w64n := e.getCaliValue()

	if v == nil {
		e.logWarning("NDD: variable is NULL")
		return
	}
	if p := e.cmdNLong(w64n); p != nil {
		// C: *var = (int)longVar[w64n]：double -> int 向 0 截断，再按 16 位截断。
		*v = VMVar(int(*p))
	}
}

// commandNDM 对应 cmdn.c 的 commandNDM：上游未实现，只消费参数。
func (e *Engine) commandNDM() {
	str := e.getCaliValue()
	w64n := e.getCaliValue()

	e.logInfo("NDM unimplemented: %d,%d", str, w64n)
}

// commandNDA 对应 cmdn.c 的 commandNDA：上游未实现，只消费参数。
func (e *Engine) commandNDA() {
	str := e.getCaliValue()
	w64n := e.getCaliValue()

	e.logInfo("NDA unimplemented: %d,%d", str, w64n)
}

// commandNDH 对应 cmdn.c 的 commandNDH：上游未实现，只消费参数。
func (e *Engine) commandNDH() {
	str := e.getCaliValue()
	w64n := e.getCaliValue()

	e.logInfo("NDH unimplemented: %d,%d", str, w64n)
}

// commandND_ADD 对应 cmdn.c 的 commandND_ADD：w1 = w2 + w3（double）。
func (e *Engine) commandND_ADD() {
	w1 := e.getCaliValue()
	w2 := e.getCaliValue()
	w3 := e.getCaliValue()

	dst, a, b := e.cmdNLong(w1), e.cmdNLong(w2), e.cmdNLong(w3)
	if dst == nil || a == nil || b == nil {
		return
	}
	*dst = *a + *b
}

// commandND_SUB 对应 cmdn.c 的 commandND_SUB：w1 = w2 - w3（double）。
func (e *Engine) commandND_SUB() {
	w1 := e.getCaliValue()
	w2 := e.getCaliValue()
	w3 := e.getCaliValue()

	dst, a, b := e.cmdNLong(w1), e.cmdNLong(w2), e.cmdNLong(w3)
	if dst == nil || a == nil || b == nil {
		return
	}
	*dst = *a - *b
}

// commandND_MUL 对应 cmdn.c 的 commandND_MUL：w1 = w2 * w3（double）。
func (e *Engine) commandND_MUL() {
	w1 := e.getCaliValue()
	w2 := e.getCaliValue()
	w3 := e.getCaliValue()

	dst, a, b := e.cmdNLong(w1), e.cmdNLong(w2), e.cmdNLong(w3)
	if dst == nil || a == nil || b == nil {
		return
	}
	*dst = *a * *b
}

// commandND_DIV 对应 cmdn.c 的 commandND_DIV：w1 = w2 / w3（double）。
func (e *Engine) commandND_DIV() {
	w1 := e.getCaliValue()
	w2 := e.getCaliValue()
	w3 := e.getCaliValue()

	dst, a, b := e.cmdNLong(w1), e.cmdNLong(w2), e.cmdNLong(w3)
	if dst == nil || a == nil || b == nil {
		return
	}
	// 浮点除零与 C 一样得到 ±Inf/NaN，不是错误。
	*dst = *a / *b
}

// commandNI 对应 cmdn.c 的 commandNI：弹出数值输入框并把结果写进变量。
//
// 上游语义：
//   - 确认：*var = 输入值，系统变量 0 = 0；
//   - 取消：系统变量 0 = 255（变量不变）。
func (e *Engine) commandNI() {
	v := e.getCaliVariable()
	def := e.getCaliValue()
	min := e.getCaliValue()
	max := e.getCaliValue()

	value, ok := e.cmdNInputNumber(cmdNNiTitle, def, min, max)
	if ok {
		if v != nil {
			*v = VMVar(value)
		} else {
			e.logWarning("NI: variable is NULL")
		}
		e.SysVar[0] = 0
	} else {
		e.SysVar[0] = 255
	}
}

// commandNT 对应 cmdn.c 的 commandNT：设置 NI 对话框的标题。
func (e *Engine) commandNT(terminator byte) {
	str := e.slGetString(terminator)
	// 上游把标题 toUTF8 后交给 microui/Java 对话框；本移植的标题画在消息窗里，
	// 与其它消息文本一样保持作品自己的编码，所以不在这里转换。
	cmdNNiTitle = str
}

// commandNP 对应 cmdn.c 的 commandNP：比较两个变量数组的前 count 格。
// 全部相同写 1，遇到不同写 0 并立即返回（后面的变量不再比较）。
func (e *Engine) commandNP() {
	var ref1, ref2, resRef VarRef
	e.getCaliArray(&ref1)
	e.getCaliArray(&ref2)
	count := e.getCaliValue()
	e.getCaliArray(&resRef)

	v1 := e.vResolveRef(&ref1)
	v2 := e.vResolveRef(&ref2)
	res := e.vResolveRef(&resRef)
	for ; count > 0; count-- {
		if v1 == nil || v2 == nil {
			e.logWarning("NP: variable is NULL")
			return
		}
		if *v1 != *v2 {
			if res != nil {
				*res = 0
			}
			return
		}
		v1 = e.cmdNStep(&ref1)
		v2 = e.cmdNStep(&ref2)
	}
	if res != nil {
		*res = 1
	}
}

// ---- 内部辅助 ----

// cmdNStep 对应 C 里的 var++：Index 加一后重新解析。
// 页尾之后上游是越界指针访问（未定义行为），这里返回 nil 让调用方停止。
func (e *Engine) cmdNStep(ref *VarRef) *VMVar {
	ref.Index++
	return e.vResolveRef(ref)
}

// cmdNLong 返回 longVar 的可写槽；越界在上游是未定义行为（堆越界），
// 这里告警并返回 nil。
func (e *Engine) cmdNLong(index int) *float64 {
	if index < 0 || index >= len(e.LongVar) {
		e.logWarning("ND: long variable index out of range: %d", index)
		return nil
	}
	return &e.LongVar[index]
}

// cmdNInputNumber 是 input_modal_number 的宿主替代实现。
//
// 上游把数值输入交给 Android 的 Java 对话框或桌面 microui 模态框；本移植
// 没有独立窗口系统，所以把标题、范围和编辑中的文本画进消息窗，用按键状态
// 做一次阻塞式编辑：
//   - 数字键追加，'-' 切换负号，退格删除；
//   - 上/右加一，下/左减一（钳制到 [min,max]）；
//   - 回车只在文本是 [min,max] 内的整数时确认，Esc 取消；
//   - 触摸：左键/确认脉冲等于回车，右键/空格脉冲等于取消。
//
// 返回 ok=false 等价于上游对话框返回 -1（取消）。
func (e *Engine) cmdNInputNumber(title string, def, min, max int) (int, bool) {
	clamp := func(v int) int {
		if v < min {
			return min
		}
		if v > max {
			return max
		}
		return v
	}
	buf := strconv.Itoa(clamp(def))

	// 先处理上一页遗留的“换行已越界”：msgPutMessage 会因此进入按键等待，
	// 而下面会在 blockWait 的 ready 回调里重画，嵌套等待很难读。
	if e.msgState.nextLineIsAfterKaigyou {
		e.hitAnyKey()
		e.msgNextPage(true)
	}

	// 保存消息窗像素、文字 run 与光标状态，输入结束后完全恢复，
	// 不让提示框污染后续对白。
	win := e.msgWin()
	saved := e.AGS.SaveRegion(win.X, win.Y, win.Width, win.Height)
	savedState := e.msgState

	draw := func() {
		e.msgNextPage(true)
		if title != "" {
			e.msgPutMessage(title)
			e.msgNextLine()
		}
		e.msgPutMessage(buf + " [" + strconv.Itoa(min) + "-" + strconv.Itoa(max) + "]")
	}
	draw()

	// 已经按住的键不算“新按下”：先做一份快照；上一命令留下的一次性
	// 输入脉冲也在这里消费掉。
	var prev [numKeycodes]bool
	for i := range prev {
		prev[i] = e.rawKey[i]
	}
	e.inputPulse = 0

	value := 0
	accepted := false
	done := false
	for !done && !e.IsQuit {
		e.blockWait(core.StepAwaitInput, 0, func() bool {
			dirty := false
			enter := func() {
				if v, err := strconv.Atoi(buf); err == nil && v >= min && v <= max {
					value, accepted, done = v, true, true
				}
			}
			adjust := func(delta int) {
				if v, err := strconv.Atoi(buf); err == nil {
					buf = strconv.Itoa(clamp(v + delta))
					dirty = true
				}
			}

			// 点击/触摸的一次性脉冲。
			if p := e.inputPulse; p != 0 {
				e.inputPulse = 0
				if p&sys35KeyRET != 0 {
					enter()
				}
				if p&sys35KeySPC != 0 {
					done = true
				}
			}
			// 键盘：只处理上升沿，按住不重复。
			for vk := 0; vk < numKeycodes; vk++ {
				down := e.rawKey[vk]
				pressed := down && !prev[vk]
				prev[vk] = down
				if !pressed {
					continue
				}
				switch vk {
				case keyReturn:
					enter()
				case keyEscape:
					done = true
				case keyBackspace:
					if len(buf) > 0 {
						buf = buf[:len(buf)-1]
						dirty = true
					}
				case keyUp, keyRight:
					adjust(1)
				case keyDown, keyLeft:
					adjust(-1)
				default:
					switch {
					case vk >= '0' && vk <= '9' && len(buf) < 16:
						buf += string(rune(vk))
						dirty = true
					case vk == '-':
						if len(buf) > 0 && buf[0] == '-' {
							buf = buf[1:]
						} else {
							buf = "-" + buf
						}
						dirty = true
					}
				}
			}
			if e.IsQuit || done {
				return true
			}
			if dirty {
				draw()
			}
			return false
		})
	}

	// 恢复现场：像素、文字 run、消息窗光标。
	if saved != nil {
		e.AGS.PutRegion(saved, win.X, win.Y)
		e.AGS.UpdateArea(win.X, win.Y, win.Width, win.Height)
	}
	e.msgState = savedState
	return value, accepted
}

// ---- 分派名别名 ----
//
// 上游把 N 族算术命令命名为 commandN_ADD 等；本包的命令分派（exec.go）用的是
// 去掉下划线的拼写 commandNADD。两个名字都保留：带下划线的是上游原名，
// 无下划线的是分派入口。

func (e *Engine) commandNADD()  { e.commandN_ADD() }
func (e *Engine) commandNSUB()  { e.commandN_SUB() }
func (e *Engine) commandNMUL()  { e.commandN_MUL() }
func (e *Engine) commandNDIV()  { e.commandN_DIV() }
func (e *Engine) commandNGT()   { e.commandN_GT() }
func (e *Engine) commandNLT()   { e.commandN_LT() }
func (e *Engine) commandNEQ()   { e.commandN_EQ() }
func (e *Engine) commandNNE()   { e.commandN_NE() }
func (e *Engine) commandNAND()  { e.commandN_AND() }
func (e *Engine) commandNOR()   { e.commandN_OR() }
func (e *Engine) commandNXOR()  { e.commandN_XOR() }
func (e *Engine) commandNNOT()  { e.commandN_NOT() }
func (e *Engine) commandNDADD() { e.commandND_ADD() }
func (e *Engine) commandNDSUB() { e.commandND_SUB() }
func (e *Engine) commandNDMUL() { e.commandND_MUL() }
func (e *Engine) commandNDDIV() { e.commandND_DIV() }
