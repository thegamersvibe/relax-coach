package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Scoring 1.12.0: a death is no end of a channel. Only the aura's own removal
// shows that it was held, and then up to the death at most.
func TestDeathIsNoChannelEnd(t *testing.T) {
	f := fixture("dps", "dps")
	p, q := f.Players[0], f.Players[1]
	c := config(t)
	const id = 18610
	died := mt.At(139000).Dst(p).Died(0).Build()
	revived := model.Event{TimeMs: 150000, Kind: model.Resurrect, Dst: p}
	removed := func(at int64) model.Event {
		return model.Event{TimeMs: at, Kind: model.AuraRemoved, Src: p, Dst: p, SpellID: id}
	}
	other := castBy(120000, p, 2050)
	for _, tt := range []struct {
		name   string
		events []model.Event
		want   int64
	}{
		{"no end in the log", []model.Event{died}, 1500},
		{"no end, another cast later", []model.Event{other, died}, 3000},
		{"removed with the death line", []model.Event{died, removed(139000)}, 24000},
		{"removed just before it", []model.Event{removed(138999), died}, 23999},
		{"removed up to a second later", []model.Event{died, removed(139900)}, 24000},
		{"removed with the death line, another cast before", []model.Event{other, died, removed(139000)}, 24000},
		{"removed in the next life", []model.Event{died, revived, removed(152000)}, 24000},
		{"no end, revived", []model.Event{died, revived}, 1500},
		{"two deaths before the removal", []model.Event{died, revived, mt.At(155000).Dst(p).Died(0).Build(), removed(155000)}, 24000},
		{"held again in the next life", append([]model.Event{died, removed(139000), revived}, a03Hold(p, p, id, 151000, 156000)...), 29000},
		{"next life's channel has no end", append([]model.Event{died, removed(139000), revived}, a03Hold(p, p, id, 151000, 156000)[:2]...), 25500},
		{"another player's death", []model.Event{mt.At(130000).Dst(q).Died(0).Build(), removed(139000)}, 24000},
	} {
		f.Events = append(a03Hold(p, p, id, 115000, 0)[:2:2], tt.events...)
		facts, err := score.ActiveTimes(f, c)
		if err != nil || facts[p.ID] != model.Some(tt.want) {
			t.Errorf("%s: got %v (%v), want %d", tt.name, facts[p.ID], err, tt.want)
		}
	}
	// The cast's own line, then death: an aura line after it opens nothing.
	hold := a03Hold(p, p, id, 115000, 116000)
	f.Events = []model.Event{hold[0], mt.At(115000).Dst(p).Died(0).Build(), revived, hold[1], removed(152000)}
	if facts, err := score.ActiveTimes(f, c); err != nil || facts[p.ID] != model.Some(int64(0)) {
		t.Errorf("opened by a dead player: %v (%v)", facts[p.ID], err)
	}
}
