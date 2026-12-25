package score

import (
	"math"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

type interval struct{ start, end int64 }
type playerView struct {
	actor                                 model.Actor
	role                                  string
	alive                                 []interval
	aliveMs, damage, activeMs, lowHealing int64
	// addDamage: damage to the encounter's listed adds, in full; damage holds
	// the boss alone. addWeight is nil on a pull without a list.
	addDamage int64
	addWeight *big.Rat
	// answered healing (scoring 1.10.5, answeredHealing): heals that
	// answered a roster target's damage debt, consumed absorbs he cast, and
	// the part of the heals that answered his own debt.
	answered, answeredAbsorb, selfAnswered int64
	// fightMs is the whole pull (scoring 1.8.0): output and activity rates
	// divide by it, never by time alive, so time dead counts as zero.
	fightMs       int64
	activityKnown bool
	uncalibrated  bool
	observed      bool
	// engaged: an active own action inside the pull (scoring 1.8.0 E4); see
	// activeAction. Source presence alone (an aura falling off, a resource
	// tick) is observed, not engaged.
	engaged bool
	// allDamage: his damage to every unfriendly creature, for the Output guard
	// (scoring 1.14.0).
	allDamage int64
	// offTank: a player flagged off-tank on this raid boss pull (1.9.11 R2).
	// His output and activity are not scored here, so he is no peer
	// for anyone else's role median either.
	offTank bool
	// mana: a healer's need, dry and recovery read (scoring 1.10.5
	// section 13); nil for other roles or with every mana signal off.
	mana *healerMana
}

func duration(f model.Fight) model.Opt {
	if f.Boss {
		return f.DurationMs
	}
	return model.Some(max(int64(0), f.EndMs-f.StartMs))
}
func ordered(events []model.Event) []model.Event {
	out := append([]model.Event(nil), events...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].TimeMs < out[j].TimeMs })
	return out
}
func owner(f model.Fight, id string) string {
	if o := f.Owners[id]; o != "" {
		return o
	}
	return id
}
func effective(amount, excess model.Opt) int64 {
	if !amount.Present {
		return 0
	}
	v := max(int64(0), amount.V)
	if excess.Present {
		v = max(int64(0), v-max(int64(0), excess.V))
	}
	return v
}

func addDamage(sum *int64, e model.Event) {
	if e.Kind == model.Absorb {
		*sum += effective(e.Amount, model.Opt{})
	} else {
		*sum += effective(e.Amount, e.Overkill)
	}
	// Both operands are nonnegative, so a negative sum means overflow.
	if *sum < 0 {
		*sum = math.MaxInt64
	}
}

// worth is what his damage counts in our own comparison: boss damage in full
// plus listed adds at their weight, exact.
func (v *playerView) worth() *big.Rat {
	if v.addWeight == nil {
		return integer(v.damage)
	}
	return add(integer(v.damage), mul(integer(v.addDamage), v.addWeight))
}

func (v *playerView) addCounts(counts map[string]int64) {
	if v.addWeight != nil {
		counts["add_damage"] = v.addDamage
		counts["add_weight_num"], counts["add_weight_den"] = v.addWeight.Num().Int64(), v.addWeight.Denom().Int64()
	}
}

// listedAdd reports a hit on a unit of the encounter's target_rule. The log
// names the player held by a bubble, tomb or bramble as its owner, so only the
// NPC id and the friendly flag decide, never ownership.
func listedAdd(units []cfg.CreatureSelector, e model.Event) bool {
	p := strings.Split(e.Dst.ID, "-")
	if e.Kind != model.Damage || e.Dst.Flags&0x10 != 0 || len(p) < 6 || p[0] != "Creature" && p[0] != "Vehicle" {
		return false
	}
	npc, err := strconv.ParseInt(p[5], 10, 64)
	return err == nil && slices.ContainsFunc(units, func(u cfg.CreatureSelector) bool { return u.Matches(npc) })
}

func views(f model.Fight, c cfg.Config) map[string]*playerView {
	out := map[string]*playerView{}
	d := duration(f)
	end := f.StartMs + max(int64(0), d.V)
	for _, p := range f.Players {
		profile, known := c.Profile(f.Specs[p.ID])
		out[p.ID] = &playerView{actor: p, role: f.Roles[p.ID], uncalibrated: known && profile.Uncalibrated, fightMs: max(int64(0), d.V)}
	}
	events := ordered(f.Events)
	revive := cfg.Revivals(events) // alive again at the effective revival, not the raw RESURRECT line
	for id, v := range out {
		// Incoming damage/healing and target health alone are not own actions.
		for _, e := range events {
			if e.TimeMs >= f.StartMs && e.TimeMs <= end && (owner(f, e.Src.ID) == id || owner(f, e.Caster.ID) == id) {
				v.observed = true
				if owner(f, e.Src.ID) == id && activeAction(e) {
					v.engaged = true
					break
				}
			}
		}
		live, since := true, f.StartMs
		for i, e := range events {
			if e.TimeMs < f.StartMs {
				continue
			}
			at := min(end, e.TimeMs)
			if e.Dst.ID == id && e.IsDeath() && live {
				v.alive = append(v.alive, interval{since, at})
				live = false
			}
			// Alive again at the effective revival or (scoring 1.10.4)
			// at the first line proving life, with or without a
			// RESURRECT line.
			if !live && (slices.Contains(revive[i], id) || provesLife(e, id)) {
				since = at
				live = true
			}
		}
		if live {
			v.alive = append(v.alive, interval{since, end})
		}
		for _, s := range v.alive {
			v.aliveMs += max(int64(0), s.end-s.start)
		}
		v.activeMs, v.activityKnown = activeTime(v, events, c)
	}
	var adds []cfg.CreatureSelector
	if f.Boss {
		adds = c.OutputTargets(f.EncounterID).Units
	}
	if len(adds) != 0 {
		for _, v := range out {
			v.addWeight = decimal(*c.Scoring.AddDamageWeight) // the loader requires it with a list
		}
	}
	bosses := map[string]bool{}
	for _, id := range f.BossUnits {
		bosses[id] = true
	}
	for _, e := range events {
		// Retained events may extend beyond the server clock. Use the
		// same inclusive interval as observation and the role rate.
		if e.TimeMs < f.StartMs || e.TimeMs > end {
			continue
		}
		// SPELL_ABSORBED names the attacker as Src. Its amount also appears
		// on a partial hit or a full miss (and sometimes a zero landed
		// swing); never add those absorbed fields a second time.
		barrier := f.Boss && e.Kind == model.Absorb
		if !barrier && (e.Kind != model.Damage || e.Stream == model.SwingSource) {
			continue
		}
		v := out[owner(f, e.Src.ID)]
		if v == nil {
			continue
		}
		// On a boss pull a Vehicle- is an enemy like any other (scoring 1.14.0).
		unfriendly := (strings.HasPrefix(e.Dst.ID, "Creature-") || f.Boss && strings.HasPrefix(e.Dst.ID, "Vehicle-")) && e.Dst.Flags&0x10 == 0
		target := bosses[e.Dst.ID]
		if !f.Boss {
			target = unfriendly && f.Owners[e.Dst.ID] == ""
		}
		if target {
			addDamage(&v.damage, e)
		} else if listedAdd(adds, e) {
			addDamage(&v.addDamage, e)
			target = true // in allDamage too
		}
		if target || unfriendly {
			addDamage(&v.allDamage, e)
		}
	}
	lowHealthHealing(f, out, c)
	answeredHealing(f, out, c)
	return out
}

// provesLife reports a line showing player id alive after a death (scoring
// 1.10.4): its advanced block describes him above 0 HP (his own cast or
// swing, or a hit or heal he takes). A line of his without his own sample
// proves nothing: a dead player's procs and bleeds still log him as the
// source. Only the score view's life (activity, alive_ms) reads it; the
// corpse state of the death rules stays on cfg.Revivals.
func provesLife(e model.Event, id string) bool {
	return e.InfoUnit == id && e.HP.Present && e.HP.V > 0
}

// activeAction reports an event that is the source doing something in the
// pull: a cast, an attack (landed or missed), a direct heal, an interrupt or
// a dispel. Aura changes, resource ticks and periodic ticks of something cast
// earlier are not.
func activeAction(e model.Event) bool {
	switch e.Kind {
	case model.CastStart, model.CastSuccess, model.Interrupt, model.Dispel:
		return true
	case model.Damage, model.Heal, model.Missed:
		// A periodic tick (a DoT or HoT landing or missing) needs no action
		// inside the pull.
		return !e.Periodic
	}
	return false
}
