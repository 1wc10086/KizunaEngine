// ShString 模块：modules/ShString/ShString.c 的忠实移植。
//
// 对应上游文件：modules/ShString/ShString.c（字符串操作 DLL，用于
// 《かえるにょ国にょアリス》《大悪司》等）。
//
// 字符串存储全部走 Engine 的 svar* API（与上游 variable.c 的字符串变量表
// 一一对应）；本文件只负责读参数、组织循环和保持上游的参数顺序。
//
// 宿主差异：上游 SetWindowTitle 调用 ags_setWindowTitle 设置 SDL 窗口标题。
// Android+Flutter 宿主没有可设置的窗口标题，这里转成 UTF-8 后记一条信息日志，
// 与 cmd_m.go 对 MT 的处理一致。
//
// 上游 SetNum16String、SetNum16HalfString、SetNum32String、SetNum32HalfString、
// GetArrayString、SetStringNum32 是 TRACE_UNIMPLEMENTED：这里按原顺序消费
// 完全相同的参数（包括 SetStringNum32 的变量参数），保证剧本游标不错位，
// 不臆造未定义的运算。
package engine

import "strconv"

// shStringExchangeString 对应 ExchangeString：
// 把 target 字符串里的 pat 全部替换成 patr。
func (e *Engine) shStringExchangeString() {
	target := e.getCaliValue()
	pat := e.getCaliValue()
	patr := e.getCaliValue()

	e.svarReplaceAll(target, pat, patr)
}

// shStringSetNum16String 对应 SetNum16String：上游未实现，只消费 2 个参数。
func (e *Engine) shStringSetNum16String() {
	e.getCaliValue()
	e.getCaliValue()
}

// shStringSetNum16HalfString 对应 SetNum16HalfString：上游未实现，只消费 2 个参数。
func (e *Engine) shStringSetNum16HalfString() {
	e.getCaliValue()
	e.getCaliValue()
}

// shStringSetNum32String 对应 SetNum32String：上游未实现，只消费 2 个参数。
func (e *Engine) shStringSetNum32String() {
	e.getCaliValue()
	e.getCaliValue()
}

// shStringSetNum32HalfString 对应 SetNum32HalfString：上游未实现，只消费 2 个参数。
func (e *Engine) shStringSetNum32HalfString() {
	e.getCaliValue()
	e.getCaliValue()
}

// shStringGetArrayString 对应 GetArrayString：上游未实现，只消费 3 个参数。
func (e *Engine) shStringGetArrayString() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shStringSetWindowTitle 对应 SetWindowTitle：
// 第 1 个参数是字符串变量号，第 2 个参数上游注释为 ISys3xSystem（未使用）。
func (e *Engine) shStringSetWindowTitle() {
	strno := e.getCaliValue()
	e.getCaliValue() // ISys3xSystem：上游读了但未使用

	title := e.toUTF8(e.svarGet(strno))
	// 宿主没有窗口标题可设，只记录标题供诊断。
	e.logInfo("window title: %s", title)
}

// shStringFillString 对应 FillString：
// 从字符串 src 复制到 st 开始的 cnt 个槽位，跳过 st+i == src 的自赋值。
func (e *Engine) shStringFillString() {
	st := e.getCaliValue()
	cnt := e.getCaliValue()
	src := e.getCaliValue()
	e.getCaliValue() // ISys3xStringTable：上游读了但未使用

	for i := 0; i < cnt; i++ {
		if st+i != src {
			e.svarSet(st+i, e.svarGet(src))
		}
	}
}

// shStringSetStringNum16 对应 SetStringNum16：把字符串里的十进制数字
// 转成数值写进变量。
//
// 上游只接受 ASCII 数字和 SJIS 全角数字（前导字节 0x82 + ASCII 数字），
// 遇到其它字节立即写 0 返回。_dst[100] 在 C 里没有边界检查，这里最多收集
// 99 个数字但继续扫描，保持“非法字符仍然归零”的判定顺序。
// atoi 的溢出在 C 里是未定义行为；Go 的 Atoi 溢出时返回饱和值，
// 最后统一截断成 uint16，与常见 libc 的结果一致。
func (e *Engine) shStringSetStringNum16() {
	st := e.getCaliValue()
	v := e.getCaliVariable()
	str := e.svarGet(st)

	buf := make([]byte, 0, 16)
	for i := 0; i < len(str) && str[i] != 0; {
		c := str[i]
		if c >= '0' && c <= '9' {
			if len(buf) < 99 {
				buf = append(buf, c)
			}
			i++
		} else if c == 0x82 {
			// SJIS 全角数字：0x82 后面跟一个 ASCII 数字。
			i++
			if i < len(str) && str[i] >= '0' && str[i] <= '9' {
				if len(buf) < 99 {
					buf = append(buf, str[i])
				}
				i++
			} else {
				if v != nil {
					*v = 0
				}
				return
			}
		} else {
			if v != nil {
				*v = 0
			}
			return
		}
	}
	n, _ := strconv.Atoi(string(buf))
	if v != nil {
		*v = VMVar(n)
	}
}

// shStringSetStringNum32 对应 SetStringNum32：上游未实现。
// 第 1 个参数是值，第 2 个是变量引用，必须按 getCaliVariable 消费。
func (e *Engine) shStringSetStringNum32() {
	e.getCaliValue()
	e.getCaliVariable()
}

func init() {
	registerModule(Module{
		Name: "ShString",
		Funcs: []ModuleFunc{
			{Name: "ExchangeString", Entry: (*Engine).shStringExchangeString},
			{Name: "FillString", Entry: (*Engine).shStringFillString},
			{Name: "GetArrayString", Entry: (*Engine).shStringGetArrayString},
			{Name: "SetNum16HalfString", Entry: (*Engine).shStringSetNum16HalfString},
			{Name: "SetNum16String", Entry: (*Engine).shStringSetNum16String},
			{Name: "SetNum32HalfString", Entry: (*Engine).shStringSetNum32HalfString},
			{Name: "SetNum32String", Entry: (*Engine).shStringSetNum32String},
			{Name: "SetStringNum16", Entry: (*Engine).shStringSetStringNum16},
			{Name: "SetStringNum32", Entry: (*Engine).shStringSetStringNum32},
			{Name: "SetWindowTitle", Entry: (*Engine).shStringSetWindowTitle},
		},
	})
}
