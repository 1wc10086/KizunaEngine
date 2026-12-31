package glyph

import (
	"fmt"
	"strings"
)

var fmtSprintf = fmt.Sprintf

// 稳定诊断码（glyph 命名空间，对应 font-contract.md §5）。
//
// 这里刻意不反向依赖 brand/yuris/diag：glyph 是可移植子包（rt 合成器与
// 未来后端都能用），只带标准库。码名与参考 yu_font::code::font 一致。
const (
	CodeMissing          = "glyph.missing"           // face/family/字体文件不存在
	CodeMissingStyle     = "glyph.missing_style"     // 显式 style 无法解析
	CodeGlyphMissing     = "glyph.glyph_missing"     // 字符在 face 中无字形
	CodeBadFace          = "glyph.bad_face"          // 非 sfnt/TTC、index 越界、coverage 截断
	CodeIO               = "glyph.io"                // 读字体文件失败
	CodeSystemUnavailable = "glyph.system_unavailable" // 目标无系统字体
	CodeUnverified       = "glyph.unverified"        // Strict 策略下未取证效果
	CodeUnimplemented    = "glyph.unimplemented"     // ClearType、miter、blur、换行
	CodeStyleRange       = "glyph.style_range"       // 超出引擎范围
	CodeNoFace           = "glyph.no_face"           // Style.Face 未设置/不属于本 Source
	CodeNoSource         = "glyph.no_source"         // Source 为空且无系统字体
)

// Severity 是诊断严重级（与 diag.Severity 同序，便于 rt 适配层直接搬）。
type Severity int

const (
	SeverityFatal Severity = iota
	SeverityRecoverable
	SeverityUnimplemented
	SeverityInfo
)

func (s Severity) String() string {
	switch s {
	case SeverityFatal:
		return "Fatal"
	case SeverityRecoverable:
		return "Recoverable"
	case SeverityUnimplemented:
		return "Unimplemented"
	default:
		return "Info"
	}
}

// Diag 是一条字形域诊断。不 panic；所有失败路径都返回它。
type Diag struct {
	Code     string
	Severity Severity
	Detail   string
}

func (d Diag) Error() string {
	if d.Detail != "" {
		return d.Code + ": " + d.Detail
	}
	return d.Code
}

func errf(code string, severity Severity, format string, args ...any) error {
	return Diag{Code: code, Severity: severity, Detail: sprintf(format, args...)}
}

// sprintf 集中一处，避免每个调用点引入 fmt 别名混淆。
func sprintf(format string, args ...any) string {
	if len(args) == 0 {
		return format
	}
	return fmtSprintf(format, args...)
}

// IsGlyphMissing 便于调用方区分“缺字形”（可回退）与其它错误。
func IsGlyphMissing(err error) bool {
	d, ok := err.(Diag)
	return ok && d.Code == CodeGlyphMissing
}

// DiagOf 把 error 转成 Diag（非本包错误给 CodeBadFace）。
func DiagOf(err error) Diag {
	if err == nil {
		return Diag{}
	}
	if d, ok := err.(Diag); ok {
		return d
	}
	return Diag{Code: CodeBadFace, Severity: SeverityFatal, Detail: err.Error()}
}

// AllCodes 是码表（测试守卫唯一性）。
var AllCodes = []string{
	CodeMissing, CodeMissingStyle, CodeGlyphMissing, CodeBadFace, CodeIO,
	CodeSystemUnavailable, CodeUnverified, CodeUnimplemented, CodeStyleRange,
	CodeNoFace, CodeNoSource,
}

// HasCode 供测试/审计检查码表没有重复。
func HasCode(code string) bool {
	for _, c := range AllCodes {
		if strings.EqualFold(c, code) {
			return true
		}
	}
	return false
}
