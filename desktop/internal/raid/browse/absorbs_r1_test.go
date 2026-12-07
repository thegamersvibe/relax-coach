package browse

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func absorbRow(id any, name string, total, hits, max int64) map[string]any {
	return map[string]any{"spellId": id, "name": name, "total": float64(total), "hits": float64(hits), "crits": float64(0), "max": float64(max), "kind": "absorb"}
}

func absorbRows(t *testing.T, row map[string]any) []any {
	t.Helper()
	return row["abilities"].(map[string]any)["absorbs"].([]any)
}

// buiden r1 point 2: a gated absorb with no logged amount is skipped and counted
// in skippedAbsorbs, never a 0 hit and never a refusal. An explicit 0 is a
// logged amount (a 0 hit); a negative amount is credited as 0 (a hit).
func TestAbsorbsMissingAmountSkipped(t *testing.T) {
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	boss := mt.Creature("Practice Sentinel", 42)
	hit := mt.At(11000).Src(a).Dst(boss).Damage(5, -1).Build()
	absent := mt.At(12000).Src(boss).Dst(b).Absorb(a, 17, 0).Build()
	absent.Amount = model.Opt{}

	// Absent alone: the fight builds, nothing is credited, absorbs stay null.
	in := absorbInput(t, hit, absent)
	in.IncludeAbsorbs = true
	slice, rows := absorbFight(t, in)
	if slice["skippedAbsorbs"] != float64(1) {
		t.Fatalf("absent amount: skippedAbsorbs=%v", slice["skippedAbsorbs"])
	}
	if v, ok := slice["unattributedAbsorbs"]; !ok || v != nil {
		t.Fatalf("absent amount: unattributed=%v present=%v", v, ok)
	}
	for name, row := range rows {
		if v, ok := row["absorbs"]; !ok || v != nil || len(absorbRows(t, row)) != 0 {
			t.Fatalf("absent amount credited %s: absorbs=%v rows=%v", name, v, absorbRows(t, row))
		}
	}
	// Absent beside a logged 37: only the 37 is a hit.
	in = absorbInput(t, hit, absent, mt.At(13000).Src(boss).Dst(b).Absorb(a, 17, 37).Build())
	in.IncludeAbsorbs = true
	slice, rows = absorbFight(t, in)
	if row := rows["Ward-Caster"]; row["absorbs"] != float64(37) || !reflect.DeepEqual(absorbRows(t, row), []any{absorbRow(float64(17), "Spell 17", 37, 1, 37)}) {
		t.Fatalf("absent + 37: %v %v", row["absorbs"], absorbRows(t, row))
	}
	if slice["skippedAbsorbs"] != float64(1) || slice["unattributedAbsorbs"] != float64(0) {
		t.Fatalf("absent + 37: skipped=%v unattributed=%v", slice["skippedAbsorbs"], slice["unattributedAbsorbs"])
	}
	// An absent amount from an outside caster is not an unattributed 0 either.
	outsider := mt.At(12000).Src(boss).Dst(b).Absorb(mt.Creature("Visiting Warden", 77), 19, 0).Build()
	outsider.Amount = model.Opt{}
	in = absorbInput(t, hit, outsider)
	in.IncludeAbsorbs = true
	if slice, _ = absorbFight(t, in); slice["unattributedAbsorbs"] != nil || slice["skippedAbsorbs"] != float64(1) {
		t.Fatalf("absent outsider: unattributed=%v skipped=%v", slice["unattributedAbsorbs"], slice["skippedAbsorbs"])
	}

	// Explicit 0: a logged amount, credited as a 0 hit; absorbs becomes 0.
	in = absorbInput(t, hit, mt.At(12000).Src(boss).Dst(b).Absorb(a, 17, 0).Build())
	in.IncludeAbsorbs = true
	slice, rows = absorbFight(t, in)
	if row := rows["Ward-Caster"]; row["absorbs"] != float64(0) || !reflect.DeepEqual(absorbRows(t, row), []any{absorbRow(float64(17), "Spell 17", 0, 1, 0)}) {
		t.Fatalf("explicit 0: %v %v", row["absorbs"], absorbRows(t, row))
	}
	if slice["skippedAbsorbs"] != float64(0) {
		t.Fatalf("explicit 0 skipped: %v", slice["skippedAbsorbs"])
	}

	// Negative: credited as 0, still a hit, not skipped.
	in = absorbInput(t, hit, mt.At(12000).Src(boss).Dst(b).Absorb(a, 17, -5).Build())
	in.IncludeAbsorbs = true
	slice, rows = absorbFight(t, in)
	if row := rows["Ward-Caster"]; row["absorbs"] != float64(0) || !reflect.DeepEqual(absorbRows(t, row), []any{absorbRow(float64(17), "Spell 17", 0, 1, 0)}) {
		t.Fatalf("negative: %v %v", row["absorbs"], absorbRows(t, row))
	}
	if slice["skippedAbsorbs"] != float64(0) {
		t.Fatalf("negative skipped: %v", slice["skippedAbsorbs"])
	}

	// The sum guard reads no amount from an absent line: V is ignored.
	crafted := absent
	crafted.Amount = model.Opt{V: math.MaxInt64}
	in = absorbInput(t, hit, crafted, mt.At(13000).Src(boss).Dst(b).Absorb(a, 17, 37).Build())
	in.IncludeAbsorbs = true
	if slice, rows = absorbFight(t, in); rows["Ward-Caster"]["absorbs"] != float64(37) || slice["skippedAbsorbs"] != float64(1) {
		t.Fatalf("absent amount read its V: %v %v", rows["Ward-Caster"]["absorbs"], slice["skippedAbsorbs"])
	}
}

// buiden r1 point 3: shield names come from any event kind, including ones
// validateInput never text-checks (casts). A name that is not valid reader text
// falls back to "Spell <id>" instead of refusing the gated pack; a later valid
// name for the same id is used.
func TestAbsorbsInvalidShieldNameFallsBack(t *testing.T) {
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	boss := mt.Creature("Practice Sentinel", 42)
	long := model.Event{TimeMs: 10500, Kind: model.CastSuccess, Src: a, SpellID: 17, SpellName: strings.Repeat("w", 400)}
	shield := mt.At(12000).Src(boss).Dst(b).Absorb(a, 17, 300).Build()
	in := absorbInput(t, long, shield)
	in.IncludeAbsorbs = true
	_, rows := absorbFight(t, in)
	if got := absorbRows(t, rows["Ward-Caster"]); !reflect.DeepEqual(got, []any{absorbRow(float64(17), "Spell 17", 300, 1, 300)}) {
		t.Fatalf("invalid name not replaced: %v", got)
	}
	bad := long
	bad.SpellName = "\xff"
	good := model.Event{TimeMs: 10600, Kind: model.CastSuccess, Src: a, SpellID: 17, SpellName: "Practice Ward"}
	in = absorbInput(t, long, bad, good, shield)
	in.IncludeAbsorbs = true
	_, rows = absorbFight(t, in)
	if got := absorbRows(t, rows["Ward-Caster"]); !reflect.DeepEqual(got, []any{absorbRow(float64(17), "Practice Ward", 300, 1, 300)}) {
		t.Fatalf("valid later name not used: %v", got)
	}
}

// buiden r1 point 4: an absorb without a shield id and one with shield id 0 are
// the same unknown shield: one row, spellId 0, name "Unknown".
func TestAbsorbsNoShieldIDAndZeroShareRow(t *testing.T) {
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	boss := mt.Creature("Practice Sentinel", 42)
	none := mt.At(12000).Src(boss).Dst(b).Absorb(a, 0, 30).Build()
	none.ExtraSpellID = model.Opt{}
	zero := mt.At(13000).Src(boss).Dst(b).Absorb(a, 0, 50).Build()
	in := absorbInput(t, none, zero)
	in.IncludeAbsorbs = true
	_, rows := absorbFight(t, in)
	if got := absorbRows(t, rows["Ward-Caster"]); !reflect.DeepEqual(got, []any{absorbRow(float64(0), "Unknown", 80, 2, 50)}) {
		t.Fatalf("unknown shield rows: %v", got)
	}
}

// buiden r1 point 6 (surviving mutants): a zero-length fight skips every gated
// absorb even at the start; a skipped pre-start absorb still counts in the sum
// guard; the first name for a shield id wins.
func TestAbsorbsZeroLengthFightSkips(t *testing.T) {
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	boss := mt.Creature("Practice Sentinel", 42)
	in := absorbInput(t, mt.At(10000).Src(boss).Dst(b).Absorb(a, 17, 300).Build())
	f := &in.Result.Fights[0]
	f.EndMs, f.DurationMs = f.StartMs, model.Some(0)
	rebind(t, &in)
	in.IncludeAbsorbs = true
	slice, rows := absorbFight(t, in)
	if slice["skippedAbsorbs"] != float64(1) || slice["unattributedAbsorbs"] != nil {
		t.Fatalf("zero-length fight: skipped=%v unattributed=%v", slice["skippedAbsorbs"], slice["unattributedAbsorbs"])
	}
	for name, row := range rows {
		if row["absorbs"] != nil || len(absorbRows(t, row)) != 0 {
			t.Fatalf("zero-length fight credited %s: %v", name, row["absorbs"])
		}
	}
}

func TestAbsorbsPreStartAmountStillGuarded(t *testing.T) {
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	boss := mt.Creature("Practice Sentinel", 42)
	in := absorbInput(t, mt.At(9999).Src(boss).Dst(b).Absorb(a, 17, math.MaxInt64).Build(),
		mt.At(11000).Src(a).Dst(boss).Damage(5, -1).Build())
	in.IncludeAbsorbs = true
	if _, err := Encode(in); err == nil || !strings.HasPrefix(err.Error(), "browse: site schema violation: event.amount must be an integer in [0, ") {
		t.Fatalf("pre-start MaxInt64 absorb escaped the sum guard: %v", err)
	}
	in.IncludeAbsorbs = false
	if _, err := Encode(in); err != nil {
		t.Fatalf("flag off reads absorbs: %v", err)
	}
}

func TestAbsorbsFirstShieldNameWins(t *testing.T) {
	a, b := mt.Player("Ward-Caster"), mt.Player("Ward-Target")
	boss := mt.Creature("Practice Sentinel", 42)
	in := absorbInput(t, mt.At(10500).Src(a).Dst(b).Spell(17, "Practice Ward").Build(),
		mt.At(10600).Src(a).Dst(b).Spell(17, "Renamed Ward").Build(),
		mt.At(12000).Src(boss).Dst(b).Absorb(a, 17, 300).Build())
	in.IncludeAbsorbs = true
	_, rows := absorbFight(t, in)
	if got := absorbRows(t, rows["Ward-Caster"]); !reflect.DeepEqual(got, []any{absorbRow(float64(17), "Practice Ward", 300, 1, 300)}) {
		t.Fatalf("first name did not win: %v", got)
	}
}
