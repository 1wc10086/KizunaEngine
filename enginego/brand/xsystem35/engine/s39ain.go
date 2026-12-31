// System39.ain 解析：s39ain.c 的移植。
//
// .ain 是资源清单：DLL（模块）名与函数签名、FUNC 表（剧本地址）、VARI 变量名、
// MSGI 消息名。文件头 4 字节是 "AIN\0"，之后整段做“每字节循环右移 6 位”的
// 简单编码，再按 HEL0/FUNC/VARI/MSGI 顺序读。
package engine

import (
	"os"
	"strings"
)

// DLLFunc 对应上游 S39AIN_DLLFN。
type DLLFunc struct {
	Name string
	Argc int
	Argv []int
	// Entry 是解析到的 Go 实现；nil 表示该函数没被任何模块实现。
	Entry func(*Engine)
}

// DLLInfo 对应上游 S39AIN_DLLINF。
type DLLInfo struct {
	Name      string
	Functions []DLLFunc
	Reset     func(*Engine)
}

// FuncName 对应上游 S39AIN_FUNCNAME。
type FuncName struct {
	Name string
	Page int
	// Index 是剧本页内地址。
	Index int
}

// AIN 对应上游 S39AIN。
type AIN struct {
	DllNum int
	FncNum int
	VarNum int
	MsgNum int

	DLLs []DLLInfo
	Fncs []FuncName
	Vars []string
	Msgs []string
}

// s39ainInit 对应 s39ain_init。path 必须是真实文件路径（AIN 不在 ALD 里）。
func (e *Engine) s39ainInit(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		e.logWarning("fail to open %s", path)
		return false
	}
	buf := make([]byte, len(raw)+4) // +4：上游为 VARI/MSGI 越界读留的余量
	copy(buf, raw)
	if len(buf) < 4 || string(buf[:3]) != "AIN" {
		e.logWarning("%s is not ain file", path)
		return false
	}
	// 解码：对第 4 字节起的每个字节做 (b>>6)|(b<<2)。
	for i := 4; i < len(buf); i++ {
		b := buf[i] >> 6
		c := buf[i] << 2
		buf[i] = b | c
	}
	p := 8
	if p+4 > len(buf) || string(buf[p:p+4]) != "HEL0" {
		e.logWarning("%s is illigal ain file", path)
		return false
	}
	p += 8
	e.AIN = AIN{}
	e.AIN.DllNum = int(le32(buf, p))
	e.AIN.DLLs = make([]DLLInfo, e.AIN.DllNum)
	p += 4
	for i := 0; i < e.AIN.DllNum; i++ {
		dll := &e.AIN.DLLs[i]
		dll.Name = cString(buf, &p)
		fn := int(le32(buf, p))
		p += 4
		dll.Functions = make([]DLLFunc, fn)
		for j := 0; j < fn; j++ {
			f := &dll.Functions[j]
			f.Name = cString(buf, &p)
			argc := int(le32(buf, p))
			p += 4
			f.Argc = argc
			f.Argv = make([]int, argc)
			for k := 0; k < argc; k++ {
				f.Argv[k] = int(le32(buf, p))
				p += 4
			}
		}
	}
	if p+4 <= len(buf) && string(buf[p:p+4]) == "FUNC" {
		e.AIN.FncNum = int(le32(buf, p+8))
		e.AIN.Fncs = make([]FuncName, e.AIN.FncNum)
		p += 12
		for i := 0; i < e.AIN.FncNum; i++ {
			f := &e.AIN.Fncs[i]
			f.Name = cString(buf, &p)
			f.Page = int(le16(buf, p))
			f.Index = int(le32(buf, p+2))
			p += 6
		}
	}
	if p+4 <= len(buf) && string(buf[p:p+4]) == "VARI" {
		e.AIN.VarNum = int(le32(buf, p+8))
		e.AIN.Vars = make([]string, e.AIN.VarNum)
		p += 12
		for i := 0; i < e.AIN.VarNum; i++ {
			e.AIN.Vars[i] = cString(buf, &p)
		}
		e.VarNames = e.AIN.Vars
	}
	if p+4 <= len(buf) && string(buf[p:p+4]) == "MSGI" {
		e.AIN.MsgNum = int(le32(buf, p+8))
		e.AIN.Msgs = make([]string, e.AIN.MsgNum)
		p += 12
		for i := 0; i < e.AIN.MsgNum; i++ {
			e.AIN.Msgs[i] = cString(buf, &p)
		}
	}
	for i := range e.AIN.DLLs {
		resolveModule(&e.AIN.DLLs[i])
	}
	return true
}

// s39ainReset 对应 s39ain_reset：调用各已解析模块的 reset。
func (e *Engine) s39ainReset() {
	for i := range e.AIN.DLLs {
		if fn := e.AIN.DLLs[i].Reset; fn != nil {
			fn(e)
		}
	}
}

// cString 读一个 NUL 结尾字符串并前进 p。上游直接返回缓冲内指针；
// Go 里复制成 string，调用方拿不到原始缓冲也无妨（.ain 很小）。
func cString(buf []byte, p *int) string {
	start := *p
	for *p < len(buf) && buf[*p] != 0 {
		*p++
	}
	s := string(buf[start:*p])
	if *p < len(buf) {
		*p++
	}
	return s
}

// trimAINName 用于日志里压缩 .ain 名字。
func trimAINName(s string) string { return strings.TrimSpace(s) }
