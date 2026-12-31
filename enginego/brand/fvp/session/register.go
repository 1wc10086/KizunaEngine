package session

import (
	"kizuna/enginego/brand/fvp/layout"
	"kizuna/enginego/core"
)

type brand struct{}

func init() { core.Register(brand{}) }

func (brand) ID() string   { return "fvp" }
func (brand) Name() string { return "FVP" }

func (brand) Detect(dir string) bool {
	_, ok := layout.Find(dir)
	return ok
}

func (brand) New() core.Engine { return New() }
