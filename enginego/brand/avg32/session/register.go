// 品牌注册:把 AVG32 接入统一的 core.Brand 注册表。
package session

import (
	"kizuna/enginego/brand/avg32/runtime"
	"kizuna/enginego/core"
)

type brand struct{}

func init() { core.Register(brand{}) }

// ID 是协议里的稳定英文标识(Flutter 的 brandLabel 用 l10n 映射成显示名)。
func (brand) ID() string { return "avg32" }

func (brand) Name() string { return "AVG32" }

// Detect 按配置和剧本文件头识别 AVG32，支持发行包的外层目录。
func (brand) Detect(dir string) bool {
	_, ok := runtime.FindGameDir(dir)
	return ok
}

func (brand) New() core.Engine { return New() }
