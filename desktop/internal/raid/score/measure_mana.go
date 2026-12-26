package score

import (
	"cmp"
	"maps"
	"math/big"
	"slices"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Scoring 1.10.5 section 13: mana management on healer rows.
//
// Need time: a roster player alive, within death.heal_range_yd of the healer
// (unknown positions count as in range) and at or below 90% health by his
// last advanced sample. Dry: own mana at or below healer.mana_dry_fraction of
// his maximum by his last sample. Forced idle: dry while every mana recovery
// (healer-support.json mana_recovery) is on cooldown.

// healerMana is one healer's pull, read once per fight (manaViews).
type healerMana struct {
	// hpKnown: a roster health sample in the pull. Without one need time is
	// unknown (not zero) and Activity stays the 1.10.4 measure.
	hpKnown                        bool
	needMs, needActiveMs, forcedMs int64
	episodes                       []interval
	// samples: own mana samples in the pull; minPct and lastPct their
	// lowest and last share of his maximum, in whole percent.
	samples         bool
	minPct, lastPct int64
	uses            map[string][]int64 // recovery id -> own uses
	// healed and overheal: own heal events, raw amount and overheal.
	healed, overheal int64
	// harm: roster deaths and damage on in-range roster players, the
	// "it mattered" times of wasted mana (13.4).
	harm []int64
}

const (
	manaCapacity    = "capacity"
	manaDryRecovery = "dry_recovery"
	manaWasted      = "wasted_mana"
)

func manaOff(c cfg.Config, signal string) bool {
	return slices.Contains(c.Scoring.Healer.ManaOff, signal)
}

// manaAllOff: every mana signal switched off (hosted "mana": {"enabled":
// false}); the healer row is then the sections 2-5 row exactly (MN10).
func manaAllOff(c cfg.Config) bool {
	return manaOff(c, manaCapacity) && manaOff(c, manaDryRecovery) && manaOff(c, manaWasted)
}

func manaViews(f model.Fight, all map[string]*playerView, c cfg.Config) {
	if manaAllOff(c) {
		return
	}
	var events []model.Event
	for _, v := range all {
		if v.role != "healer" {
			continue
		}
		if events == nil {
			events = ordered(f.Events)
		}
		v.mana = readHealerMana(f, events, v, all, c)
	}
}

// asIfHeLived is all with the other healers' need read as if healer v had not
// died, once for each of his deaths: as if he had lived through all of them,
// from his second on, and so on, so that no further death can ease his
// comparison (scoring 1.14.0). It is empty when he did not die or is not
// judged over need time. The killing hit's 0 health goes with the death, or
// his corpse would be their patient to the end of the pull. So does his
// spirit's health, or it would heal his wound (cfg.SpiritHealth). A wound from
// before it stays: without the death he would have had it too.
func asIfHeLived(f model.Fight, v *playerView, all map[string]*playerView, c cfg.Config) (outs []map[string]*playerView) {
	if !needAware(v, c) {
		return nil
	}
	inOrder := f
	inOrder.Events = ordered(f.Events)
	late, open := cfg.PriestDeaths(inOrder)
	spirit := cfg.SpiritHealth(inOrder, v.actor.ID)
	mine := func(i int, e model.Event) bool { return e.Dst.ID == v.actor.ID && (e.IsDeath() || open[i]) }
	from := -1 // the last death he keeps
	for k, e := range inOrder.Events {
		if !mine(k, e) {
			continue
		}
		if hit, ok := late[k]; ok && hit < 0 {
			from = k // the second line of the same death
			continue
		}
		var lived []model.Event
		for i, e := range inOrder.Events {
			if i > from && e.Dst.ID == v.actor.ID && e.IsDeath() {
				continue
			}
			if i > from && e.InfoUnit == v.actor.ID && (e.HP.V <= 0 || spirit[i]) {
				e.HP = model.Opt{}
			}
			lived = append(lived, e)
		}
		out := maps.Clone(all)
		for id, p := range all {
			if p != v && p.role == "healer" {
				q := *p
				q.mana = readHealerMana(f, lived, p, all, c)
				out[id] = &q
			}
		}
		outs = append(outs, out)
		from = k
	}
	return outs
}

// spiritStarts holds the lines at which a priest becomes a spirit: the hit
// that killed him, or his first death line when the log wrote two.
func spiritStarts(f model.Fight, events []model.Event) map[int]bool {
	f.Events = events
	late, starts := cfg.PriestDeaths(f)
	for i, hit := range late {
		if hit < 0 {
			hit = i - 1
			for hit >= 0 && !(events[hit].IsDeath() && events[hit].Dst.ID == events[i].Dst.ID) {
				hit--
			}
		}
		starts[hit] = true
	}
	return starts
}

type manaUnit struct {
	low, dead bool
	x, y      model.Opt
}

func readHealerMana(f model.Fight, events []model.Event, v *playerView, all map[string]*playerView, c cfg.Config) *healerMana {
	me := v.actor.ID
	end := f.StartMs + max(int64(0), duration(f).V)
	m := &healerMana{uses: map[string][]int64{}}
	units := map[string]*manaUnit{}
	unit := func(id string) *manaUnit {
		if units[id] == nil {
			units[id] = &manaUnit{}
		}
		return units[id]
	}
	reach := int64(-1)
	if r := c.Scoring.Death.HealRangeYd; r != nil {
		reach = *r * 100
	}
	inRange := func(u *manaUnit) bool {
		mine := units[me]
		if reach < 0 || mine == nil || !mine.x.Present || !mine.y.Present || !u.x.Present || !u.y.Present {
			return true
		}
		dx, dy := u.x.V-mine.x.V, u.y.V-mine.y.V
		return dx*dx+dy*dy <= reach*reach
	}
	needNow := func() bool {
		for id, u := range units {
			if id != me && u.low && !u.dead && inRange(u) {
				return true
			}
		}
		return false
	}
	dryLine := decimal(c.Scoring.Healer.ManaDryFraction)
	var need, dry []interval
	needOn, dryOn := false, false
	var needAt, dryAt int64
	// D10: a dead player is alive again at the effective revival or the
	// first line proving life, as in the player views (views), never at a
	// raw RESURRECT line.
	revive := cfg.Revivals(events)
	// A Spirit of Redemption is dead: nobody's patient, and its health and its
	// full mana are not his (scoring 1.14.0). What he casts as one still counts
	// as activity (v.alive).
	starts, spirit := spiritStarts(f, events), map[string]bool{}
	var asSpirit []interval // the healer's own time as one
	mySpirit := func(t int64, on bool) {
		if on && !spirit[me] {
			asSpirit = append(asSpirit, interval{t, end})
		} else if !on && spirit[me] {
			asSpirit[len(asSpirit)-1].end = min(t, end)
		}
	}
	for i, e := range events {
		for _, id := range revive[i] {
			if id == me {
				mySpirit(e.TimeMs, false)
			}
			delete(spirit, id)
			if u := units[id]; u != nil {
				u.dead = false
			}
		}
		if u := units[e.InfoUnit]; u != nil && u.dead && !spirit[e.InfoUnit] && provesLife(e, e.InfoUnit) {
			u.dead = false
		}
		if e.TimeMs < f.StartMs || e.TimeMs > end {
			continue
		}
		t := e.TimeMs
		if all[e.InfoUnit] != nil && !spirit[e.InfoUnit] {
			u := unit(e.InfoUnit)
			if e.HP.Present && e.HPMax.Present && e.HPMax.V > 0 {
				m.hpKnown = true
				u.low = 10*e.HP.V <= 9*e.HPMax.V
			}
			if e.X.Present && e.Y.Present {
				u.x, u.y = e.X, e.Y
			}
			// At 0 health the log writes 0 mana whatever he had left: that is
			// the death, not a dry healer.
			if e.InfoUnit == me && !(e.HP.Present && e.HP.V <= 0) && e.PowerType == model.Some(0) && e.Power.Present && e.PowerMax.Present && e.PowerMax.V > 0 {
				pct := e.Power.V * 100 / e.PowerMax.V
				if !m.samples || pct < m.minPct {
					m.minPct = pct
				}
				m.samples, m.lastPct = true, pct
				isDry := integer(e.Power.V).Cmp(mul(integer(e.PowerMax.V), dryLine)) <= 0
				if isDry && !dryOn {
					dryAt = t
				} else if !isDry && dryOn {
					dry = append(dry, interval{dryAt, t})
				}
				dryOn = isDry
			}
		}
		if all[e.Dst.ID] != nil {
			switch {
			case e.IsDeath() || starts[i]:
				u := unit(e.Dst.ID)
				if e.Dst.ID == me {
					mySpirit(t, starts[i])
				}
				spirit[e.Dst.ID] = starts[i]
				if !u.dead && inRange(u) {
					m.harm = append(m.harm, t) // a death in heal range
				}
				u.dead, u.low = true, false
			case e.Kind == model.Damage && e.Stream != model.SwingSource && e.Amount.Present && e.Amount.V > 0 && !unit(e.Dst.ID).dead && inRange(unit(e.Dst.ID)):
				m.harm = append(m.harm, t) // no swing-source duplicate, no corpse hit
			}
		}
		if e.Src.ID == me {
			switch e.Kind {
			case model.Heal:
				if e.Amount.Present {
					m.healed += max(int64(0), e.Amount.V)
					m.overheal += max(int64(0), e.Overheal.V)
				}
			case model.CastSuccess:
				for _, r := range c.Healers.ManaRecovery {
					if slices.Contains(r.SpellIDs, e.SpellID) {
						m.uses[r.ID] = append(m.uses[r.ID], t)
					}
				}
			}
		}
		if n := needNow(); n != needOn {
			if n {
				needAt = t
			} else {
				need = append(need, interval{needAt, t})
			}
			needOn = n
		}
	}
	if needOn {
		need = append(need, interval{needAt, end})
	}
	if dryOn {
		dry = append(dry, interval{dryAt, end})
	}
	// Need is another player's, and it runs on through the healer's own death
	// (reach from his last known position): time dead counts for him as it
	// does for everyone. What he did, his dry time and his forced idle count
	// only while he is alive.
	dryNeed := overlap(dry, need)
	living := without(v.alive, asSpirit)
	var cooldown []interval
	for i, r := range c.Healers.ManaRecovery {
		var on []interval
		for _, u := range m.uses[r.ID] {
			on = append(on, interval{u, u + r.CooldownMs})
		}
		on = merged(on)
		if i == 0 {
			cooldown = on
		} else {
			cooldown = overlap(cooldown, on)
		}
	}
	least := int64(0)
	if c.Scoring.GCDMs != nil {
		least += *c.Scoring.GCDMs
	}
	if r := c.Scoring.Death.RescueReactionMs; r != nil {
		least += *r
	}
	qualify := func(in []interval) (out []interval) {
		for _, s := range merged(in) {
			if s.end-s.start >= least {
				out = append(out, s)
			}
		}
		return out
	}
	// D10: forced idle only inside qualifying dry episodes. cut holds the
	// pieces his death left under the least length.
	var forced, cut []interval
	for _, s := range qualify(dryNeed) {
		living := overlap([]interval{s}, living)
		episodes := qualify(living)
		if len(living) > 0 && living[0].start == s.start && living[0].end-living[0].start < least && (len(episodes) == 0 || usedIn(m.uses, living[1:])) {
			// He ran dry alive and died too soon for the least length: the
			// missed recovery stays missed, also when he used one after his
			// revival (scoring 1.14.0). Still dry then without one, the later
			// piece is that same miss.
			episodes = append([]interval{living[0]}, episodes...)
		}
		m.episodes = append(m.episodes, episodes...)
		if span(living) >= least {
			forced = append(forced, overlap(living, cooldown)...)
		} else {
			cut = append(cut, overlap(living, cooldown)...)
		}
	}
	m.needMs, m.forcedMs = span(need), span(forced)
	if active, known := activeSpans(v, events, c); known {
		m.needActiveMs = span(overlap(overlap(active, need), v.alive)) - span(overlap(active, forced))
		// Nobody knows whether a cut piece would have lasted, so the lower
		// reading stands: it is forced idle only where that raises nothing.
		for _, s := range cut {
			idle, casts := span([]interval{s}), span(overlap(active, []interval{s}))
			if casts*(m.needMs-m.forcedMs) > m.needActiveMs*idle {
				m.forcedMs += idle
				m.needActiveMs -= casts
			}
		}
	}
	return m
}

// usedIn reports a recovery used inside one of the pieces.
func usedIn(uses map[string][]int64, pieces []interval) bool {
	for _, us := range uses {
		for _, u := range us {
			if slices.ContainsFunc(pieces, func(s interval) bool { return s.start <= u && u <= s.end }) {
				return true
			}
		}
	}
	return false
}

// without cuts the intervals in b, sorted and disjoint, out of a.
func without(a, b []interval) []interval {
	for _, g := range b {
		var out []interval
		for _, s := range a {
			if s.start < min(s.end, g.start) {
				out = append(out, interval{s.start, min(s.end, g.start)})
			}
			if max(s.start, g.end) < s.end {
				out = append(out, interval{max(s.start, g.end), s.end})
			}
		}
		a = out
	}
	return a
}

// overlap intersects two sorted lists of disjoint intervals.
func overlap(a, b []interval) []interval {
	var out []interval
	for i, j := 0, 0; i < len(a) && j < len(b); {
		s, e := max(a[i].start, b[j].start), min(a[i].end, b[j].end)
		if s < e {
			out = append(out, interval{s, e})
		}
		if a[i].end < b[j].end {
			i++
		} else {
			j++
		}
	}
	return out
}

// merged sorts and joins touching or overlapping intervals.
func merged(in []interval) []interval {
	in = slices.Clone(in)
	slices.SortFunc(in, func(a, b interval) int { return int(a.start - b.start) })
	var out []interval
	for _, s := range in {
		if n := len(out); n > 0 && s.start <= out[n-1].end {
			out[n-1].end = max(out[n-1].end, s.end)
		} else {
			out = append(out, s)
		}
	}
	return out
}

func span(in []interval) int64 {
	total := int64(0)
	for _, s := range in {
		total += max(int64(0), s.end-s.start)
	}
	return total
}

// capacity is the need-aware Activity ratio (13.2): active time inside need
// time over need time less forced idle; nil under the low-confidence length.
func (m *healerMana) capacity(known bool, c cfg.Config) *big.Rat {
	if m == nil || !known || m.needMs < c.Scoring.Confidence.LowConfidenceFightMs || m.needMs-m.forcedMs <= 0 {
		return nil
	}
	return div(integer(max(int64(0), m.needActiveMs)), integer(m.needMs-m.forcedMs))
}

// healerActivity is a healer's need-aware Activity (13.2). A pull with need
// time under confidence.low_confidence_fight_ms leaves the part out (its
// weight leaves the fight score), never 0.
func healerActivity(v *playerView, all map[string]*playerView, c cfg.Config, raid bool) partResult {
	m := v.mana
	counts := map[string]int64{"active_ms": v.activeMs, "alive_ms": v.aliveMs, "fight_ms": v.fightMs, "need_ms": m.needMs, "need_active_ms": max(int64(0), m.needActiveMs), "forced_idle_ms": m.forcedMs}
	value, n, base := roleRatio(v, all, func(p *playerView) *big.Rat { return p.mana.capacity(p.activityKnown, c) }, c)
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
	if m.needMs < c.Scoring.Confidence.LowConfidenceFightMs {
		p.Evidence.Counts["need_short"] = 1
		p.share = integer(0)
		return p
	}
	return withoutPeer(p, v, all, raid)
}

// manaPart is a healer's mana part (13.3, 13.4); ok is false when every
// mana signal is off (the part is not written at all). An unscored part
// leaves its weight, so the fight score renormalises to the five parts.
func manaPart(f model.Fight, v *playerView, all map[string]*playerView, reports []model.PrepReport, c cfg.Config) (partResult, bool) {
	if manaAllOff(c) {
		return partResult{}, false
	}
	m := v.mana
	if m == nil {
		m = &healerMana{uses: map[string][]int64{}}
	}
	counts := map[string]int64{"dry_episodes": int64(len(m.episodes))}
	if m.samples {
		counts["mana_min_pct"], counts["mana_last_pct"] = m.minPct, m.lastPct
	}
	for _, r := range c.Healers.ManaRecovery {
		counts["used."+r.ID] = int64(len(m.uses[r.ID]))
	}
	var measures []measure
	if !manaOff(c, manaDryRecovery) {
		measures = append(measures, measure{manaDryRecovery, dryRecovery(m, reports, c, counts)})
	}
	if !manaOff(c, manaWasted) {
		measures = append(measures, measure{manaWasted, wastedMana(f, v, all, m, counts, c)})
	}
	var off []string
	for _, s := range []string{manaCapacity, manaDryRecovery, manaWasted} {
		if manaOff(c, s) {
			counts["mana_off."+s] = 1
			off = append(off, s)
		}
	}
	weights := enabledWeights(c.Scoring.MeasureWeights["mana"], func(m string) bool { return manaOff(c, m) })
	p := makePartExact("mana", measures, weights, counts, c)
	for i, x := range measures {
		if x.name == manaDryRecovery && x.value != nil {
			answered := slices.Clone(measures)
			answered[i].value = integer(100)
			p.recovered = makePartExact("mana", answered, weights, map[string]int64{}, c).Tenths
		}
	}
	if text := manaOffText(off); text != "" {
		p.Evidence.Text = text
	}
	if !p.Tenths.Present {
		p.share = integer(0)
	}
	return p, true
}

// dryRecovery (13.3): each dry episode with a recovery free at its start is
// an opportunity, credited by a use inside it or within
// death.rescue_reaction_ms before. Without a bag report stock is unknown:
// one opportunity, one use answers it. With one, each free recovery in
// stock is an opportunity, and a known bag with none gives no opportunity.
// Episodes are matched in order: a use answers at most one episode (it is
// then spent), only a use of an eligible group credits, and every use keeps
// its real cooldown. Ready time is the part of each episode in which an
// eligible recovery was off cooldown (interval intersection).
func dryRecovery(m *healerMana, reports []model.PrepReport, c cfg.Config, counts map[string]int64) *big.Rat {
	stock, known := manaStock(reports, c)
	counts["stock_known"] = 0
	if known {
		counts["stock_known"] = 1
	}
	reaction := int64(0)
	if r := c.Scoring.Death.RescueReactionMs; r != nil {
		reaction = *r
	}
	var opportunities, credited, readyMs int64
	spent := map[string]map[int64]bool{}
	for _, ep := range m.episodes {
		var eligible int64
		var answers []struct {
			id string
			at int64
		}
		var ready []interval
		for _, r := range c.Healers.ManaRecovery {
			if known && !stock[r.ID] {
				continue // known not carried: no opportunity, no credit
			}
			uses := m.uses[r.ID]
			// The answer: the first unspent use inside the episode or within
			// the reaction allowance before it.
			answer, found := int64(0), false
			for _, u := range uses {
				if !spent[r.ID][u] && u >= ep.start-reaction && u <= ep.end {
					answer, found = u, true
					break
				}
			}
			busy := slices.ContainsFunc(uses, func(u int64) bool { return !(found && u == answer) && u <= ep.start && ep.start < u+r.CooldownMs })
			ready = append(ready, readyWithin(ep, uses, r.CooldownMs)...)
			if busy {
				continue
			}
			eligible++
			if found {
				answers = append(answers, struct {
					id string
					at int64
				}{r.ID, answer})
			}
		}
		readyMs += unionMs(ready)
		if eligible == 0 {
			continue
		}
		opp := eligible
		if !known {
			opp = 1
		}
		opportunities += opp
		n := min(opp, int64(len(answers)))
		credited += n
		for _, a := range answers[:n] {
			if spent[a.id] == nil {
				spent[a.id] = map[int64]bool{}
			}
			spent[a.id][a.at] = true
		}
	}
	counts["dry_opportunities"], counts["dry_credited"], counts["dry_ready_ms"] = opportunities, credited, readyMs
	if opportunities == 0 {
		return nil
	}
	return fairShare(integer(credited), integer(opportunities))
}

// readyWithin is the part of ep in which a recovery with these uses and
// cooldown was off cooldown.
func readyWithin(ep interval, uses []int64, cooldown int64) []interval {
	out := []interval{ep}
	for _, u := range uses {
		var next []interval
		for _, s := range out {
			// remove [u, u+cooldown) from s
			if u+cooldown <= s.start || u >= s.end {
				next = append(next, s)
				continue
			}
			if u > s.start {
				next = append(next, interval{start: s.start, end: u})
			}
			if u+cooldown < s.end {
				next = append(next, interval{start: u + cooldown, end: s.end})
			}
		}
		out = next
	}
	return out
}

// unionMs is the length of the union of intervals.
func unionMs(in []interval) int64 {
	s := slices.Clone(in)
	slices.SortFunc(s, func(a, b interval) int { return cmp.Compare(a.start, b.start) })
	var total, end int64
	have := false
	for _, x := range s {
		if !have || x.start > end {
			total += x.end - x.start
			end, have = x.end, true
		} else if x.end > end {
			total += x.end - end
			end = x.end
		}
	}
	return total
}

// manaStock reads the matched bag report: recovery id -> in stock.
func manaStock(reports []model.PrepReport, c cfg.Config) (map[string]bool, bool) {
	stock := map[string]bool{}
	known := false
	for _, r := range reports {
		if r.ConsumablesUnreadable {
			continue
		}
		known = true
		for _, item := range r.Consumables {
			for _, rec := range c.Healers.ManaRecovery {
				if item.Count > 0 && slices.Contains(rec.ItemIDs, item.ItemID) {
					stock[rec.ID] = true
				}
			}
		}
	}
	return stock, known
}

// wastedMana (13.4): own overheal share against the same-spec healers on
// the pull, only when a dry episode had a death or damage on a roster
// player in range. 70 at typical (ratio_points).
func wastedMana(f model.Fight, v *playerView, all map[string]*playerView, m *healerMana, counts map[string]int64, c cfg.Config) *big.Rat {
	if m.healed <= 0 {
		return nil
	}
	own := div(integer(m.overheal), integer(m.healed))
	counts["overheal_own_pct"] = round(mul(own, integer(100)))
	spec := f.Specs[v.actor.ID]
	var peers []*big.Rat
	for id, p := range all {
		if p != v && p.role == "healer" && spec != "" && f.Specs[id] == spec && p.mana != nil && p.mana.healed > 0 {
			peers = append(peers, div(integer(p.mana.overheal), integer(p.mana.healed)))
		}
	}
	typical := median(peers)
	if typical == nil || typical.Cmp(integer(1)) >= 0 {
		return nil
	}
	counts["overheal_typical_pct"] = round(mul(typical, integer(100)))
	mattered := slices.ContainsFunc(m.episodes, func(ep interval) bool {
		return slices.ContainsFunc(m.harm, func(t int64) bool { return t >= ep.start && t <= ep.end })
	})
	if !mattered {
		return nil
	}
	return ratioPoints(div(sub(integer(1), own), sub(integer(1), typical)), c)
}

func manaOffText(off []string) string {
	names := map[string]string{manaCapacity: "unused capacity", manaDryRecovery: "dry recovery", manaWasted: "wasted mana"}
	var out []string
	for _, s := range off {
		out = append(out, names[s])
	}
	switch len(out) {
	case 0:
		return ""
	case 1:
	default:
		out = []string{strings.Join(out[:len(out)-1], ", ") + " and " + out[len(out)-1]}
	}
	return strings.ToUpper(out[0][:1]) + out[0][1:] + " turned off by officers."
}

// ManaAllOff reports every healer mana signal switched off (scoring 1.10.5
// section 13.6): no mana part is written.
func ManaAllOff(c cfg.Config) bool { return manaAllOff(c) }
