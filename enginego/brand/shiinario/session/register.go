// Package session adapts the ShiinaRio runtime to the shared engine bridge.
// Detection stays shallow: RIO.INI and a WARC archive are authoritative markers,
// while opening performs scheme and archive validation before any script is run.
package session

import (
	"kizuna/enginego/brand/shiinario/archive"
	"kizuna/enginego/brand/shiinario/game"
	"kizuna/enginego/core"
	"kizuna/enginego/library"
)

type brand struct{}

func init() { core.Register(brand{}) }

func (brand) ID() string   { return "shiinario" }
func (brand) Name() string { return "ShiinaRio" }
func (brand) Detect(dir string) bool {
	dataRoot, ok := library.FindShiinaRioDataDirectory(dir)
	if !ok {
		return false
	}
	// Any-WAR, not first-WAR: the first .WAR by name may be a stray renamed
	// file while a real archive sits beside it. IsWarc only reads the 8-byte
	// signature, so checking the eight smallest archives (cheapest first) is
	// bounded and still shallow.
	for _, archivePath := range game.FindArchives(dataRoot, 8) {
		if archive.IsWarc(archivePath) {
			return true
		}
	}
	return false
}
func (brand) New() core.Engine { return New() }
