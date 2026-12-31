// M 系列命令：cmdm.c 的忠实移植。
//
// 对应上游 src/cmdm.c：字符串变量运算（MA/MC/MD/ME/MF/MH/MHH/ML/MM/MP/
// MS/MZ0）、消息读出（MG）、字符串/数组互转（MN）与文字输入（MI/MJ）、
// 窗口标题（MT）、剧本版本（MV）。
//
// 参数读取顺序严格按上游：每个命令先读 cali 表达式，再读变量引用或
// terminator 结尾的字符串；多读/少读一个字节都会让后续命令错位。
//
// 与其它文件的边界：
//   - 字符串变量在 variable.go（svarGet/svarSet/svarAppend/svarCopy/
//     svarLength/svarFind/svarToVars/svarFromVars/svarInit）；
//   - 消息输出在 message.go（sysAddMsg/msgMg6Command）与 Engine.Msg；
//   - 全角/半角与数字格式化在 gfx（FormatNumber/FormatNumberZenkaku）；
//   - 作品识别在 hacks.go（gameID/enableHackByTitle）。
//
// MI/MJ 的文字输入：上游是 SDL/microui 的模态窗。Kizuna 的宿主是 Flutter，
// 没有可阻塞的窗口循环，所以这里把输入框状态挂在 Engine 上，VM 协程用与
// wait.go blockWait 相同的一问一答方式等待；宿主通过 PromptDialog 读取
// 输入框、SetPromptText 同步 IME、SubmitName 确认、SubmitPromptButton 取消。
// 读档时协程被 cancelVM 取消，输入状态随旧执行栈一起丢弃（与上游模态窗
// 在读档时被关闭一致）。
package engine

import (
	"kizuna/enginego/brand/xsystem35/gfx"
	"kizuna/enginego/core"
)

// 输入框的宿主接口由 Engine 直接实现（VM 在 Engine 内部的协程里挂起，
// session 只负责把接口转发给 Flutter）。
var (
	_ core.PromptDialogExposer   = (*Engine)(nil)
	_ core.PromptTextSetter      = (*Engine)(nil)
	_ core.NamePrompter           = (*Engine)(nil)
	_ core.PromptButtonReceiver = (*Engine)(nil)
)

// scenarioVersion 对应 nact->scenario_version（MV 设置）。
// engine.go 没有该字段；本版本里除写入外没有其它读取点，但仍保留，
// 以免丢失 MV 的副作用。
var scenarioVersion int

// mTextInputState 对应 input_modal.c 的一次模态输入（INPUTSTRING_PARAM
// 加上运行中的编辑缓冲）。
type mTextInputState struct {
	active   bool
	serial   uint32
	title    string
	message  string
	info     bool
	edit     string
	max      int
	inline   bool
	x, y, h  int
	accepted bool
	done     bool
}

// mBeginTextInput 登记一次输入请求（对应上游把参数填进 INPUTSTRING_PARAM）。
func (e *Engine) mBeginTextInput(title, oldText string, max int, inline bool, x, y, h int) {
	e.promptMu.Lock()
	defer e.promptMu.Unlock()
	e.promptSerial++
	e.prompt = mTextInputState{
		active: true,
		serial: e.promptSerial,
		title:  title,
		edit:   oldText,
		max:    max,
		inline: inline,
		x:      x,
		y:      y,
		h:      h,
	}
}

// mWaitTextInput 对应上游 input_modal_string 的模态循环：把 Step 交给宿主，
// 等宿主提交结果。复用 wait.go 的 blockWait 一问一答握手；取消（读档/重启）
// 时 blockWait 会 panic(cancelVM)，这里先把挂起状态清掉再让 panic 继续展开。
func (e *Engine) mWaitTextInput() {
	defer func() {
		if r := recover(); r != nil {
			e.promptMu.Lock()
			e.prompt = mTextInputState{}
			e.promptMu.Unlock()
			panic(r)
		}
	}()
	e.blockWait(core.StepAwaitName, 0, func() bool {
		e.promptMu.Lock()
		defer e.promptMu.Unlock()
		return e.prompt.done
	})
}

// mFinishTextInput 取走结果并清除挂起状态。
func (e *Engine) mFinishTextInput() (text string, accepted bool) {
	e.promptMu.Lock()
	defer e.promptMu.Unlock()
	text, accepted = e.prompt.edit, e.prompt.accepted
	e.prompt.active = false
	e.prompt.done = false
	return text, accepted
}

// PromptDialog 实现 core.PromptDialogExposer：返回 MI/MJ 当前的输入框。
// 按钮几何为 0：输入框由 Flutter 绘制，宿主只需知道标题/文字/长度上限。
func (e *Engine) PromptDialog() core.PromptDialog {
	e.promptMu.Lock()
	defer e.promptMu.Unlock()
	if !e.prompt.active {
		return core.PromptDialog{}
	}
	dialog := core.PromptDialog{
		Active:    true,
		Serial:    e.prompt.serial,
		Title:     e.prompt.title,
		Prompt:    e.prompt.message,
		Edit:      e.prompt.edit,
		MaxLength: e.prompt.max,
	}
	if e.prompt.info {
		dialog.DefaultButton = 1
		dialog.Icon = 1
		dialog.Buttons = []core.PromptButton{{ID: core.PromptButtonConfirm, Code: 1}}
	}
	return dialog
}

// InlineTextInputRect 返回 MJ（无窗口输入）的输入框位置；
// MI 或没有挂起输入时 ok=false。
func (e *Engine) InlineTextInputRect() (x, y, h int, ok bool) {
	e.promptMu.Lock()
	defer e.promptMu.Unlock()
	if !e.prompt.active || !e.prompt.inline {
		return 0, 0, 0, false
	}
	return e.prompt.x, e.prompt.y, e.prompt.h, true
}

// SetPromptText 实现 core.PromptTextSetter：宿主 IME 的当前文字。
func (e *Engine) SetPromptText(value string) {
	e.promptMu.Lock()
	defer e.promptMu.Unlock()
	if e.prompt.active {
		e.prompt.edit = value
	}
}

// SubmitName 实现 core.NamePrompter：确认输入框。
func (e *Engine) SubmitName(value string) bool {
	e.promptMu.Lock()
	defer e.promptMu.Unlock()
	if !e.prompt.active || e.prompt.info || e.prompt.done {
		return false
	}
	if e.prompt.max > 0 {
		characters := []rune(value)
		if len(characters) > e.prompt.max {
			value = string(characters[:e.prompt.max])
		}
	}
	e.prompt.edit = value
	e.prompt.accepted = true
	e.prompt.done = true
	return true
}

// SubmitPromptButton 确认信息框或取消文字输入。序号防止前一个模态的
// 重复回包误处理随后弹出的另一个姓名字段。
func (e *Engine) SubmitPromptButton(serial, code uint32) bool {
	e.promptMu.Lock()
	defer e.promptMu.Unlock()
	if !e.prompt.active || e.prompt.done || serial != e.prompt.serial {
		return false
	}
	if e.prompt.info && code == 1 {
		e.prompt.accepted = true
	} else if e.prompt.info || code != 2 {
		return false
	}
	e.prompt.done = true
	return true
}

func (e *Engine) showScriptMessage(title, text string) {
	e.promptMu.Lock()
	e.promptSerial++
	e.prompt = mTextInputState{
		active: true, serial: e.promptSerial, title: title, message: text, info: true,
	}
	e.promptMu.Unlock()
	e.mWaitTextInput()
	e.mFinishTextInput()
}

// commandMS 对应 cmdm.c 的 commandMS：把字符串存进字符串变量。
func (e *Engine) commandMS(terminator byte) {
	num := e.getCaliValue()
	str := e.slGetString(terminator)

	e.svarSet(num, str)
}

// commandMP 对应 cmdm.c 的 commandMP：显示字符串变量的前 num2 个字符，
// 不足 num2 时用全角空格补齐。
//
// 英文版 Rance3/4 的可执行文件被改过：不截断，而是直接在原串后面补空格。
// 这是按 game_id 的特例，原版行为不能丢。
func (e *Engine) commandMP() {
	num1 := e.getCaliValue()
	num2 := e.getCaliValue()

	fullwidthBlank := e.fromUTF8("\u3000")

	src := e.svarGet(num1)
	chars := num2
	var str string
	if gameID == gameRance3Eng || gameID == gameRance4Eng {
		str = src
	} else {
		// 按字符（不是字节）截断；advance_char 的编码规则与 variable.go 一致。
		pos := 0
		for pos < len(src) && src[pos] != 0 && chars > 0 {
			pos = e.advanceChar(src, pos)
			chars--
		}
		str = src[:pos]
	}
	for ; chars > 0; chars-- {
		str += fullwidthBlank
	}

	e.sysAddMsg(str)
}

// commandMI 对应 cmdm.c 的 commandMI：带标题的文字输入。
//
// 上游在 newstring == NULL（取消）时把目标清空；确认时把 UTF-8 结果转回
// 剧本编码写进目标字符串变量。
func (e *Engine) commandMI(terminator byte) {
	dstNo := e.getCaliValue()
	maxLen := e.getCaliValue()
	title := e.slGetString(terminator)

	e.mBeginTextInput(e.decodeDialogLiteral(title), e.toUTF8(e.svarGet(dstNo)), maxLen, false, 0, 0, 0)
	e.mWaitTextInput()
	newText, accepted := e.mFinishTextInput()

	if !accepted {
		e.svarSet(dstNo, "")
		return
	}
	e.svarSet(dstNo, e.fromUTF8(newText))
}

// commandMJ 对应 cmdm.c 的 commandMJ：无窗口（内联）文字输入。
// 取消时上游直接 return，目标保持原值。
func (e *Engine) commandMJ() {
	num := e.getCaliValue()
	x := e.getCaliValue()
	y := e.getCaliValue()
	h := e.getCaliValue()
	maxLen := e.getCaliValue()

	// is_dibgeo/for_selection 都是 false：窗口内联输入，不是选择肢。
	e.setCursorLocation(x, y, false)

	e.mBeginTextInput("", e.toUTF8(e.svarGet(num)), maxLen, true, x, y, h)
	e.mWaitTextInput()
	newText, accepted := e.mFinishTextInput()
	if !accepted {
		return
	}
	e.svarSet(num, e.fromUTF8(newText))
}

// commandMA 对应 cmdm.c 的 commandMA：num2 追加到 num1 后面。
// 上游对 num1==num2 先 strdup 再追加，避免自追加时源指针失效；
// Go 的 string 不可变，直接追加即可。
func (e *Engine) commandMA() {
	num1 := e.getCaliValue()
	num2 := e.getCaliValue()

	e.svarAppend(num1, e.svarGet(num2))
}

// commandMC 对应 cmdm.c 的 commandMC：比较两个字符串变量，结果写系统变量 0。
func (e *Engine) commandMC() {
	num1 := e.getCaliValue()
	num2 := e.getCaliValue()

	if e.svarGet(num1) == e.svarGet(num2) {
		e.SysVar[0] = 1
	} else {
		e.SysVar[0] = 0
	}
}

// commandMT 对应 cmdm.c 的 commandMT：设置窗口标题。
//
// 上游把标题存进 nact->game_title_utf8 并调用 ags_setWindowTitle。Kizuna 的
// Android+Flutter 宿主没有 SDL 窗口标题可设，标题只用于作品识别（hacks），
// 因此这里转成 UTF-8 后交给 enableHackByTitle，并记一条信息日志。
func (e *Engine) commandMT(terminator byte) {
	str := e.slGetString(terminator)
	title := e.toUTF8(str)

	e.gameTitle = title
	e.enableHackByTitle(title)
	e.logInfo("MT %s", title)
}

// commandMM 对应 cmdm.c 的 commandMM：把 num2 复制到 num1。
func (e *Engine) commandMM() {
	num1 := e.getCaliValue()
	num2 := e.getCaliValue()

	if num1 != num2 {
		e.svarSet(num1, e.svarGet(num2))
	}
}

// commandMH 对应 cmdm.c 的 commandMH：数字转全角十进制字符串。
// 上游先得到 SJIS 全角数字，再用 fromSJIS 转回剧本编码。
func (e *Engine) commandMH() {
	num1 := e.getCaliValue()
	fig := e.getCaliValue()
	num2 := e.getCaliValue()

	e.svarSet(num1, e.fromSJIS(gfx.FormatNumberZenkaku(num2, fig)))
}

// commandMHH 对应 cmdm.c 的 commandMHH：数字转半角十进制字符串。
// 注意与 MH 不同：这里不做 fromSJIS 转换。
func (e *Engine) commandMHH() {
	num1 := e.getCaliValue()
	fig := e.getCaliValue()
	num2 := e.getCaliValue()

	e.svarSet(num1, gfx.FormatNumber(num2, fig))
}

// commandMV 对应 cmdm.c 的 commandMV：通知剧本版本。
func (e *Engine) commandMV() {
	version := e.getCaliValue()

	scenarioVersion = version
}

// commandML 对应 cmdm.c 的 commandML：取字符串变量的字符数到变量。
func (e *Engine) commandML() {
	varp := e.getCaliVariable()
	strNo := e.getCaliValue()

	if varp != nil {
		*varp = VMVar(e.svarLength(strNo))
	}
}

// commandMD 对应 cmdm.c 的 commandMD：从 src 开头复制 len 个字符到 dst 开头。
func (e *Engine) commandMD() {
	dstStrNo := e.getCaliValue()
	srcStrNo := e.getCaliValue()
	length := e.getCaliValue()

	e.svarCopy(dstStrNo, 0, srcStrNo, 0, length)
}

// commandME 对应 cmdm.c 的 commandME：带源/目标位置的字符串复制。
func (e *Engine) commandME() {
	dstStrNo := e.getCaliValue()
	dstPos := e.getCaliValue()
	srcStrNo := e.getCaliValue()
	srcPos := e.getCaliValue()
	length := e.getCaliValue()

	e.svarCopy(dstStrNo, dstPos, srcStrNo, srcPos, length)
}

// commandMF 对应 cmdm.c 的 commandMF：在字符串里查找子串。
// 找到时把（字符单位的）位置写进变量并清系统变量 0；找不到置 255。
func (e *Engine) commandMF() {
	varp := e.getCaliVariable()
	dstNo := e.getCaliValue()
	keyNo := e.getCaliValue()
	startPos := e.getCaliValue()

	pos := e.svarFind(dstNo, startPos, e.svarGet(keyNo))
	if pos < 0 {
		e.SysVar[0] = 255
	} else {
		if varp != nil {
			*varp = VMVar(pos)
		}
		e.SysVar[0] = 0
	}
}

// commandMZ0 对应 cmdm.c 的 commandMZ0：重设字符串变量表大小。
// max_len 在 System3.9 已废弃，rsv 未使用，但都必须读掉。
func (e *Engine) commandMZ0() {
	e.getCaliValue() // max_len: deprecated in System3.9
	maxNum := e.getCaliValue()
	e.getCaliValue() // rsv

	e.svarInit(maxNum)
}

// commandMG 对应 cmdm.c 的 commandMG：消息窗口的 MG 子命令。
func (e *Engine) commandMG() {
	no := int(e.slGetc())
	sw := 0

	switch no {
	case 0:
		sw = e.getCaliValue()
		e.Msg.MgGetString = sw == 1
	case 1:
		sw = e.getCaliValue()
		e.Msg.MgStartStrVarNo = sw
	case 2:
		sw = e.getCaliValue()
		e.Msg.MgPolicyR = sw
	case 3:
		sw = e.getCaliValue()
		e.Msg.MgPolicyA = sw
	case 4:
		sw = e.getCaliValue()
		e.Msg.MgCurStrVarNo = e.Msg.MgStartStrVarNo + sw
		e.svarSet(e.Msg.MgCurStrVarNo, "")
	case 5:
		varp := e.getCaliVariable()
		if varp != nil {
			*varp = VMVar(e.Msg.MgCurStrVarNo)
		}
	case 6:
		sw = e.getCaliValue()
		e.msgMg6Command(sw)
	case 7:
		varp := e.getCaliVariable()
		if varp != nil {
			*varp = VMVar(e.svarLength(e.Msg.MgCurStrVarNo))
		}
	case 100:
		sw = e.getCaliValue()
		e.Msg.MgDspMsg = sw == 1
	default:
		sw = e.getCaliValue()
		e.logWarning("Unknown MG command %d,%d", no, sw)
	}
}

// commandMN 对应 cmdm.c 的 commandMN：字符串与 16 位变量数组互转。
//
// 上游把 getCaliVariable() 得到的指针当不限长数组用；Go 没有指针算术，
// 这里用 getVar 拿到完整 VarRef，再把该页从 index 到页尾的切片交给
// svarToVars/svarFromVars（读取的字节序列与 getCaliVariable 完全相同）。
func (e *Engine) commandMN() {
	no := int(e.slGetc())
	num := e.getCaliValue()

	var ref VarRef
	v := e.getVar(e.slGetc(), &ref)
	if e.slGetc() != opEnd {
		e.fatal("Invalid variable expression")
	}

	var vars []VMVar
	if v != nil && ref.Page >= 0 && ref.Page < PAGE_MAX {
		page := e.VarPage[ref.Page].Value
		if ref.Index >= 0 && ref.Index < len(page) {
			vars = page[ref.Index:]
		}
	}

	switch no {
	case 0: // 文字列 -> 配列
		e.SysVar[0] = VMVar(e.svarToVars(num, vars))
	case 1: // 配列 -> 文字列
		e.svarFromVars(num, vars)
	default:
		e.logWarning("UnKnown MN command(%d)", no)
	}
}
