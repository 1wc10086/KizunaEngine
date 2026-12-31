package format

// 本文件对应 Rust format/exe.rs：可执行文件架构判别。
// Rust 枚举 Arch 的派生 Ord 按声明顺序（X86 < X64），Go 常量 iota 保持同序。

// Arch 是可执行文件架构。
type Arch int

const (
	ArchX86 Arch = iota
	ArchX64
)

// Name 对应 Rust Arch::name。
func (a Arch) Name() string {
	switch a {
	case ArchX86:
		return "x86"
	case ArchX64:
		return "x64"
	}
	return ""
}

// ParseArch 对应 Rust Arch::parse：只认 "x86"/"x64"。
func ParseArch(name string) (Arch, bool) {
	switch name {
	case "x86":
		return ArchX86, true
	case "x64":
		return ArchX64, true
	}
	return 0, false
}
