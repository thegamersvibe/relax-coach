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
// for his role, a needed penalty is unconfigured, or a per-spell mechanic
// applies and no advanced-log max health of his was seen in the fight.
// The part data also carries the same eligible numbers per ability, so an
// explanation never shows a mechanic's all-hit total: avoidable_spell_<id>_hits
// and _damage (admitted hits on him of an eligible per-spell mechanic) and
// carrier_aura_<id>_hits (splash hits charged to him as that aura's holder),
// each written only when above zero.
func avoidable(f model.Fight, v *playerView, rule cfg.EncounterRule, c cfg.Config, counts map[string]int64) *big.Rat {
	var spells []cfg.Mechanic
	var carriers []cfg.Mechanic
	for _, m := range rule.Mechanics {
		if len(m.Roles) != 0 && !slices.Contains(m.Roles, v.role) {
			continue
		}
		weight, note := c.AvoidableAdjustment(f.EncounterID, m.Spell.ID)
		if note != "" {
			officerAvoidableCounts(f, v, m, c, counts)
		}
		if weight == 0 {
			continue
		}
		if m.Avoidable && m.Spell.ID > 0 {
			spells = append(spells, m)
		}
		if m.Charge == cfg.ChargeCarrier {
			carriers = append(carriers, m)
		}
	}
	if len(spells) == 0 && len(carriers) == 0 {
		return nil
	}
	value := decimal(c.Scoring.CountStartScore)
	// After the wipe call nothing is charged, as for the deaths there
	// (cfg.WipeCall, the same cutoff).
	call := cfg.WipeCall(f, c.Scoring.Death)
	afterCall := func(e model.Event) bool { return call.Present && e.TimeMs > call.V }
	if len(spells) > 0 {
		perMaxHP, ok := c.Scoring.CountPenalties["avoidable_per_maxhp"]
		var taken, maxHP int64
		// Admitted hits only (cfg.AvoidableHits: sourced, non-melee, passing
		// reaction_ms and the exempt aura); one hit counts once.
		admitted := map[int]float64{}
		for _, m := range spells {
			weight, _ := c.AvoidableAdjustment(f.EncounterID, m.Spell.ID)
			for i := range cfg.AvoidableHits(f.Events, m) {
				admitted[i] = max(admitted[i], weight)
			}
		}
		weightedTaken := integer(0)
		for i, e := range f.Events {
			if e.InfoUnit == v.actor.ID && e.HPMax.Present && e.HPMax.V > 0 {
				maxHP = max(maxHP, e.HPMax.V)
			}
			if weight := admitted[i]; weight > 0 && e.Dst.ID == v.actor.ID && !afterCall(e) {
				hit := effective(e.Amount, e.Overkill)
				taken += hit
				weightedTaken = add(weightedTaken, mul(integer(hit), decimal(weight)))
				key := "avoidable_spell_" + strconv.FormatInt(e.SpellID, 10)
				counts[key+"_hits"]++
				if hit > 0 {
					counts[key+"_damage"] += hit
				}
			}
		}
		counts["avoidable_damage"], counts["avoidable_max_health"] = taken, maxHP
		if !ok || maxHP <= 0 {
			return nil
		}
		value = sub(value, mul(decimal(perMaxHP), div(weightedTaken, integer(maxHP))))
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
			for _, h := range cfg.CarrierHits(f.Events, m, players, f.Owners) {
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
		value = sub(value, mul(decimal(splash), weightedHits))
	}
	return clamp(value)
}

// aggroEpisodes counts the boss's landed melee runs on a non-tank while at
// least one fight tank is alive. A swing within the encounter's threat-reset
// window after a threat-reset spell is skipped; swings less than
// death.pulled_aggro_ms apart are one episode. Nothing is charged after the
// wipe call (cfg.WipeCall, the same cutoff as avoidable damage and the
// deaths), nor in a death of his the death verdict owns to the tank
// (model.CauseLostBoss): every swing in that verdict's window
// (death.window_ms up to the death, where its evidence is read) is skipped.
// After any tank's death the swings are free until another living tank takes
// a boss swing (landed or missed: he has the target) or
// death.aggro_tank_death_grace_ms passes, inclusive.
func aggroEpisodes(f model.Fight, v *playerView, rule cfg.EncounterRule, deaths []model.Death, c cfg.Config) int64 {
	tanks := map[string]bool{}
	for id, role := range f.Roles {
		if role == "tank" {
			tanks[id] = true
		}
	}
	call := cfg.WipeCall(f, c.Scoring.Death)
	var lostBoss []int64
	for _, d := range deaths {
		if d.FightID == f.ID && d.Player.ID == v.actor.ID && d.Cause == model.CauseLostBoss {
			lostBoss = append(lostBoss, d.TimeMs)
		}
	}
	tankLost := func(at int64) bool {
		for _, died := range lostBoss {
			if at <= died && died-at <= c.Scoring.Death.WindowMs {
				return true
			}
		}
		return false
	}
	dead := map[string]bool{}
	var episodes int64
	last, reset, grace := model.Opt{}, model.Opt{}, model.Opt{}
	for _, e := range ordered(f.Events) {
		if tanks[e.Dst.ID] {
			if e.IsDeath() {
				dead[e.Dst.ID] = true
				grace = model.Some(e.TimeMs)
			}
			bossMelee := e.Kind == model.Damage && e.Stream == model.SwingLanded || e.Kind == model.Missed && e.SpellID == 0 && e.SpellName == ""
			if bossMelee && !dead[e.Dst.ID] && slices.Contains(f.BossUnits, e.Src.ID) {
				grace = model.Opt{} // another tank has the boss
			}
			if e.Kind == model.Resurrect {
				dead[e.Dst.ID] = false
			}
		}
		if e.SpellID != 0 && slices.Contains(rule.ThreatResetSpellIDs, e.SpellID) {
			reset = model.Some(e.TimeMs)
		}
		if e.Kind != model.Damage || e.Stream != model.SwingLanded || e.Dst.ID != v.actor.ID || !slices.Contains(f.BossUnits, e.Src.ID) {
			continue
		}
		if call.Present && e.TimeMs > call.V || tankLost(e.TimeMs) || grace.Present && e.TimeMs-grace.V <= c.Scoring.Death.AggroTankDeathGraceMs {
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
