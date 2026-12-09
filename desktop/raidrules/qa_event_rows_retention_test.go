package raidrules

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

// The original busy fixture plus eleven short-lived event buffs per player.
func TestQAExistingEventRowsSurvive(t *testing.T) {
	u, _, _ := pullIDs(t)
	ids := make([]int64, 0, len(u))
	for id := range u {
		ids = append(ids, id)
	}
	n, f := pullFight(40, ids)
	busyLoad(&f)
	for _, p := range f.Players {
		for j := range 11 {
			id := int64(7000000 + j)
			for i, k := range []model.Kind{model.AuraApplied, model.AuraRemoved} {
				f.Events = append(f.Events, model.Event{TimeMs: f.StartMs + int64(4000+i), Kind: k, Src: p, Dst: p, SpellID: id, SpellName: "QA short buff", AuraType: "BUFF"})
			}
		}
	}
	d, v := writePull(t, n, f)
	events, snap, enemy := 0, 0, 0
	for _, p := range d.Players {
		for _, a := range p.Auras {
			if a.Applications > 0 {
				events++
			} else if a.OpenAtStart {
				snap++
			}
		}
	}
	for _, e := range v["enemies"].([]any) {
		enemy += len(e.(map[string]any)["auras"].([]any))
	}
	t.Logf("player event rows=%d/1120, enemy event rows=%d/300, snapshot rows=%d, total=%d, truncated=%v", events, enemy, snap, events+enemy+snap, d.Truncated)
	if events != 40*(17+11) || enemy != 300 {
		t.Fatal("lost event rows that fit on base")
	}
}
