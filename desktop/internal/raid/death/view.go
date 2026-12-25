package death

import (
	"slices"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

type fightView struct {
	f         model.Fight
	events    []model.Event
	players   map[string]model.Actor
	ids       []string
	timelines map[string][]model.Event
	// clock: no backward timestamp step anywhere in log order (cfg.Monotonic,
	// the score's check too: every adjacent pair, equal stamps valid;
	// irrelevant events must not hide a clock step).
	clock  bool
	revive map[int][]string // cfg.Revivals: who comes alive at each log line
	corpse map[int]bool     // cfg.CorpseHits: lines on a corpse, left out of avoidable attribution
	spirit map[int]int      // cfg.PriestDeaths: a priest's late death line -> the hit that killed him
	open   map[int]bool     // cfg.PriestDeaths: killing hits with no death line, each a death itself
	life   map[string][]lifeTurn
}

// lifeTurn is one of a player's transitions in log order: his death line
// (dead) or his revival (v.revive, cfg.Revivals), at that line's timestamp.
type lifeTurn struct {
	at    int64
	alive bool
}

func newView(f model.Fight) *fightView {
	v := &fightView{f: f, events: append([]model.Event(nil), f.Events...), players: map[string]model.Actor{}, timelines: map[string][]model.Event{}}
	// Fight.Events is log order. Positions must never be timestamp-sorted.
	v.clock = cfg.Monotonic(v.events)
	v.revive = cfg.Revivals(v.events)
	v.corpse = cfg.CorpseHits(v.events)
	v.spirit, v.open = cfg.PriestDeaths(f)
	// Each player's deaths and revivals, indexed once: fightView.alive is
	// asked per player per raid-wide candidate.
	v.life = map[string][]lifeTurn{}
	for i, e := range v.events {
		if e.Dst.ID != "" && e.IsDeath() {
			v.life[e.Dst.ID] = append(v.life[e.Dst.ID], lifeTurn{at: e.TimeMs})
		}
		for _, id := range v.revive[i] {
			v.life[id] = append(v.life[id], lifeTurn{at: e.TimeMs, alive: true})
		}
	}
	for _, p := range f.Players {
		if !strings.HasPrefix(p.ID, "Player-") {
			continue
		}
		if _, exists := v.players[p.ID]; !exists {
			v.ids = append(v.ids, p.ID)
		}
		v.players[p.ID] = p
	}
	// Owners are emitted in roster order, not randomized map iteration order.
	for _, e := range v.events {
		if _, ok := v.players[e.Dst.ID]; ok {
			v.timelines[e.Dst.ID] = append(v.timelines[e.Dst.ID], e)
		}
		if _, ok := v.players[e.InfoUnit]; ok && e.InfoUnit != e.Dst.ID {
			v.timelines[e.InfoUnit] = append(v.timelines[e.InfoUnit], e)
		}
	}
	return v
}

// died returns the log line at which death line i is judged: the line itself,
// or for a priest who became a spirit the hit that killed him. ok is false
// for the second line of one death (cfg.PriestDeaths) and for every line that
// is no death.
func (v *fightView) died(i int) (at int, ok bool) {
	if !v.events[i].IsDeath() {
		return i, v.open[i]
	}
	if j, late := v.spirit[i]; late {
		return j, j >= 0
	}
	return i, true
}

// deathWindow is bounded by event identity, not just its millisecond. A
// preceding real death cuts the life even when no resurrection was logged.
func (v *fightView) deathWindow(id string, from int64, end int) (int, []model.Event) {
	start := 0
	for i := end - 1; i >= 0; i-- {
		if v.events[i].Dst.ID == id && (v.events[i].IsDeath() || v.open[i]) {
			start = i + 1
			break
		}
	}
	// Locate the first in-range line only after the previous death line.
	// Retain the positional span through this death, even across clock steps.
	for start < end && v.events[start].TimeMs < from {
		start++
	}
	var window []model.Event
	for _, e := range v.events[start : end+1] {
		if e.Dst.ID == id || e.InfoUnit == id {
			window = append(window, e)
		}
	}
	return start, window
}

// alive observes transitions at or before a time: a death line ends a life,
// and he is alive again where cfg.Revivals revives him (v.revive), not at the
// raw RESURRECT line.
func (v *fightView) alive(id string, at int64) bool {
	alive := true
	for _, t := range v.life[id] {
		if t.at <= at {
			alive = t.alive
		}
	}
	return alive
}

// aliveBefore observes transitions only before a particular log line. A
// resurrection his next health sample contradicts (0 HP) revives him only at
// his first positive sample after it (cfg.Revivals, as the score's aggro).
func (v *fightView) aliveBefore(id string, before int) bool {
	alive := true
	for i, e := range v.events[:before] {
		if e.Dst.ID == id && e.IsDeath() {
			alive = false
		}
		if slices.Contains(v.revive[i], id) {
			alive = true
		}
	}
	return alive
}

// alive is fightView.alive over the lines up to this death (cfg.Revivals).
func (c *context) alive(id string, at int64) bool {
	alive := true
	for i, e := range c.view.events[:c.end+1] {
		if e.TimeMs > at {
			continue
		}
		if e.Dst.ID == id && e.IsDeath() {
			alive = false
		}
		if slices.Contains(c.view.revive[i], id) {
			alive = true
		}
	}
	return alive
}
func (c *context) aliveThroughout(id string, from, to int64) bool {
	if !c.alive(id, from) {
		return false
	}
	for _, e := range c.view.events[:c.end+1] {
		if e.TimeMs >= from && e.TimeMs <= to && e.Dst.ID == id && e.IsDeath() {
			return false
		}
	}
	return true
}
func damage(e model.Event) bool { return e.Kind == model.Damage && e.Stream != model.SwingSource }
func nonnegative(o model.Opt) int64 {
	if !o.Present {
		return 0
	}
	return max(int64(0), o.V)
}
func effective(e model.Event) int64 {
	over := e.Overkill
	if e.Kind == model.Heal {
		over = e.Overheal
	}
	return max(int64(0), nonnegative(e.Amount)-nonnegative(over))
}
