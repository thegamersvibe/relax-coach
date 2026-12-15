package score_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// 1.9.12 bear lookup (SPEC-1.9.12-bear-lookup): the feral talent tree has one
// spec id, so a bear tank and a cat are both DRUID.feral. The outside cell is
// chosen from the pull's form time: bear cell, feral (cat) cell, or none when
// the form is unclear (never the cat cell). Synthetic fixtures only; each is
// shaped after the real pull it names (P-codes in the spec).

// Spell ids as in the spec (rules/raid/specs.json "druid_forms").
const (
	formBearAura     = 5487    // Bear Form
	formDireBearAura = 9634    // Dire Bear Form
	formCatAura      = 768     // Cat Form
	passiveDireBear  = 9635    // Dire Bear Form (Passive): NOT a form aura
	abilityMaul      = 9881    // bear
	abilitySwipe     = 9908    // bear
	abilityLacerate  = 1235827 // bear
	abilityGrowl     = 6795    // bear (player Growl)
	abilityShred     = 9830    // cat
	abilityRake      = 9904    // cat
	abilityRip       = 9896    // cat
	petGrowl         = 14920   // hunter pet, same name as 6795
	petClaw          = 3009    // hunter pet, same name as cat Claw
)

// Snapshot medians, all distinct, so the chosen cell is readable from
// baseline_median_num.
const (
	bearMedian    = 100
	feralMedian   = 400
	balanceMedian = 250
	restoMedian   = 260
	protMedian    = 270
)

// druidConfig loads the shipped rules with the synthetic snapshot plus one
// dps cell per druid profile (and WARRIOR.protection) on boss 42 (encounter
// 3062); source names that boss's provider ("" keeps the key absent).
func druidConfig(t *testing.T, source string) cfg.Config {
	t.Helper()
	files := fstest.MapFS{}
	names, err := filepath.Glob("../../../../rules/raid/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(name)] = &fstest.MapFile{Data: b}
	}
	raw, err := os.ReadFile("../cfg/testdata/baseline-forever-synthetic.json")
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if source != "" {
		v["bosses"].([]any)[0].(map[string]any)["source"] = source
	}
	cells := v["cells"].([]any)
	for _, c := range []struct {
		class, spec, profile string
		median               int
	}{
		{"Druid", "Guardian", "DRUID.bear", bearMedian},
		{"Druid", "Feral", "DRUID.feral", feralMedian},
		{"Druid", "Balance", "DRUID.balance", balanceMedian},
		{"Druid", "Restoration", "DRUID.restoration", restoMedian},
		{"Warrior", "Protection", "WARRIOR.protection", protMedian},
	} {
		cells = append(cells, map[string]any{"bossId": 42, "metric": "dps", "class": c.class, "spec": c.spec, "profile": c.profile, "median": c.median, "p75": c.median, "entries": 60})
	}
	v["cells"] = cells
	raw, err = json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	files["baseline-forever.json"] = &fstest.MapFile{Data: raw}
	c, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatalf("druid snapshot refused: %v", err)
	}
	return c.Snapshot()
}

// druidFight is the two-dps fixture on boss 42 (encounter 3062), a kill:
// player 0 is the druid (spec), player 1 a WARRIOR.fury control. forms adds
// the pull's form and cast lines, given the pull start and length.
func druidFight(spec string, forms func(druid model.Actor, start, length int64) []model.Event) model.Fight {
	f := fixture("dps", "dps")
	f.EncounterID = 3062
	f.Specs = map[string]string{f.Players[0].ID: spec, f.Players[1].ID: "WARRIOR.fury"}
	for i := range f.Events {
		if f.Events[i].Kind == model.Damage {
			f.Events[i].Amount = model.Some(9000)
		}
	}
	if forms != nil {
		f.Events = append(f.Events, forms(f.Players[0], f.StartMs, f.DurationMs.V)...)
	}
	return f
}

func applied(at int64, p model.Actor, id int64) model.Event {
	return model.Event{TimeMs: at, Kind: model.AuraApplied, Src: p, Dst: p, SpellID: id, AuraType: "BUFF"}
}

func removed(at int64, p model.Actor, id int64) model.Event {
	return model.Event{TimeMs: at, Kind: model.AuraRemoved, Src: p, Dst: p, SpellID: id, AuraType: "BUFF"}
}

func cast(at int64, p model.Actor, id int64) model.Event {
	return model.Event{TimeMs: at, Kind: model.CastSuccess, Src: p, SpellID: id}
}

// druidOutput scores f (warcraftLogs: the reader switch) and returns the
// druid's and the control's output parts.
func druidOutput(t *testing.T, f model.Fight, c cfg.Config, warcraftLogs bool) (druid, control model.Part) {
	t.Helper()
	n := score.NewNight(model.RunRaid, []model.Fight{f}, nil, c)
	n.IncludeWarcraftLogsBaseline(warcraftLogs)
	n.Fight(f, nil)
	for _, s := range n.Result() {
		switch s.PlayerID {
		case f.Players[0].ID:
			druid = part(t, s, "output")
		case f.Players[1].ID:
			control = part(t, s, "output")
		}
	}
	return druid, control
}

const foreverAttribution = "external:forever-logs:2026-01-02"

// wantCell fails unless p used the external cell with this median.
func wantCell(t *testing.T, p model.Part, median int64, what string) {
	t.Helper()
	if p.Baseline != foreverAttribution || p.Evidence.Counts["baseline_median_num"] != median || p.Evidence.Counts["baseline_median_den"] != 1 {
		t.Fatalf("%s: want the cell with median %d, got baseline %q counts %v", what, median, p.Baseline, p.Evidence.Counts)
	}
	if _, unclear := p.Evidence.Counts["druid_form_unclear"]; unclear {
		t.Fatalf("%s: a decided pull marked unclear: %v", what, p.Evidence.Counts)
	}
}

// wantNoCell fails unless p took the no-cell path: the same output as with no
// snapshot at all (the druid_form_* evidence aside), never the cat cell.
func wantNoCell(t *testing.T, f model.Fight, c cfg.Config, p model.Part, what string) {
	t.Helper()
	if strings.HasPrefix(p.Baseline, "external:") || p.Evidence.Counts["baseline_median_num"] != 0 {
		t.Fatalf("%s: unclear form used an outside cell: baseline %q counts %v", what, p.Baseline, p.Evidence.Counts)
	}
	if p.Evidence.Counts["druid_form_unclear"] != 1 {
		t.Fatalf("%s: unclear pull not marked druid_form_unclear: %v", what, p.Evidence.Counts)
	}
	none := c
	none.Forever = nil
	want, _ := druidOutput(t, f, none, false)
	got := p
	got.Evidence.Counts = withoutFormCounts(p.Evidence.Counts)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: unclear output differs from the no-snapshot output:\n got %+v\nwant %+v", what, got, want)
	}
}

func withoutFormCounts(c map[string]int64) map[string]int64 {
	out := maps.Clone(c)
	for k := range out {
		if strings.HasPrefix(k, "druid_form_") {
			delete(out, k)
		}
	}
	return out
}

func wantFormCounts(t *testing.T, p model.Part, bear, cat, unknown int64, what string) {
	t.Helper()
	c := p.Evidence.Counts
	if c["druid_form_bear_ms"] != bear || c["druid_form_cat_ms"] != cat || c["druid_form_unknown_ms"] != unknown {
		t.Fatalf("%s: form evidence bear/cat/unknown = %d/%d/%d, want %d/%d/%d (counts %v)", what, c["druid_form_bear_ms"], c["druid_form_cat_ms"], c["druid_form_unknown_ms"], bear, cat, unknown, c)
	}
	for _, k := range []string{"druid_form_bear_ms", "druid_form_cat_ms", "druid_form_unknown_ms"} {
		if _, ok := c[k]; !ok {
			t.Fatalf("%s: %s missing (counts %v)", what, k, c)
		}
	}
}

func wantNoFormCounts(t *testing.T, p model.Part, what string) {
	t.Helper()
	for k := range p.Evidence.Counts {
		if strings.HasPrefix(k, "druid_form_") {
			t.Fatalf("%s: %s on a part that must not carry druid form evidence (counts %v)", what, k, p.Evidence.Counts)
		}
	}
}

// 13 Dec 3484 shape: a feral-talent druid in Dire Bear the whole pull,
// Maul/Swipe/Lacerate. The bear cell, not the cat cell.
func TestDruidForm_BearPullUsesBearCell(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formDireBearAura), cast(s+1000, d, abilityMaul), cast(s+2000, d, abilitySwipe), cast(s+3000, d, abilityLacerate), cast(s+n/2, d, abilityMaul)}
	})
	druid, control := druidOutput(t, f, druidConfig(t, ""), false)
	wantCell(t, druid, bearMedian, "bear pull")
	wantFormCounts(t, druid, f.DurationMs.V, 0, 0, "bear pull")
	// The control keeps its own WARRIOR.fury cell and carries no form keys.
	wantCell(t, control, 200, "control")
	wantNoFormCounts(t, control, "control")
}

// 13 Dec 3486 shape: cat 94% (Shred/Rake/Rip). The feral cell, as today.
func TestDruidForm_CatPullKeepsFeralCell(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{removed(s+n*5/100, d, formDireBearAura), applied(s+n*5/100+1, d, formCatAura),
			cast(s+n/10, d, abilityShred), cast(s+n/5, d, abilityRake), cast(s+n/2, d, abilityRip)}
	})
	druid, _ := druidOutput(t, f, druidConfig(t, ""), false)
	wantCell(t, druid, feralMedian, "cat pull")
	n := f.DurationMs.V
	wantFormCounts(t, druid, n*5/100, n-n*5/100-1, 1, "cat pull")
}

// 13 Dec 3483 shape: bear 52 / cat 46 / none 2. No outside cell; the cat cell
// is in the snapshot and NOT used.
func TestDruidForm_HalfAndHalfIsUnclear(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{cast(s+1000, d, abilityMaul), removed(s+n*52/100, d, formDireBearAura), applied(s+n*54/100, d, formCatAura), cast(s+n*60/100, d, abilityShred)}
	})
	c := druidConfig(t, "")
	druid, _ := druidOutput(t, f, c, false)
	wantNoCell(t, f, c, druid, "half and half")
	n := f.DurationMs.V
	wantFormCounts(t, druid, n*52/100, n-n*54/100, n*2/100, "half and half")
}

// 10 Dec 3338 cat-druid shape: in caster form nearly all pull, cat 2.6%.
func TestDruidForm_CasterPullIsUnclear(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s+n*974/1000, d, formCatAura), cast(s+n*98/100, d, abilityShred)}
	})
	c := druidConfig(t, "")
	druid, _ := druidOutput(t, f, c, false)
	wantNoCell(t, f, c, druid, "caster pull")
	n := f.DurationMs.V
	wantFormCounts(t, druid, 0, n-n*974/1000, n*974/1000, "caster pull")
}

// COMBATANT_INFO never lists a druid form: the first form line, Removed 9634 at
// 40%, says he was in bear from the pull. With the back-fill the pull is 80%
// bear (bear cell); without it, 40% (unclear).
func TestDruidForm_PrePullBearFromFirstRemoved(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		info := model.Event{TimeMs: s, Kind: model.CombatantInfo, Src: d, Dst: d}
		return []model.Event{info, removed(s+n*40/100, d, formDireBearAura), applied(s+n*60/100, d, formBearAura)}
	})
	druid, _ := druidOutput(t, f, druidConfig(t, ""), false)
	n := f.DurationMs.V
	wantFormCounts(t, druid, n*80/100, 0, n*20/100, "pre-pull bear")
	wantCell(t, druid, bearMedian, "pre-pull bear")
}

// No form aura line at all, only Maul/Swipe from 1 s: bear from the pull.
func TestDruidForm_PrePullBearFromAbilitiesOnly(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{cast(s+1000, d, abilityMaul), cast(s+4000, d, abilitySwipe), cast(s+n/2, d, abilityMaul)}
	})
	druid, _ := druidOutput(t, f, druidConfig(t, ""), false)
	wantFormCounts(t, druid, f.DurationMs.V, 0, 0, "abilities only")
	wantCell(t, druid, bearMedian, "abilities only")
}

// The first form line is Applied 768 at 30%: [0, 30%) is no form, so the form
// share is 0.70 (all cat: the feral cell).
func TestDruidForm_FirstAppliedBackfillsNone(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s+n*30/100, d, formCatAura), cast(s+n/2, d, abilityShred)}
	})
	druid, _ := druidOutput(t, f, druidConfig(t, ""), false)
	n := f.DurationMs.V
	wantFormCounts(t, druid, 0, n-n*30/100, n*30/100, "first applied")
	wantCell(t, druid, feralMedian, "first applied")
}

// 9635 "Dire Bear Form (Passive)" is not a form aura: alone it leaves the
// form unknown, so unclear.
func TestDruidForm_PassiveDireBearIgnored(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, passiveDireBear)}
	})
	c := druidConfig(t, "")
	druid, _ := druidOutput(t, f, c, false)
	wantNoCell(t, f, c, druid, "passive only")
	wantFormCounts(t, druid, 0, 0, f.DurationMs.V, "passive only")
}

// A Maul cast while the aura state is cat is a conflict: unclear, even though
// the pull is all cat by its auras.
func TestDruidForm_ConflictIsUnclear(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formCatAura), cast(s+1000, d, abilityShred), cast(s+n/2, d, abilityMaul)}
	})
	c := druidConfig(t, "")
	druid, _ := druidOutput(t, f, c, false)
	wantNoCell(t, f, c, druid, "conflict")
	wantFormCounts(t, druid, 0, f.DurationMs.V, 0, "conflict")
}

// Only the druid's own casts count, matched by id: a hunter pet's Growl
// 14920 / Claw 3009 and another player's Maul/Growl change nothing.
func TestDruidForm_PetSameNameIgnored(t *testing.T) {
	cat := func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formCatAura), cast(s+1000, d, abilityShred)}
	}
	plain := druidFight("DRUID.feral", cat)
	noisy := druidFight("DRUID.feral", cat)
	pet := model.Actor{ID: "Pet-0-1-2-3-4-0000000001", Name: "Wolf"}
	other := noisy.Players[1]
	s, n := noisy.StartMs, noisy.DurationMs.V
	noisy.Owners = map[string]string{pet.ID: other.ID}
	noisy.Events = append(noisy.Events,
		model.Event{TimeMs: s + n/4, Kind: model.CastSuccess, Src: pet, Dst: noisy.Players[0], SpellID: petGrowl, SpellName: "Growl"},
		model.Event{TimeMs: s + n/3, Kind: model.CastSuccess, Src: pet, SpellID: petClaw, SpellName: "Claw"},
		model.Event{TimeMs: s + n/2, Kind: model.CastSuccess, Src: other, Dst: noisy.Players[0], SpellID: abilityMaul, SpellName: "Maul"},
		model.Event{TimeMs: s + n/2 + 1, Kind: model.CastSuccess, Src: other, Dst: noisy.Players[0], SpellID: abilityGrowl, SpellName: "Growl"},
		applied(s+n/2+2, other, formDireBearAura),
	)
	c := druidConfig(t, "")
	want, _ := druidOutput(t, plain, c, false)
	got, _ := druidOutput(t, noisy, c, false)
	wantCell(t, got, feralMedian, "pet noise")
	wantFormCounts(t, got, 0, n, 0, "pet noise")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pet/other casts changed the druid's output:\n got %+v\nwant %+v", got, want)
	}
}

// The B3 edges, exact: bear share 4/5 -> bear, 4/5 minus 1 ms -> unclear;
// cat share 4/5 -> feral; form share exactly 1/2 passes, minus 1 ms unclear.
func TestDruidForm_ThresholdEdges(t *testing.T) {
	c := druidConfig(t, "")
	for _, tc := range []struct {
		name   string
		forms  func(d model.Actor, s, n int64) []model.Event
		median int64 // 0: unclear
	}{
		{"bear 4/5", func(d model.Actor, s, n int64) []model.Event {
			return []model.Event{removed(s+n*4/5, d, formDireBearAura), applied(s+n*4/5, d, formCatAura)}
		}, bearMedian},
		{"bear 4/5 - 1ms", func(d model.Actor, s, n int64) []model.Event {
			return []model.Event{removed(s+n*4/5-1, d, formDireBearAura), applied(s+n*4/5-1, d, formCatAura)}
		}, 0},
		{"cat 4/5", func(d model.Actor, s, n int64) []model.Event {
			return []model.Event{removed(s+n*4/5, d, formCatAura), applied(s+n*4/5, d, formDireBearAura)}
		}, feralMedian},
		{"cat 4/5 - 1ms", func(d model.Actor, s, n int64) []model.Event {
			return []model.Event{removed(s+n*4/5-1, d, formCatAura), applied(s+n*4/5-1, d, formDireBearAura)}
		}, 0},
		{"form share 1/2", func(d model.Actor, s, n int64) []model.Event {
			return []model.Event{applied(s+n/2, d, formDireBearAura)}
		}, bearMedian},
		{"form share 1/2 - 1ms", func(d model.Actor, s, n int64) []model.Event {
			return []model.Event{applied(s+n/2+1, d, formDireBearAura)}
		}, 0},
	} {
		f := druidFight("DRUID.feral", tc.forms)
		druid, _ := druidOutput(t, f, c, false)
		if tc.median == 0 {
			wantNoCell(t, f, c, druid, tc.name)
		} else {
			wantCell(t, druid, tc.median, tc.name)
		}
	}
}

// Every other spec keeps today's lookup (its own f.Specs cell, none for ""),
// bear lines or not, and carries no form evidence.
func TestDruidForm_OtherSpecsUntouched(t *testing.T) {
	c := druidConfig(t, "")
	bear := func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formDireBearAura), cast(s+1000, d, abilityMaul), cast(s+2000, d, abilitySwipe)}
	}
	for spec, median := range map[string]int64{"DRUID.balance": balanceMedian, "DRUID.restoration": restoMedian, "WARRIOR.protection": protMedian, "": 0} {
		f := druidFight(spec, bear)
		druid, _ := druidOutput(t, f, c, false)
		if median == 0 {
			if strings.HasPrefix(druid.Baseline, "external:") {
				t.Fatalf("spec %q: %+v", spec, druid)
			}
		} else {
			wantCell(t, druid, median, spec)
		}
		wantNoFormCounts(t, druid, spec)
		plain, _ := druidOutput(t, druidFight(spec, nil), c, false)
		if druid.Baseline != plain.Baseline || druid.Evidence.Counts["baseline_median_num"] != plain.Evidence.Counts["baseline_median_num"] {
			t.Fatalf("spec %q: form lines changed the lookup: %+v vs %+v", spec, druid, plain)
		}
	}
}

// A wipe returns before the lookup: no outside cell, no form evidence.
func TestDruidForm_WipeUnchanged(t *testing.T) {
	c := druidConfig(t, "")
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formDireBearAura), cast(s+1000, d, abilityMaul)}
	})
	f.Success = model.Some(0)
	druid, _ := druidOutput(t, f, c, false)
	if strings.HasPrefix(druid.Baseline, "external:") {
		t.Fatalf("wipe used an outside cell: %+v", druid)
	}
	wantNoFormCounts(t, druid, "wipe")
	none := c
	none.Forever = nil
	want, _ := druidOutput(t, f, none, false)
	if !reflect.DeepEqual(druid, want) {
		t.Fatalf("wipe output moved:\n got %+v\nwant %+v", druid, want)
	}
}

// A merged WCL Guardian cell (Druid/Guardian -> DRUID.bear, source
// warcraftlogs) is used with the reader switch on, attributed
// external:warcraft-logs:<date>; with it off it is not used.
func TestDruidForm_WCLGuardianCellMatches(t *testing.T) {
	c := druidConfig(t, "warcraftlogs")
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formDireBearAura), cast(s+1000, d, abilityMaul)}
	})
	on, _ := druidOutput(t, f, c, true)
	if on.Baseline != "external:warcraft-logs:2026-01-02" || on.Evidence.Counts["baseline_median_num"] != bearMedian {
		t.Fatalf("switch on: Guardian cell not used: %+v", on)
	}
	off, _ := druidOutput(t, f, c, false)
	if strings.HasPrefix(off.Baseline, "external:") || off.Evidence.Counts["baseline_median_num"] != 0 {
		t.Fatalf("switch off: Guardian cell used: %+v", off)
	}
}

// B5 evidence: the three druid_form_* counts on a DRUID.feral player's output
// part sum to the pull; no other player's part has them, and with no
// snapshot loaded nothing is added (main's night files stay byte-identical).
func TestDruidForm_EvidenceCounts(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{removed(s+n/10, d, formCatAura), applied(s+n/10+1, d, formDireBearAura)}
	})
	c := druidConfig(t, "")
	druid, control := druidOutput(t, f, c, false)
	n := f.DurationMs.V
	wantFormCounts(t, druid, n-n/10-1, n/10, 1, "mixed")
	wantNoFormCounts(t, control, "control")
	none := c
	none.Forever = nil
	druid, control = druidOutput(t, f, none, false)
	wantNoFormCounts(t, druid, "no snapshot")
	wantNoFormCounts(t, control, "no snapshot control")
}
