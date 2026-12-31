package session

import (
	"kizuna/enginego/brand/minori/probe"
	"kizuna/enginego/core"
)

type brand struct{}

func init() { core.Register(brand{}) }

// ID 是协议里的稳定标识。
func (brand) ID() string { return "minori" }

// Name 是游戏库显示名。
func (brand) Name() string { return "Minori" }

// Detect 只做目录结构判断；PAZ 头与密钥在 Open 时验证。
func (brand) Detect(dir string) bool {
	_, ok := probe.DataDir(dir)
	return ok
}

func (brand) New() core.Engine { return New() }
