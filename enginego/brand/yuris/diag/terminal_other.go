//go:build !(unix || linux || darwin || freebsd || netbsd || openbsd || solaris)

package diag

import "os"

// isTerminal 在非 Unix 平台退化为"不是终端":这些平台上自动上色更容易污染
// 重定向输出,而 --color on 仍可显式开启。Windows 的控制台检测留给宿主层。
func isTerminal(*os.File) bool { return false }
