// 2F60 命令：cmd2F60.c 的忠实移植。
//
// 2F60 是“调用 .ain 里声明的扩展 DLL 函数”的命令：先读 32 位的 DLL 类型号，
// 再读 32 位函数号（上游 sl_getdw 就是 sl_getaddr 的别名），然后在
// nact->ain.dll 表里找到入口并调用。Go 版把 C 的函数指针换成了
// DLLFunc.Entry：modules.go 在解析 .ain 时按模块名/函数名绑定 Go 实现。
//
// 错误语义与上游 SYSERROR 一致：DLL 表未初始化、类型/函数号越界、
// 入口未实现都是致命错误。上游在越界时仍会格式化 dll[type].name（未定义
// 行为），这里只打印能安全取得的部分。
package engine

// commands2F60 对应 cmd2F60.c 的 commands2F60。
func (e *Engine) commands2F60() {
	// sl_getdw 是 sl_getaddr 的别名：32 位小端。
	typ := e.slGetaddr()  // DLL type
	fnum := e.slGetaddr() // function number

	if e.AIN.DLLs == nil {
		e.fatal("No DLL initilized")
	}
	if typ < 0 || typ >= len(e.AIN.DLLs) {
		e.fatal("Can't continue further scenario.(%d,%d)", typ, fnum)
	}
	dll := &e.AIN.DLLs[typ]
	if fnum < 0 || fnum >= len(dll.Functions) {
		e.fatal("Can't continue further scenario.(%d,%d)(%s)", typ, fnum, dll.Name)
	}
	fn := &dll.Functions[fnum]
	if fn.Entry == nil {
		e.fatal("Can't continue further scenario.(%d,%d)(%s,%s)", typ, fnum, dll.Name, fn.Name)
	}
	fn.Entry(e)
}
