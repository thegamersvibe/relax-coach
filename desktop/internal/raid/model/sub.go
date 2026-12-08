package model

// Sub identifies the original log subevent independently of its coarse Kind.
// It is retained in Event's padding: do not widen it. Event.Periodic is kept
// as decoded; IsPeriodic derives the same answer from Sub.
type Sub uint8

// Keep existing values in order; append new recognized log subevents.
const (
	SubUnknown Sub = iota
	SubCombatLogVersion
	SubEncounterStart
	SubEncounterEnd
	SubZoneChange
	SubCombatantInfo
	SubSwingMissed
	SubSpellMissed
	SubSpellPeriodicMissed
	SubRangeMissed
	SubDamageShieldMissed
	SubSpellHeal
	SubSpellPeriodicHeal
	SubSpellAbsorbed
	SubSpellEnergize
	SubSpellPeriodicEnergize
	SubSpellPeriodicLeech
	SubSpellDrain
	SubSpellPeriodicDrain
	SubSpellCastStart
	SubSpellCastSuccess
	SubSpellCastFailed
	SubSpellAuraApplied
	SubSpellAuraRemoved
	SubSpellAuraRefresh
	SubSpellAuraAppliedDose
	SubSpellAuraRemovedDose
	SubSpellAuraBroken
	SubSpellAuraBrokenSpell
	SubSpellInterrupt
	SubSpellDispel
	SubSpellSummon
	SubSpellResurrect
	SubUnitDied
	SubPartyKill
	SubSpellExtraAttacks
	SubSpellInstakill
	SubSpellCreate
	SubEnchantApplied
	SubEnchantRemoved
	SubMapChange
	SubSwingDamage
	SubSwingDamageLanded
	SubSpellDamage
	SubSpellPeriodicDamage
	SubRangeDamage
	SubDamageShield
	SubDamageSplit
	SubEnvironmentalDamage
)

var subNames = [...]string{
	SubCombatLogVersion:      "COMBAT_LOG_VERSION",
	SubEncounterStart:        "ENCOUNTER_START",
	SubEncounterEnd:          "ENCOUNTER_END",
	SubZoneChange:            "ZONE_CHANGE",
	SubCombatantInfo:         "COMBATANT_INFO",
	SubSwingMissed:           "SWING_MISSED",
	SubSpellMissed:           "SPELL_MISSED",
	SubSpellPeriodicMissed:   "SPELL_PERIODIC_MISSED",
	SubRangeMissed:           "RANGE_MISSED",
	SubDamageShieldMissed:    "DAMAGE_SHIELD_MISSED",
	SubSpellHeal:             "SPELL_HEAL",
	SubSpellPeriodicHeal:     "SPELL_PERIODIC_HEAL",
	SubSpellAbsorbed:         "SPELL_ABSORBED",
	SubSpellEnergize:         "SPELL_ENERGIZE",
	SubSpellPeriodicEnergize: "SPELL_PERIODIC_ENERGIZE",
	SubSpellPeriodicLeech:    "SPELL_PERIODIC_LEECH",
	SubSpellDrain:            "SPELL_DRAIN",
	SubSpellPeriodicDrain:    "SPELL_PERIODIC_DRAIN",
	SubSpellCastStart:        "SPELL_CAST_START",
	SubSpellCastSuccess:      "SPELL_CAST_SUCCESS",
	SubSpellCastFailed:       "SPELL_CAST_FAILED",
	SubSpellAuraApplied:      "SPELL_AURA_APPLIED",
	SubSpellAuraRemoved:      "SPELL_AURA_REMOVED",
	SubSpellAuraRefresh:      "SPELL_AURA_REFRESH",
	SubSpellAuraAppliedDose:  "SPELL_AURA_APPLIED_DOSE",
	SubSpellAuraRemovedDose:  "SPELL_AURA_REMOVED_DOSE",
	SubSpellAuraBroken:       "SPELL_AURA_BROKEN",
	SubSpellAuraBrokenSpell:  "SPELL_AURA_BROKEN_SPELL",
	SubSpellInterrupt:        "SPELL_INTERRUPT",
	SubSpellDispel:           "SPELL_DISPEL",
	SubSpellSummon:           "SPELL_SUMMON",
	SubSpellResurrect:        "SPELL_RESURRECT",
	SubUnitDied:              "UNIT_DIED",
	SubPartyKill:             "PARTY_KILL",
	SubSpellExtraAttacks:     "SPELL_EXTRA_ATTACKS",
	SubSpellInstakill:        "SPELL_INSTAKILL",
	SubSpellCreate:           "SPELL_CREATE",
	SubEnchantApplied:        "ENCHANT_APPLIED",
	SubEnchantRemoved:        "ENCHANT_REMOVED",
	SubMapChange:             "MAP_CHANGE",
	SubSwingDamage:           "SWING_DAMAGE",
	SubSwingDamageLanded:     "SWING_DAMAGE_LANDED",
	SubSpellDamage:           "SPELL_DAMAGE",
	SubSpellPeriodicDamage:   "SPELL_PERIODIC_DAMAGE",
	SubRangeDamage:           "RANGE_DAMAGE",
	SubDamageShield:          "DAMAGE_SHIELD",
	SubDamageSplit:           "DAMAGE_SPLIT",
	SubEnvironmentalDamage:   "ENVIRONMENTAL_DAMAGE",
}

// SubName returns the raw log name, or an empty string for unknown values.
func SubName(s Sub) string {
	if int(s) < len(subNames) {
		return subNames[s]
	}
	return ""
}

// IsPeriodic derives whether this is a periodic log subevent.
func (s Sub) IsPeriodic() bool {
	switch s {
	case SubSpellPeriodicDamage, SubSpellPeriodicMissed, SubSpellPeriodicHeal,
		SubSpellPeriodicEnergize, SubSpellPeriodicLeech, SubSpellPeriodicDrain:
		return true
	default:
		return false
	}
}
