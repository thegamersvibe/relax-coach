package fights

import (
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func indexDetail(f model.Fight, p Params) Detail {
	d := Detail{Timelines: map[string]*Timeline{}, Specs: map[string]string{}}
	if len(f.Events) > 0 {
		first, last := f.Events[0], f.Events[len(f.Events)-1]
		d.Offset = first.Offset
		d.Len = last.Offset + last.Len - first.Offset
		d.OffsetH = first.OffsetH
	}
	duration := f.DurationMs
	if !f.Boss {
		duration = model.Some(f.EndMs - f.StartMs)
	}
	d.LowConfidence = duration.Present && duration.V < p.LowConfidenceFightMs
	return d
}

func makeDetail(f model.Fight, p Params) Detail {
	d := indexDetail(f, p)
	d.RolesComputed = true
	for _, a := range f.Players {
		d.Timelines[a.ID] = &Timeline{}
	}
	owner := func(id string) string {
		if o := f.Owners[id]; o != "" {
			return o
		}
		return id
	}
	boss := map[string]bool{}
	dead := map[string]bool{}
	unowned := map[string]bool{} // known pets/guardians with no player owner
	for _, id := range f.Unowned {
		unowned[id] = true
	}
	hp, maxHP := map[string]model.Opt{}, map[string]model.Opt{}
	for _, id := range f.BossUnits {
		boss[id] = true
	}
	meleeUnit := map[string]bool{} // melee units: boss melee for the role rules only
	for _, id := range f.MeleeUnits {
		meleeUnit[id] = true
	}
	melee, swings := map[string]int64{}, map[string]int64{}
	var total, swingTotal int64
	runs := newHoldRuns()
	marked := newTankMarks(f, p)
	d.addMelee = map[string]int64{}
	d.setUp, d.addSwings = setUpTanks(f, p), map[string]int64{}
	primary := map[string]bool{} // tank talents need no stance for tank work
	for id := range d.setUp {
		primary[id] = p.SpecFor != nil && slices.Contains(p.PrimaryTankSpecs, p.SpecFor(f, id))
	}
	// mobOnFriend: a hostile creature nobody owns acting on our side.
	mobOnFriend := func(e model.Event, dst string) bool {
		return (d.Timelines[dst] != nil || e.Dst.Flags&0x10 != 0) &&
			creature(e.Src.ID) && e.Src.Flags&0x40 != 0 && !pet(e.Src) &&
			f.Owners[e.Src.ID] == "" && !unowned[e.Src.ID]
	}
	var casts []model.Event
	copies := model.AbsorbedSwingCopies(f.Events, nil)
	for i, e := range f.Events {
		src, dst := owner(e.Src.ID), owner(e.Dst.ID)
		if tl := d.Timelines[src]; tl != nil {
			tl.Events = append(tl.Events, e)
		}
		if tl := d.Timelines[dst]; tl != nil && src != dst {
			tl.Events = append(tl.Events, e)
		}
		if e.Kind == model.Absorb {
			caster := owner(e.Caster.ID)
			if tl := d.Timelines[caster]; tl != nil {
				if caster != src && caster != dst {
					tl.Events = append(tl.Events, e)
				}
				if e.Amount.Present {
					tl.HealingDone += max(int64(0), e.Amount.V)
				}
			}
		}
		marked.update(e)
		power, powerMax, powerType := e.Power, e.PowerMax, e.PowerType
		if (powerMax.Present && powerMax.V == 0) || (powerType.Present && powerType.V == healthCostPowerType) {
			power, powerMax, powerType = model.Opt{}, model.Opt{}, model.Opt{} // no bar, or a health-cost cast
		}
		if tl := d.Timelines[e.InfoUnit]; tl != nil && (e.HP.Present || e.HPMax.Present || e.X.Present || e.Y.Present || power.Present || powerMax.Present || powerType.Present) {
			tl.Samples = append(tl.Samples, Sample{TimeMs: e.TimeMs, HP: e.HP, HPMax: e.HPMax, X: e.X, Y: e.Y, Power: power, PowerMax: powerMax, PowerType: powerType})
		}
		if e.IsDeath() {
			if tl := d.Timelines[e.Dst.ID]; tl != nil {
				tl.Deaths = append(tl.Deaths, e)
			}
		}
		if e.Kind == model.CastSuccess {
			casts = append(casts, e)
		}
		if e.Kind == model.Damage && e.Stream != model.SwingSource && e.Amount.Present {
			amount := max(int64(0), e.Amount.V)
			if e.Overkill.Present && e.Overkill.V > 0 {
				amount = max(int64(0), amount-e.Overkill.V)
			}
			if tl := d.Timelines[src]; tl != nil && !charmedFriendly(e) {
				tl.DamageDone += amount
			}
			if tl := d.Timelines[e.Dst.ID]; tl != nil {
				tl.DamageTaken += amount
			}
			// All friendly recipients contribute to the denominator, including
			// pets/guardians. Only the player's own damage enters their numerator.
			// A source the run identifies as an unowned pet/guardian is no mob.
			eligible := e.Stream == model.SwingLanded && mobOnFriend(e, dst)
			if eligible && (!f.Boss || boss[e.Src.ID] || meleeUnit[e.Src.ID]) {
				total += amount
				melee[e.Dst.ID] += amount
			}
			// Add melee (1.9.11 R2): the same eligible hostile melee from a
			// unit that is no boss or melee unit on a boss pull. Only hits
			// taken under a tank marker are tank work; the denominator is
			// all of it.
			if eligible && f.Boss && !boss[e.Src.ID] && !meleeUnit[e.Src.ID] {
				d.addTotal += amount
				if primary[e.Dst.ID] || marked.at(e.Dst.ID, e.TimeMs) {
					d.addMelee[e.Dst.ID] += amount
				}
			}
		}
		if e.Kind == model.Heal && e.Amount.Present {
			over := int64(0)
			if e.Overheal.Present {
				over = max(int64(0), e.Overheal.V)
			}
			effective := max(int64(0), e.Amount.V-over)
			if tl := d.Timelines[src]; tl != nil {
				tl.HealingDone += effective
				tl.OverhealDone += over
			}
			if tl := d.Timelines[e.Dst.ID]; tl != nil {
				tl.HealingReceived += effective
				tl.OverhealReceived += over
			}
		}
		if copies[i] {
			continue
		}
		runs.add(e)
		// Add swings (scoring 1.14.0): a tank who blocks or dodges loses little
		// health, so his share of the adds is counted in swings too.
		swing := e.Kind == model.Damage && e.Stream == model.SwingLanded || e.Kind == model.Missed && e.Sub == model.SubSwingMissed
		if f.Boss && swing && !boss[e.Src.ID] && !meleeUnit[e.Src.ID] && mobOnFriend(e, dst) {
			d.addSwingTotal++
			if _, ok := d.setUp[e.Dst.ID]; ok {
				d.addSwings[e.Dst.ID]++
			}
		}
		if e.Kind == model.Damage && e.Stream == model.SwingLanded && (boss[e.Src.ID] || meleeUnit[e.Src.ID] || !f.Boss && creature(e.Src.ID) && !pet(e.Src)) {
			swingTotal++
			swings[e.Dst.ID]++
		}
		if boss[e.InfoUnit] {
			if e.HP.Present && !dead[e.InfoUnit] {
				hp[e.InfoUnit] = e.HP
			}
			if e.HPMax.Present {
				maxHP[e.InfoUnit] = e.HPMax
			}
		}
		if e.IsDeath() && boss[e.Dst.ID] {
			hp[e.Dst.ID] = model.Some(0)
			dead[e.Dst.ID] = true
		}
	}
	// Both rules run here; settleMeasuredRoles picks by run kind once it is final.
	runs.excludeIsolated(f, p, melee)
	d.shareTanks = assignMeasuredRoles(f, p, d.Timelines, melee, total, runs.hold(f))
	d.swingRoles = swingCountRoles(f, p, d.Timelines, swings, swingTotal)
	if p.InferSpecs != nil && len(p.Profiles) > 0 {
		allowed := map[string]bool{}
		for _, pr := range p.Profiles {
			allowed[pr.ID] = len(pr.CastSignatures) > 0
		}
		for id, spec := range p.InferSpecs(casts, p.Profiles) {
			if d.Timelines[id] != nil && allowed[spec] {
				d.Specs[id] = spec
			}
		}
	}
	if len(f.BossUnits) > 0 {
		current, maximum := int64(0), int64(0)
		known := true
		for _, id := range f.BossUnits {
			if !hp[id].Present || !maxHP[id].Present {
				known = false
			}
			current += hp[id].V
			maximum += maxHP[id].V
		}
		if known {
			d.RemainingHP, d.MaximumHP = model.Some(current), model.Some(maximum)
		}
	}
	return d
}

// assignMeasuredRoles is the raid runs' measured role rule: a tank takes at
// least TankMinMeleeDamageShare of the eligible melee damage or, on a pull
// with two or more boss or melee units, held one of them for
// TankMinUnitHoldSwings straight swings (hold); a known spec outside
// TankCapableSpecs refuses it. It returns, for each player made a tank
// by the share while his spec is unknown, the role he has without the tank:
// refuseShareTanks applies it unless his class can tank (classes are final
// only at run end, after this runs).
func assignMeasuredRoles(f model.Fight, p Params, timelines map[string]*Timeline, melee map[string]int64, total int64, hold map[string]int64) map[string]string {
	unknownSpec := map[string]string{}
	// f shares the map with its caller but never modifies any caller-owned event.
	for _, a := range f.Players {
		tl := timelines[a.ID]
		tank := total > 0 && melee[a.ID] > 0 && float64(melee[a.ID])/float64(total) >= p.TankMinMeleeDamageShare ||
			hold[a.ID] >= p.TankMinUnitHoldSwings
		spec := ""
		if tank && p.SpecFor != nil {
			spec = p.SpecFor(f, a.ID)
		}
		if spec != "" && !slices.Contains(p.TankCapableSpecs, spec) {
			tank = false
		}
		if tank && spec == "" {
			unknownSpec[a.ID] = outputRole(tl, false, p)
		}
		setRole(f.Roles, a.ID, outputRole(tl, tank, p))
	}
	return unknownSpec
}

// swingCountRoles is the measured role rule non-raid runs keep, unchanged from
// before the melee-damage share: a tank takes at least TankMinBossSwingShare of
// the landed swings and TankMinTopRatio of the top taker's count. A boss
// without landed boss swings on a player cannot distinguish tanks from DPS or
// healers: swings on pets, other NPCs or no target are not tank evidence, so
// such a boss fight gets no roles at all.
func swingCountRoles(f model.Fight, p Params, timelines map[string]*Timeline, swings map[string]int64, total int64) map[string]string {
	roles := map[string]string{}
	var top int64
	for _, a := range f.Players {
		top = max(top, swings[a.ID])
	}
	if f.Boss && top == 0 {
		return roles
	}
	for _, a := range f.Players {
		tank := total > 0 && swings[a.ID] > 0 && float64(swings[a.ID])/float64(total) >= p.TankMinBossSwingShare &&
			float64(swings[a.ID]) >= float64(top)*p.TankMinTopRatio
		setRole(roles, a.ID, outputRole(timelines[a.ID], tank, p))
	}
	return roles
}

// outputRole: healer by the healing/damage ratio (tank first when required),
// else tank, else dps on positive damage; empty without output.
func outputRole(tl *Timeline, tank bool, p Params) string {
	ratio := float64(tl.DamageDone) * p.HealerMinHealingDamageRatio
	healer := float64(tl.HealingDone) > ratio
	if !p.HealerStrictlyGreater {
		healer = float64(tl.HealingDone) >= ratio
	}
	role := ""
	if tl.DamageDone > 0 {
		role = "dps"
	}
	if tank {
		role = "tank"
	}
	if tl.HealingDone > 0 && healer && (!p.HealerRequiresNotTank || !tank) {
		role = "healer"
	}
	return role
}

func setRole(roles map[string]string, id, role string) {
	if role != "" {
		roles[id] = role
	}
}

// healthCostPowerType is the type the log writes on a health-cost cast; its current and maximum repeat the
// health fields, so it is not a power sample.
const healthCostPowerType = -2

// Review round 1 / PROBES: 0x1248, 0x11248 and 0x1218 are Player GUIDs
// with CONTROL_NPC (0x200). REACTION_FRIENDLY is 0x10; TYPE_PET is bit 12,
// TYPE_GUARDIAN bit 13. Do not use reaction or pet bits to change identity.
func charmedFriendly(e model.Event) bool {
	return player(e.Src.ID) && e.Src.Flags&0x200 != 0 && e.Dst.Flags&0x10 != 0
}
