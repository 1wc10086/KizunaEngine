// H 系列命令：cmdh.c 的忠实移植。
//
// 对应上游 src/cmdh.c，实现 H（全角数字）与 HH（半角数字）。
// 数字格式化是 hankaku.c 的 format_number / format_number_zenkaku，
// 已由 gfx/hankaku.go 提供（gfx.FormatNumber / gfx.FormatNumberZenkaku）：
//   - width>0 时右对齐补空格，且只保留末尾 width 个字符（上游 sprintf 后
//     返回缓冲区中间的指针，例如 65535/3 -> "535"）；
//   - 全角版把每个半角数字换成 SJIS 全角数字，空格换成全角空格。
//
// H 命令随后做 fromSJIS 转换再送消息窗；HH 的数字是 ASCII，
// SJIS/UTF-8 表示相同，所以直接送。
package engine

import "kizuna/enginego/brand/xsystem35/gfx"

// commandH 对应 cmdh.c 的 commandH：输出 fig 位宽的全角数字。
func (e *Engine) commandH() {
	fig := int(e.slGetc())
	num := e.getCaliValue()

	// 上游：sys_addMsg(fromSJIS(format_number_zenkaku(num, fig, buf)))。
	// 全角数字表是 SJIS 字节，宿主要求 UTF-8 时由 fromSJIS 转换。
	e.sysAddMsg(e.fromSJIS(gfx.FormatNumberZenkaku(num, fig)))
}

// commandHH 对应 cmdh.c 的 commandHH：输出 fig 位宽的半角数字。
func (e *Engine) commandHH() {
	fig := int(e.slGetc())
	num := e.getCaliValue()

	e.sysAddMsg(gfx.FormatNumber(num, fig))
}
