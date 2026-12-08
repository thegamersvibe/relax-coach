package main

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// raidRunPrepClass is fights.Params.PrepClassFor: the same prep match the page
// builder makes for a run (raidPrep over the run's final fights and their
// index clock offsets), so the class that settles measured roles and the night
// vote is the class the page publishes. A prep error leaves no prep class; the
// page reports that error itself.
func raidRunPrepClass(save []byte, c cfg.Config) func(fights.Run) func(string) string {
	return func(r fights.Run) func(string) string {
		prep, err := raidPrep(save, r.Fights, func(i int) (int8, bool) { return r.Details[i].OffsetH, true })
		if err != nil {
			return nil
		}
		return raidPrepClass(prep.Matched, c)
	}
}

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
