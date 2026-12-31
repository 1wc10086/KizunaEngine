// 品牌注册：把 UK2 接入统一的 core.Brand 注册表。
package session

import "kizuna/enginego/core"

type brand struct{}

func init() { core.Register(brand{}) }

// ID 是协议里的稳定英文标识（Flutter 的 brandLabel 用 l10n 映射成显示名）。
func (brand) ID() string { return "uk2" }

func (brand) Name() string { return "UK2" }

// Detect 判断目录是否是一部 UK2 作品：UK2.CFG 是排他锚点。
// 支持发行包的外层目录（数据在 setupdata/gamedata 或一级子目录）。
func (brand) Detect(dir string) bool {
	_, ok := FindGameDir(dir)
	return ok
}

func (brand) New() core.Engine { return New() }
