package fights

import (
	"maps"
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// roleEvidence retains totals, never events/timelines. Raw source IDs allow late
// player ownership and boss reselection to be applied before night voting.
type roleEvidence struct {
	damage, healing map[string]int64
	melee           map[[2]string]int64
	friendlyMelee   map[[2]string]int64 // flagged-friendly recipients, even without a roster owner
	runs            holdRuns
}

// holdRuns (1.10.4) keeps, per source unit and player, the longest run of the
// unit's swings (landed or missed) at that player with no swing at another
// player between them. Units are raw source IDs: the boss units are chosen
// later (hold).
type holdRuns struct {
	best     map[[2]string]int64
	holder   map[string]string
	run      map[string]int64
	attempts map[[2]string]int64
	last     map[string]holdStamp
}

// One timestamp per unit, never the event list. A second target at this
// timestamp invalidates any extension just credited to the first target.
type holdStamp struct {
	at, previousBest int64
	target           string // empty for a mixed stamp
}

func newHoldRuns() holdRuns {
	return holdRuns{best: map[[2]string]int64{}, holder: map[string]string{}, run: map[string]int64{},
		attempts: map[[2]string]int64{}, last: map[string]holdStamp{}}
}

func (h holdRuns) add(e model.Event) {
	if !player(e.Dst.ID) || !(e.Kind == model.Damage && e.Stream == model.SwingLanded || e.Kind == model.Missed && e.Sub == model.SubSwingMissed) {
		return
	}
	if h.holder[e.Src.ID] != e.Dst.ID {
		h.holder[e.Src.ID], h.run[e.Src.ID] = e.Dst.ID, 0
	}
	pair := [2]string{e.Src.ID, e.Dst.ID}
	h.attempts[pair]++
	last, ok := h.last[e.Src.ID]
	if !ok || last.at != e.TimeMs {
		h.last[e.Src.ID] = holdStamp{at: e.TimeMs, target: e.Dst.ID, previousBest: h.best[pair]}
	} else if last.target != e.Dst.ID {
		// A mixed stamp breaks the run, irrespective of delivery order.
		if last.target != "" {
			h.best[[2]string{e.Src.ID, last.target}] = last.previousBest
			h.last[e.Src.ID] = holdStamp{at: e.TimeMs}
		}
		delete(h.holder, e.Src.ID)
		return
	}
	h.run[e.Src.ID]++
	h.best[pair] = max(h.best[pair], h.run[e.Src.ID])
}

// On a raid boss with enough player attempts to observe two holds, one
// isolated attempt is not evidence of tanking, even if it hit hard. Keep
// the damage in the denominator and retain the share rule on sparse pulls.
func (h holdRuns) excludeIsolated(f model.Fight, p Params, melee map[string]int64) {
	if !f.Boss {
		return
	}
	attempts := map[string]int64{}
	var total int64
	for pair, n := range h.attempts {
		unit, playerID := pair[0], pair[1]
		if slices.Contains(f.BossUnits, unit) || slices.Contains(f.MeleeUnits, unit) {
			attempts[playerID] += n
			total += n
		}
	}
	if total/2 < p.TankMinUnitHoldSwings {
		return
	}
	for id, n := range attempts {
		if n == 1 {
			delete(melee, id)
		}
	}
}

// hold is each player's best run over the boss pull's boss and melee units;
// nil unless the pull has two or more of them (one unit: the share decides).
func (h holdRuns) hold(f model.Fight) map[string]int64 {
	if !f.Boss || len(f.BossUnits)+len(f.MeleeUnits) < 2 {
		return nil
	}
	out := map[string]int64{}
	for pair, n := range h.best {
		if slices.Contains(f.BossUnits, pair[0]) || slices.Contains(f.MeleeUnits, pair[0]) {
			out[pair[1]] = max(out[pair[1]], n)
		}
	}
	return out
}

func collectRoleEvidence(events []model.Event) roleEvidence {
	r := roleEvidence{damage: map[string]int64{}, healing: map[string]int64{}, melee: map[[2]string]int64{}, friendlyMelee: map[[2]string]int64{}, runs: newHoldRuns()}
	copies := model.AbsorbedSwingCopies(events, nil)
	for i, e := range events {
		if copies[i] {
			continue
		}
		r.runs.add(e)
		if !e.Amount.Present {
			continue
		}
		amount := max(int64(0), e.Amount.V)
		switch e.Kind {
		case model.Damage:
			if e.Stream == model.SwingSource {
				continue
			}
			if e.Overkill.Present && e.Overkill.V > 0 {
				amount = max(int64(0), amount-e.Overkill.V)
			}
			if !charmedFriendly(e) {
				r.damage[e.Src.ID] += amount
			}
			if e.Stream == model.SwingLanded && creature(e.Src.ID) && e.Src.Flags&0x40 != 0 && !pet(e.Src) {
				r.melee[[2]string{e.Src.ID, e.Dst.ID}] += amount
				if e.Dst.Flags&0x10 != 0 {
					r.friendlyMelee[[2]string{e.Src.ID, e.Dst.ID}] += amount
				}
			}
		case model.Heal:
			// Healing clips after subtracting overheal, just as the detailed path does.
			over := int64(0)
			if e.Overheal.Present {
				over = max(int64(0), e.Overheal.V)
			}
			r.healing[e.Src.ID] += max(int64(0), e.Amount.V-over)
		case model.Absorb:
			r.healing[e.Caster.ID] += amount
		}
	}
	return r
}

func (r roleEvidence) measured(f model.Fight, p Params) map[string]string {
	timelines := map[string]*Timeline{}
	for _, a := range f.Players {
		timelines[a.ID] = &Timeline{}
	}
	owner := func(id string) string {
		if o := f.Owners[id]; o != "" {
			return o
		}
		return id
	}
	for id, n := range r.damage {
		if tl := timelines[owner(id)]; tl != nil {
			tl.DamageDone += n
		}
	}
	for id, n := range r.healing {
		if tl := timelines[owner(id)]; tl != nil {
			tl.HealingDone += n
		}
	}
	melee, total := map[string]int64{}, int64(0)
	for pair, n := range r.melee {
		// Preserve event-local reaction evidence for targets outside the roster.
		// Ownership is final here; pet damage counts only in the denominator,
		// and an unowned pet/guardian source (f.Unowned) is no mob swing.
		if timelines[owner(pair[1])] == nil {
			n = r.friendlyMelee[pair]
		}
		if f.Owners[pair[0]] == "" && !slices.Contains(f.Unowned, pair[0]) && (!f.Boss || slices.Contains(f.BossUnits, pair[0]) || slices.Contains(f.MeleeUnits, pair[0])) {
			melee[pair[1]] += n
			total += n
		}
	}
	f.Roles = map[string]string{}
	r.runs.excludeIsolated(f, p, melee)
	refuseShareTanks(f, assignMeasuredRoles(f, p, timelines, melee, total, r.runs.hold(f)), p)
	return f.Roles
}

// raidRoleRules is the one run-kind check for the measured-share role rules:
// the melee-damage share tank rule (settleMeasuredRoles) and the night role
// (finishNightRoles, applyTrashNightRole) apply to raid runs only, by the
// segmentation's run label (Run.Kind, the kind scoring's NewNight also
// receives). Dungeons, mixed-instance dungeons and trash-only runs keep the
// landed-swing measured roles, exactly as before those rules existed.
func raidRoleRules(kind model.RunKind) bool {
	return kind == model.RunRaid
}

// settleMeasuredRoles makes a detailed fight's measured roles final once the
// run kind and the fight's classes are: at run end for Build/Read, and in the
// Stream emit, whose index pass already fixed both. Non-raid runs publish the
// landed-swing roles; raid runs keep the share rule's roles, where a share
// tank with an unknown spec needs a tank-capable class. It edits f.Roles in
// place (the run's fight shares the map) and may run twice on one fight.
func settleMeasuredRoles(f model.Fight, d Detail, kind model.RunKind, p Params) {
	if !raidRoleRules(kind) {
		clear(f.Roles)
		maps.Copy(f.Roles, d.swingRoles)
		clear(f.OffTanks)
		return
	}
	refuseShareTanks(f, d.shareTanks, p)
	markOffTanks(f, d, p)
}

// refuseShareTanks: with an unknown spec the melee share makes a tank only
// when the player's class has a tank_capable spec (Params.TankCapableClasses).
// Other classes, and players with no class evidence, keep their output role.
func refuseShareTanks(f model.Fight, withoutTank map[string]string, p Params) {
	for id, role := range withoutTank {
		if slices.Contains(p.TankCapableClasses, f.Classes[id]) {
			continue
		}
		delete(f.Roles, id)
		setRole(f.Roles, id, role)
	}
}

// Freeze the night vote from measured roles BEFORE any trash overrides. This
// avoids feeding projected roles back into the no-boss fallback. Index mode
// keeps this evidence private; unselected published roles remain uncomputed.
// Non-raid runs get no night vote at all (r.nightRoles stays nil).
func finishNightRoles(r *Run, facts []fightFacts, p Params) {
	if !raidRoleRules(r.Kind) {
		return // no vote: non-raid runs keep measured roles
	}
	votes := map[string]*model.RoleMajority{}
	for i, f := range r.Fights {
		roles := facts[i].roles.measured(f, p)
		for _, a := range f.Players {
			// A boss pull votes with the role it publishes (markOffTanks).
			if _, ok := facts[i].setUp[a.ID]; ok && roles[a.ID] == "dps" {
				roles[a.ID] = "tank"
			}
			if votes[a.ID] == nil {
				votes[a.ID] = &model.RoleMajority{}
			}
			votes[a.ID].Add(f.Boss, roles[a.ID])
		}
	}
	r.nightRoles = map[string]string{}
	for id, v := range votes {
		r.nightRoles[id] = v.Role()
	}
	for i, f := range r.Fights {
		if facts[i].selected {
			applyTrashNightRole(f, r, p)
		}
	}
}

// applyTrashNightRole projects the run's night role onto a trash fight. It is
// gated on the run kind itself, so a non-raid run never projects a role even
// if it carried night roles.
func applyTrashNightRole(f model.Fight, r *Run, p Params) {
	if f.Boss {
		return
	}
	if !raidRoleRules(r.Kind) {
		return // non-raid run: keep the measured trash role
	}
	nightRoles := r.nightRoles
	for _, a := range f.Players {
		// A night role only overrides a measured role; inactivity stays unknown.
		if f.Roles[a.ID] == "" {
			continue
		}
		night := nightRoles[a.ID]
		if night == "" {
			continue
		} // tie/unknown: keep the measured per-fight role
		primaryTank := false
		if p.SpecFor != nil {
			primaryTank = slices.Contains(p.PrimaryTankSpecs, p.SpecFor(f, a.ID))
		}
		if f.Roles[a.ID] == "tank" && (night == "tank" || primaryTank) {
			continue
		}
		// Explicit ruling: even a night-tank below the melee threshold stays tank.
		f.Roles[a.ID] = night
	}
}
