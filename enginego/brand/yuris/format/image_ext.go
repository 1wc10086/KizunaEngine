package format

// yscfg 图像扩展码 → 扩展名（单一真值表）。
//
// 两代代码表不同（逐条对照参考 yu-format/src/image_ext.rs）：
//
//   - 0.495 及更早（FUN_0040c9b4 / 本仓库既有行为）：
//     1=.png 2=.bmp 3=.jpg 4=.gif 5=.psb；
//   - 0.500（FUN_0046fb18，`<v500-relirium>` 反编译 + yscfg 实测）：
//     1=.bmp 2=.png 3=.jpg 4=.gif 5=.ydg 6=.webp 7=.jxl 8=.qoi 9=.avif。
//
// 版本门控是**精确 500**，不是 500..=555 家族：参考实现在四处消费点
// （yu-engine/src/engine.rs、yu-gfx/src/state.rs、yu-rt handlers/file_io.rs、
// handlers/media_info.rs）全部写 `yscm.version == 500`。555 没有该码表的
// 取证样本，`isCommercial5xx` 之类更宽的家族门控只用于命令分发语义，
// 不能拿来选扩展名表（否则 0.554/555 工程会被套上 0.500 的 1/2 互换表）。
// 也因此 BETA4 区间里的 0.481（版本字 0x1E1）绝不能被当成商业族。
//
// 渲染侧（rt.ImageFormat.Extension）与 VM 侧尺寸探测（resolveAssetSize）
// 必须用同一张表：一边认 `.ydg` 一边不认，会出现「渲染器画得出、
// `CGINFO[SX/SY]` 却为 0」——按钮命中矩形退化成点，点击永远不生效。
// 本函数是 VM 侧的入口；rt 侧的 ImageFormatFromCodeV500 与它逐项对齐
// （由 rt 包的测试锁住两表一致）。

// ImageExtension 返回码对应的扩展名（含前导点）；未定义码返回 false。
//
// v500 为 true 时用 0.500 表，否则用 0.495 及更早的表。调用方负责
// 版本门控（见上方说明：精确 500），本函数不自行推断。
func ImageExtension(code uint8, v500 bool) (string, bool) {
	if v500 {
		switch code {
		case 1:
			return ".bmp", true
		case 2:
			return ".png", true
		case 3:
			return ".jpg", true
		case 4:
			return ".gif", true
		case 5:
			return ".ydg", true
		case 6:
			return ".webp", true
		case 7:
			return ".jxl", true
		case 8:
			return ".qoi", true
		case 9:
			return ".avif", true
		}
		return "", false
	}
	switch code {
	case 1:
		return ".png", true
	case 2:
		return ".bmp", true
	case 3:
		return ".jpg", true
	case 4:
		return ".gif", true
	case 5:
		return ".psb", true
	}
	return "", false
}
