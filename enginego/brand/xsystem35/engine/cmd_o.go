// O 系列命令：cmdo.c 的忠实移植。
//
// 对应上游 src/cmdo.c：整个文件只有一个空的 commandO，上游实现就是直接
// return。它大概是给旧脚本占位的命令，没有参数、也没有副作用，所以这里
// 保留成空方法，既不读剧本字节也不改 VM 状态。
package engine

// commandO 对应 cmdo.c 的 commandO：空操作。
func (e *Engine) commandO() {}
