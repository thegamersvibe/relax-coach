package cfg

import (
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// WipeCall is the time of the death that calls the wipe (Death.WipeDeadShare
// of the fight's players dead, or every tank or every healer dead, as
// configured), absent when none does. Death (after-wipe deaths) and score
// (no avoidable charge after the call) both read it, so the two paths share
// one culpability cutoff. Events are read in the given (log) order. A dead
// player counts as alive again where cfg.Revivals revives him, not at the
// raw RESURRECT line: a resurrection his next health sample contradicts and
// that is never accepted leaves him dead. A priest counts as dead at his death
// line, not at the killing hit: his spirit still heals, so the raid has not
// lost him yet.
func WipeCall(f model.Fight, p Death) model.Opt {
	players := map[string]bool{}
	var ids []string
	for _, a := range f.Players {
		if strings.HasPrefix(a.ID, "Player-") && !players[a.ID] {
			players[a.ID] = true
			ids = append(ids, a.ID)
		}
	}
	dead := map[string]bool{}
	allRoleDead := func(role string) bool {
		count := 0
		for _, id := range ids {
			if f.Roles[id] != role {
				continue
			}
			count++
			if !dead[id] {
				return false
			}
		}
		return count > 0
	}
	revive := Revivals(f.Events) // a resurrection his next sample contradicts waits for a positive one
	for i, e := range f.Events {
		for _, id := range revive[i] {
			delete(dead, id)
		}
		if !players[e.Dst.ID] {
			continue
		}
		if !e.IsDeath() {
			continue
		}
		dead[e.Dst.ID] = true
		if p.WipeDeadShare > 0 && float64(len(dead))/float64(len(ids)) >= p.WipeDeadShare || p.WipeAllTanksDead && allRoleDead("tank") || p.WipeAllHealersDead && allRoleDead("healer") {
			return model.Some(e.TimeMs)
		}
	}
	return model.Opt{}
}
