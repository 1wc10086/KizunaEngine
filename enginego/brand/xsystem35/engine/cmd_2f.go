// 2F 扩展命令族：cmd2F.c 的忠实移植。
//
// 对应上游 src/cmd2F.c（0x2f 前缀的子命令族，由 execSmallCommand 的 '/'
// 分派表调用）。本文件实现 cmd2F.c 里的全部 commands2FXX 以及 cmd2F_reset。
//
// 边界：
//   - 0x60 子命令在上游是独立文件 cmd2F60.c，不属于本文件；exec.go 仍按
//     cmd_check.c 的结构分派到 commands2F60（由负责该文件的移植提供）。
//   - 图形/文字走 gfx.AGS，音频走 MusicEngine，剧本读取走 Engine 的
//     sl*/cali 原语；本文件不直接碰像素与解码器。
//   - grEffectMoveView_step 是 cmd2F.c 里的 static 回调，已内联进
//     commands2F5E（没有跨文件用途）。
//
// 上游 static 状态在 Go 里的映射（包级变量，cmd2F 前缀）：
//
//	cb_sel_init_page      -> cmd2FSelInitPage
//	cb_sel_init_address   -> cmd2FSelInitAddress
//	REGREADSTRING_RESULT  -> cmd2FRegReadStringResult
//	clip_window           -> cmd2FClipWindow
//	fnctbl[FCTBL_MAX]     -> cmd2FFnctbl / cmd2FFnctblMax
//	nact->patch_g0        -> patchG0
//
// patch_ec / patch_emen 复用 cmd_e.go 已定义的 patchEC / patchEmen。
//
// 与上游的差异（只限 Go 无法表达 C 未定义行为、或宿主接管窗口的地方）：
//   - 上游对 NULL 变量指针直接解引用；这里忽略写回（cmd2FVarSet）。
//   - 数据表指针越过缓冲时上游是野指针；这里把切片夹到末尾并告警。
//   - 消息框和字符串输入框由宿主绘制，脚本协程等到玩家确认或取消才继续。
package engine

import (
	"runtime"
	"strings"

	"kizuna/enginego/brand/xsystem35/ald"
	"kizuna/enginego/brand/xsystem35/gfx"
)

// ---- cmd2F.c 的 static 状态 ----

// cmd2FSelInitPage/cmd2FSelInitAddress 对应 cb_sel_init_page/cb_sel_init_address：
// 选择窗口打开时的初始化回调（2F45 设置，2F46 清除，2F47 调用）。
var (
	cmd2FSelInitPage    int
	cmd2FSelInitAddress int
)

// cmd2FRegReadStringResult 对应 REGREADSTRING_RESULT：假的“注册表读取结果”。
// 游戏拿它判断光盘/安装是否存在（2F87 写入，2F88 比较）。
const cmd2FRegReadStringResult = "*regReadString*"

// cmd2FClipWindow 对应 static SDL_Rect clip_window（2F54 设置，2F55 取交集）。
// 初值全 0：第一次 mathSetClipWindow 之前，mathClip 与它的交集必然为空。
var cmd2FClipWindow gfx.Rect

// cmd2FFnctblMax 对应 FCTBL_MAX。
const cmd2FFnctblMax = 1024

// cmd2FFncallTable 对应 fncall_table：函数号到剧本位置的映射。
type cmd2FFncallTable struct {
	page  int
	index int
}

// cmd2FFnctbl 对应 static fncall_table fnctbl[FCTBL_MAX]（2F66-2F69）。
var cmd2FFnctbl [cmd2FFnctblMax]cmd2FFncallTable

// patchG0 对应 nact->patch_g0（2F86 设置）。cmd_e.go 里已有 patchEC/patchEmen，
// G0 目前只在这里出现，所以定义在本文件。
var patchG0 bool

// ---- 变量指针辅助 ----

// cmd2FVarValue 读取变量指针的值；NULL 在上游会崩溃，这里按 0 处理。
func cmd2FVarValue(p *VMVar) int {
	if p == nil {
		return 0
	}
	return int(*p)
}

// cmd2FVarSet 写回变量；vmvar_t 是 uint16，写回时显式截断（Go 不会自动截断）。
func cmd2FVarSet(p *VMVar, v int) {
	if p != nil {
		*p = VMVar(v)
	}
}

// cmd2FVarAdd 对应 C 的 *p += delta：整数提升后按 uint16 截断。
func cmd2FVarAdd(p *VMVar, delta int) {
	if p != nil {
		*p = VMVar(int(*p) + delta)
	}
}

// ---- 音频 ----

// commands2F0A 对应 cmd2F.c 的 commands2F0A：WAV 数据读入通道（wavLoad）。
func (e *Engine) commands2F0A() {
	eCh := e.getCaliValue()
	eLinkNum := e.getCaliValue()

	e.Music.WavLoad(eCh, eLinkNum)
}

// commands2F0B 对应 commands2F0B：播放 WAV（wavPlay）。
func (e *Engine) commands2F0B() {
	eCh := e.getCaliValue()
	eLoopFlag := e.getCaliValue()

	e.Music.WavPlay(eCh, eLoopFlag)
}

// commands2F0C 对应 commands2F0C：停止 WAV（wavStop）。
func (e *Engine) commands2F0C() {
	eCh := e.getCaliValue()

	e.Music.WavStop(eCh)
}

// commands2F0D 对应 commands2F0D：卸载 WAV（wavUnload）。
func (e *Engine) commands2F0D() {
	eCh := e.getCaliValue()

	e.Music.WavUnload(eCh)
}

// commands2F0E 对应 commands2F0E：通道是否在播放（wavIsPlay）。
// 上游把播放位置 0/65535 视为“未播放”，这是 mus 层的哨兵值。
func (e *Engine) commands2F0E() {
	eCh := e.getCaliValue()
	vResult := e.getCaliVariable()

	pos := e.Music.WavGetPlayPosition(eCh)
	if pos == 0 || pos == 65535 {
		cmd2FVarSet(vResult, 0)
	} else {
		cmd2FVarSet(vResult, 1)
	}
}

// commands2F0F 对应 commands2F0F：开始 WAV 淡出（wavFade）。
func (e *Engine) commands2F0F() {
	eCh := e.getCaliValue()
	eTime := e.getCaliValue()
	eVolume := e.getCaliValue()
	eStopFlag := e.getCaliValue()

	e.Music.WavFadeoutStart(eCh, eTime, eVolume, eStopFlag)
}

// commands2F10 对应 commands2F10：WAV 是否正在淡出（wavIsFade）。
func (e *Engine) commands2F10() {
	eCh := e.getCaliValue()
	vResult := e.getCaliVariable()

	if e.Music.WavFadeoutGetState(eCh) {
		cmd2FVarSet(vResult, 1)
	} else {
		cmd2FVarSet(vResult, 0)
	}
}

// commands2F11 对应 commands2F11：停止 WAV 淡出（wavStopFade）。
func (e *Engine) commands2F11() {
	eCh := e.getCaliValue()

	e.Music.WavFadeoutStop(eCh)
}

// commands2F12 对应 commands2F12：调试输出一段文本（trace）。
func (e *Engine) commands2F12() {
	sText := e.slGetString(0)

	e.logInfo("trace %s", sText)
}

// commands2F13 对应 commands2F13（wav3DSetPos）。
// 上游只读参数并打印 TRACE_UNIMPLEMENTED，没有 3D 音效实现；参数必须照读，
// 否则剧本游标会错位。
func (e *Engine) commands2F13() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// commands2F14 对应 commands2F14（wav3DCommit）：上游未实现。
func (e *Engine) commands2F14() {
	// no-op：上游只有 TRACE_UNIMPLEMENTED。
}

// commands2F15 对应 commands2F15（wav3DGetPos）：未实现，三个结果变量写 0。
func (e *Engine) commands2F15() {
	e.getCaliValue()
	eX := e.getCaliVariable()
	eY := e.getCaliVariable()
	eZ := e.getCaliVariable()

	cmd2FVarSet(eX, 0)
	cmd2FVarSet(eY, 0)
	cmd2FVarSet(eZ, 0)
}

// commands2F16 对应 commands2F16（wav3DSetPosL）：上游未实现。
func (e *Engine) commands2F16() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// commands2F17 对应 commands2F17（wav3DGetPosL）：未实现，三个结果变量写 0。
func (e *Engine) commands2F17() {
	vX := e.getCaliVariable()
	vY := e.getCaliVariable()
	vZ := e.getCaliVariable()

	cmd2FVarSet(vX, 0)
	cmd2FVarSet(vY, 0)
	cmd2FVarSet(vZ, 0)
}

// commands2F18 对应 commands2F18（wav3DFadePos）：上游未实现。
func (e *Engine) commands2F18() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// commands2F19 对应 commands2F19（wav3DIsFadePos）：未实现，结果写 0。
func (e *Engine) commands2F19() {
	e.getCaliValue()
	vResult := e.getCaliVariable()

	cmd2FVarSet(vResult, 0)
}

// commands2F1A 对应 commands2F1A（wav3DStopFadePos）：上游未实现。
func (e *Engine) commands2F1A() {
	e.getCaliValue()
}

// commands2F1B 对应 commands2F1B（wav3DFadePosL）：上游未实现。
func (e *Engine) commands2F1B() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// commands2F1C 对应 commands2F1C（wav3DIsFadePosL）：未实现，结果写 0。
func (e *Engine) commands2F1C() {
	vResult := e.getCaliVariable()

	cmd2FVarSet(vResult, 0)
}

// commands2F1D 对应 commands2F1D（wav3DStopFadePosL）：上游未实现。
func (e *Engine) commands2F1D() {
	// no-op：上游只有 TRACE_UNIMPLEMENTED。
}

// commands2F1E 对应 commands2F1E：播放 PCM（sndPlay）。编号 <= 0 时忽略。
func (e *Engine) commands2F1E() {
	eLinkNum := e.getCaliValue()
	eLoop := e.getCaliValue()

	if eLinkNum > 0 {
		e.Music.PCMStart(eLinkNum, eLoop)
	}
}

// commands2F1F 对应 commands2F1F：停止 PCM（sndStop），参数固定 0（立即）。
func (e *Engine) commands2F1F() {
	e.Music.PCMStop(0)
}

// commands2F20 对应 commands2F20：PCM 播放位置（sndIsPlay）。
func (e *Engine) commands2F20() {
	vResult := e.getCaliVariable()

	if vResult != nil {
		e.Music.PCMGetPlayPosition(vResult)
	}
}

// commands2F21 对应 commands2F21：把剧本里的字符串送进消息窗。
func (e *Engine) commands2F21() {
	str := e.slGetString(0)

	e.sysAddMsg(str)
}

// commands2F2D 对应 commands2F2D：若 WAV 通道在播放，等待 eTime 毫秒。
func (e *Engine) commands2F2D() {
	eCh := e.getCaliValue()
	eTime := e.getCaliValue()

	e.Music.WavWaitTime(eCh, eTime)
}

// commands2F2E 对应 commands2F2E：WAV 播放位置（wavGetPlayPos）。
func (e *Engine) commands2F2E() {
	eCh := e.getCaliValue()
	vTime := e.getCaliVariable()

	cmd2FVarSet(vTime, e.Music.WavGetPlayPosition(eCh))
}

// commands2F2F 对应 commands2F2F：等待 WAV 播放结束（wavWaitEnd）。
// 无限循环时只等第一遍结束，语义在 mus 层。
func (e *Engine) commands2F2F() {
	eCh := e.getCaliValue()

	e.Music.WavWaitEnd(eCh)
}

// commands2F30 对应 commands2F30：WAV 总时长（wavGetWavTime）。
func (e *Engine) commands2F30() {
	eCh := e.getCaliValue()
	vTime := e.getCaliVariable()

	cmd2FVarSet(vTime, e.Music.WavWavTime(eCh))
}

// ---- 选择窗口回调 ----

// commands2F31 对应 commands2F31：设置选择确认时的回调（menuSetCbkSelect）。
func (e *Engine) commands2F31() {
	fPage := e.slGetw()
	fIndex := e.slGetaddr()

	e.selSetCallback(1, fPage, fIndex)
}

// commands2F32 对应 commands2F32：设置选择取消时的回调（menuSetCbkCancel）。
func (e *Engine) commands2F32() {
	fPage := e.slGetw()
	fIndex := e.slGetaddr()

	e.selSetCallback(2, fPage, fIndex)
}

// commands2F33 对应 commands2F33：清除选择确认回调（menuClearCbkSelect）。
func (e *Engine) commands2F33() {
	e.selSetCallback(1, 0, 0)
}

// commands2F34 对应 commands2F34：清除选择取消回调（menuClearCbkCancel）。
func (e *Engine) commands2F34() {
	e.selSetCallback(2, 0, 0)
}

// commands2F35 对应 commands2F35（wav3DSetMode）：上游未实现。
func (e *Engine) commands2F35() {
	e.getCaliValue()
	e.getCaliValue()
}

// ---- 图形 ----

// commands2F36 对应 commands2F36：缩放拷贝（grCopyStrerch）。
// 上游把 eMode 只用于 TRACE，实际传给 ags_scaledCopyArea 的 mirror 是 0。
func (e *Engine) commands2F36() {
	eDestX := e.getCaliValue()
	eDestY := e.getCaliValue()
	eDestWidth := e.getCaliValue()
	eDestHeight := e.getCaliValue()
	eSrcX := e.getCaliValue()
	eSrcY := e.getCaliValue()
	eSrcWidth := e.getCaliValue()
	eSrcHeight := e.getCaliValue()
	e.getCaliValue() // eMode：仅调试输出

	e.AGS.ScaledCopyArea(eSrcX, eSrcY, eSrcWidth, eSrcHeight,
		eDestX, eDestY, eDestWidth, eDestHeight, 0)
	e.AGS.UpdateArea(eDestX, eDestY, eDestWidth, eDestHeight)
}

// commands2F37 对应 commands2F37（grFilterRect）：上游未实现。
func (e *Engine) commands2F37() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// commands2F38 对应 commands2F38：清空滚轮计数（iptClearWheelCount）。
func (e *Engine) commands2F38() {
	e.clearWheelInfo()
}

// commands2F39 对应 commands2F39：读取滚轮计数（iptGetWheelCount）。
// 两个变量可能指向同一格：上游先写 forward 再写 back，这里保持同样顺序。
func (e *Engine) commands2F39() {
	vForward := e.getCaliVariable()
	vBack := e.getCaliVariable()

	var forward, back VMVar
	e.getWheelInfo(&forward, &back)
	cmd2FVarSet(vForward, int(forward))
	cmd2FVarSet(vBack, int(back))
}

// commands2F3A 对应 commands2F3A：选择窗口的字号（menuGetFontSize）。
func (e *Engine) commands2F3A() {
	vSize := e.getCaliVariable()

	cmd2FVarSet(vSize, e.Sel.MsgFontSize)
}

// commands2F3B 对应 commands2F3B：消息窗口的字号（msgGetFontSize）。
func (e *Engine) commands2F3B() {
	vSize := e.getCaliVariable()

	cmd2FVarSet(vSize, e.Msg.MsgFontSize)
}

// commands2F3C 对应 commands2F3C：字符串变量的字符类型（strGetCharType）。
func (e *Engine) commands2F3C() {
	eNum := e.getCaliValue()
	ePos := e.getCaliValue()
	vResult := e.getCaliVariable()

	cmd2FVarSet(vResult, e.svarGetCharType(eNum, ePos))
}

// commands2F3D 对应 commands2F3D：字符串的显示宽度（strGetLengthASCII）。
func (e *Engine) commands2F3D() {
	eNum := e.getCaliValue()
	vResult := e.getCaliVariable()

	cmd2FVarSet(vResult, e.svarWidth(eNum))
}

// commands2F3E 对应 commands2F3E（sysWinMsgLock）：上游空操作。
func (e *Engine) commands2F3E() {
	// no-op：窗口锁定由宿主 UI 负责。
}

// commands2F3F 对应 commands2F3F（sysWinMsgUnlock）：上游空操作。
func (e *Engine) commands2F3F() {
	// no-op：窗口锁定由宿主 UI 负责。
}

// commands2F40 对应 commands2F40：统计数组前 eCount 个元素里等于 eNum 的个数
// （aryCmpCount）。上游用指针遍历数组；这里用 VarRef 递增下标定位，
// 越界元素按 0 参与比较（上游是未定义行为）。
func (e *Engine) commands2F40() {
	var ary VarRef
	e.getCaliArray(&ary)
	eCount := e.getCaliValue()
	eNum := e.getCaliValue()
	var result VarRef
	e.getCaliArray(&result)

	cnt := 0
	for i := 0; i < eCount; i++ {
		r := ary
		r.Index += i
		if cmd2FVarValue(e.vResolveRef(&r)) == eNum {
			cnt++
		}
	}
	if p := e.vResolveRef(&result); p != nil {
		*p = VMVar(cnt)
	}
}

// commands2F41 对应 commands2F41：把数组前 eNumof 个元素里等于 eNum 的项
// 改成 eTransNum，最多改 eMaxTrans 个，返回实际个数（aryCmpTrans）。
func (e *Engine) commands2F41() {
	var ary VarRef
	e.getCaliArray(&ary)
	eNumof := e.getCaliValue()
	eNum := e.getCaliValue()
	eTransNum := e.getCaliValue()
	eMaxTrans := e.getCaliValue()
	var result VarRef
	e.getCaliArray(&result)

	cnt := 0
	for i := 0; i < eNumof; i++ {
		r := ary
		r.Index += i
		p := e.vResolveRef(&r)
		if p == nil || int(*p) != eNum {
			continue
		}
		*p = VMVar(eTransNum)
		cnt++
		if cnt >= eMaxTrans {
			break
		}
	}
	if p := e.vResolveRef(&result); p != nil {
		*p = VMVar(cnt)
	}
}

// commands2F42 对应 commands2F42（grBlendColorRect）：上游未实现。
func (e *Engine) commands2F42() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// commands2F43 对应 commands2F43：画填充圆（grDrawFillCircle）。
// 上游用直径作为刷新区域的长和宽，这里保持一致。
func (e *Engine) commands2F43() {
	eX := e.getCaliValue()
	eY := e.getCaliValue()
	eLength := e.getCaliValue()
	eColor := e.getCaliValue()

	e.AGS.FillCircle(eX, eY, eLength, uint32(eColor))
	e.AGS.UpdateArea(eX, eY, eLength, eLength)
}

// ---- 选择窗口初始化回调 ----

// commands2F45 对应 commands2F45：设置选择窗口打开时的初始化回调
// （menuSetCbkInit）。
func (e *Engine) commands2F45() {
	fPage := e.slGetw()
	fIndex := e.slGetaddr()

	cmd2FSelInitPage = fPage
	cmd2FSelInitAddress = fIndex
}

// commands2F46 对应 commands2F46：清除初始化回调（menuClearCbkInit）。
// 上游只清 page，address 留着不用；这里同样处理。
func (e *Engine) commands2F46() {
	cmd2FSelInitPage = 0
}

// commands2F47 对应 commands2F47：如果设置了初始化回调，就在当前位置调用它
// （new ]）。先 sl_jmpNear(sl_getIndex()) 是为了让回调返回后从当前地址继续。
func (e *Engine) commands2F47() {
	if cmd2FSelInitPage != 0 {
		e.slJmpNear(e.slGetIndex())
		e.slCallFar2(cmd2FSelInitPage-1, cmd2FSelInitAddress)
	}
}

// commands2F48 对应 commands2F48（sysOpenShell）：上游未实现。
func (e *Engine) commands2F48() {
	e.slGetString(0)
}

// commands2F49 对应 commands2F49（sysAddWebMenu）：上游未实现。
func (e *Engine) commands2F49() {
	e.slGetString(0)
	e.slGetString(0)
}

// commands2F4A 对应 commands2F4A：设置鼠标移动时间（iptSetMoveCursorTime）。
func (e *Engine) commands2F4A() {
	eTime := e.getCaliValue()

	e.AGS.SetCursorMoveTime(eTime)
}

// commands2F4B 对应 commands2F4B：读取鼠标移动时间（iptGetMoveCursorTime）。
func (e *Engine) commands2F4B() {
	vTime := e.getCaliVariable()

	cmd2FVarSet(vTime, e.AGS.GetCursorMoveTime())
}

// commands2F4C 对应 grBlt：把世界画布矩形贴到窗口坐标。
func (e *Engine) commands2F4C() {
	dx := e.getCaliValue()
	dy := e.getCaliValue()
	x := e.getCaliValue()
	y := e.getCaliValue()
	w := e.getCaliValue()
	h := e.getCaliValue()
	e.AGS.BlitToWindow(gfx.Rect{X: x, Y: y, W: w, H: h}, dx, dy)
}

// ---- 平台/补丁/裁剪窗口 ----

// commands2F52 对应 sysGetOSName，保留 SDL 给脚本的常见平台名。
func (e *Engine) commands2F52() {
	num := e.getCaliValue()
	if num == 0 {
		return
	}
	name := runtime.GOOS
	switch name {
	case "android":
		name = "Android"
	case "darwin":
		name = "Mac OS X"
	case "ios":
		name = "iOS"
	case "linux":
		name = "Linux"
	case "windows":
		name = "Windows"
	}
	e.svarSet(num, name)
}

// commands2F53 对应 commands2F53：patch_ec 开关（patchEC）。
//
// cmd_e.go 的 effectivePatchEC 是惰性初始化的：如果脚本在第一条 EC 之前
// 设置它，而这里只写 patchEC，默认值会把它覆盖。所以同时锁定初始化标志。
func (e *Engine) commands2F53() {
	eFlag := e.getCaliValue()

	patchEC = eFlag == 1
	patchECInited = true
}

// commands2F54 对应 commands2F54：设置数学裁剪窗口（mathSetClipWindow）。
func (e *Engine) commands2F54() {
	eX := e.getCaliValue()
	eY := e.getCaliValue()
	eWidth := e.getCaliValue()
	eHeight := e.getCaliValue()

	cmd2FClipWindow = gfx.Rect{X: eX, Y: eY, W: eWidth, H: eHeight}
}

// commands2F55 对应 commands2F55：把目标矩形与裁剪窗口求交，并把修正后的
// 源坐标/目标坐标/尺寸写回六个变量（mathClip）。
//
// 注意读写顺序：上游先把 r 的六个字段读出来，再依次写 sx/sy/dx/dy/w/h。
// 变量可能互相重叠，所以不能先把结果算进局部变量再统一写回。
func (e *Engine) commands2F55() {
	vDx := e.getCaliVariable()
	vDy := e.getCaliVariable()
	vSx := e.getCaliVariable()
	vSy := e.getCaliVariable()
	vWidth := e.getCaliVariable()
	vHeight := e.getCaliVariable()

	dx := cmd2FVarValue(vDx)
	dy := cmd2FVarValue(vDy)
	r := gfx.Rect{
		X: dx,
		Y: dy,
		W: cmd2FVarValue(vWidth),
		H: cmd2FVarValue(vHeight),
	}
	if res, ok := gfx.Intersect(r, cmd2FClipWindow); ok {
		cmd2FVarAdd(vSx, res.X-dx)
		cmd2FVarAdd(vSy, res.Y-dy)
		cmd2FVarSet(vDx, res.X)
		cmd2FVarSet(vDy, res.Y)
		cmd2FVarSet(vWidth, res.W)
		cmd2FVarSet(vHeight, res.H)
	} else {
		cmd2FVarSet(vWidth, 0)
		cmd2FVarSet(vHeight, 0)
	}
}

// ---- 字符串输入/检查/消息框 ----

// commands2F57 对应 strInputDlg。确认后回写字符串及字符数，取消以 65535 告知剧本。
func (e *Engine) commands2F57() {
	title := e.slGetString(0)
	strVar := e.getCaliValue()
	maxLength := e.getCaliValue()
	result := e.getCaliVariable()

	e.mBeginTextInput(e.decodeDialogLiteral(title), e.toUTF8(e.svarGet(strVar)), maxLength, false, 0, 0, 0)
	e.mWaitTextInput()
	text, accepted := e.mFinishTextInput()
	if !accepted {
		cmd2FVarSet(result, 65535)
		return
	}
	encoded, err := e.encodePromptText(text)
	if err != nil {
		// 剧本字段必须保持其原始码页，不能把不可编码的字符写成 UTF-8。
		cmd2FVarSet(result, 65535)
		return
	}
	e.svarSet(strVar, encoded)
	cmd2FVarSet(result, e.svarLength(strVar))
}

// commands2F58 对应 commands2F58：字符串是否含半角字符（strCheckASCII）。
func (e *Engine) commands2F58() {
	eNum := e.getCaliValue()
	vResult := e.getCaliVariable()

	cmd2FVarSet(vResult, int(boolVar(gfx.SjisHasHankaku(e.svarGet(eNum)))))
}

// commands2F59 对应 commands2F59：字符串是否含全角字符（strCheckSJIS）。
func (e *Engine) commands2F59() {
	eNum := e.getCaliValue()
	vResult := e.getCaliVariable()

	cmd2FVarSet(vResult, int(boolVar(gfx.SjisHasZenkaku(e.svarGet(eNum)))))
}

// commands2F5A 显示脚本内的提示。参考实现等待用户确认后才继续指令流。
func (e *Engine) commands2F5A() {
	e.showScriptMessage(e.gameTitle, e.decodeDialogLiteral(e.slGetString(0)))
}

// commands2F5B 显示字符串变量中的提示。
func (e *Engine) commands2F5B() {
	e.showScriptMessage(e.gameTitle, e.toUTF8(e.svarGet(e.getCaliValue())))
}

// commands2F5C 对应 commands2F5C：带 alpha 的阴影拷贝（grCopyUseAMapUseA）。
func (e *Engine) commands2F5C() {
	eDestX := e.getCaliValue()
	eDestY := e.getCaliValue()
	eSrcX := e.getCaliValue()
	eSrcY := e.getCaliValue()
	eWidth := e.getCaliValue()
	eHeight := e.getCaliValue()
	eAlpha := e.getCaliValue()

	e.AGS.CopyAreaShadowWithRate(eSrcX, eSrcY, eWidth, eHeight, eDestX, eDestY, eAlpha)
}

// commands2F5D 对应 commands2F5D（grSetCEParam）：上游未实现。
func (e *Engine) commands2F5D() {
	e.getCaliValue()
	e.getCaliValue()
}

// commands2F5E 对应 commands2F5E：把 view area 从当前位置平滑移动到 (eX,eY)
// （grEffectMoveView）。
//
// 上游 ags_runEffect 是一个按真实时钟推进的动画循环：每帧调用
// grEffectMoveView_step，然后 keywait 约 16ms；cancelable 时有按键就提前结束，
// 最后再画一帧 progress=1.0。这里用 e.nowMS（宿主推进的 VM 时钟）复刻，
// 等待走 e.keyWait 阻塞原语。
func (e *Engine) commands2F5E() {
	eX := e.getCaliValue()
	eY := e.getCaliValue()
	eTime := e.getCaliValue()
	eFlag := e.getCaliValue()

	originX, originY := e.AGS.ViewArea.X, e.AGS.ViewArea.Y
	viewW, viewH := e.AGS.ViewArea.W, e.AGS.ViewArea.H
	step := func(progress float64) {
		// C 里是 int + float 之后再截断，必须整体用 float 计算；
		// 先截断乘积再相加会在负方向上差 1 像素。
		x := int(float64(originX) + float64(eX-originX)*progress)
		y := int(float64(originY) + float64(eY-originY)*progress)
		e.AGS.SetViewArea(x, y, viewW, viewH)
		e.AGS.UpdateFull()
	}

	cancelable := eFlag != 0
	flags := keywaitNoncancelable
	if cancelable {
		flags = keywaitCancelable
	}
	start := e.nowMS
	for t := 0; t < eTime; {
		step(float64(t) / float64(eTime))
		key := e.keyWait(16, flags)
		if cancelable && key != 0 {
			// 上游把取消键存进 nact->waitcancel_key；Engine 没有该字段，
			// 键已被 keyWait 消费，这里直接结束动画。
			break
		}
		t = int(e.nowMS - start)
	}
	step(1.0)
}

// commands2F5F 对应 commands2F5F（cgSetCacheSize）：上游未实现。
func (e *Engine) commands2F5F() {
	e.getCaliValue()
}

// ---- 字形/选择 ----

// commands2F61 对应 commands2F61（gaijiSet）：上游未实现。
func (e *Engine) commands2F61() {
	e.getCaliValue()
	e.getCaliValue()
}

// commands2F62 对应 commands2F62（gaijiClearAll）：上游未实现。
func (e *Engine) commands2F62() {
	// no-op：上游只有 TRACE_UNIMPLEMENTED。
}

// commands2F63 对应 commands2F63：最近一次选择的结果（menuGetLatestSelect）。
func (e *Engine) commands2F63() {
	vSelect := e.getCaliVariable()

	cmd2FVarSet(vSelect, e.selGetLastElement())
}

// cmd2FDriType 把剧本里的资源类型编号映射成 ald.DRIFILETYPE。
//
// 不能直接把 eType 当 DRIFILETYPE：脚本编号（0=data、1=cg、2=midi、
// 3=sco、4=wave、5=rsc）与 Go ald 常量的数值顺序不同。未知编号保持
// 上游的初值 DRIFILE_DATA。
func cmd2FDriType(eType int) int {
	switch eType {
	case 0:
		return ald.DRIFileDATA
	case 1:
		return ald.DRIFileCG
	case 2:
		return ald.DRIFileMIDI
	case 3:
		return ald.DRIFileSCO
	case 4:
		return ald.DRIFileWAVE
	case 5:
		return ald.DRIFileRSC
	}
	return ald.DRIFileDATA
}

// commands2F64 对应 commands2F64：资源卷里是否存在指定编号（lnkIsLink）。
func (e *Engine) commands2F64() {
	eType := e.getCaliValue()
	eNum := e.getCaliValue()
	vResult := e.getCaliVariable()

	linked := false
	if e.DRI != nil {
		linked = e.DRI.IsLinked(cmd2FDriType(eType), eNum-1)
	}
	cmd2FVarSet(vResult, int(boolVar(linked)))
}

// commands2F65 对应 commands2F65：资源是否实际存在（lnkIsData）。
func (e *Engine) commands2F65() {
	eType := e.getCaliValue()
	eNum := e.getCaliValue()
	vResult := e.getCaliVariable()

	exists := false
	if e.DRI != nil {
		exists = e.DRI.Exists(cmd2FDriType(eType), eNum-1)
	}
	cmd2FVarSet(vResult, int(boolVar(exists)))
}

// ---- 函数调用表 ----

// commands2F66 对应 commands2F66：登记函数号到剧本位置（fncSetTable）。
func (e *Engine) commands2F66() {
	eNum := e.getCaliValue()
	page := e.slGetw()
	index := e.slGetaddr()

	if eNum >= cmd2FFnctblMax {
		e.logWarning("fncSetTable: too many table number %d", eNum)
		return
	}
	cmd2FFnctbl[eNum] = cmd2FFncallTable{page: page, index: index}
}

// commands2F67 对应 commands2F67：按 .ain 函数名登记（fncSetTableFromStr）。
//
// 上游没有对 eNum 做上限检查（2F66/68/69 都有），越界写是未定义行为。
// Go 里不能越界写，这里告警后跳过表写入，但仍然回写匹配结果。
func (e *Engine) commands2F67() {
	eNum := e.getCaliValue()
	eStrNum := e.getCaliValue()
	vResult := e.getCaliVariable()

	name := e.svarGet(eStrNum)
	matched := -1
	for i := 0; i < e.AIN.FncNum; i++ {
		if i < len(e.AIN.Fncs) && e.AIN.Fncs[i].Name == name {
			matched = i
			break
		}
	}
	if eNum >= cmd2FFnctblMax {
		e.logWarning("fncSetTableFromStr: too many table number %d", eNum)
	} else if matched >= 0 {
		f := e.AIN.Fncs[matched]
		cmd2FFnctbl[eNum] = cmd2FFncallTable{page: f.Page, index: f.Index}
	}
	if matched >= 0 {
		cmd2FVarSet(vResult, 1)
	} else {
		cmd2FVarSet(vResult, 0)
	}
}

// commands2F68 对应 commands2F68：清除函数号对应的表项（fncClearTable）。
func (e *Engine) commands2F68() {
	eNum := e.getCaliValue()

	if eNum >= cmd2FFnctblMax {
		e.logWarning("fncClearTable: too many table number %d", eNum)
		return
	}
	cmd2FFnctbl[eNum] = cmd2FFncallTable{}
}

// commands2F69 对应 commands2F69：调用表项（fncCall）。
// 上游把警告文本抄成了 fncClearTable（原样保留，便于对照日志）。
func (e *Engine) commands2F69() {
	eNum := e.getCaliValue()

	if eNum >= cmd2FFnctblMax {
		e.logWarning("fncClearTable: too many table number %d", eNum)
		return
	}
	entry := cmd2FFnctbl[eNum]
	if entry.page == 0 && entry.index == 0 {
		return
	}
	e.slCallFar2(entry.page-1, entry.index)
}

// commands2F6A 对应 commands2F6A：设置函数返回值（fncSetReturnCode）。
func (e *Engine) commands2F6A() {
	eNum := e.getCaliValue()

	e.FncReturnValue = eNum
}

// commands2F6B 对应 commands2F6B：读取函数返回值（fncGetReturnCode）。
func (e *Engine) commands2F6B() {
	vNum := e.getCaliVariable()

	cmd2FVarSet(vNum, e.FncReturnValue)
}

// commands2F6C 对应 commands2F6C：消息输出开关（msgSetOutputFlag）。
func (e *Engine) commands2F6C() {
	eFlag := e.getCaliValue()

	e.IsMsgOut = eFlag != 0
}

// commands2F6D 对应 commands2F6D：删除存档文件（saveDeleteFile）。
// 编号是 1 基，save_delete_file 收 0 基。
func (e *Engine) commands2F6D() {
	eNum := e.getCaliValue()
	vResult := e.getCaliVariable()

	cmd2FVarSet(vResult, e.saveDeleteFile(eNum-1))
}

// commands2F6E 对应 commands2F6E（wav3DSetUseFlag）：上游未实现。
func (e *Engine) commands2F6E() {
	e.getCaliValue()
}

// commands2F6F 对应 commands2F6F：按音量做 WAV 淡出（wavFadeVolume）。
func (e *Engine) commands2F6F() {
	eCh := e.getCaliValue()
	eTime := e.getCaliValue()
	eVolume := e.getCaliValue()
	eStopFlag := e.getCaliValue()

	e.Music.WavFadeoutStart(eCh, eTime, eVolume, eStopFlag)
}

// commands2F70 对应 commands2F70：patch_emen 开关（patchEMEN）。
func (e *Engine) commands2F70() {
	eFlag := e.getCaliValue()

	patchEmen = eFlag == 1
}

// commands2F71 对应 commands2F71：菜单里的“跳过消息”开关
// （wmenuEnableMsgSkip）。
func (e *Engine) commands2F71() {
	eFlag := e.getCaliValue()

	e.msgSkipEnableMenu(eFlag != 0)
}

// commands2F72 对应 commands2F72（winGetFlipFlag）：上游未实现。
// 上游只读变量指针用于调试输出，不写回任何值。
func (e *Engine) commands2F72() {
	e.getCaliVariable()
}

// commands2F73 对应 cdGetMaxTrack：按实际 CD 音源报告最大音轨。
func (e *Engine) commands2F73() {
	cmd2FVarSet(e.getCaliVariable(), e.cdMaxTrack)
}

// commands2F74 对应 commands2F74（dlgErrorOkCancel）：上游未实现。
func (e *Engine) commands2F74() {
	e.slGetString(0)
	e.getCaliVariable()
}

// ---- 选择肢操作 ----

// commands2F75 对应 commands2F75：把选择肢列表截断到 eNumof 个（menuReduce）。
func (e *Engine) commands2F75() {
	eNumof := e.getCaliValue()

	e.selReduce(eNumof)
}

// commands2F76 对应 commands2F76：当前选择肢数量（menuGetNumof）。
func (e *Engine) commands2F76() {
	v := e.getCaliVariable()

	cmd2FVarSet(v, e.selGetNumberOf())
}

// commands2F77 对应 commands2F77：取选择肢文本到字符串变量（menuGetText）。
func (e *Engine) commands2F77() {
	eStrNum := e.getCaliValue()
	eSelectNum := e.getCaliValue()

	e.svarSet(eStrNum, e.selGetText(eSelectNum))
}

// commands2F78 对应 commands2F78：跳到选择肢（menuGoto）。
func (e *Engine) commands2F78() {
	eSelectNum := e.getCaliValue()
	eClearFlag := e.getCaliValue()

	e.selGoto(eSelectNum, eClearFlag)
}

// commands2F79 对应 commands2F79：从函数返回到选择肢（menuReturnGoto）。
func (e *Engine) commands2F79() {
	eSelectNum := e.getCaliValue()
	eClearFlag := e.getCaliValue()

	e.selReturnGoto(eSelectNum, eClearFlag)
}

// commands2F7A 对应 commands2F7A（menuFreeShelterDIB）：上游空操作。
func (e *Engine) commands2F7A() {
	// no-op：窗口缓冲区由宿主管理。
}

// commands2F7B 对应 commands2F7B（msgFreeShelterDIB）：上游空操作。
func (e *Engine) commands2F7B() {
	// no-op：窗口缓冲区由宿主管理。
}

// ---- AIN 消息 ----

// commands2F7C 对应 commands2F7C：输出 .ain 里的第 index 条消息并标记已读。
//
// 上游先检查 files.ain 是否已打开，再读 32 位 index；缺失时是致命错误。
// 这里用 GameResource.AIN（配置路径）判断，错误信息与原版一致。
func (e *Engine) commands2F7C() {
	if e.Files.AIN == "" {
		if e.Files.GRName != "" {
			e.fatal("System39.ain is needed to run this game. Make sure you have an \"Ain\" line in %s.", e.Files.GRName)
		} else {
			e.fatal("Ain file is needed to run this game. Make sure you have System39.ain file in the game directory.")
		}
	}

	index := e.slGetaddr()
	if index >= e.AIN.MsgNum || index >= len(e.AIN.Msgs) {
		e.logWarning("message id out of bounds (%d)", index)
		return
	}
	e.sysAddMsg(e.AIN.Msgs[index])
	e.msgSkipOnAinMessage(index)
}

// commands2F7D 对应 commands2F7D：先执行 H（全角数字），再标记消息已读。
func (e *Engine) commands2F7D() {
	index := e.slGetaddr()

	e.commandH()
	e.msgSkipOnAinMessage(index)
}

// commands2F7E 对应 commands2F7E：先执行 HH（半角数字），再标记消息已读。
func (e *Engine) commands2F7E() {
	index := e.slGetaddr()

	e.commandHH()
	e.msgSkipOnAinMessage(index)
}

// commands2F7F 对应 commands2F7F：输出字符串变量并标记消息已读。
func (e *Engine) commands2F7F() {
	index := e.slGetaddr()
	p1 := e.getCaliValue()

	e.sysAddMsg(e.svarGet(p1))
	e.msgSkipOnAinMessage(index)
}

// ---- 数据表指针 ----

// commands2F80 对应 commands2F80：把数据表指针切到指定页/偏移
// （dataSetPointer）。page 是 1 基。
func (e *Engine) commands2F80() {
	page := e.slGetw()
	index := e.slGetaddr()

	e.DataTableAddr = e.slSetDataTable(page-1, index)
	if e.DataTableAddr == nil {
		e.logWarning("dataSetPointer set failed")
	}
}

// cmd2FSkipDataBytes 前移数据表指针；越过缓冲时夹到末尾并告警
// （上游是野指针，Go 切片不能越界）。
func (e *Engine) cmd2FSkipDataBytes(n int) {
	if n <= 0 {
		return
	}
	if n > len(e.DataTableAddr) {
		e.logWarning("data table pointer out of bounds (+%d, size=%d)", n, len(e.DataTableAddr))
		n = len(e.DataTableAddr)
	}
	e.DataTableAddr = e.DataTableAddr[n:]
}

// commands2F81 对应 commands2F81：从数据表读 eNumof 个 16 位字到变量数组
// （dataGetWORD）。上游用 uint16_t* 递增；这里用 VarRef 递增下标定位。
func (e *Engine) commands2F81() {
	var data VarRef
	ok := e.getCaliArray(&data)
	eNumof := e.getCaliValue()

	for i := 0; i < eNumof; i++ {
		w := VMVar(le16(e.DataTableAddr, i*2))
		if !ok {
			continue
		}
		r := data
		r.Index += i
		if p := e.vResolveRef(&r); p != nil {
			*p = w
		}
	}
	// 上游无论变量是否可写都会前移指针，这里保持。
	e.cmd2FSkipDataBytes(2 * eNumof)
}

// cmd2FReadCString 从数据表读一个 NUL 结尾字符串，返回字符串与消耗的字节数
// （含 NUL）。缓冲里没有 NUL 时取到末尾（上游会越界读）。
func cmd2FReadCString(p []byte) (string, int) {
	for i := 0; i < len(p); i++ {
		if p[i] == 0 {
			return string(p[:i]), i + 1
		}
	}
	return string(p), len(p)
}

// commands2F82 对应 commands2F82：从数据表读 eNumof 个字符串到从 eStrNum
// 开始的字符串变量（dataGetString）。
func (e *Engine) commands2F82() {
	eStrNum := e.getCaliValue()
	eNumof := e.getCaliValue()

	for i := 0; i < eNumof; i++ {
		s, n := cmd2FReadCString(e.DataTableAddr)
		e.svarSet(eStrNum+i, s)
		e.DataTableAddr = e.DataTableAddr[n:]
	}
}

// commands2F83 对应 commands2F83：跳过 eNumof 个 16 位字（dataSkipWORD）。
func (e *Engine) commands2F83() {
	eNumof := e.getCaliValue()

	e.cmd2FSkipDataBytes(2 * eNumof)
}

// commands2F84 对应 commands2F84：跳过 eNumof 个 NUL 结尾字符串
// （dataSkipString）。
func (e *Engine) commands2F84() {
	eNumof := e.getCaliValue()

	for i := 0; i < eNumof; i++ {
		_, n := cmd2FReadCString(e.DataTableAddr)
		e.DataTableAddr = e.DataTableAddr[n:]
	}
}

// commands2F85 对应 commands2F85：变量总数（varGetNumof）。
func (e *Engine) commands2F85() {
	vResult := e.getCaliVariable()

	cmd2FVarSet(vResult, e.AIN.VarNum)
}

// commands2F86 对应 commands2F86：patch_g0 开关（patchG0）。
func (e *Engine) commands2F86() {
	eFlag := e.getCaliValue()

	patchG0 = eFlag == 1
}

// commands2F87 对应 commands2F87：假的注册表读取（regReadString）。
// 上游用于“游戏是否安装”的检查：总是写一个哨兵字符串并返回 1。
func (e *Engine) commands2F87() {
	e.getCaliValue()
	e.getCaliValue()
	eResultStrNum := e.getCaliValue()
	vResult := e.getCaliVariable()

	e.svarSet(eResultStrNum, cmd2FRegReadStringResult)
	cmd2FVarSet(vResult, 1)
}

// commands2F88 对应 commands2F88：检查文件是否存在（fileCheckExist）。
// 如果文件名恰好是 2F87 的哨兵，说明游戏在检查光盘，直接返回 1。
func (e *Engine) commands2F88() {
	eFileNameStrNum := e.getCaliValue()
	vResult := e.getCaliVariable()

	fname := e.svarGet(eFileNameStrNum)
	if fname == cmd2FRegReadStringResult {
		cmd2FVarSet(vResult, 1)
		return
	}
	fnameUTF8 := strings.ReplaceAll(e.toUTF8(fname), "\\", "/")
	cmd2FVarSet(vResult, int(boolVar(fnameUTF8 != "" && e.fcExists(fnameUTF8))))
}

// commands2F89 对应 commands2F89（timeCheckCurDate）：上游未实现，
// 只读参数、不写结果变量。
func (e *Engine) commands2F89() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliVariable()
}

// commands2F8A 对应 commands2F8A（dlgManualProtect）：上游未实现。
func (e *Engine) commands2F8A() {
	e.slGetConstString()
	e.slGetConstString()
}

// commands2F8B 对应 commands2F8B（fileCheckDVD）：上游未实现，
// 只把结果变量置 1（表示“检查通过”）。
func (e *Engine) commands2F8B() {
	e.slGetConstString()
	e.getCaliValue()
	e.getCaliValue()
	e.slGetConstString()
	c7 := e.getCaliVariable()

	cmd2FVarSet(c7, 1)
}

// commands2F8C 对应 commands2F8C：重启游戏（sysReset）。
// nact_quit(true)：置退出标志并请求重启。
func (e *Engine) commands2F8C() {
	e.IsQuit = true
	e.Restart = true
}

// cmd2FReset 对应 cmd2F_reset：nact 初始化/重启时清空本文件的 static 状态。
func (e *Engine) cmd2FReset() {
	cmd2FSelInitPage = 0
	cmd2FSelInitAddress = 0
	cmd2FFnctbl = [cmd2FFnctblMax]cmd2FFncallTable{}
}
