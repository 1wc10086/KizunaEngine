// Package session 把 Kaguya 引擎接成 Kizuna 的 core.Engine。
//
// 品牌逻辑（VM、图层、文字、存档）在本包和 vm/gfx/format 子包；Flutter 只
// 通过 capi 协议拿帧、文字和音频事件，不需要知道 Kaguya 的任何格式。
package session

import "kizuna/enginego/brand/kaguya/format"

func FindGameDir(directory string) (string, bool) {
	return format.FindGameDir(directory)
}
