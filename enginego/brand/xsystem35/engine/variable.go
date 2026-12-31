// 变量管理：variable.c 的忠实移植。
//
// System3.x 的变量模型是 16 位整数数组：第 0 页是 65537 个“系统变量”，
// 其余 255 页由脚本用 DC/DS/DR 命令动态分配，并通过 DS 把某个系统变量绑定成
// 数组视图。字符串变量是另一套（5000 个槽位，默认全是空串）。
//
// 保留上游的“页 + 下标”模型而不是换成 map/切片：存档格式（.asd）逐页写入
// varPage，页号与大小是兼容老存档的硬约束。
package engine

import (
	"kizuna/enginego/brand/xsystem35/gfx"
	"kizuna/enginego/core"
)

// 与上游 variable.c 相同的上限。
const (
	// SYSVAR_MAX 是页 0 的大小。System3.9 的初始系统页大小就是 65537
	// （不是 65536），多出来的一格被脚本当作哨兵使用。
	SYSVAR_MAX = 65537
	// STRVAR_MAX 是字符串变量初值数量。
	STRVAR_MAX = 5000
	// SYSVARLONG_MAX 是 64 位（double）变量数量（LD/LN 命令族）。
	SYSVARLONG_MAX = 128
	// PAGE_MAX 是变量页数上限。
	PAGE_MAX = 256
)

// VMVar 对应上游 vmvar_t（uint16_t）。
type VMVar = uint16

// VarPage 对应上游 struct VarPage。
type VarPage struct {
	Size     int
	SaveFlag bool
	Value    []VMVar
}

// VarRef 对应上游 struct VarRef：解析后的变量位置。
type VarRef struct {
	Var   int
	Page  int
	Index int
}

// VarAttributes 对应上游 static VariableAttributes：数组绑定信息。
type VarAttributes struct {
	PointVar *VMVar
	Page     int
	Offset   int
}

// CharacterEncoding 对应上游 utfsjis.h 的枚举。
type CharacterEncoding int

const (
	ShiftJIS CharacterEncoding = iota
	UTF8
	GBK // 兼容 Windows 简体中文汉化，ZU 不直接使用这个值。
)

// initVariables 对应 v_init：建立页 0 与字符串变量。
func (e *Engine) initVariables() {
	e.VarPage[0].Value = e.SysVar
	e.VarPage[0].Size = SYSVAR_MAX
	e.VarPage[0].SaveFlag = true
	e.svarInit(STRVAR_MAX - 1)
}

// resetVariables 对应 v_reset：清空变量并重建页 0。
func (e *Engine) resetVariables() {
	clear(e.SysVar)
	e.Attributes = make([]VarAttributes, SYSVAR_MAX)
	e.LongVar = [SYSVARLONG_MAX]float64{}
	for i := 1; i < PAGE_MAX; i++ {
		e.VarPage[i] = VarPage{}
	}
	for i := range e.StrVar {
		e.StrVar[i] = ""
	}
	e.initVariables()
}

// vRefIndexed 对应 v_ref_indexed。
//
// 为什么页 0 要做 index += var：未分配数组的 VAR_n[i] 被解释成 VAR_(n+i)，
// 这是 System3.x 脚本把连续系统变量当数组用的老语义，不能改成越界报错。
func (e *Engine) vRefIndexed(v int, index int, ref *VarRef) *VMVar {
	if v < 0 || v >= len(e.Attributes) {
		return nil
	}
	attr := &e.Attributes[v]
	page := attr.Page

	if page == 0 {
		if index < 0 {
			index = 0
		}
		index += v
		if ref != nil {
			ref.Var = v
			ref.Page = page
			ref.Index = index
		}
		if index >= SYSVAR_MAX {
			return nil
		}
		return &e.SysVar[index]
	}

	if index < 0 { // 隐式数组访问：用绑定时记录的指针值
		if attr.PointVar == nil {
			return nil
		}
		index = int(*attr.PointVar)
	}
	index += attr.Offset
	if ref != nil {
		ref.Var = v
		ref.Page = page
		ref.Index = index
	}
	if page < 0 || page >= PAGE_MAX || index >= e.VarPage[page].Size {
		return nil
	}
	return &e.VarPage[page].Value[index]
}

// vRef 是上游 static inline v_ref。
func (e *Engine) vRef(v int, ref *VarRef) *VMVar {
	return e.vRefIndexed(v, -1, ref)
}

// vResolveRef 是上游 static inline v_resolveRef。
func (e *Engine) vResolveRef(r *VarRef) *VMVar {
	if r == nil || r.Page < 0 || r.Page >= PAGE_MAX {
		return nil
	}
	page := &e.VarPage[r.Page]
	if r.Index < 0 || r.Index >= len(page.Value) {
		return nil
	}
	return &page.Value[r.Index]
}

// vSliceSize 是上游 static inline v_sliceSize：从引用位置到页尾的长度。
func (e *Engine) vSliceSize(r *VarRef) int {
	if r == nil || r.Page < 0 || r.Page >= PAGE_MAX {
		return 0
	}
	n := e.VarPage[r.Page].Size - r.Index
	if n < 0 {
		return 0
	}
	return n
}

// vAllocatePage 对应 v_allocatePage（DC 命令）。
func (e *Engine) vAllocatePage(page, size int, saveflag bool) bool {
	if page < 0 || page >= PAGE_MAX {
		return false
	}
	if size <= 0 || size > 65536 {
		return false
	}
	if page != 0 {
		buf := make([]VMVar, size)
		if old := e.VarPage[page].Value; old != nil {
			copy(buf, old)
		}
		e.VarPage[page].Value = buf
	}
	e.VarPage[page].Size = size
	e.VarPage[page].SaveFlag = saveflag
	return true
}

// vBindArray 对应 v_bindArray（DS 命令）。
func (e *Engine) vBindArray(datavar int, pointvar *VMVar, offset, page int) bool {
	if datavar < 0 || datavar >= SYSVAR_MAX {
		return false
	}
	if page <= 0 || page >= PAGE_MAX {
		return false
	}
	if offset < 0 || offset >= e.VarPage[page].Size {
		return false
	}
	e.Attributes[datavar] = VarAttributes{PointVar: pointvar, Page: page, Offset: offset}
	return true
}

// vUnbindArray 对应 v_unbindArray（DR 命令）。
func (e *Engine) vUnbindArray(datavar int) bool {
	if datavar < 0 || datavar >= len(e.Attributes) {
		return false
	}
	e.Attributes[datavar].Page = 0
	return true
}

// vGetPageStatus 对应 v_getPageStatus（DI 命令）。
func (e *Engine) vGetPageStatus(page int) (inUse VMVar, size VMVar) {
	if page == 0 {
		return 0, 1 // 上游注释就是 "why..."：页 0 固定报告 1
	}
	if page < 0 || page >= PAGE_MAX {
		return 0, 0
	}
	return boolVar(e.VarPage[page].Value != nil), VMVar(e.VarPage[page].Size & 0xffff)
}

func boolVar(b bool) VMVar {
	if b {
		return 1
	}
	return 0
}

// ---- 字符串变量 ----

// svarInit 对应 svar_init：按需扩容/缩容字符串变量表。
func (e *Engine) svarInit(maxIndex int) {
	if maxIndex < 0 {
		maxIndex = 0
	}
	old := e.StrVar
	if len(old) > maxIndex+1 {
		old = old[:maxIndex+1]
	}
	buf := make([]string, maxIndex+1)
	copy(buf, old)
	e.StrVar = buf
}

// svarMaxIndex 对应 svar_maxindex。
func (e *Engine) svarMaxIndex() int { return len(e.StrVar) - 1 }

// svarSet 对应 svar_set。
func (e *Engine) svarSet(no int, str string) {
	if no < 0 || no >= len(e.StrVar) {
		core.Logf("xsystem35: string index out of range: %d", no)
		return
	}
	e.StrVar[no] = str
}

// svarGet 对应 svar_get。
func (e *Engine) svarGet(no int) string {
	if no < 0 || no >= len(e.StrVar) {
		core.Logf("xsystem35: string index out of range: %d", no)
		return ""
	}
	return e.StrVar[no]
}

// advanceChar 对应 utfsjis.c 的 advance_char：按编码前进一个字符。
func (e *Engine) advanceChar(s string, pos int) int {
	if pos >= len(s) {
		return len(s)
	}
	return len(s) - len(gfx.AdvanceChar(s[pos:], e.gfxEncoding()))
}

// CHECKSJIS1BYTE 对应上游宏：判断是否是 SJIS 双字节字符的首字节。
func CHECKSJIS1BYTE(b byte) bool {
	return b&0xe0 == 0x80 || b&0xe0 == 0xe0
}

// svarCopy 对应 svar_copy：按“字符”而不是字节复制。
func (e *Engine) svarCopy(dstno, dstpos, srcno, srcpos, length int) {
	if dstno < 0 || dstno >= len(e.StrVar) {
		core.Logf("xsystem35: string index out of range: %d", dstno)
		return
	}
	dst := e.StrVar[dstno]
	src := e.svarGet(srcno)
	// 先把字符数换算成字节偏移，再做字节级拼接（与上游完全一致）。
	dstByte := e.advanceN(dst, 0, dstpos)
	srcByte := e.advanceN(src, 0, srcpos)
	lengthByte := e.advanceN(src, srcByte, length)
	e.StrVar[dstno] = dst[:dstByte] + src[srcByte:lengthByte]
}

// advanceN 从 start 起前进 n 个字符，返回字节位置。
func (e *Engine) advanceN(s string, start, n int) int {
	pos := start
	for n > 0 && pos < len(s) {
		pos = e.advanceChar(s, pos)
		n--
	}
	return pos
}

// svarAppend 对应 svar_append。
func (e *Engine) svarAppend(no int, str string) {
	if no < 0 || no >= len(e.StrVar) {
		core.Logf("xsystem35: string index out of range: %d", no)
		return
	}
	e.StrVar[no] += str
}

// svarLength 对应 svar_length：字符数（不是字节数）。
func (e *Engine) svarLength(no int) int {
	s := e.svarGet(no)
	count := 0
	for pos := 0; pos < len(s); count++ {
		pos = e.advanceChar(s, pos)
	}
	return count
}

// svarWidth 对应 svar_width：上游直接返回字节长度（SJIS 下半角=1、全角=2）。
func (e *Engine) svarWidth(no int) int {
	return len(e.svarGet(no))
}

// svarFind 对应 svar_find：返回从 start 个字符起的匹配位置（字符数）。
func (e *Engine) svarFind(no, start int, str string) int {
	if no < 0 || no >= len(e.StrVar) {
		core.Logf("xsystem35: string index out of range: %d", no)
		return -1
	}
	if str == "" {
		return 0
	}
	src := e.StrVar[no]
	if src == "" {
		return -1
	}
	startByte := e.advanceN(src, 0, start)
	found := indexString(src[startByte:], str)
	if found < 0 {
		return -1
	}
	n := 0
	for pos := startByte; pos < startByte+found; n++ {
		pos = e.advanceChar(src, pos)
	}
	return n
}

// indexString 是字节级子串查找（保持 SJIS 原始字节语义）。
func indexString(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// svarFromVars 对应 svar_fromVars：把 16 位变量序列拼成字符串。
// 约定 0 结尾；小于 256 的值是一个字节，否则是 SJIS 双字节（低字节在前）。
func (e *Engine) svarFromVars(no int, vars []VMVar) {
	if no < 0 || no >= len(e.StrVar) {
		core.Logf("xsystem35: string index out of range: %d", no)
		return
	}
	buf := make([]byte, 0, len(vars))
	for _, v := range vars {
		if v == 0 {
			break
		}
		if v < 256 {
			buf = append(buf, byte(v))
		} else {
			buf = append(buf, byte(v), byte(v>>8))
		}
	}
	e.StrVar[no] = string(buf)
}

// svarToVars 对应 svar_toVars：把字符串拆成 16 位变量序列（0 结尾）。
func (e *Engine) svarToVars(no int, vars []VMVar) int {
	if no < 0 || no >= len(e.StrVar) {
		core.Logf("xsystem35: string index out of range: %d", no)
		return 0
	}
	s := e.StrVar[no]
	if s == "" {
		if len(vars) > 0 {
			vars[0] = 0
		}
		return 1
	}
	count := 0
	for p := 0; p < len(s) && count < len(vars); p, count = p+1, count+1 {
		vars[count] = VMVar(s[p])
		if p+1 < len(s) && ((e.Encoding == GBK && e.advanceChar(s, p) == p+2) ||
			(e.Encoding != GBK && CHECKSJIS1BYTE(s[p]))) {
			p++
			vars[count] |= VMVar(s[p]) << 8
		}
	}
	if count < len(vars) {
		vars[count] = 0
		count++
	}
	return count
}

// svarGetCharType 对应 svar_getCharType：返回 0（无字符）/1（半角）/2（全角）。
func (e *Engine) svarGetCharType(no, pos int) int {
	s := e.svarGet(no)
	p := e.advanceN(s, 0, pos)
	if p >= len(s) {
		return 0
	}
	if e.Encoding == GBK {
		return e.advanceChar(s, p) - p
	}
	if CHECKSJIS1BYTE(s[p]) {
		return 2
	}
	return 1
}

// svarReplaceAll 对应 svar_replaceAll：把所有匹配替换成另一个字符串变量的内容。
func (e *Engine) svarReplaceAll(no, pattern, replacement int) {
	pat := e.svarGet(pattern)
	if pat == "" {
		return
	}
	repl := e.svarGet(replacement)
	if no < 0 || no >= len(e.StrVar) {
		core.Logf("xsystem35: string index out of range: %d", no)
		return
	}
	src := e.StrVar[no]
	if src == "" {
		return
	}
	var out []string
	start := 0
	for {
		found := indexString(src[start:], pat)
		if found < 0 {
			out = append(out, src[start:])
			break
		}
		out = append(out, src[start:start+found], repl)
		start += found + len(pat)
	}
	result := ""
	for _, part := range out {
		result += part
	}
	e.StrVar[no] = result
}
