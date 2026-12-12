package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Scoring 1.8.0 (E2): output and activity are rates over the whole pull, not
// over time alive. A player who dies halfway with half of a peer's damage is
// half of that peer, never his equal. Time dead counts as zero, also after a
// battle resurrection.

func TestWholePullOutputDividesByFightDuration(t *testing.T) {
	f := fixture("dps", "dps", "dps") // 100000-160000, 6000 boss damage each at 110000
	a, b, c := f.Players[0], f.Players[1], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	f.Events = append(f.Events,
		mt.At(130000).Dst(a).Died(0).Build(),
		mt.At(140000).Src(b).Dst(boss).Damage(6000, -1).Build(),
		mt.At(140000).Src(c).Dst(boss).Damage(6000, -1).Build())
	got := score.Score([]model.Fight{f}, nil, nil, config(t))
	pa := part(t, playerScore(t, got, a), "output")
	pb := part(t, playerScore(t, got, b), "output")
	// a: 6000 / 60000 ms = 0.1 per ms; b and c: 12000 / 60000 = 0.2; median 0.2.
	// a's ratio is 0.5, the bottom of ratio_points. Per time alive he would be
	// 6000 / 30000 = 0.2, the median, and score 70.
	if pa.Tenths != model.Some(0) || pb.Tenths != model.Some(700) {
		t.Fatalf("output over the pull: a %+v / b %+v", pa, pb)
	}
	x := pa.Evidence.Counts
	if x["fight_ms"] != 60000 || x["alive_ms"] != 30000 || x["boss_damage"] != 6000 || x["baseline_damage_num"] != 1 || x["baseline_damage_den"] != 5 {
		t.Fatalf("output evidence %+v", x)
	}
	if pb.Evidence.Counts["fight_ms"] != 60000 {
		t.Fatalf("peer evidence %+v", pb.Evidence.Counts)
	}
}

func TestWholePullActivityDividesByFightDuration(t *testing.T) {
	f := fixture("dps", "dps") // each: one cast at 110000 (1500 ms)
	a, b := f.Players[0], f.Players[1]
	f.Events = append(f.Events,
		mt.At(130000).Dst(a).Died(0).Build(),
		model.Event{TimeMs: 140000, Kind: model.CastSuccess, Src: b})
	got := score.Score([]model.Fight{f}, nil, nil, config(t))
	pa := part(t, playerScore(t, got, a), "activity")
	pb := part(t, playerScore(t, got, b), "activity")
	// a: 1500 / 60000 = 0.025; b: 3000 / 60000 = 0.05; median 0.0375.
	// Per time alive both are 0.05 and both would score 70.
	if pa.Tenths != model.Some(233) || pb.Tenths != model.Some(1000) {
		t.Fatalf("activity over the pull: a %+v / b %+v", pa, pb)
	}
	x := pa.Evidence.Counts
	if x["fight_ms"] != 60000 || x["alive_ms"] != 30000 || x["active_ms"] != 1500 || x["baseline_active_num"] != 3 || x["baseline_active_den"] != 80 {
		t.Fatalf("activity evidence %+v", x)
	}
}

// Time dead between a death and a battle resurrection counts as zero output
// time: the rate keeps the whole pull as its denominator.
func TestWholePullBattleResurrectionKeepsDeadTime(t *testing.T) {
	f := fixture("dps", "dps", "dps")
	a, b, c := f.Players[0], f.Players[1], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	f.Events = append(f.Events,
		mt.At(120000).Dst(a).Died(0).Build(),
		model.Event{TimeMs: 150000, Kind: model.Resurrect, Dst: a},
		mt.At(151000).Src(a).Dst(boss).Damage(1500, -1).Build(),
		mt.At(140000).Src(b).Dst(boss).Damage(1500, -1).Build(),
		mt.At(140000).Src(c).Dst(boss).Damage(1500, -1).Build())
	got := score.Score([]model.Fight{f}, nil, nil, config(t))
	pa := part(t, playerScore(t, got, a), "output")
	pb := part(t, playerScore(t, got, b), "output")
	if pa.Evidence.Counts["alive_ms"] != 30000 || pa.Evidence.Counts["fight_ms"] != 60000 || pa.Tenths != pb.Tenths || pa.Tenths != model.Some(700) {
		t.Fatalf("battle res: a %+v / b %+v", pa, pb)
	}
}

// Healer output is a share of the healers' low-health healing in the same
// fight (same window for everyone), so it is already a whole-pull measure:
// dying early does not change a healer's share. Pinned so E2 cannot regress it.
func TestWholePullHealerShareIgnoresTimeAlive(t *testing.T) {
	run := func(dies bool) model.Part {
		f := fixture("healer", "healer", "dps")
		h1, h2, d := f.Players[0], f.Players[1], f.Players[2]
		f.Events = append(f.Events,
			model.Event{TimeMs: 111000, Kind: model.Damage, Dst: d, InfoUnit: d.ID, HP: model.Some(10), HPMax: model.Some(100), Amount: model.Some(90)},
			model.Event{TimeMs: 112000, Kind: model.Heal, Src: h1, Dst: d, Amount: model.Some(1000), Overheal: model.Some(0)},
			model.Event{TimeMs: 113000, Kind: model.Heal, Src: h2, Dst: d, Amount: model.Some(3000), Overheal: model.Some(0)})
		if dies {
			f.Events = append(f.Events, mt.At(120000).Dst(h1).Died(0).Build())
		}
		return part(t, playerScore(t, score.Score([]model.Fight{f}, nil, nil, config(t)), h1), "output")
	}
	alive, dead := run(false), run(true)
	if !alive.Tenths.Present || alive.Tenths != dead.Tenths || dead.Evidence.Counts["low_health_effective"] != 1000 {
		t.Fatalf("healer share moved with time alive: %+v / %+v", alive, dead)
	}
}

// The external comparison divides by the fight (to the mapped boss's death),
// the same unit as the foreverlogs per-fight rate, never by time alive.
func TestWholePullForeverComparedMsIsFightTime(t *testing.T) {
	c := foreverConfig(t)
	f := fixture("dps", "dps")
	f.EncounterID = 3062
	f.Specs = map[string]string{f.Players[0].ID: "WARRIOR.fury"}
	f.Events = append(f.Events, mt.At(130000).Dst(f.Players[0]).Died(0).Build())
	p := part(t, playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), f.Players[0]), "output")
	if p.Baseline != "external:forever-logs:2026-01-02" || p.Evidence.Counts["compared_ms"] != 60000 {
		t.Fatalf("external compared window %+v", p)
	}
}
