package browse

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Events writes each fight's events as numbered columnar parts (W-PARITY P0,
// schema in docs/raid/EVENT-PART.md). It is stateless and read-only. It is not
// registered in production; registration is a release decision.
//
// Events are never truncated. A fight's rows are split into parts of at most
// PartEvents rows (x/events/<fightId>/000.json.gz, 001, ...). A fight whose
// events cannot be stored whole (a part over the seam's per-part limits, the
// fight over FightGzipBytes or over a per-fight cap in limits.json: rows,
// parts, units, spells, miss words, boss deaths; or a fight over its night
// budget) gets one note
// object instead (seq 0, "omitted" set, no rows); the fight and its base slice
// stay. Bosses and trash have separate night budgets, charged the same way:
// in night order, a fight is kept while its kind's total stays within the
// budget (BossGzipBytes, TrashGzipBytes); a fight that does not fit gets the
// note and is not charged, so a later smaller fight of that kind may still fit.
//
// The per-fight work (EventFightParts) is a pure function of the night, the
// fight and the caps. The only state across fights is the two budget totals,
// held by EventStream, so the writer runs one fight at a time; Write is that
// stream over the whole night.
type Events struct {
	PartEvents     int // 0: limits.json eventPartRows (25,000 rows per part)
	PartGzipBytes  int // 0: the seam's per-part gzip limit (limits.json sliceBytes); never above it
	PartJSONBytes  int // 0: the seam's per-part JSON limit (limits.json extraJSONBytes); never above it
	FightGzipBytes int // 0: limits.json eventFightBytes (4 MiB gzip per fight)
	TrashGzipBytes int // 0: limits.json eventTrashBytes (W10c: 40 MiB gzip per night)
	BossGzipBytes  int // 0: limits.json eventBossBytes (20 MiB gzip per night); never above it
}

// EventKinds is the closed list of event kinds, indexed by the part's "k" column.
var EventKinds = []string{"damage", "miss", "heal", "absorb", "castStart", "castSuccess", "auraApplied", "auraRemoved", "auraStack", "dispel", "interrupt", "energize", "summon", "death", "resurrect"}

// EventOmitReasons is the closed list of a note's "omitted.reason" values.
// invalidText: a unit name, spell name or miss word the fight would store is
// not valid UTF-8 or is over the base pack's 256 UTF-16 unit text bound; only
// that fight's events are replaced by the note.
var EventOmitReasons = []string{"partBytes", "fightBytes", "trashBudget", "bossBudget", "invalidText"}

// Event flag bits in the "f" column.
const (
	EventFlagCrit     = 1
	EventFlagPeriodic = 2
	EventFlagBuff     = 4
	EventFlagDebuff   = 8
)

var eventKindCode = map[model.Kind]int{
	model.Damage: 0, model.Missed: 1, model.Heal: 2, model.Absorb: 3, model.CastStart: 4, model.CastSuccess: 5,
	model.AuraApplied: 6, model.AuraRemoved: 7, model.AuraDose: 8, model.Dispel: 9, model.Interrupt: 10,
	model.Energize: 11, model.Summon: 12, model.UnitDied: 13, model.Resurrect: 14,
}

// EventColumns lists the per-event columns every part carries, in documented order.
var EventColumns = []string{"t", "k", "src", "dst", "spell", "amount", "overkill", "overheal", "absorbed", "f", "miss", "extra", "caster"}

// EventAdvancedColumns are present on every row of every part of a fight when
// any row of that fight has advanced-logging fields.
var EventAdvancedColumns = []string{"unit", "hp", "hpMax", "x", "y"}

// maxExtraSeq is the seam's highest object number per fight (000..999).
const maxExtraSeq = 999

func (Events) Kind() string { return "events" }

// EventCaps are one writer's resolved limits.
type EventCaps struct {
	Rows, PartGzip, PartJSON, FightGzip, TrashGzip, BossGzip int
}

// Caps resolves the writer's limits: fields of 0 or less take limits.json, and
// every override can only lower its limit, never raise it (so count <= 25,000
// and the per-part, per-fight and night limits hold for every caller).
func (w Events) Caps() EventCaps {
	pick := func(v, def int) int {
		if v > 0 {
			return min(v, def)
		}
		return def
	}
	return EventCaps{
		Rows:      pick(w.PartEvents, limits.EventPartRows),
		PartGzip:  pick(w.PartGzipBytes, limits.SliceBytes),
		PartJSON:  pick(w.PartJSONBytes, limits.ExtraJSONBytes),
		FightGzip: pick(w.FightGzipBytes, limits.EventFightBytes),
		TrashGzip: pick(w.TrashGzipBytes, limits.EventTrashBytes),
		BossGzip:  pick(w.BossGzipBytes, limits.EventBossBytes),
	}
}

// clamped lowers caps passed straight to EventFightParts to limits.json and
// refuses a row stride below 1 (it would divide by zero).
func (c EventCaps) clamped() (EventCaps, error) {
	if c.Rows <= 0 {
		return c, fmt.Errorf("browse: events caps rows %d, want at least 1", c.Rows)
	}
	c.Rows = min(c.Rows, limits.EventPartRows)
	c.PartGzip = min(c.PartGzip, limits.SliceBytes)
	c.PartJSON = min(c.PartJSON, limits.ExtraJSONBytes)
	c.FightGzip = min(c.FightGzip, limits.EventFightBytes)
	c.TrashGzip = min(c.TrashGzip, limits.EventTrashBytes)
	c.BossGzip = min(c.BossGzip, limits.EventBossBytes)
	return c, nil
}

// EventStream is one night's run of the events writer: Fight once per fight in
// night-file order, then Finish. It keeps the night and the two budget totals
// only, never a fight or any slice or map of one.
type EventStream struct {
	caps        EventCaps
	night       Night
	trash, boss int
}

// Stream starts one night's run. It is deliberately not named Begin: the
// streaming pack builder (a separate change) detects streaming writers by a
// Begin method with its own return type, and registration wires that up.
func (w Events) Stream(night Night) *EventStream {
	return &EventStream{caps: w.Caps(), night: night}
}

// Fight returns this fight's objects: its event parts, or one omission note.
func (s *EventStream) Fight(f model.Fight) ([]ExtraObject, error) {
	if f.ID == "" {
		return nil, nil // no descriptor can name it
	}
	fp, err := EventFightParts(s.night, f, s.caps)
	if err != nil {
		return nil, err
	}
	if fp.Omitted != "" {
		return fp.Objects, nil
	}
	spent, budget, reason := &s.trash, s.caps.TrashGzip, "trashBudget"
	if f.Boss {
		spent, budget, reason = &s.boss, s.caps.BossGzip, "bossBudget"
	}
	if *spent+fp.Gzip > budget {
		return []ExtraObject{eventNote(f, fp.Rows, reason)}, nil
	}
	*spent += fp.Gzip
	return fp.Objects, nil
}

// Finish ends the run. The events writer has no night-level object.
func (s *EventStream) Finish() ([]ExtraObject, error) { return nil, nil }

// Write is the stream over the whole night, so both give the same objects.
func (w Events) Write(night Night, fights []model.Fight) ([]ExtraObject, error) {
	s := w.Stream(night)
	out := []ExtraObject{}
	for _, f := range fights {
		objects, err := s.Fight(f)
		if err != nil {
			return nil, err
		}
		out = append(out, objects...)
	}
	tail, err := s.Finish()
	if err != nil {
		return nil, err
	}
	return append(out, tail...), nil
}

// EventFight is one fight's result before the night's boss and trash budgets.
type EventFight struct {
	Objects []ExtraObject // the parts in seq order, or one note
	Gzip    int           // the stored parts' gzip bytes; 0 for a note
	Rows    int           // the fight's rows (stored or not)
	Omitted string        // "" or one of EventOmitReasons
}

// EventFightParts is the per-fight core, a pure function of its arguments. It
// applies the part and fight caps, never the night budgets (they depend on the
// night's earlier fights; see EventStream).
func EventFightParts(night Night, f model.Fight, caps EventCaps) (EventFight, error) {
	if f.ID == "" {
		return EventFight{}, fmt.Errorf("browse: events fight without id")
	}
	caps, err := caps.clamped()
	if err != nil {
		return EventFight{}, err
	}
	b, err := newEventBuilder(night, f)
	if err != nil {
		return EventFight{}, err
	}
	note := func(reason string) (EventFight, error) {
		return EventFight{Objects: []ExtraObject{eventNote(f, b.total, reason)}, Rows: b.total, Omitted: reason}, nil
	}
	if b.badText {
		return note("invalidText")
	}
	parts := max(1, (b.total+caps.Rows-1)/caps.Rows)
	if !b.withinFightCaps(parts) {
		return note("fightBytes")
	}
	out := EventFight{Rows: b.total}
	for seq := 0; seq < parts; seq++ {
		value := b.part(seq, parts, caps.Rows)
		raw, compressed, err := EventPartSize(value)
		if err != nil {
			// Canonical refuses only text or numbers the reader cannot take;
			// that is this fight's problem, never the whole night's.
			return note("invalidText")
		}
		if raw > caps.PartJSON || compressed > caps.PartGzip {
			return note("partBytes")
		}
		if out.Gzip+compressed > caps.FightGzip {
			return note("fightBytes")
		}
		out.Gzip += compressed
		out.Objects = append(out.Objects, ExtraObject{FightID: f.ID, Seq: seq, Value: value})
	}
	return out, nil
}

// withinFightCaps applies the per-fight caps the site reader shares
// (limits.json; the site's eventsLimits.ts): total rows and parts, and the
// length of every header list. A fight over one is noted whole (fightBytes),
// never cut down. TestEventFightCapsAsRuled keeps the parts cap within the
// seam's 000..999.
func (b *eventBuilder) withinFightCaps(parts int) bool {
	return b.total <= limits.EventFightRows && parts <= limits.EventFightParts &&
		len(b.units) <= limits.EventUnits && len(b.spells) <= limits.EventSpells &&
		len(b.missTypes) <= limits.EventMissTypes && len(b.header["bossDeaths"].([]any)) <= limits.EventBossDeaths
}

// EventPartSize returns the canonical JSON and gzip sizes the pack would store:
// it is the seam's own encoder (encodePart, shared with makePart), so the
// budget is charged from exactly the bytes the pack writes.
func EventPartSize(value map[string]any) (int, int, error) {
	raw, compressed, err := encodePart(value)
	if err != nil {
		return 0, 0, err
	}
	return len(raw), len(compressed), nil
}

// EventPart builds a fight's events as one part with no row limit (tools and
// tests). The writer splits rows into parts.
func EventPart(night Night, f model.Fight) (map[string]any, error) {
	if f.ID == "" {
		return nil, fmt.Errorf("browse: events fight without id")
	}
	b, err := newEventBuilder(night, f)
	if err != nil {
		return nil, err
	}
	return b.part(0, 1, max(1, b.total)), nil
}

type eventUnit struct {
	id, name string
	flags    uint32
	named    bool
	flagged  bool // flags are from the first source/target/caster sighting
}

type eventSpell struct {
	id     int64
	name   string
	school uint8
}

// eventBuilder holds one fight's tables. Units and spells are numbered by first
// appearance in log order over the whole fight, so every part of a fight
// carries the same tables and the same fight always gives the same bytes.
type eventBuilder struct {
	f          model.Fight
	header     object
	units      []*eventUnit
	unitIndex  map[string]int
	spells     []eventSpell
	spellIndex map[eventSpell]int
	missTypes  []any
	missIndex  map[string]int
	advanced   bool
	badText    bool // a stored name or miss word fails validText (see invalidText)
	total      int
}

// written reports whether an event becomes a row, and its kind code.
func (b *eventBuilder) written(e model.Event) (int, bool) {
	code, ok := eventKindCode[e.Kind]
	// SWING_DAMAGE is the attacker-side copy of SWING_DAMAGE_LANDED; melee rows
	// come from the landed stream, as in the base slice's totals.
	if !ok || (e.Kind == model.Damage && e.Stream == model.SwingSource) || (e.Kind == model.UnitDied && !e.IsDeath()) {
		return 0, false
	}
	// The window opens at the fight start and closes at spanMs.
	return code, e.TimeMs >= b.f.StartMs
}

// unit indexes an event's source, target or caster; its flags are kept from
// that unit's first such sighting, even when they are 0.
func (b *eventBuilder) unit(a model.Actor) any {
	i := b.unitID(a.ID)
	if i == nil {
		return nil
	}
	u := b.units[i.(int)]
	if !u.named && a.Name != "" {
		u.name, u.named = a.Name, true
	}
	if !u.flagged {
		u.flags, u.flagged = a.Flags, true
	}
	return i
}

// unitID indexes a unit known only by id (the advanced block's unit, an
// owner); it never sets name or flags.
func (b *eventBuilder) unitID(id string) any {
	if id == "" {
		return nil
	}
	i, ok := b.unitIndex[id]
	if !ok {
		i = len(b.units)
		b.unitIndex[id] = i
		b.units = append(b.units, &eventUnit{id: id})
	}
	return i
}

// advancedBlock reports whether the decoder filled the event's advanced block
// (a row may have one with a zero unit GUID).
func advancedBlock(e model.Event) bool {
	return e.InfoUnit != "" || e.InfoOwnerID != "" || e.HP.Present || e.HPMax.Present || e.X.Present || e.Y.Present ||
		e.Power.Present || e.PowerMax.Present || e.PowerType.Present
}

// safeNumber is a written number, or null outside the reader's safe integer
// range (the existing schemaNumber guard, +-(2^53-1)).
func safeNumber(v int64) any {
	if schemaNumber("event.number", v, -maxSafe, maxSafe) != nil {
		return nil
	}
	return v
}

func (b *eventBuilder) spell(id int64, name string, school uint8) any {
	if id == 0 && name == "" {
		return nil // a swing: the site shows melee
	}
	k := eventSpell{id, name, school}
	i, ok := b.spellIndex[k]
	if !ok {
		i = len(b.spells)
		b.spellIndex[k] = i
		b.spells = append(b.spells, k)
	}
	return i
}

func (b *eventBuilder) miss(word string) any {
	i, ok := b.missIndex[word]
	if !ok {
		i = len(b.missTypes)
		b.missIndex[word] = i
		b.missTypes = append(b.missTypes, word)
	}
	return i
}

// eventDuration is durationMs as the fight summary writes it.
func eventDuration(f model.Fight) any {
	if !f.Boss {
		return f.EndMs - f.StartMs
	}
	if f.DurationMs.Present {
		return f.DurationMs.V
	}
	return nil
}

// eventSpan is spanMs as the fight slice computes it.
func eventSpan(f model.Fight) int64 {
	var span int64
	for _, e := range f.Events {
		span = max(span, e.TimeMs-f.StartMs)
	}
	return span
}

func eventKindList() []any {
	kinds := make([]any, len(EventKinds))
	for i, k := range EventKinds {
		kinds[i] = k
	}
	return kinds
}

// newEventBuilder is the fight-level pass: tables, row count, boss deaths and
// the advanced flag. Rows are built per part by part.
func newEventBuilder(night Night, f model.Fight) (*eventBuilder, error) {
	b := &eventBuilder{f: f, unitIndex: map[string]int{}, spellIndex: map[eventSpell]int{}, missTypes: []any{}, missIndex: map[string]int{}}
	boss := map[string]bool{}
	for _, id := range f.BossUnits {
		boss[id] = true
	}
	wipe := f.Success.Present && f.Success.V == 0
	deaths, died := []any{}, map[string]bool{}
	for _, e := range f.Events {
		at := e.TimeMs - f.StartMs
		if err := schemaNumber("event.offsetMs", at, -maxSafe, maxSafe); err != nil {
			return nil, err
		}
		if _, ok := b.written(e); !ok {
			continue
		}
		b.total++
		b.unit(e.Src)
		b.unit(e.Dst)
		b.spell(e.SpellID, e.SpellName, e.School)
		if e.Kind == model.Missed {
			b.miss(e.MissType)
		}
		if e.ExtraSpellID.Present {
			b.spell(e.ExtraSpellID.V, "", 0)
		}
		if e.Kind == model.Absorb {
			b.unit(e.Caster)
		}
		if advancedBlock(e) {
			b.advanced = true
			b.unitID(e.InfoUnit)
		}
		// Each configured boss unit's first death; none on a wipe.
		if e.IsDeath() && boss[e.Dst.ID] && !died[e.Dst.ID] && !wipe {
			died[e.Dst.ID] = true
			deaths = append(deaths, object{"unit": b.unitIndex[e.Dst.ID], "t": at})
		}
	}
	// Owners join the table after every unit seen in an event, in owner order.
	for i := 0; i < len(b.units); i++ {
		if owner := f.Owners[b.units[i].id]; owner != "" {
			b.unitID(owner)
		}
	}
	// Event names are not checked by the base pack (only damage/heal names are),
	// so check every stored text here: a bad one omits this fight only.
	for _, u := range b.units {
		b.badText = b.badText || u.named && !validText(u.name)
	}
	for _, sp := range b.spells {
		b.badText = b.badText || sp.name != "" && !validText(sp.name)
	}
	for _, w := range b.missTypes {
		b.badText = b.badText || w.(string) != "" && !validText(w.(string))
	}
	b.header = object{"kind": "events", "formatVersion": 1, "fightId": f.ID, "durationMs": eventDuration(f), "spanMs": eventSpan(f),
		"bossDeaths": deaths, "advanced": b.advanced, "kinds": eventKindList(), "missTypes": b.missTypes,
		"units": b.unitRows(night), "spells": b.spellRows(), "total": b.total, "omitted": nil}
	return b, nil
}

func (b *eventBuilder) unitRows(night Night) []any {
	f := b.f
	roster := map[string]int{}
	for i, p := range night.Players {
		roster[p.ID] = i
	}
	// The base slice credits only this fight's players that are night members.
	rows := map[string]int{}
	for _, p := range f.Players {
		if i, ok := roster[p.ID]; ok {
			rows[p.ID] = i
		}
	}
	unowned := map[string]bool{}
	for _, id := range f.Unowned {
		unowned[id] = true
	}
	names := map[string]string{}
	for _, p := range f.Players {
		names[p.ID] = p.Name
	}
	for _, p := range night.Players {
		names[p.ID] = p.Name
	}
	out := make([]any, 0, len(b.units))
	for _, u := range b.units {
		var name any
		if u.named {
			name = u.name
		} else if n, ok := names[u.id]; ok && n != "" {
			name = n
		}
		var roster, owner any
		if i, ok := rows[u.id]; ok {
			roster = i
		}
		kind := "npc"
		if o := f.Owners[u.id]; o != "" {
			owner, kind = b.unitIndex[o], "pet"
		} else if unowned[u.id] || strings.HasPrefix(u.id, "Pet-") {
			kind = "pet"
		} else if strings.HasPrefix(u.id, "Player-") {
			kind = "player"
		}
		if roster != nil {
			kind = "player"
		}
		// hostile: the reaction bits of the unit flags at first sighting.
		out = append(out, object{"name": name, "kind": kind, "roster": roster, "owner": owner, "hostile": u.flags&0xF0 == 0x40, "npcId": eventNPC(u.id)})
	}
	return out
}

func (b *eventBuilder) spellRows() []any {
	out := make([]any, 0, len(b.spells))
	for _, s := range b.spells {
		var name any
		if s.name != "" {
			name = s.name
		}
		out = append(out, []any{safeNumber(s.id), name, int(s.school)})
	}
	return out
}

// part builds rows [seq*rows, seq*rows+rows) of the fight with the shared header.
func (b *eventBuilder) part(seq, parts, rows int) object {
	first := seq * rows
	n := max(0, min(rows, b.total-first))
	cols := map[string][]any{}
	for _, c := range EventColumns {
		cols[c] = make([]any, 0, n)
	}
	if b.advanced {
		for _, c := range EventAdvancedColumns {
			cols[c] = make([]any, 0, n)
		}
	}
	opt := func(v model.Opt) any {
		if !v.Present {
			return nil
		}
		return safeNumber(v.V)
	}
	nonNegative := func(v model.Opt) any {
		if !v.Present {
			return nil
		}
		return safeNumber(max(int64(0), v.V))
	}
	index := -1
	for _, e := range b.f.Events {
		code, ok := b.written(e)
		if !ok {
			continue
		}
		index++
		if index < first {
			continue
		}
		if index >= first+n {
			break
		}
		cols["t"] = append(cols["t"], e.TimeMs-b.f.StartMs)
		cols["k"] = append(cols["k"], code)
		cols["src"] = append(cols["src"], b.unit(e.Src))
		cols["dst"] = append(cols["dst"], b.unit(e.Dst))
		cols["spell"] = append(cols["spell"], b.spell(e.SpellID, e.SpellName, e.School))
		cols["amount"] = append(cols["amount"], opt(e.Amount))
		var overkill, overheal any
		if e.Kind == model.Damage {
			overkill = nonNegative(e.Overkill)
		}
		if e.Kind == model.Heal {
			overheal = nonNegative(e.Overheal)
		}
		cols["overkill"] = append(cols["overkill"], overkill)
		cols["overheal"] = append(cols["overheal"], overheal)
		cols["absorbed"] = append(cols["absorbed"], opt(e.Absorbed))
		flags := 0
		if e.Crit {
			flags |= EventFlagCrit
		}
		if e.Periodic {
			flags |= EventFlagPeriodic
		}
		switch e.AuraType {
		case "BUFF":
			flags |= EventFlagBuff
		case "DEBUFF":
			flags |= EventFlagDebuff
		}
		cols["f"] = append(cols["f"], flags)
		var miss, extra, caster any
		if e.Kind == model.Missed {
			miss = b.miss(e.MissType)
		}
		if e.ExtraSpellID.Present {
			extra = b.spell(e.ExtraSpellID.V, "", 0)
		}
		if e.Kind == model.Absorb {
			caster = b.unit(e.Caster)
		}
		cols["miss"] = append(cols["miss"], miss)
		cols["extra"] = append(cols["extra"], extra)
		cols["caster"] = append(cols["caster"], caster)
		if !b.advanced {
			continue
		}
		var x, y any
		info := b.unitID(e.InfoUnit) // null for a zero GUID; the block's values stay
		if e.X.Present && e.Y.Present && (e.X.V != 0 || e.Y.V != 0) {
			x, y = safeNumber(e.X.V), safeNumber(e.Y.V)
		}
		cols["unit"] = append(cols["unit"], info)
		cols["hp"] = append(cols["hp"], opt(e.HP))
		cols["hpMax"] = append(cols["hpMax"], opt(e.HPMax))
		cols["x"] = append(cols["x"], x)
		cols["y"] = append(cols["y"], y)
	}
	events := object{}
	for c, v := range cols {
		events[c] = v
	}
	out := make(object, len(b.header)+5)
	for k, v := range b.header {
		out[k] = v
	}
	out["seq"], out["parts"], out["first"], out["count"], out["events"] = seq, parts, first, n, events
	return out
}

// eventNote is the one object an omitted fight gets: the same envelope with no
// rows and empty tables, "omitted" naming the reason and "total" the rows not
// stored. The site shows "events not stored: <reason>".
func eventNote(f model.Fight, total int, reason string) ExtraObject {
	events := object{}
	for _, c := range EventColumns {
		events[c] = []any{}
	}
	return ExtraObject{FightID: f.ID, Seq: 0, Value: object{"kind": "events", "formatVersion": 1, "fightId": f.ID, "seq": 0, "parts": 1,
		"first": 0, "count": 0, "total": total, "durationMs": eventDuration(f), "spanMs": eventSpan(f), "bossDeaths": []any{},
		"advanced": false, "kinds": eventKindList(), "missTypes": []any{}, "units": []any{}, "spells": []any{}, "events": events,
		"omitted": object{"reason": reason}}}
}

// eventNPC is the creature id of a Creature- or Vehicle- GUID, else null.
func eventNPC(id string) any {
	if !strings.HasPrefix(id, "Creature-") && !strings.HasPrefix(id, "Vehicle-") {
		return nil
	}
	parts := strings.Split(id, "-")
	if len(parts) < 7 {
		return nil
	}
	n, err := strconv.ParseInt(parts[5], 10, 64)
	if err != nil || n <= 0 {
		return nil
	}
	return safeNumber(n)
}
