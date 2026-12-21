package pipeline

// Proxy probe (PR #198 delta 4d571bd): the raid summary's top avoidable
// abilities and killing-blow death review must stay classification-true
// under every officer avoidable setting on the same night, matching the
// built-in night exactly.

import (
	"fmt"
	"reflect"
	"sort"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func probeNight() []model.Fight {
	var out []model.Fight
	// Gharalis wipe: 5 players, 2 seen max HP, rotting spit stays, boiling
	// water, and hits after the wipe call (2 of 5 dead = 0.4).
	{
		boss := mt.Creature("Gharalis the Abyssal", 250075)
		start, end := mt.Encounter(model.Encounter{ID: 3345, GroupSize: 10, InstanceID: model.Some(2981), Success: model.Some(0), FightMs: model.Some(60000)}, 100000, 160000)
		b := mt.NewFight("pull-1", *end.Enc, start, end).BossUnits(boss)
		ps := []model.Actor{mt.Player("Alia-Stone-PvP-EU"), mt.Player("Bram-Oak-Hill-PvP-EU"), mt.Player("Cora-Stone-PvP-EU"), mt.Player("Dax-Stone-PvP-EU"), mt.Player("Eli-Stone-PvP-EU")}
		roles := []string{"tank", "healer", "dps", "dps", "dps"}
		for i, p := range ps {
			b.Players(p).Role(p, roles[i])
		}
		f := b.Build()
		f.InstanceID, f.EncounterID = 2981, 3345
		for _, p := range f.Players {
			f.Events = append(f.Events, mt.At(101500).Src(p).Dst(boss).Damage(6000, -1).Build(), model.Event{TimeMs: 101500, Kind: model.CastSuccess, Src: p})
		}
		for _, i := range []int{0, 2} {
			hp := mt.At(101000).Src(ps[i]).Dst(ps[i]).Heal(1, 0).Build()
			hp.InfoUnit, hp.HPMax = ps[i].ID, model.Some(100000)
			f.Events = append(f.Events, hp)
		}
		water := func(ms int64, p model.Actor, amt int64) model.Event {
			return mt.At(ms).Src(boss).Dst(p).Spell(1328846, "Boiling Water").Damage(amt, 0).Build()
		}
		spit := func(ms int64, p model.Actor, amt int64) model.Event {
			return mt.At(ms).Src(boss).Dst(p).Spell(1263738, "Rotting Spit").Damage(amt, 0).Build()
		}
		f.Events = append(f.Events,
			water(103000, ps[0], 30000), water(104000, ps[2], 20000), water(105000, ps[3], 10000), water(106000, ps[4], 5000),
			spit(107000, ps[2], 1000), spit(108000, ps[2], 2000), spit(109000, ps[2], 3000),
			spit(107000, ps[1], 1000), spit(108500, ps[1], 4000),
			spit(110000, ps[3], 1000), spit(111000, ps[3], 9000),
			mt.At(112000).Dst(ps[3]).Died(0).Build(),
			mt.At(113000).Dst(ps[4]).Died(0).Build(),
			// after the wipe call
			water(115000, ps[0], 40000), spit(116000, ps[2], 1000), spit(117000, ps[2], 7000),
		)
		out = append(out, f)
	}
	// Bandalar: Wild Slash is dps/healer only; the tank is hit too.
	{
		boss := mt.Creature("Bandalar, Summit Guardian", 249000)
		start, end := mt.Encounter(model.Encounter{ID: 3337, GroupSize: 10, InstanceID: model.Some(2981), Success: model.Some(1), FightMs: model.Some(60000)}, 200000, 260000)
		b := mt.NewFight("pull-2", *end.Enc, start, end).BossUnits(boss)
		t, d := mt.Player("Alia-Stone-PvP-EU"), mt.Player("Cora-Stone-PvP-EU")
		b.Players(t).Role(t, "tank").Players(d).Role(d, "dps")
		f := b.Build()
		f.InstanceID, f.EncounterID = 2981, 3337
		for _, p := range f.Players {
			f.Events = append(f.Events, mt.At(201500).Src(p).Dst(boss).Damage(6000, -1).Build(), model.Event{TimeMs: 201500, Kind: model.CastSuccess, Src: p})
			hp := mt.At(201000).Src(p).Dst(p).Heal(1, 0).Build()
			hp.InfoUnit, hp.HPMax = p.ID, model.Some(100000)
			f.Events = append(f.Events, hp)
		}
		for i, p := range []model.Actor{t, d, t, d} {
			f.Events = append(f.Events, mt.At(int64(203000+i*3000)).Src(boss).Dst(p).Spell(1250494, "Wild Slash").Damage(int64(10000+i), 0).Build())
		}
		out = append(out, f)
	}
	// A log is in time order; a backward stamp would leave every part
	// unmeasured (cfg.Monotonic) and the comparison vacuous.
	for i := range out {
		sort.SliceStable(out[i].Events, func(a, b int) bool { return out[i].Events[a].TimeMs < out[i].Events[b].TimeMs })
	}
	return out
}

// probeSummary runs the night on the retired Gharalis entry, whose Rotting
// Spit stay rule the night exercises.
func probeSummary(t *testing.T, section string) (map[string]AvoidHits, []string) {
	t.Helper()
	c := gharalisHosted(t, section, nil)
	fights := probeNight()
	byID := map[string]model.Fight{}
	for _, f := range fights {
		byID[f.ID] = f
	}
	scores := score.Score(fights, nil, nil, c)
	avoid, ok := AdmittedRaidAvoidable(scores, byID, c)
	if !ok {
		t.Fatal("admitted keys authoritative")
	}
	deaths := []DeathView{
		{Fight: "Gharalis the Abyssal", Player: "Dax", KilledBy: "Rotting Spit", Cause: model.CauseAvoidable},
		{Fight: "Gharalis the Abyssal", Player: "Eli", KilledBy: "Boiling Water", Cause: model.CauseUnavoidable},
		{Fight: "Bandalar, Summit Guardian", Player: "Cora", KilledBy: "Wild Slash", Filter: "avoidable"},
	}
	s := RaidSummary(RaidSummaryInput{Deaths: deaths, Avoid: avoid, Labelled: true, Encounters: []int64{3345, 3337}})
	return avoid, s.Avoidable
}

func TestProxy198hNightSummaryClassificationTrue(t *testing.T) {
	wantAvoid, wantLines := probeSummary(t, "")
	t.Logf("built-in: %v\n%q", wantAvoid, wantLines)
	// The built-in control must classify something, or every comparison
	// below holds vacuously (review round 3, non-blocking 5).
	if len(wantAvoid) == 0 || len(wantLines) == 0 {
		t.Fatalf("built-in control is empty: %v %q", wantAvoid, wantLines)
	}
	ab := func(enc, spell int64, en bool, w string) string {
		s := fmt.Sprintf(`{"encounterId":%d,"spellId":%d,"enabled":%t`, enc, spell, en)
		if w != "" {
			s += `,"weight":` + w
		}
		return s + "}"
	}
	sec := func(enabled bool, bosses string, abs ...string) string {
		s := fmt.Sprintf(`{"enabled":%t,"abilities":[`, enabled)
		for i, a := range abs {
			if i > 0 {
				s += ","
			}
			s += a
		}
		return s + `],"progressBosses":[` + bosses + `]}`
	}
	sections := []string{
		sec(true, "", ab(3345, 1328846, true, "0")),
		sec(true, "", ab(3345, 1328846, true, "0.5")),
		sec(true, "", ab(3345, 1328846, true, "1")),
		sec(true, "", ab(3345, 1328846, false, "")),
		sec(true, "", ab(3345, 1263738, true, "0"), ab(3345, 1328846, true, "0.5")),
		sec(true, "", ab(3345, 1263738, false, ""), ab(3345, 1328846, false, ""), ab(3345, 1298630, true, "0")),
		sec(true, "", ab(3337, 1250494, true, "0.25")),
		sec(true, "", ab(3337, 1250494, true, "0")),
		sec(true, "3345"),
		sec(true, "3337"),
		sec(true, "3345,3337"),
		sec(false, ""),
		sec(false, "3345", ab(3345, 1328846, true, "0.5")),
	}
	for _, s := range sections {
		a, l := probeSummary(t, s)
		if !reflect.DeepEqual(a, wantAvoid) || !reflect.DeepEqual(l, wantLines) {
			t.Errorf("section %s:\n got %v %q\nwant %v %q", s, a, l, wantAvoid, wantLines)
		}
	}
}
