package session

import (
	"kizuna/enginego/brand/marble/resource"
	"kizuna/enginego/core"
)

type brand struct{}

func init() { core.Register(brand{}) }

func (brand) ID() string   { return "marble" }
func (brand) Name() string { return "Marble Engine" }
func (brand) Detect(dir string) bool {
	return resource.FindGameDir(dir) != ""
}
func (brand) New() core.Engine { return New() }
