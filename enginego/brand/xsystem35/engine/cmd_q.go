// Q 系列命令：cmdq.c 的忠实移植。
//
// 对应上游 src/cmdq.c：QD（完整存档）、QP（部分存档）、QC（槽位复制）、
// QE（变量/字符串写外部文件）。所有返回值都写进系统变量 0，随后按上游
// 的约定在 >200 时告警（201/254/255 都是错误码）。
//
// 与其它文件的边界：真正的 .asd 打包/解包在 savedata.go；本文件只负责
// 读剧本参数、调用 save*，并把状态码截断成 vmvar_t 写回。
package engine

import (
	"os"
	"path/filepath"
	"strings"
)

// commandQD 对应 cmdq.c 的 commandQD：完整存档。
func (e *Engine) commandQD() {
	num := e.getCaliValue()

	if num <= 0 {
		e.SysVar[0] = 255
	} else {
		e.SysVar[0] = VMVar(e.saveSaveAll(num - 1))
	}

	if e.SysVar[0] > 200 {
		e.logWarning("Failed to save (%d)", e.SysVar[0])
	}
}

// commandQP 对应 cmdq.c 的 commandQP：只保存数值变量区。
// 参数顺序：槽位号、源数组引用、个数。
func (e *Engine) commandQP() {
	var point VarRef
	num := e.getCaliValue()
	e.getCaliArray(&point)
	cnt := e.getCaliValue()

	if num <= 0 {
		e.SysVar[0] = 255
	} else {
		e.SysVar[0] = VMVar(e.saveSavePartial(num-1, &point, cnt))
	}

	if e.SysVar[0] > 200 {
		e.logWarning("Failed to save (%d)", e.SysVar[0])
	}
}

// commandQC 对应 cmdq.c 的 commandQC：把 num2 槽位的内容复制到 num1。
func (e *Engine) commandQC() {
	num1 := e.getCaliValue()
	num2 := e.getCaliValue()

	if num1 <= 0 || num2 <= 0 {
		e.SysVar[0] = 255
	} else {
		e.SysVar[0] = VMVar(e.saveCopyAll(num1-1, num2-1))
	}

	if e.SysVar[0] > 200 {
		e.logWarning("Failed to save (%d)", e.SysVar[0])
	}
}

// commandQE 对应 cmdq.c 的 commandQE：把变量/字符串写到外部文件。
//
// 与 LE 不同，QE 没有旧版兼容回退：上游无条件把文件名里的反斜杠换成斜杠。
// type=0 的目标是数组引用；type=1 的目标是字符串变量起始号。
func (e *Engine) commandQE(terminator byte) {
	typ := int(e.slGetc())
	filename := e.slGetString(terminator)
	fnameUTF8 := e.toUTF8(filename)
	fnameUTF8 = strings.ReplaceAll(fnameUTF8, "\\", "/")
	// 上游用 fc_open('w')：相对路径落在存档目录（filecheck.go 的 fcGetPath）。
	writePath := e.fcGetPath(fnameUTF8)
	// fc_open('w') 在参考引擎中会创建存档子目录。
	writeErr := os.MkdirAll(filepath.Dir(writePath), 0o755)

	switch typ {
	case 0:
		var vref VarRef
		e.getCaliArray(&vref)
		cnt := e.getCaliValue()
		e.SysVar[0] = saveSaveErr
		if writeErr == nil {
			e.SysVar[0] = VMVar(e.saveVarsToFile(writePath, &vref, cnt))
		}
	case 1:
		varNo := e.getCaliValue()
		cnt := e.getCaliValue()
		e.SysVar[0] = saveSaveErr
		if writeErr == nil {
			e.SysVar[0] = VMVar(e.saveStrsToFile(writePath, varNo, cnt))
		}
	default:
		e.getCaliValue()
		e.getCaliValue()
		e.logWarning("Unknown QE command %d", typ)
	}

	if e.SysVar[0] > 200 {
		e.logWarning("Failed to save (%d)", e.SysVar[0])
	}
}
