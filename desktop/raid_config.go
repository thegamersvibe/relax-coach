package main

import "github.com/thegamersvibe/relax-coach/desktop/raidrules"

// The app's raid rules are compiled in (see package raidrules); one load per process.
var raidConfig = raidrules.Config

// The auras lane's writer is built from the embedded consumable and raid-buff
// lists (display only; nothing in prep or scoring reads them).
var raidAuras = raidrules.Auras
