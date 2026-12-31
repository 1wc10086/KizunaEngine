// Confirm / MsgSkip 模块：modules/Confirm/Confirm.c 与 modules/MsgSkip/MsgSkip.c
// 的忠实移植。
//
// 实现范围：
//   - Confirm 的文件检查函数只保留上游的行为：读参数、把结果变量置 1。
//     真正的文件校验由游戏自己的数据决定，宿主侧没有额外的密钥文件概念。
//   - MsgSkip 把 upstream 的 static valid/action 保留为包级变量
//     （msgSkipModValid/msgSkipModAction），并把 Start 的文件路径解析接到
//     Engine 的 fcGetPath 与 msgskip 状态机（msgskip.go）。
//
// 与其它文件的边界：消息跳过位图本身在 msgskip.go；本文件只做模块 ABI。

package engine

// ---- Confirm ----

// confirmInit 对应 Confirm.Init：上游只读取一个参数。
func (e *Engine) confirmInit() {
	e.getCaliValue() // ISys3x
}

// confirmExistKeyFile 对应 Confirm.ExistKeyFile。
//
// 上游不检查文件是否存在，直接把结果变量置 1；p2 读了但没有使用。
func (e *Engine) confirmExistKeyFile() {
	e.slGetString(0)
	e.getCaliVariable()
	if v := e.getCaliVariable(); v != nil {
		*v = 1
	}
}

// confirmCheckProtectFile 对应 Confirm.CheckProtectFile。
func (e *Engine) confirmCheckProtectFile() {
	e.slGetString(0)
	e.getCaliVariable()
	if v := e.getCaliVariable(); v != nil {
		*v = 1
	}
}

// confirmCreateKeyFile 对应 Confirm.CreateKeyFile。
func (e *Engine) confirmCreateKeyFile() {
	e.slGetString(0)
	e.getCaliVariable()
	if v := e.getCaliVariable(); v != nil {
		*v = 1
	}
}

// ---- MsgSkip ----

// MsgSkip 模块的 static 状态（上游 static bool valid; static int action;）。
//
// 带 msgSkipMod 前缀是为了不与 msgskip.go 的 MsgSkip 状态机字段混淆。
var (
	msgSkipModValid  bool
	msgSkipModAction int
)

// msgSkipModInit 对应 MsgSkip.Init。
func (e *Engine) msgSkipModInit() {
	p1 := e.getCaliVariable()
	e.getCaliValue() // ISys3x
	p3 := e.getCaliValue()
	e.getCaliValue()

	msgSkipModAction = p3
	msgSkipModValid = true
	if p1 != nil {
		*p1 = 0
	}
}

// msgSkipModStart 对应 MsgSkip.Start：把字符串变量里的文件名转成路径并
// 初始化跳过位图。字符串变量是 SJIS（引擎内部编码），先转 UTF-8 再交给
// fcGetPath，与上游 sjis2utf 的顺序一致。
func (e *Engine) msgSkipModStart() {
	e.getCaliVariable() // p1：上游读了但未使用
	p2 := e.getCaliValue()

	fnameUTF8 := e.toUTF8(e.svarGet(p2))
	path := e.fcGetPath(fnameUTF8)
	e.msgSkipInit(path)
}

// msgSkipModSetValid 对应 MsgSkip.SetValid。
func (e *Engine) msgSkipModSetValid() {
	p1 := e.getCaliValue()

	msgSkipModValid = p1 != 0
	e.msgSkipPause(!msgSkipModValid)
}

// msgSkipModGetValid 对应 MsgSkip.GetValid。
func (e *Engine) msgSkipModGetValid() {
	if v := e.getCaliVariable(); v != nil {
		*v = boolVar(msgSkipModValid)
	}
}

// msgSkipModSetAction 对应 MsgSkip.SetAction。
func (e *Engine) msgSkipModSetAction() {
	msgSkipModAction = e.getCaliValue()
}

// msgSkipModGetAction 对应 MsgSkip.GetAction。
func (e *Engine) msgSkipModGetAction() {
	if v := e.getCaliVariable(); v != nil {
		*v = VMVar(msgSkipModAction)
	}
}

// msgSkipModPushStr 对应 MsgSkip.PushStr：上游未实现，只消费参数。
func (e *Engine) msgSkipModPushStr() {
	e.getCaliValue()
}

// msgSkipModPopStr 对应 MsgSkip.PopStr：上游未实现，只消费参数。
func (e *Engine) msgSkipModPopStr() {
	e.getCaliValue()
}

func init() {
	// 函数名必须与 .ain 里登记的字符串完全一致（区分大小写）。
	registerModule(Module{
		Name: "Confirm",
		Funcs: []ModuleFunc{
			{Name: "CheckProtectFile", Entry: (*Engine).confirmCheckProtectFile},
			{Name: "CreateKeyFile", Entry: (*Engine).confirmCreateKeyFile},
			{Name: "ExistKeyFile", Entry: (*Engine).confirmExistKeyFile},
			{Name: "Init", Entry: (*Engine).confirmInit},
		},
	})
	registerModule(Module{
		Name: "MsgSkip",
		Funcs: []ModuleFunc{
			{Name: "GetAction", Entry: (*Engine).msgSkipModGetAction},
			{Name: "GetValid", Entry: (*Engine).msgSkipModGetValid},
			{Name: "Init", Entry: (*Engine).msgSkipModInit},
			{Name: "PopStr", Entry: (*Engine).msgSkipModPopStr},
			{Name: "PushStr", Entry: (*Engine).msgSkipModPushStr},
			{Name: "SetAction", Entry: (*Engine).msgSkipModSetAction},
			{Name: "SetValid", Entry: (*Engine).msgSkipModSetValid},
			{Name: "Start", Entry: (*Engine).msgSkipModStart},
		},
	})
}
