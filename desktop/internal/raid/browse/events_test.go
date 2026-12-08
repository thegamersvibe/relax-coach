package browse

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// eventFixture is one boss fight segmented by the real fights builder with every
// kind in the closed list, a resolved pet, an unowned pet, an outsider, friendly
// fire, both swing streams, a feign death and kinds the part drops. Invented names.
func eventFixture(t *testing.T) (Input, map[string]model.Actor) {
	t.Helper()
	return eventFixtureWith(t)
}

// eventFixtureWith is eventFixture with extra events inserted in time order
// (after any event logged at the same time).
func eventFixtureWith(t *testing.T, more ...model.Event) (Input, map[string]model.Actor) {
	t.Helper()
	tank, healer := mt.Player("Practice-Tank"), mt.Player("Practice-Healer")
	tank.Flags, healer.Flags = 0x511, 0x512
	outsider := mt.Player("Practice-Visitor")
	outsider.Flags = 0x518
	boss := mt.Creature("Practice Sentinel", 42)
	boss.Flags = 0xa48
	pet := mt.Creature("Practice Wolf", 43)
	pet.Flags = 0x1111
	stray := model.Actor{ID: "Pet-0-0-0-0-44-0000STRAY", Name: "Practice Stray", Flags: 0x1111}
	adv := func(b *mt.EventBuilder, unit string, hp, x, y int64) model.Event {
		e := b.Build()
		e.InfoUnit, e.HP, e.HPMax, e.X, e.Y = unit, model.Some(hp), model.Some(1000), model.Some(x), model.Some(y)
		return e
	}
	crit := func(e model.Event) model.Event { e.Crit = true; return e }
	periodic := func(e model.Event) model.Event { e.Periodic, e.School = true, 0x20; return e }
	school := func(e model.Event, s uint8) model.Event { e.School = s; return e }
	extra := func(e model.Event, id int64) model.Event { e.ExtraSpellID = model.Some(id); return e }
	amount := func(e model.Event, n int64) model.Event { e.Amount = model.Some(n); return e }
	kind := func(at int64, k model.Kind, src, dst model.Actor, id int64, name string) model.Event {
		e := mt.At(at).Src(src).Dst(dst).Spell(id, name).Build()
		e.Kind = k
		return e
	}
	feign := mt.At(31000).Dst(healer).Died(1).Build()
	death := mt.At(32000).Dst(healer).Died(0).Build()
	swing := mt.At(12500).Src(boss).Dst(tank).Damage(40, -1).Build()
	swing.Stream = model.SwingSource
	env := mt.At(14000).Dst(tank).Spell(0, "Falling").Damage(25, -1).Build()
	events := []model.Event{
		summon(11000, tank, pet),
		kind(11500, model.CastStart, tank, model.Actor{}, 900001, "Practice Bolt"),
		kind(11600, model.CastSuccess, tank, boss, 900001, "Practice Bolt"),
		adv(mt.At(12000).Src(tank).Dst(boss).Spell(900001, "Practice Bolt").Damage(100, -1), boss.ID, 900, 120, -340),
		swing,
		adv(mt.At(12500).Src(boss).Dst(tank).Damage(40, -1).Landed(), tank.ID, 960, 100, -300),
		crit(school(mt.At(13000).Src(tank).Dst(boss).Spell(900001, "Practice Bolt").Damage(150, -1).Build(), 4)),
		periodic(mt.At(13100).Src(tank).Dst(boss).Spell(900002, "Practice Burn").Damage(30, -1).Build()),
		env,
		mt.At(15000).Src(pet).Dst(boss).Damage(70, -1).Build(),
		mt.At(15500).Src(stray).Dst(boss).Damage(11, -1).Build(),
		mt.At(16000).Src(outsider).Dst(boss).Damage(500, -1).Build(),
		mt.At(16500).Src(boss).Dst(outsider).Damage(33, -1).Landed().Build(),
		mt.At(17000).Src(tank).Dst(healer).Spell(900003, "Practice Cleave").Damage(9, -1).Build(),
		crit(mt.At(18000).Src(healer).Dst(tank).Spell(900010, "Practice Mend").Heal(300, 120).Build()),
		periodic(mt.At(18500).Src(healer).Dst(pet).Spell(900011, "Practice Renew").Heal(50, 0).Build()),
		mt.At(18600).Src(healer).Dst(tank).Spell(900010, "Practice Mend").Heal(40, -1).Build(),
		mt.At(19000).Src(boss).Dst(tank).Miss("DODGE").Build(),
		mt.At(19100).Src(boss).Dst(tank).Spell(900020, "Practice Slam").Miss("PARRY").Build(),
		mt.At(19500).Src(boss).Dst(tank).Absorb(healer, 900012, 80).Build(),
		mt.At(20000).Src(healer).Dst(tank).Spell(900012, "Practice Ward").Aura(model.AuraApplied, "BUFF").Build(),
		mt.At(20100).Src(healer).Dst(tank).Spell(900012, "Practice Ward").Aura(model.AuraRefresh, "BUFF").Build(),
		amount(mt.At(20200).Src(boss).Dst(tank).Spell(900021, "Practice Sunder").Aura(model.AuraDose, "DEBUFF").Build(), 3),
		mt.At(20300).Src(healer).Dst(tank).Spell(900012, "Practice Ward").Aura(model.AuraRemoved, "BUFF").Build(),
		extra(kind(21000, model.Interrupt, tank, boss, 900004, "Practice Kick"), 900030),
		extra(kind(21500, model.Dispel, healer, tank, 900013, "Practice Cleanse"), 900021),
		amount(kind(22000, model.Energize, tank, tank, 900005, "Practice Rage"), 10),
		kind(22500, model.CastFailed, tank, model.Actor{}, 900001, "Practice Bolt"),
		mt.At(30000).Src(boss).Dst(healer).Spell(900020, "Practice Slam").Damage(1200, 200).Build(),
		feign,
		death,
		kind(40000, model.Resurrect, tank, healer, 900006, "Practice Revive"),
		mt.At(41000).Src(tank).Dst(boss).Damage(400, 60).Landed().Build(),
	}
	for _, x := range more {
		at := len(events)
		for i, e := range events {
			if e.TimeMs > x.TimeMs {
				at = i
				break
			}
		}
		events = append(events[:at], append([]model.Event{x}, events[at:]...)...)
	}
	in, _ := summonInput(t, events)
	rebind(t, &in)
	return in, map[string]model.Actor{"tank": tank, "healer": healer, "outsider": outsider, "boss": boss, "pet": pet, "stray": stray}
}

func encodeEvents(t *testing.T, in Input, w Events) (Pack, map[string]any, map[string]any) {
	t.Helper()
	var r Registry
	if err := r.Register(w); err != nil {
		t.Fatal(err)
	}
	p, err := r.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	var slice, part map[string]any
	for _, x := range p.Parts {
		if strings.Contains(x.Path, "/fight-") {
			slice = obj(t, x.JSON)
		}
		if strings.Contains(x.Path, "/x/events/") {
			part = obj(t, x.JSON)
		}
	}
	return p, slice, part
}

// eventCredit mirrors the documented site rule: a unit's own player number,
// else its owner's player number, else an ownerless pet goes to the unknown
// bucket (-1); anything else is not credited (-2).
func eventCredit(units []any, u any) int {
	if u == nil {
		return -2
	}
	row := units[int(u.(float64))].(map[string]any)
	if p, ok := row["roster"].(float64); ok {
		return int(p)
	}
	if o, ok := row["owner"].(float64); ok {
		if p, ok := units[int(o)].(map[string]any)["roster"].(float64); ok {
			return int(p)
		}
		return -2
	}
	if row["kind"] == "pet" {
		return -1
	}
	return -2
}

// eventRowValue is a damage or heal row's value: amount less overkill or
// overheal, floored at 0 (a null amount is 0; a null overkill subtracts nothing).
func eventRowValue(ev map[string]any, i int) int64 {
	col := func(name string) any { return ev[name].([]any)[i] }
	var n int64
	if a, ok := col("amount").(float64); ok {
		n = max(0, int64(a))
	}
	over := col("overkill")
	if EventKinds[int(col("k").(float64))] == "heal" {
		over = col("overheal")
	}
	if o, ok := over.(float64); ok {
		n = max(0, n-int64(o))
	}
	return n
}

// eventTotals sums a part by the format's raw rule (docs/raid/EVENT-PART.md,
// "Totals rule"): damage and taken read damage rows, healing reads heal rows,
// every row of the part, friendly fire included. The fight slice applies the
// counting rules on top (see eventTotalsCounted).
func eventTotals(part map[string]any) map[int][3]int64 {
	units := part["units"].([]any)
	ev := part["events"].(map[string]any)
	col := func(name string, i int) any { return ev[name].([]any)[i] }
	out := map[int][3]int64{}
	for i := range ev["t"].([]any) {
		k := EventKinds[int(col("k", i).(float64))]
		if k != "damage" && k != "heal" {
			continue
		}
		n := eventRowValue(ev, i)
		add := func(who, metric int) {
			if who == -2 {
				return
			}
			v := out[who]
			v[metric] += n
			out[who] = v
		}
		if k == "heal" {
			add(eventCredit(units, col("src", i)), 1)
			continue
		}
		add(eventCredit(units, col("src", i)), 0)
		add(eventCredit(units, col("dst", i)), 2)
	}
	return out
}

// engineSides is each part unit's side in the fight, taken from the engine's
// one side decision (rules.go friendlySide) by the unit's id in the writer's
// own unit table. The part has no per-unit side field (issue #109), so a
// reader cannot derive this from the part alone.
func engineSides(t *testing.T, in Input, part map[string]any) []bool {
	t.Helper()
	f := in.Result.Fights[0]
	b, err := newEventBuilder(Night{Players: in.Result.NightRoster()}, f)
	if err != nil {
		t.Fatal(err)
	}
	units := part["units"].([]any)
	if len(b.units) != len(units) {
		t.Fatalf("writer has %d units, part %d", len(b.units), len(units))
	}
	friendly, _ := friendlySide(f)
	out := make([]bool, len(units))
	for i, u := range b.units {
		if name := units[i].(map[string]any)["name"]; u.named && name != u.name {
			t.Fatalf("unit %d: writer %q, part %v", i, u.name, name)
		}
		out[i] = friendly(model.Actor{ID: u.id})
	}
	return out
}

// deathLineRow is the part row that ends the counted window: on a kill, the
// death row of the last boss death in bossDeaths; else the last row.
func deathLineRow(t *testing.T, part map[string]any) int {
	t.Helper()
	ev := part["events"].(map[string]any)
	ts, ks, ds := ev["t"].([]any), ev["k"].([]any), ev["dst"].([]any)
	deaths := part["bossDeaths"].([]any)
	if len(deaths) == 0 {
		return len(ts) - 1
	}
	cut := -1
	for _, d := range deaths {
		d := d.(map[string]any)
		found := false
		for i := range ts {
			if EventKinds[int(ks[i].(float64))] == "death" && ds[i] == d["unit"] && ts[i] == d["t"] {
				cut, found = max(cut, i), true
				break
			}
		}
		if !found {
			t.Fatalf("boss death %v has no death row", d)
		}
	}
	return cut
}

// countedSum is a part summed under the engine's counting rules, with the
// number of credited rows each rule left out (fixture coverage).
type countedSum struct {
	totals                 map[int][3]int64
	friendlyFire, afterEnd int
}

// eventTotalsCounted sums a part under the engine's counting rules (rules.go):
// rows after the death line are not counted; a unit that is an enemy in this
// fight (side) credits nobody; damage to a friendly target is never damage
// done and is damage taken only from a non-friendly source (friendly fire
// out); healing is the friendly source's.
func eventTotalsCounted(part map[string]any, side []bool, cut int) countedSum {
	units := part["units"].([]any)
	ev := part["events"].(map[string]any)
	col := func(name string, i int) any { return ev[name].([]any)[i] }
	friendly := func(u any) bool { return u != nil && side[int(u.(float64))] }
	credit := func(u any) int {
		if !friendly(u) {
			return -2
		}
		return eventCredit(units, u)
	}
	out := countedSum{totals: map[int][3]int64{}}
	for i := range ev["t"].([]any) {
		k := EventKinds[int(col("k", i).(float64))]
		if k != "damage" && k != "heal" {
			continue
		}
		n := eventRowValue(ev, i)
		src, dst := col("src", i), col("dst", i)
		raw := n > 0 && (eventCredit(units, src) != -2 || k == "damage" && eventCredit(units, dst) != -2)
		add := func(who, metric int) {
			if who == -2 {
				return
			}
			v := out.totals[who]
			v[metric] += n
			out.totals[who] = v
		}
		switch {
		case i > cut:
			if raw {
				out.afterEnd++
			}
		case k == "heal":
			add(credit(src), 1)
		case friendly(dst) && friendly(src):
			if raw {
				out.friendlyFire++
			}
		case friendly(dst):
			add(credit(dst), 2)
		default:
			add(credit(src), 0)
		}
	}
	return out
}

func sliceTotals(slice map[string]any) map[int][3]int64 {
	out := map[int][3]int64{}
	for _, r := range slice["players"].([]any) {
		row := r.(map[string]any)
		who := -1
		if p, ok := row["player"].(float64); ok {
			who = int(p)
		}
		out[who] = [3]int64{int64(row["damage"].(float64)), int64(row["healing"].(float64)), int64(row["damageTaken"].(float64))}
	}
	return out
}

// The part summed under the engine's counting rules (friendly fire out, the
// window ends at the boss death line, each unit's side as the engine decided
// it) equals the fight slice. The raw sum of the format's totals rule does
// not: it counts friendly fire and the tail after the death line.
func TestEventPartTotalsEqualFightSummary(t *testing.T) {
	kill := mt.At(35000).Dst(mt.Creature("Practice Sentinel", 42)).Died(0).Build()
	for _, c := range []struct {
		name  string
		extra []model.Event
		cut   bool
	}{{"no boss death", nil, false}, {"kill with rows after the death line", []model.Event{kill}, true}} {
		t.Run(c.name, func(t *testing.T) {
			in, _ := eventFixtureWith(t, c.extra...)
			_, slice, part := encodeEvents(t, in, Events{})
			if slice == nil || part == nil {
				t.Fatal("pack lacks the fight slice or the event part")
			}
			if c.cut != (len(part["bossDeaths"].([]any)) == 1) {
				t.Fatalf("bossDeaths %v", part["bossDeaths"])
			}
			sum := eventTotalsCounted(part, engineSides(t, in, part), deathLineRow(t, part))
			got, want := sum.totals, sliceTotals(slice)
			// The summary omits rows with nothing credited; the part may not invent any.
			for who, v := range got {
				if _, ok := want[who]; !ok && v != ([3]int64{}) {
					t.Fatalf("part credits %d with %v but the summary has no row", who, v)
				}
			}
			for who, v := range want {
				if got[who] != v {
					t.Fatalf("player %d: part %v, summary %v", who, got[who], v)
				}
			}
			if len(want) < 3 || want[-1] == ([3]int64{}) {
				t.Fatalf("fixture must cover two players and the unknown-owner bucket: %v", want)
			}
			if sum.friendlyFire == 0 || c.cut != (sum.afterEnd > 0) {
				t.Fatalf("fixture must carry friendly fire (%d) and, on the kill, credited rows after the death line (%d)", sum.friendlyFire, sum.afterEnd)
			}
		})
	}
}

func TestEventPartShape(t *testing.T) {
	in, actors := eventFixture(t)
	_, _, part := encodeEvents(t, in, Events{})
	ev := part["events"].(map[string]any)
	n := len(ev["t"].([]any))
	if part["count"] != float64(n) || part["total"] != float64(n) || part["first"] != float64(0) || part["parts"] != float64(1) || part["kind"] != "events" ||
		part["formatVersion"] != float64(1) || part["advanced"] != true || part["seq"] != float64(0) || part["omitted"] != nil {
		t.Fatalf("envelope: %v", part)
	}
	for _, k := range []string{"durationMs", "spanMs", "bossDeaths", "omitted", "total", "parts", "first"} {
		if _, ok := part[k]; !ok {
			t.Fatalf("header lacks %s", k)
		}
	}
	if !reflect.DeepEqual(part["bossDeaths"], []any{}) {
		t.Fatalf("no boss died: %v", part["bossDeaths"])
	}
	for _, c := range append(append([]string{}, EventColumns...), EventAdvancedColumns...) {
		if len(ev[c].([]any)) != n {
			t.Fatalf("column %s has %d rows, want %d", c, len(ev[c].([]any)), n)
		}
	}
	if len(ev) != len(EventColumns)+len(EventAdvancedColumns) {
		t.Fatalf("unexpected columns: %d", len(ev))
	}
	kinds := map[string]int{}
	for _, k := range ev["k"].([]any) {
		kinds[EventKinds[int(k.(float64))]]++
	}
	// Every closed-list kind is present; the swing source copy, the feign death,
	// the aura refresh and the failed cast are not written.
	for _, k := range EventKinds {
		if kinds[k] == 0 {
			t.Errorf("kind %s missing", k)
		}
	}
	if kinds["death"] != 1 || kinds["damage"] != 12 || kinds["heal"] != 3 || n != 29 {
		t.Fatalf("kinds %v (n=%d)", kinds, n)
	}
	units := part["units"].([]any)
	byName := map[string]map[string]any{}
	for _, u := range units {
		row := u.(map[string]any)
		if name, ok := row["name"].(string); ok {
			byName[name] = row
		}
	}
	check := func(a model.Actor, kind string, player bool, hostile bool) map[string]any {
		row := byName[a.Name]
		if row == nil || row["kind"] != kind || (row["roster"] != nil) != player || row["hostile"] != hostile || len(row) != 6 {
			t.Fatalf("unit %s: %v", a.Name, row)
		}
		return row
	}
	tank := check(actors["tank"], "player", true, false)
	check(actors["healer"], "player", true, false)
	check(actors["outsider"], "player", false, false)
	if boss := check(actors["boss"], "npc", false, true); boss["npcId"] != float64(42) {
		t.Fatalf("boss npc id: %v", boss)
	}
	pet := check(actors["pet"], "pet", false, false)
	if units[int(pet["owner"].(float64))].(map[string]any)["name"] != actors["tank"].Name || tank["owner"] != nil {
		t.Fatalf("pet owner: %v", pet)
	}
	if stray := check(actors["stray"], "pet", false, false); stray["owner"] != nil {
		t.Fatalf("stray has an owner: %v", stray)
	}
	spells := part["spells"].([]any)
	schools := map[string]any{}
	for _, s := range spells {
		row := s.([]any) // [id, name, school]
		if len(row) != 3 {
			t.Fatalf("spell row %v", row)
		}
		if name, ok := row[1].(string); ok {
			schools[name] = row[2]
		} else if row[1] != nil || row[2] != float64(0) {
			t.Fatalf("an extra spell has name null and school 0: %v", row)
		}
	}
	if schools["Practice Bolt"] != float64(4) || schools["Practice Burn"] != float64(32) || schools["Practice Mend"] != float64(0) {
		t.Fatalf("schools: %v", schools)
	}
	if !reflect.DeepEqual(part["missTypes"], []any{"DODGE", "PARRY"}) || !reflect.DeepEqual(part["kinds"], toAny(EventKinds)) {
		t.Fatalf("tables: %v %v", part["missTypes"], part["kinds"])
	}
	// Row-level checks: time is ms from the fight start, flags, overkill floored at 0.
	at := func(ms float64) int {
		for i, v := range ev["t"].([]any) {
			if v == ms {
				return i
			}
		}
		t.Fatalf("no row at %v", ms)
		return -1
	}
	start := float64(in.Result.Fights[0].StartMs)
	if i := at(13000 - start); ev["f"].([]any)[i] != float64(EventFlagCrit) || ev["overkill"].([]any)[i] != float64(0) {
		t.Fatalf("crit row flags %v", ev["f"].([]any)[i])
	}
	if i := at(13100 - start); ev["f"].([]any)[i] != float64(EventFlagPeriodic) {
		t.Fatal("periodic flag lost")
	}
	if i := at(20200 - start); ev["f"].([]any)[i] != float64(EventFlagDebuff) || ev["amount"].([]any)[i] != float64(3) {
		t.Fatal("aura stack row")
	}
	if i := at(18600 - start); ev["overheal"].([]any)[i] != float64(0) || ev["overkill"].([]any)[i] != nil {
		t.Fatal("overheal must be floored at 0 and overkill absent on heals")
	}
	if i := at(30000 - start); ev["overkill"].([]any)[i] != float64(200) {
		t.Fatal("overkill lost")
	}
	if i := at(19500 - start); ev["caster"].([]any)[i] == nil || ev["extra"].([]any)[i] == nil || ev["spell"].([]any)[i] != nil {
		t.Fatal("absorb row must carry the shield caster and spell; the attack is a swing")
	}
	if i := at(12000 - start); ev["x"].([]any)[i] != float64(120) || ev["hp"].([]any)[i] != float64(900) || ev["unit"].([]any)[i] == nil {
		t.Fatal("advanced columns lost")
	}
	if i := at(14000 - start); ev["src"].([]any)[i] != nil || ev["spell"].([]any)[i] == nil {
		t.Fatal("environmental damage has no source and a named spell")
	}
}

func toAny(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

func TestEventPartDeterministicAndBaseUnchanged(t *testing.T) {
	in, _ := eventFixture(t)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	a, _, _ := encodeEvents(t, in, Events{})
	b, _, _ := encodeEvents(t, in, Events{})
	if !bytes.Equal(a.ManifestJSON, b.ManifestJSON) || len(a.Parts) != len(base.Parts)+1 {
		t.Fatal("event part not deterministic or missing")
	}
	for i := range base.Parts {
		if !bytes.Equal(base.Parts[i].Gzip, a.Parts[i].Gzip) {
			t.Fatal("base bytes changed")
		}
	}
	x := a.Parts[len(a.Parts)-1]
	if !strings.HasSuffix(x.Path, "/x/events/"+in.Result.Fights[0].ID+"/000.json.gz") || !bytes.Equal(x.Gzip, b.Parts[len(b.Parts)-1].Gzip) {
		t.Fatalf("event part path/bytes: %s", x.Path)
	}
}

func TestEventPartNoAdvancedColumnsWithoutAdvancedFields(t *testing.T) {
	p := mt.Player("Practice-Plain")
	boss := mt.Creature("Practice Sentinel", 42)
	f := model.Fight{ID: strings.Repeat("c", 64), Boss: true, StartMs: 1000, EndMs: 5000, Players: []model.Actor{p},
		Events: []model.Event{mt.At(2000).Src(p).Dst(boss).Damage(5, -1).Build()}}
	v, err := EventPart(Night{Players: []model.Actor{p}}, f)
	if err != nil {
		t.Fatal(err)
	}
	ev := v["events"].(object)
	if v["advanced"] != false || len(ev) != len(EventColumns) || ev["hp"] != nil {
		t.Fatalf("advanced columns written for a plain fight: %v", v)
	}
}

// Over the per-part cap the fight's events are omitted whole: one note, no
// rows; the base pack and the fight slice still build.
func TestEventPartOverCapOmitted(t *testing.T) {
	in, _ := eventFixture(t)
	value, err := EventPart(Night{Players: in.Result.NightRoster()}, in.Result.Fights[0])
	if err != nil {
		t.Fatal(err)
	}
	_, size, err := EventPartSize(value)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		cap  int
		kept bool
	}{{size, true}, {size - 1, false}} {
		p, slice, part := encodeEvents(t, in, Events{PartGzipBytes: c.cap})
		if slice == nil || part == nil || len(p.Manifest.Extras) != 1 {
			t.Fatalf("cap %d (size %d): slice or note missing", c.cap, size)
		}
		if c.kept != (part["omitted"] == nil) || !c.kept && (part["count"] != float64(0) || part["omitted"].(map[string]any)["reason"] != "partBytes") {
			t.Fatalf("cap %d (size %d): %v", c.cap, size, part["omitted"])
		}
	}
}

// Bosses are kept whatever the trash total; trash parts are kept in night order
// while the night's trash total stays within the budget.
func TestEventTrashBudget(t *testing.T) {
	p := mt.Player("Practice-Puller")
	mob := mt.Creature("Practice Mob", 50)
	fight := func(id string, boss bool, hits int) model.Fight {
		f := model.Fight{ID: strings.Repeat(id, 64), Boss: boss, StartMs: 1000, EndMs: 100000, Players: []model.Actor{p}}
		for i := 0; i < hits; i++ {
			f.Events = append(f.Events, mt.At(int64(1000+i*37)).Src(p).Dst(mob).Spell(int64(900000+i%7), "Practice Hit").Damage(int64(100+i*13%97), -1).Build())
		}
		return f
	}
	night := Night{Players: []model.Actor{p}}
	fs := []model.Fight{fight("1", false, 400), fight("2", true, 2000), fight("3", false, 900), fight("4", false, 50)}
	sizes := []int{}
	for _, f := range fs {
		v, err := EventPart(night, f)
		if err != nil {
			t.Fatal(err)
		}
		_, n, err := EventPartSize(v)
		if err != nil {
			t.Fatal(err)
		}
		sizes = append(sizes, n)
	}
	kept := func(w Events) string {
		objects, err := w.Write(night, fs)
		if err != nil {
			t.Fatal(err)
		}
		ids := ""
		for _, o := range objects {
			if o.Value["omitted"] == nil {
				ids += o.FightID[:1]
			}
		}
		return ids
	}
	if limits.EventTrashBytes != 40<<20 {
		t.Fatalf("trash budget %d, want the W10c 40 MiB", limits.EventTrashBytes)
	}
	if got := kept(Events{}); got != "1234" {
		t.Fatalf("default budget kept %q", got)
	}
	// Room for the first trash part and the small last one, not the middle one.
	if got := kept(Events{TrashGzipBytes: sizes[0] + sizes[3]}); got != "124" {
		t.Fatalf("budget kept %q (sizes %v)", got, sizes)
	}
	if got := kept(Events{TrashGzipBytes: 1}); got != "2" {
		t.Fatalf("tiny budget kept %q", got)
	}
	if got := kept(Events{PartGzipBytes: sizes[1] - 1}); strings.Contains(got, "2") {
		t.Fatalf("boss over the part cap kept: %q", got)
	}
}

func TestEventPartJSONColumnsAreArrays(t *testing.T) {
	in, _ := eventFixture(t)
	_, _, part := encodeEvents(t, in, Events{})
	raw, _ := json.Marshal(part["events"])
	if bytes.Contains(raw, []byte("{\"t\":[{")) {
		t.Fatal("events must be columnar arrays, not row objects")
	}
}

// A night member acting in a fight that does not list them is not credited by
// the base slice, so the part must not give them a player number either.
func TestEventPartPlayerNumberOnlyForFightPlayers(t *testing.T) {
	listed, unlisted := mt.Player("Practice-Listed"), mt.Player("Practice-Unlisted")
	boss := mt.Creature("Practice Sentinel", 42)
	f := model.Fight{ID: strings.Repeat("d", 64), Boss: true, StartMs: 1000, EndMs: 5000, Players: []model.Actor{listed},
		Events: []model.Event{mt.At(2000).Src(listed).Dst(boss).Damage(5, -1).Build(), mt.At(2100).Src(unlisted).Dst(boss).Damage(7, -1).Build()}}
	v, err := EventPart(Night{Players: []model.Actor{unlisted, listed}}, f)
	if err != nil {
		t.Fatal(err)
	}
	units := v["units"].([]any)
	if units[0].(object)["roster"] != 1 || units[2].(object)["roster"] != nil || units[2].(object)["kind"] != "player" {
		t.Fatalf("player numbers: %v", units)
	}
}

// A pet whose owner never appears as an event actor in the fight: the owner
// still joins the unit table (after every event unit) and the pet's owner
// index points at it, never at index 0 (another player here), so the pet's
// damage is credited to its owner.
func TestEventPetOwnerNotAnEventActor(t *testing.T) {
	other, owner := mt.Player("Practice-Other"), mt.Player("Practice-Owner")
	pet, boss := mt.Creature("Practice Hound", 43), mt.Creature("Practice Sentinel", 42)
	f := model.Fight{ID: strings.Repeat("9", 64), Boss: true, StartMs: 1000, EndMs: 5000, Players: []model.Actor{other, owner},
		Owners: map[string]string{pet.ID: owner.ID}, Events: []model.Event{
			mt.At(2000).Src(other).Dst(boss).Damage(5, -1).Build(),
			mt.At(2100).Src(pet).Dst(boss).Damage(7, -1).Build(),
		}}
	v, err := EventPart(Night{Players: []model.Actor{other, owner}}, f)
	if err != nil {
		t.Fatal(err)
	}
	units := v["units"].([]any)
	if len(units) != 4 {
		t.Fatalf("want 4 units (other, boss, pet, owner), got %v", units)
	}
	if u := units[3].(object); u["name"] != "Practice-Owner" || u["kind"] != "player" || u["roster"] != 1 {
		t.Fatalf("owner row %v", u)
	}
	if u := units[2].(object); u["kind"] != "pet" || u["owner"] != 3 {
		t.Fatalf("pet row %v, want owner 3", u)
	}
	part := obj(t, canonicalOf(t, v))
	if got := eventCredit(part["units"].([]any), part["events"].(map[string]any)["src"].([]any)[1]); got != 1 {
		t.Fatalf("pet damage credited to %d, want the owner (1)", got)
	}
}
