package cfg

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

// Monotonic reports that no line of the fight's log order is stamped earlier
// than the line before it (equal stamps are valid). Death (which declines
// every rule of such a fight) and score (whose avoidable measure is then
// unmeasured) both read it, so the two paths refuse the same fights: per-hit
// admission reads time differences (reaction, exempt and lock windows,
// grace) that a backward step makes meaningless.
func Monotonic(events []model.Event) bool {
	for i := 1; i < len(events); i++ {
		if events[i].TimeMs < events[i-1].TimeMs {
			return false
		}
	}
	return true
}

// Revivals returns, per event index, the players who come alive at that
// line. A Resurrect line revives its target, unless his next health sample
// (an advanced block of his with HP, before his next death or resurrection)
// reads 0: the resurrection is contradicted, and he comes alive only at the
// first later sample with positive HP (none: he stays dead). Events are read
// in the given order; score (aggro) and death (lost boss) both read it, so
// the two agree on whether a tank was up.
func Revivals(events []model.Event) map[int][]string {
	out := map[int][]string{}
	for i, e := range events {
		if e.Kind != model.Resurrect || e.Dst.ID == "" {
			continue
		}
		id, at, zero := e.Dst.ID, -1, false
		for j := i + 1; j < len(events); j++ {
			x := events[j]
			if x.Dst.ID == id && (x.IsDeath() || x.Kind == model.Resurrect) {
				break
			}
			if x.InfoUnit != id || !x.HP.Present {
				continue
			}
			if x.HP.V > 0 {
				at = j
				break
			}
			zero = true
		}
		switch {
		case !zero:
			out[i] = append(out[i], id)
		case at >= 0:
			out[at] = append(out[at], id)
		}
	}
	return out
}

// Corpses returns, per event index, whether the line's target (Dst) is a
// corpse there: he died on an earlier line and Revivals has not revived him
// on an earlier line or on this one. A resurrection his next sample
// contradicts and that is never accepted does not revive him, so the corpse
// runs to his next death or the end of the events. The value says whether a
// RESURRECT line names him before that corpse ends; a corpse with none is
// still listed (false), because the log may omit a self-resurrection and a
// reader may keep its plain reading there. Avoidable hits and carrier hits
// both read it, so the two agree on who is dead.
func Corpses(events []model.Event) map[int]bool {
	out := map[int]bool{}
	revive := Revivals(events)
	type corpse struct {
		lines []int
		rez   bool
	}
	open := map[string]*corpse{} // player -> his corpse, not revived yet
	end := func(id string) {
		for _, j := range open[id].lines {
			out[j] = open[id].rez
		}
		delete(open, id)
	}
	for i, e := range events {
		for _, id := range revive[i] {
			if open[id] != nil {
				open[id].rez = true // Revivals revives only at a resurrection
				end(id)
			}
		}
		id := e.Dst.ID
		if id == "" {
			continue
		}
		if c := open[id]; c != nil {
			c.lines = append(c.lines, i)
			if e.Kind == model.Resurrect {
				c.rez = true
			}
		}
		if e.IsDeath() {
			if open[id] != nil {
				end(id)
			}
			open[id] = &corpse{}
		}
	}
	for id := range open {
		end(id)
	}
	return out
}
