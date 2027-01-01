// Package model holds the plain types every Relax Raid package shares. It imports nothing outside the
// standard library and nothing from the raid tree, so engines (fights, death, score) can be tested with
// built values and never depend on the log format.
//
// Rules carried by these types (PLAN.md section 4, contracts 10 to 15):
//   - An actor's name is the string the log wrote, whole. Nothing in this package splits it.
//   - An optional number is an Opt; an absent value is never zero.
//   - Only a UNIT_DIED whose last field is 0 is a death (feign death writes 1).
//   - A swing names its stream; totals read the landed stream only.
//   - RaidNight and DungeonRun are unrelated types, so a night scorer cannot take a dungeon run.
package model

// Actor is a unit as the log writes it.
type Actor struct {
	ID      string // as logged, e.g. "Player-6940-0001ABCD"
	Name    string // as logged, whole. Never split. May be "".
	Flags   uint32
	OwnerID string // "" when unknown
}

// Kind is one value per event family.
type Kind uint8

const (
	Other Kind = iota
	Damage
	Missed
	Heal
	Absorb
	CastStart
	CastSuccess
	CastFailed
	AuraApplied
	AuraRemoved
	AuraRefresh
	AuraDose
	AuraBroken
	Interrupt
	Dispel
	Energize
	Summon
	Resurrect
	UnitDied
	PartyKill
	EncounterStart
	EncounterEnd
	ZoneChange
	CombatantInfo
	Header
	kindCount // not a kind: the number of kinds
)

var kindNames = [...]string{
	Other: "Other", Damage: "Damage", Missed: "Missed", Heal: "Heal", Absorb: "Absorb",
	CastStart: "CastStart", CastSuccess: "CastSuccess", CastFailed: "CastFailed",
	AuraApplied: "AuraApplied", AuraRemoved: "AuraRemoved", AuraRefresh: "AuraRefresh", AuraDose: "AuraDose",
	AuraBroken: "AuraBroken", Interrupt: "Interrupt", Dispel: "Dispel", Energize: "Energize", Summon: "Summon",
	Resurrect: "Resurrect", UnitDied: "UnitDied", PartyKill: "PartyKill", EncounterStart: "EncounterStart",
	EncounterEnd: "EncounterEnd", ZoneChange: "ZoneChange", CombatantInfo: "CombatantInfo", Header: "Header",
}

// Kinds lists every kind, in order.
func Kinds() []Kind {
	out := make([]Kind, 0, int(kindCount))
	for k := Kind(0); k < kindCount; k++ {
		out = append(out, k)
	}
	return out
}

func (k Kind) String() string {
	if int(k) < len(kindNames) && kindNames[k] != "" {
		return kindNames[k]
	}
	return "Kind(?)"
}

// Stream separates the two swing streams the log writes; they are not copies of each other.
type Stream uint8

const (
	StreamNone Stream = iota
	SwingSource
	SwingLanded
)

// Opt is an optional number; absent is never zero.
type Opt struct {
	V       int64
	Present bool
}

// Some returns a present value.
func Some(v int64) Opt { return Opt{V: v, Present: true} }

// Event is one decoded log line.
type Event struct {
	TimeMs                     int64 // local wall time in ms since the Unix epoch, as written
	OffsetH                    int8  // the writer's UTC offset in whole hours
	Line                       int64 // line number in the source file
	Kind                       Kind
	Sub                        Sub `json:"-"` // exact log subevent; zero when unknown; json:"-" as Periodic (criticalBytes unchanged)
	Stream                     Stream
	Again                      Again `json:"-"` // deaths and killing hits: what the run remembers of his last death; json:"-" as Periodic, in Event padding
	Src, Dst                   Actor
	SpellID                    int64
	SpellName                  string
	Amount, Overkill, Absorbed Opt
	Crit                       bool
	Periodic                   bool       `json:"-"` // a SPELL_PERIODIC_* line; json:"-" keeps it out of raidworker criticalBytes (Safety hash, fight selection identical to main)
	School                     uint8      `json:"-"` // the spell's school mask as logged; 0 when the line has no spell school; json:"-" as Periodic
	Crushing                   bool       `json:"-"` // damage lines: the crushing flag (suffix field 10); json:"-" as Periodic, in Event padding
	Blocked                    uint32     `json:"-"` // damage lines: the partly blocked amount (suffix field 6); 0 when none or not a uint32; json:"-" as Periodic, in Event padding
	HP, HPMax                  Opt        // of InfoUnit
	InfoUnit                   string     // the unit id the advanced block describes
	X, Y                       Opt        // fixed point, 1/100 yard
	DiedFlag                   Opt        // UNIT_DIED's last field; only V==0 is a death
	ExtraSpellID               Opt        // the interrupted, dispelled or absorbing spell
	Offset, Len                int64      // byte position of the line in the source, and its length with the line ending
	Power, PowerMax            Opt        // of InfoUnit, from the advanced block (model addendum 2)
	PowerType                  Opt        // the power type number as logged; Opt because 0 (mana) is a real type
	Overheal                   Opt        // heal lines only
	MissType                   string     // the miss word as logged (ABSORB, DODGE, ...); "" on other kinds
	AuraType                   string     // BUFF, DEBUFF or ""
	InfoOwnerID                string     // the owner field of the advanced block; "" when not filled
	Enc                        *Encounter // EncounterStart and EncounterEnd only
	Zone                       *Zone      // ZoneChange only
	Info                       *Combatant // CombatantInfo only
	Raw                        []string   // Other, CombatantInfo and Header only
	Caster                     Actor      // Absorb only: the shield\'s caster (Src is the attacker, Dst the shielded unit)
}

// Again is what a run remembers of a player when it reads a death line of his
// (or a killing hit on him): package fights fills it from the lines since his
// last death in the run, across its pulls. It sits on the event and not in a
// list of positions, so a reader that sorts the events keeps the right line,
// and it is exported, so the log browser's store (gob) keeps it.
// Package cfg reads it (Unproven, PriestDeaths).
type Again uint8

const (
	// NoLife: a second death line with no sign of life since the one before.
	NoLife Again = 1 << iota
	// SpiritOnly: the same, but he showed signs a priest's spirit shows too
	// (health, a cast, a buff) while it could still be up. They prove a life
	// for anyone but a priest.
	SpiritOnly
	// InSpirit: nothing proves that he lives again, and a priest's spirit can
	// have lasted until this line, so for a priest the line only ends it. That
	// death is counted already, at his line before or at the hit in an earlier
	// pull.
	InSpirit
	// Corpse: a hit at 0 health on a player an earlier pull left dead.
	Corpse
)

// Has reports whether any of the marks m is set.
func (a Again) Has(m Again) bool { return a&m != 0 }

// Encounter is what an ENCOUNTER_START or ENCOUNTER_END line carries.
type Encounter struct {
	ID         int64
	Name       string
	Difficulty int64
	GroupSize  int64
	InstanceID Opt // on the start line only
	Success    Opt // on the end line only
	FightMs    Opt // on the end line only: the server's fight length
}

// Zone is what a ZONE_CHANGE line carries.
type Zone struct {
	InstanceID int64 // 0 is the open world
	Name       string
	Difficulty int64
}

// IsDeath reports a real death: UNIT_DIED with its last field present and 0.
func (e Event) IsDeath() bool {
	return e.Kind == UnitDied && e.DiedFlag.Present && e.DiedFlag.V == 0
}

// RunKind is the kind of a run.
type RunKind uint8

const (
	RunUnknown RunKind = iota
	RunRaid
	RunDungeon
)

// Fight is one pull, bounded by its encounter lines when it has them.
type Fight struct {
	ID             string // hash of content, set by fights; never a counter
	EncounterID    int64  // 0 for a trash pull
	Name           string
	StartMs, EndMs int64
	Success        Opt // from ENCOUNTER_END only
	Partial        bool
	GroupSize      int // raw encounter metadata; also used for stable fight identity
	Events         []Event
	Boss           bool
	InstanceID     int64 // from ENCOUNTER_START; 0 means open world or no start line
	RunInstanceID  int64 `json:"-"` // segmentation context; never part of fight identity
	RunContext     bool  `json:"-"` // set with RunInstanceID: the fight was read inside a run (AdmissionKind)
	DifficultyID   int64
	DurationMs     Opt // the server's fight length; never EndMs minus StartMs
	Players        []Actor
	Combatants     []Combatant
	Owners         map[string]string // pet or guardian id -> owner id
	Unowned        []string          // pet or guardian ids whose owner is not known
	BossUnits      []string          // unit ids
	// PrepAuras is scoring-only evidence at pull, not a change to the log.
	PrepAuras map[string][]int64 `json:"-"`
	// MeleeUnits are the encounter's melee units seen in the pull (unit ids,
	// sorted, none a boss unit): their swings are boss melee for the tank
	// role and W3 only. Boss damage, Output, aggro and deaths read BossUnits.
	MeleeUnits []string          `json:",omitempty"`
	Roles      map[string]string // player id -> "tank", "healer" or "dps"
	// OffTanks (1.9.11 R2): dps-role players who tanked adds on this raid boss
	// pull under a tank marker; output and activity are not built for them.
	OffTanks map[string]bool   `json:",omitempty"`
	Specs    map[string]string // player id -> spec id "<CLASS>.<spec>" (PLAN 4A row 16); missing means unknown
	Classes  map[string]string // player id -> resolved fight class; missing means unknown
	// Priests are the players the whole run's log shows to be priests, by talents,
	// else by casts; nil in a fight read outside a run. The prep report has no
	// say: the worker does not have it. Only the spirit rules (cfg) read it.
	Priests       map[string]bool   `json:"-"`
	TalentClasses map[string]string // retained provenance for night-level precedence; not a wire field
	Offset, Len   int64             // the fight's byte range in the source log: first line's Offset to last line's end

	ObservedGroupSize int // distinct group-affiliated Player GUIDs plus this fight's combatants
}

// DroppedPull records a boss wipe that scoring left out of the night because
// fewer than scoring.night.drop_wipe_observed_below of the players present
// engaged in it (scoring 1.8.0). Observed players took an active action inside
// the pull (a cast, an attack, a direct heal, an interrupt or a dispel; not an
// aura change or a resource tick); Present is the pull's player list. Kills are never dropped.
type DroppedPull struct {
	FightID     string
	EncounterID int64
	StartMs     int64
	DurationMs  Opt
	Observed    int
	Present     int
}

// Combatant is a decoded COMBATANT_INFO line; fields not understood are kept raw.
type Combatant struct {
	PlayerID string
	Stats    []int64
	Talents  [][3]int64
	Gear     []GearSlot
	Auras    []Aura
	Raw      []string
}

// GearSlot is one worn item.
type GearSlot struct {
	ItemID, ItemLevel int64
	Extra             []string
}

// Aura is one aura present at the pull.
type Aura struct {
	CasterID        string
	SpellID, Stacks int64
}

// Death is one classified death.
type Death struct {
	Player     Actor
	TimeMs     int64
	FightID    string
	Cause      string
	Evidence   []int64
	Confidence string   // "high", "medium" or "low" (PLAN 4A row 3)
	OwnerKind  string   // "player", "healers", "nobody" or "undecided" (4A row 4)
	Owners     []string // names as logged: the one player, or every healer charged; empty otherwise
	// SuggestedCause: for Cause "unresolved", one of the six other causes or "" (written as null); for any
	// other cause always "" (the field is absent from the file). 4A row 5.
	SuggestedCause string
	// Note: why an unhealed death charged nobody (scoring 1.10.5: "no rescue
	// window", "range unknown", "no healer able to rescue"); "" otherwise.
	Note string
}

// Wipe is R6's wipe summary for one fight (REQ-DTH-06).
type Wipe struct {
	FightID    string
	FirstDeath int   // index into the fight's deaths
	Following  []int // deaths inside the config window
}

// Source is the raw log a night was parsed from (4A row 19).
type Source struct {
	SHA256 string
	Bytes  int64
}

// Evidence is one part's evidence in one fight (4A row 9).
type Evidence struct {
	Text   string
	Counts map[string]int64
	AtMs   []int64
}

// Part is one scored part. Scores are integers so rounding happens once, in score.
// OutputFormUnclear is the card label of a DRUID.feral player's output on a
// pull whose form is unclear (1.9.12 bear lookup, N3): the part is not
// applicable there and leaves the weight like a not-built part.
const OutputFormUnclear = "Output not scored: form changed during this pull"

// OutputNotApplicable reports the N3 not-applicable output part. It is derived
// from the part's fields, so stored results keep their shape.
func (p Part) OutputNotApplicable() bool {
	return p.Name == "output" && !p.Tenths.Present && !p.NotBuilt && p.Evidence.Text == OutputFormUnclear
}

type Part struct {
	Name            string
	Tenths          Opt // score times 10; unset means not measured (4A row 7)
	Evidence        Evidence
	Coverage        int    // hundredths, 0 to 100; 0 when not set
	Provisional     bool   // fewer baseline samples than the configured minimum; false when not set
	Baseline        string // "own", "guild", "role", dated external baseline or ""
	BaselineEntries Opt    // sample count only when an external cell applied
	NotBuilt        bool   // no configured measures; excluded from the role weight total
}

// FightScore is R7's output for one player in one fight.
type FightScore struct {
	FightID        string
	PlayerID       string
	Role           string
	Tenths         Opt // unset means "not enough data" (4A row 15)
	Coverage       int // hundredths, 0 to 100
	Parts          []Part
	Flags          []string // the closed list of 4A row 8
	UnrankedReason string   // core part missing: the fight adds no coverage or points to the night
}

// NightScore is R7's output for one player over a night or run.
type NightScore struct {
	PlayerID       string
	Tenths         Opt
	Coverage       int
	Rank           Opt    // unset for "not enough data" and in a dungeon run (4A rows 6, 13)
	Baseline       string // which baseline was used (REQ-OFF-01)
	Fights         []FightScore
	UnrankedReason string // fixed, name-free explanation; empty for ranked nights
	// MetadataSkipped leaves fight detail intact while scoping night labels to contributing rows.
	MetadataSkipped map[string]bool `json:"-"`
}

// PrepReport is one member's prep report (PLAN contract 3, DESIGN 10.1): written by prep, read by score.
// It carries everything the addon sends, because bag contents cannot be recovered after the night.
type PrepReport struct {
	Protocol, Level       int64
	AddonVersion, Name    string
	Class                 string
	PlayedAtLevelS        Opt              // unset means unreadable
	Consumables           []PrepConsumable // in bags; empty with ConsumablesUnreadable set means unreadable
	ConsumablesUnreadable bool
	BetterGear            []PrepGear // better items in bags, one row per slot
	GearChecked           bool       // false: "not checked" (Coach or its data absent)
	GearUnreadable        bool       // checked, but the answer could not be read
	NotScored             []int64    // checked slots whose worn item could not be scored (Forever customs); listed, not blanked
	Reason                string     // "join", "ready" or "encounter"
	SenderClock, Stamped  int64
}

// PrepConsumable is one consumable in bags: its category, item id and count.
type PrepConsumable struct {
	Category      string
	ItemID, Count int64
}

// PrepGear is one better-gear slot: the worn item id and the better item id in bags.
type PrepGear struct {
	Slot, WornID, BagID int64
}

// RaidNight holds runs of kind RunRaid only.
type RaidNight struct {
	Fights     []Fight
	Roster     []Actor
	Partial    bool
	Logger     Actor // the player whose lines carry the "mine" flag; empty if none
	StartMs    int64
	OffsetH    int8
	Build      string // from the header line
	LogVersion int64
	Advanced   bool // advanced logging on, by field count
	Source     Source
}

// DungeonRun is one run of kind RunDungeon.
type DungeonRun struct {
	Fights     []Fight
	Roster     []Actor
	InstanceID int64
	Partial    bool
	Logger     Actor // the player whose lines carry the "mine" flag; empty if none
	StartMs    int64
	OffsetH    int8
	Build      string // from the header line
	LogVersion int64
	Advanced   bool // advanced logging on, by field count
	Source     Source
}
