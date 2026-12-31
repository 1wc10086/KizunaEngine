package session

import (
	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/core"
)

type brand struct{}

func init() { core.Register(brand{}) }

// ID is the stable protocol identifier (Flutter maps it to a display name).
func (brand) ID() string { return "reallive" }

// Name is the engine name shown in the library.
func (brand) Name() string { return "RealLive" }

// Detect accepts a directory when Gameexe.ini and a RealLive SEEN.TXT (or
// loose SEEN####.TXT) are present. AVG32 shares the file names but not the
// scenario header, so the probe checks the header.
func (brand) Detect(dir string) bool {
	_, ok := format.FindGameDir(dir)
	return ok
}

func (brand) New() core.Engine { return New() }
