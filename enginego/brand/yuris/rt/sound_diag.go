package rt

import (
	"fmt"

	"kizuna/enginego/brand/yuris/diag"
)

// 声音域的稳定诊断码（参考 yu-sound/src/error.rs 的 `snd.*` 命名空间）。
//
// 为什么用字面量而不是 diag 包的 CodeXxx 常量：本包的诊断码表
// （brand/yuris/diag/code.go）不在本次改动范围内，擅自往 AllCodes 里加条目会让
// 码表唯一性守卫与实际使用脱节。但 `snd.*` 前缀**已经**在 diag/console.go 的
// Channels 表里登记成 "sound" 频道，所以按参考实现的码表直接用字面量不会落回
// 兜底频道，宿主日志/对拍也认得。后续若把码表收归 diag 包，只需把这些常量
// 换成 diag.CodeSoundXxx，值逐字不变。
const (
	soundCodeCommandUnimplemented = "snd.command.unimplemented"
	soundCodeCommandUnknown       = "snd.command.unknown"
	soundCodeArgType              = "snd.arg.type"
	soundCodeArgRange             = "snd.arg.range"
	soundCodeArgMissing           = "snd.arg.missing"
	soundCodeLayerMissing         = "snd.layer.missing"
	soundCodeLayerInvalidID       = "snd.layer.invalid_id"
	soundCodeFileMissing          = "snd.file.missing"
	soundCodeFileRead             = "snd.file.read"
	soundCodeDecodeFailed         = "snd.decode.failed"
	soundCodeCodecUnsupported     = "snd.codec.unsupported"
	soundCodeQueryUnsupported     = "snd.query.unsupported"
	soundCodeQueryMulti           = "snd.query.multi"
	soundCodeLogTruncated         = "snd.log.truncated"
	// soundCodeCompleteIgnored 是"宿主回报播完但内核仍需继续循环"的 Info 记录。
	soundCodeCompleteIgnored = "snd.complete.ignored"
)

// SoundDiagCodes 是本域会用到的全部稳定码（供码表收编/自检用）。
var SoundDiagCodes = []string{
	soundCodeCommandUnimplemented,
	soundCodeCommandUnknown,
	soundCodeArgType,
	soundCodeArgRange,
	soundCodeArgMissing,
	soundCodeLayerMissing,
	soundCodeLayerInvalidID,
	soundCodeFileMissing,
	soundCodeFileRead,
	soundCodeDecodeFailed,
	soundCodeCodecUnsupported,
	soundCodeQueryUnsupported,
	soundCodeQueryMulti,
	soundCodeLogTruncated,
	soundCodeCompleteIgnored,
}

// soundDiagCap 是本域诊断环上限（与参考实现 DIAG_CAP 同量级）。
//
// 为什么会满：病态脚本可以每帧对不存在的层发 SOUNDEND/SOUNDINFO，诊断会随帧数
// 线性增长；封顶后丢最旧的四分之一并留一条截断记录，保证"最近的问题"永远可见
// 且内存有界。
const soundDiagCap = 4096

// reportSound 追加一条带命令坐标的诊断。
//
// 坐标写成 `snd@frame<frame>` 而不是脚本名：声音域的命令可能来自主任务、
// 子任务或宿主，拿不到权威的脚本 pc；帧号至少能把诊断钉在时间轴上，且与
// 参考实现的 `at_command` 文案同形。
func (s *SoundState) reportSound(d diag.Diag) {
	if len(s.diags) >= soundDiagCap {
		batch := soundDiagCap / 4
		if batch < 1 {
			batch = 1
		}
		s.diags = s.diags[batch:]
		s.diags = append(s.diags, soundDiag(soundCodeLogTruncated, diag.SeverityInfo,
			fmt.Sprintf("声音诊断超过 %d 条，丢弃最旧 %d 条", soundDiagCap, batch)))
	}
	s.diags = append(s.diags, diag.AtScript(d, fmt.Sprintf("snd@frame%d", s.frame), 0, "SOUND"))
}

// soundDiag 构造一个 Domain 边界的诊断（Severity 由调用点决定）。
func soundDiag(code string, severity diag.Severity, detail string) diag.Diag {
	return diag.WithDetail(diag.New(code, severity, diag.BoundaryDomain), "%s", detail)
}

// recoverableSound 是 snd.* 的 Recoverable 诊断（缺层/越界/缺文件）。
func recoverableSound(code, detail string) diag.Diag {
	return soundDiag(code, diag.SeverityRecoverable, detail)
}

// infoSound 是 snd.* 的 Info 诊断（多字段同调等不改变行为的记录）。
func infoSound(code, detail string) diag.Diag {
	return soundDiag(code, diag.SeverityInfo, detail)
}
