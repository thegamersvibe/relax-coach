package score_test

import (
	"sort"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Scoring 1.10.5 section 2: a healer's individual Output measures answered
// healing. Each roster target carries a damage debt for the pull (damage
// amount minus overkill; an admitted avoidable hit adds none); a heal credits
// min(effective, debt) to its owner and lowers the debt; a consumed absorb is
// credited in full. The fixtures copy the shapes of the 16 Dec night with
// synthetic names and ids.

func sample(at int64, p model.Actor, hp, maxHP int64) model.Event {
	return model.Event{TimeMs: at, InfoUnit: p.ID, HP: model.Some(hp), HPMax: model.Some(maxHP)}
}

func outputCounts(t *testing.T, f model.Fight, p model.Actor) map[string]int64 {
	t.Helper()
	return part(t, playerScore(t, score.Score([]model.Fight{f}, nil, nil, config(t)), p), "output").Evidence.Counts
}

// O1: the front pair takes heavy damage but never drops to half health, so
// the 1.10.4 low-health measure saw almost nothing; answered healing sees it.
func TestAnsweredHealingTankHealingCounts(t *testing.T) {
	f := fixture("healer", "healer", "tank", "dps")
	a, b, tank := f.Players[0], f.Players[1], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	for i := int64(0); i < 10; i++ {
		at := 111000 + i*1000
		f.Events = append(f.Events,
			mt.At(at).Src(boss).Dst(tank).Damage(5000, -1).Build(),
			sample(at, tank, 9000, 14000),
			mt.At(at+100).Src(a).Dst(tank).Heal(4500, 300).Build(),
			mt.At(at+200).Src(b).Dst(tank).Heal(900, 0).Build(),
		)
	}
	c := outputCounts(t, f, a)
	if c["answered_effective"] != 42000 || c["team_answered"] != 50000 {
		t.Fatalf("answered healing %d of %d, want 42000 of 50000 (the second heal answers the 800 left) (%v)", c["answered_effective"], c["team_answered"], c)
	}
	if c["low_health_effective"] != 0 || c["points_tenths.healer_individual"] <= 0 {
		t.Fatalf("individual measure must come from answered healing: %v", c)
	}
}

// O2: the healer doing most of the healing (on players above half health)
// beats the one doing a little low-health triage.
func TestAnsweredHealingShareBeatsTriage(t *testing.T) {
	f := fixture("healer", "healer", "tank", "dps")
	a, b, tank, dps := f.Players[0], f.Players[1], f.Players[2], f.Players[3]
	boss := model.Actor{ID: f.BossUnits[0]}
	for i := int64(0); i < 8; i++ {
		at := 111000 + i*1000
		f.Events = append(f.Events,
			mt.At(at).Src(boss).Dst(tank).Damage(6000, -1).Build(),
			sample(at, tank, 8000, 14000),
			mt.At(at+100).Src(a).Dst(tank).Heal(5000, 0).Build(),
		)
	}
	f.Events = append(f.Events,
		mt.At(120000).Src(boss).Dst(dps).Damage(4000, -1).Build(),
		sample(120000, dps, 2000, 7000),
		mt.At(120500).Src(b).Dst(dps).Heal(3000, 0).Build(),
	)
	ns := score.Score([]model.Fight{f}, nil, nil, config(t))
	ca := part(t, playerScore(t, ns, a), "output").Evidence.Counts
	cb := part(t, playerScore(t, ns, b), "output").Evidence.Counts
	if ca["points_tenths.healer_individual"] <= cb["points_tenths.healer_individual"] {
		t.Fatalf("the healer answering 40000 of damage must outscore 3000 of triage: %v vs %v", ca, cb)
	}
}

// O3: consumed absorbs count in full in answered_absorb (none of them is
// limited by debt: the shield took the damage before it landed).
func TestAnsweredHealingAbsorbsInFull(t *testing.T) {
	f := fixture("healer", "healer", "dps")
	a, b, target := f.Players[0], f.Players[1], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	f.Events = append(f.Events,
		sample(111000, target, 6800, 7000),
		mt.At(112000).Src(boss).Dst(target).Absorb(a, 17, 11926).Build(),
		mt.At(113000).Src(boss).Dst(target).Damage(500, -1).Build(),
		mt.At(113500).Src(b).Dst(target).Heal(500, 0).Build(),
	)
	c := outputCounts(t, f, a)
	if c["answered_absorb"] != 11926 || c["answered_effective"] != 0 || c["team_answered"] != 12426 {
		t.Fatalf("absorbs %v, want answered_absorb 11926 and team 12426", c)
	}
}

// O4: damage from an admitted avoidable hit (Rotting Spit, a stay after the
// warning hit) adds no debt, so the self-heal that repairs it earns nothing;
// the warning hit is not admitted and is answered as usual.
func TestAnsweredHealingSkipsAdmittedAvoidable(t *testing.T) {
	f := fixture("healer", "healer", "dps")
	f.InstanceID, f.EncounterID = 2981, 3345 // Hyjal Summit, Gharalis
	a, b := f.Players[0], f.Players[1]
	pool := mt.Creature("Spit Pool", 77)
	f.Events = append(f.Events,
		mt.At(111000).Src(pool).Dst(a).Spell(1263738, "Rotting Spit").Damage(1000, -1).Build(),
		mt.At(112000).Src(pool).Dst(a).Spell(1263738, "Rotting Spit").Damage(1000, -1).Build(),
		mt.At(113000).Src(a).Dst(a).Heal(2000, 0).Build(),
		mt.At(114000).Src(b).Dst(b).Heal(10, 0).Build(),
	)
	// A log in file order: admission refuses a backward clock step.
	sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
	// The pool stay rule is the retired 3345 entry's.
	rules := withRetiredGharalis(t, config(t))
	outputCounts := func(t *testing.T, f model.Fight, p model.Actor) map[string]int64 {
		t.Helper()
		return part(t, playerScore(t, score.Score([]model.Fight{f}, nil, nil, rules), p), "output").Evidence.Counts
	}
	c := outputCounts(t, f, a)
	if c["answered_effective"] != 1000 || c["self_answered"] != 1000 {
		t.Fatalf("only the warning hit's 1000 is answered: %v", c)
	}
	for i := range f.Events {
		if f.Events[i].SpellID == 1263738 {
			f.Events[i].SpellID = 1263739 // not a mechanic: answered in full
		}
	}
	if c := outputCounts(t, f, a); c["answered_effective"] != 2000 {
		t.Fatalf("unflagged damage is answered in full: %v", c)
	}
}
