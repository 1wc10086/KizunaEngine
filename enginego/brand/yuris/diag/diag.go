// Package diag 是 yuris 品牌内的结构化诊断（错误 + 日志）实现。
//
// 为什么单独成包而不复用 core.Logf：core 的日志是给宿主看的自由文本，
// 而 yuris 内核要求每个失败点都带**稳定码**（fmt.* / table.* / rt.*）、
// **边界归属**（数据/格式/表/脚本/域/平台）与**位置**（脚本名+pc / 数据路径
// +偏移 / 表名）。稳定码是数据：可计数、可进 golden、可直链 divergences 档案；
// 自由文本做不到。因此本包只依赖标准库，不反向依赖 core。
//
// 与参考实现（yuris-kernel 的 yu-log + yu-rt/diag）逐项对齐：
//   - Severity 五档（Fatal/Recoverable/Unimplemented/Info/Verbose）；
//   - Boundary 六域；
//   - Diag 携带 code/severity/boundary/loc/detail/causes，causes 形成因果链，
//     不吞错（下游可以判断"这是缺表还是魔数错"）。
package diag

import (
	"fmt"
	"strings"
)

// Severity 是诊断严重级。语义与官方对齐：
//   - Unimplemented = 已知语义未实装（挂号留痕，不改变可见行为）；
//   - Recoverable  = 调用方可继续（如 VFS 的"缺文件"）；
//   - Fatal        = 当前操作无法继续。
type Severity int

const (
	SeverityFatal Severity = iota
	SeverityRecoverable
	SeverityUnimplemented
	SeverityInfo
	SeverityVerbose
)

func (s Severity) String() string {
	switch s {
	case SeverityFatal:
		return "Fatal"
	case SeverityRecoverable:
		return "Recoverable"
	case SeverityUnimplemented:
		return "Unimplemented"
	case SeverityInfo:
		return "Info"
	default:
		return "Verbose"
	}
}

// Boundary 是诊断的边界归属，与错误码的命名空间一一对应。
type Boundary int

const (
	BoundaryData Boundary = iota
	BoundaryFormat
	BoundaryTable
	BoundaryScript
	BoundaryDomain
	BoundaryPlatform
)

func (b Boundary) String() string {
	switch b {
	case BoundaryData:
		return "Data"
	case BoundaryFormat:
		return "Format"
	case BoundaryTable:
		return "Table"
	case BoundaryScript:
		return "Script"
	case BoundaryDomain:
		return "Domain"
	default:
		return "Platform"
	}
}

// Loc 是诊断位置。脚本位置、数据位置、表名三者共用一种表达，
// 这样序列化层（trace/golden）只需要处理一个类型。
type Loc struct {
	ScriptFile string
	// ScriptLabel 是 `#label`（GOSUB 目标标签）。与脚本名分开记：同脚本内
	// 不同标签的失败原因可能不同，压成一行字符串会让 trace 丢失标签维度。
	ScriptLabel string
	ScriptPC    int
	ScriptCmd   string
	DataPath    string
	DataOffset  int
	TableName   string
	// Kind 决定哪些字段有效，避免用零值猜语义。
	Kind LocKind
}

type LocKind int

const (
	LocNone LocKind = iota
	LocScript
	LocData
	LocTable
)

// Diag 是一条结构化诊断。
//
// Loc 用**指针**而不是内联值：Loc 自身 96 字节（5 个 string + 2 个 int +
// 1 个 LocKind），内联时 Diag 是 176 字节。而 Diag 是 `evaluate → dispatch →
// step_command` 整条热路径的返回类型，ERIS 每帧 1.8 万条命令里几乎每条都会
// 经过至少一次「返回一个空 Diag」。按值返回 176 字节会让编译器发出
// `runtime.duffcopy`（pprof 实测占 24.8% 的 CPU）。
//
// 改成指针后 Diag 是 80 字节：空诊断仍是零值不分配（nil 指针），只有真正的
// 错误才付一次堆分配——而错误在正常游玩里是罕见事件。
type Diag struct {
	Code     string
	Severity Severity
	Boundary Boundary
	Loc      *Loc
	Detail   string
	Causes   []Diag
}

// LocOf 返回位置（nil 时给零值，调用方不必自己判空）。
//
// 为什么提供这个方法而不是让调用方写 `if d.Loc != nil`：读侧有十几处
// （JSON 序列化、trace、gfx 诊断补全），散落的判空容易漏掉一处后 panic。
func (d Diag) LocOf() Loc {
	if d.Loc == nil {
		return Loc{}
	}
	return *d.Loc
}

// Error 让 Diag 满足 error，但**只在边界处**用：内核内部一律传 Diag 值，
// 不 fmt.Errorf 包一层，否则稳定码会被 %w 吞掉。
func (d Diag) Error() string {
	if d.Detail != "" {
		return d.Code + ": " + d.Detail
	}
	return d.Code
}

// locPtr 把一个 Loc 值转成指针（nil 安全语义由 LocOf 保证）。
func locPtr(l Loc) *Loc { return &l }

// ensureLoc 惰性分配位置结构（写侧统一入口）。
func (d *Diag) ensureLoc() *Loc {
	if d.Loc == nil {
		d.Loc = &Loc{}
	}
	return d.Loc
}

func New(code string, severity Severity, boundary Boundary) Diag {
	return Diag{Code: code, Severity: severity, Boundary: boundary}
}

func Fatal(code string, boundary Boundary) Diag {
	return New(code, SeverityFatal, boundary)
}

func Recoverable(code string, boundary Boundary) Diag {
	return New(code, SeverityRecoverable, boundary)
}

func Unimplemented(code string, boundary Boundary) Diag {
	return New(code, SeverityUnimplemented, boundary)
}

func Info(code string, boundary Boundary) Diag {
	return New(code, SeverityInfo, boundary)
}

// AtData 附加数据位置（资产路径 + 字节偏移），并可选地附加格式化细节。
// 细节参数允许省略，便于只标位置的调用点。
func AtData(d Diag, path string, offset int, detail ...any) Diag {
	loc := d.ensureLoc()
	loc.Kind = LocData
	loc.DataPath = path
	loc.DataOffset = offset
	if len(detail) > 0 {
		d.Detail = fmt.Sprintf(detail[0].(string), detail[1:]...)
	}
	return d
}

// AtTable 附加表名，并可选地附加格式化细节。
func AtTable(d Diag, name string, detail ...any) Diag {
	loc := d.ensureLoc()
	loc.Kind = LocTable
	loc.TableName = name
	if len(detail) > 0 {
		d.Detail = fmt.Sprintf(detail[0].(string), detail[1:]...)
	}
	return d
}

// AtScript 附加脚本坐标。cmd 允许为空（空 = 未知，不猜）。
func AtScript(d Diag, file string, pc int, cmd string) Diag {
	loc := d.ensureLoc()
	loc.Kind = LocScript
	loc.ScriptFile = file
	loc.ScriptPC = pc
	loc.ScriptCmd = cmd
	return d
}

// AtLabel 只附加 `#label` 坐标（用于 GOSUB 跳转目标未找到等纯标签类失败；
// 这类失败没有 pc，用 AtScript 会写出误导性的 @pc=0）。
func AtLabel(d Diag, file, label string) Diag {
	loc := d.ensureLoc()
	loc.Kind = LocScript
	loc.ScriptFile = file
	loc.ScriptLabel = label
	return d
}

// String 是诊断的可读形态，格式与参考实现逐字对齐（便于与 Rust golden 对拍）：
//
//	Fatal[vfs.missing] Data("a.ypf"@0x24): 细节
//	  caused by: Recoverable[...] ...
func (d Diag) String() string {
	body := d.Detail
	if body != "" {
		body = ": " + body
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s[%s] %s%s", d.Severity, d.Code, d.Loc, body)
	for _, cause := range d.Causes {
		b.WriteString("\n  caused by: ")
		b.WriteString(cause.String())
	}
	return b.String()
}

// WithDetail 附加人类可读细节。细节不得替代稳定码：码用于判定，细节用于定位。
func WithDetail(d Diag, format string, args ...any) Diag {
	d.Detail = fmt.Sprintf(format, args...)
	return d
}

// CausedBy 把根因挂进因果链。链不深拷贝：根因本身已经带自己的位置与码。
func CausedBy(d Diag, cause Diag) Diag {
	d.Causes = append(d.Causes, cause)
	return d
}

// IsMissing 表示"未找到"这一可继续诊断。VFS 的挂载栈靠它决定是否继续向下找。
func (d Diag) IsMissing() bool { return d.Code == CodeVfsMissing }

// Diagf 是给内核内部用的简写：一步构造带细节的 Fatal。
func Diagf(code string, boundary Boundary, format string, args ...any) Diag {
	return WithDetail(Fatal(code, boundary), format, args...)
}

// String 是位置的可读形态，与参考实现一致；LocNone 输出 "None"。
func (l Loc) String() string {
	switch l.Kind {
	case LocScript:
		out := "Script(" + l.ScriptFile
		if l.ScriptLabel != "" {
			out += "#" + l.ScriptLabel
		}
		out += fmt.Sprintf("@pc=%d", l.ScriptPC)
		if l.ScriptCmd != "" {
			out += " cmd=" + l.ScriptCmd
		}
		return out + ")"
	case LocData:
		// 路径是字节串（CP932 原名），用 %q 逐字节转义，保证不可打印名也可读。
		return fmt.Sprintf("Data(%q@%#x)", l.DataPath, l.DataOffset)
	case LocTable:
		return "Table(" + l.TableName + ")"
	default:
		return "None"
	}
}
