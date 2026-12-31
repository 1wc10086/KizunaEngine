// ShPort 模块：键位映射与宿主对话框（modules/ShPort/ShPort.c 的忠实移植）。
//
// 上游 keymap[] 是 8 张 256 项的功能码表：InitKeyStatus 建立，SetKeyStatus
// 把物理键码映射成功能位，GetKeyStatus 把当前按下的键合成功能码。
// 数值输入用 input_modal_number，本移植复用 cmd_n.go 的引擎内数字编辑器。
// 信息框复用宿主模态协议，关闭后才恢复剧本。InputListString、
// InputOpenFile 和 InputSaveFile 沿用上游仅消费参数的行为。
package engine

// shPortKeymapMax 对应上游 #define KEYMAP_MAX 8。
const shPortKeymapMax = 8

// shPortDiscardParams 消费 n 个 cali 参数。上游未实现的命令也必须保持
// 剧本游标位置，否则后续命令会错位。
func (e *Engine) shPortDiscardParams(n int) {
	for i := 0; i < n; i++ {
		_ = e.getCaliValue()
	}
}

// shPortOutputMessageBox 对应 OutputMessageBox (0)：显示信息框。
// 宿主 UI 显示 UTF-8 标题和正文，关闭对话框前剧本保持暂停。
func (e *Engine) shPortOutputMessageBox() {
	_ = e.getCaliValue() // p1
	_ = e.getCaliValue() // p2
	title := e.getCaliValue()
	msg := e.getCaliValue()
	_ = e.getCaliVariable() // res：上游只读取，不写回
	_ = e.getCaliValue()    // ISys3xSystem

	e.showScriptMessage(e.toUTF8(e.svarGet(title)), e.toUTF8(e.svarGet(msg)))
}

// shPortInputListNum 对应 InputListNum (1)：数值输入框。
// 确认时把值写进 val、res=1；取消时只写 res=0（与上游一致）。
func (e *Engine) shPortInputListNum() {
	_ = e.getCaliValue() // flags
	title := e.getCaliValue()
	val := e.getCaliVariable()
	minval := e.getCaliValue()
	maxval := e.getCaliValue()
	res := e.getCaliVariable()
	_ = e.getCaliValue() // ISys3xSystem

	// 上游 title 先 toUTF8 再交给对话框；这里的输入框画在消息窗里，
	// 与其它消息文本一样保持作品编码，所以直接传原文。
	value, ok := e.cmdNInputNumber(e.svarGet(title), minval, minval, maxval)
	if ok {
		if val != nil {
			*val = VMVar(value)
		}
		if res != nil {
			*res = 1
		}
	} else if res != nil {
		*res = 0
	}
}

// shPortInit 对应 Init：只读取 ISys3x 参数，上游未实现。
func (e *Engine) shPortInit() {
	_ = e.getCaliValue()
}

// shPortInitKeyStatus 对应 InitKeyStatus：建立/清空第 no 张键位表（1 基）。
func (e *Engine) shPortInitKeyStatus() {
	no := e.getCaliValue()
	if no >= shPortKeymapMax {
		e.logWarning("ShPort.InitKeyStatus: keymap table overflow: %d", no)
		return
	}
	if no < 1 {
		// 上游没有这个检查，keymap[no-1] 会越界。
		e.logWarning("ShPort.InitKeyStatus: invalid keymap number: %d", no)
		return
	}
	if e.shPortKeymap[no-1] == nil {
		e.shPortKeymap[no-1] = make([]byte, numKeycodes)
	} else {
		clear(e.shPortKeymap[no-1])
	}
}

// shPortSetKeyStatus 对应 SetKeyStatus：把键码 key 映射成功能码 fn。
func (e *Engine) shPortSetKeyStatus() {
	no := e.getCaliValue()
	key := e.getCaliValue()
	fn := e.getCaliValue()

	if no >= shPortKeymapMax {
		e.logWarning("ShPort.SetKeyStatus: keymap table overflow: %d", no)
		return
	}
	if no < 1 || key < 0 || key >= numKeycodes {
		// 上游没有这些检查，越界写是未定义行为。
		e.logWarning("ShPort.SetKeyStatus: invalid keymap/key: %d, %d", no, key)
		return
	}
	if e.shPortKeymap[no-1] == nil {
		// 上游假设先调用 InitKeyStatus；否则是空指针写。
		e.shPortKeymap[no-1] = make([]byte, numKeycodes)
	}
	// func 是 int，写进 uint8_t 表时截断。
	e.shPortKeymap[no-1][key] = byte(fn)
}

// shPortGetKeyStatus 对应 GetKeyStatus：把当前按下的键按第 no 张表合成
// 功能码写进变量。
func (e *Engine) shPortGetKeyStatus() {
	no := e.getCaliValue()
	v := e.getCaliVariable()

	if no >= shPortKeymapMax {
		e.logWarning("ShPort.GetKeyStatus: keymap table overflow: %d", no)
		return
	}
	if no < 1 {
		e.logWarning("ShPort.GetKeyStatus: invalid keymap number: %d", no)
		return
	}
	if v == nil {
		e.logWarning("ShPort.GetKeyStatus: variable is NULL")
		return
	}
	m := e.shPortKeymap[no-1]
	if m == nil {
		// 上游是空指针读；没有初始化过表时视为没有功能键按下。
		*v = 0
		return
	}
	var acc VMVar
	for i := 0; i < numKeycodes; i++ {
		if e.rawKey[i] {
			// 对应 *var |= keymap[...][i] * RawKeyInfo[i]。
			acc |= VMVar(m[i])
		}
	}
	*v = acc
}

// shPortInputListString 对应 InputListString：上游未实现，读完 7 个参数即返回。
func (e *Engine) shPortInputListString() {
	e.shPortDiscardParams(7)
}

// shPortInputOpenFile 对应 InputOpenFile：上游未实现。
func (e *Engine) shPortInputOpenFile() {
	e.shPortDiscardParams(7)
}

// shPortInputSaveFile 对应 InputSaveFile：上游未实现。
func (e *Engine) shPortInputSaveFile() {
	e.shPortDiscardParams(7)
}

// shPortModuleReset 清除本会话的按键映射，重启后由剧本重建。
func (e *Engine) shPortModuleReset() {
	clear(e.shPortKeymap[:])
}

func init() {
	registerModule(Module{
		Name: "ShPort",
		Funcs: []ModuleFunc{
			{Name: "GetKeyStatus", Entry: (*Engine).shPortGetKeyStatus},
			{Name: "Init", Entry: (*Engine).shPortInit},
			{Name: "InitKeyStatus", Entry: (*Engine).shPortInitKeyStatus},
			{Name: "InputListNum", Entry: (*Engine).shPortInputListNum},
			{Name: "InputListString", Entry: (*Engine).shPortInputListString},
			{Name: "InputOpenFile", Entry: (*Engine).shPortInputOpenFile},
			{Name: "InputSaveFile", Entry: (*Engine).shPortInputSaveFile},
			{Name: "OutputMessageBox", Entry: (*Engine).shPortOutputMessageBox},
			{Name: "SetKeyStatus", Entry: (*Engine).shPortSetKeyStatus},
		},
		Reset: (*Engine).shPortModuleReset,
	})
}
