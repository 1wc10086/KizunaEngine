// 剧本执行与调用栈：scenario.c 的忠实移植。
//
// 栈是原始字节流（不是 Go 值栈），因为 .asd 存档格式按字节序列化它：
// STACK_FARCALL 帧是 [page:u16][addr:u32][0xFF]，STACK_NEARCALL 是
// [addr:u32][0xEE]，STACK_VARIABLE 是 [index:u16][page:u16][value:u16][0xDD]。
// 保持字节布局才能读写原版存档，也才能与上游的 sl_saveStack 逐字节一致。
package engine

import (
	"kizuna/enginego/brand/xsystem35/ald"
)

// 栈帧标记。数值是存档兼容的一部分，不能改。
const (
	StackFarCall   = 0xFF
	StackNearCall  = 0xEE
	StackVariable  = 0xDD
	StackTextColor = 0xCC
	StackTextSize  = 0xBB
	StackTextLoc   = 0xAA
)

// SaveFormat 对应 savedata.h 的 enum save_format。
type SaveFormat int

const (
	SaveFormatXsys35 SaveFormat = iota // 旧版 xsystem35
	SaveFormatSys36                    // System3.5 v2.x - System3.6
	SaveFormatSys38                    // System3.8 - System3.9
)

// StackFrameInfo 对应上游 struct stack_frame_info。
type StackFrameInfo struct {
	Tag  uint8
	Page uint16 // STACK_FARCALL
	Addr int
	// p 是遍历用的内部游标（对应上游 uint8_t *p）。
	p int
}

// StackInfo 对应上游 struct stack_info。
type StackInfo struct {
	TopAttr                 int
	PageCalls               int
	LabelCalls              int
	VarPushes               int
	LabelCallsAfterPageCall int
	VarPushesAfterCall      int
}

// stackReserve 对应 stack_reserve：保证还能再写 size 字节。
func (e *Engine) stackReserve(size int) {
	if len(e.Stack)+size <= cap(e.Stack) {
		return
	}
	newCap := cap(e.Stack) * 2
	if newCap < len(e.Stack)+size {
		newCap = len(e.Stack) + size
	}
	if newCap < 1024 {
		newCap = 1024
	}
	buf := make([]byte, len(e.Stack), newCap)
	copy(buf, e.Stack)
	e.Stack = buf
}

func (e *Engine) stackPushByte(v byte) { e.Stack = append(e.Stack, v) }

func (e *Engine) stackPushWord(v uint16) {
	e.Stack = append(e.Stack, byte(v), byte(v>>8))
}

func (e *Engine) stackPushDWord(v uint32) {
	e.Stack = append(e.Stack, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

// stackDrop 对应 stack_drop：越界是致命错误（上游 SYSERROR）。
func (e *Engine) stackDrop(n int) {
	if len(e.Stack)-n < 0 {
		e.fatal("stack underflow")
	}
	e.Stack = e.Stack[:len(e.Stack)-n]
}

// stackPop 保留截短前的切片来读取弹出的字节。C 版缩减栈顶指针后仍能读
// 底层缓冲区，Go 切片截短后则不能用新长度索引已弹出的内容。
func (e *Engine) stackPop(n int) []byte {
	stack := e.Stack
	e.stackDrop(n)
	return stack[len(e.Stack):]
}

func (e *Engine) stackPopByte() byte { return e.stackPop(1)[0] }

func (e *Engine) stackPopWord() int { return int(le16(e.stackPop(2), 0)) }

func (e *Engine) stackPopDWord() int { return int(le32(e.stackPop(4), 0)) }

// slInit 对应 sl_init：载入第 0 页并识别 S380 场景头。
func (e *Engine) slInit() error {
	e.Stack = e.Stack[:0]
	if err := e.slJmpFar(0); err != nil {
		return err
	}
	e.IsS380 = len(e.SCO) >= 4 && string(e.SCO[:4]) == "S380"
	return nil
}

// slReinit 对应 sl_reinit（UD 0）。
func (e *Engine) slReinit() error {
	return e.slInit()
}

// slGetw 对应 sl_getw：读一个小端 16 位。
func (e *Engine) slGetw() int {
	c0 := int(e.slGetc())
	c1 := int(e.slGetc())
	return c0 + (c1 << 8)
}

// slGetc 对应 sl_getc。
func (e *Engine) slGetc() byte {
	if e.Index < 0 || e.Index >= len(e.SCO) {
		return 0
	}
	c := e.SCO[e.Index]
	e.Index++
	return c
}

// slGetcAt 对应 sl_getcAt。
func (e *Engine) slGetcAt(adr int) int {
	if adr < 0 || adr >= len(e.SCO) {
		return 0
	}
	return int(e.SCO[adr])
}

// slGetwAt 对应 sl_getwAt。
func (e *Engine) slGetwAt(adr int) int {
	return e.slGetcAt(adr) + (e.slGetcAt(adr+1) << 8)
}

// slGetdAt 对应 sl_getdAt。
func (e *Engine) slGetdAt(adr int) int {
	return e.slGetwAt(adr) + (e.slGetwAt(adr+2) << 16)
}

// slGetaddr 对应 sl_getaddr。
func (e *Engine) slGetaddr() int {
	c0 := e.slGetw()
	c1 := e.slGetw()
	return c0 + (c1 << 16)
}

// slUngetc 对应 sl_ungetc。
func (e *Engine) slUngetc() { e.Index-- }

// slGetString 对应 sl_getString：读到 term 为止。
func (e *Engine) slGetString(term byte) string {
	buf := make([]byte, 0, 64)
	// 上游靠剧本保证终止符存在；损坏的页会一直读到映射区外。这里以页尾
	// 为界，行为与“读不到终止符就停”一致，不会死循环。
	for e.Index >= 0 && e.Index < len(e.SCO) {
		c := e.slGetc()
		if c == term {
			break
		}
		buf = append(buf, c)
	}
	return string(buf)
}

// slGetConstString 对应 sl_getConstString：跳过首字节，之后每个字节是
// “半字节交换”的压缩字符（高 4 位与低 4 位互换）。
func (e *Engine) slGetConstString() string {
	e.slGetc()
	buf := make([]byte, 0, 32)
	for {
		c := e.slGetc()
		if c == 0 {
			break
		}
		buf = append(buf, ((c&0xf0)>>4)+((c&0x0f)<<4))
	}
	return string(buf)
}

// slJmpNear 对应 sl_jmpNear。
func (e *Engine) slJmpNear(address int) { e.Index = address }

// slJmpFar 对应 sl_jmpFar：切换到 page，并从页头的当前位置表跳到入口。
func (e *Engine) slJmpFar(page int) error {
	data, err := e.DRI.Get(ald.DRIFileSCO, page)
	if err != nil || data == nil {
		return errNoScenarioPage
	}
	if e.ScoFile != nil {
		e.ScoFile.Release()
	}
	e.ScoFile = data
	e.SCO = data.Bytes
	e.Page = page
	e.Index = int(le32(e.SCO, 4))
	return nil
}

// slJmpFar2 对应 sl_jmpFar2：切换到 page 的指定地址。
func (e *Engine) slJmpFar2(page, address int) error {
	data, err := e.DRI.Get(ald.DRIFileSCO, page)
	if err != nil || data == nil {
		return errNoScenarioPage
	}
	if e.ScoFile != nil {
		e.ScoFile.Release()
	}
	e.ScoFile = data
	e.SCO = data.Bytes
	e.Page = page
	e.Index = address
	return nil
}

// slCallNear 对应 sl_callNear。
func (e *Engine) slCallNear(address int) {
	e.stackReserve(4 + 1)
	e.stackPushDWord(uint32(e.Index))
	e.stackPushByte(StackNearCall)
	e.slJmpNear(address)
}

// slRetNear 对应 sl_retNear：弹到最近的 NEARCALL 帧，途中恢复状态。
func (e *Engine) slRetNear() {
	for {
		tag := e.stackPopByte()
		if tag == StackNearCall {
			break
		}
		if tag == StackFarCall {
			e.fatal("label return from page call")
		}
		e.popState(tag)
	}
	address := e.stackPopDWord()
	e.slJmpNear(address)
}

// slCallFar 对应 sl_callFar。
func (e *Engine) slCallFar(page int) {
	e.stackReserve(2 + 4 + 1)
	e.stackPushWord(uint16(e.Page + 1))
	e.stackPushDWord(uint32(e.Index))
	e.stackPushByte(StackFarCall)
	if err := e.slJmpFar(page); err != nil {
		e.slRetFar()
	}
}

// slCallFar2 对应 sl_callFar2。
func (e *Engine) slCallFar2(page, address int) {
	e.stackReserve(2 + 4 + 1)
	e.stackPushWord(uint16(e.Page + 1))
	e.stackPushDWord(uint32(e.Index))
	e.stackPushByte(StackFarCall)
	if err := e.slJmpFar2(page, address); err != nil {
		e.slRetFar()
	}
}

// slRetFar 对应 sl_retFar。
func (e *Engine) slRetFar() {
	for {
		tag := e.stackPopByte()
		if tag == StackFarCall {
			break
		}
		if tag == StackNearCall {
			e.stackDrop(4)
		} else {
			e.popState(tag)
		}
	}
	address := e.stackPopDWord()
	page := e.stackPopWord() - 1
	_ = e.slJmpFar2(page, address)
}

// slClearStack 对应 sl_clearStack（UC 0）。
func (e *Engine) slClearStack(restore bool) {
	if !restore {
		e.Stack = e.Stack[:0]
		return
	}
	for len(e.Stack) > 0 {
		tag := e.stackPopByte()
		switch tag {
		case StackNearCall:
			e.stackDrop(4)
		case StackFarCall:
			e.stackDrop(4 + 2)
		default:
			e.popState(tag)
		}
	}
}

// slDropPageCalls 对应 sl_dropPageCalls（UC 2）。
func (e *Engine) slDropPageCalls(cnt int) {
	for cnt > 0 {
		tag := e.stackPopByte()
		switch tag {
		case StackNearCall:
			e.stackDrop(4)
		case StackFarCall:
			e.stackDrop(4 + 2)
			cnt--
		default:
			e.popState(tag)
		}
	}
}

// slDropLabelCalls 对应 sl_dropLabelCalls（UC 1）。
func (e *Engine) slDropLabelCalls(cnt int) {
	for cnt > 0 {
		tag := e.stackPopByte()
		switch tag {
		case StackNearCall:
			e.stackDrop(4)
			cnt--
		case StackFarCall:
			e.stackPushByte(tag)
			return
		default:
			e.popState(tag)
		}
	}
}

// slPushVar 对应 sl_pushVar（US）：把变量当前值压栈，供后续 slPopVar 恢复。
func (e *Engine) slPushVar(vref *VarRef, cnt int) {
	e.stackReserve((2 + 2 + 2 + 1) * cnt)
	val := e.vResolveRef(vref)
	if val == nil {
		return
	}
	limit := e.vSliceSize(vref)
	if limit > cnt {
		limit = cnt
	}
	vals := varSlice(val, limit)
	for i := 0; i < limit; i++ {
		e.stackPushWord(uint16(vref.Index + i))
		e.stackPushWord(uint16(vref.Page))
		e.stackPushWord(vals[i])
		e.stackPushByte(StackVariable)
	}
}

// slPopVar 对应 sl_popVar（UG）。
func (e *Engine) slPopVar(vref *VarRef, cnt int) {
	val := e.vResolveRef(vref)
	if val == nil {
		return
	}
	slots := varSlice(val, e.vSliceSize(vref))
	for i := cnt; i > 0; i-- {
		if e.stackPopByte() != StackVariable {
			e.fatal("stack top is not a variable push")
		}
		v := e.stackPopWord()
		e.stackDrop(2 + 2)
		idx := vref.Index + i - 1
		if idx >= 0 && idx < len(slots) {
			slots[idx] = uint16(v)
		}
	}
}

// saveStackFrame 对应上游 struct save_stack_frame（旧版 xsystem35 的 int 数组格式）。
type saveStackFrame struct {
	next *saveStackFrame
	buf  []int
}

func pushSaveStackFrame(size int, next *saveStackFrame) *saveStackFrame {
	return &saveStackFrame{next: next, buf: make([]int, size)}
}

// 旧 xsystem35 栈帧内部的类型标记（与 enum save_stack_frame_type 一致）。
const (
	saveNearJmp  = 1
	saveFarJmp   = 2
	saveVariable = 3
	saveTxxState = 4
	txxTextColor = 1
	txxTextSize  = 2
	txxTextLoc   = 3
)

// slSaveStack 对应 sl_saveStack。
func (e *Engine) slSaveStack(format SaveFormat) []byte {
	if format != SaveFormatXsys35 {
		return append([]byte(nil), e.Stack...)
	}

	var frame *saveStackFrame
	for sp := len(e.Stack); sp > 0; {
		switch e.Stack[sp-1] {
		case StackFarCall:
			sp -= 7
			frame = pushSaveStackFrame(4, frame)
			frame.buf[3] = saveFarJmp
			frame.buf[2] = 2
			frame.buf[1] = int(le16(e.Stack, sp)) - 1
			frame.buf[0] = int(le32(e.Stack, sp+2))
		case StackNearCall:
			sp -= 5
			frame = pushSaveStackFrame(3, frame)
			frame.buf[2] = saveNearJmp
			frame.buf[1] = 1
			frame.buf[0] = int(le32(e.Stack, sp))
		case StackVariable:
			sp -= 7
			index := int(le16(e.Stack, sp))
			page := int(le16(e.Stack, sp+2))
			value := int(le16(e.Stack, sp+4))
			if frame != nil && frame.buf[len(frame.buf)-1] == saveVariable {
				count := frame.buf[len(frame.buf)-2]
				fpage := frame.buf[len(frame.buf)-3]
				base := frame.buf[len(frame.buf)-4]
				if page == fpage && index == base-1 {
					// 与上游逐字段一致：先扩容一格，再从尾部往前写。顺序反了
					// 会改变 .asd 栈帧的字节布局，原版存档就读不回来了。
					frame.buf = append(frame.buf, 0)
					n := len(frame.buf)
					frame.buf[n-1] = saveVariable
					frame.buf[n-2] = count + 1
					frame.buf[n-3] = page
					frame.buf[n-4] = base - 1
					frame.buf[n-5] = value
					continue
				}
			}
			frame = pushSaveStackFrame(5, frame)
			frame.buf[4] = saveVariable
			frame.buf[3] = 3
			frame.buf[2] = page
			frame.buf[1] = index
			frame.buf[0] = value
		case StackTextColor:
			sp -= 3
			frame = pushSaveStackFrame(5, frame)
			frame.buf[4] = saveTxxState
			frame.buf[3] = 3
			frame.buf[2] = txxTextColor
			frame.buf[1] = int(e.Stack[sp])
			frame.buf[0] = int(e.Stack[sp+1])
		case StackTextSize:
			sp -= 6
			frame = pushSaveStackFrame(5, frame)
			frame.buf[4] = saveTxxState
			frame.buf[3] = 3
			frame.buf[2] = txxTextSize
			frame.buf[1] = int(e.Stack[sp])
			frame.buf[0] = int(le32(e.Stack, sp+1))
		case StackTextLoc:
			sp -= 9
			frame = pushSaveStackFrame(5, frame)
			frame.buf[4] = saveTxxState
			frame.buf[3] = 3
			frame.buf[2] = txxTextLoc
			frame.buf[1] = int(le32(e.Stack, sp))
			frame.buf[0] = int(le32(e.Stack, sp+4))
		default:
			e.fatal("broken stack")
		}
	}

	total := 0
	for f := frame; f != nil; f = f.next {
		total += len(f.buf)
	}
	out := make([]int, total)
	p := out
	for f := frame; f != nil; {
		copy(p, f.buf)
		p = p[len(f.buf):]
		f = f.next
	}
	// 上游按 int 数组写出；.asd 是小端文件，所以在小端设备上就是原样内存。
	return intsToLEBytes(out)
}

// slLoadStack 对应 sl_loadStack。
func (e *Engine) slLoadStack(format SaveFormat, data []byte) {
	if format != SaveFormatXsys35 {
		e.Stack = append(e.Stack[:0], data...)
		return
	}
	ints := leBytesToInts(data)
	var frame *saveStackFrame
	for p := len(ints); p > 0; {
		length := ints[p-2] + 2
		p -= length
		frame = pushSaveStackFrame(length, frame)
		copy(frame.buf, ints[p:p+length])
	}

	e.Stack = e.Stack[:0]
	for f := frame; f != nil; f = f.next {
		switch f.buf[len(f.buf)-1] {
		case saveNearJmp:
			if len(f.buf) != 3 {
				e.fatal("broken stack data")
			}
			e.stackReserve(4 + 1)
			e.stackPushDWord(uint32(f.buf[0]))
			e.stackPushByte(StackNearCall)
		case saveFarJmp:
			if len(f.buf) != 4 {
				e.fatal("broken stack data")
			}
			e.stackReserve(2 + 4 + 1)
			e.stackPushWord(uint16(f.buf[1] + 1))
			e.stackPushDWord(uint32(f.buf[0]))
			e.stackPushByte(StackFarCall)
		case saveVariable:
			if len(f.buf) < 5 {
				e.fatal("broken stack data")
			}
			count := len(f.buf) - 4
			page := f.buf[len(f.buf)-3]
			base := f.buf[len(f.buf)-4]
			e.stackReserve((2 + 2 + 2 + 1) * count)
			for i := 0; i < count; i++ {
				e.stackPushWord(uint16(base + i))
				e.stackPushWord(uint16(page))
				e.stackPushWord(uint16(f.buf[count-1-i]))
				e.stackPushByte(StackVariable)
			}
		case saveTxxState:
			if len(f.buf) != 5 {
				e.fatal("broken stack data")
			}
			switch f.buf[2] {
			case txxTextColor:
				e.stackReserve(1 + 1 + 1)
				e.stackPushByte(byte(f.buf[1]))
				e.stackPushByte(byte(f.buf[0]))
				e.stackPushByte(StackTextColor)
			case txxTextSize:
				e.stackReserve(1 + 4 + 1)
				e.stackPushByte(byte(f.buf[1]))
				e.stackPushDWord(uint32(f.buf[0]))
				e.stackPushByte(StackTextSize)
			case txxTextLoc:
				e.stackReserve(4 + 4 + 1)
				e.stackPushDWord(uint32(f.buf[1]))
				e.stackPushDWord(uint32(f.buf[0]))
				e.stackPushByte(StackTextLoc)
			default:
				e.fatal("broken stack data")
			}
		default:
			e.fatal("broken stack data")
		}
	}
}

// slGetStackInfo 对应 sl_getStackInfo。
func (e *Engine) slGetStackInfo(info *StackInfo) {
	*info = StackInfo{}
	var sfi *StackFrameInfo
	for {
		sfi = e.slNextStackFrame(sfi)
		if sfi == nil {
			break
		}
		switch sfi.Tag {
		case StackNearCall:
			info.LabelCalls++
			if info.PageCalls == 0 {
				info.LabelCallsAfterPageCall++
			}
		case StackFarCall:
			info.PageCalls++
		case StackVariable:
			info.VarPushes++
			if info.PageCalls+info.LabelCalls == 0 {
				info.VarPushesAfterCall++
			}
		}
	}
}

// slPushTextColor 对应 sl_pushTextColor（TPC）。
func (e *Engine) slPushTextColor(typ, color byte) {
	e.stackReserve(1 + 1 + 1)
	e.stackPushByte(typ)
	e.stackPushByte(color)
	e.stackPushByte(StackTextColor)
}

// slPushTextSize 对应 sl_pushTextSize（TPS）。
func (e *Engine) slPushTextSize(typ byte, size int) {
	e.stackReserve(1 + 4 + 1)
	e.stackPushByte(typ)
	e.stackPushDWord(uint32(size))
	e.stackPushByte(StackTextSize)
}

// slPushTextLoc 对应 sl_pushTextLoc（TPP）。
func (e *Engine) slPushTextLoc(x, y int) {
	e.stackReserve(4 + 4 + 1)
	e.stackPushDWord(uint32(x))
	e.stackPushDWord(uint32(y))
	e.stackPushByte(StackTextLoc)
}

// slPopState 对应 sl_popState（TOx）。
func (e *Engine) slPopState(expected byte) {
	tag := e.stackPopByte()
	if tag != expected {
		e.stackPushByte(tag)
		e.logWarning("unexpected stack top type")
		return
	}
	e.popState(tag)
}

// popState 对应 scenario.c 的 static pop_state。
func (e *Engine) popState(tag byte) {
	switch tag {
	case StackVariable:
		value := e.stackPopWord()
		page := e.stackPopWord()
		index := e.stackPopWord()
		if page >= 0 && page < PAGE_MAX && index < len(e.VarPage[page].Value) {
			e.VarPage[page].Value[index] = uint16(value)
		}
	case StackTextColor:
		color := e.stackPopByte()
		typ := e.stackPopByte()
		e.slRestoreTextColor(typ, color)
	case StackTextSize:
		size := e.stackPopDWord()
		typ := e.stackPopByte()
		e.slRestoreTextSize(typ, size)
	case StackTextLoc:
		x := e.stackPopDWord()
		y := e.stackPopDWord()
		e.msgSetMessageLocation(x, y)
	default:
		e.fatal("broken stack")
	}
}

// slNextStackFrame 对应 sl_nextStackFrame：从栈顶向下逐帧遍历。
// sfi 为 nil 时从头开始；返回的指针在下次调用时被复用（与上游 static 一致）。
func (e *Engine) slNextStackFrame(sfi *StackFrameInfo) *StackFrameInfo {
	frame := e.stackFrameScratch
	if sfi == nil {
		frame = StackFrameInfo{p: len(e.Stack)}
	} else {
		frame = *sfi
	}
	if frame.p <= 0 {
		return nil
	}
	frame.Tag = e.Stack[frame.p-1]
	switch frame.Tag {
	case StackNearCall:
		frame.p -= 5
		frame.Addr = int(le32(e.Stack, frame.p))
	case StackFarCall:
		frame.p -= 7
		frame.Page = uint16(le16(e.Stack, frame.p) - 1)
		frame.Addr = int(le32(e.Stack, frame.p+2))
	case StackVariable:
		frame.p -= 7
	case StackTextColor:
		frame.p -= 3
	case StackTextSize:
		frame.p -= 6
	case StackTextLoc:
		frame.p -= 9
	default:
		e.fatal("broken stack")
	}
	e.stackFrameScratch = frame
	return &e.stackFrameScratch
}

// slSetDataTable 对应 sl_setDataTable：为 # 命令切换数据页。
func (e *Engine) slSetDataTable(page, index int) []byte {
	if e.DataTableFile != nil {
		e.DataTableFile.Release()
	}
	data, err := e.DRI.Get(ald.DRIFileSCO, page)
	if err != nil || data == nil {
		e.DataTableFile = nil
		return nil
	}
	e.DataTableFile = data
	if index < 0 || index > len(data.Bytes) {
		return nil
	}
	return data.Bytes[index:]
}

// slReturnGoto 对应 sl_returnGoto：从函数返回并跳到指定地址。
func (e *Engine) slReturnGoto(address int) {
	var tag byte
	for {
		tag = e.stackPopByte()
		if tag == StackFarCall || tag == StackNearCall {
			break
		}
		e.popState(tag)
	}
	if tag == StackFarCall {
		e.stackDrop(4)
		page := e.stackPopWord() - 1
		_ = e.slJmpFar2(page, address)
	} else {
		e.stackDrop(4)
		e.slJmpNear(address)
	}
}

// ---- 小端读写 ----

func le16(b []byte, off int) uint16 {
	if off < 0 || off+2 > len(b) {
		return 0
	}
	return uint16(b[off]) | uint16(b[off+1])<<8
}

func le32(b []byte, off int) uint32 {
	if off < 0 || off+4 > len(b) {
		return 0
	}
	return uint32(b[off]) | uint32(b[off+1])<<8 | uint32(b[off+2])<<16 | uint32(b[off+3])<<24
}

func intsToLEBytes(values []int) []byte {
	out := make([]byte, len(values)*4)
	for i, v := range values {
		out[i*4] = byte(v)
		out[i*4+1] = byte(v >> 8)
		out[i*4+2] = byte(v >> 16)
		out[i*4+3] = byte(v >> 24)
	}
	return out
}

func leBytesToInts(data []byte) []int {
	out := make([]int, len(data)/4)
	for i := range out {
		out[i] = int(le32(data, i*4))
	}
	return out
}
