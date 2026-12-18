package score

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestA05DryBoundaries(t *testing.T) {
	var c cfg.Config
	reaction := int64(100)
	c.Scoring.Death.RescueReactionMs = &reaction
	c.Healers.ManaRecovery = []cfg.ManaRecovery{{ID: "pool", CooldownMs: 5000}}
	ep := interval{start: 10000, end: 12000}
	// A cast at the endpoint answers the episode, but occupies none of its
	// ready milliseconds. A prior cast blocks the start only until expiry.
	for _, tc := range []struct {
		name                              string
		use, opportunities, credit, ready int64
	}{
		{"end-1", 11999, 1, 1, 1999}, {"end", 12000, 1, 1, 2000}, {"end+1", 12001, 1, 0, 2000},
		{"reaction-1", 9899, 0, 0, 0}, {"reaction", 9900, 1, 1, 0}, {"reaction+1", 9901, 1, 1, 0},
		{"expiry-1", 4999, 1, 0, 2000}, {"expiry", 5000, 1, 0, 2000}, {"expiry+1", 5001, 0, 0, 1999},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := healerMana{episodes: []interval{ep}, uses: map[string][]int64{"pool": {tc.use}}}
			counts := map[string]int64{}
			points := dryRecovery(&m, nil, c, counts)
			if counts["dry_opportunities"] != tc.opportunities || counts["dry_credited"] != tc.credit || counts["dry_ready_ms"] != tc.ready || (points != nil) != (tc.opportunities > 0) {
				t.Fatalf("use %d: %v, points %v", tc.use, counts, points)
			}
		})
	}
}

// Ready intervals are half-open: an answer exactly at the end cannot
// consume a millisecond or create a zero-width fragment.
func TestA05ReadyFragments(t *testing.T) {
	ep := interval{start: 10000, end: 12000}
	for _, tc := range []struct{ use, start, end int64 }{
		{4999, 10000, 12000}, {5000, 10000, 12000}, {5001, 10001, 12000},
		{11999, 10000, 11999}, {12000, 10000, 12000}, {12001, 10000, 12000},
	} {
		got := readyWithin(ep, []int64{tc.use}, 5000)
		if len(got) != 1 || got[0].start != tc.start || got[0].end != tc.end {
			t.Errorf("use %d: ready %v, want [%d,%d)", tc.use, got, tc.start, tc.end)
		}
	}
}

func TestA05DeathInRangeOnce(t *testing.T) {
	var c cfg.Config
	reach := int64(40)
	c.Scoring.Death.HealRangeYd = &reach
	f := model.Fight{EndMs: 5000}
	a, b := model.Actor{ID: "caster"}, model.Actor{ID: "target"}
	v := &playerView{actor: a, alive: []interval{{start: 0, end: 5000}}}
	all := map[string]*playerView{a.ID: v, b.ID: {actor: b}}
	for _, x := range []int64{3999, 4000, 4001} {
		events := []model.Event{
			{TimeMs: 500, InfoUnit: a.ID, X: model.Some(0), Y: model.Some(0)},
			{TimeMs: 1000, InfoUnit: b.ID, X: model.Some(x), Y: model.Some(0), HP: model.Some(50), HPMax: model.Some(100)},
			mt.At(2000).Src(b).Dst(b).Died(0).Build(),
			{TimeMs: 2100, InfoUnit: b.ID, HP: model.Some(0), HPMax: model.Some(100)},
			mt.At(2200).Src(b).Dst(b).Died(0).Build(),
		}
		m := readHealerMana(f, events, v, all, c)
		if x <= 4000 {
			if m.needMs != 1000 || len(m.harm) != 1 || m.harm[0] != 2000 {
				t.Errorf("x=%d: need %d, harm %v; want only the live target", x, m.needMs, m.harm)
			}
		} else if m.needMs != 0 || len(m.harm) != 0 {
			t.Errorf("x=%d: out of range, need %d harm %v", x, m.needMs, m.harm)
		}
	}
}
