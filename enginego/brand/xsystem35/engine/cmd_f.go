// F 系列命令：cmdf.c 的忠实移植。
//
// 对应上游 src/cmdf.c，实现 commandF 分派与 F1..F11。F1..F7 操作 # 命令
// 建立的数据表（Engine.DataTableAddr）和 F6 记住的变量位置；F8..F11 在上游
// 就是 TRACE_UNIMPLEMENTED，只读取两个参数。
//
// 数据表是原始字节流，上游用 char*/uint16_t* 指针在其上移动：
//   - 字符串按 C 字符串（NUL 结尾）处理；
//   - 16 位读取是小端（LittleEndian_getW）。
//
// 指针越过末尾在上游是未定义行为；这里停在末尾，越界读取由 le16 的边界检查
// 返回 0，避免 Go 切片越界 panic。
//
// F4/F5/F6/F7 上游对 vmvar_t* 做自增（read_var++、F6Index[j]+i）。Go 没有
// 指针算术：用 VarRef 记录起始位置，递增 Index 后经 vResolveRef 定位。
// 页内行为与上游相同；越过变量页边界时上游是越界写，这里解析失败即跳过。
//
// TRACE() 只是调试构建的日志，不影响命令语义，本移植省略。
package engine

// f6Index 对应 cmdf.c 的 static vmvar_t *F6Index[256]：F6 登记变量位置，
// F7 按 (列, 行) 把数据表里的字写进这些变量。nil 表示该列还没登记。
var f6Index [256]*VarRef

// commandF 对应 cmdf.c 的 commandF：按子命令字节分派。
func (e *Engine) commandF() {
	switch e.slGetc() {
	case 1:
		e.commandF1()
	case 2:
		e.commandF2()
	case 3:
		e.commandF3()
	case 4:
		e.commandF4()
	case 5:
		e.commandF5()
	case 6:
		e.commandF6()
	case 7:
		e.commandF7()
	case 8:
		e.commandF8()
	case 9:
		e.commandF9()
	case 10:
		e.commandF10()
	case 11:
		e.commandF11()
	default:
		// 上游 default 分支什么也不做。
	}
}

// cStringBytes 返回 p 到第一个 NUL 为止的视图，对应 C 的 char* 字符串语义。
func cStringBytes(p []byte) []byte {
	for i, b := range p {
		if b == 0 {
			return p[:i]
		}
	}
	return p
}

// skipCString 对应 C 的 p += strlen(p) + 1：跳过当前字符串与结尾 NUL。
// 没有 NUL 或已经越过末尾时停在末尾（上游此时指针越界，是未定义行为）。
func skipCString(p []byte) []byte {
	n := len(cStringBytes(p))
	if n >= len(p) {
		return p[len(p):]
	}
	return p[n+1:]
}

// dataTableSkip 对应上游对 nact->datatbl_addr 的指针前进 n 字节。
// 越过末尾时停在末尾，后续读取由 le16 返回 0。
func (e *Engine) dataTableSkip(n int) {
	if n <= 0 {
		return
	}
	if n >= len(e.DataTableAddr) {
		e.DataTableAddr = e.DataTableAddr[len(e.DataTableAddr):]
		return
	}
	e.DataTableAddr = e.DataTableAddr[n:]
}

// commandF1 对应 cmdf.c 的 commandF1：把数据表里第 skip 个字符串读进字符串变量，
// 并把数据表游标移到该字符串之后。
func (e *Engine) commandF1() {
	strNumber := e.getCaliValue()
	skip := e.getCaliValue()

	p := e.DataTableAddr
	for i := 0; i < skip; i++ {
		p = skipCString(p)
	}
	e.svarSet(strNumber, string(cStringBytes(p)))
	e.DataTableAddr = skipCString(p)
}

// commandF2 对应 cmdf.c 的 commandF2：读数据表第 skip 个 16 位字，
// 然后游标前进一个字。
func (e *Engine) commandF2() {
	readVar := e.getCaliVariable()
	skip := e.getCaliValue()

	// 上游是 uint16_t* p += skip，按字（2 字节）前进。
	w := le16(e.DataTableAddr, skip*2)
	if readVar != nil {
		*readVar = VMVar(w)
	}
	e.dataTableSkip(skip*2 + 2)
}

// commandF3 对应 cmdf.c 的 commandF3：只读数据表第 skip 个 16 位字，不移动游标。
func (e *Engine) commandF3() {
	readVar := e.getCaliVariable()
	skip := e.getCaliValue()

	w := le16(e.DataTableAddr, skip*2)
	if readVar != nil {
		*readVar = VMVar(w)
	}
}

// commandF4 对应 cmdf.c 的 commandF4：从数据表连续读 count 个字，
// 写进从 read_var 开始的连续变量，并把游标前进 count 个字。
func (e *Engine) commandF4() {
	var ref VarRef
	ok := e.getCaliArray(&ref)
	count := e.getCaliValue()

	if !ok {
		// 上游拿到 NULL 指针，第一次写就崩溃；这里告警并只消费数据表。
		e.logWarning("F4: invalid variable reference")
	}
	for i := 0; ok && i < count; i++ {
		r := ref
		r.Index += i
		if p := e.vResolveRef(&r); p != nil {
			*p = VMVar(le16(e.DataTableAddr, i*2))
		}
	}
	e.dataTableSkip(count * 2)
}

// commandF5 对应 cmdf.c 的 commandF5：与 F4 相同，但不移动数据表游标。
func (e *Engine) commandF5() {
	var ref VarRef
	ok := e.getCaliArray(&ref)
	count := e.getCaliValue()

	if !ok {
		e.logWarning("F5: invalid variable reference")
	}
	for i := 0; ok && i < count; i++ {
		r := ref
		r.Index += i
		if p := e.vResolveRef(&r); p != nil {
			*p = VMVar(le16(e.DataTableAddr, i*2))
		}
	}
}

// commandF6 对应 cmdf.c 的 commandF6：登记第 index 列的变量位置，供 F7 使用。
func (e *Engine) commandF6() {
	var ref VarRef
	ok := e.getCaliArray(&ref)
	index := e.getCaliValue()

	if index < 0 || index >= len(f6Index) {
		e.logWarning("F6: index out of range %d", index)
		return
	}
	if !ok {
		// 上游存的是 NULL，F7 解引用时崩溃；这里存 nil，由 F7 告警跳过。
		e.logWarning("F6: invalid variable reference")
		f6Index[index] = nil
		return
	}
	r := ref
	f6Index[index] = &r
}

// commandF7 对应 cmdf.c 的 commandF7：按 data_width 列、count 行的顺序
// 从数据表读字，写进 F6 登记的变量（第 j 列第 i 行写到 F6Index[j]+i）。
func (e *Engine) commandF7() {
	dataWidth := e.getCaliValue()
	count := e.getCaliValue()

	off := 0
	if dataWidth > len(f6Index) {
		e.logWarning("F7: data width %d exceeds F6Index size %d", dataWidth, len(f6Index))
	}
	for i := 0; i < count; i++ {
		for j := 0; j < dataWidth; j++ {
			w := le16(e.DataTableAddr, off)
			off += 2

			if j >= len(f6Index) {
				// 上游越界读 F6Index[j]；这里只消费数据表。
				continue
			}
			base := f6Index[j]
			if base == nil {
				// 上游会解引用 NULL；这里告警后继续消费数据表。
				e.logWarning("F7: F6Index[%d] is not set", j)
				continue
			}
			r := *base
			r.Index += i
			if p := e.vResolveRef(&r); p != nil {
				*p = VMVar(w)
			}
		}
	}
	e.dataTableSkip(off)
}

// commandF8 对应 cmdf.c 的 commandF8：上游未实现，只读参数。
func (e *Engine) commandF8() {
	snum := e.getCaliValue()
	scnt := e.getCaliValue()
	e.logInfo("F8 unimplemented: %d,%d", snum, scnt)
}

// commandF9 对应 cmdf.c 的 commandF9：上游未实现，只读参数。
func (e *Engine) commandF9() {
	snum := e.getCaliValue()
	scnt := e.getCaliValue()
	e.logInfo("F9 unimplemented: %d,%d", snum, scnt)
}

// commandF10 对应 cmdf.c 的 commandF10：上游未实现，只读参数。
func (e *Engine) commandF10() {
	snum := e.getCaliValue()
	scnt := e.getCaliValue()
	e.logInfo("F10 unimplemented: %d,%d", snum, scnt)
}

// commandF11 对应 cmdf.c 的 commandF11：上游未实现，只读参数。
func (e *Engine) commandF11() {
	snum := e.getCaliValue()
	ends := e.getCaliValue()
	e.logInfo("F11 unimplemented: %d,%d", snum, ends)
}
