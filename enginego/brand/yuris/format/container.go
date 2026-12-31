// Package format 是 yuris 的容器/结构解码层（对应参考实现的 yu-format）。
//
// 边界：纯字节进、结构出；**不碰 IO**（读文件由 vfs 层做），**不碰执行语义**
// （窗口字节的解释归 rt 包）。所有失败都是 diag.Diag，带稳定码与位置。
package format

import (
	"encoding/binary"

	"kizuna/enginego/brand/yuris/diag"
)

// Header 是已解析的 16 字节容器头。
//
// .ybn 家族通形：+0x00 魔数 char[4]、+0x04 版本 u32、+0x08 第三字、+0x0C 第四字。
// 各表版本字段在 0.495 语料中恒为 495；除 YSTD（引擎显式校验 ==495）外本层
// 只记录版本、不做范围断言（无引擎证据的校验一律不加）。
type Header struct {
	Version uint32
	Word08  uint32
	Word0C  uint32
}

// ReadHeader 读容器头并校验魔数。origin 用于诊断定位（如 "ysbin/ysc.ybn"）。
func ReadHeader(buf []byte, origin string, magic [4]byte) (Header, diag.Diag) {
	if len(buf) < 16 {
		return Header{}, Truncated(origin, 16, len(buf), "容器头")
	}
	var got [4]byte
	copy(got[:], buf[0:4])
	if got != magic {
		return Header{}, diag.WithDetail(diag.Fatal(diag.CodeMagic, diag.BoundaryFormat),
			"魔数不符: 期望 %q, 实际 %q", string(magic[:]), string(buf[0:4]))
	}
	return Header{
		Version: U32At(buf, 4),
		Word08:  U32At(buf, 8),
		Word0C:  U32At(buf, 12),
	}, diag.Diag{}
}

// U32At 读小端 u32（调用方保证不越界；本层所有读取都先做长度检查）。
func U32At(buf []byte, at int) uint32 { return binary.LittleEndian.Uint32(buf[at : at+4]) }

// U16At 读小端 u16。
func U16At(buf []byte, at int) uint16 { return binary.LittleEndian.Uint16(buf[at : at+2]) }

// FindNul 找 NUL 终止符；找不到 = 截断。
//
// from 为负时按 0 处理：本函数是对外的字节工具（rt/vfs 也会用），调用方偶尔
// 传"上一步算出来的偏移"，一个负值不应把进程打成 panic —— 参考实现那边
// usize 负值根本不存在，等价语义就是"从头找"。
func FindNul(buf []byte, from int, origin, what string) (int, diag.Diag) {
	if from < 0 {
		from = 0
	}
	for i := from; i < len(buf); i++ {
		if buf[i] == 0 {
			return i, diag.Diag{}
		}
	}
	return 0, Truncated(origin, len(buf)+1, len(buf), what)
}

// Truncated 是"需要 need 字节、实际 have 字节"的结构诊断。
func Truncated(origin string, need, have int, what string) diag.Diag {
	return diag.AtData(diag.Fatal(diag.CodeTruncated, diag.BoundaryFormat), origin, have,
		"%s: 需要 %d 字节, 实际 %d 字节", what, need, have)
}

// Limit 是"计数/尺寸超出可表示范围"的诊断（32 位目标防回绕；不 panic）。
func Limit(origin string, at int, what string) diag.Diag {
	return diag.AtData(diag.Fatal(diag.CodeLimit, diag.BoundaryFormat), origin, at,
		"%s 超出可表示范围", what)
}

// Count 是"计数与实际可走记录数不符"的诊断。
func Count(origin string, at int, detail string) diag.Diag {
	return diag.AtData(diag.Fatal(diag.CodeCount, diag.BoundaryFormat), origin, at, "%s", detail)
}

// CheckedAt 是 base+len 的可移植 checked 版本（避免 32 位目标回绕）。
func CheckedAt(base, length int, origin string) (int, diag.Diag) {
	end := base + length
	if end < base {
		return 0, Limit(origin, base, "区段边界")
	}
	return end, diag.Diag{}
}

// truncated64 与 Truncated 同义，但需要字节数用 uint64 表达。
//
// u32 长度字段在 32 位目标上可与 base 相加超过 int 正值范围；先钳成 int 会把
// "需要 N 字节"打印成负数（排查方向完全被带偏）。参考实现用 usize 打印该值，
// 这里是同一无符号口径。
func truncated64(origin string, need uint64, have int, what string) diag.Diag {
	return diag.AtData(diag.Fatal(diag.CodeTruncated, diag.BoundaryFormat), origin, have,
		"%s: 需要 %d 字节, 实际 %d 字节", what, need, have)
}

// spanEndU32 计算 base（须是已落在缓冲内的非负下标）+ u32 长度字段的终点。
//
// 与参考实现 `checked_at(base, len as usize)` 的两步判定同构：终点超过
// `limit` 即 fmt.truncated。关键在于**长度始终保持无符号**：u32 直接转 int
// 在 32 位目标上会变成负数，使越界检查失效。返回的 int 只在终点已证明
// ≤ limit（≤ len(buf)，必然落在 int 正值范围）之后才转换，故一定非负。
//
// 结构里的长度/偏移字段都是 u32，而 Go 的 int 在 32 位目标（本仓库确实编
// armeabi-v7a，见 Makefile）只有 31 位正值：`int(0xFFFF_FFFF)` 是 -1。
// 参考实现用 `u32 as usize`（32 位目标上 usize 是无符号 32 位）再靠
// checked_add / 上界比较失败来报错，永远不会出现"负长度"；Go 若直接先转
// int 再比较，负值会让"超过剩余字节数"的判断恒假，随后在 `s[a:b]` 处
// panic —— 那是进程崩溃，而不是一条 fmt.truncated。
func spanEndU32(base int, length uint32, limit int, origin, what string) (int, diag.Diag) {
	if base < 0 {
		return 0, truncated64(origin, 0, limit, what)
	}
	return spanEndU64(uint64(base), length, limit, origin, what)
}

// spanEndU64 是 spanEndU32 的无符号基址版本。
//
// 为什么需要它：某些"基址"本身来自 u32 头字段（如 V2 的 expr_offset），在
// 32 位目标上先转 int 会变负数。直接以 uint64 相加比较，越界时的"需要 N 字节"
// 才打印得出真实值（而不是截断成 0），与 Rust 的 usize 口径一致。
func spanEndU64(base uint64, length uint32, limit int, origin, what string) (int, diag.Diag) {
	end := base + uint64(length)
	if end > uint64(limit) {
		return 0, truncated64(origin, end, limit, what)
	}
	return int(end), diag.Diag{}
}

// u32Within 判断 base + u32 长度是否整体落在 `limit` 内，返回可安全用作
// 切片下标（非负、≤ limit）的终点。
//
// 与 spanEndU32 的区别是没有诊断：用于"越界就跳过"的扫描路径
// （标签引用收集、结构自检），与参考实现 `checked_add(...).is_some_and(...)`
// 的 Option 语义一致。同样杜绝负长度绕过检查。
func u32Within(base int, length uint32, limit int) (int, bool) {
	if base < 0 {
		return 0, false
	}
	end := uint64(base) + uint64(length)
	if end > uint64(limit) {
		return 0, false
	}
	return int(end), true
}

// capacityHint 是"按条数预估容量，但不超过 max"的切片预分配上限。
//
// 为什么单独一个 helper：本包已有 `func min(a, b int) int`（yscm.go），它会
// 遮蔽 Go 预声明的 min，于是 `min(uint64计数, 4096)` 无法通过类型检查。
// 而计数来自 u32 字段、必须是 uint64（见上文的 32 位目标说明），所以统一
// 在这里把"u64 计数 → 有界 int 容量"转换一次，避免每个解析器各写一遍。
func capacityHint(n uint64, max int) int {
	if n > uint64(max) {
		return max
	}
	return int(n)
}

// IsZeroTail 报告 buf[from:] 是否全零。各表用"恰好闭合（允许尾部零填充）"
// 裁决布局；非零尾部说明该布局不是真实布局。
//
// from 为负按 0 处理（对外工具，负偏移等价于"从头检查"）；from 越界 = true。
func IsZeroTail(buf []byte, from int) bool {
	if from < 0 {
		from = 0
	}
	if from >= len(buf) {
		return true
	}
	for _, b := range buf[from:] {
		if b != 0 {
			return false
		}
	}
	return true
}
