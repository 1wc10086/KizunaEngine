//go:build darwin || ios

package diag

import (
	"os"

	"golang.org/x/sys/unix"
)

// isTerminal 报告 f 是否连接终端(TTY)（Darwin/iOS 版）。
//
// Darwin 的 termios 查询 ioctl 是 TIOCGETA 而不是 Linux 的 TCGETS，
// x/sys/unix 在 Darwin 上也只导出 TIOCGETA；其余逻辑与 terminal_unix.go 一致。
func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TIOCGETA)
	return err == nil
}
