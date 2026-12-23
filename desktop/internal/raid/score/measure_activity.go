package score

import (
	"math/big"
	"slices"
	"sort"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Only completed casts supply intervals. A failed cast is private to the
// logger, so it never supplies activity. RANGE events supply none either:
// shots already have CastSuccess lines (PHASE1-BRIEF, shots in active time).
func activeTime(v *playerView, events []model.Event, c cfg.Config) (int64, bool) {
	union, known := activeSpans(v, events, c)
	if !known {
		return 0, false
	}
	total := int64(0)
	for _, s := range union {
		for _, a := range v.alive {
			total += max(int64(0), min(s.end, a.end)-max(s.start, a.start))
		}
	}
	return total, true
}

// activeSpans is the union of own cast and swing intervals (not clipped).
func activeSpans(v *playerView, events []model.Event, c cfg.Config) ([]interval, bool) {
	if c.Scoring.GCDMs == nil || c.Scoring.GCDEnergyMs == nil {
		return nil, false
	}
	var spans []interval
	starts := map[int64]int64{}
	channels := channelHolds{}
	for _, e := range events {
		if e.Dst.ID == v.actor.ID && e.IsDeath() {
			channels.died(e.TimeMs)
		}
		if e.Src.ID != v.actor.ID {
			continue
		} // Pet uptime is a phase-two measure.
		switch e.Kind {
		case model.CastStart:
			starts[e.SpellID] = e.TimeMs
		case model.CastFailed:
			delete(starts, e.SpellID)
		case model.CastSuccess:
			start := e.TimeMs
			if s, ok := starts[e.SpellID]; ok && e.TimeMs-s <= c.Scoring.ActivityCastCapMs {
				start = s
			}
			delete(starts, e.SpellID)
			gcd := *c.Scoring.GCDMs
			if e.PowerType == model.Some(3) {
				gcd = *c.Scoring.GCDEnergyMs
			}
			spans = append(spans, interval{start, e.TimeMs + gcd})
			channels.observe(e, spans, &c)
		case model.AuraApplied, model.AuraRefresh, model.AuraRemoved, model.AuraBroken:
			channels.observe(e, spans, &c)
		case model.Damage, model.Missed:
			if e.Stream == model.SwingLanded || e.Kind == model.Missed && e.SpellID == 0 && e.SpellName == "" && e.Src.ID != e.Dst.ID {
				spans = append(spans, interval{e.TimeMs, e.TimeMs + *c.Scoring.GCDMs})
			}
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	var union []interval
	for _, s := range spans {
		n := len(union)
		if n > 0 && s.start <= union[n-1].end {
			union[n-1].end = max(union[n-1].end, s.end)
		} else {
			union = append(union, s)
		}
	}
	return union, true
}

// A per-source pair. A cast without a target holds its own aura; never
// extend it with copies applied to the recipients of a group heal.
type channelKey struct {
	spell  int64
	target string
}
type channelHolds map[channelKey]channelHold
type channelHold struct {
	active  channelCast
	pending channelCast // unmatched opening: success or aura, in either order
}
type channelCast struct {
	at   int64
	cast int       // one-based span index, zero for none, -1 for an unmatched aura
	died model.Opt // the caster's first death since
}

// Replace, don't add to, the ordinary GCD, but never end before it: a
// channel cut short still spent the global cooldown (COMPILED D17).
// The cast-start cap guards stale starts, not observed aura lifetimes.
func (h channelHold) finish(spans []interval, end int64) {
	if h.active.died.Present {
		end = min(end, h.active.died.V)
	}
	if h.active.cast > 0 {
		spans[h.active.cast-1] = interval{h.active.at, max(spans[h.active.cast-1].end, end)}
	}
}

// died: a death shows no channel's length (scoring 1.12.0). The log writes
// the aura's removal with the death or up to a second after it; that line
// ends the hold, at the death. Without one the hold stays the cast's own
// cooldown, as for any channel with no end in the log.
func (holds channelHolds) died(at int64) {
	for key, h := range holds {
		if h.active.cast <= 0 {
			delete(holds, key)
			continue
		}
		if !h.active.died.Present {
			h.active.died = model.Some(at)
		}
		holds[key] = channelHold{active: h.active}
	}
}

// The opening lines can come in either order (even on refresh); require
// both within one GCD. No matching close means no speculative extension.
func (holds channelHolds) observe(e model.Event, spans []interval, c *cfg.Config) {
	if !slices.Contains(c.ClassSpells.ActivityChannels, e.SpellID) {
		return
	}
	key := channelKey{e.SpellID, e.Dst.ID}
	if e.Kind == model.CastSuccess && key.target == "" {
		key.target = e.Src.ID
	}
	h := holds[key]
	near := e.TimeMs-h.pending.at <= *c.Scoring.GCDMs
	switch e.Kind {
	case model.CastSuccess:
		cast := channelCast{at: e.TimeMs, cast: len(spans)}
		if h.pending.cast < 0 && near {
			holds[key] = channelHold{active: cast}
		} else {
			h.pending = cast
			holds[key] = h
		}
	case model.AuraApplied, model.AuraRefresh:
		// A refresh closes the preceding hold. A fresh application
		// means we lost its removal, not that it lasted until now.
		if e.Kind == model.AuraRefresh {
			h.finish(spans, e.TimeMs)
		}
		if h.pending.cast > 0 && near {
			holds[key] = channelHold{active: h.pending}
		} else {
			holds[key] = channelHold{pending: channelCast{at: e.TimeMs, cast: -1}}
		}
	case model.AuraRemoved, model.AuraBroken:
		h.finish(spans, e.TimeMs)
		// A new success can precede the previous aura's removal in
		// the same log batch. It still needs its own application.
		if h.active.cast > 0 && h.pending.cast > 0 && near {
			holds[key] = channelHold{pending: h.pending}
		} else {
			delete(holds, key)
		}
	}
}

// activity is the activity part: against the public middle of the same spec on
// the same boss where there is one (specActivity), else the role median here.
func activity(f model.Fight, v *playerView, all map[string]*playerView, c cfg.Config, warcraftLogs, raid bool) partResult {
	p := activityAgainst(f, v, all, c, warcraftLogs, raid)
	// A healer's own death may not ease his comparison with our other healers
	// (scoring 1.12.0): without him they have one patient less, so their need
	// shrinks or falls short. The lower score of the two comparisons stands.
	if others := asIfHeLived(f, v, all, c); others != nil {
		if q := activityAgainst(f, v, others, c, warcraftLogs, raid); q.Tenths.Present && (!p.Tenths.Present || div(q.weighted, q.measured).Cmp(div(p.weighted, p.measured)) < 0) {
			return q
		}
	}
	return p
}

// activityAgainst is v's activity with all as the players he is compared with.
func activityAgainst(f model.Fight, v *playerView, all map[string]*playerView, c cfg.Config, warcraftLogs, raid bool) partResult {
	today := roleActivity(v, all, c, raid)
	p, ok := specActivity(f, v, all, c, warcraftLogs, raid)
	if !ok {
		return today
	}
	// What he did stays as measured; only what it is compared with differs.
	for _, key := range []string{"active_ms", "alive_ms", "fight_ms", "need_ms", "need_active_ms", "forced_idle_ms"} {
		if n, ok := today.Evidence.Counts[key]; ok {
			p.Evidence.Counts[key] = n
		}
	}
	return p
}

func roleActivity(v *playerView, all map[string]*playerView, c cfg.Config, raid bool) partResult {
	if needAware(v, c) {
		return healerActivity(v, all, c, raid)
	}
	counts := map[string]int64{"active_ms": v.activeMs, "alive_ms": v.aliveMs, "fight_ms": v.fightMs}
	value, n, base := roleRatio(v, all, func(p *playerView) *big.Rat {
		if !p.activityKnown {
			return nil
		}
		// Whole pull (scoring 1.8.0): active time (clipped to time alive)
		// per millisecond of the fight, so time dead counts as idle.
		return div(integer(p.activeMs), integer(p.fightMs))
	}, c)
	counts["baseline_players"] = int64(n)
	if base != nil {
		counts["baseline_active_num"] = base.Num().Int64()
		counts["baseline_active_den"] = base.Denom().Int64()
	}
	p := makePart("activity", []measure{{"active_time", value}}, c.Scoring.MeasureWeights["activity"], counts, c)
	if p.Tenths.Present {
		p.Baseline = "role"
		p.Provisional = n < c.Scoring.Confidence.MinBaselinePlayers
	}
	return withoutPeer(p, v, all, raid)
}
