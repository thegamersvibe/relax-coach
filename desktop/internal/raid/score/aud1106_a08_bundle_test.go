package score_test

import (
	"fmt"
	"sort"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func a08Fight(enc, spell int64, role string, n int) model.Fight {
	return a08FightGap(enc, spell, role, n, 1000)
}

// a08FightGap is a08Fight with the hits gapMs apart.
func a08FightGap(enc, spell int64, role string, n int, gapMs int64) model.Fight {
	f := fixture(role, "dps", "dps", "dps", "dps", "dps")
	f.InstanceID, f.EncounterID = 2981, enc
	for _, p := range f.Players {
		f.Events = append(f.Events, maxHealth(p, 111000, 100000))
	}
	for i := 0; i < n; i++ {
		f.Events = append(f.Events, mt.At(112000+int64(i)*gapMs).Src(mt.Creature("Training hazard", 81)).Dst(f.Players[0]).Spell(spell, "Synthetic hit").Damage(40000, 0).Build())
	}
	sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
	return f
}

func TestA08ListedRolesAndDamageOnly(t *testing.T) {
	t.Parallel()
	c := officerConfig(t, "")
	for _, tc := range []struct {
		enc, id int64
		role    string
		hits    int
		want    int64
		gapMs   int64 // 0: 1000 ms apart
	}{
		{3344, 1315458, "dps", 1, 600, 0}, {3344, 1315458, "tank", 1, 0, 0}, {3344, 1315458, "healer", 1, 0, 0},
		{3339, 1291088, "dps", 1, 600, 0}, {3339, 1291088, "healer", 1, 600, 0}, {3339, 1291088, "tank", 1, 0, 0},
		{3339, 1291080, "dps", 1, 1000, 0}, {3339, 1313148, "dps", 1, 1000, 0}, {3339, 1313148, "dps", 2, 600, 0}, {3339, 1313148, "healer", 2, 1000, 0},
		{3340, 1272606, "healer", 1, 1000, 0}, {3340, 1272606, "healer", 2, 1000, 0}, {3340, 1272606, "healer", 2, 600, 2000}, {3340, 1272606, "dps", 2, 0, 0}, {3340, 1323243, "healer", 2, 1000, 0},
		{3344, 1315458, "dps", 7, 0, 0},
	} {
		gap := tc.gapMs
		if gap == 0 {
			gap = 1000
		}
		f := a08FightGap(tc.enc, tc.id, tc.role, tc.hits, gap)
		p := avoidableCounts(t, f, c, f.Players[0])
		v, ok := p.Evidence.Counts["points_tenths.avoidable"]
		wantMeasured := tc.want > 0 || tc.hits == 7
		damage := int64(0)
		if tc.want == 600 {
			damage = 40000
		}
		if tc.hits == 7 {
			damage = 280000
		}
		if v != tc.want || ok != wantMeasured || p.Evidence.Counts["avoidable_damage"] != damage {
			t.Errorf("%+v: points %v measured %t damage %d", tc, v, ok, p.Evidence.Counts["avoidable_damage"])
		}
	}
}

func TestA08OfficerStates(t *testing.T) {
	t.Parallel()
	f := a08Fight(3344, 1315458, "dps", 1)
	var last model.NightScore
	for _, tc := range []struct {
		label, doc        string
		points, mechanics int64
		note              string
		dropped           int
	}{
		{"out of range", "1.5", 600, 880, "", 1},
		{"default", "", 600, 880, "", 0},
		{"full", "1", 600, 880, "", 0},
		{"three quarters", "0.75", 700, 910, "weight 0.75 set by officers; 40000 damage weighted.", 0},
		{"half", "0.5", 800, 940, "weight 0.5 set by officers; 40000 damage weighted.", 0},
		{"other fraction", "0.4", 840, 952, "weight 0.4 set by officers; 40000 damage weighted.", 0},
		{"quarter", "0.25", 900, 970, "weight 0.25 set by officers; 40000 damage weighted.", 0},
		{"zero", "0", 1000, 1000, "weight 0 set by officers; 40000 damage excluded.", 0},
		{"disabled", `{"enabled":true,"abilities":[{"encounterId":3344,"spellId":1315458,"enabled":false}],"progressBosses":[]}`, 1000, 1000, "turned off by officers; 40000 damage excluded.", 0},
		{"progress", `{"enabled":true,"abilities":[],"progressBosses":[3344]}`, 1000, 1000, "turned off by officers (progress boss); 40000 damage excluded.", 0},
		{"global", `{"enabled":false,"abilities":[],"progressBosses":[]}`, 1000, 1000, "turned off by officers (global); 40000 damage excluded.", 0},
	} {
		doc := tc.doc
		if doc != "" && doc[0] != '{' {
			doc = fmt.Sprintf(`{"enabled":true,"abilities":[{"encounterId":3344,"spellId":1315458,"enabled":true,"weight":%s}],"progressBosses":[]}`, doc)
		}
		c := officerConfig(t, doc)
		n := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), f.Players[0])
		p := part(t, n, "mechanics")
		v, ok := p.Evidence.Counts["points_tenths.avoidable"]
		if v != tc.points || ok != (tc.points != 0) || p.Tenths != model.Some(tc.mechanics) || c.HostedAvoidableDroppedEntries() != tc.dropped {
			t.Errorf("%s got %v %t mechanics %v drops %d", tc.label, v, ok, p.Tenths, c.HostedAvoidableDroppedEntries())
		}
		lines := score.OfficerAvoidableExplanations(f.EncounterID, p.Evidence.Counts, c)
		if tc.note == "" && len(lines) != 0 || tc.note != "" && (len(lines) != 1 || lines[0] != "Spore Explosion: "+tc.note || p.Evidence.Text != lines[0]) {
			t.Errorf("%s: %v text %q", tc.label, lines, p.Evidence.Text)
		}
		if !n.Tenths.Present || !n.Fights[0].Tenths.Present || !n.Rank.Present {
			t.Errorf("%s: missing score or rank: %v %v %v %s", tc.label, n.Tenths, n.Fights[0].Tenths, n.Rank, n.UnrankedReason)
		}
		if len(last.Fights) > 0 && (n.Tenths.V < last.Tenths.V || n.Fights[0].Tenths.V < last.Fights[0].Tenths.V || n.Rank.V > last.Rank.V) {
			t.Errorf("%s: weaker charge hurt player: night %v->%v fight %v->%v rank %v->%v", tc.label, last.Tenths, n.Tenths, last.Fights[0].Tenths, n.Fights[0].Tenths, last.Rank, n.Rank)
		}
		last = n
	}
}
