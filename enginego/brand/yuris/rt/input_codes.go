package rt

import "strings"

// 按钮码 ABI(对应参考 yu-rt/src/input.rs 的码表访问面)。
//
// 内核需要三个方向:
//   - 名字 → 码(脚本读 `_KEY_A` / `_MOUSE_L` 等计数器);
//   - 码 → 名字(诊断与 trace 里把数字翻回可读名);
//   - 手柄码的合成(官方按固定基址 + 步长编,不是查表)。
//
// 码表来自 data/button-code-abi.tsv(引擎 [0x801740] 的运行时表),
// **不硬编码**:换版本时表的内容会变,写死会让某个版本的脚本读到错误计数器。

// 手柄码常量(官方编码参数)。
const (
	// PadBase 是手柄码段基址(0x180)。
	PadBase int64 = 384
	// PadStride 是每只手柄的码段步长。
	PadStride int64 = 36
	// PadButtonOffset 是手柄按键在段内的偏移。
	PadButtonOffset int64 = 4
)

// PadDirCode 是 `_PAD_DIR(n,dir)` 的方向键码。
func PadDirCode(dir, pad int64) int64 {
	return PadBase + pad*PadStride + dir
}

// PadButtonCode 是 `_PAD_BUTTON(n,m)` 的按钮码(button 按 32 取模,与官方一致)。
func PadButtonCode(pad, button int64) int64 {
	b := button % 32
	if b < 0 {
		b += 32
	}
	return PadBase + pad*PadStride + PadButtonOffset + b
}

// ButtonOfCode 是码 → 计数器键名(KEY_*/MOUSE_*,与输入时间线同构)。
//
// 同码多名(如 `;` 与 `:` 共用一个码)时取**表序第一个** —— 官方也只有一个
// 计数器,取哪个名字只影响可读性,不影响行为。
func ButtonOfCode(code int64) string {
	if code < 0 {
		return ""
	}
	name, ok := buttonCodesByCode(uint16(code))
	if !ok {
		return ""
	}
	return name
}

// buttonCodesByCode 从 ABI 表反查;表未装载时返回 false。
func buttonCodesByCode(code uint16) (string, bool) {
	tbl := parseButtonCodes()
	for _, name := range sortedKeys(tbl) {
		if uint16(tbl[name]) == code {
			return name, true
		}
	}
	return "", false
}

// sortedKeys 返回表的键序(按码升序,保证"表序第一个"稳定)。
func sortedKeys(m map[string]int64) []string {
	type pair struct {
		name string
		code int64
	}
	list := make([]pair, 0, len(m))
	for k, v := range m {
		list = append(list, pair{k, v})
	}
	// 插入排序:表很小(<200),稳定且无分配压力。
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j].code < list[j-1].code; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
	out := make([]string, len(list))
	for i, p := range list {
		out[i] = p.name
	}
	return out
}

// IsMouseButtonName 报告名字是否是鼠标类按钮(`MOUSE_*`)。
func IsMouseButtonName(name string) bool {
	return strings.HasPrefix(name, "MOUSE")
}

// NormalizeButtonName 统一前缀形态:`A` → `KEY_A`(官方计数器键都带前缀)。
func NormalizeButtonName(name string) string {
	n := strings.TrimSpace(name)
	if n == "" {
		return ""
	}
	switch {
	case strings.HasPrefix(n, "KEY_"), strings.HasPrefix(n, "MOUSE_"), strings.HasPrefix(n, "PAD_"):
		return n
	}
	return "KEY_" + n
}
