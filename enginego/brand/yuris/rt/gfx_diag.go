package rt

import (
	"fmt"

	"kizuna/enginego/brand/yuris/diag"
)

// 图形域的稳定诊断码（参考 yu-gfx/src/error.rs 的 gfx.* 命名空间）。
//
// 为什么用字面量而不是 diag 包的 CodeXxx 常量：本包的诊断码表
// （brand/yuris/diag/code.go）不在本次改动范围内，擅自往 AllCodes 里加条目
// 会让码表唯一性守卫与实际使用脱节。`gfx.` 前缀**已经**在
// diag.Channels 里登记成 "gfx" 频道，所以按参考实现的码表直接用字面量不会
// 落回兜底频道，宿主日志/对拍也认得。后续若把码表收归 diag 包，只需把这些
// 常量换成 diag.CodeGfxXxx，值逐字不变。
const (
	gfxCodeCommandUnimplemented = "gfx.command.unimplemented"
	gfxCodeCommandUnknown       = "gfx.command.unknown"
	gfxCodeArgType              = "gfx.arg.type"
	gfxCodeArgMissing           = "gfx.arg.missing"
	gfxCodeLayerMissing         = "gfx.layer.missing"
	gfxCodeLayerInvalidID       = "gfx.layer.invalid_id"
	gfxCodeLayerKind            = "gfx.layer.kind"
	gfxCodeLayerAlreadyAbsent   = "gfx.layer.already_absent"
	gfxCodeTextureMissing       = "gfx.texture.missing"
	gfxCodeCopyUnsupported      = "gfx.copy.unsupported"
	gfxCodeImageOpUnsupported   = "gfx.imageop.unsupported"
	gfxCodeImageRidUnsupported  = "gfx.image.rid.unsupported"
	gfxCodeImageSizeUnsupported = "gfx.image_size.unsupported"
	gfxCodeMaskUnsupported      = "gfx.mask.unsupported"
	gfxCodeBlendUnsupported     = "gfx.blend.unsupported"
	gfxCodeBlendUnverified      = "gfx.blend.unverified"
	gfxCodeInfoMulti            = "gfx.info.multi"
	gfxCodeInfoMissing          = "gfx.info.missing"
	gfxCodeInfoUnsupported      = "gfx.info.unsupported"
	gfxCodeInfoAssetSize        = "gfx.info.asset_size"
	gfxCodeWindowUnsupported    = "gfx.window.unsupported"
	gfxCodeParamNonVisual       = "gfx.param.nonvisual"
	gfxCodeAffineEffect         = "gfx.affine.effect_unverified"
	gfxCodeLogTruncated         = "gfx.log.truncated"
	gfxCodePartsUnsupported     = "gfx.parts.unsupported"
	gfxCodePerf                 = "gfx.perf"
	gfxCodeProbeOrderMissing    = "gfx.config.probe_order_missing"
)

// GfxDiagCodes 是本域会用到的全部稳定码（供码表收编/自检用）。
var GfxDiagCodes = []string{
	gfxCodeCommandUnimplemented, gfxCodeCommandUnknown, gfxCodeArgType,
	gfxCodeArgMissing, gfxCodeLayerMissing, gfxCodeLayerInvalidID, gfxCodeLayerKind,
	gfxCodeLayerAlreadyAbsent, gfxCodeTextureMissing, gfxCodeCopyUnsupported,
	gfxCodeImageOpUnsupported, gfxCodeImageRidUnsupported,
	gfxCodeImageSizeUnsupported, gfxCodeMaskUnsupported, gfxCodeBlendUnsupported,
	gfxCodeBlendUnverified, gfxCodeInfoMulti, gfxCodeInfoMissing,
	gfxCodeInfoUnsupported, gfxCodeInfoAssetSize, gfxCodeWindowUnsupported,
	gfxCodeParamNonVisual, gfxCodeAffineEffect, gfxCodeLogTruncated,
	gfxCodePartsUnsupported, gfxCodePerf, gfxCodeProbeOrderMissing,
}

// gfxDiag 构造一个 Domain 边界诊断（Severity 由调用点决定）。
func gfxDiag(code string, severity diag.Severity, format string, args ...any) diag.Diag {
	d := diag.New(code, severity, diag.BoundaryDomain)
	return diag.WithDetail(d, format, args...)
}

// gfxRecoverable 是 gfx.* 的 Recoverable 诊断（缺层/类型不符/越界）。
func gfxRecoverable(code, format string, args ...any) diag.Diag {
	return gfxDiag(code, diag.SeverityRecoverable, format, args...)
}

// gfxUnimplemented 是 gfx.* 的 Unimplemented 诊断（语义缺项，行为不猜）。
func gfxUnimplemented(code, format string, args ...any) diag.Diag {
	return gfxDiag(code, diag.SeverityUnimplemented, format, args...)
}

// gfxVerbose 是 gfx.* 的 Verbose 诊断（正常轮询/幂等空操作的留痕）。
func gfxVerbose(code, format string, args ...any) diag.Diag {
	return gfxDiag(code, diag.SeverityVerbose, format, args...)
}

// gfxInfo 是 gfx.* 的 Info 诊断。
func gfxInfo(code, format string, args ...any) diag.Diag {
	return gfxDiag(code, diag.SeverityInfo, format, args...)
}

// gfxArgTypeDiag 是参数类型不符的稳定文案。
func gfxArgTypeDiag(command, name, expected string) diag.Diag {
	return gfxRecoverable(gfxCodeArgType, "%s[%s] 期望 %s", command, name, expected)
}

// gfxAt 给诊断挂脚本位置（仅日志/排查用；语义不依赖它）。
func gfxAt(d diag.Diag, script uint32, pc uint32, cmd string) diag.Diag {
	return diag.AtScript(d, fmt.Sprintf("s%d", script), int(pc), cmd)
}
