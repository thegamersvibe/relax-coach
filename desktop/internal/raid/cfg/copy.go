package cfg

import (
	"maps"
	"slices"
)

// Snapshot returns a detached copy of the loaded data, including every nested
// map, slice and optional value. Editing it or the public Load view is local to
// that copy; lookups continue to use the original validated snapshot.
func (c *Config) Snapshot() Config { return c.readOnly().clone() }

func (c *Config) readOnly() *Config {
	if c.snapshot != nil {
		return c.snapshot
	}
	return c // Also support caller-constructed Config values, without hidden defaults.
}

func copyPointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
func copySpell(s Spell) Spell { s.Source = copyPointer(s.Source); return s }
func copySpells(in []Spell) []Spell {
	out := slices.Clone(in)
	for i, s := range out {
		out[i] = copySpell(s)
	}
	return out
}
func copyProfile(p Profile) Profile {
	p.Roles = slices.Clone(p.Roles)
	p.ResourceExceptions = slices.Clone(p.ResourceExceptions)
	p.Support = slices.Clone(p.Support)
	p.Spells = copySpells(p.Spells)
	p.CastSignatures = copySpells(p.CastSignatures)
	return p
}
func copyEncounter(e EncounterRule) EncounterRule {
	e.BossUnits = slices.Clone(e.BossUnits)
	e.MeleeUnits = slices.Clone(e.MeleeUnits)
	e.TargetRule = copyPointer(e.TargetRule)
	if e.TargetRule != nil {
		e.TargetRule.Units = slices.Clone(e.TargetRule.Units)
	}
	e.Mechanics = slices.Clone(e.Mechanics)
	for i := range e.Mechanics {
		e.Mechanics[i].Roles = slices.Clone(e.Mechanics[i].Roles)
		e.Mechanics[i].Spell = copySpell(e.Mechanics[i].Spell)
		e.Mechanics[i].CarrierSpellIDs = slices.Clone(e.Mechanics[i].CarrierSpellIDs)
		e.Mechanics[i].GraceMs = copyPointer(e.Mechanics[i].GraceMs)
		e.Mechanics[i].LingerMs = copyPointer(e.Mechanics[i].LingerMs)
		e.Mechanics[i].MaxChargePerApplication = copyPointer(e.Mechanics[i].MaxChargePerApplication)
		e.Mechanics[i].ReactionMs = copyPointer(e.Mechanics[i].ReactionMs)
		e.Mechanics[i].ExemptAfterMs = copyPointer(e.Mechanics[i].ExemptAfterMs)
		e.Mechanics[i].MinReactionMs = copyPointer(e.Mechanics[i].MinReactionMs)
		e.Mechanics[i].LockAuras = slices.Clone(e.Mechanics[i].LockAuras)
		e.Mechanics[i].LockAfterMs = copyPointer(e.Mechanics[i].LockAfterMs)
	}
	e.ThreatResetSpellIDs = slices.Clone(e.ThreatResetSpellIDs)
	e.ThreatResetMs = copyPointer(e.ThreatResetMs)
	e.DispelCreditOff = slices.Clone(e.DispelCreditOff)
	for i := range e.DispelCreditOff {
		e.DispelCreditOff[i].Removers = slices.Clone(e.DispelCreditOff[i].Removers)
	}
	return e
}
func (c *Config) clone() Config {
	out := *c
	out.snapshot = nil
	out.avoidable = cloneHostedAvoidable(c.avoidable)
	out.avoidableDropped = slices.Clone(c.avoidableDropped)
	out.healerDropped = slices.Clone(c.healerDropped)
	out.nightDropped = slices.Clone(c.nightDropped)
	out.Healers = c.Healers.clone()
	s := &out.Scoring
	s.ForeverBaseline = copyPointer(s.ForeverBaseline)
	if s.ForeverBaseline != nil {
		s.ForeverBaseline.ExcludedEncounters = slices.Clone(s.ForeverBaseline.ExcludedEncounters)
	}
	s.DruidForm = copyPointer(s.DruidForm)
	s.TankSurvival = s.TankSurvival.clone()
	out.Specs.DruidForms = out.Specs.DruidForms.clone()
	out.Specs.TankMarkers = slices.Clone(out.Specs.TankMarkers)
	s.RatioPoints = slices.Clone(s.RatioPoints)
	s.Assignments = slices.Clone(s.Assignments)
	s.NewAt60Seconds = copyPointer(s.NewAt60Seconds)
	s.GCDMs = copyPointer(s.GCDMs)
	s.GCDEnergyMs = copyPointer(s.GCDEnergyMs)
	s.RoundingStep = copyPointer(s.RoundingStep)
	s.AddDamageWeight = copyPointer(s.AddDamageWeight)
	s.Healer.LowHealthFraction = copyPointer(s.Healer.LowHealthFraction)
	s.Healer.UtilityWeights = maps.Clone(s.Healer.UtilityWeights)
	s.Healer.UtilityOff = slices.Clone(s.Healer.UtilityOff)
	s.Healer.ManaOff = slices.Clone(s.Healer.ManaOff)
	s.Healer.DispelOffAuras = slices.Clone(s.Healer.DispelOffAuras)
	s.Death.LostBossGapMs = copyPointer(s.Death.LostBossGapMs)
	s.Death.SummaryWindowMs = copyPointer(s.Death.SummaryWindowMs)
	s.Death.RescueReactionMs = copyPointer(s.Death.RescueReactionMs)
	s.Death.HealRangeYd = copyPointer(s.Death.HealRangeYd)
	s.Death.RescuePositionMs = copyPointer(s.Death.RescuePositionMs)
	s.CoreParts = maps.Clone(s.CoreParts)
	for role, parts := range s.CoreParts {
		s.CoreParts[role] = slices.Clone(parts)
	}
	s.MeasureWeights = maps.Clone(s.MeasureWeights)
	for part, w := range s.MeasureWeights {
		s.MeasureWeights[part] = maps.Clone(w)
	}
	s.CountPenalties = maps.Clone(s.CountPenalties)
	out.Specs.Profiles = slices.Clone(out.Specs.Profiles)
	out.Specs.TankCapable = slices.Clone(out.Specs.TankCapable)
	for i, p := range out.Specs.Profiles {
		out.Specs.Profiles[i] = copyProfile(p)
	}
	out.SpecIDs.Classes = maps.Clone(out.SpecIDs.Classes)
	for class, ids := range out.SpecIDs.Classes {
		out.SpecIDs.Classes[class] = slices.Clone(ids)
	}
	out.TalentNodes.MaxRanks = maps.Clone(out.TalentNodes.MaxRanks)
	out.TalentNodes.Trees = maps.Clone(out.TalentNodes.Trees)
	for id, tree := range out.TalentNodes.Trees {
		tree.Tabs = slices.Clone(tree.Tabs)
		for i := range tree.Tabs {
			tree.Tabs[i].Nodes = slices.Clone(tree.Tabs[i].Nodes)
		}
		out.TalentNodes.Trees[id] = tree
	}
	out.ClassSpells = out.ClassSpells.clone()
	out.Forever = out.Forever.clone()
	out.Melee = out.Melee.clone()
	out.Support.Effects = slices.Clone(out.Support.Effects)
	for i := range out.Support.Effects {
		e := &out.Support.Effects[i]
		e.Stacks = copyPointer(e.Stacks)
		e.Spell = copySpell(e.Spell)
	}
	out.Candidates.Encounters = slices.Clone(out.Candidates.Encounters)
	for i := range out.Candidates.Encounters {
		e := &out.Candidates.Encounters[i]
		e.Abilities = copySpells(e.Abilities)
	}
	out.Encounters.Encounters = slices.Clone(out.Encounters.Encounters)
	for i, e := range out.Encounters.Encounters {
		out.Encounters.Encounters[i] = copyEncounter(e)
	}
	out.Consumables.Categories = slices.Clone(out.Consumables.Categories)
	out.Realms.Labels = slices.Clone(out.Realms.Labels)
	out.Instances.Instances = slices.Clone(out.Instances.Instances)
	out.Enchants.EnchantableSlots = slices.Clone(out.Enchants.EnchantableSlots)
	out.Enchants.KnownEnchants = slices.Clone(out.Enchants.KnownEnchants)
	out.PrepRules = clonePrepRules(out.PrepRules)
	return out
}
