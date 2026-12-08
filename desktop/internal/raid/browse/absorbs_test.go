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

// absorbInput: shield caster A, shielded B, attacker the boss. A 1,000 hit on B
// lands 700 and A's ward absorbs 300; A's pet and an outside NPC also shield B.
func absorbInput(t *testing.T, events ...model.Event) Input {
	t.Helper()
	in := sample(t)
	f := &in.Result.Fights[0]
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	f.Players = []model.Actor{a, b}
	in.Result.Roster = []model.Actor{a, b}
	f.Events = events
	f.Owners = map[string]string{mt.Pet("Ward Spirit", a).ID: a.ID}
	rebind(t, &in)
	return in
}

func absorbFight(t *testing.T, in Input) (map[string]any, map[string]map[string]any) {
	t.Helper()
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	slice := obj(t, p.Parts[1].JSON)
	rows := map[string]map[string]any{}
	names := obj(t, p.Parts[0].JSON)["players"].([]any)
	for _, v := range slice["players"].([]any) {
		row := v.(map[string]any)
		if row["player"] == nil {
			rows[""] = row
			continue
		}
		rows[names[int(row["player"].(float64))].(map[string]any)["name"].(string)] = row
	}
	return slice, rows
}

func wardEvents() []model.Event {
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	boss := mt.Creature("Practice Sentinel", 42)
	pet := mt.Pet("Ward Spirit", a)
	outsider := mt.Creature("Visiting Warden", 77)
	hit := mt.At(12000).Src(boss).Dst(b).Damage(700, -1).Build()
	hit.Absorbed = model.Some(300)
	return []model.Event{
		mt.At(11000).Src(a).Dst(b).Spell(17, "Practice Ward").Build(),
		hit,
		mt.At(12000).Src(boss).Dst(b).Absorb(a, 17, 300).Build(),
		mt.At(13000).Src(boss).Dst(b).Absorb(pet, 18, 50).Build(),
		mt.At(14000).Src(boss).Dst(b).Absorb(outsider, 19, 40).Build(),
		mt.At(15000).Src(a).Dst(b).Heal(200, 20).Build(),
	}
}

func TestAbsorbsCreditShieldCaster(t *testing.T) {
	in := absorbInput(t, wardEvents()...)
	in.IncludeAbsorbs = true
	slice, rows := absorbFight(t, in)
	caster, target := rows["Ward-Caster"], rows["Ward-Target"]
	// 300 from A's ward plus 50 from A's pet; never the attacker or target.
	if caster["absorbs"] != float64(350) || target["absorbs"] != float64(0) {
		t.Fatalf("absorb credit caster=%v target=%v", caster["absorbs"], target["absorbs"])
	}
	if _, ok := rows[""]; ok {
		t.Fatal("owned pet shield made an unowned-pet row")
	}
	if slice["unattributedAbsorbs"] != float64(40) {
		t.Fatalf("outside caster unattributed=%v", slice["unattributedAbsorbs"])
	}
	// Healing stays amount - overheal; absorbs are never added to it.
	if caster["healing"] != float64(180) || target["damageTaken"] != float64(700) {
		t.Fatalf("healing/taken changed: %v %v", caster["healing"], target["damageTaken"])
	}
	want := []any{
		map[string]any{"spellId": float64(17), "name": "Practice Ward", "total": float64(300), "hits": float64(1), "crits": float64(0), "max": float64(300), "kind": "absorb"},
		map[string]any{"spellId": float64(18), "name": "Spell 18", "total": float64(50), "hits": float64(1), "crits": float64(0), "max": float64(50), "kind": "absorb"},
	}
	if got := caster["abilities"].(map[string]any)["absorbs"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("absorb ability rows %v", got)
	}
	if got := target["abilities"].(map[string]any)["absorbs"]; !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("target ability rows %v", got)
	}
}

func TestAbsorbsUnownedPetFoldsLikeHeals(t *testing.T) {
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	stray := mt.Pet("Stray Spirit", mt.Player("Elsewhere"))
	in := absorbInput(t, mt.At(12000).Src(mt.Creature("Practice Sentinel", 42)).Dst(b).Absorb(stray, 18, 25).Build(),
		mt.At(13000).Src(a).Dst(b).Heal(10, 0).Build())
	in.IncludeAbsorbs = true
	slice, rows := absorbFight(t, in)
	if rows[""] == nil || rows[""]["absorbs"] != float64(25) || slice["unattributedAbsorbs"] != float64(0) {
		t.Fatalf("unowned pet absorb: rows=%v unattributed=%v", rows[""], slice["unattributedAbsorbs"])
	}
}

func TestAbsorbsMissedAbsorbAloneCreditsNothing(t *testing.T) {
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	boss := mt.Creature("Practice Sentinel", 42)
	miss := mt.At(12000).Src(boss).Dst(b).Miss("ABSORB").Build()
	miss.Absorbed = model.Some(300)
	in := absorbInput(t, miss, mt.At(13000).Src(a).Dst(boss).Damage(5, -1).Build())
	in.IncludeAbsorbs = true
	slice, rows := absorbFight(t, in)
	// No SPELL_ABSORBED line at all: null, not zero, on every row and the fight.
	if v, ok := slice["unattributedAbsorbs"]; !ok || v != nil {
		t.Fatalf("unattributed=%v present=%v", v, ok)
	}
	for name, row := range rows {
		if v, ok := row["absorbs"]; !ok || v != nil {
			t.Fatalf("%s absorbs=%v present=%v", name, v, ok)
		}
	}
}

func TestAbsorbsReaderGateAndFormatOne(t *testing.T) {
	for _, version := range []int{1, 2} {
		in := absorbInput(t, wardEvents()...)
		in.FormatVersion = version
		base, err := Encode(in)
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range base.Parts {
			if bytes.Contains(part.JSON, []byte("bsorbs")) || bytes.Contains(part.JSON, []byte(`"absorb"`)) {
				t.Fatalf("format %d default wrote absorb fields", version)
			}
		}
		in.IncludeAbsorbs = true
		next, err := Encode(in)
		if err != nil {
			t.Fatal(err)
		}
		for i, p := range base.Parts {
			same := bytes.Equal(p.JSON, next.Parts[i].JSON)
			if version == 1 && !same {
				t.Fatal("format 1 changed by IncludeAbsorbs")
			}
			if version == 2 && i == 0 && !same {
				t.Fatal("browse index changed by IncludeAbsorbs")
			}
		}
		if version == 2 {
			// Opted-in output is the base slice plus only the absorb fields.
			got := obj(t, next.Parts[1].JSON)
			old := obj(t, base.Parts[1].JSON)
			delete(got, "unattributedAbsorbs")
			if got["skippedAbsorbs"] != float64(0) {
				t.Fatalf("skippedAbsorbs=%v", got["skippedAbsorbs"])
			}
			delete(got, "skippedAbsorbs")
			for _, v := range got["players"].([]any) {
				row := v.(map[string]any)
				delete(row, "absorbs")
				delete(row["abilities"].(map[string]any), "absorbs")
			}
			if !reflect.DeepEqual(got, old) {
				t.Fatal("IncludeAbsorbs changed base slice fields")
			}
		}
	}
}

// An absorb from an unowned pet would open the unowned-pet row only when the
// gate is on for format 2; off (or format 1) the slice must not change at all.
func TestAbsorbsGateNeverOpensUnownedRow(t *testing.T) {
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	stray := mt.Pet("Stray Spirit", mt.Player("Elsewhere"))
	plain := mt.At(13000).Src(a).Dst(mt.Creature("Practice Sentinel", 42)).Damage(5, -1).Build()
	shield := mt.At(12000).Src(mt.Creature("Practice Sentinel", 42)).Dst(b).Absorb(stray, 18, 25).Build()
	for _, version := range []int{1, 2} {
		want := absorbInput(t, plain)
		want.FormatVersion = version
		base, err := Encode(want)
		if err != nil {
			t.Fatal(err)
		}
		for _, include := range []bool{false, true} {
			if version == 2 && include {
				continue // covered by TestAbsorbsUnownedPetFoldsLikeHeals
			}
			in := absorbInput(t, shield, plain)
			in.FormatVersion, in.IncludeAbsorbs = version, include
			got, err := Encode(in)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(obj2(t, got.Parts[1].JSON), obj2(t, base.Parts[1].JSON)) {
				t.Fatalf("format %d include=%v changed the slice", version, include)
			}
		}
	}
}

// obj2 drops the night binding (the absorb line changes the night revision).
func obj2(t *testing.T, raw []byte) []byte {
	t.Helper()
	v := obj(t, raw)
	delete(v, "nightId")
	delete(v, "revision")
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAbsorbsOptInValidatedSeparately(t *testing.T) {
	v := &absorbView{lines: 1, rows: []absorbTotals{{total: -1}}}
	slice := object{"players": []any{object{"abilities": object{}}}}
	if err := appendFightAbsorbs(slice, v); err == nil || !strings.Contains(err.Error(), "fight.players.absorbs") {
		t.Fatalf("negative absorbs accepted: %v", err)
	}
	if err := appendFightAbsorbs(slice, &absorbView{lines: 1}); err == nil {
		t.Fatal("misaligned absorb rows accepted")
	}
	v = &absorbView{lines: 1, unattributed: maxSafe + 1, rows: []absorbTotals{{}}}
	if err := appendFightAbsorbs(slice, v); err == nil || !strings.Contains(err.Error(), "unattributedAbsorbs") {
		t.Fatalf("unsafe unattributed accepted: %v", err)
	}
	v = &absorbView{skipped: maxSafe + 1, rows: []absorbTotals{{}}}
	if err := appendFightAbsorbs(slice, v); err == nil || !strings.Contains(err.Error(), "skippedAbsorbs") {
		t.Fatalf("unsafe skipped count accepted: %v", err)
	}
}

func TestAbsorbAbilityRowsFoldOther(t *testing.T) {
	row := &playerTotals{}
	for id := int64(1); id <= 22; id++ {
		e := mt.At(0).Absorb(mt.Player("Ward-Caster"), id, 0).Build()
		addAbsorb(row, e, id, map[int64]string{})
	}
	list := absorbAbilityRows(row.absorbs)
	if len(list) != 21 {
		t.Fatalf("rows=%d", len(list))
	}
	other := list[20].(object)
	if other["spellId"] != nil || other["name"] != "Other" || other["total"] != int64(3) || other["hits"] != int64(2) || other["kind"] != "absorb" {
		t.Fatalf("other row %v", other)
	}
	if err := validateRule(absorbListRule, list, "list"); err != nil {
		t.Fatal(err)
	}
}

// mintWrapInput is the crafted case from review: 2048 lines of maxSafe plus one
// of 2053 would wrap int64 to 5 on one caster's row.
func mintWrapInput(t *testing.T, heals bool) Input {
	t.Helper()
	in := sample(t)
	f := &in.Result.Fights[0]
	p := f.Players[0]
	boss := mt.Creature("Practice Sentinel", 42)
	line := func(at, amount int64) model.Event {
		if heals {
			return mt.At(at).Src(p).Dst(p).Spell(17, "Practice Ward").Heal(amount, 0).Build()
		}
		return mt.At(at).Src(boss).Dst(p).Absorb(p, 17, amount).Build()
	}
	for i := int64(0); i < 2048; i++ {
		f.Events = append(f.Events, line(12000+i, maxSafe))
	}
	f.Events = append(f.Events, line(15000, 2053))
	rebind(t, &in)
	return in
}

func TestAbsorbsShareHealSumGuard(t *testing.T) {
	const class = "browse: site schema violation: event.amount must be an integer in [0, "
	heal := mintWrapInput(t, true)
	heal.IncludeAbsorbs = true
	if _, err := Encode(heal); err == nil || !strings.HasPrefix(err.Error(), class) {
		t.Fatalf("heal control: %v", err)
	}
	in := mintWrapInput(t, false)
	in.IncludeAbsorbs = true
	if _, err := Encode(in); err == nil || !strings.HasPrefix(err.Error(), class) {
		t.Fatalf("absorb wrap not refused like heals: %v", err)
	}
	// Flag off: absorbs are not read, so the same input still encodes unchanged.
	in.IncludeAbsorbs = false
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range p.Parts {
		if bytes.Contains(part.JSON, []byte("bsorbs")) {
			t.Fatal("flag off wrote absorb fields")
		}
	}
	// Format 1 never reads absorbs either.
	in.IncludeAbsorbs, in.FormatVersion = true, 1
	if _, err := Encode(in); err != nil {
		t.Fatalf("format 1: %v", err)
	}
}

// An absorb outside the usable fight clock is skipped, never a refusal: an
// opening line logged just before the encounter start must not refuse a whole
// boss fight. It is not credited anywhere and only counts in skippedAbsorbs.
// Heals keep their refusal.
func TestAbsorbsOutsideFightClockSkipped(t *testing.T) {
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	boss := mt.Creature("Practice Sentinel", 42)
	stray := mt.Pet("Stray Spirit", mt.Player("Elsewhere"))
	outsider := mt.Creature("Visiting Warden", 77)
	hit := mt.At(12000).Src(a).Dst(boss).Damage(5, -1).Build()
	const want = "browse: measured event outside usable fight clock"
	heal := absorbInput(t, mt.At(9999).Src(a).Dst(b).Heal(10, 0).Build(), hit)
	if _, err := Encode(heal); err == nil || err.Error() != want {
		t.Fatalf("heal control: %v", err)
	}
	// 1 ms before the fight start (sample fights start at 10000).
	in := absorbInput(t, mt.At(9999).Src(boss).Dst(b).Absorb(a, 17, 300).Build(), hit)
	in.IncludeAbsorbs = true
	slice, rows := absorbFight(t, in)
	if slice["skippedAbsorbs"] != float64(1) {
		t.Fatalf("skippedAbsorbs=%v", slice["skippedAbsorbs"])
	}
	// No credited line: null like a fight without absorbs, no ability rows.
	if v, ok := slice["unattributedAbsorbs"]; !ok || v != nil {
		t.Fatalf("unattributed=%v present=%v", v, ok)
	}
	for name, row := range rows {
		if v, ok := row["absorbs"]; !ok || v != nil {
			t.Fatalf("%s absorbs=%v present=%v", name, v, ok)
		}
		if list := row["abilities"].(map[string]any)["absorbs"].([]any); len(list) != 0 {
			t.Fatalf("%s absorb rows %v", name, list)
		}
	}
	// Skipped lines from a pet, an unowned pet and an NPC credit nothing and
	// open no row, while the in-clock line is credited as before.
	in = absorbInput(t, mt.At(9999).Src(boss).Dst(b).Absorb(a, 17, 300).Build(),
		mt.At(9000).Src(boss).Dst(b).Absorb(stray, 18, 25).Build(),
		mt.At(9500).Src(boss).Dst(b).Absorb(outsider, 19, 40).Build(),
		mt.At(10000).Src(boss).Dst(b).Absorb(a, 17, 120).Build(), hit)
	in.IncludeAbsorbs = true
	slice, rows = absorbFight(t, in)
	wantRows := []any{map[string]any{"spellId": float64(17), "name": "Spell 17", "total": float64(120), "hits": float64(1), "crits": float64(0), "max": float64(120), "kind": "absorb"}}
	if row := rows["Ward-Caster"]; row["absorbs"] != float64(120) || !reflect.DeepEqual(row["abilities"].(map[string]any)["absorbs"], wantRows) {
		t.Fatalf("in-clock absorb: %v %v", row["absorbs"], row["abilities"])
	}
	if _, ok := rows[""]; ok {
		t.Fatal("skipped unowned-pet absorb opened a row")
	}
	if slice["unattributedAbsorbs"] != float64(0) || slice["skippedAbsorbs"] != float64(3) {
		t.Fatalf("unattributed=%v skipped=%v", slice["unattributedAbsorbs"], slice["skippedAbsorbs"])
	}
	// Flag off: never read, never written.
	in.IncludeAbsorbs = false
	p, err := Encode(in)
	if err != nil {
		t.Fatalf("flag off: %v", err)
	}
	for _, part := range p.Parts {
		if bytes.Contains(part.JSON, []byte("bsorbs")) {
			t.Fatal("flag off wrote absorb fields")
		}
	}
}

func TestAbsorbsNegativeAmountClampedInGuard(t *testing.T) {
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	boss := mt.Creature("Practice Sentinel", 42)
	in := absorbInput(t, mt.At(12000).Src(boss).Dst(b).Absorb(a, 17, -500).Build(),
		mt.At(13000).Src(boss).Dst(b).Absorb(a, 17, 300).Build())
	in.IncludeAbsorbs = true
	_, rows := absorbFight(t, in)
	want := []any{map[string]any{"spellId": float64(17), "name": "Spell 17", "total": float64(300), "hits": float64(2), "crits": float64(0), "max": float64(300), "kind": "absorb"}}
	if row := rows["Ward-Caster"]; row["absorbs"] != float64(300) || !reflect.DeepEqual(row["abilities"].(map[string]any)["absorbs"], want) {
		t.Fatalf("negative absorb not clamped: %v %v", row["absorbs"], row["abilities"])
	}
	// A negative line counts as zero in the guard, so it cannot offset the sum.
	in = absorbInput(t, mt.At(12000).Src(boss).Dst(b).Absorb(a, 17, -maxSafe).Build(),
		mt.At(13000).Src(boss).Dst(b).Absorb(a, 17, maxSafe).Build(),
		mt.At(14000).Src(boss).Dst(b).Absorb(a, 17, 1).Build())
	in.IncludeAbsorbs = true
	if _, err := Encode(in); err == nil || !strings.Contains(err.Error(), "event.amount must be an integer in [0, 0]") {
		t.Fatalf("negative absorb offset the guard: %v", err)
	}
}

func TestAbsorbsCritCreditedNormally(t *testing.T) {
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	boss := mt.Creature("Practice Sentinel", 42)
	crit := mt.At(12000).Src(boss).Dst(b).Absorb(a, 17, 300).Build()
	crit.Crit = true
	in := absorbInput(t, crit, mt.At(13000).Src(boss).Dst(b).Absorb(a, 17, 100).Build())
	in.IncludeAbsorbs = true
	_, rows := absorbFight(t, in)
	want := []any{map[string]any{"spellId": float64(17), "name": "Spell 17", "total": float64(400), "hits": float64(2), "crits": float64(1), "max": float64(300), "kind": "absorb"}}
	if row := rows["Ward-Caster"]; row["absorbs"] != float64(400) || !reflect.DeepEqual(row["abilities"].(map[string]any)["absorbs"], want) {
		t.Fatalf("crit absorb: %v %v", row["absorbs"], row["abilities"])
	}
}
