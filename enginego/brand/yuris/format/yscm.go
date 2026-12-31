package format

import (
	"kizuna/enginego/brand/yuris/diag"
)

// ysc.ybn（魔数 YSCM）命令定义表 —— 运行核"按名分派、零硬编码"的数据源。
//
// 布局（ERIS 语料实测 + 引擎装载器 FUN_0045cf90）：
//
//	+0x00 char[4] "YSCM"
//	+0x04 u32     版本
//	+0x08 u32     命令条数（0.495 语料 = 119）
//	+0x0C u32     观测为 0
//	+0x10 记录[条数]（顺序 = opcode）:
//	        char[]  命令名（NUL 结尾，ASCII）
//	        u8      参数个数 n
//	        n × { char[] 参数名（NUL 结尾）, u8 flag, u8 kind }
//	之后  37 条 NUL 结尾消息（引擎常量）
//	之后  256 字节表（键位→VK 码映射，与 opcode 无关）
//
// YSTB 指令序号 = 本表记录下标。注意命令只在源码写出参数时才发射参数记录，
// 因此"指令参数个数"不必然等于表中 argc（控制流命令在表中 argc=0 是占位）。

const (
	// MessageCount 是引擎硬编码的消息条数。
	MessageCount = 37
	// KeyTableBytes 是尾部附表的字节数。
	KeyTableBytes = 0x100
)

// Arg 是一条命令参数（参数名 + 两个元数据字节）。
type Arg struct {
	Name string
	// Flag 是元数据字节 1（ycd 全宽形态的高半部分；语义归运行核/手册）。
	Flag byte
	// Kind 是元数据字节 2（如 SX=0x14、Z=2；语义归运行核/手册）。
	Kind byte
}

// Command 是一条命令定义。
type Command struct {
	Name string
	// Argc 是表内登记的参数个数（控制流命令多为 0，见模块文档）。
	Argc byte
	Args []Arg
}

// CommandTable 是已解码的命令表。**下标即 opcode**。
type CommandTable struct {
	Version  uint32
	Commands []Command
	// Messages 是表尾 37 条消息（原始字节，编码按运行配置解码）。
	Messages [][]byte
	// KeyTable 是尾部 256 字节附表（键位映射；原样保留）。
	KeyTable [KeyTableBytes]byte
}

// ParseCommandTable 解码 ysc.ybn 字节。origin 用于诊断定位。
func ParseCommandTable(buf []byte, origin string) (CommandTable, diag.Diag) {
	var out CommandTable
	header, d := ReadHeader(buf, origin, [4]byte{'Y', 'S', 'C', 'M'})
	if d.Code != "" {
		return out, d
	}
	out.Version = header.Version
	// 条数先按 u32 判上界再转 int：0xFFFF_FFFF 在 32 位目标上转成 -1，
	// `count > 1<<20` 会恒假，随后 make([]Command, 0, min(-1,4096)) 直接 panic。
	// 参考实现的循环上界是 `word08 as usize`，这个上界就是同一道闸。
	countRaw := header.Word08
	if countRaw > 1<<20 {
		return out, Limit(origin, 8, "YSCM 命令条数")
	}
	count := int(countRaw)
	at := 0x10
	out.Commands = make([]Command, 0, min(count, 4096))
	for index := 0; index < count; index++ {
		nameEnd, d := FindNul(buf, at, origin, "YSCM 命令名")
		if d.Code != "" {
			return out, d
		}
		if nameEnd+2 > len(buf) {
			return out, Truncated(origin, nameEnd+2, len(buf), "YSCM 命令参数个数")
		}
		name := string(buf[at:nameEnd])
		argc := buf[nameEnd+1]
		atArg := nameEnd + 2
		args := make([]Arg, 0, argc)
		for i := 0; i < int(argc); i++ {
			end, d := FindNul(buf, atArg, origin, "YSCM 参数名")
			if d.Code != "" {
				return out, d
			}
			if end+3 > len(buf) {
				return out, Truncated(origin, end+3, len(buf), "YSCM 参数元数据")
			}
			args = append(args, Arg{Name: string(buf[atArg:end]), Flag: buf[end+1], Kind: buf[end+2]})
			atArg = end + 3
		}
		out.Commands = append(out.Commands, Command{Name: name, Argc: argc, Args: args})
		at = atArg
	}
	out.Messages = make([][]byte, 0, MessageCount)
	for i := 0; i < MessageCount; i++ {
		end, d := FindNul(buf, at, origin, "YSCM 消息")
		if d.Code != "" {
			return out, d
		}
		out.Messages = append(out.Messages, append([]byte(nil), buf[at:end]...))
		at = end + 1
	}
	if at+KeyTableBytes > len(buf) {
		return out, Truncated(origin, at+KeyTableBytes, len(buf), "YSCM 尾部附表")
	}
	copy(out.KeyTable[:], buf[at:at+KeyTableBytes])
	return out, diag.Diag{}
}

// NameOf 按序号取命令名；越界返回空串（调用方负责上报 fmt.ybn.opcode）。
func (t *CommandTable) NameOf(index int) string {
	if index < 0 || index >= len(t.Commands) {
		return ""
	}
	return t.Commands[index].Name
}

// IndexOf 按命令名取序号；未知返回 -1。
func (t *CommandTable) IndexOf(name string) int {
	for i := range t.Commands {
		if t.Commands[i].Name == name {
			return i
		}
	}
	return -1
}

// Len 是命令条数（对应 Rust `CommandTable::len`）。
//
// 返回 int 而不是 uint16：Go 侧没有 Rust 那种"表由 u16 派发表约束"的隐含
// 上限，硬截成 u16::MAX 反而会让越界检查算错。需要 u16 口径的调用点自己
// 显式转换并做上界判断（Rust 那里也是 `try_from(...).unwrap_or(u16::MAX)`）。
func (t *CommandTable) Len() int { return len(t.Commands) }

// IsEmpty 报告命令表是否为空。
func (t *CommandTable) IsEmpty() bool { return len(t.Commands) == 0 }

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
