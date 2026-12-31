package session

import (
	"kizuna/enginego/brand/kaguya/classic"
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gamesys"
	"kizuna/enginego/core"
)

type brand struct{}

func init() { core.Register(brand{}) }

// ID 是协议里的稳定标识；Flutter 侧按品牌区分行为时只认这个串。
func (brand) ID() string { return "kaguya" }

// Name 是游戏库显示名。Atelier Kaguya 是原厂，Kaguya 是引擎名。
func (brand) Name() string { return "Kaguya" }

// Detect shares the installation probe used by the game library.
func (brand) Detect(dir string) bool {
	_, ok := FindGameDir(dir)
	return ok
}

func (brand) New() core.Engine { return New() }

func (brand) NewForDirectory(dir string) core.Engine {
	if root, ok := format.FindGameDir(dir); ok {
		if format.LegacyScriptPath(root) != "" {
			return &gamesys.Session{}
		}
		if format.ClassicScriptPath(root) != "" {
			return &classic.Session{}
		}
	}
	return New()
}
