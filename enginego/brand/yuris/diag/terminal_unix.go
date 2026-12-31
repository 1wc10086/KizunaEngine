//go:build unix && !darwin && !ios

// Darwin/iOS 没有 TCGETS（x/sys/unix 只提供 TIOCGETA），走 terminal_darwin.go。

package diag

import (
	"os"

	"golang.org/x/sys/unix"
)

// isTerminal 报告 f 是否连接终端(TTY)。
//
// 为什么不用 os.Stdout.Stat() 的 ModeCharDevice 判断:管道/某些字符设备也会
// 带该位,会把 ANSI 色码写进不该去的地方。用 TCGETS ioctl 才是"真终端"。
func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS)
	return err == nil
}
