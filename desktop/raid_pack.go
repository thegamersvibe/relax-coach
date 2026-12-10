package main

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
)

// Optional payload lanes register here at composition time. Neither transport
// nor queue code knows their kinds. This release registers gear, positions and
// auras. The events lane is not registered.
var raidBrowseExtras browse.Registry

func init() { registerRaidBrowseExtras() }

// registerRaidBrowseExtras registers the release's pack extras on an empty
// registry. The auras writer reads the embedded lists, which the raidrules
// tests load, and Register refuses only a nil, unknown or repeated kind, so a
// failure here is a programming error and stops the app at start.
func registerRaidBrowseExtras() {
	auras, err := raidAuras()
	if err != nil {
		panic(err)
	}
	for _, x := range []browse.Extra{browse.GearExtra{Enchants: raidEnchantRules}, browse.Positions{}, auras} {
		if err := raidBrowseExtras.Register(x); err != nil {
			panic(err)
		}
	}
}
