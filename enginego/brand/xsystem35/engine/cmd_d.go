// D 系列命令：cmdd.c 的忠实移植。
//
// 对应上游 src/cmdd.c，实现 DC/DI/DS/DR/DF（变量页分配、状态查询、
// 数组绑定/解绑与填充）。变量访问全部走 variable.go 已有的
// vAllocatePage / vGetPageStatus / vBindArray / vUnbindArray /
// vSliceSize / vResolveRef，不直接碰 VarPage 内部。
//
// DF 的上游实现用指针自增连续写内存；Go 没有指针算术，这里递增
// VarRef.Index 并每步重新解析，写出的变量序列与上游相同。
// 页 0 越界写入在上游是未定义行为，这里解析失败即停止，保留已写部分。
package engine

// commandDC 对应 cmdd.c 的 commandDC：分配变量页。
// maxindex 是最大下标，所以页大小是 maxindex+1；save 非 0 表示跨存档保存。
func (e *Engine) commandDC() {
	page := e.getCaliValue()
	maxindex := e.getCaliValue()
	save := e.getCaliValue()

	if !e.vAllocatePage(page, maxindex+1, save != 0) {
		e.logWarning("Array allocation failed: page=%d size=%d", page, maxindex)
	}
}

// commandDI 对应 cmdd.c 的 commandDI：查询页的使用标志与大小。
func (e *Engine) commandDI() {
	page := e.getCaliValue()
	varUse := e.getCaliVariable()
	varSize := e.getCaliVariable()

	inUse, size := e.vGetPageStatus(page)
	if varUse != nil {
		*varUse = inUse
	}
	if varSize != nil {
		*varSize = size
	}
}

// commandDS 对应 cmdd.c 的 commandDS：把数据变量绑定成某页的数组视图。
func (e *Engine) commandDS() {
	pointVar := e.getCaliVariable()
	var dataVar VarRef
	e.getCaliArray(&dataVar)
	offset := e.getCaliValue()
	page := e.getCaliValue()

	if !e.vBindArray(dataVar.Var, pointVar, offset, page) {
		e.logWarning("commandDS(): Array allocate failed")
		e.logWarning("if you are playing 'Pastel Chime', please patch to scenario(see patch/README.TXT for detail)")
	}
}

// commandDR 对应 cmdd.c 的 commandDR：解除数组绑定。
func (e *Engine) commandDR() {
	var dataVar VarRef
	e.getCaliArray(&dataVar)

	e.vUnbindArray(dataVar.Var)
}

// commandDF 对应 cmdd.c 的 commandDF：用 data 填满数组的一段。
func (e *Engine) commandDF() {
	var dataVar VarRef
	e.getCaliArray(&dataVar)
	cnt := e.getCaliValue()
	data := e.getCaliValue()

	// 只有绑定到非 0 页时才做切片长度检查；页 0 是系统变量，长度固定。
	if dataVar.Page != 0 {
		maxlen := e.vSliceSize(&dataVar)
		if cnt > maxlen {
			e.logWarning("%03d:%05x: count exceeds array boundary (%d > %d)",
				e.slGetPage(), e.slGetIndex(), cnt, maxlen)
			cnt = maxlen
		}
	}

	ref := dataVar
	p := e.vResolveRef(&ref)
	for ; cnt > 0; cnt-- {
		if p == nil {
			// 上游此处是指针越界写；Go 里安全地停在第一个越界位置。
			break
		}
		*p = VMVar(data)
		ref.Index++
		p = e.vResolveRef(&ref)
	}
}
