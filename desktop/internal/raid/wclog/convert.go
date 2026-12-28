package wclog

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	melee    = 1 // Warcraft Logs' ability id for a weapon swing
	falling  = 3
	autoShot = 75
	noGUID   = "0000000000000000"
	noUnit   = noGUID + ",nil,0x80000000,0x80000000"
)

//go:embed data.json
var dataJSON []byte

// data holds what the API leaves out and the unit flags the game writes.
var data = func() (d struct {
	MaxResponseBytes int64
	// EncounterZones: Warcraft Logs gives these encounters no game zone. Its
	// fight list numbers Onyxia 251084; her start event says 1084.
	EncounterZones map[int64]struct {
		ID   int64
		Name string
	}
	Flags struct{ GroupPlayer, OtherPlayer, EnemyPlayer, GroupPet, OtherPet, EnemyPet, FriendlyNPC, EnemyNPC string }
}) {
	if err := json.Unmarshal(dataJSON, &d); err != nil {
		panic("wclog data.json: " + err.Error())
	}
	return d
}()

var spellRank = regexp.MustCompile(` \(Rank \d+\)$`)

type fightUnits struct {
	*Fight
	zone          int64
	zoneName      string
	group         map[int64]bool
	enemyPlayers  map[int64]bool
	friendlyNPCs  map[int64]bool
	enemyNPCs     map[int64]bool
	enemyPets     map[int64]bool
	encounterFrom float64
}

// Writer turns a report's events, in order, into combat log lines.
type Writer struct {
	w         *bufio.Writer
	report    Report
	zone      *time.Location
	actors    map[int64]Actor
	abilities map[int64]Ability
	fights    map[int64]*fightUnits
	fight     *fightUnits
	inZone    int64
	started   bool
	at        float64
	// Unknown counts event types that have no combat log line here.
	Unknown map[string]int
}

func set(ids []int64) map[int64]bool {
	out := map[int64]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func refs(units []unitRef) map[int64]bool {
	out := map[int64]bool{}
	for _, u := range units {
		out[u.ID] = true
	}
	return out
}

// NewWriter writes times in zone, as a PC there would have logged them.
func NewWriter(w io.Writer, r Report, zone *time.Location) *Writer {
	c := &Writer{w: bufio.NewWriter(w), report: r, zone: zone, actors: map[int64]Actor{}, abilities: map[int64]Ability{},
		fights: map[int64]*fightUnits{}, inZone: -1, Unknown: map[string]int{}}
	for _, a := range r.MasterData.Actors {
		c.actors[a.ID] = a
	}
	for _, a := range r.MasterData.Abilities {
		c.abilities[a.GameID] = a
	}
	for i := range r.Fights {
		f := &r.Fights[i]
		u := &fightUnits{Fight: f, group: set(f.FriendlyPlayers), enemyPlayers: set(f.EnemyPlayers), friendlyNPCs: refs(f.FriendlyNPCs), enemyNPCs: refs(f.EnemyNPCs), enemyPets: refs(f.EnemyPets)}
		if f.GameZone != nil {
			u.zone, u.zoneName = f.GameZone.ID, f.GameZone.Name
		} else if z, ok := data.EncounterZones[max(f.Encounter, f.Original)]; ok {
			u.zone, u.zoneName = z.ID, z.Name
		}
		c.fights[f.ID] = u
	}
	return c
}

// quote writes a name as the log does; a line break could forge a line.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", " ", "\r", " ").Replace(s) + `"`
}

func (c *Writer) line(parts ...any) {
	at := time.UnixMilli(int64(c.report.StartTime + c.at)).In(c.zone)
	_, offset := at.Zone()
	fmt.Fprintf(c.w, "%s%d  ", at.Format("1/2/2006 15:04:05.000"), int((time.Duration(offset) * time.Second).Hours()))
	for i, p := range parts {
		if i > 0 {
			c.w.WriteByte(',')
		}
		fmt.Fprint(c.w, p)
	}
	c.w.WriteString("\r\n")
}

func (c *Writer) guid(id, instance int64) string {
	a, ok := c.actors[id]
	if !ok || id <= 0 {
		return noGUID
	}
	switch a.Type {
	case "Player":
		return fmt.Sprintf("Player-0-%08X", a.GameID)
	case "Pet":
		return fmt.Sprintf("Pet-0-0-%d-0-%d-%010X", c.fight.zone, a.GameID, id<<16|int64(uint16(instance)))
	}
	return fmt.Sprintf("Creature-0-0-%d-0-%d-%010X", c.fight.zone, a.GameID, id<<16|int64(uint16(instance)))
}

func (c *Writer) unit(id, instance int64) string {
	a, ok := c.actors[id]
	if !ok || id <= 0 {
		return noUnit
	}
	name, flags := a.Name, data.Flags.EnemyNPC
	switch {
	case a.Type == "Player":
		// The game writes "First Last" of realm R in region E as First-Last-R-E.
		name = strings.ReplaceAll(name, " ", "-")
		if a.Server != "" {
			name += "-" + a.Server
			if c.report.Region.Slug != "" {
				name += "-" + strings.ToUpper(c.report.Region.Slug)
			}
		}
		flags = data.Flags.OtherPlayer
		if c.fight.group[id] {
			flags = data.Flags.GroupPlayer
		} else if c.fight.enemyPlayers[id] {
			flags = data.Flags.EnemyPlayer
		}
	case a.Type == "Pet":
		flags = data.Flags.OtherPet
		if c.fight.group[a.PetOwner] {
			flags = data.Flags.GroupPet
		} else if c.fight.enemyPets[id] {
			flags = data.Flags.EnemyPet
		}
	case c.fight.friendlyNPCs[id] && !c.fight.enemyNPCs[id]: // a boss can be on both lists: an enemy
		flags = data.Flags.FriendlyNPC
	}
	return fmt.Sprintf("%s,%s,%s,0x80000000", c.guid(id, instance), quote(name), flags)
}

func (c *Writer) school(id int64) int64 {
	v, _ := strconv.ParseInt(c.abilities[id].Type, 10, 64)
	return v
}

func (c *Writer) spellName(id int64) string {
	return quote(spellRank.ReplaceAllString(c.abilities[id].Name, ""))
}

func (c *Writer) spell(id int64) string {
	return fmt.Sprintf("%d,%s,0x%x", id, c.spellName(id), c.school(id))
}

// info is the advanced block of 19 fields, or nothing when the event has none.
func (c *Writer) info(e *Event) []any {
	id, instance := e.Source, e.SourceInstance
	switch e.ResourceActor {
	case 1:
	case 2:
		id, instance = e.Target, e.TargetInstance
	default:
		return nil
	}
	owner := noGUID
	if a := c.actors[id]; a.PetOwner > 0 {
		owner = c.guid(a.PetOwner, 0)
	}
	var r resource
	if len(e.Resources) > 0 {
		r = e.Resources[0]
	}
	hundredths := func(v int64) string { return fmt.Sprintf("%.2f", float64(v)/100) }
	return []any{c.guid(id, instance), owner, e.HP, e.HPMax, e.AttackPower, e.SpellPower, e.Armor, e.Shield, 0, 0,
		r.Type, int64(r.Amount), int64(r.Max), int64(r.Cost), hundredths(e.X), hundredths(e.Y), e.MapID, fmt.Sprintf("%.4f", float64(e.Facing)/100), e.Level}
}

// enter follows the report into a fight, and into its zone when that changed.
func (c *Writer) enter(e *Event) error {
	f := c.fights[e.Fight]
	if f == nil {
		return fmt.Errorf("the report has an event for pull %d, which it does not list", e.Fight)
	}
	c.fight = f
	if f.zone != c.inZone {
		c.inZone = f.zone
		difficulty := 0
		if f.zone > 1 {
			difficulty = 1 // the report does not say which; any but 0 is an instance
		}
		c.line("ZONE_CHANGE", f.zone, quote(f.zoneName), difficulty)
	}
	return nil
}

func flag(b bool) string {
	if b {
		return "1"
	}
	return "nil"
}

func reach(aoe bool) string {
	if aoe {
		return "AOE"
	}
	return "ST"
}

// Write adds one page of events.
func (c *Writer) Write(events []Event) error {
	for i := range events {
		e := &events[i]
		c.at = e.Timestamp
		if !c.started {
			c.started = true
			c.line("COMBAT_LOG_VERSION", 22, "ADVANCED_LOG_ENABLED", 1, "BUILD_VERSION", "1.60.1", "PROJECT_ID", 18)
			c.line(Marker, c.report.Code)
		}
		if c.fight == nil || c.fight.ID != e.Fight {
			if err := c.enter(e); err != nil {
				return err
			}
		}
		c.event(e)
	}
	return nil
}

// WriteJSON is Write for a page as the API returns it.
func (c *Writer) WriteJSON(page json.RawMessage) error {
	var events []Event
	if err := json.Unmarshal(page, &events); err != nil {
		return fmt.Errorf("Warcraft Logs returned events this app cannot read: %w", err)
	}
	return c.Write(events)
}

func (c *Writer) Close() error { return c.w.Flush() }

func (c *Writer) event(e *Event) {
	src, dst := c.unit(e.Source, e.SourceInstance), c.unit(e.Target, e.TargetInstance)
	with := func(name string, tail ...any) { c.line(append([]any{name, src, dst}, tail...)...) }
	advanced := func(name string, tail ...any) {
		with(name, append(append([]any{c.spell(e.Ability)}, c.info(e)...), tail...)...)
	}
	aura := func(name, kind string) { with(name, c.spell(e.Ability), kind) }
	dose := func(name, kind string) { with(name, c.spell(e.Ability), kind, e.Stack) }
	kind := "DEBUFF"
	if e.IsBuff {
		kind = "BUFF"
	}
	switch e.Type {
	case "encounterstart":
		c.fight.encounterFrom = e.Timestamp
		c.line("ENCOUNTER_START", e.EncounterID, quote(e.Name), e.Difficulty, e.Size, c.fight.zone)
	case "encounterend":
		kill := 0
		if e.Kill {
			kill = 1
		}
		c.line("ENCOUNTER_END", e.EncounterID, quote(e.Name), e.Difficulty, e.Size, kill, int64(e.Timestamp-c.fight.encounterFrom))
	case "combatantinfo":
		c.combatant(e)
	case "damage":
		c.damage(e, with)
	case "heal":
		name := "SPELL_HEAL"
		if e.Tick {
			name = "SPELL_PERIODIC_HEAL"
		}
		// The log's amount includes the overheal; Warcraft Logs takes it out.
		total := e.Amount + e.Overheal
		advanced(name, total, total, e.Overheal, e.Absorbed, flag(e.HitType == 2))
	case "absorbed":
		line := []any{"SPELL_ABSORBED", c.unit(e.Attacker, e.AttackerInstance), dst}
		if e.ExtraAbility > melee {
			line = append(line, c.spell(e.ExtraAbility))
		}
		c.line(append(line, src, c.spell(e.Ability), e.Amount, e.Amount, "nil")...)
	case "cast":
		if !e.Melee { // a swing's own lines say it
			advanced("SPELL_CAST_SUCCESS")
		}
	case "begincast":
		c.line("SPELL_CAST_START", src, noUnit, c.spell(e.Ability))
	case "resourcechange":
		advanced("SPELL_ENERGIZE", e.ResourceChange, e.Waste, e.ResourceChangeType, e.MaxResource)
	case "drain":
		advanced("SPELL_DRAIN", -e.ResourceChange, e.ResourceChangeType, e.OtherChange, e.MaxResource)
	case "leech":
		advanced("SPELL_PERIODIC_LEECH", e.ResourceChange, e.ResourceChangeType, e.OtherChange, e.MaxResource)
	case "applybuff":
		aura("SPELL_AURA_APPLIED", "BUFF")
	case "applydebuff":
		aura("SPELL_AURA_APPLIED", "DEBUFF")
	case "removebuff":
		aura("SPELL_AURA_REMOVED", "BUFF")
	case "removedebuff":
		aura("SPELL_AURA_REMOVED", "DEBUFF")
	case "refreshbuff":
		aura("SPELL_AURA_REFRESH", "BUFF")
	case "refreshdebuff":
		aura("SPELL_AURA_REFRESH", "DEBUFF")
	case "applybuffstack":
		dose("SPELL_AURA_APPLIED_DOSE", "BUFF")
	case "applydebuffstack":
		dose("SPELL_AURA_APPLIED_DOSE", "DEBUFF")
	case "removebuffstack":
		dose("SPELL_AURA_REMOVED_DOSE", "BUFF")
	case "removedebuffstack":
		dose("SPELL_AURA_REMOVED_DOSE", "DEBUFF")
	case "aurabroken":
		if e.ExtraAbility <= melee {
			aura("SPELL_AURA_BROKEN", kind)
			return
		}
		with("SPELL_AURA_BROKEN_SPELL", c.spell(e.Ability), e.ExtraAbility, c.spellName(e.ExtraAbility), c.school(e.ExtraAbility), kind)
	case "dispel":
		with("SPELL_DISPEL", c.spell(e.Ability), e.ExtraAbility, c.spellName(e.ExtraAbility), c.school(e.ExtraAbility), kind)
	case "interrupt":
		with("SPELL_INTERRUPT", c.spell(e.Ability), e.ExtraAbility, c.spellName(e.ExtraAbility), c.school(e.ExtraAbility))
	case "summon":
		with("SPELL_SUMMON", c.spell(e.Ability))
	case "resurrect":
		with("SPELL_RESURRECT", c.spell(e.Ability))
	case "extraattacks":
		with("SPELL_EXTRA_ATTACKS", c.spell(e.Ability), e.ExtraAttacks)
	case "instakill":
		with("SPELL_INSTAKILL", c.spell(e.Ability), 0)
	case "death":
		feign := 0
		if e.Feign {
			feign = 1
		}
		c.line("UNIT_DIED", noUnit, dst, feign)
	default:
		c.Unknown[e.Type]++
	}
}

func (c *Writer) damage(e *Event, with func(string, ...any)) {
	if e.Amount == 0 && e.Overkill == 0 {
		c.miss(e, with)
		return
	}
	overkill := int64(-1)
	if e.Overkill > 0 {
		overkill = e.Overkill
	}
	// The log's amount includes the overkill; Warcraft Logs takes it out.
	hit := []any{e.Amount + e.Overkill, max(e.Unmitigated, e.Amount), overkill, c.school(e.Ability), e.Resisted, e.Blocked, e.Absorbed,
		flag(e.HitType == 2 || e.HitType == 5 || e.HitType == 17), flag(e.HitType == 6), flag(e.HitType == 15)}
	info := c.info(e)
	switch {
	case e.Ability == melee:
		// The game writes a swing twice: as swung and as landed. The advanced
		// block here describes the target, so only the landed line has one.
		with("SWING_DAMAGE", hit...)
		with("SWING_DAMAGE_LANDED", append(info, hit...)...)
	case e.Ability == falling && e.Source <= 0:
		with("ENVIRONMENTAL_DAMAGE", append(append(info, "Falling"), hit...)...)
	default:
		name := "SPELL_DAMAGE"
		if e.Tick {
			name = "SPELL_PERIODIC_DAMAGE"
		} else if e.Ability == autoShot {
			name = "RANGE_DAMAGE"
		}
		with(name, append(append(append([]any{c.spell(e.Ability)}, info...), hit...), reach(e.IsAoE))...)
	}
}

var missNames = map[int64]string{0: "MISS", 7: "DODGE", 8: "PARRY", 10: "IMMUNE", 14: "RESIST"}

func (c *Writer) miss(e *Event, with func(string, ...any)) {
	name := missNames[e.HitType]
	if name == "" {
		name = "RESIST" // a hit that did nothing
	}
	tail := []any{name, "nil"}
	if e.Absorbed > 0 {
		tail = []any{"ABSORB", "nil", e.Absorbed, max(e.Unmitigated, e.Absorbed), "nil"}
	} else if e.HitType == 4 {
		tail = []any{"BLOCK", "nil", e.Blocked}
	}
	switch {
	case e.Ability == melee:
		with("SWING_MISSED", tail...)
	case e.Tick:
		with("SPELL_PERIODIC_MISSED", append(append([]any{c.spell(e.Ability)}, tail...), reach(e.IsAoE))...)
	case e.Ability == autoShot: // no reach field, and none for a blocked amount
		if tail[0] == "BLOCK" {
			tail = tail[:2]
		}
		with("RANGE_MISSED", append([]any{c.spell(e.Ability)}, tail...)...)
	default:
		with("SPELL_MISSED", append(append([]any{c.spell(e.Ability)}, tail...), reach(e.IsAoE))...)
	}
}

func (c *Writer) combatant(e *Event) {
	var talents, gear, auras []string
	for _, t := range e.Talents {
		talents = append(talents, fmt.Sprintf("(%d,%d,%d)", t.Node, t.ID, t.Rank))
	}
	for _, g := range e.Gear {
		enchants := "()"
		if g.Permanent != 0 || g.Temporary != 0 || g.OnUse != 0 {
			enchants = fmt.Sprintf("(%d,%d,%d)", g.Permanent, g.Temporary, g.OnUse)
		}
		gear = append(gear, fmt.Sprintf("(%d,%d,%s,(),())", g.ID, g.Level, enchants))
	}
	for _, a := range e.Auras {
		auras = append(auras, fmt.Sprintf("%s,%d,%d", c.guid(a.Source, 0), a.Ability, a.Stacks))
	}
	list := func(parts []string) string { return "[" + strings.Join(parts, ",") + "]" }
	s := e.Stats
	c.line("COMBATANT_INFO", c.guid(e.Source, 0), s.Faction, s.Strength, s.Agility, s.Stamina, s.Intellect, s.Spirit, s.Dodge, s.Parry, s.Block,
		s.CritMelee, s.CritRanged, s.CritSpell, s.Speed, s.Leech, s.HasteMelee, s.HasteRanged, s.HasteSpell, s.Avoidance, s.Mastery,
		s.VersDamage, s.VersHealing, s.VersReduction, e.Armor, s.Spec, list(talents), "(0,0,0,0)", list(gear), list(auras), 1, 0, 0, 0)
}
