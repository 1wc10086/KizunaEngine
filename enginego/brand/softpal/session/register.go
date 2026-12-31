package session

import (
	"kizuna/enginego/brand/softpal/format"
	"kizuna/enginego/core"
)

// brand registers SoftPAL with the Kizuna brand registry. It lives in the
// session package because cmd/engine only blank-imports drivers, which
// imports every brand's session.
type brand struct{}

func init() { core.Register(brand{}) }

func (brand) ID() string   { return "softpal" }
func (brand) Name() string { return "SoftPAL" }

func (brand) Detect(dir string) bool {
	_, found := format.FindGameRoot(dir)
	return found
}

func (brand) New() core.Engine { return New() }
