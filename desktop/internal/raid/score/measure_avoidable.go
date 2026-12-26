package score

import (
	"math/big"
	"slices"
	"strconv"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// avoidable measures the player's avoidable damage taken, as a fraction of
// his max health, plus the carrier splash hits charged to him (neither after
// the wipe call):
// clamp(start - avoidable_per_maxhp*fraction - carrier_splash_hit*hits).
// It is nil (unmeasured, never 100) when the encounter has no enabled mechanic
// for his role, a needed penalty is unconfigured, the fight's log order has a
// backward clock step (cfg.Monotonic: the death engine refuses such a fight,
// and admission reads time differences), a per-spell mechanic applies and no
// advanced-log max health of his was seen in the fight, or an admitted hit on
// him has no damage amount. A carrier mechanic's roles name who can be charged
// (the carrier, as in the death rule). The penalty and max-health conditions
// hold under any officer policy: eligibility is the built-in mechanic set's,
// so a mechanic switched off or to weight 0 still needs the max health and the
// penalty it would have needed built in, and an admitted hit with no amount of
// a mechanic switched off or to weight 0 still leaves the part unmeasured. A
// fight with a backward clock step writes no count at all, the officers'
// classification counts included (they equal the built-in per-ability counts,
// which such a fight never writes).
// The part data also carries the same eligible numbers per ability, so an
// explanation never shows a mechanic's all-hit total: avoidable_spell_<id>_hits
// and _damage (admitted hits on him of an eligible per-spell mechanic) and
// carrier_aura_<id>_hits (splash hits charged to him as that aura's holder),
// each written only when above zero. terms receives the amounts taken off the
// start score, for Cost.
func avoidable(f model.Fight, v *playerView, rule cfg.EncounterRule, c cfg.Config, counts map[string]int64, terms *avoidTerms) *big.Rat {
	var spells []cfg.Mechanic
	var carriers []cfg.Mechanic
	// Eligibility comes from the built-in mechanic set, whatever officers
	// weight it: needsMaxHP (a per-spell mechanic applies, so the built-in
	// policy needs his max health and avoidable_per_maxhp) and needsSplash (a
	// carrier mechanic applies, so it needs carrier_splash_hit).
	needsMaxHP, needsSplash := false, false
	if !cfg.Monotonic(f.Events) {
		return nil
	}
	var officer officerAdmitted
	var excluded []cfg.Mechanic // per-spell mechanics officers weight 0
	// Officer carrier counts wait for the carrier stage: written exactly when
	// the built-in carrier counts are (never on a part returned unmeasured
	// before it).
	var officerCarriers []cfg.Mechanic
	for _, m := range rule.Mechanics {
		if len(m.Roles) != 0 && !slices.Contains(m.Roles, v.role) {
			continue
		}
		needsMaxHP = needsMaxHP || m.Avoidable && m.Spell.ID > 0
		needsSplash = needsSplash || m.Charge == cfg.ChargeCarrier
		weight, note := c.AvoidableAdjustment(f.EncounterID, m.Spell.ID)
		if note != "" {
			officer.add(f, m)
			officerCarriers = append(officerCarriers, m)
		}
		if weight == 0 {
			if m.Spell.ID > 0 && m.Avoidable {
				excluded = append(excluded, m)
			}
			continue
		}
		if m.Avoidable && m.Spell.ID > 0 {
			spells = append(spells, m)
		}
		if m.Charge == cfg.ChargeCarrier {
			carriers = append(carriers, m)
		}
	}
	officerAvoidableHits(f, v, officer, c, counts)
	// Even with every charge off, run the built-in gates before deciding
	// whether this was a measurable observation. Keep officer evidence.
	allOut := len(spells) == 0 && len(carriers) == 0
	value := decimal(c.Scoring.CountStartScore)
	// After the wipe call nothing is charged, as for the deaths there
	// (cfg.WipeCall, the same cutoff).
	call := cfg.WipeCall(f, c.Scoring.Death)
	afterCall := func(e model.Event) bool { return call.Present && e.TimeMs > call.V }
	excludedMissing := missingAmount(f, v, excluded, afterCall)
	if len(spells) > 0 {
		perMaxHP, ok := c.Scoring.CountPenalties["avoidable_per_maxhp"]
		var taken, maxHP int64
		missing := excludedMissing
		// Admitted hits only (cfg.AvoidableHits: sourced, non-melee, passing
		// reaction_ms and the exempt aura); one hit counts once.
		admitted := map[int]float64{}
		for _, m := range spells {
			weight, _ := c.AvoidableAdjustment(f.EncounterID, m.Spell.ID)
			for i := range cfg.AvoidableHits(f.Events, m, f.Combatants) {
				admitted[i] = max(admitted[i], weight)
			}
		}
		weightedTaken := integer(0)
		for i, e := range f.Events {
			if e.InfoUnit == v.actor.ID && e.HPMax.Present && e.HPMax.V > 0 {
				maxHP = max(maxHP, e.HPMax.V)
			}
			if weight := admitted[i]; weight > 0 && e.Dst.ID == v.actor.ID && !afterCall(e) {
				missing = missing || !e.Amount.Present
				hit := effective(e.Amount, e.Overkill)
				taken += hit
				weighted := mul(integer(hit), decimal(weight))
				weightedTaken = add(weightedTaken, weighted)
				if t := terms.taken[e.SpellID]; t != nil {
					weighted = add(t, weighted)
				}
				terms.taken[e.SpellID] = weighted
				key := "avoidable_spell_" + strconv.FormatInt(e.SpellID, 10)
				counts[key+"_hits"]++
				if hit > 0 {
					counts[key+"_damage"] += hit
				}
			}
		}
		counts["avoidable_damage"], counts["avoidable_max_health"] = taken, maxHP
		if !ok || maxHP <= 0 || missing {
			return nil
		}
		terms.perMax, terms.maxHP = decimal(perMaxHP), maxHP
		value = sub(value, mul(decimal(perMaxHP), div(weightedTaken, integer(maxHP))))
	} else if needsMaxHP && (!seenMaxHP(f, v) || !hasPenalty(c, "avoidable_per_maxhp")) {
		// Officers switched every per-spell mechanic off or to weight 0. A
		// fight the built-in policy leaves unmeasured (no max health of his
		// in the log, or no avoidable_per_maxhp in the bundle) stays
		// unmeasured: the switches only lower a charge and never turn the
		// carrier splash alone into a measured penalty.
		return nil
	} else if excludedMissing {
		// The same for a switched-off ability's hit with no amount: the
		// built-in policy leaves the fight unmeasured.
		return nil
	}
	if len(carriers) == 0 && needsSplash && !hasPenalty(c, "carrier_splash_hit") {
		// Officers switched the carrier mechanic off or to weight 0 and the
		// bundle has no carrier_splash_hit: the built-in policy leaves this
		// part unmeasured, so the per-spell damage never scores alone.
		return nil
	}
	for _, m := range officerCarriers {
		officerCarrierCounts(f, v, m, c, counts)
	}
	// Excluding the last charge must be continuous with reducing its
	// weight to zero. Removing the denominator here can cost points or
	// rank even on a clean pull. No applicable mechanic still means nil.
	if allOut && (needsMaxHP || needsSplash) {
		return clamp(value)
	}
	if allOut {
		return nil
	}
	if len(carriers) > 0 {
		splash, ok := c.Scoring.CountPenalties["carrier_splash_hit"]
		players := map[string]bool{}
		for _, p := range f.Players {
			players[p.ID] = true
		}
		var hits int64
		weightedHits := integer(0)
		for _, m := range carriers {
			weight, _ := c.AvoidableAdjustment(f.EncounterID, m.Spell.ID)
			for _, h := range cfg.CarrierHits(f.Events, m, players, f.Owners, f.Combatants) {
				// No amount check (ruling): splash counts that the carrier stood
				// on people; only amount-based avoidable damage goes unmeasured.
				if h.Charged && h.Carrier == v.actor.ID && !afterCall(f.Events[h.Index]) {
					hits++
					weightedHits = add(weightedHits, decimal(weight))
					counts["carrier_aura_"+strconv.FormatInt(m.CarrierAura, 10)+"_hits"]++
				}
			}
		}
		counts["carrier_splash_hits"] = hits
		if !ok {
			return nil
		}
		terms.splash = mul(decimal(splash), weightedHits)
		value = sub(value, terms.splash)
	}
	return clamp(value)
}

// missingAmount reports an admitted hit (cfg.AvoidableHits) on the player,
// before the wipe call, with no damage amount, of one of the given per-spell
// mechanics: the built-in policy leaves such a fight unmeasured.
func missingAmount(f model.Fight, v *playerView, mechanics []cfg.Mechanic, afterCall func(model.Event) bool) bool {
	for _, x := range mechanics {
		for i := range cfg.AvoidableHits(f.Events, x, f.Combatants) {
			if e := f.Events[i]; e.Dst.ID == v.actor.ID && !afterCall(e) && !e.Amount.Present {
				return true
			}
		}
	}
	return false
}

// hasPenalty reports a configured count penalty.
func hasPenalty(c cfg.Config, key string) bool {
	_, ok := c.Scoring.CountPenalties[key]
	return ok
}

// seenMaxHP reports an advanced-log max health of the player in the fight,
// the per-spell avoidable denominator.
func seenMaxHP(f model.Fight, v *playerView) bool {
	for _, e := range f.Events {
		if e.InfoUnit == v.actor.ID && e.HPMax.Present && e.HPMax.V > 0 {
			return true
		}
	}
	return false
}

// aggroEpisodes counts the boss's landed melee runs on a non-tank while at
// least one fight tank is alive. A swing within the encounter's threat-reset
// window after a threat-reset spell is skipped; swings less than
// death.pulled_aggro_ms apart are one episode. Nothing is charged after the
// wipe call (cfg.WipeCall, the same cutoff as avoidable damage and the
// deaths). When a death verdict owns any player's death to the tank
// (model.CauseLostBoss), the killing boss unit's swings on every non-tank in
// that verdict's window (death.window_ms up to the death, where its evidence
// is read) are skipped, the survivors' included. The tank-death grace is kept
// per boss unit: after a tank's death a unit's swings are free until that
// same unit takes a swing (landed or missed: he has the target) at a living
// tank, or death.aggro_tank_death_grace_ms passes, inclusive. A lost-boss
// death opens its killing unit's grace the same way (the tank is not back on
// it yet), after the window above. A tank is alive again from a resurrection
// unless his next health sample reads 0; then from his first positive sample
// after it (cfg.Revivals, as the death engine's lost-boss check). A swing on
// the player's own corpse (cfg.CorpseHits, as the death rules) is no aggro.
func aggroEpisodes(f model.Fight, v *playerView, rule cfg.EncounterRule, deaths []model.Death, c cfg.Config) int64 {
	tanks := map[string]bool{}
	for id, role := range f.Roles {
		if role == "tank" {
			tanks[id] = true
		}
	}
	call := cfg.WipeCall(f, c.Scoring.Death)
	verdict := map[string]map[int64]bool{} // player -> times of his lost-boss deaths
	for _, d := range deaths {
		if d.FightID == f.ID && d.Cause == model.CauseLostBoss {
			if verdict[d.Player.ID] == nil {
				verdict[d.Player.ID] = map[int64]bool{}
			}
			verdict[d.Player.ID][d.TimeMs] = true
		}
	}
	events := ordered(f.Events)
	revive := cfg.Revivals(events)   // a resurrection his next sample contradicts waits for a positive one
	corpse := cfg.CorpseHits(events) // a swing on his corpse is no aggro (the death rules' mask)
	lostBoss := map[string][]int64{} // boss unit -> lost-boss deaths it killed
	killer := map[string]string{}    // player -> the boss unit that last swung at him
	opens := map[int]string{}        // event index of a lost-boss death -> its killing unit
	spirit := map[int]bool{}         // hits at which a priest's death is judged (cfg.PriestDeaths)
	inOrder := f
	inOrder.Events = events
	late, open := cfg.PriestDeaths(inOrder)
	for _, hit := range late {
		spirit[hit] = true
	}
	for hit := range open {
		spirit[hit] = true
	}
	for i, e := range events {
		if e.Kind == model.Damage && e.Stream == model.SwingLanded && slices.Contains(f.BossUnits, e.Src.ID) {
			killer[e.Dst.ID] = e.Src.ID
		}
		if (e.IsDeath() || spirit[i]) && verdict[e.Dst.ID][e.TimeMs] && killer[e.Dst.ID] != "" {
			lostBoss[killer[e.Dst.ID]] = append(lostBoss[killer[e.Dst.ID]], e.TimeMs)
			opens[i] = killer[e.Dst.ID]
		}
	}
	tankLost := func(unit string, at int64) bool {
		for _, died := range lostBoss[unit] {
			if at <= died && died-at <= c.Scoring.Death.WindowMs {
				return true
			}
		}
		return false
	}
	dead := map[string]bool{}
	grace := map[string]int64{} // boss unit -> the tank or lost-boss death that opened its grace
	var episodes int64
	last, reset := model.Opt{}, model.Opt{}
	for i, e := range events {
		for _, id := range revive[i] {
			if tanks[id] {
				dead[id] = false
			}
		}
		if unit, ok := opens[i]; ok {
			grace[unit] = e.TimeMs // the tank lost this unit and is not back on it yet
		}
		if tanks[e.Dst.ID] {
			if e.IsDeath() {
				dead[e.Dst.ID] = true
				for _, unit := range f.BossUnits {
					grace[unit] = e.TimeMs
				}
			}
			bossMelee := e.Kind == model.Damage && e.Stream == model.SwingLanded || e.Kind == model.Missed && e.SpellID == 0 && e.SpellName == ""
			if bossMelee && !dead[e.Dst.ID] && slices.Contains(f.BossUnits, e.Src.ID) {
				delete(grace, e.Src.ID) // another tank has this boss unit
			}
		}
		if e.SpellID != 0 && slices.Contains(rule.ThreatResetSpellIDs, e.SpellID) {
			reset = model.Some(e.TimeMs)
		}
		if e.Kind != model.Damage || e.Stream != model.SwingLanded || e.Dst.ID != v.actor.ID || !slices.Contains(f.BossUnits, e.Src.ID) || corpse[i] {
			continue
		}
		opened, inGrace := grace[e.Src.ID]
		if call.Present && e.TimeMs > call.V || tankLost(e.Src.ID, e.TimeMs) || inGrace && e.TimeMs-opened <= c.Scoring.Death.AggroTankDeathGraceMs {
			continue
		}
		alive := false
		for id := range tanks {
			alive = alive || !dead[id]
		}
		if !alive || (reset.Present && rule.ThreatResetMs != nil && e.TimeMs-reset.V <= *rule.ThreatResetMs) {
			continue
		}
		if !last.Present || e.TimeMs-last.V >= c.Scoring.Death.PulledAggroMs {
			episodes++
		}
		last = model.Some(e.TimeMs)
	}
	return episodes
}
