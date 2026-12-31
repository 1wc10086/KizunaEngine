package rt

import (
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/yuris/diag"
)

// YSCom.ycd（魔数 `YSCD`）解析：官方编译器语言定义表。
//
// # 为什么运行核要读编译器表
//
// 用户决定（2026-10-19）：每个工程的命令/变量定义都可能不同，必须动态读取，
// 不能硬编码。`YSCom.ycd` 是工程自带的编译器语言定义，里面有：
//
//  1. 命令段：命令名 + 每个参数的 `(类型/种类, ...)` 四字节属性；
//  2. 系统变量段：548 条（名 + 值类型 + 维数 + 各维长度）；
//  3. 编译设置项段（`SYSTEMMODE[...]` 的关键字）；
//  4. 参数关键字段（`GOSUB` 的 `PINT`..`PSTR16`、`CG` 的 `FX/FY/...`）。
//
// 本文件是参考实现 `crates/yu-rt/src/ycd.rs` 的逐字移植；行号对照见各函数
// 注释。**精度唯一来源是该参考文件**，不要凭印象改语义。
//
// # 实测布局（官方 0.495 `YSCom.ycd`，29,340 字节）
//
//	+0x00  "YSCD"
//	+0x04  u32 version = 495
//	+0x08  u32 header_count = 119      ← 命令段条数（与 ysc.ybn 的 119 条一致）
//	+0x0C  u32 0                        ← 参考不读；本实现保留原值（HeaderWord0C）
//	+0x10  命令段: header_count 条 {
//	          name\0
//	          u8 参数数 n
//	          n × { pname\0  u8 kind  u8 b1  u8 b2  u8 checker }
//	      }
//	      随后是一批 `");"` 占位串（编译器内部符号，不是命令）
//	      + 编译设置项段（以 SYSTEMMODE 起）
//	+0x??  系统变量段: u32 count(=548) + u32 0，然后 count 条 {
//	          name\0  u8 value_type  u8 dims  u32[dims] 各维长度
//	      }
//	      实测走完 548 条后是**编译器消息表**段（121 条 SJIS 文案），
//	      再往后是 3374 字节恒定尾部区（四版同长）。
//
// # 官方地址（本模块未取证，仅存档）
//
// 参考 ycd.rs 全文**没有**引用任何 FUN_xxx 地址——ycd 的布局完全来自一手二进制
// 实测（见参考仓库 `docs/sdk-eris-analysis.md:67`、`PROGRESS.md` E3 多版本对照）。
// 与相邻表有旁线装载器地址可引（ysc.ybn = FUN_0045cf90、ysl.ybn = FUN_0045e0d0、
// yscfg = FUN_0045dbb0）不同，ycd 连引擎侧读它的函数都未定位（编译器 YSCom.exe
// 读它，但 exe 内没有 `_UPPER` 名字串，见 PROGRESS.md E3 附）。所以此处不写
// 未经取证的地址；诊断码用 table.* 而非 fmt.*，与参考一致。
//
// 注意：`header_count` 是 119，而命令段实际只解析出 114 条（CDDA.. _IFEND）；
// 差出的 5 条是 `");"` 占位符族（见 CommandSectionEnd / PlaceholderCommands），
// 它们不是脚本可见命令。`ysc.ybn` 的 119 条里也含 5 个 `);` 槽位——两表条数
// 一致，但运行核按名字分派，不按位置。
//
// # 系统变量 id
//
// 系统变量段的**顺序即 id**（0-based）。实测与语料使用完全一致：
// `_TIME`=0、`_PAI`=10、`_LC`=48、`_PINT`=53、`_PFLT`=54、`_PSTR`=55、
// `_PFLG`=56、`_RINT`=60、`_RINTFLG`=64、`_TINT`=67、`_TSTR`=69、
// `_SCREEN_COLOR`=114、`_SCREEN_SIZE_X`=115、`_KEY_A`=167、`_KEY_ANY`=275。
//
// # 与 Go 侧既有 SysVarTable 的关系
//
// `sysvar_abi.go` 的 `LoadSysVarABI` 目前只读内嵌 TSV，从不解析 ycd（事实性
// 缺口）。本模块补齐「工程自带 ycd」这条来源：`ParseYcd` 得到的 `SysVars`
// 可直接投影成 `SysVarTable`（字段一一对应），再由主代理接线。
// 参考的投影见 `crates/yu-rt/src/sysvar_abi.rs:115`（`SysVarTable::from_ycd`）。

// 布局常量。全部来自参考实现，不是本模块的发明：
//
//	ycdHeaderSize   = 0x10  参考 ycd.rs:105/126（头长，命令段起点）
//	ycdMaxNameLen   = 512   参考 ycd.rs:378（cstr 拒绝更长的串）
//	ycdMaxIdentLen  = 64    参考 ycd.rs:360（is_ident）
//	ycdMaxSysCount  = 4096  参考 ycd.rs:284（系统变量段条数上界）
//	ycdMaxSectCount = 1e6   参考 ycd.rs:293（段尾后继段头的条数上界）
const (
	ycdHeaderSize   = 0x10
	ycdMaxNameLen   = 512
	ycdMaxIdentLen  = 64
	ycdMaxSysCount  = 4096
	ycdMaxSectCount = 1_000_000
)

// YcdSysVarDecl 是系统变量的一条声明（参考 ycd.rs:54 `SysVarDecl`）。
type YcdSysVarDecl struct {
	Name string
	// ValueType 值类型：1=INT / 2=FLT / 3=STR。
	// 参考只做透传（ycd.rs:203），不做白名单校验；未知值原样保留，
	// 由调用方（ysv 指纹校验）裁决，避免把新版本的合法类型误判为损坏。
	ValueType byte
	// Dims 各维长度（空 = 标量）。
	Dims []uint32
}

// YcdParam 是命令参数属性（四字节，参考 ycd.rs:64 `YcdParam`）。
//
// 四个字节在参考里全部是**未取证的原始值**：只有 kind 的 0/1/2 与 4/5/6/8
// 有手册旁证（ycd.rs:66），b1/b2 完全无语义说明。因此这里一个都不解释、
// 一个都不丢弃，原样带出给下游（参数 checker/kind 属性表是本次接线的目的）。
type YcdParam struct {
	Name string
	// Kind 种类（旁线 §3.17：0=数字 1=字符串 2=数字+脚本内偏移
	// 4/5/6/8=变量引用）。
	Kind byte
	B1   byte
	B2   byte
	// Checker 范围检查器编号（0 = 无）。
	Checker byte
}

// YcdCommand 是命令声明（参考 ycd.rs:76 `YcdCommand`）。
type YcdCommand struct {
	Name   string
	Params []YcdParam
}

// YcdTable 是已解析的 `YSCom.ycd`（参考 ycd.rs:83 `YcdTable`）。
//
// 命名差异：参考用 `system_variables`，Go 侧既有 `SysVarTable.Decls`，
// 这里叫 `SysVars` 以避免与 `sysvar_abi.go` 的类型混淆。
type YcdTable struct {
	Version uint32
	// HeaderCount 是头部的命令段声明条数（参考 ycd.rs:124 的 header_count）。
	// 它**不等于** len(Commands)：占位符族与截断都会造成差值。
	HeaderCount uint32
	// HeaderWord0C 是头部 +0x0C 的字。参考完全不读它（ycd.rs:122-124 只取
	// version/header_count），语义未取证；保留原值，不静默丢弃。
	HeaderWord0C uint32

	Commands []YcdCommand
	// SysVars 系统变量段（顺序即 id，参考 ycd.rs:88）。
	SysVars []YcdSysVarDecl

	// Params 是全部命令参数的**扁平投影**（按命令顺序、参数顺序）。
	// 参考没有这个字段（参数只挂在 commands[i].params），加它是为了下游能
	// 一次性遍历属性表；参数归属以 Commands 为准，扁平表由 parse 保证一致。
	Params []YcdParam
	// ParamOwner 与 Params 一一对应，给出该参数所属的命令名。
	// 存在它的理由：参数名在不同命令间会重名，只有命令名+参数名才能唯一定位。
	ParamOwner []string

	// Settings 编译设置项（顺序保留，参考 ycd.rs:90 / 327）。
	Settings []string
	// Keywords 参数关键字（顺序保留、去重，参考 ycd.rs:92 / 343）。
	// 注意：设置项本身也是标识符，所以 Settings ⊆ Keywords。
	Keywords []string

	// CommandSectionEnd 命令段结束偏移（诊断用，参考 ycd.rs:94）。
	CommandSectionEnd int
	// PlaceholderCommands `");"` 占位命令条数（编译器内部符号，参考 ycd.rs:96）。
	PlaceholderCommands int

	// Middle 是「命令段结束 → 系统变量段头」之间的原始字节。
	// 参考只从中扫出 Settings/Keywords（ycd.rs:243-244），其余串（非标识符、
	// 超长的）被跳过；这里保留原值，便于后续取证，不让扫描器的过滤静默丢数据。
	Middle []byte
	// Trailer 是系统变量段尾之后的原始字节（0.495 实测是编译器消息表）。
	// 参考显式忽略（ycd.rs:226-240 只校验它在段边界），这里原样保留。
	Trailer []byte

	// CommandTruncAt / CommandErr 记录命令段的**容错截断点**。
	// 参考对命令段截断是「break 后继续」（ycd.rs:131-163），不报错；
	// 但静默截断会丢命令，所以这里把断点与原因显式记下来给调用方审计。
	// 零值（CommandTruncAt<0）表示命令段完整走完。
	CommandTruncAt int
	CommandErr     string

	// 索引由 parse 填充（参考 ycd.rs:98-100 的私有 BTreeMap）。
	sysVarByName map[string]uint16
	cmdIndex     map[string]int
}

// ParseYcd 解析 ycd 字节。origin 用于诊断定位（如 "system/YSCom/YSCom.ycd"）。
//
// 与参考 `YcdTable::parse`（ycd.rs:104）逐字同语义；差异只在诊断：参考用
// `at_table("YSCom.ycd")` 不带偏移，这里一律 `diag.AtData` 带**字节偏移**
// （任务要求 2），稳定码不变（table.incomplete / table.bad_magic）。
func ParseYcd(data []byte, origin string) (*YcdTable, diag.Diag) {
	if origin == "" {
		origin = "YSCom.ycd"
	}
	// 参考 ycd.rs:105-110：不足一个头就是 INCOMPLETE（Fatal）。
	if len(data) < ycdHeaderSize {
		return nil, ycdFatal(diag.CodeTableIncomplete, origin, len(data),
			"YSCom.ycd 过短: %d 字节 < %d", len(data), ycdHeaderSize)
	}
	// 参考 ycd.rs:111-121：魔数不符 → BAD_MAGIC。偏移报 0（魔数就在头 4 字节）。
	if string(data[0:4]) != "YSCD" {
		return nil, ycdFatal(diag.CodeTableBadMagic, origin, 0,
			"YSCom.ycd 魔数 %q != YSCD", string(data[0:4]))
	}

	t := &YcdTable{
		// 参考 ycd.rs:122-124 只读 version/header_count；+0x0C 一字未取，
		// 这里补上原值（见 HeaderWord0C 注释）。
		Version:        ycdLE32(data, 4),
		HeaderCount:    ycdLE32(data, 8),
		HeaderWord0C:   ycdLE32(data, 12),
		CommandTruncAt: -1,
		sysVarByName:   make(map[string]uint16),
		cmdIndex:       make(map[string]int),
	}

	// ---- 命令段（参考 ycd.rs:126-172）----
	// 容量先钳到 4096：header_count 是外部 u32，直接 make 会按攻击者给的
	// 数值分配（4e9 量级直接 OOM）。钳到 ycdMaxSysCount 而不是 ycdMaxSectCount：
	// 前者是**系统变量**条数上界（参考 ycd.rs:284），命令段借用同一道闸只为
	// 防 OOM，真实命令段只有 ~100 条。参考的 Vec::with_capacity(n) 没这道闸，
	// 是因为 Rust 分配失败即 abort，等价于「不静默截断计数」。
	capHint := int(t.HeaderCount)
	if capHint < 0 || capHint > ycdMaxSysCount {
		capHint = ycdMaxSysCount
	}
	t.Commands = make([]YcdCommand, 0, capHint)

	off := ycdHeaderSize
	for i := 0; i < int(t.HeaderCount); i++ {
		name, next, ok := ycdCStr(data, off)
		if !ok {
			// 参考 ycd.rs:131-133 直接 break（容错），这里额外记账。
			t.CommandTruncAt, t.CommandErr = off, "命令名截断/非 UTF-8/超 512 字节"
			break
		}
		off = next
		if off >= len(data) {
			t.CommandTruncAt, t.CommandErr = off, "命令参数个数(n)字节缺失"
			break
		}
		n := int(data[off])
		off++
		params := make([]YcdParam, 0, n)
		trunc := ""
		truncAt := off
		for j := 0; j < n; j++ {
			pname, pnext, ok := ycdCStr(data, off)
			if !ok {
				trunc, truncAt = "参数名截断/非 UTF-8/超 512 字节", off
				break
			}
			off = pnext
			// 参考此处只看剩余长度（ycd.rs:148-150），不做任何结构校验：
			// 参数属性与后续字节之间没有分隔符，属性四字节可以直接落在下一
			// 个命令名的 ASCII 上。这是 NUL 分节格式的固有性质，真实文件不
			// 会踩到（编译器按固定宽度写），截断/损坏文件才会——见测试
			// TestParseYcdCommandTruncated。
			if off+4 > len(data) {
				trunc, truncAt = "参数属性四字节(kind/b1/b2/checker)缺失", off
				break
			}
			params = append(params, YcdParam{
				Name:    pname,
				Kind:    data[off],
				B1:      data[off+1],
				B2:      data[off+2],
				Checker: data[off+3],
			})
			off += 4
		}
		if trunc != "" {
			// 参考 ycd.rs:161-163：参数没走完就整条命令丢弃（不 push）。
			t.CommandTruncAt, t.CommandErr = truncAt, trunc
			break
		}
		// 参考 ycd.rs:164-169：`");"` 与空名是占位符，仍留在 commands 里
		// （保持与 header_count/ysc.ybn 的条数对齐），但不进名字索引。
		if name == ");" || name == "" {
			t.PlaceholderCommands++
		} else {
			// BTreeMap::insert 语义 = 同名后者覆盖前者（最后一个胜出）。
			t.cmdIndex[name] = len(t.Commands)
		}
		t.Commands = append(t.Commands, YcdCommand{Name: name, Params: params})
	}
	t.CommandSectionEnd = off

	// ---- 系统变量段定位（参考 ycd.rs:181 / 280-307）----
	sysOff, count, ok := ycdLocateSystemSection(data, t.CommandSectionEnd)
	if !ok {
		// 参考 ycd.rs:301-306。搜索区间是 [CommandSectionEnd, len)，
		// 失败时能给出的最有用偏移就是扫描终点（文件尾）。
		return nil, ycdFatal(diag.CodeTableIncomplete, origin, len(data),
			"YSCom.ycd 找不到系统变量段(布局变体? 从 %#x 扫到文件尾)", t.CommandSectionEnd)
	}

	off = sysOff + 8 // 跳过 `u32 count + u32 0` 段头（参考 ycd.rs:182）
	t.SysVars = make([]YcdSysVarDecl, 0, count)
	for i := 0; i < count; i++ {
		// 参考 ycd.rs:185-225。这三处 INCOMPLETE 在「locate 已成功」的前提下
		// 实际不可达（locate 的 walk 用的是同一套走法），属于防御性深检；
		// 保留是为了与参考逐字对齐，且将来 locate 判据放宽时兜底。
		name, next, ok := ycdCStr(data, off)
		if !ok {
			return nil, ycdFatal(diag.CodeTableIncomplete, origin, off,
				"YSCom.ycd 系统变量第 %d 条名字截断", i)
		}
		off = next
		if off+2 > len(data) {
			return nil, ycdFatal(diag.CodeTableIncomplete, origin, off,
				"YSCom.ycd 系统变量第 %d 条类型截断", i)
		}
		valueType := data[off]
		dimsN := int(data[off+1])
		off += 2
		dims := make([]uint32, 0, dimsN)
		for j := 0; j < dimsN; j++ {
			if off+4 > len(data) {
				return nil, ycdFatal(diag.CodeTableIncomplete, origin, off,
					"YSCom.ycd 系统变量第 %d 条维长截断", i)
			}
			dims = append(dims, ycdLE32(data, off))
			off += 4
		}
		// 参考 ycd.rs:219：by_name 是 BTreeMap::insert，重名时**后者覆盖**
		// 前者（最后一个胜出），不是报错。id 语义只看下标，所以重名只影响
		// 名字反查。
		t.sysVarByName[name] = uint16(i)
		t.SysVars = append(t.SysVars, YcdSysVarDecl{Name: name, ValueType: valueType, Dims: dims})
	}

	// 段尾闭合校验（参考 ycd.rs:226-240）。
	//
	// 段尾恰好是文件尾时参考直接跳过校验（一个字节都不读），所以 Trailer
	// 只在真存在后继段时才被赋值——保持「无尾部 = nil」这一可区分状态。
	if off != len(data) {
		// 段尾之后是编译器消息表；参考只要求「段尾落在下一个段头」，
		// 否则视为布局异常。
		if !(off+8 <= len(data) && ycdLE32(data, off+4) == 0) {
			return nil, ycdFatal(diag.CodeTableIncomplete, origin, off,
				"YSCom.ycd 系统变量段尾不在段边界: 走到 %d, 文件 %d 字节", off, len(data))
		}
	}
	// 原样保留两个区间的字节（参考忽略，见 Middle/Trailer 注释）。
	// Trailer = 系统变量段尾之后的全部内容：0.495 实测是「消息表 + 3374 字节
	// 恒定尾部区」。参考只校验它落在段头、从不解析（ycd.rs:226-240），
	// 这里整块带出，留给后续取证（多版本对照见 PROGRESS.md E3 附的表）。
	t.Trailer = append([]byte(nil), data[off:]...)
	t.Middle = append([]byte(nil), data[t.CommandSectionEnd:sysOff]...)

	// ---- 设置项 / 参数关键字（参考 ycd.rs:242-244）----
	t.Settings = ycdScanSettings(data, t.CommandSectionEnd, sysOff)
	t.Keywords = ycdScanKeywords(data, t.CommandSectionEnd, sysOff)

	// 扁平参数投影（Go 侧便利字段，参考无）。
	for ci := range t.Commands {
		c := &t.Commands[ci]
		for pi := range c.Params {
			t.Params = append(t.Params, c.Params[pi])
			t.ParamOwner = append(t.ParamOwner, c.Name)
		}
	}
	return t, diag.Diag{}
}

// ToSysVarTable 把 ycd 的系统变量段投影成运行核的 `SysVarTable`。
//
// 参考 `crates/yu-rt/src/sysvar_abi.rs:115` 的 `SysVarTable::from_ycd`：
// 字段一一对应（名字/值类型/维数），来源标 `ycd` 并带工程路径与 sha256。
// 顺序即 id，因此投影是保序的；下游 `NameOf/DeclOf/IndexOf` 直接可用。
//
// sha256 由调用方给（ycd 字节可能已释放；参考也是装载期算好再传）。空串
// 表示未计算（诊断/测试路径），不影响语义，只影响来源描述。
func (t *YcdTable) ToSysVarTable(path, sha256 string) SysVarTable {
	if t == nil {
		return SysVarTable{Source: SysVarSource{Kind: "ycd", Name: path, SHA: sha256}}
	}
	decls := make([]SysVarDecl, 0, len(t.SysVars))
	for i := range t.SysVars {
		d := &t.SysVars[i]
		dims := append([]uint32(nil), d.Dims...)
		decls = append(decls, SysVarDecl{Name: d.Name, ValueType: d.ValueType, Dims: dims})
	}
	return SysVarTable{
		Decls:  decls,
		Source: SysVarSource{Kind: "ycd", Name: path, SHA: sha256},
	}
}

// SysVarByID 按 id（= 段内下标）取声明；越界返回 false。
// 对应参考 ycd.rs:264 `sys_var(id)`（那里越界返回 None）。
func (t *YcdTable) SysVarByID(id uint16) (*YcdSysVarDecl, bool) {
	if t == nil || int(id) >= len(t.SysVars) {
		return nil, false
	}
	return &t.SysVars[id], true
}

// SysVarID 按名字反查 id；未知名返回 false。
// 对应参考 ycd.rs:260 `sys_var_id(name)`（BTreeMap 查找）。
func (t *YcdTable) SysVarID(name string) (uint16, bool) {
	if t == nil {
		return 0, false
	}
	id, ok := t.sysVarByName[name]
	return id, ok
}

// CommandByName 按命令名取声明；未知名返回 false。
// 对应参考 ycd.rs:268 `command(name)`（按名字分派，不按位置）。
func (t *YcdTable) CommandByName(name string) (*YcdCommand, bool) {
	if t == nil {
		return nil, false
	}
	i, ok := t.cmdIndex[name]
	if !ok || i < 0 || i >= len(t.Commands) {
		return nil, false
	}
	return &t.Commands[i], true
}

// ParamAt 取某命令第 slot 个参数（序号从 0 起）。
// 对应参考 ycd.rs:273 `param(command, slot)`。slot 越界返回 false。
func (t *YcdTable) ParamAt(command string, slot int) (*YcdParam, bool) {
	c, ok := t.CommandByName(command)
	if !ok || slot < 0 || slot >= len(c.Params) {
		return nil, false
	}
	return &c.Params[slot], true
}

// ParamByName 按「命令名 + 参数名」取参数声明。
//
// 参考没有按参数名查的访问器（只有按序号的 `param`），但任务要求此入口，
// 且它正是「参数 checker/kind 属性表」的下游用法。语义：先按命令名定位
// （与参考一致，重名命令取最后一条），再在该命令的 params 内**按名字顺序
// 匹配**，取第一个同名参数。找不到返回 false。
func (t *YcdTable) ParamByName(command, param string) (*YcdParam, bool) {
	c, ok := t.CommandByName(command)
	if !ok {
		return nil, false
	}
	for i := range c.Params {
		if c.Params[i].Name == param {
			return &c.Params[i], true
		}
	}
	return nil, false
}

// ycdLocateSystemSection 定位系统变量段（参考 ycd.rs:280-307）。
//
// 候选 = `u32 count + u32 0` 起点，三条判据全部来自一手事实（不含名字表）：
//  1. 走完 count 条记录不越界；
//  2. 首条名字以 `_` 开头（手册 basic/svariable.html：「最初の一文字が
//     「＿」アンダーバーから始まる変数がシステム変数」）；
//  3. 段尾紧跟另一个 `u32 count2 + u32 0` 段头（0.495 实测为编译器消息表
//     121 条），或段尾即文件尾（最小夹具）。
//
// 逐字节平移扫描（off += 1），对布局平移不敏感。
func ycdLocateSystemSection(data []byte, from int) (off0, count int, ok bool) {
	off := from
	for off+8 <= len(data) {
		n := int(ycdLE32(data, off))
		if n >= 1 && n <= ycdMaxSysCount && ycdLE32(data, off+4) == 0 {
			if end, walked := ycdWalkSysVars(data, off+8, n); walked {
				first, _, hasFirst := ycdCStr(data, off+8)
				firstIsSys := hasFirst && strings.HasPrefix(first, "_")
				// 段尾要么是文件尾，要么紧跟另一个段头。
				followed := end == len(data) ||
					(end+8 <= len(data) &&
						ycdLE32(data, end+4) == 0 &&
						ycdLE32(data, end) >= 1 && ycdLE32(data, end) <= ycdMaxSectCount)
				if firstIsSys && followed {
					return off, n, true
				}
			}
		}
		off++
	}
	return 0, 0, false
}

// ycdWalkSysVars 走完 count 条系统变量记录，返回段尾偏移。
// 对应参考 ycd.rs:310-324；越界返回 ok=false。
func ycdWalkSysVars(data []byte, off, count int) (int, bool) {
	for i := 0; i < count; i++ {
		_, next, ok := ycdCStr(data, off)
		if !ok {
			return 0, false
		}
		off = next
		if off+2 > len(data) {
			return 0, false
		}
		dims := int(data[off+1])
		off += 2 + dims*4
		if off > len(data) {
			return 0, false
		}
	}
	return off, true
}

// ycdScanSettings 设置项：命令段结束到系统变量段之间、形如 UPPER_IDENT 的串。
// 对应参考 ycd.rs:327-340。
func ycdScanSettings(data []byte, from, to int) []string {
	var out []string
	off := from
	for off < to {
		s, next, ok := ycdCStr(data, off)
		if !ok {
			break
		}
		off = next
		if ycdIsIdent(s) && ycdHasUpper(s) {
			out = append(out, s)
		}
	}
	return out
}

// ycdScanKeywords 参数关键字：同区间的非设置项标识符（全部保留，去重且顺序稳定）。
// 对应参考 ycd.rs:343-357（参考的 seen 是 BTreeSet，只影响去重不影响顺序）。
func ycdScanKeywords(data []byte, from, to int) []string {
	var out []string
	seen := make(map[string]bool)
	off := from
	for off < to {
		s, next, ok := ycdCStr(data, off)
		if !ok {
			break
		}
		off = next
		if ycdIsIdent(s) && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ycdIsIdent 对应参考 ycd.rs:359-364。
// 允许字符集含 `;`（不是笔误：编译器内部符号 `");"` 就靠它进入扫描）。
func ycdIsIdent(s string) bool {
	if s == "" || len(s) > ycdMaxIdentLen {
		return false
	}
	// 逐字节而非逐 rune：字符集是 ASCII 子集，且参考的 `s.chars().all(...)`
	// 对非 ASCII 一律判否。用 byte 遍历既等价又不会把多字节 rune 拆错。
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '_' || c == '$' || c == '#' || c == ';' {
			continue
		}
		return false
	}
	return true
}

func ycdHasUpper(s string) bool {
	for _, c := range s {
		if c >= 'A' && c <= 'Z' {
			return true
		}
	}
	return false
}

// ycdLE32 读小端 u32（调用方必须保证切片长度 ≥ 4，与参考 ycd.rs:366-368 同）。
func ycdLE32(data []byte, off int) uint32 {
	return binary.LittleEndian.Uint32(data[off : off+4])
}

// ycdCStr 读 NUL 结尾串（参考 ycd.rs:370-382）。
//
// 三条拒绝规则照抄：越界/无 NUL → 失败；非 UTF-8 → 失败；长度 > 512 → 失败。
// 串内允许 `\r`/`\n`（它们是合法 UTF-8）——ycd 是二进制 NUL 分节格式，
// **不是文本行格式**，不能用行分割理解。
func ycdCStr(data []byte, off int) (string, int, bool) {
	if off < 0 || off >= len(data) {
		return "", off, false
	}
	end := -1
	for i := off; i < len(data); i++ {
		if data[i] == 0 {
			end = i
			break
		}
	}
	if end < 0 {
		return "", off, false
	}
	s := string(data[off:end])
	if !utf8.ValidString(s) || len(s) > ycdMaxNameLen {
		return "", off, false
	}
	return s, end + 1, true
}

// ycdFatal 构造带字节偏移的表边界 Fatal 诊断。
//
// 用 `"%s"` 包一层：AtData 会把 detail[0] 当格式串做 Sprintf，直接传已格式化
// 的原文会在含 `%` 时（如名字里的百分号）二次展开出错。
func ycdFatal(code, origin string, off int, format string, args ...any) diag.Diag {
	return diag.AtData(diag.Fatal(code, diag.BoundaryTable), origin, off,
		"%s", fmt.Sprintf(format, args...))
}
