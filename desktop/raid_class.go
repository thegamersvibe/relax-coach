package main

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Reports have already passed the prep reader's night window and whole-name
// matching. Prefer the newest readable class; conflicting simultaneous reports
// are not an authority. Unreadable reports do not erase readable evidence.
func raidPrepClass(matched map[string][]model.PrepReport, c cfg.Config) func(string) string {
	classes := map[string]string{}
	for name, reports := range matched {
		var newest int64
		found := false
		for _, r := range reports {
			if len(c.SpecIDs.Classes[r.Class]) == 0 {
				continue
			}
			if !found || r.Stamped > newest {
				classes[name], newest, found = r.Class, r.Stamped, true
			} else if r.Stamped == newest && classes[name] != r.Class {
				classes[name] = ""
			}
		}
	}
	return func(name string) string { return classes[name] }
}
