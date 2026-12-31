// Z 系列命令：cmdz.c 的忠实移植。
//
// 对应上游 src/cmdz.c，实现：
//   - 显示参数设置：ZC/ZM/ZS/ZB/ZH/ZW/ZL/ZE/ZF；
//   - 调试命令 ZD；
//   - 计时器族 ZT0-5、ZT10-11、按键等待 ZT20-21；
//   - 系统信息/退出族 ZZ0-5、ZZ7-10、ZZ13-14；
//   - ZG（CG 载入计数数组）、ZI（按键等待屏蔽）、ZA（文字装饰）、
//     ZK（换盘提示）、ZR（随机数）、ZU（字符编码）与 cmdz_reset。
//
// 计时器使用 VM 时钟 e.nowMS（毫秒），对应上游 sys_get_ticks() 的
// SDL_GetTicks。上游 counters[].base 是 uint32_t，get_counter 做无符号减法，
// 溢出回绕是原版行为（ZT0 的 DALK 特例就依赖它），所以这里保留 uint32 运算。
// ZT0 的日历信息仍读本地墙钟：日期无法从单调的 VM 时钟推出来。
//
// 宿主相关：
//   - ZZ2 的 SDL_GetPlatform() 在 Android 构建下是 "Android"；
//   - ZZ3/ZZ5/ZZ9 的“显示模式”在无 SDL 窗口的 Flutter 宿主上就是 view area
//     （见 cmdZWriteDisplayInfo 的注释）；
//   - ZZ10 的全屏标志保存在 cmdZFullscreen，实际显示方式由宿主 UI 决定；
//   - ZK 的换盘提示在 Android 上没有可换介质，只消费参数；
//   - ZC 0 的 VSP 调色板 bank 覆盖和 ZG 的 CG 载入计数数组没有 gfx 侧入口，
//     分别保存在 cmdZVspPaletteBank / cmdZCGLoadCountVar 里（见各自注释）。
//
// TRACE() 调试日志省略；上游 sys_message(2,...) 的调试输出保留为 logInfo。
package engine

import (
	"os"
	"time"

	"kizuna/enginego/brand/xsystem35/gfx"
)

// ---- 计时器（cmdz.c 的 counters[257]） ----

// cmdZCounter 对应上游 static struct { uint32_t base; int divisor; }。
type cmdZCounter struct {
	base    uint32
	divisor int
}

// cmdZCounters：索引 0 用于 ZT 1-5，1..256 用于 ZT 10-11。
var cmdZCounters [257]cmdZCounter

// cmdZResetCounter 对应 reset_counter。
func (e *Engine) cmdZResetCounter(num, divisor, offset int) {
	if num < 0 || num >= len(cmdZCounters) {
		return
	}
	// 上游是 uint32 减法：offset 大于当前 ticks 时同样回绕，必须保留。
	cmdZCounters[num].base = uint32(e.nowMS) - uint32(offset)
	cmdZCounters[num].divisor = divisor
}

// cmdZGetCounter 对应 get_counter：先报告计时器检查事件（供忙循环让出），
// 再返回从 base 起的无符号毫秒差。
func (e *Engine) cmdZGetCounter(num int) uint32 {
	e.schedOnEvent(schedTimerCheck)
	if num < 0 || num >= len(cmdZCounters) {
		return 0
	}
	return uint32(e.nowMS) - cmdZCounters[num].base
}

// cmdzReset 对应 cmdz_reset：VM 重置时清空全部计时器。
func (e *Engine) cmdzReset() {
	cmdZCounters = [257]cmdZCounter{}
}

// ---- 变量写入辅助 ----

// cmdZStoreVar 把值写回命令参数解析出的变量。
//
// 上游直接解引用 vmvar_t*，越界时是野指针写；Go 里 v_ref 越界返回 nil，
// 必须检查后跳过（同 cmd_check.c 的 letVar 处理方式）。赋值到 vmvar_t
// 本身就是 uint16 截断，与上游一致。
func (e *Engine) cmdZStoreVar(v *VMVar, val int) {
	if v == nil {
		e.logWarning("cmdz: variable is NULL")
		return
	}
	*v = VMVar(val)
}

// cmdZWriteRef 从 ref 起连续写 values，对应上游对 vmvar_t* 的 var[i] 写。
//
// 上游是裸指针，越过页尾会写坏相邻内存；Go 必须按页边界截断并告警。
func (e *Engine) cmdZWriteRef(ref *VarRef, values []int) {
	for i, v := range values {
		r := *ref
		r.Index += i
		p := e.vResolveRef(&r)
		if p == nil {
			e.logWarning("cmdz: variable index out of range (page=%d index=%d)", r.Page, r.Index)
			return
		}
		*p = VMVar(v)
	}
}

// ---- 显示参数 ----

// commandZC 对应 commandZC：修改系统/消息/选择窗口的显示参数。
func (e *Engine) commandZC() {
	m := e.getCaliValue()
	n := e.getCaliValue()

	switch m {
	case 0:
		// 上游 cg_vspPB = n：VSP 调色板 bank 覆盖。
		e.cg.vspPB = n
	case 1:
		e.Msg.MsgFontColor = n
	case 2:
		e.Sel.MsgFontColor = n
	case 3:
		e.Sel.WinFrameColor = n
	case 4:
		e.Sel.WinBackgroundColor = n
	case 5:
		e.Msg.WinFrameColor = n
	case 6:
		e.Msg.WinBackgroundColor = n
	case 7:
		e.Msg.HitAnyKeyMsgColor = n
	case 10:
		e.Sel.EncloseType = n
	case 11:
		e.Sel.SelectedElementColor = n
	case 13:
		e.Msg.WinBackgroundTransparent = n
	case 14:
		e.Sel.WinBackgroundTransparent = n
	case 15:
		e.selSetDefaultElement(n)
	default:
		e.logWarning("commandZC(): Unknown Command (%d)", m)
	}
}

// commandZM 对应 commandZM：设置消息文字大小，上限 100。
func (e *Engine) commandZM() {
	size := e.getCaliValue()

	if size > 100 {
		e.logWarning("msg font size force to 100 from %d", size)
		size = 100
	}
	e.Msg.MsgFontSize = size
}

// commandZS 对应 commandZS：设置选择肢文字大小。
func (e *Engine) commandZS() {
	e.Sel.MsgFontSize = e.getCaliValue()
}

// commandZB 对应 commandZB：设置消息文字字重。
func (e *Engine) commandZB() {
	weight := e.getCaliValue()

	if weight > 5 {
		e.AGS.FontWeight = gfx.FontWeightBold
	} else {
		e.AGS.FontWeight = gfx.FontWeightNormal
	}
}

// commandZH 对应 commandZH：全角/半角转换模式。
func (e *Engine) commandZH() {
	e.sysSetHankakuMode(e.getCaliValue())
}

// commandZW 对应 commandZW：控制消息等待（CAPS 内部状态）。
func (e *Engine) commandZW() {
	sw := e.getCaliValue()

	if sw < 256 {
		// System 3.5 的 ZW 1 不能关闭消息等待，Rance 2 依赖这个 bug。
		if gameID == gameRance2 {
			sw = 2
		}
		e.messageWaitEnable = (sw & 0xff) > 1
		e.messageWaitCancelled = false
	} else {
		e.messageWaitTime = sw & 0xff
		e.messageWaitCancel = sw&0x200 != 0
	}
}

// commandZL 对应 commandZL：消息文字行间距（像素）。
func (e *Engine) commandZL() {
	e.Msg.LineIncrement = e.getCaliValue()
}

// commandZE 对应 commandZE：选择肢结束后是否清空消息窗。
func (e *Engine) commandZE() {
	e.Sel.ClearMsgWindow = e.getCaliValue() != 0
}

// commandZF 对应 commandZF：选择肢窗口尺寸是随内容变化还是固定。
func (e *Engine) commandZF() {
	switch e.getCaliValue() {
	case 0:
		e.Sel.WinResizeHeight = true
	case 1:
		e.Sel.WinResizeHeight = false
	case 2:
		e.Sel.WinResizeWidth = false
	case 3:
		e.Sel.WinResizeWidth = true
	}
}

// commandZD 对应 commandZD：调试输出/清零变量。
func (e *Engine) commandZD() {
	c0 := int(e.slGetc())
	sw := 0

	switch c0 {
	case 0, 1:
		sw = e.getCaliValue()
	case 2:
		sw = e.getCaliValue()
		// 上游 sys_message(2, "[DEBUG] %s\n", toUTF8(svar_get(sw)))。
		e.logInfo("[DEBUG] %s", e.toUTF8(e.svarGet(sw)))
	case 3:
		sw = e.getCaliValue()
		e.logInfo("[DEBUG] %d", sw)
	case 4:
		v := e.getCaliVariable()
		e.cmdZStoreVar(v, 0)
	}
}

// ---- 计时器命令 ----

// commandZT0 对应 commandZT0：把当前日期时间写进 7 个连续变量。
func (e *Engine) commandZT0() {
	sv := e.slGetIndex()

	// ZT 0,1 対策 for DALK：这两个字节不是变量表达式，而是“清零计时器”。
	c1 := e.slGetc()
	c2 := e.slGetc()
	if c1 == 0x41 && c2 == 0x7f {
		e.cmdZResetCounter(0, 1, 0)
		return
	}
	e.slJmpNear(sv)

	// 上游是 getCaliVariable（不取 ref）。写 var[0..6] 需要连续槽位，
	// 这里用 getCaliArray：读取的字节序列与 getCaliVariable 完全一致。
	var ref VarRef
	if !e.getCaliArray(&ref) {
		return
	}

	now := time.Now()
	// 上游 localtime 的 tm_year 是自 1900 起的年数、tm_mon/tm_wday 从 0 开始；
	// Go 的 Year/Month/Weekday 已经是最终值，只需给月与星期 +1。
	e.cmdZWriteRef(&ref, []int{
		now.Year(),
		int(now.Month()),
		now.Day(),
		now.Hour(),
		now.Minute(),
		now.Second(),
		1 + int(now.Weekday()),
	})
}

// commandZT1 对应 commandZT1：用 n 清零计时器 0。
func (e *Engine) commandZT1() {
	e.cmdZResetCounter(0, 1, e.getCaliValue())
}

// commandZT2 对应 commandZT2：1/10 秒计时器。
func (e *Engine) commandZT2() {
	v := e.getCaliVariable()
	val := int(e.cmdZGetCounter(0) / 100)
	e.cmdZStoreVar(v, val&0xffff)
}

// commandZT3 对应 commandZT3：1/30 秒计时器。
func (e *Engine) commandZT3() {
	v := e.getCaliVariable()
	// get_counter 是 uint32，*3 也必须按 uint32 回绕（上游同样）。
	val := int(e.cmdZGetCounter(0) * 3 / 100)
	e.cmdZStoreVar(v, val&0xffff)
}

// commandZT4 对应 commandZT4：1/60 秒计时器。
func (e *Engine) commandZT4() {
	v := e.getCaliVariable()
	val := int(e.cmdZGetCounter(0) * 3 / 50)
	e.cmdZStoreVar(v, val&0xffff)
}

// commandZT5 对应 commandZT5：1/100 秒计时器。
func (e *Engine) commandZT5() {
	v := e.getCaliVariable()
	val := int(e.cmdZGetCounter(0) / 10)
	e.cmdZStoreVar(v, val&0xffff)
}

// commandZT10 对应 commandZT10：设置高精度计时器。
func (e *Engine) commandZT10() {
	num := e.getCaliValue()
	base := e.getCaliValue()
	count := e.getCaliValue()

	if num > 256 {
		e.logWarning("invalid timer id %d", num)
	} else if num == 0 {
		for i := 1; i <= 256; i++ {
			e.cmdZResetCounter(i, base, count)
		}
	} else {
		e.cmdZResetCounter(num, base, count)
	}
}

// commandZT11 对应 commandZT11：读取高精度计时器。
func (e *Engine) commandZT11() {
	num := e.getCaliValue()
	v := e.getCaliVariable()

	// 上游先读 counters[num].divisor 再检查 num > 256（越界读）。
	// Go 必须先检查，否则会 panic；num 越界时不写变量，与上游一致。
	if num < 0 || num > 256 {
		e.logWarning("invalid timer id %d", num)
		return
	}
	divisor := cmdZCounters[num].divisor
	if divisor == 0 {
		divisor = 1
	}
	e.cmdZStoreVar(v, int(e.cmdZGetCounter(num)/uint32(divisor))&0xffff)
}

// commandZT20 对应 commandZT20：不可取消的按键等待，结果写进系统变量 0。
func (e *Engine) commandZT20() {
	p1 := e.getCaliValue()
	e.SysVar[0] = VMVar(e.keyWait(p1, keywaitNoncancelable))
}

// commandZT21 对应 commandZT21：可取消的按键等待。
func (e *Engine) commandZT21() {
	p1 := e.getCaliValue()
	e.SysVar[0] = VMVar(e.keyWait(p1, keywaitCancelable))
}

// ---- 系统信息 ----

// 显示信息类别（ags.h 的 enum ags_display）。
const (
	cmdZDisplayCurrent = iota
	cmdZDisplayDIB
	cmdZDisplayViewArea
	cmdZDisplayDesktop
)

// cmdZHostDisplayDepth 是宿主显示表面的色深。
//
// Flutter 纹理是 RGBA8888，上游则取 SDL_DisplayMode 的位深；8bpp 的 DIB
// 色深只在 AGS_DISPLAY_DIB 分支返回（ZZ4）。
const cmdZHostDisplayDepth = 32

// cmdZPlatform 对应 SDL_GetPlatform()：Android 构建固定为 "Android"。
const cmdZPlatform = "Android"

// cmdZFullscreen 对应 gfx_isFullscreen() 的状态。
//
// Flutter 宿主没有 SDL 窗口，全屏/窗口化由宿主 UI 决定；VM 默认报告窗口化，
// 菜单逻辑若要切换可以修改这个变量。
var cmdZFullscreen = false

// cmdZWriteDisplayInfo 对应 write_display_info：把宽、高、色深写进 var[0..2]。
func (e *Engine) cmdZWriteDisplayInfo(ref *VarRef, display int) {
	var width, height, depth int
	switch display {
	case cmdZDisplayCurrent, cmdZDisplayDesktop:
		// 无 SDL 窗口/桌面：宿主把游戏画面铺满 view area，所以当前显示
		// 与“桌面可用区域”都按 view area 报告。
		width, height = e.AGS.ViewArea.W, e.AGS.ViewArea.H
		depth = cmdZHostDisplayDepth
	case cmdZDisplayDIB:
		// 对应 nact->ags.world_*：游戏画布的真实尺寸与色深。
		width, height, depth = e.AGS.WorldWidth, e.AGS.WorldHeight, e.AGS.WorldDepth
	case cmdZDisplayViewArea:
		width, height = e.AGS.ViewArea.W, e.AGS.ViewArea.H
		depth = cmdZHostDisplayDepth
	}
	e.cmdZWriteRef(ref, []int{width, height, depth})
}

// commandZZ0 对应 commandZZ0：退出游戏或等待退出。
func (e *Engine) commandZZ0() {
	sw := e.getCaliValue()

	if sw == 0 {
		// 上游 sys_exit(sysVar[0])：VM 里等价于请求宿主结束本次运行。
		e.IsQuit = true
	} else if sw == 1 {
		// 上游 while (!is_quit) sys_keywait(1000, 0)：每秒让出一次，直到退出。
		for !e.IsQuit {
			e.keyWait(1000, keywaitNoncancelable)
		}
	}
}

// commandZZ1 对应 commandZZ1：返回机种代码。
func (e *Engine) commandZZ1() {
	v := e.getCaliVariable()
	// 上游 #if 1 分支固定返回 1；平台相关的 5/6 分支已被 #if 1 屏蔽。
	e.cmdZStoreVar(v, 1)
}

// commandZZ2 对应 commandZZ2：平台名字符串写进字符串变量 num。
func (e *Engine) commandZZ2() {
	e.svarSet(e.getCaliValue(), cmdZPlatform)
}

// commandZZ3 对应 commandZZ3：当前显示模式（窗口尺寸/色深）。
func (e *Engine) commandZZ3() {
	var ref VarRef
	if !e.getCaliArray(&ref) {
		return
	}
	e.cmdZWriteDisplayInfo(&ref, cmdZDisplayCurrent)
}

// commandZZ4 对应 commandZZ4：DIB（游戏画布）的尺寸/色深。
func (e *Engine) commandZZ4() {
	var ref VarRef
	if !e.getCaliArray(&ref) {
		return
	}
	e.cmdZWriteDisplayInfo(&ref, cmdZDisplayDIB)
}

// commandZZ5 对应 commandZZ5：System3.5 显示区域的尺寸/色深。
func (e *Engine) commandZZ5() {
	var ref VarRef
	if !e.getCaliArray(&ref) {
		return
	}
	e.cmdZWriteDisplayInfo(&ref, cmdZDisplayViewArea)
}

// commandZZ7 对应 commandZZ7：存档盘剩余空间，固定报告 65535。
func (e *Engine) commandZZ7() {
	v := e.getCaliVariable()
	e.cmdZStoreVar(v, 65535)
}

// commandZZ8 对应 commandZZ8：内存缓冲剩余容量（上游未实现）。
func (e *Engine) commandZZ8() {
	v := e.getCaliVariable()
	// 上游 TRACE_UNIMPLEMENTED 只读参数、不写变量；保留读取副作用与日志。
	e.logInfo("ZZ8 unimplemented: memory buffer free space (var resolved = %v)", v != nil)
}

// commandZZ9 对应 commandZZ9：启动时屏幕尺寸。
func (e *Engine) commandZZ9() {
	var ref VarRef
	if !e.getCaliArray(&ref) {
		return
	}
	e.cmdZWriteDisplayInfo(&ref, cmdZDisplayDesktop)
}

// commandZZ10 对应 commandZZ10：是否全屏。
func (e *Engine) commandZZ10() {
	v := e.getCaliVariable()
	if cmdZFullscreen {
		e.cmdZStoreVar(v, 1)
	} else {
		e.cmdZStoreVar(v, 0)
	}
}

// commandZZ13 对应 commandZZ13：设置显示字体。
func (e *Engine) commandZZ13() {
	num := e.getCaliValue()
	// 上游 __EMSCRIPTEN__ 分支的 Mincho 加载在 Flutter 宿主上不需要：
	// 字体由平台提供，这里只记录字体类型。
	if num < gfx.FontTypeMax {
		e.AGS.FontType = num
	}
}

// commandZZ14 对应 commandZZ14：登录名写进字符串变量。
func (e *Engine) commandZZ14() {
	no := e.getCaliValue()
	// 上游在没有 getlogin 时用固定字符串；Android 没有登录名。
	s := "xsys35_user"

	if no <= 0 {
		return
	}
	e.svarSet(no, s)
}

// commandZG 对应 commandZG：指定 CG 载入计数数组。
func (e *Engine) commandZG() {
	v := e.getCaliVariable()
	e.cg.countVar = v
}

// commandZI 对应 commandZI：设置按键等待时各键的行为。
func (e *Engine) commandZI() {
	key := e.getCaliValue()
	mode := e.getCaliValue()
	setHakKeyMode(key, mode)
}

// commandZA 对应 commandZA：文字装饰与自动翻页。
func (e *Engine) commandZA() {
	p1 := int(e.slGetc())
	p2 := e.getCaliValue()

	switch p1 {
	case 0:
		e.AGS.TextDecorationType = p2
	case 1:
		e.AGS.TextDecorationColor = p2
	case 2, 3:
		e.Msg.AutoPageChange = p2 != 0
	default:
		e.logWarning("Unknown ZA command %d, %d", p1, p2)
	}
}

// commandZK 对应 commandZK：提示换盘。
func (e *Engine) commandZK() {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()
	str := e.slGetString(':')

	// 原版弹出“请插入磁盘”的对话框。Android/Flutter 宿主没有可换介质，
	// 这里只消费参数（剧本游标必须前进），不产生界面动作。
	_ = p1
	_ = p2
	_ = str
}

// ---- 伪随机数（randMT.c 的 MT19937 实数版） ----

// MT19937 参数，与上游 mt19937-1.c 相同。
const (
	cmdZMTN         = 624
	cmdZMTM         = 397
	cmdZMTMatrixA   = 0x9908b0df
	cmdZMTUpperMask = 0x80000000
	cmdZMTLowerMask = 0x7fffffff
)

var (
	cmdZMT [cmdZMTN]uint32
	// cmdZMTIndex == N+1 表示尚未播种（与上游 mti 初值一致）。
	cmdZMTIndex = cmdZMTN + 1
)

// cmdZSeedRand 对应 sgenrand：Knuth 线性同余初始化。
// 上游在启动时 sgenrand(getpid())；宿主/测试也可以调用它固定序列。
func cmdZSeedRand(seed uint32) {
	cmdZMT[0] = seed
	for i := 1; i < cmdZMTN; i++ {
		// uint32 乘法自动按 2^32 截断，对应上游 & 0xffffffff。
		cmdZMT[i] = 69069 * cmdZMT[i-1]
	}
	cmdZMTIndex = cmdZMTN
}

// cmdZGenrand 对应 genrand：返回 [0,1) 的均匀实数。
//
// 上游 `unsigned long` 在 64 位平台是 64 位，但所有值都被掩到 32 位，
// 因此用 uint32 与上游逐位一致。
func cmdZGenrand() float64 {
	if cmdZMTIndex >= cmdZMTN {
		if cmdZMTIndex == cmdZMTN+1 {
			// 对应 xsystem35.c 启动时的 sgenrand(getpid())；在首次使用时
			// 播种，避免依赖包初始化顺序。
			cmdZSeedRand(uint32(os.Getpid()))
		}
		mag01 := [2]uint32{0, cmdZMTMatrixA}
		kk := 0
		for ; kk < cmdZMTN-cmdZMTM; kk++ {
			y := (cmdZMT[kk] & cmdZMTUpperMask) | (cmdZMT[kk+1] & cmdZMTLowerMask)
			cmdZMT[kk] = cmdZMT[kk+cmdZMTM] ^ (y >> 1) ^ mag01[y&1]
		}
		for ; kk < cmdZMTN-1; kk++ {
			y := (cmdZMT[kk] & cmdZMTUpperMask) | (cmdZMT[kk+1] & cmdZMTLowerMask)
			cmdZMT[kk] = cmdZMT[kk+(cmdZMTM-cmdZMTN)] ^ (y >> 1) ^ mag01[y&1]
		}
		y := (cmdZMT[cmdZMTN-1] & cmdZMTUpperMask) | (cmdZMT[0] & cmdZMTLowerMask)
		cmdZMT[cmdZMTN-1] = cmdZMT[cmdZMTM-1] ^ (y >> 1) ^ mag01[y&1]
		cmdZMTIndex = 0
	}

	y := cmdZMT[cmdZMTIndex]
	cmdZMTIndex++
	y ^= y >> 11
	y ^= (y << 7) & 0x9d2c5680
	y ^= (y << 15) & 0xefc60000
	y ^= y >> 18
	return float64(y) * 2.3283064370807974e-10
}

// commandZR 对应 commandZR：产生 1..num 的乱数写进变量。
func (e *Engine) commandZR() {
	num := e.getCaliValue()
	v := e.getCaliVariable()

	if num == 0 || num == 1 {
		e.cmdZStoreVar(v, num)
	} else {
		// 上游 (int)(genrand() * num) + 1，genrand() < 1 保证结果 <= num。
		e.cmdZStoreVar(v, int(cmdZGenrand()*float64(num))+1)
	}
}

// commandZU 对应 commandZU：切换字符编码（xsystem35 扩展）。
func (e *Engine) commandZU() {
	sw := e.getCaliValue()
	// CHARACTER_ENCODING_MAX == UTF8。
	if sw <= int(UTF8) {
		e.sysSetCharacterEncoding(CharacterEncoding(sw))
	}
}
