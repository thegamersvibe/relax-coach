package main

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

// The app's raid rules are compiled in (see package raidrules); one load per process.
var raidConfig = raidrules.Config

// raidEnchantRules is the gear lane's enchant check, from the same compiled-in
// rules the score uses. Rules that do not load mark nothing; the page read
// reports that failure itself.
func raidEnchantRules() cfg.EnchantRules {
	c, err := raidConfig()
	if err != nil {
		return cfg.EnchantRules{}
	}
	return c.EnchantRules()
}

// The auras lane's writer is built from the embedded consumable and raid-buff
// lists (display only; nothing in prep or scoring reads them).
var raidAuras = raidrules.Auras
