package browse

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"strconv"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// Events writes one columnar event part per fight (W-PARITY P0, schema in
// docs/raid/EVENT-PART.md). It is stateless and read-only. It is not registered
// in production until the site's strict reader ships.
//
// A part is never truncated. A fight whose part is over PartGzipBytes (or over
// the seam's per-part limits) is omitted; boss parts are otherwise always kept;
// trash parts are kept in night order while the night's trash total stays
// within TrashGzipBytes. An omitted fight simply has no events extra, and the
// site says "events not available for this fight".
type Events struct {
	PartGzipBytes  int // 0: the seam's per-part gzip limit
	TrashGzipBytes int // 0: EventTrashBudget
}

// EventTrashBudget is the W10c ruling: trash parts until 40 MiB gzip per night.
const EventTrashBudget = 40 << 20

// EventKinds is the closed list of event kinds, indexed by the part's "k" column.
var EventKinds = []string{"damage", "miss", "heal", "absorb", "castStart", "castSuccess", "auraApplied", "auraRemoved", "auraStack", "dispel", "interrupt", "energize", "summon", "death", "resurrect"}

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

// EventAdvancedColumns are present only when the fight has advanced-logging fields.
var EventAdvancedColumns = []string{"unit", "hp", "hpMax", "x", "y"}

func (Events) Kind() string { return "events" }

func (w Events) Write(night Night, fights []model.Fight) ([]ExtraObject, error) {
	partCap := limits.SliceBytes
	if w.PartGzipBytes > 0 {
		partCap = min(partCap, w.PartGzipBytes)
	}
	trashCap := w.TrashGzipBytes
	if trashCap <= 0 {
		trashCap = EventTrashBudget
	}
	out := []ExtraObject{}
	trash := 0
	for _, f := range fights {
		value, err := EventPart(night, f)
		if err != nil {
			continue // unusable fight data: omit this fight, never the pack
		}
		raw, compressed, err := EventPartSize(value)
		if err != nil || raw > limits.ExtraJSONBytes || compressed > partCap {
			continue
		}
		if !f.Boss {
			if trash+compressed > trashCap {
				continue
			}
			trash += compressed
		}
		out = append(out, ExtraObject{FightID: f.ID, Seq: 0, Value: value})
	}
	return out, nil
}

// EventPartSize returns the canonical JSON and gzip sizes the pack would store.
func EventPartSize(value map[string]any) (int, int, error) {
	raw, err := result.Canonical(value)
	if err != nil {
		return 0, 0, err
	}
	var buf bytes.Buffer
	z, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return 0, 0, err
	}
	if _, err := z.Write(raw); err != nil {
		return 0, 0, err
	}
	if err := z.Close(); err != nil {
		return 0, 0, err
	}
	return len(raw), buf.Len(), nil
}

type eventUnit struct {
	id, name string
	flags    uint32
	named    bool
}

// EventPart builds one fight's part. Units and spells are numbered by first
// appearance in log order, so the same fight always gives the same bytes.
func EventPart(night Night, f model.Fight) (map[string]any, error) {
	if f.ID == "" {
		return nil, fmt.Errorf("browse: events fight without id")
	}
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
	units, unitIndex := []*eventUnit{}, map[string]int{}
	unit := func(a model.Actor) any {
		if a.ID == "" {
			return nil
		}
		i, ok := unitIndex[a.ID]
		if !ok {
			i = len(units)
			unitIndex[a.ID] = i
			units = append(units, &eventUnit{id: a.ID})
		}
		u := units[i]
		if !u.named && a.Name != "" {
			u.name, u.named = a.Name, true
		}
		if u.flags == 0 {
			u.flags = a.Flags
		}
		return i
	}
	type spellKey struct {
		id     int64
		name   string
		school uint8
	}
	spells, spellIndex := []spellKey{}, map[spellKey]int{}
	spell := func(id int64, name string, school uint8) any {
		if id == 0 && name == "" {
			return nil // a swing: the site shows melee
		}
		k := spellKey{id, name, school}
		i, ok := spellIndex[k]
		if !ok {
			i = len(spells)
			spellIndex[k] = i
			spells = append(spells, k)
		}
		return i
	}
	missTypes, missIndex := []any{}, map[string]int{}
	opt := func(v model.Opt) any {
		if !v.Present {
			return nil
		}
		return v.V
	}
	nonNegative := func(v model.Opt) any {
		if !v.Present {
			return nil
		}
		return max(int64(0), v.V)
	}
	cols := map[string][]any{}
	for _, c := range EventColumns {
		cols[c] = []any{}
	}
	adv := map[string][]any{}
	for _, c := range EventAdvancedColumns {
		adv[c] = []any{}
	}
	advanced := false
	for _, e := range f.Events {
		code, ok := eventKindCode[e.Kind]
		if !ok || (e.Kind == model.Damage && e.Stream == model.SwingSource) || (e.Kind == model.UnitDied && !e.IsDeath()) {
			continue
		}
		at := e.TimeMs - f.StartMs
		if err := schemaNumber("event.offsetMs", at, -maxSafe, maxSafe); err != nil {
			return nil, err
		}
		cols["t"] = append(cols["t"], at)
		cols["k"] = append(cols["k"], code)
		cols["src"] = append(cols["src"], unit(e.Src))
		cols["dst"] = append(cols["dst"], unit(e.Dst))
		cols["spell"] = append(cols["spell"], spell(e.SpellID, e.SpellName, e.School))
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
		var miss any
		if e.Kind == model.Missed {
			i, ok := missIndex[e.MissType]
			if !ok {
				i = len(missTypes)
				missIndex[e.MissType] = i
				missTypes = append(missTypes, e.MissType)
			}
			miss = i
		}
		cols["miss"] = append(cols["miss"], miss)
		var extra, caster any
		if e.ExtraSpellID.Present {
			extra = spell(e.ExtraSpellID.V, "", 0)
		}
		if e.Kind == model.Absorb {
			caster = unit(e.Caster)
		}
		cols["extra"] = append(cols["extra"], extra)
		cols["caster"] = append(cols["caster"], caster)
		var info any
		if e.InfoUnit != "" {
			advanced = true
			info = unit(model.Actor{ID: e.InfoUnit})
		}
		adv["unit"] = append(adv["unit"], info)
		adv["hp"] = append(adv["hp"], opt(e.HP))
		adv["hpMax"] = append(adv["hpMax"], opt(e.HPMax))
		var x, y any
		if e.InfoUnit != "" && e.X.Present && e.Y.Present && (e.X.V != 0 || e.Y.V != 0) {
			x, y = e.X.V, e.Y.V
		}
		adv["x"] = append(adv["x"], x)
		adv["y"] = append(adv["y"], y)
	}
	// Owners join the table after every unit seen in an event, in owner order.
	for i := 0; i < len(units); i++ {
		if owner := f.Owners[units[i].id]; owner != "" {
			unit(model.Actor{ID: owner})
		}
	}
	names := map[string]string{}
	for _, p := range f.Players {
		names[p.ID] = p.Name
	}
	for _, p := range night.Players {
		names[p.ID] = p.Name
	}
	unitRows := make([]any, 0, len(units))
	for _, u := range units {
		var name any
		if u.named {
			name = u.name
		} else if n, ok := names[u.id]; ok && n != "" {
			name = n
		}
		var player, owner any
		if i, ok := rows[u.id]; ok {
			player = i
		}
		kind := "npc"
		if o := f.Owners[u.id]; o != "" {
			owner, kind = unitIndex[o], "pet"
		} else if unowned[u.id] || strings.HasPrefix(u.id, "Pet-") {
			kind = "pet"
		} else if strings.HasPrefix(u.id, "Player-") {
			kind = "player"
		}
		if player != nil {
			kind = "player"
		}
		unitRows = append(unitRows, object{"kind": kind, "player": player, "owner": owner, "name": name, "reaction": eventReaction(u.flags), "npcId": eventNPC(u.id)})
	}
	spellRows := make([]any, 0, len(spells))
	for _, s := range spells {
		var name, school any
		if s.name != "" {
			name = s.name
		}
		if s.school != 0 {
			school = int(s.school)
		}
		spellRows = append(spellRows, object{"id": s.id, "name": name, "school": school})
	}
	events := object{}
	for c, v := range cols {
		events[c] = v
	}
	if advanced {
		for c, v := range adv {
			events[c] = v
		}
	}
	kinds := make([]any, len(EventKinds))
	for i, k := range EventKinds {
		kinds[i] = k
	}
	return object{"kind": "events", "formatVersion": 1, "fightId": f.ID, "seq": 0, "count": len(cols["t"]), "advanced": advanced,
		"kinds": kinds, "missTypes": missTypes, "units": unitRows, "spells": spellRows, "events": events}, nil
}

// eventReaction reads the unit flags' reaction bits at the unit's first sighting.
func eventReaction(flags uint32) any {
	switch flags & 0xF0 {
	case 0x10:
		return "friendly"
	case 0x20:
		return "neutral"
	case 0x40:
		return "hostile"
	}
	return nil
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
	return n
}
