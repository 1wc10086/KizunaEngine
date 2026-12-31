// Package session adapts the ONScripter runtime to Kizuna's engine bridge.
//
// 这一层只做三件事：识别 ONScripter 游戏、把宿主 wire 调用翻译成
// runtime 的输入事件、把 runtime 的输出（帧/文字/音频/影片）转成 core 契约。
// 引擎逻辑本身全部在 brand/onscripter/runtime。
package session

import (
	"kizuna/enginego/brand/onscripter/layout"
	"kizuna/enginego/core"
)

type brand struct{}

func init() { core.Register(brand{}) }

func (brand) ID() string   { return "onscripter" }
func (brand) Name() string { return "ONScripter" }

func (brand) Detect(dir string) bool {
	return layout.FindScript(dir) != ""
}

func (brand) New() core.Engine { return New() }
