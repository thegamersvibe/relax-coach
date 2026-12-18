package score_test

import (
	"math"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"testing/fstest"
)

// The shipped rules plus the synthetic Forever baseline never change during a
// run: parse them once per test binary and hand every caller its own detached
// Snapshot, so test-local edits cannot leak into another case.
var loadForeverRules = sync.OnceValues(func() (*cfg.Config, error) {
	files := fstest.MapFS{}
	names, err := filepath.Glob("../../../../rules/raid/*.json")
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		files[filepath.Base(name)] = &fstest.MapFile{Data: b}
	}
	b, err := os.ReadFile("../cfg/testdata/baseline-forever-synthetic.json")
	if err != nil {
		return nil, err
	}
	files["baseline-forever.json"] = &fstest.MapFile{Data: b}
	return cfg.LoadFS(files)
})

func foreverConfig(t *testing.T) cfg.Config {
	t.Helper()
	c, err := loadForeverRules()
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}
func TestForeverOutputMedian(t *testing.T) {
	c := foreverConfig(t)
	f := fixture("dps", "dps", "dps") // one external row, two role peers
	f.EncounterID = 3062
	f.Specs = map[string]string{f.Players[0].ID: "WARRIOR.fury"}
	for i := range f.Events {
		if f.Events[i].Kind == model.Damage {
			f.Events[i].Amount = model.Some(9000)
		}
	}
	got := score.Score([]model.Fight{f}, nil, nil, c)
	for _, n := range got {
		p := part(t, n, "output")
		hit := n.PlayerID == f.Players[0].ID
		if hit {
			if p.Tenths != model.Some(350) || p.Baseline != "external:forever-logs:2026-01-02" || p.BaselineEntries != model.Some(15) || p.Provisional {
				t.Fatalf("median not used: %+v", p)
			}
		} else if p.Baseline != "role" || p.Tenths != model.Some(700) || p.BaselineEntries.Present {
			t.Fatalf("peer changed: %+v", p)
		}
		if slices.Contains(n.Fights[0].Flags, "uncalibratedSpec") == hit {
			t.Fatal("baseline flag not row-local")
		}
	}
}
func TestForeverFallbacks(t *testing.T) {
	for _, name := range []string{"14 entries", "unknown spec", "unmapped profile", "missing cell", "split 3063", "Hyjal no cells", "missing file", "zero median", "threshold"} {
		t.Run(name, func(t *testing.T) {
			c := foreverConfig(t)
			f := fixture("dps", "dps")
			f.EncounterID = 3062
			f.Specs = map[string]string{f.Players[0].ID: "WARRIOR.fury"}
			switch name {
			case "14 entries":
				c.Forever.Cells[0].Entries = 14
			case "unknown spec":
				f.Specs[f.Players[0].ID] = ""
			case "unmapped profile":
				c.Forever.Cells[0].Profile = nil
			case "missing cell":
				f.Specs[f.Players[0].ID] = "MAGE.frost"
			case "split 3063":
				f.EncounterID = 3063
				*c.Forever.Bosses[0].EncounterID = 3063
			case "Hyjal no cells":
				f.InstanceID = 534
				f.EncounterID = 618
			case "missing file":
				c.Forever = nil
			case "zero median":
				c.Forever.Cells[0].Median = 0
			case "threshold":
				c.Scoring.ForeverBaseline.MinEntries = 16
			}
			got := score.Score([]model.Fight{f}, nil, nil, c)
			c.Forever = nil
			want := score.Score([]model.Fight{f}, nil, nil, c)
			if !reflect.DeepEqual(got, want) {
				t.Fatal("fallback changed existing scoring")
			}
		})
	}
}
func TestForeverRoleMetricAndPerFightSpec(t *testing.T) {
	for _, role := range []string{"tank", "healer"} {
		t.Run(role, func(t *testing.T) {
			c := foreverConfig(t)
			f := fixture(role, role)
			f.EncounterID = 3062
			p := f.Players[0]
			spec := "WARRIOR.fury"
			want := int64(0)
			if role == "healer" {
				spec = "PRIEST.holy"
				f.Events = append(f.Events, mt.At(120000).Src(p).Dst(f.Players[1]).Heal(6000, 0).Build())
				want = 700
			}
			f.Specs = map[string]string{p.ID: spec}
			second := f
			second.ID = "second"
			second.Specs = map[string]string{p.ID: ""}
			got := score.Score([]model.Fight{f, second}, nil, nil, c)
			for _, n := range got {
				if n.PlayerID != p.ID {
					continue
				}
				out := part(t, n, "output")
				if out.Tenths != model.Some(want) || out.Baseline == "role" {
					t.Fatalf("metric mismatch: %+v", out)
				}
				if slices.Contains(n.Fights[0].Flags, "uncalibratedSpec") || !slices.Contains(n.Fights[1].Flags, "uncalibratedSpec") {
					t.Fatal("per-fight spec seam lost")
				}
			}
		})
	}
}
func TestForeverComparedCountingRules(t *testing.T) {
	c := foreverConfig(t)
	f := fixture("dps", "dps")
	f.EncounterID = 3062
	p, q := f.Players[0], f.Players[1]
	boss := mt.Creature("Training Colossus", 42)
	add := mt.Creature("Training Add", 45)
	pet := mt.Pet("Synthetic Pet", p)
	friendly := mt.Creature("Friendly Helper", 46)
	friendly.Flags = 0x10
	f.Specs = map[string]string{p.ID: "WARRIOR.fury"}
	f.Owners = map[string]string{pet.ID: p.ID}
	f.Events = []model.Event{
		mt.At(99999).Src(p).Dst(boss).Damage(9999, 0).Build(),
		mt.At(100000).Src(p).Dst(boss).Damage(1000, 0).Build(), // opening event counts
		mt.At(110000).Src(p).Dst(boss).Damage(2000, 500).Build(),
		mt.At(112000).Src(pet).Dst(add).Damage(500, 0).Build(), // standard, not boss-only
		mt.At(113000).Src(p).Dst(friendly).Damage(9000, 0).Build(),
		mt.At(114000).Src(p).Dst(q).Damage(9000, 0).Build(),
		mt.At(115000).Src(p).Dst(pet).Damage(9000, 0).Build(),
		mt.At(116000).Src(p).Dst(q).Heal(3000, 1000).Build(),
		mt.At(117000).Src(pet).Dst(q).Heal(500, 0).Build(),
		mt.At(118000).Src(boss).Dst(q).Absorb(p, 17, 9999).Build(),
		mt.At(120000).Dst(p).Died(0).Build(),    // whole fight, not alive time
		mt.At(140000).Dst(boss).Died(1).Build(), // not boss death
		mt.At(150000).Src(p).Dst(boss).Damage(1000, 0).Build(),
		mt.At(150000).Dst(boss).Died(0).Build(),
		mt.At(150000).Src(p).Dst(add).Damage(9000, 0).Build(), // same timestamp AFTER death line
		mt.At(150001).Src(p).Dst(q).Heal(9000, 0).Build(),
	}
	duplicate := mt.At(119000).Src(p).Dst(boss).Damage(9999, 0).Build()
	duplicate.Stream = model.SwingSource
	f.Events = append(f.Events, duplicate)
	oldEvents := append([]model.Event(nil), f.Events...)
	// Healing ends when combat ends (ENCOUNTER_END at 160000, scoring 1.7.0),
	// not at the death line: the 9000 heal after it counts, over 60000 ms.
	for _, test := range []struct {
		role, spec string
		total, ms  int64
	}{{"dps", "WARRIOR.fury", 4000, 50000}, {"healer", "PRIEST.holy", 11500, 60000}} {
		f.Roles[p.ID] = test.role
		f.Specs[p.ID] = test.spec
		got := score.Score([]model.Fight{f}, nil, nil, c)
		for _, n := range got {
			if n.PlayerID != p.ID {
				continue
			}
			out := part(t, n, "output")
			counts := out.Evidence.Counts
			if counts["compared_total"] != test.total || counts["compared_ms"] != test.ms || !out.BaselineEntries.Present {
				t.Fatalf("N0 rules: %+v", out)
			}
			// Every non-output part must stay exactly as before.
			legacy := c
			legacy.Forever = nil
			for _, old := range score.Score([]model.Fight{f}, nil, nil, legacy) {
				if old.PlayerID == p.ID {
					if !reflect.DeepEqual(n.Fights[0].Parts[1:], old.Fights[0].Parts[1:]) {
						t.Fatal("other parts changed")
					}
				}
			}
		}
	}
	if !reflect.DeepEqual(f.Events, oldEvents) {
		t.Fatal("comparison mutated events")
	}
}

// absorbEvidenceScore is Score with the absorb evidence switch on (the state
// after the release flips AbsorbsReaderReady).
func absorbEvidenceScore(fights []model.Fight, c cfg.Config) []model.NightScore {
	n := score.NewNight(model.RunRaid, fights, nil, c)
	n.IncludeAbsorbEvidence(true)
	for _, f := range fights {
		n.Fight(f, nil)
	}
	return n.Result()
}

// absorbsExternalFixture is a kill scored against the external foreverlogs hps
// baseline for p, with shields from p, its pet and the role healer q.
func absorbsExternalFixture() (model.Fight, model.Actor, model.Actor, model.Actor, model.Actor) {
	f := fixture("healer", "healer", "dps")
	f.EncounterID = 3062
	p, q, target := f.Players[0], f.Players[1], f.Players[2]
	boss := mt.Creature("Training Colossus", 42)
	pet := mt.Pet("Synthetic Spirit", p)
	f.Owners = map[string]string{pet.ID: p.ID}
	f.Specs = map[string]string{p.ID: "PRIEST.holy"} // q has no cell: role baseline
	f.Events = append(f.Events,
		model.Event{TimeMs: 119000, InfoUnit: target.ID, HP: model.Some(50), HPMax: model.Some(100)},
		mt.At(120000).Src(p).Dst(target).Heal(6000, 0).Build(),
		mt.At(121000).Src(boss).Dst(target).Absorb(p, 17, 3000).Build(),
		mt.At(121500).Src(boss).Dst(target).Absorb(q, 17, 400).Build(),
		mt.At(122000).Src(boss).Dst(target).Absorb(pet, 18, 500).Build(),
		mt.At(122500).Src(p).Dst(target).Miss("ABSORB").Build(),        // target's view; no caster
		mt.At(99000).Src(boss).Dst(target).Absorb(p, 17, 7000).Build(), // before the comparison window
	)
	return f, p, q, target, boss
}

// Flag off (Score, and every producer while AbsorbsReaderReady is false): the
// external hps output omits compared_absorbs_excluded entirely (not 0), and
// is otherwise exactly the flag-on output. So the night file keeps main's
// bytes; browse's differential test checks the bytes end to end.
func TestForeverAbsorbEvidenceOmittedWhenFlagOff(t *testing.T) {
	if score.AbsorbsReaderReady {
		t.Fatal("the absorb release switch must stay off until the site reader ships")
	}
	c := foreverConfig(t)
	f, p, _, _, _ := absorbsExternalFixture()
	off, on := score.Score([]model.Fight{f}, nil, nil, c), absorbEvidenceScore([]model.Fight{f}, c)
	if len(off) != len(on) {
		t.Fatal("player sets differ")
	}
	saw := false
	for i := range off {
		for j, fs := range on[i].Fights {
			for k, part := range fs.Parts {
				got := off[i].Fights[j].Parts[k]
				if _, ok := got.Evidence.Counts["compared_absorbs_excluded"]; ok {
					t.Fatalf("flag off wrote absorb evidence: %+v", got)
				}
				if v, ok := part.Evidence.Counts["compared_absorbs_excluded"]; ok {
					saw = saw || on[i].PlayerID == p.ID && v == 3500
					counts := map[string]int64{}
					for key, n := range part.Evidence.Counts {
						if key != "compared_absorbs_excluded" {
							counts[key] = n
						}
					}
					part.Evidence.Counts = counts
				}
				if !reflect.DeepEqual(got, part) {
					t.Fatalf("flag changed more than the evidence key:\noff %+v\non  %+v", got, part)
				}
			}
		}
		on[i].Fights, off[i].Fights = nil, nil
		if !reflect.DeepEqual(off[i], on[i]) {
			t.Fatalf("flag changed the night score: %+v vs %+v", off[i], on[i])
		}
	}
	if !saw {
		t.Fatal("flag on lost the external absorb evidence")
	}
}

// Absorbs: the role/peer healer measure credits the shield caster; the external
// foreverlogs comparison never adds them (their rule) and, with the evidence
// switch on, its evidence says so.
func TestForeverHealerAbsorbsExcludedRoleIncluded(t *testing.T) {
	c := foreverConfig(t)
	f, p, q, target, boss := absorbsExternalFixture()
	got := absorbEvidenceScore([]model.Fight{f}, c)
	for _, n := range got {
		out := part(t, n, "output")
		counts := out.Evidence.Counts
		switch n.PlayerID {
		case p.ID:
			if out.Baseline != "external:forever-logs:2026-01-02" || counts["compared_total"] != 6000 || counts["compared_absorbs_excluded"] != 3500 {
				t.Fatalf("external healer must exclude absorbs and say so: %+v", out)
			}
		case q.ID:
			if _, ok := counts["compared_absorbs_excluded"]; ok || out.Baseline != "role" || counts["low_health_effective"] != 400 {
				t.Fatalf("role healer must include credited absorbs: %+v", out)
			}
		case target.ID:
			if _, ok := counts["compared_absorbs_excluded"]; ok {
				t.Fatalf("non-healer output gained absorb evidence: %+v", out)
			}
		}
	}
	// Crafted absorb amounts saturate instead of wrapping.
	huge := f
	huge.Events = append(append([]model.Event(nil), f.Events...),
		mt.At(123000).Src(boss).Dst(target).Absorb(p, 17, math.MaxInt64).Build(),
		mt.At(123500).Src(boss).Dst(target).Absorb(p, 17, math.MaxInt64).Build())
	for _, n := range absorbEvidenceScore([]model.Fight{huge}, c) {
		if n.PlayerID == p.ID && part(t, n, "output").Evidence.Counts["compared_absorbs_excluded"] != math.MaxInt64 {
			t.Fatalf("absorb evidence wrapped: %+v", part(t, n, "output"))
		}
	}
	// A dps external comparison carries no absorb key.
	f.Roles[p.ID], f.Specs[p.ID] = "dps", "WARRIOR.fury"
	for _, n := range absorbEvidenceScore([]model.Fight{f}, c) {
		if n.PlayerID == p.ID {
			if _, ok := part(t, n, "output").Evidence.Counts["compared_absorbs_excluded"]; ok {
				t.Fatal("dps comparison gained absorb evidence")
			}
		}
	}
}

// Review nit 1: a shield line without a logged amount adds nothing to
// compared_absorbs_excluded, whatever its V holds. browse skips such a line the
// same way (TestAbsorbsMissingAmountSkipped), so the two never disagree.
func TestForeverAbsorbEvidenceIgnoresAbsentAmount(t *testing.T) {
	c := foreverConfig(t)
	f, p, _, target, boss := absorbsExternalFixture()
	absent := mt.At(121200).Src(boss).Dst(target).Absorb(p, 17, 0).Build()
	absent.Amount = model.Opt{Present: false, V: 37}
	f.Events = append(f.Events, absent)
	saw := false
	for _, n := range absorbEvidenceScore([]model.Fight{f}, c) {
		if n.PlayerID != p.ID {
			continue
		}
		saw = true
		if got := part(t, n, "output").Evidence.Counts["compared_absorbs_excluded"]; got != 3500 {
			t.Fatalf("absent amount counted: compared_absorbs_excluded=%d, want 3500", got)
		}
	}
	if !saw {
		t.Fatal("shield caster missing from the night")
	}
}
