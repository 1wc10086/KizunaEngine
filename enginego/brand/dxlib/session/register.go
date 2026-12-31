package session

import (
	"kizuna/enginego/brand/dxlib/resource"
	"kizuna/enginego/core"
)

type brand struct{}

func init() { core.Register(brand{}) }

func (brand) ID() string   { return "dxlib" }
func (brand) Name() string { return "DxLib / Lune ADV" }
func (brand) Detect(dir string) bool {
	return resource.IsGameDir(dir)
}
func (brand) New() core.Engine { return New() }
