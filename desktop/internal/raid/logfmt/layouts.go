package logfmt

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

// Format knowledge is data in one table. Widths include the event name, but
// not the timestamp. false/true means absent/present advanced block, determined
// per line, never from a header. Nonadvanced variants remove exactly 19 fields.
type format struct {
	kind                 model.Kind
	sub                  model.Sub
	stream               model.Stream
	spell, environmental bool
	widths               map[int]bool
}

func damageFormat(sub model.Sub, full int, stream model.Stream, spell, environmental bool) format {
	return format{kind: model.Damage, sub: sub, stream: stream, spell: spell, environmental: environmental, widths: map[int]bool{full: true, full - 19: false}}
}

func plain(sub model.Sub, kind model.Kind, spell bool, widths ...int) format {
	w := make(map[int]bool, len(widths))
	for _, n := range widths {
		w[n] = false
	}
	return format{kind: kind, sub: sub, spell: spell, widths: w}
}
func withAdvanced(sub model.Sub, kind model.Kind, full int) format {
	return format{kind: kind, sub: sub, spell: true, widths: map[int]bool{full: true, full - 19: false}}
}

var formats = map[string]format{
	"COMBAT_LOG_VERSION":      plain(model.SubCombatLogVersion, model.Header, false, 8),
	"ENCOUNTER_START":         plain(model.SubEncounterStart, model.EncounterStart, false, 6),
	"ENCOUNTER_END":           plain(model.SubEncounterEnd, model.EncounterEnd, false, 7),
	"ZONE_CHANGE":             plain(model.SubZoneChange, model.ZoneChange, false, 4),
	"COMBATANT_INFO":          plain(model.SubCombatantInfo, model.CombatantInfo, false, 34),
	"SWING_MISSED":            plain(model.SubSwingMissed, model.Missed, false, 11, 12, 14),
	"SPELL_MISSED":            plain(model.SubSpellMissed, model.Missed, true, 15, 16, 18),
	"SPELL_PERIODIC_MISSED":   plain(model.SubSpellPeriodicMissed, model.Missed, true, 15, 16, 18),
	"RANGE_MISSED":            plain(model.SubRangeMissed, model.Missed, true, 14, 17),
	"DAMAGE_SHIELD_MISSED":    plain(model.SubDamageShieldMissed, model.Missed, true, 15, 16),
	"SPELL_HEAL":              withAdvanced(model.SubSpellHeal, model.Heal, 36),
	"SPELL_PERIODIC_HEAL":     withAdvanced(model.SubSpellPeriodicHeal, model.Heal, 36),
	"SPELL_ABSORBED":          plain(model.SubSpellAbsorbed, model.Absorb, false, 19, 22),
	"SPELL_ENERGIZE":          withAdvanced(model.SubSpellEnergize, model.Energize, 35),
	"SPELL_PERIODIC_ENERGIZE": withAdvanced(model.SubSpellPeriodicEnergize, model.Energize, 35),
	"SPELL_PERIODIC_LEECH":    withAdvanced(model.SubSpellPeriodicLeech, model.Energize, 35),
	"SPELL_DRAIN":             withAdvanced(model.SubSpellDrain, model.Energize, 35),
	"SPELL_PERIODIC_DRAIN":    withAdvanced(model.SubSpellPeriodicDrain, model.Energize, 35),
	"SPELL_CAST_START":        plain(model.SubSpellCastStart, model.CastStart, true, 12),
	"SPELL_CAST_SUCCESS":      withAdvanced(model.SubSpellCastSuccess, model.CastSuccess, 31),
	"SPELL_CAST_FAILED":       plain(model.SubSpellCastFailed, model.CastFailed, true, 13),
	"SPELL_AURA_APPLIED":      plain(model.SubSpellAuraApplied, model.AuraApplied, true, 13, 14),
	"SPELL_AURA_REMOVED":      plain(model.SubSpellAuraRemoved, model.AuraRemoved, true, 13, 14),
	"SPELL_AURA_REFRESH":      plain(model.SubSpellAuraRefresh, model.AuraRefresh, true, 13, 14),
	"SPELL_AURA_APPLIED_DOSE": plain(model.SubSpellAuraAppliedDose, model.AuraDose, true, 14),
	"SPELL_AURA_REMOVED_DOSE": plain(model.SubSpellAuraRemovedDose, model.AuraDose, true, 14),
	"SPELL_AURA_BROKEN":       plain(model.SubSpellAuraBroken, model.AuraBroken, true, 13),
	"SPELL_AURA_BROKEN_SPELL": plain(model.SubSpellAuraBrokenSpell, model.AuraBroken, true, 16),
	"SPELL_INTERRUPT":         plain(model.SubSpellInterrupt, model.Interrupt, true, 15),
	"SPELL_DISPEL":            plain(model.SubSpellDispel, model.Dispel, true, 16),
	"SPELL_SUMMON":            plain(model.SubSpellSummon, model.Summon, true, 12),
	"SPELL_RESURRECT":         plain(model.SubSpellResurrect, model.Resurrect, true, 12),
	"UNIT_DIED":               plain(model.SubUnitDied, model.UnitDied, false, 10),
	"PARTY_KILL":              plain(model.SubPartyKill, model.PartyKill, false, 10),
	"SPELL_EXTRA_ATTACKS":     plain(model.SubSpellExtraAttacks, model.Other, false, 13),
	"SPELL_INSTAKILL":         plain(model.SubSpellInstakill, model.Other, false, 13),
	"SPELL_CREATE":            plain(model.SubSpellCreate, model.Other, false, 12),
	"ENCHANT_APPLIED":         plain(model.SubEnchantApplied, model.Other, false, 12),
	"ENCHANT_REMOVED":         plain(model.SubEnchantRemoved, model.Other, false, 12),
	"MAP_CHANGE":              plain(model.SubMapChange, model.Other, false, 7),
	"SWING_DAMAGE":            damageFormat(model.SubSwingDamage, 38, model.SwingSource, false, false),
	"SWING_DAMAGE_LANDED":     damageFormat(model.SubSwingDamageLanded, 38, model.SwingLanded, false, false),
	"SPELL_DAMAGE":            damageFormat(model.SubSpellDamage, 42, model.StreamNone, true, false),
	"SPELL_PERIODIC_DAMAGE":   damageFormat(model.SubSpellPeriodicDamage, 42, model.StreamNone, true, false),
	"RANGE_DAMAGE":            damageFormat(model.SubRangeDamage, 42, model.StreamNone, true, false),
	"DAMAGE_SHIELD":           damageFormat(model.SubDamageShield, 42, model.StreamNone, true, false),
	"DAMAGE_SPLIT":            damageFormat(model.SubDamageSplit, 42, model.StreamNone, true, false),
	"ENVIRONMENTAL_DAMAGE":    damageFormat(model.SubEnvironmentalDamage, 39, model.StreamNone, false, true),
}
