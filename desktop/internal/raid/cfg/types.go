// Package cfg loads replaceable, versioned Relax Raid data. It owns no scoring,
// parsing or fight-splitting engine. Load a fresh snapshot before each re-score.
package cfg

// Metadata follows rules/rules.json: Schema is the reader format, Version is
// the independently updatable content revision, and Source records provenance.
type Metadata struct {
	Schema  int    `json:"schema"`
	Version string `json:"version"`
	Source  string `json:"source"`
}

// Config is one complete snapshot. A failed Load never returns a partial one.
type Config struct {
	snapshot    *Config // private validated state; exported fields are detached copies
	Scoring     Scoring
	Specs       Specs
	SpecIDs     SpecIDs
	TalentNodes TalentNodes
	ClassSpells ClassSpells
	Forever     *ForeverBaseline
	eras        *eraTable      // dated snapshots by night start (eras/index.json), optional
	Melee       *MeleeBaseline // W3 melee cells (baseline-melee.json), optional
	Support     Support
	Healers     HealerSupport // healer-support.json (scoring 1.10.5 healer Utility)
	Candidates  Candidates
	Encounters  Encounters
	Consumables Consumables
	Realms      RealmLabels
	Instances   Instances
	Enchants    Enchants
	PrepRules   PrepRules
	rules       RulesSource      // which officer rules are laid over the files (LoadHostedFS)
	unseenFlask bool             // officers' rules: the built-in files list a flask no log can show (LoadHostedFS)
	avoidable   *HostedAvoidable // private officer policy; never changes mechanic evidence
	// avoidableDropped: why officer avoidable entries the hosted document
	// carried are not applied, one refusal each (HostedAvoidableDropped).
	avoidableDropped []HostedRefusal
	// avoidableDroppedEntries: how many entries those refusals left out
	// (HostedAvoidableDroppedEntries).
	avoidableDroppedEntries int
	// healerDropped: officer healer-section entries not applied, one refusal
	// each (HostedHealerDropped; scoring 1.10.5 section 5).
	healerDropped []HostedRefusal
	// nightDropped: officer night-section entries not applied (section 12).
	nightDropped []HostedRefusal
}

type Scoring struct {
	Metadata
	ForeverBaseline *ForeverPolicy `json:"forever_baseline,omitempty"`
	// DruidForm is the bear/cat decision on a pull's form time (1.9.12).
	// Absent: every DRUID.feral pull is unclear (no outside cell).
	DruidForm *DruidFormPolicy `json:"druid_form,omitempty"`
	// TankSurvival is the W3 tank mechanics split and shrink bar (1.9.13).
	// Absent: an older rule set; tanks keep the C1 split.
	TankSurvival    *TankSurvivalPolicy `json:"tank_survival,omitempty"`
	CoreParts       map[string][]string `json:"core_parts"` // each role requires these measured parts to rank
	Weights         RoleWeights         `json:"weights"`
	Night           NightWeights        `json:"night"`
	Confidence      Confidence          `json:"confidence"`
	RatioPoints     []RatioPoint        `json:"ratio_points"`
	CountStartScore float64             `json:"count_start_score"`
	Healer          Healer              `json:"healer"`
	Fights          Fights              `json:"fights"`
	Death           Death               `json:"death"`
	Toggles         Toggles             `json:"toggles"`
	Assignments     []Assignment        `json:"assignments"`
	// Null means not specified, NOT zero or a compiled-in fallback. Leave the
	// affected measure unmeasured until a sourced/tuned value is supplied.
	NewAt60Seconds    *int64 `json:"new_at_60_seconds"`
	ActivityCastCapMs int64  `json:"activity_cast_cap_ms"` // positive bound for completed cast-start intervals
	// ActivityBySpec judges activity on a raid boss pull against the public
	// numbers of the player's spec (1.11.0). Absent: an older rule set; the
	// role median, as in 1.10.7, whatever the numbers file holds.
	ActivityBySpec bool     `json:"activity_by_spec,omitempty"`
	GCDMs          *int64   `json:"gcd_ms"`
	GCDEnergyMs    *int64   `json:"gcd_energy_ms"` // cast PowerType 3; other casts use GCDMs
	RoundingStep   *float64 `json:"rounding_step"`
	// Inner measure ids belong to the score registry, not to cfg. Empty maps
	// do not authorize guessed equal weights or guessed death charges.
	MeasureWeights map[string]map[string]float64 `json:"measure_weights"`
	CountPenalties map[string]float64            `json:"count_penalties"`
	// AddDamageWeight (1.14.0) is what damage to a listed add (an encounter's
	// target_rule units) is worth against boss damage in our own comparison.
	// Required as soon as one encounter lists an add; there is no default.
	AddDamageWeight *float64 `json:"add_damage_weight,omitempty"`
}

type RoleWeights struct {
	DPS    PartWeights `json:"dps"`
	Healer PartWeights `json:"healer"`
	Tank   PartWeights `json:"tank"`
}
type PartWeights struct {
	Output      float64 `json:"output"`
	Activity    float64 `json:"activity"`
	Mechanics   float64 `json:"mechanics"`
	Utility     float64 `json:"utility"`
	Preparation float64 `json:"preparation"`
	// Mana: the healer mana part (scoring 1.10.5 section 13); 0 for dps
	// and tank.
	Mana float64 `json:"mana"`
}
type NightWeights struct {
	TrashShare    float64 `json:"trash_share"`
	MaxTrashShare float64 `json:"max_trash_share"`
	MinBossShare  float64 `json:"min_boss_share"`
	KillWeight    float64 `json:"kill_weight"`
	WipeWeight    float64 `json:"wipe_weight"`
	// DropWipeObservedBelow drops a boss wipe from the night when fewer than
	// this share of the players present engaged in it; 0 switches it off.
	DropWipeObservedBelow float64 `json:"drop_wipe_observed_below"`
	// ProgressRule "tonight" weighs a boss wipe as a kill unless the same
	// encounter and difficulty was killed earlier in the night (a farm wipe);
	// "off" keeps the flat WipeWeight for every wipe.
	ProgressRule string `json:"progress_rule"`
	// FarmWipeWeight is a farm wipe's weight; FarmWipeCap caps the farm
	// wipes together at this share of the player's boss weight.
	FarmWipeWeight float64 `json:"farm_wipe_weight"`
	FarmWipeCap    float64 `json:"farm_wipe_cap"`
	// MinCoveragePullMs: a boss pull shorter than this carries no coverage
	// weight (its score weight stays); 0 switches it off.
	MinCoveragePullMs int64 `json:"min_coverage_pull_ms"`
	// KillsOnly: the officers' "Kills only" night score (scoring 1.10.5
	// section 12): boss wipes and trash leave the night score of a raid run.
	// It requires trash_share 0, wipe_weight 0, farm_wipe_weight 0 and
	// progress_rule "off".
	KillsOnly bool `json:"kills_only"`
}
type Confidence struct {
	MinCoverage            float64 `json:"min_coverage"`
	ProvisionalMinCoverage float64 `json:"provisional_min_coverage"`
	LowConfidenceFightMs   int64   `json:"low_confidence_fight_ms"`
	ShortFightWeight       float64 `json:"short_fight_weight"`
	MinBaselinePlayers     int     `json:"min_baseline_players"`
	MinMeasurablePlayers   int     `json:"min_measurable_players"`
}
type RatioPoint struct {
	Ratio float64 `json:"ratio"`
	Score float64 `json:"score"`
}
type Healer struct {
	TeamShare         float64  `json:"team_share"`
	IndividualShare   float64  `json:"individual_share"`
	UnhealedTeamScore float64  `json:"unhealed_team_score"`
	UnhealedOutputCap float64  `json:"unhealed_output_cap"`
	LowHealthFraction *float64 `json:"low_health_fraction"`
	// OutputMethod picks the individual Output measure (scoring 1.10.5):
	// "answered" (healing that answered damage the target took this pull)
	// or "low_health" (the 1.10.4 measure: healing on players last seen at
	// or below LowHealthFraction).
	OutputMethod string `json:"output_method"`
	// UtilityWeights: the healer Utility measures (dispels, mana,
	// battle_rez; scoring 1.10.5). Kept here, not in measure_weights, so
	// the utility part of other roles stays as it was.
	UtilityWeights map[string]float64 `json:"utility_weights"`
	// UtilityMinOpportunities: the dispel measure exists from this many
	// (fractional) removal opportunities.
	UtilityMinOpportunities float64 `json:"utility_min_opportunities"`
	// RoleDispelFactor and RoleDispelCap apply to DPS and tanks only.
	RoleDispelFactor float64 `json:"role_dispel_factor,omitempty"`
	RoleDispelCap    float64 `json:"role_dispel_cap,omitempty"`
	// Officer switches (scoring 1.10.5 section 5), all off-only: the zero
	// value is the built-in policy. TeamChargeOff: an unhealed death costs
	// healers no points (the verdict stays). UtilityOff: Utility measures
	// left out. DispelOffAuras: debuffs that are no dispel opportunity.
	TeamChargeOff  bool     `json:"team_charge_off"`
	UtilityOff     []string `json:"utility_off"`
	DispelOffAuras []int64  `json:"dispel_off_auras"`
	// Mana management (scoring 1.10.5 section 13). ManaDryFraction: own mana
	// at or below this share of his maximum is dry. ManaOff: the officers'
	// switched-off signals (capacity, dry_recovery, wasted_mana).
	ManaDryFraction float64  `json:"mana_dry_fraction"`
	ManaOff         []string `json:"mana_off"`
}

// The healer Output methods (Healer.OutputMethod).
const (
	OutputAnswered  = "answered"
	OutputLowHealth = "low_health"
)

// Fights supplies pull and role rules. On raid runs the tank share uses effective
// hostile melee damage to participants (boss units only on bosses); other runs
// keep the landed-swing count rule. Healing is effective healing.
// HealerStrictlyGreater distinguishes > from >=; tank classification wins first.
type Fights struct {
	PullGapMs                   int64   `json:"pull_gap_ms"`
	TailMs                      int64   `json:"tail_ms"`
	TankMinMeleeDamageShare     float64 `json:"tank_min_melee_damage_share"` // inclusive effective melee damage share (raid runs)
	TankMinUnitHoldSwings       int64   `json:"tank_min_unit_hold_swings"`   // raid runs, two or more boss units: straight swings of one unit
	TankMinBossSwingShare       float64 `json:"tank_min_boss_swing_share"`   // non-raid runs: at least this share of the landed swings
	TankMinTopRatio             float64 `json:"tank_min_top_ratio"`          // non-raid runs: and at least this fraction of the top taker's count
	ReentryGapMs                int64   `json:"reentry_gap_ms"`              // out and back into the same instance within this: one run
	HealerRequiresNotTank       bool    `json:"healer_requires_not_tank"`
	HealerMinHealingDamageRatio float64 `json:"healer_min_healing_damage_ratio"`
	HealerStrictlyGreater       bool    `json:"healer_strictly_greater"`
	BossUnitSelection           string  `json:"boss_unit_selection"`
}
type Death struct {
	FullHealthFraction float64 `json:"full_health_fraction"`
	MinHealthSamples   int     `json:"min_health_samples"`
	RaidwideShare      float64 `json:"raidwide_share"`
	RaidwideWindowMs   int64   `json:"raidwide_window_ms"`
	WindowMs           int64   `json:"window_ms"`
	PulledAggroMs      int64   `json:"pulled_aggro_ms"`
	// AggroTankDeathGraceMs: after a tank's death, a non-tank's boss swings
	// are free until another tank takes a boss swing or this many ms pass
	// (inclusive).
	AggroTankDeathGraceMs int64   `json:"aggro_tank_death_grace_ms"`
	WipeDeadShare         float64 `json:"wipe_dead_share"`
	WipeAllTanksDead      bool    `json:"wipe_all_tanks_dead"`
	WipeAllHealersDead    bool    `json:"wipe_all_healers_dead"`
	OneShotWindowMs       int64   `json:"one_shot_window_ms"`
	UnhealedMinMs         int64   `json:"unhealed_min_ms"`
	LostBossGapMs         *int64  `json:"lost_boss_gap_ms"`
	SummaryWindowMs       *int64  `json:"summary_window_ms"`
	// The unhealed charge's rescue test (scoring 1.10.5): a charge needs a
	// rescue window of gcd_ms + RescueReactionMs, and a healer is charged
	// only within HealRangeYd of the victim. Both null: the 1.10.4 charge
	// (every healer alive at the death).
	RescueReactionMs *int64 `json:"rescue_reaction_ms"`
	HealRangeYd      *int64 `json:"heal_range_yd"`
	// RescuePositionMs: how far before the death a position still counts
	// for the range test (each unit's latest one in it).
	RescuePositionMs *int64 `json:"rescue_position_ms"`
}
type Toggles struct {
	RequiredConsumables bool `json:"required_consumables"`
	Readiness           bool `json:"readiness"`
	SupportCredit       bool `json:"support_credit"`
	History             bool `json:"history"`
}
type Assignment struct {
	Job                   string  `json:"job"`
	Role                  string  `json:"role"`
	OutputNA              bool    `json:"output_na"`
	MechanicsSurvivalOnly bool    `json:"mechanics_survival_only"`
	UtilityFromOfficer    bool    `json:"utility_from_officer"`
	OutputToUtility       float64 `json:"output_to_utility"`
}

type Specs struct {
	Metadata
	Profiles []Profile `json:"profiles"`
	// TankCapable lists the CLASS.spec profiles that can ever tank. A known
	// fight spec outside this list is never a measured tank.
	TankCapable []string `json:"tank_capable"`
	// DruidForms picks a DRUID.feral player's outside cell by form (1.9.12).
	// Absent: no form is ever known, so such a player gets no outside cell.
	DruidForms *DruidForms `json:"druid_forms,omitempty"`
	// TankMarkers (1.9.11 R2) are the auras that make add melee taken tank
	// work: Defensive Stance, Bear Form, Dire Bear Form, Righteous Fury. Bear
	// form ids (druid_forms.bear.auras) are read from the druid form timeline;
	// the rest from COMBATANT_INFO and aura applied/removed. Absent: none.
	TankMarkers []int64 `json:"tank_markers,omitempty"`
}
type SpecIDs struct {
	Metadata
	Classes map[string][]SpecID `json:"classes"`
}
type SpecID struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Default bool   `json:"default"`
}
type Profile struct {
	ID                 string     `json:"id"` // canonical CLASS.spec, never the non-unique spec word alone
	ClassName          string     `json:"class_name"`
	Spec               string     `json:"spec"`
	Roles              []string   `json:"roles"`
	ActiveTime         ActiveTime `json:"active_time"`
	ResourceExceptions []string   `json:"resource_exceptions"`
	Pets               string     `json:"pets"` // none, optional (including no-pet builds), required, totems
	Spells             []Spell    `json:"spells"`
	CastSignatures     []Spell    `json:"cast_signatures"` // empty: unknown spec, not a guessed match
	Support            []string   `json:"support"`         // ids in Support.Effects, each with scope
	Comparison         string     `json:"comparison"`
	Uncalibrated       bool       `json:"uncalibrated"`
	CalibrationNote    string     `json:"calibration_note"`
	Source             string     `json:"source"`
}
type ActiveTime struct {
	Casts       bool `json:"casts"`
	Channels    bool `json:"channels"`
	GCD         bool `json:"gcd"`
	AutoAttacks bool `json:"auto_attacks"`
	Dots        bool `json:"dots"`
	Pets        bool `json:"pets"`
}

// A name is always required. ID is optional and only legal with its own source.
type Spell struct {
	Name   string       `json:"name"`
	ID     int64        `json:"id,omitempty"`
	Source *SpellSource `json:"source,omitempty"`
}
type SpellSource struct {
	Kind string `json:"kind"` // real_log or forever_source
	Note string `json:"note"`
}
type Support struct {
	Metadata
	Effects []SupportEffect `json:"effects"`
	Overlap string          `json:"overlap"`
}
type SupportEffect struct {
	ID             string `json:"id"`
	Spell          Spell  `json:"spell"`
	Scope          string `json:"scope"`
	Stacks         *bool  `json:"stacks"` // null means unverified; never assume additive credit
	ExclusiveGroup string `json:"exclusive_group"`
	Credit         bool   `json:"credit"`
	Verified       bool   `json:"verified"` // sourced scope/stacking, not runtime attribution
	Source         string `json:"source"`
	Note           string `json:"note"`
}
type Candidates struct {
	Metadata
	Encounters []Candidate `json:"encounters"`
}
type Candidate struct {
	Name      string  `json:"name"`
	Raid      string  `json:"raid"`
	Abilities []Spell `json:"abilities"`
	Source    string  `json:"source"`
	Note      string  `json:"note"`
}
type Encounters struct {
	Metadata
	DefaultTargetRule string          `json:"default_target_rule"`
	Encounters        []EncounterRule `json:"encounters"`
}

// BossUnits replaces R4's maximum-health heuristic when nonempty; selectors
// identify NPC ids only, not names or per-pull GUIDs. TargetRule is a separate
// output policy and MUST NOT change which units supply the tank swing denominator.
type EncounterRule struct {
	ID        int64              `json:"id"`
	Name      string             `json:"name"`
	Source    string             `json:"source"`
	BossUnits []CreatureSelector `json:"boss_units"`
	// MeleeUnits are boss-side units whose swings are the tank's boss melee
	// (melee exposure and the tank role) without being damage targets: boss
	// damage, Output, aggro and the death rules read BossUnits alone. A unit
	// is never in both lists.
	MeleeUnits []CreatureSelector `json:"melee_units,omitempty"`
	TargetRule *TargetRule        `json:"target_rule,omitempty"`
	Mechanics  []Mechanic         `json:"mechanics"`
	// ThreatResetSpellIDs drop the boss's threat: a boss swing on a non-tank
	// within ThreatResetMs after one of them is not an aggro episode. Both are
	// set together or both absent.
	ThreatResetSpellIDs []int64 `json:"threat_reset_spell_ids,omitempty"`
	ThreatResetMs       *int64  `json:"threat_reset_ms,omitempty"`
	// DispelCreditOff: removals on this encounter that earn no dispel credit.
	DispelCreditOff []DispelCreditOff `json:"dispel_credit_off,omitempty"`
}

// DispelCreditOff withholds dispel credit when one of the Removers (the
// removing spell ids) takes Aura off a player. The removal still claims the
// application, so nobody else is credited for it.
type DispelCreditOff struct {
	Aura     int64       `json:"aura"`
	Removers []int64     `json:"removers"`
	Source   SpellSource `json:"source"` // real Forever log evidence
}
type CreatureSelector struct {
	ID     int64  `json:"id"`
	Name   string `json:"name,omitempty"` // optional label, never a matching key
	Source string `json:"source"`
}
type TargetRule struct {
	Mode  string             `json:"mode"` // boss_only or boss_and_units
	Units []CreatureSelector `json:"units"`
}
type Mechanic struct {
	ID              string      `json:"id"`
	Spell           Spell       `json:"spell"`
	Avoidable       bool        `json:"avoidable"`
	Roles           []string    `json:"roles"` // empty means every role; key remains required
	AffectedPlayers string      `json:"affected_players"`
	ValidResponse   string      `json:"valid_response"`
	EvidenceSource  SpellSource `json:"evidence_source"` // real Forever log evidence, not a datamine
	// Charge "carrier": a hit from CarrierSpellIDs on a player who does not
	// hold CarrierAura is charged to the one player holding it (the hit's
	// source when that is a holder). The carrier's own hit is free. Hits less
	// than GraceMs after the application are free (one at exactly GraceMs is
	// charged); LingerMs keeps a holder for that long
	// after the aura's removal (an explosion logged just after the mark fades);
	// MaxChargePerApplication caps the charges of one application (null: none).
	// A carrier mechanic is never Avoidable per spell id.
	Charge                  string  `json:"charge,omitempty"`
	CarrierAura             int64   `json:"carrier_aura,omitempty"`
	CarrierSpellIDs         []int64 `json:"carrier_spell_ids,omitempty"`
	GraceMs                 *int64  `json:"grace_ms,omitempty"`
	LingerMs                *int64  `json:"linger_ms,omitempty"`
	MaxChargePerApplication *int64  `json:"max_charge_per_application,omitempty"`
	// Per-hit admission for an avoidable mechanic (E7: the log decides which
	// hits a player could have avoided). ReactionMs: a hit counts only when
	// the same player took a hit of the same spell at most ReactionMs earlier,
	// so the first hit of a stay is the warning and only staying is charged.
	// ExemptAura/ExemptAfterMs: a hit does not count while the player holds
	// ExemptAura or within ExemptAfterMs of its removal (a required dip, such
	// as washing a debuff off in the hazard).
	ReactionMs    *int64 `json:"reaction_ms,omitempty"`
	ExemptAura    int64  `json:"exempt_aura,omitempty"`
	ExemptAfterMs *int64 `json:"exempt_after_ms,omitempty"`
	// MinReactionMs (with ReactionMs): a repeat counts only when the earlier
	// hit was at least this long before it, so two pools landing together are
	// one warning, not a stay.
	MinReactionMs *int64 `json:"min_reaction_ms,omitempty"`
	// LockAuras/LockAfterMs: compulsory movement locks (a stun or root). A hit
	// is not charged while the victim (or, for a carrier mechanic, the carrier)
	// holds one of LockAuras or within LockAfterMs of its removal; the lock
	// also ends a reaction stay, so the first hit after it is a fresh warning.
	// Hits before the lock are judged as usual.
	LockAuras   []int64 `json:"lock_auras,omitempty"`
	LockAfterMs *int64  `json:"lock_after_ms,omitempty"`
	// OnePerSource: one admitted hit per (spell, source unit, player) per
	// fight. A second contact from the same unit (the same boulder rolling
	// through a player twice) is not charged; another unit of the spell is.
	OnePerSource bool `json:"one_per_source,omitempty"`
}

// ChargeCarrier is Mechanic.Charge for a carrier mechanic.
const ChargeCarrier = "carrier"

type Consumables struct {
	Metadata
	Categories []string `json:"categories"`
}
type RealmLabels struct {
	Metadata
	Labels []string `json:"labels"`
}
type Instances struct {
	Metadata
	RaidGroupSizeAbove int64      `json:"raid_group_size_above"`
	Instances          []Instance `json:"instances"`
}
type Instance struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Source string `json:"source"`
}
