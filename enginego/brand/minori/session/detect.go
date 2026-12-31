// Package session 把 Minori 引擎接成 Kizuna 的 core.Engine。
//
// 品牌逻辑（VM、舞台、菜单状态）在 engine 包；本包只处理宿主协议、
// 资源定位和平台边界，保持 Flutter 侧无需了解 Minori 的脚本格式。
package session

import "kizuna/enginego/brand/minori/probe"

// FindGameDir 解析传给 Open 的目录。
//
// 游戏库会把用户选中的目录原样传来；Minori 的数据根就是含 scr.paz 的那层。
// 识别规则集中在 probe，session 不另写一份文件名判断。
func FindGameDir(directory string) (string, bool) {
	return probe.DataDir(directory)
}
