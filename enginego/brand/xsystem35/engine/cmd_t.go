// T 系列命令：cmdt.c 的忠实移植。
//
// 对应上游 src/cmdt.c，实现 T/TOC/TOS/TPC/TPS/TOP/TPP/TAA/TAB。
// 文本位置与颜色/字号状态保存在 message.go 的 Message/Selection 里；
// 文字颜色的保存/恢复走 scenario.go 的文本状态栈（TPC/TPS/TPP 压栈，
// TOC/TOS/TOP 弹栈）。
//
// 与上游的唯一差异是抗锯齿开关的落点：上游 ags_setAntialiasedStringMode
// 写字体全局状态；本移植的字形由宿主平台字体绘制，开关保存在 gfx 包的
// 字体状态里（gfx.SetFontAntialias/GetFontAntialias），NoAntialias 字段
// 仍然像上游一样让设置失效。
package engine

import "kizuna/enginego/brand/xsystem35/gfx"

// commandT 对应 cmdt.c 的 commandT：指定文字显示起始坐标。
func (e *Engine) commandT() {
	x := e.getCaliValue()
	y := e.getCaliValue()
	e.msgSetMessageLocation(x, y)
}

// commandTOC 对应 cmdt.c 的 commandTOC：从栈里弹出文字颜色并恢复。
func (e *Engine) commandTOC() {
	e.slPopState(StackTextColor)
}

// commandTOS 对应 cmdt.c 的 commandTOS：从栈里弹出文字字号并恢复。
func (e *Engine) commandTOS() {
	e.slPopState(StackTextSize)
}

// commandTPC 对应 cmdt.c 的 commandTPC：把当前文字颜色压栈。
// type 0 = 消息窗，1 = 选择肢窗口。
func (e *Engine) commandTPC() {
	typ := e.getCaliValue()
	switch typ {
	case 0:
		e.slPushTextColor(byte(typ), byte(e.Msg.MsgFontColor))
	case 1:
		e.slPushTextColor(byte(typ), byte(e.Sel.MsgFontColor))
	default:
		e.logWarning("TPC: unknown type %d", typ)
	}
}

// commandTPS 对应 cmdt.c 的 commandTPS：把当前文字字号压栈。
// type 0 = 消息窗，1 = 选择肢窗口。
func (e *Engine) commandTPS() {
	typ := e.getCaliValue()
	switch typ {
	case 0:
		e.slPushTextSize(byte(typ), e.Msg.MsgFontSize)
	case 1:
		e.slPushTextSize(byte(typ), e.Sel.MsgFontSize)
	default:
		e.logWarning("TPS: unknown type %d", typ)
	}
}

// commandTOP 对应 cmdt.c 的 commandTOP：从栈里弹出文字显示位置并恢复。
func (e *Engine) commandTOP() {
	e.slPopState(StackTextLoc)
}

// commandTPP 对应 cmdt.c 的 commandTPP：把当前文字显示位置压栈。
func (e *Engine) commandTPP() {
	x, y := e.msgGetMessageLocation()
	e.slPushTextLoc(x, y)
}

// commandTAA 对应 cmdt.c 的 commandTAA：设置抗锯齿文字绘制开关。
func (e *Engine) commandTAA() {
	exp := e.getCaliValue()

	// 上游在 noantialias 时忽略设置，保留该优先级。
	if !e.AGS.NoAntialias {
		gfx.SetFontAntialias(exp == 1)
	}
}

// commandTAB 对应 cmdt.c 的 commandTAB：读取抗锯齿开关。
func (e *Engine) commandTAB() {
	v := e.getCaliVariable()

	if v != nil {
		*v = boolVar(gfx.GetFontAntialias())
	}
}
